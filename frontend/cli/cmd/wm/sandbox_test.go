package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
)

// A sandbox is made of a machine named by its name - with the machine's files, who works in it and what it is doing - then
// shown, as a machine is too, and listed under its machine; a second gets the machine's secrets and an internet of its own;
// a sandbox of a sandbox is refused in the API's words; and both are deleted, asked first, the machine staying.
func TestASandboxIsMadeShownListedAndDeleted(t *testing.T) {
	h := newHarness(t)
	box := h.api.AddMachine("box", api.StateRunning)
	h.api.SetFile(box.ID, "work/app/main.py", []byte("print(1)\n"))
	r := h.wm("", "sandbox", "new", "box", "--agent", "codex", "--doing", "fix the tests", "-q").must(t, 0)
	id := strings.TrimSpace(r.stdout)
	sb, ok := h.api.Machine(id)
	if !ok || sb.Name != "box-sandbox" || sb.Sandbox == nil || sb.Sandbox.Machine != box.ID || sb.Sandbox.Agent == nil ||
		sb.Sandbox.Agent.Name != "codex" || len(sb.Secrets) != 0 {
		t.Fatalf("the sandbox: %+v", sb)
	}
	if got, _ := h.api.File(id, "work/app/main.py"); string(got) != "print(1)\n" {
		t.Fatalf("its files are the machine's: %q", got)
	}
	if sent, _ := h.api.Last(http.MethodPost, "/v1/machines/"+box.ID+"/sandboxes"); string(sent.Body) != `{"agent":"codex","doing":"fix the tests","wait_s":60}` ||
		sent.Header.Get("Idempotency-Key") == "" {
		t.Fatalf("sent %s", sent.Body)
	}

	// shown by its name, as a machine is; and as a machine, it says what it is a sandbox of
	r = h.wm("", "sandbox", "get", "box-sandbox").must(t, 0)
	for _, want := range []string{"id:", id, "sandbox of:", box.ID, "agent:", "codex", "doing:", "fix the tests", "secrets:", "none", "internet:"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q in:\n%s", want, r.stdout)
		}
	}
	if r := h.wm("", "machines", "get", id).must(t, 0); !strings.Contains(r.stdout, "sandbox of:") || !strings.Contains(r.stdout, box.ID) {
		t.Fatalf("as a machine:\n%s", r.stdout)
	}

	// a second, with the machine's secrets and its own internet, says how it was made
	var made api.Sandbox
	r = h.wm("", "sandbox", "new", box.ID, "--name", "spare", "--secrets", "--internet", "closed", "--json").must(t, 0)
	if err := json.Unmarshal([]byte(r.stdout), &made); err != nil || made.Name != "spare" || !made.Secrets || made.Network.Internet != "closed" ||
		made.Live == nil || !*made.Live || made.Machine != box.ID {
		t.Fatalf("json %v: %s", err, r.stdout)
	}
	r = h.wm("", "sandbox", "new", "box", "--name", "third").must(t, 0)
	if !strings.Contains(r.stdout, "copied:") || !strings.Contains(r.stdout, "ready in:") || !strings.Contains(r.stderr, "then see what changed: wm sandbox changes ") {
		t.Fatalf("stdout:\n%s\nstderr:\n%s", r.stdout, r.stderr)
	}
	h.wm("", "sandbox", "rm", "--yes", "third").must(t, 0)

	// listed under its machine, newest first
	r = h.wm("", "sandbox", "ls", "box").must(t, 0)
	rows := lines(r.stdout)
	if len(rows) != 3 || !strings.HasPrefix(rows[0], "ID ") || !strings.HasPrefix(rows[1], made.ID+" ") || !strings.HasPrefix(rows[2], id+" ") ||
		!strings.Contains(rows[2], "codex") || !strings.Contains(rows[2], "fix the tests") {
		t.Fatalf("ls:\n%s", r.stdout)
	}
	if r := h.wm("", "sandbox", "ls", "box", "-q").must(t, 0); r.stdout != made.ID+"\n"+id+"\n" {
		t.Fatalf("quiet %q", r.stdout)
	}

	// a sandbox of a sandbox is refused
	if r := h.wm("", "sandbox", "new", "spare").must(t, 1); !strings.Contains(r.stderr, "is a sandbox itself") {
		t.Fatalf("stderr %q", r.stderr)
	}

	// deleted, asked first; the machine stays
	if r := h.wm("", "sandbox", "rm", id).must(t, 2); !strings.Contains(r.stderr, "add --yes") {
		t.Fatalf("stderr %q", r.stderr)
	}
	if r := h.wm("", "sandbox", "rm", "--yes", "box-sandbox", "spare").must(t, 0); r.stdout != id+"\n"+made.ID+"\n" {
		t.Fatalf("stdout %q", r.stdout)
	}
	if _, ok := h.api.Machine(id); ok {
		t.Fatal("deleted")
	}
	if _, ok := h.api.Machine(box.ID); !ok {
		t.Fatal("the machine stays")
	}
	if r := h.wm("", "sandbox", "ls", "box", "--json").must(t, 0); strings.TrimSpace(r.stdout) != "[]" {
		t.Fatalf("none left: %q", r.stdout)
	}
}

