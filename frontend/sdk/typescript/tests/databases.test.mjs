// Wheelbase's databases: each call goes to its route with what the API takes, a create carries an Idempotency-Key, a list
// pages, a wait asks again past the longest hold, and what a program may reach (Code Mode's index) leaves out a person's steps.

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import { ConflictError, NotFoundError, UnavailableError, WaitingForApproval, Wheelmachine } from "../dist/index.js";

const DB = "db_01jb2xk3n4p5q6r7s8t9v0w1x2";

/** A client whose calls are answered by `answer(method, path, query, body)` and recorded. */
function rig(answer) {
  const seen = [];
  const fetch = async (input, init = {}) => {
    const url = new URL(typeof input === "string" || input instanceof URL ? String(input) : input.url);
    const method = String(init.method ?? "GET").toUpperCase();
    // (a body that is not JSON - a file put up - is kept as its text)
    const text = init.body ? (typeof init.body === "string" ? init.body : new TextDecoder().decode(init.body)) : undefined;
    let body;
    try {
      body = text === undefined ? undefined : JSON.parse(text);
    } catch {
      body = text;
    }
    const headers = Object.fromEntries(new Headers(init.headers ?? {}).entries());
    seen.push({ method, path: url.pathname, query: Object.fromEntries(url.searchParams), body, headers });
    const [status, json] = answer(method, url.pathname, Object.fromEntries(url.searchParams), body);
    return new Response(status === 204 ? null : JSON.stringify(json ?? {}), { status, headers: { "content-type": "application/json" } });
  };
  const client = new Wheelmachine({ apiKey: "ak_live_test", baseURL: "https://api.example.test", fetch, maxRetries: 0 });
  return { client, seen, last: () => seen.at(-1) };
}

const ok = (json) => () => [200, json];

test("a database is made with an Idempotency-Key, and its calls go to its routes", async () => {
  const { client, last } = rig((method) => [method === "POST" ? 201 : 200, { id: DB, object: "database", state: "running" }]);
  const made = await client.databases.create({ name: "shop", place: "helsinki", cpus: 2 });
  assert.equal(made.id, DB);
  assert.equal(made.lastResponse.status, 201);
  assert.deepEqual([last().method, last().path], ["POST", "/v1/databases"]);
  assert.deepEqual(last().body, { name: "shop", place: "helsinki", cpus: 2 });
  assert.ok(last().headers["idempotency-key"]);
  await client.databases.create({ name: "shop", place: "helsinki", cpus: 2 }, { idempotencyKey: "mine" });
  assert.equal(last().headers["idempotency-key"], "mine");

  await client.databases.get(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}`]);
  await client.databases.update(DB, { name: "shop2", pause_after_s: null });
  assert.deepEqual([last().method, last().body], ["PATCH", { name: "shop2", pause_after_s: null }]);
  await client.databases.users.list(DB, { limit: 20, search: "ravi" });
  assert.deepEqual([last().method, last().path, last().query], ["GET", `/v1/databases/${DB}/users`, { limit: "20", search: "ravi" }]);
  await client.databases.queues.send(DB, "jobs", [{ job: 1 }], { delay_s: 5 });
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/queues/jobs/messages`, { messages: [{ job: 1 }], delay_s: 5 }]);
  await client.databases.queues.make(DB, "jobs", { tries: 5, alert: true });
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/queues/jobs`, { tries: 5, alert: true }]);
  await client.databases.queues.make(DB, "jobs", { function: "do-job", at_once: 10 });
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/queues/jobs`, { function: "do-job", at_once: 10 }]);
  await client.databases.queues.putBack(DB, "jobs", { ids: [11] });
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/queues/jobs/put-back`, { ids: [11] }]);
  await client.databases.imports.putFile(DB, "orders.csv", new TextEncoder().encode("id,total\n1,9.50\n"));
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/move-in/files/orders.csv`, "id,total\n1,9.50\n"]);
  await client.databases.queues.done(DB, "jobs", 7, { archive: true });
  assert.deepEqual([last().method, last().path, last().query], ["DELETE", `/v1/databases/${DB}/queues/jobs/messages/7`, { archive: "true" }]);
  await client.databases.delete(DB, { now: true });
  assert.deepEqual([last().method, last().path, last().query], ["DELETE", `/v1/databases/${DB}`, { now: "true" }]);
  await client.databases.undelete(DB);
  assert.deepEqual([last().method, last().path], ["POST", `/v1/databases/${DB}/undelete`]);
  await client.databases.pause(DB, { force: true });
  assert.deepEqual([last().path, last().body], [`/v1/databases/${DB}/pause`, { force: true }]);
  await client.databases.resume(DB);
  assert.equal(last().path, `/v1/databases/${DB}/resume`);
  await client.databases.connect(DB);
  assert.equal(last().path, `/v1/databases/${DB}/connect`);
  await client.databases.activity(DB, { since: "1h", step: "5m" });
  assert.deepEqual([last().path, last().query], [`/v1/databases/${DB}/activity`, { since: "1h", step: "5m" }]);
  await client.databases.password(DB, "SCRAM-SHA-256$4096:x");
  assert.deepEqual([last().path, last().body], [`/v1/databases/${DB}/password`, { password_scram: "SCRAM-SHA-256$4096:x" }]);
  await client.databases.checkName("shop");
  assert.equal(last().path, "/v1/database-names/shop");
});

