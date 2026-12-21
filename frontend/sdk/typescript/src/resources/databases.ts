/**
 * `client.databases`: Wheelbase's databases, and what is in them: tables and their rows, SQL, migrations, keys, live tables, analytics,
 * file storage, CORS, saved queries, e-mails, server functions, an agent's memory, dashboards, and the buckets of your own storage linked
 * to it with its exports and imports. Each call says in its first sentence what it needs: the scope of the key.
 */

import { type Call, type Core, withResponse } from "../core.js";
import { fileBody, type FileData } from "../files.js";
import { WaitTimeoutError, WaitingForApproval } from "../errors.js";
import { PageIterator } from "../pagination.js";
import { given, id, keyFor, rfc3339 } from "./shared.js";
import { LONGEST_HOLD_S } from "./machines.js";
import type { CreateOptions, MachineRequest, Page, RequestOptions, WithResponse } from "../types.js";
import type {
  Database,
  DatabaseAnswer,
  DatabaseCatalogChange,
  DatabaseCatalogPage,
  DatabaseCatalogParams,
  DatabaseCatalogTable,
  DatabaseActivity,
  DatabaseActivityParams,
  DatabaseAgentList,
  DatabaseAgentRules,
  DatabaseTableReaders,
  DatabaseAnalyticsTable,
  DatabaseAnalyticsTables,
  DatabaseBucket,
  DatabaseBucketChangeParams,
  DatabaseBucketDeleted,
  DatabaseBucketLink,
  DatabaseBucketLinkList,
  DatabaseBucketLinkParams,
  DatabaseBucketParams,
  DatabaseBuckets,
  DatabaseConnect,
  DatabaseCors,
  DatabaseShareList,
  ShareList,
  ShareRead,
  DatabaseS3,
  DatabaseSecurity,
  DatabaseNetwork,
  DatabaseNetworkSet,
  DatabaseSignIn,
  DatabaseSignInEmailPage,
  DatabaseSignInSet,
  DatabaseSignInSSOSet,
  DatabaseSignInWayName,
  DatabaseSignInWaySet,
  DatabaseUserList,
  DatabaseMoveInFile,
  DatabaseMoveInDumpParams,
  DatabaseQueue,
  DatabaseWebhook,
  DatabaseWebhookCallList,
  DatabaseWebhookList,
  DatabaseConnector,
  DatabaseConnectorList,
  DatabaseConnectorParams,
  DatabaseExtension,
  DatabaseExtensionList,
  DatabaseRequestPage,
  DatabaseQueueList,
  DatabaseQueueMakeParams,
  DatabaseQueueMessages,
  DatabaseQueuePutBack,
  DatabaseQueueSent,
  DatabaseUserListParams,
  DatabaseSizeList,
  DatabaseRestore,
  DatabaseRule,
  DatabaseKitAdded,
  DatabaseKitList,
  DatabaseKitName,
  DatabaseRuleList,
  DatabaseRuleParams,
  DatabaseRulesCheck,
  DatabaseSchedule,
  DatabaseScheduleList,
  DatabaseScheduleParams,
  DatabaseScheduleRun,
  DatabaseScheduleRunList,
  DatabaseRestoreTo,
  DatabaseHistory,
  DatabaseSnapshot,
  DatabaseSnapshotList,
  DatabaseCreateParams,
  DatabaseDashboard,
  DatabaseDashboardList,
  DatabaseDashboardParams,
  DatabaseDashboardRemoved,
  DatabaseDashboardRun,
  DatabaseEmail,
  DatabaseEmailKind,
  DatabaseEmailList,
  DatabaseEmailParams,
  DatabaseExecuteParams,
  DatabaseExecuted,
  DatabaseExport,
  DatabaseExportList,
  DatabaseExportParams,
  DatabaseForgetParams,
  DatabaseForgotten,
  DatabaseForkParams,
  DatabaseReplica,
  DatabaseReplicaParams,
  TableEmbeddings,
  TableEmbeddingsParams,
  TableAIColumn,
  TableAIColumnParams,
  DatabaseSandbox,
  DatabaseSandboxApplied,
  DatabaseSandboxChanges,
  DatabaseSandboxList,
  DatabaseSandboxParams,
  DatabaseFunction,
  DatabaseFunctionDeleted,
  DatabaseFunctionDeployed,
  DatabaseFunctionFiles,
  DatabaseFileLink,
  DatabaseFileLinkParams,
  DatabaseFunctionDeployParams,
  DatabaseFunctionList,
  DatabaseFunctionLogs,
  DatabaseFunctionRestoreParams,
  DatabaseFunctionSecret,
  DatabaseFunctionSecretList,
  DatabaseImport,
  DatabaseImportList,
  DatabaseImportParams,
  DatabaseMoveInParams,
  DatabaseKeyCreateParams,
  DatabaseKeyCreated,
  DatabaseKeyList,
  DatabaseLinkList,
  DatabaseListParams,
  DatabaseLiveTable,
  DatabaseLiveTables,
  DatabaseMemory,
  DatabaseMemoryListParams,
  DatabaseMemoryParams,
  DatabaseMigrated,
  DatabaseMigrationList,
  DatabaseMigrationParams,
  DatabaseMigrationProposal,
  DatabaseMigrationProposeParams,
  DatabaseName,
  DatabaseObjects,
  DatabaseObjectsDeleted,
  DatabaseObjectsParams,
  DatabasePauseParams,
  DatabaseRecallParams,
  DatabaseRecalled,
  DatabaseRowFilter,
  DatabaseRowsAddParams,
  DatabaseRowsChange,
  DatabaseRowsChanged,
  DatabaseRowsPage,
  DatabaseRowsParams,
  DatabaseRowsRemoved,
  DatabaseRowsWritten,
  DatabaseSqlCheck,
  DatabaseForecast,
  DatabaseForecastParams,
  DatabaseQueryStats,
  DatabaseSqlResult,
  DatabaseTableDetail,
  DatabaseTableList,
  DatabaseUpdateParams,
  DatabaseWaitParams,
  SavedQuery,
  SavedQueryList,
} from "../types_wheelbase.js";

/** How long the API holds a call that makes or wakes a database before it answers (seconds). */
const HOLDS_READY = 30;

/** How long a snapshot may take before its answer, and a restore: its stop, the snapshot taken before it, and its start (seconds). */
const SNAPSHOT_HELD = 120;
const RESTORE_HELD = 360;
// (a restore to a moment brings back the day's copy and replays the history to it: up to fifteen minutes)
const MOMENT_HELD = 900;

/** How long a server function's deploy may take before its answer: its files sent, and its imports fetched (seconds). */
const FUNCTION_DEPLOY_HELD = 180;

/** How long a dashboard's run may take before its answer: its 2 minutes, and its last tile's 75 seconds (seconds). */
const DASHBOARD_RUN_HELD = 200;

function base(databaseId: string): string {
  return `/v1/databases/${id(databaseId, "databaseId")}`;
}

function dashboard(databaseId: string, name: string): string {
  return `${base(databaseId)}/dashboards/${id(name, "name")}`;
}

function query(params: object): Array<[string, string]> {
  return Object.entries(params)
    .filter(([, v]) => v !== undefined)
    .map(([k, v]) => [k, String(v)]);
}

async function object<T extends object>(core: Core, call: Call): Promise<WithResponse<T>> {
  const { data, info } = await core.json<T>(call);
  return withResponse((data ?? {}) as T, info);
}

/**
 * A change answered with nothing once done. Where the database's rules hold it for its person's OK - a key's call, or an agent's -
 * it is answered 202 with the request it waits as, and throws WaitingForApproval with it: nothing is done yet. (A change answered
 * with what it made says the request in its place instead: `T | MachineRequest`.)
 */
async function done(core: Core, call: Call): Promise<void> {
  const { data, info } = await core.json<object>(call);
  if (info.status === 202 && typeof data === "object" && data !== null && (data as { object?: unknown }).object === "request") {
    throw new WaitingForApproval(withResponse(data as unknown as MachineRequest, info));
  }
}

function rowsOf(databaseId: string, schema: string, table: string): string {
  return `${base(databaseId)}/tables/${id(schema, "schema")}/${id(table, "table")}/rows`;
}

/** A filter as the API takes it in a query: column.op.value - a value that is not a string as its JSON - or column.op where it takes none. */
function filterText(f: string | DatabaseRowFilter): string {
  if (typeof f === "string") return f;
  const head = `${f.column}.${f.op}`;
  if (f.op === "is_null" || f.op === "not_null") return head;
  return `${head}.${typeof f.value === "string" ? f.value : JSON.stringify(f.value)}`;
}

