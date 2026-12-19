package main

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

// Two reads of a database's catalog for agents, as the hosted server's: its extensions, and
// its schema as TypeScript types in the shape of Supabase's generated ones. Both run fixed catalog SQL through Run SQL's own route,
// as an agent's call - the database's read-only role, never a write - and the only word of a caller's in either is a schema's
// name, quoted.

// Fixed: no word of a caller's in it.
const dbListExtensionsSQL = `SELECT e.name, e.installed_version IS NOT NULL AS installed, e.installed_version, e.default_version, ` +
	`n.nspname AS schema, e.comment FROM pg_catalog.pg_available_extensions e ` +
	`LEFT JOIN pg_catalog.pg_extension x ON x.extname = e.name LEFT JOIN pg_catalog.pg_namespace n ON n.oid = x.extnamespace ` +
	`ORDER BY (e.installed_version IS NULL), e.name LIMIT 1000`

func dbListExtensions(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	return a.readSQL(ctx, path, dbListExtensionsSQL)
}

// --- TypeScript types --------------------------------------------------------------------------------------------------------

// A type as the catalog says it, one level of array and of domain resolved: its name, whether it is an array of it, whether it
// is an enum.
type tsType struct {
	Name  string `json:"type"`
	Array bool   `json:"array"`
	Enum  bool   `json:"enum"`
}

type tsColumn struct {
	Name       string `json:"name"`
	Type       tsType `json:"t"`
	Nullable   bool   `json:"nullable"`
	HasDefault bool   `json:"has_default"`
	Generated  bool   `json:"generated"`
}

type tsRelation struct {
	Name       string   `json:"name"`
	Columns    []string `json:"columns"`
	RefTable   string   `json:"ref_table"`
	RefColumns []string `json:"ref_columns"`
	OneToOne   bool     `json:"one_to_one"`
}

type tsTable struct {
	Name      string       `json:"name"`
	Kind      string       `json:"kind"`
	Columns   []tsColumn   `json:"columns"`
	Relations []tsRelation `json:"fks"`
}

type tsEnum struct {
	Name   string   `json:"name"`
	Labels []string `json:"labels"`
}

type tsArg struct {
	Name string `json:"name"`
	Type tsType `json:"t"`
}

type tsFunction struct {
	Name     string  `json:"name"`
	Simple   bool    `json:"simple"`
	Args     []tsArg `json:"args"`
	Optional int     `json:"optional"`
	Returns  tsType  `json:"returns"`
	Set      bool    `json:"set"`
}

type tsSchema struct {
	Name      string       `json:"-"`
	Tables    []tsTable    `json:"tables"`
	Enums     []tsEnum     `json:"enums"`
	Functions []tsFunction `json:"functions"`
}

// The type of a type's oid, as the catalog says it (an array of its element, a domain as the type under it), as JSON.
func dbTypeSQL(oid string) string {
	return `(SELECT jsonb_build_object('type', COALESCE(bt.typname, et.typname), 'array', (t.typcategory = 'A' AND t.typlen = -1), ` +
		`'enum', COALESCE(bt.typtype, et.typtype) = 'e') FROM pg_catalog.pg_type t ` +
		`LEFT JOIN pg_catalog.pg_type el ON t.typcategory = 'A' AND t.typlen = -1 AND el.oid = t.typelem ` +
		`JOIN LATERAL (SELECT COALESCE(el.oid, t.oid) AS oid) o ON true JOIN pg_catalog.pg_type et ON et.oid = o.oid ` +
		`LEFT JOIN pg_catalog.pg_type bt ON et.typtype = 'd' AND bt.oid = et.typbasetype WHERE t.oid = ` + oid + `)`
}

