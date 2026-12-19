package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"wheelmachine/frontend/cli/api"
)

// wmHelp is wm's help: Deploy's lines are in it once Deploy opens, and the plan's line once plans do.
func wmHelp() string {
	help := mainHelp
	if api.CIOpen {
		help = strings.Replace(help, "\nAccount:\n", "\nCI:\n"+
			"  ci         a repository's checks on a copy of a worker kept warm for it: set up, run, watch (wm ci -h)\n"+
			"  cd         a pull request's preview, and what is live in each environment: promote, roll back, approve (wm cd -h)\n"+
			"\nAccount:\n", 1)
	}
	if api.PlansOpen {
		help = strings.Replace(help, "  limits     this month's limits", planHelpLine+"  limits     this month's limits", 1)
	}
	if !api.DeployOpen {
		return help
	}
	return strings.Replace(help, "\nAccount:\n", "\nDeploy:\n"+
		"  deploy     put an app on the internet from a folder, a repository, an address or a template: wm deploy [<source>]\n"+
		"  deployments\n"+
		"             its address, logs, settings and what it did; redeploy, restart, roll back and delete it (wm deployments -h)\n"+
		"\nAccount:\n", 1)
}

const deploymentsHelp = `Usage: wm deployments <command> [arguments] [flags]

  ls                          list deployments, newest first
  get <deployment>            show one deployment
  runs <deployment>           its last runs, newest first
  run <deployment>            run a scheduled job now, once, and follow it to its end
  job-runs <deployment>       a scheduled job's last runs, newest first: why each ran, how it ended, what it printed last
  activity                    who did what to your deploy projects, newest first
  logs <deployment>           a run's log, or the end of what the app writes (--kind app; --follow for its lines as they come),
                              or its request log (--requests)
  metrics <deployment>        its requests, errors and reply times, a line a step
  redeploy <deployment>       fetch and build it again, or a commit it ran (--commit); --files sends new files
  rollback <deployment>       make an earlier version live again: the one before, or a kept run's (dpr_...)
  restart <deployment>        start its live version again, as it is, with new instances: nothing fetched or built
  push-image <deployment> <to>
                              push a version of it to a registry as an image, to run wherever containers run; with no
                              <to>, how its newest push stands
  pause <deployment>          stop its app until you resume it: no visit wakes it, and its compute is not charged meanwhile
  resume <deployment>         start a paused deployment again
  set <deployment>            change its settings; --stage keeps the changes until apply
  rm <deployment>...          delete deployments with all their files; --stage deletes them at apply
  changes <deployment>        the changes that wait for Deploy where it is
  apply <deployment>          deploy the changes that wait where it is: one run each
  discard <deployment> <change>...
                              discard changes that wait (chg_...)
  instances <deployment> add|remove
                              add an instance of it - another copy of its live version at its address - or take the newest away
  disk <deployment>           its disk, kept through every deploy, and how much is on it; --path or --size-gb adds or changes
                              it, --remove deletes it with every file on it
  scale <deployment>          how it scales by itself as it is busy; --min, --max and --budget set it
  shell <deployment>          a shell inside it, in its app's folder with its variables and secrets; -- <command> runs one there
  repos                       the repositories you may deploy into a team
  push-hook <deployment>      on GitLab, the webhook that brings its pushes; --new gives it a new token
  domains                     your own domains for a deployment (wm deployments domains -h)
  tcp-ports                   reach its app from anywhere at a TCP port, for what speaks no HTTP (wm deployments tcp-ports -h)
  vars                        what its app gets in its environment; each change waits for apply (wm deployments vars -h)
  projects                    your deploy projects and their settings: make one, empty or from a template, delete one whole (wm deployments projects -h)
  envs                        a project's environments: copy Production into staging, list and delete them (wm deployments envs -h)
  chats                       the Slack and Discord channels and Telegram chats a project's alerts go to (wm deployments chats -h)
  templates                   the apps a deployment can start from (wm deploy --template <id>)
  rules                       what agents may do on Deploy by themselves

Make one with wm deploy. A deployment is named by its id (dep_...) or its name.
Run wm deployments <command> -h for a command's flags.
`

var deploymentCommands = map[string]subcommand{
	"ls":         (*app).deploymentsList,
	"get":        (*app).deploymentsGet,
	"runs":       (*app).deploymentsRuns,
	"run":        (*app).deploymentsRunJob,
	"job-runs":   (*app).deploymentsJobRuns,
	"activity":   (*app).deploymentsActivity,
	"logs":       (*app).deploymentsLogs,
	"metrics":    (*app).deploymentsMetrics,
	"redeploy":   (*app).deploymentsRedeploy,
	"rollback":   (*app).deploymentsRollback,
	"restart":    (*app).deploymentsRestart,
	"push-image": (*app).deploymentsPushImage,
	"pause":      (*app).deploymentsPause,
	"resume":     (*app).deploymentsResume,
	"set":        (*app).deploymentsSet,
	"rm":         (*app).deploymentsRemove,
	"repos":      (*app).deploymentsRepos,
	"push-hook":  (*app).deploymentsPushHook,
	"domains":    (*app).deploymentsDomains,
	"tcp-ports":  (*app).deploymentsTCPPorts,
	"changes":    (*app).deploymentsChanges,
	"apply":      (*app).deploymentsApply,
	"discard":    (*app).deploymentsDiscard,
	"vars":       (*app).deploymentsVars,
	"projects":   (*app).deploymentsProjects,
	"envs":       (*app).deploymentsEnvs,
	"chats":      (*app).deploymentsChats,
	"templates":  (*app).deploymentsTemplates,
	"instances":  (*app).deploymentsInstances,
	"disk":       (*app).deploymentsDisk,
	"scale":      (*app).deploymentsScale,
	"shell":      (*app).deploymentsShell,
	"rules":      (*app).deploymentsRules,

	// a project's autoscaling switch
	"autoscaling": (*app).deploymentsAutoscaling,
}

// deployFlags are the flags of a command that waits for a run to end.
func deployFlags(fs *flag.FlagSet) (timeout *time.Duration, noWait *bool) {
	timeout = fs.Duration("timeout", time.Hour, "how long to wait for its run to end")
	noWait = fs.Bool("no-wait", false, "answer at once, while it is still deploying")
	return timeout, noWait
}

// What a run is doing at each step, for a person watching.
var deploySteps = map[string]string{
	"machine": "Getting ready",
	"files":   "Waiting for its files",
	"fetch":   "Fetching its code",
	"unpack":  "Unpacking its files",
	"pull":    "Pulling its image",
	"build":   "Building",
	"before":  "Running its command before it starts",
	"start":   "Starting",
	"check":   "Waiting for it to answer",
	"open":    "Opening its address",
	"back":    "Putting the last version back",
}

// say tells a person watching how it goes; never in what a program reads.
func (a *app) say(format string, args ...any) {
	if !a.json && !a.quiet {
		a.tell(format, args...)
	}
}

// tell says what must be known whatever was asked, on standard error, where a program does not read it. What it says may
// be another's words, or a file's name.
func (a *app) tell(format string, args ...any) {
	fmt.Fprintln(a.stderr, clean(fmt.Sprintf(format, args...)))
}

