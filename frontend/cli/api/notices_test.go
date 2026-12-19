package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
)

// Notices are read a page at a time, each asked for after the one before, the unread alone when asked; one is marked
// read by its id, and one that is not yours is not found.
func TestNoticesAreWalkedPageAfterPageAndMarkedRead(t *testing.T) {
	var mu sync.Mutex
	var asked []url.Values
	var reads []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/notices":
			mu.Lock()
			asked = append(asked, r.URL.Query())
			mu.Unlock()
			if r.URL.Query().Get("after") == "" {
				_, _ = w.Write([]byte(`{"object":"list","data":[{"object":"notice","id":"ntc_2","kind":"deploy_delete",` +
					`"about":{"object":"deployment","id":"dep_1"},"title":"shop is deleted in 3 days","text":"Add credit to keep it.",` +
					`"link":{"label":"Add credit","url":"https://app.wheelmachine.ai/credit"},"at":"2026-11-17T09:00:00Z",` +
					`"told_at":"2026-11-14T09:00:00Z","read_at":null}],"next":"ntc_2"}`))
				return
			}
			_, _ = w.Write([]byte(`{"object":"list","data":[{"object":"notice","id":"ntc_1","kind":"deploy_renews",` +
				`"about":{"object":"deployment","id":"dep_1"},"title":"shop renews in 7 days","text":"Nothing to do.",` +
				`"link":{"label":"See it","url":"https://app.wheelmachine.ai/deploy"},"at":"2026-11-20T09:00:00Z",` +
				`"told_at":"2026-11-13T09:00:00Z","read_at":"2026-11-13T10:00:00Z"}],"next":null}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/notices/ntc_2/read":
			mu.Lock()
			reads = append(reads, r.URL.Path)
			mu.Unlock()
			_, _ = w.Write([]byte(`{"object":"notice","id":"ntc_2","kind":"deploy_delete","about":{"object":"deployment","id":"dep_1"},` +
				`"title":"shop is deleted in 3 days","text":"Add credit to keep it.","link":{"label":"Add credit","url":"https://app.wheelmachine.ai/credit"},` +
				`"at":"2026-11-17T09:00:00Z","told_at":"2026-11-14T09:00:00Z","read_at":"2026-11-14T09:30:00Z"}`))
		default:
			writeProblem(w, 404, CodeNotFound, "no such notice", "")
		}
	}))
	defer srv.Close()
	marked := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(reads)
	}
	c, _ := newTestClient(t, srv.URL)
	var got []Notice
	for n, err := range c.AllNotices(context.Background(), NoticeQuery{Unread: true, Limit: 1}) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, n)
	}
	if len(asked) != 2 || asked[0].Encode() != "limit=1&unread=true" || asked[1].Encode() != "after=ntc_2&limit=1&unread=true" {
		t.Fatalf("asked %v", asked)
	}
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	a, b := got[0], got[1]
	if a.Kind != "deploy_delete" || a.About.Object != "deployment" || a.About.ID != "dep_1" || a.Link.Label != "Add credit" ||
		a.At.IsZero() || a.ToldAt.IsZero() || a.ReadAt != nil {
		t.Fatalf("the first: %+v", a)
	}
	if b.ID != "ntc_1" || b.ReadAt == nil || b.ReadAt.Hour() != 10 {
		t.Fatalf("the second: %+v", b)
	}
	n, err := c.ReadNotice(context.Background(), "ntc_2")
	if err != nil || n.ID != "ntc_2" || n.ReadAt == nil || marked() != 1 {
		t.Fatalf("%+v %v %d", n, err, marked())
	}
	if _, err := c.ReadNotice(context.Background(), "ntc_9"); !IsCode(err, CodeNotFound) {
		t.Fatalf("not yours: %v", err)
	}
	if _, err := c.ReadNotice(context.Background(), "../keys"); !IsCode(err, CodeInvalidRequest) || marked() != 1 {
		t.Fatalf("not an id: %v", err)
	}
}