// Fixed: the schema is the only word given, as a string of the database's. The one row it answers is one JSON object - the
// schema's tables and views with their columns and foreign keys, its enums, and its plain functions (not an extension's).
func dbTypesSQL(schema string) string {
	s := dbLiteral(schema)
	names := func(rel, keys string) string {
		return `(SELECT COALESCE(jsonb_agg(a.attname ORDER BY k.ord), '[]'::jsonb) FROM unnest(` + keys + `) WITH ORDINALITY AS k(n, ord) ` +
			`JOIN pg_catalog.pg_attribute a ON a.attrelid = ` + rel + ` AND a.attnum = k.n)`
	}
	return `SELECT jsonb_build_object(` +
		`'tables', (SELECT COALESCE(jsonb_agg(jsonb_build_object('name', c.relname, 'kind', c.relkind::text, ` +
		`'columns', (SELECT COALESCE(jsonb_agg(jsonb_build_object('name', a.attname, 't', ` + dbTypeSQL("a.atttypid") + `, ` +
		`'nullable', NOT a.attnotnull, 'has_default', (a.atthasdef OR a.attidentity <> ''), 'generated', (a.attgenerated <> '' OR a.attidentity = 'a')) ORDER BY a.attnum), '[]'::jsonb) ` +
		`FROM pg_catalog.pg_attribute a WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped), ` +
		`'fks', (SELECT COALESCE(jsonb_agg(jsonb_build_object('name', o.conname, 'columns', ` + names("o.conrelid", "o.conkey") + `, ` +
		`'ref_table', rc.relname, 'ref_columns', ` + names("o.confrelid", "o.confkey") + `, 'one_to_one', EXISTS (SELECT 1 FROM pg_catalog.pg_index i ` +
		`WHERE i.indrelid = o.conrelid AND i.indisunique AND i.indpred IS NULL AND i.indnkeyatts = cardinality(o.conkey) ` +
		`AND i.indkey::int2[] @> o.conkey AND o.conkey @> i.indkey::int2[])) ORDER BY o.conname), '[]'::jsonb) ` +
		`FROM pg_catalog.pg_constraint o JOIN pg_catalog.pg_class rc ON rc.oid = o.confrelid WHERE o.conrelid = c.oid AND o.contype = 'f')) ORDER BY c.relname), '[]'::jsonb) ` +
		`FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = ` + s +
		` AND c.relkind IN ('r', 'p', 'v', 'm', 'f') AND NOT c.relispartition), ` +
		`'enums', (SELECT COALESCE(jsonb_agg(jsonb_build_object('name', t.typname, 'labels', (SELECT COALESCE(jsonb_agg(v.enumlabel ORDER BY v.enumsortorder), '[]'::jsonb) ` +
		`FROM pg_catalog.pg_enum v WHERE v.enumtypid = t.oid)) ORDER BY t.typname), '[]'::jsonb) FROM pg_catalog.pg_type t JOIN pg_catalog.pg_namespace n ON n.oid = t.typnamespace ` +
		`WHERE n.nspname = ` + s + ` AND t.typtype = 'e'), ` +
		`'functions', (SELECT COALESCE(jsonb_agg(jsonb_build_object('name', p.proname, ` +
		`'simple', (p.prokind = 'f' AND p.proargmodes IS NULL AND (p.pronargs = 0 OR (p.proargnames IS NOT NULL AND cardinality(p.proargnames) = p.pronargs AND '' <> ALL (p.proargnames)))), ` +
		`'args', (SELECT COALESCE(jsonb_agg(jsonb_build_object('name', p.proargnames[u.ord], 't', ` + dbTypeSQL("u.oid") + `) ORDER BY u.ord), '[]'::jsonb) ` +
		`FROM unnest(p.proargtypes::oid[]) WITH ORDINALITY AS u(oid, ord) WHERE p.proargnames IS NOT NULL), ` +
		`'optional', p.pronargdefaults, 'returns', ` + dbTypeSQL("p.prorettype") + `, 'set', p.proretset) ORDER BY p.proname, p.oid), '[]'::jsonb) ` +
		`FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = ` + s + ` AND p.prokind = 'f' ` +
		`AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_depend d WHERE d.classid = 'pg_catalog.pg_proc'::regclass AND d.objid = p.oid AND d.deptype = 'e'))` +
		`) AS types`
}

