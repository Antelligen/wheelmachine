package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
)

// wm notices lists your notices, the newest first - the unread alone with --unread, as asked of the API - and wm notices
// read marks one read and says it whole; one that is not yours is not found, and what is not right is said before
// anything is asked.
func TestNoticesAreListedAndMarkedRead(t *testing.T) {
	h := newHarness(t)
	told := time.Date(2026, 10, 23, 9, 0, 0, 0, time.UTC)
	about := api.NoticeAbout{Object: "deployment", ID: "dep_1"}
	h.api.Notices = []api.Notice{
		{Object: "notice", ID: "ntc_2", Kind: "deploy_delete", About: about, Title: "shop is deleted in 3 days", Text: "Add credit to keep it.",
			Link: api.NoticeLink{Label: "Add credit", URL: "https://app.wheelmachine.ai/credit"}, At: told.Add(72 * time.Hour), ToldAt: told},
		{Object: "notice", ID: "ntc_1", Kind: "deploy_renews", About: about, Title: "shop renews in 7 days", Text: "Nothing to do.",
			Link: api.NoticeLink{Label: "See it", URL: "https://app.wheelmachine.ai/deploy"}, At: told.Add(6 * 24 * time.Hour),
			ToldAt: told.Add(-24 * time.Hour), ReadAt: api.Ptr(told.Add(-23 * time.Hour))},
	}
	out := lines(h.wm("", "notices").must(t, 0).stdout)
	if len(out) != 3 || !strings.Contains(out[0], "READ") || !strings.Contains(out[1], "shop is deleted in 3 days") ||
		!strings.Contains(out[1], "in 3d") || !strings.HasSuffix(out[1], "no") || !strings.Contains(out[2], "ntc_1") || !strings.HasSuffix(out[2], "yes") {
		t.Fatalf("%q", out)
	}
	if seen, ok := h.api.Last(http.MethodGet, "/v1/notices"); !ok || seen.Query.Get("limit") != "50" || seen.Query.Has("unread") {
		t.Fatalf("%v %v", ok, seen.Query)
	}
	if r := h.wm("", "notices", "--unread", "-q").must(t, 0); r.stdout != "ntc_2\n" {
		t.Fatalf("the unread: %q", r.stdout)
	}
	if seen, _ := h.api.Last(http.MethodGet, "/v1/notices"); seen.Query.Get("unread") != "true" {
		t.Fatalf("%v", seen.Query)
	}

	r := h.wm("", "notices", "read", "ntc_2").must(t, 0)
	for _, want := range []string{"shop is deleted in 3 days", "Add credit to keep it.", "deployment dep_1", "Add credit: https://app.wheelmachine.ai/credit",
		"2026-10-23 12:00 UTC (5m ago)"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q in\n%s", want, r.stdout)
		}
	}
	if r := h.wm("", "notices", "--unread", "-q").must(t, 0); r.stdout != "" {
		t.Fatalf("none unread: %q", r.stdout)
	}
	var got []api.Notice
	if r := h.wm("", "notices", "ls", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &got) != nil || len(got) != 2 ||
		got[0].ReadAt == nil || got[1].Link.URL != "https://app.wheelmachine.ai/deploy" {
		t.Fatalf("json %s", r.stdout)
	}
	if r := h.wm("", "notices", "read", "ntc_9").must(t, 1); !strings.Contains(r.stderr, "no such notice") {
		t.Fatalf("%s", r.stderr)
	}

	before := len(h.api.Requests())
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"notices", "read"}, "say which notice"},
		{[]string{"notices", "--limit", "-1"}, "--limit is 0 or more"},
		{[]string{"notices", "everything"}, `no command "everything" in wm notices`},
	} {
		if r := h.wm("", c.args...).must(t, 2); !strings.Contains(r.stderr, c.want) {
			t.Fatalf("%v: stderr %q, want %q", c.args, r.stderr, c.want)
		}
	}
	if len(h.api.Requests()) != before {
		t.Fatal("what is not right is said before any call")
	}
	if r := h.wm("", "notices", "-h").must(t, 0); r.stdout != noticesHelp {
		t.Fatalf("%q", r.stdout)
	}
}