// What a terminal acts on rather than shows: a colour, the clipboard, its title.
var escapeSequence = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)?|[PX^_][^\x1b]*(\x1b\\)?|[ -/]*[0-~])`)

// clean is text from elsewhere (an app's log, what a repository suggests) as a terminal may be given it: its lines and
// tabs, and nothing else that is not meant to be read.
func clean(s string) string {
	s = strings.ReplaceAll(escapeSequence.ReplaceAllString(s, ""), "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\r':
			return '\n'
		case r == '\n' || r == '\t':
			return r
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
}

// The folder a word names, or "".
func folderNamed(word string) string {
	if info, err := os.Stat(word); err == nil && info.IsDir() {
		return word
	}
	return ""
}

// The connection of the one repository of this path that the person may deploy into the team.
func deployRepoOf(ctx context.Context, c *api.Client, repo, project string) (string, error) {
	list, err := c.DeployRepos(ctx, project, "")
	if err != nil {
		return "", err
	}
	var found []string
	for _, r := range list {
		if strings.EqualFold(r.Repo, repo) {
			found = append(found, r.Connection)
		}
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("no repository %s that you may deploy: wm deployments repos lists them, and a folder or an https address works too", repo)
	case 1:
		return found[0], nil
	}
	return "", usagef("several connections have %s: say which with --connection (%s)", repo, strings.Join(found, ", "))
}

// What of a folder stays here, as a person says it.
const deployLeftOutWords = "A folder goes without keys, tokens and settings (.env and the like, .git, .npmrc, .ssh, *.pem), what its .gitignore files " +
	"name, node_modules and links. wm shows what goes first."

// The flags of a command that sends a folder.
func folderFlags(fs *flag.FlagSet) (options func() api.FolderOptions, said func() bool) {
	var exclude listFlag
	fs.Var(&exclude, "exclude", "a folder: leave out what matches this `PATTERN`, written as in a .gitignore; repeat for more")
	noIgnore := fs.Bool("no-gitignore", false, "a folder: send what its .gitignore files name too")
	return func() api.FolderOptions { return api.FolderOptions{Exclude: exclude, NoGitignore: *noIgnore} },
		func() bool { return len(exclude) > 0 || *noIgnore }
}

// What is said of a folder about to go: how much, what is at its top, and what stays. All of it to whoever is about to be
// asked; what stays even to a program that asked for quiet, on standard error, as it can change what the app does (--json
// has it in its answer).
func (a *app) sayWhatGoes(folder string, p *api.PackedFolder, asking bool) {
	abs, err := filepath.Abs(folder)
	if err != nil {
		abs = folder
	}
	say := a.say
	if asking {
		say = a.tell
	}
	say("What goes from %s: %s, %s", abs, plural(p.Files, "file"), sizeWords(p.Bytes))
	say("  %s", strings.Join(topOf(p.Paths), ", "))
	switch {
	case len(p.LeftOut) == 0:
	case a.json && !asking:
	default:
		a.tell("Left out: %s", strings.Join(p.LeftOut, ", "))
	}
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

func sizeWords(n int64) string {
	switch {
	case n < 1000:
		return strconv.FormatInt(n, 10) + " bytes"
	case n < 1000*1000:
		return strconv.FormatFloat(float64(n)/1000, 'f', 1, 64) + " KB"
	}
	return strconv.FormatFloat(float64(n)/(1000*1000), 'f', 1, 64) + " MB"
}

// The most named of what is at a folder's top, before the rest is counted.
const deployTopMost = 20

// What is at a folder's top: each file, and each folder with how many files go from it.
func topOf(paths []string) []string {
	folders := map[string]int{}
	var names []string
	for _, path := range paths {
		top, _, inFolder := strings.Cut(path, "/")
		switch {
		case !inFolder:
			names = append(names, top)
		case folders[top] == 0:
			names = append(names, top+"/")
			folders[top] = 1
		default:
			folders[top]++
		}
	}
	slices.Sort(names)
	out := make([]string, 0, len(names))
	for _, name := range names {
		if len(out) == deployTopMost {
			out = append(out, fmt.Sprintf("and %d more", len(names)-deployTopMost))
			break
		}
		if n := folders[strings.TrimSuffix(name, "/")]; strings.HasSuffix(name, "/") {
			name += " (" + plural(n, "file") + ")"
		}
		out = append(out, name)
	}
	return out
}

// What --dry-run answers: what would go of a folder, and what would stay.
func (a *app) printWhatGoes(folder string, o api.FolderOptions) error {
	p, err := api.PackFolder(folder, o)
	if err != nil {
		return err
	}
	defer p.Close()
	if a.json {
		return a.printJSON(struct {
			Files   int      `json:"files"`
			Bytes   int64    `json:"bytes"`
			Paths   []string `json:"paths"`
			LeftOut []string `json:"left_out"`
		}{p.Files, p.Bytes, p.Paths, append([]string{}, p.LeftOut...)})
	}
	for _, path := range p.Paths {
		fmt.Fprintln(a.stdout, clean(path))
	}
	if len(p.LeftOut) > 0 {
		a.tell("Left out: %s", strings.Join(p.LeftOut, ", "))
	}
	a.say("Nothing was sent: %s, %s would go.", plural(p.Files, "file"), sizeWords(p.Bytes))
	return nil
}

// A deployment of that name exists: another would be another deployment, charged, and a name that no longer says which.
func deployedAlready(d *api.Deployment, folder string) error {
	how := "wm deployments redeploy " + d.ID
	if d.Source.Kind == "upload" && folder != "" {
		how += " --files " + strconv.Quote(folder)
	}
	return usagef("a deployment named %s is there already (%s, %s): %s deploys it again as it is set, wm deployments set %s changes how it builds and starts first, and --name makes another",
		d.Name, d.ID, d.State, how, d.ID)
}

func (a *app) deployCmd(ctx context.Context, args []string) error {
	if len(args) > 1 && args[0] == "shell" {
		// wm deploy shell <deployment>: as wm deployments shell (a folder named shell is deployed as ./shell)
		return a.deploymentsShell(ctx, args[1:])
	}
	if len(args) > 1 && args[0] == "env" {
		// wm deploy env <command>: as wm deployments envs (a folder named env is deployed as ./env)
		return a.deploymentsEnvs(ctx, args[1:])
	}
	if len(args) > 1 && args[0] == "push-image" {
		// wm deploy push-image <service> <to>: as wm deployments push-image (a folder named push-image is deployed as ./push-image)
		return a.deploymentsPushImage(ctx, args[1:])
	}
	if deployConfigOpen && len(args) > 1 && args[0] == "config" {
		// wm deploy config <command>: as wm deployments config (a folder named config is deployed as ./config)
		return a.deploymentsConfig(ctx, args[1:])
	}
	about := "Put an app on the internet at a public address. It comes from a folder here (this one when left out), a repository of " +
		"your connections (acme/shop), a public repository's https address, a template (wm deployments templates lists them), or an image " +
		"ready in a registry. wm reads how it builds and starts from its files, unless you say - a template says it itself, and code with a " +
		"Dockerfile is built from it - and waits until it is live, or says why it is not. It is charged by the second while it runs, as its " +
		"size is priced. Its builds are free until the first version is live, up to 3 hours a day for the account; after that, new " +
		"versions build beside the live one. " + deployLeftOutWords + " Give its secrets with --secret. With --into, it is added to a project " +
		"as a service of its own, such as an API beside its web app: deployed at once in an empty project, else once you apply (wm " +
		"deployments apply)."
	if deployConfigOpen {
		about += " A folder's wheelmachine.toml says how it builds and runs, in place of what wm would read: each deploy reads it (wm " +
			"deployments config -h)."
	}
	fs := a.flags("deploy", "wm deploy [<folder, repository or address> | --template <id> | --image <name>] [--into <project>] [flags]", about)
	template := fs.String("template", "", "start from a template, by its id: its files are sent for you, and it builds and starts as it says, unless you say")
	name := fs.String("name", "", "its name; its folder's, repository's or address's last part when left out - with --root, that folder's - "+
		"or its template's own")
	project := fs.String("project", "", "its team; your first when left out")
	connection := fs.String("connection", "", "the code connection its repository is in (code_...), when several have one of that name")
	branch := fs.String("branch", "", "the branch to build; its repository's default when left out")
	build := fs.String("build", "", "what builds it, run in its code's folder; read from its files when left out")
	start := fs.String("start", "", "what starts it, with its port in $PORT and HOST as 0.0.0.0; read from its files when left out. For an image, what "+
		"runs in it in the place of its own command, by its /bin/sh, which it must hold")
	port := fs.Int("port", 0, "the port it listens on; read from its files when left out")
	beforeStart := fs.String("before-start", "", "a `command` run once before each new version starts, such as a migration: after its "+
		"build, in its code's folder with its variables and secrets - for an image, in it - while the live version keeps serving; never by a "+
		"rollback, a restart or a preview, and a new version does not start if it fails")
	runsAs := fs.String("runs-as", "", "how it runs, chosen now for good: app, at its address (when left out); worker, its start command kept "+
		"running, with no address; or job, run on --schedule or by hand (wm deployments run)")
	schedule := fs.String("schedule", "", `a job's schedule: five fields as cron reads them, in UTC, such as "0 2 * * *" for 02:00 every day, `+
		"at least 5 minutes apart; by hand alone when left out")
	timeLimit := fs.Duration("time-limit", 0, "a job's longest run, from 1m to 24h; a run still going then is stopped (1h when left out)")
	healthTimeout := fs.String("health-timeout", "", "an app's health check timeout: the `seconds`, from 10 to 900, a new version has to "+
		"answer its health check with a 2xx or 3xx before it goes live; none when left out, which takes any answer within two minutes")
	cpus := fs.Int("cpus", 0, "its CPU size, Ultra: 1 for CPU 1X, 2, 4, 6 or 8, with 2 GB of memory for each")
	size := fs.String("size", "", "its size by its `ID` (wm sizes, under DEPLOY), such as standard-2x-512mb or ultra-6x-12gb, in place of --cpus "+
		"(when none of --size, --cpus and --type is given, the smallest size that fits what it is: standard-2x-512mb for most)")
	kind := fs.String("type", "", "one of its team's types, by name or id, in place of --size or --cpus: it sets its size")
	region := fs.String("region", "", "a region to run near (wm regions)")
	var secrets listFlag
	fs.Var(&secrets, "secret", "a secret of the account it gets, by its `NAME`; repeat for more (wm secrets)")
	var vars varFlag
	fs.Var(&vars, "var", "a variable of its own, as `NAME=value` (NAME= for an empty one); repeat for more. Its first build and its first "+
		"start have it. Never a key or a password: give those with --secret")
	database := fs.String("database", "", "link it to a database of the account, by its `name` or id: its build and every start have the "+
		"database's address and public key, as apps with supabase-js read them (SUPABASE_URL, SUPABASE_ANON_KEY and the like) - a name given "+
		"with --var or --secret keeps its own")
	var reach listFlag
	fs.Var(&reach, "reach", deployReachFlagWords)
	keepAwake := fs.Bool("always-on", true, "run all the time, as it does unless --sleep-when-idle: it never sleeps by itself, and is charged all the time")
	sleepIdle := fs.Bool("sleep-when-idle", false, "sleep once nobody has visited for 30 minutes, or --idle-after, and its app is quiet; the next visit wakes it")
	idleAfter := fs.Duration("idle-after", 0, idleAfterFlagWords)
	pushes := fs.Bool("push-deploys", true, "a repository of a connection: deploy each push to its branch")
	previews := fs.Bool("previews", false, "a repository on GitHub or Bitbucket: give each pull request into its branch a preview of its own")
	image := fs.String("image", "", "deploy an image ready in a registry, by its `name`, such as acme/web:1.4 or ghcr.io/acme/api:1.4, in "+
		"place of code: it runs its own command on the port it says, unless you say; it reaches everything for now")
	username := fs.String("username", "", "with --image: for a private image, the `name` its registry is signed in to with")
	passwordSecret := fs.String("password-secret", "", "with --image and --username: the secret, by its `NAME`, that holds its registry's token "+
		"(wm secrets set keeps its value), which goes to the pull alone, never to the app")
	dockerfile := fs.String("dockerfile", "", "build it from the Dockerfile at this `path` in its code, and run it with its own command on the "+
		"port it says, unless you say; a Dockerfile in its top folder is found by itself, unless --reach says less than everything, or "+
		"--build or --start says how it builds as code")
	into := fs.String("into", "", "add it as a service to this deploy `project`, by its id or name or a deployment of it: in its team and "+
		"place, under a name none of its services has")
	root := fs.String("root", "", "with --into and a repository: the `folder` of it that is built and started, such as apps/web, for a "+
		"repository of several apps; say --start and --port with it, or its --dockerfile")
	serviceKind := fs.String("kind", "", "with --into: how it runs, as --runs-as says - app (when left out), worker or job")
	options, optionsSaid := folderFlags(fs)
	dryRun := fs.Bool("dry-run", false, "a folder: say what would go, and send nothing")
	yes := fs.Bool("yes", false, "send a folder without being asked")
	fs.BoolVar(yes, "y", false, "send a folder without being asked")
	timeout, noWait := deployFlags(fs)
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 0, 1, "which folder, repository or address"); err != nil {
		return err
	}
	said := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { said[f.Name] = true })
	word := "."
	if len(words) == 1 {
		word = words[0]
	}
	if *port < 0 || *port > 65535 {
		return usagef("a port is a number from 1 to 65535")
	}
	// (a size by its ID is the API's to check, in its words: a price setting may list others)
	if *size != "" && (said["cpus"] || *kind != "") {
		return usagef("give one of --size, --cpus or --type")
	}
	for _, n := range secrets {
		if !api.ValidSecretName(n) {
			return usagef("--secret is a secret's name and not its value: capitals, digits and _, such as DATABASE_URL (wm secrets set keeps its value)")
		}
	}
	variables, err := vars.checked(secrets)
	if err != nil {
		return err
	}
	if said["database"] && *database == "" {
		return usagef("--database is a database's name or id, such as --database teamboard")
	}
	switch *runsAs {
	case "", api.DeployRunsApp, api.DeployRunsWorker, api.DeployRunsJob:
	default:
		return usagef("--runs-as is app, worker or job")
	}
	// (a service added to a project says how it runs with --kind, as the API asks it - or with --runs-as, as a deployment does)
	how := *runsAs
	if *into != "" {
		switch {
		case *serviceKind != "" && *runsAs != "" && *serviceKind != *runsAs:
			return usagef("--kind and --runs-as both say how it runs: give one")
		case *serviceKind != "":
			how = *serviceKind
		}
		switch how {
		case "", api.DeployRunsApp, api.DeployRunsWorker, api.DeployRunsJob:
		default:
			return usagef("--kind is app, worker or job")
		}
	}
	limit, err := jobLimitOf(said["time-limit"], *timeLimit)
	if err != nil {
		return err
	}
	checkFor, err := healthTimeoutOf(said["health-timeout"], *healthTimeout)
	if err != nil {
		return err
	}
	awake, err := keepAwakeAsked(said["always-on"], *keepAwake, *sleepIdle)
	if err != nil {
		return err
	}
	after, err := deployIdleAfterOf(said["idle-after"], *idleAfter, awake != nil && *awake || said["sleep-when-idle"] && !*sleepIdle)
	if err != nil {
		return err
	}
	if after > 0 {
		awake = api.Ptr(false)
	}
	in := api.DeploymentCreate{Name: *name, Branch: *branch, CPUs: *cpus, Type: *kind, Region: *region, Secrets: secrets, KeepAwake: awake,
		IdleAfterS: after, RunsAs: *runsAs, Schedule: *schedule, TimeLimitS: limit, HealthTimeoutS: checkFor, BeforeStart: strings.TrimSpace(*beforeStart),
		Variables: variables, Database: *database}
	if *size != "" {
		in.Plan = &api.DeployPlanCreate{Size: *size}
	}
	if in.Reach, err = reachOf(said["reach"], reach); err != nil {
		return err
	}
	// (a worker or a job has no address, so no port: what its files suggest is not sent - and nothing to check)
	isApp := how == "" || how == api.DeployRunsApp
	if !isApp && checkFor > 0 {
		return usagef("--health-timeout is for an app: a worker or a job has no address to check")
	}
	if !isApp && after > 0 {
		return usagef("--idle-after is for an app: a worker always runs, and a job sleeps between its runs")
	}
	switch {
	case *into == "" && (said["root"] || said["kind"]):
		return usagef("--root and --kind go with --into: they say what a service added to a project is")
	case *into == "":
	case *project != "":
		return usagef("a service runs in its project's team: leave --project out")
	case *region != "":
		return usagef("a service runs where its project runs: leave --region out")
	}
	if *image != "" {
		switch {
		case len(words) > 0:
			return usagef("--image is deployed as it is: name no folder, repository or address with it")
		case *template != "":
			return usagef("--image and --template are two ways to deploy: give one")
		case *root != "":
			return usagef("--root is a folder of a repository: an image has none")
		case said["build"] || said["dockerfile"]:
			return usagef("an image is built already: leave --build and --dockerfile out")
		case *branch != "" || *connection != "":
			return usagef("--branch and --connection are for a repository: an image has neither")
		case said["push-deploys"] || said["previews"]:
			return usagef("--push-deploys and --previews are for a repository of a connection: an image sends no pushes")
		case optionsSaid() || *dryRun:
			return usagef("--exclude, --no-gitignore and --dry-run are for a folder")
		case in.Reach != nil && in.Reach.To != api.DeployReachEverything:
			return usagef("%s", deployReachImageWords)
		case (*username == "") != (*passwordSecret == ""):
			return usagef("a private image is signed in to with both --username and --password-secret")
		case *passwordSecret != "" && !api.ValidSecretName(*passwordSecret):
			return usagef("--password-secret is a secret's name and not its value: capitals, digits and _, such as REGISTRY_TOKEN (wm secrets set keeps its value)")
		}
		in.Source = api.DeploySourceCreate{Image: *image, Username: *username, PasswordSecret: *passwordSecret}
		in.Start, in.Port = *start, *port
		if *into != "" {
			return a.imageInto(ctx, in, *into, how, *timeout, *noWait)
		}
		return a.deployImage(ctx, in, *project, *timeout, *noWait)
	}
	if *username != "" || *passwordSecret != "" {
		return usagef("--username and --password-secret sign in to an image's registry: give them with --image")
	}
	if said["dockerfile"] && (said["build"] || *template != "") {
		return usagef("its Dockerfile says how it builds: leave --build and --template out")
	}
	if said["dockerfile"] && in.Reach != nil && in.Reach.To != api.DeployReachEverything {
		return usagef("%s", deployReachImageWords)
	}
	if *template != "" {
		switch {
		case len(words) > 0:
			return usagef("--template brings its own files: name no folder, repository or address with it")
		case *branch != "" || *connection != "":
			return usagef("--branch and --connection are for a repository: a template has neither")
		case said["push-deploys"] || said["previews"]:
			return usagef("--push-deploys and --previews are for a repository of a connection: a template sends no pushes")
		case optionsSaid() || *dryRun:
			return usagef("--exclude, --no-gitignore and --dry-run are for a folder")
		case said["build"] && strings.TrimSpace(*build) == "" || said["start"] && strings.TrimSpace(*start) == "":
			return usagef("--build and --start take a command; leave them out for the template's own")
		case *root != "":
			return usagef("--root is a folder of a repository: files and templates have none")
		}
		in.Template, in.Build, in.Start, in.Port = *template, *build, *start, *port
		return a.deployTemplate(ctx, in, *project, *into, how, *timeout, *noWait)
	}
	folder := ""
	switch {
	case strings.Contains(word, "://") || strings.HasPrefix(word, "git@"):
		in.Source.URL = word
	case folderNamed(word) != "":
		folder = word
	case strings.HasPrefix(word, ".") || filepath.IsAbs(word) || !strings.Contains(word, "/"):
		return usagef("no folder %s here, and a repository is named as acme/shop", word)
	default:
		in.Source.Repo, in.Source.Connection = word, *connection
	}
	if *connection != "" && in.Source.Repo == "" {
		return usagef("--connection is for a repository of a connection")
	}
	if (said["push-deploys"] || said["previews"]) && in.Source.Repo == "" {
		return usagef("--push-deploys and --previews are for a repository of a connection: an address and a folder send no pushes")
	}
	if said["push-deploys"] {
		in.PushDeploys = pushes
	}
	in.Previews = *previews
	if folder == "" && (optionsSaid() || *dryRun) {
		return usagef("--exclude, --no-gitignore and --dry-run are for a folder")
	}
	if *root != "" {
		// (how it builds and starts is read from the top of a repository alone: of one folder of it, it is said)
		switch {
		case folder != "":
			return usagef("--root is a folder of a repository: files and templates have none")
		case !said["dockerfile"] && (!said["start"] || isApp && !said["port"]):
			if !isApp {
				return usagef("with --root, say how it starts with --start (and --build, if it builds): wm reads them from the top of a repository alone")
			}
			return usagef("with --root, say how it starts with --start and --port (and --build, if it builds): wm reads them from the top of a repository alone")
		}
		if in.Name == "" {
			in.Name = api.SourceName(*root, "")
		}
	}
	if folder != "" {
		if *branch != "" {
			return usagef("--branch is for a repository: files have none")
		}
		if err := api.FolderRefused(folder, a.getenv); err != nil {
			return usagef("%v", err)
		}
		if *dryRun {
			return a.printWhatGoes(folder, options())
		}
		// (what goes from the folder you happen to be in is asked for outright, by name or with --yes, where nobody is there to be asked)
		if len(words) == 0 && !*yes && !isTerminal(a.stdin) {
			return usagef("add --yes to send the folder you are in, or name the folder")
		}
		in.Source.Upload = true
		if in.Name == "" {
			in.Name = api.FolderName(folder)
		}
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	if *project != "" {
		if in.Project, err = c.FindProject(ctx, *project); err != nil {
			return err
		}
	}
	// (a service added to a project: in its team, whose repositories it may be deployed from)
	var target *api.DeployProject
	var production []api.Deployment
	if *into != "" {
		if target, production, err = a.projectToAddTo(ctx, *into); err != nil {
			return err
		}
		in.Project = target.Project
	}
	if in.Source.Repo != "" && *connection == "" {
		if in.Source.Connection, err = deployRepoOf(ctx, c, word, in.Project); err != nil {
			return err
		}
	}
	named := in.Name
	if named == "" {
		named = api.SourceName(in.Source.Repo, in.Source.URL)
	}
	if target != nil {
		if err := serviceNameFree(target, production, named); err != nil {
			return err
		}
	} else if there, err := c.DeploymentNamed(ctx, named); err != nil {
		return err
	} else if there != nil {
		return deployedAlready(there, folder)
	}
	// (a service that waits for Deploy is sent nothing now: its files go once Deploy has begun its first run)
	waits := target != nil && len(production) > 0
	var packed *api.PackedFolder
	asking := folder != "" && !waits && !*yes && isTerminal(a.stdin)
	if folder != "" && !waits {
		if packed, err = api.PackFolder(folder, options()); err != nil {
			return err
		}
		defer packed.Close()
		a.sayWhatGoes(folder, packed, asking)
		a.deployLeftOut = append([]string{}, packed.LeftOut...)
	}
	in.Build, in.Start, in.Port = *build, *start, *port
	if said["dockerfile"] {
		in.Dockerfile = or(strings.TrimSpace(*dockerfile), "Dockerfile")
	}
	// (a folder whose wheelmachine.toml goes with it: deployed as the file says, nothing guessed of what it sets)
	if deployConfigOpen && folder != "" {
		text, has, err := api.FolderSettingsFile(folder, options())
		if err != nil {
			return err
		}
		if has {
			return a.deployByFile(ctx, c, byFile{in: in, said: said, how: how, folder: folder, text: text, options: options(), packed: packed,
				target: target, asking: asking, timeout: *timeout, noWait: *noWait})
		}
	}
	if said["dockerfile"] {
		// (built from its Dockerfile: its own command, and an app's port, unless said)
		in.Dockerfile = or(strings.TrimSpace(*dockerfile), "Dockerfile")
		a.sayBuiltFrom(in, isApp)
	} else if *root == "" && (!said["build"] || !said["start"] || !said["port"]) {
		// (asked with what it is to reach, and as code where --build or --start is said: code with a Dockerfile that is to reach less,
		// or that says how it builds or starts, is read as code)
		ask := api.DeployDetect{Source: &in.Source, Branch: *branch}
		if folder != "" {
			ask = api.FolderDetect(folder, options())
		}
		ask.Reach, ask.AsCode = in.Reach, said["build"] || said["start"]
		guess, err := c.DetectDeployment(ctx, ask)
		if err != nil {
			return err
		}
		if !said["build"] {
			in.Build = guess.Build
		}
		if !said["start"] {
			in.Start = guess.Start
		}
		if !said["port"] && isApp {
			in.Port = guess.Port
		}
		// (the size that fits what it is, as detect says it, where none is given)
		if !said["size"] && !said["cpus"] && !said["type"] && guess.Size != "" {
			in.Plan = &api.DeployPlanCreate{Size: guess.Size}
		}
		switch {
		case guess.Dockerfile != nil && !said["build"]:
			// (code its Dockerfile builds: its image's own command, and an app's port, unless said)
			in.Dockerfile, in.Build = *guess.Dockerfile, ""
			a.sayBuiltFrom(in, isApp)
		case strings.TrimSpace(in.Start) == "" && !isApp:
			return usagef("wm could not read how it starts from its files: say with --start")
		case strings.TrimSpace(in.Start) == "" || isApp && in.Port == 0:
			return usagef("wm could not read how it starts from its files: say with --start and --port")
		case isApp:
			a.say("Build: %s\nStart: %s\nPort: %d", or(in.Build, "nothing"), in.Start, in.Port)
		default:
			a.say("Build: %s\nStart: %s", or(in.Build, "nothing"), in.Start)
		}
		if guess.Note != nil {
			a.say("%s", *guess.Note)
		}
	}
	if asking {
		ok, err := a.confirm("Send these files, and put them at a public address?")
		if err != nil {
			return err
		}
		if !ok {
			return errNothingDone
		}
	}
	if target != nil {
		return a.addService(ctx, c, target, serviceOf(in, *root, how), packed, folder, *timeout, *noWait)
	}
	d, err := c.CreateDeployment(ctx, in)
	if err != nil {
		return err
	}
	// (told at once and whatever was asked: from here on there is a deployment, and the next try must not make another)
	a.tell("Made %s: %s", d.Name, d.ID)
	if err := a.sendAndFollow(ctx, c, d, packed, folder, *timeout, *noWait); err != nil {
		var ended *exitError
		if errors.As(err, &ended) || strings.Contains(err.Error(), d.ID) {
			return err
		}
		return fmt.Errorf("%w (%s is made: wm deployments get %s says how it stands)", err, d.ID, d.ID)
	}
	return nil
}

