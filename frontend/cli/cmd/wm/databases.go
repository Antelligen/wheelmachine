package main

import (
	"context"
	"flag"
	"fmt"
	"strconv"

	"wheelmachine/frontend/cli/api"
)

// wm databases: Wheelbase's databases, as far as wm reads them - for now, the sign-in e-mails a database sent. Not in wm -h
// until Wheelbase opens to everyone: until then the API answers not_open to a key whose account it is not open to.

const databasesHelp = `Usage: wm databases <command> [arguments] [flags]

  signin                      a database's sign-in: the e-mails it sent, and what became of each (wm databases signin -h)

A database is named by its id (db_...) or its name.
Run wm databases <command> -h for a command's flags.
`

const databasesSignInHelp = `Usage: wm databases signin <command> [arguments] [flags]

  emails <database>           the sign-in e-mails it sent, newest first: when, to whom (masked), the kind and what became
                              of each; --to for one address's, --limit and --before for a page at a time

A database is named by its id (db_...) or its name.
`

var databaseCommands = map[string]subcommand{
	"signin": (*app).databasesSignIn,
}

var databaseSignInCommands = map[string]subcommand{
	"emails": (*app).databasesSignInEmails,
}

func (a *app) databasesSignIn(ctx context.Context, args []string) error {
	return a.group(ctx, "databases signin", databasesSignInHelp, databaseSignInCommands, args)
}

func (a *app) databasesSignInEmails(ctx context.Context, args []string) error {
	fs := a.flags("databases signin emails", "wm databases signin emails <database> [--to <address>] [--limit <n>] [--before <id>]",
		"The sign-in e-mails a database sent - to confirm a sign-up, a sign-in link, a password reset, an invite, an e-mail change, a "+
			"code - the newest first: when, to whom, the kind and what became of each, never the link or the code. Kept 30 days. "+
			"Use it when someone says an e-mail did not arrive.")
	to := fs.String("to", "", "only the e-mails to this address, however it is written")
	limit := fs.Int("limit", 50, "show at most this many, 1 to 500")
	before := fs.Int64("before", 0, "only those sent before this one: the id the page before said to pass")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which database: its id or its name"); err != nil {
		return err
	}
	if *limit < 1 || *limit > 500 {
		return usagef("--limit is 1 to 500")
	}
	if *before < 0 {
		return usagef("--before is an e-mail's id, as the page before gives it")
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	id, err := c.FindDatabase(ctx, words[0])
	if err != nil {
		return err
	}
	q := api.SignInEmailQuery{To: *to, Before: *before}
	// (the API's own page unless --limit is given: the same 50)
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "limit" {
			q.Limit = *limit
		}
	})
	page, err := c.DatabaseSignInEmails(ctx, id, q)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(page)
	case a.quiet:
		for _, e := range page.Data {
			fmt.Fprintln(a.stdout, e.ID)
		}
	default:
		now := a.now()
		t := a.table("ID", "SENT", "TO", "KIND", "STATE", "WHY")
		for _, e := range page.Data {
			why := ""
			if e.Reason != nil {
				why = *e.Reason
			}
			t.row(strconv.FormatInt(e.ID, 10), fromNow(e.At, now), e.To, e.Kind, e.State, why)
		}
		if err := t.flush(); err != nil {
			return err
		}
		if !page.DeliveryFollowed {
			fmt.Fprintln(a.stderr, "wm: what becomes of an e-mail after it is sent is not followed yet: a sent one stays sent")
		}
	}
	if page.NextBefore != nil && !a.json {
		fmt.Fprintf(a.stderr, "wm: older ones: wm databases signin emails %s --before %d\n", words[0], *page.NextBefore)
	}
	return nil
}
