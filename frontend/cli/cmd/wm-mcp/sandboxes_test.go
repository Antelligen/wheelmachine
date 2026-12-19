package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// create_sandbox sends root and disk_gb as they are given - root false too - and neither when they are left out, so the sandbox
// runs as its machine does and has its disk; a disk the API makes no sandbox of is refused before anything is sent. A machine
// made with create_machine's root says it.
func TestASandboxsRootAndDiskAndAMachinesRootAreSentAsGiven(t *testing.T) {
	f := fakeapi.New(t)
	box := f.AddMachine("box", api.StateRunning)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	path := "/v1/machines/" + box.ID + "/sandboxes"
	sentBody := func() map[string]any {
		t.Helper()
		sent, _ := f.Last(http.MethodPost, path)
		var body map[string]any
		if err := json.Unmarshal(sent.Body, &body); err != nil {
			t.Fatalf("sent %s", sent.Body)
		}
		return body
	}
	isErr, sb := s.tool(2, "create_sandbox", map[string]any{"machine": "box", "root": true, "disk_gb": 60})
	if body := sentBody(); isErr || sb["root"] != true || sb["disk_gb"] != 60.0 || body["root"] != true || body["disk_gb"] != 60.0 {
		t.Fatalf("%v, sent %v", sb, body)
	}
	isErr, sb = s.tool(3, "create_sandbox", map[string]any{"machine": "box", "name": "plain", "root": false})
	if body := sentBody(); isErr || sb["root"] != false || body["root"] != false || body["disk_gb"] != nil {
		t.Fatalf("%v, sent %v", sb, body)
	}
	isErr, sb = s.tool(4, "create_sandbox", map[string]any{"machine": "box", "name": "as-made"})
	if body := sentBody(); isErr || body["root"] != nil || body["disk_gb"] != nil {
		t.Fatalf("%v, sent %v", sb, body)
	}
	before := len(f.Requests())
	for i, gb := range []int{19, 101} {
		isErr, body := s.tool(5+i, "create_sandbox", map[string]any{"machine": "box", "disk_gb": gb})
		if e, _ := body["error"].(map[string]any); !isErr || e == nil || !strings.Contains(fmt.Sprint(e["detail"]), "disk_gb is 20 to 100") {
			t.Fatalf("disk_gb %d: %v", gb, body)
		}
	}
	if len(f.Requests()) != before {
		t.Fatal("a refused disk was sent")
	}
	if isErr, m := s.tool(7, "create_machine", map[string]any{"name": "admin", "root": true}); isErr || m["root"] != true {
		t.Fatalf("%v", m)
	}
	if sent, _ := f.Last(http.MethodPost, "/v1/machines"); !strings.Contains(string(sent.Body), `"root":true`) {
		t.Fatalf("sent %s", sent.Body)
	}
}

