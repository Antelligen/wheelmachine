package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

// Deploy's projects: each app you deploy is a project, its deployments its services - more of them added with wm deploy
// --into, or made at once from a template of several. One made empty stays until it is deleted; deleting one deletes every
// deployment in it. They are under wm deployments, beside its domains, rather than
// under wm deploy, whose first word is what to deploy: wm deploy projects would deploy a folder called projects. A project's
// own settings are its protection from floods of requests - under attack among it - and whether pushes deploy it and pull
// requests get previews, for each of its deployments; and its alerts, e-mailed to people of the account, each on or off.

const deployProjectsHelp = `Usage: wm deployments projects <command> [arguments] [flags]

  ls                  your deploy projects, newest first: each app, how it stands and its address
  new <name>          make a project, reached at <name>.run.wheelmachine.ai where that is free: empty, with a template's
                      services (--template), or of blocks (--frontend, --backend, --worker, --job)
  name <name>         whether a name is free for a new project
  get <project>       its settings: protection, what was slowed today, pushes and previews
  set <project>       change its settings, at once
  alerts <project>    its alerts and who gets them by e-mail; with flags, set them
  github <project>    put it on GitHub (opens later): a repository made for it, a folder for each service, a push
                      deploying it
  rm <project>...     delete projects and every deployment in them

A project is named by its id (dpj_...) or its name; get, set and alerts also take a deployment of it, by its id or its name.
Run wm deployments projects <command> -h for a command's flags.
`

var deployProjectCommands = map[string]subcommand{
	"ls":     (*app).deployProjectsList,
	"new":    (*app).deployProjectsNew,
	"name":   (*app).deployProjectsName,
	"get":    (*app).deployProjectsGet,
	"set":    (*app).deployProjectsSet,
	"alerts": (*app).deployProjectsAlerts,
	"github": (*app).deployProjectsGitHub,
	"rm":     (*app).deployProjectsRemove,
}

func (a *app) deploymentsProjects(ctx context.Context, args []string) error {
	return a.group(ctx, "deployments projects", deployProjectsHelp, deployProjectCommands, args)
}

func (a *app) deployProjectsList(ctx context.Context, args []string) error {
	fs := a.flags("deployments projects ls", "wm deployments projects ls", "List your deploy projects, newest first: how each "+
		"stands, its address and what it came to this month.")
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
	list, err := c.ListDeployProjects(ctx)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		if list == nil {
			list = []api.DeployProject{}
		}
		return a.printJSON(list)
	case a.quiet:
		for _, p := range list {
			fmt.Fprintln(a.stdout, p.ID)
		}
		return nil
	}
	now := a.now()
	t := a.table("ID", "NAME", "STATE", "ADDRESS", "THIS MONTH", "AGE")
	for _, p := range list {
		state := text(p.State)
		if p.State == nil {
			state = "empty"
		}
		t.row(p.ID, p.Name, state, text(p.Address), money(p.MonthUSD), age(p.CreatedAt, now))
	}
	return t.flush()
}

