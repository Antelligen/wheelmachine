package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

// A deploy project's chats: the Slack and Discord channels and the Telegram chats its alerts go to as well as by e-mail, each
// with the deploy news picked for it. The webhook's address or the bot's token is never taken from the command line, where
// the shell's history and the process list would keep it: wm asks for it at a terminal without showing it, or reads it from
// standard input - and never says it back, nor any word it was given that may be it.

const chatsHelp = `Usage: wm deployments chats <command> [arguments] [flags]

  ls <project>           the chats its alerts go to: Slack and Discord channels, Telegram chats
  add <project> <kind>   send its alerts to a chat as well - slack, discord or telegram - and ask for the
                         webhook's address or the bot's token
  set <project> <chat>   change a chat's name, what it takes, or whether it is on
  test <project> <chat>  send a chat a test message now, and say whether it went
  rm <project> <chat>    stop sending its alerts to a chat

A project is named by its id (dpj_...) or its name, or a deployment of it; a chat by its id (dch_...) or its name.
Run wm deployments chats <command> -h for a command's flags.
`

var chatCommands = map[string]subcommand{
	"ls":   (*app).chatsList,
	"add":  (*app).chatsAdd,
	"set":  (*app).chatsSet,
	"test": (*app).chatsTest,
	"rm":   (*app).chatsRemove,
}

func (a *app) deploymentsChats(ctx context.Context, args []string) error {
	return a.group(ctx, "deployments chats", chatsHelp, chatCommands, args)
}

// What wm deployments chats add says when it is given more than it takes, or a word that may be an address or a token: never
// the words it was given, one of which may be the secret itself.
const chatSecretNotOnTheLine = "wm deployments chats add takes the project and the kind of chat alone (and --name, --chat-id, " +
	"--news, --no-alerts, --json or -q): the webhook's address or the bot's token is read from standard input, or asked for at " +
	"a terminal, never taken from the command line"

// What a webhook's address or a bot's token looks like, anywhere in what is given on the command line.
var looksLikeChatSecret = regexp.MustCompile(`://|[0-9]{3,20}:[A-Za-z0-9_-]{30}|hooks\.slack\.com|discord(?:app)?\.com/api/webhooks`)

// The longest webhook's address the API takes, longer than any bot's token.
const chatSecretMost = 300

// A kind of chat as a person names it.
func chatKindName(kind string) string {
	switch kind {
	case api.DeployChatSlack:
		return "Slack"
	case api.DeployChatDiscord:
		return "Discord"
	case api.DeployChatTelegram:
		return "Telegram"
	}
	return kind
}

// A chat as wm names it: by its name, else its kind and id.
func chatLabel(ch *api.DeployChat) string {
	if ch.Name != "" {
		return ch.Name
	}
	return "the " + chatKindName(ch.Kind) + " chat " + ch.ID
}

// The last characters of a chat's address or token, as they are shown.
func chatEnds(ends string) string {
	if ends == "" {
		return ""
	}
	return "…" + ends
}

func chatSent(at *time.Time, now time.Time) string {
	if at == nil {
		return "never"
	}
	return age(*at, now) + " ago"
}

// The deploy news a flag names, joined by commas, each once.
func chatNewsOf(s string) ([]string, error) {
	news := []string{}
	for _, n := range strings.Split(s, ",") {
		if n = strings.TrimSpace(n); n == "" || slices.Contains(news, n) {
			continue
		}
		if !slices.Contains(api.DeployNews, n) {
			// (never said back: it may be what was meant for elsewhere)
			return nil, usagef("--news takes %s, joined by commas", strings.Join(api.DeployNews, ", "))
		}
		news = append(news, n)
	}
	return news, nil
}

// The project and the chat a command names, and the client that found them.
func (a *app) projectChat(ctx context.Context, words []string) (*api.Client, string, string, error) {
	c, project, err := a.deployProject(ctx, words[0])
	if err != nil {
		return nil, "", "", err
	}
	chat, err := c.FindDeployChat(ctx, project, words[1])
	if err != nil {
		return nil, "", "", err
	}
	return c, project, chat, nil
}

// printChat is one chat: what it is, what it takes and how it stands; or its id, or its JSON.
func (a *app) printChat(ch *api.DeployChat) error {
	switch {
	case a.json:
		return a.printJSON(ch)
	case a.quiet:
		fmt.Fprintln(a.stdout, ch.ID)
		return nil
	}
	out := a.detail()
	out.line("ID", ch.ID)
	out.line("Kind", chatKindName(ch.Kind))
	out.line("Name", ch.Name)
	if ch.Kind == api.DeployChatTelegram {
		out.line("Bot token", chatEnds(ch.Ends))
		out.line("Chat", text(ch.ChatID))
	} else {
		out.line("Webhook", chatEnds(ch.Ends))
	}
	out.line("Alerts", onOff(ch.Alerts))
	out.line("News", or(strings.Join(ch.News, ", "), "none"))
	out.line("State", ch.State)
	if ch.Why != nil {
		out.line("Why", *ch.Why)
	}
	out.line("Last sent", chatSent(ch.LastSentAt, a.now()))
	return out.flush()
}

