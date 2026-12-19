package fakeapi

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"wheelmachine/frontend/cli/api"
)

// Deploy, as the API answers it. A run goes on by being looked at, one step a look: a run ends at the look that finds
// it at its last step, or at a wait.

// deployFake is what the fake keeps of Deploy.
type deployFake struct {
	// Closed answers every route 501 not_open, as the API does until Deploy opens.
	Closed bool
	// Fails makes each run end so, with these words; empty: each goes live.
	Fails string
	// Stuck makes a wait answer that it is still deploying, and a look find it at the step it is at.
	Stuck bool
	// Guess is what detect answers - and GuessAsCode, where it is set, what it answers asked as code (as_code), as code beside a
	// Dockerfile is read then.
	Guess       api.DeployGuess
	GuessAsCode *api.DeployGuess
	// Repos is what can be deployed.
	Repos []api.DeployRepo
	// Log is what the logs say.
	Log string
	// Lines are what an app wrote, line by line, and LinesEach how many of them one answer gives (0: all): asked with
	// since, they are given from where the answer before ended, and the app is not running once all were given.
	Lines     []api.DeployLogLine
	LinesEach int
	// Requests are its request log's lines, RequestsEach how many one answer gives (0: all), and NotKept what the first answer
	// says was not kept: asked with since, they are given from where the answer before ended (its next, how many came before).
	Requests     []api.DeployRequestLine
	RequestsEach int
	NotKept      []api.DeployRequestsNotKept
	// FilesAfter is how many looks at a new deployment of files find it still getting ready: files sent until then are
	// refused, as the API refuses them.
	FilesAfter int
	// RoomAfter is how many looks at a run on its first step find it waiting to start, busy just now, as the API says it:
	// waiting_for "room", and its note.
	RoomAfter int
	// Message is the title of the commit each run fetches, and Runtime what the code of each version that goes live is:
	// empty for none.
	Message, Runtime string
	// Templates are what a deployment can start from: one is deployed by its id, those that open later refused.
	Templates []api.DeployTemplate
	// Commit is what each run of a repository's deployment says it fetched; empty: none.
	Commit string
	// Restarts is what the live run in a deployment's runs says of its app's starts again once it ended by itself: nil for none.
	Restarts *api.DeployRestarts
	// SizeNote is what a deployment read alone - GET, and its wait - says of a cheaper size its last day shows would do: nil for none.
	SizeNote *api.DeploySizeNote
	// Rules is what GET /v1/deploy/rules answers: the defaults while it is nil. Holds answers each of Deploy's writes as the API
	// answers an agent's call its rules make ask first - 202 with a request of kind deploy, nothing done, kept with the requests
	// (Asks) - which it never answers a key: for what wm and wm-mcp make of one.
	Rules *api.DeployRules
	Holds bool

	list []*api.Deployment
	// each project's autoscaling switch, by its id, and when it was last turned (deploy_autoscale.go)
	autoscale   map[string]bool
	autoscaleAt map[string]time.Time
	// the deployments whose scaling its person set, by id: the switch never takes one past its Most (deploy_autoscale.go)
	scalingSet map[string]bool
	// the projects made empty, alone, the oldest first
	alone []*api.DeployProject
	// the copies made of each project's Production, by project, the oldest first (deploy_envs.go)
	envs map[string][]api.DeployEnvironment
	runs map[string][]api.DeployRun
	// the state each deployment paused was in before, by its id, until it is resumed
	pausedFrom map[string]string
	sent       map[string][]string
	asked      []api.DeploymentCreate
	// how many times each deployment's GitLab webhook was given a new token
	hooks map[string]int
	// the changes that wait for Deploy, and those being deployed, the oldest first (deploy_changes.go)
	changes []*api.DeployChange
	// each deployment's variables as they are live, by name (deploy_vars.go)
	vars map[string]map[string]varIs
	// the address of each service added to a project, or made with one from a template, by its id: the first of a project
	// made alone at its project's, every other at its own name and its project's (deploy_services.go)
	addresses map[string]string
	// what each service added to a project was added with, oldest first
	added []api.DeployServiceCreate
	// each scheduled job's runs, the newest first; and how each run ends, the next time its runs are read: JobEnds - succeeded
	// when empty - with JobExit and JobTail
	jobRuns map[string][]*api.DeployJobRun
	JobEnds string
	JobExit int
	JobTail string
	// GitHubOwner is the GitHub account a project is put on (POST /v1/deploy/projects/{id}/github): acme when empty; and
	// GitHubLater refuses it, as the API does until it opens
	GitHubOwner string
	GitHubLater bool
	// what each project put on GitHub was asked with, oldest first
	gitHubAsked []map[string]any
	// PushFails makes each push of a version as an image fail, with these words; empty: each is pushed (deploy_images.go). Then
	// each deployment's newest push, and what each push was asked, the oldest first
	PushFails string
	pushes    map[string]*api.DeployImage
	pushAsked []api.PushImage
}

// The steps a run goes through once it has what it needs.
var deployRunSteps = []string{"machine", "fetch", "build", "start", "check", "open"}

// The steps of a deployment's run under way: those, and its command before it starts after its build where it has one - but
// in a run that starts a version made before (a rollback, a restart, a copy's first), which never runs it, as the API says.
func runStepsOf(d *api.Deployment) []string {
	if d.BeforeStart == nil || *d.BeforeStart == "" || d.Run == nil || d.Run.Why == "rollback" || d.Run.Why == "restart" || d.Run.Why == "copy" {
		return deployRunSteps
	}
	at := slices.Index(deployRunSteps, "build") + 1
	return slices.Concat(deployRunSteps[:at], []string{api.DeployStepBefore}, deployRunSteps[at:])
}

// DeployFiles is what a deployment was last sent, by path.
func (s *Server) DeployFiles(deployment string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.Deploy.sent[deployment])
}

// DeployAsked is what each deployment was made with, oldest first.
func (s *Server) DeployAsked() []api.DeploymentCreate {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.Deploy.asked)
}

func (s *Server) deployRoutes(mux *http.ServeMux) {
	s.Deploy.runs, s.Deploy.sent, s.Deploy.hooks, s.Deploy.addresses = map[string][]api.DeployRun{}, map[string][]string{}, map[string]int{}, map[string]string{}
	s.Deploy.Guess = api.DeployGuess{Object: "deploy_guess", Runtime: "node", Build: "npm ci", Start: "npm start", Port: 3000}
	s.Deploy.Templates = fakeTemplates()
	for pattern, fn := range map[string]http.HandlerFunc{
		"GET /v1/deployments":                                                    s.listDeployments,
		"POST /v1/deployments":                                                   s.createDeployment,
		"POST /v1/deployments/detect":                                            s.detectDeployment,
		"GET /v1/deployments/repos":                                              s.deployRepos,
		"GET /v1/deployments/branches":                                           s.deployBranches,
		"GET /v1/deploy/projects/{deploy_project_id}/metrics":                    s.deployProjectMetrics,
		"GET /v1/deployments/{deployment_id}":                                    s.getDeployment,
		"PATCH /v1/deployments/{deployment_id}":                                  s.updateDeployment,
		"DELETE /v1/deployments/{deployment_id}":                                 s.deleteDeployment,
		"POST /v1/deployments/{deployment_id}/redeploy":                          s.redeploy,
		"POST /v1/deployments/{deployment_id}/rollback":                          s.rollback,
		"POST /v1/deployments/{deployment_id}/restart":                           s.restart,
		"POST /v1/deployments/{deployment_id}/pause":                             s.pauseDeployment,
		"POST /v1/deployments/{deployment_id}/resume":                            s.resumeDeployment,
		"PUT /v1/deployments/{deployment_id}/files":                              s.deploymentFiles,
		"GET /v1/deployments/{deployment_id}/wait":                               s.waitDeployment,
		"GET /v1/deployments/{deployment_id}/runs":                               s.deploymentRuns,
		"GET /v1/deployments/{deployment_id}/logs":                               s.deploymentLogs,
		"GET /v1/deployments/{deployment_id}/metrics":                            s.deploymentMetrics,
		"GET /v1/deployments/{deployment_id}/push-hook":                          s.deploymentPushHook,
		"POST /v1/deployments/{deployment_id}/push-hook":                         s.deploymentPushHook,
		"GET /v1/deployments/{deployment_id}/image":                              s.deploymentImage,
		"POST /v1/deployments/{deployment_id}/image":                             s.pushDeploymentImage,
		"GET /v1/deploy/projects":                                                s.listDeployProjects,
		"POST /v1/deploy/projects":                                               s.createDeployProject,
		"GET /v1/deploy/projects/{deploy_project_id}":                            s.getDeployProject,
		"DELETE /v1/deploy/projects/{deploy_project_id}":                         s.deleteDeployProject,
		"GET /v1/deploy/projects/{deploy_project_id}/changes":                    s.listDeployChanges,
		"DELETE /v1/deploy/projects/{deploy_project_id}/changes/{change_id}":     s.discardDeployChange,
		"PATCH /v1/deploy/projects/{deploy_project_id}/services/{deployment_id}": s.stageDeployChange,
		"POST /v1/deploy/projects/{deploy_project_id}/deploy":                    s.deployChanges,
		"POST /v1/deploy/projects/{deploy_project_id}/github":                    s.putProjectOnGitHub,
		addServiceRoute: s.addDeployService,
		"GET /v1/deploy/projects/{deploy_project_id}/environments":                        s.listDeployEnvs,
		"POST /v1/deploy/projects/{deploy_project_id}/environments":                       s.createDeployEnv,
		"GET /v1/deploy/projects/{deploy_project_id}/environments/{environment_id}":       s.getDeployEnv,
		"DELETE /v1/deploy/projects/{deploy_project_id}/environments/{environment_id}":    s.deleteDeployEnv,
		"GET /v1/deploy/projects/{deploy_project_id}/vars":                                s.listDeployVars,
		"POST /v1/deploy/projects/{deploy_project_id}/vars":                               s.addDeployVar,
		"PATCH /v1/deploy/projects/{deploy_project_id}/vars/{name}":                       s.changeDeployVar,
		"DELETE /v1/deploy/projects/{deploy_project_id}/vars/{name}":                      s.removeDeployVar,
		"GET /v1/deploy/names/{label}":                                                    s.deployName,
		"GET /v1/deploy/activity":                                                         s.deployActivity,
		"GET /v1/deploy/templates":                                                        s.deployTemplates,
		"GET /v1/deploy/rules":                                                            s.deployRules,
		"POST /v1/deploy/projects/{deploy_project_id}/services/{deployment_id}/runs":      s.runDeployJob,
		"GET /v1/deploy/projects/{deploy_project_id}/services/{deployment_id}/runs":       s.deployJobRuns,
		"GET /v1/deploy/projects/{deploy_project_id}/services/{deployment_id}/terminal":   s.serviceTerminal,
		"POST /v1/deploy/projects/{deploy_project_id}/services/{deployment_id}/instances": s.changeInstances,
		"GET " + diskRoute:    s.getDeployDisk,
		"PUT " + diskRoute:    s.putDeployDisk,
		"DELETE " + diskRoute: s.removeDeployDisk,

		"PUT /v1/deploy/projects/{deploy_project_id}/services/{deployment_id}/scaling": s.setDeployScaling,
		"GET /v1/deploy/projects/{deploy_project_id}/autoscaling":                      s.getDeployAutoscaling,
		"PUT /v1/deploy/projects/{deploy_project_id}/autoscaling":                      s.putDeployAutoscaling,
	} {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			s.mu.Lock()
			closed := s.Deploy.Closed
			s.mu.Unlock()
			if closed {
				refuse(w, r, Refusal{Status: 501, Code: "not_open", Detail: "Deploy is not open yet"})
				return
			}
			if s.held(w, r, pattern) {
				return
			}
			fn(w, r)
		})
	}
}

