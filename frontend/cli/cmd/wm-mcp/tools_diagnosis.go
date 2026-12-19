package main

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"wheelmachine/frontend/cli/api"
)

// Why a deployment's run failed, and what to change: read from its runs and that run's log as the API gives them - the log as it
// was kept, its secrets taken out - and nothing else. The hosted server's is its own copy of this (mcp_tools_diagnosis.go), in the
// same words (tools.json), and answers the same.

func diagnosisTool() tool {
	return define("get_deployment_diagnosis", "Diagnose a failed deploy",
		"Why a deployment's newest failed run failed - or the run given - and what to change: the step it failed at, the few lines of "+
			"its log that say why, the cause, and one line on what fixes it; a cause it does not know is said so, with the lines. "+
			deployFailureIsData,
		object([]string{"deployment"}, pDeployment,
			`"run":{"type":"string","minLength":1,"description":"A run of it (dpr_...), as deployment_runs gives it; its newest failed run when left out."}`),
		readsOutside, deploymentDiagnosis)
}

type diagnosisArgs struct {
	Deployment string  `json:"deployment"`
	Run        *string `json:"run"`
}

func (a *diagnosisArgs) check() error {
	if err := needDeployment(a.Deployment); err != nil {
		return err
	}
	if a.Run != nil && strings.TrimSpace(*a.Run) == "" {
		return inputf("run is a run of it (dpr_...), as deployment_runs gives it: leave it out for its newest failed run")
	}
	return nil
}

// What it answers, the same on both servers: the run read, or none; for one that failed, its step, that step in words, its cause,
// one line on what to change (none for a cause it does not know), what the run said and the lines of its log that say why; and a
// note where more is to be said.
type diagnosis struct {
	Deployment string   `json:"deployment"`
	Run        *string  `json:"run"`
	Failed     bool     `json:"failed"`
	Step       *string  `json:"step"`
	Stage      *string  `json:"stage"`
	Cause      *string  `json:"cause"`
	Fix        *string  `json:"fix"`
	Failure    *string  `json:"failure"`
	Lines      []string `json:"lines"`
	Note       *string  `json:"note"`
}

// The most lines quoted, and the most of a line.
const (
	diagnosisLinesMost = 5
	diagnosisLineMost  = 300
)

func deploymentDiagnosis(ctx context.Context, c *api.Client, a *diagnosisArgs) (any, error) {
	id, err := c.FindDeployment(ctx, a.Deployment)
	if err != nil {
		return nil, err
	}
	runs, err := c.DeploymentRuns(ctx, id)
	if err != nil {
		return nil, err
	}
	asked := ""
	if a.Run != nil {
		asked = strings.TrimSpace(*a.Run)
	}
	at := -1
	for i := range runs {
		if asked != "" && runs[i].ID == asked || asked == "" && runs[i].State == "failed" {
			at = i
			break
		}
	}
	out := diagnosis{Deployment: id, Lines: []string{}}
	switch {
	case at < 0 && asked != "":
		return nil, inputf("%s is not one of the last runs of %s: deployment_runs lists them", printable(asked), id)
	case at < 0:
		note := diagnosisNoneFailed
		if d, err := c.GetDeployment(ctx, id); err == nil && d.State == api.DeployNotAnswering {
			note += " " + diagnosisNotAnswering
		}
		out.Note = &note
		return out, nil
	case runs[at].State != "failed":
		out.Run, out.Note = &runs[at].ID, api.Ptr(diagnosisNotFailed(runs[at].State))
		return out, nil
	}
	run := runs[at]
	failure := ""
	if run.Failure != nil {
		failure = *run.Failure
	}
	steps := make([]string, 0, len(run.Steps))
	failedStep := ""
	for _, s := range run.Steps {
		steps = append(steps, s.Step)
		if s.State == "failed" {
			failedStep = s.Step
		}
	}
	text, unread := "", ""
	log, err := c.DeploymentLog(ctx, id, "build", run.ID)
	var refused *api.Error
	switch {
	case errors.As(err, &refused) && (refused.Status == http.StatusForbidden || refused.Status == http.StatusPaymentRequired) &&
		refused.Code != "insufficient_scope":
		// (its log is not this key's to read, or no longer kept: what its run said is all there is)
		unread = refused.Detail
	case err != nil:
		return nil, err
	default:
		text = log.Text
	}
	d := diagnosed(failure, diagnosisStepOf(failedStep, run.Step, steps), text)
	out.Run, out.Failed, out.Failure, out.Lines = &run.ID, true, run.Failure, d.lines
	if d.step != "" {
		out.Step, out.Stage = &d.step, &d.stage
	}
	out.Cause = &d.cause
	if d.fix != "" {
		out.Fix = &d.fix
	}
	var notes []string
	if d.cause == diagnosisUnknown {
		notes = append(notes, diagnosisNotKnown)
	}
	if unread != "" {
		notes = append(notes, "Its log could not be read ("+strings.TrimSuffix(unread, ".")+"): this is read from what its run said alone.")
	}
	if asked == "" {
		// (one begun after it, which may have put it right)
		for _, newer := range runs[:at] {
			if newer.State == "live" {
				notes = append(notes, "A newer run went live after it: "+newer.ID+".")
				break
			}
			if newer.State == "queued" || newer.State == "working" {
				notes = append(notes, "A newer run is under way: "+newer.ID+".")
				break
			}
		}
	}
	if len(notes) > 0 {
		out.Note = api.Ptr(strings.Join(notes, " "))
	}
	return out, nil
}

