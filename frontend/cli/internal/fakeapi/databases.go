package fakeapi

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

// A team's databases (Wheelbase): every route the contract gives them, as the API serves them. Shut as the stand-in starts -
// every one of them answering 501 not_open, as the API answers an account they are not open to - and opened with OpenDatabases.
// Open, a route of a database answers for the account's own databases alone, "no such database" for any other id as for one
// that never was, and refuses a body that is not JSON; then it answers what a test told it to (AnswerDatabases), else what the
// stand-in keeps: the databases themselves, made by POST /v1/databases or AddDatabase, listed and read - and, for any other
// route, an empty object (nothing, for a delete). A test may instead give the account its databases as the API lists them
// (Server.Databases) and the sign-in e-mails each sent (Server.SignInEmails): those are open without OpenDatabases, listed by
// GET /v1/databases, and their e-mails paged by GET /v1/databases/{database_id}/signin/emails.

// databaseRoutes is every route of a team's databases in the contract (contracts/openapi.yaml).
var databaseRoutes = []string{
	"GET /v1/databases/sizes",
	"GET /v1/database-sizes",
	"GET /v1/databases",
	"POST /v1/databases",
	"GET /v1/database-names/{name}",
	"GET /v1/databases/{database_id}",
	"PATCH /v1/databases/{database_id}",
	"DELETE /v1/databases/{database_id}",
	"POST /v1/databases/{database_id}/forks",
	"GET /v1/databases/{database_id}/forks",
	"POST /v1/databases/{database_id}/replicas",
	"GET /v1/databases/{database_id}/replicas",
	"POST /v1/databases/{database_id}/sandboxes",
	"GET /v1/databases/{database_id}/sandboxes",
	"GET /v1/databases/{database_id}/changes",
	"POST /v1/databases/{database_id}/apply",
	"GET /v1/databases/{database_id}/snapshots",
	"POST /v1/databases/{database_id}/snapshots",
	"POST /v1/databases/{database_id}/snapshots/{snapshot_id}/restore",
	"GET /v1/databases/{database_id}/catalog",
	"PATCH /v1/databases/{database_id}/catalog/{schema}/{table}",
	"GET /v1/databases/{database_id}/tables",
	"GET /v1/databases/{database_id}/tables/{schema}/{table}",
	"GET /v1/databases/{database_id}/tables/{schema}/{table}/readers",
	"PUT /v1/databases/{database_id}/tables/{schema}/{table}/readers",
	"GET /v1/databases/{database_id}/tables/{schema}/{table}/rows",
	"POST /v1/databases/{database_id}/tables/{schema}/{table}/rows",
	"PATCH /v1/databases/{database_id}/tables/{schema}/{table}/rows",
	"DELETE /v1/databases/{database_id}/tables/{schema}/{table}/rows",
	"GET /v1/databases/{database_id}/dashboards",
	"GET /v1/databases/{database_id}/dashboards/{dashboard}",
	"PUT /v1/databases/{database_id}/dashboards/{dashboard}",
	"DELETE /v1/databases/{database_id}/dashboards/{dashboard}",
	"POST /v1/databases/{database_id}/dashboards/{dashboard}/run",
	"POST /v1/databases/{database_id}/dashboards/{dashboard}/restore",
	"GET /v1/databases/{database_id}/memory",
	"POST /v1/databases/{database_id}/memory",
	"DELETE /v1/databases/{database_id}/memory",
	"POST /v1/databases/{database_id}/memory/recall",
	"DELETE /v1/databases/{database_id}/memory/{memory_id}",
	"GET /v1/databases/{database_id}/history",
	"POST /v1/databases/{database_id}/history/restore",
	"GET /v1/databases/{database_id}/functions",
	"GET /v1/databases/{database_id}/functions/{function}",
	"PUT /v1/databases/{database_id}/functions/{function}",
	"DELETE /v1/databases/{database_id}/functions/{function}",
	"POST /v1/databases/{database_id}/functions/{function}/restore",
	"GET /v1/databases/{database_id}/functions/{function}/files",
	"GET /v1/databases/{database_id}/functions/{function}/logs",
	"GET /v1/databases/{database_id}/function-secrets",
	"PUT /v1/databases/{database_id}/function-secrets/{secret_name}",
	"DELETE /v1/databases/{database_id}/function-secrets/{secret_name}",
	"GET /v1/databases/{database_id}/buckets",
	"PUT /v1/databases/{database_id}/buckets/{link}",
	"DELETE /v1/databases/{database_id}/buckets/{link}",
	"GET /v1/databases/{database_id}/exports",
	"POST /v1/databases/{database_id}/exports",
	"GET /v1/databases/{database_id}/imports",
	"POST /v1/databases/{database_id}/imports",
	"POST /v1/databases/{database_id}/move-in",
	"POST /v1/databases/{database_id}/move-in/dump",
	"PUT /v1/databases/{database_id}/move-in/files/{file}",
	"GET /v1/databases/{database_id}/kits",
	"POST /v1/databases/{database_id}/kits",
	"GET /v1/databases/{database_id}/rules",
	"PUT /v1/databases/{database_id}/rules/{rule}",
	"DELETE /v1/databases/{database_id}/rules/{rule}",
	"POST /v1/databases/{database_id}/rules/check",
	"GET /v1/databases/{database_id}/schedules",
	"PUT /v1/databases/{database_id}/schedules/{schedule}",
	"DELETE /v1/databases/{database_id}/schedules/{schedule}",
	"GET /v1/databases/{database_id}/schedules/{schedule}/runs",
	"POST /v1/databases/{database_id}/schedules/{schedule}/run",
	"POST /v1/databases/{database_id}/undelete",
	"POST /v1/databases/{database_id}/pause",
	"POST /v1/databases/{database_id}/resume",
	"GET /v1/databases/{database_id}/wait",
	"GET /v1/databases/{database_id}/connect",
	"GET /v1/databases/{database_id}/activity",
	"POST /v1/databases/{database_id}/password",
	"POST /v1/databases/{database_id}/sql",
	"POST /v1/databases/{database_id}/ask",
	"POST /v1/databases/{database_id}/execute",
	"GET /v1/databases/{database_id}/migrations",
	"POST /v1/databases/{database_id}/migrations",
	"POST /v1/databases/{database_id}/migrations/propose",
	"POST /v1/databases/{database_id}/check-sql",
	"POST /v1/databases/{database_id}/forecast",
	"GET /v1/databases/{database_id}/keys",
	"POST /v1/databases/{database_id}/keys",
	"DELETE /v1/databases/{database_id}/keys/{key_id}",
	"POST /v1/databases/{database_id}/keys/{key_id}/restore",
	"GET /v1/databases/{database_id}/queries",
	"POST /v1/databases/{database_id}/queries",
	"PATCH /v1/databases/{database_id}/queries/{query_id}",
	"DELETE /v1/databases/{database_id}/queries/{query_id}",
	"GET /v1/databases/{database_id}/emails",
	"PUT /v1/databases/{database_id}/emails/{kind}",
	"GET /v1/databases/{database_id}/agents",
	"GET /v1/databases/{database_id}/agents/rules",
	"PUT /v1/databases/{database_id}/agents/rules",
	"POST /v1/databases/{database_id}/agents/undo",
	"GET /v1/databases/{database_id}/links",
	"GET /v1/databases/{database_id}/network",
	"PUT /v1/databases/{database_id}/network",
	"GET /v1/databases/{database_id}/live-tables",
	"PUT /v1/databases/{database_id}/live-tables/{schema}/{table}",
	"GET /v1/databases/{database_id}/extensions",
	"PUT /v1/databases/{database_id}/extensions/{name}",
	"GET /v1/databases/{database_id}/requests",
	"GET /v1/databases/{database_id}/security",
	"GET /v1/databases/{database_id}/analytics-tables",
	"GET /v1/databases/{database_id}/embeddings",
	"GET /v1/databases/{database_id}/tables/{schema}/{table}/embeddings",
	"PUT /v1/databases/{database_id}/tables/{schema}/{table}/embeddings",
	"DELETE /v1/databases/{database_id}/tables/{schema}/{table}/embeddings",
	"POST /v1/databases/{database_id}/tables/{schema}/{table}/embeddings/search",
	"GET /v1/databases/{database_id}/ai-columns",
	"GET /v1/databases/{database_id}/tables/{schema}/{table}/ai-columns/{column}",
	"PUT /v1/databases/{database_id}/tables/{schema}/{table}/ai-columns/{column}",
	"DELETE /v1/databases/{database_id}/tables/{schema}/{table}/ai-columns/{column}",
	"PUT /v1/databases/{database_id}/analytics-tables/{schema}/{table}",
	"GET /v1/databases/{database_id}/cors",
	"PUT /v1/databases/{database_id}/cors",
	"DELETE /v1/databases/{database_id}/network/blocked/{address}",
	"GET /v1/databases/{database_id}/storage/buckets",
	"POST /v1/databases/{database_id}/storage/buckets",
	"PATCH /v1/databases/{database_id}/storage/buckets/{bucket}",
	"DELETE /v1/databases/{database_id}/storage/buckets/{bucket}",
	"GET /v1/databases/{database_id}/storage/buckets/{bucket}/objects",
	"DELETE /v1/databases/{database_id}/storage/buckets/{bucket}/objects",
	"POST /v1/databases/{database_id}/storage/buckets/{bucket}/links",
	"GET /v1/databases/{database_id}/storage/s3",
	"POST /v1/databases/{database_id}/storage/s3/keys",
	"DELETE /v1/databases/{database_id}/storage/s3/keys/{key_id}",
	"GET /v1/databases/{database_id}/shares",
	"POST /v1/databases/{database_id}/shares",
	"DELETE /v1/databases/{database_id}/shares/{share_id}",
	"GET /v1/databases/shared",
	"POST /v1/databases/shared/{share_id}/sql",
	"GET /v1/databases/{database_id}/query-stats",
	"GET /v1/databases/{database_id}/signin",
	"PUT /v1/databases/{database_id}/signin",
	"PUT /v1/databases/{database_id}/signin/ways/{way}",
	"PUT /v1/databases/{database_id}/signin/sso",
	"GET /v1/databases/{database_id}/signin/emails",
	"GET /v1/databases/{database_id}/users",
	"POST /v1/databases/{database_id}/users",
	"DELETE /v1/databases/{database_id}/users/{user_id}",
	"GET /v1/databases/{database_id}/webhooks",
	"POST /v1/databases/{database_id}/webhooks",
	"DELETE /v1/databases/{database_id}/webhooks/{webhook_id}",
	"GET /v1/databases/{database_id}/webhooks/{webhook_id}/calls",
	"GET /v1/databases/{database_id}/connectors",
	"POST /v1/databases/{database_id}/connectors",
	"DELETE /v1/databases/{database_id}/connectors/{connector_id}",
	"GET /v1/databases/{database_id}/queues",
	"PUT /v1/databases/{database_id}/queues/{queue}",
	"DELETE /v1/databases/{database_id}/queues/{queue}",
	"POST /v1/databases/{database_id}/queues/{queue}/put-back",
	"POST /v1/databases/{database_id}/queues/{queue}/messages",
	"GET /v1/databases/{database_id}/queues/{queue}/messages",
	"POST /v1/databases/{database_id}/queues/{queue}/read",
	"DELETE /v1/databases/{database_id}/queues/{queue}/messages/{msg_id}",
}

