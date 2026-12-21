// Sandboxes, jobs, file links, CI, CD and Code Mode: each call's method, path, query and body, against a stand-in that
// records them. The stand-in answers what the contract's examples look like, no more.

import assert from "node:assert/strict";
import http from "node:http";
import { test } from "node:test";

import { Wheelmachine } from "../dist/index.js";

const KEY = "ak_live_" + "b".repeat(40);
const M = "m_" + "a".repeat(26);
const SB = "m_" + "b".repeat(26);

async function rig(t, answer) {
  const seen = [];
  const server = http.createServer((req, res) => {
    const chunks = [];
    req.on("data", (c) => chunks.push(c));
    req.on("end", () => {
      const raw = Buffer.concat(chunks).toString();
      const url = new URL(req.url, "http://x");
      const call = { method: req.method, path: url.pathname, query: Object.fromEntries(url.searchParams), headers: req.headers, raw, json: () => JSON.parse(raw) };
      seen.push(call);
      const [status, body, type] = answer(call, seen) ?? [404, { code: "not_found", title: "Not found", status: 404 }];
      res.writeHead(status, { "content-type": type ?? (status >= 400 ? "application/problem+json" : "application/json") });
      res.end(status === 204 ? "" : typeof body === "string" ? body : JSON.stringify(body));
    });
  });
  await new Promise((ok) => server.listen(0, "127.0.0.1", ok));
  t.after(() => server.close());
  const client = new Wheelmachine({ apiKey: KEY, baseURL: `http://127.0.0.1:${server.address().port}`, maxRetries: 0 });
  client._sleep = async () => {};
  return { client, seen };
}

const sandbox = { object: "sandbox", id: SB, machine: M, name: "dev-sandbox", state: "running", agent: null, doing: "try 1", secrets: false, created_at: "2026-11-27T10:00:00Z" };

test("a sandbox is made from a machine's id or its name, with the task as what it is doing", async (t) => {
  const { client, seen } = await rig(t, (c) => {
    if (c.method === "GET" && c.path === "/v1/machines") return [200, { object: "list", data: [{ id: M, name: "dev" }], next: null }];
    if (c.method === "POST" && c.path === `/v1/machines/${M}/sandboxes`) return [201, sandbox];
  });
  const made = await client.sandboxes.create({ from: "dev", task: "try 1", secrets: false });
  assert.equal(made.id, SB);
  const post = seen.find((c) => c.method === "POST");
  assert.deepEqual(post.json(), { doing: "try 1", secrets: false });
  assert.match(post.headers["idempotency-key"], /./);
  await client.sandboxes.create({ from: M });
  assert.equal(seen.filter((c) => c.path === "/v1/machines").length, 1, "an id is not looked up");
  await assert.rejects(client.sandboxes.create({ from: "nope" }), /no machine of yours is named "nope"/);
  await assert.rejects(client.sandboxes.create({ from: "" }), TypeError);
});

test("a sandbox with no machine is made from the template in one call, and the template's are listed", async (t) => {
  const fromTemplate = { ...sandbox, machine: null, template: "default", name: "sandbox" };
  const { client, seen } = await rig(t, (c) => {
    if (c.method === "POST" && c.path === "/v1/sandboxes") return [201, fromTemplate];
    if (c.method === "GET" && c.path === "/v1/sandboxes") return [200, { object: "list", data: [fromTemplate] }];
  });
  const made = await client.sandboxes.create({ task: "try 1" });
  assert.equal(made.id, SB);
  assert.equal(made.machine, null);
  assert.equal(made.template, "default");
  const post = seen.find((c) => c.method === "POST");
  assert.deepEqual(post.json(), { doing: "try 1" });
  assert.match(post.headers["idempotency-key"], /./);
  assert.equal(seen.filter((c) => c.path === "/v1/machines").length, 0, "no machine is looked up");
  assert.equal((await client.sandboxes.list()).length, 1);
  await assert.rejects(client.sandboxes.create({ copy: "live" }), TypeError);
  await assert.rejects(client.sandboxes.create({ secrets: true }), TypeError);
});

test("a sandbox is made as copy asks, left to the API when it is not given, and one still being made is answered starting", async (t) => {
  const how = "made from its files: the programs it was running were not copied";
  let still = false;
  const { client, seen } = await rig(t, (c) => {
    if (c.method !== "POST" || c.path !== `/v1/machines/${M}/sandboxes`) return undefined;
    return still ? [202, { ...sandbox, state: "starting" }] : [201, { ...sandbox, live: false, copy: "files", how }];
  });
  const made = await client.sandboxes.create({ from: M, copy: "files" });
  assert.deepEqual(seen.at(-1).json(), { copy: "files" });
  assert.equal(made.copy, "files");
  assert.equal(made.how, how);
  await client.sandboxes.create({ from: M, task: "try 2" });
  assert.deepEqual(seen.at(-1).json(), { doing: "try 2" }, "copy is not sent when it is not given");
  // still being made as its wait ends: a sandbox, not an error
  still = true;
  const starting = await client.sandboxes.create({ from: M, copy: "live", wait_s: 5 });
  assert.deepEqual(seen.at(-1).json(), { copy: "live", wait_s: 5 });
  assert.equal(starting.lastResponse.status, 202);
  assert.equal(starting.state, "starting");
  assert.equal(starting.id, SB);
});

test("a sandbox's root and disk are sent as they are given, and left to the API when they are not", async (t) => {
  const { client, seen } = await rig(t, (c) => {
    if (c.method !== "POST" || c.path !== `/v1/machines/${M}/sandboxes`) return undefined;
    const asked = c.json();
    return [201, { ...sandbox, root: asked.root ?? false, disk_gb: asked.disk_gb ?? 20 }];
  });
  const made = await client.sandboxes.create({ from: M, root: true, disk_gb: 50 });
  assert.deepEqual(seen.at(-1).json(), { root: true, disk_gb: 50 });
  assert.equal(made.root, true);
  assert.equal(made.disk_gb, 50);
  await client.sandboxes.create({ from: M, root: false });
  assert.deepEqual(seen.at(-1).json(), { root: false }, "root false is sent: as its user, whatever its machine runs as");
  await client.sandboxes.create({ from: M });
  assert.deepEqual(seen.at(-1).json(), {}, "neither is sent when it is not given");
});

