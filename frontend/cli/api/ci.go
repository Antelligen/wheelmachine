package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// CI: a repository's checks run on a copy of a machine kept warm for it (GET /v1/ci/repos, /v1/ci/runs).

// CIOpen says whether CI is open: until it is, wm's help names no ci command, and the API answers its routes not_open.
const CIOpen = false

// IsCIRepoID reports whether s has the shape of a CI repository's id: ci_ and 26 lower-case letters and digits.
func IsCIRepoID(s string) bool { return hasIDShape(s, "ci_") }

// IsCIRunID reports whether s has the shape of a CI run's id: cir_ and 26 lower-case letters and digits.
func IsCIRunID(s string) bool { return hasIDShape(s, "cir_") }

// IsCommit reports whether s is a commit's full hash: 40 hexadecimal characters, in lower case.
func IsCommit(s string) bool { return isCommit(s) }

type CIRepo struct {
	Object   string `json:"object"`
	ID       string `json:"id"`
	Repo     string `json:"repo"`
	Host     string `json:"host"`
	Provider string `json:"provider"`
	Branch   string `json:"branch"`
	Project  string `json:"project"`
	CPUs     int    `json:"cpus"`
	// its worker's and each run's copy's memory, in GB: 4 for each CPU on Wheelflow's own CI machines, 8 for 2 CPUs - or 2 for
	// each where it was set up before them and its CPUs not said since
	MemoryGB int `json:"memory_gb"`
	// the names of the account's secrets its runs are given, and when it runs by itself: five fields in UTC, "" for never
	Secrets []string `json:"secrets"`
	// which runs get them: all, or workflows - its workflow files' jobs alone, each step those it names (nil where the API does not
	// say)
	SecretsTo    *string    `json:"secrets_to,omitempty"`
	Schedule     string     `json:"schedule"`
	ScheduleNext *time.Time `json:"schedule_next"`
	// its settings: how long a run may go before it is stopped (15m, 30m, 1h or 6h), and how long its runs' logs are kept (7d,
	// 30d or 90d)
	Timeout string `json:"timeout"`
	Keep    string `json:"keep"`
	Paused  bool   `json:"paused"`
	// whether a push whose newest commit's message holds [skip ci] or the like begins no run (nil where the API does not say)
	SkipMarked *bool `json:"skip_marked,omitempty"`
	// whether a push's or a pull request's run on a branch cancels the runs going there that its host began before it - never on
	// the branch its worker follows (nil where the API does not say)
	CancelOlder *bool `json:"cancel_older,omitempty"`
	// whether agents may run its runs again and open a failed run where it failed: a person always may (nil where the API does not
	// say)
	AgentsRerun *bool `json:"agents_rerun,omitempty"`
	// how a pull request from a fork runs - sealed, or off for not at all - and whether a first-time contributor's, and a Re-run
	// of a fork's pull request by someone who may not write, wait for a person to start them (ask) or run at once, sealed (run):
	// "" where the API does not say
	Forks       string `json:"forks,omitempty"`
	FirstTimers string `json:"first_timers,omitempty"`
	// Wheelflow's own merge queue: on or off ("" where the API does not say), the branches it is on for, how many of a line are
	// tested at once, how it merges - merge, squash or rebase - and whether a failed test is not run once more
	Queue         string   `json:"queue,omitempty"`
	QueueBranches []string `json:"queue_branches,omitempty"`
	QueueDepth    int      `json:"queue_depth,omitempty"`
	QueueMethod   string   `json:"queue_method,omitempty"`
	QueueRetryOff bool     `json:"queue_retry_off,omitempty"`
	// Wheelflow's clash fixer: off or queue ("" where the API does not say), how far a fix may change - clashes or wide - whether
	// it fixes a pull request's failing checks with nobody asking - off or pulls - whether it reverts a push that broke the branch
	// its worker follows, in a pull request of its own - off or pulls - its model, what a fix and a month of fixes may cost, in
	// dollars, and what its fixes cost this month
	FixClashes    string   `json:"fix_clashes,omitempty"`
	FixScope      string   `json:"fix_scope,omitempty"`
	FixFailures   string   `json:"fix_failures,omitempty"`
	RevertBreaks  string   `json:"revert_breaks,omitempty"`
	FixModel      string   `json:"fix_model,omitempty"`
	FixCapUSD     *float64 `json:"fix_cap_usd,omitempty"`
	FixMonthUSD   *float64 `json:"fix_month_usd,omitempty"`
	FixesMonthUSD *float64 `json:"fixes_month_usd,omitempty"`
	// its webhook: the address each run's end is sent to, whether it is on, and its secret in the answer that set it alone
	Webhook *CIWebhook `json:"webhook,omitempty"`
	// that its runs can't start, from when and why - or that they start again, a while after (nil for neither)
	Alarm *CIAlarm `json:"alarm,omitempty"`
	// what its branch's rules on GitHub wait for before a pull request may merge, and whether Wheelflow posts each check (nil
	// where it is not on GitHub or they were not read yet)
	Rules *CIRules `json:"rules,omitempty"`
	// its alerts: of what, how, and that they go to the person who pushed (nil where the API does not say)
	Alerts *CIAlerts `json:"alerts,omitempty"`
	// its badge: the address of a picture of its newest result, read with no key, and the README line that shows it
	Badge *CIBadge `json:"badge"`
	// its runs' cloud sign-in: whether their steps are given tokens, and the issuer and subjects a cloud's trust rule names (nil
	// where the API does not say)
	OIDC      *CIOIDC   `json:"oidc,omitempty"`
	Worker    CIWorker  `json:"worker"`
	CreatedAt time.Time `json:"created_at"`
}

// CIOIDC is a repository's runs' cloud sign-in: whether their steps are given tokens of their own to sign in to AWS, Google Cloud
// or Azure with no stored key; the account's own issuer, which never changes; and the subjects its runs say - on the branch its
// worker follows (nil until that branch is known), and in a pull request.
type CIOIDC struct {
	On                 bool    `json:"on"`
	Issuer             string  `json:"issuer"`
	Subject            *string `json:"subject"`
	PullRequestSubject string  `json:"pull_request_subject"`
}

type CIWebhook struct {
	URL    string `json:"url"`
	On     bool   `json:"on"`
	Secret string `json:"secret,omitempty"`
}