// A deployment made from a template: its files are sent by the API itself, and it builds and starts as the template says,
// but for what in says. As any deployment, it is not made a second time under a name taken already - its template's own
// name, where none is given. A template of several services is made only as a project of them; one of one is added to a
// project as a service, with into.
func (a *app) deployTemplate(ctx context.Context, in api.DeploymentCreate, project, into, kind string, timeout time.Duration, noWait bool) error {
	c, err := a.client()
	if err != nil {
		return err
	}
	if project != "" {
		if in.Project, err = c.FindProject(ctx, project); err != nil {
			return err
		}
	}
	list, err := c.DeployTemplates(ctx)
	if err != nil {
		return err
	}
	named := in.Name
	for _, t := range list {
		if t.ID != in.Template {
			continue
		}
		if len(t.Services) > 0 {
			return usagef("%s is a project of several services: make one from it with wm deployments projects new <name> --template %s", t.Name, t.ID)
		}
		// (one not in the list, or one that opens later, has no name to look for: the API says why it is not made)
		if named == "" && t.DefaultName != nil {
			named = *t.DefaultName
		}
	}
	if into != "" {
		p, production, err := a.projectToAddTo(ctx, into)
		if err != nil {
			return err
		}
		if named != "" {
			if err := serviceNameFree(p, production, named); err != nil {
				return err
			}
		}
		return a.addService(ctx, c, p, serviceOf(in, "", kind), nil, "", timeout, noWait)
	}
	if named != "" {
		there, err := c.DeploymentNamed(ctx, named)
		if err != nil {
			return err
		}
		if there != nil {
			return deployedAlready(there, "")
		}
	}
	d, err := c.CreateDeployment(ctx, in)
	if err != nil {
		return err
	}
	// (told at once and whatever was asked: from here on there is a deployment, and the next try must not make another)
	a.tell("Made %s: %s", d.Name, d.ID)
	if err := a.endOfRun(ctx, c, d, timeout, noWait, false); err != nil {
		var ended *exitError
		if errors.As(err, &ended) || strings.Contains(err.Error(), d.ID) {
			return err
		}
		return fmt.Errorf("%w (%s is made: wm deployments get %s says how it stands)", err, d.ID, d.ID)
	}
	return nil
}

// A deployment of an image ready in a registry: pulled by its first run, and run with its own command on the port it says, but
// for what in says. As any deployment, it is not made a second time under a name taken already - its image's own, where none
// is given.
func (a *app) deployImage(ctx context.Context, in api.DeploymentCreate, project string, timeout time.Duration, noWait bool) error {
	c, err := a.client()
	if err != nil {
		return err
	}
	if project != "" {
		if in.Project, err = c.FindProject(ctx, project); err != nil {
			return err
		}
	}
	there, err := c.DeploymentNamed(ctx, or(in.Name, api.ImageName(in.Source.Image)))
	if err != nil {
		return err
	}
	if there != nil {
		return deployedAlready(there, "")
	}
	if in.RunsAs == "" || in.RunsAs == api.DeployRunsApp {
		a.say("Image: %s\nStart: %s\nPort: %s", in.Source.Image, or(in.Start, "its own command"), portWords(in.Port))
	} else {
		a.say("Image: %s\nStart: %s", in.Source.Image, or(in.Start, "its own command"))
	}
	d, err := c.CreateDeployment(ctx, in)
	if err != nil {
		return err
	}
	// (told at once and whatever was asked: from here on there is a deployment, and the next try must not make another)
	a.tell("Made %s: %s", d.Name, d.ID)
	if err := a.endOfRun(ctx, c, d, timeout, noWait, false); err != nil {
		var ended *exitError
		if errors.As(err, &ended) || strings.Contains(err.Error(), d.ID) {
			return err
		}
		return fmt.Errorf("%w (%s is made: wm deployments get %s says how it stands)", err, d.ID, d.ID)
	}
	return nil
}

// What wm says of code built from its Dockerfile: the file, its command - its image's own, unless said - and an app's port.
func (a *app) sayBuiltFrom(in api.DeploymentCreate, isApp bool) {
	if isApp {
		a.say("Build: %s\nStart: %s\nPort: %s", in.Dockerfile, or(in.Start, "its image's own command"), portWords(in.Port))
		return
	}
	a.say("Build: %s\nStart: %s", in.Dockerfile, or(in.Start, "its image's own command"))
}

// A port as wm says it before a deploy: the one its image says, where none is given.
func portWords(port int) string {
	if port == 0 {
		return "the one its image says"
	}
	return strconv.Itoa(port)
}

// A service of an image ready in a registry, added to a project (wm deploy --into): as a deployment of one is, under a name none
// of its project's services has - its image's own, where none is given - and followed as any service added is.
func (a *app) imageInto(ctx context.Context, in api.DeploymentCreate, into, kind string, timeout time.Duration, noWait bool) error {
	c, err := a.client()
	if err != nil {
		return err
	}
	p, production, err := a.projectToAddTo(ctx, into)
	if err != nil {
		return err
	}
	if err := serviceNameFree(p, production, or(in.Name, api.ImageName(in.Source.Image))); err != nil {
		return err
	}
	if kind == "" || kind == api.DeployRunsApp {
		a.say("Image: %s\nStart: %s\nPort: %s", in.Source.Image, or(in.Start, "its own command"), portWords(in.Port))
	} else {
		a.say("Image: %s\nStart: %s", in.Source.Image, or(in.Start, "its own command"))
	}
	return a.addService(ctx, c, p, serviceOf(in, "", kind), nil, "", timeout, noWait)
}

// The project a service is to be added to (wm deploy --into), named by its id or name or a deployment of it, as it is now,
// with the services of its Production.
func (a *app) projectToAddTo(ctx context.Context, word string) (*api.DeployProject, []api.Deployment, error) {
	c, id, err := a.deployProject(ctx, word)
	if err != nil {
		return nil, nil, err
	}
	p, err := c.GetDeployProject(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	return p, productionOf(p), nil
}

// The services of a project's Production, as one project alone is read (GetDeployProject).
func productionOf(p *api.DeployProject) []api.Deployment {
	env := ""
	for _, e := range p.Environments {
		if e.Kind == "production" {
			env = e.ID
			break
		}
	}
	var out []api.Deployment
	for _, s := range p.Services {
		if s.Kind != "preview" && (env == "" || s.Environment == nil || *s.Environment == env) {
			out = append(out, s)
		}
	}
	return out
}

// Two services of a project are never called alike: another reaches one by its name (${{api.ADDRESS}}). Said before
// anything is sent or added.
func serviceNameFree(p *api.DeployProject, production []api.Deployment, name string) error {
	if slices.ContainsFunc(production, func(s api.Deployment) bool { return s.Name == name }) {
		return usagef("%s has a service called %s already: give this one another name with --name", p.Name, name)
	}
	return nil
}

// A service as wm deploy --into asks for one: what a deployment would be, but its team and its region, which are its project's
// - and how it runs (its kind, a job with its schedule and time limit), and the folder of its repository it is built and
// started in.
// Whether one deployed is kept awake, as asked: nil, said by neither flag - it runs all the time (a worker always, a job sleeping
// between its runs); false with --sleep-when-idle, and as --always-on=false says, for scripts from before it was the default.
func keepAwakeAsked(alwaysSaid, alwaysOn, sleepIdle bool) (*bool, error) {
	switch {
	case sleepIdle && alwaysSaid && alwaysOn:
		return nil, usagef("--sleep-when-idle and --always-on say opposite things: give one")
	case sleepIdle:
		return api.Ptr(false), nil
	case alwaysSaid:
		return api.Ptr(alwaysOn), nil
	}
	return nil, nil
}

// What --idle-after says, as wm deploy and wm deployments set take it.
const idleAfterFlagWords = "sleep once nobody has visited for this long and its app is quiet, from 5m to 24h: it is let sleep when idle, " +
	"as --sleep-when-idle lets it after 30m"

// How long one deployed waits with no visit before it sleeps, in seconds, as --idle-after says it (0 where it is not said):
// whole seconds from 5 minutes to a day, as the API takes them. It lets it sleep when idle, so it is refused beside what keeps it
// awake (kept).
func deployIdleAfterOf(said bool, d time.Duration, kept bool) (int, error) {
	switch {
	case !said:
		return 0, nil
	case d%time.Second != 0 || d < api.DeployIdleAfterLeast*time.Second || d > api.DeployIdleAfterMost*time.Second:
		return 0, usagef("--idle-after is whole seconds from 5m to 24h, such as 15m")
	case kept:
		return 0, usagef("--idle-after is for one that sleeps when idle: leave out --always-on and --sleep-when-idle=false")
	}
	return int(d / time.Second), nil
}

func serviceOf(in api.DeploymentCreate, root, kind string) api.DeployServiceCreate {
	return api.DeployServiceCreate{Name: in.Name, Kind: kind, Source: in.Source, Template: in.Template, Root: root, Branch: in.Branch,
		Build: in.Build, Start: in.Start, Port: in.Port, CPUs: in.CPUs, Type: in.Type, Secrets: in.Secrets, KeepAwake: in.KeepAwake,
		IdleAfterS: in.IdleAfterS, PushDeploys: in.PushDeploys, Previews: in.Previews, Schedule: in.Schedule, TimeLimitS: in.TimeLimitS,
		Dockerfile: in.Dockerfile, Reach: in.Reach, HealthTimeoutS: in.HealthTimeoutS, BeforeStart: in.BeforeStart, Plan: in.Plan, Variables: in.Variables,
		Database: in.Database}
}

// A service added to a project (wm deploy --into). Deployed at once - the project had none - it is followed as wm deploy
// follows a deployment: its files sent, if it has any, and its run to its end. One that waits for Deploy is said to, with
// what to do next: nothing of it runs, and no file goes, until then.
func (a *app) addService(ctx context.Context, c *api.Client, p *api.DeployProject, in api.DeployServiceCreate, packed *api.PackedFolder,
	folder string, timeout time.Duration, noWait bool) error {
	d, err := c.AddDeployService(ctx, p.ID, in)
	if err != nil {
		return err
	}
	return a.addedService(ctx, c, p, d, packed, folder, timeout, noWait)
}

// ...once it is added.
func (a *app) addedService(ctx context.Context, c *api.Client, p *api.DeployProject, d *api.Deployment, packed *api.PackedFolder,
	folder string, timeout time.Duration, noWait bool) error {
	// (told at once and whatever was asked: from here on there is a service, and the next try must not add another)
	a.tell("Added %s to %s: %s", d.Name, p.Name, d.ID)
	files := ""
	if folder != "" {
		files = " --files " + strconv.Quote(folder)
	}
	switch {
	case d.State == api.DeployWaitingForDeploy:
		if err := a.printDeployment(d); err != nil {
			return err
		}
		if folder != "" {
			a.say("%s is added: press Deploy to deploy it (wm deployments apply %s), then send its files (wm deployments redeploy %s%s)", d.Name, d.ID, d.ID, files)
		} else {
			a.say("%s is added: press Deploy to deploy it (wm deployments apply %s)", d.Name, d.ID)
		}
		return nil
	case packed == nil && d.State == api.DeployWaitingForFiles:
		// (deployed at once after all - the project's others gone as it was added - with nothing packed to send it)
		if err := a.printDeployment(d); err != nil {
			return err
		}
		a.say("%s waits for its files: wm deployments redeploy %s%s", d.Name, d.ID, files)
		return nil
	}
	if err := a.sendAndFollow(ctx, c, d, packed, folder, timeout, noWait); err != nil {
		var ended *exitError
		if errors.As(err, &ended) || strings.Contains(err.Error(), d.ID) {
			return err
		}
		return fmt.Errorf("%w (%s is added: wm deployments get %s says how it stands)", err, d.ID, d.ID)
	}
	return nil
}

// The files sent, if there are any, once it is ready for them; and its run followed to its end.
func (a *app) sendAndFollow(ctx context.Context, c *api.Client, d *api.Deployment, packed *api.PackedFolder, folder string, timeout time.Duration, noWait bool) error {
	if packed == nil {
		return a.endOfRun(ctx, c, d, timeout, noWait, false)
	}
	sent, err := a.sendFolder(ctx, c, d.ID, packed, timeout)
	if err != nil {
		return fmt.Errorf("%w (%s is made and waits for its files: wm deployments redeploy %s --files %s)", err, d.ID, d.ID, strconv.Quote(folder))
	}
	return a.endOfRun(ctx, c, sent, timeout, noWait, true)
}

// The files sent once it is ready for them, and how that goes said.
func (a *app) sendFolder(ctx context.Context, c *api.Client, id string, packed *api.PackedFolder, timeout time.Duration) (*api.Deployment, error) {
	told := false
	return c.SendFolder(ctx, id, packed, timeout, deployPollEvery, func(d *api.Deployment) {
		if d.Run == nil || d.Run.EndedAt != nil || d.Run.Step != api.DeployStepMachine {
			a.say("Sending %s...", plural(packed.Files, "file"))
		} else if !told {
			told = true
			a.say("%s...", deploySteps[api.DeployStepMachine])
		}
	})
}

// endOfRun follows a run until it ends, unless asked not to, and says how it ended. filesIn: its files have just been sent,
// so it no longer waits for them, whatever the answer to sending them says.
func (a *app) endOfRun(ctx context.Context, c *api.Client, d *api.Deployment, timeout time.Duration, noWait, filesIn bool) error {
	if noWait {
		return a.printDeployment(d)
	}
	d, ended, err := a.followRun(ctx, c, d, time.Now().Add(timeout), filesIn, "")
	if err != nil {
		return err
	}
	if !ended {
		_ = a.printDeployment(d)
		return fmt.Errorf("it is still deploying after %s: follow it with wm deployments get %s", timeout, d.ID)
	}
	if err := a.printDeployment(d); err != nil {
		return err
	}
	if d.Run != nil && d.Run.State != "live" {
		a.say("See what it wrote: wm deployments logs %s", d.ID)
		return &exitError{code: 1}
	}
	return nil
}

// followRun looks at a run until it ends, or until deadline, saying each step it comes to - after who, a service's name, where
// several are followed at once - and answers the deployment as it last saw it, and whether its run had ended. filesIn: as
// endOfRun's.
func (a *app) followRun(ctx context.Context, c *api.Client, d *api.Deployment, deadline time.Time, filesIn bool, who string) (*api.Deployment, bool, error) {
	if who != "" {
		who += ": "
	}
	step, waiting := "", false
	for d.Run != nil && d.Run.EndedAt == nil {
		if d.Run.Step != step {
			step = d.Run.Step
			words := or(deploySteps[step], step)
			if d.Run.Why == "rollback" && step == "unpack" {
				// (a rollback's step that puts the version it goes back to in place: nothing is unpacked)
				words = "Putting that version in place"
			}
			if d.Run.Why == "restart" && d.Run.RollbackTo != nil && step == "unpack" {
				// (a restart asked for, which puts the live version in place again; one Wheelmachine begins itself says its steps
				// as they are)
				words = "Starting the live version again"
			}
			if !filesIn || step != "files" {
				a.say("%s%s...", who, words)
			}
		}
		// (one waiting to start - busy just now - says so once, as it begins to wait: it goes on by itself as soon as it can)
		if w := d.Run.WaitingFor != nil && *d.Run.WaitingFor == "room"; w != waiting {
			if waiting = w; w {
				a.say("%sWaiting to start. %s", who, or(text(d.Run.Note), deployNoRoomSaid))
			}
		}
		if !time.Now().Before(deadline) {
			return d, false, nil
		}
		select {
		case <-ctx.Done():
			return nil, false, ctx.Err()
		case <-time.After(deployPollEvery):
		}
		var err error
		if d, err = c.GetDeployment(ctx, d.ID); err != nil {
			return nil, false, err
		}
	}
	return d, true, nil
}

// How often a run being followed is looked at.
var deployPollEvery = 2 * time.Second

// What a run waiting to start says where the API says no more of it: as the API's own words.
const deployNoRoomSaid = "Busy just now. It starts by itself as soon as it can."

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// printDeployment is one deployment: its fields, its id, or its JSON.
func (a *app) printDeployment(d *api.Deployment) error {
	switch {
	case a.json:
		if a.deployLeftOut != nil {
			return a.printJSON(struct {
				*api.Deployment
				LeftOut []string `json:"left_out"`
			}{d, a.deployLeftOut})
		}
		return a.printJSON(d)
	case a.quiet:
		fmt.Fprintln(a.stdout, d.ID)
		return nil
	}
	out := a.detail()
	out.line("ID", d.ID)
	out.line("Name", d.Name)
	out.line("State", d.State)
	switch {
	case d.Needs == nil:
	case d.Source.Kind == "upload":
		// (an empty block, waiting for its code as files)
		out.line("Needs", *d.Needs+" (wm deployments redeploy "+d.ID+" --files <folder>)")
	default:
		// (one of a project put on GitHub, waiting for a push to its folder)
		out.line("Needs", *d.Needs)
	}
	switch d.RunsAs {
	case api.DeployRunsWorker:
		out.line("Runs as", "a worker: its start command, always, with no address")
	case api.DeployRunsJob:
		out.line("Runs as", "a scheduled job, with no address")
		out.line("Schedule", scheduleWords(d.Schedule))
		if d.NextRunAt != nil {
			out.line("Next run", d.NextRunAt.Local().Format("Mon 2 Jan 15:04 MST"))
		}
		if d.TimeLimitS != nil {
			out.line("Time limit", limitWords(*d.TimeLimitS))
		}
		if d.LastJobRun != nil {
			out.line("Last run", jobRunWords(*d.LastJobRun, a.now()))
		}
	}
	if d.Asleep != nil && *d.Asleep {
		out.line("Asleep", "yes, its next visit starts it")
	}
	if d.Restarts24h != nil && *d.Restarts24h > 0 {
		times := strconv.Itoa(*d.Restarts24h) + " times"
		if *d.Restarts24h == 1 {
			times = "once"
		}
		out.line("Started again", times+" in the last 24 hours")
	}
	if d.Busy != nil {
		out.line("Busy", deployBusyWords(d.Busy))
	}
	if d.Scaling != nil {
		out.line("Scaling", scalingWords(d.Scaling))
	}
	if d.RunsAs == "" || d.RunsAs == api.DeployRunsApp {
		out.line("Address", text(d.URL))
	}
	if d.PrivateAddress != nil && *d.PrivateAddress != "" {
		out.line("Private address", *d.PrivateAddress)
	}
	switch d.Source.Kind {
	case "repo":
		out.line("Repository", text(d.Source.Repo))
	case "url":
		out.line("Repository", text(d.Source.URL))
	case "upload":
		switch {
		case d.Template != nil:
			out.line("Template", *d.Template)
		case d.State == api.DeployWaitingForDeploy || d.State == api.DeployWaitingForFiles || d.State == api.DeployWaitingForCode:
			out.line("Files", "none sent yet")
		default:
			out.line("Files", "sent")
		}
	case "image":
		image := text(d.Source.Image)
		if d.Source.Username != nil {
			image += ", signed in to as " + *d.Source.Username + " with " + text(d.Source.PasswordSecret)
		}
		out.line("Image", image)
	}
	if d.Dockerfile != nil {
		out.line("Built from", *d.Dockerfile)
	}
	if d.Digest != nil {
		out.line("Image live", *d.Digest)
	}
	// (one folder of its repository, for a repository of several apps)
	if d.Root != nil {
		out.line("Folder", *d.Root)
	}
	if d.Branch != nil {
		out.line("Branch", *d.Branch)
	}
	if d.Commit != nil {
		out.line("Commit", *d.Commit)
	}
	if d.LiveRun != nil {
		out.line("Live run", *d.LiveRun)
	}
	if d.Runtime != nil {
		out.line("Runtime", *d.Runtime)
	}
	if d.Framework != nil {
		out.line("Framework", *d.Framework)
	}
	if d.RunsAs == "" || d.RunsAs == api.DeployRunsApp {
		switch {
		case d.PortFromImage && d.Port == 0:
			out.line("Port", "the one its image says")
		case d.PortFromImage:
			out.line("Port", strconv.Itoa(d.Port)+", as its image says")
		default:
			out.line("Port", strconv.Itoa(d.Port))
		}
	}
	if d.BeforeStart != nil && *d.BeforeStart != "" {
		out.line("Command before it starts", *d.BeforeStart)
	}
	if d.HealthTimeoutS != nil {
		out.line("Health check timeout", healthTimeoutWords(*d.HealthTimeoutS))
	}
	if !d.KeepAwake && (d.RunsAs == "" || d.RunsAs == api.DeployRunsApp) {
		sleeps := "yes"
		if d.IdleAfterS != nil {
			sleeps = "after " + span(float64(*d.IdleAfterS)) + " with no visit"
		}
		out.line("Sleeps when idle", sleeps)
	}
	// (a larger request is answered 413; none shown where it is off, as every request up to 512 MB is passed on)
	if d.UploadLimitMB > 0 && (d.RunsAs == "" || d.RunsAs == api.DeployRunsApp) {
		out.line("Upload limit", strconv.Itoa(d.UploadLimitMB)+" MB")
	}
	if k := d.Disk; k != nil {
		out.line("Disk", diskWords(*k))
	}
	if len(d.Secrets) > 0 {
		out.line("Secrets", strings.Join(d.Secrets, ", "))
	}
	if r := d.Reach; r != nil && r.To != "" && r.To != api.DeployReachEverything {
		out.line("Can reach", reachWords(*r))
	}
	if d.PullRequest != nil {
		out.line("Preview of", d.PullRequest.URL)
	}
	if d.Source.Kind == "repo" && d.Kind != "preview" {
		out.line("Push deploys", yesNo(d.PushDeploys))
		if len(d.Watch) > 0 {
			out.line("Watch paths", strings.Join(d.Watch, ", "))
		}
		if d.Source.Provider != nil && *d.Source.Provider == "github" {
			previews := yesNo(d.Previews)
			if d.PreviewsGetSecrets {
				previews += ", with its secrets"
			}
			out.line("Previews", previews)
		}
	}
	if d.AutoRoll {
		out.line("Roll back by itself", "yes, after 3 crashes in 10 min")
	}
	if d.Run != nil && d.Run.Message != nil {
		out.line("Message", *d.Run.Message)
	}
	if d.Run != nil && len(d.Run.Steps) > 0 {
		out.line("Steps", stepsTook(d.Run.Steps, a.now()))
	}
	if d.Run != nil && d.Run.PushedBy != nil {
		out.line("Pushed by", *d.Run.PushedBy)
	}
	if d.Run != nil && d.Run.ByItself != nil && d.Run.ByItself.Stayed == nil {
		out.line("Rolled back", "by itself, after 3 crashes in 10 min")
	}
	if d.Run != nil && d.Run.EndedAt == nil && d.Run.Note != nil {
		out.line("Now", *d.Run.Note)
	}
	if d.Run != nil && d.Run.Failure != nil {
		out.line("Failure", *d.Run.Failure)
	}
	return out.flush()
}

func (a *app) deploymentsList(ctx context.Context, args []string) error {
	fs := a.flags("deployments ls", "wm deployments ls [flags]", "List the deployments you see, newest first.")
	project := fs.String("project", "", "only this team's deployments")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 0, 0, ""); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	id := ""
	if *project != "" {
		if id, err = c.FindProject(ctx, *project); err != nil {
			return err
		}
	}
	list, err := c.ListDeployments(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		if list == nil {
			list = []api.Deployment{}
		}
		return a.printJSON(list)
	case a.quiet:
		for _, d := range list {
			fmt.Fprintln(a.stdout, d.ID)
		}
		return nil
	}
	now := a.now()
	t := a.table("ID", "NAME", "STATE", "ADDRESS", "AGE")
	for _, d := range list {
		t.row(d.ID, d.Name, d.State, text(d.URL), age(d.CreatedAt, now))
	}
	return t.flush()
}