test("a sandbox is listed, got, run in, read, written, saved, rewound and deleted", async (t) => {
  const { client, seen } = await rig(t, (c) => {
    const p = c.path;
    if (p === `/v1/machines/${M}/sandboxes`) return [200, { object: "list", data: [sandbox] }];
    if (p === `/v1/sandboxes/${SB}` && c.method === "GET") return [200, sandbox];
    if (p === `/v1/sandboxes/${SB}` && c.method === "DELETE") return [204, ""];
    if (p === `/v1/machines/${SB}/exec`) return [200, { exit_code: 0, stdout: "ok\n", stderr: "", duration_ms: 5, truncated: false }];
    if (p === `/v1/machines/${SB}/files` && c.method === "GET") return [200, "hello", "application/octet-stream"];
    if (p === `/v1/machines/${SB}/files` && c.method === "PUT") return [204, ""];
    if (p === `/v1/sandboxes/${SB}/saves` && c.method === "POST") return [201, { object: "save", id: "sv_1", sandbox: SB, created_at: "2026-11-27T10:00:00Z", before_rewind: false }];
    if (p === `/v1/sandboxes/${SB}/saves`) return [200, { object: "list", data: [{ id: "sv_1" }] }];
    if (p === `/v1/sandboxes/${SB}/rewind`) return [200, { object: "rewound", sandbox: SB, save: "sv_1", before: { id: "sv_2" } }];
    if (p === `/v1/sandboxes/${SB}/changes`) return [200, { object: "changes", sandbox: SB, machine: M, repositories: [], files: [], truncated: false }];
    if (p === `/v1/sandboxes/${SB}/apply`) return [200, { object: "applied", sandbox: SB, machine: M, state: "checked", applied: [], conflicts: [], sandbox_deleted: false }];
    if (p === `/v1/sandboxes/${SB}/update`) return [200, { object: "update", sandbox: SB, machine: M, clean: false, updated: [], clashes: [{ path: "work/a", why: "both changed the same lines" }], message: "Updated, but 1 file clash" }];
    if (p === `/v1/machines/${M}/applies`) return [200, { object: "list", data: [{ object: "apply", id: "ap_1", state: "applied", can_undo: true }] }];
    if (p === `/v1/machines/${M}/applies/ap_1/undo`) return [200, { object: "undo", apply: "ap_1", state: "partly", restored: [], left: [{ path: "work/a", why: "changed since the apply" }] }];
  });
  assert.equal((await client.sandboxes.list(M)).length, 1);
  assert.equal((await client.sandboxes.get(SB)).doing, "try 1");
  const r = await client.sandboxes.run(SB, "npm test");
  assert.deepEqual(seen.at(-1).json(), { shell: "npm test" });
  assert.equal(r.exit_code, 0);
  await client.sandboxes.run(SB, ["ls", "-la"]);
  assert.deepEqual(seen.at(-1).json(), { command: ["ls", "-la"] });
  assert.equal(await client.sandboxes.readFile(SB, "work/a.txt"), "hello");
  assert.equal(seen.at(-1).query.path, "work/a.txt");
  await client.sandboxes.writeFile(SB, "work/b.txt", "text");
  assert.equal(seen.at(-1).raw, "text");
  assert.equal((await client.sandboxes.save(SB)).id, "sv_1");
  assert.equal((await client.sandboxes.saves(SB)).length, 1);
  assert.equal((await client.sandboxes.rewind(SB, "sv_1")).before.id, "sv_2");
  assert.deepEqual(seen.at(-1).json(), { save: "sv_1" });
  await client.sandboxes.changes(SB, { diff: false });
  assert.equal(seen.at(-1).query.diff, "false");
  await client.sandboxes.apply(SB, { dry_run: true, on_conflict: "machine", choose: { "work/a": "both" } });
  assert.deepEqual(seen.at(-1).json(), { dry_run: true, on_conflict: "machine", choose: { "work/a": "both" } });
  await client.sandboxes.keep(SB);
  assert.deepEqual(seen.at(-1).json(), { keep: true });
  const updated = await client.sandboxes.update(SB);
  assert.equal(seen.at(-1).path, `/v1/sandboxes/${SB}/update`);
  assert.equal(updated.clean, false);
  assert.equal(updated.clashes[0].path, "work/a");
  assert.equal((await client.sandboxes.applies(M))[0].id, "ap_1");
  const undone = await client.sandboxes.undo(M, "ap_1", { putBack: ["work/a"] });
  assert.deepEqual(seen.at(-1).json(), { put_back: ["work/a"] });
  assert.equal(undone.left[0].why, "changed since the apply");
  await client.sandboxes.delete(SB);
  assert.equal(seen.at(-1).method, "DELETE");
});

test("jobs start, are read (waiting for the end when asked), listed and stopped; file links are made once", async (t) => {
  let reads = 0;
  const job = (state) => ({ object: "job", id: "job_" + "a".repeat(26), machine: SB, command: ["sleep"], state, exit_code: state === "running" ? null : 0, started_at: "x", ended_at: null, log_bytes: 3, log: "abc", offset: 0, next_offset: 3 });
  const { client, seen } = await rig(t, (c) => {
    if (c.method === "POST" && c.path === `/v1/machines/${SB}/jobs`) return [201, job("running")];
    if (c.method === "GET" && c.path.startsWith(`/v1/machines/${SB}/jobs/job_`)) { reads++; return [200, job(c.query.wait_s ? "exited" : "running")]; }
    if (c.path === `/v1/machines/${SB}/jobs`) return [200, { object: "list", data: [job("exited")] }];
    if (c.path.endsWith("/stop")) return [200, job("stopped")];
    if (c.path === `/v1/machines/${SB}/transfers`) return [201, { object: "transfer", url: "https://x/t", method: c.json().method, machine: SB, path: c.json().path, archive: null, expires_at: "x", most_bytes: null }];
  });
  const j = await client.jobs.start(SB, { shell: "sleep 1" });
  assert.deepEqual(seen.at(-1).json(), { shell: "sleep 1" });
  assert.equal(j.state, "running");
  await assert.rejects(client.jobs.start(SB, {}), TypeError);
  const done = await client.jobs.get(SB, j.id, { wait_s: 30, max_bytes: 100 });
  assert.equal(done.state, "exited");
  assert.equal(reads, 1, "one call: the API does the waiting");
  assert.equal(seen.at(-1).query.max_bytes, "100");
  assert.equal(seen.at(-1).query.wait_s, "30", "wait_s goes to the route");
  reads = 0;
  assert.equal((await client.jobs.get(SB, j.id)).state, "running", "no wait_s: one look");
  assert.equal((await client.jobs.list(SB)).length, 1);
  assert.equal((await client.jobs.stop(SB, j.id)).state, "stopped");
  const up = await client.files.uploadLink(SB, "work/x", { expires_in_s: 60 });
  assert.deepEqual(seen.at(-1).json(), { path: "work/x", method: "PUT", expires_in_s: 60 });
  assert.equal(up.method, "PUT");
  const down = await client.files.downloadLink(SB, "work", { archive: "tar.gz" });
  assert.deepEqual(seen.at(-1).json(), { path: "work", method: "GET", archive: "tar.gz" });
  assert.equal(down.method, "GET");
});

