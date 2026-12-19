package main

import (
	"strings"
	"testing"
)

// A database's sign-in settings through wm-mcp (tools_databases_signin.go), against the stand-in API: read as they are, and changed
// through the routes' own rules - a change its person's rules hold for their OK is answered with the request and where it waits for
// them, and nothing approves it here: the only calls made are the change's own and who the key is.
func TestDatabaseToolsSignin(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	held := func(tool, id string) (request, answer string) {
		request = `{"object":"request","id":"` + id + `","kind":"database","state":"waiting","database":"` + shop + `","call":{"tool":"` + tool + `"}}`
		note := "Waiting for your person's OK: nothing is done yet. Their rules for this database make agents ask first for this. Show them this " +
			"link, where request " + id + " waits for them to approve or decline it with one press: " +
			"https://app.wheelmachine.ai/wheelbase/" + shop + "/agents?account=acc_test - then wait for their answer with database_request and " +
			"wait_s, up to 600 seconds a call, again while it still waits. Once approved it is done as you asked, and they can undo it. It runs out in a day."
		return request, strings.TrimSuffix(request, "}") + `,"note":` + compact(note) + "}"
	}
	signinHeld, signinAnswer := held("set_database_signin", "rq_00000000000000000000000002")
	signinNothing := "say which database, and what changes: confirm_email, two_factor, email_links or allow_deployments (true or false), site_url or " +
		"allowed_return_addresses"
	ssoHeld, ssoAnswer := held("set_database_sso", "rq_00000000000000000000000003")
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "get_database_signin", args: obj("database", "shop"),
			tell: []dbTold{{"GET /v1/databases/{database_id}/signin", 200, `{"object":"database_signin","confirm_email":true,"can_send_email":false,` +
				`"sso":{"on":false,"providers":[],"sp_metadata_url":"https://shop.example/sso/metadata","acs_url":"https://shop.example/sso/acs"}}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/signin"}},
		{tool: "get_database_signin", args: obj(), refused: "say which database: its id (db_...) or its name"},
		{tool: "set_database_signin", args: obj("database", shop, "confirm_email", false),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/signin", 200, `{"object":"database_signin","confirm_email":false,"can_send_email":true}`}},
			asked: []string{"PUT " + D + `/signin {"confirm_email":false}`}},
		{tool: "set_database_signin", args: obj("database", shop, "confirm_email", true),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/signin", 202, signinHeld}},
			asked: []string{"PUT " + D + `/signin {"confirm_email":true}`, "GET /v1/me"},
			want:  signinAnswer},
		// (where sign-in sends people back to: only what is given is sent, an empty list and an empty Site URL among them)
		{tool: "set_database_signin", args: obj("database", shop, "site_url", "https://app.example.com",
			"allowed_return_addresses", []string{"https://app.example.com/**", "http://localhost:*/**"}),
			tell: []dbTold{{"PUT /v1/databases/{database_id}/signin", 200, `{"object":"database_signin","site_url":"https://app.example.com",` +
				`"allowed_return_addresses":["https://app.example.com/**","http://localhost:*/**"]}`}},
			asked: []string{"PUT " + D + `/signin {"allowed_return_addresses":["https://app.example.com/**","http://localhost:*/**"],` +
				`"site_url":"https://app.example.com"}`}},
		{tool: "set_database_signin", args: obj("database", shop, "site_url", "", "allowed_return_addresses", []string{}, "allow_deployments", false),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/signin", 200, `{"object":"database_signin","site_url":null,"allowed_return_addresses":[]}`}},
			asked: []string{"PUT " + D + `/signin {"allow_deployments":false,"allowed_return_addresses":[],"site_url":""}`}},
		// (codes from an authenticator app, and codes and links by e-mail: each sent as given, off as well as on)
		{tool: "set_database_signin", args: obj("database", shop, "two_factor", true, "email_links", false),
			tell: []dbTold{{"PUT /v1/databases/{database_id}/signin", 200, `{"object":"database_signin","confirm_email":true,"two_factor":true,` +
				`"email_links":false}`}},
			asked: []string{"PUT " + D + `/signin {"email_links":false,"two_factor":true}`}},
		{tool: "set_database_signin", args: obj("database", shop, "email_links", true),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/signin", 202, signinHeld}},
			asked: []string{"PUT " + D + `/signin {"email_links":true}`, "GET /v1/me"},
			want:  signinAnswer},
		{tool: "set_database_signin", args: obj("database", shop), refused: signinNothing},
		{tool: "set_database_signin", args: obj("database", " ", "confirm_email", true), refused: signinNothing},
		{tool: "set_database_signin", args: obj("site_url", "https://app.example.com"), refused: signinNothing},
		// (each provider as it was given, one by its metadata's address and one by the document itself)
		{tool: "set_database_sso", args: obj("database", shop, "on", true, "providers", []any{
			obj("metadata_url", "https://idp.example.com/saml/metadata", "domains", []string{"example.com"}),
			obj("metadata_xml", `<EntityDescriptor entityID="made-up"/>`, "domains", []string{"example.org", "example.net"})}),
			tell: []dbTold{{"PUT /v1/databases/{database_id}/signin/sso", 200, `{"on":true,"providers":[{"id":"sso_1","domains":["example.com"]}],` +
				`"acs_url":"https://shop.example/sso/acs"}`}},
			asked: []string{"PUT " + D + `/signin/sso {"on":true,"providers":[{"domains":["example.com"],"metadata_url":"https://idp.example.com/saml/metadata"},` +
				`{"domains":["example.org","example.net"],"metadata_xml":"<EntityDescriptor entityID=\"made-up\"/>"}]}`}},
		// (providers left out are not sent, and those set are kept; an empty list is sent as it was given)
		{tool: "set_database_sso", args: obj("database", shop, "on", false),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/signin/sso", 202, ssoHeld}},
			asked: []string{"PUT " + D + `/signin/sso {"on":false}`, "GET /v1/me"},
			want:  ssoAnswer},
		{tool: "set_database_sso", args: obj("database", "shop", "on", true, "providers", []any{}),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/signin/sso", 200, `{"on":true,"providers":[]}`}},
			asked: []string{"GET /v1/databases?limit=200", "PUT " + D + `/signin/sso {"on":true,"providers":[]}`}},
		{tool: "set_database_sso", args: obj("database", shop, "providers", []any{}), refused: "say which database, and on: true or false"},
		{tool: "set_database_sso", args: obj("on", true), refused: "say which database, and on: true or false"},
	})
}