// deployment is the client and the id of a deployment named by its id or its name.
func (a *app) deployment(ctx context.Context, word string) (*api.Client, string, error) {
	c, err := a.client()
	if err != nil {
		return nil, "", err
	}
	id, err := c.FindDeployment(ctx, word)
	return c, id, err
}

func (a *app) deploymentsGet(ctx context.Context, args []string) error {
	fs := a.flags("deployments get", "wm deployments get <deployment>", "Show a deployment: its state, its address and its "+
		"current or last run.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which deployment"); err != nil {
		return err
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	d, err := c.GetDeployment(ctx, id)
	if err != nil {
		return err
	}
	return a.printDeployment(d)
}

func (a *app) deploymentsRuns(ctx context.Context, args []string) error {
	fs := a.flags("deployments runs", "wm deployments runs <deployment>", "List a deployment's last runs, newest first.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which deployment"); err != nil {
		return err
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	runs, err := c.DeploymentRuns(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		if runs == nil {
			runs = []api.DeployRun{}
		}
		return a.printJSON(runs)
	case a.quiet:
		for _, r := range runs {
			fmt.Fprintln(a.stdout, r.ID)
		}
		return nil
	}
	now := a.now()
	t := a.table("ID", "WHY", "STATE", "STEP", "KEPT", "BUILD", "COMMIT", "MESSAGE", "BY", "AGE", "FAILURE")
	for _, r := range runs {
		kept, build := "", ""
		switch {
		case r.Live:
			kept = "live"
		case r.Kept:
			kept = "yes"
		}
		why := r.Why
		if r.ByItself != nil {
			why += " by itself"
		}
		if r.BuildS != nil {
			build = strconv.Itoa(*r.BuildS) + "s"
		}
		t.row(r.ID, why, r.State, r.Step, kept, build, text(r.Commit), text(r.Message), r.Who.Name, age(r.CreatedAt, now), text(r.Failure))
	}
	return t.flush()
}

// stepsTook says a run's steps, each with how long it took: "fetch 1.2s, build 41s, start 300ms"; the one under way, so
// far.
func stepsTook(steps []api.DeployStep, now time.Time) string {
	said := make([]string, 0, len(steps))
	for _, s := range steps {
		end, more := now, " so far"
		if s.EndedAt != nil {
			end, more = *s.EndedAt, ""
		}
		took := max(end.Sub(s.StartedAt), 0)
		if took < 10*time.Second {
			took = took.Round(100 * time.Millisecond)
		} else {
			took = took.Round(time.Second)
		}
		if s.State == "failed" {
			more = ", failed"
		}
		said = append(said, stepName(s.Step)+" "+took.String()+more)
	}
	return strings.Join(said, ", ")
}

// A step's name as a person reads it: the API's own, but for its first, getting ready to run it, which it calls machine, and
// the command before it starts, which "before 3s" would read as a time.
func stepName(step string) string {
	switch step {
	case api.DeployStepMachine:
		return "prepare"
	case api.DeployStepBefore:
		return "before start"
	}
	return step
}

func (a *app) deploymentsActivity(ctx context.Context, args []string) error {
	fs := a.flags("deployments activity", "wm deployments activity [--project <id>] [--who people|agents] [--search <words>] [--limit <n>]",
		"What was done to your deploy projects, the newest first: when, who - a person, an agent you connected, or Wheelmachine - "+
			"what, and how it went.")
	project := fs.String("project", "", "only this deploy project's, by its `id` (dpj_...)")
	who := fs.String("who", "", "only `people`'s, or only agents'")
	search := fs.String("search", "", "only those whose words hold these `words`, in any case")
	limit := fs.Int("limit", 50, "show at most this many, the newest (0: all)")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 0, 0, ""); err != nil {
		return err
	}
	switch {
	case *who != "" && *who != "everyone" && *who != "people" && *who != "agents":
		return usagef("--who is people or agents")
	case *limit < 0:
		return usagef("--limit is 0 or more")
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	q := api.DeployActivityQuery{Project: *project, Who: *who, Search: *search, Limit: 100}
	if *limit > 0 {
		q.Limit = min(*limit, 100)
	}
	list := []api.DeployEvent{}
	for e, err := range c.AllDeployActivity(ctx, q) {
		if err != nil {
			return err
		}
		list = append(list, e)
		if *limit > 0 && len(list) >= *limit {
			break
		}
	}
	switch {
	case a.json:
		return a.printJSON(list)
	case a.quiet:
		for _, e := range list {
			fmt.Fprintln(a.stdout, e.ID)
		}
		return nil
	}
	now := a.now()
	t := a.table("WHEN", "WHO", "WHAT", "RESULT")
	for _, e := range list {
		by, result := e.Who.Name, ""
		if e.Who.Kind == "agent" {
			by += " (agent)"
		}
		if e.Result != nil {
			result = e.Result.Words
		}
		t.row(age(e.At, now), by, e.What, result)
	}
	return t.flush()
}

func (a *app) deploymentsLogs(ctx context.Context, args []string) error {
	fs := a.flags("deployments logs", "wm deployments logs <deployment> [--kind build|app] [--run <run>] [--follow [--stream stdout|stderr]] "+
		"[--requests [--status 4xx,5xx] [--path <part>] [--follow]]", "Print a deployment's "+
		"log: a run's own, fetching its code and building it, or the end of what the app itself writes (--kind app), which wakes it. "+
		"With --follow, the app's lines as they come, each with its time, what it wrote to stderr on stderr, until it stops running. "+
		"With --requests, its request log instead: each request its address answered, a line each - when it came, its method, its "+
		"status, how long it took, its bytes in and out, the instance that answered, its id and its path, never its query string - "+
		"its last ones, and with --follow those that come, until you stop it. Only the person who deployed it can.")
	kind := fs.String("kind", "build", "`build`, a run's own log, or app, what the app writes")
	run := fs.String("run", "", "with build, a run's own (dpr_...); its last run's when left out")
	follow := fs.Bool("follow", false, "with app, its lines as they come, until it stops running; with --requests, its requests as they come")
	stream := fs.String("stream", "", "with --follow, only what it writes to `stdout` or stderr")
	requests := fs.Bool("requests", false, "its request log: each request its address answered")
	status := fs.String("status", "", "with --requests, only the requests answered with these classes of status, such as `4xx,5xx`")
	path := fs.String("path", "", "with --requests, only the requests whose path holds this `part`")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which deployment"); err != nil {
		return err
	}
	if *requests {
		if *kind != "build" || *run != "" || *stream != "" {
			return usagef("--requests is a log of its own: leave out --kind, --run and --stream")
		}
		for _, c := range strings.Split(*status, ",") {
			if *status != "" && c != "2xx" && c != "3xx" && c != "4xx" && c != "5xx" {
				return usagef("--status is 2xx, 3xx, 4xx or 5xx, or several of them by commas, not %q", *status)
			}
		}
		c, id, err := a.deployment(ctx, words[0])
		if err != nil {
			return err
		}
		return a.requestLines(ctx, c, id, *status, *path, *follow)
	}
	if *status != "" || *path != "" {
		return usagef("--status and --path are for --requests")
	}
	if *kind != "build" && *kind != "app" {
		return usagef("--kind is build or app, not %q", *kind)
	}
	if *follow && *kind != "app" {
		return usagef("--follow follows what the app writes: add --kind app")
	}
	if *stream != "" && (!*follow || *stream != "stdout" && *stream != "stderr") {
		return usagef("--stream is stdout or stderr, with --follow")
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	if *follow {
		return a.followLines(ctx, c, id, *stream)
	}
	log, err := c.DeploymentLog(ctx, id, *kind, *run)
	if err != nil {
		return err
	}
	if a.json {
		return a.printJSON(log)
	}
	// (an app's log holds what anyone who visits it can make it write: --json gives it as it is)
	text := clean(log.Text)
	fmt.Fprint(a.stdout, text)
	if text != "" && !strings.HasSuffix(text, "\n") {
		fmt.Fprintln(a.stdout)
	}
	return nil
}

// followLines prints an app's lines as they come - its last ones first - each with its time, those it wrote to stderr on
// stderr, until it is not running; with --json, each line as it is, one a line.
func (a *app) followLines(ctx context.Context, c *api.Client, id, stream string) error {
	since := ""
	enc := json.NewEncoder(a.stdout)
	enc.SetEscapeHTML(false)
	for {
		got, err := c.DeploymentLines(ctx, id, since, stream, 0)
		if err != nil {
			return err
		}
		if got.Missed {
			a.say("Some lines came faster than they are kept, and are not shown.")
		}
		for _, l := range got.Lines {
			if a.json {
				if err := enc.Encode(l); err != nil {
					return err
				}
				continue
			}
			out, at := a.stdout, ""
			if l.Stream != nil && *l.Stream != "stdout" {
				out = a.stderr
			}
			if l.At != nil {
				at = l.At.UTC().Format("2006-01-02T15:04:05.000Z") + "  "
			}
			// (what anyone who visits the app can make it write, as a terminal may be given it)
			fmt.Fprintln(out, at+strings.ReplaceAll(clean(l.Text), "\n", " "))
		}
		since = got.Next
		if got.More {
			continue
		}
		if got.Done {
			a.say("The app is not running.")
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(deployPollEvery):
		}
	}
}

// How many asks --requests --follow makes at most (0: until it is stopped): a test's own.
var requestsFollowAsks = 0

// requestLines prints a deployment's request log, a line a request, oldest first - its last ones, and with follow those kept
// since as they come, until it is stopped - and on stderr when requests came that were not kept; with --json the answer as it
// is, or with follow each line as it is, one a line (those not kept as {"not_kept": ...}).
func (a *app) requestLines(ctx context.Context, c *api.Client, id, status, path string, follow bool) error {
	since := ""
	enc := json.NewEncoder(a.stdout)
	enc.SetEscapeHTML(false)
	for asks := 1; ; asks++ {
		got, err := c.DeploymentRequests(ctx, id, since, 0, status, path)
		if err != nil {
			return err
		}
		if a.json && !follow {
			return a.printJSON(got)
		}
		for _, n := range got.NotKept {
			if a.json {
				if err := enc.Encode(map[string]any{"not_kept": n}); err != nil {
					return err
				}
				continue
			}
			a.say("%s not kept at %s: more than 200 came in a second, or more at once than could be written.", plural(int(n.Count), "request"),
				n.At.UTC().Format(time.RFC3339))
		}
		for _, l := range got.Lines {
			if a.json {
				if err := enc.Encode(l); err != nil {
					return err
				}
				continue
			}
			fmt.Fprintln(a.stdout, requestLineText(l))
		}
		since = got.Next
		if !follow {
			return nil
		}
		if got.More {
			continue
		}
		if requestsFollowAsks > 0 && asks >= requestsFollowAsks {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(deployPollEvery):
		}
	}
}

// A request of a request log as a terminal shows it: when it came, its method, its status ("-": none), how long it took, its
// bytes in and out, the instance that answered ("-": Wheelmachine did), its id and its path - what anyone who visits the app can
// make it say, as a terminal may be given it.
func requestLineText(l api.DeployRequestLine) string {
	status, instance := "-", "-"
	if l.Status != nil {
		status = strconv.Itoa(*l.Status)
	}
	if l.Instance != nil {
		instance = "#" + strconv.Itoa(*l.Instance)
	}
	return fmt.Sprintf("%s  %-7s %3s  %9s  %10s in  %10s out  %-3s  %s  %s", l.At.UTC().Format("2006-01-02T15:04:05.000Z"), clean(l.Method),
		status, strconv.FormatFloat(l.MS, 'f', 1, 64)+" ms", humanBytes(float64(l.BytesIn)), humanBytes(float64(l.BytesOut)), instance,
		clean(l.RequestID), clean(l.Path))
}

func (a *app) deploymentsMetrics(ctx context.Context, args []string) error {
	fs := a.flags("deployments metrics", "wm deployments metrics <deployment> [--range 1h|6h|24h|7d]", "What a deployment's address was "+
		"asked, and how it answered, a line a step: its requests, its app's errors (500 or more), its answers of 400 to 499, its errors' "+
		"share of its answers, those Wheelmachine answered in its app's place, how long its app took to begin answering (p50, p90, p95, "+
		"p99), the data its app sent and its visitors sent it, its CPU use, the most memory its app held, and what its files take - its "+
		"disk, else its app's own folder, measured every 5 minutes. Then each version that went live in the range, and whether it started "+
		"beside the live one with no gap. A minute shows about 20 seconds after it ends.")
	rng := fs.String("range", "1h", "how far back: `1h`, 6h, 24h or 7d")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which deployment"); err != nil {
		return err
	}
	switch *rng {
	case "1h", "6h", "24h", "7d":
	default:
		return usagef("--range is 1h, 6h, 24h or 7d, not %q", *rng)
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	m, err := c.DeploymentMetrics(ctx, id, *rng)
	if err != nil {
		return err
	}
	if a.json {
		return a.printJSON(m)
	}
	t := a.table("TIME (UTC)", "REQUESTS", "ERRORS", "4XX", "ERRORS %", "REFUSED", "P50", "P90", "P95", "P99", "IN", "OUT", "CPU", "MEMORY", "FILES")
	day := *rng == "24h" || *rng == "7d"
	for _, p := range m.Points {
		// (a step before its first minute counted says nothing)
		if p.Requests == nil {
			continue
		}
		at := p.At.UTC().Format("15:04")
		if day {
			at = p.At.UTC().Format("01-02 15:04")
		}
		in, out := "-", "-"
		if p.BytesIn != nil {
			in = humanBytes(float64(*p.BytesIn))
		}
		if p.BytesOut != nil {
			out = humanBytes(float64(*p.BytesOut))
		}
		mem, files := "-", "-"
		if p.MemoryMB != nil {
			mem = humanBytes(*p.MemoryMB * (1 << 20))
		}
		if p.DiskMB != nil {
			files = humanBytes(*p.DiskMB * (1 << 20))
		}
		cpu := "-"
		if p.CPUPercent != nil {
			cpu = percent(p.CPUPercent)
		}
		fours, share := "-", "-"
		if p.Answers != nil {
			fours = strconv.FormatInt(p.Answers.ClientErrors, 10)
		}
		if p.ErrorPercent != nil {
			share = strconv.FormatFloat(*p.ErrorPercent, 'f', -1, 64) + "%"
		}
		t.row(at, countOf(p.Requests), countOf(p.Errors), fours, share, countOf(p.Refused), millis(p.P50MS), millis(p.P90MS), millis(p.P95MS),
			millis(p.P99MS), in, out, cpu, mem, files)
	}
	if err := t.flush(); err != nil {
		return err
	}
	if m.DiskSizeGB != nil {
		a.say("Its disk is %d GB.", *m.DiskSizeGB)
	}
	for _, v := range m.Versions {
		a.say("%s", versionWentLive(v, day))
	}
	return nil
}

// A version that went live, in a line: when, why its run began, its commit's first 7, and how it took the live one's place.
func versionWentLive(v api.DeployMetricVersion, day bool) string {
	at := v.At.UTC().Format("15:04:05")
	if day {
		at = v.At.UTC().Format("01-02 15:04")
	}
	line := "Live at " + at + " (UTC): " + v.Why
	if v.Commit != nil && *v.Commit != "" {
		line += " " + (*v.Commit)[:min(7, len(*v.Commit))]
	}
	switch {
	case v.Beside == nil:
	case *v.Beside:
		line += ", started beside the live version: no gap"
	default:
		line += ", the live version stopped first"
	}
	return line
}

func countOf(n *int64) string {
	if n == nil {
		return "-"
	}
	return strconv.FormatInt(*n, 10)
}

func millis(ms *float64) string {
	if ms == nil {
		return "-"
	}
	return strconv.FormatFloat(*ms, 'f', -1, 64) + " ms"
}

// Why a deployment's app is busy, in a few words: near its limit, replies slower than usual, or both.
func deployBusyWords(b *api.DeployBusy) string {
	var why []string
	if b.CPUPercent != nil {
		why = append(why, "near its limit (CPU "+percent(b.CPUPercent)+")")
	}
	if b.Slower != nil {
		why = append(why, "replies "+strconv.FormatFloat(*b.Slower, 'f', -1, 64)+"x slower than usual")
	}
	said := strings.Join(why, "; ")
	if b.Minutes > 0 {
		said += " for " + strconv.Itoa(b.Minutes) + " min"
	}
	return said
}

func (a *app) deploymentsRollback(ctx context.Context, args []string) error {
	fs := a.flags("deployments rollback", "wm deployments rollback <deployment> [<run>] [flags]", "Make an earlier version of a "+
		"deployment live again: the one a run made (dpr_...), one it keeps - the live version and the two before it, which wm deployments "+
		"runs says are kept - or, with no run, the one live before the live one. Nothing is fetched or built: it starts beside the live "+
		"version, with the deployment's settings and secrets as they are now. Only the person who deployed it can.")
	timeout, noWait := deployFlags(fs)
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 2, "which deployment"); err != nil {
		return err
	}
	run := ""
	if len(words) == 2 {
		run = words[1]
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	d, err := c.RollbackDeployment(ctx, id, run)
	if err != nil {
		return err
	}
	return a.endOfRun(ctx, c, d, *timeout, *noWait, false)
}

func (a *app) deploymentsRestart(ctx context.Context, args []string) error {
	fs := a.flags("deployments restart", "wm deployments restart <deployment> [flags]", "Start a deployment's live version again. "+
		"Nothing is fetched or built: it starts as it is, with new instances, beside the live version, which goes on answering at its "+
		"address until the new one answers there, with the deployment's settings and secrets as they are now. Only the person who "+
		"deployed it can.")
	timeout, noWait := deployFlags(fs)
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which deployment"); err != nil {
		return err
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	d, err := c.RestartDeployment(ctx, id)
	if err != nil {
		return err
	}
	return a.endOfRun(ctx, c, d, *timeout, *noWait, false)
}

func (a *app) deploymentsPushImage(ctx context.Context, args []string) error {
	fs := a.flags("deployments push-image", "wm deployments push-image <deployment> [<to>] [--username <name> --password-secret <NAME>] "+
		"[--run <run>] [flags]", "Push a version of a deployment to a registry as a standard container image, such as ghcr.io/acme/web:1, "+
		"to run wherever containers run: docker run -p 3000:3000 -e PORT=3000 ghcr.io/acme/web:1. Its live version, or one it keeps (--run): "+
		"the live version and the two before it. A version of an image is pushed as that image, and one built from a Dockerfile as its "+
		"build made it. Code is put on a public base that matches what it runs on - Node.js's, Python's, Debian's for Go and Rust, Ubuntu's "+
		"for anything else - with its start command and its port, and none of its variables or secrets: give them where it runs (docker "+
		"run -e). A system library its app needs beyond its base may need adding. The live version goes on answering throughout. wm waits "+
		"until it is pushed, and says what the registry keeps it as. With no <to>, how its newest push stands. Only the person who "+
		"deployed it can.")
	username := fs.String("username", "", "with --password-secret: the `name` its registry is signed in to with")
	passwordSecret := fs.String("password-secret", "", "with --username: the secret, by its `NAME`, that holds a token that may push to its "+
		"registry (wm secrets set keeps its value), which goes to the push alone")
	run := fs.String("run", "", "the run whose version to push (dpr_...; wm deployments runs): the live version, or one of the two before "+
		"it; the live version when left out")
	timeout := fs.Duration("timeout", 20*time.Minute, "how long to wait for it to be pushed")
	noWait := fs.Bool("no-wait", false, "answer at once, while it is still pushing")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 2, "which deployment, and where to push it, such as ghcr.io/acme/web:1"); err != nil {
		return err
	}
	switch {
	case len(words) == 1 && (*username != "" || *passwordSecret != "" || *run != "" || *noWait):
		return usagef("--username, --password-secret, --run and --no-wait are for a push: say where it goes, such as ghcr.io/acme/web:1")
	case (*username == "") != (*passwordSecret == ""):
		return usagef("a registry is signed in to with both --username and --password-secret")
	case *passwordSecret != "" && !api.ValidSecretName(*passwordSecret):
		return usagef("--password-secret is a secret's name and not its value: capitals, digits and _, such as REGISTRY_TOKEN (wm secrets set keeps its value)")
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	if len(words) == 1 {
		img, err := c.DeploymentImage(ctx, id)
		if err != nil {
			return err
		}
		return a.printImage(*img)
	}
	img, err := c.PushDeploymentImage(ctx, id, api.PushImage{To: words[1], Username: *username, PasswordSecret: *passwordSecret, Run: *run})
	if err != nil {
		return err
	}
	a.say("Pushing %s as %s: %s", words[0], img.To, img.ID)
	deadline := time.Now().Add(*timeout)
	for !*noWait && img.State == api.ImagePushing {
		if !time.Now().Before(deadline) {
			_ = a.printImage(*img)
			return fmt.Errorf("it is still pushing after %s: wm deployments push-image %s says how it goes", *timeout, words[0])
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(deployPollEvery):
		}
		now, err := c.DeploymentImage(ctx, id)
		if err != nil {
			return err
		}
		if now.ID != img.ID {
			return fmt.Errorf("another push of %s began meanwhile (%s), and this one is no longer its newest", words[0], now.ID)
		}
		img = now
	}
	if err := a.printImage(*img); err != nil {
		return err
	}
	if img.State == api.ImageFailed {
		return &exitError{code: 1}
	}
	return nil
}

// printImage is a push of a version as an image: how it stands, where it went and the name that holds it for good - with what
// the registry keeps it as - or why it failed; its id; or its JSON.
func (a *app) printImage(img api.DeployImage) error {
	switch {
	case a.json:
		return a.printJSON(img)
	case a.quiet:
		fmt.Fprintln(a.stdout, img.ID)
		return nil
	}
	out := a.detail()
	out.line("ID", img.ID)
	out.line("State", img.State)
	out.line("To", img.To)
	out.line("Version", img.Run)
	if img.Digest != nil {
		// (its name without its tag, then @ and the digest the registry keeps it as: what pulls this very image whatever its tag names later)
		name := img.To
		if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
			name = name[:i]
		}
		out.line("Digest", *img.Digest)
		out.line("Image", name+"@"+*img.Digest)
	}
	if img.SizeBytes != nil {
		out.line("Size", humanBytes(float64(*img.SizeBytes)))
	}
	if img.Base != nil {
		out.line("Base", *img.Base)
	}
	if img.Failure != nil {
		out.line("Why", *img.Failure)
	}
	return out.flush()
}

func (a *app) deploymentsPause(ctx context.Context, args []string) error {
	return a.pauseOrResume(ctx, args, "pause", "wm deployments pause <deployment>", "Stop a deployment's app, every instance of it, "+
		"until wm deployments resume starts it again. Paused, no visit wakes it: its address answers that it is paused, and its TCP ports "+
		"refuse. Nothing of its compute is charged while it is paused. A deploy meanwhile waits, and goes live once it "+
		"is resumed. Only the person who deployed it can.")
}

func (a *app) deploymentsResume(ctx context.Context, args []string) error {
	return a.pauseOrResume(ctx, args, "resume", "wm deployments resume <deployment>", "Start a paused deployment again, with as many "+
		"instances as it had: it answers once its app does. Only the person who deployed it can.")
}

func (a *app) pauseOrResume(ctx context.Context, args []string, action, usage, about string) error {
	fs := a.flags("deployments "+action, usage, about)
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which deployment"); err != nil {
		return err
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	var d *api.Deployment
	if action == "pause" {
		d, err = c.PauseDeployment(ctx, id)
	} else {
		d, err = c.ResumeDeployment(ctx, id)
	}
	if err != nil {
		return err
	}
	return a.printDeployment(d)
}

func (a *app) deploymentsPushHook(ctx context.Context, args []string) error {
	fs := a.flags("deployments push-hook", "wm deployments push-hook <deployment> [--new]", "Print where GitLab sends a "+
		"deployment's pushes, and the token it sends with them: add both to the project on GitLab, under Settings, Webhooks, with Push "+
		"events. --new gives it a new token, and the old one stops working at once: put the new one on GitLab. Only the person who "+
		"deployed it can.")
	renew := fs.Bool("new", false, "give its webhook a new token; the old one stops working at once")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which deployment"); err != nil {
		return err
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	var hook *api.DeployPushHook
	if *renew {
		hook, err = c.NewDeploymentPushHook(ctx, id)
	} else {
		hook, err = c.DeploymentPushHook(ctx, id)
	}
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(hook)
	case a.quiet:
		fmt.Fprintln(a.stdout, hook.Token)
		return nil
	}
	out := a.detail()
	out.line("Address", hook.URL)
	out.line("Token", hook.Token)
	if err := out.flush(); err != nil {
		return err
	}
	if *renew {
		a.say("The token before no longer works: put this one in the project's webhook on GitLab.")
	}
	return nil
}

