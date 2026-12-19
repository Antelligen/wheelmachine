package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"wheelmachine/frontend/cli/api"
)

// A sandbox is a fork of a machine for an agent to work in, without the machine's secrets. Its id is a machine's,
// so wm exec, wm sh, wm cp and wm ssh work in it; wm sandbox changes says what changed in it, and wm sandbox apply copies
// that into the machine it was made from. wm run makes one, runs a command in it and offers to apply what it changed.
var sandboxCommands = map[string]subcommand{
	"new":     (*app).sandboxNew,
	"ls":      (*app).sandboxList,
	"get":     (*app).sandboxGet,
	"changes": (*app).sandboxChanges,
	"apply":   (*app).sandboxApply,
	"update":  (*app).sandboxUpdate,
	"applies": (*app).sandboxApplies,
	"undo":    (*app).sandboxUndo,
	"save":    (*app).sandboxSave,
	"saves":   (*app).sandboxSaves,
	"rewind":  (*app).sandboxRewind,
	"rm":      (*app).sandboxRemove,
	"keep":    (*app).sandboxKeep,
	"log":     (*app).sandboxLog,
}

func (a *app) sandboxNew(ctx context.Context, args []string) error {
	fs := a.flags("sandbox new", "wm sandbox new [machine] [flags]", "Make a sandbox for an agent to work in. Of a machine: a "+
		"fork of it, its files and - where that is quick - its programs as they are now, without its secrets unless --secrets. "+
		"With no machine: a new one from the template, in one call, with nothing to apply its changes to. "+
		"--copy says how: auto copies its programs too when that is quick, and only its files when that would hold a large or "+
		"busy machine still for long; live always copies its programs; files never does. Its id is a machine's: wm exec, wm sh, "+
		"wm cp and wm ssh work in it. Then wm sandbox changes shows what changed in it, and wm sandbox apply copies the changes "+
		"into the machine.")
	name := fs.String("name", "", "its name; the machine's with -sandbox after it when left out")
	agent := fs.String("agent", "", "who works in it, by the `name` people know it by, such as codex: the dashboard shows its mark beside the sandbox")
	doing := fs.String("doing", "", "what it is doing, in a few `words`, shown beside the sandbox")
	secrets := fs.Bool("secrets", false, "give it the machine's secrets too")
	internet := fs.String("internet", "", "what it may reach on the internet: `open`, closed or allowed; the machine's when left out")
	var allow listFlag
	fs.Var(&allow, "allow", "with --internet allowed, a `NAME` (exact or *.under it) for web, or an IP range (CIDR) for other ports; repeat for more")
	wait := fs.Duration("wait", time.Minute, "how long to wait for it to run, at most 10m; still being made then, it is shown starting and goes on being made")
	copyHow := fs.String("copy", "", "how it is made: `auto` (when left out), files or live")
	root := fs.Bool("root", false, "run its commands and terminals as root, unless one asks for its user; --root=false as its user; "+
		"as the machine's when left out, and as its user for one from the template")
	diskGB := fs.Int("disk-gb", 0, "its disk in `GB`, at least a machine's (20) and at most 100; the machine's when left out")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 0, 1, "which machine to make a sandbox of"); err != nil {
		return err
	}
	if *wait < 0 || *wait > api.MaxWait {
		return usagef("--wait is 0s to 10m")
	}
	if len(words) == 0 && (*secrets || *copyHow != "") {
		return usagef("--secrets and --copy are of a machine's sandbox: say the machine, or leave them out")
	}
	switch *copyHow {
	case "", "auto", "files", "live":
	default:
		return usagef("--copy is auto, files or live")
	}
	if *diskGB != 0 && (*diskGB < 20 || *diskGB > 100) {
		return usagef("--disk-gb is 20 to 100: a sandbox's disk is at least its machine's, 20 GB")
	}
	network, err := networkFrom(*internet, allow)
	if err != nil {
		return err
	}
	var sb *api.Sandbox
	if len(words) == 0 {
		// (from the template: a new machine, with no machine first - as its user unless --root says root)
		c, err := a.client()
		if err != nil {
			return err
		}
		if sb, err = c.CreateSandboxFromTemplate(ctx, api.SandboxFromTemplate{Name: *name, Agent: *agent, Doing: *doing, Network: network,
			WaitS: api.Ptr(wait.Seconds()), Root: userAsked(fs, *root) == "root", DiskGB: *diskGB}); err != nil {
			return err
		}
	} else {
		c, id, err := a.machine(ctx, words[0])
		if err != nil {
			return err
		}
		ask := api.SandboxCreate{Name: *name, Agent: *agent, Doing: *doing, Secrets: *secrets, Network: network, WaitS: api.Ptr(wait.Seconds()),
			Copy: *copyHow, DiskGB: *diskGB}
		if who := userAsked(fs, *root); who != "" {
			ask.Root = api.Ptr(who == "root")
		}
		if sb, err = c.CreateSandbox(ctx, id, ask); err != nil {
			return err
		}
	}
	if err := a.printSandbox(sb); err != nil {
		return err
	}
	if !a.json && !a.quiet && sb.State == "starting" {
		fmt.Fprintf(a.stderr, "wm: it is still being made, and runs once it is ready: wm sandbox get %s\n", sb.ID)
	} else if !a.json && !a.quiet {
		fmt.Fprintf(a.stderr, "wm: work in it as in any machine (wm ssh %s, or wm exec %s -- <command>), then see what changed: wm sandbox changes %s\n",
			sb.ID, sb.ID, sb.ID)
	}
	return nil
}

