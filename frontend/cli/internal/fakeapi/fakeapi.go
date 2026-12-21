// Package fakeapi is an in-memory stand-in for the Wheelmachine API, as contracts/openapi.yaml describes it, for the
// tests of the commands. It answers as the API does: application/problem+json errors with a code, X-Request-Id
// on every answer, pages of {object, data, next} walked with ?after=, 201 or 202 for what is made, 204 for what is
// deleted, and the first answer again for an Idempotency-Key used before.
package fakeapi

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"wheelmachine/frontend/cli/api"
)

// Refusal is an answer of application/problem+json.
type Refusal struct {
	Status     int
	Code       string
	Detail     string
	RetryAfter int // seconds, sent as Retry-After when above 0
	// what the code a risky step needs must be for (confirm_required, confirm_wrong)
	Confirm *api.ConfirmAsk
}

// Request is a request as the fake received it.
type Request struct {
	Method  string
	Path    string
	Escaped string // the path as it was sent, its parts escaped: a part that holds a slash is still one part
	Query   url.Values
	Header  http.Header
	Body    []byte
}

// Server is the fake API. Its fields may be set before the first request.
type Server struct {
	URL string // where it listens, for WHEELMACHINE_BASE_URL
	Key string // the one API key that works
	// JobReads is how many reads of a job it runs for before it ends, and JobExit its exit code then
	JobReads int
	JobExit  int

	// Deploy is how Deploy answers (deployments.go).
	Deploy deployFake
	// deployments' own domains, by deployment, and whether a check finds their records (domains.go)
	domains      map[string][]api.Domain
	domainsFound bool
	// CI's repositories and runs (ci.go)
	ci ciFake
	// RunnerToken is the one runner's token a runner's computer's link takes, and RunnerLinks how each link opened goes, in turn
	// (ci_runners.go)
	RunnerToken string
	RunnerLinks []RunnerLink
	runners     runnerFake
	// RunnerAskWaits is how many claims of a runner asked for are answered waiting before its person approves the ask, as they would
	// meanwhile on the dashboard; RunnerClaimWaitS, the wait each of those answers says (ci_runners.go)
	RunnerAskWaits   int
	RunnerClaimWaitS float64
	// CD's environments, releases and previews (cd.go)
	cd cdFake
	// settings files: repositories' files, what live versions read, and the checks asked (deploy_config.go)
	config configFake
	// deployments' TCP ports, by deployment, and whether they are open yet (tcp_ports.go)
	tcpPorts map[string][]api.TCPPort
	tcpOpen  bool
	// deploy projects' protection, and their alerts, by project (deploy_settings.go)
	protection map[string]api.DeployProtection
	alerts     map[string]api.DeployAlerts
	// the chats each project's alerts go to, by project; when each chat was last tested, by its id; and why a test does not go,
	// "" while it goes (deploy_chats.go)
	chats      map[string][]api.DeployChat
	chatTested map[string]time.Time
	chatsWhy   string

	// Exec answers a command; when nil, a command writes its words (or its shell line) and a newline to stdout.
	Exec func(machine string, req api.ExecRequest) api.ExecResult
	// Refuse, when it gives an error for a request, is answered in its place.
	Refuse func(r *http.Request) *Refusal
	// Slow makes new and started machines answer 202 (starting); they run once waited for - or, with Fail, never
	// come up, and fail with its words instead.
	Slow    bool
	Fail    string
	Account string
	Usage   api.Usage
	// Credit is the account's credit as GET /v1/credit answers it, its entries the newest first and given a page at
	// a time (its Data, Next and Object are the stand-in's own).
	Credit api.Credit
	// Plan is the account's plan as GET /v1/billing/plan answers it; nil, as the stand-in starts: plans are not open,
	// and both of their routes answer 501 not_open (plan.go)
	Plan *api.Plan
	// Invoices are the account's bills as GET /v1/billing/invoices answers them, the newest first: not open while Plan is
	// nil, as the plan's own routes are
	Invoices []api.PlanInvoice
	// Limits is what GET /v1/usage/limits answers; PUT /v1/usage/limits/account sets its account's own limit
	Limits api.UsageLimits
	// Sizes is what GET /v1/sizes answers: the price list of 2026-11-20, a machine's sizes and a deployment's
	Sizes api.SizeList
	// AgentRules is what GET /v1/rules answers: what each product lets agents do, a product the key does not reach named alone
	AgentRules api.Rules
	// Code is what GET /v1/code answers; Repos what a connection reaches; PUT /v1/projects/{id}/code gives a team one; Made
	// each repository POST /v1/code/connections/{id}/repos made, as it was answered, the newest last
	Code  api.Code
	Repos []api.CodeRepo
	Made  []api.RepoMade
	// MachineRepos is what GET /v1/machines/{id}/repositories answers of any machine, and the branches it says are
	// protected; Pulls each pull request asked of POST /v1/machines/{id}/pull-requests, by the machine's id. One of a
	// repository a machine reaches on GitHub opens; on GitLab it answers the push that opens one. MachineRepos says which,
	// as the API does; one it does not name is refused.
	MachineRepos []api.MachineRepository
	Protected    []string
	Pulls        map[string][]api.PullRequestCreate
	// Folders is what GET /v1/folders answers; FolderFiles each folder's files, by "<folder>/<path>", which the routes of
	// a folder's files read and write
	Folders     []api.SharedFolder
	FolderFiles map[string][]byte
	// FolderPage is how many entries a page of a folder's listing holds; all of them for 0
	FolderPage int
	// ConfirmCode, when set, is the code a key with full access needs (X-Confirm-Code), as e-mailed by
	// POST /v1/confirm-codes; unset, none is asked, as on an API that sends no e-mail. ConfirmsSent counts the codes sent.
	ConfirmCode  string
	ConfirmsSent int
	// Metrics is each machine's points, by its id, as GET /v1/machines/{id}/metrics answers them (none when unset).
	Metrics map[string][]api.MetricsPoint
	Regions []api.Region
	Now     func() time.Time
	// A program signing in through the browser: LoginsShut answers that it is not open; Decide says, at each ask for
	// the key (from 1), what the person did - "pending", "approved", "denied" or "expired" (nil: approved at once).
	// An approved sign-in is given the one key that works, under the name it asked for.
	LoginsShut bool
	Decide     func(ask int) string

	// ScreenActions is what POST /v1/machines/{id}/screen/actions was last sent; ScreenAsked what GET .../screen/picture
	// was last asked with.
	ScreenActions api.ScreenActions
	ScreenAsked   url.Values
	// DesktopAsked is whether the last machine made asked for its desktop to be turned on.
	DesktopAsked bool

	// PortsNotOpen refuses opening a port, and making a link to one, as the API does where it is not open:
	// 503 not_open.
	PortsNotOpen bool
	// NoApps answers every machine's apps as a machine with no apps does: 409 no_apps.
	NoApps bool
	// newApps is the AI apps and Ollama turned on for the account's new machines (apps_account.go of the API).
	newApps map[string]bool

	// Models is what GET /v1/models answers - the models of the account's AI keys, and their providers - narrowed to an
	// agent's providers when one is asked for; Agents is the agents of the machines, each with the providers it can use. A
	// model chosen here stands on them as the API's choices do (models.go).
	Models api.ModelList
	Agents []api.Agent
	// Allowed is the lists of the models the organisation's people may use, as its owners and admins keep them through
	// /v1/models/allowed (an organisation's key alone, and an owner's or an admin's); HeldTo is the one that holds the
	// key's own choices, which the models listed, the agents and a choice stand by as the API's do.
	Allowed []api.AllowedModels
	HeldTo  *api.AllowedModels

	// Org, when set, makes the one key that works a key made in an organisation, by its Person: GET /v1/me answers as
	// the API does there, keys and machines made carry who made them, GET /v1/orgs is refused as an organisation's key
	// is, and the audit is read by an owner or an admin alone.
	Org *Org
	// Orgs is what GET /v1/orgs answers a key of a person's own account.
	Orgs []api.Org
	// Audit is the account's events, the newest first, as GET /v1/audit pages them and GET /v1/audit/export gives
	// them whole.
	Audit []api.AuditEvent
	// Notices is the key's person's notices, the newest first, as GET /v1/notices pages them - the unread alone with
	// unread=true - and POST /v1/notices/{id}/read marks one read, keeping the time it was first.
	Notices []api.Notice
	// Databases is the account's databases, the newest first, as GET /v1/databases pages them; SignInEmails is the sign-in
	// e-mails each sent, the newest first, by its id, as GET /v1/databases/{database_id}/signin/emails pages them (databases.go).
	Databases    []api.Database
	SignInEmails map[string][]api.DatabaseSignInEmail
	// A fork for someone, a hand-off and an ask made with a key wait for the OK of the person who made the key first, as the API's do: the
	// dashboard's, signed in, which Approve stands in for. GivesWait makes a hand-off wait for a manager after it, as a
	// team whose rules ask does; else it is carried out then, as an owner's give is. In an organisation a member's
	// fork of their own machine - but a full manager's of its team - is such a request too, answered 202 with nothing
	// made, and after the OK of the person who made the key it waits for a full manager whatever GivesWait says. Rules is each team's rules,
	// by its project (the defaults when not set). The requests asked are kept, the newest last.
	GivesWait bool
	Rules     map[string]api.TeamRules
	Asks      []api.Request
	// Types is each team's machine types, by its project, as GET /v1/projects/{id}/types lists them: a machine made of
	// one is made as it says. People is the organisation's people a batch of machines may be for (POST
	// /v1/machines/batch), named by @handle, e-mail address or id, each with the teams they are in.
	Types  map[string][]api.MachineType
	People []Person

	mu       sync.Mutex
	srv      *httptest.Server
	ids      int
	calls    int
	machines []*api.Machine // in the order made; lists give the newest first
	backups  []keptBackup   // in the order taken; lists give the newest first
	files    map[string][]byte
	ports    map[string][]api.Port // by machine, lowest first
	apps     map[string][]api.App  // by machine, as the machine says them: made the first time they are asked for
	// the leave to add and remove a machine's AI apps, and what agents added and removed there, by machine (machine_apps.go)
	permissions map[string][]api.MachinePermission
	appChanges  map[string][]api.AppChange
	appPorts    map[string]string // the ports an app opened as it was turned on, by "machine port": the app
	projects    []api.Project
	keys        []api.Key
	secrets     map[string]*keptSecret // by name
	requests    []Request
	kept        map[string]keptAnswer // by Idempotency-Key
	logins      map[string]*login     // by device code

	// the links made and not yet used, by their secrets (transfers.go)
	transfers map[string]keptTransfer
	// the jobs begun, by id, and their ids the newest first (transfers.go)
	jobs     map[string]*keptJob
	jobOrder []string

	terminalQuery   map[string][]string
	terminalResizes []string
	sshSignedFor    string
	chosen          map[string]string // the model chosen, by agent ("*": every agent)

	sandboxes map[string]*keptSandbox // by the sandbox's own machine's id (sandboxes.go)
	databases databaseFake            // a team's databases, shut until a test opens them (databases.go)
	codeRuns  map[string]*api.CodeRun // Code Mode's runs by id, and the order they began in (codemode.go)
	codeOrder []string
}

// keptSecret is a secret as the fake holds it: its value is never in an answer, as the API's is not.
type keptSecret struct {
	value            string
	created, updated time.Time
	outside          *api.Outside // kept outside the machines; nil for an ordinary secret
	every            bool         // on every machine, not only on those that name it
}

// keptBackup is a backup as the fake holds it: what the API shows of it, and the machine's files as they were then, by
// path, which a fork from it starts from.
type keptBackup struct {
	api.Backup
	files map[string][]byte
}

// presets is a part of the API's table of AI keys (GET /v1/secrets/presets), as much of it as the tests ask: a secret
// set under one of these names is kept outside the machines and on every one of them, unless it is said otherwise.
var presets = []api.SecretPreset{
	{Object: "secret_preset", ID: "anthropic", Title: "Anthropic", Names: []string{"ANTHROPIC_API_KEY"}, Hosts: []string{"api.anthropic.com"},
		Headers: []api.HeaderRule{{Name: "x-api-key", Format: "{value}"}, {Name: "authorization", Format: "Bearer {value}"}}, Query: []string{}},
	{Object: "secret_preset", ID: "openai", Title: "OpenAI", Names: []string{"OPENAI_API_KEY"},
		Hosts: []string{"api.openai.com", "us.api.openai.com", "eu.api.openai.com"}, Headers: []api.HeaderRule{{Name: "authorization", Format: "Bearer {value}"}},
		Query: []string{}},
	{Object: "secret_preset", ID: "gemini", Title: "Gemini", Names: []string{"GEMINI_API_KEY", "GOOGLE_API_KEY"}, Hosts: []string{"generativelanguage.googleapis.com"},
		Headers: []api.HeaderRule{{Name: "x-goog-api-key", Format: "{value}"}, {Name: "authorization", Format: "Bearer {value}"}}, Query: []string{"key"}},
	{Object: "secret_preset", ID: "huggingface", Title: "Hugging Face", Names: []string{"HF_TOKEN"}, Hosts: []string{"router.huggingface.co", "huggingface.co"},
		Headers: []api.HeaderRule{{Name: "authorization", Format: "Bearer {value}"}}, Query: []string{}},
}

// presetOutside is how a secret of this name is kept by its preset; nil for a name with none.
func presetOutside(name string) *api.Outside {
	for _, p := range presets {
		if slices.Contains(p.Names, name) {
			id := p.ID
			return &api.Outside{Preset: &id, Hosts: slices.Clone(p.Hosts), Header: p.Headers[0].Name, Format: p.Headers[0].Format,
				Headers: slices.Clone(p.Headers), Query: slices.Clone(p.Query)}
		}
	}
	return nil
}

// reaches says whether a secret on every machine reaches this one, as the API says it: an open machine always, one
// that reaches only its list when the list names one of the secret's hosts, a closed one never.
func reaches(k *keptSecret, m *api.Machine) bool {
	if !k.every || k.outside == nil || m.State == api.StateDeleted {
		return false
	}
	switch m.Network.Internet {
	case "closed":
		return false
	case "allowed":
		for _, h := range k.outside.Hosts {
			for _, a := range m.Network.Allow {
				if a == h || strings.HasPrefix(a, "*.") && (h == a[2:] || strings.HasSuffix(h, a[1:])) {
					return true
				}
			}
		}
		return false
	}
	return true
}

// Org is the organisation a key is made in, and the person who made it, as the API knows them there.
type Org struct {
	ID     string
	Name   string
	Person api.Person
	Role   string
	Teams  []string // the projects of their teams, for a member; nil for any other role
	Limits api.PersonLimits
	Levels map[string]string // their level in each team they manage, by its project
}

type login struct {
	name   string
	scopes []string
	asks   int
	done   bool
}

type keptAnswer struct {
	hash   string
	status int
	body   []byte
}

