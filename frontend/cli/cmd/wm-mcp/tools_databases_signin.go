package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// A database's sign-in settings, as the hosted server's tools of them: whether its sign-in has each address confirmed by e-mail,
// where it sends people back to (its Site URL and the other addresses an app may name), and its single sign-on. An agent reads them (get_database_signin) and asks to change them (set_database_signin,
// set_database_sso): what the app's users go through to sign in is the person's, so the routes of the public API hold a change to
// the database's rule signin - by default for the person's OK - and a held one is answered with where it waits, never approved
// here.

// The tools of a database's sign-in settings, as the hosted server lists them.
func databaseSigninTools() []tool {
	return []tool{
		define("get_database_signin", "Get a database's sign-in settings",
			"Whether a database confirms e-mail addresses (confirm_email): where on, a sign-up is confirmed by the link in an e-mail it is "+
				"sent, and where off, at once. And whether e-mail can be sent just now (can_send_email). Where it sends people back to "+
				"after an e-mail's link or a provider's sign-in: its Site URL (site_url, null where none is set; and site_url_in_effect, the "+
				"one it goes by: the one set, else the address of your person's one app on Deploy that uses the database, where one "+
				"alone does, else the database's own address) and the other addresses "+
				"an app may name as redirectTo or emailRedirectTo (allowed_return_addresses); and, apart, the addresses of your "+
				"person's apps on Deploy that use the database, each with every page under it, let in by themselves "+
				"(automatic_return_addresses) unless allow_deployments is off. Whether its users may add codes from an authenticator app "+
				"(two_factor), and sign in by a code or a link sent by e-mail (email_links). Each provider it signs in by (ways: on or "+
				"off, its client id, whether its secret is set - never the secret), text messages (phone), and the address each provider "+
				"sends people back to (callback_url). And its single sign-on (sso): on or "+
				"off, its providers with their domains, and the two addresses a company's administrator gives their identity provider "+
				"(sp_metadata_url and acs_url).",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbGetDatabaseSignin)),
		define("set_database_signin", "Set a database's sign-in settings",
			"Turn confirming e-mail addresses on or off, codes from an authenticator app after the password (two_factor), and codes "+
				"and links by e-mail to sign in with (email_links); and set where sign-in sends people back to: the Site URL, and the other "+
				"addresses an app may name as redirectTo or emailRedirectTo - one it names that is neither is refused, with words that "+
				"say so. Your person's apps on Deploy that use the database are let in by themselves, without being listed; "+
				"allow_deployments turns that off or on. Give one or more; what is left out stays as it is. two_factor and email_links are "+
				"set while the database runs, and e-mail is turned on only while it can be sent (can_send_email). Your person's rules for the database decide "+
				"(get_database_agent_rules): by default it waits for their OK - the answer is a request, state waiting, with a link to "+
				"show them - and is done once they approve; wait for that with database_request.",
			// (raw, as the hosted schema is: it asks for one change at least, with minProperties, which object does not write)
			json.RawMessage(`{"type":"object","properties":{`+pDatabase+`,"confirm_email":{"type":"boolean","description":"On or off."},`+
				`"two_factor":{"type":"boolean","description":"Whether its users may add codes from an authenticator app, asked after the password: on or off."},`+
				`"email_links":{"type":"boolean","description":"Whether its users may sign in by a code or a link sent by e-mail: on or off."},`+
				`"site_url":{"type":"string","maxLength":1024,"description":`+dbQuoted(dbSignInSiteWords)+`},`+
				`"allowed_return_addresses":{"type":"array","maxItems":100,"items":{"type":"string","minLength":1,"maxLength":1024},"description":`+dbQuoted(dbSignInReturnsWords)+`},`+
				`"allow_deployments":{"type":"boolean","description":"Whether your person's apps on Deploy that use the database are let in by themselves: on unless turned off."}},`+
				`"required":["database"],"minProperties":2,"additionalProperties":false}`),
			makes, onDatabases(dbSetDatabaseSignin)),
		define("set_database_sso", "Set single sign-on for a database's users",
			"Let a company's people sign in to the app through their own identity provider, by SAML (Okta, Microsoft Entra, Google Workspace "+
				"and the rest): on or off, and its providers - each with metadata_url, the https:// address of its SAML metadata, or "+
				"metadata_xml, the document, and the e-mail domains whose people it signs in. Providers left out keep those set. Your person's "+
				"rules for the database decide (get_database_agent_rules): by default it waits for their OK - the answer is a request, state "+
				"waiting, with a link to show them; wait for it with database_request. The app then signs a person in with "+
				"signInWithSSO({domain}).",
			object([]string{"database", "on"},
				pDatabase,
				`"on":{"type":"boolean","description":"On or off."}`,
				`"providers":{"type":"array","maxItems":20,"items":{"type":"object","properties":{"metadata_url":{"type":"string","description":"The https:// address of its SAML metadata."},"metadata_xml":{"type":"string","description":"Its SAML metadata document itself."},"domains":{"type":"array","minItems":1,"maxItems":50,"items":{"type":"string"},"description":"The e-mail domains whose people it signs in."}},"required":["domains"],"additionalProperties":false}}`),
			makes, onDatabases(dbSetDatabaseSSO)),
	}
}