func (a *app) deployProjectsNew(ctx context.Context, args []string) error {
	fs := a.flags("deployments projects new", "wm deployments projects new <name> [--template <id> | --frontend <template|empty> "+
		"--backend <template|empty> --worker <template|empty> --job <template|empty>] [--place <place>] [--project <team>] [flags]",
		"Make a project, reached at https://<name>.run.wheelmachine.ai where that name is free, else at the name with four letters or "+
			"digits after it. Empty, it answers nothing until something is deployed there (wm deploy --into <name>). From a template, "+
			"each of its services is deployed at once, wired to the others, and wm waits until each is live, or says why it is not. Of "+
			"blocks, one of each kind, each from a template or empty: those from a template are deployed so, each wired to the others by "+
			"their addresses (API_URL, WEB_ORIGIN), and an empty one waits for its code, which wm deployments redeploy --files sends. It "+
			"stays until you delete it. A name is small letters, digits and single dashes, at most 40.")
	template := fs.String("template", "", "make it with a template's services, by its id, such as next-go-api (wm deployments templates)")
	kinds := map[string]*string{
		api.DeployBlockFrontend: fs.String("frontend", "", "a frontend block, an app people visit: a template's `id` such as nextjs, or empty for one that waits for its code"),
		api.DeployBlockBackend:  fs.String("backend", "", "a backend block, an app the others call: a template's `id` such as fastapi, or empty"),
		api.DeployBlockWorker:   fs.String("worker", "", "a worker block, always running: a template's `id` such as worker, or empty"),
		api.DeployBlockJob:      fs.String("job", "", "a scheduled job block: a template's `id` such as job, or empty"),
		api.DeployBlockDatabase: fs.String("database", "", "a database block (opens later)"),
	}
	var instances listFlag
	fs.Var(&instances, "instances", "how many instances a block from a template runs, as `backend=3`; repeat for more (one when left out)")
	place := fs.String("place", "", "where its deployments run, as wm regions lists the places; wherever there is room when left out")
	project := fs.String("project", "", "the `team` it is in; your first when left out")
	timeout, noWait := deployFlags(fs)
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "its name"); err != nil {
		return err
	}
	said := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { said[f.Name] = true })
	blocks, err := deployBlocksAsked(said, kinds, instances)
	if err != nil {
		return err
	}
	if (said["timeout"] || said["no-wait"]) && *template == "" && len(blocks) == 0 {
		return usagef("--timeout and --no-wait go with --template or blocks: an empty project has nothing to wait for")
	}
	if *template != "" && len(blocks) > 0 {
		return usagef("give --template or blocks, not both")
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	team := ""
	if *project != "" {
		if team, err = c.FindProject(ctx, *project); err != nil {
			return err
		}
	}
	p, err := c.CreateDeployProject(ctx, api.DeployProjectCreate{Name: words[0], Place: *place, Project: team, Template: *template, Blocks: blocks})
	if err != nil {
		return err
	}
	if len(p.Services) > 0 {
		// (told at once and whatever was asked: from here on there is a project, and the next try must not make another)
		a.tell("Made %s: %s", p.Name, p.ID)
		if !*noWait {
			return a.followServices(ctx, c, p, *timeout)
		}
	}
	return a.printMadeProject(p)
}

// The blocks a project is made of, as its flags say: each kind given (`said`) - a template's id, or empty for an empty block -
// in the order a project's are made, with the instances asked of it (kind=n); none where no kind was given.
func deployBlocksAsked(said map[string]bool, kinds map[string]*string, instances []string) ([]api.DeployBlock, error) {
	var out []api.DeployBlock
	for _, kind := range []string{api.DeployBlockFrontend, api.DeployBlockBackend, api.DeployBlockWorker, api.DeployBlockJob, api.DeployBlockDatabase} {
		if said[kind] {
			// (empty, or "empty": a block that waits for its code)
			template := strings.TrimSpace(*kinds[kind])
			if template == "empty" {
				template = ""
			}
			out = append(out, api.DeployBlock{Kind: kind, Template: template})
		}
	}
	for _, x := range instances {
		kind, n, ok := strings.Cut(x, "=")
		count, err := strconv.Atoi(strings.TrimSpace(n))
		if !ok || err != nil || count < 1 {
			return nil, usagef("--instances is a block's kind and a number, as backend=3")
		}
		i := slices.IndexFunc(out, func(b api.DeployBlock) bool { return b.Kind == strings.TrimSpace(kind) })
		if i < 0 {
			return nil, usagef("--instances %s: give --%s first", x, strings.TrimSpace(kind))
		}
		out[i].Instances = count
	}
	return out, nil
}