// New starts a fake API for the test, with one project and the key that works; it stops when the test ends.
func New(t testing.TB) *Server {
	base := time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)
	s := &Server{
		Key:      "ak_live_" + strings.Repeat("abcd", 10),
		Account:  "acc_test",
		Now:      func() time.Time { return base },
		files:    map[string][]byte{},
		secrets:  map[string]*keptSecret{},
		ports:    map[string][]api.Port{},
		apps:     map[string][]api.App{},
		appPorts: map[string]string{},
		// (the leave to add and remove a machine's AI apps, and what agents did with it: machine_apps.go)
		permissions: map[string][]api.MachinePermission{},
		appChanges:  map[string][]api.AppChange{},
		kept:        map[string]keptAnswer{},
		logins:      map[string]*login{},
		chosen:      map[string]string{},
		Models:      defaultModels(),
		Agents:      defaultAgents(),
		Regions:     []api.Region{{ID: "helsinki", City: "Helsinki", Country: "FI"}, {ID: "mumbai", City: "Mumbai", Country: "IN"}},
		Sizes:       defaultSizes(),
		// (a few rules of the API's own tables, and a product not reached)
		AgentRules: api.Rules{Object: "rules", Products: []api.ProductRules{
			{Product: "deploy", Reached: false},
			{Product: "machines", Reached: true, Scopes: []string{"cloud:machines:read", "cloud:machines:write", "cloud:machines:exec"},
				Rules: []api.Rule{
					{ID: "machines.create", Does: "Make a machine, of a size or of a team's machine type.", Scope: "cloud:machines:write",
						Also: []string{"cloud:secrets:write"}, Agents: api.AgentsAlone, Spends: true},
					{ID: "machines.stop", Does: "Stop a machine: an agent only its own sandbox.", Scope: "cloud:machines:write", Agents: api.AgentsAlone,
						DecidedPerCall: true, Undo: &api.RuleUndo{By: "machines.start", Lasts: "while the machine is kept"}},
				}},
			{Product: "codemode", Reached: true, Rules: []api.Rule{
				{ID: "codemode.search", Does: "Find the typed calls a program is written with, by their words.", Agents: api.AgentsAlone}}},
		}},
	}
	s.projects = []api.Project{{ID: s.newID("prj_"), Object: "project", Name: "Default", CreatedAt: base}}
	rate := 600
	s.keys = []api.Key{{ID: "key_00000000000000a1", Object: "key", Name: "laptop", Scopes: []string{api.ScopeAll}, Projects: []string{},
		Shown: "ak_live_abcd…abcd", State: "active", RatePerMinute: &rate, CreatedAt: base}}
	mux := http.NewServeMux()
	for pattern, fn := range map[string]http.HandlerFunc{
		"GET /v1/me":                            s.me,
		"GET /v1/usage":                         s.usage,
		"GET /v1/credit":                        s.credit,
		"POST /v1/credit/purchases":             s.buyCredit,
		"PUT /v1/credit/currency":               s.setCurrency,
		"GET /v1/billing/plan":                  s.plan,
		"PUT /v1/billing/plan/limit":            s.setPlanLimit,
		"GET /v1/billing/invoices":              s.planInvoices,
		"GET /v1/usage/limits":                  s.limits,
		"PUT /v1/usage/limits/account":          s.setAccountLimit,
		"GET /v1/regions":                       s.regions,
		"GET /v1/sizes":                         s.sizes,
		"GET /v1/rules":                         s.agentRules,
		"GET /v1/projects":                      s.listProjects,
		"POST /v1/projects":                     s.createProject,
		"GET /v1/projects/{id}":                 s.getProject,
		"PATCH /v1/projects/{id}":               s.renameProject,
		"DELETE /v1/projects/{id}":              s.deleteProject,
		"GET /v1/keys":                          s.listKeys,
		"POST /v1/keys":                         s.createKey,
		"POST /v1/confirm-codes":                s.sendConfirmCode,
		"DELETE /v1/keys/{id}":                  s.revokeKey,
		"GET /v1/machines":                      s.listMachines,
		"POST /v1/machines":                     s.createMachine,
		"GET /v1/machines/{id}":                 s.getMachine,
		"PATCH /v1/machines/{id}":               s.updateMachine,
		"DELETE /v1/machines/{id}":              s.deleteMachine,
		"POST /v1/machines/{id}/start":          s.move("start"),
		"POST /v1/machines/{id}/pause":          s.move("pause"),
		"POST /v1/machines/{id}/stop":           s.move("stop"),
		"POST /v1/machines/{id}/archive":        s.move("archive"),
		"POST /v1/machines/{id}/restore":        s.move("archive"), // (a machine an agent deleted comes back archived)
		"POST /v1/machines/{id}/fork":           s.forkMachine,
		"POST /v1/machines/{id}/copy":           s.forkMachine, // a fork's route before it was one, kept
		"POST /v1/machines/{id}/fork-for":       s.give(api.RequestFork),
		"POST /v1/machines/{id}/hand-off":       s.give(api.RequestHandOff),
		"POST /v1/machines/{id}/take-back":      s.back(true),
		"POST /v1/machines/{id}/give-back":      s.back(false),
		"GET /v1/requests":                      s.listRequests,
		"POST /v1/requests":                     s.askRequest,
		"DELETE /v1/requests/{id}":              s.takeBack,
		"GET /v1/requests/{id}":                 s.getRequest,
		"POST /v1/requests/{id}/approve":        s.decideRequest,
		"POST /v1/requests/{id}/decline":        s.decideRequest,
		"GET /v1/projects/{id}/rules":           s.teamRules,
		"GET /v1/projects/{id}/types":           s.listTypes,
		"POST /v1/machines/batch":               s.createMachines,
		"POST /v1/machines/{id}/backups":        s.backup,
		"GET /v1/machines/{id}/backups":         s.listMachineBackups,
		"GET /v1/backups":                       s.listBackups,
		"GET /v1/machines/{id}/wait":            s.wait,
		"GET /v1/machines/{id}/metrics":         s.metrics,
		"POST /v1/machines/{id}/exec":           s.exec,
		"GET /v1/machines/{id}/screen/picture":  s.screenPicture,
		"POST /v1/machines/{id}/screen/actions": s.screenActions,
		"POST /v1/ssh/certificates":             s.sshCertificate,
		"GET /v1/machines/{id}/terminal":        s.terminal,
		"GET /v1/machines/{id}/files":           s.readFile,
		"PUT /v1/machines/{id}/files":           s.writeFile,
		"POST /v1/machines/{id}/transfers":      s.makeTransfer,
		"GET /v1/transfers/{secret}":            s.useTransfer,
		"PUT /v1/transfers/{secret}":            s.useTransfer,
		"GET /v1/secrets":                       s.listSecrets,
		"GET /v1/secrets/presets":               s.listPresets,
		"PUT /v1/secrets/{name}":                s.setSecret,
		"DELETE /v1/secrets/{name}":             s.deleteSecret,

		"GET /v1/machines/{id}/repositories":   s.machineRepos,
		"POST /v1/machines/{id}/pull-requests": s.openPull,

		"GET /v1/code":                         s.code,
		"GET /v1/code/connections/{id}/repos":  s.codeRepos,
		"POST /v1/code/connections/{id}/repos": s.makeRepo,
		"GET /v1/projects/{id}/code":           s.teamCode,
		"PUT /v1/projects/{id}/code":           s.grantCode,

		"GET /v1/folders":               s.listFolders,
		"GET /v1/folders/{id}/list":     s.listFolder,
		"GET /v1/folders/{id}/files":    s.getFolderFile,
		"PUT /v1/folders/{id}/files":    s.putFolderFile,
		"DELETE /v1/folders/{id}/files": s.deleteFolderFile,
		"POST /v1/folders/{id}/move":    s.moveFolderItem,

		"GET /v1/machines/{id}/ports":              s.listPorts,
		"POST /v1/machines/{id}/ports":             s.openPort,
		"DELETE /v1/machines/{id}/ports/{port}":    s.closePort,
		"POST /v1/machines/{id}/ports/{port}/link": s.linkPort,

		"GET /v1/apps":                                     s.listAccountApps,
		"POST /v1/apps/{app}/on":                           s.setAccountApp(true),
		"POST /v1/apps/{app}/off":                          s.setAccountApp(false),
		"GET /v1/machines/{id}/apps":                       s.listApps,
		"POST /v1/machines/{id}/apps/{app}/on":             s.turnApp("on"),
		"POST /v1/machines/{id}/apps/{app}/off":            s.turnApp("off"),
		"POST /v1/machines/{id}/apps/{app}/link":           s.turnApp("link"),
		"POST /v1/machines/{id}/apps/{app}/show":           s.turnApp("show"),
		"GET /v1/machines/{id}/permissions":                s.listMachinePermissions,
		"PUT /v1/machines/{id}/permissions/{holder}":       s.giveMachinePermission,
		"DELETE /v1/machines/{id}/permissions/{holder}":    s.takeMachinePermission,
		"GET /v1/machines/{id}/app-changes":                s.listAppChanges,
		"POST /v1/machines/{id}/app-changes/{change}/undo": s.undoAppChange,

		"POST /v1/login/devices":       s.startLogin,
		"POST /v1/login/devices/token": s.loginToken,

		"GET /v1/models":                               s.listModels,
		"GET /v1/agents":                               s.listAgents,
		"PUT /v1/agents/model":                         s.chooseModel(true),
		"DELETE /v1/agents/model":                      s.clearModel(true),
		"PUT /v1/agents/{agent}/model":                 s.chooseModel(false),
		"DELETE /v1/agents/{agent}/model":              s.clearModel(false),
		"GET /v1/models/allowed":                       s.listAllowed,
		"PUT /v1/models/allowed/organisation":          s.setAllowed,
		"DELETE /v1/models/allowed/organisation":       s.clearAllowed,
		"PUT /v1/models/allowed/teams/{project_id}":    s.setAllowed,
		"DELETE /v1/models/allowed/teams/{project_id}": s.clearAllowed,
		"PUT /v1/models/allowed/roles/{role}":          s.setAllowed,
		"DELETE /v1/models/allowed/roles/{role}":       s.clearAllowed,
		"PUT /v1/models/allowed/people/{person_id}":    s.setAllowed,
		"DELETE /v1/models/allowed/people/{person_id}": s.clearAllowed,

		"GET /v1/orgs":         s.listOrgs,
		"GET /v1/audit":        s.listAudit,
		"GET /v1/audit/export": s.exportAudit,

		"GET /v1/notices":            s.listNotices,
		"POST /v1/notices/{id}/read": s.readNotice,
	} {
		mux.HandleFunc(pattern, fn)
	}
	// a machine's jobs (transfers.go)
	for pattern, fn := range map[string]http.HandlerFunc{
		"POST /v1/machines/{id}/jobs":            s.startJob,
		"GET /v1/machines/{id}/jobs":             s.listJobs,
		"GET /v1/machines/{id}/jobs/{job}":       s.getJob,
		"POST /v1/machines/{id}/jobs/{job}/stop": s.stopJob,
	} {
		mux.HandleFunc(pattern, fn)
	}
	s.deployRoutes(mux)
	s.configRoutes(mux)
	s.domainRoutes(mux)
	s.tcpRoutes(mux)
	s.ciRoutes(mux)
	s.cdRoutes(mux)
	s.deploySettingsRoutes(mux)
	s.sandboxRoutes(mux)
	s.codeModeRoutes(mux)
	s.databaseRoutes(mux)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such route"})
	})
	s.srv = httptest.NewServer(s.front(mux))
	s.URL = s.srv.URL
	t.Cleanup(s.srv.Close)
	return s
}

// Requests is every request received, in order.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

// Last is the last request received for this method and path, and whether there was one.
func (s *Server) Last(method, path string) (Request, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.requests) - 1; i >= 0; i-- {
		if r := s.requests[i]; r.Method == method && r.Path == path {
			return r, true
		}
	}
	return Request{}, false
}

// Project is the first project's id.
func (s *Server) Project() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.projects[0].ID
}

// AddMachine makes a machine of this name and state directly, as if made before.
func (s *Server) AddMachine(name, state string) api.Machine {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.newMachine(name, s.projects[0].ID, nil)
	m.State = state
	return *m
}

// Machine is the machine as the fake holds it now, and whether it holds it.
func (s *Server) Machine(id string) (api.Machine, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m := s.find(id); m != nil {
		return *m, true
	}
	return api.Machine{}, false
}

// SetPauseReason says why a machine is paused, as the API says it while a limit holds it so: for the tests alone.
func (s *Server) SetPauseReason(machine string, r *api.PauseReason) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m := s.find(machine); m != nil {
		m.PauseReason = r
	}
}

// SetHeldBy says whose a machine is, as an organisation's machine list would: for the tests alone.
func (s *Server) SetHeldBy(machine string, h *api.HeldBy) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m := s.find(machine); m != nil {
		m.HeldBy = h
	}
}

// Secret is the value a secret was set to, and whether it is set: what reached the API, for the tests alone.
func (s *Server) Secret(name string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if k, ok := s.secrets[name]; ok {
		return k.value, true
	}
	return "", false
}

// File is a file in a machine, and whether there is one.
func (s *Server) File(machine, path string) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.files[machine+" "+path]
	return b, ok
}

// SetFile puts a file in a machine.
func (s *Server) SetFile(machine, path string, content []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[machine+" "+path] = content
}

// Ports is a machine's open ports as the fake holds them now, lowest first.
func (s *Server) Ports(machine string) []api.Port {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.ports[machine])
}

type ctxKey struct{}

// front records the request, gives it an id, checks the key and the Refuse hook, as the API's front does.
func (s *Server) front(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		s.mu.Lock()
		s.calls++
		id := "req_" + strconv.Itoa(s.calls)
		s.requests = append(s.requests, Request{Method: r.Method, Path: r.URL.Path, Escaped: r.URL.EscapedPath(), Query: r.URL.Query(), Header: r.Header.Clone(), Body: body})
		hook := s.Refuse
		s.mu.Unlock()
		w.Header().Set("X-Request-Id", id)
		// a program signing in has no key yet, a link needs none, and a runner's computer's link has its runner's token
		open := r.Method == http.MethodPost && (r.URL.Path == "/v1/login/devices" || r.URL.Path == "/v1/login/devices/token") ||
			strings.HasPrefix(r.URL.Path, "/v1/transfers/") || r.URL.Path == "/v1/ci/runners/link" ||
			r.Method == http.MethodPost && r.URL.Path == "/v1/ci/runners/claim"
		if !open && r.Header.Get("Authorization") != "Bearer "+s.Key {
			refuse(w, r, Refusal{Status: 401, Code: "unauthorized", Detail: "this key is not known"})
			return
		}
		if hook != nil {
			if rf := hook(r); rf != nil {
				refuse(w, r, *rf)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		next.ServeHTTP(w, r)
	})
}

var titles = map[string]string{"invalid_request": "The request is not right", "unauthorized": "No key, or a key that does not work",
	"forbidden": "This key may not do that", "not_found": "Not found", "conflict": "Not possible in the state it is in",
	"project_not_empty": "The project still holds machines or deployments", "rate_limited": "Too many calls just now",
	"limit_reached": "A limit is reached", "unavailable": "Not available just now", "timeout": "Not in time", "internal": "Something went wrong on our side",
	"confirm_required": "A confirm code is needed", "confirm_wrong": "The confirm code is not right",
	"not_open": "Not available", "login_denied": "The sign-in was refused", "login_expired": "The sign-in's code is no longer good"}

func refuse(w http.ResponseWriter, _ *http.Request, rf Refusal) {
	h := w.Header()
	h.Set("Content-Type", "application/problem+json")
	if rf.RetryAfter > 0 {
		h.Set("Retry-After", strconv.Itoa(rf.RetryAfter))
	}
	w.WriteHeader(rf.Status)
	p := map[string]any{"type": "https://docs.wheelmachine.ai/errors/" + rf.Code, "title": titles[rf.Code], "status": rf.Status,
		"detail": rf.Detail, "code": rf.Code, "request_id": h.Get("X-Request-Id")}
	if rf.RetryAfter > 0 {
		p["retry_after_s"] = rf.RetryAfter
	}
	if rf.Confirm != nil {
		p["confirm"] = rf.Confirm
	}
	_ = json.NewEncoder(w).Encode(p)
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// decode reads a request's JSON as the API does: no field it does not know, an empty body allowed when `optional`.
func decode(w http.ResponseWriter, r *http.Request, v any, optional bool) bool {
	raw, _ := io.ReadAll(r.Body)
	if len(bytes.TrimSpace(raw)) == 0 {
		if optional {
			return true
		}
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "this needs a JSON body"})
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "the body is not right: " + err.Error()})
		return false
	}
	return true
}

