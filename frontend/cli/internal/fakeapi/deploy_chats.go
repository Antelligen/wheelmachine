package fakeapi

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

// A deploy project's chats, as the API answers them, kept here by project: connected by whoever may change its alerts - the
// webhook's address or the bot's token checked as the API checks them, and kept nowhere here but for its last four characters -
// changed, taken away, and tested at most once a chat in 10 seconds by the stand-in's clock. Nothing is ever sent anywhere: a
// test goes, unless ChatTestsFail says why not. An agent's call to connect one, while Holds, is refused as the API refuses it.

// The most chats a project's alerts go to, the longest name one has, and how often one may be tested.
const (
	deployChatsMost = 10
	chatNameMost    = 80
	chatTestEvery   = 10 * time.Second
)

// The shapes of what a chat is connected with, as the API takes them.
var (
	slackPath   = regexp.MustCompile(`^/services/[A-Z0-9]{4,40}/[A-Z0-9]{4,40}/[A-Za-z0-9]{8,80}$`)
	discordPath = regexp.MustCompile(`^/api/webhooks/[0-9]{5,25}/[A-Za-z0-9_-]{20,120}$`)
	// Discord's own hosts a webhook's address is taken at, each kept as discord.com
	discordHosts  = []string{"discord.com", "discordapp.com", "canary.discord.com", "ptb.discord.com"}
	telegramToken = regexp.MustCompile(`^[0-9]{3,20}:[A-Za-z0-9_-]{30,60}$`)
	telegramChat  = regexp.MustCompile(`^(-?[0-9]{1,20}|@[A-Za-z][A-Za-z0-9_]{3,31})$`)
)

// ChatTestsFail makes each test of a chat from now on not go, for this reason, as the chat's own answer would say it; ""
// makes them go.
func (s *Server) ChatTestsFail(why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chatsWhy = why
}

// PauseDeployChat pauses a chat that is on, as 5 failed tries in a row do, for this reason.
func (s *Server) PauseDeployChat(id, why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, chats := range s.chats {
		for i := range chats {
			if chats[i].ID == id && chats[i].On {
				chats[i].State, chats[i].PausedAt, chats[i].Why = api.DeployChatPaused, api.Ptr(s.Now().UTC()), api.Ptr(why)
			}
		}
	}
}

// What a chat is connected with, or changed to, as the API reads it: what is left out of a change stays as it is.
type chatAsk struct {
	Kind       *string   `json:"kind"`
	Name       *string   `json:"name"`
	WebhookURL *string   `json:"webhook_url"`
	BotToken   *string   `json:"bot_token"`
	ChatID     *string   `json:"chat_id"`
	Alerts     *bool     `json:"alerts"`
	News       *[]string `json:"news"`
	On         *bool     `json:"on"`
}

// The project a chat route names, once it is here - and, to change its chats, once something is deployed in it - answered as the
// API answers when not. The caller holds s.mu.
func (s *Server) chatsProject(w http.ResponseWriter, r *http.Request, toChange bool) (string, bool) {
	id := r.PathValue("deploy_project_id")
	here, served := s.deployProjectHere(id)
	switch {
	case !here:
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such deploy project"})
		return "", false
	case toChange && !served:
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: "this project has no service yet: its settings can be changed once something is deployed in it"})
		return "", false
	}
	return id, true
}

// Where the chat a route names is among its project's, or -1 once it is answered. The caller holds s.mu.
func (s *Server) chatAt(w http.ResponseWriter, r *http.Request, project string) int {
	at := slices.IndexFunc(s.chats[project], func(c api.DeployChat) bool { return c.ID == r.PathValue("chat_id") })
	if at < 0 {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such chat"})
	}
	return at
}

func (s *Server) listDeployChats(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	project, ok := s.chatsProject(w, r, false)
	if !ok {
		return
	}
	reply(w, 200, map[string]any{"object": "list", "data": append([]api.DeployChat{}, s.chats[project]...)})
}

