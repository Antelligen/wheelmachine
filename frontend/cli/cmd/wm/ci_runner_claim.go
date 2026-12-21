package main

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

// wm ci runner with an ask's code (WM_CI_RUNNER_CLAIM, --claim-file or --claim): the computer that is to do a runner's work takes
// the runner's token itself, with the code of the ask an agent - or its person - made for it (wm ci runners ask; wm-mcp's
// start_ci_runner and ask_for_ci_runner). It waits for a person's approval on the dashboard's Requests page, claims the token once,
// keeps it in a file only this computer's user reads - under wm's own folder, in a folder named by the runner - and links with
// that file as --token-file would. Neither the token nor the code is ever printed. Started again with the same code, once its
// runner is claimed here, it links with the file it kept.
//
// Each claim says this computer's own secret for the code, made from a key kept under wm's own folder that only this computer's
// user reads, and its name: the first claim pairs the ask with this computer, its name shown on the Requests page before anyone
// approves it, and the token goes to this computer alone.

const (
	// the environment variable that holds an ask's claim code, where neither --claim nor --claim-file gives one
	envRunnerClaim = "WM_CI_RUNNER_CLAIM"
	// the folder under wm's own where claimed runners' tokens are kept, in a folder each named by the runner
	runnerClaimsDir = "ci-runners"
	// the file under wm's own folder that holds this computer's key, which its secret for each claim's code is made with
	runnerPairKeyFile = "ci-runner-pair.key"
	// how long it waits between claims of an ask still waiting, at least and at most, whatever the API says
	runnerClaimWaitLeast = 50 * time.Millisecond
	runnerClaimWaitMost  = time.Minute
)

// This computer's own secret for a claim's code: made from its key - kept in a file only this computer's user reads, made the first
// time - and the code, so that it is the same at every claim of the code here, and no other computer's.
func (a *app) runnerPair(code string) (string, error) {
	file := filepath.Join(a.configDir(), runnerPairKeyFile)
	key, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		if err := makeRunnerPairKey(file); err != nil {
			return "", fmt.Errorf("this computer's key for claims could not be kept: %w", err)
		}
		key, err = os.ReadFile(file)
	}
	if err != nil {
		return "", fmt.Errorf("this computer's key for claims could not be read: %w", err)
	}
	k := strings.TrimSpace(string(key))
	if len(k) < 32 {
		return "", fmt.Errorf("this computer's key for claims, in %s, is not one wm made: remove the file and run this again", file)
	}
	// (one made by another program, or copied here, is kept to this user all the same)
	if fi, err := os.Stat(file); err == nil && fi.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(file, 0o600); err != nil {
			return "", fmt.Errorf("this computer's key for claims could not be kept to you: %w", err)
		}
	}
	mac := hmac.New(sha256.New, []byte(k))
	mac.Write([]byte(code))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// This computer's key for claims, made once: written whole beside its place, only its user reading it, then linked into its place -
// so that two runners started at once keep one key between them, and neither reads it half written.
func makeRunnerPairKey(file string) error {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(hex.EncodeToString(b[:]) + "\n"); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Link(tmp.Name(), file); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return nil
}

// This computer's name as a claim says it, for the Requests page: its host's name, kept to the letters a runner's computer's name
// may hold; "" where it has none.
func runnerComputerName() string {
	host, _ := os.Hostname()
	host = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-' {
			return r
		}
		return '-'
	}, host)
	host = strings.Trim(host, "-.")
	if len(host) > 64 {
		host = strings.Trim(host[:64], "-.")
	}
	return host
}

// The claim's code given, where one is: --claim, else the first line of --claim-file's file, else WM_CI_RUNNER_CLAIM. "" where
// none is given.
func (a *app) runnerClaimCode(code, file string) (string, error) {
	switch {
	case code != "" && file != "":
		return "", usagef("give the claim's code once: --claim or --claim-file")
	case file != "":
		f, err := os.Open(file)
		if err != nil {
			return "", fmt.Errorf("the claim's code could not be read: %w", err)
		}
		defer f.Close()
		line, err := bufio.NewReader(io.LimitReader(f, runnerTokenFileMost)).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", fmt.Errorf("the claim's code could not be read: %w", err)
		}
		code = line
	case code == "":
		code = a.getenv(envRunnerClaim)
	}
	code = strings.TrimSpace(code)
	if code != "" && !strings.HasPrefix(code, "wmcc_") {
		return "", usagef("that is no claim's code: a claim's code begins wmcc_, as the ask for the runner answered it")
	}
	return code, nil
}

