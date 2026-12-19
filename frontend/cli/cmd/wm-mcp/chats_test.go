package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// A made-up Slack webhook's address and Telegram bot's token, put together as the test runs: no real one is written anywhere.
func madeUpChatHook() string {
	return "https://hooks." + "slack.com/services/" + "T" + strings.Repeat("0", 8) + "/B" + strings.Repeat("1", 8) + "/" + strings.Repeat("q", 23) + "Wx9Q"
}

func madeUpChatToken() string { return strings.Repeat("7", 9) + ":" + strings.Repeat("A", 31) + "bc4Z" }

// A deploy project's chats through the one tool: connected by the project's name or by a deployment of it - the address or the
// token sent in that call alone, and in no answer - listed, changed, tested and taken away; what is asked wrongly is told before
// anything is called, in words that never hold what was given.
func TestADeployProjectsChatsAreConnectedChangedTestedAndTakenAwayByTheTool(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, made := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000})
	if isErr {
		t.Fatalf("%v", made)
	}
	project := made["deploy_project"].(string)
	hook, token := madeUpChatHook(), madeUpChatToken()
	var answers []string
	call := func(id int, args map[string]any) (bool, map[string]any) {
		t.Helper()
		isErr, got := s.tool(id, "deployment_chats", args)
		b, _ := json.Marshal(got)
		answers = append(answers, string(b))
		return isErr, got
	}

	isErr, slack := call(3, map[string]any{"deploy_project": "shop", "action": "add", "kind": "slack", "name": "#ops", "webhook_url": hook,
		"news": []string{"deploy_live"}})
	if isErr || slack["object"] != "deploy_chat" || slack["kind"] != "slack" || slack["name"] != "#ops" || slack["ends"] != "Wx9Q" ||
		slack["alerts"] != true || slack["state"] != "on" || slack["chat_id"] != nil {
		t.Fatalf("%v", slack)
	}
	// (by a deployment of it, by its id)
	isErr, tg := call(4, map[string]any{"deploy_project": made["id"], "action": "add", "kind": "telegram", "bot_token": token, "chat_id": "@shopnews",
		"alerts": false})
	if isErr || tg["ends"] != "bc4Z" || tg["chat_id"] != "@shopnews" || tg["alerts"] != false {
		t.Fatalf("%v", tg)
	}
	if isErr, got := call(5, map[string]any{"deploy_project": project}); isErr || got["object"] != "list" || len(got["data"].([]any)) != 2 {
		t.Fatalf("%v", got)
	}
	sent, _ := f.Last(http.MethodPost, "/v1/deploy/projects/"+project+"/chats")
	if strings.TrimSpace(string(sent.Body)) != `{"kind":"telegram","bot_token":"`+token+`","chat_id":"@shopnews","alerts":false}` {
		t.Fatalf("%q", sent.Body)
	}

	isErr, got := call(6, map[string]any{"deploy_project": "shop", "action": "change", "chat": "#ops", "name": "#deploys", "news": []string{}, "on": false})
	if isErr || got["name"] != "#deploys" || len(got["news"].([]any)) != 0 || got["state"] != "off" {
		t.Fatalf("%v", got)
	}
	if changed, _ := f.Last(http.MethodPatch, "/v1/deploy/projects/"+project+"/chats/"+slack["id"].(string)); strings.TrimSpace(string(changed.Body)) !=
		`{"name":"#deploys","news":[],"on":false}` {
		t.Fatalf("%q", changed.Body)
	}
	if isErr, got := call(7, map[string]any{"deploy_project": "shop", "action": "change", "chat": slack["id"], "on": true}); isErr || got["state"] != "on" {
		t.Fatalf("%v", got)
	}
	if isErr, got := call(8, map[string]any{"deploy_project": "shop", "action": "test", "chat": "#deploys"}); isErr || got["object"] != "deploy_chat_test" ||
		got["sent"] != true || got["why"] != nil {
		t.Fatalf("%v", got)
	}
	isErr, got = call(9, map[string]any{"deploy_project": "shop", "action": "test", "chat": "#deploys"})
	if e := toolFailed(t, isErr, got); e["code"] != api.CodeRateLimited || e["status"] != 429.0 || !strings.Contains(e["detail"].(string), "10 seconds") {
		t.Fatalf("%v", e)
	}
	f.ChatTestsFail("Telegram answered 403 (Forbidden: bot was kicked from the group chat)")
	if isErr, got := call(10, map[string]any{"deploy_project": "shop", "action": "test", "chat": tg["id"]}); isErr || got["sent"] != false ||
		got["why"] != "Telegram answered 403 (Forbidden: bot was kicked from the group chat)" {
		t.Fatalf("%v", got)
	}
	if isErr, got := call(11, map[string]any{"deploy_project": "shop", "action": "remove", "chat": "#deploys"}); isErr || got["removed"] != true ||
		got["chat"] != slack["id"] || got["deploy_project"] != project {
		t.Fatalf("%v", got)
	}
	if isErr, got := call(12, map[string]any{"deploy_project": "shop", "action": "list"}); isErr || len(got["data"].([]any)) != 1 {
		t.Fatalf("%v", got)
	}

	asked := len(f.Requests())
	for i, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"deploy_project": "shop", "action": "add", "kind": "slack"}, "a Slack chat takes webhook_url alone"},
		{map[string]any{"deploy_project": "shop", "action": "add", "kind": "teams", "webhook_url": hook}, "kind is slack, discord or telegram"},
		{map[string]any{"deploy_project": "shop", "action": "add", "kind": "telegram", "bot_token": token}, "a Telegram chat takes bot_token and chat_id"},
		{map[string]any{"deploy_project": "shop", "action": "add", "kind": "discord", "webhook_url": hook, "bot_token": token}, "a Discord chat takes webhook_url alone"},
		{map[string]any{"deploy_project": "shop", "action": "add", "kind": "slack", "webhook_url": hook, "on": true}, "a chat is on as it is connected"},
		{map[string]any{"deploy_project": "shop", "action": "add", "kind": "slack", "webhook_url": hook, "news": []string{"naps"}}, "news holds deploy_live"},
		{map[string]any{"deploy_project": "shop", "action": "add", "kind": "slack", "webhook_url": hook, "news": []string{"deploy_live", "deploy_live"}}, "each once"},
		{map[string]any{"deploy_project": "shop", "action": "change", "chat": "#ops", "webhook_url": hook}, "kind and address stay as they were connected"},
		{map[string]any{"deploy_project": "shop", "action": "change", "chat": "#ops"}, "say what to change: name, alerts, news or on"},
		{map[string]any{"deploy_project": "shop", "action": "test"}, "say which chat to test"},
		{map[string]any{"deploy_project": "shop", "action": "remove", "chat": "#ops", "bot_token": token}, "remove takes deploy_project and chat alone"},
		{map[string]any{"deploy_project": "shop", "webhook_url": hook}, "list takes deploy_project alone"},
		{map[string]any{"deploy_project": "shop", "action": "move"}, "action is list, add, change, remove or test"},
		{map[string]any{"action": "list"}, "say which deploy project"},
		{map[string]any{"deploy_project": "shop", "action": "add", "kind": "slack", "hook": hook}, `no argument "hook" here`},
		{map[string]any{"deploy_project": "shop", "action": "add", "kind": "slack", "webhook_url": 12}, "webhook_url must be a string"},
	} {
		isErr, got := call(20+i, c.args)
		if e := toolFailed(t, isErr, got); e["code"] != api.CodeInvalidRequest || !strings.Contains(e["detail"].(string), c.want) {
			t.Fatalf("%v: %v, want %q", c.args, e, c.want)
		}
	}
	if n := len(f.Requests()); n != asked {
		t.Fatalf("%d asked of what could not be", n-asked)
	}
	// refused by the API, in its words: an address of the wrong shape, a chat that is not there, a project that is not either
	wrong := "https://hooks." + "slack.com/services/" + strings.Repeat("x", 12)
	isErr, got = call(40, map[string]any{"deploy_project": "shop", "action": "add", "kind": "slack", "webhook_url": wrong})
	if e := toolFailed(t, isErr, got); e["status"] != 400.0 || !strings.Contains(e["detail"].(string), "webhook_url is a Slack incoming webhook's address") ||
		strings.Contains(e["detail"].(string), wrong) {
		t.Fatalf("%v", e)
	}
	isErr, got = call(41, map[string]any{"deploy_project": "shop", "action": "test", "chat": "#gone"})
	if e := toolFailed(t, isErr, got); e["code"] != api.CodeNotFound {
		t.Fatalf("%v", e)
	}
	isErr, got = call(42, map[string]any{"deploy_project": "nowhere", "action": "list"})
	if e := toolFailed(t, isErr, got); e["code"] != api.CodeNotFound {
		t.Fatalf("%v", e)
	}

	for _, a := range answers {
		if strings.Contains(a, hook) || strings.Contains(a, token) || strings.Contains(a, strings.Repeat("A", 31)) {
			t.Fatalf("a secret in what the tool answered: %s", a)
		}
	}
	for _, r := range f.Requests() {
		if !(r.Method == http.MethodPost && strings.HasSuffix(r.Path, "/chats")) && (strings.Contains(string(r.Body), hook) || strings.Contains(string(r.Body), token)) {
			t.Fatalf("a secret went in %s %s", r.Method, r.Path)
		}
	}
}