func (a *app) deploymentsRedeploy(ctx context.Context, args []string) error {
	fs := a.flags("deployments redeploy", "wm deployments redeploy <deployment> [--commit <commit> | --files <folder>] [flags]", "Fetch a deployment's "+
		"branch as it is now, or a commit one of its runs shows (--commit; wm deployments runs), or use its files again, or send new ones "+
		"(--files), and build it. A build that fails leaves the live version running. Once built, it starts beside the live version, which "+
		"goes on answering until it does; one that does not answer is stopped, and the live one goes on.")
	commit := fs.String("commit", "", "fetch this `commit` again as it was, wherever its branch is now: one its runs show, or its first 7 characters or more")
	files := fs.String("files", "", "a `folder` to send in place of its last files")
	options, optionsSaid := folderFlags(fs)
	yes := fs.Bool("yes", false, "send the folder without being asked")
	fs.BoolVar(yes, "y", false, "send the folder without being asked")
	timeout, noWait := deployFlags(fs)
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which deployment"); err != nil {
		return err
	}
	if *files == "" && optionsSaid() {
		return usagef("--exclude and --no-gitignore go with --files")
	}
	commitSaid := false
	fs.Visit(func(f *flag.Flag) { commitSaid = commitSaid || f.Name == "commit" })
	if commitSaid && strings.TrimSpace(*commit) == "" {
		return usagef("--commit is a commit one of its runs shows, such as 4f2a9c1: leave it out for its branch as it is now")
	}
	if *files != "" && commitSaid {
		return usagef("give --commit or --files: not both")
	}
	if *files != "" {
		if err := api.FolderRefused(*files, a.getenv); err != nil {
			return usagef("%v", err)
		}
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	var d *api.Deployment
	filesIn := false
	if *files != "" {
		// (that it is there, and that Deploy is open, are said before a folder is packed or anything is said of it)
		if _, err := c.GetDeployment(ctx, id); err != nil {
			return err
		}
		packed, err := api.PackFolder(*files, options())
		if err != nil {
			return err
		}
		defer packed.Close()
		asking := !*yes && isTerminal(a.stdin)
		a.sayWhatGoes(*files, packed, asking)
		a.deployLeftOut = append([]string{}, packed.LeftOut...)
		if asking {
			ok, err := a.confirm("Send these files, and put them at its public address?")
			if err != nil {
				return err
			}
			if !ok {
				return errNothingDone
			}
		}
		if d, err = a.sendFolder(ctx, c, id, packed, *timeout); err != nil {
			return err
		}
		filesIn = true
	} else if d, err = c.RedeployCommit(ctx, id, strings.TrimSpace(*commit)); err != nil {
		return err
	}
	return a.endOfRun(ctx, c, d, *timeout, *noWait, filesIn)
}