func (a *app) sandboxList(ctx context.Context, args []string) error {
	fs := a.flags("sandbox ls", "wm sandbox ls [machine]", "List a machine's sandboxes not yet applied or deleted, newest first; with no "+
		"machine, those made from the template.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 0, 1, "which machine"); err != nil {
		return err
	}
	var list *api.SandboxList
	if len(words) == 0 {
		c, err := a.client()
		if err != nil {
			return err
		}
		if list, err = c.ListTemplateSandboxes(ctx); err != nil {
			return err
		}
	} else {
		c, id, err := a.machine(ctx, words[0])
		if err != nil {
			return err
		}
		if list, err = c.ListSandboxes(ctx, id); err != nil {
			return err
		}
	}
	if list.Data == nil {
		list.Data = []api.Sandbox{}
	}
	return a.printSandboxes(list.Data)
}

func (a *app) sandboxGet(ctx context.Context, args []string) error {
	fs := a.flags("sandbox get", "wm sandbox get <sandbox>", "Show one sandbox: the machine it was made from, who works in it and what it is doing.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which sandbox"); err != nil {
		return err
	}
	c, id, err := a.machine(ctx, words[0])
	if err != nil {
		return err
	}
	sb, err := c.GetSandbox(ctx, id)
	if err != nil {
		return err
	}
	return a.printSandbox(sb)
}

// printSandbox is one sandbox: its fields, its id, or its JSON.
func (a *app) printSandbox(sb *api.Sandbox) error {
	switch {
	case a.json:
		return a.printJSON(sb)
	case a.quiet:
		fmt.Fprintln(a.stdout, sb.ID)
		return nil
	}
	d := a.detail()
	d.line("id", sb.ID)
	d.line("name", sb.Name)
	if sb.Machine != "" {
		d.line("sandbox of", sb.Machine)
	} else {
		d.line("made from", "the template ("+sb.Template+")")
	}
	d.line("state", sb.State)
	d.line("agent", agentOf(sb.Agent))
	d.line("doing", text(sb.Doing))
	d.line("secrets", map[bool]string{true: "the machine's", false: "none"}[sb.Secrets])
	d.line("internet", networkLine(sb.Network))
	if sb.Root {
		d.line("runs as", "root, unless a command asks for its user")
	}
	if sb.DiskGB != nil {
		d.line("disk", fmt.Sprintf("%d GB", *sb.DiskGB))
	}
	switch {
	case sb.How != nil:
		d.line("copied", *sb.How)
	case sb.Live != nil:
		d.line("copied", map[bool]string{true: "its memory and its files: its programs run on", false: "its files: its programs start afresh"}[*sb.Live])
	}
	if sb.FrozenMS != nil {
		d.line("machine stood still", num(float64(int(*sb.FrozenMS*10))/10)+" ms")
	}
	if sb.ReadyMS != nil {
		d.line("ready in", num(float64(int(*sb.ReadyMS*10))/10)+" ms")
	}
	d.line("created", when(sb.CreatedAt, a.now()))
	if sb.DeletesAt != nil {
		d.line("deleted", when(*sb.DeletesAt, a.now())+" unless kept: wm sandbox keep "+sb.ID)
	}
	return d.flush()
}

func (a *app) printSandboxes(list []api.Sandbox) error {
	switch {
	case a.json:
		return a.printJSON(list)
	case a.quiet:
		for _, sb := range list {
			fmt.Fprintln(a.stdout, sb.ID)
		}
		return nil
	}
	now := a.now()
	t := a.table("ID", "NAME", "STATE", "AGENT", "DOING", "AGE")
	for _, sb := range list {
		t.row(sb.ID, sb.Name, sb.State, agentOf(sb.Agent), text(sb.Doing), age(sb.CreatedAt, now))
	}
	return t.flush()
}

// agentOf is who works in a sandbox, by name; "" (a "-") for nobody named.
func agentOf(agent *api.SandboxAgent) string {
	if agent == nil {
		return ""
	}
	return agent.Name
}

