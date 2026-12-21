package fakeapi

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"wheelmachine/frontend/cli/api"
)

// CI, as the API answers it: the repositories a test gives the stand-in (CIRepos), and a run that goes through the states a
// test gives it (CISteps), one at each wait, from the run it was begun as.

type ciFake struct {
	mu    sync.Mutex
	repos []api.CIRepo
	runs  map[string][]api.CIRun // each run's states still to come, the first of them now
	asked []api.CIRunCreate
	// each run asked to run again, as it was asked
	reruns []CIRerun
	// each change of a repository asked: its id, and the body
	patches []CIPatch
	// each run's tests a test gave, in the order the API lists them, and their counts
	tests map[string]ciFakeTests
	// the files each run saved a test gave, in the order the API lists them, with their bytes
	files map[string]ciFakeFiles
	// each run waiting for a person asked to start
	starts []string
	// each repository's workflow files a test gave, by its id
	workflows map[string]api.CIWorkflows
	// the ends of steps' logs a test gave, by their run, job and step as they are asked for (ciLogKey)
	logs map[string]string
	// each repository's merge queue: its entries, those in line in their order and those that left; and each add and removal
	// asked of it
	queue      map[string][]api.CIQueueEntry
	queueAsked []CIQueueAsk
	// the clash fixes, the newest first; their logs; how the next fix asked for ends, and how each going reads at its next read;
	// and each fix and undo asked
	fixes    []api.CIFix
	fixLogs  map[string]api.CIFixLog
	fixEnd   *api.CIFix
	fixEnds  map[string]api.CIFix
	fixAsked []CIFixAsk
	// each wait asked, its query as it came; and each wait on a repository's worker
	waits     []string
	repoWaits []string
	// each repository's runs by day a test gave, and each query asked of them as it came
	days      map[string]api.CIDays
	daysAsked []string
}

// CIDaysHeld sets a repository's runs by day, as the API answers them whatever days are asked.
func (s *Server) CIDaysHeld(repo string, v api.CIDays) {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	if s.ci.days == nil {
		s.ci.days = map[string]api.CIDays{}
	}
	s.ci.days[repo] = v
}

// CIDaysAsked is each query asked of a repository's runs by day, as it came.
func (s *Server) CIDaysAsked() []string {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	return append([]string(nil), s.ci.daysAsked...)
}

// CIFixAsk is a clash fix asked of the stand-in, or an undo: Act is "fix" or "undo".
type CIFixAsk struct {
	Repo, Act string
	Pull      int
	Fix       string
}

// CIFixesHeld sets the clash fixes the API holds, the newest first.
func (s *Server) CIFixesHeld(fixes ...api.CIFix) {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	s.ci.fixes = append([]api.CIFix{}, fixes...)
}

// CIFixLogHeld sets a clash fix's log.
func (s *Server) CIFixLogHeld(id string, log api.CIFixLog) {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	if s.ci.fixLogs == nil {
		s.ci.fixLogs = map[string]api.CIFixLog{}
	}
	s.ci.fixLogs[id] = log
}

// CIFixWillEnd sets how the next fix asked for ends: one failed with no answer of its model's taken is answered so at once, as a
// fix that could not begin is; any other is answered working, and reads as it ended from its next read.
func (s *Server) CIFixWillEnd(x api.CIFix) {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	s.ci.fixEnd = &x
}

// CIFixAsked is every clash fix and undo asked, in order.
func (s *Server) CIFixAsked() []CIFixAsk {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	return append([]CIFixAsk{}, s.ci.fixAsked...)
}

// The place of a clash fix among those held: -1 for none.
func (f *ciFake) fixAt(id string) int {
	return slices.IndexFunc(f.fixes, func(x api.CIFix) bool { return x.ID == id })
}

// CIQueueAsk is an add to a merge queue's line, or a removal, asked of the stand-in: Act is "add" or "remove".
type CIQueueAsk struct {
	Repo, Act string
	Pull      int
	Jump      bool
}

// CIQueueEntries sets a repository's merge queue: its entries, those in line in their order, and those that left.
func (s *Server) CIQueueEntries(repo string, entries ...api.CIQueueEntry) {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	if s.ci.queue == nil {
		s.ci.queue = map[string][]api.CIQueueEntry{}
	}
	s.ci.queue[repo] = append([]api.CIQueueEntry{}, entries...)
}