// The TypeScript type of a column's or an argument's type: numbers, booleans and strings as Supabase's generator writes them,
// JSON as Json, an enum as the schema's own, an array of one, and anything it does not know as unknown.
func (s *tsSchema) tsOf(t tsType) string {
	var out string
	switch {
	case t.Enum:
		out = `Database[` + tsString(s.Name) + `][` + tsString("Enums") + `][` + tsString(t.Name) + `]`
	default:
		switch t.Name {
		case "int2", "int4", "int8", "float4", "float8", "numeric", "oid":
			out = "number"
		case "bool":
			out = "boolean"
		case "json", "jsonb":
			out = "Json"
		case "text", "varchar", "bpchar", "char", "name", "citext", "uuid", "date", "time", "timetz", "timestamp", "timestamptz",
			"interval", "bytea", "inet", "cidr", "macaddr", "xml", "money", "vector":
			out = "string"
		case "void":
			out = "undefined"
		default:
			out = "unknown"
		}
	}
	if t.Array {
		return out + "[]"
	}
	return out
}

func tsString(s string) string {
	raw, _ := json.Marshal(s)
	return string(raw)
}

var tsIdentifier = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

// A property's name: as it is where it is an identifier, quoted where it is not.
func tsKey(name string) string {
	if tsIdentifier.MatchString(name) {
		return name
	}
	return tsString(name)
}

