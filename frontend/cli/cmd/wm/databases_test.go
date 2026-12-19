package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
)

// wm databases signin emails lists the sign-in e-mails a database sent, the newest first - the database named by its id or its
// name - one address's with --to, a page at a time with --limit and --before, and says where the next page begins; another
// account's database, or none, is "no such database"; and what is not right is said before anything is asked.
func TestADatabasesSignInEmailsAreListed(t *testing.T) {
	h := newHarness(t)
	const shop = "db_0000000000000000000000shop"
	at := time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)
	h.api.Databases = []api.Database{{Object: "database", ID: shop, Name: "shop"}}
	h.api.SignInEmails = map[string][]api.DatabaseSignInEmail{shop: {
		{ID: 9, At: at, To: "Ana@Example.com", Kind: "password_reset", State: "sent", ServiceID: api.Ptr("4f1c2a7e-0000-4000-8000-000000000002")},
		{ID: 7, At: at.Add(-time.Hour), To: "bo@example.com", Kind: "magic_link", State: "held_back",
			Reason: api.Ptr("the database sent its 100 e-mails of the hour")},
		{ID: 4, At: at.Add(-2 * time.Hour), To: "ana@example.com", Kind: "signup", State: "delivered"},
	}}

	out := lines(h.wm("", "databases", "signin", "emails", "shop").must(t, 0).stdout)
	if len(out) != 4 || !strings.Contains(out[0], "STATE") || !strings.Contains(out[1], "Ana@Example.com") || !strings.Contains(out[1], "password_reset") ||
		!strings.Contains(out[1], "5m ago") || !strings.Contains(out[2], "held_back") || !strings.Contains(out[2], "100 e-mails of the hour") ||
		!strings.Contains(out[3], "delivered") {
		t.Fatalf("%q", out)
	}
	if seen, ok := h.api.Last(http.MethodGet, "/v1/databases/"+shop+"/signin/emails"); !ok || len(seen.Query) != 0 {
		t.Fatalf("asked %v %v", ok, seen.Query)
	}

	// one address, a page at a time: where the next page begins is said
	r := h.wm("", "databases", "signin", "emails", shop, "--to", "ANA@example.com", "--limit", "1")
	r.must(t, 0)
	if out := lines(r.stdout); len(out) != 2 || !strings.Contains(out[1], "Ana@Example.com") {
		t.Fatalf("one address's: %q", out)
	}
	if !strings.Contains(r.stderr, "wm databases signin emails "+shop+" --before 9") {
		t.Fatalf("where the next page begins: %q", r.stderr)
	}
	if seen, _ := h.api.Last(http.MethodGet, "/v1/databases/"+shop+"/signin/emails"); seen.Query.Get("to") != "ANA@example.com" ||
		seen.Query.Get("limit") != "1" || seen.Query.Has("before") {
		t.Fatalf("asked %v", seen.Query)
	}
	if r := h.wm("", "databases", "signin", "emails", "shop", "--to", "ana@example.com", "--before", "9", "-q").must(t, 0); r.stdout != "4\n" {
		t.Fatalf("before 9, ids alone: %q", r.stdout)
	}
	var page api.DatabaseSignInEmailPage
	if r := h.wm("", "databases", "signin", "emails", "shop", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &page) != nil ||
		len(page.Data) != 3 || page.Database != shop || page.Data[1].Reason == nil || page.Data[0].ServiceID == nil {
		t.Fatalf("json %s", r.stdout)
	}

	// another account's database, and a name nobody gave
	if r := h.wm("", "databases", "signin", "emails", "db_00000000000000000000000zzz").must(t, 1); !strings.Contains(r.stderr, "no such database") {
		t.Fatalf("another account's: %s", r.stderr)
	}
	if r := h.wm("", "databases", "signin", "emails", "nowhere").must(t, 1); !strings.Contains(r.stderr, `no database has the id or name "nowhere"`) {
		t.Fatalf("a name nobody gave: %s", r.stderr)
	}

	before := len(h.api.Requests())
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"databases", "signin", "emails"}, "say which database"},
		{[]string{"databases", "signin", "emails", "shop", "--limit", "0"}, "--limit is 1 to 500"},
		{[]string{"databases", "signin", "emails", "shop", "--before", "-1"}, "--before is"},
		{[]string{"databases", "signin", "emails", "shop", "more"}, "too many words: more"},
		{[]string{"databases", "signin", "everything"}, `no command "everything" in wm databases signin`},
		{[]string{"databases", "everything"}, `no command "everything" in wm databases`},
	} {
		if r := h.wm("", c.args...).must(t, 2); !strings.Contains(r.stderr, c.want) {
			t.Fatalf("%v: stderr %q, want %q", c.args, r.stderr, c.want)
		}
	}
	if len(h.api.Requests()) != before {
		t.Fatal("what is not right is said before any call")
	}
	if r := h.wm("", "databases", "-h").must(t, 0); r.stdout != databasesHelp {
		t.Fatalf("%q", r.stdout)
	}
	if r := h.wm("", "databases", "signin", "-h").must(t, 0); r.stdout != databasesSignInHelp {
		t.Fatalf("%q", r.stdout)
	}
}
