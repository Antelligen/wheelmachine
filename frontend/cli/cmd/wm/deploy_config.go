package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

// Settings files: a wheelmachine.toml beside a service's code, which each deploy of it reads, what it sets winning. wm checks the
// files here as a deploy checks them, says what a deploy of them would change in what runs, writes the file of what runs, and
// applies a project's pushed files - each through Deploy's own check, so that wm reads no setting of a file itself and never says
// otherwise than a deploy. Under wm deployments config, and under wm deploy config as well, as wm deploy env is: a folder called
// config is deployed as ./config. Until settings files open, none of it is in wm's help, and each command answers as one that
// is not there.

// deployConfigOpen is api.DeployConfigOpen, which the tests turn on.
var deployConfigOpen = api.DeployConfigOpen

const deployConfigHelp = `Usage: wm deployments config <command> [arguments] [flags]

  check [<file>...]           check the settings files here (wheelmachine.toml) as a deploy checks them: each problem with its
                              file, line and column
  diff <deployment|project>   what a deploy of the files here would change in what runs; --branch: of those pushed
  pull <deployment|project>   write the file of what runs now, in its folder
  apply <project>             add the services a project's pushed files describe that it lacks, and redeploy each whose file
                              changes what runs; none is removed

A wheelmachine.toml beside a service's code holds its settings: each deploy reads it, and what it sets wins. A deployment
is named by its id (dep_...) or its name, a project by its id (dpj_...) or its name. wm deploy config <command> is the same.
Run wm deployments config <command> -h for a command's flags.
`

var deployConfigCommands = map[string]subcommand{
	"check": (*app).deployConfigCheck,
	"diff":  (*app).deployConfigDiff,
	"pull":  (*app).deployConfigPull,
	"apply": (*app).deployConfigApply,
}

func (a *app) deploymentsConfig(ctx context.Context, args []string) error {
	return a.group(ctx, "deployments config", deployConfigHelp, deployConfigCommands, args)
}

// deploymentsHelpNow is wm deployments' help: with the line of settings files once they open.
func deploymentsHelpNow() string {
	if !deployConfigOpen {
		return deploymentsHelp
	}
	return strings.Replace(deploymentsHelp, "\n  projects ", "\n  config                      the settings files in its code (wheelmachine.toml): check, diff, pull and apply\n"+
		"                              them (wm deployments config -h)\n  projects ", 1)
}

// deploymentCommandsNow is wm deployments' commands: with config once settings files open.
func deploymentCommandsNow() map[string]subcommand {
	if !deployConfigOpen {
		return deploymentCommands
	}
	cmds := maps.Clone(deploymentCommands)
	cmds["config"] = (*app).deploymentsConfig
	return cmds
}

// -- check -----------------------------------------------------------------------------------------------------------

func (a *app) deployConfigCheck(ctx context.Context, args []string) error {
	fs := a.flags("deployments config check", "wm deployments config check [<file>...] [flags]", "Check settings files as a deploy "+
		"checks them: every wheelmachine.toml under this folder that a deploy of it would send - none its .gitignore files leave out - "+
		"or the files named. Each problem is said on a line of its own, with its file, line and column, and wm exits 1 if there is one. "+
		"Nothing is kept or changed.")
	options, optionsSaid := folderFlags(fs)
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(words) > 0 && optionsSaid() {
		return usagef("--exclude and --no-gitignore are for the files found here: leave them out when you name files")
	}
	files, err := settingsFilesHere(words, options())
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return errors.New("there's no wheelmachine.toml in this folder: name the files to check")
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	out, err := c.CheckDeployConfig(ctx, api.DeployConfigCheckAsk{Files: files})
	if err != nil {
		return err
	}
	switch {
	case a.json:
		if err := a.printJSON(out); err != nil {
			return err
		}
	case !out.OK:
		a.printProblems(out)
	case a.quiet:
	case len(out.Files) == 1:
		fmt.Fprintf(a.stdout, "%s checks out.\n", clean(out.Files[0].Path))
	default:
		fmt.Fprintf(a.stdout, "%d files check out.\n", len(out.Files))
	}
	if !out.OK {
		return &exitError{code: 1}
	}
	return nil
}

// The settings files a command sends: those named, each by its path from here; else every wheelmachine.toml under this folder
// that a deploy of it would send.
func settingsFilesHere(named []string, o api.FolderOptions) ([]api.DeployConfigFileSent, error) {
	if len(named) == 0 {
		return api.FolderSettingsFiles(".", o)
	}
	var out []api.DeployConfigFileSent
	for _, name := range named {
		at, err := pathInCode(name)
		if err != nil {
			return nil, err
		}
		text, err := api.SettingsFileOf(name)
		if err != nil {
			return nil, err
		}
		out = append(out, api.DeployConfigFileSent{Path: at, Text: text})
	}
	return out, nil
}

