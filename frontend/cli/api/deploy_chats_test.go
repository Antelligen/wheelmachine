package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// A made-up Slack webhook's address, put together as the test runs: no real one is written anywhere.
func madeUpHook() string {
	return "https://hooks." + "slack.com/services/" + "T" + strings.Repeat("0", 8) + "/B" + strings.Repeat("1", 8) + "/" + strings.Repeat("x", 24)
}

const chatAnswer = `{"object":"deploy_chat","id":"dch_1","kind":"slack","name":"#ops","ends":"xxxx","chat_id":null,"alerts":true,` +
	`"news":["deploy_live"],"on":true,"state":"on","paused_at":null,"why":null,"last_sent_at":"2026-11-21T10:04:00Z",` +
	`"added_by":"acc_1","created_at":"2026-11-21T09:58:00Z"}`

// A deploy project's chats are listed, connected - sent once, with no key to send it again, as a chat is never to be connected
// twice - changed with only what is asked for sent, tested and taken away; a second test within its 10 seconds waits as the API
// says; an id that cannot be one is refused before anything is asked, and what the API refuses comes back as it said it.
func TestADeployProjectsChatsAreConnectedChangedTestedAndTakenAway(t *testing.T) {
	var mu sync.Mutex
	var sent, keys []string
	tests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		sent = append(sent, r.Method+" "+r.URL.Path+" "+string(body))
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/deploy/projects/dpj_1/chats":
			_, _ = io.WriteString(w, `{"object":"list","data":[`+chatAnswer+`]}`)
		case "POST /v1/deploy/projects/dpj_1/chats":
			if strings.Contains(string(body), `"discord"`) {
				writeProblem(w, 503, CodeUnavailable, "chats cannot be connected just now", "")
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, chatAnswer)
		case "PATCH /v1/deploy/projects/dpj_1/chats/dch_1":
			if strings.Contains(string(body), "webhook_url") {
				writeProblem(w, 400, CodeInvalidRequest, "a chat's kind and address stay as they were connected: take it away and connect it again", "")
				return
			}
			_, _ = io.WriteString(w, chatAnswer)
		case "DELETE /v1/deploy/projects/dpj_1/chats/dch_1":
			w.WriteHeader(http.StatusNoContent)
		case "POST /v1/deploy/projects/dpj_1/chats/dch_1/test":
			mu.Lock()
			tests++
			again := tests == 2
			mu.Unlock()
			if again {
				writeProblem(w, 429, CodeRateLimited, "one test a chat in 10 seconds: try again in a moment", "7")
				return
			}
			_, _ = io.WriteString(w, `{"object":"deploy_chat_test","sent":false,"why":"Slack answered 404 (no_service)"}`)
		default:
			writeProblem(w, 404, CodeNotFound, "no such chat", "")
		}
	}))
	defer srv.Close()
	c, waited := newTestClient(t, srv.URL)
	ctx := context.Background()
	hook := madeUpHook()

	chats, err := c.ListDeployChats(ctx, "dpj_1")
	if err != nil || len(chats) != 1 || chats[0].ID != "dch_1" || chats[0].Kind != DeployChatSlack || chats[0].Name != "#ops" || chats[0].Ends != "xxxx" ||
		chats[0].ChatID != nil || !chats[0].Alerts || len(chats[0].News) != 1 || chats[0].News[0] != DeployNewsLive || chats[0].State != DeployChatOn ||
		chats[0].LastSentAt == nil || !chats[0].LastSentAt.Equal(time.Date(2026, 11, 21, 10, 4, 0, 0, time.UTC)) {
		t.Fatalf("listed: %+v %v", chats, err)
	}
	got, err := c.AddDeployChat(ctx, "dpj_1", DeployChatCreate{Kind: DeployChatSlack, Name: "#ops", WebhookURL: hook, News: []string{DeployNewsLive}})
	if err != nil || got.ID != "dch_1" || got.Ends != "xxxx" {
		t.Fatalf("connected: %+v %v", got, err)
	}
	off := false
	if _, err := c.AddDeployChat(ctx, "dpj_1", DeployChatCreate{Kind: DeployChatTelegram, BotToken: "123:" + strings.Repeat("t", 32), ChatID: "-100",
		Alerts: &off}); err != nil {
		t.Fatalf("connected, Telegram: %v", err)
	}
	// (not sent again once it may have reached the API, though the API may be back in a moment)
	if _, err := c.AddDeployChat(ctx, "dpj_1", DeployChatCreate{Kind: DeployChatDiscord, WebhookURL: "https://discord.com/api/webhooks/1"}); !IsCode(err, CodeUnavailable) ||
		StatusOf(err) != 503 {
		t.Fatalf("not connected just now: %v", err)
	}
	none := []string{}
	if _, err := c.UpdateDeployChat(ctx, "dpj_1", "dch_1", DeployChatChange{Name: Ptr("#deploys"), News: &none}); err != nil {
		t.Fatalf("changed: %v", err)
	}
	if _, err := c.UpdateDeployChat(ctx, "dpj_1", "dch_1", DeployChatChange{On: Ptr(true), Alerts: Ptr(false)}); err != nil {
		t.Fatalf("turned on: %v", err)
	}
	tried, err := c.TestDeployChat(ctx, "dpj_1", "dch_1")
	if err != nil || tried.Object != "deploy_chat_test" || tried.Sent || tried.Why == nil || *tried.Why != "Slack answered 404 (no_service)" {
		t.Fatalf("tested: %+v %v", tried, err)
	}
	if tried, err := c.TestDeployChat(ctx, "dpj_1", "dch_1"); err != nil || tried.Sent {
		t.Fatalf("tested again: %+v %v", tried, err)
	}
	if w := waited.all(); len(w) != 1 || w[0] < 7*time.Second {
		t.Fatalf("waited %v before the test again, want the 7 s the API said", w)
	}
	if err := c.DeleteDeployChat(ctx, "dpj_1", "dch_1"); err != nil {
		t.Fatalf("taken away: %v", err)
	}
	if _, err := c.TestDeployChat(ctx, "dpj_1", "dch_2"); !IsCode(err, CodeNotFound) || StatusOf(err) != 404 {
		t.Fatalf("no such chat: %v", err)
	}
	for name, do := range map[string]func() error{
		"list": func() error { _, err := c.ListDeployChats(ctx, "../x"); return err },
		"add": func() error {
			_, err := c.AddDeployChat(ctx, "dpj_1/x", DeployChatCreate{Kind: DeployChatSlack})
			return err
		},
		"change":  func() error { _, err := c.UpdateDeployChat(ctx, "dpj_1", "..", DeployChatChange{}); return err },
		"remove":  func() error { return c.DeleteDeployChat(ctx, "dpj_1", "dch_1?x") },
		"test":    func() error { _, err := c.TestDeployChat(ctx, "dpj 1", "dch_1"); return err },
		"no chat": func() error { _, err := c.TestDeployChat(ctx, "dpj_1", ""); return err },
	} {
		if err := do(); !IsCode(err, CodeInvalidRequest) {
			t.Fatalf("%s, an id that cannot be one: %v", name, err)
		}
	}

	want := []string{"GET /v1/deploy/projects/dpj_1/chats ",
		`POST /v1/deploy/projects/dpj_1/chats {"kind":"slack","name":"#ops","webhook_url":"` + hook + `","news":["deploy_live"]}`,
		`POST /v1/deploy/projects/dpj_1/chats {"kind":"telegram","bot_token":"123:` + strings.Repeat("t", 32) + `","chat_id":"-100","alerts":false}`,
		`POST /v1/deploy/projects/dpj_1/chats {"kind":"discord","webhook_url":"https://discord.com/api/webhooks/1"}`,
		`PATCH /v1/deploy/projects/dpj_1/chats/dch_1 {"name":"#deploys","news":[]}`,
		`PATCH /v1/deploy/projects/dpj_1/chats/dch_1 {"alerts":false,"on":true}`,
		"POST /v1/deploy/projects/dpj_1/chats/dch_1/test ",
		"POST /v1/deploy/projects/dpj_1/chats/dch_1/test ",
		"POST /v1/deploy/projects/dpj_1/chats/dch_1/test ",
		"DELETE /v1/deploy/projects/dpj_1/chats/dch_1 ",
		"POST /v1/deploy/projects/dpj_1/chats/dch_2/test "}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != len(want) {
		t.Fatalf("sent %q", sent)
	}
	for i := range want {
		if sent[i] != want[i] {
			t.Fatalf("sent %q, want %q", sent[i], want[i])
		}
		if strings.HasPrefix(want[i], "POST /v1/deploy/projects/dpj_1/chats {") && keys[i] != "" {
			t.Fatalf("a chat connected with a key to send it again: %q", keys[i])
		}
	}
	// (the secret in the body of its own call alone)
	for i, s := range sent {
		if i != 1 && strings.Contains(s, hook) {
			t.Fatalf("the webhook's address sent again: %q", s)
		}
	}
}