func (a *app) sandboxChanges(ctx context.Context, args []string) error {
	fs := a.flags("sandbox changes", "wm sandbox changes <sandbox> [--no-diff]", "Show what changed in a sandbox since it was made: "+
		"each git repository in its work folder - its files changed, committed or not, and its new commits - and the files changed "+
		"outside any repository; then the lines changed, as git shows them. Ignored files, and folders of installed packages and "+
		"caches, are left out.")
	noDiff := fs.Bool("no-diff", false, "leave out the lines changed")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which sandbox"); err != nil {
		return err
	}
	c, id, err := a.machine(ctx, words[0])
	if err != nil {
		return err
	}
	ch, err := c.GetSandboxChanges(ctx, id, !*noDiff)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(ch)
	case a.quiet:
		for _, r := range ch.Repositories {
			for _, f := range r.Files {
				fmt.Fprintln(a.stdout, f.Path)
			}
		}
		for _, f := range ch.Files {
			fmt.Fprintln(a.stdout, f.Path)
		}
		return nil
	}
	if err := changesSummary(a.stdout, ch); err != nil {
		return err
	}
	for _, r := range ch.Repositories {
		if r.Diff == "" {
			continue
		}
		diff := r.Diff
		if !strings.HasSuffix(diff, "\n") {
			diff += "\n"
		}
		if _, err := io.WriteString(a.stdout, "\n"+diff); err != nil {
			return err
		}
	}
	if ch.Truncated {
		fmt.Fprintln(a.stderr, "wm: the changes were more than 4 MiB of lines or 10,000 files, and were cut there")
	}
	return nil
}

// changesSummary writes a sandbox's changes in short: each repository, with its branch and its new commits, and each
// file changed in it with its lines added and removed; then the files changed outside any repository.
func changesSummary(w io.Writer, ch *api.SandboxChanges) error {
	if len(ch.Repositories) == 0 && len(ch.Files) == 0 {
		_, err := fmt.Fprintln(w, "No changes.")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	files := func(list []api.ChangedFile) {
		for _, f := range list {
			line := "  " + f.Change + "\t" + cell(f.Path)
			if lines := linesOf(f); lines != "" {
				line += "\t" + lines
			}
			fmt.Fprintln(tw, line)
		}
	}
	for _, r := range ch.Repositories {
		head := cell(r.Path)
		if r.Branch != nil {
			head += " · branch " + cell(*r.Branch)
		}
		if r.New {
			head += " · a new repository, its files alone"
		}
		if len(r.Commits) > 0 {
			head += " · " + plural(len(r.Commits), "new commit")
		}
		fmt.Fprintln(tw, head)
		for _, c := range r.Commits {
			fmt.Fprintf(tw, "  commit\t%s\t%s\n", cell(shortID(c.ID)), cell(c.Title))
		}
		files(r.Files)
	}
	if len(ch.Files) > 0 {
		fmt.Fprintln(tw, "outside any repository")
		files(ch.Files)
	}
	return tw.Flush()
}

// linesOf is a file's lines added and removed, "+3 -1"; "binary" for one that is not text, and "" where they are not said.
func linesOf(f api.ChangedFile) string {
	switch {
	case f.Binary:
		return "binary"
	case f.LinesAdded == nil || f.LinesRemoved == nil:
		return ""
	}
	return fmt.Sprintf("+%d -%d", *f.LinesAdded, *f.LinesRemoved)
}

// shortID is a commit's id as git shortens it: its first seven characters.
func shortID(id string) string {
	if len(id) > 7 {
		return id[:7]
	}
	return id
}

// chooseFlag gathers --choose PATH=machine|sandbox|both: what each file's conflict comes to. A path may hold an =, so
// the choice is what follows the last one.
type chooseFlag map[string]string

func (c chooseFlag) String() string { return labelsOf(c) }

func (c chooseFlag) Set(v string) error {
	at := strings.LastIndex(v, "=")
	if at > 0 {
		switch v[at+1:] {
		case api.ConflictMachine, api.ConflictSandbox, api.ConflictBoth:
			c[v[:at]] = v[at+1:]
			return nil
		}
	}
	return errors.New("give it as PATH=machine, PATH=sandbox or PATH=both")
}

func (a *app) sandboxApply(ctx context.Context, args []string) error {
	fs := a.flags("sandbox apply", "wm sandbox apply <sandbox> [flags]", "Copy a sandbox's changes into the machine it was made "+
		"from at once, all of it or none, and delete the sandbox. Where the machine changed the same file meanwhile, text changed in "+
		"other places is merged. Where the same lines clash, or a file that is not text was changed on both sides, nothing lands: the "+
		"files are listed, and wm sandbox update brings the machine's files into the sandbox, marked where they clash, to fix and "+
		"apply again. Commits made in the sandbox arrive as commits, on the branch sandbox/<name> of the machine's repository, and "+
		"the machine's own branch is taken up to them when it has not moved. The machine's person can undo an apply for 24 hours "+
		"(wm sandbox undo).")
	onConflict := fs.String("on-conflict", "", "what a conflict comes to: `stop` (nothing is written; the default), machine (its file "+
		"stays as it is), sandbox (the sandbox's is written over it) or both (a text file gets both, between conflict markers; any "+
		"other keeps the machine's, with the sandbox's beside it as <name>.sandbox)")
	choose := chooseFlag{}
	fs.Var(choose, "choose", "what one file's conflict comes to, before --on-conflict: `PATH=machine`, PATH=sandbox or PATH=both; repeat for more")
	dryRun := fs.Bool("dry-run", false, "write nothing; say what would be done")
	keep := fs.Bool("keep", false, "keep the sandbox once its changes are applied")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which sandbox"); err != nil {
		return err
	}
	switch *onConflict {
	case "", api.ConflictStop, api.ConflictMachine, api.ConflictSandbox, api.ConflictBoth:
	default:
		return usagef("--on-conflict is stop, machine, sandbox or both")
	}
	c, id, err := a.machine(ctx, words[0])
	if err != nil {
		return err
	}
	req := api.SandboxApply{OnConflict: *onConflict, DryRun: *dryRun, Keep: *keep}
	if len(choose) > 0 {
		req.Choose = choose
	}
	done, err := c.ApplySandbox(ctx, id, req)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		if err := a.printJSON(done); err != nil {
			return err
		}
	case a.quiet:
		for _, f := range done.Applied {
			fmt.Fprintln(a.stdout, f.Path)
		}
		for _, x := range done.Conflicts {
			if x.Settled == nil {
				fmt.Fprintln(a.stdout, x.Path)
			}
		}
	default:
		if err := appliedSummary(a.stdout, done); err != nil {
			return err
		}
		switch done.State {
		case api.ApplyApplied:
			after := "the sandbox is kept"
			if done.SandboxDeleted {
				after = "the sandbox is deleted"
			}
			fmt.Fprintf(a.stdout, "%s to %s; %s.", appliedLine(done), done.Machine, after)
			if done.Apply != nil && done.UndoUntil != nil {
				fmt.Fprintf(a.stdout, " Its person can undo it until %s: wm sandbox undo %s %s.", done.UndoUntil.Local().Format("Mon 15:04"), done.Machine, *done.Apply)
			}
			fmt.Fprintln(a.stdout)
		case api.ApplyChecked:
			fmt.Fprintf(a.stdout, "Nothing was written: %s would be applied to %s.\n", plural(len(done.Applied), "file"), done.Machine)
		}
	}
	if done.State == api.ApplyConflicts {
		return conflictsError(done)
	}
	return nil
}

