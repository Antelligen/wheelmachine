package api

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// CIChange is a change not pushed, sent whole for a run of a repository's checks (CIRunCreate.Change): the commit of the
// repository's it grew from, its branch - "" where none is checked out - and what the checkout holds beyond that commit, its
// commits not pushed and its files not committed, new ones too, as one patch, as git's binary diff writes it. The API runs it as
// it runs a machine's change, on its base, with no secret.
type CIChange struct {
	Base   string `json:"base"`
	Branch string `json:"branch,omitempty"`
	Patch  []byte `json:"patch"` // (base64 in the call, as JSON says bytes)
}

// CIChangeMost is the most a change's patch may be, as the API takes one: a bigger change is pushed, and its commit run.
const CIChangeMost = 4 << 20

// The API's words past CIChangeMost, said here before the change is sent.
const ciChangeTooBig = "a change sent is at most 4 MB: push it, and run its commit"

// CIChangeOf reads the change in a checkout of repo on this computer - the one dir is in - as a run reads a machine's change
// there: the commit it grew from is where its branch meets the branch it follows on the host, or the host's default branch where
// it follows none, else its newest commit; and what it holds beyond that is read with an index of its own, so that nothing of the
// checkout's, its staged files among them, is touched. It is refused as the API refuses such a change: where dir is in no checkout
// whose origin is repo (not_found), where the checkout says no commit it grew from (conflict), and past CIChangeMost (too_large).
func CIChangeOf(ctx context.Context, dir string, repo CIRepo) (*CIChange, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, errors.New("git reads the change in a checkout, and it is not here: install it, or push the change and run its commit")
	}
	notHere := &Error{Status: 404, Code: CodeNotFound, Detail: "no checkout of " + repo.Repo + " was found there: say its folder"}
	top, err := gitSays(ctx, dir, nil, "rev-parse", "--show-toplevel")
	if err != nil || top == "" {
		return nil, notHere
	}
	origin, _ := gitSays(ctx, top, nil, "remote", "get-url", "origin")
	if !originIs(origin, repo.Host+"/"+repo.Repo) {
		return nil, notHere
	}
	// (where it grew from: the branch it follows, else the host's default, else its own newest commit - as a machine's is read)
	up, err := gitSays(ctx, top, nil, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}")
	if err != nil || up == "" {
		if up, err = gitSays(ctx, top, nil, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err != nil || up == "" {
			up = "origin/HEAD"
		}
	}
	base, err := gitSays(ctx, top, nil, "merge-base", "HEAD", up)
	if err != nil || base == "" {
		base, err = gitSays(ctx, top, nil, "rev-parse", "HEAD")
	}
	if err != nil || !isCommit(base) {
		return nil, &Error{Status: 409, Code: CodeConflict, Detail: "the checkout says no commit it grew from"}
	}
	branch, _ := gitSays(ctx, top, nil, "rev-parse", "--abbrev-ref", "HEAD")
	if branch == "HEAD" {
		branch = ""
	}
	// (an index of its own, begun as its newest commit's, every file of the checkout put in it - new ones too, those it ignores left
	// out - and its difference from where it grew from written as one patch: git's own way of applying it takes it back whole)
	held, err := os.MkdirTemp("", "wm-ci-change-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(held)
	own := []string{"GIT_INDEX_FILE=" + filepath.Join(held, "index")}
	if _, err := gitSays(ctx, top, own, "read-tree", "HEAD"); err != nil {
		return nil, &Error{Status: 409, Code: CodeConflict, Detail: "the changes in the checkout could not be read: " + err.Error()}
	}
	if _, err := gitSays(ctx, top, own, "add", "-A"); err != nil {
		return nil, &Error{Status: 409, Code: CodeConflict, Detail: "the changes in the checkout could not be read: " + err.Error()}
	}
	// (as git writes a patch whatever this computer's settings say of how a difference is shown: a/ and b/ before each path, no
	// colour, no program of its own, and a submodule by its commit)
	patch, err := gitOut(ctx, top, own, "diff", "--cached", "--binary", "--no-color", "--no-ext-diff", "--no-textconv", "--submodule=short",
		"--src-prefix=a/", "--dst-prefix=b/", base)
	if err != nil {
		return nil, &Error{Status: 409, Code: CodeConflict, Detail: "the changes in the checkout could not be read: " + err.Error()}
	}
	if len(patch) > CIChangeMost {
		return nil, &Error{Status: 413, Code: CodeTooLarge, Detail: ciChangeTooBig}
	}
	if patch == nil {
		patch = []byte{}
	}
	return &CIChange{Base: base, Branch: branch, Patch: patch}, nil
}

// What git says on its output, trimmed, run in dir with env added to this program's own.
func gitSays(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	out, err := gitOut(ctx, dir, env, args...)
	return strings.TrimSpace(string(out)), err
}

// What git writes on its output, as it writes it, run in dir; where it fails, its last words on its errors are the error.
func gitOut(ctx context.Context, dir string, env []string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	var said bytes.Buffer
	cmd.Stderr = &said
	out, err := cmd.Output()
	if err != nil {
		if words := strings.TrimSpace(said.String()); words != "" {
			lines := strings.Split(words, "\n")
			return out, errors.New(strings.TrimSpace(lines[len(lines)-1]))
		}
		return out, err
	}
	return out, nil
}

// Whether an origin's address is the repository's - host/owner/name, in any case - as https://host/owner/name(.git),
// ssh://user@host/owner/name or user@host:owner/name says it.
func originIs(origin, want string) bool {
	u := strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(origin), "/"), ".git"))
	if u == "" {
		return false
	}
	if !strings.Contains(u, "://") {
		if at, rest, ok := strings.Cut(u, ":"); ok {
			u = "ssh://" + at + "/" + rest
		}
	}
	want = strings.ToLower(want)
	if !strings.HasSuffix(u, want) {
		return false
	}
	before := u[:len(u)-len(want)]
	return strings.HasSuffix(before, "/") || strings.HasSuffix(before, "@")
}

// Whether s is a commit's full hash: 40 hexadecimal characters, in lower case.
func isCommit(s string) bool {
	if len(s) != 40 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}