// databaseFake is how the stand-in answers them.
type databaseFake struct {
	open    bool
	kept    []keptDatabase // in the order made; lists give the newest first
	answers map[string]DatabaseAnswer
}

// keptDatabase is a database as the stand-in keeps it.
type keptDatabase struct {
	ID        string    `json:"id"`
	Object    string    `json:"object"`
	Name      string    `json:"name"`
	Project   string    `json:"project"`
	State     string    `json:"state"`
	Place     string    `json:"place"`
	CreatedAt time.Time `json:"created_at"`
}

// DatabaseAnswer is what a route of a team's databases answers once a test says it: its status, its JSON as the API writes it, and
// what its header says besides (a snapshot's id in Wheelmachine-Snapshot, say).
type DatabaseAnswer struct {
	Status int
	Body   string
	Header map[string]string
}

// OpenDatabases opens databases to the account, as the API does to an account they are open to.
func (s *Server) OpenDatabases() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.databases.open = true
}

// AddDatabase keeps a running database of this name in the first project, as if made before, and gives its id.
func (s *Server) AddDatabase(name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keepDatabase(name, s.projects[0].ID, "helsinki").ID
}

// AnswerDatabases says what a route of the databases answers from now on: the route as the contract writes it ("POST
// /v1/databases/{database_id}/sql"), its status, and its JSON (none for 204); a status of 0 has it answer as the stand-in keeps
// again. A database's own routes still answer "no such database" for one the account does not have.
func (s *Server) AnswerDatabases(route string, status int, body string) {
	s.AnswerDatabasesWith(route, status, body, nil)
}