// printMadeProject is a project just made: its id, name, address and place, and each of its services with its state and
// address - and for an empty block, what it needs; or its id, or its JSON.
func (a *app) printMadeProject(p *api.DeployProject) error {
	switch {
	case a.json:
		return a.printJSON(p)
	case a.quiet:
		fmt.Fprintln(a.stdout, p.ID)
		return nil
	}
	out := a.detail()
	out.line("ID", p.ID)
	out.line("Name", p.Name)
	out.line("Address", text(p.Address))
	out.line("Place", or(text(p.Place), "wherever there is room"))
	for _, s := range p.Services {
		service := s.Name + ", " + s.State
		if s.URL != nil {
			service += ", " + *s.URL
		}
		out.line("Service", service+" ("+s.ID+")")
		switch {
		case s.State != api.DeployWaitingForCode:
		case s.Source.Kind == "upload":
			out.line("Needs", text(s.Needs)+" (wm deployments redeploy "+s.ID+" --files <folder>)")
		default:
			out.line("Needs", text(s.Needs))
		}
	}
	return out.flush()
}

// deployProjectsGitHub puts a project on GitHub, in a repository made for it, and says where each of its services' code is now.
func (a *app) deployProjectsGitHub(ctx context.Context, args []string) error {
	fs := a.flags("deployments projects github", "wm deployments projects github <project> [--connection <id>] [--name <name>] [--public]",
		"Put a project on GitHub: a repository made for it in the GitHub account connected on the Code page - private unless --public - "+
			"with a folder for each of its services (web/, api/, ...), a service from a template getting the template's files there. Each "+
			"service then deploys from its folder, and a push to it deploys it. Where the app on GitHub sees only the repositories chosen "+
			"for it, it says to add the new one there: run this again once it is added, and it goes on in the repository it made. "+
			"Only the person who deployed the project's services does it, and in an organisation only as an owner, an admin or a full "+
			"manager of its team. The key wm uses needs cloud:projects:write as well; a full manager does it signed in to the dashboard instead.")
	connection := fs.String("connection", "", "which GitHub connection, by its `id` (wm code), where the account has several")
	name := fs.String("name", "", "the repository's `name`; the project's when left out")
	public := fs.Bool("public", false, "make the repository one anyone may see")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which project"); err != nil {
		return err
	}
	c, id, err := a.deployProject(ctx, words[0])
	if err != nil {
		return err
	}
	ask := api.DeployGitHubAsk{Connection: *connection, Name: *name}
	if *public {
		private := false
		ask.Private = &private
	}
	p, err := c.PutDeployProjectOnGitHub(ctx, id, ask)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(p)
	case a.quiet:
		fmt.Fprintln(a.stdout, p.ID)
		return nil
	}
	out := a.detail()
	out.line("ID", p.ID)
	out.line("Name", p.Name)
	for _, s := range p.Services {
		if s.Source.Kind == "repo" && s.Source.Repo != nil {
			out.line("Service", s.Name+": "+text(s.Root)+"/ of "+*s.Source.Repo+" on GitHub")
		}
		if s.State == api.DeployWaitingForCode {
			out.line("Needs", text(s.Needs))
		}
	}
	return out.flush()
}

// followServices follows the first run of each of a project's services, all begun at once, until each has ended or the
// timeout has passed, and says how each ended: the project as it is then, and an exit of 1 where one of them is not live.
func (a *app) followServices(ctx context.Context, c *api.Client, p *api.DeployProject, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var failed, going []api.Deployment
	for i := range p.Services {
		if p.Services[i].State == api.DeployWaitingForCode {
			// (an empty block: nothing of it runs until its code comes)
			continue
		}
		d, ended, err := a.followRun(ctx, c, &p.Services[i], deadline, false, p.Services[i].Name)
		if err != nil {
			return fmt.Errorf("%w (%s is made: wm deployments projects get %s says how it stands)", err, p.ID, p.ID)
		}
		p.Services[i] = *d
		switch {
		case !ended:
			going = append(going, *d)
		case d.Run != nil && d.Run.State != "live":
			failed = append(failed, *d)
		}
	}
	// (the project as it stands once its services have, where it can be read again just now)
	if now, err := c.GetDeployProject(ctx, p.ID); err == nil {
		p = now
	}
	if err := a.printMadeProject(p); err != nil {
		return err
	}
	for _, d := range failed {
		a.say("See what %s wrote: wm deployments logs %s", d.Name, d.ID)
	}
	if len(going) > 0 {
		return fmt.Errorf("%s is still deploying after %s: follow it with wm deployments get %s", going[0].Name, timeout, going[0].ID)
	}
	if len(failed) > 0 {
		return &exitError{code: 1}
	}
	return nil
}