// A sandbox through an agent's tools: made of a machine named by its name, worked in by its id with the tools of any
// machine, its changes read with their lines or without, listed under its machine, saved and rewound, then applied - held
// back by a conflict until it is chosen, merged where the machine changed other lines - and gone with it; another deleted.
func TestSandboxToolsMakeSeeSaveRewindApplyAndDeleteOne(t *testing.T) {
	f := fakeapi.New(t)
	box := f.AddMachine("box", api.StateRunning)
	f.SetFile(box.ID, "work/app/.git/HEAD", []byte("ref: refs/heads/main\n"))
	f.SetFile(box.ID, "work/app/cart.py", []byte("a\nb\nc\n"))
	f.SetFile(box.ID, "work/app/README.md", []byte("hello\n"))
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	isErr, sb := s.tool(2, "create_sandbox", map[string]any{"machine": "box", "agent": "codex", "doing": "fix the cart",
		"network": map[string]any{"internet": "closed"}, "wait_s": 30})
	if isErr || sb["object"] != "sandbox" || sb["machine"] != box.ID || sb["name"] != "box-sandbox" || sb["secrets"] != false ||
		sb["network"].(map[string]any)["internet"] != "closed" || sb["agent"].(map[string]any)["name"] != "codex" || sb["live"] != true {
		t.Fatalf("%v", sb)
	}
	id := sb["id"].(string)
	sent, _ := f.Last(http.MethodPost, "/v1/machines/"+box.ID+"/sandboxes")
	var body map[string]any
	if err := json.Unmarshal(sent.Body, &body); err != nil || body["agent"] != "codex" || body["doing"] != "fix the cart" || body["wait_s"] != 30.0 ||
		body["name"] != nil || body["secrets"] != nil || sent.Header.Get("Idempotency-Key") == "" {
		t.Fatalf("sent %s", sent.Body)
	}

	// worked in as any machine is, by its id
	if isErr, w := s.tool(3, "write_file", map[string]any{"machine": id, "path": "work/app/cart.py", "content": "a\nB\nc\n"}); isErr || w["machine"] != id {
		t.Fatalf("%v", w)
	}
	isErr, ch := s.tool(4, "sandbox_changes", map[string]any{"sandbox": "box-sandbox"})
	repos, _ := ch["repositories"].([]any)
	if isErr || ch["object"] != "changes" || ch["sandbox"] != id || ch["machine"] != box.ID || len(repos) != 1 {
		t.Fatalf("%v", ch)
	}
	if repo := repos[0].(map[string]any); repo["path"] != "work/app" || repo["branch"] != "main" || len(repo["files"].([]any)) != 1 ||
		!strings.Contains(repo["diff"].(string), "-b\n+B\n") {
		t.Fatalf("%v", repo)
	}
	if sent, _ := f.Last(http.MethodGet, "/v1/sandboxes/"+id+"/changes"); sent.Query.Has("diff") {
		t.Fatalf("the lines changed are the API's own default: %v", sent.Query)
	}
	isErr, ch = s.tool(5, "sandbox_changes", map[string]any{"sandbox": id, "diff": false})
	if isErr || ch["repositories"].([]any)[0].(map[string]any)["diff"] != "" {
		t.Fatalf("%v", ch)
	}
	if sent, _ := f.Last(http.MethodGet, "/v1/sandboxes/"+id+"/changes"); sent.Query.Get("diff") != "false" {
		t.Fatalf("%v", sent.Query)
	}

	// listed under its machine
	isErr, list := s.tool(6, "list_sandboxes", map[string]any{"machine": "box"})
	if data, _ := list["data"].([]any); isErr || list["object"] != "list" || len(data) != 1 || data[0].(map[string]any)["id"] != id {
		t.Fatalf("%v", list)
	}

	// saved, changed, then rewound to the save - the rewind saving it first
	isErr, sv := s.tool(7, "save_sandbox", map[string]any{"sandbox": id})
	if isErr || sv["object"] != "save" || sv["sandbox"] != id || sv["before_rewind"] != false {
		t.Fatalf("%v", sv)
	}
	if isErr, w := s.tool(8, "write_file", map[string]any{"machine": id, "path": "work/app/cart.py", "content": "broken\n"}); isErr {
		t.Fatalf("%v", w)
	}
	isErr, rw := s.tool(9, "rewind_sandbox", map[string]any{"sandbox": id, "save": sv["id"]})
	if before, _ := rw["before"].(map[string]any); isErr || rw["object"] != "rewound" || rw["save"] != sv["id"] || before["before_rewind"] != true {
		t.Fatalf("%v", rw)
	}
	if got, _ := f.File(id, "work/app/cart.py"); string(got) != "a\nB\nc\n" {
		t.Fatalf("rewound to %q", got)
	}
	if isErr, saves := s.tool(10, "list_sandbox_saves", map[string]any{"sandbox": id}); isErr || saves["object"] != "list" || len(saves["data"].([]any)) != 2 {
		t.Fatalf("%v", saves)
	}

	// the machine changed the same files meanwhile: its other line of the cart merges, and the readme, changed by both, is a
	// conflict that holds everything back until it is chosen
	f.SetFile(box.ID, "work/app/cart.py", []byte("a\nb\nC\n"))
	f.SetFile(box.ID, "work/app/README.md", []byte("hello from the machine\n"))
	if isErr, w := s.tool(11, "write_file", map[string]any{"machine": id, "path": "work/app/README.md", "content": "hello from the sandbox\n"}); isErr {
		t.Fatalf("%v", w)
	}
	isErr, done := s.tool(12, "apply_sandbox", map[string]any{"sandbox": id})
	conflicts, _ := done["conflicts"].([]any)
	if isErr || done["state"] != "conflicts" || len(conflicts) != 1 || conflicts[0].(map[string]any)["path"] != "work/app/README.md" ||
		conflicts[0].(map[string]any)["settled"] != nil || done["sandbox_deleted"] != false {
		t.Fatalf("%v", done)
	}
	if got, _ := f.File(box.ID, "work/app/cart.py"); string(got) != "a\nb\nC\n" {
		t.Fatalf("nothing is written while a conflict holds it back: %q", got)
	}
	isErr, done = s.tool(13, "apply_sandbox", map[string]any{"sandbox": id, "choose": map[string]any{"work/app/README.md": "sandbox"}, "dry_run": true})
	if isErr || done["state"] != "checked" || len(done["applied"].([]any)) != 2 {
		t.Fatalf("%v", done)
	}
	if got, _ := f.File(box.ID, "work/app/README.md"); string(got) != "hello from the machine\n" {
		t.Fatalf("a dry run writes nothing: %q", got)
	}
	isErr, done = s.tool(14, "apply_sandbox", map[string]any{"sandbox": id, "on_conflict": "machine", "choose": map[string]any{"work/app/README.md": "sandbox"}})
	if isErr || done["state"] != "applied" || done["sandbox_deleted"] != true {
		t.Fatalf("%v", done)
	}
	if sent, _ := f.Last(http.MethodPost, "/v1/sandboxes/"+id+"/apply"); string(sent.Body) != `{"on_conflict":"machine","choose":{"work/app/README.md":"sandbox"}}` {
		t.Fatalf("sent %s", sent.Body)
	}
	cart, _ := f.File(box.ID, "work/app/cart.py")
	readme, _ := f.File(box.ID, "work/app/README.md")
	if string(cart) != "a\nB\nC\n" || string(readme) != "hello from the sandbox\n" {
		t.Fatalf("merged %q, chosen %q", cart, readme)
	}
	if _, ok := f.Machine(id); ok {
		t.Fatal("an applied sandbox is deleted")
	}

	// another, with the machine's secrets, deleted: nothing of it reaches the machine, and the list is empty, not null
	isErr, other := s.tool(15, "create_sandbox", map[string]any{"machine": box.ID, "name": "spare", "secrets": true})
	if isErr || other["name"] != "spare" || other["secrets"] != true {
		t.Fatalf("%v", other)
	}
	if isErr, gone := s.tool(16, "delete_sandbox", map[string]any{"sandbox": "spare"}); isErr || gone["deleted"] != true || gone["sandbox"] != other["id"] {
		t.Fatalf("%v", gone)
	}
	// a sandbox near its end is kept: another 24 hours, said by the answer
	// made of its files where asked so: sent as asked, and its answer says which it was and how
	isErr, files := s.tool(29, "create_sandbox", map[string]any{"machine": box.ID, "name": "of-files", "copy": "files"})
	if sent, _ := f.Last(http.MethodPost, "/v1/machines/"+box.ID+"/sandboxes"); isErr || !strings.Contains(string(sent.Body), `"copy":"files"`) ||
		files["copy"] != "files" || files["how"] != "made from its files: the programs it was running were not copied" || files["live"] != false {
		t.Fatalf("of its files: %v, sent %s", files, sent.Body)
	}
	if isErr, gone := s.tool(28, "delete_sandbox", map[string]any{"sandbox": "of-files"}); isErr || gone["deleted"] != true {
		t.Fatalf("%v", gone)
	}
	isErr, near := s.tool(30, "create_sandbox", map[string]any{"machine": box.ID, "name": "near"})
	if isErr {
		t.Fatalf("%v", near)
	}
	f.DeleteSoon(near["id"].(string), time.Now().Add(30*time.Minute))
	if _, got := s.tool(31, "list_sandboxes", map[string]any{"machine": "box"}); !strings.Contains(fmt.Sprint(got), "deletes_at") {
		t.Fatalf("%v", got)
	}
	if isErr, kept := s.tool(32, "keep_sandbox", map[string]any{"sandbox": "near"}); isErr || kept["id"] != near["id"] || kept["deletes_at"] != nil || f.Kept(near["id"].(string)) != 1 {
		t.Fatalf("%v", kept)
	}
	if isErr, gone := s.tool(33, "delete_sandbox", map[string]any{"sandbox": "near"}); isErr || gone["deleted"] != true {
		t.Fatalf("%v", gone)
	}
	if isErr, list := s.tool(17, "list_sandboxes", map[string]any{"machine": "box"}); isErr || list["data"] == nil || len(list["data"].([]any)) != 0 {
		t.Fatalf("%v", list)
	}
	if _, ok := f.Machine(box.ID); !ok {
		t.Fatal("the machine stays")
	}
	// a machine that is no sandbox is no sandbox to delete
	isErr, got := s.tool(18, "delete_sandbox", map[string]any{"sandbox": box.ID})
	if e := toolFailed(t, isErr, got); e["code"] != "not_found" {
		t.Fatalf("%v", e)
	}
}