func (a *app) chatsList(ctx context.Context, args []string) error {
	fs := a.flags("deployments chats ls", "wm deployments chats ls <project>", "List the chats a deploy project's alerts go to, "+
		"the first connected first: each one's kind, its name, the last 4 characters of its webhook's address or its bot's token, "+
		"whether it takes the project's alerts, the deploy news it takes, and how it stands - on, off, or paused after 5 failed "+
		"tries in a row. Whoever sees the project sees them.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which project"); err != nil {
		return err
	}
	c, project, err := a.deployProject(ctx, words[0])
	if err != nil {
		return err
	}
	list, err := c.ListDeployChats(ctx, project)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		if list == nil {
			list = []api.DeployChat{}
		}
		return a.printJSON(list)
	case a.quiet:
		for _, ch := range list {
			fmt.Fprintln(a.stdout, ch.ID)
		}
		return nil
	}
	now := a.now()
	t := a.table("ID", "KIND", "NAME", "ENDS", "ALERTS", "NEWS", "STATE", "LAST SENT")
	for _, ch := range list {
		t.row(ch.ID, ch.Kind, ch.Name, chatEnds(ch.Ends), onOff(ch.Alerts), strings.Join(ch.News, ","), ch.State, chatSent(ch.LastSentAt, now))
	}
	if err := t.flush(); err != nil {
		return err
	}
	if len(list) == 0 {
		a.say("No chats yet: connect one with wm deployments chats add %s <slack|discord|telegram>", words[0])
	}
	for _, ch := range list {
		if ch.State == api.DeployChatPaused {
			a.say("%s is paused: %s. Put it right, then turn it on again: wm deployments chats set %s %s --on", chatLabel(&ch),
				or(text(ch.Why), "5 tries in a row failed"), words[0], ch.ID)
		}
	}
	return nil
}

func (a *app) chatsAdd(ctx context.Context, args []string) error {
	fs := a.flags("deployments chats add", "wm deployments chats add <project> <slack|discord|telegram> [flags]", "Send a deploy "+
		"project's alerts to a Slack or Discord channel, or a Telegram chat, as well as by e-mail: each alert its switches leave on "+
		"(wm deployments projects alerts), and the deploy news picked with --news. A Slack or Discord channel is connected by the "+
		"address of an incoming webhook made in it; a Telegram chat by your own bot's token, and the chat's id (--chat-id). The "+
		"address or the token is never taken from the command line, where the shell's history and the process list would keep it: "+
		"at a terminal it is asked for and not shown as you type; otherwise it is all of standard input. It is kept as a secret and "+
		"never shown again but for its last 4 characters. Nothing is sent until something happens, or you send a test "+
		"(wm deployments chats test). At most 10 chats a project. Only the person who deployed the project's services can.")
	name := fs.String("name", "", "what you call it, such as #ops")
	chatID := fs.String("chat-id", "", "a Telegram chat's id - a group's begins with - - or a public channel's @name")
	newsList := fs.String("news", "", "the deploy news it takes as well, joined by commas: "+strings.Join(api.DeployNews, ", "))
	noAlerts := fs.Bool("no-alerts", false, "take none of the project's alerts, the deploy news alone")
	words, err := parse(fs, args)
	if errors.Is(err, errHelp) {
		return err
	}
	if err == nil && len(words) < 2 {
		return usagef("say which project, and which kind of chat: slack, discord or telegram")
	}
	if err != nil || len(words) > 2 || slices.ContainsFunc(words, func(w string) bool { return strings.ContainsAny(w, ":/") }) ||
		looksLikeChatSecret.MatchString(*name+" "+*chatID+" "+*newsList) {
		return usagef(chatSecretNotOnTheLine)
	}
	kind := strings.ToLower(words[1])
	if !slices.Contains(api.DeployChatKinds, kind) {
		return usagef("say which kind of chat: slack, discord or telegram")
	}
	switch {
	case kind == api.DeployChatTelegram && strings.TrimSpace(*chatID) == "":
		return usagef("say the Telegram chat with --chat-id: its id - a group's begins with - - or a public channel's @name")
	case kind != api.DeployChatTelegram && *chatID != "":
		return usagef("--chat-id is for a Telegram chat: a %s channel is found by its webhook's address alone", chatKindName(kind))
	}
	news, err := chatNewsOf(*newsList)
	if err != nil {
		return err
	}
	// (the project is found before the secret is asked for, so that a word mistyped costs no pasting)
	c, project, err := a.deployProject(ctx, words[0])
	if err != nil {
		return err
	}
	ask, none := "Address of the "+chatKindName(kind)+" webhook", "no address given"
	if kind == api.DeployChatTelegram {
		ask, none = "Token of your Telegram bot", "no token given"
	}
	secret, err := a.readHidden(ask, chatSecretMost+3)
	if err != nil {
		return err
	}
	switch secret = strings.TrimSpace(secret); {
	case secret == "":
		return usagef("%s", none)
	case len(secret) > chatSecretMost:
		return usagef("a webhook's address or a bot's token is at most %d characters", chatSecretMost)
	}
	in := api.DeployChatCreate{Kind: kind, Name: *name, WebhookURL: secret}
	if kind == api.DeployChatTelegram {
		in.WebhookURL, in.BotToken, in.ChatID = "", secret, strings.TrimSpace(*chatID)
	}
	if len(news) > 0 {
		in.News = news
	}
	if *noAlerts {
		in.Alerts = api.Ptr(false)
	}
	ch, err := c.AddDeployChat(ctx, project, in)
	if err != nil {
		return err
	}
	a.say("Connected %s. Send it a test with: wm deployments chats test %s %s", chatLabel(ch), words[0], ch.ID)
	return a.printChat(ch)
}

