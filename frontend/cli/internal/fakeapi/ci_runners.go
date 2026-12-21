package fakeapi

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"wheelmachine/frontend/cli/api"
)

// A runner's computer's link (linkCIRunner), as the API offers one, for the tests of wm ci runner. RunnerToken is the one token it
// takes, in place of the key. Each link opened is given the next of RunnerLinks: refused with its Refuse bye in place of a welcome;
// or welcomed, asked its Asks one at a time - each answer kept before the next is asked - then its Together all at once, their
// answers kept as they come, and ended with its Bye, or dropped with no word where that is nil. With none left to give, a link is
// refused as a token the API does not know.

// RunnerLink is how one link goes.
type RunnerLink struct {
	Refuse   *api.RunnerBye
	Asks     []api.RunnerAsk
	Together []api.RunnerAsk
	Bye      *api.RunnerBye
}

type runnerFake struct {
	mu      sync.Mutex
	opened  int
	hellos  []api.RunnerHello
	answers [][]api.RunnerAnswer
	// each repository's runners, the oldest first, by its id - none with its token - and each runner made here, with its token,
	// and withdrawn, by its id, in order (the routes below)
	held      map[string][]api.CIRunner
	made      []api.CIRunner
	withdrawn []string
	// the runners asked for, in order, each with its claim's code (askRunner, claimRunner); and what each claim said of its computer
	asked      []runnerAsked
	claimsFrom []api.CIRunnerClaimFrom
}

// A runner asked for: its request, its repository and name, its claim's code, how many of its claims were answered waiting,
// whether it was claimed, and the computer its claim is paired with.
type runnerAsked struct {
	request, repo, name, code string
	waits                     int
	claimed                   bool
	// the secret of the computer that first claimed it, which each claim after must say too (claimRunner)
	pair string
}

// RunnerClaimsFrom is what each claim of a runner asked for said of its computer, in order.
func (s *Server) RunnerClaimsFrom() []api.CIRunnerClaimFrom {
	s.runners.mu.Lock()
	defer s.runners.mu.Unlock()
	return append([]api.CIRunnerClaimFrom(nil), s.runners.claimsFrom...)
}