// appliedLine is what an apply wrote, in a few words: its files and, where there were any, its commits.
func appliedLine(done *api.SandboxApplied) string {
	line := "Applied " + plural(len(done.Applied), "file")
	commits := 0
	for _, k := range done.Commits {
		if k.KeptAs != nil {
			commits += k.Count
		}
	}
	if commits > 0 {
		line += " and " + plural(commits, "commit")
	}
	return line
}

// appliedSummary writes the files an apply wrote into the machine, or would, each with how it changed - merged with the
// machine's own changes to it, where it was - and each conflict, with why and what it came to.
func appliedSummary(w io.Writer, done *api.SandboxApplied) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, f := range done.Applied {
		line := f.Change + "\t" + cell(f.Path)
		if f.Merged {
			line += "\tmerged with the machine's changes"
		}
		fmt.Fprintln(tw, line)
	}
	for _, x := range done.Conflicts {
		fmt.Fprintf(tw, "conflict\t%s\t%s: %s\n", cell(x.Path), cell(x.Why), settledWords(x.Settled))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if done.Clash != nil {
		for _, f := range done.Clash.Files {
			for _, r := range f.Regions {
				fmt.Fprintf(w, "%s, lines %d to %d: the sandbox has %s; the machine has %s\n", cell(f.Path), r.Line, r.EndLine, quoted(r.Sandbox), quoted(r.Machine))
			}
			if f.MachineDiff != nil && *f.MachineDiff != "" {
				fmt.Fprintf(w, "The machine's own change to %s:\n%s\n", cell(f.Path), *f.MachineDiff)
				if f.MachineDiffCut {
					fmt.Fprintln(w, "(cut at 200 lines)")
				}
			}
		}
		if len(done.Clash.CameIn) > 0 {
			fmt.Fprintf(w, "Came in from the machine: %s\n", strings.Join(done.Clash.CameIn, ", "))
		}
	}
	return nil
}

// quoted says a region's lines on one line.
func quoted(lines []string) string {
	if len(lines) == 0 {
		return "nothing"
	}
	return `"` + strings.Join(lines, `" / "`) + `"`
}