test("a list comes page after page, with its filters", async () => {
  const pages = { undefined: { object: "list", data: [{ id: "db_a" }, { id: "db_b" }], next: "p2" }, p2: { object: "list", data: [{ id: "db_c" }], next: null } };
  const { client, seen } = rig((_m, _p, query) => [200, pages[query.after]]);
  const ids = [];
  for await (const d of client.databases.list({ place: "helsinki", limit: 2 })) ids.push(d.id);
  assert.deepEqual(ids, ["db_a", "db_b", "db_c"]);
  assert.deepEqual(seen.map((s) => s.query), [{ place: "helsinki", limit: "2" }, { place: "helsinki", limit: "2", after: "p2" }]);
});

test("a wait asks for whole seconds, whatever moment it is sent", async () => {
  const { client, last } = rig((_m, path) => (path.endsWith("/wait") ? [200, { id: DB, state: "running" }] : [200, {}]));
  const now = Date.now;
  let t = now();
  Date.now = () => (t += 1); // a millisecond goes by between any two looks at the clock
  try {
    await client.databases.wait(DB, { timeout_s: 5 });
  } finally {
    Date.now = now;
  }
  assert.equal(last().query.timeout_s, "5");
});

test("a wait asks for the state and says what it is told when the database cannot get there", async () => {
  const { client, last } = rig((_m, path) => (path.endsWith("/wait") ? [200, { id: DB, state: "running" }] : [200, {}]));
  const d = await client.databases.wait(DB, { timeout_s: 5 });
  assert.equal(d.state, "running");
  assert.deepEqual([last().path, last().query.for, last().query.timeout_s], [`/v1/databases/${DB}/wait`, "running", "5"]);
  await assert.rejects(client.databases.wait(DB, { timeout_s: -1 }), TypeError);
  const gone = rig(() => [409, { title: "Conflict", status: 409, code: "conflict", detail: "it is paused" }]);
  await assert.rejects(gone.client.databases.wait(DB, { for: "running" }), ConflictError);
  const none = rig(() => [404, { title: "Not found", status: 404, code: "not_found", detail: "no such database" }]);
  await assert.rejects(none.client.databases.get(DB), NotFoundError);
  await assert.rejects(none.client.databases.get(""), TypeError);
});

test("a write says its write_id, and a cut one whether it committed; how it ended is asked by that id", async () => {
  const cut = rig(() => [504, { title: "Timeout", status: 504, code: "timeout", write_id: "order-1", committed: true,
    detail: "the SQL ran past its 20 seconds and was stopped, but the transaction it was in committed all the same: what it wrote is kept - do not run it again" }]);
  const err = await cut.client.databases.sql.execute(DB, { sql: "update t set n = 1 where id = 1", write_id: "order-1" }).then(() => null, (e) => e);
  assert.ok(err instanceof UnavailableError, String(err));
  assert.deepEqual([err.status, err.writeId, err.committed], [504, "order-1", true]);
  const lost = rig(() => [504, { title: "Timeout", status: 504, code: "timeout", write_id: "wr_01jb2xk3n4p5q6r7s8t9v0w1x2", detail: "it may have run" }]);
  const unknown = await lost.client.databases.sql.execute(DB, { sql: "insert into t values (1)" }).then(() => null, (e) => e);
  assert.deepEqual([unknown.writeId, unknown.committed], ["wr_01jb2xk3n4p5q6r7s8t9v0w1x2", null]);
  const running = rig(() => [409, { title: "Conflict", status: 409, code: "conflict", retry_after_s: 1, write_id: "order-1",
    detail: "the write of this write_id is still running: ask again in a moment" }]);
  const still = await running.client.databases.sql.outcome(DB, "order-1").then(() => null, (e) => e);
  assert.ok(still instanceof ConflictError);
  assert.deepEqual([still.retryAfter, still.writeId, running.last().body], [1, "order-1", { write_id: "order-1" }]);
  const done = rig(ok({ object: "sql_result", write: true, as: "owner", command: "UPDATE 1", rows: [], error: null, write_id: "order-1" }));
  assert.equal((await done.client.databases.sql.outcome(DB, "order-1")).command, "UPDATE 1");
  const none = rig(() => [404, { title: "Not found", status: 404, code: "not_found", write_id: "order-2",
    detail: "no write of this write_id is kept: it never reached the database, or it ended over an hour ago" }]);
  await assert.rejects(none.client.databases.sql.outcome(DB, "order-2"), NotFoundError);
});

