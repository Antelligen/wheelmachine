// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm ci run on a computer of no account's - a person's own - does in a checkout what it does in a machine's: the change there, its
// commits not pushed and its files not committed, is read here and sent whole, to run on the commit it grew from. --path names the
// checkout's folder; --commit and --branch still run a pushed commit; outside a checkout - or in one of another repository, where
// this one is named - the branch's newest runs, as ever; and what is refused is refused here, sending nothing.
func TestCIRunOnThisComputerSendsTheChangeInItsCheckout(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on this computer")
	}
	for k, v := range map[string]string{"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1", "GIT_AUTHOR_NAME": "Test",
		"GIT_AUTHOR_EMAIL": "test@example.com", "GIT_COMMITTER_NAME": "Test", "GIT_COMMITTER_EMAIL": "test@example.com"} {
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
	// the repository's host, and two checkouts of the person's: one of it, with a commit not pushed and a file changed and one new,
	// and one of another repository
	root := t.TempDir()
	seed := filepath.Join(root, "seed")
	writeFiles(t, seed, map[string]string{"go.mod": "module shop\n", "src/a.go": "package src\n"})
	git(seed, "init", "-q")
	git(seed, "checkout", "-q", "-b", "main")
	git(seed, "add", "-A")
	git(seed, "commit", "-qm", "the first")
	host := filepath.Join(root, "host.git")
	git(root, "clone", "-q", "--bare", seed, host)
	pushed := git(host, "rev-parse", "main")
	shop, other, nowhere := filepath.Join(root, "shop"), filepath.Join(root, "other"), t.TempDir()
	git(root, "clone", "-q", host, shop)
	git(shop, "remote", "set-url", "origin", "https://github.com/acme/shop.git")
	git(root, "clone", "-q", host, other)
	git(other, "remote", "set-url", "origin", "git@github.com:acme/other.git")
	writeFiles(t, shop, map[string]string{"notes.md": "plan\n"})
	git(shop, "add", "-A")
	git(shop, "commit", "-qm", "a plan, not pushed")
	writeFiles(t, shop, map[string]string{"src/a.go": "package src\n\nvar A = 1\n", "src/new.go": "package src\n"})
	want, err := api.CIChangeOf(context.Background(), shop, api.CIRepo{Host: "github.com", Repo: "acme/shop"})
	if err != nil || want.Base != pushed || want.Branch != "main" || !bytes.Contains(want.Patch, []byte("src/new.go")) ||
		!bytes.Contains(want.Patch, []byte("notes.md")) {
		t.Fatalf("its change: %+v %v", want, err)
	}

	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}},
		api.CIRepo{Object: "ci_repo", ID: "ci_2", Repo: "acme/other", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	run := func(id string, args ...string) {
		t.Helper()
		h.api.CISteps(api.CIRun{Object: "ci_run", ID: id, Repo: "acme/shop", State: "queued"})
		if r := h.wm("", append([]string{"ci", "run"}, args...)...).must(t, 0); !strings.Contains(r.stdout, id+" begun") {
			t.Fatalf("%v: %s", args, r.stdout)
		}
	}
	// in the checkout, plain; from elsewhere, its folder named
	t.Chdir(filepath.Join(shop, "src"))
	run("cir_1")
	t.Chdir(nowhere)
	run("cir_2", "acme/shop", "--path", shop)
	run("cir_3", "--path", shop, "--only-reached")
	// a pushed commit, in the checkout
	t.Chdir(shop)
	run("cir_4", "--commit", pushed)
	run("cir_5", "--branch", "main")
	// the branch's newest: outside a checkout, and in one of another repository with this one named
	t.Chdir(nowhere)
	run("cir_6", "acme/shop")
	t.Chdir(other)
	run("cir_7", "acme/shop")
	wanted := []api.CIRunCreate{
		{CIRepo: "ci_1", Change: want},
		{CIRepo: "ci_1", Change: want},
		{CIRepo: "ci_1", Change: want, OnlyReached: true},
		{CIRepo: "ci_1", Commit: pushed},
		{CIRepo: "ci_1", Branch: "main"},
		{CIRepo: "ci_1"},
		{CIRepo: "ci_1"},
	}
	if got := h.api.CIAsked(); !reflect.DeepEqual(got, wanted) {
		t.Fatalf("asked %+v", got)
	}

	// refused here, nothing sent: --path of another repository's checkout, or beside a pushed commit; and a change past 4 MB
	if r := h.wm("", "ci", "run", "acme/shop", "--path", other).must(t, 1); !strings.Contains(r.stderr, "no checkout of acme/shop was found there") {
		t.Fatalf("another repository's checkout: %s", r.stderr)
	}
	if r := h.wm("", "ci", "run", "--path", shop, "--commit", pushed).must(t, 2); !strings.Contains(r.stderr, "--path") {
		t.Fatalf("--path with --commit: %s", r.stderr)
	}
	big := make([]byte, 5<<20)
	_, _ = rand.Read(big)
	if err := os.WriteFile(filepath.Join(shop, "big.bin"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	if r := h.wm("", "ci", "run", "--path", shop).must(t, 1); !strings.Contains(r.stderr, "a change sent is at most 4 MB: push it, and run its commit") {
		t.Fatalf("past 4 MB: %s", r.stderr)
	}
	if got := h.api.CIAsked(); len(got) != len(wanted) {
		t.Fatalf("sent after a refusal: %+v", got[len(wanted):])
	}
}
