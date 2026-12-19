package main

import (
	"context"
	"fmt"
	"time"

	"wheelmachine/frontend/cli/api"
)

var noticeCommands = map[string]subcommand{
	"ls":   (*app).noticesList,
	"read": (*app).noticesRead,
}

// wm notices: the notices for your account - the one the key acts in - as a list, the newest first; and one marked read.
func (a *app) notices(ctx context.Context, args []string) error {
	if len(args) == 0 || len(args[0]) > 0 && args[0][0] == '-' && args[0] != "-h" && args[0] != "--help" && args[0] != "-help" {
		return a.noticesList(ctx, args)
	}
	return a.group(ctx, "notices", noticesHelp, noticeCommands, args)
}

func (a *app) noticesList(ctx context.Context, args []string) error {
	fs := a.flags("notices", "wm notices [--unread] [--limit <n>]", "Notices for your account, the newest first. In an organisation "+
		"its owners, admins and billing see all of its notices, and everyone else those about what they hold. wm notices read "+
		"<notice> marks one read.")
	unread := fs.Bool("unread", false, "only those you have not read")
	limit := fs.Int("limit", 50, "show at most this many, the newest (0: all)")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 0, 0, ""); err != nil {
		return err
	}
	if *limit < 0 {
		return usagef("--limit is 0 or more")
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	q := api.NoticeQuery{Unread: *unread, Limit: 200}
	if *limit > 0 {
		q.Limit = min(*limit, 200)
	}
	list := []api.Notice{}
	for n, err := range c.AllNotices(ctx, q) {
		if err != nil {
			return err
		}
		list = append(list, n)
		if *limit > 0 && len(list) >= *limit {
			break
		}
	}
	switch {
	case a.json:
		return a.printJSON(list)
	case a.quiet:
		for _, n := range list {
			fmt.Fprintln(a.stdout, n.ID)
		}
		return nil
	}
	now := a.now()
	t := a.table("ID", "TOLD", "WHAT", "WHEN", "READ")
	for _, n := range list {
		t.row(n.ID, age(n.ToldAt, now), n.Title, fromNow(n.At, now), yesNo(n.ReadAt != nil))
	}
	return t.flush()
}

func (a *app) noticesRead(ctx context.Context, args []string) error {
	fs := a.flags("notices read", "wm notices read <notice>", "Mark one of your notices read, for you alone: another person it is "+
		"for still sees it unread.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which notice"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	n, err := c.ReadNotice(ctx, words[0])
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(n)
	case a.quiet:
		fmt.Fprintln(a.stdout, n.ID)
		return nil
	}
	now := a.now()
	d := a.detail()
	d.line("id", n.ID)
	d.line("what", n.Title)
	d.line("text", n.Text)
	d.line("about", n.About.Object+" "+n.About.ID)
	d.line("when", when(n.At, now))
	d.line("told", when(n.ToldAt, now))
	d.line("read", whenOr(n.ReadAt, now, "-"))
	d.line("link", n.Link.Label+": "+n.Link.URL)
	return d.flush()
}

// fromNow is how far a time is from now: "in 3d" for one to come, "2h ago" for one gone by.
func fromNow(t, now time.Time) string {
	if t.After(now) {
		return "in " + until(t, now)
	}
	return age(t, now) + " ago"
}
