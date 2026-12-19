package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// run_ci given a full path - /..., ~/..., C:\... - reads the change in that folder of the computer wm-mcp runs on, which the hosted
// server never reaches, and sends it whole: the run is the one a change read in a machine makes. Such a path goes with no machine,
// commit or branch, and a folder that holds no checkout of the repository is refused here, sending nothing.
func TestRunCIReadsAFolderOfThisComputerAndSendsItsChange(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on this computer")
	}
	home := t.TempDir()
	for k, v := range map[string]string{"HOME": home, "USERPROFILE": home, "GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "Test", "GIT_AUTHOR_EMAIL": "test@example.com", "GIT_COMMITTER_NAME": "Test", "GIT_COMMITTER_EMAIL": "test@example.com"} {
		t.Setenv(k, v)
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(dir, name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// the person's checkout, under their home: a commit not pushed, and a file changed
	root := t.TempDir()
	seed := filepath.Join(root, "seed")
	write(seed, "src/a.go", "package src\n")
	git(seed, "init", "-q")
	git(seed, "checkout", "-q", "-b", "main")
	git(seed, "add", "-A")
	git(seed, "commit", "-qm", "the first")
	host := filepath.Join(root, "host.git")
	git(root, "clone", "-q", "--bare", seed, host)
	shop := filepath.Join(home, "code", "shop")
	git(root, "clone", "-q", host, shop)
	git(shop, "remote", "set-url", "origin", "git@github.com:acme/shop.git")
	write(shop, "notes.md", "plan\n")
	git(shop, "add", "-A")
	git(shop, "commit", "-qm", "a plan, not pushed")
	write(shop, "src/a.go", "package src\n\nvar A = 1\n")
	want, err := api.CIChangeOf(context.Background(), shop, api.CIRepo{Host: "github.com", Repo: "acme/shop"})
	if err != nil || want.Base != git(host, "rev-parse", "main") || len(want.Patch) == 0 {
		t.Fatalf("its change: %+v %v", want, err)
	}

	f := fakeapi.New(t)
	ciFixture(f)
	f.AddMachine("dev", api.StateRunning)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	queued := api.CIRun{Object: "ci_run", ID: ciRunID(3), CIRepo: ciShopID, Repo: "acme/shop", Why: "machine", State: "queued", CreatedAt: ciSince,
		Stack: []api.CIStacked{}}
	for i, c := range []struct {
		args map[string]any
		want api.CIRunCreate
	}{
		{map[string]any{"repo": "acme/shop", "path": shop}, api.CIRunCreate{CIRepo: ciShopID, Change: want}},
		{map[string]any{"repo": ciShopID, "path": "~/code/shop/src", "only_reached": true}, api.CIRunCreate{CIRepo: ciShopID, Change: want, OnlyReached: true}},
		{map[string]any{"repo": "github.com/acme/shop", "folder": filepath.Join(shop, "src")}, api.CIRunCreate{CIRepo: ciShopID, Change: want}},
	} {
		f.CISteps(queued)
		isErr, text := s.toolText(2+i, "run_ci", c.args)
		if isErr || text != compact(queued) {
			t.Fatalf("%v: %s", c.args, text)
		}
		if asked := f.CIAsked(); compact(asked[len(asked)-1]) != compact(c.want) {
			t.Fatalf("%v: asked %s, want %s", c.args, compact(asked[len(asked)-1]), compact(c.want))
		}
	}
	sent := len(f.CIAsked())
	for i, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"repo": "acme/shop", "path": shop, "machine": "dev"}, "a full path is a folder of this computer: give it without machine"},
		{map[string]any{"repo": "acme/shop", "path": "~/code/shop", "commit": ciCommit}, "give path, or commit or branch: the changes in a checkout are checked on the commit they grew from"},
		{map[string]any{"repo": "acme/shop", "path": root}, "no checkout of acme/shop was found there: say its folder"},
		{map[string]any{"repo": "acme/blog", "path": shop}, "no checkout of acme/blog was found there: say its folder"},
		{map[string]any{"repo": "acme/none", "path": shop}, "no repository acme/none is set up for CI: list_ci lists them"},
	} {
		if e := s.refused(20+i, "run_ci", c.args); e["detail"] != c.want {
			t.Fatalf("%v: %v, want %q", c.args, e, c.want)
		}
	}
	if asked := f.CIAsked(); len(asked) != sent {
		t.Fatalf("sent after a refusal: %+v", asked[sent:])
	}
	for p, full := range map[string]bool{"/x": true, `\\server\share`: true, "~/x": true, `~\x`: true, "~": true, `c:\x`: true, "Z:/x": true,
		"home/shop": false, "work/shop": false, ".": false, "": false, "~x": false, "C:": false, "shop/C:/x": false} {
		if fullPath(p) != full {
			t.Errorf("%q: %v", p, !full)
		}
	}
	if got, err := ownFolder("~/code/shop"); err != nil || got != shop {
		t.Fatalf("~/code/shop is %q: %v", got, err)
	}
	ciAllAgents(t, f)
}