// once answers a call that makes something: the first answer again for an Idempotency-Key used before with the
// same request, an error for one used with another.
func (s *Server) once(w http.ResponseWriter, r *http.Request, body []byte, answer func() (int, any, *Refusal)) {
	key := r.Header.Get("Idempotency-Key")
	hash := r.Method + " " + r.URL.Path + "\n" + string(body)
	if key != "" {
		s.mu.Lock()
		kept, ok := s.kept[key]
		s.mu.Unlock()
		if ok {
			if kept.hash != hash {
				refuse(w, r, Refusal{Status: 422, Code: "invalid_request", Detail: "this Idempotency-Key was used with a different request"})
				return
			}
			w.Header().Set("Idempotent-Replayed", "true")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(kept.status)
			_, _ = w.Write(kept.body)
			return
		}
	}
	status, v, rf := answer()
	if rf != nil {
		refuse(w, r, *rf)
		return
	}
	out, _ := json.Marshal(v)
	out = append(out, '\n')
	if key != "" {
		s.mu.Lock()
		s.kept[key] = keptAnswer{hash: hash, status: status, body: out}
		s.mu.Unlock()
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(out)
}

func (s *Server) newID(prefix string) string {
	s.ids++
	if prefix == "key_" {
		return fmt.Sprintf("key_%016x", s.ids)
	}
	return prefix + fmt.Sprintf("%026d", s.ids)
}

func (s *Server) newMachine(name, project string, labels map[string]string) *api.Machine {
	if labels == nil {
		labels = map[string]string{}
	}
	after, cpus, memory := 1800, 2, 4.0
	m := &api.Machine{ID: s.newID("m_"), Object: "machine", Name: name, Project: project, MadeBy: s.madeBy(), HeldBy: s.heldBy(),
		State: api.StateRunning,
		Size:  &api.Size{CPUs: 2, MemoryGB: 4, DiskGB: 32}, Location: &api.Location{City: "Helsinki", Country: "FI"},
		CPUs: &cpus, MemoryGB: &memory, SleepWhenIdle: true, IdleAfterS: &after, Labels: labels, FilesSealed: true,
		Network: api.Network{Internet: "open", Allow: []string{}}, CreatedAt: s.Now().UTC()}
	s.machines = append(s.machines, m)
	return m
}

func (s *Server) find(id string) *api.Machine {
	for _, m := range s.machines {
		if m.ID == id {
			return m
		}
	}
	return nil
}

// machine is the route's machine, or an error answered.
func (s *Server) machine(w http.ResponseWriter, r *http.Request) *api.Machine {
	s.mu.Lock()
	m := s.find(r.PathValue("id"))
	s.mu.Unlock()
	if m == nil {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such machine"})
	}
	return m
}

func (s *Server) view(m *api.Machine) api.Machine {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.copyOf(m)
}

// copyOf is a machine as answered, sharing nothing with the one kept, with the AI keys that reach it: the lock held.
func (s *Server) copyOf(m *api.Machine) api.Machine {
	out := *m
	out.Labels = maps.Clone(m.Labels)
	out.Secrets = append([]string{}, m.Secrets...)
	out.AIKeys = []string{}
	for _, name := range slices.Sorted(maps.Keys(s.secrets)) {
		if reaches(s.secrets[name], m) {
			out.AIKeys = append(out.AIKeys, name)
		}
	}
	return out
}

// secretNames checks the secrets a machine is to get, as the API does: each set already; nil when none are asked for.
// checkPolicy and normPolicy stand in for the API's own reading of a policy: a known word, allow only for "allowed",
// and the list always present.
func checkPolicy(n *api.Network) *Refusal {
	if n == nil {
		return nil
	}
	switch n.Internet {
	case "open", "closed", "allowed":
	default:
		return &Refusal{Status: 400, Code: "invalid_request", Detail: `network.internet is "open", "closed" or "allowed"`}
	}
	if n.Internet != "allowed" && len(n.Allow) > 0 {
		return &Refusal{Status: 400, Code: "invalid_request", Detail: `network.allow is only for "allowed"`}
	}
	return nil
}

func normPolicy(n api.Network) api.Network {
	if n.Allow == nil {
		n.Allow = []string{}
	}
	return n
}

func (s *Server) secretNames(asked []string) ([]string, *Refusal) {
	names := slices.Clone(asked)
	slices.Sort(names)
	names = slices.Compact(names)
	for _, n := range names {
		if _, ok := s.secrets[n]; !ok {
			return nil, &Refusal{Status: 400, Code: "invalid_request", Detail: fmt.Sprintf("no secret %s: set it first (PUT /v1/secrets/%s)", n, n)}
		}
	}
	return names, nil
}

func page(w http.ResponseWriter, r *http.Request) (int, bool) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "limit is between 1 and 200"})
			return 0, false
		}
		limit = n
	}
	return limit, true
}

// me answers who is calling as the API does: in a person's own account they are its owner, with no teams and no limits
// of their own; in an organisation, the person who made the key, with their role, teams and limits there.
func (s *Server) me(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	k, org, plan := s.keys[0], s.Org, s.Plan
	s.mu.Unlock()
	standing := map[string]any{"can_spend": true, "balance_usd": 10.5, "credit_usd": s.Credit.BalanceUSD}
	if cur := s.Credit.Currency; cur != "" {
		// as the API since accounts had currencies: the amounts in the account's, with dollars beside them
		standing["currency"], standing["balance"], standing["credit"] = cur, 10.5, s.Credit.Balance
	}
	out := map[string]any{"object": "me", "account": map[string]string{"id": s.Account, "kind": "person", "name": "Test Person"},
		"person": api.Person{ID: s.Account, Name: "Test Person"}, "role": api.RoleOwner, "teams": nil, "limits": nil, "scopes": k.Scopes,
		"key": k, "standing": standing}
	if org != nil {
		out["account"] = map[string]string{"id": org.ID, "kind": "org", "name": org.Name}
		out["person"], out["role"], out["teams"], out["limits"] = org.Person, org.Role, org.Teams, org.Limits
		out["levels"] = org.Levels
	}
	if plan != nil {
		// once plans are open, the account's plan in short: null for an account with none
		out["plan"] = planBrief(plan)
	}
	reply(w, 200, out)
}

// madeBy is who what is made now is said to be made by: in an organisation, the person behind the key; nobody in a
// person's own account. The lock held.
func (s *Server) madeBy() *string {
	if s.Org == nil {
		return nil
	}
	id := s.Org.Person.ID
	return &id
}

// heldBy is whose what is made now is said to be: in an organisation, the person behind the key, with their role there;
// nobody in a person's own account. The lock held.
func (s *Server) heldBy() *api.HeldBy {
	if s.Org == nil {
		return nil
	}
	role := s.Org.Role
	return &api.HeldBy{ID: s.Org.Person.ID, Name: s.Org.Person.Name, Role: &role}
}

func (s *Server) usage(w http.ResponseWriter, r *http.Request) {
	month := r.URL.Query().Get("month")
	if month == "" {
		month = s.Now().UTC().Format("2006-01")
	} else if _, err := time.Parse("2006-01", month); err != nil {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "month is YYYY-MM"})
		return
	}
	u := s.Usage
	u.Object, u.Month = "usage", month
	if u.Machines == nil {
		u.Machines = []api.UsageLine{}
	}
	if u.Deployments == nil {
		u.Deployments = []api.DeploymentUsageLine{}
	}
	reply(w, 200, u)
}

// buyCredit starts a checkout to buy credit, as the API does: one of the amounts the credit says, in the account's
// currency - `amount`, or `amount_usd` in an account counted in dollars - or, where the credit offers the other amount
// (Credit.Buy.Other), any whole amount within it, on its price so many times; while buying is open (Credit.Buy);
// refused as not open otherwise.
func (s *Server) buyCredit(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Amount    *int64 `json:"amount"`
		AmountUSD *int64 `json:"amount_usd"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "the body is not JSON"})
		return
	}
	s.mu.Lock()
	add := s.Credit.Buy
	account, cur := s.Account, or(s.Credit.Currency, api.CurrencyUSD)
	s.mu.Unlock()
	if !add.Open || add.Paddle == nil {
		refuse(w, r, Refusal{Status: 501, Code: "not_open", Detail: "buying credit is not open yet"})
		return
	}
	amounts := add.Amounts
	if amounts == nil {
		amounts = add.AmountsUSD
	}
	asked := body.Amount
	if asked == nil && body.AmountUSD != nil {
		if cur != api.CurrencyUSD {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "this account is counted in another currency: send amount"})
			return
		}
		asked = body.AmountUSD
	}
	other := add.Other
	if asked == nil || !slices.Contains(amounts, *asked) && (other == nil || *asked < other.Min || *asked > other.Max) {
		detail := "amount is 10, 25, 50 or 100"
		if other != nil {
			detail = fmt.Sprintf("amount is a whole number from %d to %d", other.Min, other.Max)
		}
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: detail})
		return
	}
	var t api.CreditPurchase
	t.Object, t.ID, t.Account, t.Currency, t.Amount, t.CreatedAt = "credit_purchase", "cp_01jb2xk3n4p5q6r7s8t9v0w1x2", account, cur, float64(*asked),
		time.Now().UTC()
	t.AmountUSD = t.Amount
	t.Checkout.Provider, t.Checkout.Environment, t.Checkout.ClientToken, t.Checkout.Currency = "paddle", add.Paddle.Environment, add.Paddle.ClientToken, cur
	// as the API: no payment until Paddle's checkout makes one, and the price of each amount for it to move between -
	// one of the four's once, or the other amount's so many times
	t.Checkout.Quantity, t.Checkout.Other = 1, other
	for _, n := range amounts {
		price := fmt.Sprintf("pri_01jb2xq4c6d8e1f3g5h7j9k%03d", n)
		t.Checkout.Prices = append(t.Checkout.Prices, api.CreditPrice{Amount: float64(n), AmountUSD: float64(n), PriceID: price})
		if n == *asked {
			t.Checkout.PriceID = price
		}
	}
	if t.Checkout.PriceID == "" {
		t.Checkout.PriceID, t.Checkout.Quantity = other.PriceID, *asked
	}
	t.Checkout.CustomData = map[string]string{"wheelmachine_account": account, "wheelmachine_purchase": t.ID}
	t.Checkout.URL = "https://app.wheelmachine.ai/billing?purchase=" + t.ID
	reply(w, 201, t)
}

// setCurrency changes the currency the credit is counted in, as the API does until the account's first purchase
// (Credit.CurrencyFixed: refused once it is fixed). The stand-in keeps the amounts as they are.
func (s *Server) setCurrency(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Currency string `json:"currency"`
	}
	if !decode(w, r, &body, false) {
		return
	}
	if body.Currency != api.CurrencyUSD && body.Currency != api.CurrencyGBP && body.Currency != api.CurrencyEUR {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "say currency: USD, GBP or EUR"})
		return
	}
	s.mu.Lock()
	if s.Credit.CurrencyFixed {
		s.mu.Unlock()
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "this account's currency is fixed: Wheelmachine's support can change it if it was set wrongly"})
		return
	}
	if s.Credit.Currency == "" {
		s.Credit.Balance = s.Credit.BalanceUSD
	}
	s.Credit.Currency = body.Currency
	out := s.Credit
	s.mu.Unlock()
	out.Object, out.Data, out.Next = "credit", []api.CreditEntry{}, nil
	if out.Account == "" {
		out.Account = s.Account
	}
	reply(w, 200, out)
}

// credit answers the credit a page at a time, as the API does: `after` is the place in its entries the page before
// ended at.
func (s *Server) credit(w http.ResponseWriter, r *http.Request) {
	limit, ok := page(w, r)
	if !ok {
		return
	}
	s.mu.Lock()
	out := s.Credit
	entries := append([]api.CreditEntry{}, s.Credit.Data...)
	s.mu.Unlock()
	from := 0
	if after := r.URL.Query().Get("after"); after != "" {
		n, err := strconv.Atoi(after)
		if err != nil || n < 1 || n > len(entries) {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "after is the `next` of the page before"})
			return
		}
		from = n
	}
	to := min(from+limit, len(entries))
	out.Object, out.Data, out.Next = "credit", entries[from:to], nil
	if out.Account == "" {
		out.Account = s.Account
	}
	if to < len(entries) {
		next := strconv.Itoa(to)
		out.Next = &next
	}
	reply(w, 200, out)
}

func (s *Server) limits(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reply(w, 200, s.limitsNow())
}

// What the limits answer says: those set, with the month's start, as the API counts it.
func (s *Server) limitsNow() api.UsageLimits {
	l := s.Limits
	now := s.Now().UTC()
	l.Object, l.Month = "usage_limits", now.Format("2006-01")
	l.ResetsAt = time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	for _, list := range []*[]int{&l.AlertPercents} {
		if *list == nil {
			*list = []int{50, 75, 90, 100}
		}
	}
	if l.Teams == nil {
		l.Teams = []api.TeamLimit{}
	}
	if l.People == nil {
		l.People = []api.PersonLimit{}
	}
	if l.Yours == nil {
		l.Yours = []api.LimitNear{}
	}
	if l.Passed == nil {
		l.Passed = []api.LimitPassed{}
	}
	return l
}

// setAccountLimit sets the account's own limit for the month, as the API does: `month_cap`, in the account's currency -
// or `month_cap_usd`, in an account counted in dollars alone.
func (s *Server) setAccountLimit(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MonthCap    *float64 `json:"month_cap"`
		MonthCapUSD *float64 `json:"month_cap_usd"`
	}
	raw, _ := io.ReadAll(r.Body)
	local, old := bytes.Contains(raw, []byte(`"month_cap"`)), bytes.Contains(raw, []byte(`"month_cap_usd"`))
	if !local && !old {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "say month_cap: an amount a month, or null for no limit of the account's own"})
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	if !decode(w, r, &body, false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := or(s.Limits.Currency, api.CurrencyUSD)
	amount := body.MonthCap
	if !local {
		if cur != api.CurrencyUSD {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "this account is counted in another currency: set month_cap"})
			return
		}
		amount = body.MonthCapUSD
	}
	s.Limits.Currency, s.Limits.Account.Currency = cur, cur
	s.Limits.Account.MonthCap, s.Limits.Account.MonthCapUSD = amount, amount
	s.Limits.Account.InForceAmount, s.Limits.Account.InForceUSD, s.Limits.Account.Limited = amount, amount, amount != nil
	s.Limits.Account.InForce = ""
	if amount != nil {
		s.Limits.Account.InForce = "account"
	}
	reply(w, 200, s.limitsNow())
}

func (s *Server) regions(w http.ResponseWriter, _ *http.Request) {
	reply(w, 200, map[string]any{"object": "list", "data": s.Regions})
}

func (s *Server) sizes(w http.ResponseWriter, _ *http.Request) { reply(w, 200, s.Sizes) }

func (s *Server) agentRules(w http.ResponseWriter, _ *http.Request) { reply(w, 200, s.AgentRules) }

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	limit, ok := page(w, r)
	if !ok {
		return
	}
	after := r.URL.Query().Get("after")
	s.mu.Lock()
	var rows []api.Project
	for _, p := range s.projects {
		if after == "" || p.ID > after {
			rows = append(rows, p)
		}
	}
	s.mu.Unlock()
	out := map[string]any{"object": "list", "data": []api.Project{}, "next": nil}
	if len(rows) > limit {
		out["next"] = rows[limit-1].ID
		rows = rows[:limit]
	}
	if rows != nil {
		out["data"] = rows
	}
	reply(w, 200, out)
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	s.once(w, r, body, func() (int, any, *Refusal) {
		if strings.TrimSpace(in.Name) == "" {
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "a project needs a name"}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		p := api.Project{ID: s.newID("prj_"), Object: "project", Name: in.Name, CreatedAt: s.Now().UTC()}
		s.projects = append(s.projects, p)
		w.Header().Set("Location", "/v1/projects/"+p.ID)
		return 201, p, nil
	})
}

func (s *Server) projectAt(id string) int {
	return slices.IndexFunc(s.projects, func(p api.Project) bool { return p.ID == id })
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	i := s.projectAt(r.PathValue("id"))
	var p api.Project
	if i >= 0 {
		p = s.projects[i]
	}
	s.mu.Unlock()
	if i < 0 {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such project"})
		return
	}
	reply(w, 200, p)
}

func (s *Server) renameProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	s.mu.Lock()
	i := s.projectAt(r.PathValue("id"))
	var p api.Project
	if i >= 0 {
		s.projects[i].Name = in.Name
		p = s.projects[i]
	}
	s.mu.Unlock()
	if i < 0 {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such project"})
		return
	}
	reply(w, 200, p)
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	i := s.projectAt(id)
	busy := slices.ContainsFunc(s.machines, func(m *api.Machine) bool { return m.Project == id })
	if i >= 0 && !busy {
		s.projects = slices.Delete(s.projects, i, i+1)
	}
	s.mu.Unlock()
	switch {
	case i < 0:
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such project"})
	case busy:
		refuse(w, r, Refusal{Status: 409, Code: "project_not_empty", Detail: "delete its machines first"})
	default:
		w.WriteHeader(204)
	}
}

func (s *Server) listKeys(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	keys := slices.Clone(s.keys)
	s.mu.Unlock()
	reply(w, 200, map[string]any{"object": "list", "data": keys})
}

func (s *Server) createKey(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	var in struct {
		Name          string   `json:"name"`
		Scopes        []string `json:"scopes"`
		Projects      []string `json:"projects"`
		ExpiresAt     *string  `json:"expires_at"`
		RatePerMinute *int     `json:"rate_per_minute"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	step := ""
	switch {
	case slices.Contains(in.Scopes, api.ScopeAll):
		step = "full_access_key"
	case slices.Contains(in.Scopes, "cloud:keys:write"):
		step = "key_making_key"
	case slices.Contains(in.Scopes, "cloud:secrets:write"):
		step = "secrets_key"
	}
	if s.ConfirmCode != "" && step != "" {
		ask := &api.ConfirmAsk{Step: step, Account: s.Account}
		switch got := r.Header.Get("X-Confirm-Code"); {
		case got == "":
			refuse(w, r, Refusal{Status: 403, Code: "confirm_required", Detail: "this needs a code we e-mail you", Confirm: ask})
			return
		case got != s.ConfirmCode:
			refuse(w, r, Refusal{Status: 403, Code: "confirm_wrong", Detail: "that code is not right: 4 tries left", Confirm: ask})
			return
		}
	}
	s.once(w, r, body, func() (int, any, *Refusal) {
		if in.Name == "" || len(in.Scopes) == 0 {
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "a key needs a name and its scopes"}
		}
		for _, sc := range in.Scopes {
			if !slices.Contains(api.Scopes, sc) {
				return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: fmt.Sprintf("no scope %q", sc)}
			}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		k := api.Key{ID: s.newID("key_"), Object: "key", Name: in.Name, Scopes: in.Scopes, Projects: in.Projects, State: "active",
			RatePerMinute: in.RatePerMinute, CreatedAt: s.Now().UTC(), MadeBy: s.madeBy()}
		if k.Projects == nil {
			k.Projects = []string{}
		}
		if in.ExpiresAt != nil {
			t, err := time.Parse(time.RFC3339, *in.ExpiresAt)
			if err != nil {
				return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "expires_at is a time like 2026-12-31T23:59:59Z"}
			}
			k.ExpiresAt = &t
		}
		secret := "ak_live_" + strings.Repeat("z", 36) + fmt.Sprintf("%04d", s.ids)
		k.Shown = secret[:12] + "…" + secret[len(secret)-4:]
		s.keys = append(s.keys, k)
		w.Header().Set("Location", "/v1/keys/"+k.ID)
		return 201, api.KeyCreated{Key: k, Secret: secret}, nil
	})
}