// HoldDeployCalls sets Holds: each of Deploy's writes answered as an agent's call its rules make ask first, or not.
func (s *Server) HoldDeployCalls(hold bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Deploy.Holds = hold
}

// Deploy's writes that an agent's rules may make wait for approval: the rule each meets here, and what it does in words - of a
// service, named after them where they end in a space.
var deployHeld = map[string]struct{ rule, what string }{
	"POST /v1/deployments":                                                            {api.DeployRuleServices, "Deploy "},
	"PATCH /v1/deployments/{deployment_id}":                                           {api.DeployRuleProd, "Change "},
	"DELETE /v1/deployments/{deployment_id}":                                          {api.DeployRuleDelete, "Delete "},
	"POST /v1/deployments/{deployment_id}/redeploy":                                   {api.DeployRuleProd, "Redeploy "},
	"POST /v1/deployments/{deployment_id}/rollback":                                   {api.DeployRuleRollback, "Roll back "},
	"POST /v1/deployments/{deployment_id}/restart":                                    {api.DeployRuleProd, "Restart "},
	"POST /v1/deployments/{deployment_id}/push-hook":                                  {api.DeployRuleProd, "Give a new webhook token to "},
	"POST /v1/deployments/{deployment_id}/domains":                                    {api.DeployRuleProd, "Add a domain to "},
	"DELETE /v1/deployments/{deployment_id}/domains/{domain}":                         {api.DeployRuleProd, "Take a domain off "},
	"POST /v1/deployments/{deployment_id}/tcp-ports":                                  {api.DeployRuleProd, "Add a TCP port to "},
	"DELETE /v1/deployments/{deployment_id}/tcp-ports/{port}":                         {api.DeployRuleProd, "Take a TCP port off "},
	"PATCH /v1/deploy/projects/{deploy_project_id}/services/{deployment_id}":          {api.DeployRuleProd, "Change "},
	"DELETE /v1/deploy/projects/{deploy_project_id}/changes/{change_id}":              {api.DeployRuleProd, "Discard a change of "},
	"POST /v1/deploy/projects/{deploy_project_id}/deploy":                             {api.DeployRuleProd, "Deploy the changes that wait in "},
	"POST /v1/deploy/projects":                                                        {api.DeployRuleServices, "Make a project"},
	addServiceRoute:                                                                   {api.DeployRuleServices, "Add a service"},
	"PATCH /v1/deploy/projects/{deploy_project_id}":                                   {api.DeployRuleProd, "Change a project's settings"},
	"PUT /v1/deploy/projects/{deploy_project_id}/alerts":                              {api.DeployRuleProd, "Change a project's alerts"},
	"PATCH /v1/deploy/projects/{deploy_project_id}/chats/{chat_id}":                   {api.DeployRuleProd, "Change a chat a project's alerts go to"},
	"DELETE /v1/deploy/projects/{deploy_project_id}/chats/{chat_id}":                  {api.DeployRuleProd, "Take away a chat a project's alerts go to"},
	"POST /v1/deploy/projects/{deploy_project_id}/chats/{chat_id}/test":               {api.DeployRuleProd, "Send a test to a chat a project's alerts go to"},
	"DELETE /v1/deploy/projects/{deploy_project_id}":                                  {api.DeployRuleDelete, "Delete a project and everything in it"},
	"POST /v1/deploy/projects/{deploy_project_id}/vars":                               {api.DeployRuleProd, "Add a variable at the next Deploy"},
	"PATCH /v1/deploy/projects/{deploy_project_id}/vars/{name}":                       {api.DeployRuleProd, "Change a variable at the next Deploy"},
	"DELETE /v1/deploy/projects/{deploy_project_id}/vars/{name}":                      {api.DeployRuleProd, "Take a variable off at the next Deploy"},
	"POST /v1/deploy/projects/{deploy_project_id}/services/{deployment_id}/instances": {api.DeployRuleScale, "Change how many instances run of "},

	"PUT /v1/deploy/projects/{deploy_project_id}/services/{deployment_id}/scaling": {api.DeployRuleScale, "Change how %s scales"},
}

// A write of Deploy's held as an agent's call, when Holds: answered 202 with its request, nothing done. False for any other.
func (s *Server) held(w http.ResponseWriter, r *http.Request, pattern string) bool {
	h, write := deployHeld[pattern]
	s.mu.Lock()
	defer s.mu.Unlock()
	if !write || !s.Deploy.Holds {
		return false
	}
	if h.rule == api.DeployRuleScale && s.Deploy.Rules != nil && s.Deploy.Rules.Rules.Scale == api.AgentsNever {
		refuse(w, r, Refusal{Status: 403, Code: "forbidden", Detail: "Your rules don't let agents scale a service."})
		return true
	}
	body, _ := io.ReadAll(r.Body)
	sent := json.RawMessage("null")
	if len(bytes.TrimSpace(body)) > 0 {
		sent = body
	}
	what, deployment, project := h.what, (*string)(nil), (*string)(nil)
	if strings.HasSuffix(what, " ") {
		what += "a service"
	}
	what = strings.Replace(what, "%s", "a service", 1)
	for _, d := range s.Deploy.list {
		if d.ID == r.PathValue("deployment_id") {
			what, deployment, project = h.what+d.Name, api.Ptr(d.ID), d.DeployProject
			// (one whose words name the service inside them)
			if strings.Contains(h.what, "%s") {
				what = strings.Replace(h.what, "%s", d.Name, 1)
			}
		}
	}
	if p := r.PathValue("deploy_project_id"); p != "" {
		project = api.Ptr(p)
	}
	if pattern == addServiceRoute {
		// (a service added: named as the API names it, by the name it is to have - deploy_services.go)
		var asked api.DeployServiceCreate
		_ = json.Unmarshal(body, &asked)
		what = "Add the service " + s.serviceName(asked)
	}
	now, who := s.Now().UTC(), s.personName()
	q := api.Request{ID: s.newID("rq_"), Object: "request", Kind: api.RequestDeploy, Way: "agent", Holder: who, Receiver: who, AskedBy: who,
		State: "waiting", WaitingOn: &api.WaitingOn{Who: "person"}, CreatedAt: now, ExpiresAt: now.Add(24 * time.Hour), Rule: api.Ptr(h.rule),
		What: &what, Call: &api.RequestCall{Method: r.Method, Path: r.URL.RequestURI(), Body: sent}, Agent: &api.RequestAgent{Name: "Build Helper", Kind: "known"},
		Deployment: deployment, DeployProject: project}
	s.Asks = append(s.Asks, q)
	w.Header().Set("Location", "/v1/requests/"+q.ID)
	reply(w, 202, q)
	return true
}

// What agents may do on Deploy by themselves: Rules, else the defaults.
func (s *Server) deployRules(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rules := api.DeployRules{Object: "deploy_rules", Rules: api.DeployRuleSet{Preview: api.AgentsAlone, Prod: api.AgentsAlone, Rollback: api.AgentsAlone,
		Scale: api.AgentsAlone, Limit: api.AgentsAsk, Services: api.AgentsAlone, Delete: api.AgentsAsk, Terminal: api.AgentsNever}}
	if s.Deploy.Rules != nil {
		rules = *s.Deploy.Rules
	}
	reply(w, 200, rules)
}

// The deployment a route names, or nil once it is answered. The caller holds s.mu.
func (s *Server) deploymentAt(w http.ResponseWriter, r *http.Request) *api.Deployment {
	id := r.PathValue("deployment_id")
	for _, d := range s.Deploy.list {
		if d.ID == id {
			return d
		}
	}
	refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such deployment"})
	return nil
}

// A new run of a deployment. The caller holds s.mu.
func (s *Server) beginDeployRun(d *api.Deployment, why, step string) {
	run := api.DeployRun{Object: "deploy_run", ID: s.newID("dpr_"), Why: why, State: "working", Step: step, Who: fakeDeployWho, CreatedAt: s.Now().UTC()}
	if s.Deploy.Commit != "" && why != "files" && why != "rollback" && why != "restart" {
		run.Commit = api.Ptr(s.Deploy.Commit)
	}
	d.Run = &run
	s.Deploy.runs[d.ID] = append([]api.DeployRun{run}, s.Deploy.runs[d.ID]...)
	if d.State != api.DeployLive {
		d.State = api.DeployBuilding
	}
}