// A claim's secret, as the API takes it: 32 to 128 letters, digits, '-' and '_'.
func runnerPairWell(p string) bool {
	if len(p) < 32 || len(p) > 128 {
		return false
	}
	for _, r := range p {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// A computer's name, as the API takes it: letters, digits, '.', '_' and '-', up to 64.
func runnerComputerWell(c string) bool {
	if c == "" || len(c) > 64 {
		return false
	}
	for _, r := range c {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// RunnerHellos is what each linked computer said of itself, in order.
func (s *Server) RunnerHellos() []api.RunnerHello {
	s.runners.mu.Lock()
	defer s.runners.mu.Unlock()
	return append([]api.RunnerHello(nil), s.runners.hellos...)
}

// RunnerAnswers is each link's answers, as they came.
func (s *Server) RunnerAnswers() [][]api.RunnerAnswer {
	s.runners.mu.Lock()
	defer s.runners.mu.Unlock()
	out := make([][]api.RunnerAnswer, len(s.runners.answers))
	for i, a := range s.runners.answers {
		out[i] = append([]api.RunnerAnswer(nil), a...)
	}
	return out
}

func (s *Server) runnerLink(w http.ResponseWriter, r *http.Request) {
	if s.RunnerToken == "" || r.Header.Get("Authorization") != "Bearer "+s.RunnerToken {
		refuse(w, r, Refusal{Status: 401, Code: "unauthorized", Detail: "this token is not known"})
		return
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "a runner's link is a WebSocket"})
		return
	}
	s.runners.mu.Lock()
	n := s.runners.opened
	if n >= len(s.RunnerLinks) {
		s.runners.mu.Unlock()
		refuse(w, r, Refusal{Status: 401, Code: "unauthorized", Detail: "this token is not known"})
		return
	}
	s.runners.opened++
	link := s.RunnerLinks[n]
	s.runners.answers = append(s.runners.answers, nil)
	s.runners.mu.Unlock()
	conn, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		refuse(w, r, Refusal{Status: 500, Code: "internal", Detail: err.Error()})
		return
	}
	defer conn.Close()
	accept := base64.StdEncoding.EncodeToString(sha1sum(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + "\r\n\r\n")
	_ = rw.Flush()
	// the next text message the computer sends, every other frame passed over: false where the link ended
	next := func(into any) bool {
		for {
			op, data, err := readWSFrame(rw.Reader)
			if err != nil || op == 0x8 {
				return false
			}
			if op == 0x1 {
				return json.Unmarshal(data, into) == nil
			}
		}
	}
	say := func(v any) {
		b, _ := json.Marshal(v)
		writeWSText(conn, string(b))
	}
	var first struct {
		Hello *api.RunnerHello `json:"hello"`
	}
	if !next(&first) || first.Hello == nil {
		say(api.RunnerAsk{Bye: &api.RunnerBye{Code: api.RunnerByeHello, Words: "say hello first"}})
		return
	}
	s.runners.mu.Lock()
	s.runners.hellos = append(s.runners.hellos, *first.Hello)
	s.runners.mu.Unlock()
	if link.Refuse != nil {
		say(api.RunnerAsk{Bye: link.Refuse})
		writeWSClose(conn, 1008, link.Refuse.Words)
		return
	}
	say(map[string]api.RunnerWelcome{"welcome": {Runner: "crn_test", Name: "laptop", Repo: "ci_test", Computer: first.Hello.Computer}})
	kept := func(a api.RunnerAnswer) {
		s.runners.mu.Lock()
		s.runners.answers[n] = append(s.runners.answers[n], a)
		s.runners.mu.Unlock()
	}
	for _, ask := range link.Asks {
		say(ask)
		var a api.RunnerAnswer
		if !next(&a) {
			return
		}
		kept(a)
	}
	for _, ask := range link.Together {
		say(ask)
	}
	for range link.Together {
		var a api.RunnerAnswer
		if !next(&a) {
			return
		}
		kept(a)
	}
	if link.Bye != nil {
		say(api.RunnerAsk{Bye: link.Bye})
		writeWSClose(conn, 1000, link.Bye.Words)
		// (what the computer says after is read and let go, until it closes, or a while has gone)
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		for {
			if _, _, err := readWSFrame(rw.Reader); err != nil {
				return
			}
		}
	}
}

// A repository's runners, as the API makes, lists and withdraws them (listCIRunners, createCIRunner, deleteCIRunner): those a
// test gives (CIRunnersHeld) and those made here, the oldest first, each made one's token in the answer that made it alone. A
// repository the stand-in does not hold is no such CI repository, and a runner that is not one of its own, no such runner.

// CIRunnersHeld sets a repository's runners, the oldest first, as the API holds them: a token given with one is never answered.
func (s *Server) CIRunnersHeld(repo string, runners ...api.CIRunner) {
	s.runners.mu.Lock()
	defer s.runners.mu.Unlock()
	if s.runners.held == nil {
		s.runners.held = map[string][]api.CIRunner{}
	}
	s.runners.held[repo] = nil
	for _, r := range runners {
		r.Token = ""
		s.runners.held[repo] = append(s.runners.held[repo], r)
	}
}

// CIRunnersMade is each runner made, in order, with its token as its making answered it.
func (s *Server) CIRunnersMade() []api.CIRunner {
	s.runners.mu.Lock()
	defer s.runners.mu.Unlock()
	return append([]api.CIRunner(nil), s.runners.made...)
}

// CIRunnersWithdrawn is each runner withdrawn, by its id, in order.
func (s *Server) CIRunnersWithdrawn() []string {
	s.runners.mu.Lock()
	defer s.runners.mu.Unlock()
	return append([]string(nil), s.runners.withdrawn...)
}

func (s *Server) ciRunnerRoutes(mux *http.ServeMux) {
	// the repository the route names, where the stand-in holds it: refused as the API refuses one it does not
	repoOf := func(w http.ResponseWriter, r *http.Request) (string, bool) {
		s.ci.mu.Lock()
		repo, ok := s.ci.repoOf(r.PathValue("ci_repo_id"))
		s.ci.mu.Unlock()
		if !ok {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI repository"})
			return "", false
		}
		return repo.ID, true
	}
	mux.HandleFunc("GET /v1/ci/repos/{ci_repo_id}/runners", func(w http.ResponseWriter, r *http.Request) {
		repo, ok := repoOf(w, r)
		if !ok {
			return
		}
		s.runners.mu.Lock()
		defer s.runners.mu.Unlock()
		reply(w, 200, map[string]any{"object": "list", "data": append([]api.CIRunner{}, s.runners.held[repo]...)})
	})
	mux.HandleFunc("POST /v1/ci/repos/{ci_repo_id}/runners", func(w http.ResponseWriter, r *http.Request) {
		repo, ok := repoOf(w, r)
		if !ok {
			return
		}
		var in struct {
			Name string `json:"name"`
		}
		if !decode(w, r, &in, true) {
			return
		}
		name := strings.TrimSpace(in.Name)
		if name == "" {
			name = "runner"
		}
		if len(name) > 64 {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "name is up to 64 characters, printable"})
			return
		}
		s.mu.Lock()
		id := s.newID("crn_")
		s.mu.Unlock()
		s.runners.mu.Lock()
		defer s.runners.mu.Unlock()
		if s.runners.held == nil {
			s.runners.held = map[string][]api.CIRunner{}
		}
		if len(s.runners.held[repo]) >= 64 {
			refuse(w, r, Refusal{Status: 409, Code: "limit_reached", Detail: "a repository has 64 runners at most: withdraw one first"})
			return
		}
		made := api.CIRunner{Object: "ci_runner", ID: id, CIRepo: repo, Name: name, Computers: []api.CIRunnerComputer{},
			CreatedAt: s.Now().UTC()}
		s.runners.held[repo] = append(s.runners.held[repo], made)
		made.Token = fmt.Sprintf("wmcr_%032d", len(s.runners.made)+1)
		s.runners.made = append(s.runners.made, made)
		w.Header().Set("Cache-Control", "no-store")
		reply(w, 201, made)
	})
	mux.HandleFunc("DELETE /v1/ci/repos/{ci_repo_id}/runners/{ci_runner_id}", func(w http.ResponseWriter, r *http.Request) {
		repo, ok := repoOf(w, r)
		if !ok {
			return
		}
		s.runners.mu.Lock()
		defer s.runners.mu.Unlock()
		held := s.runners.held[repo]
		at := slices.IndexFunc(held, func(x api.CIRunner) bool { return x.ID == r.PathValue("ci_runner_id") })
		if at < 0 {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such runner"})
			return
		}
		s.runners.held[repo] = slices.Delete(slices.Clone(held), at, at+1)
		s.runners.withdrawn = append(s.runners.withdrawn, held[at].ID)
		w.WriteHeader(http.StatusNoContent)
	})
}