// CIAlarm is why a repository's runs can't start, since when, and the run that could not; FixedAt is when they started again.
type CIAlarm struct {
	Since   time.Time  `json:"since"`
	Words   string     `json:"words"`
	Run     *string    `json:"run"`
	FixedAt *time.Time `json:"fixed_at"`
}

// CIRules is what a repository's branch rules on GitHub wait for: each check, the app it must come from where a rule names one
// (nil for any), and whether Wheelflow posts it so that it counts; Words says what that means and what to change, Asks whether
// they ask for a change - the rules don't hold a pull request until its run has passed, or wait for Wheelmachine CI, the old name
// of Wheelflow CI - and AddApp where to add the Wheelflow CI app to the repository, where they ask for that.
type CIRules struct {
	Branch string        `json:"branch"`
	Checks []CIRuleCheck `json:"checks"`
	Words  string        `json:"words"`
	Asks   bool          `json:"asks"`
	AddApp *string       `json:"add_app"`
	ReadAt time.Time     `json:"read_at"`
}

type CIRuleCheck struct {
	Name   string  `json:"name"`
	From   *string `json:"from"`
	Posted bool    `json:"posted"`
}

// Whether the rules' words ask for a change: as the API says, or - from an API before it said so - where they don't hold.
func (r CIRules) Asking() bool {
	return r.Asks || !r.Hold()
}

// Whether the rules hold a pull request until Wheelflow's run has passed: they wait for a check, and Wheelflow posts each.
func (r CIRules) Hold() bool {
	if len(r.Checks) == 0 {
		return false
	}
	for _, c := range r.Checks {
		if !c.Posted {
			return false
		}
	}
	return true
}

// CIAlerts is whom a repository's alerts go to ("pusher": the person who pushed), of what, and how. Its Slack channel is shown
// by its host and its last four characters alone.
type CIAlerts struct {
	CantStart bool     `json:"cant_start"`
	To        string   `json:"to"`
	Failed    bool     `json:"failed"`
	Fixed     bool     `json:"fixed"`
	Slow      bool     `json:"slow"`
	Email     bool     `json:"email"`
	Slack     *CISlack `json:"slack"`
	Folded    bool     `json:"folded"`
}

type CISlack struct {
	Host string `json:"host"`
	Ends string `json:"ends"`
	On   bool   `json:"on"`
}

type CIBadge struct {
	URL      string `json:"url"`
	Markdown string `json:"markdown"`
}

type CIWorker struct {
	Machine *string    `json:"machine"`
	State   string     `json:"state"`
	Commit  *string    `json:"commit"`
	ReadyAt *time.Time `json:"ready_at"`
	WarmS   *float64   `json:"warm_s"`
	Words   *string    `json:"words"`
	// how far it is behind its branch, null where it is at its branch's newest push (left out by an API from before)
	Behind *CIWorkerBehind `json:"behind,omitempty"`
	// how far it has got as it is made ready, null where it is not being made ready (left out by an API from before)
	Warm *CIWarm `json:"warm,omitempty"`
}

// How far a worker has got as it is made ready: what it is doing - making, fetching, setup, installing, steps or ending - the
// step it runs now, how many of its steps have ended of how many, how many seconds it has taken so far, and about how many are
// left, by how long it took the last time (null for its first, and once it is past that).
type CIWarm struct {
	Doing      string   `json:"doing"`
	Step       *string  `json:"step"`
	StepsDone  int      `json:"steps_done"`
	Steps      int      `json:"steps"`
	S          float64  `json:"s"`
	AboutSLeft *float64 `json:"about_s_left"`
}

// How far a worker is behind its branch: the branch's newest commit pushed, how many commits that has that the worker's has not
// (null where its host is not GitHub, or has not said yet), and since when.
type CIWorkerBehind struct {
	Commit  string    `json:"commit"`
	Commits *int      `json:"commits"`
	Since   time.Time `json:"since"`
}

// Said in a line: how far behind the branch, which is at what commit, since when.
func (b CIWorkerBehind) Said(branch string) string {
	far := "behind " + branch
	if b.Commits != nil {
		word := "commits"
		if *b.Commits == 1 {
			word = "commit"
		}
		far = strconv.Itoa(*b.Commits) + " " + word + " behind " + branch
	}
	at := b.Commit
	if len(at) > 7 {
		at = at[:7]
	}
	return far + " (at " + at + "), since " + b.Since.UTC().Format("2006-01-02 15:04") + " UTC"
}

type CIRepoCreate struct {
	Repo    string `json:"repo"`
	Host    string `json:"host,omitempty"`
	Branch  string `json:"branch,omitempty"`
	Project string `json:"project,omitempty"`
	CPUs    int    `json:"cpus,omitempty"`
	// the names of the account's secrets its runs are given (cloud:secrets:write)
	Secrets []string `json:"secrets,omitempty"`
}

type CIGitLabHook struct {
	Object string `json:"object"`
	URL    string `json:"url"`
	Token  string `json:"token"`
}