// AnswerDatabasesWith is AnswerDatabases, with what the answer's header says besides.
func (s *Server) AnswerDatabasesWith(route string, status int, body string, header map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if status == 0 {
		delete(s.databases.answers, route)
		return
	}
	if s.databases.answers == nil {
		s.databases.answers = map[string]DatabaseAnswer{}
	}
	s.databases.answers[route] = DatabaseAnswer{Status: status, Body: body, Header: header}
}

// DecideDatabaseStep is the person's decision of an agent's step of a database that waits for their OK (a request of kind database
// in Asks), as they make it signed in to the dashboard - approved and done, or declined with nothing done - and false where no such
// step waits. The step itself is not made here: what database_request reads of it is what this stands in for.
func (s *Server) DecideDatabaseStep(id string, approve bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, q := range s.Asks {
		if q.ID != id || q.Kind != "database" || q.State != "waiting" {
			continue
		}
		now, who := s.Now().UTC(), s.personName()
		q.State, q.WaitingOn, q.DecidedBy, q.DoneAt = "declined", nil, &who, &now
		if approve {
			q.State = "done"
		}
		s.Asks[i] = q
		return true
	}
	return false
}

func (s *Server) keepDatabase(name, project, place string) keptDatabase {
	d := keptDatabase{ID: s.newID("db_"), Object: "database", Name: name, Project: project, State: "running", Place: place, CreatedAt: s.Now().UTC()}
	s.databases.kept = append(s.databases.kept, d)
	return d
}