func (a *app) deployProjectsName(ctx context.Context, args []string) error {
	fs := a.flags("deployments projects name", "wm deployments projects name <name>", "Say whether a project made now with this "+
		"name would be reached at https://<name>.run.wheelmachine.ai, and if not, why. Exits 1 when it is not free.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which name"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	n, err := c.GetDeployName(ctx, words[0])
	if err != nil {
		return err
	}
	switch {
	case a.json:
		if err := a.printJSON(n); err != nil {
			return err
		}
	case n.Free:
		fmt.Fprintln(a.stdout, "Free: "+text(n.Address))
	default:
		fmt.Fprintln(a.stdout, clean(text(n.Why)))
	}
	if !n.Free {
		return &exitError{code: 1}
	}
	return nil
}

func (a *app) deployProjectsRemove(ctx context.Context, args []string) error {
	fs := a.flags("deployments projects rm", "wm deployments projects rm [--yes] <project>...", "Delete deploy projects with "+
		"every deployment in them - their previews too - with all their files. Their addresses answer "+
		"nothing from then on. This cannot be undone. Only who may delete each of a project's deployments may delete it.")
	yes := fs.Bool("yes", false, "delete without being asked")
	fs.BoolVar(yes, "y", false, "delete without being asked")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, -1, "which projects"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(words))
	// (each one's name, which confirms its deletion to the API where a deployment of it has a disk)
	names := map[string]string{}
	for _, word := range words {
		id, err := c.FindDeployProject(ctx, word)
		if err != nil {
			return err
		}
		ids = append(ids, id)
		p, err := c.GetDeployProject(ctx, id)
		if err != nil {
			return err
		}
		names[id] = p.Name
	}
	if !*yes {
		ok, err := a.confirm(fmt.Sprintf("Delete %s with every deployment in it and all their files, those on their disks too?", strings.Join(ids, ", ")))
		if err != nil {
			return err
		}
		if !ok {
			return errNothingDone
		}
	}
	for _, id := range ids {
		if err := c.DeleteDeployProjectNamed(ctx, id, names[id]); err != nil {
			return err
		}
		fmt.Fprintln(a.stdout, id)
	}
	return nil
}

// deployProject is the project a word names: its id or its name, as for the group's other commands - or, where no project
// has that name, the project of the deployment it names.
func (a *app) deployProject(ctx context.Context, word string) (*api.Client, string, error) {
	c, err := a.client()
	if err != nil {
		return nil, "", err
	}
	id, err := c.FindDeployProject(ctx, word)
	var none *api.Error
	switch {
	case err == nil:
		return c, id, nil
	case !errors.As(err, &none) || none.Status != 404:
		return nil, "", err
	}
	if id, err = c.FindDeployment(ctx, word); err != nil {
		return nil, "", err
	}
	d, err := c.GetDeployment(ctx, id)
	if err != nil {
		return nil, "", err
	}
	if d.DeployProject == nil {
		return nil, "", fmt.Errorf("%s is in no deploy project yet: try again in a minute", d.ID)
	}
	return c, *d.DeployProject, nil
}

