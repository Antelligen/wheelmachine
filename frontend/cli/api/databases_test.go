package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// Raw gives the JSON the API answered as it came - its keys in its order, its characters as they are - for a route whose parts
// are escaped; a step held for a person's OK (202) is an answer too, nothing (204) is an empty one, and a refusal is the API's
// own, its words unchanged.
func TestRawGivesTheAPIsAnswerAsItCame(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.EscapedPath()+"?"+r.URL.RawQuery+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			_, _ = io.WriteString(w, `{"z":1,"a":"<&>","data":null}`)
		case http.MethodPost:
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"object":"request","id":"rq_1"}`)
		case http.MethodDelete:
			w.Header().Set("Wheelmachine-Snapshot", "dbs_made_up")
			w.WriteHeader(http.StatusNoContent)
		default:
			writeProblem(w, 409, CodeConflict, "the table \"a/b c\" is not live", "")
		}
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	path := "/v1/databases/db_x/tables/public/" + url.PathEscape("a/b c")
	if raw, err := c.Raw(ctx, http.MethodGet, path, url.Values{"limit": {"5"}}, nil); err != nil || string(raw) != `{"z":1,"a":"<&>","data":null}` {
		t.Fatalf("GET: %s %v", raw, err)
	}
	if raw, err := c.Raw(ctx, http.MethodPost, "/v1/databases/db_x/pause", nil, map[string]any{}); err != nil || string(raw) != `{"object":"request","id":"rq_1"}` {
		t.Fatalf("POST held: %s %v", raw, err)
	}
	if raw, err := c.Raw(ctx, http.MethodDelete, path, nil, nil); err != nil || len(raw) != 0 {
		t.Fatalf("DELETE: %q %v", raw, err)
	}
	// and with its header, where a route says in it what it did
	if raw, h, err := c.RawWithHeader(ctx, http.MethodDelete, path, nil, nil); err != nil || len(raw) != 0 || h.Get("Wheelmachine-Snapshot") != "dbs_made_up" {
		t.Fatalf("DELETE, with its header: %q %v %v", raw, h, err)
	}
	_, err := c.Raw(ctx, http.MethodPut, path, nil, map[string]any{"live": true})
	var e *Error
	if !errors.As(err, &e) || e.Status != 409 || e.Code != CodeConflict || e.Detail != `the table "a/b c" is not live` {
		t.Fatalf("a refusal: %v", err)
	}
	want := []string{
		"GET /v1/databases/db_x/tables/public/a%2Fb%20c?limit=5 ",
		"POST /v1/databases/db_x/pause? {}",
		"DELETE /v1/databases/db_x/tables/public/a%2Fb%20c? ",
		"DELETE /v1/databases/db_x/tables/public/a%2Fb%20c? ",
		`PUT /v1/databases/db_x/tables/public/a%2Fb%20c? {"live":true}`,
	}
	if len(got) != len(want) {
		t.Fatalf("asked %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("asked %q, want %q", got[i], want[i])
		}
	}
}

// A database is named by its id, which is taken as it is, or by its name, looked for on every page of the account's databases - as
// a machine's is.
func TestFindDatabaseLooksOnEveryPage(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.URL.Path != "/v1/databases" || r.URL.Query().Get("limit") != "200" {
			writeProblem(w, 404, CodeNotFound, "no such route", "")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		page := map[string]any{"object": "list", "data": []map[string]string{{"id": "db_00000000000000000000000001", "name": "shop"}},
			"next": "db_00000000000000000000000001"}
		if r.URL.Query().Get("after") == "db_00000000000000000000000001" {
			page = map[string]any{"object": "list", "data": []map[string]string{{"id": "db_00000000000000000000000002", "name": "Orders"}}, "next": nil}
		}
		_ = json.NewEncoder(w).Encode(page)
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	if !IsDatabaseID("db_00000000000000000000000009") || IsDatabaseID("db_1") || IsDatabaseID("m_00000000000000000000000009") {
		t.Fatal("a database's id is db_ and 26 small letters and digits")
	}
	if id, err := c.FindDatabase(ctx, "db_00000000000000000000000009"); err != nil || id != "db_00000000000000000000000009" || asked != 0 {
		t.Fatalf("an id: %q %v, %d asked", id, err, asked)
	}
	if id, err := c.FindDatabase(ctx, "orders"); err != nil || id != "db_00000000000000000000000002" {
		t.Fatalf("a name on the second page: %q %v", id, err)
	}
	_, err := c.FindDatabase(ctx, "nowhere")
	var e *Error
	if !errors.As(err, &e) || e.Status != 404 || e.Detail != `no database has the id or name "nowhere"` {
		t.Fatalf("a name nobody gave: %v", err)
	}
}