// A sandbox in its last hour before it is deleted for being quiet says when; wm sandbox keep gives it another day.
func TestASandboxNearItsEndSaysSoAndIsKept(t *testing.T) {
	h := newHarness(t)
	h.api.AddMachine("box", api.StateRunning)
	id := strings.TrimSpace(h.wm("", "sandbox", "new", "box", "-q").must(t, 0).stdout)
	if r := h.wm("", "sandbox", "get", id).must(t, 0); strings.Contains(r.stdout, "deleted:") {
		t.Fatalf("a new sandbox says it is to be deleted:\n%s", r.stdout)
	}
	h.api.DeleteSoon(id, time.Now().Add(40*time.Minute))
	r := h.wm("", "sandbox", "get", id).must(t, 0)
	if !strings.Contains(r.stdout, "deleted:") || !strings.Contains(r.stdout, "wm sandbox keep "+id) {
		t.Fatalf("near its end:\n%s", r.stdout)
	}
	if r := h.wm("", "sandbox", "keep", "box-sandbox").must(t, 0); r.stdout != id+"\n" {
		t.Fatalf("keep: %q", r.stdout)
	}
	if h.api.Kept(id) != 1 {
		t.Fatal("not kept")
	}
	if r := h.wm("", "sandbox", "get", id).must(t, 0); strings.Contains(r.stdout, "deleted:") {
		t.Fatalf("kept, and still said:\n%s", r.stdout)
	}
	h.wm("", "sandbox", "keep").must(t, 2)
}

// What is asked of wm sandbox wrongly is told, and nothing is called; its help is there.
func TestSandboxUsageAndHelp(t *testing.T) {
	h := newHarness(t)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"sandbox", "new", "--copy", "live"}, "--secrets and --copy are of a machine's sandbox"},
		{[]string{"sandbox", "new", "a", "b"}, "too many words: b"},
		{[]string{"sandbox", "new", "box", "--wait", "11m"}, "--wait is 0s to 10m"},
		{[]string{"sandbox", "new", "box", "--allow", "example.com"}, "--allow needs --internet allowed"},
		{[]string{"sandbox", "changes"}, "say which sandbox"},
		{[]string{"sandbox", "apply", "x", "--on-conflict", "mine"}, "--on-conflict is stop, machine, sandbox or both"},
		{[]string{"sandbox", "apply", "x", "--choose", "work/a.txt=theirs"}, "give it as PATH=machine, PATH=sandbox or PATH=both"},
		{[]string{"sandbox", "rewind", "x"}, "say which sandbox, and the save to rewind it to"},
		{[]string{"sandbox", "rm"}, "say which sandboxes"},
		{[]string{"sandbox", "nope"}, `no command "nope" in wm sandbox`},
	} {
		if r := h.wm("", c.args...).must(t, 2); !strings.Contains(r.stderr, c.want) {
			t.Fatalf("%v: stderr %q, want %q", c.args, r.stderr, c.want)
		}
	}
	if len(h.api.Requests()) != 0 {
		t.Fatal("a command that is not right calls nothing")
	}
	if r := h.wm("", "sandbox").must(t, 2); !strings.Contains(r.stderr, "Usage: wm sandbox <command>") {
		t.Fatalf("stderr %q", r.stderr)
	}
	read := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	for args, want := range map[string]string{
		"-h":               "sandbox a fork of a machine for an agent to work in",
		"help sandbox":     "apply <sandbox> copy its changes into the machine, and delete the sandbox",
		"sandbox -h":       "rewind <sandbox> <save> rewind it to one of its saves",
		"sandbox apply -h": "--choose PATH=machine what one file's conflict comes to, before --on-conflict",
		"sandbox new -h":   "--wait duration how long to wait for it to run, at most 10m; still being made then, it is shown starting and goes on being made (1m0s)",
		"run -h":           "Usage: wm run <machine> --sandbox [flags] -- <command> [args...]",
	} {
		if r := h.wm("", strings.Fields(args)...).must(t, 0); !strings.Contains(read(r.stdout), want) {
			t.Fatalf("wm %s:\n%s", args, r.stdout)
		}
	}
}

