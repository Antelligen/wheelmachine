package api

import (
	"context"
	"iter"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// The notices for your account - the one the key acts in - each with what to do and where. Yours are those about what
// you hold there and, for its owners, admins and billing, all of the account's; in your own account, all of them. They are read with a key of
// cloud:machines:read or more.

// Notice is one notice: what it says, what it is about, when that happens and when it was told, and whether you read it.
type Notice struct {
	Object string      `json:"object"`
	ID     string      `json:"id"`
	Kind   string      `json:"kind"` // what kind of notice it is; more kinds may come
	About  NoticeAbout `json:"about"`
	Title  string      `json:"title"`   // a few words
	Text   string      `json:"text"`    // what happens, when, and what to do
	Link   NoticeLink  `json:"link"`    // where to do it, on the dashboard
	At     time.Time   `json:"at"`      // when what it is about happens
	ToldAt time.Time   `json:"told_at"` // when it was told
	// when you first marked it read; nil while it is unread
	ReadAt *time.Time `json:"read_at"`
}

// NoticeAbout is what a notice is about: its kind of thing (deployment, for the kinds there are now) and its id.
type NoticeAbout struct {
	Object string `json:"object"`
	ID     string `json:"id"`
}

// NoticeLink is where to see to what a notice says: its label and its address.
type NoticeLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// NoticeQuery narrows your notices. Every field may be left out.
type NoticeQuery struct {
	Unread bool   // those you have not read alone
	Limit  int    // notices a page, 1 to 200; 0: the API's 50
	After  string // where a page begins: the Next of the page before
}

// Notices is one page of your notices, the newest first.
func (c *Client) Notices(ctx context.Context, q NoticeQuery) (*Page[Notice], error) {
	v := url.Values{}
	if q.Unread {
		v.Set("unread", "true")
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.After != "" {
		v.Set("after", q.After)
	}
	var page Page[Notice]
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/notices", query: v, timeout: callTimeout}, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

// AllNotices walks your notices the query asks for, the newest first, asking for each page only when the one before it
// is used up. Stop early by breaking out of the loop.
func (c *Client) AllNotices(ctx context.Context, q NoticeQuery) iter.Seq2[Notice, error] {
	return all(q.After, func(after string) (*Page[Notice], error) {
		p := q
		p.After = after
		return c.Notices(ctx, p)
	})
}

// ReadNotice marks one of your notices read, for you alone - another person it is for still sees it unread - and gives
// it back with ReadAt set. Marking it again keeps the time you first did, so a call that lost its connection is sent
// again. One that is not yours is not found (CodeNotFound), whether it is there or not.
func (c *Client) ReadNotice(ctx context.Context, notice string) (*Notice, error) {
	id, err := segment("notice", notice)
	if err != nil {
		return nil, err
	}
	var out Notice
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/notices/" + id + "/read", replay: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