type CIRun struct {
	Object      string  `json:"object"`
	ID          string  `json:"id"`
	CIRepo      string  `json:"ci_repo"`
	Repo        string  `json:"repo"`
	Why         string  `json:"why"`
	Branch      *string `json:"branch"`
	Commit      *string `json:"commit"`
	Base        *string `json:"base"`
	PullRequest *int    `json:"pull_request"`
	FromMachine *string `json:"from_machine"`
	// KeepChecking says its checkout is checked again each time its machine settles with a newer change.
	KeepChecking bool       `json:"keep_checking"`
	State        string     `json:"state"`
	Words        *string    `json:"words"`
	Machine      *string    `json:"machine"`
	KeptUntil    *time.Time `json:"machine_kept_until"`
	Timings      struct {
		// how long its copy took its host to make, never its wait before (WaitedS)
		CopyS *float64 `json:"copy_s"`
		// how long it waited to start - for its worker, its turn, a host with room for its copy - nil until it starts, and from an
		// API from before
		WaitedS       *float64 `json:"waited_s,omitempty"`
		FirstFailureS *float64 `json:"first_failure_s"`
		TotalS        *float64 `json:"total_s"`
	} `json:"timings"`
	Steps struct {
		Total  int `json:"total"`
		Passed int `json:"passed"`
		Failed int `json:"failed"`
		Reused int `json:"reused"`
	} `json:"steps"`
	Failures []CIFailure `json:"failures"`
	// the steps it runs now, in the order they began, each with when it began and how long it has run so far (left out by an API
	// from before; empty once it ends)
	Running []CIRunning `json:"running,omitempty"`
	// what it waits for as it waits to start, before it has its copy: nil once it has it, while it waits for nothing, and from an
	// API from before
	Waiting  *CIWaiting `json:"waiting,omitempty"`
	StepList []struct {
		Step  string  `json:"step"`
		State string  `json:"state"`
		S     float64 `json:"s"`
		Phase string  `json:"phase"`
	} `json:"step_list,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	StartedAt *time.Time `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at"`
	// the run it runs again, and the one job of it run again alone, every other kept as it ended there
	RerunOf *string `json:"rerun_of"`
	Job     *string `json:"job"`
	// how much of the code its tests ran, to one decimal, where its steps wrote coverage reports
	CoveragePercent *float64 `json:"coverage_percent,omitempty"`
	// by how much it was slower than its usual, where it was: nil where it was not
	Slow *CISlow `json:"slow"`
	// how many of its tests passed, failed, were skipped and were flaky, once it ended: nil where none was heard of
	Tests *CITestCounts `json:"tests"`
	// whether it ran sealed: a pull request's from a fork, with no secret and none of what the repository's other runs reach
	Sealed bool `json:"sealed"`
	// its stack: the pull requests merged on its commit before its checks ran, in their order, each with the head merged (empty for
	// a run of its commit alone); the tree they ended at; and the one that did not merge cleanly, nil for none
	Stack []CIStacked `json:"stack"`
	Tree  *string     `json:"tree"`
	Clash *CIClash    `json:"clash"`
	// each time it was started again by itself, from its start, after it could not start on Wheelmachine's side: when, and why
	// (empty for none)
	Retried []CIRetry `json:"retried"`
	// the GitHub workflow file it is a run of - nil for a run of the checks Wheelflow finds - the event it ran as, the inputs it
	// was given where it ran by hand, its title, its number among its workflow's runs and its attempt; and each of its legs, in
	// their order, in a workflow's run read alone
	Workflow *CIRunWorkflow `json:"workflow"`
	Event    *string        `json:"event"`
	Inputs   map[string]any `json:"inputs"`
	Title    *string        `json:"title"`
	Number   *int           `json:"number"`
	Attempt  *int           `json:"attempt"`
	Jobs     []CIJob        `json:"jobs,omitempty"`
}

// CIRetry is a time a run was started again by itself: when, and why.
type CIRetry struct {
	At    time.Time `json:"at"`
	Words string    `json:"words"`
}

// CIRunWorkflow is the GitHub workflow file a run is a run of: its path in its repository, and its name.
type CIRunWorkflow struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// CIJob is a leg of a workflow's run: a job, or one combination of its matrix, with a check of its own on GitHub named as GitHub
// names it. Its State is queued, waiting, running, passed, failed, canceled, skipped or not_run: not run here, as its Words say.
type CIJob struct {
	ID         string         `json:"id"`
	Key        string         `json:"key"`
	Name       string         `json:"name"`
	Matrix     map[string]any `json:"matrix"`
	Needs      []string       `json:"needs"`
	RunsOn     []string       `json:"runs_on"`
	State      string         `json:"state"`
	Words      *string        `json:"words"`
	Attempt    int            `json:"attempt"`
	Machine    *string        `json:"machine"`
	KeptUntil  *time.Time     `json:"machine_kept_until"`
	StartedAt  *time.Time     `json:"started_at"`
	EndedAt    *time.Time     `json:"ended_at"`
	TookS      *float64       `json:"took_s"`
	Summary    *string        `json:"summary"`
	ReusedFrom *string        `json:"reused_from"`
	// what its runner said of it: each step, numbered and named as GitHub numbers and names a job's, the end of the log of each
	// that ran read with CIRunLog by the leg and the step; its failed steps; its outputs; and how many annotations it made
	Steps       []CIJobStep       `json:"steps"`
	Failures    []CIFailure       `json:"failures"`
	Outputs     map[string]string `json:"outputs"`
	Annotations int               `json:"annotations"`
}

// CIJobStep is a step of a leg: its number and name, how it went - passed, failed, canceled or skipped - how long it took in
// seconds, and what it said where it failed.
type CIJobStep struct {
	Number int     `json:"number"`
	Name   string  `json:"name"`
	State  string  `json:"state"`
	S      float64 `json:"s"`
	Words  *string `json:"words"`
}

// CIStacked is a pull request of a run's stack: its number, and the head merged - nil until its run fetched it, where none was
// asked. In a CIRunCreate, Head is the commit of it to merge, its newest where it is nil.
type CIStacked struct {
	Pull int     `json:"pull"`
	Head *string `json:"head,omitempty"`
}

// CIClash is the pull request of a run's stack that did not merge cleanly: its number and the head tried, the files it clashes
// in, and the pull request ahead of it it clashes with - nil where it clashes with its branch itself.
type CIClash struct {
	Pull  int      `json:"pull"`
	Head  string   `json:"head"`
	Files []string `json:"files"`
	With  *int     `json:"with"`
}

// CITestCounts is how many of a run's tests passed, failed, were skipped, and were flaky: failed, then passed when run again in
// the same run.
type CITestCounts struct {
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
	Flaky   int `json:"flaky"`
}

// CITest is one of a run's tests: its name, its suite (a Go package, or the file or class a JUnit report names), how it went and
// how long it took; and of one that failed, its step, where, and the first of what it said.
type CITest struct {
	Name  string  `json:"name"`
	Suite string  `json:"suite"`
	State string  `json:"state"`
	MS    int64   `json:"ms"`
	Step  *string `json:"step"`
	File  *string `json:"file"`
	Line  *int    `json:"line"`
	Words *string `json:"words"`
}

// CITestPage is a page of a run's tests, those that failed first, beside how many there were of each state and how many the
// run left out of its list past its limits.
type CITestPage struct {
	Data    []CITest     `json:"data"`
	Next    *string      `json:"next"`
	Counts  CITestCounts `json:"counts"`
	LeftOut int          `json:"left_out"`
}

