// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
)

// wm ci run in a folder of a machine or a sandbox: where it runs, by the id every command there is given (envMachineID); the
// repository, by the folder's checkout's origin; and the folder, as the API says one there - home/... or work/....
const (
	envMachineID   = "WHEELMACHINE_MACHINE_ID"
	envMachineHome = "WHEELMACHINE_HOME"
	envMachineWork = "WHEELMACHINE_MACHINE_TREE"
)

// The checkout a folder is in: its top folder, and its origin's path on its host (owner/name) - "" where it has no origin.
func checkoutOf(ctx context.Context, dir string) (top, repo string, err error) {
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", "", usagef("%s is in no git checkout: give the repository (owner/name), or run it in its checkout", dir)
	}
	top = strings.TrimSpace(string(out))
	if out, err := exec.CommandContext(ctx, "git", "-C", top, "remote", "get-url", "origin").Output(); err == nil {
		repo = repoOfOrigin(strings.TrimSpace(string(out)))
	}
	return top, repo, nil
}

// owner/name of an origin's address: https://host/owner/name(.git), ssh://git@host/owner/name, git@host:owner/name(.git).
func repoOfOrigin(url string) string {
	u := strings.TrimSuffix(strings.TrimSuffix(url, "/"), ".git")
	if _, rest, ok := strings.Cut(u, "://"); ok {
		_, path, ok := strings.Cut(rest, "/")
		if !ok {
			return ""
		}
		return path
	}
	if _, path, ok := strings.Cut(u, ":"); ok {
		return path
	}
	return ""
}

// A folder here as the API says one: home/... under the home, work/... under where commands start; "" for either of those itself,
// or one under neither - the checkout is then found by itself.
func (a *app) folderHere(dir string) string {
	for _, root := range []struct{ env, as string }{{envMachineHome, "home"}, {envMachineWork, "work"}} {
		base := a.getenv(root.env)
		if base == "" {
			continue
		}
		// (git says a checkout's top with its links followed: the base is tried so too)
		bases := []string{base}
		if real, err := filepath.EvalSymlinks(base); err == nil && real != base {
			bases = append(bases, real)
		}
		for _, b := range bases {
			rel, err := filepath.Rel(b, dir)
			if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
			return root.as + "/" + filepath.ToSlash(rel)
		}
	}
	return ""
}