// One look at a run under way: it goes on a step, and ends at its last. The caller holds s.mu.
func (s *Server) goOn(d *api.Deployment, toEnd bool) {
	if d.State == api.DeployWaitingForFiles && d.Run != nil && d.Run.Step == api.DeployStepMachine {
		if s.Deploy.FilesAfter--; s.Deploy.FilesAfter <= 0 {
			d.Run.Step = "files"
		}
		return
	}
	if s.Deploy.Stuck || d.Run == nil || d.Run.EndedAt != nil || d.State == api.DeployWaitingForFiles {
		return
	}
	if d.Run.Step == api.DeployStepMachine && s.Deploy.RoomAfter > 0 && !toEnd {
		s.Deploy.RoomAfter--
		d.Run.WaitingFor, d.Run.Note = api.Ptr("room"), api.Ptr("Busy just now. It starts by itself as soon as it can.")
		return
	}
	if d.Run.WaitingFor != nil {
		// (room was made: it goes on, saying it waits no more)
		d.Run.WaitingFor, d.Run.Note = nil, nil
	}
	steps := runStepsOf(d)
	at := slices.Index(steps, d.Run.Step)
	if !toEnd && at+1 < len(steps) {
		d.Run.Step = steps[at+1]
		return
	}
	now := s.Now().UTC()
	d.Run.EndedAt = &now
	// (its steps up to the one it is at, a second each, the last ending now)
	last := max(at, 0)
	d.Run.Steps = nil
	for i, step := range steps[:last+1] {
		began, ended := now.Add(time.Duration(i-last-1)*time.Second), now.Add(time.Duration(i-last)*time.Second)
		d.Run.Steps = append(d.Run.Steps, api.DeployStep{Step: step, State: "done", StartedAt: began, EndedAt: &ended})
	}
	if s.Deploy.Message != "" {
		d.Run.Message = api.Ptr(s.Deploy.Message)
	}
	if s.Deploy.Fails != "" {
		d.Run.Steps[last].State = "failed"
		d.Run.State, d.Run.Failure = "failed", api.Ptr(s.Deploy.Fails)
		if d.State != api.DeployLive {
			d.State = api.DeployFailed
		}
	} else {
		d.Run.State, d.State, d.LiveAt = "live", api.DeployLive, &now
		if s.Deploy.Runtime != "" {
			d.Runtime = api.Ptr(s.Deploy.Runtime)
		}
		// (the address of its project's name - here its own - or, for a service added to a project, its own: deploy_services.go;
		// none for a worker or a job)
		if d.RunsAs == "" || d.RunsAs == api.DeployRunsApp {
			d.URL = api.Ptr(s.addressOf(d))
		}
		// (the version live now its run's, which built in 12 s here - a rollback building nothing)
		d.LiveRun, d.Run.Live = api.Ptr(d.Run.ID), true
		if d.Run.RollbackTo == nil {
			d.Run.BuildS = api.Ptr(12)
		}
		for i := range s.Deploy.runs[d.ID] {
			s.Deploy.runs[d.ID][i].Live = false
		}
	}
	s.Deploy.runs[d.ID][0] = *d.Run
	// (the versions it keeps: the live one and the two before it)
	live := 0
	for i := range s.Deploy.runs[d.ID] {
		r := &s.Deploy.runs[d.ID][i]
		r.Kept = r.State == "live" && live < 3
		if r.Kept {
			live++
		}
	}
	d.Run.Kept = s.Deploy.runs[d.ID][0].Kept
	// (the changes it deployed applied, or waiting again)
	s.settleChanges(d)
}

func text(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (s *Server) listDeployments(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []*api.Deployment{}
	for _, d := range slices.Backward(s.Deploy.list) {
		if p := r.URL.Query().Get("project"); p == "" || p == d.Project {
			out = append(out, d)
		}
	}
	reply(w, 200, map[string]any{"object": "list", "data": out, "next": nil})
}

func (s *Server) createDeployment(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	var in api.DeploymentCreate
	if !decode(w, r, &in, false) {
		return
	}
	s.once(w, r, body, func() (int, any, *Refusal) {
		if refused := variablesRefused(in.Variables, in.Secrets); refused != nil {
			return 0, nil, refused
		}
		// (what was asked, kept as it came: a template's defaults are the API's, not the caller's)
		asked := in
		src := in.Source
		kinds := 0
		for _, given := range []bool{src.Connection != "" || src.Repo != "", src.URL != "", src.Upload, src.Image != ""} {
			if given {
				kinds++
			}
		}
		// (a template, as the API takes one: its own files, and what it says of how it builds and starts where nothing is said)
		var tpl *api.DeployTemplate
		if in.Template != "" {
			if kinds != 0 || in.Branch != "" {
				return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "a template brings its own files: leave source and branch out"}
			}
			s.mu.Lock()
			for _, t := range s.Deploy.Templates {
				if t.ID == in.Template {
					tpl = &t
				}
			}
			s.mu.Unlock()
			switch {
			case tpl == nil:
				return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "there is no template " + in.Template + ": GET /v1/deploy/templates lists them"}
			case !tpl.Available:
				why := text(tpl.OpensLater)
				if why != "" {
					why = strings.ToLower(why[:1]) + why[1:]
				}
				return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: tpl.Name + " opens later: it " + why + "."}
			case len(tpl.Services) > 0:
				return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: tpl.Name + " is a project of several services: make a project from it (POST /v1/deploy/projects)"}
			}
			src.Upload, kinds = true, 1
			if in.Build == "" {
				in.Build = text(tpl.Build)
			}
			if in.Start == "" {
				in.Start = text(tpl.Start)
			}
			if in.Port == 0 && tpl.Port != nil {
				in.Port = *tpl.Port
			}
			in.Name = or(in.Name, text(tpl.DefaultName))
			if tpl.RunsAs != nil {
				in.RunsAs = *tpl.RunsAs
			}
		}
		runsAs := or(in.RunsAs, api.DeployRunsApp)
		if runsAs != api.DeployRunsApp && in.Port != 0 {
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "a worker or a job has no web address: leave port out"}
		}
		if runsAs != api.DeployRunsJob && (in.Schedule != "" || in.TimeLimitS != 0) {
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "schedule is for a scheduled job"}
		}
		if no := healthTimeoutRefused(runsAs, in.HealthTimeoutS); no != nil {
			return 0, nil, no
		}
		if no := idleAfterRefused(idleAfterSaid(in.IdleAfterS), runsAs, in.Type != "", in.KeepAwake, !keptAwake(in.KeepAwake, runsAs)); no != nil {
			return 0, nil, no
		}
		if kinds != 1 || (src.Repo == "") != (src.Connection == "") {
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "say which code: one of a connection and a repository, an address, files, a template or an image"}
		}
		// (one that runs an image - of an image, or built from its Dockerfile - runs its image's own command on the port its image
		// says, where none is given, and builds nothing of its own)
		images := src.Image != "" || in.Dockerfile != ""
		switch {
		case (src.Username == "") != (src.PasswordSecret == "") || src.Image == "" && src.Username != "":
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "a private image is signed in to with both: username and password_secret"}
		case src.Image != "" && (in.Dockerfile != "" || in.Build != "" || in.Branch != ""):
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "an image is built already: leave dockerfile, build and branch out"}
		case in.Dockerfile != "" && in.Build != "":
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "its Dockerfile says how it builds: leave build out"}
		case images && in.Reach != nil && in.Reach.To != api.DeployReachEverything:
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "A service run from an image reaches everything for now: what it can reach can be narrowed for code."}
		case !images && (strings.TrimSpace(in.Start) == "" || runsAs == api.DeployRunsApp && in.Port < 1):
			return 0, nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "say how the app starts, and on which port"}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		name := api.SourceName(src.Repo, src.URL)
		if src.Image != "" {
			name = api.ImageName(src.Image)
		}
		d := &api.Deployment{Object: "deployment", ID: s.newID("dep_"), Name: or(in.Name, name), Project: or(in.Project, "prj_first"), Kind: "production",
			Build: api.Ptr(in.Build), Start: api.Ptr(in.Start), Port: in.Port, KeepAwake: keptAwake(in.KeepAwake, runsAs), Secrets: in.Secrets,
			PortFromImage: images && runsAs == api.DeployRunsApp && in.Port == 0, CreatedAt: s.Now().UTC(), UpdatedAt: s.Now().UTC(), RunsAs: runsAs,
			Reach: reachKept(in.Reach), UploadLimitMB: in.UploadLimitMB}
		d.IdleAfterS = idleAfterOf(d, in.IdleAfterS)
		if in.Dockerfile != "" {
			d.Dockerfile = api.Ptr(in.Dockerfile)
		}
		if in.HealthTimeoutS != 0 {
			d.HealthTimeoutS = api.Ptr(in.HealthTimeoutS)
		}
		command, no := beforeStartAsked(d, in.BeforeStart)
		if no != nil {
			return 0, nil, no
		}
		d.BeforeStart = command
		framework := ""
		if tpl != nil {
			framework = text(tpl.Framework)
		}
		d.Plan = planOf(in.Plan, in.CPUs, in.Type, fitsOf(framework, src.Image, in.Dockerfile, in.Build))
		d.Estimate = s.estimateOf(d.Plan)
		if runsAs == api.DeployRunsJob {
			d.TimeLimitS = api.Ptr(3600)
			if in.TimeLimitS != 0 {
				d.TimeLimitS = api.Ptr(in.TimeLimitS)
			}
			if in.Schedule != "" {
				d.Schedule = api.Ptr(in.Schedule)
			}
		}
		if tpl != nil {
			d.Template, d.Framework = api.Ptr(tpl.ID), tpl.Framework
		}
		// (the service of a project of its own, in its Production, as the API makes it: each of the deployment's own id)
		own := strings.TrimPrefix(d.ID, "dep_")
		d.DeployProject, d.Environment = api.Ptr("dpj_"+own), api.Ptr("den_"+own)
		if in.Disk != nil {
			k, no := diskAsked(in.Disk, nil, s.Now().UTC())
			if no != nil {
				return 0, nil, no
			}
			d.Disk = k
		}
		d.Scaling = s.scalingAtFirst(d)
		if d.Secrets == nil {
			d.Secrets = []string{}
		}
		switch {
		case src.Upload:
			d.Source.Kind = "upload"
		case src.Image != "":
			d.Source.Kind, d.Source.Image = "image", api.Ptr(src.Image)
			if src.Username != "" {
				d.Source.Username, d.Source.PasswordSecret = api.Ptr(src.Username), api.Ptr(src.PasswordSecret)
			}
		case src.URL != "":
			d.Source.Kind, d.Source.URL = "url", api.Ptr(src.URL)
		default:
			d.Source.Kind, d.Source.Connection, d.Source.Repo = "repo", api.Ptr(src.Connection), api.Ptr(src.Repo)
			for _, rp := range s.Deploy.Repos {
				if rp.Connection == src.Connection && rp.Repo == src.Repo && rp.Provider != "" {
					d.Source.Provider = api.Ptr(rp.Provider)
				}
			}
		}
		watch, no := watchAsked(d, in.Watch)
		if no != nil {
			return 0, nil, no
		}
		d.Watch = watch
		s.beginDeployRun(d, "first", "machine")
		// (a template's files are sent by the API itself: nothing waits for them)
		if src.Upload && tpl == nil {
			d.State, d.Run.Step = api.DeployWaitingForFiles, "files"
			if s.Deploy.FilesAfter > 0 {
				d.Run.Step = api.DeployStepMachine
			}
		}
		s.Deploy.list = append(s.Deploy.list, d)
		s.Deploy.asked = append(s.Deploy.asked, asked)
		return 201, d, nil
	})
}