// A sandbox's changes: each repository with its branch, each file with its lines added and removed, the files outside any
// repository - but not installed packages - then the lines; --no-diff asks for none of them, --json is the API's answer,
// -q the paths alone, and nothing changed says so.
func TestASandboxsChangesAreSaidInShortThenLineByLine(t *testing.T) {
	h := newHarness(t)
	box := h.api.AddMachine("box", api.StateRunning)
	h.api.SetFile(box.ID, "work/app/.git/HEAD", []byte("ref: refs/heads/main\n"))
	h.api.SetFile(box.ID, "work/app/cart.py", []byte("a\nb\nc\n"))
	h.api.SetFile(box.ID, "work/app/old.py", []byte("x\n"))
	id := strings.TrimSpace(h.wm("", "sandbox", "new", "box", "-q").must(t, 0).stdout)
	if r := h.wm("", "sandbox", "changes", id).must(t, 0); r.stdout != "No changes.\n" {
		t.Fatalf("nothing changed: %q", r.stdout)
	}
	h.api.SetFile(id, "work/app/cart.py", []byte("a\nB\nc\n"))
	h.api.DeleteFile(id, "work/app/old.py")
	h.api.SetFile(id, "work/notes.txt", []byte("todo\n"))
	h.api.SetFile(id, "work/app/node_modules/x/index.js", []byte("left out\n"))

	r := h.wm("", "sandbox", "changes", id).must(t, 0)
	read := strings.Join(strings.Fields(r.stdout), " ")
	for _, want := range []string{"work/app · branch main modified work/app/cart.py +1 -1 deleted work/app/old.py +0 -1",
		"outside any repository added work/notes.txt", "diff --git a/cart.py b/cart.py", "-b +B", "+++ /dev/null -x"} {
		if !strings.Contains(read, want) {
			t.Fatalf("no %q in:\n%s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "node_modules") {
		t.Fatalf("installed packages are left out:\n%s", r.stdout)
	}

	r = h.wm("", "sandbox", "changes", "box-sandbox", "--no-diff").must(t, 0)
	if strings.Contains(r.stdout, "diff --git") || !strings.Contains(r.stdout, "work/app/cart.py") {
		t.Fatalf("--no-diff:\n%s", r.stdout)
	}
	if sent, _ := h.api.Last(http.MethodGet, "/v1/sandboxes/"+id+"/changes"); sent.Query.Get("diff") != "false" {
		t.Fatalf("asked %v", sent.Query)
	}

	var ch api.SandboxChanges
	if r := h.wm("", "sandbox", "changes", id, "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &ch) != nil || ch.Machine != box.ID ||
		len(ch.Repositories) != 1 || ch.Repositories[0].Branch == nil || *ch.Repositories[0].Branch != "main" ||
		len(ch.Repositories[0].Files) != 2 || len(ch.Files) != 1 || ch.Repositories[0].Diff == "" {
		t.Fatalf("json: %s", r.stdout)
	}
	if r := h.wm("", "sandbox", "changes", id, "-q").must(t, 0); r.stdout != "work/app/cart.py\nwork/app/old.py\nwork/notes.txt\n" {
		t.Fatalf("quiet %q", r.stdout)
	}
}

// Applying a sandbox writes its changes into the machine and deletes it. Where the machine changed the same file meanwhile,
// other lines merge, and the same lines are a conflict that writes nothing until it is chosen - for one file, or for all -
// which a dry run shows first; one kept once applied stays.
func TestApplyingASandboxWaitsForItsConflictsToBeChosen(t *testing.T) {
	h := newHarness(t)
	box := h.api.AddMachine("box", api.StateRunning)
	h.api.SetFile(box.ID, "work/app/.git/HEAD", []byte("ref: refs/heads/main\n"))
	h.api.SetFile(box.ID, "work/app/cart.py", []byte("a\nb\nc\n"))
	h.api.SetFile(box.ID, "work/app/README.md", []byte("hello\n"))
	id := strings.TrimSpace(h.wm("", "sandbox", "new", "box", "-q").must(t, 0).stdout)
	h.api.SetFile(id, "work/app/cart.py", []byte("a\nB\nc\n"))
	h.api.SetFile(id, "work/app/README.md", []byte("hello from the sandbox\n"))
	h.api.SetFile(id, "work/app/new.py", []byte("new\n"))
	// meanwhile the machine changed another line of the cart, and the same line of the readme
	h.api.SetFile(box.ID, "work/app/cart.py", []byte("a\nb\nC\n"))
	h.api.SetFile(box.ID, "work/app/README.md", []byte("hello from the machine\n"))

	r := h.wm("", "sandbox", "apply", id).must(t, 1)
	if read := strings.Join(strings.Fields(r.stdout), " "); !strings.HasPrefix(read, "conflict work/app/README.md both changed the same lines: choose what it comes to") ||
		!strings.Contains(r.stderr, "wm: nothing landed, for 1 clash; the sandbox "+id+" is up to date with the machine and kept, and the clashing lines are marked. Fix the marked lines in app/README.md, then apply again.") ||
		!strings.Contains(r.stdout, `work/app/README.md, lines 1 to 5: the sandbox has "hello from the sandbox"; the machine has "hello from the machine"`) ||
		!strings.Contains(r.stdout, "+hello from the machine") || !strings.Contains(r.stdout, "Came in from the machine: work/app/cart.py") {
		t.Fatalf("stdout:\n%s\nstderr:\n%s", r.stdout, r.stderr)
	}
	if _, ok := h.api.File(box.ID, "work/app/new.py"); ok {
		t.Fatal("nothing is written while a conflict holds it back")
	}

	// a dry run says what would be done, and writes nothing
	r = h.wm("", "sandbox", "apply", id, "--choose", "work/app/README.md=machine", "--dry-run").must(t, 0)
	read := strings.Join(strings.Fields(r.stdout), " ")
	for _, want := range []string{"modified work/app/cart.py merged with the machine's changes", "added work/app/new.py",
		"conflict work/app/README.md both changed the same lines: the machine's file kept", "Nothing was written: 2 files would be applied to " + box.ID + "."} {
		if !strings.Contains(read, want) {
			t.Fatalf("no %q in:\n%s", want, r.stdout)
		}
	}
	if _, ok := h.api.File(box.ID, "work/app/new.py"); ok {
		t.Fatal("a dry run writes nothing")
	}
	if sent, _ := h.api.Last(http.MethodPost, "/v1/sandboxes/"+id+"/apply"); string(sent.Body) != `{"choose":{"work/app/README.md":"machine"},"dry_run":true}` {
		t.Fatalf("sent %s", sent.Body)
	}

	// chosen for all: the sandbox's readme written, the cart merged, and the sandbox deleted
	r = h.wm("", "sandbox", "apply", id, "--on-conflict", "sandbox").must(t, 0)
	if !strings.Contains(r.stdout, "Applied 3 files to "+box.ID+"; the sandbox is deleted.") {
		t.Fatalf("stdout:\n%s", r.stdout)
	}
	for path, want := range map[string]string{"work/app/cart.py": "a\nB\nC\n", "work/app/README.md": "hello from the sandbox\n", "work/app/new.py": "new\n"} {
		if got, _ := h.api.File(box.ID, path); string(got) != want {
			t.Fatalf("%s: %q", path, got)
		}
	}
	if _, ok := h.api.Machine(id); ok {
		t.Fatal("an applied sandbox is deleted")
	}

	// one kept once applied, its answer as JSON
	other := strings.TrimSpace(h.wm("", "sandbox", "new", "box", "-q").must(t, 0).stdout)
	h.api.SetFile(other, "work/app/README.md", []byte("again\n"))
	var done api.SandboxApplied
	r = h.wm("", "sandbox", "apply", other, "--keep", "--json").must(t, 0)
	if err := json.Unmarshal([]byte(r.stdout), &done); err != nil || done.State != api.ApplyApplied || done.SandboxDeleted || len(done.Applied) != 1 {
		t.Fatalf("json %v: %s", err, r.stdout)
	}
	if got, _ := h.api.File(box.ID, "work/app/README.md"); string(got) != "again\n" {
		t.Fatalf("applied %q", got)
	}
	if _, ok := h.api.Machine(other); !ok {
		t.Fatal("kept")
	}
}

// A sandbox saved, changed and rewound to the save is as it was; the rewind saved it first, so a rewind back undoes it.
func TestASandboxIsSavedAndRewound(t *testing.T) {
	h := newHarness(t)
	h.api.AddMachine("box", api.StateRunning)
	id := strings.TrimSpace(h.wm("", "sandbox", "new", "box", "-q").must(t, 0).stdout)
	h.api.SetFile(id, "work/a.txt", []byte("1"))
	first := strings.TrimSpace(h.wm("", "sandbox", "save", id, "-q").must(t, 0).stdout)
	if !strings.HasPrefix(first, "sv_") {
		t.Fatalf("save %q", first)
	}
	h.api.SetFile(id, "work/a.txt", []byte("2"))
	r := h.wm("", "sandbox", "rewind", id, first).must(t, 0)
	if got, _ := h.api.File(id, "work/a.txt"); string(got) != "1" || !strings.HasPrefix(r.stdout, "Rewound "+id+" to "+first+".") ||
		!strings.Contains(r.stdout, "undoes it") {
		t.Fatalf("rewound to %q:\n%s", got, r.stdout)
	}
	r = h.wm("", "sandbox", "saves", "box-sandbox").must(t, 0)
	rows := lines(r.stdout)
	if len(rows) != 3 || !strings.HasPrefix(rows[0], "SAVE ") || !strings.HasPrefix(rows[1], first+" ") || !strings.Contains(rows[1], id) ||
		!strings.Contains(rows[2], "made by a rewind, just before it") {
		t.Fatalf("saves:\n%s", r.stdout)
	}
	before := strings.Fields(rows[2])[0]
	h.wm("", "sandbox", "rewind", id, before, "-q").must(t, 0)
	if got, _ := h.api.File(id, "work/a.txt"); string(got) != "2" {
		t.Fatalf("undone to %q", got)
	}
	if sent, _ := h.api.Last(http.MethodPost, "/v1/sandboxes/"+id+"/rewind"); string(sent.Body) != `{"save":"`+before+`"}` {
		t.Fatalf("sent %s", sent.Body)
	}
	if r := h.wm("", "sandbox", "rewind", id, "sv_nope").must(t, 1); !strings.Contains(r.stderr, "no such save") {
		t.Fatalf("stderr %q", r.stderr)
	}
	var saves []api.SandboxSave
	if r := h.wm("", "sandbox", "saves", id, "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &saves) != nil || len(saves) != 3 || !saves[2].BeforeRewind {
		t.Fatalf("json: %s", r.stdout)
	}
}

// wm run makes a sandbox of the machine and runs the command in it - its output as wm exec prints it, its exit code wm's -
// then says what it changed: the sandbox kept, and how to apply it; or, with --apply and the command ended with 0, its
// changes in the machine and the sandbox gone. A command that failed has nothing applied. --sandbox is needed for now.
func TestRunInASandboxKeepsOrAppliesWhatItChanged(t *testing.T) {
	h := newHarness(t)
	box := h.api.AddMachine("box", api.StateRunning)
	var ranIn []string
	h.api.Exec = func(machine string, req api.ExecRequest) api.ExecResult {
		ranIn = append(ranIn, machine)
		h.api.SetFile(machine, "work/fixed.txt", []byte("fixed\n"))
		return api.ExecResult{Stdout: "done\n"}
	}
	r := h.wm("", "run", "box", "--sandbox", "--agent", "codex", "--", "make", "fix").must(t, 0)
	if len(ranIn) != 1 || ranIn[0] == box.ID {
		t.Fatalf("ran in %v", ranIn)
	}
	id := ranIn[0]
	said := strings.Join(strings.Fields(r.stderr), " ")
	if r.stdout != "done\n" || !strings.Contains(said, "wm: running in "+id+", a sandbox of box") ||
		!strings.Contains(said, "outside any repository added work/fixed.txt") ||
		!strings.Contains(said, "wm: the sandbox "+id+" is kept: wm sandbox apply "+id+" applies its changes to box, and wm sandbox rm "+id+" deletes it") {
		t.Fatalf("stdout %q\nstderr:\n%s", r.stdout, r.stderr)
	}
	if _, ok := h.api.File(box.ID, "work/fixed.txt"); ok {
		t.Fatal("nothing is applied without --apply")
	}
	if sb, _ := h.api.Machine(id); sb.Sandbox == nil || sb.Sandbox.Machine != box.ID || sb.Sandbox.Agent == nil || sb.Sandbox.Agent.Name != "codex" {
		t.Fatalf("the sandbox: %+v", sb)
	}
	if sent, _ := h.api.Last(http.MethodPost, "/v1/machines/"+id+"/exec"); string(sent.Body) != `{"command":["make","fix"],"binary_output":true}` {
		t.Fatalf("sent %s", sent.Body)
	}

	// with --apply: in the machine, and the sandbox gone
	ranIn = nil
	r = h.wm("", "run", "--sandbox", "--apply", "box", "--", "make", "fix").must(t, 0)
	if got, _ := h.api.File(box.ID, "work/fixed.txt"); string(got) != "fixed\n" || !strings.Contains(r.stderr, "wm: applied 1 file to box; the sandbox is deleted\n") {
		t.Fatalf("applied %q:\n%s", got, r.stderr)
	}
	if _, ok := h.api.Machine(ranIn[0]); ok {
		t.Fatal("an applied sandbox is deleted")
	}

	// a command that failed: its exit code wm's, its changes not applied
	h.api.Exec = func(machine string, req api.ExecRequest) api.ExecResult {
		h.api.SetFile(machine, "work/half.txt", []byte("half\n"))
		return api.ExecResult{ExitCode: 3, Stderr: "boom\n"}
	}
	r = h.wm("", "run", "box", "--sandbox", "--apply", "--", "make", "fix").must(t, 3)
	if !strings.Contains(r.stderr, "boom\n") || !strings.Contains(r.stderr, "wm: the command ended with exit code 3, so its changes are not applied") ||
		!strings.Contains(r.stderr, " is kept: ") {
		t.Fatalf("stderr:\n%s", r.stderr)
	}
	if _, ok := h.api.File(box.ID, "work/half.txt"); ok {
		t.Fatal("a failed command's changes are not applied")
	}

	// as JSON, the command's result as wm exec gives it
	h.api.Exec = nil
	var res api.ExecResult
	if r := h.wm("", "run", "box", "--sandbox", "--json", "--", "echo", "hi").must(t, 0); json.Unmarshal([]byte(r.stdout), &res) != nil || res.Stdout != "echo hi\n" {
		t.Fatalf("json: %s", r.stdout)
	}

	before := len(h.api.Requests())
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"run", "box", "--", "ls"}, "wm run needs --sandbox: to run in the machine itself, use wm exec"},
		{[]string{"run", "--sandbox", "--", "ls"}, "say which machine"},
		{[]string{"run", "--sandbox", "box"}, "say what to run"},
		{[]string{"run", "box", "--sandbox", "ls"}, "put the command after --"},
	} {
		if r := h.wm("", c.args...).must(t, 2); !strings.Contains(r.stderr, c.want) {
			t.Fatalf("%v: stderr %q, want %q", c.args, r.stderr, c.want)
		}
	}
	if len(h.api.Requests()) != before {
		t.Fatal("a command that is not right calls nothing")
	}
}

