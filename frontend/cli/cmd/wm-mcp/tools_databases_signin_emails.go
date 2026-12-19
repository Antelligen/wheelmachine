package main

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

// A database's log of sign-in e-mails, as the hosted server's tool of it: an agent reads which e-mails a database's sign-in sent,
// to whom and what became of each, to answer "the e-mail never came". It only reads, so it needs no OK.

// The tool of a database's sign-in e-mails, as the hosted server lists it.
func databaseSigninEmailsTools() []tool {
	return []tool{
		define("list_signin_emails", "List a database's sign-in e-mails",
			"The e-mails a database's sign-in sent - confirm a sign-up, sign-in links, password resets, invites, e-mail "+
				"changes, codes - the newest first: when, to whom, their kind and what became of each: sending, sent, delivered, "+
				"bounced, complained, failed, refused (with the mail service's reason), held_back (past 100 an hour) or not_sent (with "+
				"why). Never the link or the code. Each address comes masked (a***@***.com),"+
				" as the app's people's addresses are its person's to read; to finds one address's e-mails all the same."+
				" Kept 30 days. Use it when someone says an e-mail did not arrive.",
			object([]string{"database"},
				pDatabase,
				`"to":{"type":"string","maxLength":254,"description":"Only the e-mails to this address."}`,
				`"limit":{"type":"integer","minimum":1,"maximum":500,"default":50,"description":"How many, the newest first."}`,
				`"before":{"type":"integer","minimum":1,"description":"next_before of the page before, for older e-mails."}`),
			reads, onDatabases(dbListSignInEmails)),
	}
}

type dbSignInEmailsArgs struct {
	Database string `json:"database"`
	To       string `json:"to"`
	Limit    int    `json:"limit"`
	Before   int64  `json:"before"`
}

func (x *dbSignInEmailsArgs) check() error {
	if strings.TrimSpace(x.Database) == "" {
		return inputf("say which database: its id (db_...) or its name")
	}
	return nil
}

func dbListSignInEmails(ctx context.Context, a *dbAPI, x *dbSignInEmailsArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if x.To != "" {
		q.Set("to", x.To)
	}
	if x.Limit > 0 {
		q.Set("limit", strconv.Itoa(x.Limit))
	}
	if x.Before > 0 {
		q.Set("before", strconv.FormatInt(x.Before, 10))
	}
	raw, err := a.get(ctx, path+"/signin/emails", q)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