func (a *app) deploymentsSet(ctx context.Context, args []string) error {
	fs := a.flags("deployments set", "wm deployments set <deployment> [flags]", "Change a deployment's settings. Its name, "+
		"--sleep-when-idle, --idle-after, --always-on, --auto-roll, --upload-limit and --watch change at once. Its branch, commands - --before-start "+
		"among them - port and health check timeout apply from its next run: "+
		"the live version stays as it is "+
		"until it is redeployed. --size starts a run at once that moves it to its new size while its live version serves on - a worker, "+
		"and an app with a disk, stop first - and it is charged at the new size by the second from then. "+
		"--previews=false deletes its previews. Only the person who deployed it can. With --stage, nothing changes "+
		"now: the changes wait until wm deployments apply deploys them, all in one run; --auto-roll and --idle-after never wait.")
	stage := fs.Bool("stage", false, "keep the changes to wait for wm deployments apply, rather than make them now")
	name := fs.String("name", "", "its name")
	branch := fs.String("branch", "", "the branch to build")
	build := fs.String("build", "", "what builds it")
	start := fs.String("start", "", "what starts it")
	beforeStart := fs.String("before-start", "", "a `command` run once before each new version starts, such as a migration, in place "+
		`of the one it has; "" for none`)
	port := fs.Int("port", 0, "the port it listens on; changing it changes its address")
	keepAwake := fs.Bool("always-on", false, "run all the time; --always-on=false lets it sleep once nobody has visited for 30 minutes")
	sleepIdle := fs.Bool("sleep-when-idle", false, "sleep once nobody has visited for 30 minutes, or --idle-after, and its app is quiet; the next visit wakes it")
	idleAfter := fs.Duration("idle-after", 0, idleAfterFlagWords+"; the time it has where it sleeps already")
	pushes := fs.Bool("push-deploys", false, "deploy each push to its branch; --push-deploys=false stops that")
	previews := fs.Bool("previews", false, "give each pull request into its branch a preview of its own (GitHub, Bitbucket)")
	previewSecrets := fs.Bool("previews-get-secrets", false, "give its previews its secrets: code in a pull request can read them")
	autoRoll := fs.Bool("auto-roll", false, "when its app crashes 3 times in 10 minutes, roll it back by itself to the version "+
		"before that ran well; --auto-roll=false stops that")
	schedule := fs.String("schedule", "", `a scheduled job's schedule: five fields as cron reads them, in UTC, such as "0 2 * * *"; "" runs it by hand alone`)
	timeLimit := fs.Duration("time-limit", 0, "a scheduled job's longest run, from 1m to 24h")
	healthTimeout := fs.String("health-timeout", "", "an app's health check timeout: the `seconds`, from 10 to 900, a new version has to "+
		"answer its health check with a 2xx or 3xx before it goes live; 0 or off for none, which takes any answer within two minutes")
	var reach listFlag
	fs.Var(&reach, "reach", deployReachFlagWords+"; at once, or as a deploy of it that goes ends")
	uploadLimit := fs.Int("upload-limit", 0, "the most a request to its address may carry, in MB, from 1 to 512: a larger one is "+
		"answered 413, and one that says its size never reaches its app; 0 turns that off, and any request up to 512 MB is passed on")
	var watch watchFlag
	fs.Var(&watch, "watch", "a `pattern` of the files a push must change to deploy it, from its folder: / starts from the repository's "+
		`top, ** is any folders, ! leaves files out; repeat for more, all in place of those it has; "" for every push`)
	size := fs.String("size", "", "its new size by its `ID` (wm sizes, under DEPLOY), such as standard-4x-1gb")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which deployment"); err != nil {
		return err
	}
	said := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { said[f.Name] = true })
	limit, err := jobLimitOf(said["time-limit"], *timeLimit)
	if err != nil {
		return err
	}
	checkFor, err := healthTimeoutOf(said["health-timeout"], *healthTimeout)
	if err != nil {
		return err
	}
	var change api.DeploymentChange
	if said["watch"] {
		patterns := append([]string{}, watch...)
		change.Watch = &patterns
	}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "name":
			change.Name = name
		case "branch":
			change.Branch = branch
		case "build":
			change.Build = build
		case "start":
			change.Start = start
		case "before-start":
			command := strings.TrimSpace(*beforeStart)
			change.BeforeStart = &command
		case "port":
			change.Port = port
		case "always-on":
			change.KeepAwake = keepAwake
		case "sleep-when-idle":
			awake := !*sleepIdle
			change.KeepAwake = &awake
		case "push-deploys":
			change.PushDeploys = pushes
		case "previews":
			change.Previews = previews
		case "previews-get-secrets":
			change.PreviewsGetSecrets = previewSecrets
		case "auto-roll":
			change.AutoRoll = autoRoll
		case "schedule":
			change.Schedule = schedule
		case "time-limit":
			change.TimeLimitS = &limit
		case "upload-limit":
			change.UploadLimitMB = uploadLimit
		case "health-timeout":
			change.HealthTimeoutS = api.Ptr(api.OffSeconds(checkFor))
		case "size":
			change.Plan = &api.DeploySizeChange{Size: strings.TrimSpace(*size)}
		}
	})
	if change.Reach, err = reachOf(said["reach"], reach); err != nil {
		return err
	}
	if said["always-on"] && said["sleep-when-idle"] && *keepAwake == *sleepIdle {
		return usagef("--sleep-when-idle and --always-on say opposite things: give one")
	}
	after, err := deployIdleAfterOf(said["idle-after"], *idleAfter, change.KeepAwake != nil && *change.KeepAwake)
	if err != nil {
		return err
	}
	if after > 0 {
		change.KeepAwake, change.IdleAfterS = api.Ptr(false), &after
	}
	if change == (api.DeploymentChange{}) {
		return usagef("say what to change: see wm deployments set -h")
	}
	if change.Port != nil && (*port < 1 || *port > 65535) {
		return usagef("a port is a number from 1 to 65535")
	}
	if change.UploadLimitMB != nil && (*uploadLimit < 0 || *uploadLimit > api.DeployUploadMost) {
		return usagef("--upload-limit is a whole number of MB from 1 to 512, or 0 for none but the 512 MB every request has")
	}
	if change.Plan != nil && change.Plan.Size == "" {
		return usagef("--size is a size by its ID, as wm sizes lists them under DEPLOY")
	}
	if *stage && change.AutoRoll != nil {
		return usagef("--auto-roll changes at once and never waits for wm deployments apply: set it without --stage")
	}
	if *stage && change.IdleAfterS != nil {
		return usagef("--idle-after changes at once and never waits for wm deployments apply: set it without --stage")
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	if *stage {
		return a.stageChange(ctx, c, id, api.DeployServiceChange{DeploymentChange: change})
	}
	d, err := c.UpdateDeployment(ctx, id, change)
	if err != nil {
		return err
	}
	return a.printDeployment(d)
}

// watchFlag gathers --watch, one pattern each time it is given - a comma is a pattern's own - and "" for none.
type watchFlag []string

func (w *watchFlag) String() string { return strings.Join(*w, ", ") }

func (w *watchFlag) Set(v string) error {
	if v = strings.TrimSpace(v); v != "" {
		*w = append(*w, v)
	}
	return nil
}

func (a *app) deploymentsRemove(ctx context.Context, args []string) error {
	fs := a.flags("deployments rm", "wm deployments rm [--yes] [--stage] <deployment>...", "Delete deployments and everything of "+
		"them: their files, their versions and every file on their disks. Their addresses answer nothing from then on. This cannot be "+
		"undone. With --stage, nothing is deleted now: they are deleted when wm deployments apply is run, and wm deployments discard "+
		"takes that back.")
	yes := fs.Bool("yes", false, "delete without being asked")
	fs.BoolVar(yes, "y", false, "delete without being asked")
	stage := fs.Bool("stage", false, "delete them when wm deployments apply is run, rather than now")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, -1, "which deployments"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(words))
	// (the name of each with a disk, which confirms its deletion to the API, as every file on its disk goes with it)
	named := map[string]string{}
	for _, word := range words {
		id, err := c.FindDeployment(ctx, word)
		if err != nil {
			return err
		}
		ids = append(ids, id)
		d, err := c.GetDeployment(ctx, id)
		if err != nil {
			return err
		}
		if d.Disk != nil {
			named[id] = d.Name
		}
	}
	if *stage {
		for _, id := range ids {
			d, err := c.GetDeployment(ctx, id)
			if err != nil {
				return err
			}
			project, err := deployProjectOf(d)
			if err != nil {
				return err
			}
			if _, err := c.StageDeployChange(ctx, project, id, api.DeployServiceChange{Remove: api.Ptr(true), Confirm: named[id]}); err != nil {
				return err
			}
			fmt.Fprintln(a.stdout, id)
		}
		return nil
	}
	if !*yes {
		ask := fmt.Sprintf("Delete %s with all its files and versions?", strings.Join(ids, ", "))
		if len(named) > 0 {
			ask = fmt.Sprintf("Delete %s with all its files, its versions and every file on its disk?", strings.Join(ids, ", "))
		}
		ok, err := a.confirm(ask)
		if err != nil {
			return err
		}
		if !ok {
			return errNothingDone
		}
	}
	for _, id := range ids {
		err := c.DeleteDeploymentNamed(ctx, id, named[id])
		var held *api.WaitingForApproval
		switch {
		case errors.As(err, &held):
			if err := a.printWaiting(held.Request); err != nil {
				return err
			}
			continue
		case err != nil:
			return err
		}
		fmt.Fprintln(a.stdout, id)
	}
	return nil
}

// deployProjectOf is the deploy project of a deployment, whose changes wait in its environment.
func deployProjectOf(d *api.Deployment) (string, error) {
	if d.DeployProject == nil || d.Environment == nil {
		return "", fmt.Errorf("%s is in no deploy project, so no change of it waits for Deploy", d.ID)
	}
	return *d.DeployProject, nil
}

// What --reach says.
const deployReachFlagWords = "what it can reach of the internet: everything (as when left out), nothing outside, or a `NAME` alone - " +
	"api.example.com, *.stripe.com for every name under it, or a public address or range for other ports than 80 and 443; " +
	"repeat for more, up to 245. Its builds still fetch their packages; an image, or code built from its Dockerfile, reaches everything for now"

// What wm says of one run from an image given a --reach of less than everything, in the API's words.
const deployReachImageWords = "A service run from an image reaches everything for now: what it can reach can be narrowed for code."

// What --reach asks a deployment to reach, `said` where it was given: everything, nothing, or the names given, one a flag or
// several with commas between - each checked by the API.
func reachOf(said bool, given listFlag) (*api.DeployReach, error) {
	switch {
	case !said:
		return nil, nil
	case len(given) == 0:
		return nil, usagef("--reach takes everything, nothing, or a name such as api.example.com")
	case len(given) == 1 && (given[0] == api.DeployReachEverything || given[0] == api.DeployReachNothing):
		return &api.DeployReach{To: given[0]}, nil
	}
	for _, n := range given {
		if n == api.DeployReachEverything || n == api.DeployReachNothing {
			return nil, usagef("--reach %s goes alone: give it once, with no names", n)
		}
	}
	return &api.DeployReach{To: api.DeployReachNames, Names: given}, nil
}

// What a deployment can reach, as wm says it: nothing outside, or only its names.
func reachWords(r api.DeployReach) string {
	switch n := len(r.Names); {
	case r.To == api.DeployReachNothing:
		return "nothing outside"
	case r.To != api.DeployReachNames || n == 0:
		return "everything"
	case n == 1:
		return "only " + r.Names[0]
	default:
		return "only " + strings.Join(r.Names[:n-1], ", ") + " and " + r.Names[n-1]
	}
}

// stageChange keeps a change of a deployment to wait for wm deployments apply, and prints its changes that wait.
func (a *app) stageChange(ctx context.Context, c *api.Client, id string, change api.DeployServiceChange) error {
	d, err := c.GetDeployment(ctx, id)
	if err != nil {
		return err
	}
	project, err := deployProjectOf(d)
	if err != nil {
		return err
	}
	list, err := c.StageDeployChange(ctx, project, id, change)
	if err != nil {
		return err
	}
	return a.printChanges(list, map[string]string{d.ID: d.Name})
}

// printChanges is a list of changes: a table of them, their ids, or their JSON. names: each deployment's name, by id.
func (a *app) printChanges(list []api.DeployChange, names map[string]string) error {
	switch {
	case a.json:
		if list == nil {
			list = []api.DeployChange{}
		}
		return a.printJSON(list)
	case a.quiet:
		for _, x := range list {
			fmt.Fprintln(a.stdout, x.ID)
		}
		return nil
	}
	if len(list) == 0 {
		a.say("Nothing waits for Deploy.")
		return nil
	}
	t := a.table("ID", "DEPLOYMENT", "CHANGE", "STATE", "BY")
	for _, x := range list {
		t.row(x.ID, or(names[x.Service], x.Service), x.Words, x.State, x.By.Name)
	}
	if err := t.flush(); err != nil {
		return err
	}
	for _, x := range list {
		if x.Failure != nil {
			a.say("%s waits again: its last deploy failed. %s", x.ID, *x.Failure)
		}
	}
	return nil
}