// printDeployProject is a project's settings; or its id, or its JSON.
func (a *app) printDeployProject(p *api.DeployProject) error {
	switch {
	case a.json:
		return a.printJSON(p)
	case a.quiet:
		fmt.Fprintln(a.stdout, p.ID)
		return nil
	}
	out := a.detail()
	out.line("ID", p.ID)
	out.line("Name", p.Name)
	if pr := p.Protection; pr != nil {
		switch {
		case !pr.On && pr.UnderAttack:
			out.line("Protection", "off, but under attack: at most 60 requests a minute from one address")
		case !pr.On:
			out.line("Protection", "off: no address is slowed (the server's own limits stay on); turn it on with --protection")
		default:
			out.line("Protection", "at most "+strconv.Itoa(pr.PerMinute)+" requests a minute from one address")
		}
		out.line("Under attack", onOff(pr.UnderAttack))
		switch {
		case pr.SlowedToday == 0:
			out.line("Slowed today", "nothing")
		default:
			from := strconv.FormatInt(pr.AddressesToday, 10) + " addresses"
			if pr.AddressesToday == 1 {
				from = "1 address"
			}
			out.line("Slowed today", plural(int(pr.SlowedToday), "request")+", from "+from)
		}
	}
	if pu := p.Pushes; pu != nil {
		out.line("Deploy on push", onOff(pu.DeployOnPush))
		out.line("Previews", onOff(pu.Previews))
	}
	return out.flush()
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func (a *app) deployProjectsGet(ctx context.Context, args []string) error {
	fs := a.flags("deployments projects get", "wm deployments projects get <project>", "Show a deploy project's settings: its "+
		"protection from floods of requests, what it slowed today, and whether pushes deploy it and pull requests get previews.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which project"); err != nil {
		return err
	}
	c, id, err := a.deployProject(ctx, words[0])
	if err != nil {
		return err
	}
	p, err := c.GetDeployProject(ctx, id)
	if err != nil {
		return err
	}
	return a.printDeployProject(p)
}

func (a *app) deployProjectsSet(ctx context.Context, args []string) error {
	fs := a.flags("deployments projects set", "wm deployments projects set <project> [flags]", "Change a deploy project's settings, "+
		"at once. Pushes and previews are set on each of its deployments that can take them. --previews=false deletes its previews. "+
		"Only the person who deployed it can.")
	protect := fs.Bool("protection", false, "slow down floods of requests, from each address past --per-minute (off until you turn it on); --protection=false: no address is slowed (the server's own limits stay on)")
	perMinute := fs.Int("per-minute", 0, "at most this many requests a minute from one address: 100 to 10,000, in steps of 100")
	pushes := fs.Bool("push-deploys", false, "deploy each push to its branch; --push-deploys=false stops that")
	previews := fs.Bool("previews", false, "give each pull request a preview of its own (GitHub, Bitbucket); --previews=false deletes them")
	attack := fs.Bool("under-attack", false, "visitors' browsers pass a short check before its apps, and programs calling them "+
		"are told to wait; --under-attack=false takes it out")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which project"); err != nil {
		return err
	}
	var protection api.DeployProtectionChange
	var push api.DeployPushesChange
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "protection":
			protection.On = protect
		case "per-minute":
			protection.PerMinute = perMinute
		case "under-attack":
			protection.UnderAttack = attack
		case "push-deploys":
			push.DeployOnPush = pushes
		case "previews":
			push.Previews = previews
		}
	})
	var change api.DeployProjectChange
	if protection != (api.DeployProtectionChange{}) {
		change.Protection = &protection
	}
	if push != (api.DeployPushesChange{}) {
		change.Pushes = &push
	}
	if change == (api.DeployProjectChange{}) {
		return usagef("say what to change: see wm deployments projects set -h")
	}
	if protection.PerMinute != nil && (*perMinute < 100 || *perMinute > 10000 || *perMinute%100 != 0) {
		return usagef("--per-minute is 100 to 10,000, in steps of 100")
	}
	c, id, err := a.deployProject(ctx, words[0])
	if err != nil {
		return err
	}
	p, err := c.UpdateDeployProject(ctx, id, change)
	if err != nil {
		return err
	}
	return a.printDeployProject(p)
}

// The alerts of a deploy project, by their names in the API, in the order its settings show them.
var deployAlertNames = []string{"crash", "deploy_fails", "busy", "errors", "agent_asks", "job_fails", "scaling_held"}