// wm sandbox log prints what the agent did in a sandbox, a line each, oldest first.
func TestSandboxLogPrintsWhatTheAgentDid(t *testing.T) {
	h := newHarness(t)
	h.api.AddMachine("box", api.StateRunning)
	id := strings.TrimSpace(h.wm("", "sandbox", "new", "box", "-q").must(t, 0).stdout)
	if r := h.wm("", "sandbox", "log", id).must(t, 0); r.stdout != "" {
		t.Fatalf("an empty record: %q", r.stdout)
	}
	h.api.SaySandboxLog(id, "2026-11-28 14:03:22  run      exit 0 1.2s  ls", "2026-11-28 14:03:30  write     /home/bot/work/a.txt")
	r := h.wm("", "sandbox", "log", "box-sandbox").must(t, 0)
	if r.stdout != "2026-11-28 14:03:22  run      exit 0 1.2s  ls\n2026-11-28 14:03:30  write     /home/bot/work/a.txt\n" {
		t.Fatalf("log: %q", r.stdout)
	}
	h.wm("", "sandbox", "log").must(t, 2)
}

// --copy says how a sandbox is made, sent as asked, and the line its answer says of how it was made is shown; another word is
// refused before anything is sent.
func TestASandboxsCopyIsAskedAndItsLineShown(t *testing.T) {
	h := newHarness(t)
	box := h.api.AddMachine("box", api.StateRunning)
	r := h.wm("", "sandbox", "new", "box", "--copy", "files").must(t, 0)
	if !strings.Contains(r.stdout, "made from its files: the programs it was running were not copied") {
		t.Fatalf("its line:\n%s", r.stdout)
	}
	if sent, _ := h.api.Last(http.MethodPost, "/v1/machines/"+box.ID+"/sandboxes"); !strings.Contains(string(sent.Body), `"copy":"files"`) {
		t.Fatalf("sent %s", sent.Body)
	}
	if r := h.wm("", "sandbox", "new", "box", "--copy", "quick").must(t, 2); !strings.Contains(r.stderr, "--copy is auto, files or live") {
		t.Fatalf("stderr %q", r.stderr)
	}
}

