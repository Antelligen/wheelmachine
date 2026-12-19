package api

import (
	"context"
	"io"
	"iter"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Deploy: an app put on the internet from a repository on GitHub or GitLab, the https address of a public repository,
// or files, each at a public address of its own.

// DeployOpen says whether people can deploy yet. Until they can, the API answers each of these calls 501 not_open, and
// wm's help and wm-mcp's list of tools leave Deploy out: a wm released before then has these commands, and they say so.
const DeployOpen = true

// A deployment's states.
const (
	// the step of a run getting ready to run it: a name kept as it was, for the clients and scripts out there
	DeployStepMachine = "machine"
	// the step of a run that runs its command before it starts (Deployment.BeforeStart), between its build and its start
	DeployStepBefore = "before"

	// a service added to a project that has others, until Deploy is pressed for it (DeployChanges): nothing of it runs yet
	DeployWaitingForDeploy = "waiting_for_deploy"
	// an empty block of a project made of blocks (DeployProjectCreate.Blocks), until its code comes (SendDeploymentFiles):
	// nothing of it runs yet, and Deployment.Needs says what it needs
	DeployWaitingForCode = "waiting_for_code"

	DeployBuilding        = "building"
	DeployWaitingForFiles = "waiting_for_files"
	DeployLive            = "live"
	DeployPaused          = "paused" // its app stopped by its person, woken by no visitor until it is resumed
	DeployNotAnswering    = "not_answering"
	DeployFailed          = "failed"
)

// Deployment is an app at a public address, with its current or last run.
type Deployment struct {
	Object  string       `json:"object"`
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	Project string       `json:"project"`
	HeldBy  *HeldBy      `json:"held_by"`
	Kind    string       `json:"kind"`
	Source  DeploySource `json:"source"`
	Branch  *string      `json:"branch"`
	Commit  *string      `json:"commit"`
	// how it runs, chosen as it was made: DeployRunsApp at its address, DeployRunsWorker - its start command kept running, with no
	// address - or DeployRunsJob, a scheduled job, its start command run on its schedule or by hand (RunDeployJob)
	RunsAs string  `json:"runs_as"`
	Build  *string `json:"build"` // nil unless you may run its commands, with a key that holds cloud:deployments:exec
	Start  *string `json:"start"` // and so is this
	Port   int     `json:"port"`  // an app's; 0 for a worker or a job, which have no address
	// what runs once before each new version of it starts, such as a migration: in the new version's folder with its variables,
	// after its build, never by a rollback, a restart or a preview; nil for none, and unless you may run its commands, as Build
	BeforeStart *string `json:"before_start"`
	// a scheduled job's: its schedule, five fields as cron reads them, in UTC (nil for one run by hand alone); when it next runs
	// on it, once it has a live version; the longest a run may take, in seconds; and its newest run, without what it printed -
	// each nil for an app and a worker, and the last before it has run
	Schedule   *string       `json:"schedule"`
	NextRunAt  *time.Time    `json:"next_run_at"`
	TimeLimitS *int          `json:"time_limit_s"`
	LastJobRun *DeployJobRun `json:"last_job_run"`
	// an app's: how many seconds a new version has to answer its health check with a 2xx or 3xx before it goes live, 10 to 900;
	// nil for none, which takes any answer within two minutes - and for a worker or a job, which have no address to check
	HealthTimeoutS *int `json:"health_timeout_s"`
	// PortFromImage says Port is the one its image says (0 until an image has been read), for an app that runs an image: one of
	// an image, or built from its Dockerfile, whose path in its code Dockerfile says (nil for any other). Digest is the image
	// live now (sha256:...), the very one a rollback to its version starts again; nil before one is, and for one of no image.
	PortFromImage bool    `json:"port_from_image"`
	Dockerfile    *string `json:"dockerfile"`
	Digest        *string `json:"digest"`
	CPUs          *int    `json:"cpus"`
	Type          *string `json:"type"`
	Region        *string `json:"region"`
	KeepAwake     bool    `json:"keep_awake"`
	// how long, in seconds, it waits with no visit before it sleeps, while it sleeps when idle: from DeployIdleAfterLeast to
	// DeployIdleAfterMost; nil while it never sleeps by itself - kept awake, a worker, or a scheduled job, which sleeps between
	// its runs
	IdleAfterS *int       `json:"idle_after_s"`
	Secrets    []string   `json:"secrets"`
	URL        *string    `json:"url"`
	State      string     `json:"state"`
	LastStatus *int       `json:"last_status"`
	Run        *DeployRun `json:"run"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	LiveAt     *time.Time `json:"live_at"`
	// each push to its branch deploys it; pull requests into its branch get previews, and those get its secrets
	PushDeploys        bool `json:"push_deploys"`
	Previews           bool `json:"previews"`
	PreviewsGetSecrets bool `json:"previews_get_secrets"`
	// it is rolled back by itself when its app crashes 3 times in 10 minutes
	AutoRoll bool `json:"auto_roll"`
	// a preview's: the deployment it was made from, and its pull request
	Parent      *string            `json:"parent"`
	PullRequest *DeployPullRequest `json:"pull_request"`
	// the deploy project it is a service of, and its environment there - its Production, or its pull request's preview;
	// nil for one in none
	DeployProject *string `json:"deploy_project"`
	Environment   *string `json:"environment"`
	// the run whose version is live now (nil before one is); whether its app is asleep, the next visit starting it (nil when
	// that is not known just now); how many times its app was started again in the last 24 hours (nil when that is not
	// known just now), and the last of those times
	LiveRun     *string    `json:"live_run"`
	Asleep      *bool      `json:"asleep"`
	Restarts24h *int       `json:"restarts_24h"`
	RestartedAt *time.Time `json:"restarted_at"`
	// its name in its project's private network, such as api.internal; nil for a worker, a job, a preview, or one with no name there
	PrivateAddress *string `json:"private_address"`
	// how it runs now: running; paused, asleep since nobody visited, the next visit waking it in about a second; stopped or
	// archived, asleep longer, the next visit starting its app again; starting; or recovering, started again after a fault -
	// nil when that is not known just now
	RunningState *string `json:"running_state"`
	// what its code is - node, python, go, rust, docker or static - as the files of its live version (or, until one is
	// live, its newest run's) say; nil where nothing says
	Runtime *string `json:"runtime"`
	// its plan: its kind (ultra or standard) and its size, paid by the second as it runs; nil where that is not
	// known just now
	Plan *DeployPlan `json:"plan"`
	// what it comes to at its size: an hour of the instances that serve it now, and those left on all month, in the account's
	// currency, with a line to show as it is; nil where that is not known just now
	Estimate *DeployEstimate `json:"estimate"`
	// where it is read alone (GetDeployment, and its wait), a note naming a cheaper size once it has run a day at its size and its
	// metrics show that size would have held it with room; nil where none is due, and in every other answer. Its size is never
	// changed by itself
	SizeNote *DeploySizeNote `json:"size_note"`
	// what its code is built with - next, vite, astro, remix, sveltekit, express, fastapi, django, flask, go or rust - as
	// those files say, or its template, before a run has read them; nil where nothing says
	Framework *string `json:"framework"`
	// the template it was made from (DeployTemplates) - for a service of a template of several, the template and the
	// service, as next-go-api/web; nil for none
	Template *string `json:"template"`
	// the folder of its repository it is built and started in, as apps/web, for a repository of several apps; nil for the
	// whole repository, and for files
	Root *string `json:"root"`
	// its watch paths: the patterns of the files a push must change to deploy it, from its folder - or from the repository's
	// top, for one that begins with /; none for every push
	Watch []string `json:"watch"`
	// whether its app is busy now, and why; nil when it is not, or that is not known
	Busy *DeployBusy `json:"busy"`
	// how many instances of it answer now, each a copy of its live version at its address: 0 before it has one
	// (AddDeployInstance)
	Instances int `json:"instances"`
	// its disk, kept through every deploy (PutDeployDisk); nil for none
	Disk *DeployDisk `json:"disk"`
	// how it scales by itself, from its fewest to its most instances as it is busy (SetDeployScaling); nil for a worker and
	// a scheduled job, which run as one instance, and for one in no deploy project
	Scaling *DeployScaling `json:"scaling"`
	// what it can reach of the internet: everything, only the names its person listed, or nothing outside - a preview's, its
	// deployment's; one made from a type's, what the type says; nil where the API does not say
	Reach *DeployReach `json:"reach"`
	// the most a request to its address may carry, in MB, as its person set it (DeploymentChange): a larger one is answered 413;
	// 0 for none but the 512 MB every request has
	UploadLimitMB int `json:"upload_limit_mb"`
	// what an empty block needs while it waits for its code (DeployWaitingForCode), in one line to show as it is; nil for any other
	Needs *string `json:"needs"`
	// for a service of one project as GetDeployProject gives it whole: the services of its environment it reaches - those its
	// variables name, an address one sets for it and each ${{name.VARIABLE}} of a plain value - by id; nil everywhere else
	Links []string `json:"links,omitempty"`
}

// How a deployment scales (DeployScaling.State).
const (
	DeployScalingFixed   = "fixed"   // Min and Max are the same: it runs that many
	DeployScalingOn      = "on"      // it scales by itself between them
	DeployScalingHeld    = "held"    // its budget is reached: those added when it was busy are stopped, and none is added until the next month or a higher budget; or a new instance could not start: none is added by itself until it is deployed again or its scaling is set again
	DeployScalingWaiting = "waiting" // an instance it adds cannot be made just now, and is tried again
	DeployScalingAuto    = "auto"    // its project's autoscaling switch is on: from Min up to 100 instances - up to Max, where its scaling was set - as busy as it is
)

// DeployScaling is how a deployment scales by itself: from Min instances (Fewest) to Max (Most), Most of all being the most Max
// may be now - 3 more than Min, and 10 at most; 1 for one with a disk, which runs one instance. It adds instances by itself when
// it is busy, as many at once as carry it - 16 requests or more on their way to each over the last 10 seconds, looked at every 2
// seconds, or its instances' average CPU at 70% or more in each of the last 2 whole minutes - and gives back what it no longer
// needs when it is quiet for 5 minutes. With its project's autoscaling switch on (Autoscaling), it runs from Min up to 100
// instances - up to Max, where its scaling was set (SetDeployScaling), never more - as busy as it is, and Budget does not apply. One that pauses when idle scales as any other: it sleeps only while it runs one instance, and may sleep again
// once it is back at one. The instances added when it is busy are kept to Budget a calendar month (UTC), at its size's price by
// the hour; Spent is what they came to this month so far, both in the account's Currency. Words says what it does now, to show
// as it is.
type DeployScaling struct {
	Min      int     `json:"min"`
	Max      int     `json:"max"`
	Most     int     `json:"most"`
	Budget   float64 `json:"budget"`
	Spent    float64 `json:"spent"`
	Currency string  `json:"currency"`
	State    string  `json:"state"`
	Words    string  `json:"words"`
	// whether its project's autoscaling switch is on
	Autoscaling bool `json:"autoscaling"`
}

// DeployScalingChange is what SetDeployScaling sets: its fewest instances (Min, from 1), its most (Max, from Min to 3 more than
// it - up to 3 extra instances, the most for now - and 10 at most), and what those added when it is busy may come to in a month
// (Budget, 5 to 200 in the account's currency, to the cent). Nil leaves one as it is; give one at least.
type DeployScalingChange struct {
	Min    *int     `json:"min,omitempty"`
	Max    *int     `json:"max,omitempty"`
	Budget *float64 `json:"budget,omitempty"`
}

// What a deployment can reach of the internet (Deployment.Reach; DeploymentCreate.Reach and DeploymentChange.Reach to change
// it): To is DeployReachEverything, as every deployment could before it was said; DeployReachNothing, nothing outside; or
// DeployReachNames, only Names - each a name reached on the web's ports, 80 and 443, exact or *.example.com for every name
// under one, or a public IPv4 address or range, reached on any other port; at most 245. Its builds still fetch their packages.
type DeployReach struct {
	To    string   `json:"to"`
	Names []string `json:"names,omitempty"`
}

// What a deployment can reach (DeployReach.To).
const (
	DeployReachEverything = "everything"
	DeployReachNames      = "names"
	DeployReachNothing    = "nothing"
)

// How a deployment runs (Deployment.RunsAs), chosen as it is made (DeploymentCreate.RunsAs).
const (
	DeployRunsApp    = "app"
	DeployRunsWorker = "worker"
	DeployRunsJob    = "job"
)

// A scheduled job's run's states (DeployJobRun.State).
const (
	DeployJobStarting  = "starting"
	DeployJobRunning   = "running"
	DeployJobSucceeded = "succeeded"
	DeployJobFailed    = "failed"
	DeployJobStopped   = "stopped" // at its time limit
	DeployJobSkipped   = "skipped" // never begun: Words says why
)

// DeployJobRun is a scheduled job's run: one due on its schedule (Why "schedule", at DueAt), one someone ran by hand (Why "hand",
// By who), or one kept skipped, saying why (Words). ExitCode and TookMS come once it ended; Tail - the end of what it printed, at
// most 4 KB, its secrets left out - only to whoever may run its commands, with a key that holds cloud:deployments:exec.
type DeployJobRun struct {
	Object     string          `json:"object"`
	ID         string          `json:"id"`
	Deployment string          `json:"deployment"`
	Why        string          `json:"why"`
	By         *DeployChangeBy `json:"by"`
	State      string          `json:"state"`
	DueAt      *time.Time      `json:"due_at"`
	LateS      int             `json:"late_s"` // how late it began after DueAt, in seconds, where that was a minute or more
	StartedAt  *time.Time      `json:"started_at"`
	EndedAt    *time.Time      `json:"ended_at"`
	ExitCode   *int            `json:"exit_code"`
	TookMS     *int64          `json:"took_ms"`
	TimeLimitS int             `json:"time_limit_s"`
	Words      *string         `json:"words"`
	Tail       *string         `json:"tail"`
	Version    *string         `json:"version"` // the run whose version it ran
	CreatedAt  time.Time       `json:"created_at"`
}

// DeployPlan is a deployment's plan: its kind (ultra or standard) and its size by its ID - ultra-2x-4gb is Ultra, CPU 2X, 4 GB,
// and standard-2x-512mb Standard, CPU 2X, 512 MB. It is paid by the second as it runs: nothing of it is reserved.
type DeployPlan struct {
	Kind string `json:"kind"`
	Size string `json:"size"`
}

// DeployEstimate is what a deployment comes to at its size, as GET /v1/sizes prices it under deploy: an hour of the instances that
// serve it now (at least one), and what they come to if left on all month - 730 hours, to the cent - in the account's currency;
// and Words, the same in a line to show as it is ("About $4.20 if left on all month: $0.0058 an hour, charged by the second while
// it runs."). It is charged by the second while it runs; a database it uses is priced on its own.
type DeployEstimate struct {
	Size      string  `json:"size"`
	Instances int     `json:"instances"`
	Currency  string  `json:"currency"`
	Hour      float64 `json:"hour"`
	Month     float64 `json:"month"`
	Words     string  `json:"words"`
}

// DeploySizeNote is a cheaper size a deployment's last day says would do: Size by its ID; what it would come to (Month) and what its
// own size comes to (MonthNow), for the instances serving now, left on all month, in Currency; the day's numbers it is read from -
// the most memory its app held (MemoryMB) and its processors at its busiest 15 minutes as a share of its own size (CPUPercent);
// and Words, the note in a line to show as it is ("It used at most 90 MB and 1% CPU in the last day: standard-2x-512mb would come
// to $4.20 if left on all month, not $36.50.").
type DeploySizeNote struct {
	Size       string  `json:"size"`
	Currency   string  `json:"currency"`
	Month      float64 `json:"month"`
	MonthNow   float64 `json:"month_now"`
	MemoryMB   float64 `json:"memory_mb"`
	CPUPercent float64 `json:"cpu_percent"`
	Words      string  `json:"words"`
}

// DeployPlanCreate is the plan a new deployment is made with: its kind (ultra when empty, or standard) and its size by its ID,
// as ultra-2x-4gb or standard-2x-512mb (the old IDs, std-2c4g and lite-512m, are still taken; "" for the size CPUs or Type
// says, else ultra-2x-4gb, or the smallest Standard size open now; a size is said once, here or there).
type DeployPlanCreate struct {
	Kind string `json:"kind,omitempty"`
	Size string `json:"size,omitempty"`
}

// DeployBusy says why a deployment's app is busy: it took requests in the last five minutes, and its CPU use was at 85% of
// its size or more (CPUPercent), or its replies' p95 was at least 4 times its own of the 7 days before, where that was 1 ms
// or more, with at least 100 replies in the five minutes and 1,000 in the 7 days (Slower) - or both; and for how long.
type DeployBusy struct {
	CPUPercent *float64 `json:"cpu_percent"` // its CPU use over the five minutes, a share of its size, where that is why; else nil
	Minutes    int      `json:"minutes"`     // for how many minutes in a row it has been so, 64 at most
	Slower     *float64 `json:"slower"`      // how many times slower than usual its replies are, where that is why; else nil
}

// DeployMetrics is what a deployment's address - or a deploy project's - was asked, and how it answered: a point a step
// over the last hour (60 s steps), 6 hours (5 minutes), day (15 minutes) or 7 days (an hour), the oldest first. A minute
// shows about 20 seconds after it ends, so the last point of a step longer than a minute may hold only part of it.
type DeployMetrics struct {
	Object   string   `json:"object"`
	Range    string   `json:"range"`
	StepS    int      `json:"step_s"`
	Services []string `json:"services"` // the deployments whose numbers are added up
	// the first minute counted - the deployment's first, or 7 days and an hour ago: a point before it says nothing; one
	// after it with no requests says 0
	KeptSince *time.Time          `json:"kept_since"`
	Points    []DeployMetricPoint `json:"points"`
	// the memory its size may hold, its deployments' added up (nil where not known), and the CPU use, a share of its size,
	// from which a deployment is busy
	MemoryLimitMB    *int64  `json:"memory_limit_mb"`
	BusyAbovePercent float64 `json:"busy_above_percent"`
	// how many instances of its deployments answer now: each point's CPU and memory are the average of a deployment's
	// instances, what one of them used, and its requests all of theirs
	Instances int `json:"instances"`
	// the size of its deployments' disks, in GB, added up: nil where none has one
	DiskSizeGB *int `json:"disk_size_gb"`
	// the versions of its deployments that went live in the range, oldest first (of the last 20 runs each keeps)
	Versions []DeployMetricVersion `json:"versions"`
}

// DeployMetricVersion is a version that went live in a metrics' range: when, of which deployment, the run that put it live and
// why (first, redeploy, files, restart, rollback or push), its commit (nil: none), and whether it started beside the live
// version, which served until it answered - no gap (true) - or the live version was stopped first (false); nil where none was
// live before it.
type DeployMetricVersion struct {
	At      time.Time `json:"at"`
	Service string    `json:"service"`
	Run     string    `json:"run"`
	Why     string    `json:"why"`
	Commit  *string   `json:"commit"`
	Beside  *bool     `json:"beside"`
}

// DeployAnswers is a step's answers from its app by their kind, and those with none (a WebSocket's switch, a visitor gone
// before its answer began): with the refused, they add up to its requests.
type DeployAnswers struct {
	OK           int64 `json:"2xx"`
	Redirects    int64 `json:"3xx"`
	ClientErrors int64 `json:"4xx"`
	Errors       int64 `json:"5xx"`
	None         int64 `json:"none"`
}

// DeployMetricPoint is a step's numbers: nil before KeptSince; its reply times nil when none was timed in it.
type DeployMetricPoint struct {
	At       time.Time `json:"at"`
	Requests *int64    `json:"requests"` // every request its address took, refused ones too
	Errors   *int64    `json:"errors"`   // its app's answers of 500 or more
	Refused  *int64    `json:"refused"`  // requests Wheelmachine answered in its app's place
	// its app's answers by their kind - nil where a minute of it was counted before they were - and its errors' share of the
	// requests its app was passed (its requests less the refused), in percent (nil: it was passed none)
	Answers      *DeployAnswers `json:"answers"`
	ErrorPercent *float64       `json:"error_percent"`
	// how long its app took to begin an answer: half, 90%, 95% and 99% began within these, in milliseconds (within 12.5%)
	P50MS    *float64 `json:"p50_ms"`
	P90MS    *float64 `json:"p90_ms"`
	P95MS    *float64 `json:"p95_ms"`
	P99MS    *float64 `json:"p99_ms"`
	BytesOut *int64   `json:"bytes_out"` // what its app's answers carried
	BytesIn  *int64   `json:"bytes_in"`  // what its visitors sent its app: each request's headers and body
	// its CPU use, a share of its size, and the most memory its app held in a minute of the step - its app's own, never anything
	// else that runs beside it: nil where none was read
	CPUPercent *float64 `json:"cpu_percent"`
	MemoryMB   *float64 `json:"memory_mb"`
	// what its files took when last measured in the step - its disk, else its app's own folder: nil where none was measured
	DiskMB *float64 `json:"disk_mb"`
}

// DeployPullRequest is a preview's pull request.
type DeployPullRequest struct {
	Number int64  `json:"number"`
	URL    string `json:"url"`
}

// DeployPushHook is where GitLab sends a deployment's pushes, and the token it sends with them: its person's alone.
type DeployPushHook struct {
	Object string `json:"object"`
	URL    string `json:"url"`
	Token  string `json:"token"`
}

// DeploySource is where a deployment's code comes from.
type DeploySource struct {
	Kind       string  `json:"kind"` // repo, url, upload or image
	Provider   *string `json:"provider"`
	Connection *string `json:"connection"`
	Host       *string `json:"host"` // a repository's host, or an image's registry
	Repo       *string `json:"repo"`
	URL        *string `json:"url"`
	// an image's name in full (docker.io/acme/web:1.4), and for a private one the name its registry is signed in to with and
	// the secret that holds its token, by name - never a value; nil for any other source
	Image          *string `json:"image"`
	Username       *string `json:"username"`
	PasswordSecret *string `json:"password_secret"`
}

// DeployRun is one go at making a version of a deployment live.
type DeployRun struct {
	Object string `json:"object"`
	ID     string `json:"id"`
	Why    string `json:"why"`   // first, redeploy, files, restart, rollback, push or changes
	State  string `json:"state"` // queued, working, live, failed or cancelled
	Step   string `json:"step"`
	// Kept says its version is kept still, to roll back to: the live one, and the two before it. RollbackTo is the run whose
	// version a rollback made live again.
	Kept       bool    `json:"kept"`
	RollbackTo *string `json:"rollback_to"`
	Progress   int     `json:"progress"`
	Note       *string `json:"note"`
	// WaitingFor is "room" while it waits to start - busy just now - and goes on by itself as soon as it can; nil otherwise.
	WaitingFor *string    `json:"waiting_for"`
	Failure    *string    `json:"failure"`
	Commit     *string    `json:"commit"`
	Branch     *string    `json:"branch"`
	Files      *int       `json:"files"`
	CreatedAt  time.Time  `json:"created_at"`
	StartedAt  *time.Time `json:"started_at"`
	EndedAt    *time.Time `json:"ended_at"`
	PushedBy   *string    `json:"pushed_by"` // who pushed, on GitHub or GitLab, for a run a push began
	// Live says its version is the one live now. Who began it: a person, an agent you connected, who pushed, or Wheelmachine
	// for a restart. BuildS is how long its build took, in seconds, once it has built; nil for one that built nothing. TookMS
	// is how long it took, in milliseconds, from when it was asked until it was live or ended; nil while it goes on.
	Live   bool      `json:"live"`
	Who    DeployWho `json:"who"`
	BuildS *int      `json:"build_s"`
	TookMS *int64    `json:"took_ms"`
	// Message is the title of the commit it fetched (a rollback's, of the version it made live again): nil for files. Steps
	// are those it went through, in order: nil before it has begun, and for a run from before steps were kept.
	Message *string      `json:"message"`
	Steps   []DeployStep `json:"steps"`
	// ByItself is what Wheelmachine knows of a run it began by itself, the live version having crashed 3 times in 10 minutes:
	// nil for any other. EndedWhy is why its version stopped being live, where Wheelmachine knows it: rolled_back_by_itself.
	ByItself *DeployByItself `json:"by_itself"`
	EndedWhy *string         `json:"ended_why"`
	// Digest is the image a run of an image runs (sha256:...), pulled or built from a Dockerfile: the very one a rollback to it
	// starts again. Nil for any other run, and before it has one.
	Digest *string `json:"digest"`
	// Restarts is, for the live run in a deployment's runs, how many times its app was started again once it ended by itself, when
	// it last was and how it had ended: nil for any other run, for one never started again so, and where that could not be read
	// just now. Its log says each as it comes: "Started again 0.4 s after it ended."
	Restarts *DeployRestarts `json:"restarts"`
}

// DeployRestarts is how many times a deployment's live version was started again once its app ended by itself (Count, in every
// instance that runs it, since it first started), when it last was (LastAt, to the second), and the exit code its app had ended
// with then (LastExitCode: 137 where it was stopped by force, as when it ran out of memory).
type DeployRestarts struct {
	Count        int       `json:"count"`
	LastAt       time.Time `json:"last_at"`
	LastExitCode int       `json:"last_exit_code"`
}

// DeployStep is a step of a run: Step as DeployRun.Step says it, and State done for every step but the last, which is
// working while the run is and ends as the run did - but where the version before is put back (back), the step before it
// is failed, and back is done once the version before is back. EndedAt is nil while it goes on, and TookMS - how long it
// took, in milliseconds - too.
type DeployStep struct {
	Step      string     `json:"step"`
	State     string     `json:"state"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at"`
	TookMS    *int64     `json:"took_ms"`
}

// DeployByItself is what Wheelmachine knows of a run it began by itself: why (crashed), the version that crashed - its run and
// commit - how long the version it rolled back to had been live, in seconds, and, where it did not roll back, why
// (no_version_ran_well or rolled_back_once). Each is nil where it is not known.
type DeployByItself struct {
	Why         string  `json:"why"`
	Version     *string `json:"version"`
	Commit      *string `json:"commit"`
	BackToLiveS *int    `json:"back_to_live_s"`
	Stayed      *string `json:"stayed"`
}

// DeploySourceCreate says where the code of a new deployment comes from: a repository of a connection (Connection and
// Repo), a public repository's https address (URL), files sent next (Upload), or an image ready in a registry (Image), by
// its name as the registry takes it - for a private one with the name its registry is signed in to with (Username) and the
// secret that holds its token, by name (PasswordSecret).
type DeploySourceCreate struct {
	Connection     string `json:"connection,omitempty"`
	Repo           string `json:"repo,omitempty"`
	URL            string `json:"url,omitempty"`
	Upload         bool   `json:"upload,omitempty"`
	Image          string `json:"image,omitempty"`
	Username       string `json:"username,omitempty"`
	PasswordSecret string `json:"password_secret,omitempty"`
}

// DeploymentCreate is a new deployment. Source and Start are needed, and Port for an app, unless Template is given: a template's
// id (DeployTemplates), whose files the API sends itself, and which says how it builds, starts and runs where Build, Start and
// Port are left out, and its name where Name is. RunsAs is chosen now for good: DeployRunsApp ("" too), DeployRunsWorker or
// DeployRunsJob, which runs on Schedule - five fields as cron reads them, in UTC, at least 5 minutes apart; "" for by hand alone
// - each run stopped at TimeLimitS seconds (60 to 86400; 0 for an hour).
// One that runs an image - one of an image, or built from the Dockerfile at the path Dockerfile gives in its code - runs its
// image's own command, and an app of it listens on the port its image says, where Start and Port are left out; it has no Build.
type DeploymentCreate struct {
	Name      string             `json:"name,omitempty"`
	Project   string             `json:"project,omitempty"`
	Source    DeploySourceCreate `json:"source,omitzero"`
	Template  string             `json:"template,omitempty"`
	Branch    string             `json:"branch,omitempty"`
	Build     string             `json:"build,omitempty"`
	Start     string             `json:"start,omitempty"`
	Port      int                `json:"port,omitempty"`
	CPUs      int                `json:"cpus,omitempty"`
	Type      string             `json:"type,omitempty"`
	Region    string             `json:"region,omitempty"`
	Secrets   []string           `json:"secrets,omitempty"`
	KeepAwake *bool              `json:"keep_awake,omitempty"` // nil: it runs all the time; false: it sleeps once nobody has visited for IdleAfterS
	// with KeepAwake false, how long in seconds it waits with no visit before it sleeps, from DeployIdleAfterLeast to
	// DeployIdleAfterMost; 0 for half an hour
	IdleAfterS int `json:"idle_after_s,omitempty"`
	// what runs once before each new version starts, as Deployment.BeforeStart says; "" for none
	BeforeStart string `json:"before_start,omitempty"`
	// nil: on for a repository of a connection
	PushDeploys        *bool `json:"push_deploys,omitempty"`
	Previews           bool  `json:"previews,omitempty"`
	PreviewsGetSecrets bool  `json:"previews_get_secrets,omitempty"`
	// its kind and its size; nil: the size CPUs or Type says, Ultra by its CPUs - of none, Standard CPU 2X · 512 MB - paid by
	// the second as it runs
	Plan *DeployPlanCreate `json:"plan,omitempty"`
	// how it runs; a scheduled job's schedule and time limit
	RunsAs     string `json:"runs_as,omitempty"`
	Schedule   string `json:"schedule,omitempty"`
	TimeLimitS int    `json:"time_limit_s,omitempty"`
	Dockerfile string `json:"dockerfile,omitempty"`
	// an app's: how many seconds a new version has to answer its health check with a 2xx or 3xx before it goes live, 10 to 900;
	// 0: none, any answer within two minutes
	HealthTimeoutS int `json:"health_timeout_s,omitempty"`
	// what it can reach of the internet; nil: everything
	Reach *DeployReach `json:"reach,omitempty"`
	// a disk kept through every deploy (PutDeployDisk): at /data, of 5 GB, but for what it says; nil: none
	Disk *DeployDiskChange `json:"disk,omitempty"`
	// the most a request to its address may carry, in MB, from 1 to DeployUploadMost; 0: none but the 512 MB every request has
	UploadLimitMB int `json:"upload_limit_mb,omitempty"`
	// its watch paths, as Deployment.Watch says them; none: every push deploys it
	Watch []string `json:"watch,omitempty"`
	// its own variables, each a plain value by name, which its first build and its first start have; never a secret's value,
	// which goes by name in Secrets - a name in one of the two
	Variables map[string]string `json:"variables,omitempty"`
	// a database of the account's it is linked to, by its name or its id: its build and every start have the database's address
	// and public key, under the names apps with supabase-js read them by (those Variables and Secrets do not give); "": none
	Database string `json:"database,omitempty"`
}

// DeployDisk is a deployment's disk: a folder its code finds at Path and in $DATA_DIR, kept through every deploy, rollback,
// restart and crash, and while it sleeps. Its size comes out of the deployment's own space. UsedBytes is what is on it as it was
// last measured, at MeasuredAt (nil before it was), and Full says that is past its size: files still go on until that space is
// full. Applied is false while a change of it waits for its app's next start - its app paused as it was added, moved or removed.
type DeployDisk struct {
	Object     string     `json:"object"`
	Path       string     `json:"path"`
	SizeGB     int        `json:"size_gb"`
	UsedBytes  *int64     `json:"used_bytes"`
	MeasuredAt *time.Time `json:"measured_at"`
	Full       bool       `json:"full"`
	Applied    bool       `json:"applied"`
	CreatedAt  time.Time  `json:"created_at"`
}

// DeployDiskChange is a disk asked for: what is nil stays as it is - for a new one, /data and 5 GB.
type DeployDiskChange struct {
	Path   *string `json:"path,omitempty"`
	SizeGB *int    `json:"size_gb,omitempty"`
}

// DeploymentChange is what changes in a deployment: what is nil stays.
type DeploymentChange struct {
	Name      *string `json:"name,omitempty"`
	Branch    *string `json:"branch,omitempty"`
	Build     *string `json:"build,omitempty"`
	Start     *string `json:"start,omitempty"`
	Port      *int    `json:"port,omitempty"`
	KeepAwake *bool   `json:"keep_awake,omitempty"`
	// how long in seconds one that sleeps when idle waits with no visit before it sleeps, as DeploymentCreate's: changed at once,
	// with no restart of its app; with KeepAwake false, one that runs all the time is let sleep after it
	IdleAfterS         *int    `json:"idle_after_s,omitempty"`
	PushDeploys        *bool   `json:"push_deploys,omitempty"`
	BeforeStart        *string `json:"before_start,omitempty"` // as Deployment.BeforeStart says, from its next deploy: "" for none
	Previews           *bool   `json:"previews,omitempty"`
	PreviewsGetSecrets *bool   `json:"previews_get_secrets,omitempty"`
	AutoRoll           *bool   `json:"auto_roll,omitempty"`
	// a scheduled job's schedule ("" to run it by hand alone) and time limit, in seconds
	Schedule   *string `json:"schedule,omitempty"`
	TimeLimitS *int    `json:"time_limit_s,omitempty"`
	// an app's health check timeout, from its next run: 10 to 900 seconds, or 0 for none
	HealthTimeoutS *OffSeconds `json:"health_timeout_s,omitempty"`
	// for one built from its Dockerfile, that file's path; for one of an image, the image its next runs pull, and the name and
	// secret that sign in to its registry - both, or both empty for a public image; one of another registry keeps none unless
	// both are given with it
	Dockerfile     *string `json:"dockerfile,omitempty"`
	Image          *string `json:"image,omitempty"`
	Username       *string `json:"username,omitempty"`
	PasswordSecret *string `json:"password_secret,omitempty"`
	// what it can reach of the internet
	Reach *DeployReach `json:"reach,omitempty"`
	// its watch paths, as Deployment.Watch says them: an empty list for none, when every push deploys it
	Watch *[]string `json:"watch,omitempty"`
	// the most a request to its address may carry, in MB, from 1 to DeployUploadMost: a larger one is answered 413, and one that
	// says its size never reaches its app; 0 turns that off, and any request up to the 512 MB every request has is passed on.
	// Changed at once
	UploadLimitMB *int `json:"upload_limit_mb,omitempty"`
	// its size: changed by a run that starts at once - or, kept for Deploy, by the run that deploys it - which moves it there while
	// its live version serves on (a worker, and an app with a disk, stop first); it is charged at the new size by the second from
	// then. Never a preview's, nor one made from a type
	Plan *DeploySizeChange `json:"plan,omitempty"`
}

// DeploySizeChange is a deployment's new size, by its ID as GET /v1/sizes lists them under deploy (ultra-2x-4gb, standard-2x-512mb).
type DeploySizeChange struct {
	Size string `json:"size"`
}

// DeployUploadMost is the most a deployment's upload limit may be, in MB: the 512 MB any request to an address may carry.
const DeployUploadMost = 512

// DeployIdleAfterLeast and DeployIdleAfterMost are how long, in seconds, a deployment that sleeps when idle may wait with no visit
// before it sleeps: from 5 minutes to a day. DeployIdleAfterDefault is how long it waits when none is said: half an hour.
const (
	DeployIdleAfterLeast   = 300
	DeployIdleAfterMost    = 86400
	DeployIdleAfterDefault = 1800
)

// OffSeconds is a number of seconds of a setting that 0 turns off: 0 is sent as null, which the API reads as none.
type OffSeconds int

func (s OffSeconds) MarshalJSON() ([]byte, error) {
	if s == 0 {
		return []byte("null"), nil
	}
	return []byte(strconv.Itoa(int(s))), nil
}

// DeployDetect asks how code most likely builds and starts: a source's, or that of files about to be sent, by name,
// each with its contents or nil for one that is there, unread. Or, by Image alone, the size a deployment of an image starts at.
type DeployDetect struct {
	Source *DeploySourceCreate `json:"source,omitempty"`
	Branch string              `json:"branch,omitempty"`
	Files  map[string]*string  `json:"files,omitzero"` // (empty is said: a folder with none of them)
	// what it is to reach, of which To alone is read: code whose only build file is a Dockerfile is read as code where it is less
	// than everything, as one run from an image reaches everything for now; nil: everything
	Reach *DeployReach `json:"reach,omitempty"`
	// read as code where a Dockerfile is beside it in its top folder, as when its build or start is said: those then run as code,
	// not its Dockerfile. Code whose only build file is its Dockerfile is built from it all the same
	AsCode bool `json:"as_code,omitempty"`
	// an image ready in a registry, by its name as DeploymentCreate's Source takes it, given alone: the guess then says only the
	// size a deployment of it starts at when none is given (ultra-2x-4gb for MySQL's), nothing being read of the image - its
	// runtime docker, its build and start empty and its port 0, its own
	Image string `json:"image,omitempty"`
}

// DeployGuess is how code most likely builds and starts, to change as needed.
type DeployGuess struct {
	Object  string `json:"object"`
	Runtime string `json:"runtime"`
	// what it is built with, as a deployment's Framework says it; nil where nothing says
	Framework *string `json:"framework"`
	Build     string  `json:"build"`
	Start     string  `json:"start"`
	Port      int     `json:"port"`
	Note      *string `json:"note"`
	// the Dockerfile it is most likely built from, by its path in its code, to give as DeploymentCreate's Dockerfile, which
	// leaves Build out; nil for code built otherwise, and while deploy_images in GET /v1/sizes is not open
	Dockerfile *string `json:"dockerfile"`
	// the size a deployment of it starts at when none is given, by its ID: the smallest that fits what it is - standard-2x-512mb
	// for most. "" from an API from before
	Size string `json:"size"`
}

// DeployTemplate is an app a deployment can start from: what it makes (Kinds, a word a part) and the makers' marks it is
// shown with, one a part. One that cannot be deployed yet says why in OpensLater, and has no framework, runtime,
// commands, port, name or files. One of several services lists them in Services, and has none of those of its own: a
// project is made from it (CreateDeployProject with Template), never one deployment alone.
type DeployTemplate struct {
	Object   string `json:"object"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	// the block of a project it can be made as (DeployBlock.Template) - frontend, backend, worker, job or database; nil for a
	// whole project of several services, and for an agent
	Block      *string  `json:"block"`
	Kinds      []string `json:"kinds"`
	Marks      []string `json:"marks"`
	Available  bool     `json:"available"`
	OpensLater *string  `json:"opens_later"`
	Framework  *string  `json:"framework"`
	Runtime    *string  `json:"runtime"`
	// how it builds ("": nothing to build) and starts, how a deployment made from it runs (app, worker or job), and the port
	// it listens on unless $PORT says another - nil for a worker or a job
	Build  *string `json:"build"`
	Start  *string `json:"start"`
	RunsAs *string `json:"runs_as"`
	Port   *int    `json:"port"`
	// the name a deployment made from it takes when none is given
	DefaultName *string `json:"default_name"`
	// the Dockerfile in its files it is built from, for one built from its Dockerfile (its build then empty, and its start
	// empty for its image's own command)
	Dockerfile *string `json:"dockerfile"`
	// the size a deployment made from it starts at when none is given, by its ID: the smallest that fits what it is; nil for
	// one that cannot be deployed yet, and for one of several services, each of which says its own
	Size *string `json:"size"`
	// its files' paths, sorted; none for one of several services, each of which lists its own
	Files []string `json:"files"`
	// for one of several services, each, in the order they are made; none for one of one
	Services []DeployTemplateService `json:"services"`
}

// DeployTemplateService is a service of a template of several: its name in the project made from it, what it is built
// with and runs as, how it builds ("": nothing to build) and starts, the port it listens on unless $PORT says another,
// the size it starts at, its files' paths, sorted, and the variables it is made with, by name - those that reach the other
// services written as references to them, as ${{api.ADDRESS}}.
type DeployTemplateService struct {
	Name      string            `json:"name"`
	Framework *string           `json:"framework"`
	Runtime   *string           `json:"runtime"`
	Build     string            `json:"build"`
	Start     string            `json:"start"`
	Port      int               `json:"port"`
	Size      string            `json:"size"`
	Files     []string          `json:"files"`
	Variables map[string]string `json:"variables"`
}

// DeployRepo is a repository that can be deployed into a team.
type DeployRepo struct {
	Object     string     `json:"object"`
	Connection string     `json:"connection"`
	Provider   string     `json:"provider"`
	Host       string     `json:"host"`
	Repo       string     `json:"repo"`
	Shared     bool       `json:"shared"` // given to the team already; false: deploying it gives it the team to read first
	UpdatedAt  *time.Time `json:"updated_at"`
}

// DeployLog is a deployment's log: a run's own (build), or the end of what the app itself writes (app).
type DeployLog struct {
	Object string  `json:"object"`
	Kind   string  `json:"kind"`
	Run    *string `json:"run"`
	Text   string  `json:"text"`
	Done   bool    `json:"done"`
}

// DeployLogLine is a line an app wrote: when, to the millisecond, to which stream (stdout or stderr; system for what
// Wheelmachine says of the app, such as when it ended), and by which of its instances. A version started before lines
// came with times gives neither.
type DeployLogLine struct {
	At       *time.Time `json:"at"`
	Stream   *string    `json:"stream"`
	Instance int        `json:"instance"`
	Text     string     `json:"text"`
}

// DeployLogLines is an app's lines after a place, oldest first: Next is where they end, to ask for the lines after them;
// More, that more are there already; Missed, that some came faster than they are kept and are gone; Done, that the app is
// not running.
type DeployLogLines struct {
	Object string          `json:"object"`
	Kind   string          `json:"kind"`
	Run    *string         `json:"run"`
	Lines  []DeployLogLine `json:"lines"`
	Next   string          `json:"next"`
	More   bool            `json:"more"`
	Missed bool            `json:"missed"`
	Done   bool            `json:"done"`
}

// DeployRequestLine is a request a deployment's address answered, as its request log keeps it: when it came, its method,
// its path (never its query string), its status (nil: its answer began with none, such as a WebSocket's), how long it took,
// its bytes in and out, its id - the X-Request-Id its visitor was answered with, its app's own where it gave one - and the
// instance that answered it (nil: Wheelmachine did, in its app's place).
type DeployRequestLine struct {
	At        time.Time `json:"at"`
	Method    string    `json:"method"`
	Path      string    `json:"path"`
	Status    *int      `json:"status"`
	MS        float64   `json:"ms"`
	BytesIn   int64     `json:"bytes_in"`
	BytesOut  int64     `json:"bytes_out"`
	RequestID string    `json:"request_id"`
	Instance  *int      `json:"instance"`
}

// DeployRequestsNotKept is a second in which requests came that its request log did not keep, and how many: more than 200
// came in it, or more at once than could be written.
type DeployRequestsNotKept struct {
	At    time.Time `json:"at"`
	Count int64     `json:"count"`
}

// DeployRequestLines is a deployment's request log after a place, oldest first: Next is where it ends, to ask for the lines
// kept after it; More, that more were kept already.
type DeployRequestLines struct {
	Object  string                  `json:"object"`
	Kind    string                  `json:"kind"`
	Lines   []DeployRequestLine     `json:"lines"`
	NotKept []DeployRequestsNotKept `json:"not_kept"`
	Next    string                  `json:"next"`
	More    bool                    `json:"more"`
}

// DeployProject is an app deployed: its deployments are its services, in its environments - its Production, and a
// preview for each pull request that gets one.
type DeployProject struct {
	Object string `json:"object"`
	ID     string `json:"id"`
	Name   string `json:"name"` // its own in the account: small letters, digits and dashes
	// the team its deployments are in - an empty one's, the team it was made in - and the region they run in (nil where
	// none was asked for)
	Project string  `json:"project"`
	Place   *string `json:"place"`
	// its Production deployment's state and address; nil while it has none: an empty project, or one whose last deployments
	// are being deleted
	State *string `json:"state"`
	URL   *string `json:"url"`
	// the address of its name - https://shop.run.wheelmachine.ai - from the moment it is made, live or not; nil in the
	// moments before it has one
	Address *string `json:"address"`
	// its newest deploy, of any of its deployments; nil before there is one
	LastDeploy *DeployProjectDeploy `json:"last_deploy"`
	// what its deployments came to this month, in dollars
	MonthUSD  float64   `json:"month_usd"`
	CreatedAt time.Time `json:"created_at"`
	// those of its deployments the key sees: in the list (ListDeployProjects) each with its ID, Name, Kind, State, Asleep and
	// RunningState alone, and Object "deploy_service"; for one project alone (GetDeployProject), each whole
	Services []Deployment `json:"services,omitempty"`
	// given for one project alone: its environments, Production first; and the instances its deployments run as now
	Environments []DeployEnvironment `json:"environments,omitempty"`
	Instances    []DeployInstance    `json:"instances,omitempty"`
	// ...and its settings
	Protection *DeployProtection `json:"protection,omitempty"`
	Pushes     *DeployPushes     `json:"pushes,omitempty"`
}

// DeployProtection is a deploy project's protection from floods, off until it is turned on: whether one address's requests
// past PerMinute a minute are slowed down, whether it is under attack - visitors' browsers pass a short check before its
// apps, and programs calling them are told to wait - and what was slowed today (UTC) at its deployments the key sees, added
// together.
type DeployProtection struct {
	On             bool  `json:"on"`
	PerMinute      int   `json:"per_minute"`
	UnderAttack    bool  `json:"under_attack"`
	SlowedToday    int64 `json:"slowed_today"`
	AddressesToday int64 `json:"addresses_today"`
}

// DeployPushes says whether each push to its branch deploys each of a deploy project's deployments from a repository,
// and each pull request gets a preview of each from GitHub: false while one of them does not.
type DeployPushes struct {
	DeployOnPush bool `json:"deploy_on_push"`
	Previews     bool `json:"previews"`
}

// DeployProjectChange is what UpdateDeployProject changes; nil leaves a setting as it is.
type DeployProjectChange struct {
	Protection *DeployProtectionChange `json:"protection,omitempty"`
	Pushes     *DeployPushesChange     `json:"pushes,omitempty"`
}

// DeployProtectionChange turns protection on or off, sets how many requests a minute one address may make - 100 to 10,000,
// in steps of 100 - and puts the project under attack or takes it out.
type DeployProtectionChange struct {
	On          *bool `json:"on,omitempty"`
	PerMinute   *int  `json:"per_minute,omitempty"`
	UnderAttack *bool `json:"under_attack,omitempty"`
}

// DeployPushesChange sets whether pushes deploy, and pull requests get previews, on each deployment that can take it.
type DeployPushesChange struct {
	DeployOnPush *bool `json:"deploy_on_push,omitempty"`
	Previews     *bool `json:"previews,omitempty"`
}

// DeployAlerts is a deploy project's alerts: each of the seven on or off, and where they go, in order.
type DeployAlerts struct {
	Object string              `json:"object"`
	Alerts DeployAlertSwitches `json:"alerts"`
	SendTo []DeployAlertTo     `json:"send_to"`
}

// DeployAlertSwitches says which of a deploy project's alerts are on. Crash: an app does not answer or keeps ending, what
// was done about it - started again, rolled back by itself or not - and that it is back. DeployFails: a deploy failed.
// Busy: a deployment has been busy for 5 minutes. Errors: over 5 minutes, more than 2% of the requests an app answered
// were its errors, at least 5 of them. AgentAsks: an agent's call waits for a person's OK. JobFails: a scheduled job's run
// failed, or was stopped at its time limit - off until it is turned on. ScalingHeld: a deployment's budget for scaling stopped
// the instances added when it was busy, or kept one from being added (DeployScaling) - off until it is turned on.
type DeployAlertSwitches struct {
	Crash       bool `json:"crash"`
	DeployFails bool `json:"deploy_fails"`
	Busy        bool `json:"busy"`
	Errors      bool `json:"errors"`
	AgentAsks   bool `json:"agent_asks"`
	JobFails    bool `json:"job_fails"`
	ScalingHeld bool `json:"scaling_held"`
}

// DeployAlertTo is where a deploy project's alerts go (Kind "email"): someone in the account who sees the project - by Name
// ("Name · @handle") and by id (Person) - at the e-mail address they sign in with (To, "" where the organisation's members
// list shows you no address of theirs), on or off. SetDeployAlerts takes one by To, or by Person as GetDeployAlerts gives it.
type DeployAlertTo struct {
	Kind   string `json:"kind"`
	To     string `json:"to,omitempty"`
	Name   string `json:"name,omitempty"`
	Person string `json:"person,omitempty"`
	On     bool   `json:"on"`
}

// DeployAlertsChange is what SetDeployAlerts sets: the alerts named on or off, the rest as they are; and, when SendTo is
// not nil, where they go in place of where they went - an empty list sends them nowhere.
type DeployAlertsChange struct {
	Alerts *DeployAlertSwitchesChange `json:"alerts,omitempty"`
	SendTo *[]DeployAlertTo           `json:"send_to,omitempty"`
}

// DeployAlertSwitchesChange turns each alert named on or off; nil leaves one as it is.
type DeployAlertSwitchesChange struct {
	Crash       *bool `json:"crash,omitempty"`
	DeployFails *bool `json:"deploy_fails,omitempty"`
	Busy        *bool `json:"busy,omitempty"`
	Errors      *bool `json:"errors,omitempty"`
	AgentAsks   *bool `json:"agent_asks,omitempty"`
	JobFails    *bool `json:"job_fails,omitempty"`
	ScalingHeld *bool `json:"scaling_held,omitempty"`
}

// DeployProjectDeploy is a deploy project's newest deploy: a run of one of its deployments.
type DeployProjectDeploy struct {
	Run     string `json:"run"`
	Service string `json:"service"` // the deployment it deployed
	Why     string `json:"why"`     // first, redeploy, files, rollback, push or changes
	State   string `json:"state"`
	// in an organisation, the person it went in the name of (nil in your own account); and who pushed, on GitHub or
	// GitLab, for one a push began
	By       *PersonName `json:"by"`
	PushedBy *string     `json:"pushed_by"`
	// who did it: a person, an agent you connected by its name, or who pushed
	Who DeployWho `json:"who"`
	At  time.Time `json:"at"`
	// how far it is while it is under way, 0 to 99; nil once it has ended
	Progress *int `json:"progress"`
}

// DeployWho is who did something on Deploy.
type DeployWho struct {
	Kind string `json:"kind"` // person, agent (one you connected), or wheelmachine (what it did itself, such as starting an app again)
	// a person's id and handle (without the @); nil for an agent, Wheelmachine, and who pushed on GitHub or GitLab
	ID     *string `json:"id"`
	Name   string  `json:"name"` // a person's name; an agent's, as it was shown when you connected it; for a push, who pushed
	Handle *string `json:"handle"`
	// which logo to show with it: an agent's own, github or gitlab for a push, wheelmachine; nil for a person
	Logo *string `json:"logo"`
}

// DeployResult is how something done on Deploy went.
type DeployResult struct {
	State    string `json:"state"`    // deploying, queued, live, failed, cancelled or done; not_done for an agent's call declined or run out, or a push that changed nothing its service watches
	Progress *int   `json:"progress"` // how far a deploy under way is, 0 to 99; nil otherwise
	Words    string `json:"words"`    // the same in plain words, such as "Live" or "Deploying 42%"
}

// DeployEventPart is a project or a deployment an event was of: its id, and its name (nil for a project that is gone).
type DeployEventPart struct {
	ID   string  `json:"id"`
	Name *string `json:"name"`
}

// DeployEvent is something done to a deploy project: who did it, what, to which project and deployment, and how it went.
type DeployEvent struct {
	Object string    `json:"object"`
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	Action string    `json:"action"` // as the audit names it, such as deploy.create or deploy.rollback
	What   string    `json:"what"`   // what was done, in plain words
	Who    DeployWho `json:"who"`
	// the project (nil for an event from before projects whose deployment is gone) and the deployment it was done to
	Project *DeployEventPart `json:"project"`
	Service DeployEventPart  `json:"service"`
	// the run it began, for a deploy; and how it went, nil once that is no longer known
	Run    *string       `json:"run"`
	Result *DeployResult `json:"result"`
	// for a deploy, the title of the commit its run put live, or was to; nil otherwise
	Detail *string `json:"detail"`
	// for what an agent did or asked: the rule it met (DeployRules), how it went past it, and the request it waited as when it
	// waited for approval; nil for what a person did
	Rule     *string         `json:"rule"`
	Approval *DeployApproval `json:"approval"`
	Request  *string         `json:"request"`
}

// DeployApproval is how an agent's call went past its rule.
type DeployApproval struct {
	State string `json:"state"` // auto (its rule is alone), approved, declined or expired
	Words string `json:"words"` // the same in plain words, such as "Auto-approved" or "Approved by you"
}

// DeployActivityPage is a page of Deploy's activity and, on the first page, the agents' calls waiting for approval that the
// reader may decide, signed in to the dashboard: none to a key.
type DeployActivityPage struct {
	Page[DeployEvent]
	Waiting []Request `json:"waiting"`
}

// DeployActivityQuery narrows Deploy's activity. Every field may be left out.
type DeployActivityQuery struct {
	Project string // one project's events, by its id (dpj_...)
	Who     string // "people" or "agents" for theirs alone; "" or "everyone" for all
	Search  string // the events whose words, who, project or deployment hold this, in any case
	Limit   int    // events a page, 1 to 100; 0: the API's 50
	After   string // where a page begins: the Next of the page before
}

// DeployActivity is one page of what was done to the deploy projects the key sees, the newest first. A page may hold
// fewer events than its limit and still have a Next: ask for it to go on.
func (c *Client) DeployActivity(ctx context.Context, q DeployActivityQuery) (*DeployActivityPage, error) {
	v := url.Values{}
	for k, s := range map[string]string{"project": q.Project, "who": q.Who, "search": q.Search, "after": q.After} {
		if s != "" {
			v.Set(k, s)
		}
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	var page DeployActivityPage
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deploy/activity", query: v, timeout: callTimeout}, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

// AllDeployActivity walks Deploy's activity the query asks for, the newest first, asking for each page only when the one
// before it is used up. Stop early by breaking out of the loop.
func (c *Client) AllDeployActivity(ctx context.Context, q DeployActivityQuery) iter.Seq2[DeployEvent, error] {
	return all(q.After, func(after string) (*Page[DeployEvent], error) {
		p := q
		p.After = after
		page, err := c.DeployActivity(ctx, p)
		if err != nil {
			return nil, err
		}
		return &page.Page, nil
	})
}

// DeployEnvironment is an environment of a deploy project: its Production; a copy of it, or of another of its environments,
// such as staging (CreateDeployEnvironment); or a pull request's preview.
type DeployEnvironment struct {
	Object string `json:"object"`
	ID     string `json:"id"`
	Name   string `json:"name"` // production; a copy's own, such as staging; or a preview's pr- and its pull request's number
	Kind   string `json:"kind"` // production, copy or preview
	// a copy's and a preview's: the environment it was copied from; nil for Production
	From        *string            `json:"from"`
	PullRequest *DeployPullRequest `json:"pull_request"`
	// where its first app answers - a copy's at its own name, https://staging-shop.run.wheelmachine.ai; nil where it has no app,
	// or no name yet
	Address *string `json:"address"`
	// its services the key sees, by their ids
	Services []string `json:"services"`
	// a copy's or a preview's: how long it took from its making to every service of it live, the first time it was; nil until then
	ReadyMS   *int64    `json:"ready_ms"`
	CreatedAt time.Time `json:"created_at"`
}

// DeployEnvironmentCreate is a copy asked for: its name - small letters, digits and single dashes, at most 20, such as staging -
// and the environment it copies, by its id (den_...); Production when empty.
type DeployEnvironmentCreate struct {
	Name string `json:"name"`
	From string `json:"from,omitempty"`
}

// ListDeployEnvironments lists a deploy project's environments the key sees, Production first.
func (c *Client) ListDeployEnvironments(ctx context.Context, project string) ([]DeployEnvironment, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	var out Page[DeployEnvironment]
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deploy/projects/" + id + "/environments", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// GetDeployEnvironment shows one environment of a deploy project (den_...).
func (c *Client) GetDeployEnvironment(ctx context.Context, project, env string) (*DeployEnvironment, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	e, err := segment("environment", env)
	if err != nil {
		return nil, err
	}
	var out DeployEnvironment
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deploy/projects/" + id + "/environments/" + e, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateDeployEnvironment copies a deploy project's Production - or the environment From names - into a new environment, made
// whole: every service of it, with its settings, its plain variables and its secrets by name, deployed at once from the version
// live in the service it copies - nothing fetched or built - which goes on after this answer (WaitForDeployment, each of its
// Services); one with nothing live waits for Deploy. Its first app answers at an address of its own, it has no domain, and the
// environment it copies is left as it is. Each service of it is charged as every service is, and it counts as one of the copies
// and previews an account has at once. A call an agent's rules make wait for approval is a *WaitingForApproval.
func (c *Client) CreateDeployEnvironment(ctx context.Context, project string, in DeployEnvironmentCreate) (*DeployEnvironment, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	var out DeployEnvironment
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: "/v1/deploy/projects/" + id + "/environments", in: in, create: true,
		timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteDeployEnvironment deletes an environment of a deploy project but its Production, with every service of it and all their
// files; its addresses answer nothing from then on. It cannot be undone. Refused, and nothing deleted, unless the key may delete
// each of its services.
func (c *Client) DeleteDeployEnvironment(ctx context.Context, project, env string) error {
	id, err := segment("deploy project", project)
	if err != nil {
		return err
	}
	e, err := segment("environment", env)
	if err != nil {
		return err
	}
	return c.decodeHeld(ctx, call{method: http.MethodDelete, path: "/v1/deploy/projects/" + id + "/environments/" + e, timeout: callTimeout}, nil)
}

// IsDeployEnvironmentID says whether a word has the shape of an environment's id.
func IsDeployEnvironmentID(s string) bool { return hasIDShape(s, "den_") }

// FindDeployEnvironment gives the id of the environment of a deploy project named by idOrName: an id as it is, else the one of
// that name - production for its Production.
func (c *Client) FindDeployEnvironment(ctx context.Context, project, idOrName string) (string, error) {
	if IsDeployEnvironmentID(idOrName) {
		return idOrName, nil
	}
	return find("environment", strings.ToLower(idOrName), func(yield func(string, string) bool) error {
		list, err := c.ListDeployEnvironments(ctx, project)
		if err != nil {
			return err
		}
		for _, e := range list {
			if !yield(e.ID, e.Name) {
				return nil
			}
		}
		return nil
	})
}

// DeployInstance is an instance a deploy project's deployment runs as now: its number in the deployment, and its kind
// (first, or extra).
type DeployInstance struct {
	Object    string    `json:"object"`
	Service   string    `json:"service"` // the deployment it runs
	Number    int       `json:"number"`
	Kind      string    `json:"kind"`
	CreatedAt time.Time `json:"created_at"`
}

// DeployChange is a change to a deployment that waits for Deploy (DeployChanges), or is being deployed.
type DeployChange struct {
	Object      string `json:"object"`
	ID          string `json:"id"`
	Project     string `json:"project"`     // the deploy project
	Environment string `json:"environment"` // the environment of the deployment it changes
	Service     string `json:"service"`     // the deployment it changes
	// settings, or var: one of its settings or its variables; remove: it is deleted, with all its files; or add: a service
	// added to the project (AddDeployService), deployed for the first time - discarded, the service is deleted
	Kind string `json:"kind"`
	// the setting it changes, as DeploymentChange names it in JSON, or the variable (nil for a removal and a service added);
	// what it is now and what it becomes, each a string, a number or true or false - nil for a removal, a service added,
	// and a command or a health path you can't read
	Field  *string `json:"field"`
	Before any     `json:"before"`
	After  any     `json:"after"`
	Words  string  `json:"words"` // the change in plain words, such as "Port: 3000 → 8080"
	State  string  `json:"state"` // waiting or deploying
	Run    *string `json:"run"`   // the run deploying it; nil while it waits, and for a removal being done, which has none
	// why its last deploy failed, when it did: the live version stayed as it was, and it waits again
	Failure *string `json:"failure"`
	// the change that waited for the same setting before it, which it took the place of; nil for none
	Replaced  *DeployChangeReplaced `json:"replaced"`
	By        DeployChangeBy        `json:"by"`
	CreatedAt time.Time             `json:"created_at"`
}

// DeployChangeReplaced is a change that waited for a setting until a newer one took its place.
type DeployChangeReplaced struct {
	After     any            `json:"after"` // what it would have made the setting; nil for a command or a health path you can't read
	By        DeployChangeBy `json:"by"`
	CreatedAt time.Time      `json:"created_at"`
}

// DeployChangeBy is who made a change: a person, or an agent they connected.
type DeployChangeBy struct {
	Kind   string  `json:"kind"` // person or agent
	ID     *string `json:"id"`   // a person's id; nil for an agent
	Name   string  `json:"name"` // a person's name; an agent's, as it was shown when it was connected
	Handle *string `json:"handle"`
	Logo   *string `json:"logo"` // an agent's logo; nil for a person
}

// DeployServiceChange is a change of a deployment that waits for Deploy: what DeploymentChange changes at once - but AutoRoll
// and IdleAfterS, which always change at once, and are refused here - each field given a change of its own - a field given what is live now
// takes back its change that waits - or, alone, Remove: true deletes the deployment when Deploy is pressed, and false takes
// that back.
type DeployServiceChange struct {
	DeploymentChange
	HealthPath *string `json:"health_path,omitempty"` // what a check of the app asks for; empty for its page
	Remove     *bool   `json:"remove,omitempty"`
	// its name, with Remove: needed where it has a disk, as every file on its disk goes with it
	Confirm string `json:"-"`
}

// DeployChangesDeploy is what Deploy did with the changes that waited in an environment.
type DeployChangesDeploy struct {
	Object      string                 `json:"object"`
	Project     string                 `json:"project"`
	Environment string                 `json:"environment"`
	Services    []DeployChangesService `json:"services"` // each deployment that had changes waiting
}

// DeployChangesService is what became of one deployment's changes as Deploy was pressed.
type DeployChangesService struct {
	Service string `json:"service"` // the deployment
	// deploying: its run is begun (Run), with all its changes; removed: it is deleted, with all its files; waiting: it could
	// not be deployed now, and its changes wait (Words says why)
	State   string   `json:"state"`
	Run     *string  `json:"run"`
	Changes []string `json:"changes"` // the changes it took, by id
	Words   string   `json:"words"`
}

// ListDeployments gives the deployments the key sees, the newest first; of one project alone, if one is given by id.
func (c *Client) ListDeployments(ctx context.Context, project string) ([]Deployment, error) {
	q := url.Values{}
	if project != "" {
		q.Set("project", project)
	}
	var out Page[Deployment]
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deployments", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// IsDeploymentID says whether a word has the shape of a deployment's id.
func IsDeploymentID(s string) bool { return hasIDShape(s, "dep_") }

// FindDeployment gives the id of the deployment named by idOrName: an id as it is, else the one deployment of that name.
func (c *Client) FindDeployment(ctx context.Context, idOrName string) (string, error) {
	if IsDeploymentID(idOrName) {
		return idOrName, nil
	}
	return find("deployment", idOrName, func(yield func(string, string) bool) error {
		list, err := c.ListDeployments(ctx, "")
		if err != nil {
			return err
		}
		for _, d := range list {
			if !yield(d.ID, d.Name) {
				return nil
			}
		}
		return nil
	})
}

// DeploymentNamed gives the deployment of this name the key sees, in any case; nil when there is none. Deploying again in
// the same folder must not make a second deployment, each charged, and name-the-same besides.
func (c *Client) DeploymentNamed(ctx context.Context, name string) (*Deployment, error) {
	list, err := c.ListDeployments(ctx, "")
	if err != nil {
		return nil, err
	}
	for i := range list {
		if strings.EqualFold(list[i].Name, name) {
			return &list[i], nil
		}
	}
	return nil, nil
}

// CreateDeployment makes a deployment and begins its first run, which goes on after this answer. One of files then
// waits for them: SendDeploymentFiles. A call an agent's rules make wait for approval is a *WaitingForApproval, as for each
// write of a deployment or its domains.
func (c *Client) CreateDeployment(ctx context.Context, in DeploymentCreate) (*Deployment, error) {
	var out Deployment
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: "/v1/deployments", in: in, create: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetDeployment gives a deployment as it is now.
func (c *Client) GetDeployment(ctx context.Context, deployment string) (*Deployment, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	var out Deployment
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deployments/" + id, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListDeployProjects gives the deploy projects the key sees, the newest first: each app deployed, with its Production's
// state and address, its last deploy and what it came to this month.
func (c *Client) ListDeployProjects(ctx context.Context) ([]DeployProject, error) {
	var out Page[DeployProject]
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deploy/projects", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// UpdateDeployProject changes a deploy project's settings at once: its protection, and whether pushes deploy it and pull
// requests get previews, on each of its deployments that can take it. Previews turned off are deleted. A call an agent's rules
// make wait for approval is a *WaitingForApproval, as for every write of Deploy's - CreateDeployProject's and
// DeleteDeployProject's too.
func (c *Client) UpdateDeployProject(ctx context.Context, project string, change DeployProjectChange) (*DeployProject, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	var out DeployProject
	if err := c.decodeHeld(ctx, call{method: http.MethodPatch, path: "/v1/deploy/projects/" + id, in: change, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetDeployAlerts gives a deploy project's alerts: each on or off, and the e-mail addresses they go to - its holder's until
// they are set.
func (c *Client) GetDeployAlerts(ctx context.Context, project string) (*DeployAlerts, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	var out DeployAlerts
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deploy/projects/" + id + "/alerts", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetDeployAlerts turns a deploy project's alerts on or off and sets where they go, at once: each address the one someone
// in the account who sees the project signs in with. Only the person who deployed it can. A call an agent's rules make wait
// for approval is a *WaitingForApproval, as for every write of Deploy's.
func (c *Client) SetDeployAlerts(ctx context.Context, project string, change DeployAlertsChange) (*DeployAlerts, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	var out DeployAlerts
	if err := c.decodeHeld(ctx, call{method: http.MethodPut, path: "/v1/deploy/projects/" + id + "/alerts", in: change, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetDeployProject gives a deploy project (dpj_...) with its environments, its deployments, the instances they run as
// now and its settings.
func (c *Client) GetDeployProject(ctx context.Context, project string) (*DeployProject, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	var out DeployProject
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deploy/projects/" + id, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeployProjectCreate is what a deploy project is made with: its name, which its address comes from - small letters,
// digits and single dashes, at most 40 - where its deployments are to run (as ListRegions gives the places; wherever there
// is room when empty), its team (the key's first when empty), and the template it is made from (empty for none): a
// template's id (DeployTemplates), whose services are each made and deployed at once, wired to the others by the variables
// it gives them. A template of several services is deployed only so. Or, in the place of a template, the blocks it is made
// of (DeployBlock): up to five, one of each kind, each a service wired to the others by their addresses - those from a
// template deployed at once, an empty one waiting for its code.
type DeployProjectCreate struct {
	Name     string        `json:"name"`
	Place    string        `json:"place,omitempty"`
	Project  string        `json:"project,omitempty"`
	Template string        `json:"template,omitempty"`
	Blocks   []DeployBlock `json:"blocks,omitempty"`
}

// DeployBlock is a block of a project made of blocks: its Kind (DeployBlockFrontend, DeployBlockBackend, DeployBlockWorker,
// DeployBlockJob or DeployBlockDatabase, which opens later), the Template it is made from - one whose Block is its kind - or
// none for an empty block, which waits for its code; its service's Name (web, api, worker, job or db by its kind when
// empty); and for an app from a template, how many Instances it runs (1 to 10; 0 for one), the others added once its first
// version is live. The frontend, the worker and the job get API_URL as ${{api.ADDRESS}}, the backend WEB_ORIGIN as
// ${{web.ADDRESS}}, by the names the blocks have.
type DeployBlock struct {
	Kind      string `json:"kind"`
	Template  string `json:"template,omitempty"`
	Name      string `json:"name,omitempty"`
	Instances int    `json:"instances,omitempty"`
}

// The kinds of block (DeployBlock.Kind), in the order a project's are made.
const (
	DeployBlockFrontend = "frontend"
	DeployBlockBackend  = "backend"
	DeployBlockWorker   = "worker"
	DeployBlockJob      = "job"
	DeployBlockDatabase = "database"
)

// CreateDeployProject makes a deploy project, in its Production environment, and gives it its name's address at once:
// https://<name>.run.wheelmachine.ai where that is free, else the name with four letters or digits after it. Made from a
// template, each of its services has its first run begun, which goes on after this answer (WaitForDeployment); else it
// is empty, and answers nothing until something is deployed there. It stays until it is deleted.
func (c *Client) CreateDeployProject(ctx context.Context, in DeployProjectCreate) (*DeployProject, error) {
	var out DeployProject
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: "/v1/deploy/projects", in: in, create: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeployGitHubAsk is what PutDeployProjectOnGitHub asks: which of the account's GitHub connections (needed where it has
// several), the repository's name (the project's when empty), and whether it is private (it is, unless Private is false).
type DeployGitHubAsk struct {
	Connection string `json:"connection,omitempty"`
	Name       string `json:"name,omitempty"`
	Private    *bool  `json:"private,omitempty"`
}

// PutDeployProjectOnGitHub puts a project on GitHub: a repository made for it in the GitHub account the connection is
// installed on, with a folder for each of its services (web/, api/, ...) - a template's files, or a line saying its code goes
// there - each service then deploying from its folder, a push deploying it. The project as it is then. Where the app on
// GitHub sees only the repositories chosen for it, and not the new one, it says to add it there: called again, it carries on.
func (c *Client) PutDeployProjectOnGitHub(ctx context.Context, project string, in DeployGitHubAsk) (*DeployProject, error) {
	var out DeployProject
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: "/v1/deploy/projects/" + url.PathEscape(project) + "/github", in: in, create: true,
		timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeployServiceCreate is a service added to a deploy project: what DeploymentCreate is, but its team - a service runs in
// its project's team and place - and Kind, how it runs, as DeploymentCreate's RunsAs says (app when empty, worker or job; a template says its own), Root, the folder of its
// repository it is built and started in for a repository of several apps (apps/web; the whole repository when empty), and
// Environment (its project's Production, when given: other environments open later). Source and Start are needed, and Port
// for an app, unless Template is given: a template of one service. One that runs an image - of an image (Source's Image), or
// built from the Dockerfile at the path Dockerfile gives in its code - runs its image's own command, and an app of it listens
// on the port its image says, where Start and Port are left out; it has no Build.
type DeployServiceCreate struct {
	Name      string             `json:"name,omitempty"`
	Kind      string             `json:"kind,omitempty"`
	Source    DeploySourceCreate `json:"source,omitzero"`
	Template  string             `json:"template,omitempty"`
	Root      string             `json:"root,omitempty"`
	Branch    string             `json:"branch,omitempty"`
	Build     string             `json:"build,omitempty"`
	Start     string             `json:"start,omitempty"`
	Port      int                `json:"port,omitempty"`
	CPUs      int                `json:"cpus,omitempty"`
	Type      string             `json:"type,omitempty"`
	Region    string             `json:"region,omitempty"`
	Secrets   []string           `json:"secrets,omitempty"`
	KeepAwake *bool              `json:"keep_awake,omitempty"` // nil: it runs all the time; false: it sleeps once nobody has visited for IdleAfterS
	// as DeploymentCreate's: with KeepAwake false, how long in seconds it waits with no visit before it sleeps; 0 for half an hour
	IdleAfterS int `json:"idle_after_s,omitempty"`
	// what runs once before each new version starts, as Deployment.BeforeStart says; "" for none
	BeforeStart string `json:"before_start,omitempty"`
	// what a check of its app asks for; its page when empty. And how many seconds a new version has to answer it with a 2xx or
	// 3xx before it goes live, 10 to 900; 0: none, any answer within two minutes
	HealthPath     string `json:"health_path,omitempty"`
	HealthTimeoutS int    `json:"health_timeout_s,omitempty"`
	// nil: on for a repository of a connection
	PushDeploys        *bool `json:"push_deploys,omitempty"`
	Previews           bool  `json:"previews,omitempty"`
	PreviewsGetSecrets bool  `json:"previews_get_secrets,omitempty"`
	// a scheduled job's schedule and time limit, as DeploymentCreate's
	Schedule    string `json:"schedule,omitempty"`
	TimeLimitS  int    `json:"time_limit_s,omitempty"`
	Environment string `json:"environment,omitempty"`
	Dockerfile  string `json:"dockerfile,omitempty"`
	// what it can reach of the internet, as DeploymentCreate's - its own, whatever the project's others reach; nil: everything
	Reach *DeployReach `json:"reach,omitempty"`
	// a disk of its own, as DeploymentCreate's; nil: none
	Disk *DeployDiskChange `json:"disk,omitempty"`
	// the most a request to its address may carry, as DeploymentCreate's; 0: none but the 512 MB every request has
	UploadLimitMB int `json:"upload_limit_mb,omitempty"`
	// its watch paths, from Root, as DeploymentCreate's; none: every push deploys it
	Watch []string `json:"watch,omitempty"`
	// its kind and its size, as DeploymentCreate's; nil: the size CPUs or Type says, Ultra by its CPUs - of none, Standard CPU
	// 2X · 512 MB
	Plan *DeployPlanCreate `json:"plan,omitempty"`
	// its own variables, and a database it is linked to, as DeploymentCreate's
	Variables map[string]string `json:"variables,omitempty"`
	Database  string            `json:"database,omitempty"`
}

// AddDeployService adds a service to a deploy project (dpj_...), in its Production. Where Production has no service yet, it
// is deployed at once, as CreateDeployment deploys one: its first run begun, which goes on after this answer. Where it has,
// it waits for Deploy, its State DeployWaitingForDeploy, with a change of kind add (ListDeployChanges): nothing of it runs
// until Deploy is pressed for its project (DeployChanges), which begins its first run - one of files then waits for them
// (SendDeploymentFiles) - and discarding that change (DiscardDeployChange) deletes it. Two services of a project never have
// the same name: a variable names another service by it (${{api.ADDRESS}}). The first app of Production is reached at its
// project's address, every other app at its own, https://<service>-<project>.run.wheelmachine.ai; a worker or a job at none.
// A call an agent's rules make wait for approval is a *WaitingForApproval, as for every write of Deploy's.
func (c *Client) AddDeployService(ctx context.Context, project string, in DeployServiceCreate) (*Deployment, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	var out Deployment
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: "/v1/deploy/projects/" + id + "/services", in: in, create: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteDeployProject deletes a deploy project and every deployment in it, with all their files, its previews too. It cannot
// be undone. Refused, and nothing deleted, unless the key may delete each of its deployments.
func (c *Client) DeleteDeployProject(ctx context.Context, project string) error {
	return c.DeleteDeployProjectNamed(ctx, project, "")
}

// DeleteDeployProjectNamed is DeleteDeployProject for one with a deployment that has a disk, which is deleted only with the
// project's name: every file on its disks goes with it.
func (c *Client) DeleteDeployProjectNamed(ctx context.Context, project, name string) error {
	id, err := segment("deploy project", project)
	if err != nil {
		return err
	}
	cl := call{method: http.MethodDelete, path: "/v1/deploy/projects/" + id, timeout: callTimeout}
	if name != "" {
		cl.query = url.Values{"confirm": {name}}
	}
	return c.decodeHeld(ctx, cl, nil)
}

// IsDeployProjectID says whether a word has the shape of a deploy project's id.
func IsDeployProjectID(s string) bool { return hasIDShape(s, "dpj_") }

// FindDeployProject gives the id of the deploy project named by idOrName: an id as it is, else the one project of that name.
func (c *Client) FindDeployProject(ctx context.Context, idOrName string) (string, error) {
	if IsDeployProjectID(idOrName) {
		return idOrName, nil
	}
	return find("deploy project", idOrName, func(yield func(string, string) bool) error {
		list, err := c.ListDeployProjects(ctx)
		if err != nil {
			return err
		}
		for _, p := range list {
			if !yield(p.ID, p.Name) {
				return nil
			}
		}
		return nil
	})
}

// DeployName says whether a deploy project made now with a name would be reached at it.
type DeployName struct {
	Object string `json:"object"`
	Label  string `json:"label"`
	Free   bool   `json:"free"`
	// why not, in words to show as they are - "That name is taken." - and nil when it is free; and the address it would
	// have, nil when it is not free
	Why     *string `json:"why"`
	Address *string `json:"address"`
}

// GetDeployName says whether a deploy project made now with this name would be reached at it, and if not, why. It never
// says whose project has a name.
func (c *Client) GetDeployName(ctx context.Context, name string) (*DeployName, error) {
	label, err := segment("name", name)
	if err != nil {
		return nil, &Error{Code: CodeInvalidRequest, Detail: "a name is small letters, digits and single dashes, at most 40"}
	}
	var out DeployName
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deploy/names/" + label, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListDeployChanges gives the changes that wait for Deploy in a deploy project (dpj_...), and those being deployed, the oldest
// first: in one environment (den_...) alone, if one is given. A command's value shows only to whoever reads the deployment's
// commands.
func (c *Client) ListDeployChanges(ctx context.Context, project, environment string) ([]DeployChange, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if environment != "" {
		q.Set("environment", environment)
	}
	var out Page[DeployChange]
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deploy/projects/" + id + "/changes", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// StageDeployChange keeps a change of a deployment of the project to wait for Deploy, rather than make it at once as
// UpdateDeployment does: the same checks, and the same refusals. It answers the deployment's changes. As with every write of
// a deployment, of its changes and of Deploy, a call an agent's rules make wait for approval is a *WaitingForApproval.
func (c *Client) StageDeployChange(ctx context.Context, project, deployment string, change DeployServiceChange) ([]DeployChange, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	dep, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	var out Page[DeployChange]
	cl := call{method: http.MethodPatch, path: "/v1/deploy/projects/" + id + "/services/" + dep, in: change, timeout: callTimeout}
	if change.Confirm != "" {
		cl.query = url.Values{"confirm": {change.Confirm}}
	}
	if err := c.decodeHeld(ctx, cl, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// AddDeployInstance adds an instance to a deployment of the project, at once: another copy of its live version at its address,
// built from the same commit with the same variables and secrets, which takes requests once it answers. It answers the
// deployment. Refused with no live version yet, at 10 instances, where the account cannot pay, or when another cannot be added
// just now (conflict). As with every write of a deployment, a call an agent's rules make wait for approval is a *WaitingForApproval.
func (c *Client) AddDeployInstance(ctx context.Context, project, deployment string) (*Deployment, error) {
	return c.deployInstances(ctx, project, deployment, map[string]int{"add": 1})
}

// RemoveDeployInstance takes the newest instance away from a deployment of the project, at once: what it was answering
// finishes first. Refused where it runs one instance alone (conflict). It answers the deployment.
func (c *Client) RemoveDeployInstance(ctx context.Context, project, deployment string) (*Deployment, error) {
	return c.deployInstances(ctx, project, deployment, map[string]int{"remove": 1})
}

func (c *Client) deployInstances(ctx context.Context, project, deployment string, change map[string]int) (*Deployment, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	dep, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	var out Deployment
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: "/v1/deploy/projects/" + id + "/services/" + dep + "/instances", in: change,
		timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetDeployScaling sets how a deployment of the project scales by itself, at once: its fewest and most instances, and what
// those added when it is busy may come to in a month. It answers the deployment, its Scaling as set. Refused for a worker or
// a scheduled job, which run as one instance, and for more than one instance of a deployment that pauses when idle
// (conflict). As with every write of a deployment, a call an agent's rules make wait for approval is a *WaitingForApproval.
func (c *Client) SetDeployScaling(ctx context.Context, project, deployment string, ch DeployScalingChange) (*Deployment, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	dep, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	var out Deployment
	if err := c.decodeHeld(ctx, call{method: http.MethodPut, path: "/v1/deploy/projects/" + id + "/services/" + dep + "/scaling", in: ch,
		timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// A deploy project's autoscaling switch, as DeployAutoscaling and SetDeployAutoscaling answer it: whether it is on, the most
// instances a service of it runs while it is on, and each of its services - whether it scales then, its size, what an hour of one of
// its instances costs in the account's currency and the most instances it runs, or why it stays at one - with what they come to an
// hour, each at its most.
type DeployAutoscaling struct {
	Object    string                   `json:"object"` // "deploy_autoscaling"
	Project   string                   `json:"deploy_project"`
	On        bool                     `json:"on"`
	Most      int                      `json:"most"`     // the most instances a service of it runs while it is on: the largest of theirs, 100 where none scales
	Currency  string                   `json:"currency"` // the account's: what Hour and HourMost are in
	Services  []DeployAutoscaleService `json:"services"`
	HourMost  float64                  `json:"hour_most"` // what the services that scale come to an hour, each at its most
	Words     string                   `json:"words"`     // what it does, in a line: "web gets more instances when busy, and fewer when quiet."
	ChangedAt *time.Time               `json:"changed_at"`
}

// One service of a project as its autoscaling switch sees it.
type DeployAutoscaleService struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Scales bool    `json:"scales"`          // whether it gets more instances when busy while the switch is on
	Size   string  `json:"size,omitempty"`  // its size, as the dashboard says it, where it scales
	Hour   float64 `json:"hour,omitempty"`  // an hour of one of its instances, in the account's currency, where it scales
	Most   int     `json:"most,omitempty"`  // the most instances it runs while the switch is on, where it scales: 100, or its Max where its scaling was set
	Stays  string  `json:"stays,omitempty"` // why it stays at one instance: "a worker", "a scheduled job", "it has a disk", "its Most is 1"
}

// DeployAutoscaling reads a deploy project's autoscaling switch: on or off, what it does to each of its services, and what they
// cost.
func (c *Client) DeployAutoscaling(ctx context.Context, project string) (*DeployAutoscaling, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	var out DeployAutoscaling
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deploy/projects/" + id + "/autoscaling", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetDeployAutoscaling turns a deploy project's autoscaling switch on or off, and answers it as it is then. On takes the code we
// e-mail its person, as code: without one it is an *Error of CodeConfirmRequired, whose Confirm SendConfirmCode is asked for one.
// Off takes none, and gives back at once what the switch added. Only the person who may change the project's settings turns it.
// As with every write of a deployment, a call an agent's rules make wait for approval is a *WaitingForApproval.
func (c *Client) SetDeployAutoscaling(ctx context.Context, project string, on bool, code string) (*DeployAutoscaling, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	var out DeployAutoscaling
	if err := c.decodeHeld(ctx, call{method: http.MethodPut, path: "/v1/deploy/projects/" + id + "/autoscaling", in: map[string]bool{"on": on},
		timeout: callTimeout, confirm: strings.TrimSpace(code)}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RunDeployJob runs a scheduled job of the project now, once, its live version's start command, whatever its schedule says. It
// answers as the run begins: DeployJobRuns says how it goes. Refused for what is not a scheduled job, before it has a live
// version, and while a run of it goes (conflict). As with every write of a deployment, a call an agent's rules make wait for
// approval is a *WaitingForApproval.
func (c *Client) RunDeployJob(ctx context.Context, project, deployment string) (*DeployJobRun, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	dep, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	var out DeployJobRun
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: "/v1/deploy/projects/" + id + "/services/" + dep + "/runs", create: true,
		timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeployJobRuns gives a scheduled job's last 50 runs, the newest first; none for what is not a scheduled job.
func (c *Client) DeployJobRuns(ctx context.Context, project, deployment string) ([]DeployJobRun, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	dep, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	var out Page[DeployJobRun]
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deploy/projects/" + id + "/services/" + dep + "/runs", timeout: callTimeout},
		&out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// DiscardDeployChange discards a change that waits for Deploy. One being deployed is not discarded (conflict).
func (c *Client) DiscardDeployChange(ctx context.Context, project, change string) error {
	id, err := segment("deploy project", project)
	if err != nil {
		return err
	}
	chg, err := segment("change", change)
	if err != nil {
		return err
	}
	return c.decodeHeld(ctx, call{method: http.MethodDelete, path: "/v1/deploy/projects/" + id + "/changes/" + chg, timeout: callTimeout}, nil)
}

// DeployChanges presses Deploy: every change that waits in the environment (den_...; Production, if none is given) is
// applied, each deployment with changes deployed once with all of them, and one to be removed deleted with all its files.
// A deployment whose run fails stays as it was, and its changes wait again. It is not sent twice, as Redeploy is not.
func (c *Client) DeployChanges(ctx context.Context, project, environment string) (*DeployChangesDeploy, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	var body any
	if environment != "" {
		body = map[string]string{"environment": environment}
	}
	var out DeployChangesDeploy
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: "/v1/deploy/projects/" + id + "/deploy", in: body, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateDeployment changes a deployment's settings. Its name changes at once, as does keep_awake; its branch, commands and
// port apply from its next run.
func (c *Client) UpdateDeployment(ctx context.Context, deployment string, change DeploymentChange) (*Deployment, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	var out Deployment
	if err := c.decodeHeld(ctx, call{method: http.MethodPatch, path: "/v1/deployments/" + id, in: change, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteDeployment deletes a deployment and everything of it: its files and its versions.
func (c *Client) DeleteDeployment(ctx context.Context, deployment string) error {
	return c.DeleteDeploymentNamed(ctx, deployment, "")
}

// DeleteDeploymentNamed is DeleteDeployment for one with a disk, which is deleted only with its name: every file on its disk
// goes with it.
func (c *Client) DeleteDeploymentNamed(ctx context.Context, deployment, name string) error {
	id, err := segment("deployment", deployment)
	if err != nil {
		return err
	}
	cl := call{method: http.MethodDelete, path: "/v1/deployments/" + id, timeout: callTimeout}
	if name != "" {
		cl.query = url.Values{"confirm": {name}}
	}
	return c.decodeHeld(ctx, cl, nil)
}

// GetDeployDisk gives a deployment's disk: where its code finds it, its size, and how much is on it - measured as it is asked,
// while it runs, with a key that runs commands. Not found where it has none.
func (c *Client) GetDeployDisk(ctx context.Context, project, deployment string) (*DeployDisk, error) {
	path, err := deployDiskPath(project, deployment)
	if err != nil {
		return nil, err
	}
	var out DeployDisk
	if err := c.decode(ctx, call{method: http.MethodGet, path: path, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PutDeployDisk adds a disk to a deployment of the project, or changes its path or size: what is nil stays as it is - for a
// new one, /data and 5 GB. It applies at once where its app runs: its app is started again with it. While its app is paused it
// applies as its app next starts, and the disk says Applied false until then. A deployment with a disk runs one instance, and
// starts each new version in place of the live one. Refused for one of more instances, while it deploys, for one whose removal
// waits for Deploy, and where something is at the path already (conflict). A call an agent's rules make wait for approval is a
// *WaitingForApproval.
func (c *Client) PutDeployDisk(ctx context.Context, project, deployment string, change DeployDiskChange) (*DeployDisk, error) {
	path, err := deployDiskPath(project, deployment)
	if err != nil {
		return nil, err
	}
	var out DeployDisk
	if err := c.decodeHeld(ctx, call{method: http.MethodPut, path: path, in: change, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RemoveDeployDisk deletes a deployment's disk with every file on it, which cannot be undone: name is the deployment's name,
// which confirms it. Where its app runs it is started again without it at once; while its app is paused, its files go as it
// next starts. Answers the disk removed: Applied says which.
func (c *Client) RemoveDeployDisk(ctx context.Context, project, deployment, name string) (*DeployDisk, error) {
	path, err := deployDiskPath(project, deployment)
	if err != nil {
		return nil, err
	}
	var out DeployDisk
	if err := c.decodeHeld(ctx, call{method: http.MethodDelete, path: path, query: url.Values{"confirm": {name}}, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func deployDiskPath(project, deployment string) (string, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return "", err
	}
	dep, err := segment("deployment", deployment)
	if err != nil {
		return "", err
	}
	return "/v1/deploy/projects/" + id + "/services/" + dep + "/disk", nil
}

// Redeploy begins a new run: its branch as it is now, or its files again. It is not sent twice: a call that lost its
// connection is told by the run under way (conflict).
func (c *Client) Redeploy(ctx context.Context, deployment string) (*Deployment, error) {
	return c.RedeployCommit(ctx, deployment, "")
}

// RedeployCommit begins a new run that fetches commit again as it was, wherever its branch is now: a commit one of the
// deployment's runs shows (Commit), or its first 7 characters or more - a failed run's too. With commit empty it is
// Redeploy. A deployment of files has no commits. It is not sent twice, as Redeploy is not.
func (c *Client) RedeployCommit(ctx context.Context, deployment, commit string) (*Deployment, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	var body any
	if commit != "" {
		body = map[string]string{"commit": commit}
	}
	var out Deployment
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: "/v1/deployments/" + id + "/redeploy", in: body, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PauseDeployment stops a deployment's app, every instance of it, until it is resumed: no visit wakes it, and nothing of its
// compute is charged meanwhile. ResumeDeployment starts it again, and answers once its app answers.
func (c *Client) PauseDeployment(ctx context.Context, deployment string) (*Deployment, error) {
	return c.pauseOrResume(ctx, deployment, "pause")
}

func (c *Client) ResumeDeployment(ctx context.Context, deployment string) (*Deployment, error) {
	return c.pauseOrResume(ctx, deployment, "resume")
}

func (c *Client) pauseOrResume(ctx context.Context, deployment, action string) (*Deployment, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	var out Deployment
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: "/v1/deployments/" + id + "/" + action, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RollbackDeployment begins a run that makes an earlier version live again: run's (dpr_...), one it keeps - the live version
// and the two before it - or with run empty the version live before the live one. Nothing is fetched or built. It is not
// sent twice, as Redeploy is not.
func (c *Client) RollbackDeployment(ctx context.Context, deployment, run string) (*Deployment, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	var body any
	if run != "" {
		body = map[string]string{"run": run}
	}
	var out Deployment
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: "/v1/deployments/" + id + "/rollback", in: body, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RestartDeployment begins a run that starts its live version again, as it is, with new instances: nothing is fetched or
// built, and the live one goes on answering at its address until the new one answers there. It is not sent twice, as
// Redeploy is not.
func (c *Client) RestartDeployment(ctx context.Context, deployment string) (*Deployment, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	var out Deployment
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: "/v1/deployments/" + id + "/restart", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SendDeploymentFiles sends size bytes of a tar archive, or a gzipped one, as a deployment's files, its first or new
// ones in place of its last; it is then built and started. A folder goes through SendFolder. r can be read again from
// its start if it can seek, so that a call cut short is sent again.
func (c *Client) SendDeploymentFiles(ctx context.Context, deployment string, r io.Reader, size int64) (*Deployment, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	var out Deployment
	if err := c.decodeHeld(ctx, call{method: http.MethodPut, path: "/v1/deployments/" + id + "/files", stream: r, size: size}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SendFolder sends a packed folder as a deployment's files once its run waits for them. The API holds a call only a minute
// for a deployment to be ready for them, and one may take longer: rather than send it all to be refused, this waits until
// its run has gone past getting ready, at most timeout, looking every so often and telling seen of each look (seen may be
// nil). A run begun by the sending itself is waited for the same way, and the files sent again.
func (c *Client) SendFolder(ctx context.Context, deployment string, p *PackedFolder, timeout, every time.Duration, seen func(*Deployment)) (*Deployment, error) {
	deadline := time.Now().Add(timeout)
	for {
		if err := c.untilFilesWanted(ctx, deployment, deadline, every, seen); err != nil {
			return nil, err
		}
		if _, err := p.File.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		sent, err := c.SendDeploymentFiles(ctx, deployment, p.File, p.Size)
		if err == nil {
			return sent, nil
		}
		if !IsCode(err, CodeConflict) || !time.Now().Before(deadline) {
			return nil, err
		}
		now, again := c.GetDeployment(ctx, deployment)
		if again != nil || !gettingReady(now) {
			return nil, err
		}
	}
}

// Whether its run is under way, and still getting ready.
func gettingReady(d *Deployment) bool {
	return d.Run != nil && d.Run.EndedAt == nil && d.Run.Step == DeployStepMachine
}

func (c *Client) untilFilesWanted(ctx context.Context, deployment string, deadline time.Time, every time.Duration, seen func(*Deployment)) error {
	for {
		d, err := c.GetDeployment(ctx, deployment)
		if err != nil {
			return err
		}
		if seen != nil {
			seen(d)
		}
		if !gettingReady(d) {
			return nil
		}
		if !time.Now().Before(deadline) {
			return &Error{Status: 408, Code: CodeTimeout, Detail: "it is not ready for its files yet, so they were not sent"}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(every):
		}
	}
}

// WaitForDeployment answers once its current run has ended, waiting at most timeout (and at most MaxWait), or with a
// timeout error while it is still deploying.
func (c *Client) WaitForDeployment(ctx context.Context, deployment string, timeout time.Duration) (*Deployment, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	timeout = min(max(timeout, 0), MaxWait)
	q := url.Values{"timeout_s": {strconv.Itoa(int(timeout.Seconds()))}}
	var out Deployment
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deployments/" + id + "/wait", query: q, timeout: timeout + time.Minute}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeploymentRuns gives a deployment's last runs, the newest first.
func (c *Client) DeploymentRuns(ctx context.Context, deployment string) ([]DeployRun, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	var out Page[DeployRun]
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deployments/" + id + "/runs", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// DeploymentPushHook gives where GitLab sends a deployment's pushes, and the token it sends with them: for a repository
// of a GitLab connection, to the person who deployed it alone.
func (c *Client) DeploymentPushHook(ctx context.Context, deployment string) (*DeployPushHook, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	var out DeployPushHook
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deployments/" + id + "/push-hook", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// NewDeploymentPushHook gives a deployment's GitLab webhook a new token, and the one before stops working at once. Sent
// again after a lost connection it only makes another: the answer says the one that works.
func (c *Client) NewDeploymentPushHook(ctx context.Context, deployment string) (*DeployPushHook, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	var out DeployPushHook
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: "/v1/deployments/" + id + "/push-hook", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// A push of a version as an image's states (DeployImage.State).
const (
	ImagePushing = "pushing"
	ImagePushed  = "pushed"
	ImageFailed  = "failed" // Failure says why
)

// DeployImage is a push of one of a deployment's versions to a registry, as a standard container image that runs wherever
// containers run: pushing, then pushed - Digest what the registry keeps it as, and for a version of code Base what it was put
// on - or failed, Failure saying why in words to show as they are.
type DeployImage struct {
	Object    string  `json:"object"`
	ID        string  `json:"id"`
	State     string  `json:"state"`
	To        string  `json:"to"` // where it goes, in full: docker.io/acme/web:1 for acme/web:1
	Run       string  `json:"run"`
	Digest    *string `json:"digest"`
	SizeBytes *int64  `json:"size_bytes"`
	Base      *string `json:"base"`
	Failure   *string `json:"failure"`
	StartedAt string  `json:"started_at"`
	EndedAt   *string `json:"ended_at"`
}

// PushImage is what a push is asked: where it goes (To, such as ghcr.io/acme/web:1: a tag, never a digest); for a registry
// signed in to, the name (Username) and the account's secret, by name, that holds its token (PasswordSecret) - both, or
// neither; and the run whose version it pushes (Run): the live one's when empty, or one of the two before it.
type PushImage struct {
	To             string `json:"to"`
	Username       string `json:"username,omitempty"`
	PasswordSecret string `json:"password_secret,omitempty"`
	Run            string `json:"run,omitempty"`
}

// PushDeploymentImage begins a push of a deployment's version to a registry as an image, and answers once it has begun:
// DeploymentImage says how it goes. The live version goes on answering throughout. It is not sent twice: a call that lost its
// connection is told by the push under way (conflict).
func (c *Client) PushDeploymentImage(ctx context.Context, deployment string, ask PushImage) (*DeployImage, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	var out DeployImage
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/deployments/" + id + "/image", in: ask, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeploymentImage gives a deployment's newest push of the last 7 days, as it stands: not found where none was.
func (c *Client) DeploymentImage(ctx context.Context, deployment string) (*DeployImage, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	var out DeployImage
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deployments/" + id + "/image", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeploymentLog gives a deployment's log: kind build, a run's own (run, or its last when empty), or kind app, the end
// of what the app itself writes, which wakes it.
func (c *Client) DeploymentLog(ctx context.Context, deployment, kind, run string) (*DeployLog, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if kind != "" {
		q.Set("kind", kind)
	}
	if run != "" {
		q.Set("run", run)
	}
	var out DeployLog
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deployments/" + id + "/logs", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeploymentLines gives an app's lines after since - the Next of the answer before, or empty for its last lines - of one
// stream (stdout or stderr; empty for both), at most limit of them (0: 200). Asked with since empty, it wakes the
// deployment; with a Next it does not, and while it sleeps it gives no lines, Done, and the same Next.
func (c *Client) DeploymentLines(ctx context.Context, deployment, since, stream string, limit int) (*DeployLogLines, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	q := url.Values{"kind": {"app"}, "since": {since}}
	if stream != "" {
		q.Set("stream", stream)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	var out DeployLogLines
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deployments/" + id + "/logs", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeploymentRequests gives a deployment's request log: its last lines (since empty), or those kept after since - the Next of
// the answer before, "0" for its first kept - at most limit of them (0: 200), of these status classes ("4xx,5xx"; empty for
// all), whose path holds path (empty for all). It wakes nothing.
func (c *Client) DeploymentRequests(ctx context.Context, deployment, since string, limit int, status, path string) (*DeployRequestLines, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	q := url.Values{"kind": {"requests"}}
	if since != "" {
		q.Set("since", since)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if status != "" {
		q.Set("status", status)
	}
	if path != "" {
		q.Set("path", path)
	}
	var out DeployRequestLines
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deployments/" + id + "/logs", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeployTemplates gives every template, in the order to show them: those that can be deployed now, and those that open
// later, each with why.
func (c *Client) DeployTemplates(ctx context.Context) ([]DeployTemplate, error) {
	var out Page[DeployTemplate]
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deploy/templates", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// DeploymentMetrics gives what a deployment's address was asked, and how it answered, over a range: "1h", "6h", "24h" or
// "7d" ("" for the API's 1h).
func (c *Client) DeploymentMetrics(ctx context.Context, deployment, rng string) (*DeployMetrics, error) {
	id, err := segment("deployment", deployment)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if rng != "" {
		q.Set("range", rng)
	}
	var out DeployMetrics
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deployments/" + id + "/metrics", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeployProjectMetrics gives the same of a deploy project, added up over its deployments the key sees - or of one of them,
// by its id (service).
func (c *Client) DeployProjectMetrics(ctx context.Context, project, rng, service string) (*DeployMetrics, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if rng != "" {
		q.Set("range", rng)
	}
	if service != "" {
		q.Set("service", service)
	}
	var out DeployMetrics
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deploy/projects/" + id + "/metrics", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DetectDeployment says how code most likely builds and starts. Asking changes nothing, so it is sent again freely.
func (c *Client) DetectDeployment(ctx context.Context, in DeployDetect) (*DeployGuess, error) {
	var out DeployGuess
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/deployments/detect", in: in, replay: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeployRepos gives the repositories that can be deployed into a team (a project's id; the caller's first when empty),
// of one connection alone if one is given, the most recently pushed to first.
func (c *Client) DeployRepos(ctx context.Context, project, connection string) ([]DeployRepo, error) {
	q := url.Values{}
	if project != "" {
		q.Set("project", project)
	}
	if connection != "" {
		q.Set("connection", connection)
	}
	var out Page[DeployRepo]
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deployments/repos", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// DeployBranches is a repository's branches and which is its default, as Deploy reads them. Known is false for a public
// repository on a host none are read of: its branch is then typed as it is.
type DeployBranches struct {
	Object  string         `json:"object"`
	Data    []DeployBranch `json:"data"`
	Default *string        `json:"default"`
	Known   bool           `json:"known"`
	Next    *string        `json:"next"`
}

// DeployBranch is a branch of a repository, and the commit it is at.
type DeployBranch struct {
	Object string `json:"object"`
	Name   string `json:"name"`
	Commit string `json:"commit"`
}

// DeployBranches gives a repository's branches: of one of the account's connections (connection and repo), or of a public
// one by its https address (address).
func (c *Client) DeployBranches(ctx context.Context, connection, repo, address string) (*DeployBranches, error) {
	q := url.Values{}
	for k, v := range map[string]string{"connection": connection, "repo": repo, "url": address} {
		if v != "" {
			q.Set(k, v)
		}
	}
	var out DeployBranches
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/deployments/branches", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	if out.Data == nil {
		out.Data = []DeployBranch{}
	}
	return &out, nil
}
