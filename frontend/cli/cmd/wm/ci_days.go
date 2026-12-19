// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// wm ci days: a repository's runs by day, UTC - how many passed, failed, were canceled or ended in an error, each error by its
// cause, and how many times a run started again by itself after an error on Wheelmachine's side - so that how often its runs
// end in an error, and why, is read at once rather than counted from its runs by hand.

func (a *app) ciDays(ctx context.Context, args []string) error {
	fs := a.flags("ci days", "wm ci days <repo> [--days <n>]",
		"A repository's runs by day, UTC, the newest first and today's so far: how many ended, how many passed, failed, were "+
			"canceled or ended in an error - each error by its cause: worker, copy, runner or restart, on Wheelmachine's side; "+
			"account, the account's own; change, the change it tests or how the repository sets its runs up; other - and how many "+
			"times a run started again by itself after an error on Wheelmachine's side.")
	days := fs.Int("days", 0, "how many days, today among them: 7 at first, 31 at most")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which repository"); err != nil {
		return err
	}
	if *days < 0 || *days > 31 {
		return usagef("--days is between 1 and 31")
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	id, err := ciRepoID(ctx, c, words[0])
	if err != nil {
		return err
	}
	v, err := c.CIDays(ctx, id, *days)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(v)
	case a.quiet:
		for _, d := range v.Days {
			fmt.Fprintln(a.stdout, d.Day, d.Runs, d.Errors)
		}
		return nil
	}
	d := a.detail()
	d.line("repository", v.Repo)
	d.line("days", v.Since+" to "+v.Until+", UTC")
	d.line("runs", fmt.Sprintf("%d: %d passed, %d failed, %d canceled, %s", v.Runs, v.Passed, v.Failed, v.Canceled,
		ciErrorsSaid(v.Errors, v.ErrorCauses)))
	d.line("Wheelmachine's side", ciOursSaid(v.Runs, v.ErrorCauses))
	d.line("started again", ciAgainSaid(v.StartedAgain, v.StartedAgainCauses))
	if v.WaitedForCopy > 0 {
		// (runs that waited for their copies - their turn, or a host with room - and how long, all told)
		runs := "runs"
		if v.WaitedForCopy == 1 {
			runs = "run"
		}
		d.line("waited for copies", fmt.Sprintf("%d %s, %s in all", v.WaitedForCopy, runs, ciTookSaid(int64(v.WaitedForCopyS)*1000)))
	}
	if err := d.flush(); err != nil {
		return err
	}
	fmt.Fprintln(a.stdout)
	t := a.table("DAY", "RUNS", "PASSED", "FAILED", "CANCELED", "ERRORS", "STARTED AGAIN")
	for _, day := range v.Days {
		t.row(day.Day, strconv.Itoa(day.Runs), strconv.Itoa(day.Passed), strconv.Itoa(day.Failed), strconv.Itoa(day.Canceled),
			ciCountsSaid(day.Errors, day.ErrorCauses), ciCountsSaid(day.StartedAgain, day.StartedAgainCauses))
	}
	return t.flush()
}

// "2 errors (copy 1, worker 1)", "no error".
func ciErrorsSaid(n int, causes map[string]int) string {
	switch n {
	case 0:
		return "no error"
	case 1:
		return "1 error (" + ciCausesSaid(causes) + ")"
	}
	return fmt.Sprintf("%d errors (%s)", n, ciCausesSaid(causes))
}

// The causes of an error on Wheelmachine's side, as the API's docs name them: the errors Wheelflow's own failures are counted
// by, apart from the account's own and the change's.
var ciOurCauses = []string{"worker", "copy", "runner", "restart"}

// "2 errors in 412 runs: 1 in 206", "no error in 412 runs": the errors on Wheelmachine's side, and how often one came.
func ciOursSaid(runs int, causes map[string]int) string {
	n := 0
	for _, k := range ciOurCauses {
		n += causes[k]
	}
	in := fmt.Sprintf("%d runs", runs)
	if runs == 1 {
		in = "1 run"
	}
	switch n {
	case 0:
		return "no error in " + in
	case 1:
		return "1 error in " + in + ": 1 in " + ciOneIn(runs, n)
	}
	return fmt.Sprintf("%d errors in %s: 1 in %s", n, in, ciOneIn(runs, n))
}

// How many runs to an error: whole from 10 on, else to a tenth - "206", "2.5".
func ciOneIn(runs, errors int) string {
	x := float64(runs) / float64(errors)
	if x >= 10 {
		return strconv.FormatFloat(math.Round(x), 'f', 0, 64)
	}
	return strconv.FormatFloat(math.Round(x*10)/10, 'f', -1, 64)
}

// "9 times by itself (copy 7, runner 2)", "never".
func ciAgainSaid(n int, causes map[string]int) string {
	switch n {
	case 0:
		return "never"
	case 1:
		return "once by itself (" + ciCausesSaid(causes) + ")"
	}
	return fmt.Sprintf("%d times by itself (%s)", n, ciCausesSaid(causes))
}

// A day's count in its column: "0", or "2: copy 1, worker 1".
func ciCountsSaid(n int, causes map[string]int) string {
	if n == 0 {
		return "0"
	}
	return strconv.Itoa(n) + ": " + ciCausesSaid(causes)
}

// "copy 1, worker 1": each cause and its count, by name.
func ciCausesSaid(causes map[string]int) string {
	names := make([]string, 0, len(causes))
	for k, n := range causes {
		if n > 0 {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	said := make([]string, 0, len(names))
	for _, k := range names {
		said = append(said, fmt.Sprintf("%s %d", k, causes[k]))
	}
	return strings.Join(said, ", ")
}