test("CI reads repos and runs, starts, waits to the end, reads a log, cancels, runs again and starts one that waits", async (t) => {
  const R = "cir_" + "a".repeat(26);
  const C = "ci_" + "a".repeat(26);
  const SHA = "f".repeat(40);
  let waits = 0;
  const run = (state) => ({ object: "ci_run", id: R, ci_repo: C, repo: "o/n", state, commit: SHA, steps: { total: 4, passed: waits, failed: 0, reused: 0 }, failures: [] });
  const { client, seen } = await rig(t, (c) => {
    if (c.method === "POST" && c.path === "/v1/ci/repos") return [201, { id: C }];
    if (c.method === "DELETE" && c.path === `/v1/ci/repos/${C}`) return [204, ""];
    if (c.method === "POST" && c.path === `/v1/ci/repos/${C}/refresh`) return [202, { id: C, worker: { state: "warming" } }];
    if (c.method === "PATCH" && c.path === `/v1/ci/repos/${C}`) return [200, { id: C, timeout: "1h" }];
    if (c.method === "GET" && c.path === `/v1/ci/repos/${C}/days`) return [200, { object: "ci_days", ci_repo: C, runs: 3, errors: 1, error_causes: { copy: 1 }, days: [{ day: "2026-12-10", runs: 3 }] }];
    if (c.path === "/v1/ci/repos") return [200, { object: "list", data: [{ id: C }], next: null }];
    if (c.path === `/v1/ci/repos/${C}`) return [200, { id: C }];
    if (c.method === "GET" && c.path === "/v1/ci/runs") return [200, { object: "list", data: [run("passed")], next: null }];
    if (c.method === "POST" && c.path === "/v1/ci/runs") return [201, run("queued")];
    if (c.path === `/v1/ci/runs/${R}/wait`) return [200, run(++waits < 3 ? "running" : "failed")];
    if (c.path === `/v1/ci/runs/${R}/log`) return [200, "FAIL TestX\n", "text/plain"];
    if (c.path === `/v1/ci/runs/${R}/cancel`) return [200, run("canceled")];
    if (c.path === `/v1/ci/runs/${R}/rerun`) return [201, run("queued")];
    if (c.path === `/v1/ci/runs/${R}/start`) return [200, run("queued")];
    if (c.path === `/v1/ci/runs/${R}`) return [200, run("failed")];
  });
  assert.equal((await client.ci.repos.list()).length, 1);
  assert.equal((await client.ci.repos.get(C)).id, C);
  assert.equal((await client.ci.repos.create({ repo: "o/n", cpus: 4 })).id, C);
  assert.deepEqual(seen.at(-1).json(), { repo: "o/n", cpus: 4 });
  const days = await client.ci.repos.days(C, { days: 14 });
  assert.equal(days.errors, 1);
  assert.equal(days.error_causes.copy, 1);
  assert.equal(days.days[0].day, "2026-12-10");
  assert.equal(seen.at(-1).path, `/v1/ci/repos/${C}/days`);
  assert.deepEqual(seen.at(-1).query, { days: "14" });
  await client.ci.repos.days(C);
  assert.deepEqual(seen.at(-1).query, {});
  const refreshed = await client.ci.repos.refresh(C);
  assert.equal(refreshed.worker.state, "warming");
  assert.equal(seen.at(-1).method, "POST");
  assert.equal(seen.at(-1).path, `/v1/ci/repos/${C}/refresh`);
  assert.equal((await client.ci.repos.update(C, { timeout: "1h" })).timeout, "1h");
  assert.equal(seen.at(-1).method, "PATCH");
  assert.deepEqual(seen.at(-1).json(), { timeout: "1h" });
  await client.ci.repos.update(C, { keep: "90d" });
  assert.deepEqual(seen.at(-1).json(), { keep: "90d" });
  await client.ci.repos.update(C, { new_badge: true });
  assert.deepEqual(seen.at(-1).json(), { new_badge: true });
  await client.ci.repos.update(C, { paused: false });
  assert.deepEqual(seen.at(-1).json(), { paused: false });
  await client.ci.repos.update(C, { skip_marked: false });
  assert.deepEqual(seen.at(-1).json(), { skip_marked: false });
  await client.ci.repos.update(C, { cancel_older: false });
  assert.deepEqual(seen.at(-1).json(), { cancel_older: false });
  await client.ci.repos.update(C, { agents_rerun: false });
  assert.deepEqual(seen.at(-1).json(), { agents_rerun: false });
  await client.ci.repos.update(C, { forks: "off", first_timers: "run" });
  assert.deepEqual(seen.at(-1).json(), { forks: "off", first_timers: "run" });
  await client.ci.repos.update(C, { oidc: false });
  assert.deepEqual(seen.at(-1).json(), { oidc: false });
  await client.ci.repos.update(C, { cpus: 8 });
  assert.deepEqual(seen.at(-1).json(), { cpus: 8 });
  await client.ci.repos.update(C, { webhook: "https://hooks.example.com/wheelflow", webhook_on: true });
  assert.deepEqual(seen.at(-1).json(), { webhook: "https://hooks.example.com/wheelflow", webhook_on: true });
  await client.ci.repos.update(C, { alerts: { fixed: false, slack: "https://hooks.slack.com/services/T0/B0/x1y2" } });
  assert.deepEqual(seen.at(-1).json(), { alerts: { fixed: false, slack: "https://hooks.slack.com/services/T0/B0/x1y2" } });
  await client.ci.repos.delete(C);
  assert.equal(seen.at(-1).method, "DELETE");
  await client.ci.runs.list({ ci_repo: C, limit: 5 });
  assert.deepEqual(seen.at(-1).query, { ci_repo: C, limit: "5" });
  const started = await client.ci.runs.start({ ci_repo: C, branch: "main" });
  assert.deepEqual(seen.at(-1).json(), { ci_repo: C, branch: "main" });
  assert.equal(started.state, "queued");
  const ended = await client.ci.runs.wait(R, { timeout_s: 600 });
  assert.equal(ended.state, "failed");
  assert.equal(waits, 3);
  const later = seen.filter((c) => c.path.endsWith("/wait"));
  assert.equal(later[0].query.since, undefined);
  assert.equal(later[1].query.since, "1");
  assert.equal(later[1].query.state, "running");
  assert.equal(await client.ci.runs.log(R, "go test"), "FAIL TestX\n");
  assert.equal(seen.at(-1).query.step, "go test");
  assert.equal(seen.at(-1).query.job, undefined);
  assert.equal(await client.ci.runs.log(R, "2", { job: "test (18)" }), "FAIL TestX\n");
  assert.equal(seen.at(-1).query.step, "2");
  assert.equal(seen.at(-1).query.job, "test (18)");
  assert.equal((await client.ci.runs.cancel(R)).state, "canceled");
  assert.equal((await client.ci.runs.rerun(R)).state, "queued");
  assert.equal(seen.at(-1).method, "POST");
  assert.equal(seen.at(-1).path, `/v1/ci/runs/${R}/rerun`);
  assert.deepEqual(seen.at(-1).json(), {});
  await client.ci.runs.rerun(R, { job: "go test ./api" });
  assert.deepEqual(seen.at(-1).json(), { job: "go test ./api" });
  await client.ci.runs.rerun(R, { failed: true });
  assert.deepEqual(seen.at(-1).json(), { failed: true });
  assert.ok(seen.at(-1).headers["idempotency-key"]);
  assert.equal((await client.ci.runs.startWaiting(R)).state, "queued");
  assert.equal(seen.at(-1).method, "POST");
  assert.equal(seen.at(-1).path, `/v1/ci/runs/${R}/start`);
  await client.ci.runs.start({ ci_repo: C, branch: "main", stack: [{ pull: 12 }, { pull: 13, head: "a".repeat(40) }] });
  assert.deepEqual(seen.at(-1).json(), { ci_repo: C, branch: "main", stack: [{ pull: 12 }, { pull: 13, head: "a".repeat(40) }] });
  await client.ci.runs.start({ ci_repo: C, branch: "main", workflow: "ci.yml" });
  assert.deepEqual(seen.at(-1).json(), { ci_repo: C, branch: "main", workflow: "ci.yml" });
  await client.ci.runs.start({ ci_repo: C, branch: "main", workflow: "deploy.yml", inputs: { environment: "staging", dry: false } });
  assert.deepEqual(seen.at(-1).json(), { ci_repo: C, branch: "main", workflow: "deploy.yml", inputs: { environment: "staging", dry: false } });
  await client.ci.runs.start({ ci_repo: C, workflow: "deploy.yml", inputs: {} });
  assert.deepEqual(seen.at(-1).json(), { ci_repo: C, workflow: "deploy.yml", inputs: {} });
  // (a change not pushed, sent whole: its base, its branch, and its patch in base64, as the API takes it)
  const patch = Buffer.from("diff --git a/x b/x\n").toString("base64");
  await client.ci.runs.start({ ci_repo: C, change: { base: SHA, branch: "main", patch } });
  assert.deepEqual(seen.at(-1).json(), { ci_repo: C, change: { base: SHA, branch: "main", patch } });
  assert.ok(seen.at(-1).headers["idempotency-key"]);
});