test("SQL is read, checked and written through its own routes, and a migration is applied with its name", async () => {
  const { client, last } = rig(ok({ object: "sql_result", rows: [[1]], error: null }));
  const read = await client.databases.sql.run(DB, "select 1");
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/sql`, { sql: "select 1" }]);
  assert.deepEqual(read.rows, [[1]]);
  await client.databases.sql.pages(DB, "select n from t");
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/sql`, { sql: "select n from t", pages: true }]);
  await client.databases.sql.next(DB, "c1");
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/sql`, { cursor: "c1" }]);
  await assert.rejects(client.databases.sql.next(DB, ""), TypeError);
  await client.databases.sql.check(DB, "drop table t");
  assert.deepEqual([last().path, last().body], [`/v1/databases/${DB}/check-sql`, { sql: "drop table t" }]);
  await client.databases.sql.execute(DB, { sql: "drop table t", confirm_destructive: true });
  assert.deepEqual([last().path, last().body], [`/v1/databases/${DB}/execute`, { sql: "drop table t", confirm_destructive: true }]);
  await client.databases.sql.execute(DB, { sql: "insert into t values (1)", write_id: "order-1" });
  assert.deepEqual([last().path, last().body], [`/v1/databases/${DB}/execute`, { sql: "insert into t values (1)", write_id: "order-1" }]);
  await client.databases.sql.outcome(DB, "order-1");
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/sql`, { write_id: "order-1" }]);
  for (const bad of ["", "a b", "x".repeat(65), 7]) {
    await assert.rejects(client.databases.sql.outcome(DB, bad), TypeError);
  }
  await client.databases.migrations.apply(DB, { name: "add_t", sql: "create table t (id int)" });
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/migrations`, { name: "add_t", sql: "create table t (id int)" }]);
  await client.databases.migrations.list(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/migrations`]);
  await client.databases.migrations.propose(DB, { name: "add_t", sql: "create table t (id int)", apply: false });
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/migrations/propose`,
    { name: "add_t", sql: "create table t (id int)", apply: false }]);
});

test("keys, links and agents", async () => {
  const { client, last } = rig(ok({ object: "list", data: [] }));
  await client.databases.keys.list(DB);
  assert.equal(last().path, `/v1/databases/${DB}/keys`);
  await client.databases.keys.create(DB, { kind: "public" });
  assert.deepEqual([last().method, last().body], ["POST", { kind: "public" }]);
  assert.ok(last().headers["idempotency-key"]);
  await client.databases.links.list(DB);
  assert.equal(last().path, `/v1/databases/${DB}/links`);
  await client.databases.agents.list(DB);
  assert.equal(last().path, `/v1/databases/${DB}/agents`);
  await client.databases.agents.rules(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/agents/rules`]);
  await client.databases.tables.readers(DB, "public", "products");
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/tables/public/products/readers`]);
  await client.databases.tables.setReaders(DB, "public", "products", "anyone");
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/tables/public/products/readers`, { readers: "anyone" }]);
});

test("live tables are listed and switched, a schema and a table kept whole in the path", async () => {
  const { client, last } = rig(ok({ object: "live_table", schema: "public", table: "my orders", live: true }));
  await client.databases.liveTables.list(DB);
  assert.equal(last().path, `/v1/databases/${DB}/live-tables`);
  const set = await client.databases.liveTables.set(DB, "public", "my orders", true);
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/live-tables/public/my%20orders`, { live: true }]);
  assert.equal(set.live, true);
  await client.databases.liveTables.set(DB, "public", "orders", false);
  assert.deepEqual(last().body, { live: false });
});

test("analytics tables are listed and switched, and a report runs on the copies", async () => {
  const { client, last } = rig(ok({ object: "analytics_table", schema: "public", table: "my events", on: true, state: "making" }));
  await client.databases.analytics.list(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/analytics-tables`]);
  const set = await client.databases.analytics.set(DB, "public", "my events", true);
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/analytics-tables/public/my%20events`, { on: true }]);
  assert.equal(set.on, true);
  await client.databases.analytics.set(DB, "public", "events", false);
  assert.deepEqual(last().body, { on: false });
  await client.databases.sql.analytics(DB, "select count(*) from events");
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/sql`, { sql: "select count(*) from events", engine: "analytics" }]);
  await client.databases.sql.execute(DB, { sql: "select 1", engine: "analytics" });
  assert.deepEqual([last().path, last().body], [`/v1/databases/${DB}/execute`, { sql: "select 1", engine: "analytics" }]);
});