func (s *Server) databaseRoutes(mux *http.ServeMux) {
	for _, route := range databaseRoutes {
		mux.HandleFunc(route, s.databaseRoute(route))
	}
}

func (s *Server) databaseRoute(route string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		open, answer, told := s.databases.open || len(s.Databases) > 0, DatabaseAnswer{}, false
		if s.databases.answers != nil {
			answer, told = s.databases.answers[route]
		}
		known := true
		if id := r.PathValue("database_id"); id != "" {
			known = false
			for _, d := range s.databases.kept {
				known = known || d.ID == id
			}
			known = known || slices.ContainsFunc(s.Databases, func(d api.Database) bool { return d.ID == id })
		}
		s.mu.Unlock()
		switch {
		case !open:
			refuse(w, r, Refusal{Status: 501, Code: "not_open", Detail: "databases are not open yet"})
		case !known:
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such database"})
		case len(strings.TrimSpace(string(body))) > 0 && !json.Valid(body):
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "the body is not JSON"})
		case told:
			for k, v := range answer.Header {
				w.Header().Set(k, v)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(answer.Status)
			if answer.Status != http.StatusNoContent {
				_, _ = io.WriteString(w, answer.Body)
			}
		default:
			s.databaseKept(route, w, r, body)
		}
	}
}