test("ci.repos.wait waits for a worker to be ready again, after the time it was last ready, saying how far it has got", async (t) => {
  const C = "ci_" + "b".repeat(26);
  const before = "2026-12-16T04:00:00.123456Z";
  let waits = 0;
  let failed = false;
  const warm = { doing: "steps", step: "test a", steps_done: 3, steps: 9, s: 41, about_s_left: 60 };
  const { client, seen } = await rig(t, (c) => {
    if (c.path !== `/v1/ci/repos/${C}/wait`) return undefined;
    waits++;
    if (failed) return [200, { id: C, worker: { state: "failed", ready_at: before, warm: null, words: "its setup fails" } }];
    // (its refresh's warm not begun yet at the first: ready still, at the time it was last ready)
    if (waits === 1) return [200, { id: C, worker: { state: "ready", ready_at: before, warm: null } }];
    if (waits === 2) return [200, { id: C, worker: { state: "warming", ready_at: before, warm } }];
    return [200, { id: C, worker: { state: "ready", ready_at: "2026-12-16T04:03:10.5Z", warm: null } }];
  });
  const ready = await client.ci.repos.wait(C, { ready_after: before, timeout_s: 600 });
  assert.equal(ready.worker.state, "ready");
  assert.equal(ready.worker.ready_at, "2026-12-16T04:03:10.5Z");
  assert.equal(waits, 3);
  const asked = seen.filter((c) => c.path.endsWith("/wait"));
  assert.deepEqual(asked[0].query, { timeout_s: "60", ready_after: before });
  // (a wait cut short answers as it stands, how far its warm has got in it)
  waits = 1;
  const going = await client.ci.repos.wait(C, { ready_after: before, timeout_s: 0 });
  assert.equal(going.worker.state, "warming");
  assert.deepEqual(going.worker.warm, warm);
  assert.deepEqual(seen.at(-1).query, { timeout_s: "0", ready_after: before });
  // (a worker that failed ends it; and with no ready_after, any ready worker does)
  failed = true;
  assert.equal((await client.ci.repos.wait(C)).worker.state, "failed");
  assert.deepEqual(seen.at(-1).query, { timeout_s: "60" });
  failed = false;
  waits = 0;
  assert.equal((await client.ci.repos.wait(C, { timeout_s: 30 })).worker.state, "ready");
  assert.equal(waits, 1);
  const calls = seen.length;
  await assert.rejects(client.ci.repos.wait(C, { ready_after: "yesterday" }), /ready_after is a time/);
  assert.equal(seen.length, calls);
});

test("ci.runs.wait and ci.run with until failure answer at the run's first failed step, while its other steps still run", async (t) => {
  const R = "cir_" + "e".repeat(26);
  const C = "ci_" + "e".repeat(26);
  const failure = { step: "lint", file: "tools/lint.sh", line: 3, words: "not tidy", log: "logs/lint.log" };
  let waits = 0;
  // (one step passed, then one failed while the third still runs, then the run's end)
  const at = (n) => [
    { object: "ci_run", id: R, state: "running", steps: { total: 3, passed: 1, failed: 0, reused: 0 }, failures: [] },
    { object: "ci_run", id: R, state: "running", steps: { total: 3, passed: 1, failed: 1, reused: 0 }, failures: [failure] },
    { object: "ci_run", id: R, state: "failed", steps: { total: 3, passed: 2, failed: 1, reused: 0 }, failures: [failure] },
  ][Math.min(n, 2)];
  const { client, seen } = await rig(t, (c) => {
    if (c.path === "/v1/ci/repos") return [200, { object: "list", data: [{ object: "ci_repo", id: C, repo: "acme/api", host: "github.com" }], next: null }];
    if (c.method === "POST" && c.path === "/v1/ci/runs") return [201, { object: "ci_run", id: R, state: "queued", failures: [] }];
    if (c.path === `/v1/ci/runs/${R}/wait`) return [200, at(waits++)];
  });
  const first = await client.ci.runs.wait(R, { timeout_s: 600, until: "failure" });
  assert.equal(first.state, "running");
  assert.deepEqual(first.failures, [failure]);
  assert.equal(waits, 2);
  // (until is not the API's: the wait asks as ever)
  assert.equal(seen.at(-1).query.until, undefined);
  assert.equal((await client.ci.runs.wait(R, { timeout_s: 600, until: "end" })).state, "failed");
  waits = 0;
  const run = await client.ci.run({ repo: "acme/api", branch: "main", until: "failure" });
  assert.equal(run.state, "running");
  assert.deepEqual(run.failure, failure);
  await assert.rejects(client.ci.runs.wait(R, { until: "never" }), /until is "end" or "failure"/);
  const posts = seen.filter((c) => c.method === "POST" && c.path === "/v1/ci/runs").length;
  await assert.rejects(client.ci.run({ repo: "acme/api", branch: "main", until: "never" }), /until is "end" or "failure"/);
  assert.equal(seen.filter((c) => c.method === "POST" && c.path === "/v1/ci/runs").length, posts);
});

test("ci.runs.wait until failure answers at a step's failure, never at one said early, and each wait says how many failures were seen", async (t) => {
  const R = "cir_" + "f".repeat(26);
  const early = { step: "go-test", file: "calc/add_test.go", line: 12, words: "add_test.go:12: got 3, want 4", log: null, early: true, test: "TestAdd" };
  const own = { step: "go-test", file: "calc/add_test.go", line: 12, words: "--- FAIL: TestAdd", log: "logs/go-test.log" };
  let waits = 0;
  // (a failure said early while its step still runs - it fails no step - then the step's own failure in its place, then the end)
  const at = (n) => [
    { object: "ci_run", id: R, state: "running", steps: { total: 3, passed: 1, failed: 0, reused: 0 }, failures: [] },
    { object: "ci_run", id: R, state: "running", steps: { total: 3, passed: 1, failed: 0, reused: 0 }, failures: [early] },
    { object: "ci_run", id: R, state: "running", steps: { total: 3, passed: 1, failed: 1, reused: 0 }, failures: [own] },
    { object: "ci_run", id: R, state: "failed", steps: { total: 3, passed: 2, failed: 1, reused: 0 }, failures: [own] },
  ][Math.min(n, 3)];
  const { client, seen } = await rig(t, (c) => {
    if (c.path === `/v1/ci/runs/${R}/wait`) return [200, at(waits++)];
  });
  // (answered at its step's own failure: the one said early fails no step, and the wait goes on past it)
  const first = await client.ci.runs.wait(R, { timeout_s: 600, until: "failure" });
  assert.equal(first.state, "running");
  assert.equal(first.steps.failed, 1);
  assert.deepEqual(first.failures, [own]);
  assert.deepEqual(seen.map((c) => c.query.failures), [undefined, "0", "1"]);
  // (to its end: each wait after the first says how many failures were seen, the one said early among them)
  waits = 0;
  assert.equal((await client.ci.runs.wait(R, { timeout_s: 600 })).state, "failed");
  assert.deepEqual(seen.slice(3).map((c) => c.query.failures), [undefined, "0", "1", "1"]);
  // (and a caller that saw them says so)
  await client.ci.runs.wait(R, { timeout_s: 600, since: 1, state: "running", failures: 1 });
  assert.deepEqual(seen.at(-1).query, { timeout_s: "60", since: "1", state: "running", failures: "1" });
});