// Runners asked for (kind runner) and claimed (claimCIRunner), as the API takes them from a key: an ask of a repository the stand-in
// holds - by its CI id or its path - waiting for the OK of the person who made the key, its claim's code in the answer that made it
// alone; and its claim, with that code and no key: answered waiting RunnerAskWaits times, then - as its person approved it
// meanwhile (or DecideRunner did) - with the runner and RunnerToken, once. Anything else is no such claim.

// repoNamed is the repository a runner is asked for: by its CI id, or its path on its host.
func (f *ciFake) repoNamed(named string) (api.CIRepo, bool) {
	named = strings.Trim(strings.TrimSuffix(strings.TrimSpace(named), ".git"), "/")
	for _, repo := range f.repos {
		if repo.ID == named || strings.EqualFold(repo.Repo, named) || strings.EqualFold(repo.Host+"/"+repo.Repo, named) {
			return repo, true
		}
	}
	return api.CIRepo{}, false
}

func (s *Server) askRunner(w http.ResponseWriter, r *http.Request, body []byte, in api.RequestAsk) {
	if strings.TrimSpace(in.Repo) == "" {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "repo is required: the repository's CI id (ci_...) or its path, such as acme/api"})
		return
	}
	s.ci.mu.Lock()
	repo, ok := s.ci.repoNamed(in.Repo)
	s.ci.mu.Unlock()
	if !ok {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such CI repository"})
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "runner"
	}
	s.once(w, r, body, func() (int, any, *Refusal) {
		s.mu.Lock()
		defer s.mu.Unlock()
		now := s.Now().UTC()
		asker := s.personName()
		id := s.newID("rq_")
		code := fmt.Sprintf("wmcc_%032d", s.ids)
		path, ciRepo, claimed := repo.Repo, repo.ID, false
		q := api.Request{ID: id, Object: "request", Kind: api.RequestRunner, Way: "runner", Holder: asker, Receiver: asker, AskedBy: asker,
			Why: in.Why, State: "waiting", WaitingOn: &api.WaitingOn{Who: "asker", Name: &asker.Name}, CreatedAt: now,
			ExpiresAt: now.Add(24 * time.Hour), Repo: &path, CIRepo: &ciRepo, RunnerName: &name, Claimed: &claimed}
		if mark := r.Header.Get("X-Agent"); mark != "" {
			q.Agent = &api.RequestAgent{Name: "the key's", Kind: "key"}
		}
		s.Asks = append(s.Asks, q)
		s.runners.mu.Lock()
		s.runners.asked = append(s.runners.asked, runnerAsked{request: id, repo: repo.ID, name: name, code: code})
		s.runners.mu.Unlock()
		shown := q
		shown.Claim = &api.RequestClaim{Code: code, Command: "WM_CI_RUNNER_CLAIM=" + code + " wm ci runner", ExpiresAt: q.ExpiresAt}
		w.Header().Set("Location", "/v1/requests/"+id)
		w.Header().Set("Cache-Control", "no-store")
		return 201, shown, nil
	})
}