// printDeployAlerts is a project's alerts, each on or off, and who gets them; or its id, or their JSON.
func (a *app) printDeployAlerts(project string, p *api.DeployAlerts) error {
	switch {
	case a.json:
		return a.printJSON(p)
	case a.quiet:
		fmt.Fprintln(a.stdout, project)
		return nil
	}
	out := a.detail()
	for i, on := range []bool{p.Alerts.Crash, p.Alerts.DeployFails, p.Alerts.Busy, p.Alerts.Errors, p.Alerts.AgentAsks, p.Alerts.JobFails,
		p.Alerts.ScalingHeld} {
		out.line(deployAlertNames[i], onOff(on))
	}
	if len(p.SendTo) == 0 {
		out.line("Sent to", "nobody")
	}
	for _, to := range p.SendTo {
		// (by name, and the address where it is shown)
		v := or(to.Name, to.To)
		if to.Name != "" && to.To != "" {
			v += " <" + to.To + ">"
		}
		if !to.On {
			v += " (off)"
		}
		out.line("Sent to", v)
	}
	return out.flush()
}

func (a *app) deployProjectsAlerts(ctx context.Context, args []string) error {
	fs := a.flags("deployments projects alerts", "wm deployments projects alerts <project> [flags]", "Show a deploy project's alerts - "+
		"each on or off - and the e-mail addresses they go to; with flags, set them first, at once. The alerts: crash (an app does not "+
		"answer or keeps stopping, and is back), deploy_fails, busy (for 5 minutes), errors (over 2% of requests for 5 minutes), "+
		"agent_asks (an agent's call waits for your OK), job_fails (a scheduled job's run failed or was stopped at its time limit) and "+
		"scaling_held (a service's budget for scaling stopped its added instances, or kept one from being added) - the last two off until "+
		"you turn them on. Each is e-mailed at most once a day for each deployment and version. Only the "+
		"person who deployed it sets them.")
	on := fs.String("on", "", "turn these alerts on, their names joined by commas: crash,busy")
	off := fs.String("off", "", "turn these alerts off, their names joined by commas")
	to := fs.String("to", "", "send them to these addresses, joined by commas, in place of where they went - each the e-mail someone in "+
		"the account who sees the project signs in with; --to '' sends them nowhere")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which project"); err != nil {
		return err
	}
	var change api.DeployAlertsChange
	switches := api.DeployAlertSwitchesChange{}
	fields := map[string]**bool{"crash": &switches.Crash, "deploy_fails": &switches.DeployFails, "busy": &switches.Busy, "errors": &switches.Errors,
		"agent_asks": &switches.AgentAsks, "job_fails": &switches.JobFails, "scaling_held": &switches.ScalingHeld}
	for _, set := range []struct {
		names string
		on    bool
	}{{*on, true}, {*off, false}} {
		for _, name := range strings.Split(set.names, ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			field, ok := fields[name]
			switch {
			case !ok:
				return usagef("no alert %q: they are %s", name, strings.Join(deployAlertNames, ", "))
			case *field != nil && **field != set.on:
				return usagef("%s is both turned on and off", name)
			}
			v := set.on
			*field = &v
		}
	}
	if switches != (api.DeployAlertSwitchesChange{}) {
		change.Alerts = &switches
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name != "to" {
			return
		}
		list := []api.DeployAlertTo{}
		for _, addr := range strings.Split(*to, ",") {
			if addr = strings.TrimSpace(addr); addr != "" {
				list = append(list, api.DeployAlertTo{Kind: "email", To: addr, On: true})
			}
		}
		change.SendTo = &list
	})
	c, id, err := a.deployProject(ctx, words[0])
	if err != nil {
		return err
	}
	var p *api.DeployAlerts
	if change.Alerts == nil && change.SendTo == nil {
		p, err = c.GetDeployAlerts(ctx, id)
	} else {
		p, err = c.SetDeployAlerts(ctx, id, change)
	}
	if err != nil {
		return err
	}
	return a.printDeployAlerts(id, p)
}