// A confirm code "e-mailed" for a risky step: the one ConfirmCode says, to the account's address.
func (s *Server) sendConfirmCode(w http.ResponseWriter, r *http.Request) {
	var in api.ConfirmAsk
	if !decode(w, r, &in, false) {
		return
	}
	if in.Step != "full_access_key" && in.Step != "key_making_key" && in.Step != "secrets_key" && in.Step != "autoscale_on" {
		refuse(w, r, Refusal{Status: 403, Code: "forbidden", Detail: "this is done signed in to the dashboard, never with a key"})
		return
	}
	s.mu.Lock()
	s.ConfirmsSent++
	s.mu.Unlock()
	reply(w, 201, api.ConfirmCodeSent{Object: "confirm_code", ConfirmAsk: api.ConfirmAsk{Step: in.Step, Account: or(in.Account, s.Account)},
		ExpiresAt: s.Now().UTC().Add(10 * time.Minute), SentTo: "a…@example.com"})
}

func (s *Server) revokeKey(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	i := slices.IndexFunc(s.keys, func(k api.Key) bool { return k.ID == r.PathValue("id") })
	if i >= 0 {
		s.keys = slices.Delete(s.keys, i, i+1)
	}
	s.mu.Unlock()
	if i < 0 {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such key"})
		return
	}
	w.WriteHeader(204)
}

func (s *Server) listMachines(w http.ResponseWriter, r *http.Request) {
	limit, ok := page(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	state, project, after := q.Get("state"), q.Get("project"), q.Get("after")
	if state != "" && !slices.Contains(api.States, state) {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: fmt.Sprintf("no state %q", state)})
		return
	}
	want := map[string]string{}
	for _, l := range q["label"] {
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "a label is asked for as name=value"})
			return
		}
		want[k] = v
	}
	s.mu.Lock()
	var rows []api.Machine
	for i := len(s.machines) - 1; i >= 0; i-- {
		m := s.machines[i]
		if after != "" && m.ID >= after || state != "" && m.State != state || project != "" && m.Project != project {
			continue
		}
		match := true
		for k, v := range want {
			if m.Labels[k] != v {
				match = false
			}
		}
		if match {
			rows = append(rows, s.copyOf(m))
		}
	}
	s.mu.Unlock()
	out := map[string]any{"object": "list", "data": []api.Machine{}, "next": nil}
	if len(rows) > limit {
		out["next"] = rows[limit-1].ID
		rows = rows[:limit]
	}
	if rows != nil {
		out["data"] = rows
	}
	reply(w, 200, out)
}

func waitOK(w http.ResponseWriter, r *http.Request, v *float64) bool {
	if v != nil && (*v < 0 || *v > 600) {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "wait_s is between 0 and 600"})
		return false
	}
	return true
}

func (s *Server) createMachine(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	var in struct {
		Name       string            `json:"name"`
		Project    string            `json:"project"`
		Region     string            `json:"region"`
		Labels     map[string]string `json:"labels"`
		WaitS      *float64          `json:"wait_s"`
		SleepIdle  *bool             `json:"sleep_when_idle"`
		IdleAfterS *int              `json:"idle_after_s"`
		CPUs       *int              `json:"cpus"`
		Size       *string           `json:"size"`
		Secrets    []string          `json:"secrets"`
		Network    *api.Network      `json:"network"`
		PutAwayS   *int              `json:"put_away_after_s"`
		Type       string            `json:"type"`
		Desktop    bool              `json:"desktop"`
		Root       bool              `json:"root"`
	}
	if !decode(w, r, &in, true) || !waitOK(w, r, in.WaitS) {
		return
	}
	s.once(w, r, body, func() (int, any, *Refusal) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.DesktopAsked = in.Desktop
		if in.Type != "" {
			if in.CPUs != nil || in.Size != nil || in.Network != nil || in.SleepIdle != nil || in.IdleAfterS != nil || in.PutAwayS != nil || in.Desktop {
				return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "a machine made from a type is made as the type says"}
			}
			project := s.projects[0].ID
			if in.Project != "" {
				project = in.Project
			}
			k, rf := s.typeIn(project, in.Type)
			if rf != nil {
				return 0, nil, rf
			}
			m := s.ofType(k, or(in.Name, k.Name), in.Labels, s.heldBy())
			m.Root = in.Root // (no type says it: asked beside one, as the API takes it)
			w.Header().Set("Location", "/v1/machines/"+m.ID)
			return 201, s.copyOf(m), nil
		}
		secrets, rf := s.secretNames(in.Secrets)
		if rf != nil {
			return 0, nil, rf
		}
		project := s.projects[0].ID
		if in.Project != "" {
			if s.projectAt(in.Project) < 0 {
				return 0, nil, &Refusal{Status: 404, Code: "not_found", Detail: "no such project"}
			}
			project = in.Project
		}
		if in.Region != "" && !slices.ContainsFunc(s.Regions, func(g api.Region) bool { return g.ID == in.Region }) {
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: fmt.Sprintf("no region %q; GET /v1/regions lists them", in.Region)}
		}
		if len(in.Labels) > 32 {
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "a machine holds at most 32 labels"}
		}
		if in.IdleAfterS != nil && (*in.IdleAfterS < 1800 || *in.IdleAfterS > 86400 || in.SleepIdle != nil && !*in.SleepIdle) {
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "idle_after_s is 1800 to 86400, for a machine that sleeps when idle: a machine sleeps no sooner than 30 minutes idle"}
		}
		if in.CPUs != nil && *in.CPUs == 16 {
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "CPU 16X is not offered yet: choose CPU 1X, 2X, 4X or 8X"}
		}
		if in.CPUs != nil && !slices.Contains([]int{1, 2, 4, 8}, *in.CPUs) {
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "cpus is 1, 2, 4 or 8"}
		}
		// (a size by its ID, as the API takes it: each of Machines' list, its CPUs and memory said as the API says them)
		var sized *fakeSize
		if in.Size != nil {
			got, ok := fakeSizes[*in.Size]
			if !ok || in.CPUs != nil && *in.CPUs != got.cpus {
				return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "size is one of the sizes machines come in, alone"}
			}
			sized = &got
		}
		if rf := checkPolicy(in.Network); rf != nil {
			return 0, nil, rf
		}
		m := s.newMachine(in.Name, project, in.Labels)
		m.Secrets = secrets
		m.Root = in.Root
		if in.Network != nil {
			m.Network = normPolicy(*in.Network)
		}
		if in.CPUs != nil {
			resize(m, *in.CPUs)
		}
		if sized != nil {
			sized.on(m, *in.Size)
		}
		switch {
		case in.SleepIdle != nil && !*in.SleepIdle:
			m.SleepWhenIdle, m.IdleAfterS = false, nil
		case in.IdleAfterS != nil:
			after := *in.IdleAfterS
			m.IdleAfterS = &after
		}
		if in.PutAwayS != nil && *in.PutAwayS > 0 {
			after := *in.PutAwayS
			m.PutAwayAfterS = &after
		}
		w.Header().Set("Location", "/v1/machines/"+m.ID)
		out := s.copyOf(m)
		if s.Slow {
			m.State = api.StateStarting
			out.State = api.StateStarting
			return 202, out, nil
		}
		ready := 12.5
		out.ReadyMS = &ready
		return 201, out, nil
	})
}

// resize gives a machine its CPUs, with 2 GB of memory each.
func resize(m *api.Machine, cpus int) {
	memory := float64(2 * cpus)
	m.CPUs, m.MemoryGB = &cpus, &memory
	m.Size = &api.Size{CPUs: float64(cpus), MemoryGB: memory, DiskGB: 32}
}

// A size of Machines' list, as the API makes a machine at it: its kind, its CPU as a multiple and its memory.
type fakeSize struct {
	kind     string
	cpus     int
	memoryGB float64
}

var fakeSizes = map[string]fakeSize{
	"ultra-1x-2gb": {"ultra", 1, 2}, "ultra-2x-4gb": {"ultra", 2, 4}, "ultra-4x-8gb": {"ultra", 4, 8}, "ultra-8x-16gb": {"ultra", 8, 16},
	"standard-8x-2gb": {"standard", 8, 2}, "standard-8x-4gb": {"standard", 8, 4},
}

// The machine at the size, as the API says it: its CPUs and memory, its size's ID and its kind.
func (f fakeSize) on(m *api.Machine, id string) {
	cpus, memory, kind := f.cpus, f.memoryGB, f.kind
	m.CPUs, m.MemoryGB, m.SizeID, m.Kind = &cpus, &memory, &id, &kind
	m.Size = &api.Size{CPUs: float64(cpus), MemoryGB: memory, DiskGB: 32}
}

func (s *Server) getMachine(w http.ResponseWriter, r *http.Request) {
	if m := s.machine(w, r); m != nil {
		reply(w, 200, s.view(m))
	}
}