test("storage: buckets are listed and made, and a bucket's files are listed a page at a time", async () => {
  const { client, last } = rig(ok({ object: "database_buckets", data: [] }));
  await client.databases.storage.listBuckets(DB);
  assert.equal(last().path, `/v1/databases/${DB}/storage/buckets`);
  await client.databases.storage.createBucket(DB, { name: "receipts", public: false, file_size_limit: 1000 });
  assert.deepEqual([last().method, last().body], ["POST", { name: "receipts", public: false, file_size_limit: 1000 }]);
  assert.ok(last().headers["idempotency-key"]);
  await client.databases.storage.listObjects(DB, "receipts", { limit: 10, after: "a.pdf" });
  assert.deepEqual([last().path, last().query], [`/v1/databases/${DB}/storage/buckets/receipts/objects`, { limit: "10", after: "a.pdf" }]);
  await client.databases.storage.changeBucket(DB, "receipts", { file_size_limit: null });
  assert.deepEqual([last().method, last().path, last().body], ["PATCH", `/v1/databases/${DB}/storage/buckets/receipts`, { file_size_limit: null }]);
  await client.databases.storage.deleteObjects(DB, "receipts", ["a.pdf"]);
  assert.deepEqual([last().method, last().path, last().body], ["DELETE", `/v1/databases/${DB}/storage/buckets/receipts/objects`, { names: ["a.pdf"] }]);
  await client.databases.storage.makeLink(DB, "receipts", { name: "a.pdf", for: "read", seconds: 60 });
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/storage/buckets/receipts/links`, { name: "a.pdf", for: "read", seconds: 60 }]);
  await client.databases.storage.deleteBucket(DB, "receipts");
  assert.deepEqual([last().method, last().path], ["DELETE", `/v1/databases/${DB}/storage/buckets/receipts`]);
});

test("CORS, saved queries and e-mails", async () => {
  const { client, last } = rig(ok({ object: "database_cors", origins: ["https://app.example.com"] }));
  await client.databases.cors.get(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/cors`]);
  await client.databases.cors.set(DB, ["https://app.example.com"]);
  assert.deepEqual([last().method, last().body], ["PUT", { origins: ["https://app.example.com"] }]);
  await client.databases.signin.get(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/signin`]);
  await client.databases.signin.set(DB, true);
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/signin`, { confirm_email: true }]);
  // (each setting given, as given - a null among them - and the rest left out)
  await client.databases.signin.set(DB, { two_factor: true, email_links: false, site_url: null });
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/signin`, { two_factor: true, email_links: false, site_url: null }]);
  await client.databases.signin.emails(DB, { limit: 20, before: 41, to: "ana@example.com" });
  assert.deepEqual([last().method, last().path, last().query], ["GET", `/v1/databases/${DB}/signin/emails`, { limit: "20", before: "41", to: "ana@example.com" }]);
  await client.databases.queries.list(DB);
  assert.equal(last().path, `/v1/databases/${DB}/queries`);
  await client.databases.queries.save(DB, "orders", "select * from orders");
  assert.deepEqual([last().method, last().body], ["POST", { name: "orders", sql: "select * from orders" }]);
  await client.databases.queries.rename(DB, "dbq_1", "all orders");
  assert.deepEqual([last().method, last().path, last().body], ["PATCH", `/v1/databases/${DB}/queries/dbq_1`, { name: "all orders" }]);
  await client.databases.queries.delete(DB, "dbq_1");
  assert.deepEqual([last().method, last().path], ["DELETE", `/v1/databases/${DB}/queries/dbq_1`]);
  await client.databases.emails.list(DB);
  assert.equal(last().path, `/v1/databases/${DB}/emails`);
  await client.databases.emails.set(DB, "invite", { subject: "Join", body: "Come in" });
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/emails/invite`, { subject: "Join", body: "Come in" }]);
});

test("the security check, a webhook's calls, a way to sign in, single sign-on and who may connect", async () => {
  const { client, last } = rig(ok({ object: "database_security", database: DB, summary: "Nothing found", risks: [], not_checked: [] }));
  const found = await client.databases.security(DB);
  assert.deepEqual([last().method, last().path, found.object, found.risks], ["GET", `/v1/databases/${DB}/security`, "database_security", []]);
  await client.databases.webhooks.calls(DB, "wh_01jb2xk3n4p5q6r7s8t9v0w1x2");
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/webhooks/wh_01jb2xk3n4p5q6r7s8t9v0w1x2/calls`]);
  // (a provider's client id with no secret: the one set is kept, as a key's call never carries one)
  await client.databases.signin.setWay(DB, "github", { on: true, client_id: "Iv1.0123456789abcdef" });
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/signin/ways/github`, { on: true, client_id: "Iv1.0123456789abcdef" }]);
  await client.databases.signin.setWay(DB, "phone", { on: false });
  assert.deepEqual([last().path, last().body], [`/v1/databases/${DB}/signin/ways/phone`, { on: false }]);
  const providers = [{ metadata_url: "https://idp.example.com/saml/metadata", domains: ["example.com"] }];
  await client.databases.signin.setSSO(DB, { on: true, providers });
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/signin/sso`, { on: true, providers }]);
  await client.databases.network.get(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/network`]);
  await client.databases.network.set(DB, { allow: "only", list: ["203.0.113.9", "198.51.100.0/24"] });
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/network`, { allow: "only", list: ["203.0.113.9", "198.51.100.0/24"] }]);
  // (a range's "/" is written %2F in its path, as blocked shows it; lifting one answers nothing)
  const { client: plain, last: lastPlain } = rig(() => [204, null]);
  assert.equal(await plain.databases.network.unblock(DB, "2001:db8::/48"), undefined);
  assert.deepEqual([lastPlain().method, lastPlain().path], ["DELETE", `/v1/databases/${DB}/network/blocked/2001%3Adb8%3A%3A%2F48`]);
  await assert.rejects(plain.databases.network.unblock(DB, " "), TypeError);
  // (another database moved in by its dump, made once under its key)
  const dump = { from: { url: "https://example.com/shop.dump" }, schemas: ["public", "shop"] };
  await client.databases.sql.moveInDump(DB, dump);
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/move-in/dump`, dump]);
  assert.ok(last().headers["idempotency-key"]);
});