func (a *app) chatsSet(ctx context.Context, args []string) error {
	fs := a.flags("deployments chats set", "wm deployments chats set <project> <chat> [flags]", "Change a chat a deploy project's "+
		"alerts go to, at once: its name, whether it takes the project's alerts, the deploy news it takes, or whether it is on - "+
		"turned on again, a chat that was paused takes what happens from then on. Its kind and address stay as they were "+
		"connected: take it away and connect it again to change them. Only the person who deployed the project's services can.")
	name := fs.String("name", "", "call it this; --name '' takes its name away")
	newsList := fs.String("news", "", "the deploy news it takes, joined by commas, in place of what it took; --news '' takes none")
	alerts := fs.String("alerts", "", "on or off: whether it takes the project's alerts")
	on := fs.Bool("on", false, "turn it on, or on again once it was paused")
	off := fs.Bool("off", false, "turn it off: nothing goes to it until it is turned on")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which project, and which chat"); err != nil {
		return err
	}
	var change api.DeployChatChange
	var bad error
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "name":
			change.Name = name
		case "news":
			news, err := chatNewsOf(*newsList)
			if err != nil {
				bad = err
			}
			change.News = &news
		case "alerts":
			switch strings.ToLower(strings.TrimSpace(*alerts)) {
			case "on":
				change.Alerts = api.Ptr(true)
			case "off":
				change.Alerts = api.Ptr(false)
			default:
				bad = usagef("--alerts is on or off")
			}
		}
	})
	switch {
	case bad != nil:
		return bad
	case *on && *off:
		return usagef("say --on or --off, not both")
	case *on:
		change.On = api.Ptr(true)
	case *off:
		change.On = api.Ptr(false)
	}
	if change == (api.DeployChatChange{}) {
		return usagef("say what to change: --name, --news, --alerts, --on or --off")
	}
	c, project, chat, err := a.projectChat(ctx, words)
	if err != nil {
		return err
	}
	ch, err := c.UpdateDeployChat(ctx, project, chat, change)
	if err != nil {
		return err
	}
	return a.printChat(ch)
}

func (a *app) chatsTest(ctx context.Context, args []string) error {
	fs := a.flags("deployments chats test", "wm deployments chats test <project> <chat>", "Send a short test message to a chat now, "+
		"whether it is on or off, and say whether it went and, if not, why - as the chat answered, or that it did not answer within "+
		"5 seconds; wm ends with 1 when it did not go. A failed test pauses nothing. One test a chat every 10 seconds. Only the "+
		"person who deployed the project's services can.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which project, and which chat"); err != nil {
		return err
	}
	c, project, chat, err := a.projectChat(ctx, words)
	if err != nil {
		return err
	}
	got, err := c.TestDeployChat(ctx, project, chat)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		if err := a.printJSON(got); err != nil {
			return err
		}
	case a.quiet && got.Sent:
		fmt.Fprintln(a.stdout, chat)
	case got.Sent:
		fmt.Fprintln(a.stdout, "Sent: it is in the chat now.")
	}
	if !got.Sent {
		return errors.New("not sent: " + clean(or(text(got.Why), "the chat did not take it")))
	}
	return nil
}

func (a *app) chatsRemove(ctx context.Context, args []string) error {
	fs := a.flags("deployments chats rm", "wm deployments chats rm <project> <chat>", "Stop sending a deploy project's alerts to a "+
		"chat: it is taken away with its webhook's address or its bot's token, and nothing waiting for it is sent. Only the person "+
		"who deployed the project's services can.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which project, and which chat"); err != nil {
		return err
	}
	c, project, chat, err := a.projectChat(ctx, words)
	if err != nil {
		return err
	}
	if err := c.DeleteDeployChat(ctx, project, chat); err != nil {
		return err
	}
	a.say("Took %s away: the project's alerts no longer go there.", words[1])
	return nil
}