// A file's path in its code, as Deploy names it: from this folder, with slashes - never one outside it.
func pathInCode(name string) (string, error) {
	p := filepath.Clean(name)
	if filepath.IsAbs(p) {
		here, err := os.Getwd()
		if err != nil {
			return "", err
		}
		if p, err = filepath.Rel(here, p); err != nil {
			return "", err
		}
	}
	p = filepath.ToSlash(p)
	if p == "." || p == ".." || strings.HasPrefix(p, "../") {
		return "", usagef("%s is not a file of this folder: check it from the top of its code", name)
	}
	return p, nil
}

// printProblems says each problem of the files checked on a line of its own: path:line:column: words.
func (a *app) printProblems(out *api.DeployConfigCheck) {
	for _, f := range out.Files {
		for _, p := range f.Problems {
			fmt.Fprintf(a.stdout, "%s:%d:%d: %s\n", clean(f.Path), p.Line, p.Column, clean(p.Words))
		}
	}
}

// -- what a command is of ----------------------------------------------------------------------------------------------

// What a command of settings files is held to: a deployment - by its id, or a name no project has - or a project's
// environment, Production where none is named.
func (a *app) configTarget(ctx context.Context, c *api.Client, word, env string) (api.DeployConfigCheckAsk, error) {
	var ask api.DeployConfigCheckAsk
	if !api.IsDeploymentID(word) {
		id, err := c.FindDeployProject(ctx, word)
		var none *api.Error
		switch {
		case err == nil:
			ask.DeployProject = id
			if env != "" {
				ask.Environment, err = c.FindDeployEnvironment(ctx, id, env)
			}
			return ask, err
		case !errors.As(err, &none) || none.Status != 404:
			return ask, err
		}
	}
	if env != "" {
		return ask, usagef("--env is for a project: a deployment is in one environment")
	}
	id, err := c.FindDeployment(ctx, word)
	ask.Deployment = id
	return ask, err
}