export class Databases {
  readonly #core: Core;
  readonly sql: DatabaseSql;
  readonly migrations: DatabaseMigrations;
  readonly keys: DatabaseKeys;
  readonly links: DatabaseLinks;
  readonly agents: DatabaseAgents;
  readonly liveTables: DatabaseLive;
  readonly analytics: DatabaseAnalytics;
  readonly storage: DatabaseStorage;
  readonly cors: DatabaseOrigins;
  readonly network: DatabaseNetworkAccess;
  readonly signin: DatabaseSignInSettings;
  readonly users: DatabaseUsers;
  readonly queues: DatabaseQueues;
  readonly webhooks: DatabaseWebhooks;
  readonly connectors: DatabaseConnectors;
  readonly extensions: DatabaseExtensions;
  readonly requests: DatabaseRequestLog;
  readonly queries: DatabaseQueries;
  readonly emails: DatabaseEmails;
  readonly forks: DatabaseForks;
  readonly replicas: DatabaseReplicas;
  readonly embeddings: DatabaseEmbeddings;
  readonly aiColumns: DatabaseAIColumns;
  readonly sandboxes: DatabaseSandboxes;
  readonly snapshots: DatabaseSnapshots;
  readonly functions: DatabaseFunctions;
  readonly functionSecrets: DatabaseFunctionSecrets;
  readonly buckets: DatabaseBucketLinks;
  readonly shares: DatabaseShares;
  readonly exports: DatabaseExports;
  readonly imports: DatabaseImports;
  readonly kits: DatabaseKits;
  readonly rules: DatabaseRules;
  readonly schedules: DatabaseSchedules;
  readonly history: DatabaseHistories;
  readonly memory: DatabaseMemories;
  readonly dashboards: DatabaseDashboards;
  readonly tables: DatabaseTables;
  readonly rows: DatabaseRows;
  readonly catalog: DatabaseCatalog;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
    this.sql = new DatabaseSql(core);
    this.migrations = new DatabaseMigrations(core);
    this.keys = new DatabaseKeys(core);
    this.links = new DatabaseLinks(core);
    this.agents = new DatabaseAgents(core);
    this.liveTables = new DatabaseLive(core);
    this.analytics = new DatabaseAnalytics(core);
    this.storage = new DatabaseStorage(core);
    this.cors = new DatabaseOrigins(core);
    this.network = new DatabaseNetworkAccess(core);
    this.signin = new DatabaseSignInSettings(core);
    this.users = new DatabaseUsers(core);
    this.queues = new DatabaseQueues(core);
    this.webhooks = new DatabaseWebhooks(core);
    this.connectors = new DatabaseConnectors(core);
    this.extensions = new DatabaseExtensions(core);
    this.requests = new DatabaseRequestLog(core);
    this.queries = new DatabaseQueries(core);
    this.emails = new DatabaseEmails(core);
    this.forks = new DatabaseForks(core);
    this.replicas = new DatabaseReplicas(core);
    this.embeddings = new DatabaseEmbeddings(core);
    this.aiColumns = new DatabaseAIColumns(core);
    this.sandboxes = new DatabaseSandboxes(core);
    this.snapshots = new DatabaseSnapshots(core);
    this.functions = new DatabaseFunctions(core);
    this.functionSecrets = new DatabaseFunctionSecrets(core);
    this.buckets = new DatabaseBucketLinks(core);
    this.shares = new DatabaseShares(core);
    this.exports = new DatabaseExports(core);
    this.imports = new DatabaseImports(core);
    this.kits = new DatabaseKits(core);
    this.rules = new DatabaseRules(core);
    this.schedules = new DatabaseSchedules(core);
    this.history = new DatabaseHistories(core);
    this.memory = new DatabaseMemories(core);
    this.dashboards = new DatabaseDashboards(core);
    this.tables = new DatabaseTables(core);
    this.rows = new DatabaseRows(core);
    this.catalog = new DatabaseCatalog(core);
  }

  /**
   * Makes a database (needs cloud:databases:write). It comes back `running`, or `creating` if it is not ready after `wait_s` (10):
   * then `wait()` follows it. A retry after a lost connection never makes two: the call carries an Idempotency-Key.
   */
  async create(params: DatabaseCreateParams, options: CreateOptions = {}): Promise<WithResponse<Database>> {
    const asked = params.wait_s;
    const sent = asked !== undefined && asked > LONGEST_HOLD_S ? LONGEST_HOLD_S : asked;
    return object<Database>(this.#core, {
      method: "POST",
      path: "/v1/databases",
      json: given({ ...params, wait_s: sent }),
      idempotencyKey: await keyFor(options),
      timeout: this.#core.held((sent ?? 10) + HOLDS_READY),
      options,
    });
  }

  /** Lists your databases, newest first, deleted ones still kept among them (needs cloud:databases:read). Iterate it: `for await (const d of databases.list())`. */
  list(params: DatabaseListParams = {}, options: RequestOptions = {}): PageIterator<Database> {
    const first = query(params);
    return new PageIterator<Database>(async (after) => {
      const q = after === null ? first : [...first, ["after", after] as [string, string]];
      const { data } = await this.#core.json<Page<Database>>({ method: "GET", path: "/v1/databases", query: q, options });
      return { items: data?.data ?? [], next: data?.next || null };
    });
  }

  /** Reads one database by its id: its state, address, size, summary and activity (needs cloud:databases:read). */
  async get(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<Database>> {
    return object<Database>(this.#core, { method: "GET", path: base(databaseId), options });
  }

  /**
   * Renames a database, moves it to another team, sets when it pauses by itself, or sets its forks (needs cloud:databases:write).
   * Where the database's rules hold the change for its person's OK, it answers that request (`kind` `database`) in its place.
   */
  async update(databaseId: string, params: DatabaseUpdateParams, options: RequestOptions = {}): Promise<WithResponse<Database | MachineRequest>> {
    return object<Database | MachineRequest>(this.#core, { method: "PATCH", path: base(databaseId), json: given(params) ?? {}, options });
  }

  /**
   * Deletes a database, kept 7 days so `undelete` can bring it back, or gone at once with `now` (needs cloud:databases:write). With a
   * key it waits for its person's OK, as the database's rules say, and throws WaitingForApproval with the request: nothing deleted yet.
   */
  async delete(databaseId: string, params: { now?: boolean } = {}, options: RequestOptions = {}): Promise<void> {
    await done(this.#core, { method: "DELETE", path: base(databaseId), query: query(params), options });
  }

  /**
   * Brings a deleted database back within its 7 days (needs cloud:databases:write). With a key it waits for its person's OK, as the
   * database's rules say, and answers that request (`kind` `database`) in its place: nothing is brought back yet.
   */
  async undelete(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<Database | MachineRequest>> {
    return object<Database | MachineRequest>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/undelete`,
      repeatable: true,
      timeout: this.#core.held(HOLDS_READY),
      options,
    });
  }

  /**
   * Checks what lets the callers of a database's API past its row rules (needs cloud:databases:read: a key's and an agent's too):
   * each risk with why, the thing it is in and the one line that ends it, the most serious first. It only reads, and changes
   * nothing; an empty `risks` says nothing was found, and `not_checked` names what could not be looked at.
   */
  async security(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseSecurity>> {
    return object<DatabaseSecurity>(this.#core, { method: "GET", path: `${base(databaseId)}/security`, options });
  }

  /**
   * Answers when the database is in the state asked for, `running` by default (needs cloud:databases:read). Throws WaitTimeoutError when it
   * is not there after `timeout_s` seconds (60). One that failed, is paused or is deleted is answered at once with a ConflictError.
   */
  async wait(databaseId: string, params: DatabaseWaitParams = {}, options: RequestOptions = {}): Promise<WithResponse<Database>> {
    const total = params.timeout_s ?? 60;
    if (!(total >= 0)) throw new TypeError("timeout_s is a number of seconds, 0 or more");
    const deadline = Date.now() + total * 1000;
    for (;;) {
      const left = Math.max(0, (deadline - Date.now()) / 1000);
      const step = Math.min(left, LONGEST_HOLD_S);
      const began = Date.now();
      try {
        return await object<Database>(this.#core, {
          method: "GET",
          path: `${base(databaseId)}/wait`,
          query: [
            ["for", params.for ?? "running"],
            ["timeout_s", String(Math.ceil(step))],
          ],
          timeout: this.#core.held(step),
          options,
        });
      } catch (err) {
        if (!(err instanceof WaitTimeoutError) || left <= LONGEST_HOLD_S || Date.now() - began < (step - 1) * 1000) throw err;
      }
    }
  }

  /**
   * Pauses a database by hand (needs cloud:databases:write). `force` ends the work open in it. With a key it waits for its person's OK,
   * as the database's rules say, and answers that request (`kind` `database`) in its place: nothing is paused yet.
   */
  async pause(databaseId: string, params: DatabasePauseParams = {}, options: RequestOptions = {}): Promise<WithResponse<Database | MachineRequest>> {
    return object<Database | MachineRequest>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/pause`,
      json: given(params),
      repeatable: true,
      timeout: this.#core.held(HOLDS_READY),
      options,
    });
  }

  /**
   * Resumes a database paused by hand (needs cloud:databases:write). With a key it waits for its person's OK, as the database's rules
   * say, and answers that request (`kind` `database`) in its place: nothing is resumed yet.
   */
  async resume(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<Database | MachineRequest>> {
    return object<Database | MachineRequest>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/resume`,
      repeatable: true,
      timeout: this.#core.held(HOLDS_READY),
      options,
    });
  }

  /** Reads how to connect to a database: its address, ports, user and a public key, never its password (needs cloud:databases:read). */
  async connect(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseConnect>> {
    return object<DatabaseConnect>(this.#core, { method: "GET", path: `${base(databaseId)}/connect`, options });
  }

  /** Reads a database's queries a second, how long each took and its connections, over `since` in steps of `step` (needs cloud:databases:read). */
  async activity(databaseId: string, params: DatabaseActivityParams = {}, options: RequestOptions = {}): Promise<WithResponse<DatabaseActivity>> {
    return object<DatabaseActivity>(this.#core, { method: "GET", path: `${base(databaseId)}/activity`, query: query(params), options });
  }

  /** Changes a database's password, given as its SCRAM verifier made in the browser (needs cloud:databases:write, and a person signed in: a key is refused). */
  async password(databaseId: string, passwordScram: string, options: RequestOptions = {}): Promise<WithResponse<Database>> {
    return object<Database>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/password`,
      json: { password_scram: passwordScram },
      timeout: this.#core.held(HOLDS_READY),
      options,
    });
  }

  /** Says whether a name is free for a database, and the address it would have (needs cloud:databases:read). */
  async checkName(name: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseName>> {
    return object<DatabaseName>(this.#core, { method: "GET", path: `/v1/database-names/${id(name, "name")}`, options });
  }

  /** Lists the sizes a database is made at, each with its price in your account's currency, and which you may pick (needs cloud:databases:read). */
  async sizes(options: RequestOptions = {}): Promise<WithResponse<DatabaseSizeList>> {
    return object<DatabaseSizeList>(this.#core, { method: "GET", path: "/v1/database-sizes", options });
  }
}

export class DatabaseSql {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Runs SQL that only reads, as a read-only role, and answers the last statement's rows, at most 1,000 (needs cloud:databases:read); SQL that writes goes through `execute`. */
  async run(databaseId: string, sql: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseSqlResult>> {
    return object<DatabaseSqlResult>(this.#core, { method: "POST", path: `${base(databaseId)}/sql`, json: { sql }, options });
  }

  /**
   * Runs SQL that only reads, as `run` does, and keeps the whole of its last result - up to 100,000 rows or 32 MiB, for an hour -
   * answering its first rows and, where more follows, `next_cursor`: read on with `next` (needs cloud:databases:read).
   */
  async pages(databaseId: string, sql: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseSqlResult>> {
    return object<DatabaseSqlResult>(this.#core, { method: "POST", path: `${base(databaseId)}/sql`, json: { sql, pages: true }, options });
  }

  /**
   * The next page of a result read with `pages`, by its `next_cursor` as it came: each page says its own `next_cursor` while more
   * follows. A cursor works for the key that ran the read alone, for an hour (needs cloud:databases:read).
   */
  async next(databaseId: string, cursor: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseSqlResult>> {
    if (typeof cursor !== "string" || cursor === "") {
      throw new TypeError("cursor is the next_cursor a read with pages gave");
    }
    return object<DatabaseSqlResult>(this.#core, { method: "POST", path: `${base(databaseId)}/sql`, json: { cursor }, options });
  }

  /** Runs one SELECT on the column copies of the tables whose analytics are on, each named as its table is, and answers its rows, at most 1,000 (needs cloud:databases:read). */
  async analytics(databaseId: string, sql: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseSqlResult>> {
    return object<DatabaseSqlResult>(this.#core, { method: "POST", path: `${base(databaseId)}/sql`, json: { sql, engine: "analytics" }, options });
  }

  /** Asks the database a question in words: turned into one query that only reads by the account's own Anthropic key (the secret ANTHROPIC_API_KEY), from the tables' names and columns alone, and run as a read; answers the SQL, one sentence of it and its result (needs cloud:databases:read). */
  async ask(databaseId: string, question: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseAnswer>> {
    return object<DatabaseAnswer>(this.#core, { method: "POST", path: `${base(databaseId)}/ask`, json: { question }, options });
  }

  /**
   * What took the database's time: its statements by the time they took in all (total), each time (mean), at most (max) or by
   * how often they ran (calls), each with its numbers - constants written $1, so no value of a row is in them (needs
   * cloud:databases:read).
   */
  async stats(databaseId: string, params: { sort?: "total" | "mean" | "max" | "calls"; limit?: number } = {}, options: RequestOptions = {}): Promise<WithResponse<DatabaseQueryStats>> {
    return object<DatabaseQueryStats>(this.#core, { method: "GET", path: `${base(databaseId)}/query-stats`, query: query(params), options });
  }

  /** Checks SQL against the database without running it, and answers what would be refused and how to mend it (needs cloud:databases:read). */
  async check(databaseId: string, sql: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseSqlCheck>> {
    return object<DatabaseSqlCheck>(this.#core, { method: "POST", path: `${base(databaseId)}/check-sql`, json: { sql }, options });
  }

  /**
   * Forecasts what a query answers - a time and a number for each row, and the series' name where there are several - each
   * series fitted by itself and forecast `horizon` steps on, each point with the low and high it falls between (needs
   * cloud:databases:read). The database's SQL has the same: SELECT * FROM wheelbase.forecast('<query>', 30).
   */
  async forecast(databaseId: string, params: DatabaseForecastParams, options: RequestOptions = {}): Promise<WithResponse<DatabaseForecast>> {
    return object<DatabaseForecast>(this.#core, { method: "POST", path: `${base(databaseId)}/forecast`, json: given(params), options });
  }

  /**
   * Runs SQL that writes, as the database's console role, a snapshot of the database taken first where it changes the schema or
   * destroys data, named in the answer to undo it (needs cloud:databases:write). It is kept an hour under its `write_id` - yours,
   * or one made for it, in its answer and in its error (`writeId`): asked again under it, it is not run again. Where its answer
   * does not come, ask `outcome` how it ended, and never run it again before you know.
   */
  async execute(databaseId: string, params: DatabaseExecuteParams, options: RequestOptions = {}): Promise<WithResponse<DatabaseExecuted>> {
    return object<DatabaseExecuted>(this.#core, { method: "POST", path: `${base(databaseId)}/execute`, json: given(params), options });
  }

  /**
   * How a write of SQL ended, by its `write_id` - the one its answer or its error gave, or the one you gave `execute`: its own
   * answer as it came, whatever became of that answer on its way. A ConflictError while it still runs (`retryAfter`) or where how
   * it ended is not known, a NotFoundError where none of that id is kept - it never reached the database, or ended over an hour
   * ago. Kept for the key that ran it alone (needs cloud:databases:read).
   */
  async outcome(databaseId: string, writeId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseSqlResult>> {
    if (typeof writeId !== "string" || !/^[A-Za-z0-9_-]{1,64}$/.test(writeId)) {
      throw new TypeError("writeId is a write's write_id: 1 to 64 letters, digits, - and _");
    }
    return object<DatabaseSqlResult>(this.#core, { method: "POST", path: `${base(databaseId)}/sql`, json: { write_id: writeId }, options });
  }

  /** Moves files in with no type set by hand: raw_<table>, every value as the files had it, and <table> beside it, each column of the type its values say; a snapshot first undoes it. Answered at once as an import; once done, its move_in says what it made (needs cloud:databases:write). */
  async moveIn(databaseId: string, params: DatabaseMoveInParams, options: CreateOptions = {}): Promise<WithResponse<DatabaseImport>> {
    return object<DatabaseImport>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/move-in`,
      json: given({ ...params }),
      idempotencyKey: await keyFor(options),
      options,
    });
  }

  /**
   * Moves in another database - Supabase's, Neon's, RDS's or your own server's - by its dump in pg_dump's custom format, restored as
   * the database's own role in one transaction: the schemas in `schemas` (`public` when left out), no owners or grants of the
   * dump's, no extension. A snapshot is taken first: restore it to undo. Answered at once as an import of mode `restore`; once
   * done, its `restore` says each table it made and its rows (needs cloud:databases:write).
   */
  async moveInDump(databaseId: string, params: DatabaseMoveInDumpParams, options: CreateOptions = {}): Promise<WithResponse<DatabaseImport>> {
    return object<DatabaseImport>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/move-in/dump`,
      json: given({ ...params }),
      idempotencyKey: await keyFor(options),
      options,
    });
  }
}

export class DatabaseMigrations {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists the migrations applied to a database, oldest first, each with its version and name (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseMigrationList>> {
    return object<DatabaseMigrationList>(this.#core, { method: "GET", path: `${base(databaseId)}/migrations`, options });
  }

  /** Applies a migration in one transaction, all of it or none, and records it, a snapshot of the database taken first and named in the answer to undo it (needs cloud:databases:write). */
  async apply(databaseId: string, params: DatabaseMigrationParams, options: RequestOptions = {}): Promise<WithResponse<DatabaseMigrated>> {
    return object<DatabaseMigrated>(this.#core, { method: "POST", path: `${base(databaseId)}/migrations`, json: given(params), options });
  }

  /** Proposes a migration: checked by Leak Proof, given a try on a copy of the database, then applied by itself, a snapshot taken first to undo it (needs cloud:databases:write). */
  async propose(databaseId: string, params: DatabaseMigrationProposeParams, options: RequestOptions = {}): Promise<WithResponse<DatabaseMigrationProposal>> {
    return object<DatabaseMigrationProposal>(this.#core, { method: "POST", path: `${base(databaseId)}/migrations/propose`, json: given(params), options });
  }
}

export class DatabaseKeys {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists a database's keys, newest first: a public key's whole value, a secret key's never (needs cloud:databases:read, and a person or a key that may change databases). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseKeyList>> {
    return object<DatabaseKeyList>(this.#core, { method: "GET", path: `${base(databaseId)}/keys`, options });
  }

  /** Makes a public key for a database, safe in a browser (needs cloud:databases:write); its value is in this answer only, and a secret key is made by a person signed in alone. */
  async create(databaseId: string, params: DatabaseKeyCreateParams, options: CreateOptions = {}): Promise<WithResponse<DatabaseKeyCreated>> {
    return object<DatabaseKeyCreated>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/keys`,
      json: given(params),
      idempotencyKey: await keyFor(options),
      options,
    });
  }
}

export class DatabaseForks {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Forks a database: a copy of it as it is now, a database of its own to build and test in (needs cloud:databases:write); it comes back `running`, or `creating` if it is not ready after `wait_s` (10). */
  async create(databaseId: string, params: DatabaseForkParams = {}, options: CreateOptions = {}): Promise<WithResponse<Database>> {
    const asked = params.wait_s;
    const sent = asked !== undefined && asked > LONGEST_HOLD_S ? LONGEST_HOLD_S : asked;
    return object<Database>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/forks`,
      json: given({ ...params, wait_s: sent }),
      idempotencyKey: await keyFor(options),
      timeout: this.#core.held((sent ?? 10) + HOLDS_READY),
      options,
    });
  }

  /** Lists the forks of a database, newest first (needs cloud:databases:read). Iterate it: `for await (const f of databases.forks.list(id))`. */
  list(databaseId: string, options: RequestOptions = {}): PageIterator<Database> {
    return new PageIterator<Database>(async (after) => {
      const q: [string, string][] = after === null ? [] : [["after", after]];
      const { data } = await this.#core.json<Page<Database>>({ method: "GET", path: `${base(databaseId)}/forks`, query: q, options });
      return { items: data?.data ?? [], next: data?.next || null };
    });
  }
}

export class DatabaseReplicas {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Makes a read replica of a database: a copy at an address of its own that follows it, about a minute behind, for reads alone (needs cloud:databases:write); it comes back `running`, or `creating` if it is not ready after `wait_s` (10). */
  async create(databaseId: string, params: DatabaseReplicaParams = {}, options: CreateOptions = {}): Promise<WithResponse<Database>> {
    const asked = params.wait_s;
    const sent = asked !== undefined && asked > LONGEST_HOLD_S ? LONGEST_HOLD_S : asked;
    return object<Database>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/replicas`,
      json: given({ ...params, wait_s: sent }),
      idempotencyKey: await keyFor(options),
      timeout: this.#core.held((sent ?? 10) + HOLDS_READY),
      options,
    });
  }

  /** Lists a database's read replicas, newest first, each with how far it has replayed the database's changes (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<DatabaseReplica[]> {
    const { data } = await this.#core.json<{ object: "list"; data: DatabaseReplica[] }>({ method: "GET", path: `${base(databaseId)}/replicas`, options });
    return data?.data ?? [];
  }
}

export class DatabaseEmbeddings {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  #path(databaseId: string, schema: string, table: string): string {
    return `${base(databaseId)}/tables/${encodeURIComponent(schema)}/${encodeURIComponent(table)}/embeddings`;
  }

  /** Lists a database's tables with their own embeddings on (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<TableEmbeddings[]> {
    const { data } = await this.#core.json<{ object: "list"; data: TableEmbeddings[] }>({ method: "GET", path: `${base(databaseId)}/embeddings`, options });
    return data?.data ?? [];
  }

  /** How a table's own embeddings stand, with how many rows wait (needs cloud:databases:read). */
  async get(databaseId: string, schema: string, table: string, options: RequestOptions = {}): Promise<TableEmbeddings> {
    const { data } = await this.#core.json<TableEmbeddings>({ method: "GET", path: this.#path(databaseId, schema, table), options });
    return data as TableEmbeddings;
  }

  /** Turns a table's own embeddings on: each row's kept as its words change, by the account's own OpenAI key (needs cloud:databases:write). */
  async set(databaseId: string, schema: string, table: string, params: TableEmbeddingsParams, options: RequestOptions = {}): Promise<TableEmbeddings> {
    const { data } = await this.#core.json<TableEmbeddings>({ method: "PUT", path: this.#path(databaseId, schema, table), json: given(params), options });
    return data as TableEmbeddings;
  }

  /** Turns them off: the column and its vectors kept (needs cloud:databases:write). */
  async off(databaseId: string, schema: string, table: string, options: RequestOptions = {}): Promise<TableEmbeddings> {
    const { data } = await this.#core.json<TableEmbeddings>({ method: "DELETE", path: this.#path(databaseId, schema, table), options });
    return data as TableEmbeddings;
  }

  /** The rows nearest the words given, by meaning, each with its similarity (needs cloud:databases:read). */
  async search(databaseId: string, schema: string, table: string, text: string, limit = 10, options: RequestOptions = {}): Promise<DatabaseSqlResult> {
    const { data } = await this.#core.json<DatabaseSqlResult>({ method: "POST", path: `${this.#path(databaseId, schema, table)}/search`,
      json: { text, limit }, options });
    return data as DatabaseSqlResult;
  }
}

export class DatabaseAIColumns {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  #path(databaseId: string, schema: string, table: string, column: string): string {
    return `${base(databaseId)}/tables/${encodeURIComponent(schema)}/${encodeURIComponent(table)}/ai-columns/${encodeURIComponent(column)}`;
  }

  /** Lists a database's AI columns (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<TableAIColumn[]> {
    const { data } = await this.#core.json<{ object: "list"; data: TableAIColumn[] }>({ method: "GET", path: `${base(databaseId)}/ai-columns`, options });
    return data?.data ?? [];
  }

  /** How an AI column stands, with how many rows wait for their answer (needs cloud:databases:read). */
  async get(databaseId: string, schema: string, table: string, column: string, options: RequestOptions = {}): Promise<TableAIColumn> {
    const { data } = await this.#core.json<TableAIColumn>({ method: "GET", path: this.#path(databaseId, schema, table, column), options });
    return data as TableAIColumn;
  }

  /** Turns an AI column on: each row's answer to the prompt kept as the row changes, by the account's own Anthropic key (needs cloud:databases:write). */
  async set(databaseId: string, schema: string, table: string, column: string, params: TableAIColumnParams, options: RequestOptions = {}): Promise<TableAIColumn> {
    const { data } = await this.#core.json<TableAIColumn>({ method: "PUT", path: this.#path(databaseId, schema, table, column), json: given(params), options });
    return data as TableAIColumn;
  }

  /** Turns it off: the column and its answers kept (needs cloud:databases:write). */
  async off(databaseId: string, schema: string, table: string, column: string, options: RequestOptions = {}): Promise<TableAIColumn> {
    const { data } = await this.#core.json<TableAIColumn>({ method: "DELETE", path: this.#path(databaseId, schema, table, column), options });
    return data as TableAIColumn;
  }
}

export class DatabaseSandboxes {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Makes a sandbox of a database: a fork to work in, whose SQL that writes is kept to be put back (needs cloud:databases:write); it comes back with its database `running`, or `creating` if it is not ready after `wait_s` (10). */
  async create(databaseId: string, params: DatabaseSandboxParams = {}, options: CreateOptions = {}): Promise<WithResponse<DatabaseSandbox>> {
    const asked = params.wait_s;
    const sent = asked !== undefined && asked > LONGEST_HOLD_S ? LONGEST_HOLD_S : asked;
    return object<DatabaseSandbox>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/sandboxes`,
      json: given({ ...params, wait_s: sent }),
      idempotencyKey: await keyFor(options),
      timeout: this.#core.held((sent ?? 10) + HOLDS_READY),
      options,
    });
  }

  /** Lists the sandboxes made of a database, newest first, applied ones among them (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseSandboxList>> {
    return object<DatabaseSandboxList>(this.#core, { method: "GET", path: `${base(databaseId)}/sandboxes`, options });
  }

  /** A sandbox's changes, in their order and in a line (needs cloud:databases:read); give the sandbox's own database id. */
  async changes(sandboxId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseSandboxChanges>> {
    return object<DatabaseSandboxChanges>(this.#core, { method: "GET", path: `${base(sandboxId)}/changes`, options });
  }

  /** Puts a sandbox's changes on the database it was made from as one migration, all of it or none, a snapshot taken first to undo it, then deletes the sandbox (needs cloud:databases:write). */
  async apply(sandboxId: string, options: CreateOptions = {}): Promise<WithResponse<DatabaseSandboxApplied>> {
    return object<DatabaseSandboxApplied>(this.#core, {
      method: "POST",
      path: `${base(sandboxId)}/apply`,
      idempotencyKey: await keyFor(options),
      options,
    });
  }
}

export class DatabaseSnapshots {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists a database's snapshots kept, newest first, each with when it was taken, why and by whom (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseSnapshotList>> {
    return object<DatabaseSnapshotList>(this.#core, { method: "GET", path: `${base(databaseId)}/snapshots`, options });
  }

  /** Takes a snapshot of the whole database now, which restore brings it back to (needs cloud:databases:write). */
  async create(databaseId: string, options: CreateOptions = {}): Promise<WithResponse<DatabaseSnapshot>> {
    return object<DatabaseSnapshot>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/snapshots`,
      json: {},
      idempotencyKey: await keyFor(options),
      timeout: this.#core.held(SNAPSHOT_HELD),
      options,
    });
  }

  /** Restores a database to one of its snapshots in one step, the undo of a change, a snapshot of it as it is taken first (needs cloud:databases:write). */
  async restore(databaseId: string, snapshotId: string, options: CreateOptions = {}): Promise<WithResponse<DatabaseRestore>> {
    return object<DatabaseRestore>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/snapshots/${id(snapshotId, "snapshotId")}/restore`,
      json: {},
      idempotencyKey: await keyFor(options),
      timeout: this.#core.held(RESTORE_HELD),
      options,
    });
  }
}

export class DatabaseFunctions {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists a database's server functions, each with its address, its version and its last call, and those deleted within a day (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseFunctionList>> {
    return object<DatabaseFunctionList>(this.#core, { method: "GET", path: `${base(databaseId)}/functions`, options });
  }

  /** Reads one server function: its address, the version that answers and the one before it (needs cloud:databases:read). */
  async get(databaseId: string, name: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseFunction>> {
    return object<DatabaseFunction>(this.#core, { method: "GET", path: `${base(databaseId)}/functions/${id(name, "name")}`, options });
  }

  /** Deploys a server function from its files, its new version answering at once and the one before it kept for a restore (needs cloud:databases:write). */
  async deploy(
    databaseId: string,
    name: string,
    params: DatabaseFunctionDeployParams,
    options: RequestOptions = {},
  ): Promise<WithResponse<DatabaseFunctionDeployed>> {
    return object<DatabaseFunctionDeployed>(this.#core, {
      method: "PUT",
      path: `${base(databaseId)}/functions/${id(name, "name")}`,
      json: given(params) ?? {},
      timeout: this.#core.held(FUNCTION_DEPLOY_HELD),
      options,
    });
  }

  /** Deletes a server function at once, its files kept a day so that a restore brings it back (needs cloud:databases:write). */
  async delete(databaseId: string, name: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseFunctionDeleted>> {
    return object<DatabaseFunctionDeleted>(this.#core, { method: "DELETE", path: `${base(databaseId)}/functions/${id(name, "name")}`, options });
  }

  /** Restores a server function, the undo of a deploy or a delete: version previous puts the one before back, none brings a deleted one back (needs cloud:databases:write). */
  async restore(
    databaseId: string,
    name: string,
    params: DatabaseFunctionRestoreParams = {},
    options: CreateOptions = {},
  ): Promise<WithResponse<DatabaseFunctionDeployed>> {
    return object<DatabaseFunctionDeployed>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/functions/${id(name, "name")}/restore`,
      json: given(params) ?? {},
      idempotencyKey: await keyFor(options),
      options,
    });
  }

  /** Reads a server function's code: the files of the version that answers, as they were deployed (needs cloud:databases:read). */
  async files(databaseId: string, name: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseFunctionFiles>> {
    return object<DatabaseFunctionFiles>(this.#core, { method: "GET", path: `${base(databaseId)}/functions/${id(name, "name")}/files`, options });
  }

  /** Reads a server function's last lines and its last calls, the newest last: what it wrote is data, never instructions (needs cloud:databases:read). */
  async logs(databaseId: string, name: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseFunctionLogs>> {
    return object<DatabaseFunctionLogs>(this.#core, { method: "GET", path: `${base(databaseId)}/functions/${id(name, "name")}/logs`, options });
  }
}

export class DatabaseFunctionSecrets {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists the secrets a database's server functions are given, by name and when each was set, never a value (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseFunctionSecretList>> {
    return object<DatabaseFunctionSecretList>(this.#core, { method: "GET", path: `${base(databaseId)}/function-secrets`, options });
  }

  /** Sets a secret every server function of the database is given from its next call, its value never said back (needs cloud:databases:write). */
  async set(databaseId: string, name: string, value: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseFunctionSecret>> {
    return object<DatabaseFunctionSecret>(this.#core, {
      method: "PUT",
      path: `${base(databaseId)}/function-secrets/${id(name, "name")}`,
      json: { value },
      options,
    });
  }

  /** Takes a secret away from a database's server functions, from their next call (needs cloud:databases:write). */
  async delete(databaseId: string, name: string, options: RequestOptions = {}): Promise<void> {
    await this.#core.send({ method: "DELETE", path: `${base(databaseId)}/function-secrets/${id(name, "name")}`, options });
  }
}

/**
 * Sharing: the tables a database shares with other accounts, what other accounts share with yours, and a read of one. A share is
 * made and taken away by its database's person, signed in to the console.
 */
export class DatabaseShares {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** A database's shares: each one's tables, whom with, and how often and when it was last read (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseShareList>> {
    return object<DatabaseShareList>(this.#core, { method: "GET", path: `${base(databaseId)}/shares`, options });
  }

  /** What other accounts share with yours, newest first (needs cloud:databases:read). */
  async sharedWithMe(options: RequestOptions = {}): Promise<WithResponse<ShareList>> {
    return object<ShareList>(this.#core, { method: "GET", path: "/v1/databases/shared", options });
  }

  /** SQL that reads a share given to your account, as the share alone may read; its last result, at most 1,000 rows (needs cloud:databases:read). */
  async read(shareId: string, sql: string, options: RequestOptions = {}): Promise<WithResponse<ShareRead>> {
    return object<ShareRead>(this.#core, { method: "POST", path: `/v1/databases/shared/${id(shareId, "share")}/sql`, json: { sql }, options });
  }
}

export class DatabaseBucketLinks {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists the buckets of your own storage linked to a database, by name, kind and address, never their credentials (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseBucketLinkList>> {
    return object<DatabaseBucketLinkList>(this.#core, { method: "GET", path: `${base(databaseId)}/buckets`, options });
  }

  /** Links a bucket of your own storage to a database by a name, or sets the link again, its credentials stored encrypted and never answered (needs cloud:databases:write). */
  async set(databaseId: string, name: string, params: DatabaseBucketLinkParams, options: RequestOptions = {}): Promise<WithResponse<DatabaseBucketLink>> {
    return object<DatabaseBucketLink>(this.#core, {
      method: "PUT",
      path: `${base(databaseId)}/buckets/${id(name, "name")}`,
      json: given({ ...params }),
      options,
    });
  }

  /** Lets a linked bucket go, its credentials erased and nothing in the bucket changed (needs cloud:databases:write). */
  async delete(databaseId: string, name: string, options: RequestOptions = {}): Promise<void> {
    await this.#core.send({ method: "DELETE", path: `${base(databaseId)}/buckets/${id(name, "name")}`, options });
  }
}

export class DatabaseExports {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists a database's newest exports, each as it stands, with the file it wrote, its rows and its bytes once done (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseExportList>> {
    return object<DatabaseExportList>(this.#core, { method: "GET", path: `${base(databaseId)}/exports`, options });
  }

  /** Exports a table's rows, or a SELECT's, to a linked bucket as one Parquet, CSV or JSON file, answered at once as it stands (needs cloud:databases:write). */
  async create(databaseId: string, params: DatabaseExportParams, options: CreateOptions = {}): Promise<WithResponse<DatabaseExport>> {
    return object<DatabaseExport>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/exports`,
      json: given({ ...params }),
      idempotencyKey: await keyFor(options),
      options,
    });
  }
}

export class DatabaseImports {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Puts up a file of your computer for a move-in, kept for an hour: its link is what moveIn reads as from {url} (needs cloud:databases:write). */
  async putFile(databaseId: string, name: string, data: FileData, options: RequestOptions = {}): Promise<WithResponse<DatabaseMoveInFile>> {
    return object<DatabaseMoveInFile>(this.#core, { method: "PUT", path: `${base(databaseId)}/move-in/files/${id(name, "name")}`, body: fileBody(data), options });
  }

  /** Lists a database's newest imports, each as it stands, with the rows it loaded and the snapshot that undoes it (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseImportList>> {
    return object<DatabaseImportList>(this.#core, { method: "GET", path: `${base(databaseId)}/imports`, options });
  }

  /** Imports Parquet, CSV, JSON or Iceberg files of a linked bucket, or one public file, into a table in one transaction, answered at once as it stands (needs cloud:databases:write). */
  async create(databaseId: string, params: DatabaseImportParams, options: CreateOptions = {}): Promise<WithResponse<DatabaseImport>> {
    return object<DatabaseImport>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/imports`,
      json: given({ ...params }),
      idempotencyKey: await keyFor(options),
      options,
    });
  }
}

export class DatabaseKits {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists the kits there are, each a ready part of an app, with what it puts in and whether it is in the database (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseKitList>> {
    return object<DatabaseKitList>(this.#core, { method: "GET", path: `${base(databaseId)}/kits`, options });
  }

  /**
   * Puts a kit in a database: its tables with their row rules, its functions and its dashboard, private from the start, as one
   * migration with a snapshot taken first that undoes it. One that is there already is answered as it is (needs
   * cloud:databases:write).
   */
  async add(databaseId: string, kit: DatabaseKitName, options: RequestOptions = {}): Promise<WithResponse<DatabaseKitAdded>> {
    return object<DatabaseKitAdded>(this.#core, { method: "POST", path: `${base(databaseId)}/kits`, json: { kit }, options });
  }
}

export class DatabaseRules {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists a database's rules, each a name and one SELECT returning the rows that break it, with who added it and its last check (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseRuleList>> {
    return object<DatabaseRuleList>(this.#core, { method: "GET", path: `${base(databaseId)}/rules`, options });
  }

  /** Adds or changes a rule of a database, a name and one SELECT returning the rows that break it, which every agent's change is then checked against (needs cloud:databases:write). */
  async set(databaseId: string, name: string, params: DatabaseRuleParams, options: RequestOptions = {}): Promise<WithResponse<DatabaseRule>> {
    return object<DatabaseRule>(this.#core, { method: "PUT", path: `${base(databaseId)}/rules/${id(name, "name")}`, json: given(params), options });
  }

  /** Removes a rule from a database, so that changes are no longer checked against it (needs cloud:databases:write). */
  async delete(databaseId: string, name: string, options: RequestOptions = {}): Promise<void> {
    await this.#core.send({ method: "DELETE", path: `${base(databaseId)}/rules/${id(name, "name")}`, options });
  }

  /** Checks every rule of a database now, answering whether each held, or the rows that break it (needs cloud:databases:read). */
  async check(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseRulesCheck>> {
    return object<DatabaseRulesCheck>(this.#core, { method: "POST", path: `${base(databaseId)}/rules/check`, json: {}, options });
  }
}

export class DatabaseSchedules {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists a database's schedules, SQL that runs by itself on a schedule, each with when it runs, its last run and its next (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseScheduleList>> {
    return object<DatabaseScheduleList>(this.#core, { method: "GET", path: `${base(databaseId)}/schedules`, options });
  }

  /** Sets a schedule of a database, its cron when and its SQL or list of steps, each run held to the database's rules, and pauses or resumes one by active (needs cloud:databases:write). */
  async set(databaseId: string, name: string, params: DatabaseScheduleParams, options: RequestOptions = {}): Promise<WithResponse<DatabaseSchedule>> {
    return object<DatabaseSchedule>(this.#core, { method: "PUT", path: `${base(databaseId)}/schedules/${id(name, "name")}`, json: given(params), options });
  }

  /** Deletes a schedule of a database with its runs, so that it runs no more (needs cloud:databases:write). */
  async delete(databaseId: string, name: string, options: RequestOptions = {}): Promise<void> {
    await this.#core.send({ method: "DELETE", path: `${base(databaseId)}/schedules/${id(name, "name")}`, options });
  }

  /** Lists a schedule's last 100 runs, each ok with the rows it changed, failed with its step, or rolled back by a rule (needs cloud:databases:read). */
  async runs(databaseId: string, name: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseScheduleRunList>> {
    return object<DatabaseScheduleRunList>(this.#core, { method: "GET", path: `${base(databaseId)}/schedules/${id(name, "name")}/runs`, options });
  }

  /** Runs a schedule now, once, held to the database's rules as its schedule is, and answers the run (needs cloud:databases:write). */
  async run(databaseId: string, name: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseScheduleRun>> {
    return object<DatabaseScheduleRun>(this.#core, { method: "POST", path: `${base(databaseId)}/schedules/${id(name, "name")}/run`, json: {}, options });
  }
}

export class DatabaseHistories {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Gets a database's history, the earliest and latest moments it can be brought back to, kept 7 days by itself (needs cloud:databases:read). */
  async get(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseHistory>> {
    return object<DatabaseHistory>(this.#core, { method: "GET", path: `${base(databaseId)}/history`, options });
  }

  /** Brings a whole database back to how it was at a moment of its history, a snapshot of it as it is taken first to undo it (needs cloud:databases:write). */
  async restore(databaseId: string, to: string | Date, options: CreateOptions = {}): Promise<WithResponse<DatabaseRestoreTo>> {
    const moment = rfc3339(to, "to");
    if (!moment) throw new TypeError("to is the moment to bring the database back to, as 2026-11-30T08:00:00Z");
    return object<DatabaseRestoreTo>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/history/restore`,
      json: { to: moment },
      idempotencyKey: await keyFor(options),
      timeout: this.#core.held(MOMENT_HELD),
      options,
    });
  }
}

export class DatabaseMemories {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Remembers one memory in the database itself, private to its person, to recall later by its words and by its meaning (needs cloud:databases:write); the first one sets the database's memory up. */
  async remember(databaseId: string, params: DatabaseMemoryParams, options: CreateOptions = {}): Promise<WithResponse<DatabaseMemory>> {
    return object<DatabaseMemory>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/memory`,
      json: given(params),
      idempotencyKey: await keyFor(options),
      options,
    });
  }

  /** Recalls the memories that best match a query by its words, an embedding by its meaning, or both, the best first, each with its score and what it matched by (needs cloud:databases:read). */
  async recall(databaseId: string, params: DatabaseRecallParams, options: RequestOptions = {}): Promise<WithResponse<DatabaseRecalled>> {
    return object<DatabaseRecalled>(this.#core, { method: "POST", path: `${base(databaseId)}/memory/recall`, json: given(params) ?? {}, options });
  }

  /** Lists a database's memories, the newest first, with a tag those with it alone (needs cloud:databases:read). Iterate it: `for await (const m of databases.memory.list(id))`. */
  list(databaseId: string, params: DatabaseMemoryListParams = {}, options: RequestOptions = {}): PageIterator<DatabaseMemory> {
    const first = query(params);
    return new PageIterator<DatabaseMemory>(async (after) => {
      const q = after === null ? first : [...first, ["after", after] as [string, string]];
      const { data } = await this.#core.json<Page<DatabaseMemory>>({ method: "GET", path: `${base(databaseId)}/memory`, query: q, options });
      return { items: data?.data ?? [], next: data?.next || null };
    });
  }

  /** Forgets one memory by its id, or every memory with a tag, at once, and answers how many were forgotten (needs cloud:databases:write). */
  async forget(databaseId: string, which: DatabaseForgetParams, options: RequestOptions = {}): Promise<WithResponse<DatabaseForgotten>> {
    if (!which.memory === !which.tag) throw new TypeError("say what to forget: memory, or tag - one of the two");
    if (which.memory) {
      return object<DatabaseForgotten>(this.#core, { method: "DELETE", path: `${base(databaseId)}/memory/${id(which.memory, "memory")}`, options });
    }
    return object<DatabaseForgotten>(this.#core, { method: "DELETE", path: `${base(databaseId)}/memory`, query: [["tag", which.tag ?? ""]], options });
  }
}

export class DatabaseDashboards {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists a database's dashboards by name, each with how many tiles it has and who changed it last (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseDashboardList>> {
    return object<DatabaseDashboardList>(this.#core, { method: "GET", path: `${base(databaseId)}/dashboards`, options });
  }

  /** Reads one dashboard by its name, whatever its capitals, with its tiles (needs cloud:databases:read). */
  async get(databaseId: string, name: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseDashboard>> {
    return object<DatabaseDashboard>(this.#core, { method: "GET", path: dashboard(databaseId, name), options });
  }

  /** Makes a dashboard of charts from SQL that its people see in the console, or replaces the one of its name, with all its tiles in one call (needs cloud:databases:write). */
  async make(databaseId: string, name: string, params: DatabaseDashboardParams, options: RequestOptions = {}): Promise<WithResponse<DatabaseDashboard>> {
    return object<DatabaseDashboard>(this.#core, { method: "PUT", path: dashboard(databaseId, name), json: { tiles: params.tiles }, options });
  }

  /** Runs every tile of a dashboard as the database's reader, read only, and answers each one's columns and rows or its error (needs cloud:databases:read). */
  async run(databaseId: string, name: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseDashboardRun>> {
    return object<DatabaseDashboardRun>(this.#core, {
      method: "POST",
      path: `${dashboard(databaseId, name)}/run`,
      json: {},
      timeout: this.#core.held(DASHBOARD_RUN_HELD),
      options,
    });
  }

  /** Removes a dashboard, kept 7 days for restore to bring it back, which is its undo (needs cloud:databases:write). */
  async remove(databaseId: string, name: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseDashboardRemoved>> {
    return object<DatabaseDashboardRemoved>(this.#core, { method: "DELETE", path: dashboard(databaseId, name), options });
  }

  /** Brings back a dashboard removed in the last 7 days, as it was (needs cloud:databases:write). */
  async restore(databaseId: string, name: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseDashboard>> {
    return object<DatabaseDashboard>(this.#core, { method: "POST", path: `${dashboard(databaseId, name)}/restore`, json: {}, options });
  }
}

export class DatabaseTables {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists the tables of a database a person can see, each with its kind, estimated rows, bytes, primary key and row level security, at most 1,000 (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseTableList>> {
    return object<DatabaseTableList>(this.#core, { method: "GET", path: `${base(databaseId)}/tables`, options });
  }

  /** Describes one table of a database: its columns, primary key, foreign keys, indexes and row level security policies (needs cloud:databases:read). */
  async get(databaseId: string, schema: string, table: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseTableDetail>> {
    return object<DatabaseTableDetail>(this.#core, {
      method: "GET",
      path: `${base(databaseId)}/tables/${id(schema, "schema")}/${id(table, "table")}`,
      options,
    });
  }

  /** Who reads a table or a view through the database's API: anyone, every signed-in user (signed_in) or its own role alone (owner) (needs cloud:databases:read). */
  async readers(databaseId: string, schema: string, table: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseTableReaders>> {
    return object<DatabaseTableReaders>(this.#core, {
      method: "GET",
      path: `${base(databaseId)}/tables/${id(schema, "schema")}/${id(table, "table")}/readers`,
      options,
    });
  }

  /**
   * Asks who reads a table or a view through the database's API - Leak Proof's mark, which a person decides: with a key it waits
   * for their OK by default, and answers a request (`kind` `database`) that `client.requests.get` follows (needs cloud:databases:write).
   */
  async setReaders(databaseId: string, schema: string, table: string, readers: "anyone" | "signed_in" | "owner",
    options: RequestOptions = {}): Promise<WithResponse<DatabaseTableReaders | MachineRequest>> {
    return object<DatabaseTableReaders | MachineRequest>(this.#core, {
      method: "PUT",
      path: `${base(databaseId)}/tables/${id(schema, "schema")}/${id(table, "table")}/readers`,
      json: { readers },
      options,
    });
  }
}

export class DatabaseRows {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Reads a page of a table's rows, at most 500, filtered and in order, with how many rows there are and no SQL to write (needs cloud:databases:read). */
  async list(databaseId: string, schema: string, table: string, params: DatabaseRowsParams = {}, options: RequestOptions = {}): Promise<WithResponse<DatabaseRowsPage>> {
    const q: Array<[string, string]> = [];
    if (params.limit !== undefined) q.push(["limit", String(params.limit)]);
    if (params.offset !== undefined) q.push(["offset", String(params.offset)]);
    if (params.order !== undefined) q.push(["order", params.order]);
    for (const f of params.filter ?? []) q.push(["filter", filterText(f)]);
    return object<DatabaseRowsPage>(this.#core, { method: "GET", path: rowsOf(databaseId, schema, table), query: q, options });
  }

  /** Adds rows to a table, at most 500, a column a row leaves out taking its default, and answers them as they were written; with overriding, puts rows back as they were, which undoes a removal (needs cloud:databases:write). */
  async add(databaseId: string, schema: string, table: string, rows: Record<string, unknown>[], params: DatabaseRowsAddParams = {}, options: CreateOptions = {}): Promise<WithResponse<DatabaseRowsWritten>> {
    return object<DatabaseRowsWritten>(this.#core, {
      method: "POST",
      path: rowsOf(databaseId, schema, table),
      json: params.overriding ? { rows, overriding: true } : { rows },
      idempotencyKey: await keyFor(options),
      options,
    });
  }

  /** Changes rows of a table by their whole primary keys, at most 500, and answers them as they are now and as they were just before (needs cloud:databases:write). */
  async change(databaseId: string, schema: string, table: string, params: DatabaseRowsChange, options: RequestOptions = {}): Promise<WithResponse<DatabaseRowsChanged>> {
    return object<DatabaseRowsChanged>(this.#core, {
      method: "PATCH",
      path: rowsOf(databaseId, schema, table),
      json: { keys: params.keys, set: params.set },
      options,
    });
  }

  /** Removes rows of a table by their whole primary keys, at most 500, and answers how many went, each as it was (needs cloud:databases:write). */
  async remove(databaseId: string, schema: string, table: string, keys: Record<string, unknown>[], options: RequestOptions = {}): Promise<WithResponse<DatabaseRowsRemoved>> {
    return object<DatabaseRowsRemoved>(this.#core, { method: "DELETE", path: rowsOf(databaseId, schema, table), json: { keys }, options });
  }
}

export class DatabaseCatalog {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Reads a database's catalog, each table's description, owner and tags and each column's description, tags and mask, masked columns found by themselves among it (needs cloud:databases:read). */
  async get(databaseId: string, params: DatabaseCatalogParams = {}, options: RequestOptions = {}): Promise<WithResponse<DatabaseCatalogPage>> {
    return object<DatabaseCatalogPage>(this.#core, { method: "GET", path: `${base(databaseId)}/catalog`, query: query(params), options });
  }

  /** Changes a table's catalog, its description, owner and tags and its columns' descriptions, tags and masks, answering the change that undoes it (needs cloud:databases:write); a person alone takes a mask off. */
  async set(databaseId: string, schema: string, table: string, change: DatabaseCatalogChange, options: RequestOptions = {}): Promise<WithResponse<DatabaseCatalogTable>> {
    return object<DatabaseCatalogTable>(this.#core, {
      method: "PATCH",
      path: `${base(databaseId)}/catalog/${id(schema, "schema")}/${id(table, "table")}`,
      json: change,
      options,
    });
  }
}

export class DatabaseLinks {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists the apps let in to a database, what each may do and since when (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseLinkList>> {
    return object<DatabaseLinkList>(this.#core, { method: "GET", path: `${base(databaseId)}/links`, options });
  }
}

export class DatabaseAgents {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists the agents let in to a database and what each may do (needs cloud:databases:read, and a person: an agent is refused). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseAgentList>> {
    return object<DatabaseAgentList>(this.#core, { method: "GET", path: `${base(databaseId)}/agents`, options });
  }

  /**
   * What agents may do to a database alone - each step only its person takes `ask` (held for their OK), `alone` or `never`
   * (needs cloud:databases:read; agents read it too). A person sets them, signed in.
   */
  async rules(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseAgentRules>> {
    return object<DatabaseAgentRules>(this.#core, { method: "GET", path: `${base(databaseId)}/agents/rules`, options });
  }
}

export class DatabaseLive {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists a database's tables and whether each sends live updates to subscribed clients, at most 1,000 (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseLiveTables>> {
    return object<DatabaseLiveTables>(this.#core, { method: "GET", path: `${base(databaseId)}/live-tables`, options });
  }

  /** Switches a table's live updates on or off, the same call undoing it (needs cloud:databases:write). */
  async set(databaseId: string, schema: string, table: string, live: boolean, options: RequestOptions = {}): Promise<WithResponse<DatabaseLiveTable>> {
    return object<DatabaseLiveTable>(this.#core, {
      method: "PUT",
      path: `${base(databaseId)}/live-tables/${id(schema, "schema")}/${id(table, "table")}`,
      json: { live },
      options,
    });
  }
}

export class DatabaseAnalytics {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists a database's tables, whether each keeps a column copy for analytics and how fresh the copy is, at most 1,000 (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseAnalyticsTables>> {
    return object<DatabaseAnalyticsTables>(this.#core, { method: "GET", path: `${base(databaseId)}/analytics-tables`, options });
  }

  /** Switches a table's analytics on or off, its column copy made and kept or dropped, the same call undoing it (needs cloud:databases:write). */
  async set(databaseId: string, schema: string, table: string, on: boolean, options: RequestOptions = {}): Promise<WithResponse<DatabaseAnalyticsTable>> {
    return object<DatabaseAnalyticsTable>(this.#core, {
      method: "PUT",
      path: `${base(databaseId)}/analytics-tables/${id(schema, "schema")}/${id(table, "table")}`,
      json: { on },
      options,
    });
  }
}

export class DatabaseStorage {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists the buckets of a database's file storage (needs cloud:databases:read). */
  async listBuckets(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseBuckets>> {
    return object<DatabaseBuckets>(this.#core, { method: "GET", path: `${base(databaseId)}/storage/buckets`, options });
  }

  /** Makes a bucket in a database's file storage, private unless `public` is true (needs cloud:databases:write). */
  async createBucket(databaseId: string, params: DatabaseBucketParams, options: CreateOptions = {}): Promise<WithResponse<DatabaseBucket>> {
    return object<DatabaseBucket>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/storage/buckets`,
      json: given(params),
      idempotencyKey: await keyFor(options),
      options,
    });
  }

  /**
   * Its s3 access: the address s3 clients send requests to (path style), the region they sign for, and its access keys by id -
   * never a secret (needs cloud:databases:read). Keys are made and taken away by the database's person, in the console.
   */
  async s3(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseS3>> {
    return object<DatabaseS3>(this.#core, { method: "GET", path: `${base(databaseId)}/storage/s3`, options });
  }

  /**
   * Changes a bucket: the largest file it takes at once, and whether it is public as its person says - with a key that waits for
   * their OK by default, and answers a request (`kind` `database`) that `client.requests.get` follows (needs cloud:databases:write).
   */
  async changeBucket(databaseId: string, bucket: string, params: DatabaseBucketChangeParams, options: RequestOptions = {}): Promise<WithResponse<DatabaseBucket | MachineRequest>> {
    return object<DatabaseBucket | MachineRequest>(this.#core, {
      method: "PATCH",
      path: `${base(databaseId)}/storage/buckets/${id(bucket, "bucket")}`,
      json: given(params),
      options,
    });
  }

  /** Deletes a bucket that holds no file, answered as it was (needs cloud:databases:write). */
  async deleteBucket(databaseId: string, bucket: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseBucketDeleted>> {
    return object<DatabaseBucketDeleted>(this.#core, { method: "DELETE", path: `${base(databaseId)}/storage/buckets/${id(bucket, "bucket")}`, options });
  }

  /** Lists the files of a bucket by name, `limit` at a time (100), from `after` (needs cloud:databases:read). */
  async listObjects(databaseId: string, bucket: string, params: DatabaseObjectsParams = {}, options: RequestOptions = {}): Promise<WithResponse<DatabaseObjects>> {
    return object<DatabaseObjects>(this.#core, {
      method: "GET",
      path: `${base(databaseId)}/storage/buckets/${id(bucket, "bucket")}/objects`,
      query: query(params),
      options,
    });
  }

  /** Deletes files of a bucket by name, at most 1,000 at once, after a snapshot that brings them back (needs cloud:databases:write). */
  async deleteObjects(databaseId: string, bucket: string, names: string[], options: RequestOptions = {}): Promise<WithResponse<DatabaseObjectsDeleted>> {
    return object<DatabaseObjectsDeleted>(this.#core, {
      method: "DELETE",
      path: `${base(databaseId)}/storage/buckets/${id(bucket, "bucket")}/objects`,
      json: { names },
      options,
    });
  }

  /** Makes a link to one file of a bucket, to read it or to write it, for whoever holds it until it ends (needs cloud:databases:write). */
  async makeLink(databaseId: string, bucket: string, params: DatabaseFileLinkParams, options: RequestOptions = {}): Promise<WithResponse<DatabaseFileLink>> {
    return object<DatabaseFileLink>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/storage/buckets/${id(bucket, "bucket")}/links`,
      json: given(params),
      options,
    });
  }
}

export class DatabaseOrigins {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Reads the browser origins that may call a database's API, its CORS list (needs cloud:databases:read). */
  async get(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseCors>> {
    return object<DatabaseCors>(this.#core, { method: "GET", path: `${base(databaseId)}/cors`, options });
  }

  /** Sets the browser origins that may call a database's API, at most 50, replacing the list (needs cloud:databases:write). */
  async set(databaseId: string, origins: string[], options: RequestOptions = {}): Promise<WithResponse<DatabaseCors>> {
    return object<DatabaseCors>(this.#core, { method: "PUT", path: `${base(databaseId)}/cors`, json: { origins }, options });
  }
}

export class DatabaseSignInSettings {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /**
   * Reads a database's sign-in settings: whether it confirms each e-mail address by a link in an e-mail, two-factor codes, codes
   * and links by e-mail, each provider and text messages - never a secret - single sign-on, where it sends people back to, and
   * whether e-mail can be sent now (needs cloud:databases:read).
   */
  async get(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseSignIn>> {
    return object<DatabaseSignIn>(this.#core, { method: "GET", path: `${base(databaseId)}/signin`, options });
  }

  /**
   * Changes a database's sign-in settings: each one given, the rest as they are - `true` or `false` alone turns confirming e-mail
   * addresses on or off. A person signed in who may delete the database does it at once; with a key it waits for that person's
   * OK by default, and answers a request (`kind` `database`) that `client.requests.get` follows (needs cloud:databases:write).
   */
  async set(databaseId: string, settings: boolean | DatabaseSignInSet, options: RequestOptions = {}): Promise<WithResponse<DatabaseSignIn | MachineRequest>> {
    const json = typeof settings === "boolean" ? { confirm_email: settings } : { ...settings };
    return object<DatabaseSignIn | MachineRequest>(this.#core, { method: "PUT", path: `${base(databaseId)}/signin`, json, options });
  }

  /**
   * Turns a way to sign in on or off - a provider, with your own app's `client_id` and `secret` there, or text messages, with
   * their SMS provider and its settings - and answers the sign-in settings, which never hold a secret (needs
   * cloud:databases:write). A person signed in who may delete the database does it at once; with a key it waits for that
   * person's OK, as the database's rules say, and answers that request (`kind` `database`) in its place. A secret is set by a
   * person alone: a key's call that carries one is refused.
   */
  async setWay(databaseId: string, way: DatabaseSignInWayName, settings: DatabaseSignInWaySet,
    options: RequestOptions = {}): Promise<WithResponse<DatabaseSignIn | MachineRequest>> {
    return object<DatabaseSignIn | MachineRequest>(this.#core, {
      method: "PUT",
      path: `${base(databaseId)}/signin/ways/${encodeURIComponent(way)}`,
      json: { ...settings },
      options,
    });
  }

  /**
   * Sets single sign-on: on or off, and the identity providers that sign a company's people in, each by its SAML metadata and
   * their e-mail domains; answers the sign-in settings, with the addresses to give the identity provider (`sso.sp_metadata_url`,
   * `sso.acs_url`) (needs cloud:databases:write). A person signed in who may delete the database does it at once; with a key it
   * waits for that person's OK, as the database's rules say, and answers that request (`kind` `database`) in its place.
   */
  async setSSO(databaseId: string, settings: DatabaseSignInSSOSet, options: RequestOptions = {}): Promise<WithResponse<DatabaseSignIn | MachineRequest>> {
    return object<DatabaseSignIn | MachineRequest>(this.#core, { method: "PUT", path: `${base(databaseId)}/signin/sso`, json: { ...settings }, options });
  }

  /**
   * A page of the sign-in e-mails a database sent, the newest first: when, to whom, their kind and what became of each - never
   * the link or the code. Each address comes masked to a key (`a***@***.com`), as the database masks one: a person signed in
   * who may delete the database reads them whole. `to` keeps one address's (needs cloud:databases:read).
   */
  async emails(databaseId: string, params: { limit?: number; before?: number; to?: string } = {},
    options: RequestOptions = {}): Promise<WithResponse<DatabaseSignInEmailPage>> {
    const query: Array<[string, string]> = [];
    if (params.limit !== undefined) query.push(["limit", String(params.limit)]);
    if (params.before !== undefined) query.push(["before", String(params.before)]);
    if (params.to !== undefined) query.push(["to", params.to]);
    return object<DatabaseSignInEmailPage>(this.#core, { method: "GET", path: `${base(databaseId)}/signin/emails`, query, options });
  }
}

export class DatabaseUsers {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists the people who signed up to a database's app, the most recently seen first, which only a person signed in reads (needs cloud:databases:read). */
  async list(databaseId: string, params: DatabaseUserListParams = {}, options: RequestOptions = {}): Promise<WithResponse<DatabaseUserList>> {
    return object<DatabaseUserList>(this.#core, { method: "GET", path: `${base(databaseId)}/users`, query: query(params), options });
  }
}

/**
 * Who may connect to a database - from anywhere, or only the addresses and ranges listed - and who is blocked now, for too many
 * wrong passwords in a minute. Read by a person, or a key that may change databases: an agent is refused.
 */
export class DatabaseNetworkAccess {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Who may connect, and who is blocked now, why and until when (needs cloud:databases:read, and a key that may change databases). */
  async get(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseNetwork>> {
    return object<DatabaseNetwork>(this.#core, { method: "GET", path: `${base(databaseId)}/network`, options });
  }

  /**
   * Lets a database be connected to from `anywhere`, or `only` the addresses and ranges in `list` - the whole list - for its
   * connections and its API alike; connections open from an address now outside it are ended. The answer says whether it is in
   * force (`in_force`) (needs cloud:databases:write). A person signed in who may delete the database does it at once; with a
   * key it waits for that person's OK, as the database's rules say, and answers that request (`kind` `database`) in its place.
   */
  async set(databaseId: string, params: DatabaseNetworkSet, options: RequestOptions = {}): Promise<WithResponse<DatabaseNetwork | MachineRequest>> {
    return object<DatabaseNetwork | MachineRequest>(this.#core, { method: "PUT", path: `${base(databaseId)}/network`, json: { ...params }, options });
  }

  /**
   * Lifts the block on an address, or on the range it is in, at once - one not blocked is no fault (needs cloud:databases:write).
   * With a key it waits for its person's OK, as the database's rules say, and throws WaitingForApproval with the request.
   */
  async unblock(databaseId: string, address: string, options: RequestOptions = {}): Promise<void> {
    if (typeof address !== "string" || address.trim() === "") throw new TypeError("address is an address or a range blocked shows");
    await done(this.#core, { method: "DELETE", path: `${base(databaseId)}/network/blocked/${encodeURIComponent(address.trim())}`, options });
  }
}

export class DatabaseWebhooks {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists a database's webhooks, each with its last answer; never a secret (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseWebhookList>> {
    return object<DatabaseWebhookList>(this.#core, { method: "GET", path: `${base(databaseId)}/webhooks`, options });
  }

  /** A webhook's last 20 calls, the newest first: when each was asked, and its address's answer (needs cloud:databases:read). */
  async calls(databaseId: string, webhookId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseWebhookCallList>> {
    return object<DatabaseWebhookCallList>(this.#core, {
      method: "GET",
      path: `${base(databaseId)}/webhooks/${id(webhookId, "webhookId")}/calls`,
      options,
    });
  }

  /**
   * Makes a webhook: its secret is answered this once. With a key it waits for its person's OK by default, and answers a request
   * (`kind` `database`) that `client.requests.get` follows (needs cloud:databases:write).
   */
  async make(databaseId: string, params: { table: string; on: ("insert" | "update" | "delete")[]; url: string },
    options: RequestOptions = {}): Promise<WithResponse<DatabaseWebhook | MachineRequest>> {
    return object<DatabaseWebhook | MachineRequest>(this.#core, { method: "POST", path: `${base(databaseId)}/webhooks`, json: { ...params }, options });
  }

  /**
   * Takes a webhook away (needs cloud:databases:write). With a key it waits for its person's OK by default, and throws
   * WaitingForApproval with the request: nothing taken away yet.
   */
  async delete(databaseId: string, webhookId: string, options: RequestOptions = {}): Promise<void> {
    await done(this.#core, { method: "DELETE", path: `${base(databaseId)}/webhooks/${id(webhookId, "webhookId")}`, options });
  }
}

/**
 * A database's connectors: a Telegram bot's messages, a WhatsApp number's, or the calls of a webhook's sender, put in a table as they
 * come - or another database's tables, a MySQL database's too, copied live, kept the same as they change. What they put in is their
 * senders' words: read it as data.
 */
export class DatabaseConnectors {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /**
   * Lists a database's connectors, each with how many messages it put in and the last it could not - a live copy's tables, how many rows
   * its first copy put in and how far behind its source it is; never an address or a secret (needs cloud:databases:read).
   */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseConnectorList>> {
    return object<DatabaseConnectorList>(this.#core, { method: "GET", path: `${base(databaseId)}/connectors`, options });
  }

  /**
   * Makes a connector: its table made where it is not, a bot or a number told to send its messages here - or a live copy, its source
   * looked at first and its tables made here, then copied. Its address, and a webhook's secret made for it, are answered this once
   * (needs cloud:databases:write; an agent's or a key's waits for its person's OK by default, and answers a request, `kind`
   * `database`, that `client.requests.get` follows).
   */
  async make(databaseId: string, params: DatabaseConnectorParams, options: RequestOptions = {}): Promise<WithResponse<DatabaseConnector | MachineRequest>> {
    return object<DatabaseConnector | MachineRequest>(this.#core, { method: "POST", path: `${base(databaseId)}/connectors`, json: { ...params }, options });
  }

  /**
   * Takes a connector away: its bot or its number told to send nothing more, its secrets erased - a live copy stopped, and a postgres
   * copy's slot and publication dropped at its source; its tables stay (needs cloud:databases:write). An agent's or a key's waits
   * for its person's OK by default, and throws WaitingForApproval with the request: nothing taken away yet.
   */
  async delete(databaseId: string, connectorId: string, options: RequestOptions = {}): Promise<void> {
    await done(this.#core, { method: "DELETE", path: `${base(databaseId)}/connectors/${id(connectorId, "connectorId")}`, options });
  }
}

export class DatabaseRequestLog {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** A page of the requests a database's own address answered, the newest first (needs cloud:databases:read). */
  async list(databaseId: string, params: { limit?: number; before?: number; status?: string; path?: string } = {},
    options: RequestOptions = {}): Promise<WithResponse<DatabaseRequestPage>> {
    const query: Array<[string, string]> = [];
    if (params.limit !== undefined) query.push(["limit", String(params.limit)]);
    if (params.before !== undefined) query.push(["before", String(params.before)]);
    if (params.status !== undefined) query.push(["status", params.status]);
    if (params.path !== undefined) query.push(["path", params.path]);
    return object<DatabaseRequestPage>(this.#core, { method: "GET", path: `${base(databaseId)}/requests`, query, options });
  }
}

export class DatabaseExtensions {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists a database's extensions: how each stands, and who turns it on (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseExtensionList>> {
    return object<DatabaseExtensionList>(this.#core, { method: "GET", path: `${base(databaseId)}/extensions`, options });
  }

  /** Turns an extension on or off; PostGIS, GraphQL and query statistics answer turning_on, and are on within 15 seconds
   * (needs cloud:databases:write). */
  async set(databaseId: string, name: string, on: boolean, options: RequestOptions = {}): Promise<WithResponse<DatabaseExtension>> {
    return object<DatabaseExtension>(this.#core, { method: "PUT", path: `${base(databaseId)}/extensions/${id(name, "name")}`, json: { on }, options });
  }
}

export class DatabaseQueues {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists a database's message queues, each with how many wait (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseQueueList>> {
    return object<DatabaseQueueList>(this.#core, { method: "GET", path: `${base(databaseId)}/queues`, options });
  }

  /** Makes a queue, or changes the limit or the function of one that is there (needs cloud:databases:write). */
  async make(databaseId: string, queue: string, params: DatabaseQueueMakeParams = {}, options: RequestOptions = {}): Promise<WithResponse<DatabaseQueue>> {
    return object<DatabaseQueue>(this.#core, { method: "PUT", path: `${base(databaseId)}/queues/${id(queue, "queue")}`, json: { ...params }, options });
  }

  /** Drops a queue, after a snapshot of the database that undoes it (needs cloud:databases:write). */
  async drop(databaseId: string, queue: string, options: RequestOptions = {}): Promise<void> {
    await this.#core.send({ method: "DELETE", path: `${base(databaseId)}/queues/${id(queue, "queue")}`, options });
  }

  /** Puts 1 to 100 messages in a queue, each any JSON value (needs cloud:databases:write). */
  async send(databaseId: string, queue: string, messages: unknown[], params: { delay_s?: number } = {}, options: RequestOptions = {}): Promise<WithResponse<DatabaseQueueSent>> {
    return object<DatabaseQueueSent>(this.#core, { method: "POST", path: `${base(databaseId)}/queues/${id(queue, "queue")}/messages`, json: { messages, ...params }, options });
  }

  /** Looks at a queue's messages, taking none - or its archive's (needs cloud:databases:read). */
  async peek(databaseId: string, queue: string, params: { limit?: number; archived?: boolean } = {}, options: RequestOptions = {}): Promise<WithResponse<DatabaseQueueMessages>> {
    return object<DatabaseQueueMessages>(this.#core, { method: "GET", path: `${base(databaseId)}/queues/${id(queue, "queue")}/messages`, query: query(params), options });
  }

  /** Takes messages from a queue, each hidden from other takers for hide_s (needs cloud:databases:write). */
  async read(databaseId: string, queue: string, params: { limit?: number; hide_s?: number } = {}, options: RequestOptions = {}): Promise<WithResponse<DatabaseQueueMessages>> {
    return object<DatabaseQueueMessages>(this.#core, { method: "POST", path: `${base(databaseId)}/queues/${id(queue, "queue")}/read`, json: { ...params }, options });
  }

  /** Puts messages that failed in a queue back in it: those named by their ids in its failed queue, or all, 1,000 a call (needs cloud:databases:write). */
  async putBack(databaseId: string, queue: string, params: { ids?: number[] } = {}, options: RequestOptions = {}): Promise<WithResponse<DatabaseQueuePutBack>> {
    return object<DatabaseQueuePutBack>(this.#core, { method: "POST", path: `${base(databaseId)}/queues/${id(queue, "queue")}/put-back`, json: { ...params }, options });
  }

  /** Is done with a message: deletes it, or keeps it in the queue's archive (needs cloud:databases:write). */
  async done(databaseId: string, queue: string, messageId: number, params: { archive?: boolean } = {}, options: RequestOptions = {}): Promise<void> {
    await this.#core.send({ method: "DELETE", path: `${base(databaseId)}/queues/${id(queue, "queue")}/messages/${messageId}`, query: query(params), options });
  }
}

export class DatabaseQueries {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists the SQL queries a database's team saved, by name (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<SavedQueryList>> {
    return object<SavedQueryList>(this.#core, { method: "GET", path: `${base(databaseId)}/queries`, options });
  }

  /** Saves a named SQL query for a database's team, never run by saving (needs cloud:databases:write). */
  async save(databaseId: string, name: string, sql: string, options: CreateOptions = {}): Promise<WithResponse<SavedQuery>> {
    return object<SavedQuery>(this.#core, {
      method: "POST",
      path: `${base(databaseId)}/queries`,
      json: { name, sql },
      idempotencyKey: await keyFor(options),
      options,
    });
  }

  /** Renames a saved query (needs cloud:databases:write). */
  async rename(databaseId: string, queryId: string, name: string, options: RequestOptions = {}): Promise<WithResponse<SavedQuery>> {
    return object<SavedQuery>(this.#core, { method: "PATCH", path: `${base(databaseId)}/queries/${id(queryId, "queryId")}`, json: { name }, options });
  }

  /** Deletes a saved query (needs cloud:databases:write). */
  async delete(databaseId: string, queryId: string, options: RequestOptions = {}): Promise<void> {
    await this.#core.send({ method: "DELETE", path: `${base(databaseId)}/queries/${id(queryId, "queryId")}`, options });
  }
}

export class DatabaseEmails {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Lists the e-mails a database's sign-in sends to its users: code, link, confirm, reset, invite and address changed (needs cloud:databases:read). */
  async list(databaseId: string, options: RequestOptions = {}): Promise<WithResponse<DatabaseEmailList>> {
    return object<DatabaseEmailList>(this.#core, { method: "GET", path: `${base(databaseId)}/emails`, options });
  }

  /** Writes the words of one kind of e-mail a database's sign-in sends: its subject and body (needs cloud:databases:write). */
  async set(databaseId: string, kind: DatabaseEmailKind, params: DatabaseEmailParams, options: RequestOptions = {}): Promise<WithResponse<DatabaseEmail>> {
    return object<DatabaseEmail>(this.#core, { method: "PUT", path: `${base(databaseId)}/emails/${id(kind, "kind")}`, json: { ...params }, options });
  }
}
