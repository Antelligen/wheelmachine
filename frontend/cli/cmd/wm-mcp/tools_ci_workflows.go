package main

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"wheelmachine/frontend/cli/api"
)

// CI's tools for a repository's GitHub workflow files: a workflow's run's legs as watch_ci says them, a step's log (read_ci_log)
// and the workflow files as Wheelflow reads them (list_ci_workflows). They are the hosted MCP server's of the same
// names, in the same words, and they answer alike: what each reads it reads from the API, and what it makes of it is made as the
// hosted server makes it.

// A workflow's run's legs as watch_ci says them: those that failed first, each with its words - its step that failed, and what it
// said there at its file and line - then those still going, each with its state, and how many of the rest passed, were skipped,
// were canceled and do not run here, each kept in its order. In a run of it again, how many it kept as they ended in an earlier
// attempt, and whether a leg that failed is one of them.
type ciLegs struct {
	Failed   []ciLeg `json:"failed"`
	Going    []ciLeg `json:"going"`
	Passed   int     `json:"passed"`
	Skipped  int     `json:"skipped"`
	Canceled int     `json:"canceled"`
	NotRun   int     `json:"not_run"`
	Kept     int     `json:"kept,omitempty"`
}

type ciLeg struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	State string  `json:"state,omitempty"`
	Words *string `json:"words,omitempty"`
	Kept  bool    `json:"kept,omitempty"`
}

func ciLegsOf(jobs []api.CIJob) ciLegs {
	out := ciLegs{Failed: []ciLeg{}, Going: []ciLeg{}}
	for _, j := range jobs {
		if j.ReusedFrom != nil {
			out.Kept++
		}
		switch j.State {
		case "failed":
			out.Failed = append(out.Failed, ciLeg{ID: j.ID, Name: j.Name, Words: j.Words, Kept: j.ReusedFrom != nil})
		case "passed":
			out.Passed++
		case "skipped":
			out.Skipped++
		case "canceled":
			out.Canceled++
		case "not_run":
			out.NotRun++
		default:
			out.Going = append(out.Going, ciLeg{ID: j.ID, Name: j.Name, State: j.State})
		}
	}
	return out
}

type readCILogArgs struct {
	Run      string `json:"run"`
	Step     string `json:"step"`
	Job      string `json:"job"`
	MaxLines *int   `json:"max_lines"`
}

func (a *readCILogArgs) check() error {
	if err := needCIRun(a.Run); err != nil {
		return err
	}
	if len(a.Step) > 1000 || len(a.Job) > ciJobMost {
		return inputf("step is at most 1000 characters, and job %d", ciJobMost)
	}
	if a.MaxLines != nil && (*a.MaxLines < 1 || *a.MaxLines > ciLogLinesMost) {
		return inputf("max_lines is between 1 and %d", ciLogLinesMost)
	}
	return nil
}

// What read_ci_log gives of a log: 200 of its last lines unless asked for more, 2000 at most, and 64 KB of them at most; and the
// first 20 of its lines that say an error, each cut at 500 bytes. A job is named in 500 characters at most, as the API takes one;
// and a log is read 8 MB at most, as the hosted server reads one (the API keeps a step's last 64 KB).
const (
	ciLogLines     = 200
	ciLogLinesMost = 2000
	ciLogEnd       = 64 << 10
	ciLogErrors    = 20
	ciLogErrorMost = 500
	ciJobMost      = 500
	ciLogReadMost  = 8<<20 + 1
)