// CISlow is by how much a run was slower than its usual - the median of its repository's last passed runs of its kind - in
// milliseconds, and the step that grew the most against its own usual, with by how much (nil where its steps are not timed).
type CISlow struct {
	UsualMS    int64   `json:"usual_ms"`
	TookMS     int64   `json:"took_ms"`
	Step       *string `json:"step"`
	StepMoreMS *int64  `json:"step_more_ms"`
}

// Going says whether the run is under way: queued or running. One waiting for a person to start it has not begun.
func (r CIRun) Going() bool { return r.State == "queued" || r.State == "running" }

// StepFailed says whether the run has failed a step, as a wait until its first failure waits for. A failure said early (Early)
// fails no step: its step still runs and decides, and where it passes - a Go test that failed beside others and passed run
// again alone, as a flaky test does - the failure is taken back.
func (r CIRun) StepFailed() bool {
	if r.Steps.Failed > 0 {
		return true
	}
	for _, f := range r.Failures {
		if !f.Early {
			return true
		}
	}
	return false
}

// A step a run runs now: when it began, and how many seconds it has run so far, to a tenth.
type CIRunning struct {
	Step      string    `json:"step"`
	StartedAt time.Time `json:"started_at"`
	S         float64   `json:"s"`
}

// CIWaiting is what a run waits for as it waits to start: "worker" (its worker to be made ready), "turn" (its turn among its
// repository's runs waiting for their copies), "copy" (its copy, refused for the moment and asked for again), "again" (to start
// again after it could not start) or "person" (its State waiting: a person to start it); since when; why, where it is told; how
// many times its copy was asked for, or it was started again; when it is tried next; how many runs of its repository wait ahead
// of it; and the latest its wait goes on.
type CIWaiting struct {
	For       string     `json:"for"`
	Since     time.Time  `json:"since"`
	Why       *string    `json:"why"`
	Tries     int        `json:"tries"`
	NextTryAt *time.Time `json:"next_try_at"`
	Ahead     int        `json:"ahead"`
	Until     time.Time  `json:"until"`
}

type CIFailure struct {
	Step  string  `json:"step"`
	File  *string `json:"file"`
	Line  *int    `json:"line"`
	Words string  `json:"words"`
	Log   *string `json:"log"`
	// Early is a failure said early, while its step still runs: a Go test is said as it fails, and where a repository's settings
	// build its Go tests with the race detector, the tests of the test files a change edits also run built without it. The first
	// of a step's tests that fails is said at once. Its step decides: its own failure takes this one's place, or, where the step
	// passes - a test that failed beside others and passed run again alone - this one is taken away. Never true of a run that has
	// ended.
	Early bool `json:"early,omitempty"`
	// Test is the test that failed, of a failure said early.
	Test string `json:"test,omitempty"`
}

// CICheck is how a checkout kept checking stands, as the answer of a command run in its machine says it: the newest run of its
// change, and that run's first failures.
type CICheck struct {
	CIRun    string      `json:"ci_run"`
	CIRepo   string      `json:"ci_repo"`
	State    string      `json:"state"`
	Words    *string     `json:"words"`
	Failures []CIFailure `json:"failures"`
}

type CIRunCreate struct {
	CIRepo      string `json:"ci_repo"`
	Commit      string `json:"commit,omitempty"`
	Branch      string `json:"branch,omitempty"`
	Base        string `json:"base,omitempty"`
	Machine     string `json:"machine,omitempty"`
	Folder      string `json:"folder,omitempty"`
	OnlyReached bool   `json:"only_reached,omitempty"`
	// with Machine or Folder, its checkout checked again each time the machine's commands and file writes settle with a newer
	// change: the steps that change reaches run, the run before canceled where it still goes
	KeepChecking bool `json:"keep_checking,omitempty"`
	// one job alone, by a step's name, run again at Commit: every other job kept as it ended in that commit's run
	Job string `json:"job,omitempty"`
	// pull requests merged on the commit first, in their order: the last is the one tested, behind those before it
	Stack []CIStacked `json:"stack,omitempty"`
	// a change not pushed, sent whole - read by CIChangeOf - with none of Commit, Branch, Base, Machine, Folder, Job, Stack or
	// Workflow
	Change *CIChange `json:"change,omitempty"`
	// one of its GitHub workflow files run alone, every job of it, as a push of the commit runs it: by its path, its file's name
	// or its name
	Workflow string `json:"workflow,omitempty"`
	// with Workflow, run it by hand, as GitHub's Run workflow does, given these inputs by their names - each one not given its
	// default; nil runs it as a push, and an empty map gives each its default. Each value is a string, a number or a boolean, as
	// the API takes them, sent as it is given
	Inputs map[string]any `json:"-"`
}

// MarshalJSON writes a run asked for, its inputs given where they are - an empty map too, which runs a workflow by hand with
// each input its default.
func (c CIRunCreate) MarshalJSON() ([]byte, error) {
	type plain CIRunCreate
	if c.Inputs == nil {
		return json.Marshal(plain(c))
	}
	return json.Marshal(struct {
		plain
		Inputs map[string]any `json:"inputs"`
	}{plain(c), c.Inputs})
}