func dbGetDatabaseSignin(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/signin", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// What set_database_signin's schema says of the Site URL and of the other addresses, word for word the hosted server's.
const (
	dbSignInSiteWords = `Where sign-in sends a person back to when the app names no address: one https:// address, as in ` +
		`https://app.example.com, or http://localhost or http://127.0.0.1 at any port. No pattern. "" for none: then your person's ` +
		`one app on Deploy that uses the database, where one alone does, else the database's own address.`
	dbSignInReturnsWords = `The other addresses an app may name, the whole list - it takes the place of the one set; [] for none. ` +
		`Each an https:// address, or http://localhost or http://127.0.0.1 at any port, and it may be a pattern: * for any run of ` +
		`characters but a dot or a slash, ** for any run at all, ? for one character but a dot or a slash. An address must match ` +
		`as a whole but its # part, so end it with /** to take any page: https://app.example.com/**, https://*.example.com/**, ` +
		`http://localhost:*/**. No pattern may match any site: no ** in a site's name, no * or ? in its last two parts. 100 at most.`
)

type dbSetSignInArgs struct {
	Database               string    `json:"database"`
	ConfirmEmail           *bool     `json:"confirm_email"`
	TwoFactor              *bool     `json:"two_factor"`
	EmailLinks             *bool     `json:"email_links"`
	SiteURL                *string   `json:"site_url"`
	AllowedReturnAddresses *[]string `json:"allowed_return_addresses"`
	AllowDeployments       *bool     `json:"allow_deployments"`
}

func (x *dbSetSignInArgs) check() error {
	if strings.TrimSpace(x.Database) == "" || x.ConfirmEmail == nil && x.TwoFactor == nil && x.EmailLinks == nil && x.SiteURL == nil &&
		x.AllowedReturnAddresses == nil && x.AllowDeployments == nil {
		return inputf("say which database, and what changes: confirm_email, two_factor, email_links or allow_deployments (true or false), site_url or allowed_return_addresses")
	}
	return nil
}

// Only what was given is sent, so that what is left out stays as it is; a list goes whole, an empty one among them.
func dbSetDatabaseSignin(ctx context.Context, a *dbAPI, x *dbSetSignInArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	if x.ConfirmEmail != nil {
		body["confirm_email"] = *x.ConfirmEmail
	}
	if x.TwoFactor != nil {
		body["two_factor"] = *x.TwoFactor
	}
	if x.EmailLinks != nil {
		body["email_links"] = *x.EmailLinks
	}
	if x.SiteURL != nil {
		body["site_url"] = *x.SiteURL
	}
	if x.AllowedReturnAddresses != nil {
		body["allowed_return_addresses"] = append([]string{}, *x.AllowedReturnAddresses...)
	}
	if x.AllowDeployments != nil {
		body["allow_deployments"] = *x.AllowDeployments
	}
	raw, err := a.send(ctx, http.MethodPut, path+"/signin", nil, body)
	if err != nil {
		return nil, err
	}
	if held, ok := a.databaseHeldAnswer(ctx, raw); ok {
		return held, nil
	}
	return dbPlain(raw, false)
}

type dbSetSSOArgs struct {
	Database  string            `json:"database"`
	On        *bool             `json:"on"`
	Providers *[]map[string]any `json:"providers"`
}

func (x *dbSetSSOArgs) check() error {
	if strings.TrimSpace(x.Database) == "" || x.On == nil {
		return inputf("say which database, and on: true or false")
	}
	return nil
}

// Providers left out are not sent, so that those set are kept; given, they go as they came, an empty list among them, for the
// route to check.
func dbSetDatabaseSSO(ctx context.Context, a *dbAPI, x *dbSetSSOArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"on": *x.On}
	if x.Providers != nil {
		body["providers"] = *x.Providers
	}
	raw, err := a.send(ctx, http.MethodPut, path+"/signin/sso", nil, body)
	if err != nil {
		return nil, err
	}
	if held, ok := a.databaseHeldAnswer(ctx, raw); ok {
		return held, nil
	}
	return dbPlain(raw, false)
}