// CIQueueAsked is every add and removal asked of a merge queue, in order.
func (s *Server) CIQueueAsked() []CIQueueAsk {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	return append([]CIQueueAsk{}, s.ci.queueAsked...)
}

// Whether a merge queue's entry is in its line: not merged, and not left.
func ciInLine(state string) bool { return state != "merged" && state != "left" }

// A repository's merge queue's entries placed: each in line its place on its branch, in their order - those that left, none.
func (f *ciFake) placed(repo string) {
	n := map[string]int{}
	for i := range f.queue[repo] {
		e := &f.queue[repo][i]
		e.Place = nil
		if ciInLine(e.State) {
			n[e.Branch]++
			place := n[e.Branch]
			e.Place = &place
		}
	}
}

// A pull request's newest entry in a repository's merge queue: the one in line, else the last that left - -1 for none.
func (f *ciFake) entryOf(repo string, pull int) int {
	line := f.queue[repo]
	if at := slices.IndexFunc(line, func(e api.CIQueueEntry) bool { return e.Pull == pull && ciInLine(e.State) }); at >= 0 {
		return at
	}
	for i := len(line) - 1; i >= 0; i-- {
		if line[i].Pull == pull {
			return i
		}
	}
	return -1
}

func (f *ciFake) repoOf(id string) (api.CIRepo, bool) {
	for _, repo := range f.repos {
		if repo.ID == id {
			return repo, true
		}
	}
	return api.CIRepo{}, false
}

// CILog sets the end of a step's log, as the API answers it for the run, job ("" for none) and step asked.
func (s *Server) CILog(run, job, step, text string) {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	if s.ci.logs == nil {
		s.ci.logs = map[string]string{}
	}
	s.ci.logs[ciLogKey(run, job, step)] = text
}

func ciLogKey(run, job, step string) string { return run + "\x00" + job + "\x00" + step }

// CIWorkflows sets a repository's workflow files, as the API lists them: answered with the commit asked for, where one is.
func (s *Server) CIWorkflows(repo string, list api.CIWorkflows) {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	if s.ci.workflows == nil {
		s.ci.workflows = map[string]api.CIWorkflows{}
	}
	s.ci.workflows[repo] = list
}

type ciFakeFiles struct {
	names   []string
	bytes   map[string][]byte
	leftOut int
	words   *string
}

// CIFiles sets the files a run saved - each name its bytes, listed by their names' order - and how many it left out, and why.
func (s *Server) CIFiles(run string, files map[string]string, leftOut int, words string) {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	if s.ci.files == nil {
		s.ci.files = map[string]ciFakeFiles{}
	}
	f := ciFakeFiles{bytes: map[string][]byte{}, leftOut: leftOut}
	for name, b := range files {
		f.names = append(f.names, name)
		f.bytes[name] = []byte(b)
	}
	sort.Strings(f.names)
	if words != "" {
		f.words = &words
	}
	s.ci.files[run] = f
}

type ciFakeTests struct {
	counts api.CITestCounts
	list   []api.CITest
}

// CITests sets a run's tests, in the order the API lists them (those that failed first), and how many there were of each state.
func (s *Server) CITests(run string, counts api.CITestCounts, tests ...api.CITest) {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	if s.ci.tests == nil {
		s.ci.tests = map[string]ciFakeTests{}
	}
	s.ci.tests[run] = ciFakeTests{counts: counts, list: tests}
}

// CIPatch is a change of a repository asked of the stand-in.
type CIPatch struct {
	ID   string
	Body map[string]any
}

// CIPatches is every change of a repository asked, in order.
func (s *Server) CIPatches() []CIPatch {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	return append([]CIPatch{}, s.ci.patches...)
}

// CIRepos sets the repositories set up for CI.
func (s *Server) CIRepos(repos ...api.CIRepo) {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	s.ci.repos = repos
}

// CISteps sets the states the next run begun goes through, the first of them what its beginning answers.
func (s *Server) CISteps(states ...api.CIRun) {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	if s.ci.runs == nil {
		s.ci.runs = map[string][]api.CIRun{}
	}
	s.ci.runs[""] = states
}

// CIAsked is every run asked for, in order.
func (s *Server) CIAsked() []api.CIRunCreate {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	return append([]api.CIRunCreate{}, s.ci.asked...)
}