// DecideRunner is a person's decision of a runner asked for, as they make it signed in to the dashboard: approved, its runner made;
// or declined, nothing made. False where no such ask waits.
func (s *Server) DecideRunner(id string, approve bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runners.mu.Lock()
	defer s.runners.mu.Unlock()
	return s.decideRunner(id, approve)
}

// decideRunner decides the ask, under s.mu and s.runners.mu.
func (s *Server) decideRunner(id string, approve bool) bool {
	at := slices.IndexFunc(s.Asks, func(q api.Request) bool { return q.ID == id && q.Kind == api.RequestRunner })
	ask := slices.IndexFunc(s.runners.asked, func(a runnerAsked) bool { return a.request == id })
	if at < 0 || ask < 0 || s.Asks[at].State != "waiting" {
		return false
	}
	q, a := s.Asks[at], s.runners.asked[ask]
	now, who := s.Now().UTC(), s.personName()
	q.State, q.WaitingOn, q.DecidedBy, q.DoneAt = "declined", nil, &who, &now
	if approve {
		runner := s.newID("crn_")
		q.State, q.Result = "done", &runner
		if s.runners.held == nil {
			s.runners.held = map[string][]api.CIRunner{}
		}
		s.runners.held[a.repo] = append(s.runners.held[a.repo], api.CIRunner{Object: "ci_runner", ID: runner, CIRepo: a.repo, Name: a.name,
			Computers: []api.CIRunnerComputer{}, CreatedAt: now})
	}
	s.Asks[at] = q
	return true
}

func (s *Server) claimRunner(w http.ResponseWriter, r *http.Request) {
	code, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !strings.HasPrefix(code, "wmcc_") {
		refuse(w, r, Refusal{Status: 401, Code: "unauthorized", Detail: "give the claim's code as `Authorization: Bearer wmcc_...`"})
		return
	}
	var from api.CIRunnerClaimFrom
	if !decode(w, r, &from, false) {
		return
	}
	if !runnerPairWell(from.Pair) {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "pair is required: a secret of this computer's own, 32 to 128 " +
			"letters, digits, - and _, the same at every claim of this code"})
		return
	}
	if from.Computer != "" && !runnerComputerWell(from.Computer) {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "computer is the computer's name: letters, digits, '.', '_' and '-', up to 64"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runners.mu.Lock()
	defer s.runners.mu.Unlock()
	s.runners.claimsFrom = append(s.runners.claimsFrom, from)
	none := Refusal{Status: 404, Code: "not_found", Detail: "no such claim"}
	ask := slices.IndexFunc(s.runners.asked, func(a runnerAsked) bool { return a.code == code })
	if ask < 0 || s.runners.asked[ask].claimed {
		refuse(w, r, none)
		return
	}
	a := &s.runners.asked[ask]
	at := slices.IndexFunc(s.Asks, func(q api.Request) bool { return q.ID == a.request })
	if at < 0 || s.Asks[at].State != "waiting" && (s.Asks[at].State != "done" || s.Asks[at].Result == nil) {
		refuse(w, r, none)
		return
	}
	// (the first claim pairs the ask with its computer, named on the Requests page; a claim with another secret is refused after)
	switch {
	case a.pair == "":
		a.pair = from.Pair
		computer := from.Computer
		if computer == "" {
			computer = "a computer"
		}
		s.Asks[at].Computer = &computer
	case a.pair != from.Pair:
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "another computer claimed this ask first, and the Requests page names " +
			"it: if it is not yours, decline the ask, or withdraw its runner once it is made, and ask again"})
		return
	}
	if s.Asks[at].State == "waiting" {
		if a.waits < s.RunnerAskWaits {
			a.waits++
			w.Header().Set("Retry-After", "1")
			reply(w, 202, api.CIRunnerClaim{Object: "ci_runner_claim", State: api.ClaimWaiting, Request: a.request, RetryAfterS: s.RunnerClaimWaitS})
			return
		}
		s.decideRunner(a.request, true)
	}
	if s.Asks[at].State != "done" || s.Asks[at].Result == nil {
		refuse(w, r, none)
		return
	}
	a.claimed = true
	q := s.Asks[at]
	claimed := true
	q.Claimed = &claimed
	s.Asks[at] = q
	var runner *api.CIRunner
	for _, x := range s.runners.held[a.repo] {
		if x.ID == *q.Result {
			runner = &x
		}
	}
	if runner == nil {
		refuse(w, r, none)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, 201, api.CIRunnerClaim{Object: "ci_runner_claim", State: api.ClaimClaimed, Request: a.request, Runner: runner, Token: s.RunnerToken})
}