test("forks", async () => {
  const { client, last } = rig(ok({ object: "list", data: [] }));
  await client.databases.forks.create(DB, { name: "trial" });
  assert.deepEqual([last().method, last().path, last().body.name], ["POST", `/v1/databases/${DB}/forks`, "trial"]);
  assert.ok(last().headers["idempotency-key"]);
  for await (const _ of client.databases.forks.list(DB)) break;
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/forks`]);
});

test("snapshots: listed, taken and restored through their own routes, a snapshot and a restore each with an Idempotency-Key", async () => {
  const { client, last } = rig(ok({ object: "list", data: [] }));
  await client.databases.snapshots.list(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/snapshots`]);
  await client.databases.snapshots.create(DB);
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/snapshots`, {}]);
  assert.ok(last().headers["idempotency-key"]);
  await client.databases.snapshots.restore(DB, "dbs_01jb2xk3n4p5q6r7s8t9v0w1x2", { idempotencyKey: "undo-1" });
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/snapshots/dbs_01jb2xk3n4p5q6r7s8t9v0w1x2/restore`, {}]);
  assert.equal(last().headers["idempotency-key"], "undo-1");
  await assert.rejects(client.databases.snapshots.restore(DB, ""), TypeError);
  await client.databases.history.get(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/history`]);
  await client.databases.history.restore(DB, "2026-11-30T08:00:00Z", { idempotencyKey: "moment-1" });
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/history/restore`, { to: "2026-11-30T08:00:00Z" }]);
  await client.databases.history.restore(DB, new Date(Date.UTC(2026, 10, 30, 8)));
  assert.deepEqual(last().body, { to: "2026-11-30T08:00:00Z" });
  await assert.rejects(client.databases.history.restore(DB, ""), TypeError);
});

test("server functions: deployed, read, deleted and restored through their own routes, a restore with an Idempotency-Key, and their secrets by name", async () => {
  const { client, last } = rig(ok({ object: "list", data: [] }));
  await client.databases.functions.list(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/functions`]);
  const files = { "index.ts": "export default { fetch: () => new Response(\"hi\") };" };
  await client.databases.functions.deploy(DB, "hello-world", { files, verify_jwt: false });
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/functions/hello-world`, { files, verify_jwt: false }]);
  await client.databases.functions.get(DB, "hello-world");
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/functions/hello-world`]);
  await client.databases.functions.delete(DB, "hello-world");
  assert.deepEqual([last().method, last().path], ["DELETE", `/v1/databases/${DB}/functions/hello-world`]);
  await client.databases.functions.restore(DB, "hello-world");
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/functions/hello-world/restore`, {}]);
  assert.ok(last().headers["idempotency-key"]);
  await client.databases.functions.restore(DB, "hello-world", { version: "previous" }, { idempotencyKey: "undo-2" });
  assert.deepEqual([last().body, last().headers["idempotency-key"]], [{ version: "previous" }, "undo-2"]);
  await client.databases.functions.files(DB, "hello-world");
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/functions/hello-world/files`]);
  await client.databases.functions.logs(DB, "hello-world");
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/functions/hello-world/logs`]);
  await assert.rejects(client.databases.functions.get(DB, ""), TypeError);

  await client.databases.functionSecrets.list(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/function-secrets`]);
  await client.databases.functionSecrets.set(DB, "STRIPE_KEY", "sk_test_value");
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/function-secrets/STRIPE_KEY`, { value: "sk_test_value" }]);
  await client.databases.functionSecrets.delete(DB, "STRIPE_KEY");
  assert.deepEqual([last().method, last().path], ["DELETE", `/v1/databases/${DB}/function-secrets/STRIPE_KEY`]);
});

test("open formats: linked buckets listed, set and let go by name, exports and imports listed and begun with an Idempotency-Key", async () => {
  const { client, last } = rig(ok({ object: "list", data: [] }));
  await client.databases.buckets.list(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/buckets`]);
  const link = { kind: "s3", url: "s3://acme-lake/wheelbase", region: "eu-central-1", key_id: "AKIDEXAMPLE", secret: "made-up" };
  await client.databases.buckets.set(DB, "lake", link);
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/buckets/lake`, link]);
  await client.databases.buckets.delete(DB, "lake");
  assert.deepEqual([last().method, last().path], ["DELETE", `/v1/databases/${DB}/buckets/lake`]);
  await assert.rejects(client.databases.buckets.delete(DB, ""), TypeError);
  await client.databases.exports.list(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/exports`]);
  const exported = { table: "orders", to: { link: "lake", path: "exports/orders.parquet" }, format: "parquet" };
  await client.databases.exports.create(DB, exported);
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/exports`, exported]);
  assert.ok(last().headers["idempotency-key"]);
  await client.databases.imports.list(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/imports`]);
  const imported = { from: { link: "lake", path: "events/2026-11-*.parquet" }, table: "events", mode: "create" };
  await client.databases.imports.create(DB, imported, { idempotencyKey: "import-1" });
  assert.deepEqual([last().method, last().path, last().body, last().headers["idempotency-key"]],
    ["POST", `/v1/databases/${DB}/imports`, imported, "import-1"]);
});

test("kits: listed, and put in by name, through their own routes", async () => {
  const { client, last } = rig(ok({ object: "list", data: [] }));
  await client.databases.kits.list(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/kits`]);
  await client.databases.kits.add(DB, "shop");
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/kits`, { kit: "shop" }]);
});

test("rules: listed, set, removed and checked through their own routes, a rule by its name", async () => {
  const { client, last } = rig(ok({ object: "list", data: [] }));
  await client.databases.rules.list(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/rules`]);
  await client.databases.rules.set(DB, "no_negative_totals", { sql: "select id, total from orders where total < 0", everyone: true });
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/rules/no_negative_totals`,
    { sql: "select id, total from orders where total < 0", everyone: true }]);
  await client.databases.rules.delete(DB, "no_negative_totals");
  assert.deepEqual([last().method, last().path], ["DELETE", `/v1/databases/${DB}/rules/no_negative_totals`]);
  await client.databases.rules.check(DB);
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/rules/check`, {}]);
  await assert.rejects(client.databases.rules.set(DB, "", { sql: "select 1" }), TypeError);
});