// The lines of a log that say an error: those marked as errors (##[error], as GitHub's runner marks them), and those that read as
// a failure in the tools' own words - Go's tests, its compiler and its panics; Python's tracebacks, exceptions and pytest's E
// lines; JavaScript's test runners, npm, TypeScript's compiler and ESLint; Rust's compiler and its panics; make; and an error
// said at a line's start.
var ciLogErrorLine = regexp.MustCompile(`^##\[error\]` +
	`|^\s*(--- FAIL\b|FAIL(ED|URE)?\b|panic: |fatal( error)?: |E {3}|Traceback \(most recent call last\)|npm ERR!|\[ERROR\]|ERROR\b|error(\[\w+\])?:|[✕✗×●] )` +
	`|^\s*(\w+\.)*\w*(Error|Exception)\b( \[\w+\])?:` +
	`|^\s*\S+\.go:\d+(:\d+)?: ` +
	`|\): error TS\d+:|^\s*\d+:\d+\s+error\s` +
	`| panicked at |\.\.\. FAILED$|make(\[\d+\])?: \*\*\* `)

// What a log tells a terminal - colours, the cursor moved, a link or a title - which says nothing to an agent that reads it.
var ciLogEscapes = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|[ -/]+[0-~]|[@-Z\\-_])`)

// read_ci_log's answer: the step whose log it is, and its job where it is a leg's; how many lines the log kept has; those of them
// that say an error, by their numbers; and its last lines, from_line the first of them.
type ciLog struct {
	Step          string      `json:"step"`
	Job           *string     `json:"job"`
	Lines         int         `json:"lines"`
	Errors        []ciLogLine `json:"errors"`
	ErrorsLeftOut int         `json:"errors_left_out,omitempty"`
	FromLine      int         `json:"from_line"`
	Log           string      `json:"log"`
}

type ciLogLine struct {
	Line  int    `json:"line"`
	Words string `json:"words"`
}

// A step's log, by the API's log of a run's step: what said an error first, each line by its number - where an agent finds the
// cause - then the log's end, where the step stopped. With no step, the run's first failure's, or its job's first failed step's.
func readCILog(ctx context.Context, c *api.Client, a *readCILogArgs) (any, error) {
	step, job := strings.TrimSpace(a.Step), strings.TrimSpace(a.Job)
	said := step
	if step == "" {
		run, err := c.CIRun(ctx, a.Run)
		if err != nil {
			return nil, err
		}
		if step, said, err = ciFirstFailed(*run, job); err != nil {
			return nil, err
		}
	}
	body, err := c.CIRunLog(ctx, a.Run, step, job)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, ciLogReadMost))
	if err != nil {
		return nil, err
	}
	most := ciLogLines
	if a.MaxLines != nil {
		most = *a.MaxLines
	}
	out := ciLogOf(data, most)
	out.Step = said
	if job != "" {
		out.Job = &job
	}
	return out, nil
}

// The step whose log is read where none is asked - as the log's route takes it, and as the answer says it: the run's first failure;
// or, with job, in a workflow's run, that leg's first failed step, by its number, said by its name. (A run of the checks Wheelflow
// finds has no job: the API says so.)
func ciFirstFailed(run api.CIRun, job string) (step, said string, err error) {
	if job != "" && run.Workflow != nil {
		leg, problem := ciLegNamed(run.Jobs, job)
		if problem != "" {
			return "", "", &api.Error{Status: 404, Code: api.CodeNotFound, Detail: problem}
		}
		for _, s := range leg.Steps {
			if s.State == "failed" {
				return strconv.Itoa(s.Number), s.Name, nil
			}
		}
		// (its steps left out of what it kept, where they were too many: its failures are kept before them)
		if len(leg.Failures) > 0 {
			return leg.Failures[0].Step, leg.Failures[0].Step, nil
		}
		return "", "", &api.Error{Status: 404, Code: api.CodeNotFound, Detail: "no step of that job failed: say which step's log to read, by its number or its name"}
	}
	if len(run.Failures) == 0 {
		return "", "", &api.Error{Status: 404, Code: api.CodeNotFound, Detail: "no step of this run failed: say which step's log to read"}
	}
	return run.Failures[0].Step, run.Failures[0].Step, nil
}

// A leg of a workflow's run, as a job is named to it: by its id or its name; else by its job's key, where that job has one leg -
// or why none is, in the API's words.
func ciLegNamed(legs []api.CIJob, job string) (api.CIJob, string) {
	for _, l := range legs {
		if l.ID == job || l.Name == job {
			return l, ""
		}
	}
	var of []string
	for _, l := range legs {
		if l.Key == job {
			of = append(of, l.Name)
		}
	}
	switch len(of) {
	case 0:
		return api.CIJob{}, "no such job in this run"
	case 1:
		return legs[slices.IndexFunc(legs, func(l api.CIJob) bool { return l.Key == job })], ""
	}
	return api.CIJob{}, fmt.Sprintf("its job %s has %d legs: say which by its name, such as %s", job, len(of), of[0])
}

// A log as read_ci_log gives it: as text, what it tells a terminal left out and each line as a terminal would show it at its end
// (a line written over with a carriage return shows its last); its lines that say an error, by their numbers; and its last `most`
// lines, no more than 64 KB of them - from a line's start where it can, else the end of its last line.
func ciLogOf(data []byte, most int) ciLog {
	text := strings.TrimSuffix(strings.ToValidUTF8(string(data), "�"), "\n")
	var lines []string
	if text != "" {
		lines = strings.Split(text, "\n")
	}
	for i, l := range lines {
		l = ciLogEscapes.ReplaceAllString(strings.TrimSuffix(l, "\r"), "")
		if k := strings.LastIndexByte(l, '\r'); k >= 0 {
			l = l[k+1:]
		}
		lines[i] = l
	}
	out := ciLog{Lines: len(lines), Errors: []ciLogLine{}}
	for i, l := range lines {
		if !ciLogErrorLine.MatchString(l) {
			continue
		}
		if len(out.Errors) == ciLogErrors {
			out.ErrorsLeftOut++
			continue
		}
		words := strings.TrimSpace(strings.TrimPrefix(l, "##[error]"))
		out.Errors = append(out.Errors, ciLogLine{Line: i + 1, Words: cutBytes(words, ciLogErrorMost)})
	}
	from := max(len(lines)-most, 0)
	end := strings.Join(lines[from:], "\n")
	if len(end) > ciLogEnd {
		cut := end[len(end)-ciLogEnd:]
		if i := strings.IndexByte(cut, '\n'); i >= 0 && i < len(cut)-1 {
			cut = cut[i+1:]
		} else {
			cut = strings.ToValidUTF8(cut, "")
		}
		from, end = len(lines)-1-strings.Count(cut, "\n"), cut
	}
	out.FromLine, out.Log = from+1, end
	return out
}

// s made valid UTF-8 and cut to at most `most` bytes, never inside a character.
func cutBytes(s string, most int) string {
	s = strings.ToValidUTF8(s, "�")
	if len(s) <= most {
		return s
	}
	for most > 0 && !utf8.RuneStart(s[most]) {
		most--
	}
	return s[:most]
}

type listCIWorkflowsArgs struct {
	Repo   string `json:"repo"`
	Commit string `json:"commit"`
}

func (a *listCIWorkflowsArgs) check() error {
	if err := needCIRepo(a.Repo); err != nil {
		return err
	}
	if a.Commit != "" && !api.IsCommit(strings.ToLower(a.Commit)) {
		return inputf("commit is a commit's full hash, 40 hexadecimal characters")
	}
	return nil
}

// A repository's workflow files as Wheelflow reads them: an agent reads which checks a workflow makes, which run here and what is
// wrong with a file, before anything runs.
func listCIWorkflows(ctx context.Context, c *api.Client, a *listCIWorkflowsArgs) (any, error) {
	id, err := findCIRepo(ctx, c, strings.TrimSpace(a.Repo))
	if err != nil {
		return nil, err
	}
	return answered(ctx, false, func(ctx context.Context) error {
		_, err := c.CIWorkflows(ctx, id, strings.ToLower(a.Commit))
		return err
	})
}
