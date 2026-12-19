package main

import (
	"context"
	"slices"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// A deploy project's chats, one tool for the five things done with them. The hosted server's is its own copy of this, in the
// same words (tools.json). A webhook's address or a bot's token is given to add alone, sent in that one call, and never in what
// the tool answers or says of what it was given.

// connects, changes and takes away where alerts go, and sends a message there
var changesChats = annotations{DestructiveHint: true, OpenWorldHint: true}

func chatTool() tool {
	return define("deployment_chats", "A deploy project's chats",
		"The Slack and Discord channels and Telegram chats a deploy project's alerts go to, as well as by e-mail: list them (action "+
			"list), connect one (add), change one (change), take one away (remove), or send one a test message now (test). A Slack or "+
			"Discord channel is connected by the address of an incoming webhook made in it (webhook_url); a Telegram chat by the "+
			"token of your person's own bot (bot_token) and the chat's id (chat_id). The address or token is kept as a secret and never "+
			"shown again: ends is its last 4 characters. A chat takes the project's alerts as their switches say (alerts), and the "+
			"deploy news picked for it (news). A test answers whether it went and, if not, why; one test a chat every 10 seconds. "+
			"After 5 failed tries in a row a chat is paused: put it right, then change it with on true. Only the person who deployed "+
			"the project's services can add, change, remove or test one. An agent may add one only while its person's prod rule is "+
			"Alone: under Ask me it is refused, as a call that waits for an OK never keeps a secret. A project has at most 10.",
		object([]string{"deploy_project"},
			`"deploy_project":{"type":"string","minLength":1,"description":"The deploy project: its id (dpj_...) or its name, or a deployment of it by its id or name."}`,
			`"action":{"type":"string","enum":["list","add","change","remove","test"],"default":"list","description":"What to do."}`,
			`"chat":{"type":"string","minLength":1,"description":"With change, remove or test: the chat, by its id (dch_...) or its name."}`,
			`"kind":{"type":"string","enum":["slack","discord","telegram"],"description":"With add: where it is."}`,
			`"name":{"type":"string","maxLength":80,"description":"With add or change: what to call it, such as #ops."}`,
			`"webhook_url":{"type":"string","minLength":1,"maxLength":300,"description":"With add, for Slack or Discord: the address of an incoming webhook made in the channel, as Slack or Discord shows it - https://hooks.slack.com/services/... or https://discord.com/api/webhooks/... Kept as a secret, and never shown again."}`,
			`"bot_token":{"type":"string","minLength":1,"description":"With add, for Telegram: the bot's token, as @BotFather gives it. Kept as a secret, and never shown again."}`,
			`"chat_id":{"type":"string","minLength":1,"description":"With add, for Telegram: the chat's id - a group's begins with - - or a public channel's @name."}`,
			`"alerts":{"type":"boolean","description":"With add or change: whether it takes the project's alerts, as their switches say; true when added unless said."}`,
			`"news":{"type":"array","items":{"type":"string","enum":["deploy_live","deploy_fails","rolled_back","job_fails"]},"uniqueItems":true,"description":"With add or change: the deploy news it takes, whatever the alerts' switches say - a deploy went live, a deploy failed, a service rolled back by itself, a scheduled job's run failed; with change, in place of what it took."}`,
			`"on":{"type":"boolean","description":"With change: on, or on again once it was paused; or off, and nothing goes to it."}`),
		changesChats, deploymentChats)
}

type chatArgs struct {
	DeployProject string    `json:"deploy_project"`
	Action        string    `json:"action"`
	Chat          string    `json:"chat"`
	Kind          string    `json:"kind"`
	Name          *string   `json:"name"`
	WebhookURL    string    `json:"webhook_url"`
	BotToken      string    `json:"bot_token"`
	ChatID        string    `json:"chat_id"`
	Alerts        *bool     `json:"alerts"`
	News          *[]string `json:"news"`
	On            *bool     `json:"on"`
}

// What each kind of chat is called.
var chatKinds = map[string]string{api.DeployChatSlack: "Slack", api.DeployChatDiscord: "Discord", api.DeployChatTelegram: "Telegram"}

// (what it says of what it was given names arguments alone, never a value: a webhook's address or a bot's token may be one)
func (a *chatArgs) check() error {
	if strings.TrimSpace(a.DeployProject) == "" {
		return inputf("say which deploy project: its id (dpj_...) or its name")
	}
	secret := a.WebhookURL != "" || a.BotToken != ""
	changes := a.Name != nil || a.Alerts != nil || a.News != nil || a.On != nil
	switch a.Action {
	case "", "list":
		if a.Chat != "" || a.Kind != "" || secret || a.ChatID != "" || changes {
			return inputf("list takes deploy_project alone")
		}
	case "add":
		name, known := chatKinds[a.Kind]
		switch {
		case !known:
			return inputf("kind is slack, discord or telegram")
		case a.Chat != "":
			return inputf("add connects a new chat: chat is for change, remove and test")
		case a.On != nil:
			return inputf("a chat is on as it is connected: turn it off with action change")
		case a.Kind == api.DeployChatTelegram && (a.BotToken == "" || a.ChatID == "" || a.WebhookURL != ""):
			return inputf("a Telegram chat takes bot_token and chat_id, with no webhook_url")
		case a.Kind != api.DeployChatTelegram && (a.WebhookURL == "" || a.BotToken != "" || a.ChatID != ""):
			return inputf("a %s chat takes webhook_url alone, with no bot_token or chat_id", name)
		}
	case "change":
		switch {
		case strings.TrimSpace(a.Chat) == "":
			return inputf("say which chat to change: its id (dch_...) or its name")
		case a.Kind != "" || secret || a.ChatID != "":
			return inputf("a chat's kind and address stay as they were connected: remove it and add it again")
		case !changes:
			return inputf("say what to change: name, alerts, news or on")
		}
	case "remove", "test":
		switch {
		case strings.TrimSpace(a.Chat) == "":
			return inputf("say which chat to %s: its id (dch_...) or its name", a.Action)
		case a.Kind != "" || secret || a.ChatID != "" || changes:
			return inputf("%s takes deploy_project and chat alone", a.Action)
		}
	default:
		return inputf("action is list, add, change, remove or test")
	}
	if a.News != nil {
		for i, n := range *a.News {
			if !slices.Contains(api.DeployNews, n) || slices.Contains((*a.News)[:i], n) {
				return inputf("news holds deploy_live, deploy_fails, rolled_back or job_fails, each once")
			}
		}
	}
	return nil
}

func deploymentChats(ctx context.Context, c *api.Client, a *chatArgs) (any, error) {
	project, err := deployProjectNamed(ctx, c, a.DeployProject)
	if err != nil {
		return nil, err
	}
	var chat string
	if a.Action != "add" && a.Chat != "" {
		if chat, err = c.FindDeployChat(ctx, project, strings.TrimSpace(a.Chat)); err != nil {
			return nil, err
		}
	}
	switch a.Action {
	case "add":
		in := api.DeployChatCreate{Kind: a.Kind, WebhookURL: a.WebhookURL, BotToken: a.BotToken, ChatID: a.ChatID, Alerts: a.Alerts}
		if a.Name != nil {
			in.Name = *a.Name
		}
		if a.News != nil {
			in.News = *a.News
		}
		return c.AddDeployChat(ctx, project, in)
	case "change":
		return c.UpdateDeployChat(ctx, project, chat, api.DeployChatChange{Name: a.Name, Alerts: a.Alerts, News: a.News, On: a.On})
	case "remove":
		if err := c.DeleteDeployChat(ctx, project, chat); err != nil {
			return nil, err
		}
		return map[string]any{"deploy_project": project, "chat": chat, "removed": true}, nil
	case "test":
		return c.TestDeployChat(ctx, project, chat)
	}
	list, err := c.ListDeployChats(ctx, project)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []api.DeployChat{}
	}
	return api.Page[api.DeployChat]{Object: "list", Data: list}, nil
}