// What is said where nothing failed, of a deployment that does not answer now, and of a cause not known.
const (
	diagnosisNoneFailed   = "None of its last runs failed: deployment_runs lists them."
	diagnosisNotAnswering = "It is not answering now: deployment_logs with kind app gives what its app writes."
	diagnosisNotKnown     = "Its cause is not one this knows: read its lines, and its whole log with deployment_logs."
)

// What is said of a run asked for that did not fail.
func diagnosisNotFailed(state string) string {
	switch state {
	case "live":
		return "That run did not fail: it went live."
	case "queued", "working":
		return "That run has not ended: it is still under way."
	case "cancelled":
		return "That run did not fail: it was cancelled."
	}
	return "That run did not fail: it is " + state + "."
}

// The step a run failed at: the one its steps say failed, else the one it was at - where the version before was put back (back),
// the step before that, else its check.
func diagnosisStepOf(failed, at string, steps []string) string {
	if failed != "" {
		return failed
	}
	if at == "back" {
		if n := len(steps); n >= 2 && steps[n-1] == "back" {
			return steps[n-2]
		}
		return "check"
	}
	return at
}

// The causes a diagnosis knows, by the names it answers them with.
const (
	diagnosisNoStart      = "no_start_command"
	diagnosisNotListening = "not_listening"
	diagnosisBuild        = "build_error"
	diagnosisMemory       = "out_of_memory"
	diagnosisCrash        = "crash_on_start"
	diagnosisImage        = "image_not_found"
	diagnosisSignIn       = "registry_sign_in"
	diagnosisHealth       = "health_check"
	diagnosisUnknown      = "unknown"
)

// For each cause known: the one line on what to change, and the lines of a log that speak of it (none: what its failure quotes).
var diagnosisKnown = map[string]struct {
	fix   string
	lines *regexp.Regexp
}{
	diagnosisNoStart: {"Give it a start command - change_deployment with start, which starts its app on the port in $PORT - then redeploy it.", nil},
	diagnosisNotListening: {"Make its app listen on 0.0.0.0 at the port it is given in $PORT - not on 127.0.0.1, nor on a port of its own - then redeploy it.",
		regexp.MustCompile(`(?i)listen|127\.0\.0\.1|localhost|0\.0\.0\.0|\bport\b`)},
	diagnosisBuild: {"Fix what its build's lines show - in its code, or its build command with change_deployment - then redeploy it.",
		regexp.MustCompile(`(?i)error|err!|failed|cannot|could not|not found|missing|undefined`)},
	diagnosisMemory: {"It ran out of memory: make it use less, or deploy it anew with more cpus, which come with more memory.",
		diagnosisOutOfMemory},
	diagnosisCrash: {"Its app ended as it started: fix what its last lines show - most often a variable, a file or a package it needs - then redeploy it.",
		regexp.MustCompile(`(?i)error|exception|traceback|panic|cannot|not found|fatal|missing|undefined|denied`)},
	diagnosisImage: {"Check the image's name and tag, that its registry holds it, and for a private one its sign-in, then redeploy it.",
		regexp.MustCompile(`(?i)manifest|not found|no such|does not exist|denied`)},
	diagnosisSignIn: {"Check the name and token it signs in to its registry with - username, and the secret password_secret names - then redeploy it.",
		diagnosisRefused},
	diagnosisHealth: {"Make its app answer at its address within two minutes of starting, or with a 2xx or 3xx within its health check timeout where one is set - a site of files needs an index.html - then redeploy it.",
		regexp.MustCompile(`(?i)error|\b404\b|\b5\d\d\b|health|index\.html`)},
}

// What a log says of memory run out, and of a registry's sign-in refused.
var (
	diagnosisOutOfMemory = regexp.MustCompile(`(?im)out of memory|heap limit|cannot allocate memory|oomkilled|memoryerror|^killed$`)
	diagnosisRefused     = regexp.MustCompile(`(?i)unauthorized|authentication required|incorrect username|invalid username|bad credentials`)
)