// A chat is found by its id as it is, else by its name among the project's chats: none of that name, or two, is said so.
func TestADeployChatIsFoundByItsName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"object":"list","data":[`+chatAnswer+`,`+strings.Replace(chatAnswer, `"dch_1"`, `"dch_2"`, 1)+`,`+
			strings.NewReplacer(`"dch_1"`, `"dch_3"`, `"#ops"`, `"alerts"`).Replace(chatAnswer)+`]}`)
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	id := "dch_" + strings.Repeat("0", 26)
	if got, err := c.FindDeployChat(ctx, "dpj_1", id); err != nil || got != id || !IsDeployChatID(id) || IsDeployChatID("dch_1") {
		t.Fatalf("by its id: %q %v", got, err)
	}
	if got, err := c.FindDeployChat(ctx, "dpj_1", "alerts"); err != nil || got != "dch_3" {
		t.Fatalf("by its name: %q %v", got, err)
	}
	if _, err := c.FindDeployChat(ctx, "dpj_1", "#ops"); !IsCode(err, CodeConflict) || !strings.Contains(err.Error(), "give its id") {
		t.Fatalf("two of a name: %v", err)
	}
	var e *Error
	if _, err := c.FindDeployChat(ctx, "dpj_1", "#none"); !errors.As(err, &e) || e.Code != CodeNotFound || !strings.Contains(e.Detail, "no chat has") {
		t.Fatalf("none of a name: %v", err)
	}
}