// The file of the runner's token that the code claims: kept here from an earlier claim of the same code, else claimed now - once
// a person has approved the ask, waiting for that as long as it takes - and kept, only this computer's user reading it.
func (a *app) claimRunner(ctx context.Context, code string) (string, error) {
	sum := sha256.Sum256([]byte(code))
	mark := hex.EncodeToString(sum[:])
	dir := filepath.Join(a.configDir(), runnerClaimsDir)
	if file, ok := claimedHere(dir, mark); ok {
		a.tell("This runner was claimed on this computer before: linking with its token, kept in %s.", file)
		return file, nil
	}
	pair, err := a.runnerPair(code)
	if err != nil {
		return "", err
	}
	from := api.CIRunnerClaimFrom{Pair: pair, Computer: runnerComputerName()}
	opts := []api.Option{api.WithBaseURL(api.BaseURL(a.getenv)), api.WithKey(code), api.WithUserAgent("wm/" + api.Version)}
	c, err := api.New(append(opts, a.options...)...)
	if err != nil {
		return "", err
	}
	told := false
	for {
		got, err := c.ClaimCIRunner(ctx, from)
		wait := runnerClaimWaitMost
		var e *api.Error
		var conn *api.ConnError
		switch {
		case errors.As(err, &e) && e.Code == api.CodeNotFound:
			return "", errors.New("no such claim: its code was used already, or its ask was declined, ran out or was taken back, " +
				"or its runner was withdrawn - ask for a runner again")
		case errors.As(err, &e) && e.Code == api.CodeConflict:
			return "", errors.New("another computer claimed this runner first, and the dashboard's Requests page names it, " +
				"https://app.wheelmachine.ai/requests: if it is not yours, decline the ask there, or withdraw its runner once it is " +
				"made (wm ci runners rm), and ask for a runner again")
		case errors.As(err, &e) && e.Status == 429 && e.RetryAfter > 0:
			wait = e.RetryAfter
		case errors.As(err, &conn):
			// (the API out of reach for a moment: the claim is asked again, as a link is opened again)
			a.tell("The API could not be reached (%v): asking again in a minute.", err)
		case err != nil:
			return "", err
		case got.State == api.ClaimClaimed && got.Runner != nil && strings.HasPrefix(got.Token, "wmcr_"):
			file, err := keepClaimed(dir, mark, got.Runner.ID, got.Token)
			if err != nil {
				return "", err
			}
			a.tell("Approved: runner %s of %s is claimed, its token kept in %s, which only you can read.", got.Runner.ID, got.Runner.CIRepo, file)
			return file, nil
		case got.State == api.ClaimWaiting:
			if !told {
				a.tell("Waiting for a person to approve this runner on the dashboard's Requests page, https://app.wheelmachine.ai/requests: " +
					"it links once they do.")
				told = true
			}
			wait = time.Duration(got.RetryAfterS * float64(time.Second))
		default:
			return "", errors.New("the API answered the claim with neither a wait nor a runner")
		}
		t := time.NewTimer(min(max(wait, runnerClaimWaitLeast), runnerClaimWaitMost))
		select {
		case <-ctx.Done():
			t.Stop()
			return "", ctx.Err()
		case <-t.C:
		}
	}
}

// The token's file of a runner claimed here before with the code whose digest is `mark`: each runner's folder keeps the digest of
// the code it was claimed with beside its token.
func claimedHere(dir, mark string) (string, bool) {
	folders, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, f := range folders {
		if !f.IsDir() || !strings.HasPrefix(f.Name(), "crn_") {
			continue
		}
		said, err := os.ReadFile(filepath.Join(dir, f.Name(), "claim"))
		if err != nil || strings.TrimSpace(string(said)) != mark {
			continue
		}
		token := filepath.Join(dir, f.Name(), "token")
		if fi, err := os.Stat(token); err == nil && fi.Mode().IsRegular() {
			return token, true
		}
	}
	return "", false
}

// The runner's token kept in a folder of its own, named by the runner, which only this computer's user opens: the token in a file
// only they read, and beside it the digest of the code it was claimed with - never the code. The token's file.
func keepClaimed(dir, mark, runner, token string) (string, error) {
	if strings.ContainsAny(runner, `/\`) || runner == "" || runner == "." || runner == ".." {
		return "", fmt.Errorf("the API named the runner %q, which is no runner's id", runner)
	}
	folder := filepath.Join(dir, runner)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", fmt.Errorf("the runner's folder could not be made: %w", err)
	}
	// (made earlier by another, it is made this user's alone all the same)
	for _, d := range []string{dir, folder} {
		if err := os.Chmod(d, 0o700); err != nil {
			return "", fmt.Errorf("the runner's folder could not be kept to you: %w", err)
		}
	}
	file := filepath.Join(folder, "token")
	if err := writeOwn(file, token+"\n"); err != nil {
		return "", fmt.Errorf("the runner's token could not be kept: %w", err)
	}
	if err := writeOwn(filepath.Join(folder, "claim"), mark+"\n"); err != nil {
		return "", fmt.Errorf("the runner's claim could not be noted: %w", err)
	}
	return file, nil
}

// A file written whole, only its user reading it: written beside it first and moved into its place, so that it is never seen half
// written, nor ever readable by another.
func writeOwn(file, text string) error {
	tmp, err := os.CreateTemp(filepath.Dir(file), ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(text); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}
