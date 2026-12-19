package main

import (
	"context"
	"net/http"
	"regexp"
	"strings"
)

// A database's rules, as the hosted server's tools of them: list_rules, add_rule, remove_rule and check_rules. A rule is a name and
// one SELECT that returns the rows breaking it; every change an agent makes is checked against every rule, and taken back by itself
// where it breaks one. Each tool is made of the rules' own routes of the public API, held to what the key may do: a key that may not
// change databases is refused add_rule and remove_rule, and an agent changes or removes only the rules agents added.

// The tools of a database's rules, as the hosted server lists them.
func databaseRulesTools() []tool {
	return []tool{
		define("list_rules", "List a database's rules",
			"The database's rules, by name: each a name and one SELECT that returns the rows breaking it - the rule holds while it returns "+
				"none - with whether it holds a person's own writes too (everyone), who added it (an agent or a person) and when, and its last "+
				"check (held, broke or failed). Every change an agent makes - execute_sql that writes, apply_migration, propose_migration - is "+
				"checked against every rule, and taken back by itself where it breaks one. Answers {\"object\":\"list\",\"data\":[rule...]}.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbListRules)),
		define("add_rule", "Add a rule to a database",
			"Add a business rule to a database, or change one agents added: a name and one SELECT that returns the rows breaking it - "+
				"no_negative_totals: select id, total from orders where total < 0. From then on every agent's change is checked against it, and "+
				"a change that breaks it is taken back by itself, its answer naming the rule and its first rows; everyone true holds a person's "+
				"own writes too. The SELECT is tried once on the database as it is - it must only read, and end within 5 seconds - and the "+
				"answer's check says whether it holds now. At most 50 rules a database. A rule a person added is changed by a person alone. "+
				"Needs a key that may change databases.",
			object([]string{"database", "name", "sql"},
				pDatabase,
				`"name":{"type":"string","pattern":"^[a-z0-9_]{1,63}$","description":"The rule's name, in small letters, digits and underscores: no_negative_totals."}`,
				`"sql":{"type":"string","minLength":1,"maxLength":4000,"description":"One SELECT: the rows it returns are what breaks the rule."}`,
				`"everyone":{"type":"boolean","default":false,"description":"Hold a person's own writes too, not only agents' changes."}`),
			changes, onDatabases(dbAddRule)),
		define("remove_rule", "Remove a database's rule",
			"Take a rule out of a database: changes are no longer checked against it. An agent removes only the rules agents added; a "+
				"person's is removed by a person alone. Needs a key that may change databases.",
			object([]string{"database", "name"},
				pDatabase,
				`"name":{"type":"string","pattern":"^[a-z0-9_]{1,63}$","description":"The rule's name, in small letters, digits and underscores: no_negative_totals."}`),
			destroys, onDatabases(dbRemoveRule)),
		define("check_rules", "Check a database's rules now",
			"Run every rule of a database on it as it is, and answer each one's result: held, broke with the first rows that break it (at "+
				"most 5, each value cut to 200 characters), or failed and why. Nothing is changed. Answers "+
				"{\"object\":\"database_rules_check\",\"held\":true or false,\"data\":[result...]}.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbCheckRules)),
	}
}

// A rule's name, as the API takes one: small letters, digits and underscores, at most 63 - no_negative_totals.
var dbRuleName = regexp.MustCompile(`^[a-z0-9_]{1,63}$`)

func dbListRules(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/rules", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbAddRuleArgs struct {
	Database string `json:"database"`
	Name     string `json:"name"`
	SQL      string `json:"sql"`
	Everyone *bool  `json:"everyone"`
}

func (x *dbAddRuleArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if !dbRuleName.MatchString(x.Name) {
		return inputf("name the rule in small letters, digits and underscores, at most 63: no_negative_totals")
	}
	if strings.TrimSpace(x.SQL) == "" {
		return inputf("give the rule's SELECT as sql: the rows it returns are what breaks the rule")
	}
	return nil
}

// The rule's own route, its name in the path as it is (it holds nothing but small letters, digits and underscores). everyone is
// sent only where it is said, as a change keeps whom the rule holds unless it says.
func dbAddRule(ctx context.Context, a *dbAPI, x *dbAddRuleArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"sql": x.SQL}
	if x.Everyone != nil {
		body["everyone"] = *x.Everyone
	}
	raw, err := a.send(ctx, http.MethodPut, path+"/rules/"+x.Name, nil, body)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// A rule named: what remove_rule is given.
type dbRuleArgs struct {
	Database string `json:"database"`
	Name     string `json:"name"`
}

func (x *dbRuleArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if !dbRuleName.MatchString(x.Name) {
		return inputf("say which rule: its name, in small letters, digits and underscores")
	}
	return nil
}

// The route answers nothing for a rule taken out, so the tool says which rule of which database it was, as the hosted server
// says it.
func dbRemoveRule(ctx context.Context, a *dbAPI, x *dbRuleArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	if _, err := a.send(ctx, http.MethodDelete, path+"/rules/"+x.Name, nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"database": strings.TrimPrefix(path, "/v1/databases/"), "rule": x.Name, "removed": true}, nil
}

func dbCheckRules(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/rules/check", nil, map[string]any{})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