// The services a command is of, as each is now: the deployment, or those of the project's environment.
func (a *app) configServices(ctx context.Context, c *api.Client, t api.DeployConfigCheckAsk) ([]api.Deployment, error) {
	if t.Deployment != "" {
		d, err := c.GetDeployment(ctx, t.Deployment)
		if err != nil {
			return nil, err
		}
		return []api.Deployment{*d}, nil
	}
	if t.Environment == "" {
		p, err := c.GetDeployProject(ctx, t.DeployProject)
		if err != nil {
			return nil, err
		}
		return productionOf(p), nil
	}
	e, err := c.GetDeployEnvironment(ctx, t.DeployProject, t.Environment)
	if err != nil {
		return nil, err
	}
	out := make([]api.Deployment, 0, len(e.Services))
	for _, id := range e.Services {
		d, err := c.GetDeployment(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, nil
}

// A repository services are built from, at a branch ("" for its default), and those of them built from it there.
type configRepoAt struct {
	source   api.DeployConfigSource
	branch   string
	name     string // as people know it: acme/shop, or its address
	services []string
}

// The repositories services are built from: one for each repository and branch - the branch given, else each service's own. A
// service of files sent or of an image is of none.
func reposOf(services []api.Deployment, branch string) []*configRepoAt {
	var out []*configRepoAt
	for _, d := range services {
		var src api.DeployConfigSource
		name := ""
		switch d.Source.Kind {
		case "repo":
			src.Connection, src.Repo, name = d.Source.Connection, d.Source.Repo, text(d.Source.Repo)
		case "url":
			src.URL, name = d.Source.URL, text(d.Source.URL)
		default:
			continue
		}
		at := branch
		if at == "" {
			at = text(d.Branch)
		}
		i := slices.IndexFunc(out, func(r *configRepoAt) bool {
			return r.name == name && r.branch == at && text(r.source.Connection) == text(src.Connection)
		})
		if i < 0 {
			out = append(out, &configRepoAt{source: src, branch: at, name: name})
			i = len(out) - 1
		}
		out[i].services = append(out[i].services, d.ID)
	}
	return out
}

// A check of a repository's files says of all its services, at whatever branch each is built from: what is said of a check is
// only of the services built from the branch it read (only), or of every one (nil).
type configChecked struct {
	out  *api.DeployConfigCheck
	only []string
}

func (k configChecked) of(service string) bool {
	return k.only == nil || slices.Contains(k.only, service)
}

// -- diff ------------------------------------------------------------------------------------------------------------

// --branch, with a name or none: a branchFlag.
type branchFlag struct {
	said bool
	name string
}

func (b *branchFlag) String() string { return b.name }

func (b *branchFlag) Set(v string) error {
	b.said, b.name = true, strings.TrimSpace(v)
	return nil
}

// --branch takes the word after it as its name, unless no other word is left to say what is diffed: args as the flags read them,
// and the name taken so, if one was.
func branchArgs(args []string) ([]string, string) {
	out, taken := slices.Clone(args), ""
	for i := 0; i < len(out); i++ {
		switch {
		case out[i] == "--":
			return out, taken
		case out[i] != "--branch" && out[i] != "-branch":
		case i+1 < len(out) && !strings.HasPrefix(out[i+1], "-"):
			taken = out[i+1]
			out = slices.Replace(out, i, i+2, "--branch="+taken)
		default:
			out[i] = "--branch="
		}
	}
	return out, taken
}

func (a *app) deployConfigDiff(ctx context.Context, args []string) error {
	fs := a.flags("deployments config diff", "wm deployments config diff <deployment|project> [--env <name>] [--branch [<name>]] [flags]",
		"Say what a deploy of the settings files here would change in what runs, a line a change, with its line in the file; then "+
			"what a file no longer sets, which keeps its value; what a service needs and is not given; the services the files describe "+
			"that the project lacks, which wm deployments config apply adds; and those no file describes. With --branch, of the files "+
			"pushed to their repository's branch in place of those here. Nothing is kept or changed, and wm exits 1 only if a file "+
			"has a problem.")
	env := fs.String("env", "", "the project's `environment`, by its name or id; Production when left out")
	var branch branchFlag
	fs.Var(&branch, "branch", "of the files pushed to this `branch` of their repository - each service's own, with no name - in place of those here")
	options, optionsSaid := folderFlags(fs)
	args, taken := branchArgs(args)
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(words) == 0 && taken != "" && branch.name == taken {
		// (the word after --branch says what is diffed: no other word does)
		words, branch.name = []string{taken}, ""
	}
	if err := count(words, 1, 1, "which deployment or project"); err != nil {
		return err
	}
	if branch.said && optionsSaid() {
		return usagef("--exclude and --no-gitignore are for the files here: --branch reads those pushed")
	}
	var files []api.DeployConfigFileSent
	if !branch.said {
		if files, err = api.FolderSettingsFiles(".", options()); err != nil {
			return err
		}
		if len(files) == 0 {
			return errors.New("there's no wheelmachine.toml in this folder to compare: --branch compares those pushed")
		}
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	target, err := a.configTarget(ctx, c, words[0], *env)
	if err != nil {
		return err
	}
	var checks []configChecked
	if !branch.said {
		ask := target
		ask.Files = files
		out, err := c.CheckDeployConfig(ctx, ask)
		if err != nil {
			return err
		}
		checks = append(checks, configChecked{out: out})
	} else {
		services, err := a.configServices(ctx, c, target)
		if err != nil {
			return err
		}
		repos := reposOf(services, branch.name)
		if len(repos) == 0 {
			return fmt.Errorf("--branch reads a repository's files, and %s is built from none: compare the files here, without it", words[0])
		}
		for _, r := range repos {
			ask := target
			ask.Source, ask.Branch = &r.source, r.branch
			out, err := c.CheckDeployConfig(ctx, ask)
			if err != nil {
				return err
			}
			checks = append(checks, configChecked{out: out, only: r.services})
		}
	}
	if a.json {
		var err error
		if branch.said && target.DeployProject != "" {
			// (a project's services may come from several repositories: a check of each)
			list := make([]*api.DeployConfigCheck, len(checks))
			for i, k := range checks {
				list[i] = k.out
			}
			err = a.printJSON(list)
		} else {
			err = a.printJSON(checks[0].out)
		}
		if err != nil {
			return err
		}
	} else {
		a.printDiff(checks)
	}
	for _, k := range checks {
		if !k.out.OK {
			return &exitError{code: 1}
		}
	}
	return nil
}

// printDiff says checks as diff says them: each problem of a file; each change, a line each, after its service's name and with
// its line in the file; what each keeps and what it needs and is not given; what the files describe that the project lacks; and
// what no file describes - nothing changing where no setting changes and no service is added. No value is said of any.
func (a *app) printDiff(checks []configChecked) {
	var changes, kept, needs, missing, undescribed []string
	seen := map[string]bool{}
	problems := false
	for _, k := range checks {
		a.printProblems(k.out)
		problems = problems || !k.out.OK
		for _, s := range listOf(k.out.Services) {
			if !k.of(s.Service) {
				continue
			}
			for _, ch := range s.Changes {
				line := s.Name + ": " + ch.Words
				if ch.Line != nil {
					line += " (line " + strconv.Itoa(*ch.Line) + ")"
				}
				changes = append(changes, line)
			}
			for _, setting := range s.Kept {
				kept = append(kept, s.Name+": "+setting+" stays as it is: no longer in the file")
			}
			if len(s.NeedsMissing) > 0 {
				needs = append(needs, s.Name+": needs "+andList(s.NeedsMissing)+", which it is not given")
			}
		}
		for _, m := range listOf(k.out.Missing) {
			line := m.File + ": a service not in the project; config apply adds it"
			if m.Name != nil {
				line = *m.Name + ": not in the project; config apply adds it"
			}
			if !seen[line] {
				seen[line] = true
				missing = append(missing, line)
			}
		}
		for _, u := range listOf(k.out.Undescribed) {
			if k.of(u.Service) {
				undescribed = append(undescribed, u.Name+": no file describes it; its file would be "+u.File)
			}
		}
	}
	if len(changes) == 0 && len(missing) == 0 && !problems {
		fmt.Fprintln(a.stdout, "Nothing changes.")
	}
	for _, group := range [][]string{changes, kept, needs, missing, undescribed} {
		for _, line := range group {
			fmt.Fprintln(a.stdout, clean(line))
		}
	}
}

// The items of a list an answer may leave out: none where it does.
func listOf[T any](list *[]T) []T {
	if list == nil {
		return nil
	}
	return *list
}

// Names as words list them: A, A and B, A, B and C.
func andList(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// -- pull ------------------------------------------------------------------------------------------------------------

func (a *app) deployConfigPull(ctx context.Context, args []string) error {
	fs := a.flags("deployments config pull", "wm deployments config pull <deployment|project> [--env <name>] [--vars] [-o <file>] [--force] [flags]",
		"Write the settings file of what runs now, as Deploy writes it: what differs from a new service's settings, its secrets by "+
			"name in needs, and the differences of each environment it is in. For a project, each service's file goes in its folder, "+
			"and two built from one folder share one, a table each. A deploy of the files written changes nothing. wm never writes over "+
			"a file, unless --force.")
	env := fs.String("env", "", "the project's `environment`, by its name or id; Production when left out")
	vars := fs.Bool("vars", false, "write its plain variables too: never one that looks like a secret, which is named in needs instead")
	output := fs.String("output", "", "write the `file` here, in place of where its code keeps it: for one file alone")
	fs.StringVar(output, "o", "", "write the `file` here, in place of where its code keeps it: for one file alone")
	force := fs.Bool("force", false, "write over a file that is there")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which deployment or project"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	target, err := a.configTarget(ctx, c, words[0], *env)
	if err != nil {
		return err
	}
	var written []*api.DeployConfigWritten
	if target.Deployment != "" {
		w, err := c.DeploymentConfig(ctx, target.Deployment, *vars)
		if err != nil {
			return err
		}
		written = append(written, w)
	} else {
		services, err := a.configServices(ctx, c, target)
		if err != nil {
			return err
		}
		for _, d := range services {
			if d.Source.Kind == "image" {
				// (a ready-made image has no code to hold a file of its settings)
				continue
			}
			w, err := c.DeploymentConfig(ctx, d.ID, *vars)
			if err != nil {
				return err
			}
			written = append(written, w)
		}
		if len(written) == 0 {
			return fmt.Errorf("%s has no service built from code, which alone has a file of its settings", words[0])
		}
	}
	// (one file a folder: of two services built from one, both tables, as each is written)
	var paths []string
	texts := map[string]string{}
	for _, w := range written {
		if _, ok := texts[w.Path]; !ok {
			paths = append(paths, w.Path)
			texts[w.Path] = w.Text
		} else {
			texts[w.Path] += "\n" + w.Text
		}
	}
	places := make([]string, len(paths))
	for i, p := range paths {
		local := filepath.FromSlash(p)
		if filepath.IsAbs(local) || !filepath.IsLocal(local) {
			return fmt.Errorf("%s is not a path of this folder: wm writes no file there", p)
		}
		places[i] = local
	}
	if *output != "" {
		if len(paths) != 1 {
			return usagef("-o writes one file, and %s has %d: leave -o out to write each in its folder", words[0], len(paths))
		}
		places[0] = *output
	}
	// (none written over without --force, nor ever through a link: each said before any is written)
	for _, place := range places {
		info, err := os.Lstat(place)
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil:
			return err
		case !info.Mode().IsRegular():
			return fmt.Errorf("%s is there, and is not a file: wm writes over files alone", place)
		case !*force:
			return fmt.Errorf("%s is there already: --force writes over it", place)
		}
	}
	for i, place := range places {
		if err := writeSettings(place, texts[paths[i]], *force); err != nil {
			return err
		}
	}
	switch {
	case a.json && target.Deployment != "":
		return a.printJSON(written[0])
	case a.json:
		return a.printJSON(written)
	}
	for _, place := range places {
		if a.quiet {
			fmt.Fprintln(a.stdout, place)
		} else {
			fmt.Fprintf(a.stdout, "Wrote %s\n", place)
		}
	}
	return nil
}

// A file of settings written where it goes, its folder made where it is not there: a new file - or with over, the one there.
func writeSettings(place, text string, over bool) error {
	if dir := filepath.Dir(place); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if over {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(place, flags, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// -- apply -----------------------------------------------------------------------------------------------------------

func (a *app) deployConfigApply(ctx context.Context, args []string) error {
	fs := a.flags("deployments config apply", "wm deployments config apply <project> [--env <name>] [--yes] [flags]", "Apply the "+
		"settings files pushed to a project's repositories: each service they describe that the project lacks is added as its file "+
		"says, and each whose file would change what runs is redeployed from its branch, every run followed to its end. No service is "+
		"ever removed: those no file describes are named and left as they are. A file here that its branch has otherwise, or that no "+
		"branch has, is named, and nothing is applied for its repository until it is pushed. wm says what it would do, and asks first.")
	env := fs.String("env", "", "the project's `environment`, by its name or id; Production when left out")
	yes := fs.Bool("yes", false, "apply without being asked")
	fs.BoolVar(yes, "y", false, "apply without being asked")
	options, _ := folderFlags(fs)
	timeout, noWait := deployFlags(fs)
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which project"); err != nil {
		return err
	}
	local, err := api.FolderSettingsFiles(".", options())
	if err != nil {
		return err
	}
	c, project, err := a.deployProject(ctx, words[0])
	if err != nil {
		return err
	}
	target := api.DeployConfigCheckAsk{DeployProject: project}
	if *env != "" {
		if target.Environment, err = c.FindDeployEnvironment(ctx, project, *env); err != nil {
			return err
		}
	}
	services, err := a.configServices(ctx, c, target)
	if err != nil {
		return err
	}
	repos := reposOf(services, "")
	if len(repos) == 0 {
		return fmt.Errorf("%s is built from no repository, and apply deploys what is pushed to one: wm deployments redeploy <service> "+
			"--files <folder> deploys a folder's files", words[0])
	}
	// the files here, as they are
	var here *api.DeployConfigCheck
	if len(local) > 0 {
		ask := target
		ask.Files = local
		if here, err = c.CheckDeployConfig(ctx, ask); err != nil {
			return err
		}
		if !here.OK {
			a.printProblems(here)
			return &exitError{code: 1}
		}
	}
	// each repository's pushed files, at each branch its services are built from
	var adds []api.DeployConfigMissing
	var redeploys []api.DeployConfigService
	var held, alone, unpushed []string
	failed := false
	pushed := map[string]bool{}
	for _, r := range repos {
		ask := target
		ask.Source, ask.Branch = &r.source, r.branch
		out, err := c.CheckDeployConfig(ctx, ask)
		if err != nil {
			return err
		}
		if !out.OK {
			a.printProblems(out)
			failed = true
			continue
		}
		var notYet []string
		for _, f := range local {
			if !slices.ContainsFunc(out.Files, func(x api.DeployConfigFile) bool { return x.Path == f.Path }) {
				continue
			}
			pushed[f.Path] = true
			if fileSays(here, f.Path, r.services) != fileSays(out, f.Path, r.services) {
				notYet = append(notYet, f.Path)
			}
		}
		at := r.name
		if r.branch != "" {
			at += " at " + r.branch
		}
		if len(notYet) > 0 {
			for _, p := range notYet {
				unpushed = append(unpushed, p+" here is not as "+at+" has it: push it, then apply again")
			}
			continue
		}
		for _, m := range listOf(out.Missing) {
			if !slices.ContainsFunc(adds, func(x api.DeployConfigMissing) bool { return x.File == m.File && text(x.Name) == text(m.Name) }) {
				adds = append(adds, m)
			}
		}
		for _, s := range listOf(out.Services) {
			switch {
			case !slices.Contains(r.services, s.Service):
			case len(s.NeedsMissing) > 0:
				held = append(held, s.Name+" needs "+andList(s.NeedsMissing)+", which it is not given: give it, then apply again")
			case len(s.Changes) > 0:
				redeploys = append(redeploys, s)
			}
		}
		for _, u := range listOf(out.Undescribed) {
			if slices.Contains(r.services, u.Service) {
				alone = append(alone, "Leaves "+u.Name+" as it is: no file describes it")
			}
		}
	}
	for _, f := range local {
		if !pushed[f.Path] {
			// (which repository a file in none is of cannot be told: nothing is applied until it is pushed)
			unpushed = append(unpushed, f.Path+" here is in no branch "+words[0]+" is deployed from: push it, then apply again")
			adds, redeploys = nil, nil
		}
	}
	// (a service added waits for Deploy where its environment has others: pressed, Deploy does every change that waits there -
	// so it is not pressed where one of them removes a service, which apply never does)
	press, others := true, 0
	var removing []string
	if len(adds) > 0 && len(services) > 0 {
		if removing, others, err = waitingThere(ctx, c, project, services); err != nil {
			return err
		}
		press = len(removing) == 0
	}
	// what it would do, said before anything is done
	for _, line := range slices.Concat(unpushed, held) {
		a.tell("%s", line)
	}
	for _, m := range adds {
		a.say("Adds %s, as %s says", or(text(m.Name), m.File), m.File)
	}
	for _, s := range redeploys {
		said := make([]string, len(s.Changes))
		for i, ch := range s.Changes {
			said[i] = ch.Words
			if ch.Line != nil {
				said[i] += " (line " + strconv.Itoa(*ch.Line) + ")"
			}
		}
		a.say("Redeploys %s: %s", s.Name, strings.Join(said, "; "))
	}
	for _, line := range alone {
		a.say("%s", line)
	}
	switch {
	case len(adds) == 0 || len(services) == 0:
	case !press:
		a.say("Leaves Deploy to you, as a change waiting there removes %s: those added wait for it (wm deployments apply asks before "+
			"it removes one)", andList(removing))
	case others == 1:
		a.say("Presses Deploy for those added: the other change waiting there goes too")
	case others > 1:
		a.say("Presses Deploy for those added: the %d other changes waiting there go too", others)
	}
	failed = failed || len(unpushed) > 0 || len(held) > 0
	if len(adds) == 0 && len(redeploys) == 0 {
		switch {
		case a.json:
			_ = a.printJSON([]api.Deployment{})
		case !a.quiet && !failed:
			fmt.Fprintln(a.stdout, "Nothing changes.")
		}
		if failed {
			return &exitError{code: 1}
		}
		return nil
	}
	if !*yes {
		ok, err := a.confirm("Apply these to " + words[0] + "?")
		if err != nil {
			return err
		}
		if !ok {
			return errNothingDone
		}
	}
	// the services added - waiting for Deploy where the project has others, which is then pressed - and the others redeployed
	var begun, left []*api.Deployment
	for _, m := range adds {
		d, err := c.AddDeployService(ctx, project, m.Add.Service(target.Environment))
		if err != nil {
			return err
		}
		a.tell("Added %s: %s", d.Name, d.ID)
		if d.State == api.DeployWaitingForDeploy {
			left = append(left, d)
		} else {
			begun = append(begun, d)
		}
	}
	if press && len(left) > 0 {
		// (looked at again first: a removal kept to wait there since wm said what it would do would be done by the press)
		if removing, _, err = waitingThere(ctx, c, project, services); err != nil {
			return err
		}
		if press = len(removing) == 0; !press {
			a.say("Leaves Deploy to you, as a change waiting there now removes %s: those added wait for it (wm deployments apply "+
				"asks before it removes one)", andList(removing))
		}
	}
	deploying := map[string]bool{}
	if press && len(left) > 0 {
		done, err := c.DeployChanges(ctx, project, target.Environment)
		if err != nil {
			return err
		}
		left = nil
		for _, one := range done.Services {
			if one.State != "deploying" {
				a.say("%s: %s", one.Service, one.Words)
				continue
			}
			d, err := c.GetDeployment(ctx, one.Service)
			if err != nil {
				return err
			}
			deploying[d.ID] = true
			begun = append(begun, d)
		}
	}
	for _, s := range redeploys {
		if deploying[s.Service] {
			// (deployed as Deploy was pressed, which read its file)
			continue
		}
		d, err := c.Redeploy(ctx, s.Service)
		if err != nil {
			return err
		}
		begun = append(begun, d)
	}
	return a.followApplied(ctx, c, begun, left, *timeout, *noWait, failed)
}

// The changes that wait for Deploy where services are: those that remove a service - each by its name and id, where it is one
// of them - and how many others.
func waitingThere(ctx context.Context, c *api.Client, project string, services []api.Deployment) (removing []string, others int, err error) {
	list, err := c.ListDeployChanges(ctx, project, text(services[0].Environment))
	if err != nil {
		return nil, 0, err
	}
	for _, x := range list {
		switch {
		case x.State != "waiting":
		case x.Kind == "remove":
			if i := slices.IndexFunc(services, func(d api.Deployment) bool { return d.ID == x.Service }); i >= 0 {
				removing = append(removing, services[i].Name+" ("+x.Service+")")
			} else {
				removing = append(removing, x.Service)
			}
		default:
			others++
		}
	}
	return removing, others, nil
}

// What a check says of one file for the services of one repository: each of them the file describes - what a deploy of it would
// change, keep and need - its problems, and each service it describes that the project lacks, as it would be made, but for its
// name and where it is read from, which a check of the files here does not know. Two checks that say the same of a file hold it
// to be the same file.
func fileSays(out *api.DeployConfigCheck, file string, services []string) string {
	if out == nil {
		return ""
	}
	var said struct {
		Problems []api.DeployConfigProblem
		Services []api.DeployConfigService
		Missing  []api.DeployConfigAdd
	}
	for _, f := range out.Files {
		if f.Path == file {
			said.Problems = f.Problems
		}
	}
	for _, s := range listOf(out.Services) {
		if s.File == file && slices.Contains(services, s.Service) {
			said.Services = append(said.Services, s)
		}
	}
	for _, m := range listOf(out.Missing) {
		if m.File == file {
			add := m.Add
			add.Name, add.Source, add.Branch = nil, nil, nil
			said.Missing = append(said.Missing, add)
		}
	}
	b, _ := json.Marshal(said)
	return string(b)
}

// followApplied follows each run begun to its end, as wm deploy follows one, then says how each ended, and how each left to wait
// for Deploy is; one that failed is said, and makes wm exit 1, as does failed.
func (a *app) followApplied(ctx context.Context, c *api.Client, begun, left []*api.Deployment, timeout time.Duration, noWait, failed bool) error {
	deadline := time.Now().Add(timeout)
	ended := []api.Deployment{}
	var going, wrong []api.Deployment
	for _, d := range begun {
		if !noWait {
			now, done, err := a.followRun(ctx, c, d, deadline, false, d.Name)
			if err != nil {
				return err
			}
			switch {
			case !done:
				going = append(going, *now)
			case now.Run != nil && now.Run.State != "live":
				wrong = append(wrong, *now)
			}
			d = now
		}
		ended = append(ended, *d)
	}
	for _, d := range left {
		ended = append(ended, *d)
	}
	switch {
	case a.json:
		if err := a.printJSON(ended); err != nil {
			return err
		}
	case a.quiet:
		for _, d := range ended {
			fmt.Fprintln(a.stdout, d.ID)
		}
	default:
		t := a.table("ID", "NAME", "STATE", "ADDRESS")
		for _, d := range ended {
			t.row(d.ID, d.Name, d.State, text(d.URL))
		}
		if err := t.flush(); err != nil {
			return err
		}
	}
	for _, d := range wrong {
		a.say("See what %s wrote: wm deployments logs %s", d.Name, d.ID)
	}
	if len(going) > 0 {
		return fmt.Errorf("%s is still deploying after %s: follow it with wm deployments get %s", going[0].Name, timeout, going[0].ID)
	}
	if len(wrong) > 0 || failed {
		return &exitError{code: 1}
	}
	return nil
}

// -- wm deploy of a folder with its file ---------------------------------------------------------------------------------

// A folder deployed whose wheelmachine.toml goes with it.
type byFile struct {
	in      api.DeploymentCreate
	said    map[string]bool
	how     string // how it runs, as --runs-as or --kind says: "" where neither does
	folder  string
	text    string
	options api.FolderOptions
	packed  *api.PackedFolder
	target  *api.DeployProject // --into's, or nil
	asking  bool
	timeout time.Duration
	noWait  bool
}

// deployByFile deploys a folder whose wheelmachine.toml goes with it as the file says: the file checked first, as a deploy checks
// it, then held to the project the service goes in - --into's, or one made for it, empty - so that what it sets is what Deploy
// itself reads of it, and nothing it sets is guessed; what neither it nor a flag says is read from the folder's files, as for any
// folder. A project made for it is not left behind where nothing is added to it.
func (a *app) deployByFile(ctx context.Context, c *api.Client, f byFile) error {
	file := []api.DeployConfigFileSent{{Path: api.DeployConfigName, Text: f.text}}
	alone, err := c.CheckDeployConfig(ctx, api.DeployConfigCheckAsk{Files: file})
	if err != nil {
		return err
	}
	if !alone.OK {
		a.tellProblems(alone)
		return &exitError{code: 1}
	}
	p, made := f.target, false
	if p == nil {
		if p, err = c.CreateDeployProject(ctx, api.DeployProjectCreate{Name: f.in.Name, Project: f.in.Project, Place: f.in.Region}); err != nil {
			return err
		}
		made = true
	}
	undo := func(err error) error {
		if !made {
			return err
		}
		if e := c.DeleteDeployProject(ctx, p.ID); e != nil {
			return fmt.Errorf("%w (%s is made, and empty: wm deployments projects rm %s deletes it)", err, p.Name, p.ID)
		}
		return err
	}
	held, err := c.CheckDeployConfig(ctx, api.DeployConfigCheckAsk{Files: file, DeployProject: p.ID})
	if err != nil {
		return undo(err)
	}
	if !held.OK {
		a.tellProblems(held)
		return undo(&exitError{code: 1})
	}
	var add *api.DeployConfigAdd
	for _, m := range listOf(held.Missing) {
		if m.File == api.DeployConfigName && (m.Name == nil || *m.Name == f.in.Name) {
			add = &m.Add
			break
		}
	}
	in := serviceOf(f.in, "", f.how)
	if add != nil {
		if flag, setting := fileSaysOtherwise(add, in, f.said); flag != "" {
			// (what the file sets is what each deploy reads, as a change to it elsewhere is refused)
			return undo(usagef("%s is set by %s: change it there, or leave --%s out", setting, api.DeployConfigName, flag))
		}
		a.say("Its settings come from %s", api.DeployConfigName)
		if f.how == "" {
			in.Kind = add.Kind
		}
		for flag, set := range map[string]struct{ to, from *string }{"build": {&in.Build, add.Build}, "start": {&in.Start, add.Start},
			"dockerfile": {&in.Dockerfile, add.Dockerfile}, "before-start": {&in.BeforeStart, add.BeforeStart},
			"schedule": {&in.Schedule, add.Schedule}} {
			if !f.said[flag] && set.from != nil {
				*set.to = *set.from
			}
		}
		if add.HealthPath != nil {
			in.HealthPath = *add.HealthPath
		}
		for flag, set := range map[string]struct{ to, from *int }{"port": {&in.Port, add.Port},
			"health-timeout": {&in.HealthTimeoutS, add.HealthTimeoutS}, "time-limit": {&in.TimeLimitS, add.TimeLimitS}} {
			if !f.said[flag] && set.from != nil {
				*set.to = *set.from
			}
		}
		if !f.said["always-on"] && !f.said["sleep-when-idle"] && add.KeepAwake != nil {
			in.KeepAwake = add.KeepAwake
		}
		if add.Watch != nil {
			in.Watch = add.Watch
		}
	}
	if in.Dockerfile != "" {
		in.Build = ""
	}
	// (what neither the file nor a flag says, read from its files)
	isApp := in.Kind == "" || in.Kind == api.DeployRunsApp
	builds := f.said["build"] || f.said["dockerfile"] || add != nil && (add.Build != nil || add.Dockerfile != nil)
	if in.Dockerfile == "" && (!builds || in.Start == "" || isApp && in.Port == 0) {
		// (asked with what it is to reach, and as code where its build or start is said - by a flag, or by the file: code with a
		// Dockerfile that is to reach less, or that says how it builds or starts, is read as code)
		ask := api.FolderDetect(f.folder, f.options)
		ask.Reach, ask.AsCode = f.in.Reach, builds || in.Start != ""
		guess, err := c.DetectDeployment(ctx, ask)
		if err != nil {
			return undo(err)
		}
		var read []string
		switch {
		case builds:
		case guess.Dockerfile != nil:
			in.Dockerfile, in.Build = *guess.Dockerfile, ""
			read = append(read, "Build: "+in.Dockerfile)
		default:
			in.Build = guess.Build
			read = append(read, "Build: "+or(in.Build, "nothing"))
		}
		if in.Dockerfile == "" && in.Start == "" {
			in.Start = guess.Start
			read = append(read, "Start: "+in.Start)
		}
		if in.Dockerfile == "" && isApp && in.Port == 0 {
			in.Port = guess.Port
			read = append(read, "Port: "+strconv.Itoa(in.Port))
		}
		switch {
		case in.Dockerfile == "" && strings.TrimSpace(in.Start) == "" && !isApp:
			return undo(usagef("wm could not read how it starts from its files: say with --start"))
		case in.Dockerfile == "" && (strings.TrimSpace(in.Start) == "" || isApp && in.Port == 0):
			return undo(usagef("wm could not read how it starts from its files: say with --start and --port"))
		}
		if len(read) > 0 {
			a.say("%s", strings.Join(read, "\n"))
		}
		if guess.Note != nil {
			a.say("%s", *guess.Note)
		}
	}
	if f.asking {
		ok, err := a.confirm("Send these files, and put them at a public address?")
		if err != nil {
			return undo(err)
		}
		if !ok {
			return undo(errNothingDone)
		}
	}
	d, err := c.AddDeployService(ctx, p.ID, in)
	if err != nil {
		return undo(err)
	}
	return a.addedService(ctx, c, p, d, f.packed, f.folder, f.timeout, f.noWait)
}

// The first flag said that the file sets otherwise, and the setting: none where each flag said is as the file says, or of what it
// leaves out.
func fileSaysOtherwise(add *api.DeployConfigAdd, in api.DeployServiceCreate, said map[string]bool) (flag, setting string) {
	for _, x := range []struct {
		flag, setting string
		file          *string
		now           string
	}{{"build", "build", add.Build, in.Build}, {"start", "start", add.Start, in.Start}, {"dockerfile", "dockerfile", add.Dockerfile, in.Dockerfile},
		{"before-start", "before_start", add.BeforeStart, in.BeforeStart}, {"schedule", "schedule", add.Schedule, in.Schedule}} {
		if said[x.flag] && x.file != nil && *x.file != x.now {
			return x.flag, x.setting
		}
	}
	for _, x := range []struct {
		flag, setting string
		file          *int
		now           int
	}{{"port", "port", add.Port, in.Port}, {"health-timeout", "health_timeout_s", add.HealthTimeoutS, in.HealthTimeoutS},
		{"time-limit", "time_limit_s", add.TimeLimitS, in.TimeLimitS}} {
		if said[x.flag] && x.file != nil && *x.file != x.now {
			return x.flag, x.setting
		}
	}
	for _, flag := range []string{"always-on", "sleep-when-idle"} {
		if said[flag] && add.KeepAwake != nil && (in.KeepAwake == nil || *in.KeepAwake != *add.KeepAwake) {
			return flag, "keep_awake"
		}
	}
	return "", ""
}

// tellProblems says each problem of a file a deploy would fail for, where a program does not read it.
func (a *app) tellProblems(out *api.DeployConfigCheck) {
	for _, f := range out.Files {
		for _, p := range f.Problems {
			a.tell("%s:%d:%d: %s", f.Path, p.Line, p.Column, p.Words)
		}
	}
}