// settledWords is what a conflict came to, as a person reads it.
func settledWords(settled *string) string {
	if settled == nil {
		return "choose what it comes to"
	}
	switch *settled {
	case api.ConflictMachine:
		return "the machine's file kept"
	case api.ConflictSandbox:
		return "the sandbox's file written"
	case api.ConflictBoth:
		return "both kept"
	}
	return *settled
}

// conflictsError is an apply that wrote nothing for its conflicts, and how to choose what they come to.
func conflictsError(done *api.SandboxApplied) error {
	held := 0
	for _, x := range done.Conflicts {
		if x.Settled == nil {
			held++
		}
	}
	if done.Clash != nil && done.Clash.Next != "" {
		return fmt.Errorf("nothing landed, for %s; the sandbox %s is up to date with the machine and kept, and the clashing lines are marked. %s",
			plural(held, "clash"), done.Sandbox, done.Clash.Next)
	}
	return fmt.Errorf("nothing landed, for %s; the sandbox %s is kept. Run wm sandbox update %s, fix the files it marks, and apply again "+
		"(or choose for each with --choose PATH=machine, PATH=sandbox or PATH=both, or for them all with --on-conflict machine, sandbox or both)",
		plural(held, "clash"), done.Sandbox, done.Sandbox)
}

func (a *app) sandboxUpdate(ctx context.Context, args []string) error {
	fs := a.flags("sandbox update", "wm sandbox update <sandbox>", "Bring the machine's latest files into a sandbox, merged with the "+
		"sandbox's own changes, and set the sandbox's start to that point. Where the same lines clash, they are marked as git marks them "+
		"and the file is listed: fix those files in the sandbox, then apply again. Text changed in other places is merged. The "+
		"machine's own commits do not come into the sandbox.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which sandbox"); err != nil {
		return err
	}
	c, id, err := a.machine(ctx, words[0])
	if err != nil {
		return err
	}
	done, err := c.UpdateSandbox(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(done)
	case a.quiet:
		for _, k := range done.Clashes {
			fmt.Fprintln(a.stdout, k.Path)
		}
		return nil
	}
	tw := tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
	for _, u := range done.Updated {
		fmt.Fprintf(tw, "%s\t%s\n", u.Change, cell(u.Path))
	}
	for _, k := range done.Clashes {
		fmt.Fprintf(tw, "clash\t%s\t%s\n", cell(k.Path), cell(k.Why))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintln(a.stdout, done.Message)
	return nil
}

func (a *app) sandboxApplies(ctx context.Context, args []string) error {
	fs := a.flags("sandbox applies", "wm sandbox applies <machine>", "List what sandboxes applied to a machine, newest first, and which "+
		"can still be undone (for 24 hours).")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which machine"); err != nil {
		return err
	}
	c, id, err := a.machine(ctx, words[0])
	if err != nil {
		return err
	}
	list, err := c.ListApplies(ctx, id)
	if err != nil {
		return err
	}
	if a.json {
		return a.printJSON(list)
	}
	tw := tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
	for _, x := range list.Data {
		agent := "an agent"
		if x.Agent != nil {
			agent = x.Agent.Name
		}
		state := x.State
		if x.CanUndo {
			state = "can be undone until " + x.UndoUntil.Local().Format("Mon 15:04")
		}
		fmt.Fprintf(tw, "%s\t%s: %s\t%s\n", x.ID, cell(agent), x.Summary, state)
	}
	return tw.Flush()
}

func (a *app) sandboxUndo(ctx context.Context, args []string) error {
	fs := a.flags("sandbox undo", "wm sandbox undo <machine> <apply> [--put-back PATH]...", "Put back what an apply wrote into a machine, "+
		"for 24 hours after it - its files, and the machine's branch where the apply took it up to the sandbox's commits. A file you "+
		"changed since is left as it is and listed, unless --put-back names it.")
	var putBack listFlag
	fs.Var(&putBack, "put-back", "put this file (work/...) back even though it changed since; repeat for more")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which machine and which apply"); err != nil {
		return err
	}
	c, id, err := a.machine(ctx, words[0])
	if err != nil {
		return err
	}
	done, err := c.UndoApply(ctx, id, words[1], putBack)
	if err != nil {
		return err
	}
	if a.json {
		return a.printJSON(done)
	}
	for _, l := range done.Left {
		fmt.Fprintf(a.stdout, "left\t%s\t%s\n", cell(l.Path), cell(l.Why))
	}
	fmt.Fprintln(a.stdout, done.Message)
	return nil
}