func (s *Server) addDeployChat(w http.ResponseWriter, r *http.Request) {
	var in chatAsk
	if !decode(w, r, &in, false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	project, ok := s.chatsProject(w, r, true)
	if !ok {
		return
	}
	bad := func(detail string) { refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: detail}) }
	ch := api.DeployChat{Object: "deploy_chat", ID: s.newID("dch_"), Alerts: true, News: []string{}, On: true, State: api.DeployChatOn,
		AddedBy: s.Account, CreatedAt: s.Now().UTC()}
	if in.Kind != nil {
		ch.Kind = *in.Kind
	}
	if !slices.Contains(api.DeployChatKinds, ch.Kind) {
		bad("kind is slack, discord or telegram")
		return
	}
	if in.On != nil {
		bad("a chat is on as it is connected: turn it off with PATCH")
		return
	}
	var secret string
	switch ch.Kind {
	case api.DeployChatSlack, api.DeployChatDiscord:
		if in.BotToken != nil || in.ChatID != nil {
			bad(fmt.Sprintf("a %s chat takes webhook_url alone, with no bot_token or chat_id", chatKindName(ch.Kind)))
			return
		}
		if secret, ok = chatWebhook(ch.Kind, text(in.WebhookURL)); !ok {
			bad(map[string]string{
				api.DeployChatSlack:   "webhook_url is a Slack incoming webhook's address, as Slack shows it: https://hooks.slack.com/services/...",
				api.DeployChatDiscord: "webhook_url is a Discord webhook's address, as Discord shows it: https://discord.com/api/webhooks/..., or the same at discordapp.com, canary.discord.com or ptb.discord.com",
			}[ch.Kind])
			return
		}
	case api.DeployChatTelegram:
		secret = strings.TrimSpace(text(in.BotToken))
		chat := strings.TrimSpace(text(in.ChatID))
		switch {
		case in.WebhookURL != nil:
			bad("a Telegram chat takes bot_token and chat_id, with no webhook_url")
			return
		case !telegramToken.MatchString(secret):
			bad("bot_token is your Telegram bot's token, as @BotFather gives it: digits, a colon, then letters and digits")
			return
		case !telegramChat.MatchString(chat):
			bad("chat_id is the Telegram chat's id - digits, a group's with - before them - or its @name")
			return
		}
		ch.ChatID = &chat
	}
	if ch.Name, ok = chatName(in.Name); !ok {
		bad(fmt.Sprintf("name is at most %d characters, on one line", chatNameMost))
		return
	}
	if in.Alerts != nil {
		ch.Alerts = *in.Alerts
	}
	news, why := chatNews(in.News)
	if why != "" {
		bad(why)
		return
	}
	ch.News = news
	if len(s.chats[project]) >= deployChatsMost {
		refuse(w, r, Refusal{Status: 409, Code: "conflict", Detail: fmt.Sprintf("a project's alerts go to at most %d chats: take one away first", deployChatsMost)})
		return
	}
	// (an agent's call to connect one is refused, not held: a call that waits keeps no secret)
	if s.Deploy.Holds {
		refuse(w, r, Refusal{Status: 403, Code: "forbidden", Detail: "Your rules make agents ask first here, and a chat's webhook or bot token can't wait for an OK: " +
			"a call that waits never keeps a secret. Your person can connect it."})
		return
	}
	if len(secret) > 4 {
		ch.Ends = secret[len(secret)-4:]
	}
	if s.chats == nil {
		s.chats = map[string][]api.DeployChat{}
	}
	s.chats[project] = append(s.chats[project], ch)
	reply(w, 201, ch)
}

func (s *Server) changeDeployChat(w http.ResponseWriter, r *http.Request) {
	var in chatAsk
	if !decode(w, r, &in, false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	project, ok := s.chatsProject(w, r, false)
	if !ok {
		return
	}
	at := s.chatAt(w, r, project)
	if at < 0 {
		return
	}
	if _, ok := s.chatsProject(w, r, true); !ok {
		return
	}
	bad := func(detail string) { refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: detail}) }
	switch {
	case in.Kind != nil || in.WebhookURL != nil || in.BotToken != nil || in.ChatID != nil:
		bad("a chat's kind and address stay as they were connected: take it away and connect it again")
		return
	case in.Name == nil && in.Alerts == nil && in.News == nil && in.On == nil:
		bad("say what to change: name, alerts, news or on")
		return
	}
	ch := s.chats[project][at]
	if in.Name != nil {
		if ch.Name, ok = chatName(in.Name); !ok {
			bad(fmt.Sprintf("name is at most %d characters, on one line", chatNameMost))
			return
		}
	}
	if in.News != nil {
		news, why := chatNews(in.News)
		if why != "" {
			bad(why)
			return
		}
		ch.News = news
	}
	if in.Alerts != nil {
		ch.Alerts = *in.Alerts
	}
	if in.On != nil {
		// (turned on, a chat paused takes what comes from then on)
		ch.On, ch.PausedAt = *in.On, nil
		ch.State = map[bool]string{true: api.DeployChatOn, false: api.DeployChatOff}[ch.On]
	}
	s.chats[project][at] = ch
	reply(w, 200, ch)
}