func (s *Server) updateMachine(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	var in struct {
		Name    *string            `json:"name"`
		Labels  map[string]*string `json:"labels"`
		Secrets *[]string          `json:"secrets"`
		Network *api.Network       `json:"network"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	if rf := checkPolicy(in.Network); rf != nil {
		refuse(w, r, *rf)
		return
	}
	s.mu.Lock()
	if in.Secrets != nil {
		names, rf := s.secretNames(*in.Secrets)
		if rf != nil {
			s.mu.Unlock()
			refuse(w, r, *rf)
			return
		}
		m.Secrets = names
	}
	if in.Network != nil {
		m.Network = normPolicy(*in.Network)
	}
	if in.Name != nil {
		m.Name = *in.Name
	}
	for k, v := range in.Labels {
		if v == nil {
			delete(m.Labels, k)
		} else {
			m.Labels[k] = *v
		}
	}
	s.mu.Unlock()
	reply(w, 200, s.view(m))
}

func (s *Server) deleteMachine(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	s.mu.Lock()
	s.machines = slices.DeleteFunc(s.machines, func(x *api.Machine) bool { return x == m })
	delete(s.ports, m.ID) // its ports close with it, and its backups go
	s.backups = slices.DeleteFunc(s.backups, func(b keptBackup) bool { return b.Machine == m.ID })
	s.mu.Unlock()
	w.WriteHeader(204)
}

// move is an action that puts a machine in a state.
func (s *Server) move(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m := s.machine(w, r)
		if m == nil {
			return
		}
		var in struct {
			WaitS *float64 `json:"wait_s"`
		}
		if action == "start" && (!decode(w, r, &in, true) || !waitOK(w, r, in.WaitS)) {
			return
		}
		s.mu.Lock()
		status, from := 200, m.State
		switch action {
		case "start":
			m.State = api.StateRunning
			if s.Slow {
				m.State, status = api.StateStarting, 202
			}
		case "pause":
			if from != api.StateRunning && from != api.StatePaused {
				s.mu.Unlock()
				refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "the machine cannot be paused in the state it is in"})
				return
			}
			m.State = api.StatePaused
		case "stop":
			m.State = api.StateStopped
		case "archive":
			m.State = api.StateArchived
		}
		s.mu.Unlock()
		reply(w, status, s.view(m))
	}
}

func (s *Server) forkMachine(w http.ResponseWriter, r *http.Request) {
	src := s.machine(w, r)
	if src == nil {
		return
	}
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	var in struct {
		Name   *string           `json:"name"`
		Labels map[string]string `json:"labels"`
		Backup *string           `json:"backup"`
		CPUs   *int              `json:"cpus"`
		Size   *string           `json:"size"`
		WaitS  *float64          `json:"wait_s"`
	}
	if !decode(w, r, &in, true) || !waitOK(w, r, in.WaitS) {
		return
	}
	if (in.CPUs != nil || in.Size != nil) && in.Backup == nil {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "cpus and size are only for a fork from a backup: a fork of the machine as it is now keeps its size"})
		return
	}
	s.once(w, r, body, func() (int, any, *Refusal) {
		s.mu.Lock()
		defer s.mu.Unlock()
		// from one of its backups, as the API checks it: the backup first, then the size asked of it
		var from *keptBackup
		if in.Backup != nil {
			var rf *Refusal
			if from, rf = s.backupOf(src.ID, *in.Backup); rf != nil {
				return 0, nil, rf
			}
		}
		switch {
		case in.CPUs != nil && *in.CPUs == 16:
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "CPU 16X is not offered yet: choose CPU 2X, 4X or 8X"}
		case in.CPUs != nil && !slices.Contains([]int{2, 4, 8}, *in.CPUs):
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "cpus is 2, 4 or 8"}
		}
		if s.Org != nil && s.Org.Role == api.RoleMember && s.Org.Levels[src.Project] != api.LevelFull {
			return s.askToFork(w, src, from, in.CPUs)
		}
		name, labels := "", maps.Clone(src.Labels)
		if src.Name != "" {
			name = src.Name + "-fork"
		}
		if in.Name != nil {
			name = *in.Name
		}
		if in.Labels != nil {
			labels = in.Labels
		}
		m := s.newMachine(name, src.Project, labels)
		m.Secrets = slices.Clone(src.Secrets)
		// the original's size - or, from a backup, the one asked - and its files as they are now, or as the backup kept them
		switch {
		case in.CPUs != nil:
			resize(m, *in.CPUs)
		case src.CPUs != nil:
			resize(m, *src.CPUs)
		}
		files := s.filesOf(src.ID)
		if from != nil {
			files = from.files
		}
		for path, b := range files {
			s.files[m.ID+" "+path] = b
		}
		w.Header().Set("Location", "/v1/machines/"+m.ID)
		return 201, s.copyOf(m), nil
	})
}

// backupOf is the backup of a machine a fork is asked from - by its id, or its newest for "latest" - or the API's
// refusal. The lock held.
func (s *Server) backupOf(machine, asked string) (*keptBackup, *Refusal) {
	for i := len(s.backups) - 1; i >= 0; i-- {
		if b := &s.backups[i]; b.Machine == machine && (asked == "latest" || b.ID == asked) {
			return b, nil
		}
	}
	if asked == "latest" {
		return nil, &Refusal{Status: 409, Code: "conflict", Detail: "no backup of it yet: back it up first"}
	}
	return nil, &Refusal{Status: 404, Code: "not_found", Detail: "no such backup"}
}

// filesOf is a machine's files as they are now, by path. The lock held.
func (s *Server) filesOf(machine string) map[string][]byte {
	out := map[string][]byte{}
	for k, v := range s.files {
		if id, path, ok := strings.Cut(k, " "); ok && id == machine {
			out[path] = v
		}
	}
	return out
}

// askToFork is a member's fork of a machine they hold, as the API answers it in an organisation: nothing made, but a
// request of theirs to them, 202, waiting first for the OK of the person who made the key as one asked with a key does - and asked again
// while it waits, the one there is, 200. A fork from a backup says which, and the size asked of it. The lock held.
func (s *Server) askToFork(w http.ResponseWriter, src *api.Machine, from *keptBackup, cpus *int) (int, any, *Refusal) {
	me := s.personName()
	for _, q := range s.Asks {
		if q.State == "waiting" && q.Kind == api.RequestFork && q.Holder.ID == me.ID && q.Receiver.ID == me.ID && q.Machine != nil &&
			q.Machine.ID != nil && *q.Machine.ID == src.ID {
			return 200, q, nil
		}
	}
	now, id, team := s.Now().UTC(), src.ID, src.Project
	q := api.Request{ID: s.newID("rq_"), Object: "request", Kind: api.RequestFork, Way: "give", Machine: &api.RequestMachine{ID: &id, Name: src.Name},
		Holder: me, Receiver: me, AskedBy: me, FromTeam: &team, State: "waiting", WaitingOn: &api.WaitingOn{Who: "asker", Name: &me.Name},
		CreatedAt: now, ExpiresAt: now.Add(24 * time.Hour)}
	if from != nil {
		backup := from.ID
		q.Backup = &backup
	}
	if cpus != nil {
		size := *cpus
		q.CPUs = &size
	}
	s.Asks = append(s.Asks, q)
	w.Header().Set("Location", "/v1/requests/"+q.ID)
	return 202, q, nil
}

// give forks a machine for someone, or hands it off, as the API does with a key: it waits for the OK of the person who made the key
// (Approve).
func (s *Server) give(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		src := s.machine(w, r)
		if src == nil {
			return
		}
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		var in api.GiveTo
		if !decode(w, r, &in, false) {
			return
		}
		if in.To == "" {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "No such teammate"})
			return
		}
		s.once(w, r, body, func() (int, any, *Refusal) {
			s.mu.Lock()
			defer s.mu.Unlock()
			now := s.Now().UTC()
			id := src.ID
			asker := s.personName()
			q := api.Request{ID: s.newID("rq_"), Object: "request", Kind: kind, Way: "give", Machine: &api.RequestMachine{ID: &id, Name: src.Name},
				Holder: asker, Receiver: api.PersonName{ID: in.To, Name: in.To}, AskedBy: asker, Why: in.Why, State: "waiting",
				WaitingOn: &api.WaitingOn{Who: "asker", Name: &asker.Name}, CreatedAt: now, ExpiresAt: now.Add(24 * time.Hour)}
			s.Asks = append(s.Asks, q)
			return 201, q, nil
		})
	}
}

// back answers a machine handed off taken back by the person behind the key (taking), or given back by them, as the API
// does with a key: a request of the way back, waiting for the OK of the person who made the key.
func (s *Server) back(taking bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		src := s.machine(w, r)
		if src == nil {
			return
		}
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		var in api.BackTo
		if !decode(w, r, &in, true) {
			return
		}
		s.once(w, r, body, func() (int, any, *Refusal) {
			s.mu.Lock()
			defer s.mu.Unlock()
			now := s.Now().UTC()
			id := src.ID
			me, other := s.personName(), api.PersonName{ID: "acc_other", Name: "Ravi"}
			holder, receiver := other, me
			if !taking {
				holder, receiver = me, other
			}
			q := api.Request{ID: s.newID("rq_"), Object: "request", Kind: api.RequestHandOff, Way: "back", Machine: &api.RequestMachine{ID: &id,
				Name: src.Name}, Holder: holder, Receiver: receiver, AskedBy: me, State: "waiting", WaitingOn: &api.WaitingOn{Who: "asker",
				Name: &me.Name}, CreatedAt: now, ExpiresAt: now.Add(24 * time.Hour)}
			s.Asks = append(s.Asks, q)
			return 201, q, nil
		})
	}
}

// personName is the person behind the key, by id and name: the account in a person's own. The lock held.
func (s *Server) personName() api.PersonName {
	if s.Org != nil {
		return api.PersonName{ID: s.Org.Person.ID, Name: s.Org.Person.Name}
	}
	return api.PersonName{ID: s.Account, Name: "You"}
}

func (s *Server) listRequests(w http.ResponseWriter, r *http.Request) {
	open := r.URL.Query().Get("open") == "true"
	kind := r.URL.Query().Get("kind")
	if kind != "" && kind != api.RequestDeploy && kind != api.RequestRunner {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "kind is deploy or runner, or left out for forks and hand-offs"})
		return
	}
	s.mu.Lock()
	out := []api.Request{}
	for i := len(s.Asks) - 1; i >= 0; i-- {
		q := s.Asks[i]
		// (agents' calls on Deploy with ?kind=deploy alone, runners asked for with ?kind=runner alone; forks and hand-offs without)
		if kind == "" && (q.Kind == api.RequestDeploy || q.Kind == api.RequestRunner) || kind != "" && q.Kind != kind {
			continue
		}
		if !open || q.State == "waiting" || q.State == "approved" {
			out = append(out, q)
		}
	}
	s.mu.Unlock()
	reply(w, 200, api.RequestList{Object: "list", Data: out})
}

func (s *Server) getRequest(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, q := range s.Asks {
		if q.ID == r.PathValue("id") {
			reply(w, 200, q)
			return
		}
	}
	refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "No such request"})
}

// Approve and Decline are a person's, signed in to the dashboard: the API refuses them to a key, as here.
func (s *Server) decideRequest(w http.ResponseWriter, r *http.Request) {
	refuse(w, r, Refusal{Status: 403, Code: "forbidden", Detail: "this is done signed in to the dashboard, not with a key"})
}

func (s *Server) askRequest(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	var in api.RequestAsk
	if !decode(w, r, &in, false) {
		return
	}
	if in.Kind == api.RequestRepo {
		s.askRepo(w, r, body, in)
		return
	}
	if in.Kind == api.RequestRunner {
		s.askRunner(w, r, body, in)
		return
	}
	if in.Kind != api.RequestFork && in.Kind != api.RequestHandOff {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: `kind is "fork" or "hand_off"`})
		return
	}
	s.once(w, r, body, func() (int, any, *Refusal) {
		s.mu.Lock()
		defer s.mu.Unlock()
		now := s.Now().UTC()
		asker := s.personName()
		q := api.Request{ID: s.newID("rq_"), Object: "request", Kind: in.Kind, Way: "ask", Holder: api.PersonName{ID: in.Of, Name: in.Of},
			Receiver: asker, AskedBy: asker, Why: in.Why, State: "waiting", WaitingOn: &api.WaitingOn{Who: "asker", Name: &asker.Name},
			CreatedAt: now, ExpiresAt: now.Add(24 * time.Hour)}
		s.Asks = append(s.Asks, q)
		return 201, q, nil
	})
}

// askRepo is a repository asked for a team (kind repo), as the API takes one from a key: of a team it knows, waiting for the OK of
// the person who made the key - whether a connection reaches it is not looked at as it is asked.
func (s *Server) askRepo(w http.ResponseWriter, r *http.Request, body []byte, in api.RequestAsk) {
	switch {
	case in.Team == "" || in.Repo == "" || in.Access == "":
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "team, repo and access (read or write) are each required"})
		return
	case in.Access != "read" && in.Access != "write":
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "access is read or write"})
		return
	}
	s.once(w, r, body, func() (int, any, *Refusal) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.projectAt(in.Team) < 0 {
			return 0, nil, &Refusal{Status: 404, Code: "not_found", Detail: "no such team"}
		}
		now := s.Now().UTC()
		asker := s.personName()
		team, repo, access := in.Team, in.Repo, in.Access
		q := api.Request{ID: s.newID("rq_"), Object: "request", Kind: api.RequestRepo, Way: "team", Holder: asker, Receiver: asker, AskedBy: asker,
			FromTeam: &team, Why: in.Why, State: "waiting", WaitingOn: &api.WaitingOn{Who: "asker", Name: &asker.Name}, CreatedAt: now,
			ExpiresAt: now.Add(24 * time.Hour), Repo: &repo, Access: &access}
		if in.Connection != "" {
			connection := in.Connection
			q.Connection = &connection
		}
		s.Asks = append(s.Asks, q)
		return 201, q, nil
	})
}

// DecideDeploy is the person's decision of an agent's call waiting for them on Deploy (kind deploy), as they make it signed in to the
// dashboard - approved and made, done; or declined, nothing done - and false where no such call waits. The call itself is not made
// here: what deploy_request reads of it is what this stands in for.
func (s *Server) DecideDeploy(id string, approve bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, q := range s.Asks {
		if q.ID != id || q.Kind != api.RequestDeploy || q.State != "waiting" {
			continue
		}
		now, who := s.Now().UTC(), s.personName()
		q.State, q.WaitingOn, q.DecidedBy, q.DoneAt = "declined", nil, &who, &now
		if approve {
			q.State = "done"
		}
		s.Asks[i] = q
		return true
	}
	return false
}

// Approve is the OK of the person who made the key, of a request waiting for it, as they give it signed in to the dashboard: an ask then waits
// for its holder's pick; a member's fork of their own machine, and a repository asked for a team, for a full manager; a
// hand-off for a manager when GivesWait,
// else it is carried out - a fork made for its receiver, or the machine theirs. False when no request of that id waits
// for the person who made the key.
func (s *Server) Approve(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, q := range s.Asks {
		if q.ID != id || q.State != "waiting" || q.WaitingOn == nil || q.WaitingOn.Who != "asker" {
			continue
		}
		now := s.Now().UTC()
		switch {
		case q.Way == "ask":
			name := q.Holder.Name
			q.WaitingOn = &api.WaitingOn{Who: "holder", Name: &name}
		case s.GivesWait, q.Kind == api.RequestFork && q.Holder.ID == q.Receiver.ID, q.Kind == api.RequestRepo:
			// (a repository asked for a team waits for a full manager of it, an owner or an admin, as a member's fork does)
			q.WaitingOn = &api.WaitingOn{Who: "manager"}
		default:
			q.State, q.WaitingOn, q.DoneAt = "done", nil, &now
			for _, m := range s.machines {
				if q.Machine == nil || q.Machine.ID == nil || m.ID != *q.Machine.ID {
					continue
				}
				if q.Kind == api.RequestFork {
					fork := s.newMachine(m.Name+"-fork", m.Project, maps.Clone(m.Labels))
					fork.HeldBy = &api.HeldBy{ID: q.Receiver.ID, Name: q.Receiver.Name}
					q.Result = &fork.ID
				} else {
					m.HeldBy = &api.HeldBy{ID: q.Receiver.ID, Name: q.Receiver.Name}
				}
				break
			}
		}
		s.Asks[i] = q
		return true
	}
	return false
}

// SetRules keeps a team's rules as GET /v1/projects/{id}/rules answers them, by their project.
func (s *Server) SetRules(r api.TeamRules) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Rules == nil {
		s.Rules = map[string]api.TeamRules{}
	}
	s.Rules[r.Project] = r
}

func (s *Server) takeBack(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, q := range s.Asks {
		if q.ID != r.PathValue("id") {
			continue
		}
		if q.State != "waiting" {
			refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "Decided already"})
			return
		}
		q.State, q.WaitingOn = "taken_back", nil
		s.Asks[i] = q
		reply(w, 200, q)
		return
	}
	refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "No such request"})
}

func (s *Server) teamRules(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	if s.projectAt(id) < 0 {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such project"})
		return
	}
	rules, ok := s.Rules[id]
	if !ok {
		rules = api.TeamRules{Object: "team_rules", Project: id, HandOffs: "ask", Forks: "ask", OpenInternet: true, Models: "any"}
	}
	reply(w, 200, rules)
}

// backup keeps a machine's files as they are now, under an id shaped as the API's are: when it was taken, and a number.
func (s *Server) backup(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	var in struct {
		Note string `json:"note"`
	}
	if !decode(w, r, &in, true) {
		return
	}
	s.once(w, r, body, func() (int, any, *Refusal) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.ids++
		now := s.Now().UTC()
		b := api.Backup{ID: fmt.Sprintf("%s-%08x", now.Format("20060102T150405Z"), s.ids), Object: "backup", Machine: m.ID, Note: in.Note,
			CreatedAt: now}
		s.backups = append(s.backups, keptBackup{Backup: b, files: s.filesOf(m.ID)})
		return 201, b, nil
	})
}

func (s *Server) listMachineBackups(w http.ResponseWriter, r *http.Request) {
	if m := s.machine(w, r); m != nil {
		s.listBackupsOf(w, r, m.ID)
	}
}

func (s *Server) listBackups(w http.ResponseWriter, r *http.Request) { s.listBackupsOf(w, r, "") }

// listBackupsOf answers a machine's backups, or every machine's for "", the newest first: as many as limit asks, 1 to
// 200, else the API's 100.
func (s *Server) listBackupsOf(w http.ResponseWriter, r *http.Request, machine string) {
	limit := 100
	if r.URL.Query().Get("limit") != "" {
		var ok bool
		if limit, ok = page(w, r); !ok {
			return
		}
	}
	s.mu.Lock()
	out := []api.Backup{}
	for i := len(s.backups) - 1; i >= 0 && len(out) < limit; i-- {
		if b := s.backups[i]; machine == "" || b.Machine == machine {
			out = append(out, b.Backup)
		}
	}
	s.mu.Unlock()
	reply(w, 200, api.BackupList{Object: "list", Data: out})
}

func (s *Server) wait(w http.ResponseWriter, r *http.Request) {
	want := r.URL.Query().Get("state")
	if !slices.Contains(api.States, want) {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "say which state to wait for: state=running"})
		return
	}
	if t := r.URL.Query().Get("timeout_s"); t != "" {
		if v, err := strconv.ParseFloat(t, 64); err != nil || v < 0 || v > 600 {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "timeout_s is between 0 and 600"})
			return
		}
	}
	m := s.machine(w, r)
	if m == nil {
		return
	}
	s.mu.Lock()
	if m.State == api.StateStarting && s.Fail != "" {
		m.State, m.Failure = api.StateFailed, s.Fail
	}
	if m.State == api.StateStarting && want == api.StateRunning {
		m.State = api.StateRunning
	}
	state, failure := m.State, m.Failure
	s.mu.Unlock()
	if state == api.StateFailed && want != api.StateFailed {
		refuse(w, r, Refusal{Status: 408, Code: "timeout", Detail: "the machine failed: " + failure})
		return
	}
	if state != want {
		refuse(w, r, Refusal{Status: 408, Code: "timeout", Detail: fmt.Sprintf("the machine is %s, not %s", state, want)})
		return
	}
	reply(w, 200, s.view(m))
}

// A picture of a desktop: a PNG of one pixel, whatever is asked, said to be of the size a scale would give.
const screenPixelPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="

func (s *Server) screenPictureOf(scale float64, format string) api.ScreenPicture {
	if scale == 0 {
		scale = 0.5
	}
	if format == "" {
		format = "png"
	}
	return api.ScreenPicture{Width: int(2880 * scale), Height: int(1800 * scale), Scale: scale, Format: format, DataBase64: screenPixelPNG}
}

func (s *Server) screenPicture(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	s.mu.Lock()
	s.ScreenAsked = r.URL.Query()
	if m.State == api.StatePaused {
		m.State = api.StateRunning // a paused machine is woken for it
	}
	s.mu.Unlock()
	scale, _ := strconv.ParseFloat(r.URL.Query().Get("scale"), 64)
	reply(w, 200, s.screenPictureOf(scale, r.URL.Query().Get("format")))
}

func (s *Server) screenActions(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	var in api.ScreenActions
	if !decode(w, r, &in, false) {
		return
	}
	if len(in.Actions) == 0 || len(in.Actions) > 64 {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "actions holds 1 to 64 actions"})
		return
	}
	s.mu.Lock()
	s.ScreenActions = in
	if m.State == api.StatePaused {
		m.State = api.StateRunning
	}
	s.mu.Unlock()
	out := api.ScreenActionsDone{Done: len(in.Actions)}
	if in.Picture {
		scale := 0.0
		if in.Scale != nil {
			scale = *in.Scale
		}
		p := s.screenPictureOf(scale, "")
		out.Picture = &p
	}
	reply(w, 200, out)
}

func (s *Server) exec(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	var in api.ExecRequest
	if !decode(w, r, &in, false) {
		return
	}
	switch {
	case len(in.Command) > 0 && in.Shell != "":
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "give `command` or `shell`, not both"})
		return
	case len(in.Command) == 0 && in.Shell == "":
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: `say what to run: {"command": ["ls", "-la"]} or {"shell": "ls -la | wc -l"}`})
		return
	}
	s.mu.Lock()
	if m.State == api.StatePaused {
		m.State = api.StateRunning // a paused machine is woken for it
	}
	state, run := m.State, s.Exec
	s.mu.Unlock()
	if state != api.StateRunning {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "the machine cannot run the command in the state it is in"})
		return
	}
	var res api.ExecResult
	if run != nil {
		res = run(m.ID, in)
	} else {
		words := in.Shell
		if words == "" {
			words = strings.Join(in.Command, " ")
		}
		res = api.ExecResult{Stdout: words + "\n", DurationMS: 3}
	}
	out := map[string]any{"exit_code": res.ExitCode, "stderr": res.Stderr, "duration_ms": res.DurationMS, "truncated": res.Truncated}
	if in.BinaryOutput {
		out["stdout_base64"] = base64.StdEncoding.EncodeToString([]byte(res.Stdout))
	} else {
		out["stdout"] = res.Stdout
	}
	reply(w, 200, out)
}

func filePath(w http.ResponseWriter, r *http.Request) (string, bool) {
	p := r.URL.Query().Get("path")
	if !strings.HasPrefix(p, "home/") && !strings.HasPrefix(p, "work/") || strings.Contains(p, "..") {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "a path begins with home/ (the machine's home) or work/ (where commands start)"})
		return "", false
	}
	return p, true
}

func (s *Server) readFile(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	if a := r.URL.Query().Get("archive"); a != "" {
		s.sendFile(w, r, m.ID, r.URL.Query().Get("path"), a)
		return
	}
	p, ok := filePath(w, r)
	if !ok {
		return
	}
	s.mu.Lock()
	b, found := s.files[m.ID+" "+p]
	s.mu.Unlock()
	if !found {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such file: " + p})
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(200)
	_, _ = w.Write(b)
}

func (s *Server) writeFile(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	if a := r.URL.Query().Get("archive"); a != "" {
		s.takeFile(w, r, m.ID, r.URL.Query().Get("path"), a)
		return
	}
	p, ok := filePath(w, r)
	if !ok {
		return
	}
	if r.ContentLength < 0 {
		refuse(w, r, Refusal{Status: 411, Code: "invalid_request", Detail: "say how long the file is (Content-Length)"})
		return
	}
	b, err := io.ReadAll(r.Body)
	if err != nil {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "the file could not be read"})
		return
	}
	s.mu.Lock()
	s.files[m.ID+" "+p] = b
	s.mu.Unlock()
	w.WriteHeader(204)
}

// secretView is a secret as answered: never its value. The machines and the deployments that name it.
func (s *Server) secretView(name string, k *keptSecret) api.Secret {
	used, deployments := []string{}, []string{}
	for _, m := range s.machines {
		if slices.Contains(m.Secrets, name) {
			used = append(used, m.ID)
		}
	}
	for _, d := range s.Deploy.list {
		if slices.Contains(d.Secrets, name) {
			deployments = append(deployments, d.ID)
		}
	}
	return api.Secret{Object: "secret", Name: name, Machines: used, Deployments: deployments, Outside: k.outside, EveryMachine: k.every,
		CreatedAt: k.created, UpdatedAt: k.updated}
}

func (s *Server) listSecrets(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := slices.Sorted(maps.Keys(s.secrets))
	out := []api.Secret{}
	for _, n := range names {
		out = append(out, s.secretView(n, s.secrets[n]))
	}
	reply(w, 200, map[string]any{"object": "list", "data": out})
}

func (s *Server) listPresets(w http.ResponseWriter, _ *http.Request) {
	reply(w, 200, map[string]any{"object": "list", "data": presets})
}

// setSecret keeps a secret as the API does: `outside` left out (or null) is the name's preset when it has one, true is
// the preset (refused for a name with none), false an ordinary secret, an object a policy of its own; `every_machine`
// left out is true for a preset's, and only a secret kept outside may be on every machine.
func (s *Server) setSecret(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !api.ValidSecretName(name) {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "a secret's name is capitals, digits and _"})
		return
	}
	var in struct {
		Value        *string         `json:"value"`
		Outside      json.RawMessage `json:"outside"`
		EveryMachine *bool           `json:"every_machine"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	if in.Value == nil || *in.Value == "" || len(*in.Value) > api.SecretValueMax {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "give the secret's value in `value`, at most 32 KiB"})
		return
	}
	var outside *api.Outside
	switch given := string(bytes.TrimSpace(in.Outside)); given {
	case "", "null":
		outside = presetOutside(name)
	case "false":
	case "true":
		if outside = presetOutside(name); outside == nil {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: name + " is not a name the API knows as an AI key, so `outside: true` has no hosts to send it to"})
			return
		}
	default:
		var own api.OutsideSet
		if err := json.Unmarshal(in.Outside, &own); err != nil || len(own.Hosts) == 0 || own.Header == "" {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "`outside` is true, false, or an object of hosts, header and format"})
			return
		}
		format := own.Format
		if format == "" {
			format = "{value}"
		}
		outside = &api.Outside{Hosts: own.Hosts, Header: own.Header, Format: format, Headers: []api.HeaderRule{{Name: own.Header, Format: format}}, Query: []string{}}
	}
	every := outside != nil && outside.Preset != nil
	if in.EveryMachine != nil {
		every = *in.EveryMachine
	}
	if every && outside == nil {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "only a secret kept outside the machines can be on every machine"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now().UTC()
	k, had := s.secrets[name]
	if !had {
		k = &keptSecret{created: now}
		s.secrets[name] = k
	}
	k.value, k.updated, k.outside, k.every = *in.Value, now, outside, every
	status := 200
	if !had {
		status = 201
	}
	reply(w, status, s.secretView(name, k))
}