func (a *app) sandboxSave(ctx context.Context, args []string) error {
	fs := a.flags("sandbox save", "wm sandbox save <sandbox>", "Save a sandbox as it is now - its memory and its files, its programs "+
		"running - as a point to rewind it to (wm sandbox rewind). It stands still for a few milliseconds.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which sandbox"); err != nil {
		return err
	}
	c, id, err := a.machine(ctx, words[0])
	if err != nil {
		return err
	}
	sv, err := c.SaveSandbox(ctx, id)
	if err != nil {
		return err
	}
	if a.json {
		return a.printJSON(sv)
	}
	return a.printSaves([]api.SandboxSave{*sv})
}

func (a *app) sandboxSaves(ctx context.Context, args []string) error {
	fs := a.flags("sandbox saves", "wm sandbox saves <sandbox>", "List a sandbox's saves, oldest first.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which sandbox"); err != nil {
		return err
	}
	c, id, err := a.machine(ctx, words[0])
	if err != nil {
		return err
	}
	list, err := c.ListSandboxSaves(ctx, id)
	if err != nil {
		return err
	}
	if list.Data == nil {
		list.Data = []api.SandboxSave{}
	}
	return a.printSaves(list.Data)
}

func (a *app) printSaves(list []api.SandboxSave) error {
	switch {
	case a.json:
		return a.printJSON(list)
	case a.quiet:
		for _, sv := range list {
			fmt.Fprintln(a.stdout, sv.ID)
		}
		return nil
	}
	t := a.table("SAVE", "SANDBOX", "MADE", "NOTE")
	for _, sv := range list {
		note := ""
		if sv.BeforeRewind {
			note = "made by a rewind, just before it"
		}
		t.row(sv.ID, sv.Sandbox, sv.CreatedAt.UTC().Format("2006-01-02 15:04:05 UTC"), note)
	}
	return t.flush()
}

func (a *app) sandboxRewind(ctx context.Context, args []string) error {
	fs := a.flags("sandbox rewind", "wm sandbox rewind <sandbox> <save>", "Rewind a sandbox to one of its saves: its memory and its "+
		"files go back to the save, its programs carrying on from there. It is saved first, as it stands: rewind to that save to "+
		"undo it.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which sandbox, and the save to rewind it to"); err != nil {
		return err
	}
	c, id, err := a.machine(ctx, words[0])
	if err != nil {
		return err
	}
	done, err := c.RewindSandbox(ctx, id, words[1])
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(done)
	case a.quiet:
		fmt.Fprintln(a.stdout, done.Before.ID)
		return nil
	}
	fmt.Fprintf(a.stdout, "Rewound %s to %s. As it stood is saved as %s: wm sandbox rewind %s %s undoes it.\n",
		done.Sandbox, done.Save, done.Before.ID, done.Sandbox, done.Before.ID)
	return nil
}

func (a *app) sandboxKeep(ctx context.Context, args []string) error {
	fs := a.flags("sandbox keep", "wm sandbox keep <sandbox>...", "Give sandboxes another 24 hours. A sandbox nothing is done in for 24 hours "+
		"is deleted; in the last hour before, wm sandbox get says when.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, -1, "which sandboxes"); err != nil {
		return err
	}
	c, ids, err := a.machines(ctx, words)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := c.KeepSandbox(ctx, id); err != nil {
			return err
		}
		fmt.Fprintln(a.stdout, id)
	}
	return nil
}

func (a *app) sandboxRemove(ctx context.Context, args []string) error {
	fs := a.flags("sandbox rm", "wm sandbox rm [--yes] <sandbox>...", "Delete sandboxes, their files and their saves: nothing of "+
		"them reaches the machines they were made from. This cannot be undone.")
	yes := fs.Bool("yes", false, "delete without being asked")
	fs.BoolVar(yes, "y", false, "delete without being asked")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, -1, "which sandboxes"); err != nil {
		return err
	}
	c, ids, err := a.machines(ctx, words)
	if err != nil {
		return err
	}
	if !*yes {
		ok, err := a.confirm(fmt.Sprintf("Delete %s with its changes and its saves?", strings.Join(ids, ", ")))
		if err != nil {
			return err
		}
		if !ok {
			return errNothingDone
		}
	}
	for _, id := range ids {
		if err := c.DeleteSandbox(ctx, id); err != nil {
			return err
		}
		fmt.Fprintln(a.stdout, id)
	}
	return nil
}