// A deployment's plan as the API says it: the size it was made at, by its plan (a size by an old ID, std-2c4g, or by its name
// before, 2c4g, is ultra-2x-4gb), or Ultra at its CPUs, or where none of them is said the smallest that fits what it is (fitsOf);
// nil for one made from a team's type, whose size the type says (not known here). Paid by the second as it runs.
func planOf(plan *api.DeployPlanCreate, cpus int, typ string, fits string) *api.DeployPlan {
	switch {
	case plan != nil && plan.Size != "":
		return &api.DeployPlan{Kind: kindOf(canonicalSize(plan.Size)), Size: canonicalSize(plan.Size)}
	case cpus > 0:
		return &api.DeployPlan{Kind: api.SizeUltra, Size: "ultra-" + strconv.Itoa(cpus) + "x-" + strconv.Itoa(2*cpus) + "gb"}
	case typ != "":
		return nil
	}
	return &api.DeployPlan{Kind: kindOf(fits), Size: fits}
}

// The smallest size that fits what a deployment is, as the API makes one that names no size: Standard CPU 4X · 1 GB for Next.js,
// Go, Rust and a build of a Dockerfile - and, where nothing says what it is built with, for a build that runs go build, cargo
// build or a build of JavaScript; Ultra CPU 2X · 4 GB for MySQL's image; Standard CPU 2X · 512 MB for everything else.
func fitsOf(framework, image, dockerfile, build string) string {
	switch {
	case framework == "next" || framework == "go" || framework == "rust":
		return "standard-4x-1gb"
	case framework != "":
		return "standard-2x-512mb"
	case strings.Contains(image, "mysql"):
		return "ultra-2x-4gb"
	case image != "":
		return "standard-2x-512mb"
	case dockerfile != "" || fitsMore.MatchString(build):
		return "standard-4x-1gb"
	}
	return "standard-2x-512mb"
}

// A build that runs Go's, Rust's or a build of JavaScript, as the API reads one (fitsOf).
var fitsMore = regexp.MustCompile(`(?:^|[\s;&|(])(?:go\s+build|cargo\s+build|(?:npm|pnpm|yarn|bun)(?:\s+run)?\s+build|(?:npx\s+|bunx\s+)?next\s+build)\b`)

// The address of a deployment's project's name, as the API gives it: here each project is called as its deployment is.
func nameAddress(d *api.Deployment) string {
	return "https://" + strings.ToLower(d.Name) + ".run.wheelmachine.ai"
}

// A deployment as its deploy project, as the API answers one: here each deployment is the service of a project of its own,
// in its Production - and, `whole`, with its environment, the deployment itself and its one instance. The caller holds s.mu.
func deployProjectOf(d *api.Deployment, whole bool) api.DeployProject {
	p := api.DeployProject{Object: "deploy_project", ID: text(d.DeployProject), Name: d.Name, Project: d.Project, Place: d.Region,
		State: api.Ptr(d.State), URL: d.URL, Address: api.Ptr(nameAddress(d)), CreatedAt: d.CreatedAt}
	if d.Run != nil {
		p.LastDeploy = &api.DeployProjectDeploy{Run: d.Run.ID, Service: d.ID, Why: d.Run.Why, State: d.Run.State, Who: fakeDeployWho, At: d.Run.CreatedAt}
	}
	if whole {
		p.Environments = []api.DeployEnvironment{{Object: "deploy_environment", ID: text(d.Environment), Name: "production", Kind: "production",
			CreatedAt: d.CreatedAt}}
		p.Services = []api.Deployment{*d}
		p.Instances = []api.DeployInstance{{Object: "deploy_instance", Service: d.ID, Number: 1, Kind: "first", CreatedAt: d.CreatedAt}}
	}
	return p
}

// Who did what Deploy's activity says here: you.
var fakeDeployWho = api.DeployWho{Kind: "person", Name: "You"}

// Deploy's activity, as the API answers it: each deployment's first deploy, by you, the newest first, a page at a time - of one
// project, of people or agents alone, and those whose words hold a search.
func (s *Server) deployActivity(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := r.URL.Query()
	who := q.Get("who")
	if who != "" && who != "everyone" && who != "people" && who != "agents" {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "who is everyone, people or agents"})
		return
	}
	limit := 50
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 {
		limit = n
	}
	after, _ := strconv.Atoi(q.Get("after"))
	out := []api.DeployEvent{}
	for i, d := range slices.Backward(s.Deploy.list) {
		n, what := i+1, "Deployed "+d.Name
		if who == "agents" || after > 0 && n >= after || q.Get("project") != "" && text(d.DeployProject) != q.Get("project") ||
			!strings.Contains(strings.ToLower(what), strings.ToLower(q.Get("search"))) {
			continue
		}
		e := api.DeployEvent{Object: "deploy_event", ID: strconv.Itoa(n), At: d.CreatedAt, Action: "deploy.create", What: what, Who: fakeDeployWho,
			Project: &api.DeployEventPart{ID: text(d.DeployProject), Name: api.Ptr(d.Name)}, Service: api.DeployEventPart{ID: d.ID, Name: api.Ptr(d.Name)}}
		if d.Run != nil {
			e.Run = api.Ptr(d.Run.ID)
			e.Result = &api.DeployResult{State: "deploying", Progress: api.Ptr(0), Words: "Deploying 0%"}
		}
		out = append(out, e)
	}
	var next *string
	if len(out) > limit {
		next, out = api.Ptr(out[limit-1].ID), out[:limit]
	}
	// (the agents' calls waiting that the reader may decide: none to a key)
	reply(w, 200, map[string]any{"object": "list", "data": out, "next": next, "waiting": []api.Request{}})
}

func (s *Server) listDeployProjects(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []api.DeployProject{}
	for _, p := range slices.Backward(s.Deploy.alone) {
		listed, _ := s.projectView(p.ID, false)
		out = append(out, listed)
	}
	// (a project made around a deployment once, however many services were added to it since: deploy_services.go)
	for _, d := range slices.Backward(s.Deploy.list) {
		if ownProject(d) {
			listed, _ := s.projectView(text(d.DeployProject), false)
			out = append(out, listed)
		}
	}
	reply(w, 200, map[string]any{"object": "list", "data": out, "next": nil})
}

func (s *Server) getDeployProject(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projectView(r.PathValue("deploy_project_id"), true)
	if !ok {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such deploy project"})
		return
	}
	reply(w, 200, p)
}

// Whether a project here has this name: one made alone, or a deployment's own. The caller holds s.mu.
func (s *Server) deployProjectNamed(name string) bool {
	return slices.ContainsFunc(s.Deploy.alone, func(p *api.DeployProject) bool { return p.Name == name }) ||
		slices.ContainsFunc(s.Deploy.list, func(d *api.Deployment) bool { return ownProject(d) && strings.EqualFold(d.Name, name) })
}