// The steps of a run in words.
var diagnosisStages = map[string]string{
	"machine": "Getting ready to run it",
	"files":   "Waiting for its files",
	"fetch":   "Fetching its code",
	"unpack":  "Putting its files in place",
	"pull":    "Pulling its image",
	"build":   "Building it",
	"before":  "Running its command before it starts",
	"start":   "Starting it",
	"check":   "Checking that it answers",
	"open":    "Opening its address",
	"back":    "Putting the version before back",
}

// How a run's failure quotes the last lines of its log, each after the one before.
const (
	diagnosisLinesSaid = "Its last lines:"
	diagnosisLinesJoin = " / "
)

// What a terminal is told in a log - colours, the cursor moved - which says nothing to whoever reads it.
var diagnosisEscapes = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b[@-Z\\-_]`)

type diagnosedRun struct {
	step, stage, cause, fix string
	lines                   []string
}

// A failed run read: its failure's words, the step it failed at and its log.
func diagnosed(failure, step, log string) diagnosedRun {
	logged := diagnosisLinesOf(log)
	var quoted []string
	if _, said, ok := strings.Cut(failure, diagnosisLinesSaid); ok {
		for _, l := range strings.Split(said, diagnosisLinesJoin) {
			if l = strings.TrimSpace(l); l != "" {
				quoted = append(quoted, diagnosisCut(l))
			}
		}
	}
	d := diagnosedRun{step: step, stage: step, cause: diagnosisCauseOf(failure, step, append(append([]string{}, logged...), quoted...))}
	if words, ok := diagnosisStages[step]; ok {
		d.stage = words
	}
	known, isKnown := diagnosisKnown[d.cause]
	if isKnown {
		d.fix = known.fix
	}
	// the lines that say it: those of its log that speak of its cause, else what its failure quotes, else its log's last
	if isKnown && known.lines != nil {
		for _, l := range logged {
			if known.lines.MatchString(l) {
				d.lines = append(d.lines, l)
			}
		}
	}
	if len(d.lines) == 0 {
		d.lines = quoted
	}
	if len(d.lines) == 0 {
		d.lines = logged
	}
	if len(d.lines) > diagnosisLinesMost {
		d.lines = d.lines[len(d.lines)-diagnosisLinesMost:]
	}
	if d.lines == nil {
		d.lines = []string{}
	}
	return d
}

// A failure's cause, from what its run said, the step it failed at and the lines of its log.
func diagnosisCauseOf(failure, step string, lines []string) string {
	f := strings.ToLower(failure)
	all := strings.Join(lines, "\n")
	pulled := strings.Contains(f, "image could not be pulled")
	switch {
	case strings.Contains(f, "registry refused") || strings.Contains(f, "signs in to its registry") || strings.Contains(f, "sign in to a registry") ||
		pulled && diagnosisRefused.MatchString(all):
		return diagnosisSignIn
	case pulled:
		return diagnosisImage
	case strings.Contains(f, "exit 137") || strings.Contains(f, "out of memory") || diagnosisOutOfMemory.MatchString(all):
		return diagnosisMemory
	case strings.Contains(f, "says how it starts") || strings.Contains(f, "set its start command"):
		return diagnosisNoStart
	case strings.Contains(f, "stopped as it started"):
		return diagnosisCrash
	case strings.Contains(f, "nothing answered") || strings.Contains(f, "listen on 0.0.0.0") || strings.Contains(f, "answers inside but not to visitors"):
		return diagnosisNotListening
	case strings.HasPrefix(f, "the build failed") || strings.HasPrefix(f, "the build took longer") || step == "build":
		return diagnosisBuild
	case step == "check" || strings.Contains(f, "first page answers"):
		return diagnosisHealth
	}
	return diagnosisUnknown
}

// A log's lines that say something, as they were last drawn - what a terminal is told taken out, and of a line drawn again in
// its place (\r) the last - each cut to diagnosisLineMost characters.
func diagnosisLinesOf(log string) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(strings.ToValidUTF8(log, "�"), "\x00", ""), "\n") {
		l = strings.TrimRight(l, "\r")
		if i := strings.LastIndexByte(l, '\r'); i >= 0 {
			l = l[i+1:]
		}
		if l = strings.TrimSpace(diagnosisEscapes.ReplaceAllString(l, "")); l != "" {
			out = append(out, diagnosisCut(l))
		}
	}
	return out
}

func diagnosisCut(l string) string {
	if utf8.RuneCountInString(l) <= diagnosisLineMost {
		return l
	}
	return string([]rune(l)[:diagnosisLineMost]) + "…"
}