func (s *Server) deleteSecret(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.secrets[name]; !ok {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such secret"})
		return
	}
	delete(s.secrets, name)
	for _, m := range s.machines {
		m.Secrets = slices.DeleteFunc(m.Secrets, func(x string) bool { return x == name })
	}
	for _, d := range s.Deploy.list {
		d.Secrets = slices.DeleteFunc(d.Secrets, func(x string) bool { return x == name })
	}
	w.WriteHeader(204)
}

func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	step := 60
	switch r.URL.Query().Get("step") {
	case "", "60", "1m":
	case "300", "5m":
		step = 300
	default:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "step is whole minutes from 1 to 60: 60, 300, 5m, 1h"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	points := slices.Clone(s.Metrics[m.ID])
	if points == nil {
		points = []api.MetricsPoint{}
	}
	cpus := float64(2)
	if m.CPUs != nil {
		cpus = float64(*m.CPUs)
	}
	out := api.MachineMetrics{Object: "metrics", Machine: m.ID, StepS: step, CPUs: &cpus, Points: points}
	if len(points) > 0 {
		out.KeptSince = &points[0].At
	}
	reply(w, 200, out)
}

// The ports a machine itself uses, which no address may reach, and how many one machine may have open.
var reservedPorts = []int{5900, 6080, 7070, 9222, 9223, 9224}

const mostPorts = 20

// notOpen is the answer about a port's address while web addresses are not served.
var notOpen = Refusal{Status: 503, Code: "not_open", Detail: "web addresses for machines are not open yet"}

// portURL is a port's address: https://<port>-<the machine's id without m_>.run.wheelmachine.ai.
func portURL(machine string, port int) string {
	return "https://" + strconv.Itoa(port) + "-" + strings.TrimPrefix(machine, "m_") + ".run.wheelmachine.ai"
}

// routePort is the route's port, written as a plain number, or an error answered.
func routePort(w http.ResponseWriter, r *http.Request) (int, bool) {
	v := r.PathValue("port")
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != v {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "a port is a number from 1 to 65535"})
		return 0, false
	}
	return n, true
}

// landing says whether a link may land on a path: the address's own, one / and then neither another / nor a \ (either
// would name another site), no space or control character, and not the address's own pages under /.wheelmachine/.
func landing(p string) bool {
	if len(p) == 0 || len(p) > 2048 || p[0] != '/' || len(p) > 1 && (p[1] == '/' || p[1] == '\\') {
		return false
	}
	if strings.ContainsFunc(p, func(c rune) bool { return c == '\\' || unicode.IsSpace(c) || unicode.IsControl(c) }) {
		return false
	}
	return !strings.HasPrefix(p, "/.wheelmachine/")
}

func (s *Server) listPorts(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	s.mu.Lock()
	ports := append([]api.Port{}, s.ports[m.ID]...)
	s.mu.Unlock()
	reply(w, 200, map[string]any{"object": "list", "data": ports})
}

// openPort opens a port (201), or makes one open already public or private as asked (200).
func (s *Server) openPort(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	var in struct {
		Port   *int `json:"port"`
		Public bool `json:"public"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	switch {
	case in.Port == nil:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: `say which port: {"port": 8080}`})
		return
	case *in.Port < 1 || *in.Port > 65535:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "a port is a number from 1 to 65535"})
		return
	case slices.Contains(reservedPorts, *in.Port):
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: fmt.Sprintf("port %d is used by the machine itself; open another", *in.Port)})
		return
	}
	n := *in.Port
	s.mu.Lock()
	if s.PortsNotOpen {
		s.mu.Unlock()
		refuse(w, r, notOpen)
		return
	}
	delete(s.appPorts, m.ID+" "+strconv.Itoa(n))
	ports := s.ports[m.ID]
	i, status := slices.IndexFunc(ports, func(p api.Port) bool { return p.Port == n }), 200
	switch {
	case i >= 0:
		ports[i].Public = in.Public
	case len(ports) >= mostPorts:
		s.mu.Unlock()
		refuse(w, r, Refusal{Status: 429, Code: "limit_reached", Detail: fmt.Sprintf("a machine has at most %d ports open; close one first", mostPorts)})
		return
	default:
		ports = append(ports, api.Port{Object: "port", Machine: m.ID, Port: n, Public: in.Public, URL: portURL(m.ID, n), CreatedAt: s.Now().UTC()})
		slices.SortFunc(ports, func(a, b api.Port) int { return cmp.Compare(a.Port, b.Port) })
		s.ports[m.ID] = ports
		i, status = slices.IndexFunc(ports, func(p api.Port) bool { return p.Port == n }), 201
	}
	out := ports[i]
	s.mu.Unlock()
	reply(w, status, out)
}

// closePort closes a port's address; one that is not open is closed all the same.
func (s *Server) closePort(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	n, ok := routePort(w, r)
	if !ok {
		return
	}
	s.mu.Lock()
	s.ports[m.ID] = slices.DeleteFunc(s.ports[m.ID], func(p api.Port) bool { return p.Port == n })
	delete(s.appPorts, m.ID+" "+strconv.Itoa(n))
	s.mu.Unlock()
	w.WriteHeader(204)
}

// linkPort makes a new link to an open port each time it is called, one that opens once within five minutes; its
// token has the shape of the API's (43 characters a URL carries as they are).
func (s *Server) linkPort(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	n, ok := routePort(w, r)
	if !ok {
		return
	}
	in := struct {
		AccessS int    `json:"access_s"`
		Path    string `json:"path"`
	}{AccessS: 1800, Path: "/"}
	if !decode(w, r, &in, true) {
		return
	}
	switch {
	case in.AccessS < 60 || in.AccessS > 3600:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "access_s is between 60 and 3600"})
		return
	case !landing(in.Path):
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "path is a path on the address, beginning with a single /"})
		return
	}
	s.mu.Lock()
	served, open := !s.PortsNotOpen, slices.ContainsFunc(s.ports[m.ID], func(p api.Port) bool { return p.Port == n })
	s.ids++
	token := fmt.Sprintf("%043d", s.ids)
	s.mu.Unlock()
	switch {
	case !served:
		refuse(w, r, notOpen)
	case !open:
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: fmt.Sprintf("port %d of this machine is not open", n)})
	default:
		reply(w, 201, api.PortLink{Object: "port_link", Machine: m.ID, Port: n, URL: portURL(m.ID, n) + "/.wheelmachine/link/" + token,
			ExpiresAt: s.Now().UTC().Add(5 * time.Minute), AccessS: in.AccessS})
	}
}

// AppToken is what turning openclaw on answers in `token`: made up, nobody's.
const AppToken = "made-up-app-token"

// appsOf is a machine's apps as the machine says them, as each is when the machine is new: every one added, as the API says
// the apps of a machine that carries them all (a test gives an AI app its size, and it is then added when it is turned on).
func appsOf(machine string) []api.App {
	web := func(name, title string, port int, path string) api.App {
		off, url := false, portURL(machine, port)
		return api.App{Object: "app", Machine: machine, Name: name, Title: title, Kind: "web", On: &off, Running: &off, Port: &port, Path: &path, URL: &url,
			Added: true}
	}
	off, on, ollama, codex, gemini := false, true, false, "codex", "gemini"
	return []api.App{
		web("desktop", "Desktop", 6901, "/vnc.html?autoconnect=1&resize=remote&reconnect=1"),
		web("editor", "Code editor", 13337, "/"),
		web("openclaw", "OpenClaw", 18789, "/"),
		{Object: "app", Machine: machine, Name: "ollama", Title: "Ollama", Kind: "service", On: &ollama, Running: &off, Added: true},
		{Object: "app", Machine: machine, Name: "codex", Title: "Codex", Kind: "agent", On: &on, Running: &off, Command: &codex, Added: true},
		// as a terminal agent is said
		{Object: "app", Machine: machine, Name: "gemini", Title: "Gemini CLI", Kind: "terminal", Command: &gemini, Added: true},
	}
}

// Apps is a machine's apps as the fake holds them now.
func (s *Server) Apps(machine string) []api.App {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.apps[machine])
}

// SetApp puts an app in a machine as the machine would say it now, in place of the one of its name.
func (s *Server) SetApp(machine string, a api.App) {
	s.mu.Lock()
	defer s.mu.Unlock()
	apps := s.heldApps(machine)
	if i := slices.IndexFunc(apps, func(x api.App) bool { return x.Name == a.Name }); i >= 0 {
		apps[i] = a
	}
}

// heldApps is a machine's apps, made the first time they are asked for; s.mu is held.
func (s *Server) heldApps(machine string) []api.App {
	if _, ok := s.apps[machine]; !ok {
		s.apps[machine] = appsOf(machine)
	}
	return s.apps[machine]
}

func (s *Server) listApps(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	s.mu.Lock()
	no := s.NoApps
	apps := slices.Clone(s.heldApps(m.ID))
	s.mu.Unlock()
	if no {
		refuse(w, r, noApps)
		return
	}
	reply(w, 200, map[string]any{"object": "list", "data": apps})
}

// accountApps are the apps the account's new machines are made with, in the order the API lists them: whether each comes with every
// new machine, and its title and kind.
var accountApps = []struct {
	name, title, kind string
	always            bool
}{
	{"tools", "Agent tools", "service", true}, {"cloud", "Local cloud", "service", true}, {"desktop", "Screen", "web", true},
	{"editor", "Code editor", "web", true}, {"docker", "Docker", "service", true}, {"codex", "Codex", "agent", false},
	{"gemini", "Gemini CLI", "agent", false}, {"qwen", "Qwen Code", "agent", false}, {"aider", "Aider", "agent", false},
	{"goose", "Goose", "agent", false}, {"hermes", "Hermes Agent", "agent", false}, {"openclaw", "OpenClaw", "web", false},
	{"ollama", "Ollama", "service", false},
}

func (s *Server) accountAppOf(i int) api.AccountApp {
	a := accountApps[i]
	logo := s.URL + "/assets/apps/" + a.name + ".png"
	return api.AccountApp{Object: "account_app", Name: a.name, Title: a.title, Kind: a.kind, Logo: &logo, On: a.always || s.newApps[a.name], Default: a.always}
}

func (s *Server) listAccountApps(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data := []api.AccountApp{}
	for i := range accountApps {
		data = append(data, s.accountAppOf(i))
	}
	reply(w, 200, map[string]any{"object": "list", "data": data})
}

func (s *Server) setAccountApp(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var none struct{}
		if !decode(w, r, &none, true) {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		for i, a := range accountApps {
			if a.name != r.PathValue("app") {
				continue
			}
			if a.always {
				refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: a.title + " comes with every new machine: it is not turned on or off here"})
				return
			}
			if s.newApps == nil {
				s.newApps = map[string]bool{}
			}
			s.newApps[a.name] = on
			reply(w, 200, s.accountAppOf(i))
			return
		}
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such app"})
	}
}

// noApps is the answer about a machine with no apps.
var noApps = Refusal{Status: 409, Code: "no_apps", Detail: "this machine has no apps; make a new machine to have them"}

// turnApp turns an app on (a web app's port opened private when it is not, a new link into it, openclaw's token) or
// off (its port closed when it was opened for the app and is still private), or makes a new link into a web app that
// is on (its port opened private first when it is not, as turning it on does), or shows one on the machine's screen.
func (s *Server) turnApp(verb string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m := s.machine(w, r)
		if m == nil {
			return
		}
		in := struct {
			AccessS int `json:"access_s"`
		}{AccessS: 1800}
		if verb == "off" || verb == "show" {
			var none struct{}
			if !decode(w, r, &none, true) {
				return
			}
		} else if !decode(w, r, &in, true) {
			return
		}
		if in.AccessS < 60 || in.AccessS > 3600 {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "access_s is between 60 and 3600"})
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.NoApps {
			refuse(w, r, noApps)
			return
		}
		apps := s.heldApps(m.ID)
		i := slices.IndexFunc(apps, func(a api.App) bool { return a.Name == r.PathValue("app") })
		if i < 0 {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such app in this machine"})
			return
		}
		a := &apps[i]
		if verb == "show" {
			// shown on the machine's screen when it is on: nothing opened, linked or given
			if a.On != nil && !*a.On {
				refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: a.Name + " could not be shown on the machine's screen: " + a.Title + " is off: turn it on first"})
				return
			}
			reply(w, 200, *a)
			return
		}
		switch {
		case verb == "link" && a.Kind != "web":
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: a.Title + " has no web address"})
			return
		case verb == "link" && !*a.On:
			refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: a.Title + " is off: turn it on first"})
			return
		case verb != "link" && a.Kind != "terminal":
			on := verb == "on"
			a.On, a.Running = &on, &on
			if a.Bytes != nil {
				// an AI app the machine says is added when wanted: added as it is turned on, taken out as it is turned off
				a.Added = on
			}
			if a.KeysChanged != nil {
				// its session ended, or begun again: never one begun with the keys from before
				no := false
				a.KeysChanged = &no
			}
		}
		out := *a
		if a.Kind == "web" {
			at := m.ID + " " + strconv.Itoa(*a.Port)
			open := slices.ContainsFunc(s.ports[m.ID], func(p api.Port) bool { return p.Port == *a.Port })
			switch {
			case verb != "off" && !open:
				ports := append(s.ports[m.ID], api.Port{Object: "port", Machine: m.ID, Port: *a.Port, URL: *a.URL, CreatedAt: s.Now().UTC()})
				slices.SortFunc(ports, func(x, y api.Port) int { return cmp.Compare(x.Port, y.Port) })
				s.ports[m.ID], s.appPorts[at], open = ports, a.Name, true
			case verb == "off" && s.appPorts[at] == a.Name:
				if j := slices.IndexFunc(s.ports[m.ID], func(p api.Port) bool { return p.Port == *a.Port }); j >= 0 && !s.ports[m.ID][j].Public {
					s.ports[m.ID] = slices.Delete(s.ports[m.ID], j, j+1)
					delete(s.appPorts, at)
				}
			}
			if verb != "off" {
				s.ids++
				expires := s.Now().UTC().Add(5 * time.Minute)
				out.Link, out.ExpiresAt, out.AccessS = *a.URL+"/.wheelmachine/link/"+fmt.Sprintf("%043d", s.ids), &expires, in.AccessS
			}
		}
		if verb == "on" && a.Name == "openclaw" {
			out.Token = AppToken
		}
		status := 200
		if verb == "link" {
			status = 201
		}
		reply(w, status, out)
	}
}

// AddAppChange puts a change an agent made to a machine's apps in front of the ones the fake holds, as the API keeps them:
// newest first.
func (s *Server) AddAppChange(machine string, c api.AppChange) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.appChanges[machine] = append([]api.AppChange{c}, s.appChanges[machine]...)
}

// AppChanges is the changes agents made to a machine's apps, as the fake holds them now.
func (s *Server) AppChanges(machine string) []api.AppChange {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.appChanges[machine])
}

// Permissions is the leave keys and connected agents have on a machine, as the fake holds it now.
func (s *Server) Permissions(machine string) []api.MachinePermission {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.permissions[machine])
}

func (s *Server) listMachinePermissions(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	s.mu.Lock()
	data := append([]api.MachinePermission{}, s.permissions[m.ID]...)
	s.mu.Unlock()
	reply(w, 200, map[string]any{"object": "list", "data": data})
}

// giveMachinePermission lets one of the account's keys, or a connected agent (any ags_ id here, named Codex), add and remove the
// machine's AI apps. Given again, it is answered the same.
func (s *Server) giveMachinePermission(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	var in struct {
		Permission string `json:"permission"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	if in.Permission != "apps" {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: `permission is "apps": add and remove the machine's AI apps`})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("holder")
	h := api.PermissionHolder{ID: id, Kind: "connected_agent", Name: "Codex"}
	if k := slices.IndexFunc(s.keys, func(k api.Key) bool { return k.ID == id }); k >= 0 {
		h.Kind, h.Name = "key", s.keys[k].Name
	} else if !strings.HasPrefix(id, "ags_") {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such key or connected agent"})
		return
	}
	held := s.permissions[m.ID]
	if i := slices.IndexFunc(held, func(p api.MachinePermission) bool { return p.Holder.ID == id }); i >= 0 {
		reply(w, 200, held[i])
		return
	}
	p := api.MachinePermission{Object: "machine_permission", Machine: m.ID, Holder: h, Permission: "apps", GivenAt: s.Now().UTC()}
	s.permissions[m.ID] = append(held, p)
	reply(w, 200, p)
}