// CIHeld sets a run as the API holds it now - such as a pull request's from a fork, waiting for a person - going through the
// states given, from the first: a start moves it to the next, as each wait after does.
func (s *Server) CIHeld(states ...api.CIRun) {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	if s.ci.runs == nil {
		s.ci.runs = map[string][]api.CIRun{}
	}
	s.ci.runs[states[0].ID] = states
}

// CIWaits is every wait for a run asked, in order: its query as it came (since, state, failures and timeout_s).
func (s *Server) CIWaits() []string {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	return append([]string{}, s.ci.waits...)
}

// CIRepoWaits is every wait on a repository's worker asked, in order: its query as it came (timeout_s and ready_after).
func (s *Server) CIRepoWaits() []string {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	return append([]string{}, s.ci.repoWaits...)
}

// CIStarts is every run asked to start, in order.
func (s *Server) CIStarts() []string {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	return append([]string{}, s.ci.starts...)
}

// A run asked to run again: its id, the job asked ("" for all of it), and whether its failed legs were.
type CIRerun struct {
	Run, Job string
	Failed   bool
}

// CIReruns is every run asked to run again, in order.
func (s *Server) CIReruns() []CIRerun {
	s.ci.mu.Lock()
	defer s.ci.mu.Unlock()
	return append([]CIRerun{}, s.ci.reruns...)
}