// What is asked of a sandbox's tools wrongly is told before anything is called, in words the model can put right.
func TestSandboxToolsCheckWhatTheyAreGiven(t *testing.T) {
	f := fakeapi.New(t)
	f.AddMachine("box", api.StateRunning)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	for i, call := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"create_sandbox", map[string]any{"copy": "live"}, "secrets and copy are of a machine's sandbox"},
		{"create_sandbox", map[string]any{"secrets": true}, "secrets and copy are of a machine's sandbox"},
		{"create_sandbox", map[string]any{"machine": "box", "network": map[string]any{"internet": "some"}}, "network.internet is open, closed or allowed"},
		{"create_sandbox", map[string]any{"machine": "box", "copy": "quick"}, "copy is auto, files or live"},
		{"create_sandbox", map[string]any{"machine": "box", "wait_s": 900}, "wait_s is between 0 and 600"},
		{"create_sandbox", map[string]any{"machine": "box", "secrets": "yes"}, "secrets must be true or false"},
		{"sandbox_changes", map[string]any{"sandbox": " "}, "give the sandbox"},
		{"apply_sandbox", map[string]any{"sandbox": "box-sandbox", "on_conflict": "mine"}, "on_conflict is stop, machine, sandbox or both"},
		{"apply_sandbox", map[string]any{"sandbox": "box-sandbox", "choose": map[string]any{"work/a.txt": "theirs"}}, "choose says machine, sandbox or both"},
		{"save_sandbox", map[string]any{"machine": "box"}, "no argument"},
		{"rewind_sandbox", map[string]any{"sandbox": "box-sandbox"}, "give the save"},
		{"delete_sandbox", map[string]any{"sandbox": "box-sandbox", "force": true}, "no argument"},
	} {
		before := len(f.Requests())
		isErr, got := s.tool(2+i, call.tool, call.args)
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" || !strings.Contains(e["detail"].(string), call.want) || len(f.Requests()) != before {
			t.Fatalf("%s %v: %v", call.tool, call.args, e)
		}
	}
}