// A project's name as the API takes one: small letters, digits and single dashes, at most 40.
func deployProjectNameOK(name string) bool {
	if name == "" || len(name) > 40 || strings.HasPrefix(name, "-") || strings.HasSuffix(name, "-") || strings.Contains(name, "--") {
		return false
	}
	return !strings.ContainsFunc(name, func(c rune) bool { return !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') })
}

// A project made alone: in its Production, at its name's address - empty, or with a template's services, each deployed at once
// (deploy_services.go).
func (s *Server) createDeployProject(w http.ResponseWriter, r *http.Request) {
	var in api.DeployProjectCreate
	if !decode(w, r, &in, false) {
		return
	}
	if !deployProjectNameOK(in.Name) {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "Small letters, digits and single dashes, at most 40."})
		return
	}
	if in.Place != "" && in.Place != "helsinki" {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "That place is not open: choose one of the places listed."})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var tpl *api.DeployTemplate
	if in.Template != "" {
		for _, t := range s.Deploy.Templates {
			if t.ID == in.Template {
				tpl = &t
			}
		}
		switch {
		case tpl == nil:
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "there is no template " + in.Template + ": GET /v1/deploy/templates lists them"})
			return
		case !tpl.Available:
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: opensLaterWords(tpl)})
			return
		}
	}
	var blocks []fakeBlock
	if in.Blocks != nil {
		if in.Template != "" {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "Give blocks or a template, not both."})
			return
		}
		var no *Refusal
		if blocks, no = s.blocksChecked(in.Blocks); no != nil {
			refuse(w, r, *no)
			return
		}
	}
	if s.deployProjectNamed(in.Name) {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "You have a project called " + in.Name + " already."})
		return
	}
	now := s.Now().UTC()
	p := &api.DeployProject{Object: "deploy_project", ID: s.newID("dpj_"), Name: in.Name, Project: or(in.Project, "prj_1"),
		Address: api.Ptr("https://" + in.Name + ".run.wheelmachine.ai"), CreatedAt: now,
		Environments: []api.DeployEnvironment{{Object: "deploy_environment", ID: s.newID("den_"), Name: "production", Kind: "production", CreatedAt: now}},
		Services:     []api.Deployment{}, Instances: []api.DeployInstance{}}
	if in.Place != "" {
		p.Place = api.Ptr(in.Place)
	}
	s.Deploy.alone = append(s.Deploy.alone, p)
	w.Header().Set("Location", "/v1/deploy/projects/"+p.ID)
	if tpl != nil || len(blocks) > 0 {
		if tpl != nil {
			s.templateProject(p, tpl)
		} else {
			s.blocksProject(p, blocks)
		}
		whole, _ := s.projectView(p.ID, true)
		reply(w, 201, whole)
		return
	}
	reply(w, 201, p)
}

// A project deleted, every deployment of it with it.
func (s *Server) deleteDeployProject(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("deploy_project_id")
	// (one with a service that has a disk deleted only with its name, as every file on its disks goes with it)
	if p, ok := s.projectHereAt(id); ok && r.URL.Query().Get("confirm") != p.name &&
		slices.ContainsFunc(p.services, func(d *api.Deployment) bool { return d.Disk != nil }) {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: disksProject})
		return
	}
	n := len(s.Deploy.alone) + len(s.Deploy.list)
	s.Deploy.alone = slices.DeleteFunc(s.Deploy.alone, func(p *api.DeployProject) bool { return p.ID == id })
	s.Deploy.list = slices.DeleteFunc(s.Deploy.list, func(d *api.Deployment) bool { return text(d.DeployProject) == id })
	s.Deploy.changes = slices.DeleteFunc(s.Deploy.changes, func(x *api.DeployChange) bool { return x.Project == id })
	if len(s.Deploy.alone)+len(s.Deploy.list) == n {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such deploy project"})
		return
	}
	// (its chats go with it)
	delete(s.chats, id)
	w.WriteHeader(204)
}

// Whether a name is free: not a name's shape, Wheelmachine's own, a project's here already, or free.
func (s *Server) deployName(w http.ResponseWriter, r *http.Request) {
	label := r.PathValue("label")
	s.mu.Lock()
	defer s.mu.Unlock()
	out := api.DeployName{Object: "deploy_name", Label: label}
	switch {
	case !deployProjectNameOK(label):
		out.Why = api.Ptr("Small letters, digits and single dashes, at most 40.")
	case slices.Contains([]string{"api", "app", "www", "admin", "docs"}, label) || strings.Contains(label, "wheelmachine"):
		out.Why = api.Ptr("That name is reserved.")
	case s.deployProjectNamed(label):
		out.Why = api.Ptr("That name is taken.")
	default:
		out.Free, out.Address = true, api.Ptr("https://"+label+".run.wheelmachine.ai")
	}
	reply(w, 200, out)
}

func (s *Server) detectDeployment(w http.ResponseWriter, r *http.Request) {
	var in api.DeployDetect
	if !decode(w, r, &in, false) {
		return
	}
	// (an image, by its name alone: the size a deployment of it starts at, as a create of it with none makes it here - fitsOf -
	// and nothing read of it)
	if in.Image != "" {
		if in.Source != nil || in.Files != nil || in.Branch != "" || in.AsCode || in.Reach != nil {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: `give an image alone: {"image": "mysql:8.4"}`})
			return
		}
		reply(w, 200, api.DeployGuess{Object: "deploy_guess", Runtime: "docker", Size: fitsOf("", in.Image, "", "")})
		return
	}
	if in.Source == nil && in.Files == nil {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "say which code"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// (asked as code, what the test set for that, where it set it - as code beside its Dockerfile is; and with the size a
	// deployment of it starts at, where the test does not say it: fitsOf - by its Dockerfile where it is built from one, whatever
	// framework is beside it, as the API says it)
	guess := s.Deploy.Guess
	if in.AsCode && s.Deploy.GuessAsCode != nil {
		guess = *s.Deploy.GuessAsCode
	}
	if guess.Size == "" {
		framework, dockerfile := "", ""
		if guess.Framework != nil && guess.Dockerfile == nil {
			framework = *guess.Framework
		}
		if guess.Dockerfile != nil {
			dockerfile = *guess.Dockerfile
		}
		guess.Size = fitsOf(framework, "", dockerfile, guess.Build)
	}
	reply(w, 200, guess)
}

// JobTemplate is the scheduled job's template, as the API lists it: for a test to add to Templates.
var JobTemplate = api.DeployTemplate{Object: "deploy_template", ID: "job", Name: "Scheduled job", Category: "Jobs", Block: api.Ptr("job"), Kinds: []string{"job"},
	Marks: []string{"python"}, Available: true, Runtime: api.Ptr("python"), Build: api.Ptr(""), Start: api.Ptr("python3 -u job.py"),
	RunsAs: api.Ptr(api.DeployRunsJob), DefaultName: api.Ptr("job"), Files: []string{"job.py", "pyproject.toml"},
	Services: []api.DeployTemplateService{}}

// The templates the fake offers unless a test sets its own: one of each kind of answer - of one service, of several, and one that
// opens later.
func fakeTemplates() []api.DeployTemplate {
	return []api.DeployTemplate{
		{Object: "deploy_template", ID: "nextjs", Name: "Next.js", Category: "Frontend", Block: api.Ptr("frontend"), Kinds: []string{"web"}, Marks: []string{"next"},
			Available: true, Framework: api.Ptr("next"), Runtime: api.Ptr("node"), Build: api.Ptr("npm install && npm run build"),
			Start: api.Ptr("npm start"), Port: api.Ptr(3000), DefaultName: api.Ptr("next-app"), Size: api.Ptr("standard-4x-1gb"),
			Files: []string{".gitignore", "app/layout.js", "app/page.js", "package.json"}, Services: []api.DeployTemplateService{}},
		{Object: "deploy_template", ID: "go", Name: "Go", Category: "Backend", Block: api.Ptr("backend"), Kinds: []string{"api"}, Marks: []string{"go"},
			Available: true, Framework: api.Ptr("go"), Runtime: api.Ptr("go"), Build: api.Ptr("go build -o app ."), Start: api.Ptr("./app"),
			Port: api.Ptr(8080), DefaultName: api.Ptr("go-app"), Size: api.Ptr("standard-4x-1gb"), Files: []string{".gitignore", "go.mod", "main.go"},
			Services: []api.DeployTemplateService{}},
		{Object: "deploy_template", ID: "next-go-api", Name: "Next.js + Go API", Category: "Full stack", Kinds: []string{"web", "api"},
			Marks: []string{"next", "go"}, Available: true, Files: []string{}, Services: []api.DeployTemplateService{
				{Name: "web", Framework: api.Ptr("next"), Runtime: api.Ptr("node"), Build: "npm install && npm run build", Start: "npm start", Port: 3000,
					Size: "standard-4x-1gb", Files: []string{"app/page.js", "package.json"}, Variables: map[string]string{"API_URL": "${{api.ADDRESS}}"}},
				{Name: "api", Framework: api.Ptr("go"), Runtime: api.Ptr("go"), Build: "go build -o app .", Start: "./app", Port: 8080,
					Size: "standard-4x-1gb", Files: []string{"go.mod", "main.go"}, Variables: map[string]string{"WEB_ORIGIN": "${{web.ADDRESS}}"}}}},
		{Object: "deploy_template", ID: "mysql", Name: "MySQL", Category: "Data", Block: api.Ptr("database"), Kinds: []string{"mysql"}, Marks: []string{"mysql"},
			OpensLater: api.Ptr("Needs a private network between services"), Files: []string{}, Services: []api.DeployTemplateService{}},
	}
}

func (s *Server) deployTemplates(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reply(w, 200, map[string]any{"object": "list", "data": s.Deploy.Templates, "next": nil})
}

func (s *Server) deployRepos(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []api.DeployRepo{}
	for _, repo := range s.Deploy.Repos {
		if c := r.URL.Query().Get("connection"); c == "" || c == repo.Connection {
			out = append(out, repo)
		}
	}
	reply(w, 200, map[string]any{"object": "list", "data": out, "next": nil})
}

// A deployment paused, and said so until it is resumed; asked again, the same.
func (s *Server) pauseDeployment(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.deploymentAt(w, r); d != nil {
		if d.State != api.DeployPaused {
			if s.Deploy.pausedFrom == nil {
				s.Deploy.pausedFrom = map[string]string{}
			}
			s.Deploy.pausedFrom[d.ID] = d.State
			d.State = api.DeployPaused
		}
		reply(w, 200, d)
	}
}

func (s *Server) resumeDeployment(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.deploymentAt(w, r); d != nil {
		if d.State == api.DeployPaused {
			d.State = or(s.Deploy.pausedFrom[d.ID], api.DeployLive)
			delete(s.Deploy.pausedFrom, d.ID)
		}
		reply(w, 200, d)
	}
}

func (s *Server) getDeployment(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.deploymentAt(w, r); d != nil {
		s.goOn(d, false)
		reply(w, 200, s.readAlone(d))
	}
}

// A deployment as it is read alone (GET, and its wait): with the note SizeNote says.
func (s *Server) readAlone(d *api.Deployment) api.Deployment {
	v := *d
	v.SizeNote = s.Deploy.SizeNote
	return v
}