test("schedules: listed, set, paused, deleted, their runs read and one run now through their own routes, a schedule by its name", async () => {
  const { client, last } = rig(ok({ object: "list", data: [] }));
  await client.databases.schedules.list(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/schedules`]);
  await client.databases.schedules.set(DB, "nightly_rollup", { when: "0 2 * * *", sql: ["delete from orders_daily", "insert into orders_daily select 1"] });
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/schedules/nightly_rollup`,
    { when: "0 2 * * *", sql: ["delete from orders_daily", "insert into orders_daily select 1"] }]);
  await client.databases.schedules.set(DB, "nightly_rollup", { active: false });
  assert.deepEqual([last().method, last().body], ["PUT", { active: false }]);
  await client.databases.schedules.delete(DB, "nightly_rollup");
  assert.deepEqual([last().method, last().path], ["DELETE", `/v1/databases/${DB}/schedules/nightly_rollup`]);
  await client.databases.schedules.runs(DB, "nightly_rollup");
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/schedules/nightly_rollup/runs`]);
  await client.databases.schedules.run(DB, "nightly_rollup");
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/schedules/nightly_rollup/run`, {}]);
  await assert.rejects(client.databases.schedules.run(DB, ""), TypeError);
});

test("memory: remembered with an Idempotency-Key, recalled, listed page after page and forgotten by its id or a tag, through its own routes", async () => {
  const pages = { undefined: { object: "list", data: [{ id: "mem_a" }, { id: "mem_b" }], next: "mem_b" }, mem_b: { object: "list", data: [{ id: "mem_c" }], next: null } };
  const { client, seen, last } = rig((method, path, query) =>
    method === "GET" ? [200, pages[query.after]] : [method === "POST" && path.endsWith("/memory") ? 201 : 200, { object: "memory", id: "mem_a" }]);
  const made = await client.databases.memory.remember(DB, { text: "Ana wants euros", tags: ["ana"], embedding: [0.5, -1], ttl_s: 60 });
  assert.equal(made.lastResponse.status, 201);
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/memory`, { text: "Ana wants euros", tags: ["ana"], embedding: [0.5, -1], ttl_s: 60 }]);
  assert.ok(last().headers["idempotency-key"]);
  await client.databases.memory.recall(DB, { query: "currency", tags: ["ana"], limit: 3 });
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/memory/recall`, { query: "currency", tags: ["ana"], limit: 3 }]);
  const ids = [];
  for await (const m of client.databases.memory.list(DB, { tag: "ana" })) ids.push(m.id);
  assert.deepEqual(ids, ["mem_a", "mem_b", "mem_c"]);
  assert.deepEqual(seen.filter((s) => s.method === "GET").map((s) => s.query), [{ tag: "ana" }, { tag: "ana", after: "mem_b" }]);
  await client.databases.memory.forget(DB, { memory: "mem_a" });
  assert.deepEqual([last().method, last().path], ["DELETE", `/v1/databases/${DB}/memory/mem_a`]);
  await client.databases.memory.forget(DB, { tag: "trip" });
  assert.deepEqual([last().method, last().path, last().query], ["DELETE", `/v1/databases/${DB}/memory`, { tag: "trip" }]);
  await assert.rejects(client.databases.memory.forget(DB, {}), TypeError);
  await assert.rejects(client.databases.memory.forget(DB, { memory: "mem_a", tag: "trip" }), TypeError);
});

test("dashboards: listed, read, made whole, run, removed and restored through their own routes, a name in its path as one piece", async () => {
  const { client, last } = rig(ok({ object: "list", data: [] }));
  await client.databases.dashboards.list(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/dashboards`]);
  await client.databases.dashboards.get(DB, "Sales by day");
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/dashboards/Sales%20by%20day`]);
  const tiles = [{ title: "Orders", sql: "select day, orders from daily" }, { sql: "select count(*) from orders", kind: "number" }];
  await client.databases.dashboards.make(DB, "Sales", { tiles });
  assert.deepEqual([last().method, last().path, last().body], ["PUT", `/v1/databases/${DB}/dashboards/Sales`, { tiles }]);
  await client.databases.dashboards.run(DB, "Sales");
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/dashboards/Sales/run`, {}]);
  await client.databases.dashboards.remove(DB, "a/b");
  assert.deepEqual([last().method, last().path], ["DELETE", `/v1/databases/${DB}/dashboards/a%2Fb`]);
  await client.databases.dashboards.restore(DB, "Sales");
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/dashboards/Sales/restore`, {}]);
  await assert.rejects(client.databases.dashboards.get(DB, ""), TypeError);
});