// What a route answers that no test has told: the databases kept, for the routes that list, make and read them; an empty object
// for any other, and nothing for a delete.
func (s *Server) databaseKept(route string, w http.ResponseWriter, r *http.Request, body []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch route {
	case "GET /v1/databases":
		if len(s.Databases) > 0 {
			s.listGivenDatabases(w, r)
			return
		}
		limit, ok := page(w, r)
		if !ok {
			return
		}
		after, project := r.URL.Query().Get("after"), r.URL.Query().Get("project")
		out := []keptDatabase{}
		var next *string
		for i := len(s.databases.kept) - 1; i >= 0; i-- {
			d := s.databases.kept[i]
			if after != "" && d.ID >= after || project != "" && d.Project != project {
				continue
			}
			if len(out) == limit {
				last := out[len(out)-1].ID
				next = &last
				break
			}
			out = append(out, d)
		}
		reply(w, 200, map[string]any{"object": "list", "data": out, "next": next})
	case "POST /v1/databases":
		var in struct {
			Name     string `json:"name"`
			Project  string `json:"project"`
			Place    string `json:"place"`
			Password string `json:"password"`
		}
		if json.Unmarshal(body, &in) != nil || in.Name == "" || in.Password == "" {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "a database needs a name and a password"})
			return
		}
		project := s.projects[0].ID
		if in.Project != "" {
			project = in.Project
		}
		reply(w, 201, s.keepDatabase(in.Name, project, in.Place))
	case "GET /v1/databases/{database_id}/signin/emails":
		s.listSignInEmails(w, r)
	case "GET /v1/databases/{database_id}":
		for _, d := range s.databases.kept {
			if d.ID == r.PathValue("database_id") {
				reply(w, 200, d)
				return
			}
		}
	default:
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		reply(w, 200, map[string]any{})
	}
}

// DatabaseRoutes is every route of a team's databases the stand-in serves, as the contract writes each.
func DatabaseRoutes() []string { return append([]string(nil), databaseRoutes...) }

// The databases a test gave the account (Server.Databases), the newest first, a page at a time as the API gives them. The caller
// holds s.mu.
func (s *Server) listGivenDatabases(w http.ResponseWriter, r *http.Request) {
	limit, ok := page(w, r)
	if !ok {
		return
	}
	rows := s.Databases
	if after := r.URL.Query().Get("after"); after != "" {
		i := slices.IndexFunc(rows, func(d api.Database) bool { return d.ID == after })
		if i < 0 {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "after is the `next` of the page before"})
			return
		}
		rows = rows[i+1:]
	}
	out := append([]api.Database{}, rows...)
	var next *string
	if len(out) > limit {
		next, out = api.Ptr(out[limit-1].ID), out[:limit]
	}
	reply(w, 200, map[string]any{"object": "list", "data": out, "next": next})
}

// A database's sign-in e-mails (Server.SignInEmails), the newest first, as the API answers them: limit 1 to 500 (50 when left
// out), before an e-mail's id, to one address however it is written. The route has found the database the account's. The caller
// holds s.mu.
func (s *Server) listSignInEmails(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("database_id")
	q := r.URL.Query()
	limit := 50
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "limit is 1 to 500"})
			return
		}
		limit = n
	}
	var before int64
	if v := q.Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "before is an e-mail's id, as next_before gives it"})
			return
		}
		before = n
	}
	to := q.Get("to")
	if to != "" && !strings.Contains(to, "@") {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "to is one e-mail address, such as ana@example.com"})
		return
	}
	out := []api.DatabaseSignInEmail{}
	for _, e := range s.SignInEmails[id] {
		if before > 0 && e.ID >= before || to != "" && !strings.EqualFold(e.To, to) {
			continue
		}
		out = append(out, e)
	}
	var next *int64
	if len(out) >= limit {
		out = out[:limit]
		next = api.Ptr(out[limit-1].ID)
	}
	reply(w, 200, api.DatabaseSignInEmailPage{Object: "list", Database: id, DeliveryFollowed: true, Data: out, NextBefore: next})
}