// --root and --disk-gb are sent as asked - --root=false too, and neither when left out, so the sandbox runs as its machine does
// and has its disk - and both are shown; a disk the API takes no sandbox of is refused before anything is sent.
func TestASandboxsRootAndDiskAreAskedAndShown(t *testing.T) {
	h := newHarness(t)
	box := h.api.AddMachine("box", api.StateRunning)
	path := "/v1/machines/" + box.ID + "/sandboxes"
	r := h.wm("", "sandbox", "new", "box", "--root", "--disk-gb", "50").must(t, 0)
	if sent, _ := h.api.Last(http.MethodPost, path); !strings.Contains(string(sent.Body), `"root":true`) || !strings.Contains(string(sent.Body), `"disk_gb":50`) {
		t.Fatalf("sent %s", sent.Body)
	}
	if !strings.Contains(r.stdout, "runs as") || !strings.Contains(r.stdout, "50 GB") {
		t.Fatalf("shown:\n%s", r.stdout)
	}
	h.wm("", "sandbox", "new", "box", "--root=false", "--name", "plain").must(t, 0)
	if sent, _ := h.api.Last(http.MethodPost, path); !strings.Contains(string(sent.Body), `"root":false`) || strings.Contains(string(sent.Body), "disk_gb") {
		t.Fatalf("sent %s", sent.Body)
	}
	h.wm("", "sandbox", "new", "box", "--name", "as-made").must(t, 0)
	if sent, _ := h.api.Last(http.MethodPost, path); strings.Contains(string(sent.Body), "root") || strings.Contains(string(sent.Body), "disk_gb") {
		t.Fatalf("sent %s", sent.Body)
	}
	before := len(h.api.Requests())
	for _, gb := range []string{"10", "101"} {
		if r := h.wm("", "sandbox", "new", "box", "--disk-gb", gb).must(t, 2); !strings.Contains(r.stderr, "--disk-gb is 20 to 100") {
			t.Fatalf("--disk-gb %s: stderr %q", gb, r.stderr)
		}
	}
	if len(h.api.Requests()) != before {
		t.Fatal("a refused disk was sent")
	}
}

// The three commands of an apply's afterwards: update brings the machine's files into the sandbox, applies lists what was applied, and
// undo puts one back.
func TestUpdateAppliesAndUndoOfASandbox(t *testing.T) {
	h := newHarness(t)
	h.api.AddMachine("box", api.StateRunning)
	id := strings.TrimSpace(h.wm("", "sandbox", "new", "box", "-q").must(t, 0).stdout)
	if r := h.wm("", "sandbox", "update", id).must(t, 0); !strings.Contains(r.stdout, "The sandbox is up to date") {
		t.Fatalf("update: %s", r.stdout)
	}
	if r := h.wm("", "sandbox", "applies", "box").must(t, 0); !strings.Contains(r.stdout, "ap_0123456789abcdef01234567") ||
		!strings.Contains(r.stdout, "codex: Applied 2 files") || !strings.Contains(r.stdout, "can be undone until") {
		t.Fatalf("applies: %s", r.stdout)
	}
	if r := h.wm("", "sandbox", "undo", "box", "ap_0123456789abcdef01234567").must(t, 0); !strings.Contains(r.stdout, "Undone: 1 file put back.") {
		t.Fatalf("undo: %s", r.stdout)
	}
}
