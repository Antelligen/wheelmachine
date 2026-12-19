// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm ci run with nothing named, run in a folder of a computer of the account's or a sandbox, checks the changes there: the place
// by the id each command there is given, the repository by the checkout's origin, and the folder as the API says it - its
// checkout's top, under the home. --machine still names another place, --commit still runs a commit, and --path is refused beside
// either. (On a computer of no account's, the change in a checkout is read there and sent whole: ci_local_test.go.)
func TestCIRunInAFolderChecksTheChangesThereWithNothingNamed(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on this computer")
	}
	home := t.TempDir()
	shop := filepath.Join(home, "shop")
	if err := os.MkdirAll(filepath.Join(shop, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "git@github.com:acme/shop.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", shop}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	h := newHarness(t)
	h.env[envMachineID] = "m_01jbhere000000000000000000"
	h.env[envMachineHome] = home
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	queued := func(id string) {
		h.api.CISteps(api.CIRun{Object: "ci_run", ID: id, Repo: "acme/shop", State: "queued"})
	}
	queued("cir_1")
	if r := h.wm("", "ci", "run", "--path", filepath.Join(shop, "src")).must(t, 0); !strings.Contains(r.stdout, "cir_1 begun") {
		t.Fatalf("%s", r.stdout)
	}
	queued("cir_2")
	h.wm("", "ci", "run", "acme/shop", "--machine", "m_01jbother00000000000000000").must(t, 0)
	queued("cir_3")
	h.wm("", "ci", "run", "acme/shop", "--commit", strings.Repeat("a", 40)).must(t, 0)
	want := []api.CIRunCreate{
		{CIRepo: "ci_1", Machine: "m_01jbhere000000000000000000", Folder: "home/shop"},
		{CIRepo: "ci_1", Machine: "m_01jbother00000000000000000"},
		{CIRepo: "ci_1", Commit: strings.Repeat("a", 40)},
	}
	if got := h.api.CIAsked(); !reflect.DeepEqual(got, want) {
		t.Fatalf("asked %+v", got)
	}
	for _, beside := range [][]string{{"--machine", "m_01jbother00000000000000000"}, {"--commit", strings.Repeat("a", 40)}} {
		if r := h.wm("", append([]string{"ci", "run", "--path", shop}, beside...)...).must(t, 2); !strings.Contains(r.stderr, "--path") {
			t.Fatalf("%v: %s", beside, r.stderr)
		}
	}
	if got := repoOfOrigin("https://gitlab.com/group/sub/app.git"); got != "group/sub/app" {
		t.Fatalf("an https origin: %s", got)
	}
}
