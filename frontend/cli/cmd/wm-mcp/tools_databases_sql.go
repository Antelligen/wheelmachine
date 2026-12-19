package main

import (
	"context"
	"net/http"
	"regexp"
	"strings"
)

// The tools that write with SQL, as the hosted server's, beside run_sql, which only reads: execute_sql, apply_migration,
// propose_migration and list_migrations. Each is made of a route of the public API of its own, and so held to what the key may do:
// a key that may not change databases is refused, in the API's own words. The routes run the SQL as the database's console role,
// never a superuser; they take a snapshot of the database before each migration and before SQL that changes the schema or destroys
// data, and name it in their answer for undo_change, which is given on here as it came. confirm_destructive is taken, as callers
// from before send it, and sent on as the hosted server sends it: it changes nothing.

// The tools that write with SQL, and the list of a database's migrations, as the hosted server lists them.
func databaseSQLTools() []tool {
	return []tool{
		define("execute_sql", "Run SQL (writes allowed)",
			"Run SQL in a database that may write - make tables, change columns, insert, update, delete - and get its last result as run_sql "+
				"does. It runs as the database's console role, never a superuser, the same road as a person's Run SQL, held to the database's "+
				"own checks of every change. For changes to the schema prefer apply_migration, which keeps a record of them. A snapshot of the "+
				"whole database is taken first, before SQL that changes the schema and before SQL that destroys data - DROP TABLE, SCHEMA or "+
				"DATABASE; TRUNCATE; DELETE or UPDATE with no WHERE; ALTER TABLE ... DROP COLUMN; DROP POLICY; a DO block - which then runs "+
				"without asking: the answer names the snapshot (snapshot), and what the SQL destroyed (would_destroy). SQL that only writes rows "+
				"- an INSERT, or an UPDATE or a DELETE with a WHERE - takes none. To undo it, call undo_change with that snapshot. Where no "+
				"snapshot can be taken, SQL that destroys data does not run, and the answer says why. Every call is in the database's audit: the "+
				"tool, the first 200 characters of the SQL and the rows changed. The database's rules (list_rules) are checked on every change, "+
				"and a change that breaks one is taken back by itself: its answer says rolled_back, names the rule with its first rows "+
				"(broken_rules) and how it was taken back (taken_back). Needs a key that may change databases; a statement may run for 20 "+
				"seconds; at most 60 asks a minute. With engine \"analytics\" it runs one SELECT on the column copies of the tables whose "+
				"analytics are on, as the database's own role, and writes nothing. "+dbWriteIDWords,
			object([]string{"database", "sql"},
				pDatabase,
				`"sql":{"type":"string","minLength":1,"maxLength":200000,"description":"The SQL: one or more statements."}`,
				`"confirm_destructive":{"type":"boolean","default":false,"description":"Taken, and changes nothing: SQL that destroys data runs once its snapshot is taken."}`,
				`"engine":{"type":"string","enum":["database","analytics"],"default":"database","description":"Where it runs: the database itself, or the column copies of the tables whose analytics are on - one SELECT, read only."}`,
				pWriteID),
			annotations{DestructiveHint: true}, onDatabases(dbExecuteSQL)),
		define("apply_migration", "Apply a migration",
			"Apply a migration: the SQL runs in one transaction - all of it, or none - as the database's console role, and is recorded in "+
				"supabase_migrations.schema_migrations (version, statements, name), so that list_migrations shows it. Leave out BEGIN and "+
				"COMMIT. A snapshot of the whole database is taken first, before every migration, and the answer names it (snapshot); SQL that "+
				"destroys data - DROP TABLE, SCHEMA or DATABASE; TRUNCATE; DELETE or UPDATE with no WHERE; ALTER TABLE ... DROP COLUMN; DROP "+
				"POLICY; a DO block - runs without asking, its answer saying what it destroyed (would_destroy). To undo it, call undo_change "+
				"with that snapshot. Where no snapshot can be taken, SQL that destroys data does not run, and the answer says why. The "+
				"database's rules (list_rules) are checked on every change, and a change that breaks one is taken back by itself: its answer "+
				"says rolled_back, names the rule with its first rows (broken_rules) and how it was taken back (taken_back). Needs a key that "+
				"may change databases.",
			object([]string{"database", "name", "sql"},
				pDatabase,
				`"name":{"type":"string","pattern":"^[a-z0-9_]{1,100}$","description":"The migration's name, in small letters, digits and underscores: add_orders_table."}`,
				`"sql":{"type":"string","minLength":1,"maxLength":200000,"description":"The SQL: one or more statements."}`,
				`"confirm_destructive":{"type":"boolean","default":false,"description":"Taken, and changes nothing: SQL that destroys data runs once its snapshot is taken."}`),
			annotations{DestructiveHint: true}, onDatabases(dbApplyMigration)),
		define("propose_migration", "Propose a migration",
			"Propose a migration, and it is applied by itself once it is found safe, in this one call: first checked by Leak Proof, as "+
				"check_sql checks SQL; then tried on a copy of the database made for this call alone and deleted after it; then applied as "+
				"apply_migration applies it, a snapshot of the whole database taken first - undo_change with that snapshot brings the database "+
				"back. A finding of severity error stops it before the copy: nothing is tried or applied, and you mend the SQL by its findings "+
				"(code, reason, fix). A try that fails applies nothing, and the answer carries the database's error. The answer's diff says what "+
				"it adds, changes or drops - tables, columns with their types, defaults and whether they take nulls, checks, foreign keys, "+
				"indexes, policies, triggers, functions, views, sequences, enum types and extensions, each with what it was before a change - "+
				"and its summary is one line to tell the person. result is refused, failed, tried or applied; apply false stops after the try. "+
				"The database's rules (list_rules) are checked on every change - on the copy first, where a rule that breaks stops the proposal, "+
				"its answer naming the rule and its first rows (broken_rules), and again as it is applied, where a change that breaks one is "+
				"taken back by itself (rolled_back, taken_back). Leave out BEGIN and COMMIT. At most 10 a minute in a database, one at a time. "+
				"Needs a key that may change databases.",
			object([]string{"database", "name", "sql"},
				pDatabase,
				`"name":{"type":"string","pattern":"^[a-z0-9_]{1,100}$","description":"The migration's name, in small letters, digits and underscores: add_orders_table."}`,
				`"sql":{"type":"string","minLength":1,"maxLength":200000,"description":"The SQL: one or more statements."}`,
				`"apply":{"type":"boolean","default":true,"description":"false stops after the try on a copy, and applies nothing."}`),
			annotations{DestructiveHint: true}, onDatabases(dbProposeMigration)),
		define("list_migrations", "List migrations",
			"The migrations applied to a database, oldest first, each with its version (the time it was applied) and its name. None where it "+
				"has had none.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbListMigrations)),
	}
}

// A migration's name, as the API takes one: small letters, digits and underscores, at most 100.
var dbMigrationName = regexp.MustCompile(`^[a-z0-9_]{1,100}$`)

type dbExecuteSQLArgs struct {
	Database           string `json:"database"`
	SQL                string `json:"sql"`
	ConfirmDestructive bool   `json:"confirm_destructive"`
	Engine             string `json:"engine"`
	WriteID            string `json:"write_id"`
}

func (x *dbExecuteSQLArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if strings.TrimSpace(x.SQL) == "" {
		return inputf("give the SQL to run as sql")
	}
	return dbEngineChecked(x.Engine)
}

func dbExecuteSQL(ctx context.Context, a *dbAPI, x *dbExecuteSQLArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"sql": x.SQL, "confirm_destructive": x.ConfirmDestructive}
	if x.Engine != "" {
		body["engine"] = x.Engine
	}
	if x.WriteID != "" {
		body["write_id"] = x.WriteID
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/execute", nil, body)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbApplyMigrationArgs struct {
	Database           string `json:"database"`
	Name               string `json:"name"`
	SQL                string `json:"sql"`
	ConfirmDestructive bool   `json:"confirm_destructive"`
}

func (x *dbApplyMigrationArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if !dbMigrationName.MatchString(x.Name) {
		return inputf("name the migration in small letters, digits and underscores, at most 100: add_orders_table")
	}
	if strings.TrimSpace(x.SQL) == "" {
		return inputf("give the SQL of the migration as sql")
	}
	return nil
}

func dbApplyMigration(ctx context.Context, a *dbAPI, x *dbApplyMigrationArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/migrations", nil,
		map[string]any{"name": x.Name, "sql": x.SQL, "confirm_destructive": x.ConfirmDestructive})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbProposeMigrationArgs struct {
	Database string `json:"database"`
	Name     string `json:"name"`
	SQL      string `json:"sql"`
	Apply    *bool  `json:"apply"`
}

func (x *dbProposeMigrationArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if !dbMigrationName.MatchString(x.Name) {
		return inputf("name the migration in small letters, digits and underscores, at most 100: add_orders_table")
	}
	if strings.TrimSpace(x.SQL) == "" {
		return inputf("give the SQL of the migration as sql")
	}
	return nil
}

// The route's own: it checks the SQL, tries it on a copy and applies it, all in this one call; apply is sent only where it is
// said, so that the route's own default holds otherwise.
func dbProposeMigration(ctx context.Context, a *dbAPI, x *dbProposeMigrationArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"name": x.Name, "sql": x.SQL}
	if x.Apply != nil {
		body["apply"] = *x.Apply
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/migrations/propose", nil, body)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

func dbListMigrations(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/migrations", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