func (s *Server) updateDeployment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		api.DeploymentChange
		// (as it was sent: null turns it off, which a pointer cannot tell from its being left out)
		HealthTimeoutS json.RawMessage `json:"health_timeout_s"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	sleeps := !d.KeepAwake
	if in.KeepAwake != nil {
		sleeps = !*in.KeepAwake
	}
	if no := idleAfterRefused(in.IdleAfterS, d.RunsAs, text(d.Type) != "", in.KeepAwake, sleeps); no != nil {
		refuse(w, r, *no)
		return
	}
	if in.UploadLimitMB != nil {
		if refusal := uploadLimitRefused(d, *in.UploadLimitMB); refusal != nil {
			refuse(w, r, *refusal)
			return
		}
	}
	if in.Plan != nil {
		size, no := s.sizeAsked(d, in.Plan)
		if no != nil {
			refuse(w, r, *no)
			return
		}
		d.Plan = &api.DeployPlan{Kind: kindOf(size), Size: size}
		d.Estimate = s.estimateOf(d.Plan)
	}
	if in.HealthTimeoutS != nil {
		after, no := healthTimeoutAsked(d.RunsAs, in.HealthTimeoutS)
		if no != nil {
			refuse(w, r, *no)
			return
		}
		d.HealthTimeoutS = nil
		if n, ok := after.(int); ok {
			d.HealthTimeoutS = api.Ptr(n)
		}
	}
	if in.Watch != nil {
		watch, no := watchAsked(d, *in.Watch)
		if no != nil {
			refuse(w, r, *no)
			return
		}
		d.Watch = watch
	}
	if in.BeforeStart != nil {
		command, no := beforeStartAsked(d, *in.BeforeStart)
		if no != nil {
			refuse(w, r, *no)
			return
		}
		d.BeforeStart = command
	}
	if in.Name != nil {
		d.Name = *in.Name
	}
	if in.Branch != nil {
		d.Branch = in.Branch
	}
	if in.Build != nil {
		d.Build = in.Build
	}
	if in.Start != nil {
		d.Start = in.Start
	}
	if in.Port != nil {
		d.Port = *in.Port
	}
	if in.KeepAwake != nil || in.IdleAfterS != nil {
		// (the time asked; or, where it sleeps on, the one it has - half an hour where it is let sleep with none said)
		after := 0
		switch {
		case in.IdleAfterS != nil:
			after = *in.IdleAfterS
		case !d.KeepAwake && d.IdleAfterS != nil:
			after = *d.IdleAfterS
		}
		if in.KeepAwake != nil {
			d.KeepAwake = *in.KeepAwake
		}
		d.IdleAfterS = idleAfterOf(d, after)
	}
	if in.AutoRoll != nil {
		d.AutoRoll = *in.AutoRoll
	}
	if (in.Schedule != nil || in.TimeLimitS != nil) && d.RunsAs != api.DeployRunsJob {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "schedule is for a scheduled job"})
		return
	}
	if in.Schedule != nil {
		d.Schedule = nil
		if *in.Schedule != "" {
			d.Schedule = api.Ptr(*in.Schedule)
		}
	}
	if in.TimeLimitS != nil {
		d.TimeLimitS = api.Ptr(*in.TimeLimitS)
	}
	if in.Reach != nil {
		d.Reach = reachKept(in.Reach)
	}
	if in.UploadLimitMB != nil {
		d.UploadLimitMB = *in.UploadLimitMB
	}
	reply(w, 200, d)
}

// A command before it starts asked of a deployment, as the API takes it: trimmed, at most 4096 bytes and no NUL, as a start
// command is, and none for a preview, which never runs one - nil for none.
func beforeStartAsked(d *api.Deployment, in string) (*string, *Refusal) {
	switch in = strings.TrimSpace(in); {
	case in == "":
		return nil, nil
	case len(in) > 4096 || strings.ContainsRune(in, 0):
		return nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "before_start is a command of at most 4096 bytes"}
	case d.Kind == "preview":
		return nil, &Refusal{Status: 400, Code: "invalid_request", Detail: "a preview never runs a command before it starts"}
	}
	return &in, nil
}

// Watch paths asked of a deployment, as the API takes them: at most 20, each trimmed, and none empty, of more than 200
// characters, a ! alone or going up a folder - and none for one pushes do not reach - kept as a list, never nil. The API's own
// reading of each pattern is not repeated here.
func watchAsked(d *api.Deployment, in []string) ([]string, *Refusal) {
	bad := func(words string) ([]string, *Refusal) {
		return nil, &Refusal{Status: 400, Code: "invalid_request", Detail: words}
	}
	if len(in) > 20 {
		return bad("watch holds at most 20 patterns")
	}
	out := []string{}
	for _, p := range in {
		switch p = strings.TrimSpace(p); {
		case p == "":
			return bad("a pattern of watch is empty: leave it out")
		case utf8.RuneCountInString(p) > 200:
			return bad("a pattern of watch is at most 200 characters")
		case p == "!":
			return bad("! alone leaves out nothing: say what it leaves out, such as !**/*.md")
		case slices.Contains(strings.Split(strings.TrimPrefix(p, "!"), "/"), ".."):
			return bad(p + " goes up a folder with ..: begin it with / to start from the repository's top")
		}
		out = append(out, p)
	}
	if len(out) > 0 && d.Source.Kind != "repo" {
		return bad("watch is for a repository of a GitHub, GitLab or Bitbucket connection: an address and files send no pushes")
	}
	return out, nil
}

// What the API refuses of an upload limit, in its words: one outside 0 to 512 MB, and any but 0 for a worker or a job, which
// have no address. Nil where it is taken.
func uploadLimitRefused(d *api.Deployment, mb int) *Refusal {
	switch {
	case mb < 0 || mb > api.DeployUploadMost:
		return &Refusal{Status: 400, Code: "invalid_request", Detail: "upload_limit_mb is a whole number of MB from 1 to 512, or 0 for none but the 512 MB every request has"}
	case mb > 0 && d.RunsAs != "" && d.RunsAs != api.DeployRunsApp:
		return &Refusal{Status: 400, Code: "invalid_request", Detail: "it has no web address: leave upload_limit_mb out"}
	}
	return nil
}

// The service a route of a project's names: its deployment, of that project. The caller holds s.mu.
func (s *Server) serviceAt(w http.ResponseWriter, r *http.Request) *api.Deployment {
	d := s.deploymentAt(w, r)
	if d != nil && text(d.DeployProject) != r.PathValue("deploy_project_id") {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such deployment"})
		return nil
	}
	return d
}

// The most instances a deployment runs, and the most its Most is over its Fewest: up to 3 extra instances, the most for now -
// DeployScaling.Most being the smaller of 3 more than its Fewest and 10, as the API says it.
const (
	deployInstancesMost = 10
	deployExtraMost     = 3
)

// The most a scaling's Most may be at this Fewest.
func scalingMost(fewest int) int { return min(fewest+deployExtraMost, deployInstancesMost) }

// How a service scales as it is made, as the API answers it: one instance, and 10 of the account's currency a month for those
// added when busy; nil for a worker and a scheduled job, which run as one instance. The caller holds s.mu.
func (s *Server) scalingAtFirst(d *api.Deployment) *api.DeployScaling {
	if d.RunsAs == api.DeployRunsWorker || d.RunsAs == api.DeployRunsJob {
		return nil
	}
	x := &api.DeployScaling{Min: 1, Max: 1, Most: scalingMost(1), Budget: 10, Currency: or(s.Credit.Currency, api.CurrencyUSD)}
	scalingSays(x, d.KeepAwake)
	return x
}

// scalingSays sets a scaling's state and words, as its numbers and its deployment's sleeping make them: one that pauses when idle
// scales as any other, and says that it sleeps only while it runs one instance.
func scalingSays(x *api.DeployScaling, awake bool) {
	if x.Min == x.Max {
		n := fmt.Sprintf("%d instances", x.Min)
		if x.Min == 1 {
			n = "1 instance"
		}
		x.State, x.Words = api.DeployScalingFixed, "Runs "+n+", as Fewest and Most are the same."
	} else {
		x.State, x.Words = api.DeployScalingOn, fmt.Sprintf("Scales by itself from %d to %d instances.", x.Min, x.Max)
	}
	if !awake && x.Max > 1 {
		x.Words += " It pauses when idle only while it runs one instance."
	}
}

// How a service scales, set at once as the API sets it: its fewest and most instances - Most from Fewest to 3 more, and 10 at
// most, refused in the API's words - and the month's budget for those added when busy, 5 to 200 to the cent - what is left out
// stays. A worker or a scheduled job runs as one instance; one that pauses when idle scales as any other.
func (s *Server) setDeployScaling(w http.ResponseWriter, r *http.Request) {
	var in api.DeployScalingChange
	if !decode(w, r, &in, false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.serviceAt(w, r)
	if d == nil {
		return
	}
	bad := func(detail string) { refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: detail}) }
	switch {
	case d.RunsAs == api.DeployRunsWorker:
		bad("It is a worker, which runs as one instance.")
		return
	case d.RunsAs == api.DeployRunsJob:
		bad("It is a scheduled job, which runs as one instance.")
		return
	case d.Scaling == nil:
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "It runs as one instance."})
		return
	case in.Min == nil && in.Max == nil && in.Budget == nil:
		bad("Say what to change: min, max or budget.")
		return
	}
	x := *d.Scaling
	if in.Min != nil {
		x.Min = *in.Min
	}
	if in.Max != nil {
		x.Max = *in.Max
	}
	if in.Budget != nil {
		x.Budget = math.Round(*in.Budget*100) / 100
	}
	switch {
	case in.Min != nil && *in.Min < 1:
		bad("min is 1 at least")
	case in.Max != nil && *in.Max < 1:
		bad("max is 1 at least")
	case x.Max > deployInstancesMost:
		bad(fmt.Sprintf("a service runs at most %d instances: max is %d at most", deployInstancesMost, deployInstancesMost))
	case x.Min > x.Max && in.Max != nil:
		bad(fmt.Sprintf("max is at least min (%d)", x.Min))
	case x.Min > x.Max:
		bad(fmt.Sprintf("min is at most max (%d)", x.Max))
	case x.Max > x.Min+deployExtraMost && in.Max != nil:
		bad(fmt.Sprintf("max is at most %d more than min (%d)", deployExtraMost, x.Min+deployExtraMost))
	case x.Max > x.Min+deployExtraMost:
		bad(fmt.Sprintf("min is at least %d fewer than max (%d)", deployExtraMost, x.Max-deployExtraMost))
	case in.Budget != nil && (*in.Budget < 5 || *in.Budget > 200):
		bad("A budget is from 5 to 200 a month.")
	default:
		x.Most = scalingMost(x.Min)
		scalingSays(&x, d.KeepAwake)
		if s.Deploy.scalingSet == nil {
			s.Deploy.scalingSet = map[string]bool{}
		}
		s.Deploy.scalingSet[d.ID] = true
		d.Scaling, d.UpdatedAt = &x, s.Now().UTC()
		reply(w, 200, d)
	}
}

// Run now, as the API answers it: begun - running at once here - unless a run of it goes.
func (s *Server) runDeployJob(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.serviceAt(w, r)
	if d == nil {
		return
	}
	if d.RunsAs != api.DeployRunsJob {
		as := "an app"
		if d.RunsAs == api.DeployRunsWorker {
			as = "a worker"
		}
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "Run now is for a scheduled job: this one runs as " + as})
		return
	}
	if s.Deploy.jobRuns == nil {
		s.Deploy.jobRuns = map[string][]*api.DeployJobRun{}
	}
	for _, x := range s.Deploy.jobRuns[d.ID] {
		if x.State == api.DeployJobStarting || x.State == api.DeployJobRunning {
			refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "a run of it is going now: one runs at a time"})
			return
		}
	}
	now := s.Now().UTC()
	x := &api.DeployJobRun{Object: "deploy_job_run", ID: s.newID("djr_"), Deployment: d.ID, Why: "hand", State: api.DeployJobRunning,
		By: &api.DeployChangeBy{Kind: "person", ID: api.Ptr("acc_you"), Name: "You"}, StartedAt: &now, TimeLimitS: *d.TimeLimitS,
		Version: d.LiveRun, CreatedAt: now}
	s.Deploy.jobRuns[d.ID] = append([]*api.DeployJobRun{x}, s.Deploy.jobRuns[d.ID]...)
	reply(w, 202, x)
}

// A scheduled job's runs, the newest first: one that goes ends here as JobEnds says.
func (s *Server) deployJobRuns(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.serviceAt(w, r)
	if d == nil {
		return
	}
	out := []api.DeployJobRun{}
	for _, x := range s.Deploy.jobRuns[d.ID] {
		if x.State == api.DeployJobRunning {
			end := s.Now().UTC()
			if x.StartedAt != nil && !end.After(*x.StartedAt) {
				end = x.StartedAt.Add(1200 * time.Millisecond)
			}
			took := end.Sub(*x.StartedAt).Milliseconds()
			x.State, x.EndedAt, x.TookMS, x.ExitCode, x.Tail = or(s.Deploy.JobEnds, api.DeployJobSucceeded), &end, &took, api.Ptr(s.Deploy.JobExit),
				api.Ptr(s.Deploy.JobTail)
		}
		out = append(out, *x)
	}
	reply(w, 200, map[string]any{"object": "list", "data": out, "next": nil})
}

func (s *Server) deleteDeployment(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.deploymentAt(w, r); d != nil && diskDeleteConfirmed(w, r, d, diskDeleting) {
		s.serviceGone(d)
		w.WriteHeader(204)
	}
}

// A redeploy: its branch, or a commit one of its runs shows, asked for by it or its start.
func (s *Server) redeploy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Commit *string `json:"commit"`
	}
	if raw, _ := io.ReadAll(r.Body); len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &body); err != nil {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "the body is not JSON"})
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	if d.State == api.DeployWaitingForDeploy {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "it is added with the next Deploy: press Deploy"})
		return
	}
	if d.Run != nil && d.Run.EndedAt == nil {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "a deploy of it is under way: wait for it to end"})
		return
	}
	commit := ""
	if body.Commit != nil {
		asked := strings.ToLower(*body.Commit)
		for _, x := range s.Deploy.runs[d.ID] {
			if x.Commit != nil && len(asked) >= 7 && strings.HasPrefix(*x.Commit, asked) {
				commit = *x.Commit
				break
			}
		}
		if commit == "" {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "commit " + asked + " is not one this deployment has deployed: its runs show those it has"})
			return
		}
	}
	s.beginDeployRun(d, "redeploy", "fetch")
	if commit != "" {
		d.Run.Commit = api.Ptr(commit)
		s.Deploy.runs[d.ID][0] = *d.Run
	}
	reply(w, 202, d)
}

// A rollback: to the run named, if its version is kept and not the live one; else to the version live before the live one.
func (s *Server) rollback(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Run string `json:"run"`
	}
	if raw, _ := io.ReadAll(r.Body); len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &body); err != nil {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "the body is not JSON"})
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	if d.Run != nil && d.Run.EndedAt == nil {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "a deploy of it is under way: wait for it to end"})
		return
	}
	to := ""
	for i, x := range s.Deploy.runs[d.ID] {
		if x.Kept && i > 0 && (body.Run == "" || x.ID == body.Run) {
			to = x.ID
			break
		}
	}
	if to == "" {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "that version is no longer kept: a deployment keeps the live version and the two before it"})
		return
	}
	s.beginDeployRun(d, "rollback", "unpack")
	d.Run.RollbackTo = api.Ptr(to)
	s.Deploy.runs[d.ID][0] = *d.Run
	reply(w, 202, d)
}

// A restart: the live version started again as it is, nothing fetched or built - its run's version the live one's release
// (rollback_to), its commit the live one's. Refused while a run is under way, with no version live, and for a scheduled job.
func (s *Server) restart(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	if d.Run != nil && d.Run.EndedAt == nil {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "a deploy of it is under way: wait for it to end"})
		return
	}
	if d.RunsAs == api.DeployRunsJob {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "a scheduled job has nothing running to restart: it runs on its schedule, or when it is run now"})
		return
	}
	at := -1
	if d.LiveRun != nil {
		at = slices.IndexFunc(s.Deploy.runs[d.ID], func(x api.DeployRun) bool { return x.ID == *d.LiveRun })
	}
	if at < 0 {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "it has no version live to restart: deploy it first"})
		return
	}
	live := s.Deploy.runs[d.ID][at]
	to := live.ID
	if live.RollbackTo != nil {
		to = *live.RollbackTo
	}
	s.beginDeployRun(d, "restart", "unpack")
	d.Run.RollbackTo, d.Run.Commit = api.Ptr(to), live.Commit
	s.Deploy.runs[d.ID][0] = *d.Run
	reply(w, 202, d)
}

// The paths in a tar archive, gzipped or not.
func tarPaths(body []byte) ([]string, error) {
	var from io.Reader = bytes.NewReader(body)
	if zipped, err := gzip.NewReader(bytes.NewReader(body)); err == nil {
		from = zipped
	}
	var paths []string
	archive := tar.NewReader(from)
	for {
		head, err := archive.Next()
		if errors.Is(err, io.EOF) {
			return paths, nil
		}
		if err != nil {
			return nil, err
		}
		if head.Typeflag != tar.TypeReg && head.Typeflag != tar.TypeDir {
			return nil, errors.New(head.Name + " is neither a file nor a folder")
		}
		paths = append(paths, head.Name)
	}
}

func (s *Server) deploymentFiles(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength < 0 {
		refuse(w, r, Refusal{Status: 411, Code: "invalid_request", Detail: "say how long the archive is (Content-Length)"})
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	paths, err := tarPaths(body)
	if err != nil {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: err.Error()})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	if d.Source.Kind != "upload" {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "its code comes from a repository: redeploy it instead"})
		return
	}
	if d.State == api.DeployWaitingForDeploy {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "it is added with the next Deploy: press Deploy, then send its files"})
		return
	}
	if d.Run != nil && d.Run.EndedAt == nil && d.Run.Step == api.DeployStepMachine {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "it is not ready for its files yet: send them again in a moment"})
		return
	}
	s.Deploy.sent[d.ID] = paths
	// (an empty block's code, come at last: its first run)
	d.Needs = nil
	if d.State == api.DeployWaitingForFiles {
		d.State, d.Run.Step = api.DeployBuilding, "fetch"
	} else {
		s.beginDeployRun(d, "files", "fetch")
	}
	// (answered as the API answers: its run has not gone on from waiting for them yet, and does so by the next look)
	answer, run := *d, *d.Run
	run.Step = "files"
	answer.Run = &run
	reply(w, 202, &answer)
}

func (s *Server) waitDeployment(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	if s.Deploy.Stuck {
		refuse(w, r, Refusal{Status: 408, Code: "timeout", Detail: "it is still deploying"})
		return
	}
	s.goOn(d, true)
	reply(w, 200, s.readAlone(d))
}

func (s *Server) deploymentRuns(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.deploymentAt(w, r); d != nil {
		runs := slices.Clone(s.Deploy.runs[d.ID])
		for i := range runs {
			if runs[i].Live {
				runs[i].Restarts = s.Deploy.Restarts
			}
		}
		reply(w, 200, map[string]any{"object": "list", "data": runs, "next": nil})
	}
}

func (s *Server) deploymentLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind := or(q.Get("kind"), "build")
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	if kind == "app" && q.Has("since") {
		s.deploymentLines(w, r, d)
		return
	}
	if kind == "requests" {
		s.deploymentRequests(w, r)
		return
	}
	reply(w, 200, api.DeployLog{Object: "deploy_log", Kind: kind, Run: api.Ptr(s.Deploy.runs[d.ID][0].ID), Text: s.Deploy.Log,
		Done: d.Run == nil || d.Run.EndedAt != nil})
}

// An app's lines from where the answer before ended (its next, c_ and how many came before), as many as one answer
// gives, of the stream asked for.
func (s *Server) deploymentLines(w http.ResponseWriter, r *http.Request, d *api.Deployment) {
	q := r.URL.Query()
	from := 0
	if since := q.Get("since"); since != "" {
		n, err := strconv.Atoi(strings.TrimPrefix(since, "c_"))
		if !strings.HasPrefix(since, "c_") || err != nil || n < 0 || n > len(s.Deploy.Lines) {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "since is the next of an answer before, or empty for the last lines"})
			return
		}
		from = n
	}
	stream := or(q.Get("stream"), "all")
	if stream != "all" && stream != "stdout" && stream != "stderr" {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "stream is stdout, stderr or all"})
		return
	}
	to := len(s.Deploy.Lines)
	if s.Deploy.LinesEach > 0 {
		to = min(from+s.Deploy.LinesEach, to)
	}
	lines := []api.DeployLogLine{}
	for _, l := range s.Deploy.Lines[from:to] {
		if stream == "all" || l.Stream != nil && *l.Stream == stream {
			lines = append(lines, l)
		}
	}
	reply(w, 200, api.DeployLogLines{Object: "deploy_log_lines", Kind: "app", Run: api.Ptr(s.Deploy.runs[d.ID][0].ID), Lines: lines,
		Next: "c_" + strconv.Itoa(to), More: to < len(s.Deploy.Lines), Done: to == len(s.Deploy.Lines)})
}

// A deployment's request log from where the answer before ended (its next: how many came before; empty for all of them), as many
// as one answer gives, of the status classes and path asked for; what was not kept with the first.
func (s *Server) deploymentRequests(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from := 0
	if since := q.Get("since"); since != "" {
		n, err := strconv.Atoi(since)
		if err != nil || n < 0 || n > len(s.Deploy.Requests) {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "since is the next of an answer before, 0 for the first kept, or empty for the last"})
			return
		}
		from = n
	}
	to := len(s.Deploy.Requests)
	if s.Deploy.RequestsEach > 0 {
		to = min(from+s.Deploy.RequestsEach, to)
	}
	classes := q.Get("status")
	lines := []api.DeployRequestLine{}
	for _, l := range s.Deploy.Requests[from:to] {
		if classes != "" && (l.Status == nil || !strings.Contains(classes, strconv.Itoa(*l.Status/100)+"xx")) {
			continue
		}
		if p := q.Get("path"); p != "" && !strings.Contains(l.Path, p) {
			continue
		}
		lines = append(lines, l)
	}
	notKept := []api.DeployRequestsNotKept{}
	if q.Get("since") == "" {
		notKept = append(notKept, s.Deploy.NotKept...)
	}
	reply(w, 200, api.DeployRequestLines{Object: "deploy_request_lines", Kind: "requests", Lines: lines, NotKept: notKept,
		Next: strconv.Itoa(to), More: to < len(s.Deploy.Requests)})
}

// A deployment's metrics, as the API answers them: a step's points for its range, the last minute's 12 requests - one an
// error, one refused, one of 300 to 399 and one of 400 to 499 - with its CPU at 34.5% and 610 MB held, and nothing counted
// before; its size's 4,096 MB; and a version that went live in its last step, beside the one before it.
func (s *Server) deploymentMetrics(w http.ResponseWriter, r *http.Request) {
	steps := map[string]struct {
		step time.Duration
		n    int
	}{"1h": {time.Minute, 60}, "6h": {5 * time.Minute, 72}, "24h": {15 * time.Minute, 96}, "7d": {time.Hour, 168}}
	rng := or(r.URL.Query().Get("range"), "1h")
	at, ok := steps[rng]
	if !ok {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "range is 1h, 6h, 24h or 7d"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	last := s.Now().UTC().Truncate(time.Minute).Add(-time.Second).Truncate(at.step)
	out := api.DeployMetrics{Object: "deploy_metrics", Range: rng, StepS: int(at.step / time.Second), Services: []string{d.ID},
		KeptSince: api.Ptr(last.Add(-at.step)), Points: []api.DeployMetricPoint{}, MemoryLimitMB: api.Ptr(int64(4096)), BusyAbovePercent: 85,
		DiskSizeGB: api.Ptr(5)}
	for i := at.n - 1; i >= 0; i-- {
		p := api.DeployMetricPoint{At: last.Add(-time.Duration(i) * at.step)}
		switch {
		case i == 0:
			p.Requests, p.Errors, p.Refused, p.BytesOut = api.Ptr(int64(12)), api.Ptr(int64(1)), api.Ptr(int64(1)), api.Ptr(int64(5300))
			p.Answers, p.ErrorPercent = &api.DeployAnswers{OK: 8, Redirects: 1, ClientErrors: 1, Errors: 1}, api.Ptr(9.1)
			p.P50MS, p.P90MS, p.P95MS, p.P99MS = api.Ptr(13.5), api.Ptr(27.0), api.Ptr(39.0), api.Ptr(88.0)
			p.CPUPercent, p.MemoryMB = api.Ptr(34.5), api.Ptr(610.0)
			p.BytesIn, p.DiskMB = api.Ptr(int64(2100)), api.Ptr(120.0)
		case i == 1:
			p.Requests, p.Errors, p.Refused, p.BytesOut = api.Ptr(int64(0)), api.Ptr(int64(0)), api.Ptr(int64(0)), api.Ptr(int64(0))
			p.Answers = &api.DeployAnswers{}
		}
		out.Points = append(out.Points, p)
	}
	out.Versions = []api.DeployMetricVersion{{At: last.Add(20 * time.Second), Service: d.ID, Run: "dpr_01jb2xm8a2b3c4d5e6f7g8h9j0", Why: "push",
		Commit: api.Ptr("4f9c2e1a7b3d5f60c8e2a4b6d8f0a1c3e5b7d9f1"), Beside: api.Ptr(true)}}
	reply(w, 200, out)
}

// A deployment's GitLab webhook, as the API gives it to the person who deployed it - a new token first, for a POST: for a
// repository on GitLab alone.
func (s *Server) deploymentPushHook(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deploymentAt(w, r)
	if d == nil {
		return
	}
	if d.Source.Kind != "repo" || text(d.Source.Provider) != "gitlab" {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "it has no webhook: only a deployment of a repository on GitLab takes its pushes through one, and GitHub and Bitbucket send their own"})
		return
	}
	if r.Method == http.MethodPost {
		s.Deploy.hooks[d.ID]++
	}
	reply(w, 200, api.DeployPushHook{Object: "deploy_push_hook", URL: "https://api.wheelmachine.ai/v1/webhooks/gitlab/" + d.ID,
		Token: "hook-" + d.ID + "-" + strconv.Itoa(s.Deploy.hooks[d.ID])})
}

// A service's instances added or removed one at a time, as the API answers: the deployment as it is then. A service that runs
// has one; up to ten.
func (s *Server) changeInstances(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Add    *int `json:"add"`
		Remove *int `json:"remove"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.serviceAt(w, r)
	if d == nil {
		return
	}
	adding := in.Add != nil
	switch {
	case adding == (in.Remove != nil):
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: `say {"add": 1} or {"remove": 1}`})
		return
	case adding && *in.Add != 1, !adding && *in.Remove != 1:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "instances are added or removed one at a time"})
		return
	}
	n := max(d.Instances, 1)
	switch {
	case adding && n >= 10:
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "A service runs at most 10 instances."})
		return
	case !adding && n == 1:
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "It runs one instance: there is none to remove."})
		return
	case adding:
		n++
	default:
		n--
	}
	d.Instances = n
	reply(w, 200, d)
}