func (s *Server) ciRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/ci/runners/link", s.runnerLink)
	mux.HandleFunc("POST /v1/ci/runners/claim", s.claimRunner)
	mux.HandleFunc("GET /v1/ci/repos", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		reply(w, 200, map[string]any{"object": "list", "data": append([]api.CIRepo{}, s.ci.repos...), "next": nil})
	})
	// (a repository set up: answered as the API answers it, its worker being made - on the branch asked, or main, with the CPUs
	// asked, or 2; one set up already is refused, as the API refuses it)
	mux.HandleFunc("POST /v1/ci/repos", func(w http.ResponseWriter, r *http.Request) {
		var in api.CIRepoCreate
		if !decode(w, r, &in, false) {
			return
		}
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		for _, repo := range s.ci.repos {
			if strings.EqualFold(repo.Repo, in.Repo) {
				refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: in.Repo + " is set up for CI already"})
				return
			}
		}
		repo := api.CIRepo{Object: "ci_repo", ID: fmt.Sprintf("ci_%026d", len(s.ci.repos)+1), Repo: in.Repo, Host: cmp.Or(in.Host, "github.com"),
			Provider: "github", Branch: cmp.Or(in.Branch, "main"), CPUs: cmp.Or(in.CPUs, 2), MemoryGB: 4 * cmp.Or(in.CPUs, 2), Secrets: []string{}, Timeout: "6h", Keep: "30d",
			Worker: api.CIWorker{State: "making"}, CreatedAt: s.Now().UTC()}
		s.ci.repos = append(s.ci.repos, repo)
		reply(w, 201, repo)
	})
	// (a repository's worker brought up to date: answered at once, as the API answers it, its worker warming)
	mux.HandleFunc("POST /v1/ci/repos/{ci_repo_id}/refresh", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		for i, repo := range s.ci.repos {
			if repo.ID == r.PathValue("ci_repo_id") {
				s.ci.repos[i].Worker.State = "warming"
				reply(w, 202, s.ci.repos[i])
				return
			}
		}
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI repository"})
	})
	mux.HandleFunc("GET /v1/ci/repos/{ci_repo_id}", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		for _, repo := range s.ci.repos {
			if repo.ID == r.PathValue("ci_repo_id") {
				reply(w, 200, repo)
				return
			}
		}
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI repository"})
	})
	// (a repository's change: the repository answered with what was asked put on it, as the API answers it)
	mux.HandleFunc("PATCH /v1/ci/repos/{ci_repo_id}", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "the body is not right"})
			return
		}
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		s.ci.patches = append(s.ci.patches, CIPatch{ID: r.PathValue("ci_repo_id"), Body: in})
		for _, repo := range s.ci.repos {
			if repo.ID != r.PathValue("ci_repo_id") {
				continue
			}
			raw, _ := json.Marshal(repo)
			var out map[string]any
			_ = json.Unmarshal(raw, &out)
			for k, v := range in {
				out[k] = v
			}
			// (its CPUs said: CI's own size of them, as the API answers it - 4 GB of memory for each)
			if cpus, ok := in["cpus"].(float64); ok {
				out["memory_gb"] = 4 * cpus
			}
			// (a webhook's address set: answered as the API answers it, with its secret this once)
			if hook, ok := in["webhook"].(string); ok {
				out["webhook"] = nil
				if hook != "" {
					out["webhook"] = map[string]any{"url": hook, "on": true, "secret": "whsec_fake"}
				}
			}
			// (its runs' cloud sign-in turned on or off: answered as the API shows it, its issuer and subjects as they were)
			if on, ok := in["oidc"].(bool); ok {
				out["oidc"] = nil
				if repo.OIDC != nil {
					o := *repo.OIDC
					o.On = on
					out["oidc"] = o
				}
			}
			// (its alerts changed: answered as the API shows them, a Slack address by its host and its last 4 characters alone)
			if asked, ok := in["alerts"].(map[string]any); ok {
				alerts := map[string]any{"cant_start": true, "to": "pusher", "failed": true, "fixed": true, "slow": true, "email": true, "slack": nil, "folded": true}
				if repo.Alerts != nil {
					raw, _ := json.Marshal(repo.Alerts)
					_ = json.Unmarshal(raw, &alerts)
				}
				for k, v := range asked {
					switch k {
					case "slack":
						alerts["slack"] = nil
						if hook, _ := v.(string); len(hook) >= 4 {
							alerts["slack"] = map[string]any{"host": "hooks.slack.com", "ends": hook[len(hook)-4:], "on": true}
						}
					case "slack_on":
						if slack, ok := alerts["slack"].(map[string]any); ok {
							slack["on"] = v
						}
					default:
						alerts[k] = v
					}
				}
				out["alerts"] = alerts
			}
			reply(w, 200, out)
			return
		}
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI repository"})
	})
	mux.HandleFunc("POST /v1/ci/runs", func(w http.ResponseWriter, r *http.Request) {
		var in api.CIRunCreate
		// (its inputs too, as they were sent: {} is a run by hand with each input its default)
		var by struct {
			Inputs map[string]any `json:"inputs"`
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil || json.Unmarshal(raw, &in) != nil || json.Unmarshal(raw, &by) != nil {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "the body is not right"})
			return
		}
		in.Inputs = by.Inputs
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		s.ci.asked = append(s.ci.asked, in)
		states := s.ci.runs[""]
		if len(states) == 0 {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI repository"})
			return
		}
		delete(s.ci.runs, "")
		s.ci.runs[states[0].ID] = states
		reply(w, 201, states[0])
	})
	// (a wait answers without its step list, as the API's does: a run read alone says it)
	run := func(w http.ResponseWriter, r *http.Request, next, waited bool) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		states := s.ci.runs[r.PathValue("ci_run_id")]
		if len(states) == 0 {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI run"})
			return
		}
		if next && len(states) > 1 {
			states = states[1:]
			s.ci.runs[r.PathValue("ci_run_id")] = states
		}
		out := states[0]
		if waited {
			out.StepList = nil
		}
		reply(w, 200, out)
	}
	// (a run begun before runs again as the next run begun: the states CISteps gave)
	mux.HandleFunc("POST /v1/ci/runs/{ci_run_id}/rerun", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Job    string `json:"job"`
			Failed bool   `json:"failed"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "the body is not right"})
			return
		}
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		if len(s.ci.runs[r.PathValue("ci_run_id")]) == 0 {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI run"})
			return
		}
		s.ci.reruns = append(s.ci.reruns, CIRerun{Run: r.PathValue("ci_run_id"), Job: in.Job, Failed: in.Failed})
		states := s.ci.runs[""]
		if len(states) == 0 {
			refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "this run is still going"})
			return
		}
		delete(s.ci.runs, "")
		s.ci.runs[states[0].ID] = states
		reply(w, 201, states[0])
	})
	// (a run waiting for a person started: it moves to its next state given; one not waiting is refused, as the API refuses it)
	mux.HandleFunc("POST /v1/ci/runs/{ci_run_id}/start", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		id := r.PathValue("ci_run_id")
		states := s.ci.runs[id]
		switch {
		case len(states) == 0:
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI run"})
			return
		case states[0].State != "waiting" || len(states) == 1:
			refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "this run is not waiting to be started: it was started, or it ended"})
			return
		}
		s.ci.starts = append(s.ci.starts, id)
		s.ci.runs[id] = states[1:]
		reply(w, 200, states[1])
	})
	// (an ended run's copy kept longer: minutes from now, as the API keeps it; one going, or that keeps no copy, refused as it is)
	mux.HandleFunc("POST /v1/ci/runs/{ci_run_id}/keep", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Minutes int `json:"minutes"`
		}
		if !decode(w, r, &in, false) {
			return
		}
		if in.Minutes < 1 || in.Minutes > 1440 {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "minutes is between 1 and 1440"})
			return
		}
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		states := s.ci.runs[r.PathValue("ci_run_id")]
		switch {
		case len(states) == 0:
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI run"})
			return
		case states[0].Machine == nil || states[0].Going():
			refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "only an ended run whose copy is still kept can be kept longer"})
			return
		}
		until := s.Now().UTC().Add(time.Duration(in.Minutes) * time.Minute)
		states[0].KeptUntil = &until
		reply(w, 200, states[0])
	})
	mux.HandleFunc("GET /v1/ci/runs/{ci_run_id}", func(w http.ResponseWriter, r *http.Request) { run(w, r, false, false) })
	// (the runs begun, each as it is now, the newest first)
	mux.HandleFunc("GET /v1/ci/runs", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		out := []api.CIRun{}
		for id, states := range s.ci.runs {
			if id != "" && len(states) > 0 {
				out = append(out, states[0])
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
		reply(w, 200, map[string]any{"object": "list", "data": out, "next": nil})
	})
	// (a run's tests a test gave: of one state, with q in their names, a page at a time - after, how far into them it was)
	mux.HandleFunc("GET /v1/ci/runs/{ci_run_id}/tests", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		kept, ok := s.ci.tests[r.PathValue("ci_run_id")]
		if !ok {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI run"})
			return
		}
		q := r.URL.Query()
		limit, err := strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 200 {
			limit = 50
		}
		from, _ := strconv.Atoi(q.Get("after"))
		data, next, part := []api.CITest{}, (*string)(nil), strings.ToLower(q.Get("q"))
		for i := max(from, 0); i < len(kept.list); i++ {
			t := kept.list[i]
			if st := q.Get("state"); st != "" && t.State != st || !strings.Contains(strings.ToLower(t.Name), part) {
				continue
			}
			if len(data) == limit {
				n := strconv.Itoa(i)
				next = &n
				break
			}
			data = append(data, t)
		}
		reply(w, 200, map[string]any{"object": "list", "data": data, "next": next, "counts": kept.counts, "left_out": 0})
	})
	// (the files a run saved a test gave, a page at a time - after, how far into them it was - and one of them by its name, its / written
	// %2F)
	mux.HandleFunc("GET /v1/ci/runs/{ci_run_id}/files", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		kept, ok := s.ci.files[r.PathValue("ci_run_id")]
		if !ok {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI run"})
			return
		}
		q := r.URL.Query()
		limit, err := strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 200 {
			limit = 50
		}
		from, _ := strconv.Atoi(q.Get("after"))
		data, next := []api.CIFile{}, (*string)(nil)
		for i := max(from, 0); i < len(kept.names); i++ {
			if len(data) == limit {
				n := strconv.Itoa(i)
				next = &n
				break
			}
			data = append(data, api.CIFile{Name: kept.names[i], Size: int64(len(kept.bytes[kept.names[i]]))})
		}
		reply(w, 200, map[string]any{"object": "list", "data": data, "next": next, "left_out": kept.leftOut, "words": kept.words})
	})
	mux.HandleFunc("GET /v1/ci/runs/{ci_run_id}/files/{file_path}", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		b, ok := s.ci.files[r.PathValue("ci_run_id")].bytes[r.PathValue("file_path")]
		if !ok {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "this run saved no file of that name"})
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		_, _ = w.Write(b)
	})
	// (the end of a step's log a test gave, as text: by the step asked, and the job beside it where one is - and, where it gave none,
	// what the API answers of a step none was kept of)
	mux.HandleFunc("GET /v1/ci/runs/{ci_run_id}/log", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("step") == "" {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "say which step: its number or its name with its job, or `<job> / <step>` as the run's failures say it"})
			return
		}
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		text, ok := s.ci.logs[ciLogKey(r.PathValue("ci_run_id"), q.Get("job"), q.Get("step"))]
		if !ok {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no log of it was kept"})
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(text))
	})
	mux.HandleFunc("GET /v1/ci/repos/{ci_repo_id}/workflows", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		list, ok := s.ci.workflows[r.PathValue("ci_repo_id")]
		if !ok {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI repository"})
			return
		}
		if commit := r.URL.Query().Get("commit"); commit != "" {
			list.Commit = commit
		}
		reply(w, 200, list)
	})
	mux.HandleFunc("GET /v1/ci/runs/{ci_run_id}/wait", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		s.ci.waits = append(s.ci.waits, r.URL.RawQuery)
		s.ci.mu.Unlock()
		run(w, r, strings.TrimSpace(r.URL.Query().Get("since")) != "", true)
	})
	// (a wait on a repository's worker: answered at once, the repository as a test set it, its query kept)
	mux.HandleFunc("GET /v1/ci/repos/{ci_repo_id}/wait", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		s.ci.repoWaits = append(s.ci.repoWaits, r.URL.RawQuery)
		repo, ok := s.ci.repoOf(r.PathValue("ci_repo_id"))
		if !ok {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI repository"})
			return
		}
		reply(w, 200, repo)
	})
	s.ciQueueRoutes(mux)
	s.ciFixRoutes(mux)
	s.ciRunnerRoutes(mux)
	// a repository's runs by day: those a test gave, else none on each day asked
	mux.HandleFunc("GET /v1/ci/repos/{ci_repo_id}/days", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		repo, ok := s.ci.repoOf(r.PathValue("ci_repo_id"))
		if !ok {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI repository"})
			return
		}
		s.ci.daysAsked = append(s.ci.daysAsked, r.URL.RawQuery)
		days := 7
		if v := r.URL.Query().Get("days"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 31 {
				refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "days is between 1 and 31"})
				return
			}
			days = n
		}
		if v, ok := s.ci.days[repo.ID]; ok {
			reply(w, 200, v)
			return
		}
		none := api.CIDayCounts{ErrorCauses: map[string]int{}, StartedAgainCauses: map[string]int{}}
		until := time.Now().UTC()
		v := api.CIDays{Object: "ci_days", CIRepo: repo.ID, Repo: repo.Repo, Since: until.AddDate(0, 0, 1-days).Format(time.DateOnly),
			Until: until.Format(time.DateOnly), CIDayCounts: none, Days: []api.CIDay{}}
		for i := 0; i < days; i++ {
			v.Days = append(v.Days, api.CIDay{Day: until.AddDate(0, 0, -i).Format(time.DateOnly), CIDayCounts: none})
		}
		reply(w, 200, v)
	})
}

// Wheelflow's own merge queue, as the API answers it: a branch's line, as the entries a test gave stand; a pull request added
// last - or first, with jump - and taken out.
func (s *Server) ciQueueRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/ci/repos/{ci_repo_id}/queue", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		repo, ok := s.ci.repoOf(r.PathValue("ci_repo_id"))
		if !ok {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI repository"})
			return
		}
		branch := r.URL.Query().Get("branch")
		if branch == "" {
			branch = repo.Branch
			if len(repo.QueueBranches) > 0 {
				branch = repo.QueueBranches[0]
			}
		}
		depth, method := repo.QueueDepth, repo.QueueMethod
		if depth == 0 {
			depth = 5
		}
		if method == "" {
			method = "merge"
		}
		s.ci.placed(repo.ID)
		q := api.CIQueue{Object: "ci_queue", CIRepo: repo.ID, Repo: repo.Repo, Branch: branch, By: "wheelflow", On: repo.Queue == "on",
			Depth: depth, Method: method, Paused: repo.Paused, Entries: []api.CIQueueEntry{}}
		for _, e := range s.ci.queue[repo.ID] {
			if e.Branch != branch || !ciInLine(e.State) {
				continue
			}
			q.Entries = append(q.Entries, e)
			switch e.State {
			case "testing":
				q.Testing++
			case "waiting":
				q.Waiting++
			}
		}
		reply(w, 200, q)
	})
	mux.HandleFunc("POST /v1/ci/repos/{ci_repo_id}/queue", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Pull int  `json:"pull"`
			Jump bool `json:"jump"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Pull <= 0 {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "pull is the pull request's number, such as 12"})
			return
		}
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		repo, ok := s.ci.repoOf(r.PathValue("ci_repo_id"))
		if !ok {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI repository"})
			return
		}
		if repo.Queue != "on" {
			refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: repo.Repo + "'s merge queue is off: turn it on - wm ci set " + repo.Repo + " --queue on"})
			return
		}
		s.ci.queueAsked = append(s.ci.queueAsked, CIQueueAsk{Repo: repo.ID, Act: "add", Pull: in.Pull, Jump: in.Jump})
		if s.ci.queue == nil {
			s.ci.queue = map[string][]api.CIQueueEntry{}
		}
		line, status := s.ci.queue[repo.ID], 200
		at := slices.IndexFunc(line, func(e api.CIQueueEntry) bool { return e.Pull == in.Pull && ciInLine(e.State) })
		if at < 0 {
			line = append(line, api.CIQueueEntry{Object: "ci_queue_entry", CIRepo: repo.ID, Repo: repo.Repo, Pull: in.Pull,
				Title: fmt.Sprintf("Pull request #%d", in.Pull), Branch: repo.Branch, State: "waiting", Words: "Waiting to be tested", Ahead: []int{}})
			at, status = len(line)-1, 201
		}
		restarted := 0
		if in.Jump && at > 0 {
			// (put first: every test going, or passed, starts again)
			for i, e := range line {
				if i != at && ciInLine(e.State) && (e.State == "testing" || e.State == "passed") {
					restarted++
				}
			}
			e := line[at]
			e.Jumped = true
			line = append([]api.CIQueueEntry{e}, slices.Delete(line, at, at+1)...)
			at = 0
		}
		s.ci.queue[repo.ID] = line
		s.ci.placed(repo.ID)
		out := s.ci.queue[repo.ID][at]
		if in.Jump {
			out.Restarted = &restarted
		}
		reply(w, status, out)
	})
	mux.HandleFunc("GET /v1/ci/repos/{ci_repo_id}/queue/{pull}", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		repo, ok := s.ci.repoOf(r.PathValue("ci_repo_id"))
		if !ok {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI repository"})
			return
		}
		pull, _ := strconv.Atoi(r.PathValue("pull"))
		at := s.ci.entryOf(repo.ID, pull)
		if at < 0 {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: fmt.Sprintf("#%d was never in %s's merge queue", pull, repo.Repo)})
			return
		}
		s.ci.placed(repo.ID)
		reply(w, 200, s.ci.queue[repo.ID][at])
	})
	mux.HandleFunc("DELETE /v1/ci/repos/{ci_repo_id}/queue/{pull}", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		repo, ok := s.ci.repoOf(r.PathValue("ci_repo_id"))
		if !ok {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI repository"})
			return
		}
		pull, _ := strconv.Atoi(r.PathValue("pull"))
		at := s.ci.entryOf(repo.ID, pull)
		if at < 0 {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: fmt.Sprintf("#%d was never in %s's merge queue", pull, repo.Repo)})
			return
		}
		e := &s.ci.queue[repo.ID][at]
		if e.State == "merging" {
			refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: fmt.Sprintf("#%d is being merged on GitHub now", pull)})
			return
		}
		s.ci.queueAsked = append(s.ci.queueAsked, CIQueueAsk{Repo: repo.ID, Act: "remove", Pull: pull})
		if ciInLine(e.State) {
			why := "removed"
			e.State, e.Why, e.Words = "left", &why, "Taken out of the line by a person"
		}
		s.ci.placed(repo.ID)
		reply(w, 200, s.ci.queue[repo.ID][at])
	})
}

