package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// A made-up Slack and Discord webhook's address and Telegram bot's token, put together as the test runs: no real one is written
// anywhere.
func madeUpSlackHook() string {
	return "https://hooks." + "slack.com/services/" + "T" + strings.Repeat("0", 8) + "/B" + strings.Repeat("1", 8) + "/" + strings.Repeat("q", 23) + "Wx9Q"
}

func madeUpDiscordHook() string {
	return "https://discordapp." + "com/api/webhooks/" + strings.Repeat("5", 18) + "/" + strings.Repeat("z", 60) + "Dd-_"
}

func madeUpBotToken() string { return strings.Repeat("7", 9) + ":" + strings.Repeat("A", 31) + "bc4Z" }

// Whether any request but the one that connected a chat carried a secret, anywhere: in its path, query or headers, or in the body
// of any other call.
func chatSecretCarriedElsewhere(h *harness, secret string) bool {
	for _, r := range h.api.Requests() {
		if strings.Contains(r.Path, secret) || strings.Contains(r.Query.Encode(), secret) {
			return true
		}
		for _, vs := range r.Header {
			for _, v := range vs {
				if strings.Contains(v, secret) {
					return true
				}
			}
		}
		if !(r.Method == http.MethodPost && strings.HasSuffix(r.Path, "/chats")) && strings.Contains(string(r.Body), secret) {
			return true
		}
	}
	return false
}