// wm run <machine> --sandbox -- <command> makes a sandbox of the machine and runs the command in it: at a terminal in a
// terminal of its own, as wm ssh does, then asks whether to apply what it changed; elsewhere through exec, as wm exec does,
// applying its changes only with --apply. wm's own words go to stderr, so that stdout is the command's alone.
func (a *app) runCmd(ctx context.Context, args []string) error {
	fs := a.flags("run", "wm run <machine> --sandbox [flags] -- <command> [args...]", "Run a command in a sandbox of a machine - a "+
		"fork of it, without its secrets - then see what it changed. At a terminal the command gets a terminal of its own, as "+
		"in wm ssh, and wm then asks whether to apply its changes to the machine. Elsewhere it runs as wm exec runs one, and its "+
		"changes are applied only with --apply, once it has ended with exit code 0. It runs as the machine runs its commands: as "+
		"root on a machine made with --root, else as its user. A sandbox not applied is kept, to apply or delete later. wm exits "+
		"with the command's exit code.")
	sandbox := fs.Bool("sandbox", false, "run it in a sandbox of the machine (needed, for now)")
	agent := fs.String("agent", "", "who works in it, by the `name` people know it by, such as codex: the dashboard shows its mark beside the sandbox")
	doing := fs.String("doing", "", "what it is doing, in a few `words`, shown beside the sandbox")
	apply := fs.Bool("apply", false, "away from a terminal: apply its changes to the machine once the command has ended with exit code 0")
	keep := fs.Bool("keep", false, "keep the sandbox once its changes are applied")
	machine, words, err := runHead(fs, args)
	if err != nil {
		return err
	}
	switch {
	case !*sandbox:
		return usagef("wm run needs --sandbox: to run in the machine itself, use wm exec")
	case machine == "":
		return usagef("say which machine: wm run <machine> --sandbox -- <command> [args...]")
	case len(words) == 0:
		return usagef("say what to run: wm run %s --sandbox -- <command> [args...]", machine)
	}
	c, id, err := a.machine(ctx, machine)
	if err != nil {
		return err
	}
	sb, err := c.CreateSandbox(ctx, id, api.SandboxCreate{Agent: *agent, Doing: *doing})
	if err != nil {
		return err
	}
	if !a.quiet {
		fmt.Fprintf(a.stderr, "wm: running in %s, a sandbox of %s\n", sb.ID, machine)
	}
	if sb.State == api.StateStarting {
		if _, err := a.waitFor(ctx, c, sb.ID, api.StateRunning, time.Now().Add(10*time.Minute)); err != nil {
			a.sayKept(sb.ID, machine)
			return err
		}
	}
	if isTerminal(a.stdin) && isTerminal(a.stdout) {
		return a.runAtTerminal(ctx, c, sb.ID, machine, words, *keep)
	}
	return a.runAway(ctx, c, sb.ID, machine, words, *apply, *keep)
}

// runHead reads wm run's words as parseHead reads wm exec's - its flags, the machine, then the command, after `--` when flags
// come between the two - except that a command with no machine before its `--` is never taken for the machine: the machine
// is "" then.
func runHead(fs *flag.FlagSet, args []string) (machine string, words []string, err error) {
	if err := fs.Parse(args); err != nil {
		return "", nil, flagError(err)
	}
	rest := fs.Args()
	if used := len(args) - len(rest); len(rest) == 0 || used > 0 && args[used-1] == "--" {
		return "", rest, nil
	}
	return parseHead(fs, rest)
}

// runAway runs a command in a sandbox away from a terminal, through exec: what it wrote printed as wm exec prints it, then
// what it changed, then the changes applied - with --apply, once it has ended with exit code 0 - or the sandbox kept.
func (a *app) runAway(ctx context.Context, c *api.Client, sandbox, machine string, words []string, apply, keep bool) error {
	// the bytes as they came, unless JSON is asked for, where text reads better (as wm exec)
	res, err := c.Exec(ctx, sandbox, api.ExecRequest{Command: words, BinaryOutput: !a.json})
	if err != nil {
		a.sayKept(sandbox, machine)
		return err
	}
	ran := a.printRun(res)
	var exit *exitError
	if ran != nil && !errors.As(ran, &exit) {
		a.sayKept(sandbox, machine)
		return ran
	}
	ch, err := c.GetSandboxChanges(ctx, sandbox, false)
	if err != nil {
		a.sayKept(sandbox, machine)
		return err
	}
	if !a.quiet {
		if err := changesSummary(a.stderr, ch); err != nil {
			return err
		}
	}
	switch {
	case !apply:
		a.sayKept(sandbox, machine)
		return ran
	case res.ExitCode != 0:
		fmt.Fprintf(a.stderr, "wm: the command ended with exit code %d, so its changes are not applied\n", res.ExitCode)
		a.sayKept(sandbox, machine)
		return ran
	}
	if err := a.applyRun(ctx, c, sandbox, machine, keep); err != nil {
		return err
	}
	return ran
}

