package api

import (
	"context"
	"net/http"
	"time"
)

// A deploy project's chats: the Slack and Discord channels and the Telegram chats its alerts go to, at most 10 - a channel by
// the address of an incoming webhook made in it, a Telegram chat by its person's own bot's token and the chat's id - each with
// the deploy news picked for it. The address or the token is kept as a secret and never shown again but for its last four
// characters (Ends).

// The kinds of chat.
const (
	DeployChatSlack    = "slack"
	DeployChatDiscord  = "discord"
	DeployChatTelegram = "telegram"
)

// DeployChatKinds is every kind of chat, in the API's order.
var DeployChatKinds = []string{DeployChatSlack, DeployChatDiscord, DeployChatTelegram}

// The deploy news a chat may take, whatever the alerts' switches say.
const (
	DeployNewsLive       = "deploy_live"  // a deploy went live
	DeployNewsFails      = "deploy_fails" // a deploy failed
	DeployNewsRolledBack = "rolled_back"  // a service rolled back by itself
	DeployNewsJobFails   = "job_fails"    // a scheduled job's run failed
)

// DeployNews is every deploy news a chat may take, in the API's order.
var DeployNews = []string{DeployNewsLive, DeployNewsFails, DeployNewsRolledBack, DeployNewsJobFails}

// The states a chat is in.
const (
	DeployChatOn     = "on"
	DeployChatOff    = "off"
	DeployChatPaused = "paused" // on, and stopped after 5 failed tries in a row: turned on again, it goes on
)

// DeployChat is a chat a deploy project's alerts go to.
type DeployChat struct {
	Object string `json:"object"`
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Name   string `json:"name"` // what its person calls it, if anything
	// the last 4 characters of its webhook's address or its bot's token, which is never shown again
	Ends string `json:"ends"`
	// a Telegram chat's id or @name; nil for Slack and Discord
	ChatID *string `json:"chat_id"`
	// whether it takes the project's alerts, as their switches say; and the deploy news it takes, whatever they say
	Alerts bool     `json:"alerts"`
	News   []string `json:"news"`
	On     bool     `json:"on"`
	State  string   `json:"state"`
	// when it was paused; why its last try failed, or why it is paused, in plain words
	PausedAt   *time.Time `json:"paused_at"`
	Why        *string    `json:"why"`
	LastSentAt *time.Time `json:"last_sent_at"`
	AddedBy    string     `json:"added_by"` // who connected it, by id
	CreatedAt  time.Time  `json:"created_at"`
}

// DeployChatCreate is what a chat is connected with: Slack and Discord by WebhookURL alone, the address of a webhook made in
// the channel as Slack or Discord shows it; Telegram by BotToken, the bot's token as @BotFather gives it, and ChatID, the
// chat's id (a group's begins with -) or a channel's @name. Alerts is true when left out; News none.
type DeployChatCreate struct {
	Kind       string   `json:"kind"`
	Name       string   `json:"name,omitempty"`
	WebhookURL string   `json:"webhook_url,omitempty"`
	BotToken   string   `json:"bot_token,omitempty"`
	ChatID     string   `json:"chat_id,omitempty"`
	Alerts     *bool    `json:"alerts,omitempty"`
	News       []string `json:"news,omitempty"`
}

// DeployChatChange is what UpdateDeployChat changes: what is left nil stays as it is. News given empty takes no deploy news;
// On true turns a paused chat on again.
type DeployChatChange struct {
	Name   *string   `json:"name,omitempty"`
	Alerts *bool     `json:"alerts,omitempty"`
	News   *[]string `json:"news,omitempty"`
	On     *bool     `json:"on,omitempty"`
}

// DeployChatTest is what came of a test sent to a chat: whether it went, and why not, in plain words.
type DeployChatTest struct {
	Object string  `json:"object"`
	Sent   bool    `json:"sent"`
	Why    *string `json:"why"`
}

func deployChatsPath(project string) (string, error) {
	id, err := segment("deploy project", project)
	if err != nil {
		return "", err
	}
	return "/v1/deploy/projects/" + id + "/chats", nil
}

func deployChatPath(project, chat string) (string, error) {
	base, err := deployChatsPath(project)
	if err != nil {
		return "", err
	}
	id, err := segment("chat", chat)
	if err != nil {
		return "", err
	}
	return base + "/" + id, nil
}

// ListDeployChats gives the chats a deploy project's alerts go to, the first connected first. Whoever sees the project sees
// them.
func (c *Client) ListDeployChats(ctx context.Context, project string) ([]DeployChat, error) {
	path, err := deployChatsPath(project)
	if err != nil {
		return nil, err
	}
	var out Page[DeployChat]
	if err := c.decode(ctx, call{method: http.MethodGet, path: path, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// AddDeployChat sends a deploy project's alerts to a chat as well. Only the person who deployed its services can, as for its
// alerts. Nothing is sent to it until something happens, or a test is asked (TestDeployChat). The call is sent once: one that
// may have reached the API is not sent again, so that a chat is never connected twice. An agent's call is refused while its
// person's rules make agents ask first: a call that waits for approval never keeps a secret.
func (c *Client) AddDeployChat(ctx context.Context, project string, chat DeployChatCreate) (*DeployChat, error) {
	path, err := deployChatsPath(project)
	if err != nil {
		return nil, err
	}
	var out DeployChat
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: path, in: chat, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateDeployChat changes a chat's name, what it takes, or whether it is on. Its kind and address stay as they were connected:
// take it away and connect it again to change them. A call an agent's rules make wait for approval is a *WaitingForApproval,
// as for every write of Deploy's, here and below.
func (c *Client) UpdateDeployChat(ctx context.Context, project, chat string, change DeployChatChange) (*DeployChat, error) {
	path, err := deployChatPath(project, chat)
	if err != nil {
		return nil, err
	}
	var out DeployChat
	if err := c.decodeHeld(ctx, call{method: http.MethodPatch, path: path, in: change, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteDeployChat stops sending a deploy project's alerts to a chat: it is taken away with its address or token, and nothing
// waiting for it is sent.
func (c *Client) DeleteDeployChat(ctx context.Context, project, chat string) error {
	path, err := deployChatPath(project, chat)
	if err != nil {
		return err
	}
	return c.decodeHeld(ctx, call{method: http.MethodDelete, path: path, timeout: callTimeout}, nil)
}

// TestDeployChat sends a short test message to a chat now, whether it is on or off, and says whether it went and, if not, why.
// A failed test pauses nothing. One test a chat every 10 seconds: one asked sooner waits as the API says, when the retry
// policy waits that long, else is a 429.
func (c *Client) TestDeployChat(ctx context.Context, project, chat string) (*DeployChatTest, error) {
	path, err := deployChatPath(project, chat)
	if err != nil {
		return nil, err
	}
	var out DeployChatTest
	if err := c.decodeHeld(ctx, call{method: http.MethodPost, path: path + "/test", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// IsDeployChatID says whether a word has the shape of a chat's id.
func IsDeployChatID(s string) bool { return hasIDShape(s, "dch_") }

// FindDeployChat gives the id of the chat of a deploy project named by idOrName: an id as it is, else the one chat of the
// project with that name.
func (c *Client) FindDeployChat(ctx context.Context, project, idOrName string) (string, error) {
	if IsDeployChatID(idOrName) {
		return idOrName, nil
	}
	return find("chat", idOrName, func(yield func(string, string) bool) error {
		chats, err := c.ListDeployChats(ctx, project)
		if err != nil {
			return err
		}
		for _, ch := range chats {
			if !yield(ch.ID, ch.Name) {
				return nil
			}
		}
		return nil
	})
}