func (s *Server) takeMachinePermission(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	s.mu.Lock()
	held := s.permissions[m.ID]
	i := slices.IndexFunc(held, func(p api.MachinePermission) bool { return p.Holder.ID == r.PathValue("holder") })
	if i >= 0 {
		s.permissions[m.ID] = slices.Delete(held, i, i+1)
	}
	s.mu.Unlock()
	if i < 0 {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such permission on this machine"})
		return
	}
	w.WriteHeader(204)
}

func (s *Server) listAppChanges(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	s.mu.Lock()
	data := append([]api.AppChange{}, s.appChanges[m.ID]...)
	s.mu.Unlock()
	reply(w, 200, map[string]any{"object": "list", "data": data})
}

// undoAppChange undoes an agent's change of a machine's apps while it can be: an app it added is taken out of the machine again,
// and one it removed is added back and turned on.
func (s *Server) undoAppChange(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	var none struct{}
	if !decode(w, r, &none, true) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	changes := s.appChanges[m.ID]
	i := slices.IndexFunc(changes, func(c api.AppChange) bool { return c.ID == r.PathValue("change") })
	if i < 0 {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such change"})
		return
	}
	c := &changes[i]
	now := s.Now().UTC()
	switch {
	case c.UndoneAt != nil:
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "this change is undone already"})
		return
	case !now.Before(c.UndoUntil):
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "this change can no longer be undone: an agent's change can be undone for 24 hours"})
		return
	}
	apps := s.heldApps(m.ID)
	if j := slices.IndexFunc(apps, func(a api.App) bool { return a.Name == c.App }); j >= 0 {
		on := c.Change == "removed"
		apps[j].Added = on
		if apps[j].On != nil {
			apps[j].On, apps[j].Running = &on, &on
		}
	}
	c.UndoneAt, c.CanUndo = &now, false
	reply(w, 200, *c)
}

// sshCertificate signs - in the test's sense, makes up - a certificate for a machine, so wm ssh-config can be driven
// without the real certificate authority. It records the public key it was given.
func (s *Server) sshCertificate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PublicKey string `json:"public_key"`
		Machine   string `json:"machine"`
		TTLs      *int   `json:"ttl_s"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	if in.Machine == "" || s.find(in.Machine) == nil {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such machine"})
		return
	}
	if !strings.HasPrefix(in.PublicKey, "ssh-") && !strings.HasPrefix(in.PublicKey, "ecdsa-") {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "public_key is one OpenSSH line"})
		return
	}
	s.mu.Lock()
	s.sshSignedFor = in.PublicKey
	s.mu.Unlock()
	reply(w, 201, map[string]any{
		"object":          "ssh_certificate",
		"certificate":     "ssh-ed25519-cert-v01@openssh.com AAAAtest " + in.Machine,
		"principal":       in.Machine,
		"ssh_user":        in.Machine,
		"expires_at":      "2026-10-23T13:00:00Z",
		"ca_public_key":   "ssh-ed25519 AAAAca",
		"host_public_key": "ssh-ed25519 AAAAhost",
		"ssh_host":        "ssh.wheelmachine.ai:2222",
	})
}

// SSHSignedFor is the public key the last certificate was signed for.
func (s *Server) SSHSignedFor() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sshSignedFor
}

func (s *Server) startLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name    string   `json:"name"`
		Scopes  []string `json:"scopes"`
		Account *string  `json:"account"`
	}
	if !decode(w, r, &in, true) {
		return
	}
	if in.Account != nil && !api.IsAccountID(*in.Account) {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "account is an organisation's id, acc_ and 26 letters and digits"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.LoginsShut {
		refuse(w, r, Refusal{Status: 403, Code: "not_open", Detail: "signing in through the browser is not open yet"})
		return
	}
	device := "wmd_" + strings.Repeat("d", 40) + strconv.Itoa(len(s.logins))
	s.logins[device] = &login{name: in.Name, scopes: in.Scopes}
	reply(w, 200, map[string]any{"object": "device_login_start", "device_code": device, "user_code": "BCDF-GHJK",
		"verification_uri": s.URL + "/device", "expires_in": 600, "expires_at": s.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339), "interval": 1})
}

func (s *Server) loginToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DeviceCode string `json:"device_code"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.logins[in.DeviceCode]
	if !ok {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such sign-in: start again"})
		return
	}
	if l.done {
		refuse(w, r, Refusal{Status: 410, Code: "login_expired", Detail: "this sign-in was used already: start again"})
		return
	}
	l.asks++
	said := "approved"
	if s.Decide != nil {
		said = s.Decide(l.asks)
	}
	switch said {
	case "pending":
		reply(w, 202, map[string]any{"object": "device_login", "state": "pending", "interval": 1})
	case "unavailable":
		refuse(w, r, Refusal{Status: 503, Code: "unavailable", Detail: "the sign-in could not be checked just now"})
	case "denied":
		refuse(w, r, Refusal{Status: 403, Code: "login_denied", Detail: "the sign-in was refused at the dashboard"})
	case "expired":
		refuse(w, r, Refusal{Status: 410, Code: "login_expired", Detail: "this sign-in's code expired: start again"})
	default:
		l.done = true
		scopes := l.scopes
		if len(scopes) == 0 {
			scopes = []string{api.ScopeAll}
		}
		k := api.Key{ID: s.newID("key_"), Object: "key", Name: l.name, Scopes: scopes, Projects: []string{}, State: "active",
			Shown: s.Key[:12] + "…" + s.Key[len(s.Key)-4:], CreatedAt: s.Now().UTC(), MadeBy: s.madeBy()}
		s.keys = append(s.keys, k)
		reply(w, 201, api.KeyCreated{Key: k, Secret: s.Key})
	}
}

// The account's organisations, as the API lists them: a key made in an organisation lists none, and is refused.
func (s *Server) listOrgs(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	inOrg, orgs := s.Org != nil, slices.Clone(s.Orgs)
	s.mu.Unlock()
	if inOrg {
		refuse(w, r, Refusal{Status: 403, Code: "forbidden", Detail: "an organisation's key does not list the other organisations of the person who made it"})
		return
	}
	if orgs == nil {
		orgs = []api.Org{}
	}
	reply(w, 200, map[string]any{"object": "list", "data": orgs})
}

// What the audit is asked for, as the API reads it.
type auditAsk struct {
	person, action string
	since, until   *time.Time
}

// Whether the key may read the audit, an error answered when not: a key of every scope, and in an organisation an
// owner's or an admin's alone.
func (s *Server) auditMay(w http.ResponseWriter, r *http.Request) bool {
	s.mu.Lock()
	k, org := s.keys[0], s.Org
	s.mu.Unlock()
	if !slices.Contains(k.Scopes, api.ScopeAll) {
		refuse(w, r, Refusal{Status: 403, Code: "forbidden", Detail: "this key does not hold the cloud:* scope"})
		return false
	}
	if org != nil && org.Role != api.RoleOwner && org.Role != api.RoleAdmin {
		refuse(w, r, Refusal{Status: 403, Code: "forbidden", Detail: "your role in this organisation does not allow this"})
		return false
	}
	return true
}

// What the audit is asked for, an error answered when it cannot be read.
func auditAsked(w http.ResponseWriter, r *http.Request) (auditAsk, bool) {
	q := r.URL.Query()
	ask := auditAsk{person: q.Get("person"), action: q.Get("action")}
	for name, into := range map[string]**time.Time{"since": &ask.since, "until": &ask.until} {
		if v := q.Get(name); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: name + " is a time like 2026-10-01T00:00:00Z"})
				return auditAsk{}, false
			}
			*into = &t
		}
	}
	return ask, true
}

// The events the ask picks, the newest first.
func (s *Server) auditOf(ask auditAsk) []api.AuditEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []api.AuditEvent
	for _, e := range s.Audit {
		if ask.person != "" && (e.Person == nil || e.Person.ID != ask.person) || !strings.HasPrefix(e.Action, ask.action) ||
			ask.since != nil && e.At.Before(*ask.since) || ask.until != nil && !e.At.Before(*ask.until) {
			continue
		}
		out = append(out, e)
	}
	return out
}

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) {
	if !s.auditMay(w, r) {
		return
	}
	ask, ok := auditAsked(w, r)
	if !ok {
		return
	}
	limit, ok := page(w, r)
	if !ok {
		return
	}
	rows := s.auditOf(ask)
	if after := r.URL.Query().Get("after"); after != "" {
		i := slices.IndexFunc(rows, func(e api.AuditEvent) bool { return e.ID == after })
		if i < 0 {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "after is the `next` of the page before"})
			return
		}
		rows = rows[i+1:]
	}
	out := map[string]any{"object": "list", "data": []api.AuditEvent{}, "next": nil}
	if len(rows) > limit {
		out["next"] = rows[limit-1].ID
		rows = rows[:limit]
	}
	if rows != nil {
		out["data"] = rows
	}
	reply(w, 200, out)
}

// Your notices, as the API answers them: the newest first, a page at a time, the unread alone with unread=true.
func (s *Server) listNotices(w http.ResponseWriter, r *http.Request) {
	limit, ok := page(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	unread := false
	switch q.Get("unread") {
	case "", "false":
	case "true":
		unread = true
	default:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "unread is true or false"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := s.Notices
	if after := q.Get("after"); after != "" {
		i := slices.IndexFunc(rows, func(n api.Notice) bool { return n.ID == after })
		if i < 0 {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "after is the `next` of the page before"})
			return
		}
		rows = rows[i+1:]
	}
	out := []api.Notice{}
	for _, n := range rows {
		if !unread || n.ReadAt == nil {
			out = append(out, n)
		}
	}
	var next *string
	if len(out) > limit {
		next, out = api.Ptr(out[limit-1].ID), out[:limit]
	}
	reply(w, 200, map[string]any{"object": "list", "data": out, "next": next})
}

// One of your notices marked read, the time it was first kept; one the fake does not hold is no such notice.
func (s *Server) readNotice(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.Notices, func(n api.Notice) bool { return n.ID == r.PathValue("id") })
	if i < 0 {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such notice"})
		return
	}
	if s.Notices[i].ReadAt == nil {
		s.Notices[i].ReadAt = api.Ptr(s.Now().UTC())
	}
	reply(w, 200, s.Notices[i])
}