// runAtTerminal runs a command in a sandbox in a terminal of its own, as wm ssh does, then says what it changed and asks
// whether to apply that to the machine: yes applies it (and the sandbox is deleted, unless --keep), no keeps the sandbox.
func (a *app) runAtTerminal(ctx context.Context, c *api.Client, sandbox, machine string, words []string, keep bool) error {
	// (what is typed is read through one reader, so that a key the terminal's last read waited for, once its command has
	// ended, reaches the question rather than the terminal)
	keys := newKeyboard(a.stdin)
	typing, stop := context.WithCancel(ctx)
	ran := a.onTerminalFrom(ctx, keys.reader(typing), func(cols, rows int) (*api.Terminal, error) {
		return c.OpenTerminal(ctx, sandbox, api.TerminalOptions{Command: words, Cols: cols, Rows: rows, Term: a.getenv("TERM")})
	})
	stop()
	var exit *exitError
	if ran != nil && !errors.As(ran, &exit) {
		a.sayKept(sandbox, machine)
		return ran
	}
	ch, err := c.GetSandboxChanges(ctx, sandbox, false)
	if err != nil {
		a.sayKept(sandbox, machine)
		return err
	}
	if err := changesSummary(a.stderr, ch); err != nil {
		return err
	}
	a.in = bufio.NewReader(keys.reader(ctx))
	yes, err := a.confirm("Apply these changes to " + machine + "?")
	if err != nil || !yes {
		a.sayKept(sandbox, machine)
		if err != nil {
			return err
		}
		return ran
	}
	if err := a.applyRun(ctx, c, sandbox, machine, keep); err != nil {
		return err
	}
	return ran
}

// applyRun applies what a command run by wm run changed, and says what came of it on stderr: stdout is the command's.
func (a *app) applyRun(ctx context.Context, c *api.Client, sandbox, machine string, keep bool) error {
	done, err := c.ApplySandbox(ctx, sandbox, api.SandboxApply{Keep: keep})
	if err != nil {
		a.sayKept(sandbox, machine)
		return err
	}
	if done.State == api.ApplyConflicts {
		if err := appliedSummary(a.stderr, done); err != nil {
			return err
		}
		return conflictsError(done)
	}
	after := "the sandbox is deleted"
	if !done.SandboxDeleted {
		after = "the sandbox " + sandbox + " is kept"
	}
	fmt.Fprintf(a.stderr, "wm: %s to %s; %s\n", strings.ToLower(appliedLine(done)[:1])+appliedLine(done)[1:], machine, after)
	return nil
}

// sayKept says that a sandbox is kept, and how to apply its changes or delete it.
func (a *app) sayKept(sandbox, machine string) {
	fmt.Fprintf(a.stderr, "wm: the sandbox %s is kept: wm sandbox apply %s applies its changes to %s, and wm sandbox rm %s deletes it\n",
		sandbox, sandbox, machine, sandbox)
}

// keyboard reads what is typed in a goroutine of its own, from the first time it is asked to, so that a read given up loses
// nothing: what is typed while wm run's terminal is open goes to the terminal, and what is typed once it has ended goes to
// the question asked then - not to the terminal's last read, which would wait for a key and send it nowhere.
type keyboard struct {
	from   io.Reader
	start  sync.Once
	chunks chan []byte
	err    error // why the reading ended, once chunks is closed
}

func newKeyboard(from io.Reader) *keyboard {
	return &keyboard{from: from, chunks: make(chan []byte)}
}

func (k *keyboard) read() {
	for {
		buf := make([]byte, 32<<10)
		n, err := k.from.Read(buf)
		if n > 0 {
			k.chunks <- buf[:n]
		}
		if err != nil {
			k.err = err
			close(k.chunks)
			return
		}
	}
}

// reader is what is typed, until ctx ends: a read answers ctx's error then, and leaves what is typed next to the next
// reader.
func (k *keyboard) reader(ctx context.Context) io.Reader { return &keyboardReader{k: k, ctx: ctx} }

type keyboardReader struct {
	k    *keyboard
	ctx  context.Context
	left []byte // what a read was given and could not hold
}

func (r *keyboardReader) Read(p []byte) (int, error) {
	r.k.start.Do(func() { go r.k.read() })
	if len(r.left) == 0 {
		if err := r.ctx.Err(); err != nil {
			return 0, err
		}
		select {
		case <-r.ctx.Done():
			return 0, r.ctx.Err()
		case b, ok := <-r.k.chunks:
			if !ok {
				return 0, r.k.err
			}
			r.left = b
		}
	}
	n := copy(p, r.left)
	r.left = r.left[n:]
	return n, nil
}

func (a *app) sandboxLog(ctx context.Context, args []string) error {
	fs := a.flags("sandbox log", "wm sandbox log <sandbox>", "What the agent did in a sandbox: its last 200 commands, jobs and files, "+
		"oldest first, each with its time, how it ended and the end of what it wrote.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which sandbox"); err != nil {
		return err
	}
	c, ids, err := a.machines(ctx, words)
	if err != nil {
		return err
	}
	out, err := c.SandboxLog(ctx, ids[0])
	if err != nil {
		return err
	}
	for _, l := range out.Lines {
		fmt.Fprintln(a.stdout, l)
	}
	return nil
}