test("ci.runs.wait and ci.run until failure go on past a failure said early, which its step may take back", async (t) => {
  const R = "cir_" + "g".repeat(26);
  const C = "ci_" + "g".repeat(26);
  const early = { step: "go-test", file: "calc/add_test.go", line: 12, words: "add_test.go:12: got 3, want 4", log: null, early: true, test: "TestAdd" };
  const other = { step: "lint", file: "tools/lint.sh", line: 3, words: "not tidy", log: "logs/lint.log" };
  // (a Go test said early as it failed beside its step's others, and passed run again alone: its step passed, and took it back)
  const flaky = [
    { object: "ci_run", id: R, state: "running", steps: { total: 3, passed: 1, failed: 0, reused: 0 }, failures: [] },
    { object: "ci_run", id: R, state: "running", steps: { total: 3, passed: 1, failed: 0, reused: 0 }, failures: [early] },
    { object: "ci_run", id: R, state: "running", steps: { total: 3, passed: 2, failed: 0, reused: 0 }, failures: [] },
    { object: "ci_run", id: R, state: "passed", steps: { total: 3, passed: 3, failed: 0, reused: 0 }, failures: [] },
  ];
  // (said early, then another step failed while the first still ran: the failed step's failure is the run's)
  const both = [
    { object: "ci_run", id: R, state: "running", steps: { total: 3, passed: 0, failed: 0, reused: 0 }, failures: [early] },
    { object: "ci_run", id: R, state: "running", steps: { total: 3, passed: 0, failed: 1, reused: 0 }, failures: [early, other] },
  ];
  let runs = flaky;
  let waits = 0;
  const { client, seen } = await rig(t, (c) => {
    if (c.method === "POST" && c.path === "/v1/ci/runs") return [201, { object: "ci_run", id: R, state: "queued", failures: [] }];
    if (c.path === `/v1/ci/runs/${R}/wait`) return [200, runs[Math.min(waits++, runs.length - 1)]];
  });
  const passed = await client.ci.runs.wait(R, { timeout_s: 600, until: "failure" });
  assert.equal(passed.state, "passed");
  assert.deepEqual(passed.failures, []);
  assert.deepEqual(seen.map((c) => c.query.failures), [undefined, "0", "1", "0"]);
  waits = 0;
  const ran = await client.ci.run({ repo: C, branch: "main", until: "failure" });
  assert.equal(ran.state, "passed");
  assert.equal(ran.failure, null);
  runs = both;
  waits = 0;
  const failed = await client.ci.run({ repo: C, branch: "main", until: "failure" });
  assert.equal(failed.state, "running");
  assert.deepEqual(failed.failures, [early, other]);
  assert.deepEqual(failed.failure, other);
});