func (a *app) deploymentsChanges(ctx context.Context, args []string) error {
	fs := a.flags("deployments changes", "wm deployments changes <deployment>", "List the changes that wait for Deploy where a "+
		"deployment is - in its project and its environment - the oldest first. wm deployments set --stage and rm --stage make them, "+
		"wm deployments apply deploys them, and wm deployments discard lets one go.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which deployment"); err != nil {
		return err
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	d, err := c.GetDeployment(ctx, id)
	if err != nil {
		return err
	}
	project, err := deployProjectOf(d)
	if err != nil {
		return err
	}
	list, err := c.ListDeployChanges(ctx, project, *d.Environment)
	if err != nil {
		return err
	}
	// (the names of the project's deployments, where the table shows them)
	names := map[string]string{d.ID: d.Name}
	if !a.json && !a.quiet {
		if p, err := c.GetDeployProject(ctx, project); err == nil {
			for _, s := range p.Services {
				names[s.ID] = s.Name
			}
		}
	}
	return a.printChanges(list, names)
}

func (a *app) deploymentsApply(ctx context.Context, args []string) error {
	fs := a.flags("deployments apply", "wm deployments apply [--yes] <deployment> [flags]", "Deploy the changes that wait where a "+
		"deployment is - in its project and its environment. Each deployment with changes is deployed once, with all of them, its new "+
		"version starting beside the live one; one to be removed is deleted, with all its files and versions, once you say yes; one "+
		"added to the project is deployed for the first time - of files, it then waits for them (wm deployments redeploy --files). "+
		"Where a run fails, the live version stays as it was and its changes wait again.")
	timeout, noWait := deployFlags(fs)
	yes := fs.Bool("yes", false, "delete those to be removed without being asked")
	fs.BoolVar(yes, "y", false, "delete those to be removed without being asked")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which deployment"); err != nil {
		return err
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	d, err := c.GetDeployment(ctx, id)
	if err != nil {
		return err
	}
	project, err := deployProjectOf(d)
	if err != nil {
		return err
	}
	if !*yes {
		// (asked first, as wm deployments rm asks: a deletion cannot be undone)
		list, err := c.ListDeployChanges(ctx, project, *d.Environment)
		if err != nil {
			return err
		}
		var gone []string
		for _, x := range list {
			if x.Kind == "remove" && x.State == "waiting" {
				gone = append(gone, x.Service)
			}
		}
		if len(gone) > 0 {
			ok, err := a.confirm(fmt.Sprintf("Delete %s with all its files and versions?", strings.Join(gone, ", ")))
			if err != nil {
				return err
			}
			if !ok {
				return errNothingDone
			}
		}
	}
	done, err := c.DeployChanges(ctx, project, *d.Environment)
	if err != nil {
		return err
	}
	if *noWait {
		return a.printApplied(done)
	}
	deadline := time.Now().Add(*timeout)
	var failed error
	for _, one := range done.Services {
		a.say("%s: %s", one.Service, one.Words)
		if one.State != "deploying" {
			continue
		}
		now, err := c.GetDeployment(ctx, one.Service)
		if err != nil {
			return err
		}
		if now.State == api.DeployWaitingForFiles {
			// (a service of files added to the project: its first run begun, and waiting for them, which nobody here sends)
			a.say("%s waits for its files: wm deployments redeploy %s --files <folder>", now.Name, now.ID)
			continue
		}
		if err := a.endOfRun(ctx, c, now, time.Until(deadline), false, false); err != nil {
			var exit *exitError
			if !errors.As(err, &exit) {
				return err
			}
			failed = err
		}
	}
	return failed
}

// printApplied is what Deploy did with each deployment's changes: a table, the runs begun, or its JSON.
func (a *app) printApplied(done *api.DeployChangesDeploy) error {
	switch {
	case a.json:
		return a.printJSON(done)
	case a.quiet:
		for _, one := range done.Services {
			if one.Run != nil {
				fmt.Fprintln(a.stdout, *one.Run)
			}
		}
		return nil
	}
	t := a.table("DEPLOYMENT", "STATE", "RUN", "WHAT")
	for _, one := range done.Services {
		t.row(one.Service, one.State, text(one.Run), one.Words)
	}
	return t.flush()
}

func (a *app) deploymentsDiscard(ctx context.Context, args []string) error {
	fs := a.flags("deployments discard", "wm deployments discard <deployment> <change>...", "Discard changes that wait for Deploy "+
		"where a deployment is, by id (chg_...), as wm deployments changes lists them. One being deployed is not discarded. Discarding "+
		"the change that adds a service deletes it.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, -1, "which deployment, and which changes"); err != nil {
		return err
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	d, err := c.GetDeployment(ctx, id)
	if err != nil {
		return err
	}
	project, err := deployProjectOf(d)
	if err != nil {
		return err
	}
	for _, change := range words[1:] {
		if err := c.DiscardDeployChange(ctx, project, change); err != nil {
			return err
		}
		fmt.Fprintln(a.stdout, change)
	}
	return nil
}

func (a *app) deploymentsInstances(ctx context.Context, args []string) error {
	fs := a.flags("deployments instances", "wm deployments instances <deployment> add|remove [flags]", "Add an instance of a "+
		"deployment - another copy of its live version at its address, built from the same commit with the same variables and secrets - "+
		"or take the newest away. It applies at once, without apply. Requests are shared among the instances that answer, and one that "+
		"stops answering is passed over. Each instance is charged as the first is. A deployment runs at most 10, and sleeps only while it "+
		"runs one.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which deployment, then add or remove"); err != nil {
		return err
	}
	if words[1] != "add" && words[1] != "remove" {
		return usagef("add or remove: %q is neither", words[1])
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	d, err := c.GetDeployment(ctx, id)
	if err != nil {
		return err
	}
	project, err := deployProjectOf(d)
	if err != nil {
		return err
	}
	if words[1] == "add" {
		d, err = c.AddDeployInstance(ctx, project, id)
	} else {
		d, err = c.RemoveDeployInstance(ctx, project, id)
	}
	if err != nil {
		return err
	}
	if a.json {
		return a.printJSON(d)
	}
	if words[1] == "add" {
		a.say("An instance was added: it takes requests once it answers.")
	}
	fmt.Fprintf(a.stdout, "%s: %s answering\n", d.Name, plural(d.Instances, "instance"))
	return nil
}

// wm deployments disk <deployment> shows a deployment's disk and how much is on it; with --path or --size-gb it adds one or
// changes it, and with --remove it deletes it with every file on it - asked first, and confirmed to the API by its name.
func (a *app) deploymentsDisk(ctx context.Context, args []string) error {
	fs := a.flags("deployments disk", "wm deployments disk <deployment> [--add] [--path <path>] [--size-gb <n>] [--remove [--yes]]",
		"Show a deployment's disk - a folder its code finds at its path and in $DATA_DIR, kept through every deploy, rollback, restart "+
			"and crash - and how much is on it. --add, --path or --size-gb adds one (at /data, of 5 GB, but for what they say) or changes "+
			"it, at once - while its app is paused, as it next starts. Its size comes out of the deployment's own space. A deployment "+
			"with a disk runs one instance, and starts each "+
			"new version in place of the live one. A preview gets an empty disk of its own. --remove deletes it with every file on it.")
	add := fs.Bool("add", false, "add one at /data, of 5 GB, but for what --path and --size-gb say")
	path := fs.String("path", "", "where its code finds it, as /data")
	size := fs.Int("size-gb", 0, "its size in GB, 1 to 10")
	remove := fs.Bool("remove", false, "delete it, with every file on it")
	yes := fs.Bool("yes", false, "remove it without being asked")
	fs.BoolVar(yes, "y", false, "remove it without being asked")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which deployment"); err != nil {
		return err
	}
	// (what is said is sent, even empty: a size of 0, or no path, is the API's to refuse, in its words)
	said := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { said[f.Name] = true })
	changing := *add || said["path"] || said["size-gb"]
	if changing && *remove {
		return usagef("--remove is given alone")
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	d, err := c.GetDeployment(ctx, id)
	if err != nil {
		return err
	}
	project, err := deployProjectOf(d)
	if err != nil {
		return err
	}
	var held *api.WaitingForApproval
	switch {
	case *remove:
		if !*yes {
			ok, err := a.confirm(fmt.Sprintf("Delete the disk of %s with every file on it?", d.Name))
			if err != nil {
				return err
			}
			if !ok {
				return errNothingDone
			}
		}
		k, err := c.RemoveDeployDisk(ctx, project, id, d.Name)
		if errors.As(err, &held) {
			return a.printWaiting(held.Request)
		}
		if err != nil {
			return err
		}
		if a.json {
			return a.printJSON(k)
		}
		if !k.Applied {
			a.say("Its disk was removed. Its files are deleted when its app next starts.")
			return nil
		}
		a.say("Its disk was removed, with every file on it.")
		return nil
	case changing:
		change := api.DeployDiskChange{}
		if said["path"] {
			change.Path = path
		}
		if said["size-gb"] {
			change.SizeGB = size
		}
		k, err := c.PutDeployDisk(ctx, project, id, change)
		if errors.As(err, &held) {
			return a.printWaiting(held.Request)
		}
		if err != nil {
			return err
		}
		if a.json {
			return a.printJSON(k)
		}
		fmt.Fprintln(a.stdout, diskWords(*k))
		return nil
	}
	k, err := c.GetDeployDisk(ctx, project, id)
	if err != nil {
		return err
	}
	if a.json {
		return a.printJSON(k)
	}
	fmt.Fprintln(a.stdout, diskWords(*k))
	return nil
}

// A deployment's disk in words: where its code finds it, and how much of its size is used - not known before it was measured.
func diskWords(k api.DeployDisk) string {
	words := k.Path + ": " + strconv.Itoa(k.SizeGB) + " GB, nothing measured yet"
	if k.UsedBytes != nil {
		used := sizeWords(*k.UsedBytes)
		if *k.UsedBytes >= 1000*1000*1000 {
			used = strconv.FormatFloat(float64(*k.UsedBytes)/(1000*1000*1000), 'f', 1, 64) + " GB"
		}
		words = k.Path + ": " + used + " used of " + strconv.Itoa(k.SizeGB) + " GB"
		if k.Full {
			words += ", past its size"
		}
	}
	if !k.Applied {
		words += ". Applies when its app next starts"
	}
	return words
}

func (a *app) deploymentsScale(ctx context.Context, args []string) error {
	fs := a.flags("deployments scale", "wm deployments scale <deployment> [--min N] [--max N] [--budget AMOUNT]", "Show how a "+
		"deployment scales by itself; with flags, set it first. It applies at once, without apply. Between its fewest instances (--min) "+
		"and its most (--max) - up to 3 extra instances, the most for now - it adds instances by itself when it is busy, as many at once "+
		"as carry it - 16 requests or more on their way to each over the last 10 seconds, looked at every 2 seconds, or its instances' "+
		"average CPU at 70% or more in each of the last 2 whole minutes - and gives back what it no longer needs when it is quiet for 5 "+
		"minutes. With its project's autoscaling switch on, it runs from --min up to --max once you have set its scaling here, or up to "+
		"100 instances if you never have, as busy as it is. --budget is "+
		"what the instances added when it is busy may come to in a calendar month (UTC), at its size's hourly price, by the second: once they "+
		"would pass it, those it added stop, and none is added until the next month or a higher budget. A deployment that pauses when "+
		"idle scales the same way: it sleeps only while it runs one instance, and may sleep again once it is back at one. A worker or "+
		"a scheduled job runs as one, and so does a deployment with a disk. Only the person who deployed it sets it.")
	least := fs.Int("min", 0, "the fewest instances it runs, from 1")
	most := fs.Int("max", 0, "the most instances it runs: from --min to 3 more, and 10 at most")
	budget := fs.String("budget", "", "what the instances added when it is busy may come to in a month, in the account's currency: 5 to "+
		"200, such as 20")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which deployment"); err != nil {
		return err
	}
	var change api.DeployScalingChange
	var bad error
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "min", "max":
			n := *least
			if f.Name == "max" {
				n = *most
			}
			if n < 1 {
				bad = usagef("--%s is a number of instances, from 1", f.Name)
			}
			if f.Name == "min" {
				change.Min = &n
			} else {
				change.Max = &n
			}
		case "budget":
			v := strings.TrimLeft(strings.TrimSpace(*budget), "$£€")
			n, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", ""), 64)
			if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 5 || n > 200 {
				bad = usagef("a budget is an amount from 5 to 200 in the account's currency, such as 20")
			}
			n = math.Round(n*100) / 100
			change.Budget = &n
		}
	})
	if bad != nil {
		return bad
	}
	if change.Min != nil && change.Max != nil && *change.Min > *change.Max {
		return usagef("--min is more than --max: the fewest instances can be no more than the most")
	}
	if change.Min != nil && change.Max != nil && *change.Max > *change.Min+3 {
		return usagef("--max is at most 3 more than --min: up to 3 extra instances is the most for now")
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	d, err := c.GetDeployment(ctx, id)
	if err != nil {
		return err
	}
	if change != (api.DeployScalingChange{}) {
		if d.DeployProject == nil {
			return fmt.Errorf("%s is in no deploy project, so it runs as one instance", d.Name)
		}
		if d, err = c.SetDeployScaling(ctx, *d.DeployProject, id, change); err != nil {
			return err
		}
	}
	switch {
	case a.json:
		return a.printJSON(d)
	case a.quiet:
		fmt.Fprintln(a.stdout, d.ID)
		return nil
	}
	s := d.Scaling
	if s == nil {
		why := "is in no deploy project, so it runs as one instance"
		switch d.RunsAs {
		case api.DeployRunsWorker:
			why = "is a worker, which runs as one instance"
		case api.DeployRunsJob:
			why = "is a scheduled job, which runs as one instance"
		}
		fmt.Fprintf(a.stdout, "%s %s.\n", d.Name, why)
		return nil
	}
	fmt.Fprintf(a.stdout, "%s: %s\n", d.Name, scalingWords(s))
	if s.Words != "" {
		fmt.Fprintln(a.stdout, cell(s.Words))
	}
	return nil
}

func (a *app) deploymentsAutoscaling(ctx context.Context, args []string) error {
	fs := a.flags("deployments autoscaling", "wm deployments autoscaling <project> [on | off] [--code CODE]", "Show a deploy project's "+
		"autoscaling switch: whether it is on, what it does to each of its services, and what they cost. on turns it on, once you give the "+
		"code we e-mail you: each of its web services then gets more instances when busy, within seconds, and fewer when quiet, up to "+
		"100 - or up to its --max, where you set its scaling with wm deployments scale - each charged by the second while it runs, at "+
		"its size's price - and one is added only while your credit covers an hour of "+
		"it. A worker, a scheduled job and a service with a disk stay at one. off turns it off at once, and gives back what it added. "+
		"Only the person who deployed it turns it.")
	code := fs.String("code", "", "the code we e-mailed you, to turn it on: asked for at a terminal when not given")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 2, "which project"); err != nil {
		return err
	}
	on := false
	if len(words) == 2 {
		switch words[1] {
		case "on":
			on = true
		case "off":
		default:
			return usagef("say on or off: wm deployments autoscaling %s on", words[0])
		}
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	id, err := c.FindDeployProject(ctx, words[0])
	if err != nil {
		return err
	}
	var v *api.DeployAutoscaling
	if len(words) == 1 {
		v, err = c.DeployAutoscaling(ctx, id)
	} else {
		given := strings.TrimSpace(*code)
		v, err = c.SetDeployAutoscaling(ctx, id, on, given)
		var refused *api.Error
		if on && given == "" && errors.As(err, &refused) && refused.Code == api.CodeConfirmRequired && refused.Confirm != nil {
			// (on takes the code we e-mail its person: asked for at a terminal - and asked again while it is typed wrong and has
			// tries left)
			if err = a.sendCode(ctx, c, *refused.Confirm); err != nil {
				return err
			}
			for {
				if given, err = a.typedCode(); err != nil {
					return err
				}
				v, err = c.SetDeployAutoscaling(ctx, id, on, given)
				if !errors.As(err, &refused) || refused.Code != api.CodeConfirmWrong || strings.Contains(refused.Detail, "spent") {
					break
				}
				fmt.Fprintf(a.stderr, "wm: %s\n", refused.Detail)
			}
		}
	}
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(v)
	case a.quiet:
		fmt.Fprintln(a.stdout, map[bool]string{true: "on", false: "off"}[v.On])
		return nil
	}
	state := "off"
	if v.On {
		state = "on"
	}
	fmt.Fprintf(a.stdout, "Autoscaling is %s.\n", state)
	if v.Words != "" {
		fmt.Fprintln(a.stdout, cell(v.Words))
	}
	for _, s := range v.Services {
		if !s.Scales {
			fmt.Fprintf(a.stdout, "  %s: stays at one (%s)\n", cell(s.Name), cell(s.Stays))
			continue
		}
		size := ""
		if s.Size != "" {
			size = " · " + cell(s.Size)
		}
		fmt.Fprintf(a.stdout, "  %s%s: %s an hour each\n", cell(s.Name), size, moneyIn(s.Hour, v.Currency))
	}
	// (how many each only where each service that scales runs up to the same - its own most, or the switch's where the answer
	// gives none - else the hour alone, as the dashboard's card says it)
	var ceilings []int
	for _, s := range v.Services {
		if s.Scales {
			n := s.Most
			if n == 0 {
				n = v.Most
			}
			ceilings = append(ceilings, n)
		}
	}
	if len(ceilings) > 0 {
		most := "At most " + moneyIn(v.HourMost, v.Currency) + " an hour."
		if slices.Min(ceilings) == slices.Max(ceilings) {
			most = fmt.Sprintf("At most %d each: %s an hour.", ceilings[0], moneyIn(v.HourMost, v.Currency))
		}
		fmt.Fprintln(a.stdout, "By the second, only while an instance runs. "+most)
	}
	return nil
}