// Wheelflow's clash fixes, as the API answers them: one asked for, made from the end a test gave it (CIFixWillEnd); those held
// listed, the newest first, as asked; one read, and its log; and one that pushed, undone.
func (s *Server) ciFixRoutes(mux *http.ServeMux) {
	noFix := func(w http.ResponseWriter, r *http.Request) {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such clash fix"})
	}
	mux.HandleFunc("POST /v1/ci/fixes", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			CIRepo string `json:"ci_repo"`
			Pull   int    `json:"pull"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Pull <= 0 {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "pull is the pull request's number, such as 12"})
			return
		}
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		repo, ok := s.ci.repoOf(in.CIRepo)
		if !ok {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI repository"})
			return
		}
		for _, x := range s.ci.fixes {
			if x.CIRepo == repo.ID && x.Pull == in.Pull && (x.State == "working" || x.State == "checking") {
				refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: fmt.Sprintf("a fix of #%d goes already: %s", in.Pull, x.ID)})
				return
			}
		}
		s.ci.fixAsked = append(s.ci.fixAsked, CIFixAsk{Repo: repo.ID, Act: "fix", Pull: in.Pull})
		id := fmt.Sprintf("cfx_%026d", len(s.ci.fixAsked))
		x := api.CIFix{Object: "ci_fix", ID: id, CIRepo: repo.ID, Repo: repo.Repo, Pull: in.Pull, PullBranch: fmt.Sprintf("pr-%d", in.Pull),
			Branch: repo.Branch, State: "working", Words: "Working", Files: []api.CIFixFile{}, HeadBefore: strings.Repeat("a", 40),
			StartedBy: api.CIFixStarter{By: "person"}}
		if end := s.ci.fixEnd; end != nil {
			s.ci.fixEnd = nil
			ended := *end
			ended.Object, ended.ID, ended.CIRepo, ended.Repo, ended.Pull = "ci_fix", id, repo.ID, repo.Repo, in.Pull
			ended.PullBranch, ended.Branch, ended.HeadBefore, ended.StartedBy = x.PullBranch, x.Branch, x.HeadBefore, x.StartedBy
			if ended.State == "failed" && ended.Turns == 0 {
				x = ended
			} else {
				if s.ci.fixEnds == nil {
					s.ci.fixEnds = map[string]api.CIFix{}
				}
				s.ci.fixEnds[id] = ended
			}
		}
		s.ci.fixes = append([]api.CIFix{x}, s.ci.fixes...)
		reply(w, 201, x)
	})
	mux.HandleFunc("GET /v1/ci/fixes", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		pull, _ := strconv.Atoi(q.Get("pull"))
		most, _ := strconv.Atoi(q.Get("limit"))
		if most == 0 {
			most = 50
		}
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		out := []api.CIFix{}
		for _, x := range s.ci.fixes {
			if (q.Get("ci_repo") == "" || x.CIRepo == q.Get("ci_repo")) && (pull == 0 || x.Pull == pull) && (q.Get("state") == "" || x.State == q.Get("state")) &&
				len(out) < most {
				out = append(out, x)
			}
		}
		reply(w, 200, map[string]any{"object": "list", "data": out, "next": nil})
	})
	mux.HandleFunc("GET /v1/ci/fixes/{ci_fix_id}", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		at := s.ci.fixAt(r.PathValue("ci_fix_id"))
		if at < 0 {
			noFix(w, r)
			return
		}
		if ended, ok := s.ci.fixEnds[s.ci.fixes[at].ID]; ok {
			// (a fix going, read again: as it ended)
			delete(s.ci.fixEnds, ended.ID)
			s.ci.fixes[at] = ended
		}
		reply(w, 200, s.ci.fixes[at])
	})
	mux.HandleFunc("GET /v1/ci/fixes/{ci_fix_id}/log", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		id := r.PathValue("ci_fix_id")
		if s.ci.fixAt(id) < 0 {
			noFix(w, r)
			return
		}
		log, ok := s.ci.fixLogs[id]
		if !ok {
			log = api.CIFixLog{Object: "ci_fix_log", CIFix: id, Steps: []api.CIFixStep{}}
		}
		reply(w, 200, log)
	})
	mux.HandleFunc("POST /v1/ci/fixes/{ci_fix_id}/undo", func(w http.ResponseWriter, r *http.Request) {
		s.ci.mu.Lock()
		defer s.ci.mu.Unlock()
		at := s.ci.fixAt(r.PathValue("ci_fix_id"))
		if at < 0 {
			noFix(w, r)
			return
		}
		x := &s.ci.fixes[at]
		switch x.State {
		case "undone":
			reply(w, 200, *x)
			return
		case "pushed":
		default:
			refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: fmt.Sprintf("only a fix that pushed is undone: %s is %s", x.ID, x.State)})
			return
		}
		s.ci.fixAsked = append(s.ci.fixAsked, CIFixAsk{Repo: x.CIRepo, Act: "undo", Pull: x.Pull, Fix: x.ID})
		x.State, x.UndoUntil = "undone", nil
		x.Words = fmt.Sprintf("Undone by a person: %s set back to %s.", x.PullBranch, x.HeadBefore[:min(len(x.HeadBefore), 8)])
		reply(w, 200, *x)
	})
}