// A change, a test and a removal its person's rules make an agent ask first are answered with the request, nothing done; a chat
// connected then is refused, as a call that waits keeps no secret.
func TestADeployChatWaitingForApprovalIsAnsweredWithItsRequest(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	if isErr, made := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000}); isErr {
		t.Fatalf("%v", made)
	}
	hook := madeUpChatHook()
	isErr, chat := s.tool(3, "deployment_chats", map[string]any{"deploy_project": "shop", "action": "add", "kind": "slack", "webhook_url": hook})
	if isErr {
		t.Fatalf("%v", chat)
	}
	f.HoldDeployCalls(true)
	for i, args := range []map[string]any{
		{"deploy_project": "shop", "action": "change", "chat": chat["id"], "on": false},
		{"deploy_project": "shop", "action": "test", "chat": chat["id"]},
		{"deploy_project": "shop", "action": "remove", "chat": chat["id"]},
	} {
		isErr, got := s.tool(4+i, "deployment_chats", args)
		if isErr || got["object"] != "request" || got["state"] != "waiting" || got["note"] != heldNoteOf(f, got["id"].(string)) ||
			!strings.Contains(got["what"].(string), "a chat a project's alerts go to") {
			t.Fatalf("%v: %v", args, got)
		}
	}
	isErr, got := s.tool(10, "deployment_chats", map[string]any{"deploy_project": "shop", "action": "add", "kind": "slack", "webhook_url": hook})
	if e := toolFailed(t, isErr, got); e["code"] != api.CodeForbidden || !strings.Contains(e["detail"].(string), "can't wait for an OK") ||
		strings.Contains(e["detail"].(string), hook) {
		t.Fatalf("%v", e)
	}
	f.HoldDeployCalls(false)
	if isErr, got := s.tool(11, "deployment_chats", map[string]any{"deploy_project": "shop"}); isErr || len(got["data"].([]any)) != 1 ||
		got["data"].([]any)[0].(map[string]any)["state"] != "on" {
		t.Fatalf("nothing done while it waited: %v", got)
	}
}