// The audit as a file, as the API exports it: a year at most, the last one when since is left out; CSV with every
// field quoted, or JSON, the newest first.
func (s *Server) exportAudit(w http.ResponseWriter, r *http.Request) {
	if !s.auditMay(w, r) {
		return
	}
	format := r.URL.Query().Get("format")
	if format != "csv" && format != "json" {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "say format=csv or format=json"})
		return
	}
	ask, ok := auditAsked(w, r)
	if !ok {
		return
	}
	const span = 366 * 24 * time.Hour
	until := s.Now().UTC()
	if ask.until != nil {
		until = ask.until.UTC()
	}
	since := until.Add(-span)
	if ask.since != nil {
		since = ask.since.UTC()
	}
	if !since.Before(until) || until.Sub(since) > span {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "an export covers a year at most, from since to until"})
		return
	}
	ask.since, ask.until = &since, &until
	rows := s.auditOf(ask)
	if rows == nil {
		rows = []api.AuditEvent{}
	}
	s.mu.Lock()
	account := s.Account
	if s.Org != nil {
		account = s.Org.ID
	}
	s.mu.Unlock()
	w.Header().Set("Content-Disposition", `attachment; filename="audit-`+account+"-"+since.Format("20060102")+"-"+until.Format("20060102")+"."+format+`"`)
	if format == "json" {
		reply(w, 200, rows)
		return
	}
	var b strings.Builder
	writeCSV(&b, "id", "at", "action", "target", "person", "person_name", "by", "address", "request_id", "detail")
	for _, e := range rows {
		person, name := "", ""
		if e.Person != nil {
			person, name = e.Person.ID, e.Person.Name
		}
		keys := slices.Sorted(maps.Keys(e.Detail))
		detail := make([]string, 0, len(keys))
		for _, k := range keys {
			detail = append(detail, k+"="+e.Detail[k])
		}
		writeCSV(&b, e.ID, e.At.UTC().Format(time.RFC3339Nano), e.Action, e.Target, person, name, e.By, e.Address, e.RequestID,
			strings.Join(detail, "; "))
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.WriteHeader(200)
	_, _ = io.WriteString(w, b.String())
}

// A line of CSV as the API writes it: every field quoted, and one a spreadsheet would run as a formula - beginning
// with =, +, -, @, a tab or a carriage return - begun with ', so that it is shown as it is, never run.
func writeCSV(b *strings.Builder, fields ...string) {
	for i, f := range fields {
		if i > 0 {
			b.WriteByte(',')
		}
		if f != "" && strings.ContainsRune("=+-@\t\r", rune(f[0])) {
			f = "'" + f
		}
		b.WriteString(`"` + strings.ReplaceAll(f, `"`, `""`) + `"`)
	}
	b.WriteString("\r\n")
}

// GET /v1/code: the account's code hosts and its teams' repositories, as set.
func (s *Server) code(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.Code
	c.Object = "code"
	if c.Connections == nil {
		c.Connections = []api.CodeConnection{}
	}
	if c.Grants == nil {
		c.Grants = []api.CodeGrant{}
	}
	reply(w, 200, c)
}

// GET /v1/code/connections/{id}/repos: what the connection reaches.
func (s *Server) codeRepos(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data := []api.CodeRepo{}
	for _, rp := range s.Repos {
		if rp.Connection == r.PathValue("id") {
			data = append(data, rp)
		}
	}
	reply(w, 200, map[string]any{"object": "list", "data": data, "next": nil})
}

// POST /v1/code/connections/{id}/repos: a repository made on one of the connections set, and given at once to the team
// named - or, left out, to prj_d - to push too unless access says read; a name taken is refused, as the API refuses it.
func (s *Server) makeRepo(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	var in struct {
		Name        string  `json:"name"`
		Private     *bool   `json:"private"`
		Description *string `json:"description"`
		Project     string  `json:"project"`
		Access      string  `json:"access"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	s.once(w, r, body, func() (int, any, *Refusal) {
		s.mu.Lock()
		defer s.mu.Unlock()
		var cn *api.CodeConnection
		for i := range s.Code.Connections {
			if s.Code.Connections[i].ID == r.PathValue("id") {
				cn = &s.Code.Connections[i]
			}
		}
		if cn == nil {
			return 0, nil, &Refusal{Status: 404, Code: "not_found", Detail: "no such connection"}
		}
		if in.Name == "" || strings.ContainsAny(in.Name, "/ ") {
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "name is the new repository's name"}
		}
		if cn.Provider == "bitbucket" {
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "a repository on Bitbucket is made on Bitbucket: Wheelmachine reads Bitbucket and writes nothing to it"}
		}
		repo := cn.Name + "/" + in.Name
		for _, rp := range s.Repos {
			if rp.Connection == cn.ID && strings.EqualFold(rp.Repo, repo) {
				return 0, nil, &Refusal{Status: 409, Code: "conflict", Detail: cn.Name + " has a repository called " + in.Name + " already: give the new one another name"}
			}
		}
		team, access := in.Project, in.Access
		if team == "" {
			team = "prj_d"
		}
		if access == "" {
			access = "write"
		}
		s.Repos = append(s.Repos, api.CodeRepo{Object: "code_repo", Repo: repo, Host: cn.Host, Connection: cn.ID})
		g := api.CodeGrant{Object: "code_grant", ID: s.newID("cg_"), Project: team, Connection: cn.ID, Host: cn.Host, Repo: repo, Access: access}
		s.Code.Grants = append(s.Code.Grants, g)
		made := api.RepoMade{Object: "code_repo_made", Connection: cn.ID, Host: cn.Host, Repo: repo, URL: "https://" + cn.Host + "/" + repo,
			Private: in.Private == nil || *in.Private, Grant: &g}
		s.Made = append(s.Made, made)
		return 201, made, nil
	})
}

// GET /v1/projects/{id}/code: the repositories given to a team, of those set; a team not there is no such project.
func (s *Server) teamCode(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	found := s.projectAt(r.PathValue("id")) >= 0
	data := []api.CodeGrant{}
	for _, g := range s.Code.Grants {
		if g.Project == r.PathValue("id") {
			data = append(data, g)
		}
	}
	s.mu.Unlock()
	if !found {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such project"})
		return
	}
	reply(w, 200, map[string]any{"object": "list", "data": data})
}

// PUT /v1/projects/{id}/code: a repository given to a team.
func (s *Server) grantCode(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Connection, Repo, Access string
	}
	if !decode(w, r, &body, false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g := api.CodeGrant{Object: "code_grant", ID: "cg_1", Project: r.PathValue("id"), Connection: body.Connection, Host: "github.com", Repo: body.Repo,
		Access: body.Access}
	s.Code.Grants = append(s.Code.Grants, g)
	reply(w, 200, g)
}

// GET /v1/machines/{id}/repositories: the repositories set, of any machine there is.
func (s *Server) machineRepos(w http.ResponseWriter, r *http.Request) {
	if s.machine(w, r) == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	reply(w, 200, api.MachineRepositories{Object: "list", Data: append([]api.MachineRepository{}, s.MachineRepos...), Protected: append([]string{}, s.Protected...)})
}

// POST /v1/machines/{id}/pull-requests: opened where one of the repositories set is on GitHub; on GitLab, the push that
// opens it; of any other, refused as the API refuses one a machine does not reach, or only reads.
func (s *Server) openPull(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	var ask api.PullRequestCreate
	if !decode(w, r, &ask, false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var found *api.MachineRepository
	for i := range s.MachineRepos {
		if s.MachineRepos[i].Repository == ask.Repository {
			found = &s.MachineRepos[i]
		}
	}
	if found == nil {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "this machine does not reach " + ask.Repository + ": ask which repositories it does"})
		return
	}
	if found.Access != "write" {
		refuse(w, r, Refusal{Status: 403, Code: "forbidden", Detail: "this machine may read " + ask.Repository + ", not push to it: its team was given it to read"})
		return
	}
	if s.Pulls == nil {
		s.Pulls = map[string][]api.PullRequestCreate{}
	}
	s.Pulls[m.ID] = append(s.Pulls[m.ID], ask)
	p := api.PullRequest{Object: "pull_request", Provider: found.Provider, Host: found.Host, Repository: found.Repository, Head: ask.Head, Base: ask.Base, Draft: ask.Draft}
	if found.Provider == "gitlab" {
		run, note := "git push -o merge_request.create -o merge_request.target="+ask.Base+" origin "+ask.Head, "Nothing is open yet: run this in your clone."
		p.Run, p.Note = &run, &note
		reply(w, 200, p)
		return
	}
	number := int64(6 + len(s.Pulls[m.ID]))
	at := fmt.Sprintf("https://%s/%s/pull/%d", found.Host, found.Repository, number)
	p.Opened, p.Number, p.URL = true, &number, &at
	reply(w, 201, p)
}

// GET /v1/folders: the folders set, on.
func (s *Server) listFolders(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data := append([]api.SharedFolder{}, s.Folders...)
	reply(w, 200, map[string]any{"object": "list", "on": true, "data": data, "file_most_bytes": 5000000000})
}

// The folder a route names: one of those set, else refused as the API refuses one it does not reach.
func (s *Server) folderOf(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	for _, f := range s.Folders {
		if f.ID == id {
			return id, true
		}
	}
	refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such folder"})
	return "", false
}

// GET /v1/folders/{id}/list: what is directly in a folder of a folder, folders first.
func (s *Server) listFolder(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.folderOf(w, r)
	if !ok {
		return
	}
	under := strings.Trim(r.URL.Query().Get("path"), "/")
	prefix := id + "/"
	if under != "" {
		prefix += under + "/"
	}
	dirs, files := map[string]bool{}, []api.FolderEntry{}
	for k, b := range s.FolderFiles {
		rest, found := strings.CutPrefix(k, prefix)
		if !found {
			continue
		}
		if name, _, deeper := strings.Cut(rest, "/"); deeper {
			dirs[name] = true
		} else {
			files = append(files, api.FolderEntry{Name: name, Type: "file", Size: int64(len(b)), ChangedAt: "2026-11-04T00:00:00Z"})
		}
	}
	entries := []api.FolderEntry{}
	for name := range dirs {
		entries = append(entries, api.FolderEntry{Name: name, Type: "folder", ChangedAt: "2026-11-04T00:00:00Z"})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	entries = append(entries, files...)
	// a page at a time, FolderPage entries each (all at once for none): `after` the place in the listing to start at
	start, _ := strconv.Atoi(r.URL.Query().Get("after"))
	start = min(max(start, 0), len(entries))
	end, next := len(entries), (*string)(nil)
	if s.FolderPage > 0 && start+s.FolderPage < len(entries) {
		end = start + s.FolderPage
		at := strconv.Itoa(end)
		next = &at
	}
	reply(w, 200, api.FolderListing{Object: "shared_listing", Folder: id, Path: under, Entries: entries[start:end], Next: next})
}

func (s *Server) getFolderFile(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.folderOf(w, r)
	if !ok {
		return
	}
	b, found := s.FolderFiles[id+"/"+strings.Trim(r.URL.Query().Get("path"), "/")]
	if !found {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no file is there"})
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(b)
}

func (s *Server) putFolderFile(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "the file could not be read"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.folderOf(w, r)
	if !ok {
		return
	}
	if s.FolderFiles == nil {
		s.FolderFiles = map[string][]byte{}
	}
	path := strings.Trim(r.URL.Query().Get("path"), "/")
	s.FolderFiles[id+"/"+path] = b
	reply(w, 200, api.FolderEntry{Name: path[strings.LastIndexByte(path, '/')+1:], Type: "file", Size: int64(len(b)), ChangedAt: "2026-11-04T00:00:00Z"})
}

func (s *Server) deleteFolderFile(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.folderOf(w, r)
	if !ok {
		return
	}
	path := strings.Trim(r.URL.Query().Get("path"), "/")
	if _, found := s.FolderFiles[id+"/"+path]; !found {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "nothing is there"})
		return
	}
	delete(s.FolderFiles, id+"/"+path)
	reply(w, 200, api.FolderTrash{Object: "shared_trash", ID: "ftr_1", Folder: id, Path: path, Type: "file", GoesAt: "2026-12-04T00:00:00Z"})
}

func (s *Server) moveFolderItem(w http.ResponseWriter, r *http.Request) {
	var body struct{ From, To string }
	if !decode(w, r, &body, false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.folderOf(w, r)
	if !ok {
		return
	}
	b, found := s.FolderFiles[id+"/"+body.From]
	if !found {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "nothing is there"})
		return
	}
	delete(s.FolderFiles, id+"/"+body.From)
	s.FolderFiles[id+"/"+body.To] = b
	reply(w, 200, map[string]any{"object": "shared_moved", "folder": id, "path": body.To})
}

// Person is one of the organisation's people, as a batch of machines names them: their id, name, e-mail address and
// handle, and the projects of the teams they are in.
type Person struct {
	ID, Name, Email, Handle string
	Teams                   []string
}

func (s *Server) listTypes(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	if s.projectAt(id) < 0 {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such project"})
		return
	}
	kinds := s.Types[id]
	if kinds == nil {
		kinds = []api.MachineType{}
	}
	reply(w, 200, map[string]any{"object": "list", "data": kinds, "apps": []any{}})
}

// typeIn is the team's type of this id or name, whatever its capitals. The lock held.
func (s *Server) typeIn(project, named string) (api.MachineType, *Refusal) {
	for _, k := range s.Types[project] {
		if k.ID == named || strings.EqualFold(k.Name, named) {
			return k, nil
		}
	}
	return api.MachineType{}, &Refusal{Status: 400, Code: "invalid_request", Detail: fmt.Sprintf("no machine type %q in this team", named)}
}

// ofType is a new machine made as the type says, held by `held`. The lock held.
func (s *Server) ofType(k api.MachineType, name string, labels map[string]string, held *api.HeldBy) *api.Machine {
	m := s.newMachine(name, k.Project, maps.Clone(labels))
	if k.CPUs != nil {
		resize(m, *k.CPUs)
	}
	m.Network = normPolicy(k.Network)
	m.SleepWhenIdle, m.IdleAfterS, m.PutAwayAfterS = k.SleepWhenIdle, k.IdleAfterS, k.PutAwayAfterS
	id := k.ID
	m.Type, m.HeldBy = &id, held
	return m
}

func (s *Server) createMachines(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	var in struct {
		Project  string            `json:"project"`
		Type     string            `json:"type"`
		People   []string          `json:"people"`
		Everyone bool              `json:"everyone"`
		Each     int               `json:"each"`
		Names    string            `json:"names"`
		Region   string            `json:"region"`
		Labels   map[string]string `json:"labels"`
		WaitS    *float64          `json:"wait_s"`
	}
	if !decode(w, r, &in, false) || !waitOK(w, r, in.WaitS) {
		return
	}
	s.once(w, r, body, func() (int, any, *Refusal) {
		s.mu.Lock()
		defer s.mu.Unlock()
		project := s.projects[0].ID
		if in.Project != "" {
			if s.projectAt(in.Project) < 0 {
				return 0, nil, &Refusal{Status: 404, Code: "not_found", Detail: "no such project"}
			}
			project = in.Project
		}
		k, rf := s.typeIn(project, in.Type)
		if rf != nil {
			return 0, nil, rf
		}
		each := max(in.Each, 1)
		var whom []Person
		switch {
		case in.Everyone:
			for _, p := range s.People {
				if slices.Contains(p.Teams, project) {
					whom = append(whom, p)
				}
			}
		default:
			for _, named := range in.People {
				i := slices.IndexFunc(s.People, func(p Person) bool { return p.ID == named || p.Email == named || "@"+p.Handle == named })
				if i < 0 {
					return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "nobody in this organisation is " + named}
				}
				whom = append(whom, s.People[i])
			}
		}
		pattern := or(in.Names, "<type>-<handle>")
		if each > 1 && !strings.Contains(pattern, "<n>") {
			pattern += "-<n>"
		}
		var data []map[string]any
		made := 0
		for _, p := range whom {
			for n := 1; n <= each; n++ {
				name := strings.NewReplacer("<type>", k.Name, "<handle>", p.Handle, "<n>", strconv.Itoa(n)).Replace(pattern)
				item := map[string]any{"person": map[string]string{"id": p.ID, "name": p.Name}, "name": name}
				if !slices.Contains(p.Teams, project) {
					item["status"], item["machine"] = 403, nil
					item["error"] = map[string]any{"status": 403, "code": "forbidden", "detail": p.Name + " is not in this team: put them in it first"}
				} else {
					m := s.ofType(k, name, in.Labels, &api.HeldBy{ID: p.ID, Name: p.Name})
					status := 201
					if s.Slow {
						m.State, status = api.StateStarting, 202
					}
					item["status"], item["machine"], item["error"] = status, s.copyOf(m), nil
					made++
				}
				data = append(data, item)
			}
		}
		return 200, map[string]any{"object": "machine_batch", "project": project, "type": k.ID, "data": data, "made": made, "refused": len(data) - made}, nil
	})
}

func or(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
