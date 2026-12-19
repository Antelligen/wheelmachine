package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

// A database's open formats, as the hosted server's tools of them: list_bucket_links and set_bucket_link - a bucket of the
// person's own storage linked by a name, its credentials given once and never answered - export_table, a table's or a SELECT's
// rows written to a linked bucket as Parquet, CSV or JSON, import_files, files of one loaded into a table, and move_in and
// move_in_dump, files with no type set by hand, or another database by its dump, moved in. Each is made of calls to the public
// API by its routes, and so held to what the key may do: setting a link, exporting and importing need a key that may change
// databases, of someone who governs the database's team. An export or an import is answered once it ends, or with how it stands
// after a while; given the id of one begun before, the tool begins none and answers that one, waiting for it again.

// How long export_table, import_files, move_in and move_in_dump wait for their run to end before they answer it as it stands,
// and how often they look. (Variables for the tests.)
var (
	dbMoveWait  = 45 * time.Second
	dbMoveEvery = time.Second
)

// How a run of an export or an import stands while it runs, as the API says it: any other state is its end.
const dbMoveRunning = "running"

// The tools of a database's open formats - its linked buckets, and the exports, imports and move-ins that write and read them -
// as the hosted server lists them.
func databaseOpenTools() []tool {
	return []tool{
		define("list_bucket_links", "List a database's linked buckets",
			"The buckets of the person's own storage linked to a database, by name, each with its kind (s3, gcs or azure) and its address - "+
				"never its credentials. export_table writes to one, import_files reads from one, and run_sql with engine \"analytics\" reads its "+
				"files where they are: read_parquet('link://<name>/<path>'), and read_csv, read_json and iceberg_scan the same way. Answers "+
				"{\"object\":\"list\",\"data\":[link...]}. Read only.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbListBucketLinks)),
		define("set_bucket_link", "Link a bucket to a database",
			"Link a bucket of the person's own storage to a database by a name, or set a link again: its kind and address, and its "+
				"credentials - s3 (url s3://<bucket>/<folder>, key_id and secret, region, and endpoint https://... for storage that takes the "+
				"same calls at an address of its own), gcs (url gs://<bucket>/<folder>, an HMAC key's key_id and secret) or azure (url "+
				"az://<container>/<folder>, account_name, and account_key or sas_token). The credentials are stored encrypted and never "+
				"answered: the answer is the link's name, kind and address. Needs a key that may change databases; in an organisation, one of "+
				"someone who governs the database's team.",
			object([]string{"database", "name", "kind", "url"},
				pDatabase,
				`"name":{"type":"string","pattern":"^[a-z]([a-z0-9-]{0,38}[a-z0-9])?$","description":"The link's name: small letters, digits and single dashes."}`,
				`"kind":{"type":"string","enum":["s3","gcs","azure"]}`,
				`"url":{"type":"string","minLength":1,"description":"The bucket's address and a folder in it: s3://..., gs://... or az://..."}`,
				`"endpoint":{"type":"string","description":"s3 alone: the https:// address of storage that takes the same calls at an address of its own."}`,
				`"region":{"type":"string","description":"s3 alone: its region, such as eu-central-1."}`,
				`"key_id":{"type":"string","description":"s3 and gcs: the key's id."}`,
				`"secret":{"type":"string","description":"s3 and gcs: the key's secret."}`,
				`"account_name":{"type":"string","description":"azure alone: the storage account's name."}`,
				`"account_key":{"type":"string","description":"azure alone: the storage account's key, or give sas_token."}`,
				`"sas_token":{"type":"string","description":"azure alone: a SAS token, or give account_key."}`),
			changes, onDatabases(dbSetBucketLink)),
		define("export_table", "Export rows to a bucket",
			"Write a table's rows, or a SELECT's (run on the analytics engine, as run_sql with engine \"analytics\" runs one), to a linked "+
				"bucket as one file: Parquet unless format says csv or json. A table whose analytics are on is read from its column copy. "+
				"Answers the export once it ends - state done, with the file, its rows and its bytes; or failed, with error - or, past 45 "+
				"seconds, as it stands (running): call export_table again with its id alone to wait for it again. One export or import of a "+
				"database runs at a time; at most 10 GB and 30 minutes. Needs a key that may change databases; in an organisation, one of "+
				"someone who governs the database's team.",
			object([]string{"database"},
				pDatabase,
				`"table":{"type":"string","minLength":1,"description":"The table: name or schema.name. Give table or sql."}`,
				`"sql":{"type":"string","minLength":1,"maxLength":100000,"description":"One SELECT on the analytics engine, whose rows are written. Give table or sql."}`,
				`"link":{"type":"string","pattern":"^[a-z]([a-z0-9-]{0,38}[a-z0-9])?$","description":"The linked bucket's name (list_bucket_links)."}`,
				`"path":{"type":"string","minLength":1,"maxLength":1024,"description":"The file's path in the linked bucket's folder, such as exports/orders.parquet."}`,
				`"format":{"type":"string","enum":["parquet","csv","json"],"default":"parquet"}`,
				`"id":{"type":"string","description":"Instead of the rest: an export begun before (dbx_...), to answer and wait for again; none is begun."}`),
			makesOutside, onDatabases(dbExportTable)),
		define("import_files", "Import files into a table",
			"Load files of a linked bucket - path may be a glob, such as events/2026-11-*.parquet - or one file at a public https:// address "+
				"into a table, in one transaction: mode append (the default), replace (its rows replaced) or create (a table made for them). "+
				"Parquet, CSV and JSON by the path's ending unless format says, or iceberg: an Iceberg table's folder. replace and create take a "+
				"snapshot of the database first, which the answer names: undo_change with it undoes the import. Answers the import once it ends, "+
				"with the rows it loaded, or, past 45 seconds, as it stands (running): call import_files again with its id alone to wait for it "+
				"again. At most 10 GB and 30 minutes, one export or import of a database at a time. Needs a key that may change databases; in an "+
				"organisation, one of someone who governs the database's team.",
			object([]string{"database"},
				pDatabase,
				`"link":{"type":"string","pattern":"^[a-z]([a-z0-9-]{0,38}[a-z0-9])?$","description":"The linked bucket's name (list_bucket_links)."}`,
				`"path":{"type":"string","minLength":1,"maxLength":1024,"description":"With link: the files' path in its folder, a glob among them. With bucket: one file's path."}`,
				`"url":{"type":"string","minLength":1,"maxLength":2048,"description":"Instead of link and path: a public https:// address of one file."}`,
				`"bucket":{"type":"string","pattern":"^[a-z0-9][a-z0-9._-]{1,61}[a-z0-9]$","description":"Instead of link or url: a bucket of the database's own storage (list_buckets) - with path, one file in it, such as one a person uploaded."}`,
				`"table":{"type":"string","minLength":1,"description":"The table: name or schema.name."}`,
				`"format":{"type":"string","enum":["parquet","csv","json","iceberg"]}`,
				`"mode":{"type":"string","enum":["append","replace","create"],"default":"append"}`,
				`"id":{"type":"string","description":"Instead of the rest: an import begun before (dbi_...), to answer and wait for again; none is begun."}`),
			runsAnything, onDatabases(dbImportFiles)),
		define("move_in", "Move files in",
			"Move files into the database with no type set by hand: files of a linked bucket - path may be a glob - or one file at a public "+
				"https:// address, as CSV (and TSV), JSON or Parquet by the path's ending unless format says. Makes raw_<table>, every value as "+
				"the files had it, and <table> beside it: each column of the type its values say, read from all of them - whole numbers, numbers "+
				"with thousands and decimal marks of either kind, money and percent signs and negatives in brackets, dates day first or month "+
				"first as the values say, times, yes and no - else text; a column of figures with leading zeros stays text, and the typed "+
				"table's names are as SQL names them best (Order Date: order_date). A value that cannot be read is left empty there and kept in "+
				"raw_<table>. A snapshot of the database is taken first, which the answer names: undo_change with it undoes the move-in. Answers "+
				"once it ends, with move_in: each column's name, type and how many of its values could not be read, and one line of what was "+
				"odd; past 45 seconds, as it stands (running): call move_in again with its id alone to wait for it again. At most 10 GB and 30 "+
				"minutes, one export or import of a database at a time. Needs a key that may change databases; in an organisation, one of "+
				"someone who governs the database's team.",
			object([]string{"database"},
				pDatabase,
				`"link":{"type":"string","pattern":"^[a-z]([a-z0-9-]{0,38}[a-z0-9])?$","description":"The linked bucket's name (list_bucket_links)."}`,
				`"path":{"type":"string","minLength":1,"maxLength":1024,"description":"With link: the files' path in its folder, a glob among them. With bucket: one file's path."}`,
				`"url":{"type":"string","minLength":1,"maxLength":2048,"description":"Instead of link and path: a public https:// address of one file."}`,
				`"bucket":{"type":"string","pattern":"^[a-z0-9][a-z0-9._-]{1,61}[a-z0-9]$","description":"Instead of link or url: a bucket of the database's own storage (list_buckets) - with path, one file in it, such as one a person uploaded."}`,
				`"table":{"type":"string","minLength":1,"description":"The typed table: name or schema.name, at most 59 characters; the raw one is raw_ and its name."}`,
				`"format":{"type":"string","enum":["parquet","csv","json","iceberg"]}`,
				`"id":{"type":"string","description":"Instead of the rest: a move-in begun before (dbi_...), to answer and wait for again; none is begun."}`),
			makesOutside, onDatabases(dbMoveIn)),
		define("move_in_dump", "Move another database in by its dump",
			"Move another database in - Supabase's, Neon's, RDS's or a server's - by its dump in pg_dump's custom format (pg_dump -Fc "+
				"--no-owner --no-privileges -n public \"$SOURCE_URL\" > db.dump, run where you reach that database): from a public https:// "+
				"address - the link a move-in upload answers among them - or a file of the database's own storage. It is restored as the "+
				"database's own role, in one transaction, into schemas (public by default): no owners, grants or extensions of the dump's - turn "+
				"on the extensions its tables need first - and its first error ends it with nothing kept. A snapshot is taken first, which the "+
				"answer names: undo_change with it undoes the move. Answers once it ends, with restore: each table it made and its rows; past 45 "+
				"seconds, as it stands (running): call it again with its id alone to wait. At most 10 GB and 30 minutes. Needs a key that may "+
				"change databases.",
			object([]string{"database"},
				pDatabase,
				`"url":{"type":"string","minLength":1,"maxLength":2048,"description":"A public https:// address of the dump."}`,
				`"bucket":{"type":"string","pattern":"^[a-z0-9][a-z0-9._-]{1,61}[a-z0-9]$","description":"Instead of url: a bucket of the database's own storage, with path."}`,
				`"path":{"type":"string","minLength":1,"maxLength":1024,"description":"With bucket: the dump's path in it."}`,
				`"schemas":{"type":"array","maxItems":10,"items":{"type":"string"},"description":"The schemas it restores: public when left out."}`,
				`"id":{"type":"string","description":"Instead of the rest: a move begun before (dbi_...), to answer and wait for again."}`),
			makesOutside, onDatabases(dbMoveInDump)),
	}
}

func dbListBucketLinks(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/buckets", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, true)
}

type dbSetBucketLinkArgs struct {
	Database    string  `json:"database"`
	Name        string  `json:"name"`
	Kind        string  `json:"kind"`
	URL         string  `json:"url"`
	Endpoint    *string `json:"endpoint"`
	Region      *string `json:"region"`
	KeyID       *string `json:"key_id"`
	Secret      *string `json:"secret"`
	AccountName *string `json:"account_name"`
	AccountKey  *string `json:"account_key"`
	SASToken    *string `json:"sas_token"`
}

func (x *dbSetBucketLinkArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if x.Name == "" || x.Kind == "" || x.URL == "" {
		return inputf("say the link's name, its kind (s3, gcs or azure) and the bucket's url")
	}
	return nil
}

// A link set through its route: each credential is sent where it is given, an empty one too, and the route keeps them and
// answers none of them - the answer is the link's name, kind and address.
func dbSetBucketLink(ctx context.Context, a *dbAPI, x *dbSetBucketLinkArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	name, err := dbSegment("link", x.Name)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"kind": x.Kind, "url": x.URL}
	for field, v := range map[string]*string{"endpoint": x.Endpoint, "region": x.Region, "key_id": x.KeyID, "secret": x.Secret,
		"account_name": x.AccountName, "account_key": x.AccountKey, "sas_token": x.SASToken} {
		if v != nil {
			body[field] = *v
		}
	}
	raw, err := a.send(ctx, http.MethodPut, path+"/buckets/"+name, nil, body)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbExportTableArgs struct {
	Database string  `json:"database"`
	Table    *string `json:"table"`
	SQL      *string `json:"sql"`
	Link     string  `json:"link"`
	Path     string  `json:"path"`
	Format   *string `json:"format"`
	ID       string  `json:"id"`
}

func (x *dbExportTableArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if x.ID != "" {
		if x.Table != nil || x.SQL != nil || x.Link != "" || x.Path != "" || x.Format != nil {
			return inputf("an id answers an export begun before: give it alone, beside the database")
		}
		return nil
	}
	if (x.Table == nil) == (x.SQL == nil) {
		return inputf("say what to export: table, or sql - one of them")
	}
	if x.Link == "" || x.Path == "" {
		return inputf("say where to: link, a linked bucket's name (list_bucket_links), and path, the file's path in it")
	}
	return nil
}

func dbExportTable(ctx context.Context, a *dbAPI, x *dbExportTableArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	if x.ID != "" {
		return a.moveAgain(ctx, path+"/exports", "export", x.ID)
	}
	body := map[string]any{"to": map[string]any{"link": x.Link, "path": x.Path}}
	if x.Table != nil {
		body["table"] = *x.Table
	} else {
		body["sql"] = *x.SQL
	}
	if x.Format != nil {
		body["format"] = *x.Format
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/exports", nil, body)
	if err != nil {
		return nil, err
	}
	return a.moveEnded(ctx, path+"/exports", raw)
}

type dbImportFilesArgs struct {
	Database string  `json:"database"`
	Link     *string `json:"link"`
	Bucket   *string `json:"bucket"`
	Path     *string `json:"path"`
	URL      *string `json:"url"`
	Table    string  `json:"table"`
	Format   *string `json:"format"`
	Mode     *string `json:"mode"`
	ID       string  `json:"id"`
}

func (x *dbImportFilesArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if x.ID != "" {
		if x.Link != nil || x.Bucket != nil || x.Path != nil || x.URL != nil || x.Table != "" || x.Format != nil || x.Mode != nil {
			return inputf("an id answers an import begun before: give it alone, beside the database")
		}
		return nil
	}
	if dbImportSources(x.Link, x.URL, x.Bucket) != 1 || (x.Link != nil || x.Bucket != nil) && x.Path == nil {
		return inputf("say where from: link and path, a linked bucket and the files in it; url, a public https:// address; or bucket " +
			"and path, a file of the database's own storage - one of them")
	}
	if x.Table == "" {
		return inputf("say which table to load the rows into: name or schema.name")
	}
	return nil
}

func dbImportFiles(ctx context.Context, a *dbAPI, x *dbImportFilesArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	if x.ID != "" {
		return a.moveAgain(ctx, path+"/imports", "import", x.ID)
	}
	body := map[string]any{"from": dbImportFrom(x.Link, x.Bucket, x.Path, x.URL), "table": x.Table}
	if x.Format != nil {
		body["format"] = *x.Format
	}
	if x.Mode != nil {
		body["mode"] = *x.Mode
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/imports", nil, body)
	if err != nil {
		return nil, err
	}
	return a.moveEnded(ctx, path+"/imports", raw)
}

type dbMoveInArgs struct {
	Database string  `json:"database"`
	Link     *string `json:"link"`
	Bucket   *string `json:"bucket"`
	Path     *string `json:"path"`
	URL      *string `json:"url"`
	Table    string  `json:"table"`
	Format   *string `json:"format"`
	ID       string  `json:"id"`
}

// A move-in is an import of its own: its arguments are held to an import's rules, and refused in an import's words.
func (x *dbMoveInArgs) check() error {
	args := dbImportFilesArgs{Database: x.Database, Link: x.Link, Bucket: x.Bucket, Path: x.Path, URL: x.URL, Table: x.Table, Format: x.Format, ID: x.ID}
	return args.check()
}

// dbImportFrom is where an import or a move-in reads, as the API takes it: a link's files, a public address, or a file of the
// database's own storage.
func dbImportFrom(link, bucket, path, url *string) map[string]any {
	switch {
	case url != nil:
		return map[string]any{"url": *url}
	case bucket != nil:
		return map[string]any{"bucket": *bucket, "path": *path}
	}
	return map[string]any{"link": *link, "path": *path}
}

// dbImportSources is how many places an import is asked to read from: a link, a public address, the database's storage. It is
// the API's own rule, which holds an import to one of them.
func dbImportSources(places ...*string) int {
	n := 0
	for _, p := range places {
		if p != nil {
			n++
		}
	}
	return n
}

type dbMoveInDumpArgs struct {
	Database string   `json:"database"`
	URL      *string  `json:"url"`
	Bucket   *string  `json:"bucket"`
	Path     *string  `json:"path"`
	Schemas  []string `json:"schemas"`
	ID       string   `json:"id"`
}

func (x *dbMoveInDumpArgs) check() error {
	switch {
	case strings.TrimSpace(x.Database) == "":
		return inputf("say which database")
	case x.ID != "":
		return nil
	case (x.URL == nil) == (x.Bucket == nil):
		return inputf("say where the dump is: url, or bucket and path")
	case x.Bucket != nil && x.Path == nil:
		return inputf("say which file of the bucket: path")
	}
	return nil
}

// move_in_dump: a database moved in by its dump, begun and waited for as an import is - or one begun before, by its id.
func dbMoveInDump(ctx context.Context, a *dbAPI, x *dbMoveInDumpArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	if x.ID != "" {
		return a.moveAgain(ctx, path+"/imports", "import", x.ID)
	}
	body := map[string]any{"from": dbImportFrom(nil, x.Bucket, x.Path, x.URL)}
	if len(x.Schemas) > 0 {
		body["schemas"] = x.Schemas
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/move-in/dump", nil, body)
	if err != nil {
		return nil, err
	}
	return a.moveEnded(ctx, path+"/imports", raw)
}

// move_in: a move-in begun, and waited for as an import is - or one begun before, by its id.
func dbMoveIn(ctx context.Context, a *dbAPI, x *dbMoveInArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	if x.ID != "" {
		return a.moveAgain(ctx, path+"/imports", "import", x.ID)
	}
	body := map[string]any{"from": dbImportFrom(x.Link, x.Bucket, x.Path, x.URL), "table": x.Table}
	if x.Format != nil {
		body["format"] = *x.Format
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/move-in", nil, body)
	if err != nil {
		return nil, err
	}
	return a.moveEnded(ctx, path+"/imports", raw)
}

// An export or an import begun before, by its id, as its list has it now - and waited for again where it runs. One the list does
// not hold is said so, as the API says a thing it does not find: not found.
func (a *dbAPI) moveAgain(ctx context.Context, list, what, id string) (any, error) {
	raw, err := a.get(ctx, list, nil)
	if err != nil {
		return nil, err
	}
	var listed struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &listed); err != nil {
		return nil, unreadable(err)
	}
	for _, item := range listed.Data {
		var one struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(item, &one) == nil && one.ID == id {
			return a.moveEnded(ctx, list, item)
		}
	}
	return nil, &api.Error{Status: http.StatusNotFound, Code: api.CodeNotFound, Detail: "no " + what + " of this database's newest has the id " + dbPrintable(id)}
}

// An export or an import as the tool answers it: once it has ended, its list read every dbMoveEvery for it for at most dbMoveWait
// - or, past that, as it stands then. A list that cannot be read on the way ends the wait with the run as it last stood, not
// with a failure: the run goes on whatever becomes of the waiting, and its id answers it again.
func (a *dbAPI) moveEnded(ctx context.Context, list string, began []byte) (any, error) {
	var now struct {
		ID    string `json:"id"`
		State string `json:"state"`
	}
	if err := json.Unmarshal(began, &now); err != nil || now.State != dbMoveRunning {
		return dbPlain(began, false)
	}
	last := json.RawMessage(began)
	until := time.Now().Add(dbMoveWait)
	for time.Now().Before(until) {
		select {
		case <-ctx.Done():
			return dbPlain(last, false)
		case <-time.After(dbMoveEvery):
		}
		raw, err := a.get(ctx, list, nil)
		if err != nil {
			return dbPlain(last, false)
		}
		var listed struct {
			Data []json.RawMessage `json:"data"`
		}
		if json.Unmarshal(raw, &listed) != nil {
			return dbPlain(last, false)
		}
		for _, item := range listed.Data {
			var one struct {
				ID    string `json:"id"`
				State string `json:"state"`
			}
			if json.Unmarshal(item, &one) == nil && one.ID == now.ID {
				last = item
				if one.State != dbMoveRunning {
					return dbPlain(last, false)
				}
			}
		}
	}
	return dbPlain(last, false)
}
