package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Wheelbase's databases, at /v1/databases: each by its id and name, and the sign-in e-mails each sent. They are read with a key
// of cloud:databases:read. Their other calls are many, and wm-mcp's database tools give an agent each answer as the API gives it,
// as the hosted MCP server's do: they make them with Raw, by their routes, rather than through a type of each.

// Database is one of your databases, by its id and its name.
type Database struct {
	Object string `json:"object"`
	ID     string `json:"id"`
	Name   string `json:"name"`
}

// IsDatabaseID reports whether s has the shape of a database's id: db_ and 26 lower-case letters and digits.
func IsDatabaseID(s string) bool { return hasIDShape(s, "db_") }

// Databases is one page of your databases, the newest first.
func (c *Client) Databases(ctx context.Context, p ListParams) (*Page[Database], error) {
	v := url.Values{}
	if p.Limit > 0 {
		v.Set("limit", strconv.Itoa(p.Limit))
	}
	if p.After != "" {
		v.Set("after", p.After)
	}
	var page Page[Database]
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/databases", query: v, timeout: callTimeout}, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

// AllDatabases walks your databases, the newest first, asking for each page only when the one before it is used up.
func (c *Client) AllDatabases(ctx context.Context, p ListParams) iter.Seq2[Database, error] {
	return all(p.After, func(after string) (*Page[Database], error) {
		q := p
		q.After = after
		return c.Databases(ctx, q)
	})
}

// FindDatabase gives the id of the database named by idOrName: an id as it is, else the one database of that name, looked for on
// every page of the account's databases.
func (c *Client) FindDatabase(ctx context.Context, idOrName string) (string, error) {
	if IsDatabaseID(idOrName) {
		return idOrName, nil
	}
	return find("database", idOrName, func(yield func(string, string) bool) error {
		for d, err := range c.AllDatabases(ctx, ListParams{Limit: 200}) {
			if err != nil {
				return err
			}
			if !yield(d.ID, d.Name) {
				return nil
			}
		}
		return nil
	})
}

// The most of an answer Raw reads: more than any of the API's JSON answers holds.
const rawMost = 128 << 20

// Raw makes a call by its route - a path whose parts are escaped as url.PathEscape escapes them, the query, and a body sent as
// JSON when it is not nil - and gives the JSON the API answered as it came: its keys in their order, its characters as they are.
// Any answer of 2xx is one: a step held for a person's OK answers 202 with its request, and nothing (204) is an empty answer. A
// refusal is an *Error, as for every other call.
func (c *Client) Raw(ctx context.Context, method, path string, query url.Values, body any) (json.RawMessage, error) {
	raw, _, err := c.RawWithHeader(ctx, method, path, query, body)
	return raw, err
}

// RawWithHeader is Raw, with the answer's header too: a route that says in its header what it did - the snapshot a queue's drop
// took first, in Wheelmachine-Snapshot - is read whole.
func (c *Client) RawWithHeader(ctx context.Context, method, path string, query url.Values, body any) (json.RawMessage, http.Header, error) {
	res, err := c.do(ctx, call{method: method, path: path, query: query, in: body, timeout: callTimeout})
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, rawMost+1))
	if err != nil {
		return nil, nil, fmt.Errorf("the API's answer could not be read (request %s): %w", res.Header.Get("X-Request-Id"), err)
	}
	if len(raw) > rawMost {
		return nil, nil, fmt.Errorf("the API's answer could not be read (request %s): it is longer than %d MiB", res.Header.Get("X-Request-Id"), rawMost>>20)
	}
	return raw, res.Header, nil
}

// DatabaseSignInEmail is a sign-in e-mail a database sent, and what became of it - never its link or its code. State is
// sending, sent, delivered, bounced, complained, failed, refused, held_back or not_sent.
type DatabaseSignInEmail struct {
	ID    int64     `json:"id"` // its place in the log: passed as Before, the e-mails sent before it
	At    time.Time `json:"at"`
	To    string    `json:"to"`
	Kind  string    `json:"kind"` // signup, invite, magic_link, password_reset, email_change, reauthentication, or a notice
	State string    `json:"state"`
	// why it was refused, held back or not sent, or what the receiving server said; nil where there is nothing to say
	Reason *string `json:"reason"`
	// the mail service's id for it, once it took it
	ServiceID *string `json:"service_id"`
}

// DatabaseSignInEmailPage is a page of a database's sign-in e-mails, the newest first. NextBefore, passed as Before, gives
// the page after; nil on the last. Where DeliveryFollowed is false, what becomes of an e-mail after it is sent is not
// followed: a sent one stays sent.
type DatabaseSignInEmailPage struct {
	Object           string                `json:"object"`
	Database         string                `json:"database"`
	DeliveryFollowed bool                  `json:"delivery_followed"`
	Data             []DatabaseSignInEmail `json:"data"`
	NextBefore       *int64                `json:"next_before"`
}

// SignInEmailQuery narrows a database's sign-in e-mails. Every field may be left out.
type SignInEmailQuery struct {
	To     string // one address's, however it is written
	Limit  int    // 1 to 500; 0: the API's 50
	Before int64  // a page's NextBefore, for the page after
}

// DatabaseSignInEmails is one page of the sign-in e-mails the database sent, the newest first.
func (c *Client) DatabaseSignInEmails(ctx context.Context, database string, q SignInEmailQuery) (*DatabaseSignInEmailPage, error) {
	v := url.Values{}
	if q.To != "" {
		v.Set("to", q.To)
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.Before > 0 {
		v.Set("before", strconv.FormatInt(q.Before, 10))
	}
	var page DatabaseSignInEmailPage
	err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/databases/" + url.PathEscape(database) + "/signin/emails", query: v,
		timeout: callTimeout}, &page)
	if err != nil {
		return nil, err
	}
	return &page, nil
}