func (c *Client) CIRepos(ctx context.Context) ([]CIRepo, error) {
	var out struct {
		Data []CIRepo `json:"data"`
	}
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/ci/repos", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

func (c *Client) CIRepo(ctx context.Context, id string) (*CIRepo, error) {
	id, err := segment("CI repository", id)
	if err != nil {
		return nil, err
	}
	var out CIRepo
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/ci/repos/" + id, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) CreateCIRepo(ctx context.Context, x CIRepoCreate) (*CIRepo, error) {
	var out CIRepo
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/ci/repos", in: x, create: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetCIRepoSecrets gives a repository's runs the account's secrets named, all of them as they are to be: none takes every one
// away.
func (c *Client) SetCIRepoSecrets(ctx context.Context, id string, names []string) (*CIRepo, error) {
	id, err := segment("CI repository", id)
	if err != nil {
		return nil, err
	}
	if names == nil {
		names = []string{}
	}
	var out CIRepo
	in := map[string]any{"secrets": names}
	if err := c.decode(ctx, call{method: http.MethodPatch, path: "/v1/ci/repos/" + id, in: in, replay: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetCIRepoSchedule says when a repository's CI runs by itself: five fields in UTC, such as "0 3 * * *"; "" for never.
func (c *Client) SetCIRepoSchedule(ctx context.Context, id, schedule string) (*CIRepo, error) {
	id, err := segment("CI repository", id)
	if err != nil {
		return nil, err
	}
	var out CIRepo
	in := map[string]any{"schedule": schedule}
	if err := c.decode(ctx, call{method: http.MethodPatch, path: "/v1/ci/repos/" + id, in: in, replay: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetCIRepoSettings changes a repository's settings: each one named in settings, by the API's name for it, such as "timeout".
func (c *Client) SetCIRepoSettings(ctx context.Context, id string, settings map[string]any) (*CIRepo, error) {
	id, err := segment("CI repository", id)
	if err != nil {
		return nil, err
	}
	var out CIRepo
	if err := c.decode(ctx, call{method: http.MethodPatch, path: "/v1/ci/repos/" + id, in: settings, replay: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteCIRepo(ctx context.Context, id string) error {
	id, err := segment("CI repository", id)
	if err != nil {
		return err
	}
	return c.decode(ctx, call{method: http.MethodDelete, path: "/v1/ci/repos/" + id, timeout: callTimeout}, nil)
}

func (c *Client) RefreshCIRepo(ctx context.Context, id string) (*CIRepo, error) {
	id, err := segment("CI repository", id)
	if err != nil {
		return nil, err
	}
	var out CIRepo
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/ci/repos/" + id + "/refresh", replay: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// WaitCIRepo answers once the repository's worker is ready - made ready after readyAfter, where it is not zero: the ready_at it
// said before a refresh, whose warm begins behind its answer - or failed, or after timeout, as it is then: while it is made ready,
// its worker's warm says how far it has got.
func (c *Client) WaitCIRepo(ctx context.Context, id string, readyAfter time.Time, timeout time.Duration) (*CIRepo, error) {
	id, err := segment("CI repository", id)
	if err != nil {
		return nil, err
	}
	q := url.Values{"timeout_s": {strconv.Itoa(int(timeout.Seconds()))}}
	if !readyAfter.IsZero() {
		q.Set("ready_after", readyAfter.UTC().Format(time.RFC3339Nano))
	}
	var out CIRepo
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/ci/repos/" + id + "/wait", query: q, timeout: timeout + 30*time.Second}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CIGitLabHook is the webhook to add on GitLab; renew makes its token anew.
func (c *Client) CIGitLabHook(ctx context.Context, id string, renew bool) (*CIGitLabHook, error) {
	id, err := segment("CI repository", id)
	if err != nil {
		return nil, err
	}
	method := http.MethodGet
	if renew {
		method = http.MethodPost
	}
	var out CIGitLabHook
	if err := c.decode(ctx, call{method: method, path: "/v1/ci/repos/" + id + "/gitlab-hook", once: renew, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CIWorkflows is a repository's GitHub workflow files, as Wheelflow reads them (GET /v1/ci/repos/{id}/workflows): the commit
// they were read at ("" for its branch's newest), what of them runs here in words ("" where they run as they say), and each
// file, in their paths' order.
type CIWorkflows struct {
	Object    string       `json:"object"`
	CIRepo    string       `json:"ci_repo"`
	Commit    string       `json:"commit"`
	Words     string       `json:"words"`
	Workflows []CIWorkflow `json:"workflows"`
}

// CIWorkflow is a workflow file: whether GitHub would run it - not where it has a problem, each at its line - the events that
// start it, the inputs a run asked for by hand takes, its jobs, and the secrets and vars it reads that its runs are not given.
type CIWorkflow struct {
	Path           string              `json:"path"`
	Name           string              `json:"name"`
	Valid          bool                `json:"valid"`
	Problems       []CIWorkflowProblem `json:"problems"`
	Triggers       []CIWorkflowTrigger `json:"triggers"`
	Inputs         []CIWorkflowInput   `json:"inputs"`
	Jobs           []CIWorkflowJob     `json:"jobs"`
	SecretsMissing []string            `json:"secrets_missing"`
	VarsMissing    []string            `json:"vars_missing"`
}

type CIWorkflowProblem struct {
	Line  int    `json:"line"`
	Words string `json:"words"`
}

// CIWorkflowTrigger is an event that starts a workflow: whether Wheelflow hears it - where not, so in words - its types, and
// its filters, each nil where it is not given.
type CIWorkflowTrigger struct {
	Event          string   `json:"event"`
	Heard          bool     `json:"heard"`
	Words          string   `json:"words"`
	Types          []string `json:"types"`
	Branches       []string `json:"branches"`
	BranchesIgnore []string `json:"branches_ignore"`
	Tags           []string `json:"tags"`
	TagsIgnore     []string `json:"tags_ignore"`
	Paths          []string `json:"paths"`
	PathsIgnore    []string `json:"paths_ignore"`
}

// CIWorkflowInput is an input a run of a workflow asked for by hand takes (workflow_dispatch); Options are a choice's.
type CIWorkflowInput struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Type        string   `json:"type"`
	Required    bool     `json:"required"`
	Default     string   `json:"default"`
	Options     []string `json:"options"`
}

// CIWorkflowJob is a job of a workflow: the jobs it needs, the labels it runs on, how many legs its matrix makes (nil where they
// are made as it begins, an expression giving its matrix, its name or its runs-on), whether any of them runs here - why not where
// one does not - and each leg's check (nil where its legs are not known).
type CIWorkflowJob struct {
	Key      string            `json:"key"`
	Name     string            `json:"name"`
	Needs    []string          `json:"needs"`
	RunsOn   []string          `json:"runs_on"`
	Legs     *int              `json:"legs"`
	RunsHere bool              `json:"runs_here"`
	Words    string            `json:"words"`
	Checks   []CIWorkflowCheck `json:"checks"`
}

// CIWorkflowCheck is a leg's check: its name as GitHub gives it, such as "test (ubuntu-24.04, 20)", and whether it runs here,
// or why not.
type CIWorkflowCheck struct {
	Name     string `json:"name"`
	RunsHere bool   `json:"runs_here"`
	Words    string `json:"words"`
}

// CIWorkflows reads a repository's GitHub workflow files at its worker's commit, or at commit, a full hash.
func (c *Client) CIWorkflows(ctx context.Context, id, commit string) (*CIWorkflows, error) {
	id, err := segment("CI repository", id)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if commit != "" {
		q.Set("commit", commit)
	}
	var out CIWorkflows
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/ci/repos/" + id + "/workflows", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) CIRuns(ctx context.Context, repo string, limit int) ([]CIRun, error) {
	q := url.Values{}
	if repo != "" {
		q.Set("ci_repo", repo)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	var out struct {
		Data []CIRun `json:"data"`
	}
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/ci/runs", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

func (c *Client) CreateCIRun(ctx context.Context, x CIRunCreate) (*CIRun, error) {
	var out CIRun
	// (a machine's change is read from it before the answer: given as long as that takes)
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/ci/runs", in: x, create: true, timeout: 3 * time.Minute}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) CIRun(ctx context.Context, id string) (*CIRun, error) {
	id, err := segment("CI run", id)
	if err != nil {
		return nil, err
	}
	var out CIRun
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/ci/runs/" + id, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// WaitCIRun answers once the run differs from what was seen - how many of its steps had ended, its state, and how many failures
// it had said, as a failure said early ends no step - or ends, or after timeout. With seen nil it answers at once.
func (c *Client) WaitCIRun(ctx context.Context, id string, seen *CIRun, timeout time.Duration) (*CIRun, error) {
	id, err := segment("CI run", id)
	if err != nil {
		return nil, err
	}
	q := url.Values{"timeout_s": {strconv.Itoa(int(timeout.Seconds()))}}
	if seen != nil {
		q.Set("since", strconv.Itoa(seen.Steps.Passed+seen.Steps.Failed))
		q.Set("state", seen.State)
		q.Set("failures", strconv.Itoa(len(seen.Failures)))
	}
	var out CIRun
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/ci/runs/" + id + "/wait", query: q, timeout: timeout + 30*time.Second}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) CancelCIRun(ctx context.Context, id string) (*CIRun, error) {
	id, err := segment("CI run", id)
	if err != nil {
		return nil, err
	}
	var out CIRun
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/ci/runs/" + id + "/cancel", replay: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RerunCIRun runs a run that ended again, as a new run at its commit: all of its checks, each run again and none reused from a
// pass before, or with job one job alone - a step's name, as its step list says it - every other job kept as it ended. In a run
// of a GitHub workflow, job is one of its legs - its id, its name or its job's key - and failed asks for each leg that failed or
// was canceled: each runs with the legs that need it.
func (c *Client) RerunCIRun(ctx context.Context, id, job string, failed bool) (*CIRun, error) {
	id, err := segment("CI run", id)
	if err != nil {
		return nil, err
	}
	in := map[string]any{}
	if job != "" {
		in["job"] = job
	}
	if failed {
		in["failed"] = true
	}
	var out CIRun
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/ci/runs/" + id + "/rerun", in: in, create: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CIRunTests is a page of a run's tests, after the page before's next ("" for the first): of one state alone ("" for every
// state), and with q, those with it in their names.
func (c *Client) CIRunTests(ctx context.Context, id, state, q string, limit int, after string) (*CITestPage, error) {
	id, err := segment("CI run", id)
	if err != nil {
		return nil, err
	}
	v := url.Values{}
	if state != "" {
		v.Set("state", state)
	}
	if q != "" {
		v.Set("q", q)
	}
	if limit > 0 {
		v.Set("limit", strconv.Itoa(limit))
	}
	if after != "" {
		v.Set("after", after)
	}
	var out CITestPage
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/ci/runs/" + id + "/tests", query: v, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CIFile is a file a run saved as it ended: its name, its path in the repository, and its size in bytes.
type CIFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// CIFilePage is a page of the files a run saved, beside how many of those its repository's settings name it did not save, and
// words that say why - or why it saved none.
type CIFilePage struct {
	Data    []CIFile `json:"data"`
	Next    *string  `json:"next"`
	LeftOut int      `json:"left_out"`
	Words   *string  `json:"words"`
}

// CIRunFiles lists a page of the files a run saved as it ended, in the order they were packed (limit 0: the API's own; after: the
// next of the page before).
func (c *Client) CIRunFiles(ctx context.Context, id string, limit int, after string) (*CIFilePage, error) {
	id, err := segment("CI run", id)
	if err != nil {
		return nil, err
	}
	v := url.Values{}
	if limit > 0 {
		v.Set("limit", strconv.Itoa(limit))
	}
	if after != "" {
		v.Set("after", after)
	}
	var out CIFilePage
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/ci/runs/" + id + "/files", query: v, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CIRunFile reads a file a run saved, by its name - its path in the repository - as a stream.
func (c *Client) CIRunFile(ctx context.Context, id, name string) (*File, error) {
	id, err := segment("CI run", id)
	if err != nil {
		return nil, err
	}
	if name == "" {
		return nil, &Error{Code: CodeInvalidRequest, Detail: "say which file: its name, as wm ci files lists it"}
	}
	res, err := c.do(ctx, call{method: http.MethodGet, path: "/v1/ci/runs/" + id + "/files", escaped: url.PathEscape(name),
		accept: "application/octet-stream"})
	if err != nil {
		return nil, err
	}
	return &File{ReadCloser: res.Body, Size: res.ContentLength}, nil
}

// CIRunLog reads the end of a step's log, passed or failed, its last 64 KB, as text: the step as the run's step list and failures
// name it - in a workflow's run, `<job> / <step>` - or, with job (a leg of a workflow's run: its id, its name, or its job's key
// where that job has one leg), the step's number or its name in that job. A step that did not run - its earlier pass reused, or
// skipped - has no log, and the API says so. The caller closes it.
func (c *Client) CIRunLog(ctx context.Context, id, step, job string) (io.ReadCloser, error) {
	id, err := segment("CI run", id)
	if err != nil {
		return nil, err
	}
	if step == "" {
		return nil, &Error{Code: CodeInvalidRequest, Detail: "say which step: its name as the run's step list says it, or with its job its number"}
	}
	q := url.Values{"step": {step}}
	if job != "" {
		q.Set("job", job)
	}
	res, err := c.do(ctx, call{method: http.MethodGet, path: "/v1/ci/runs/" + id + "/log", query: q, accept: "text/plain"})
	if err != nil {
		return nil, err
	}
	return res.Body, nil
}

// StartCIRun starts a run that waits for a person - a first-time contributor's pull request from a fork, or a Re-run of a fork's
// pull request by someone who may not write to the repository - to run sealed.
func (c *Client) StartCIRun(ctx context.Context, id string) (*CIRun, error) {
	id, err := segment("CI run", id)
	if err != nil {
		return nil, err
	}
	var out CIRun
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/ci/runs/" + id + "/start", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) KeepCIRun(ctx context.Context, id string, minutes int) (*CIRun, error) {
	id, err := segment("CI run", id)
	if err != nil {
		return nil, err
	}
	var out CIRun
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/ci/runs/" + id + "/keep", in: map[string]int{"minutes": minutes}, replay: true,
		timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CIQueue is a branch's line in Wheelflow's own merge queue: its pull requests in their order - place 1 merges next - each
// tested as the branch will be once it merges, with those ahead of it merged on top.
type CIQueue struct {
	Object string `json:"object"`
	CIRepo string `json:"ci_repo"`
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	By     string `json:"by"`
	// whether the repository's queue is on for the branch, how many of its line are tested at once, how it merges, and whether
	// its repository is paused
	On     bool   `json:"on"`
	Depth  int    `json:"depth"`
	Method string `json:"method"`
	Paused bool   `json:"paused"`
	// how many are tested now and how many wait; the commit its tests are on; and what is said of the line as a whole
	Testing int            `json:"testing"`
	Waiting int            `json:"waiting"`
	Tip     *string        `json:"tip"`
	Words   *string        `json:"words"`
	Entries []CIQueueEntry `json:"entries"`
	// how many it merged today (UTC), and how long one waited from added to merged: the median of the last week's
	MergedToday   int    `json:"merged_today"`
	TypicalWaitMS *int64 `json:"typical_wait_ms"`
}

// CIQueueEntry is a pull request in a line: its place (nil once it left), how it stands, and why it left.
type CIQueueEntry struct {
	Object     string  `json:"object"`
	CIRepo     string  `json:"ci_repo"`
	Repo       string  `json:"repo"`
	Pull       int     `json:"pull"`
	Title      string  `json:"title"`
	URL        *string `json:"url"`
	PullBranch string  `json:"pull_branch"`
	Head       string  `json:"head"`
	Branch     string  `json:"branch"`
	Fork       bool    `json:"fork"`
	Place      *int    `json:"place"`
	// waiting, testing, passed, merging, merged or left - and why it left: failed, clash, removed, changed, closed, refused,
	// timed_out, retargeted or fix_failed - fixing while Wheelflow fixes its clashes with its branch
	State string  `json:"state"`
	Why   *string `json:"why"`
	Words string  `json:"words"`
	// the pull requests merged before its own in its test, that test's run and the commit it is on, and the commit it merged as
	Ahead    []int   `json:"ahead"`
	Run      *string `json:"run"`
	TestedOn *string `json:"tested_on"`
	MergedAs *string `json:"merged_as"`
	// the clash fix working on it, or the last that did
	Fix     *string      `json:"fix"`
	AddedBy CIQueueAdder `json:"added_by"`
	Jumped  bool         `json:"jumped"`
	AddedAt time.Time    `json:"added_at"`
	// when its first test started, and when it merged or left
	StartedAt *time.Time `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at"`
	// in the answer to an add with jump alone: how many tests started again for it
	Restarted *int `json:"restarted,omitempty"`
}

// CIQueueAdder is who added a pull request to a line: the person, their key, and their agent - nil where a person did.
type CIQueueAdder struct {
	Person *string `json:"person"`
	Key    *string `json:"key"`
	Agent  *string `json:"agent"`
}

// CIQueue is a branch's line in a repository's merge queue: "" for the first branch the queue is on for.
func (c *Client) CIQueue(ctx context.Context, id, branch string) (*CIQueue, error) {
	id, err := segment("CI repository", id)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if branch != "" {
		q.Set("branch", branch)
	}
	var out CIQueue
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/ci/repos/" + id + "/queue", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CIDays is a repository's runs counted by day, UTC: the days' sums, and each day, the newest first - today's so far.
type CIDays struct {
	Object string `json:"object"`
	CIRepo string `json:"ci_repo"`
	Repo   string `json:"repo"`
	// the first day counted and the last, as 2006-01-02
	Since string `json:"since"`
	Until string `json:"until"`
	CIDayCounts
	Days []CIDay `json:"days"`
}

// CIDay is one day's runs of a repository.
type CIDay struct {
	Day string `json:"day"`
	CIDayCounts
}

// CIDayCounts is how many runs ended - passed, failed, canceled, or in an error, each error by its cause - how many times a run
// was started again by itself after an error on Wheelmachine's side, by its cause, and how many waited for their copies - their
// turn, or a host with room - and for how many seconds in all.
type CIDayCounts struct {
	Runs               int            `json:"runs"`
	Passed             int            `json:"passed"`
	Failed             int            `json:"failed"`
	Canceled           int            `json:"canceled"`
	Errors             int            `json:"errors"`
	ErrorCauses        map[string]int `json:"error_causes"`
	StartedAgain       int            `json:"started_again"`
	StartedAgainCauses map[string]int `json:"started_again_causes"`
	WaitedForCopy      int            `json:"waited_for_copy"`
	WaitedForCopyS     int            `json:"waited_for_copy_s"`
}

// CIDays is a repository's runs counted by day, the last `days` of them - 0 for the API's own, 7.
func (c *Client) CIDays(ctx context.Context, id string, days int) (*CIDays, error) {
	id, err := segment("CI repository", id)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if days > 0 {
		q.Set("days", strconv.Itoa(days))
	}
	var out CIDays
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/ci/repos/" + id + "/days", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CIQueueEntry is a pull request's newest entry in a repository's merge queue: its place, or why it left.
func (c *Client) CIQueueEntry(ctx context.Context, id string, pull int) (*CIQueueEntry, error) {
	id, err := segment("CI repository", id)
	if err != nil {
		return nil, err
	}
	var out CIQueueEntry
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/ci/repos/" + id + "/queue/" + strconv.Itoa(pull), timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AddToCIQueue adds a pull request to its branch's line - first, with jump - or answers it as it stands where it is in line
// already: sending it again adds it once.
func (c *Client) AddToCIQueue(ctx context.Context, id string, pull int, jump bool) (*CIQueueEntry, error) {
	id, err := segment("CI repository", id)
	if err != nil {
		return nil, err
	}
	in := map[string]any{"pull": pull}
	if jump {
		in["jump"] = true
	}
	var out CIQueueEntry
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/ci/repos/" + id + "/queue", in: in, replay: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RemoveFromCIQueue takes a pull request out of its line, its test stopped: added again within 10 minutes, it is back in its
// place.
func (c *Client) RemoveFromCIQueue(ctx context.Context, id string, pull int) (*CIQueueEntry, error) {
	id, err := segment("CI repository", id)
	if err != nil {
		return nil, err
	}
	var out CIQueueEntry
	if err := c.decode(ctx, call{method: http.MethodDelete, path: "/v1/ci/repos/" + id + "/queue/" + strconv.Itoa(pull), timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CIFix is a clash fix: a pull request's clashes with the branch it merges into, fixed by a model on the account's own Anthropic
// key in a copy of the repository's worker, checked, and pushed to the pull request's own branch - or failed, saying why.
type CIFix struct {
	Object string `json:"object"`
	ID     string `json:"id"`
	CIRepo string `json:"ci_repo"`
	Repo   string `json:"repo"`
	Pull   int    `json:"pull"`
	// the pull request's page, its own branch, the branch it merges into, and that branch's commit it was fixed against
	URL        *string `json:"url"`
	PullBranch string  `json:"pull_branch"`
	Branch     string  `json:"branch"`
	Target     *string `json:"target"`
	// what it fixes - clash, failure (its pull request's failing checks) or revert (a push that broke its branch, reverted in a pull
	// request it opens: Pull is 0 until it opened one) - and the run whose failed steps it fixes (nil for a clash)
	Kind      string  `json:"kind"`
	FailedRun *string `json:"failed_run"`
	// working, checking, pushed, undone or failed; why it failed; what it says; and the files it changed
	State string      `json:"state"`
	Why   *string     `json:"why"`
	Words string      `json:"words"`
	Files []CIFixFile `json:"files"`
	// the pull request's head before it, the commit it pushed, and the run of its checks
	HeadBefore string  `json:"head_before"`
	HeadAfter  *string `json:"head_after"`
	Run        *string `json:"run"`
	// the model that worked it, its tokens, what they cost by Wheelmachine's table of its prices, and how many answers it took
	Model    string      `json:"model"`
	Tokens   CIFixTokens `json:"tokens"`
	SpendUSD float64     `json:"spend_usd"`
	Turns    int         `json:"turns"`
	TookMS   int64       `json:"took_ms"`
	// the merge queue's entry it fixes (nil for one asked for), and who began it
	QueueEntry *string      `json:"queue_entry"`
	StartedBy  CIFixStarter `json:"started_by"`
	CreatedAt  time.Time    `json:"created_at"`
	EndedAt    *time.Time   `json:"ended_at"`
	// until when it can be undone, once it pushed
	UndoUntil *time.Time `json:"undo_until"`
}

// CIFixFile is a file a clash fix changed: how many clashes it had, how many lines the fix changed there, and what it chose.
type CIFixFile struct {
	Path    string `json:"path"`
	Clashes int    `json:"clashes"`
	Lines   int    `json:"lines"`
	Chose   string `json:"chose"`
}

// CIFixTokens is what a clash fix's model was sent and wrote, and wrote to its cache and read from it.
type CIFixTokens struct {
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	CacheWrite int64 `json:"cache_write"`
	CacheRead  int64 `json:"cache_read"`
}

// CIFixStarter is who began a clash fix - person, agent or queue - and the person, their key and their agent.
type CIFixStarter struct {
	By     string  `json:"by"`
	Person *string `json:"person"`
	Key    *string `json:"key"`
	Agent  *string `json:"agent"`
}

// CIFixLog is what a clash fix ran and wrote, step by step, and whether it was cut at its most.
type CIFixLog struct {
	Object string      `json:"object"`
	CIFix  string      `json:"ci_fix"`
	Steps  []CIFixStep `json:"steps"`
	Cut    bool        `json:"cut"`
}

// CIFixStep is a step of a clash fix: its kind - copy, fetch, merge, model, tool, verify, checks, push, undo or cut - what it was,
// how its command ended where it ran one, how long it took, and the end of what it wrote.
type CIFixStep struct {
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"`
	What   string    `json:"what"`
	Code   *int      `json:"code,omitempty"`
	TookMS int64     `json:"took_ms"`
	Output string    `json:"output,omitempty"`
}

// CIFixQuery is which fixes to list: of a repository (its id), of its pull request, in a state - 0 and "" for any - and how many.
type CIFixQuery struct {
	Repo  string
	Pull  int
	State string
	Limit int
}

// CreateCIFix fixes a pull request's clashes with its branch: answered at once, working, or failed where it could not begin.
// Sending it again makes one fix.
func (c *Client) CreateCIFix(ctx context.Context, repo string, pull int) (*CIFix, error) {
	var out CIFix
	in := map[string]any{"ci_repo": repo, "pull": pull}
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/ci/fixes", in: in, create: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CIFixes lists clash fixes, the newest first.
func (c *Client) CIFixes(ctx context.Context, q CIFixQuery) ([]CIFix, error) {
	v := url.Values{}
	if q.Repo != "" {
		v.Set("ci_repo", q.Repo)
	}
	if q.Pull > 0 {
		v.Set("pull", strconv.Itoa(q.Pull))
	}
	if q.State != "" {
		v.Set("state", q.State)
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	var out struct {
		Data []CIFix `json:"data"`
	}
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/ci/fixes", query: v, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// CIFix is a clash fix, as it stands.
func (c *Client) CIFix(ctx context.Context, id string) (*CIFix, error) {
	id, err := segment("clash fix", id)
	if err != nil {
		return nil, err
	}
	var out CIFix
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/ci/fixes/" + id, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CIFixLog is what a clash fix ran and wrote, step by step.
func (c *Client) CIFixLog(ctx context.Context, id string) (*CIFixLog, error) {
	id, err := segment("clash fix", id)
	if err != nil {
		return nil, err
	}
	var out CIFixLog
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/ci/fixes/" + id + "/log", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UndoCIFix sets a fix's pull request's branch back to where it was before the fix, within a day of its push: sent again, it
// answers the fix as it stands, undone.
func (c *Client) UndoCIFix(ctx context.Context, id string) (*CIFix, error) {
	id, err := segment("clash fix", id)
	if err != nil {
		return nil, err
	}
	var out CIFix
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/ci/fixes/" + id + "/undo", replay: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
