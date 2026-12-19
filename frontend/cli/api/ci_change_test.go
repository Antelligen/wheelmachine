package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// git as these tests run it: with no settings of this computer's, and a name to commit with.
func hermeticGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on this computer")
	}
	for k, v := range map[string]string{"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1", "GIT_AUTHOR_NAME": "Test",
		"GIT_AUTHOR_EMAIL": "test@example.com", "GIT_COMMITTER_NAME": "Test", "GIT_COMMITTER_EMAIL": "test@example.com"} {
		t.Setenv(k, v)
	}
}

func gitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeTest(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A repository's host, as a bare repository here, with one commit on main; and a checkout of it whose origin says the repository
// is github.com/acme/shop, as a person's own clone does. Answered with the host's folder, the checkout's and the commit on main.
func hostAndCheckout(t *testing.T) (host, mine, pushed string) {
	t.Helper()
	root := t.TempDir()
	seed := filepath.Join(root, "seed")
	if err := os.MkdirAll(seed, 0o755); err != nil {
		t.Fatal(err)
	}
	gitTest(t, seed, "init", "-q")
	gitTest(t, seed, "checkout", "-q", "-b", "main")
	writeTest(t, seed, map[string]string{"go.mod": "module shop\n", "a/a.go": "package a\n\nfunc Add(x, y int) int { return x + y }\n",
		".gitignore": "*.log\n"})
	gitTest(t, seed, "add", "-A")
	gitTest(t, seed, "commit", "-qm", "the first")
	host = filepath.Join(root, "host.git")
	gitTest(t, root, "clone", "-q", "--bare", seed, host)
	mine = filepath.Join(root, "mine")
	gitTest(t, root, "clone", "-q", host, mine)
	gitTest(t, mine, "remote", "set-url", "origin", "git@github.com:acme/shop.git")
	return host, mine, gitTest(t, host, "rev-parse", "main")
}

// The change in a checkout on this computer is read as a run reads a machine's: on the commit its branch grew from on the host,
// its commits not pushed, its files not committed - staged or not, new ones too, binary ones whole - and not those it ignores, as
// one patch that git applies there whole; and with an index of its own, so that what the person staged stays as it was.
func TestCIChangeOfReadsACheckoutsChangeAsAMachinesIsRead(t *testing.T) {
	hermeticGit(t)
	host, mine, pushed := hostAndCheckout(t)
	ctx := context.Background()
	shop := CIRepo{ID: "ci_1", Host: "github.com", Repo: "acme/shop"}

	// a checkout as it was pushed: nothing beyond its commit
	x, err := CIChangeOf(ctx, mine, shop)
	if err != nil || x.Base != pushed || x.Branch != "main" || x.Patch == nil || len(x.Patch) != 0 {
		t.Fatalf("as pushed: %+v %v", x, err)
	}

	// a commit not pushed, a file changed and not staged, one staged, one new, one binary, one ignored
	writeTest(t, mine, map[string]string{"notes/plan.md": "plan\n"})
	gitTest(t, mine, "add", "-A")
	gitTest(t, mine, "commit", "-qm", "a plan, not pushed")
	writeTest(t, mine, map[string]string{"a/a.go": "package a\n\nfunc Add(x, y int) int { return x - y }\n", "b/b.go": "package b\n",
		"c/c.go": "package c\n", "build.log": "noise\n"})
	gitTest(t, mine, "add", "b/b.go")
	blob := make([]byte, 4096)
	_, _ = rand.Read(blob)
	if err := os.WriteFile(filepath.Join(mine, "img.bin"), blob, 0o644); err != nil {
		t.Fatal(err)
	}
	staged, status := gitTest(t, mine, "diff", "--cached", "--name-only"), gitTest(t, mine, "status", "--porcelain")

	x, err = CIChangeOf(ctx, filepath.Join(mine, "a"), shop)
	if err != nil || x.Base != pushed || x.Branch != "main" {
		t.Fatalf("its change: %+v %v", x, err)
	}
	if now := gitTest(t, mine, "diff", "--cached", "--name-only"); now != staged {
		t.Fatalf("what was staged is now %q, not %q", now, staged)
	}
	if now := gitTest(t, mine, "status", "--porcelain"); now != status {
		t.Fatalf("its status is now %q, not %q", now, status)
	}
	// applied as the runner applies it, on the commit it grew from
	there := filepath.Join(t.TempDir(), "there")
	gitTest(t, filepath.Dir(there), "clone", "-q", host, there)
	gitTest(t, there, "checkout", "-q", x.Base)
	patch := filepath.Join(t.TempDir(), "change.patch")
	if err := os.WriteFile(patch, x.Patch, 0o644); err != nil {
		t.Fatal(err)
	}
	gitTest(t, there, "apply", "--whitespace=nowarn", "--binary", patch)
	for name, want := range map[string]string{"notes/plan.md": "plan\n", "a/a.go": "package a\n\nfunc Add(x, y int) int { return x - y }\n",
		"b/b.go": "package b\n", "c/c.go": "package c\n", "img.bin": string(blob)} {
		if got, err := os.ReadFile(filepath.Join(there, name)); err != nil || string(got) != want {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(there, "build.log")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("an ignored file was sent: %v", err)
	}

	// sent as the API takes it: the patch in base64, and no branch where none is checked out
	gitTest(t, mine, "checkout", "-q", "--detach")
	x, err = CIChangeOf(ctx, mine, shop)
	if err != nil || x.Base != pushed || x.Branch != "" {
		t.Fatalf("on no branch: %+v %v", x, err)
	}
	raw, _ := json.Marshal(CIRunCreate{CIRepo: "ci_1", Change: x})
	var said struct {
		Change map[string]any `json:"change"`
	}
	_ = json.Unmarshal(raw, &said)
	if p, _ := said.Change["patch"].(string); p != base64.StdEncoding.EncodeToString(x.Patch) || said.Change["base"] != pushed {
		t.Fatalf("sent: %s", raw)
	}
	if _, ok := said.Change["branch"]; ok {
		t.Fatalf("a branch was said: %s", raw)
	}
}

// A change is refused before it is sent, as the API refuses one: in no checkout, or one of another repository (not_found); and past
// 4 MB (too_large), saying to push it and run its commit.
func TestCIChangeOfIsRefusedAsTheAPIRefusesIt(t *testing.T) {
	hermeticGit(t)
	_, mine, _ := hostAndCheckout(t)
	ctx := context.Background()
	shop := CIRepo{ID: "ci_1", Host: "github.com", Repo: "acme/shop"}
	for what, c := range map[string]struct {
		dir  string
		repo CIRepo
	}{
		"no checkout":              {t.TempDir(), shop},
		"another repository":       {mine, CIRepo{ID: "ci_2", Host: "github.com", Repo: "acme/shop2"}},
		"another host":             {mine, CIRepo{ID: "ci_3", Host: "gitlab.com", Repo: "acme/shop"}},
		"a repository of its name": {mine, CIRepo{ID: "ci_4", Host: "github.com", Repo: "shop"}},
	} {
		var e *Error
		if _, err := CIChangeOf(ctx, c.dir, c.repo); !errors.As(err, &e) || e.Status != 404 || e.Code != CodeNotFound ||
			e.Detail != "no checkout of "+c.repo.Repo+" was found there: say its folder" {
			t.Errorf("%s: %v", what, err)
		}
	}
	big := make([]byte, 5<<20)
	_, _ = rand.Read(big)
	if err := os.WriteFile(filepath.Join(mine, "big.bin"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	var e *Error
	if _, err := CIChangeOf(ctx, mine, shop); !errors.As(err, &e) || e.Status != 413 || e.Code != CodeTooLarge ||
		e.Detail != "a change sent is at most 4 MB: push it, and run its commit" {
		t.Fatalf("past 4 MB: %v", err)
	}
}

// An origin is the repository's whatever way it is said - https, ssh, an account's name before the host, any case - and never
// another's whose name ends the same way.
func TestAnOriginIsTheRepositorysAsAnyAddressSaysIt(t *testing.T) {
	for origin, is := range map[string]bool{
		"https://github.com/acme/shop.git":  true,
		"https://github.com/acme/shop/":     true,
		"git@github.com:Acme/Shop.git":      true,
		"ssh://git@github.com/acme/shop":    true,
		"https://me@github.com/acme/shop":   true,
		"https://evilgithub.com/acme/shop":  false,
		"https://github.com/notacme/shop":   false,
		"https://github.com/acme/shop2":     false,
		"git@github.com:acme/shop/more.git": false,
		"":                                  false,
	} {
		if originIs(origin, "github.com/acme/shop") != is {
			t.Errorf("%q: %v", origin, !is)
		}
	}
}