// Whether one made is kept awake, as the API makes it: a web service all the time unless it was asked to sleep, a worker
// always, a scheduled job never - it sleeps between its runs.
func keptAwake(asked *bool, runsAs string) bool {
	switch runsAs {
	case api.DeployRunsWorker:
		return true
	case api.DeployRunsJob:
		return false
	}
	return asked == nil || *asked
}

// What the API answers a time to wait with no visit before sleeping, asked of one at its making or after (nil where none is
// said), in its words and the order it checks them: only one that sleeps when idle has one - a worker always runs, a job sleeps
// between its runs, one made from a type sleeps as the type says, one kept awake never does - from 5 minutes to a day. sleeps is
// whether it sleeps when idle once asked.
func idleAfterRefused(after *int, runsAs string, typed bool, keepAwake *bool, sleeps bool) *Refusal {
	bad := func(words string) *Refusal { return &Refusal{Status: 400, Code: "invalid_request", Detail: words} }
	switch {
	case after == nil:
		return nil
	case runsAs == api.DeployRunsWorker:
		return bad("a worker always runs: leave idle_after_s out")
	case runsAs == api.DeployRunsJob:
		return bad("a scheduled job sleeps between its runs: leave idle_after_s out")
	case typed:
		return bad("one made from a type sleeps as the type says: leave idle_after_s out")
	case keepAwake != nil && *keepAwake:
		return bad("with keep_awake true it never sleeps: leave idle_after_s out")
	case !sleeps:
		return bad("idle_after_s is for one that sleeps when idle: send keep_awake false with it")
	case *after < api.DeployIdleAfterLeast || *after > api.DeployIdleAfterMost:
		return bad("idle_after_s is from 300 (5 minutes) to 86400 (a day)")
	}
	return nil
}

// A time asked at a making, as the client sends it: 0 is none said.
func idleAfterSaid(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}

// How long one waits with no visit before it sleeps, as the API says it: the time it was given - half an hour where none was,
// after <= 0 - while it sleeps when idle; nil where it never does so by itself: kept awake, a worker or a scheduled job.
func idleAfterOf(d *api.Deployment, after int) *int {
	if d.KeepAwake || d.RunsAs == api.DeployRunsWorker || d.RunsAs == api.DeployRunsJob {
		return nil
	}
	if after <= 0 {
		after = api.DeployIdleAfterDefault
	}
	return api.Ptr(after)
}