test("CI's merge queue reads a line and an entry, adds a pull request first and takes it out", async (t) => {
  const C = "ci_" + "q".repeat(26);
  const entry = (place, more = {}) => ({ object: "ci_queue_entry", ci_repo: C, repo: "o/n", pull: 12, place, state: place ? "waiting" : "left", ahead: [], ...more });
  const { client, seen } = await rig(t, (c) => {
    if (c.method === "GET" && c.path === `/v1/ci/repos/${C}/queue`) {
      return [200, { object: "ci_queue", ci_repo: C, branch: c.query.branch ?? "main", by: "wheelflow", depth: 5, entries: [entry(1)] }];
    }
    if (c.method === "POST" && c.path === `/v1/ci/repos/${C}/queue`) return [201, entry(1, { jumped: true, restarted: 2 })];
    if (c.method === "GET" && c.path === `/v1/ci/repos/${C}/queue/12`) return [200, entry(1)];
    if (c.method === "DELETE" && c.path === `/v1/ci/repos/${C}/queue/12`) return [200, entry(null, { why: "removed" })];
    if (c.method === "PATCH" && c.path === `/v1/ci/repos/${C}`) return [200, { id: C, queue: "on" }];
  });
  const line = await client.ci.queue.get(C);
  assert.equal(line.by, "wheelflow");
  assert.equal(line.entries[0].place, 1);
  assert.deepEqual(seen.at(-1).query, {});
  await client.ci.queue.get(C, { branch: "release/2" });
  assert.deepEqual(seen.at(-1).query, { branch: "release/2" });
  const added = await client.ci.queue.add(C, { pull: 12, jump: true });
  assert.equal(seen.at(-1).method, "POST");
  assert.deepEqual(seen.at(-1).json(), { pull: 12, jump: true });
  assert.equal(added.restarted, 2);
  await client.ci.queue.add(C, { pull: 12 });
  assert.deepEqual(seen.at(-1).json(), { pull: 12 });
  assert.equal((await client.ci.queue.entry(C, 12)).place, 1);
  const out = await client.ci.queue.remove(C, 12);
  assert.equal(seen.at(-1).method, "DELETE");
  assert.equal(out.why, "removed");
  assert.equal(out.place, null);
  const calls = seen.length;
  await assert.rejects(() => client.ci.queue.entry(C, 0), /pull request's number/);
  await assert.rejects(() => client.ci.queue.remove(C, 1.5), /pull request's number/);
  assert.equal(seen.length, calls);
  assert.equal((await client.ci.repos.update(C, { queue: "on", queue_branches: ["main", "release/*"], queue_depth: 3, queue_method: "squash", queue_retry_off: true })).queue, "on");
  assert.equal(seen.at(-1).method, "PATCH");
  assert.deepEqual(seen.at(-1).json(), { queue: "on", queue_branches: ["main", "release/*"], queue_depth: 3, queue_method: "squash", queue_retry_off: true });
});

test("CI's runners are listed, made once with their token in that answer alone, and withdrawn", async (t) => {
  const C = "ci_" + "r".repeat(26);
  const N = "crn_" + "r".repeat(26);
  const TOKEN = "wmcr_" + "t".repeat(43);
  const computer = { id: "cmp-1", version: "0.1.7", os: "linux", arch: "amd64", cpus: 8, memory_mb: 16384, disk_free_mb: 51200, ci_run: "cir_" + "a".repeat(26), linked_s: 12.5 };
  const runner = (more = {}) => ({ object: "ci_runner", id: N, ci_repo: C, name: "runner", linked: 0, busy: 0, computers: [], created_at: "2026-12-19T10:00:00Z", seen_at: null, ...more });
  let refused = false;
  const { client, seen } = await rig(t, (c) => {
    if (refused) return [503, { code: "unavailable", title: "Not available just now", status: 503 }];
    if (c.method === "GET" && c.path === `/v1/ci/repos/${C}/runners`) {
      return [200, { object: "list", data: [runner({ linked: 1, busy: 1, computers: [computer], seen_at: "2026-12-19T10:05:00Z" })] }];
    }
    if (c.method === "POST" && c.path === `/v1/ci/repos/${C}/runners`) return [201, runner({ name: c.raw ? c.json().name : "runner", token: TOKEN })];
    if (c.method === "DELETE" && c.path === `/v1/ci/repos/${C}/runners/${N}`) return [204, ""];
  });
  const listed = await client.ci.runners.list(C);
  assert.deepEqual([seen.at(-1).method, seen.at(-1).path], ["GET", `/v1/ci/repos/${C}/runners`]);
  assert.equal(listed.length, 1);
  assert.deepEqual([listed[0].id, listed[0].linked, listed[0].busy, listed[0].seen_at, listed[0].token], [N, 1, 1, "2026-12-19T10:05:00Z", undefined]);
  assert.deepEqual(listed[0].computers, [computer]);
  // (made with no name, nothing is sent and the API calls it "runner"; made with one, its name alone)
  const made = await client.ci.runners.create(C);
  assert.deepEqual([seen.at(-1).method, seen.at(-1).path, seen.at(-1).raw], ["POST", `/v1/ci/repos/${C}/runners`, ""]);
  assert.equal(seen.at(-1).headers["idempotency-key"], undefined);
  assert.deepEqual([made.name, made.token, made.lastResponse.status], ["runner", TOKEN, 201]);
  const named = await client.ci.runners.create(C, { name: "laptop" });
  assert.deepEqual(seen.at(-1).json(), { name: "laptop" });
  assert.equal(named.name, "laptop");
  await client.ci.runners.delete(C, N);
  assert.deepEqual([seen.at(-1).method, seen.at(-1).path], ["DELETE", `/v1/ci/repos/${C}/runners/${N}`]);
  // a runner is made by one call sent once: refused for a moment, it is not sent again, as a second could make a runner whose token
  // nobody sees; a list is a read, and is tried again
  refused = true;
  const before = seen.length;
  await assert.rejects(client.ci.runners.create(C, {}, { maxRetries: 2 }), (e) => e.status === 503);
  assert.equal(seen.length, before + 1);
  await assert.rejects(client.ci.runners.list(C, { maxRetries: 2 }), (e) => e.status === 503);
  assert.equal(seen.length, before + 4);
  const calls = seen.length;
  await assert.rejects(() => client.ci.runners.list(""), TypeError);
  await assert.rejects(() => client.ci.runners.delete(C, ""), TypeError);
  assert.equal(seen.length, calls);
});

test("a runner is asked for with its claim in that answer alone, and claimed once with the claim's code in place of the key", async (t) => {
  const C = "ci_" + "q".repeat(26);
  const N = "crn_" + "q".repeat(26);
  const Q = "rq_" + "q".repeat(26);
  const CODE = "wmcc_" + "c".repeat(43);
  const TOKEN = "wmcr_" + "t".repeat(43);
  const PAIR = "p".repeat(43);
  const asked = { id: Q, object: "request", kind: "runner", way: "runner", state: "waiting", waiting_on: { who: "asker", name: "Ada" }, repo: "acme/api",
    ci_repo: C, runner_name: "laptop", claimed: false, computer: null, result: null };
  let claims = 0;
  let paired;
  const { client, seen } = await rig(t, (c) => {
    if (c.method === "POST" && c.path === "/v1/requests") {
      return [201, { ...asked, claim: { code: CODE, command: `WM_CI_RUNNER_CLAIM=${CODE} wm ci runner`, expires_at: "2026-12-20T10:00:00Z" } }];
    }
    if (c.method === "POST" && c.path === "/v1/ci/runners/claim") {
      const pair = c.json()?.pair;
      paired ??= pair;
      if (pair !== paired) {
        return [409, { code: "conflict", title: "Conflict", status: 409,
          detail: "another computer claimed this ask first, and the Requests page names it: if it is not yours, decline the ask, or withdraw its runner once it is made, and ask again" }];
      }
      claims += 1;
      if (claims === 1) return [202, { object: "ci_runner_claim", state: "waiting", request: Q, retry_after_s: 5 }];
      if (claims === 2) {
        return [201, { object: "ci_runner_claim", state: "claimed", request: Q, runner: { object: "ci_runner", id: N, ci_repo: C, name: "laptop", linked: 0, busy: 0, computers: [], created_at: "2026-12-19T10:00:00Z", seen_at: null }, token: TOKEN }];
      }
      return [404, { code: "not_found", title: "Not found", status: 404, detail: "no such claim" }];
    }
    if (c.method === "GET" && c.path === "/v1/requests") {
      return [200, { object: "list", data: [{ ...asked, claimed: true, computer: "build-box", result: N }], next: null }];
    }
  });
  // asked by the repository's path, with its name and why: the request, its claim with it
  const ask = await client.ci.runners.ask("acme/api", { name: "laptop", why: "my own GPU" });
  assert.deepEqual([seen.at(-1).method, seen.at(-1).path], ["POST", "/v1/requests"]);
  assert.deepEqual(seen.at(-1).json(), { kind: "runner", repo: "acme/api", name: "laptop", why: "my own GPU" });
  assert.ok(seen.at(-1).headers["idempotency-key"]);
  assert.equal(seen.at(-1).headers.authorization, `Bearer ${KEY}`);
  assert.deepEqual([ask.kind, ask.state, ask.ci_repo, ask.runner_name, ask.computer, ask.claim.code, ask.claim.command],
    ["runner", "waiting", C, "laptop", null, CODE, `WM_CI_RUNNER_CLAIM=${CODE} wm ci runner`]);
  await client.ci.runners.ask(C);
  assert.deepEqual(seen.at(-1).json(), { kind: "runner", repo: C });
  // claimed with the code, never the key, and this computer's own secret, the same each time: waiting first - the ask paired with
  // this computer by it, and its name - then the runner and its token, once; then no such claim
  const waiting = await client.ci.runners.claim(CODE, { pair: PAIR, computer: "build-box" });
  assert.deepEqual([seen.at(-1).method, seen.at(-1).path, seen.at(-1).json()], ["POST", "/v1/ci/runners/claim", { pair: PAIR, computer: "build-box" }]);
  assert.equal(seen.at(-1).headers.authorization, `Bearer ${CODE}`);
  assert.equal(seen.at(-1).headers["idempotency-key"], undefined);
  assert.deepEqual([waiting.state, waiting.request, waiting.retry_after_s, waiting.token, waiting.lastResponse.status], ["waiting", Q, 5, undefined, 202]);
  // another computer's secret is refused, saying so; the code still claims on the computer it is paired with
  await assert.rejects(client.ci.runners.claim(CODE, { pair: "q".repeat(43), computer: "elsewhere" }),
    (e) => e.status === 409 && e.detail === "another computer claimed this ask first, and the Requests page names it: if it is not yours, decline the ask, or withdraw its runner once it is made, and ask again");
  const claimed = await client.ci.runners.claim(CODE, { pair: PAIR });
  assert.deepEqual(seen.at(-1).json(), { pair: PAIR });
  assert.deepEqual([claimed.state, claimed.runner.id, claimed.token, claimed.lastResponse.status], ["claimed", N, TOKEN, 201]);
  await assert.rejects(client.ci.runners.claim(CODE, { pair: PAIR }, { maxRetries: 2 }), (e) => e.status === 404 && e.detail === "no such claim");
  assert.equal(claims, 3);
  // the asks for runners, listed as the other kinds are, each with the computer its claim is paired with
  const listed = [];
  for await (const q of client.requests.list({ kind: "runner" })) listed.push(q);
  assert.deepEqual(seen.at(-1).query, { kind: "runner" });
  assert.deepEqual([listed[0].kind, listed[0].claimed, listed[0].result, listed[0].computer], ["runner", true, N, "build-box"]);
  const calls = seen.length;
  await assert.rejects(() => client.ci.runners.ask(""), TypeError);
  await assert.rejects(() => client.ci.runners.claim(KEY, { pair: PAIR }), TypeError);
  for (const bad of [undefined, {}, { pair: "short" }, { pair: PAIR + " " }, { pair: "p".repeat(129) }, { pair: PAIR, computer: "my laptop" },
    { pair: PAIR, computer: "" }]) {
    await assert.rejects(() => client.ci.runners.claim(CODE, bad), TypeError);
  }
  assert.equal(seen.length, calls);
});

test("CI's clash fixes are asked for, listed, read with their logs and undone", async (t) => {
  const C = "ci_" + "f".repeat(26);
  const F = "cfx_" + "f".repeat(26);
  const fix = (state, more = {}) => ({ object: "ci_fix", id: F, ci_repo: C, repo: "o/n", pull: 12, state, why: null, files: [], spend_usd: 0, ...more });
  const { client, seen } = await rig(t, (c) => {
    if (c.method === "POST" && c.path === "/v1/ci/fixes") return [201, fix("working")];
    if (c.method === "GET" && c.path === "/v1/ci/fixes") {
      return [200, { object: "list", data: [fix("failed", { why: "no_key", kind: "clash", failed_run: null }), fix("pushed", { kind: "failure", failed_run: "cir_" + "e".repeat(26) }), fix("pushed", { kind: "revert", failed_run: "cir_" + "d".repeat(26), pull: 15, pull_branch: "wheelflow/revert-ddddddd", head_before: "d".repeat(40) })], next: null }];
    }
    if (c.method === "GET" && c.path === `/v1/ci/fixes/${F}`) return [200, fix("pushed", { head_after: "b".repeat(40) })];
    if (c.method === "GET" && c.path === `/v1/ci/fixes/${F}/log`) {
      return [200, { object: "ci_fix_log", ci_fix: F, steps: [{ at: "2026-12-06T10:00:00Z", kind: "merge", what: "Merged main", took_ms: 40 }], cut: false }];
    }
    if (c.method === "POST" && c.path === `/v1/ci/fixes/${F}/undo`) return [200, fix("undone")];
    if (c.method === "PATCH" && c.path === `/v1/ci/repos/${C}`) return [200, { id: C, fix_clashes: "off" }];
  });
  const made = await client.ci.fixes.create({ ci_repo: C, pull: 12 });
  assert.equal(made.state, "working");
  assert.deepEqual(seen.at(-1).json(), { ci_repo: C, pull: 12 });
  assert.ok(seen.at(-1).headers["idempotency-key"]);
  const listed = await client.ci.fixes.list({ ci_repo: C, pull: 12, state: "failed", limit: 5 });
  assert.equal(listed[0].why, "no_key");
  assert.deepEqual(listed.map((x) => [x.kind, x.failed_run]), [["clash", null], ["failure", "cir_" + "e".repeat(26)], ["revert", "cir_" + "d".repeat(26)]]);
  assert.deepEqual([listed[2].pull, listed[2].pull_branch, listed[2].head_before], [15, "wheelflow/revert-ddddddd", "d".repeat(40)]);
  assert.deepEqual(seen.at(-1).query, { ci_repo: C, pull: "12", state: "failed", limit: "5" });
  await client.ci.fixes.list();
  assert.deepEqual(seen.at(-1).query, {});
  assert.equal((await client.ci.fixes.get(F)).head_after, "b".repeat(40));
  const log = await client.ci.fixes.log(F);
  assert.equal(log.steps[0].kind, "merge");
  assert.equal(log.cut, false);
  const undone = await client.ci.fixes.undo(F);
  assert.equal(seen.at(-1).method, "POST");
  assert.equal(undone.state, "undone");
  const calls = seen.length;
  await assert.rejects(() => client.ci.fixes.create({ ci_repo: C, pull: 0 }), /pull request's number/);
  await assert.rejects(() => client.ci.fixes.list({ pull: 12 }), /pull goes with ci_repo/);
  assert.equal(seen.length, calls);
  assert.equal((await client.ci.repos.update(C, { fix_clashes: "off", fix_scope: "clashes", fix_cap_usd: 1, fix_month_usd: 20 })).fix_clashes, "off");
  assert.equal(seen.at(-1).method, "PATCH");
  assert.deepEqual(seen.at(-1).json(), { fix_clashes: "off", fix_scope: "clashes", fix_cap_usd: 1, fix_month_usd: 20 });
  await client.ci.repos.update(C, { fix_failures: "pulls" });
  assert.deepEqual(seen.at(-1).json(), { fix_failures: "pulls" });
  await client.ci.repos.update(C, { revert_breaks: "pulls" });
  assert.deepEqual(seen.at(-1).json(), { revert_breaks: "pulls" });
});

test("ci.run checks the changes where it runs and answers the end with its first failure", async (t) => {
  const R = "cir_" + "b".repeat(26);
  const C = "ci_" + "b".repeat(26);
  const HERE = "m_" + "c".repeat(26);
  const failure = { step: "go test ./api", file: "api/a.go", line: 7, words: "want 2", log: null };
  const { client, seen } = await rig(t, (c) => {
    if (c.path === "/v1/ci/repos") return [200, { object: "list", data: [{ object: "ci_repo", id: C, repo: "acme/api", host: "github.com" }], next: null }];
    if (c.method === "POST" && c.path === "/v1/ci/runs") return [201, { object: "ci_run", id: R, state: "queued", failures: [] }];
    if (c.path === `/v1/ci/runs/${R}/wait`) return [200, { object: "ci_run", id: R, state: "failed", steps: { total: 2, passed: 1, failed: 1, reused: 0 }, failures: [failure] }];
  });
  const fs = await import("node:fs");
  const os = await import("node:os");
  const path = await import("node:path");
  const home = fs.mkdtempSync(path.join(os.tmpdir(), "wm-ci-run-"));
  fs.mkdirSync(path.join(home, "api", ".git"), { recursive: true });
  fs.writeFileSync(path.join(home, "api", ".git", "HEAD"), "ref: refs/heads/main\n");
  fs.mkdirSync(path.join(home, "api", "src"), { recursive: true });
  const was = { id: process.env.WHEELMACHINE_MACHINE_ID, home: process.env.WHEELMACHINE_HOME, work: process.env.WHEELMACHINE_MACHINE_TREE };
  t.after(() => {
    for (const [k, v] of [["WHEELMACHINE_MACHINE_ID", was.id], ["WHEELMACHINE_HOME", was.home], ["WHEELMACHINE_MACHINE_TREE", was.work]]) {
      if (v === undefined) delete process.env[k];
      else process.env[k] = v;
    }
    fs.rmSync(home, { recursive: true, force: true });
  });
  process.env.WHEELMACHINE_MACHINE_ID = HERE;
  process.env.WHEELMACHINE_HOME = home;
  delete process.env.WHEELMACHINE_MACHINE_TREE;
  const ended = await client.ci.run({ repo: "acme/api", path: path.join(home, "api", "src") });
  assert.equal(ended.state, "failed");
  assert.deepEqual(ended.failure, failure);
  const posts = () => seen.filter((c) => c.method === "POST" && c.path === "/v1/ci/runs");
  assert.deepEqual(posts().at(-1).json(), { ci_repo: C, machine: HERE, folder: "home/api" });
  await client.ci.run({ repo: C, path: "work/api", machine: "m_" + "d".repeat(26) });
  assert.deepEqual(posts().at(-1).json(), { ci_repo: C, machine: "m_" + "d".repeat(26), folder: "work/api" });
  await client.ci.run({ repo: C, branch: "main" });
  assert.deepEqual(posts().at(-1).json(), { ci_repo: C, branch: "main" });
  await client.ci.run({ repo: C, stack: [{ pull: 12 }, { pull: 13 }] });
  assert.deepEqual(posts().at(-1).json(), { ci_repo: C, stack: [{ pull: 12 }, { pull: 13 }] });
  await client.ci.run({ repo: C, commit: "f".repeat(40), workflow: "ci.yml" });
  assert.deepEqual(posts().at(-1).json(), { ci_repo: C, commit: "f".repeat(40), workflow: "ci.yml" });
  await assert.rejects(client.ci.run({ repo: C, path: ".", workflow: "ci.yml" }), /give workflow, or path/);
  await assert.rejects(client.ci.run({ repo: C, workflow: "ci.yml", stack: [{ pull: 12 }] }), /give workflow, or path/);
  await assert.rejects(client.ci.run({ repo: C, inputs: {} }), /give inputs with workflow/);
  await assert.rejects(client.ci.run({ repo: C, path: ".", commit: "f".repeat(40) }), /give path, or commit or branch/);
  await assert.rejects(client.ci.run({ repo: C, path: ".", stack: [{ pull: 12 }] }), /give path, or stack/);
  delete process.env.WHEELMACHINE_MACHINE_ID;
  await assert.rejects(client.ci.run({ repo: C, path: "." }), /WHEELMACHINE_MACHINE_ID/);
  await assert.rejects(client.ci.run({ repo: "acme/nope", branch: "main" }), /no repository acme\/nope is set up for CI/);
});

test("CD reads environments, releases and previews; promote, roll back, approve and deny are there for people's keys", async (t) => {
  const E = "cde_" + "a".repeat(26);
  const RL = "cdr_" + "a".repeat(26);
  const { client, seen } = await rig(t, (c) => {
    if (c.path === "/v1/cd/environments") return [200, { object: "list", data: [{ id: E, name: "staging" }], next: null }];
    if (c.path === `/v1/cd/environments/${E}`) return [200, { id: E }];
    if (c.path === `/v1/cd/environments/${E}/promote`) return [202, { id: RL, state: "waiting" }];
    if (c.path === `/v1/cd/environments/${E}/rollback`) return [200, { id: RL, state: "live" }];
    if (c.path === "/v1/cd/releases") return [200, { object: "list", data: [{ id: RL }], next: null }];
    if (c.path === `/v1/cd/releases/${RL}`) return [200, { id: RL }];
    if (c.path.endsWith("/approve") || c.path.endsWith("/deny")) return [403, { code: "forbidden", title: "A person answers", status: 403 }];
    if (c.path === "/v1/cd/previews") return [200, { object: "list", data: [{ id: "cdp_1" }], next: null }];
    if (c.path === "/v1/cd/previews/cdp_1") return [200, { id: "cdp_1" }];
  });
  assert.equal((await client.cd.environments.list(undefined))[0].name, "staging");
  await client.cd.environments.list("ci_1");
  assert.equal(seen.at(-1).query.ci_repo, "ci_1");
  assert.equal((await client.cd.environments.get(E)).id, E);
  await client.cd.releases.list({ state: "waiting", limit: 3 });
  assert.deepEqual(seen.at(-1).query, { state: "waiting", limit: "3" });
  assert.equal((await client.cd.releases.get(RL)).id, RL);
  assert.equal((await client.cd.previews.list({ pull_request: 7 })).length, 1);
  assert.equal((await client.cd.previews.get("cdp_1")).id, "cdp_1");
  assert.equal((await client.cd.environments.promote(E, { branch: "main", ask: true })).state, "waiting");
  assert.deepEqual(seen.at(-1).json(), { branch: "main", ask: true });
  assert.equal((await client.cd.environments.rollback(E)).state, "live");
  await assert.rejects(client.cd.releases.approve(RL), (e) => e.status === 403);
  await assert.rejects(client.cd.releases.deny(RL), (e) => e.status === 403);
});

test("Code Mode runs a program, follows it, stops it, lists runs and searches the typed calls", async (t) => {
  const run = (state) => ({ object: "code_run", id: "run_1", state, result: { ok: 1 }, logs: "", error: null, calls: { total: 0, by_route: {}, failed: [], slowest: [] }, duration_ms: 3 });
  const { client, seen } = await rig(t, (c) => {
    if (c.method === "POST" && c.path === "/v1/code/runs") return [200, run("running")];
    if (c.method === "GET" && c.path === "/v1/code/runs") return [200, { object: "list", data: [run("done")] }];
    if (c.path === "/v1/code/runs/run_1" && c.method === "GET") return [200, run("done")];
    if (c.path === "/v1/code/runs/run_1/stop") return [200, run("stopped")];
    if (c.path === "/v1/code/search") return [200, { object: "code_search", q: c.query.q ?? "", text: "declare ..." }];
  });
  const r = await client.codeMode.run({ code: "return 1", timeout_s: 10, wait_s: 1 });
  assert.equal(r.state, "running");
  assert.deepEqual(seen.at(-1).json(), { code: "return 1", timeout_s: 10, wait_s: 1 });
  await assert.rejects(client.codeMode.run({ code: "" }), TypeError);
  assert.equal((await client.codeMode.get("run_1", { wait_s: 5 })).state, "done");
  assert.equal(seen.at(-1).query.wait_s, "5");
  assert.equal((await client.codeMode.runs()).length, 1);
  assert.equal((await client.codeMode.stop("run_1")).state, "stopped");
  assert.equal((await client.codeMode.search("sandbox run")).q, "sandbox run");
  await client.codeMode.search();
  assert.deepEqual(seen.at(-1).query, {});
});