test("tables and rows go to their own routes: a page's filters each in its query, rows added with an Idempotency-Key - or put back as they were - changed and removed by their keys", async () => {
  const seen = [];
  const fetch = async (input, init = {}) => {
    const url = new URL(typeof input === "string" || input instanceof URL ? String(input) : input.url);
    const method = String(init.method ?? "GET").toUpperCase();
    // (a body that is not JSON - a file put up - is kept as its text)
    const text = init.body ? (typeof init.body === "string" ? init.body : new TextDecoder().decode(init.body)) : undefined;
    let body;
    try {
      body = text === undefined ? undefined : JSON.parse(text);
    } catch {
      body = text;
    }
    seen.push({ method, path: url.pathname, query: url.searchParams, body, headers: Object.fromEntries(new Headers(init.headers ?? {}).entries()) });
    return new Response(JSON.stringify({ object: "table_rows" }), { status: method === "POST" ? 201 : 200, headers: { "content-type": "application/json" } });
  };
  const client = new Wheelmachine({ apiKey: "ak_live_test", baseURL: "https://api.example.test", fetch, maxRetries: 0 });
  const last = () => seen.at(-1);
  await client.databases.tables.list(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/tables`]);
  await client.databases.tables.get(DB, "public", "order lines");
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/tables/public/order%20lines`]);
  await client.databases.rows.list(DB, "public", "orders", {
    limit: 50, offset: 100, order: "made_at.desc",
    filter: ["name.eq.Ana", { column: "id", op: "in", value: [1, 2] }, { column: "note", op: "is_null" }, { column: "total", op: "gt", value: 10 }],
  });
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/tables/public/orders/rows`]);
  assert.deepEqual(last().query.getAll("filter"), ["name.eq.Ana", "id.in.[1,2]", "note.is_null", "total.gt.10"]);
  assert.deepEqual([last().query.get("limit"), last().query.get("offset"), last().query.get("order")], ["50", "100", "made_at.desc"]);
  const added = await client.databases.rows.add(DB, "public", "orders", [{ name: "Ana" }]);
  assert.equal(added.lastResponse.status, 201);
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/tables/public/orders/rows`, { rows: [{ name: "Ana" }] }]);
  assert.ok(last().headers["idempotency-key"]);
  await client.databases.rows.add(DB, "public", "orders", [{ id: 7, name: "Ana" }], { overriding: true });
  assert.deepEqual(last().body, { rows: [{ id: 7, name: "Ana" }], overriding: true });
  await client.databases.rows.change(DB, "public", "orders", { keys: [{ id: 1 }], set: { name: "Bo" } });
  assert.deepEqual([last().method, last().body], ["PATCH", { keys: [{ id: 1 }], set: { name: "Bo" } }]);
  await client.databases.rows.remove(DB, "public", "orders", [{ id: 1 }]);
  assert.deepEqual([last().method, last().path, last().body], ["DELETE", `/v1/databases/${DB}/tables/public/orders/rows`, { keys: [{ id: 1 }] }]);
  await assert.rejects(client.databases.rows.list(DB, "", "orders"), TypeError);
});

test("catalog: read a page at a time, and a table's change sent as it is, its names in the path", async () => {
  const { client, last } = rig(ok({ object: "catalog", data: [], found: [], next: null }));
  await client.databases.catalog.get(DB, { after: "public.orders", limit: 50 });
  assert.deepEqual([last().method, last().path, last().query], ["GET", `/v1/databases/${DB}/catalog`, { after: "public.orders", limit: "50" }]);
  await client.databases.catalog.set(DB, "public", "users", { description: "Our customers", columns: { email: { mask: "hash" } } });
  assert.deepEqual([last().method, last().path, last().body], ["PATCH", `/v1/databases/${DB}/catalog/public/users`,
    { description: "Our customers", columns: { email: { mask: "hash" } } }]);
  await assert.rejects(client.databases.catalog.set(DB, "", "users", {}), TypeError);
});

test("connectors: listed, made with what the API takes, and taken away by their ids", async () => {
  const { client, last } = rig((method) => [method === "POST" ? 201 : method === "DELETE" ? 204 : 200, { object: "connector", id: "cn_01jb2xk3n4p5q6r7s8t9v0w1x2" }]);
  await client.databases.connectors.list(DB);
  assert.deepEqual([last().method, last().path], ["GET", `/v1/databases/${DB}/connectors`]);
  const made = await client.databases.connectors.make(DB, { kind: "webhook", table: "public.orders_in", secret: "whsec_abc", replace: false });
  assert.equal(made.lastResponse.status, 201);
  assert.deepEqual([last().method, last().path, last().body], ["POST", `/v1/databases/${DB}/connectors`, { kind: "webhook", table: "public.orders_in", secret: "whsec_abc", replace: false }]);
  await client.databases.connectors.make(DB, { kind: "telegram", token: "123456:abc" });
  assert.deepEqual(last().body, { kind: "telegram", token: "123456:abc" });
  await client.databases.connectors.make(DB, { kind: "whatsapp", token: "EAAJabc", secret: "0f0f", phone_number_id: "106540352242922" });
  assert.deepEqual(last().body, { kind: "whatsapp", token: "EAAJabc", secret: "0f0f", phone_number_id: "106540352242922" });
  await client.databases.connectors.make(DB, { kind: "mysql", url: "mysql://copier:pw@db.example.com:3306/shop", tables: ["shop.orders"], schema: "shop" });
  assert.deepEqual(last().body, { kind: "mysql", url: "mysql://copier:pw@db.example.com:3306/shop", tables: ["shop.orders"], schema: "shop" });
  await client.databases.connectors.delete(DB, "cn_01jb2xk3n4p5q6r7s8t9v0w1x2");
  assert.deepEqual([last().method, last().path], ["DELETE", `/v1/databases/${DB}/connectors/cn_01jb2xk3n4p5q6r7s8t9v0w1x2`]);
});