// A project's chats are connected - the webhook's address or the bot's token read from standard input, sent in the one call that
// connects it, and never said back - listed, changed, turned on again once paused, tested and taken away; each command prints
// JSON with --json and ids with -q.
func TestADeployProjectsChatsAreConnectedAndTheirSecretsNeverShown(t *testing.T) {
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	hook, discord, token := madeUpSlackHook(), madeUpDiscordHook(), madeUpBotToken()
	var said []string
	run := func(stdin string, code int, args ...string) result {
		t.Helper()
		r := h.wm(stdin, args...).must(t, code)
		said = append(said, r.stdout, r.stderr)
		return r
	}

	// the two forms the docs show
	r := run(hook+"\n", 0, "deployments", "chats", "add", "shop", "slack", "--name", "#ops", "--news", "deploy_live")
	for _, want := range []string{"Kind:", "Slack", "Name:", "#ops", "Webhook:", "…Wx9Q", "Alerts:", "on", "News:", "deploy_live", "Last sent:", "never"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("%q not in %s", want, r.stdout)
		}
	}
	if !strings.Contains(r.stderr, "Connected #ops. Send it a test with: wm deployments chats test shop dch_") {
		t.Fatalf("%s", r.stderr)
	}
	r = run("", 0, "deployments", "chats", "ls", "shop")
	if l := lines(r.stdout); len(l) != 2 || !strings.HasPrefix(l[0], "ID") || !strings.Contains(l[0], "LAST SENT") || !strings.Contains(l[1], "slack") ||
		!strings.Contains(l[1], "#ops") || !strings.Contains(l[1], "…Wx9Q") || !strings.Contains(l[1], "deploy_live") || !strings.Contains(l[1], "never") {
		t.Fatalf("%s", r.stdout)
	}
	p := strings.TrimSpace(h.wm("", "deployments", "projects", "ls", "-q").must(t, 0).stdout)
	if seen, ok := h.api.Last(http.MethodPost, "/v1/deploy/projects/"+p+"/chats"); !ok ||
		strings.TrimSpace(string(seen.Body)) != `{"kind":"slack","name":"#ops","webhook_url":"`+hook+`","news":["deploy_live"]}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}

	// a Telegram chat by the project's id, as JSON; a Discord one, its id alone
	var tg api.DeployChat
	r = run(token, 0, "deployments", "chats", "add", p, "Telegram", "--chat-id", "-1001234567890", "--no-alerts", "--news", "deploy_fails, job_fails", "--json")
	if json.Unmarshal([]byte(r.stdout), &tg) != nil || tg.Kind != api.DeployChatTelegram || tg.Ends != "bc4Z" || tg.ChatID == nil ||
		*tg.ChatID != "-1001234567890" || tg.Alerts || strings.Join(tg.News, ",") != "deploy_fails,job_fails" || r.stderr != "" {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	if seen, _ := h.api.Last(http.MethodPost, "/v1/deploy/projects/"+p+"/chats"); strings.TrimSpace(string(seen.Body)) !=
		`{"kind":"telegram","bot_token":"`+token+`","chat_id":"-1001234567890","alerts":false,"news":["deploy_fails","job_fails"]}` {
		t.Fatalf("%q", seen.Body)
	}
	r = run(discord, 0, "deployments", "chats", "add", "shop", "discord", "-q")
	dc := strings.TrimSpace(r.stdout)
	if !api.IsDeployChatID(dc) || r.stderr != "" {
		t.Fatalf("%q %q", r.stdout, r.stderr)
	}
	var all []api.DeployChat
	if r := run("", 0, "deployments", "chats", "ls", "shop", "--json"); json.Unmarshal([]byte(r.stdout), &all) != nil || len(all) != 3 ||
		all[2].Ends != "Dd-_" || all[2].Name != "" {
		t.Fatalf("%s", r.stdout)
	}
	if r := run("", 0, "deployments", "chats", "ls", "shop", "-q"); r.stdout != all[0].ID+"\n"+tg.ID+"\n"+dc+"\n" {
		t.Fatalf("%q", r.stdout)
	}

	// changed with what is said alone; turned off, and on again once paused
	r = run("", 0, "deployments", "chats", "set", "shop", "#ops", "--name", "#deploys", "--news", "", "--alerts", "off", "--off")
	if !strings.Contains(r.stdout, "#deploys") || !strings.Contains(r.stdout, "News:") || !strings.Contains(r.stdout, "none") ||
		!strings.Contains(r.stdout, "State:") || !strings.Contains(r.stdout, "off") {
		t.Fatalf("%s", r.stdout)
	}
	if seen, _ := h.api.Last(http.MethodPatch, "/v1/deploy/projects/"+p+"/chats/"+all[0].ID); strings.TrimSpace(string(seen.Body)) !=
		`{"name":"#deploys","alerts":false,"news":[],"on":false}` {
		t.Fatalf("%q", seen.Body)
	}
	run("", 0, "deployments", "chats", "set", "shop", all[0].ID, "--on")
	h.api.PauseDeployChat(all[0].ID, "Slack answered 404 (no_service)")
	r = run("", 0, "deployments", "chats", "ls", "shop")
	if !strings.Contains(r.stdout, "paused") || !strings.Contains(r.stderr, "#deploys is paused: Slack answered 404 (no_service). Put it right, "+
		"then turn it on again: wm deployments chats set shop "+all[0].ID+" --on") {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	if r := run("", 0, "deployments", "chats", "set", "shop", "#deploys", "--on", "--json"); !strings.Contains(r.stdout, `"state": "on"`) ||
		!strings.Contains(r.stdout, `"paused_at": null`) {
		t.Fatalf("%s", r.stdout)
	}

	// tested: it went; again within its 10 seconds, refused in the API's words; one that does not go says why, and ends with 1
	if r := run("", 0, "deployments", "chats", "test", "shop", "#deploys"); r.stdout != "Sent: it is in the chat now.\n" {
		t.Fatalf("%q", r.stdout)
	}
	if r := run("", 1, "deployments", "chats", "test", "shop", "#deploys"); !strings.Contains(r.stderr, "one test a chat in 10 seconds") {
		t.Fatalf("%s", r.stderr)
	}
	h.api.ChatTestsFail("Telegram answered 403 (Forbidden: bot was kicked from the group chat)")
	if r := run("", 1, "deployments", "chats", "test", "shop", tg.ID); r.stdout != "" ||
		!strings.Contains(r.stderr, "not sent: Telegram answered 403 (Forbidden: bot was kicked from the group chat)") {
		t.Fatalf("%q %q", r.stdout, r.stderr)
	}
	var tested api.DeployChatTest
	if r := run("", 1, "deployments", "chats", "test", "shop", dc, "--json"); json.Unmarshal([]byte(r.stdout), &tested) != nil || tested.Sent ||
		tested.Why == nil {
		t.Fatalf("%s", r.stdout)
	}

	// taken away
	if r := run("", 0, "deployments", "chats", "rm", "shop", "#deploys"); !strings.Contains(r.stderr, "Took #deploys away") {
		t.Fatalf("%s", r.stderr)
	}
	if r := run("", 0, "deployments", "chats", "ls", "shop", "-q"); r.stdout != tg.ID+"\n"+dc+"\n" {
		t.Fatalf("%q", r.stdout)
	}

	for _, secret := range []string{hook, discord, token, strings.SplitN(token, ":", 2)[1]} {
		for _, s := range said {
			if strings.Contains(s, secret) {
				t.Fatalf("a secret was said back:\n%s", s)
			}
		}
		if chatSecretCarriedElsewhere(h, secret) {
			t.Fatal("a secret went in a call that does not connect its chat")
		}
	}
}

// What cannot be right is refused before anything is asked - a word that may be the secret, given on the command line, never said
// back; and what the API refuses, held calls and an agent's call to connect one come back as the API says.
func TestADeployChatsWordsAreCheckedAndTheAPIsRefusalsShown(t *testing.T) {
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	hook, token := madeUpSlackHook(), madeUpBotToken()
	h.wm(hook, "deployments", "chats", "add", "shop", "slack", "--name", "#ops").must(t, 0)
	asked := len(h.api.Requests())
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"add", "shop"}, "say which project, and which kind of chat: slack, discord or telegram"},
		{[]string{"add", "shop", "slack", hook}, chatSecretNotOnTheLine},
		{[]string{"add", "shop", hook}, chatSecretNotOnTheLine},
		{[]string{"add", token, "telegram"}, chatSecretNotOnTheLine},
		{[]string{"add", "shop", "slack", "--webhook", hook}, chatSecretNotOnTheLine},
		{[]string{"add", "shop", "slack", "--webhook=" + hook}, chatSecretNotOnTheLine},
		{[]string{"add", "shop", "slack", "--name", hook}, chatSecretNotOnTheLine},
		{[]string{"add", "shop", "telegram", "--chat-id", token}, chatSecretNotOnTheLine},
		{[]string{"add", "shop", "teams"}, "say which kind of chat: slack, discord or telegram"},
		{[]string{"add", "shop", "telegram"}, "say the Telegram chat with --chat-id"},
		{[]string{"add", "shop", "slack", "--chat-id", "-100"}, "--chat-id is for a Telegram chat"},
		{[]string{"add", "shop", "slack", "--news", "naps"}, "--news takes deploy_live, deploy_fails, rolled_back, job_fails"},
		{[]string{"set", "shop"}, "say which project, and which chat"},
		{[]string{"set", "shop", "#ops"}, "say what to change: --name, --news, --alerts, --on or --off"},
		{[]string{"set", "shop", "#ops", "--on", "--off"}, "say --on or --off, not both"},
		{[]string{"set", "shop", "#ops", "--alerts", "maybe"}, "--alerts is on or off"},
		{[]string{"set", "shop", "#ops", "--news", "naps"}, "--news takes"},
		{[]string{"test", "shop"}, "say which project, and which chat"},
		{[]string{"rm", "shop", "#ops", "more"}, "too many words: more"},
		{[]string{"nope"}, `no command "nope" in wm deployments chats`},
	} {
		r := h.wm(hook, append([]string{"deployments", "chats"}, c.args...)...).must(t, 2)
		if !strings.Contains(r.stderr, c.want) || strings.Contains(r.stdout+r.stderr, hook) || strings.Contains(r.stdout+r.stderr, token) ||
			strings.Contains(r.stdout+r.stderr, strings.Repeat("A", 31)) {
			t.Fatalf("%v: %q, want %q", c.args, r.stderr, c.want)
		}
	}
	if n := len(h.api.Requests()); n != asked {
		t.Fatalf("%d asked of what could not be", n-asked)
	}
	// nothing given on standard input: the project is found, and nothing connected
	if r := h.wm("", "deployments", "chats", "add", "shop", "slack").must(t, 2); !strings.Contains(r.stderr, "no address given") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("\n", "deployments", "chats", "add", "shop", "telegram", "--chat-id", "@shopnews").must(t, 2); !strings.Contains(r.stderr, "no token given") {
		t.Fatalf("%s", r.stderr)
	}
	// refused by the API, in its words: an address of the wrong shape, a project with no service yet, a chat that is not there
	wrong := "https://hooks." + "slack.com/services/" + strings.Repeat("x", 12)
	if r := h.wm(wrong, "deployments", "chats", "add", "shop", "slack").must(t, 1); !strings.Contains(r.stderr, "webhook_url is a Slack incoming webhook's address") ||
		strings.Contains(r.stderr, wrong) {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm(hook, "deployments", "chats", "add", "shop", "discord").must(t, 1); !strings.Contains(r.stderr, "Discord webhook's address") {
		t.Fatalf("%s", r.stderr)
	}
	h.wm("", "deployments", "projects", "new", "lab").must(t, 0)
	if r := h.wm(hook, "deployments", "chats", "add", "lab", "slack").must(t, 1); !strings.Contains(r.stderr, "no service yet") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "chats", "ls", "lab").must(t, 0); r.stdout != "ID  KIND  NAME  ENDS  ALERTS  NEWS  STATE  LAST SENT\n" ||
		!strings.Contains(r.stderr, "No chats yet: connect one with wm deployments chats add lab <slack|discord|telegram>") {
		t.Fatalf("%q %q", r.stdout, r.stderr)
	}
	if r := h.wm("", "deployments", "chats", "test", "shop", "#none").must(t, 1); !strings.Contains(r.stderr, `no chat has the id or name "#none"`) {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "chats", "rm", "shop", "dch_"+strings.Repeat("9", 26)).must(t, 1); !strings.Contains(r.stderr, "no such chat") {
		t.Fatalf("%s", r.stderr)
	}

	// an agent's calls its person's rules make ask first: a change, a test and a removal wait; connecting one is refused
	h.api.HoldDeployCalls(true)
	for _, args := range [][]string{
		{"set", "shop", "#ops", "--off"},
		{"test", "shop", "#ops"},
		{"rm", "shop", "#ops"},
	} {
		if r := h.wm("", append([]string{"deployments", "chats"}, args...)...).must(t, 0); !strings.HasPrefix(r.stdout, "Waiting for your approval: rq_") {
			t.Fatalf("%v: %s\n%s", args, r.stdout, r.stderr)
		}
	}
	discord := madeUpDiscordHook()
	r := h.wm(discord, "deployments", "chats", "add", "shop", "discord", "--name", "#team").must(t, 1)
	if !strings.Contains(r.stderr, "can't wait for an OK") || strings.Contains(r.stdout+r.stderr, discord) {
		t.Fatalf("%s", r.stderr)
	}
	h.api.HoldDeployCalls(false)
	if r := h.wm("", "deployments", "chats", "ls", "shop", "--json").must(t, 0); strings.Count(r.stdout, `"id"`) != 1 || !strings.Contains(r.stdout, `"state": "on"`) {
		t.Fatalf("nothing done while it waited: %s", r.stdout)
	}
}

// The help says each command, and the Deploy help names the group.
func TestTheChatsHelp(t *testing.T) {
	h := newHarness(t)
	for _, args := range [][]string{{"deployments", "chats", "-h"}, {"deployments", "chats", "help"}} {
		if r := h.wm("", args...).must(t, 0); r.stdout != chatsHelp {
			t.Fatalf("%v: %s", args, r.stdout)
		}
	}
	if r := h.wm("", "deployments", "chats").must(t, 2); r.stderr != chatsHelp {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "-h").must(t, 0); !strings.Contains(r.stdout, "(wm deployments chats -h)") {
		t.Fatalf("%s", r.stdout)
	}
	r := h.wm("", "deployments", "chats", "add", "-h").must(t, 0)
	for _, want := range []string{"never taken from the command line", "--name string", "--chat-id string", "--news string", "--no-alerts"} {
		if !strings.Contains(strings.Join(strings.Fields(r.stdout), " "), want) {
			t.Fatalf("%q not in %s", want, r.stdout)
		}
	}
	if len(h.api.Requests()) != 0 {
		t.Fatal("help calls nothing")
	}
}