// scalingWords is how a deployment scales, as a line says it: "from 1 to 4 instances; those it adds when busy stop at $20 a
// month ($3.12 so far)", in the account's currency - its budget stops only the instances it added itself.
func scalingWords(s *api.DeployScaling) string {
	instances := "from " + strconv.Itoa(s.Min) + " to " + plural(s.Max, "instance")
	if s.Min == s.Max {
		instances = plural(s.Min, "instance")
	}
	budget := moneyIn(s.Budget, s.Currency)
	if s.Budget == math.Trunc(s.Budget) {
		budget = fmt.Sprintf("%s%.0f", symbolOf(s.Currency), s.Budget)
	}
	return fmt.Sprintf("%s; those it adds when busy stop at %s a month (%s so far)", instances, budget, moneyIn(s.Spent, s.Currency))
}

// wm deployments shell <deployment> opens a shell inside one of a deployment's running instances - in its app's folder, as its app
// runs, with its variables and secrets - over the API's terminal stream, as wm ssh does in a machine; with `-- <command>`, it runs one
// command there instead. A deployment asleep is woken for it; a scheduled job has one only while one of its runs goes.
func (a *app) deploymentsShell(ctx context.Context, args []string) error {
	fs := a.flags("deployments shell", "wm deployments shell <deployment> [flags] [-- <command> [args...]]", "Open a shell inside a "+
		"deployment: in its app's folder, as its app runs, with its variables and secrets. Or run one command there. What you change "+
		"there lasts until its next deploy. A scheduled job has one only while a run goes (wm deployments run). The local terminal is "+
		"put into raw mode and follows window changes; wm exits with the command's exit code.")
	instance := fs.Int("instance", 1, "which of its instances, by its `number`")
	termKind := fs.String("term", "", "the terminal's kind (TERM); the local $TERM when left out")
	word, command, err := parseHeadOf(fs, args, "deployment")
	if err != nil {
		return err
	}
	if *instance < 1 {
		return usagef("--instance is the number of one of its instances, 1 for its first")
	}
	c, id, err := a.deployment(ctx, word)
	if err != nil {
		return err
	}
	d, err := c.GetDeployment(ctx, id)
	if err != nil {
		return err
	}
	if d.DeployProject == nil {
		return fmt.Errorf("%s has no shell yet: deploy it again, then open it", d.Name)
	}
	opts := api.ServiceTerminalOptions{Instance: *instance, Command: command, Term: or(*termKind, a.getenv("TERM"))}
	return a.onTerminal(ctx, func(cols, rows int) (*api.Terminal, error) {
		opts.Cols, opts.Rows = cols, rows
		return c.OpenServiceTerminal(ctx, *d.DeployProject, id, opts)
	})
}

func (a *app) deploymentsTemplates(ctx context.Context, args []string) error {
	fs := a.flags("deployments templates", "wm deployments templates", "List the apps a deployment can start from, in the order to show "+
		"them: wm deploy --template <id> deploys one. One of several services is made as a project: wm deployments projects new <name> "+
		"--template <id>. Those that open later say why.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 0, 0, ""); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	list, err := c.DeployTemplates(ctx)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		if list == nil {
			list = []api.DeployTemplate{}
		}
		return a.printJSON(list)
	case a.quiet:
		for _, t := range list {
			fmt.Fprintln(a.stdout, t.ID)
		}
		return nil
	}
	tbl := a.table("ID", "NAME", "CATEGORY", "AVAILABLE")
	for _, t := range list {
		now := "yes"
		switch {
		case !t.Available:
			now = "opens later"
			if why := text(t.OpensLater); why != "" {
				now += ": " + strings.ToLower(why[:1]) + why[1:]
			}
		case len(t.Services) > 0:
			// (a project of several services, each named)
			names := make([]string, 0, len(t.Services))
			for _, s := range t.Services {
				names = append(names, s.Name)
			}
			now = "yes, as a project of " + wordsAnd(names)
		}
		tbl.row(t.ID, t.Name, t.Category, now)
	}
	return tbl.flush()
}

// What each of Deploy's rules for agents covers, and its values, in plain words.
var deployRuleWords = map[string]string{
	api.DeployRulePreview:  "a preview: its changes, redeploys, files, webhook token and domains, and deleting it",
	api.DeployRuleProd:     "a service: a change or its variables, at once or waiting for Deploy, a redeploy or restart, its files, webhook token and domains, project settings, Deploy pressed",
	api.DeployRuleRollback: "rolling a service back to an earlier version",
	api.DeployRuleScale:    "setting how a service scales: its fewest and most instances, and its budget",
	api.DeployRuleLimit:    "raising a limit: a higher budget for scaling, or a higher fewest",
	api.DeployRuleServices: "a new service, project or copy of an environment, or a service's removal waiting for Deploy",
	api.DeployRuleDelete:   "deleting for good: a service, its disk, an environment with its services, or a project whole",
	api.DeployRuleTerminal: "opening a terminal inside a service: Alone or Never alone",
}

var agentsWords = map[string]string{api.AgentsAlone: "Alone", api.AgentsAsk: "Ask me", api.AgentsNever: "Never"}

func (a *app) deploymentsRules(ctx context.Context, args []string) error {
	fs := a.flags("deployments rules", "wm deployments rules", "What agents may do on Deploy by themselves in this account, a rule for "+
		"each kind of call. Alone: the call is made. Ask me: nothing is done until a person approves it, signed in to the dashboard, "+
		"within a day. Never: it is refused. An agent's call is one made through the hosted MCP server (api.wheelmachine.ai/mcp), signed "+
		"in or with a key given to it, or one wm-mcp makes; a key used as wm and the libraries use one acts as its person and meets no "+
		"rule. Set them signed in to the dashboard.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 0, 0, ""); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	r, err := c.GetDeployRules(ctx)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(r)
	case a.quiet:
		for _, name := range api.DeployRuleNames {
			fmt.Fprintln(a.stdout, name, r.Rules.Of(name))
		}
		return nil
	}
	t := a.table("RULE", "AGENTS", "COVERS")
	for _, name := range api.DeployRuleNames {
		value := r.Rules.Of(name)
		t.row(name, or(agentsWords[value], value), deployRuleWords[name])
	}
	if err := t.flush(); err != nil {
		return err
	}
	a.say("Set them signed in to the dashboard. A call that asks first waits for approval: wm requests --deploy.")
	return nil
}

func (a *app) deploymentsRepos(ctx context.Context, args []string) error {
	fs := a.flags("deployments repos", "wm deployments repos [flags]", "List the repositories you may deploy into a team, the most "+
		"recently pushed to first. SHARED says the team has it already; if not, deploying it gives it to the team to read first.")
	project := fs.String("project", "", "the team; your first when left out")
	connection := fs.String("connection", "", "one connection's alone (code_...)")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 0, 0, ""); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	id := ""
	if *project != "" {
		if id, err = c.FindProject(ctx, *project); err != nil {
			return err
		}
	}
	list, err := c.DeployRepos(ctx, id, *connection)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		if list == nil {
			list = []api.DeployRepo{}
		}
		return a.printJSON(list)
	case a.quiet:
		for _, r := range list {
			fmt.Fprintln(a.stdout, r.Repo)
		}
		return nil
	}
	t := a.table("REPOSITORY", "PROVIDER", "CONNECTION", "SHARED")
	for _, r := range list {
		shared := "no"
		if r.Shared {
			shared = "yes"
		}
		t.row(r.Repo, r.Provider, r.Connection, shared)
	}
	return t.flush()
}

// A job's time limit as the API takes it, in seconds, from a flag's duration: 0 where it was not given.
func jobLimitOf(said bool, d time.Duration) (int, error) {
	if !said {
		return 0, nil
	}
	if d < time.Minute || d > 24*time.Hour || d%time.Second != 0 {
		return 0, usagef("--time-limit is from 1m to 24h, such as 30m or 2h")
	}
	return int(d / time.Second), nil
}

// A health check timeout as --health-timeout says it: whole seconds from 10 to 900, or 0 or off for none (0).
func healthTimeoutOf(said bool, given string) (int, error) {
	given = strings.TrimSpace(given)
	if !said || given == "0" || strings.EqualFold(given, "off") {
		return 0, nil
	}
	n, err := strconv.Atoi(given)
	if err != nil || n < 10 || n > 900 {
		return 0, usagef("--health-timeout is a number of seconds from 10 to 900, such as 300; 0 or off for none")
	}
	return n, nil
}

// ...in words: 45 s, 5 min, 1 min 30 s.
func healthTimeoutWords(seconds int) string {
	m, s := seconds/60, seconds%60
	switch {
	case m == 0:
		return strconv.Itoa(s) + " s"
	case s == 0:
		return strconv.Itoa(m) + " min"
	}
	return strconv.Itoa(m) + " min " + strconv.Itoa(s) + " s"
}

// A job's schedule in words: the page's own for the three it offers, else the fields as they are, in UTC; or by hand.
func scheduleWords(s *string) string {
	switch text(s) {
	case "":
		return "by hand"
	case "0 * * * *":
		return "every hour, at :00"
	case "0 2 * * *":
		return "every day at 02:00 UTC"
	case "0 9 * * 1":
		return "every Monday at 09:00 UTC"
	}
	return *s + " (UTC)"
}

// A time limit in words: 45 min, 1 h, 1 h 30 min, 24 h.
func limitWords(seconds int) string {
	d := time.Duration(seconds) * time.Second
	h, m := int(d/time.Hour), int(d%time.Hour/time.Minute)
	switch {
	case h == 0:
		return strconv.Itoa(m) + " min"
	case m == 0:
		return strconv.Itoa(h) + " h"
	}
	return strconv.Itoa(h) + " h " + strconv.Itoa(m) + " min"
}

// How long a run took, to the second, or to the tenth under ten seconds.
func tookWords(ms int64) string {
	d := time.Duration(ms) * time.Millisecond
	if d < 10*time.Second {
		return d.Round(100 * time.Millisecond).String()
	}
	return d.Round(time.Second).String()
}

// A job's run in a line: "succeeded 2h ago, in 14s (exit 0)", "running for 3s", "skipped 1d ago: ...".
func jobRunWords(r api.DeployJobRun, now time.Time) string {
	at := r.CreatedAt
	if r.StartedAt != nil {
		at = *r.StartedAt
	}
	switch r.State {
	case api.DeployJobStarting:
		return "starting"
	case api.DeployJobRunning:
		return "running for " + max(now.Sub(at), 0).Round(time.Second).String()
	}
	out := r.State + " " + age(at, now)
	if r.TookMS != nil {
		out += ", in " + tookWords(*r.TookMS)
	}
	if r.ExitCode != nil {
		out += " (exit " + strconv.Itoa(*r.ExitCode) + ")"
	}
	if r.Words != nil {
		out += ": " + *r.Words
	}
	return out
}

func (a *app) deploymentsRunJob(ctx context.Context, args []string) error {
	fs := a.flags("deployments run", "wm deployments run <deployment> [flags]", "Run a scheduled job now, once, its live version's start "+
		"command, whatever its schedule says, and follow it to its end: how it ended and the end of what it printed. One run goes at a "+
		"time, and a run still going at its time limit is stopped. Only the person who deployed it can.")
	timeout, noWait := deployFlags(fs)
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which scheduled job"); err != nil {
		return err
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	d, err := c.GetDeployment(ctx, id)
	if err != nil {
		return err
	}
	project, err := deployProjectOf(d)
	if err != nil {
		return err
	}
	run, err := c.RunDeployJob(ctx, project, id)
	if err != nil {
		return err
	}
	a.say("Running %s: %s", d.Name, run.ID)
	deadline := time.Now().Add(*timeout)
	for !*noWait && (run.State == api.DeployJobStarting || run.State == api.DeployJobRunning) {
		if !time.Now().Before(deadline) {
			_ = a.printJobRun(*run)
			return fmt.Errorf("it is still running after %s: wm deployments job-runs %s says how it goes", *timeout, d.Name)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(deployPollEvery):
		}
		runs, err := c.DeployJobRuns(ctx, project, id)
		if err != nil {
			return err
		}
		for _, r := range runs {
			if r.ID == run.ID {
				run = &r
				break
			}
		}
	}
	if err := a.printJobRun(*run); err != nil {
		return err
	}
	if run.State == api.DeployJobFailed || run.State == api.DeployJobStopped || run.State == api.DeployJobSkipped {
		return &exitError{code: 1}
	}
	return nil
}

// printJobRun is one run of a scheduled job: its fields and the end of what it printed, its id, or its JSON.
func (a *app) printJobRun(r api.DeployJobRun) error {
	switch {
	case a.json:
		return a.printJSON(r)
	case a.quiet:
		fmt.Fprintln(a.stdout, r.ID)
		return nil
	}
	out := a.detail()
	out.line("ID", r.ID)
	out.line("Run", jobRunWords(r, a.now()))
	if err := out.flush(); err != nil {
		return err
	}
	if r.Tail != nil && *r.Tail != "" {
		fmt.Fprintln(a.stdout, clean(strings.TrimRight(*r.Tail, "\n")))
	}
	return nil
}

func (a *app) deploymentsJobRuns(ctx context.Context, args []string) error {
	fs := a.flags("deployments job-runs", "wm deployments job-runs <deployment>", "List a scheduled job's last runs, newest first: why each "+
		"ran - its schedule, or who ran it by hand - when it began, how long it took and how it ended.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which scheduled job"); err != nil {
		return err
	}
	c, id, err := a.deployment(ctx, words[0])
	if err != nil {
		return err
	}
	d, err := c.GetDeployment(ctx, id)
	if err != nil {
		return err
	}
	project, err := deployProjectOf(d)
	if err != nil {
		return err
	}
	runs, err := c.DeployJobRuns(ctx, project, id)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		if runs == nil {
			runs = []api.DeployJobRun{}
		}
		return a.printJSON(runs)
	case a.quiet:
		for _, r := range runs {
			fmt.Fprintln(a.stdout, r.ID)
		}
		return nil
	}
	now := a.now()
	t := a.table("ID", "WHY", "BY", "STATE", "AGE", "TOOK", "EXIT", "SAID")
	for _, r := range runs {
		why, by, took, exit := "schedule", "", "", ""
		if r.Why == "hand" {
			why = "by hand"
		}
		if r.By != nil {
			by = r.By.Name
		}
		if r.TookMS != nil {
			took = tookWords(*r.TookMS)
		}
		if r.ExitCode != nil {
			exit = strconv.Itoa(*r.ExitCode)
		}
		t.row(r.ID, why, by, r.State, age(r.CreatedAt, now), took, exit, text(r.Words))
	}
	return t.flush()
}