test("a change its person's rules hold is never taken for done: the request in the answer's place, or WaitingForApproval", async () => {
  const request = { object: "request", id: "rq_00000000000000000000000002", kind: "database", state: "waiting", what: "Turn on two-step codes for shop",
    call: { method: "PUT", path: `/v1/databases/${DB}/signin`, body: { two_factor: true } } };
  const { client, seen, last } = rig(() => [202, request]);
  // (a change answered with what it made: the request in its place, as setReaders and changeBucket answer)
  const asked = await client.databases.signin.set(DB, { two_factor: true });
  assert.deepEqual([asked.object, asked.id, asked.state, asked.lastResponse.status], ["request", request.id, "waiting", 202]);
  assert.deepEqual([last().method, last().body], ["PUT", { two_factor: true }]);
  const renamed = await client.databases.update(DB, { name: "shop2" });
  assert.deepEqual([renamed.object, renamed.id], ["request", request.id]);
  // (a key's pause, resume and undelete wait for its person's OK too: the request, never a database said to be paused or back)
  for (const [call, path] of [
    [() => client.databases.pause(DB), `/v1/databases/${DB}/pause`],
    [() => client.databases.resume(DB), `/v1/databases/${DB}/resume`],
    [() => client.databases.undelete(DB), `/v1/databases/${DB}/undelete`],
  ]) {
    const held = await call();
    assert.deepEqual([held.object, held.id, held.state, held.lastResponse.status], ["request", request.id, "waiting", 202]);
    assert.deepEqual([last().method, last().path], ["POST", path]);
  }
  for (const [call, path] of [
    [() => client.databases.signin.setWay(DB, "google", { on: false }), `/v1/databases/${DB}/signin/ways/google`],
    [() => client.databases.signin.setSSO(DB, { on: false }), `/v1/databases/${DB}/signin/sso`],
    [() => client.databases.network.set(DB, { allow: "anywhere" }), `/v1/databases/${DB}/network`],
  ]) {
    const held = await call();
    assert.deepEqual([held.object, held.id, held.lastResponse.status, last().method, last().path], ["request", request.id, 202, "PUT", path]);
  }
  // (a change answered with nothing once done: held, it throws with the request, asked once)
  for (const [call, path] of [
    [() => client.databases.network.unblock(DB, "203.0.113.9"), `/v1/databases/${DB}/network/blocked/203.0.113.9`],
    [() => client.databases.delete(DB), `/v1/databases/${DB}`],
    [() => client.databases.webhooks.delete(DB, "wh_01jb2xk3n4p5q6r7s8t9v0w1x2"), `/v1/databases/${DB}/webhooks/wh_01jb2xk3n4p5q6r7s8t9v0w1x2`],
    [() => client.databases.connectors.delete(DB, "cn_01jb2xk3n4p5q6r7s8t9v0w1x2"), `/v1/databases/${DB}/connectors/cn_01jb2xk3n4p5q6r7s8t9v0w1x2`],
  ]) {
    const before = seen.length;
    await assert.rejects(call(), (e) => e instanceof WaitingForApproval && e.status === 202 && e.request.id === request.id && e.request.what === request.what);
    assert.deepEqual([seen.length - before, last().method, last().path], [1, "DELETE", path]);
  }
  // (done, a delete answers nothing and throws nothing)
  const { client: plain } = rig(() => [204, null]);
  assert.equal(await plain.databases.delete(DB), undefined);
});

test("Code Mode's list of calls has every database call a program may make, each with its scope in one line, and no person's step", () => {
  const api = JSON.parse(readFileSync(new URL("../scripts/code-api.json", import.meta.url), "utf8"));
  const paths = api.namespaces.map((n) => n.path);
  for (const p of ["databases", "databases.sql", "databases.migrations", "databases.keys", "databases.links", "databases.agents", "databases.liveTables", "databases.analytics", "databases.storage", "databases.cors", "databases.signin", "databases.webhooks", "databases.connectors", "databases.queries", "databases.emails", "databases.forks", "databases.snapshots", "databases.history", "databases.memory", "databases.dashboards", "databases.tables", "databases.rows", "databases.rules", "databases.schedules", "databases.functions", "databases.functionSecrets", "databases.buckets", "databases.exports", "databases.imports", "databases.catalog"]) {
    assert.ok(paths.includes(p), `${p} is a namespace of a program's wm`);
  }
  const main = api.namespaces.find((n) => n.path === "databases");
  for (const person of ["pause", "resume", "undelete", "password"]) assert.ok(!main.keep.includes(person), `${person} is a person's step`);
  // every public method of every class bound is a call a program has, or a call left out on purpose
  const client = new Wheelmachine({ apiKey: "ak_live_test", baseURL: "https://api.example.test" });
  for (const n of api.namespaces.filter((x) => x.path.startsWith("databases"))) {
    const object = n.path.split(".").reduce((o, k) => o[k], client);
    const methods = Object.getOwnPropertyNames(Object.getPrototypeOf(object)).filter((m) => m !== "constructor");
    for (const m of n.keep ?? methods) assert.equal(typeof object[m], "function", `${n.path}.${m}`);
    if (!n.keep) assert.ok(methods.length > 0);
  }
});