func (s *Server) removeDeployChat(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	project, ok := s.chatsProject(w, r, false)
	if !ok {
		return
	}
	at := s.chatAt(w, r, project)
	if at < 0 {
		return
	}
	if _, ok := s.chatsProject(w, r, true); !ok {
		return
	}
	delete(s.chatTested, s.chats[project][at].ID)
	s.chats[project] = slices.Delete(s.chats[project], at, at+1)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) testDeployChat(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	project, ok := s.chatsProject(w, r, false)
	if !ok {
		return
	}
	at := s.chatAt(w, r, project)
	if at < 0 {
		return
	}
	if _, ok := s.chatsProject(w, r, true); !ok {
		return
	}
	id, now := s.chats[project][at].ID, s.Now()
	if last, ok := s.chatTested[id]; ok && now.Sub(last) < chatTestEvery {
		refuse(w, r, Refusal{Status: 429, Code: "rate_limited", Detail: "one test a chat in 10 seconds: try again in a moment",
			RetryAfter: int(math.Ceil((chatTestEvery - now.Sub(last)).Seconds()))})
		return
	}
	if s.chatTested == nil {
		s.chatTested = map[string]time.Time{}
	}
	s.chatTested[id] = now
	out := api.DeployChatTest{Object: "deploy_chat_test", Sent: s.chatsWhy == ""}
	if !out.Sent {
		out.Why = api.Ptr(s.chatsWhy)
	}
	reply(w, 200, out)
}

// A kind of chat as a person names it.
func chatKindName(kind string) string {
	return map[string]string{api.DeployChatSlack: "Slack", api.DeployChatDiscord: "Discord", api.DeployChatTelegram: "Telegram"}[kind]
}

// A webhook's address in the one form the API keeps it, or false: https, its kind's own host - discordapp.com,
// canary.discord.com and ptb.discord.com taken as discord.com - with no user, no port and nothing after its path, the path of
// the shape Slack or Discord gives.
func chatWebhook(kind, given string) (string, bool) {
	given = strings.TrimSpace(given)
	if len(given) > 300 || strings.ContainsAny(given, `%@\#?`) || strings.ContainsFunc(given, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return "", false
	}
	u, err := url.Parse(given)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		u.RawPath != "" || u.Port() != "" || strings.Contains(u.Host, ":") {
		return "", false
	}
	host := strings.ToLower(u.Host)
	switch {
	case kind == api.DeployChatSlack && host == "hooks.slack.com" && slackPath.MatchString(u.Path):
	case kind == api.DeployChatDiscord && slices.Contains(discordHosts, host) && discordPath.MatchString(u.Path):
		host = "discord.com"
	default:
		return "", false
	}
	return "https://" + host + u.Path, true
}

// A chat's name as it is kept - its spaces trimmed - or false when it is longer than chatNameMost or on more than one line.
func chatName(given *string) (string, bool) {
	name := strings.TrimSpace(text(given))
	return name, len([]rune(name)) <= chatNameMost && !strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f })
}

// The deploy news a chat is given, each once, or why not.
func chatNews(given *[]string) ([]string, string) {
	out := []string{}
	if given == nil {
		return out, ""
	}
	for _, n := range *given {
		switch {
		case !slices.Contains(api.DeployNews, n):
			return nil, fmt.Sprintf("no deploy news %q: they are deploy_live, deploy_fails, rolled_back and job_fails", n)
		case slices.Contains(out, n):
			return nil, n + " is in news twice"
		}
		out = append(out, n)
	}
	return out, ""
}