func tsNames(names []string) string {
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = tsString(n)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// The schema as the `Database` type of Supabase's generated types.
func (s *tsSchema) render() string {
	var b strings.Builder
	line := func(depth int, text string) {
		b.WriteString(strings.Repeat("  ", depth))
		b.WriteString(text)
		b.WriteByte('\n')
	}
	line(0, "export type Json =")
	for _, j := range []string{"string", "number", "boolean", "null", "{ [key: string]: Json | undefined }", "Json[]"} {
		line(1, "| "+j)
	}
	b.WriteByte('\n')
	line(0, "export type Database = {")
	line(1, tsKey(s.Name)+": {")
	var tables, views []tsTable
	for _, t := range s.Tables {
		if t.Kind == "v" || t.Kind == "m" {
			views = append(views, t)
		} else {
			tables = append(tables, t)
		}
	}
	section := func(name string, n int, body func()) {
		if n == 0 {
			line(2, name+": {")
			line(3, "[_ in never]: never")
			line(2, "}")
			return
		}
		line(2, name+": {")
		body()
		line(2, "}")
	}
	fields := func(depth int, cols []tsColumn, kind string) {
		for _, c := range cols {
			ts := s.tsOf(c.Type)
			null := ""
			if c.Nullable {
				null = " | null"
			}
			switch {
			case kind == "Row":
				line(depth, tsKey(c.Name)+": "+ts+null)
			case c.Generated:
				line(depth, tsKey(c.Name)+"?: never")
			case kind == "Insert" && !c.HasDefault && !c.Nullable:
				line(depth, tsKey(c.Name)+": "+ts)
			default:
				line(depth, tsKey(c.Name)+"?: "+ts+null)
			}
		}
	}
	relations := func(depth int, t tsTable) {
		if len(t.Relations) == 0 {
			line(depth, "Relationships: []")
			return
		}
		line(depth, "Relationships: [")
		for _, r := range t.Relations {
			line(depth+1, "{")
			line(depth+2, "foreignKeyName: "+tsString(r.Name))
			line(depth+2, "columns: "+tsNames(r.Columns))
			line(depth+2, "isOneToOne: "+map[bool]string{true: "true", false: "false"}[r.OneToOne])
			line(depth+2, "referencedRelation: "+tsString(r.RefTable))
			line(depth+2, "referencedColumns: "+tsNames(r.RefColumns))
			line(depth+1, "},")
		}
		line(depth, "]")
	}
	section("Tables", len(tables), func() {
		for _, t := range tables {
			line(3, tsKey(t.Name)+": {")
			for _, kind := range []string{"Row", "Insert", "Update"} {
				line(4, kind+": {")
				fields(5, t.Columns, kind)
				line(4, "}")
			}
			relations(4, t)
			line(3, "}")
		}
	})
	section("Views", len(views), func() {
		for _, t := range views {
			line(3, tsKey(t.Name)+": {")
			line(4, "Row: {")
			cols := make([]tsColumn, len(t.Columns))
			for i, c := range t.Columns {
				c.Nullable = true
				cols[i] = c
			}
			fields(5, cols, "Row")
			line(4, "}")
			line(4, "Relationships: []")
			line(3, "}")
		}
	})
	section("Functions", len(s.Functions), func() {
		overload := func(depth int, f tsFunction) {
			switch {
			case !f.Simple:
				line(depth, "Args: Record<string, unknown>")
				line(depth, "Returns: unknown")
				return
			case len(f.Args) == 0:
				line(depth, "Args: Record<PropertyKey, never>")
			default:
				line(depth, "Args: {")
				for i, a := range f.Args {
					opt := ""
					if i >= len(f.Args)-f.Optional {
						opt = "?"
					}
					line(depth+1, tsKey(a.Name)+opt+": "+s.tsOf(a.Type))
				}
				line(depth, "}")
			}
			returns := s.tsOf(f.Returns)
			if f.Set {
				returns += "[]"
			}
			line(depth, "Returns: "+returns)
		}
		for i := 0; i < len(s.Functions); {
			j := i + 1
			for j < len(s.Functions) && s.Functions[j].Name == s.Functions[i].Name {
				j++
			}
			if j-i == 1 {
				line(3, tsKey(s.Functions[i].Name)+": {")
				overload(4, s.Functions[i])
				line(3, "}")
			} else {
				line(3, tsKey(s.Functions[i].Name)+":")
				for _, f := range s.Functions[i:j] {
					line(4, "| {")
					overload(6, f)
					line(5, "}")
				}
			}
			i = j
		}
	})
	section("Enums", len(s.Enums), func() {
		for _, e := range s.Enums {
			labels := make([]string, len(e.Labels))
			for i, l := range e.Labels {
				labels[i] = tsString(l)
			}
			if len(labels) == 0 {
				labels = []string{"never"}
			}
			line(3, tsKey(e.Name)+": "+strings.Join(labels, " | "))
		}
	})
	line(2, "CompositeTypes: {")
	line(3, "[_ in never]: never")
	line(2, "}")
	line(1, "}")
	line(0, "}")
	return b.String()
}

func dbGenerateTypeScriptTypes(ctx context.Context, a *dbAPI, x *dbListTablesArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	schema, _ := dbSchemaOf(x.Schema)
	raw, err := a.send(ctx, http.MethodPost, path+"/sql", nil, map[string]any{"sql": dbTypesSQL(schema)})
	if err != nil {
		return nil, err
	}
	var got struct {
		Rows  [][]json.RawMessage `json:"rows"`
		Error *dbSQLError         `json:"error"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return nil, unreadable(err)
	}
	if got.Error != nil {
		// (the database's own error, as Run SQL gives one)
		return dbPlain(raw, false)
	}
	if len(got.Rows) != 1 || len(got.Rows[0]) != 1 {
		return nil, unreadable(errDbTypesShape)
	}
	cell := got.Rows[0][0]
	var text string
	if json.Unmarshal(cell, &text) == nil {
		// (a database that gives the JSON as text)
		cell = json.RawMessage(text)
	}
	out := tsSchema{Name: schema}
	if err := json.Unmarshal(cell, &out); err != nil {
		return nil, unreadable(err)
	}
	return map[string]any{"language": "typescript", "types": out.render()}, nil
}

// The database's own error, as Run SQL gives one.
type dbSQLError struct {
	Message  string  `json:"message"`
	SQLState string  `json:"sqlstate"`
	Position *int    `json:"position"`
	Detail   *string `json:"detail"`
	Hint     *string `json:"hint"`
}

var errDbTypesShape = &inputError{msg: "the catalog's answer was not the one row of types"}
