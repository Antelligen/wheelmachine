// Deploy: a deployment made from each kind of source, an archive sent, a run followed, and what else a deployment can be
// asked. A call while Deploy is shut says it is not open.

import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";

import {
  APITimeoutError,
  BadRequestError,
  ConflictError,
  DeployActivityPages,
  NotFoundError,
  PermissionDeniedError,
  WaitingForApproval,
  WaitTimeoutError,
  WheelmachineError,
} from "../dist/index.js";
import { setup } from "./fake-api.mjs";

const REPO = { source: { connection: "code_1", repo: "acme/shop" }, start: "npm start", port: 3000 };
const made = (api) => api.requests("POST", "/v1/deployments$");
const adds = (api) => api.requests("POST", "/v1/deploy/projects/[^/]+/services$");

// The fields the library declares an answer has, by name, as its built types say them.
async function declared(name) {
  const types = await readFile(new URL("../dist/types.d.ts", import.meta.url), "utf8");
  const found = new RegExp(`^export interface ${name} \\{$([\\s\\S]*?)^\\}$`, "m").exec(types);
  assert.ok(found, `${name} is declared`);
  return [...found[1].matchAll(/^\s+(\w+)\??:/gm)].map((m) => m[1]);
}

test("a repository of a connection is deployed and followed to its end", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, build: "npm ci", name: "shop", branch: "main", cpus: 4, secrets: ["API_KEY"], keep_awake: true });
  const seen = made(api).at(-1);
  assert.deepEqual(seen.json(), { ...REPO, build: "npm ci", name: "shop", branch: "main", cpus: 4, secrets: ["API_KEY"], keep_awake: true });
  assert.ok(seen.headers["idempotency-key"]);
  assert.deepEqual([d.state, d.source.kind, d.source.repo, d.keep_awake, d.lastResponse.status], ["building", "repo", "acme/shop", true, 201]);
  const live = await client.deployments.wait(d.id);
  assert.deepEqual([live.state, live.run.state], ["live", "live"]);
  // (its address its deploy project's name)
  assert.equal(live.url, "https://shop.run.wheelmachine.ai");
});

test("a deployment runs all the time unless it is asked to sleep when idle, and is paused and resumed", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop" });
  assert.equal("keep_awake" in made(api).at(-1).json(), false);
  assert.equal(d.keep_awake, true);
  assert.equal((await client.deployments.create({ ...REPO, name: "blog", keep_awake: false })).keep_awake, false);
  await client.deployments.wait(d.id);
  const paused = await client.deployments.pause(d.id);
  assert.deepEqual([paused.state, paused.lastResponse.status], ["paused", 200]);
  assert.equal(api.requests("POST", `/v1/deployments/${d.id}/pause$`).length, 1);
  assert.equal((await client.deployments.get(d.id)).state, "paused");
  assert.equal((await client.deployments.resume(d.id)).state, "live");
  assert.equal(api.requests("POST", `/v1/deployments/${d.id}/resume$`).length, 1);
});

test("a public address is deployed", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ source: { url: "https://github.com/acme/shop" }, start: "go run .", port: 8080 });
  assert.deepEqual(made(api).at(-1).json().source, { url: "https://github.com/acme/shop" });
  assert.equal(d.source.kind, "url");
});

test("an image, or code its Dockerfile builds, is deployed", async (t) => {
  const { api, client } = await setup(t);
  let d = await client.deployments.create({ source: { image: "ghcr.io/acme/web:1.4" } });
  assert.deepEqual(made(api).at(-1).json(), { source: { image: "ghcr.io/acme/web:1.4" } });
  assert.deepEqual([d.source.kind, d.source.image, d.port, d.port_from_image, d.dockerfile], ["image", "ghcr.io/acme/web:1.4", 0, true, null]);
  await client.deployments.create({ source: { image: "registry.example.com/team/api:3", username: "acme", password_secret: "REGISTRY_TOKEN" }, name: "api", port: 0 });
  assert.deepEqual(made(api).at(-1).json().source, { image: "registry.example.com/team/api:3", username: "acme", password_secret: "REGISTRY_TOKEN" });
  d = await client.deployments.create({ source: { url: "https://github.com/acme/shop" }, dockerfile: "Dockerfile" });
  assert.deepEqual(made(api).at(-1).json(), { source: { url: "https://github.com/acme/shop" }, dockerfile: "Dockerfile" });
  assert.deepEqual([d.dockerfile, d.port_from_image], ["Dockerfile", true]);
  await client.deployments.update(d.id, { dockerfile: "docker/web.Dockerfile", start: "", port: 0 });
  assert.deepEqual(api.requests("PATCH", "/v1/deployments/").at(-1).json(), { dockerfile: "docker/web.Dockerfile", start: "", port: 0 });
  for (const field of ["dockerfile", "port_from_image", "digest"]) assert.ok((await declared("Deployment")).includes(field), field);
  for (const field of ["image", "username", "password_secret"]) assert.ok((await declared("DeploySource")).includes(field), field);
  assert.ok((await declared("DeployRun")).includes("digest"));
  for (const field of ["dockerfile", "size"]) assert.ok((await declared("DeployGuess")).includes(field), field);
});

test("a run waiting to start says what it waits for", async (t) => {
  const { api, client } = await setup(t);
  assert.ok((await declared("DeployRun")).includes("waiting_for"));
  api.deployRoom = true;
  let d = await client.deployments.create({ source: { url: "https://github.com/acme/shop" }, start: "go run .", port: 8080 });
  assert.deepEqual([d.run?.waiting_for, d.run?.note], ["room", "Busy just now. It starts by itself as soon as it can."]);
  api.deployRoom = false;
  d = await client.deployments.create({ source: { url: "https://github.com/acme/shop" }, start: "go run .", port: 8080, name: "shop-2" });
  assert.equal(d.run?.waiting_for, null);
});

test("files are sent as an archive, whole", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ source: { upload: true }, start: "x", port: 1 });
  assert.equal(d.state, "waiting_for_files");
  const archive = new TextEncoder().encode("a tar archive");
  const sent = await client.deployments.sendFiles(d.id, archive);
  assert.deepEqual([sent.state, sent.lastResponse.status], ["building", 202]);
  assert.equal(api.deploySent.get(d.id).toString(), "a tar archive");
  // new ones, in place of its last: a run of their own
  await client.deployments.wait(d.id);
  const again = await client.deployments.sendFiles(d.id, new TextEncoder().encode("another"));
  assert.equal(again.run.why, "files");
  await assert.rejects(client.deployments.sendFiles(d.id, "text"), TypeError);
});

test("a redeploy is never sent twice, and there is one at a time", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create(REPO);
  await client.deployments.wait(d.id);
  const again = await client.deployments.redeploy(d.id);
  assert.deepEqual([again.run.why, again.lastResponse.status], ["redeploy", 202]);
  await assert.rejects(client.deployments.redeploy(d.id), ConflictError);
  assert.equal(api.requests("POST", "/redeploy$").length, 2);
});

test("a commit one of its runs shows is redeployed as it was", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create(REPO);
  await client.deployments.wait(d.id);
  const commit = "4f2a9c1e0b7d3a5c6e8f9a1b2c3d4e5f60718293";
  api.deployRuns.get(d.id)[0].commit = commit;
  const again = await client.deployments.redeploy(d.id, { commit: commit.slice(0, 7) });
  assert.deepEqual([again.run.why, again.run.commit, again.lastResponse.status], ["redeploy", commit, 202]);
  assert.deepEqual(api.requests("POST", "/redeploy$").at(-1).json(), { commit: commit.slice(0, 7) });
  await client.deployments.wait(d.id);
  await assert.rejects(client.deployments.redeploy(d.id, { commit: "0123456789abcdef" }), BadRequestError);
  await assert.rejects(client.deployments.redeploy(d.id, { commit: "" }), TypeError);
  await client.deployments.redeploy(d.id);
  assert.equal(api.requests("POST", "/redeploy$").at(-1).json(), undefined);
});

test("an earlier version it keeps is made live again", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create(REPO);
  await client.deployments.wait(d.id);
  await client.deployments.redeploy(d.id);
  await client.deployments.wait(d.id);
  const runs = await client.deployments.runs(d.id);
  assert.deepEqual(runs.map((r) => r.kept), [true, true]);
  // (which is live, who began each, and how long each built)
  assert.deepEqual(runs.map((r) => [r.live, r.build_s, r.who.name]), [[true, 12, "You"], [false, 12, "You"]]);
  assert.equal((await client.deployments.get(d.id)).live_run, runs[0].id);
  const before = runs[1].id;
  const back = await client.deployments.rollback(d.id);
  assert.deepEqual([back.run.why, back.run.rollback_to, back.lastResponse.status], ["rollback", before, 202]);
  assert.equal(api.requests("POST", "/rollback$").at(-1).json(), undefined);
  await assert.rejects(client.deployments.rollback(d.id, before), ConflictError);
  const rolled = await client.deployments.wait(d.id);
  assert.deepEqual([rolled.live_run, rolled.run.live, rolled.run.build_s], [back.run.id, true, null]);
  await client.deployments.rollback(d.id, before);
  assert.deepEqual(api.requests("POST", "/rollback$").at(-1).json(), { run: before });
  await assert.rejects(client.deployments.rollback(d.id, ""), TypeError);
  assert.equal(api.requests("POST", "/rollback$").length, 3);
});

test("a version is pushed as an image, and how its push stands is read", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop" });
  // (nothing live: nothing to push; never pushed: no push to read)
  await assert.rejects(client.deployments.pushImage(d.id, { to: "ghcr.io/acme/shop:1" }), ConflictError);
  await client.deployments.wait(d.id);
  const live = (await client.deployments.get(d.id)).live_run;
  await assert.rejects(client.deployments.image(d.id), NotFoundError);
  const push = await client.deployments.pushImage(d.id, { to: "ghcr.io/acme/shop:1", username: "acme", password_secret: "GHCR_TOKEN" });
  assert.deepEqual([push.object, push.state, push.to, push.run, push.digest, push.ended_at, push.lastResponse.status],
    ["deploy_image", "pushing", "ghcr.io/acme/shop:1", live, null, null, 202]);
  assert.deepEqual(api.requests("POST", "/image$").at(-1).json(), { to: "ghcr.io/acme/shop:1", username: "acme", password_secret: "GHCR_TOKEN" });
  // (one at a time)
  await assert.rejects(client.deployments.pushImage(d.id, { to: "acme/shop:2" }), ConflictError);
  const pushed = await client.deployments.image(d.id);
  assert.deepEqual([pushed.id, pushed.state, pushed.size_bytes, pushed.base, pushed.failure], [push.id, "pushed", 48 << 20, "node:22-trixie-slim", null]);
  assert.match(pushed.digest, /^sha256:[0-9a-f]{64}$/);
  assert.deepEqual(Object.keys(pushed), await declared("DeployImage"));
  // a version named, to Docker Hub with no sign-in; one that fails says why
  api.deployPushFails = "The registry refused the push: it needs a name and a token that may push to docker.io/acme/shop:latest.";
  const named = await client.deployments.pushImage(d.id, { to: "acme/shop", run: live });
  assert.deepEqual([named.to, named.run], ["docker.io/acme/shop:latest", live]);
  assert.deepEqual(api.requests("POST", "/image$").at(-1).json(), { to: "acme/shop", run: live });
  const failed = await client.deployments.image(d.id);
  assert.deepEqual([failed.id, failed.state, failed.failure, failed.digest], [named.id, "failed", api.deployPushFails, null]);
  await assert.rejects(client.deployments.pushImage(d.id, { to: "acme/shop:3", run: "dpr_none" }), ConflictError);
  // what is asked wrongly is told before anything is sent
  const sent = api.requests("POST", "/image$").length;
  for (const params of [undefined, {}, { to: "" }, { to: "ghcr.io/acme/shop:1", username: "acme" }, { to: "ghcr.io/acme/shop:1", password_secret: "GHCR_TOKEN" },
    { to: "ghcr.io/acme/shop:1", run: "" }]) {
    await assert.rejects(client.deployments.pushImage(d.id, params), TypeError);
  }
  await assert.rejects(client.deployments.image(""), TypeError);
  assert.equal(api.requests("POST", "/image$").length, sent);
  // an agent's push meets no rule: it goes ahead where its rules hold a redeploy, and refuse one
  api.asAgent = true;
  api.deployPushFails = null;
  for (const rule of ["ask", "never"]) {
    api.deployRules.prod = rule;
    assert.equal((await client.deployments.pushImage(d.id, { to: `ghcr.io/acme/shop:${rule}` })).state, "pushing");
    assert.equal((await client.deployments.image(d.id)).state, "pushed");
  }
  await assert.rejects(client.deployments.redeploy(d.id), PermissionDeniedError);
});

test("the live version is started again", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create(REPO);
  await client.deployments.wait(d.id);
  const live = (await client.deployments.get(d.id)).live_run;
  const again = await client.deployments.restart(d.id);
  // (a run of its own, of the live version: nothing fetched or built)
  assert.deepEqual([again.run.why, again.run.rollback_to, again.lastResponse.status], ["restart", live, 202]);
  assert.equal(api.requests("POST", "/restart$").at(-1).json(), undefined);
  await assert.rejects(client.deployments.restart(d.id), ConflictError);
  const done = await client.deployments.wait(d.id);
  assert.deepEqual([done.live_run, done.run.live, done.run.build_s], [again.run.id, true, null]);
  assert.equal(api.requests("POST", "/restart$").length, 2);
});

test("a wait too long says so", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create(REPO);
  api.deployStuck = true;
  await assert.rejects(client.deployments.wait(d.id, { timeout_s: 1 }), WaitTimeoutError);
  assert.equal(api.requests("GET", "/wait$").at(-1).query.get("timeout_s"), "1");
  await assert.rejects(client.deployments.wait(d.id, { timeout_s: -1 }), TypeError);
});

test("it is listed, read, changed and deleted", async (t) => {
  const { api, client } = await setup(t);
  const a = await client.deployments.create({ ...REPO, name: "a", project: "prj_a" });
  const b = await client.deployments.create({ ...REPO, name: "b" });
  assert.deepEqual((await client.deployments.list()).map((d) => d.name), ["b", "a"]);
  assert.deepEqual((await client.deployments.list({ project: "prj_a" })).map((d) => d.id), [a.id]);
  assert.equal((await client.deployments.get(b.id)).name, "b");
  const changed = await client.deployments.update(b.id, { port: 9000, keep_awake: true });
  assert.deepEqual(api.requests("PATCH", "/v1/deployments/").at(-1).json(), { port: 9000, keep_awake: true });
  assert.deepEqual([changed.port, changed.keep_awake], [9000, true]);
  const rolls = await client.deployments.update(b.id, { auto_roll: true });
  assert.deepEqual(api.requests("PATCH", "/v1/deployments/").at(-1).json(), { auto_roll: true });
  assert.equal(rolls.auto_roll, true);
  assert.deepEqual((await client.deployments.runs(b.id)).map((r) => r.why), ["first"]);
  const log = await client.deployments.logs(b.id, { kind: "app" });
  assert.deepEqual([log.kind, log.text, log.done], ["app", "built", true]);
  const lines = await client.deployments.lines(b.id);
  assert.deepEqual(lines.lines.map((l) => [l.stream, l.text, l.instance]), [["stdout", "line 0", 1], ["stderr", "line 1", 1], ["stdout", "line 2", 1]]);
  assert.deepEqual([lines.lines[0].at, lines.next, lines.more, lines.done], ["2026-10-23T07:05:00.000Z", "c_3", false, false]);
  assert.deepEqual([...api.requests("GET", "/logs$").at(-1).query], [["kind", "app"], ["since", ""]]);
  const after = await client.deployments.lines(b.id, { since: lines.next, stream: "stderr", limit: 5 });
  assert.deepEqual(after.lines, []);
  assert.deepEqual([...api.requests("GET", "/logs$").at(-1).query], [["kind", "app"], ["since", "c_3"], ["stream", "stderr"], ["limit", "5"]]);
  // its request log: its last lines, what was not kept, and those of a status class after a place
  const reqs = await client.deployments.requestLines(b.id);
  assert.deepEqual(reqs.lines.map((l) => [l.method, l.path, l.status, l.instance, l.request_id]),
    [["GET", "/cart/0", 200, 1, "req_0"], ["GET", "/cart/1", 502, null, "req_1"], ["GET", "/cart/2", 200, 1, "req_2"]]);
  assert.deepEqual([reqs.lines[0].at, reqs.lines[0].ms, reqs.lines[0].bytes_in, reqs.lines[0].bytes_out], ["2026-11-22T10:00:30.123Z", 12.4, 412, 5120]);
  assert.deepEqual([reqs.not_kept, reqs.next, reqs.more], [[{ at: "2026-11-22T10:00:30Z", count: 50 }], "3", false]);
  assert.deepEqual([...api.requests("GET", "/logs$").at(-1).query], [["kind", "requests"]]);
  const bad = await client.deployments.requestLines(b.id, { since: "1", limit: 10, status: "5xx", path: "/cart" });
  assert.deepEqual([bad.lines.map((l) => l.path), bad.not_kept], [["/cart/1"], []]);
  assert.deepEqual([...api.requests("GET", "/logs$").at(-1).query], [["kind", "requests"], ["since", "1"], ["limit", "10"], ["status", "5xx"], ["path", "/cart"]]);
  await client.deployments.delete(b.id);
  await assert.rejects(client.deployments.get(b.id), NotFoundError);
});

test("a worker and a scheduled job are made, and a job is run now and its runs listed", async (t) => {
  const { api, client } = await setup(t);
  const job = await client.deployments.create({ source: { url: "https://github.com/acme/report" }, name: "report", start: "python3 report.py",
    runs_as: "job", schedule: "0 2 * * *", time_limit_s: 600 });
  assert.deepEqual(made(api).at(-1).json(), { source: { url: "https://github.com/acme/report" }, name: "report", start: "python3 report.py",
    runs_as: "job", schedule: "0 2 * * *", time_limit_s: 600 });
  assert.deepEqual([job.runs_as, job.schedule, job.time_limit_s, job.port, job.url, job.last_job_run, job.keep_awake], ["job", "0 2 * * *", 600, null, null, null, false]);
  const worker = await client.deployments.create({ source: { url: "https://github.com/acme/queue" }, name: "queue", start: "python3 worker.py", runs_as: "worker" });
  assert.deepEqual([worker.runs_as, worker.schedule, worker.time_limit_s, worker.port, worker.keep_awake], ["worker", null, null, null, true]);

  // Run now: once, a key sent with it, so that a retry never runs it twice
  const run = await client.deployments.runJob(job.deploy_project, job.id);
  assert.deepEqual([run.object, run.why, run.state, run.by.name, run.time_limit_s, run.exit_code, run.lastResponse.status],
    ["deploy_job_run", "hand", "running", "You", 600, null, 202]);
  const asked = api.requests("POST", `/v1/deploy/projects/${job.deploy_project}/services/${job.id}/runs$`).at(-1);
  assert.ok(asked.headers["idempotency-key"]);
  assert.equal(asked.body.length, 0);
  await assert.rejects(client.deployments.runJob(job.deploy_project, job.id), (e) => e instanceof ConflictError && e.message.includes("one runs at a time"));
  const runs = await client.deployments.jobRuns(job.deploy_project, job.id);
  assert.deepEqual(runs.map((r) => [r.id, r.state, r.exit_code, r.took_ms, r.tail]), [[run.id, "succeeded", 0, 14000, "Sent 12 reports.\n"]]);
  await assert.rejects(client.deployments.runJob(worker.deploy_project, worker.id), (e) =>
    e instanceof ConflictError && e.message.includes("Run now is for a scheduled job: this one runs as a worker"));
  assert.deepEqual(await client.deployments.jobRuns(worker.deploy_project, worker.id), []);
  await assert.rejects(client.deployments.jobRuns(worker.deploy_project, job.id), NotFoundError);

  // its schedule taken away - by hand alone - and a longer time limit
  const changed = await client.deployments.update(job.id, { schedule: "", time_limit_s: 7200 });
  assert.deepEqual(api.requests("PATCH", `/v1/deployments/${job.id}`).at(-1).json(), { schedule: "", time_limit_s: 7200 });
  assert.deepEqual([changed.schedule, changed.time_limit_s], [null, 7200]);
  assert.deepEqual(await declared("DeployJobRun"), ["object", "id", "deployment", "why", "by", "state", "due_at", "late_s", "started_at", "ended_at", "exit_code",
    "took_ms", "time_limit_s", "words", "tail", "version", "created_at"]);
});

test("a health check timeout is set, shown, turned off, and waits for Deploy", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop", health_timeout_s: 300 });
  assert.equal(made(api).at(-1).json().health_timeout_s, 300);
  assert.equal(d.health_timeout_s, 300);
  await client.deployments.wait(d.id);
  // none as it is made, 0 as left out
  const blog = await client.deployments.create({ ...REPO, name: "blog", health_timeout_s: 0 });
  assert.equal("health_timeout_s" in made(api).at(-1).json(), false);
  assert.equal(blog.health_timeout_s, null);
  // changed at once, and turned off with 0 or null: sent as null
  assert.equal((await client.deployments.update(d.id, { health_timeout_s: 90 })).health_timeout_s, 90);
  assert.deepEqual(api.requests("PATCH", `/v1/deployments/${d.id}$`).at(-1).json(), { health_timeout_s: 90 });
  for (const off of [0, null]) {
    assert.equal((await client.deployments.update(d.id, { health_timeout_s: off })).health_timeout_s, null);
    assert.deepEqual(api.requests("PATCH", `/v1/deployments/${d.id}$`).at(-1).json(), { health_timeout_s: null });
    await client.deployments.update(d.id, { health_timeout_s: 45 });
  }
  // out of its bounds, and for a worker, refused as the API refuses them
  for (const bad of [9, 901, -1, 1.5]) {
    await assert.rejects(client.deployments.update(d.id, { health_timeout_s: bad }), (e) =>
      e instanceof BadRequestError && e.message.includes("health_timeout_s is a whole number of seconds from 10 to 900, or null for none"));
  }
  await assert.rejects(client.deployments.create({ source: { url: "https://github.com/acme/queue" }, name: "queue", start: "python3 worker.py",
    runs_as: "worker", health_timeout_s: 60 }), (e) => e instanceof BadRequestError && e.message.includes("a worker has no web address to check: leave health_timeout_s out"));
  // kept for Deploy, in words, and applied by it; and turned off so
  const p = d.deploy_project;
  const waiting = await client.deployments.stage(p, d.id, { health_timeout_s: 120 });
  assert.deepEqual(api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/").at(-1).json(), { health_timeout_s: 120 });
  assert.deepEqual(waiting.map((c) => [c.field, c.before, c.after, c.words]), [["health_timeout_s", 45, 120, "Health check timeout: 45 s → 2 min"]]);
  assert.equal((await client.deployments.get(d.id)).health_timeout_s, 45);
  await client.deployments.apply(p);
  assert.equal((await client.deployments.wait(d.id)).health_timeout_s, 120);
  assert.deepEqual((await client.deployments.stage(p, d.id, { health_timeout_s: 0 })).map((c) => c.after), [null]);
  assert.deepEqual(api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/").at(-1).json(), { health_timeout_s: null });
  // a service added with one, and the answer's field declared
  const added = await client.deployments.addService(p, { source: { url: "https://github.com/acme/api" }, name: "api", start: "./api", port: 8080,
    health_timeout_s: 45 });
  assert.equal(adds(api).at(-1).json().health_timeout_s, 45);
  assert.equal(added.health_timeout_s, 45);
  assert.ok((await declared("Deployment")).includes("health_timeout_s"));
});

test("a command before it starts is set, shown, cleared, and waits for Deploy", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop", before_start: "npm run migrate" });
  assert.equal(made(api).at(-1).json().before_start, "npm run migrate");
  assert.equal(d.before_start, "npm run migrate");
  await client.deployments.wait(d.id);
  // none, as each is made
  const blog = await client.deployments.create({ ...REPO, name: "blog" });
  assert.equal("before_start" in made(api).at(-1).json(), false);
  assert.equal(blog.before_start, null);
  // changed, and cleared with "" or null: sent as said
  assert.equal((await client.deployments.update(d.id, { before_start: "./app migrate" })).before_start, "./app migrate");
  assert.deepEqual(api.requests("PATCH", `/v1/deployments/${d.id}$`).at(-1).json(), { before_start: "./app migrate" });
  for (const none of ["", null]) {
    assert.equal((await client.deployments.update(d.id, { before_start: none })).before_start, null);
    assert.deepEqual(api.requests("PATCH", `/v1/deployments/${d.id}$`).at(-1).json(), { before_start: none });
  }
  // refused as the API refuses it
  await assert.rejects(client.deployments.update(d.id, { before_start: "x".repeat(4097) }), (e) =>
    e instanceof BadRequestError && e.message.includes("before_start is a command of at most 4096 bytes"));
  // kept for Deploy, in words that never say it, and applied by it; and cleared so
  const p = d.deploy_project;
  const waiting = await client.deployments.stage(p, d.id, { before_start: "./app migrate" });
  assert.deepEqual(api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/").at(-1).json(), { before_start: "./app migrate" });
  assert.deepEqual(waiting.map((c) => [c.field, c.after, c.words]), [["before_start", "./app migrate", "Command before it starts: none → set"]]);
  assert.equal((await client.deployments.get(d.id)).before_start, null);
  await client.deployments.apply(p);
  assert.equal((await client.deployments.wait(d.id)).before_start, "./app migrate");
  assert.deepEqual((await client.deployments.stage(p, d.id, { before_start: "" })).map((c) => c.words), ["Command before it starts: set → none"]);
  assert.deepEqual(api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/").at(-1).json(), { before_start: "" });
  // a service added with one, and the answer's field declared
  const added = await client.deployments.addService(p, { source: { url: "https://github.com/acme/api" }, name: "api", start: "./api", port: 8080,
    before_start: "./api migrate" });
  assert.equal(adds(api).at(-1).json().before_start, "./api migrate");
  assert.equal(added.before_start, "./api migrate");
  assert.ok((await declared("Deployment")).includes("before_start"));
  // and its step, as a run names it
  const types = await readFile(new URL("../dist/types.d.ts", import.meta.url), "utf8");
  for (const name of ["DeployRun", "DeployStep"]) {
    const block = new RegExp(`^export interface ${name} \\{$([\\s\\S]*?)^\\}$`, "m").exec(types)?.[1] ?? "";
    assert.match(block, /^\s+step: [^;]*"build" \| "before" \| "start"/m, name);
  }
});

test("what a deployment can reach is said, changed, and waits for Deploy", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop", reach: { to: "names", names: ["api.example.com", "*.stripe.com"] } });
  assert.deepEqual(made(api).at(-1).json().reach, { to: "names", names: ["api.example.com", "*.stripe.com"] });
  assert.deepEqual(d.reach, { to: "names", names: ["api.example.com", "*.stripe.com"] });
  // one made without it reaches everything, as every deployment always could - and nothing is sent for it
  const other = await client.deployments.create({ ...REPO, name: "other" });
  assert.equal("reach" in made(api).at(-1).json(), false);
  assert.deepEqual(other.reach, { to: "everything", names: [] });
  const changed = await client.deployments.update(d.id, { reach: { to: "nothing" } });
  assert.deepEqual(api.requests("PATCH", `/v1/deployments/${d.id}`).at(-1).json(), { reach: { to: "nothing" } });
  assert.deepEqual(changed.reach, { to: "nothing", names: [] });
  await client.deployments.wait(d.id);
  // through its project, it waits for Deploy as every setting does
  const p = d.deploy_project;
  const waiting = await client.deployments.stage(p, d.id, { reach: { to: "names", names: ["example.com"] } });
  assert.deepEqual(waiting.map((c) => [c.field, c.before, c.after]), [["reach", { to: "nothing", names: [] }, { to: "names", names: ["example.com"] }]]);
  assert.equal((await client.deployments.get(d.id)).reach.to, "nothing");
  await client.deployments.apply(p);
  assert.deepEqual((await client.deployments.wait(d.id)).reach, { to: "names", names: ["example.com"] });
  // the library says it, as the API does
  assert.ok((await declared("Deployment")).includes("reach"));
  assert.deepEqual(await declared("DeployReach"), ["to", "names"]);
});

test("the most a request to its address may carry is set, waits for Deploy, and is turned off", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop", upload_limit_mb: 25 });
  assert.equal(made(api).at(-1).json().upload_limit_mb, 25);
  assert.equal(d.upload_limit_mb, 25);
  // one made without it has none but the 512 MB every request has - and nothing is sent for it
  const other = await client.deployments.create({ ...REPO, name: "other" });
  assert.equal("upload_limit_mb" in made(api).at(-1).json(), false);
  assert.equal(other.upload_limit_mb, 0);
  // changed at once; 0 is sent, as it is what turns it off
  assert.equal((await client.deployments.update(d.id, { upload_limit_mb: 10 })).upload_limit_mb, 10);
  assert.deepEqual(api.requests("PATCH", `/v1/deployments/${d.id}`).at(-1).json(), { upload_limit_mb: 10 });
  assert.equal((await client.deployments.update(d.id, { upload_limit_mb: 0 })).upload_limit_mb, 0);
  assert.deepEqual(api.requests("PATCH", `/v1/deployments/${d.id}`).at(-1).json(), { upload_limit_mb: 0 });
  await client.deployments.wait(d.id);
  // through its project, it waits for Deploy as every setting does
  const p = d.deploy_project;
  const waiting = await client.deployments.stage(p, d.id, { upload_limit_mb: 5 });
  assert.deepEqual(api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/").at(-1).json(), { upload_limit_mb: 5 });
  assert.deepEqual(waiting.map((c) => [c.field, c.before, c.after]), [["upload_limit_mb", 0, 5]]);
  assert.equal((await client.deployments.get(d.id)).upload_limit_mb, 0);
  await client.deployments.apply(p);
  assert.equal((await client.deployments.wait(d.id)).upload_limit_mb, 5);
  // a service added with one; a worker has no web address, and the API refuses one for it
  const added = await client.deployments.addService(p, { source: { url: "https://github.com/acme/api" }, start: "./api", port: 8080, name: "api", upload_limit_mb: 2 });
  assert.equal(adds(api).at(-1).json().upload_limit_mb, 2);
  assert.equal(added.upload_limit_mb, 2);
  await assert.rejects(client.deployments.create({ source: { url: "https://github.com/acme/w" }, start: "./w", runs_as: "worker", upload_limit_mb: 5 }),
    (e) => e instanceof BadRequestError && e.message.includes("has no web address: leave upload_limit_mb out"));
  // what the library takes, before anything is asked, in the API's own words: a whole number from 0 to 512
  const asked = api.seen.length;
  for (const bad of [513, -1, 1.5, "5", true, Number.NaN]) {
    for (const call of [
      () => client.deployments.update(d.id, { upload_limit_mb: bad }),
      () => client.deployments.stage(p, d.id, { upload_limit_mb: bad }),
      () => client.deployments.create({ ...REPO, upload_limit_mb: bad }),
      () => client.deployments.addService(p, { source: { url: "https://github.com/acme/x" }, start: "x", port: 1, upload_limit_mb: bad }),
    ]) {
      await assert.rejects(call(), (e) => e instanceof RangeError &&
        e.message === "upload_limit_mb is a whole number of MB from 1 to 512, or 0 for none but the 512 MB every request has", String(bad));
    }
  }
  assert.equal(api.seen.length, asked);
  assert.equal((await client.deployments.update(d.id, { upload_limit_mb: 512 })).upload_limit_mb, 512);
  // the library says it, as the API does
  assert.ok((await declared("Deployment")).includes("upload_limit_mb"));
});

test("watch paths are set, cleared, and wait for Deploy", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop", watch: ["api/**", "!**/*.md"] });
  assert.deepEqual(made(api).at(-1).json().watch, ["api/**", "!**/*.md"]);
  assert.deepEqual(d.watch, ["api/**", "!**/*.md"]);
  // one made without has none, every push deploying it as before - and nothing is sent for it
  const other = await client.deployments.create({ source: { url: "https://github.com/acme/other" }, start: "npm start", port: 3000, name: "other" });
  assert.equal("watch" in made(api).at(-1).json(), false);
  assert.deepEqual(other.watch, []);
  // changed at once, in place of those it has; an empty list for every push
  const changed = await client.deployments.update(d.id, { watch: ["/shared/**", "api/**"] });
  assert.deepEqual(api.requests("PATCH", `/v1/deployments/${d.id}`).at(-1).json(), { watch: ["/shared/**", "api/**"] });
  assert.deepEqual(changed.watch, ["/shared/**", "api/**"]);
  assert.deepEqual((await client.deployments.update(d.id, { watch: [] })).watch, []);
  assert.deepEqual(api.requests("PATCH", `/v1/deployments/${d.id}`).at(-1).json(), { watch: [] });
  await client.deployments.wait(d.id);
  // through its project, it waits for Deploy as every setting does
  const p = d.deploy_project;
  const waiting = await client.deployments.stage(p, d.id, { watch: ["api/**"] });
  assert.deepEqual(api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/").at(-1).json(), { watch: ["api/**"] });
  assert.deepEqual(waiting.map((c) => [c.field, c.before, c.after, c.words]), [["watch", [], ["api/**"], "Watch paths: every file → 1 pattern"]]);
  assert.deepEqual((await client.deployments.get(d.id)).watch, []);
  await client.deployments.apply(p);
  assert.deepEqual((await client.deployments.wait(d.id)).watch, ["api/**"]);
  // a service added with its own, from its folder
  const web = await client.deployments.addService(p, { ...REPO, root: "apps/web", port: 3001, name: "web", watch: ["src/**"] });
  assert.deepEqual(adds(api).at(-1).json().watch, ["src/**"]);
  assert.deepEqual(web.watch, ["src/**"]);
  // what the API refuses, in its words
  await assert.rejects(client.deployments.update(d.id, { watch: ["api/**", "!"] }),
    (e) => e instanceof BadRequestError && e.message.includes("! alone leaves out nothing"));
  // what the library takes, before anything is asked: a list of patterns, never one alone
  const asks = () => [made(api), adds(api), api.requests("PATCH", `/v1/deployments/${d.id}`),
    api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/")].map((r) => r.length);
  const asked = asks();
  for (const bad of ["api/**", [3]]) {
    await assert.rejects(client.deployments.create({ ...REPO, name: "bad", watch: bad }), TypeError);
    await assert.rejects(client.deployments.addService(p, { ...REPO, root: "apps/bad", port: 3002, name: "bad", watch: bad }), TypeError);
    await assert.rejects(client.deployments.update(d.id, { watch: bad }), TypeError);
    await assert.rejects(client.deployments.stage(p, d.id, { watch: bad }), TypeError);
  }
  assert.deepEqual(asks(), asked);
  // the library says it, as the API does
  assert.ok((await declared("Deployment")).includes("watch"));
});

test("each service added to a project says what it can reach", async (t) => {
  const { api, client } = await setup(t);
  const p = await client.deployments.createProject({ name: "stack" });
  const queue = await client.deployments.addService(p.id, { source: { url: "https://github.com/acme/queue" }, start: "python3 worker.py", name: "queue",
    kind: "worker", reach: { to: "names", names: ["api.example.com"] } });
  assert.deepEqual(adds(api).at(-1).json().reach, { to: "names", names: ["api.example.com"] });
  assert.deepEqual(queue.reach, { to: "names", names: ["api.example.com"] });
  // beside it, one that waits for Deploy keeps its own
  const report = await client.deployments.addService(p.id, { source: { url: "https://github.com/acme/report" }, start: "python3 report.py", name: "report",
    kind: "job", reach: { to: "nothing" } });
  assert.deepEqual([report.state, report.reach], ["waiting_for_deploy", { to: "nothing", names: [] }]);
  // one added without it reaches everything - and nothing is sent for it
  const web = await client.deployments.addService(p.id, { source: { url: "https://github.com/acme/web" }, start: "npm start", port: 3000, name: "web" });
  assert.equal("reach" in adds(api).at(-1).json(), false);
  assert.deepEqual(web.reach, { to: "everything", names: [] });
});

test("a deployment says its deploy project, and the projects are listed and read whole", async (t) => {
  const { api, client } = await setup(t);
  const a = await client.deployments.create({ ...REPO, name: "a" });
  const b = await client.deployments.create({ ...REPO, name: "b" });
  assert.match(a.deploy_project, /^dpj_/);
  assert.match(a.environment, /^den_/);
  const read = await client.deployments.get(a.id);
  assert.deepEqual([read.deploy_project, read.environment], [a.deploy_project, a.environment]);
  const projects = await client.deployments.projects();
  assert.equal(api.requests("GET", "/v1/deploy/projects$").length, 1);
  assert.deepEqual(projects.map((p) => [p.object, p.id, p.name, p.state]), [["deploy_project", b.deploy_project, "b", "building"], ["deploy_project", a.deploy_project, "a", "building"]]);
  assert.deepEqual([projects[1].last_deploy.service, projects[1].last_deploy.why, projects[1].last_deploy.progress, projects[1].environments], [a.id, "first", 0, undefined]);
  // (its services as the list gives them)
  assert.deepEqual(projects[1].services, [{ object: "deploy_service", id: a.id, name: "a", kind: "production", state: "building", asleep: false }]);
  // (its name's address from the moment it is made, live or not)
  assert.deepEqual([projects[1].url, projects[1].address], [null, "https://a.run.wheelmachine.ai"]);
  const one = await client.deployments.project(a.deploy_project);
  assert.deepEqual([one.id, one.month_usd, one.lastResponse.status], [a.deploy_project, 0, 200]);
  assert.deepEqual(one.environments.map((e) => [e.id, e.name, e.kind, e.pull_request]), [[a.environment, "production", "production", null]]);
  assert.deepEqual(one.services.map((s) => [s.id, s.deploy_project]), [[a.id, a.deploy_project]]);
  assert.deepEqual(one.instances.map((i) => [i.service, i.number, i.kind]), [[a.id, 1, "first"]]);
  assert.deepEqual([one.last_deploy.who.kind, one.last_deploy.who.name], ["person", "You"]);
  await assert.rejects(client.deployments.project("dpj_01jb2xk3n4p5q6r7s8t9v0w1x2"), NotFoundError);
  await assert.rejects(client.deployments.project(""), TypeError);
});

test("a deployment and its instances show no machine", async (t) => {
  const { client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop" });
  assert.equal("machine" in d, false);
  const one = await client.deployments.project(d.deploy_project);
  assert.equal("machine" in one.instances[0], false);
  // nor do the library's types say one, for a deployment or an instance of it
  assert.equal((await declared("Deployment")).includes("machine"), false);
  assert.deepEqual(await declared("DeployInstance"), ["object", "service", "number", "kind", "created_at"]);
  // and they say what is a deployment's own: its usage, its credit entries, its secrets
  assert.deepEqual(await declared("DeploymentUsageLine"),
    ["deployment", "name", "project", "deploy_project", "made_by", "held_by", "running_seconds", "amount", "usd"]);
  assert.ok((await declared("Usage")).includes("deployments"));
  assert.deepEqual((await declared("CreditEntry")).filter((f) => f.startsWith("deployment")), ["deployment", "deployment_name"]);
  assert.ok((await declared("Secret")).includes("deployments"));
});

test("a deployment's running time is a line of its own in the usage", async (t) => {
  const { client } = await setup(t);
  const m = await client.machines.create({ name: "box" });
  const d = await client.deployments.create({ ...REPO, name: "shop" });
  const usage = await client.usage();
  assert.deepEqual(usage.machines.map((l) => l.machine), [m.id]);
  assert.deepEqual(usage.deployments, [{ deployment: d.id, name: "shop", project: d.project, deploy_project: d.deploy_project, made_by: null,
    held_by: null, running_seconds: 120, amount: 0.02, usd: 0.02 }]);
  // the total adds both
  assert.deepEqual([usage.total, usage.total_usd], [0.03, 0.03]);
});

test("an empty deploy project is made, its name looked at, and deleted whole", async (t) => {
  const { api, client } = await setup(t);
  const free = await client.deployments.checkName("shop");
  assert.deepEqual([free.object, free.label, free.free, free.why, free.address], ["deploy_name", "shop", true, null, "https://shop.run.wheelmachine.ai"]);
  const p = await client.deployments.createProject({ name: "shop", place: "helsinki" });
  assert.deepEqual([p.name, p.place, p.state, p.url, p.address, p.last_deploy, p.services, p.instances, p.lastResponse.status],
    ["shop", "helsinki", null, null, "https://shop.run.wheelmachine.ai", null, [], [], 201]);
  assert.deepEqual(p.environments.map((e) => [e.name, e.kind]), [["production", "production"]]);
  const made = api.requests("POST", "/v1/deploy/projects$").at(-1);
  assert.deepEqual(JSON.parse(made.body.toString()), { name: "shop", place: "helsinki" });
  assert.ok(made.headers["idempotency-key"]);
  const taken = await client.deployments.checkName("shop");
  assert.deepEqual([taken.free, taken.why, taken.address], [false, "That name is taken.", null]);
  assert.equal((await client.deployments.checkName("Shop")).why, "Small letters, digits and single dashes, at most 40.");
  await assert.rejects(client.deployments.createProject({ name: "shop" }), ConflictError);
  await assert.rejects(client.deployments.createProject({ name: "Shop" }), BadRequestError);
  assert.deepEqual((await client.deployments.projects()).map((x) => x.id), [p.id]);
  assert.equal((await client.deployments.project(p.id)).name, "shop");
  await client.deployments.deleteProject(p.id);
  assert.equal(api.requests("DELETE", "/v1/deploy/projects/").at(-1).path, `/v1/deploy/projects/${p.id}`);
  assert.deepEqual(await client.deployments.projects(), []);
  await assert.rejects(client.deployments.deleteProject(p.id), NotFoundError);
  await assert.rejects(client.deployments.checkName(""), TypeError);
});

test("Production is copied into an environment, listed, read and deleted whole", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop" });
  const p = d.deploy_project;
  const e = await client.deployments.createEnvironment(p, { name: "staging" });
  assert.deepEqual([e.object, e.name, e.kind, e.from, e.address, e.pull_request, e.ready_ms, e.lastResponse.status],
    ["deploy_environment", "staging", "copy", d.environment, "https://staging-shop.run.wheelmachine.ai", null, null, 201]);
  const made = api.requests("POST", "/v1/deploy/projects/[^/]+/environments$").at(-1);
  assert.deepEqual([made.path, JSON.parse(made.body.toString())], [`/v1/deploy/projects/${p}/environments`, { name: "staging" }]);
  assert.ok(made.headers["idempotency-key"]);
  // Production first, with the services of it
  const envs = await client.deployments.environments(p);
  assert.deepEqual(envs.map((x) => [x.id, x.kind, x.services, x.from]), [[d.environment, "production", [d.id], null], [e.id, "copy", [], d.environment]]);
  assert.equal(envs[0].address, "https://shop.run.wheelmachine.ai");
  assert.equal((await client.deployments.environment(p, e.id)).name, "staging");
  // a copy of the copy, `from` sent as the API names it
  await client.deployments.createEnvironment(p, { name: "qa", from: e.id });
  assert.deepEqual(api.requests("POST", "/v1/deploy/projects/[^/]+/environments$").at(-1).json(), { name: "qa", from: e.id });
  await assert.rejects(client.deployments.createEnvironment(p, { name: "staging" }), ConflictError);
  await assert.rejects(client.deployments.createEnvironment(p, { name: "pr-7" }), BadRequestError);
  await assert.rejects(client.deployments.createEnvironment(p, { name: "Staging" }), BadRequestError);
  await assert.rejects(client.deployments.deleteEnvironment(p, d.environment), ConflictError);
  await client.deployments.deleteEnvironment(p, e.id);
  assert.equal(api.requests("DELETE", "/v1/deploy/projects/").at(-1).path, `/v1/deploy/projects/${p}/environments/${e.id}`);
  assert.deepEqual((await client.deployments.environments(p)).map((x) => x.name), ["production", "qa"]);
  await assert.rejects(client.deployments.environment(p, e.id), NotFoundError);
  await assert.rejects(client.deployments.environment(p, ""), TypeError);
  // the types say each field the API gives
  const fields = await declared("DeployEnvironment");
  for (const f of ["from", "address", "services", "ready_ms"]) assert.ok(fields.includes(f), f);
});

test("changes wait for Deploy, and are applied in one run", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop" });
  await client.deployments.wait(d.id);
  const p = d.deploy_project;
  const waiting = await client.deployments.stage(p, d.id, { port: 8080, start: "node app.js" });
  assert.deepEqual(api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/").at(-1).json(), { port: 8080, start: "node app.js" });
  assert.deepEqual(
    waiting.map((c) => [c.object, c.field, c.before, c.after, c.state, c.run, c.by.kind]).sort(),
    [["deploy_change", "port", 3000, 8080, "waiting", null, "person"], ["deploy_change", "start", "npm start", "node app.js", "waiting", null, "person"]],
  );
  // nothing changes before Deploy, and the old route is not used
  assert.equal((await client.deployments.get(d.id)).port, 3000);
  assert.equal(api.requests("PATCH", "/v1/deployments/").length, 0);
  // a newer change of a setting takes the place of the older, and says so; one given what is live takes its change back
  const port = (await client.deployments.stage(p, d.id, { port: 9000 })).find((c) => c.field === "port");
  assert.deepEqual([port.after, port.replaced.after], [9000, 8080]);
  assert.deepEqual((await client.deployments.stage(p, d.id, { port: 3000 })).map((c) => c.field), ["start"]);
  const [start] = await client.deployments.changes(p, d.environment);
  assert.equal(api.requests("GET", "/v1/deploy/projects/[^/]+/changes$").at(-1).query.get("environment"), d.environment);
  await client.deployments.discard(p, start.id);
  assert.deepEqual(await client.deployments.changes(p), []);
  await assert.rejects(client.deployments.apply(p), ConflictError);
  // applied: one run, the changes live with it
  await client.deployments.stage(p, d.id, { port: 8080, build: "make" });
  const done = await client.deployments.apply(p);
  assert.deepEqual(
    [done.object, done.project, done.environment, done.services[0].service, done.services[0].state, done.services[0].changes.length, done.lastResponse.status],
    ["deploy_changes", p, d.environment, d.id, "deploying", 2, 202],
  );
  assert.equal(api.requests("POST", "/v1/deploy/projects/[^/]+/deploy$").at(-1).body.length, 0);
  const deploying = await client.deployments.changes(p);
  assert.deepEqual([...new Set(deploying.map((c) => `${c.state} ${c.run}`))], [`deploying ${done.services[0].run}`]);
  await assert.rejects(client.deployments.discard(p, deploying[0].id), ConflictError);
  const live = await client.deployments.wait(d.id);
  assert.deepEqual([live.port, live.build, live.run.why], [8080, "make", "changes"]);
  assert.deepEqual(await client.deployments.changes(p), []);
  // a removal goes alone, and deletes it at Deploy
  await assert.rejects(client.deployments.stage(p, d.id, { remove: true, port: 1 }), WheelmachineError);
  assert.deepEqual((await client.deployments.stage(p, d.id, { remove: true })).map((c) => c.kind), ["remove"]);
  assert.deepEqual(await client.deployments.stage(p, d.id, { remove: false }), []);
  await client.deployments.stage(p, d.id, { remove: true });
  assert.equal((await client.deployments.apply(p, d.environment)).services[0].state, "removed");
  assert.deepEqual(api.requests("POST", "/v1/deploy/projects/[^/]+/deploy$").at(-1).json(), { environment: d.environment });
  await assert.rejects(client.deployments.get(d.id), NotFoundError);
  await assert.rejects(client.deployments.changes(""), TypeError);
  await assert.rejects(client.deployments.stage(p, "", { port: 1 }), TypeError);
  await assert.rejects(client.deployments.discard(p, ""), TypeError);
  await assert.rejects(client.deployments.apply(""), TypeError);
});

test("variables wait for Deploy, and a secret is named, never sent", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop" });
  await client.deployments.wait(d.id);
  const p = d.deploy_project;
  assert.deepEqual(await client.deployments.variables(p), []);
  // added: a change that waits, its value as it is
  const waiting = await client.deployments.addVariable(p, "LOG_LEVEL", { value: "debug", used_by: [d.id] });
  assert.deepEqual(api.requests("POST", "/v1/deploy/projects/[^/]+/vars$").at(-1).json(), { name: "LOG_LEVEL", value: "debug", used_by: [d.id] });
  assert.deepEqual(
    waiting.map((c) => [c.kind, c.field, c.before, c.after, c.state]),
    [["var", "LOG_LEVEL", null, { value: "debug" }, "waiting"]],
  );
  // a secret by its name alone: no value goes out, and none comes back
  await client.secrets.set("STRIPE_KEY", "sk_live_never_in_a_variable");
  await client.deployments.addVariable(p, "STRIPE_KEY", { from_secrets: true, used_by: [d.id] });
  assert.deepEqual(api.requests("POST", "/v1/deploy/projects/[^/]+/vars$").at(-1).json(), { name: "STRIPE_KEY", from_secrets: true, used_by: [d.id] });
  const listed = await client.deployments.variables(p, d.environment);
  assert.equal(api.requests("GET", "/v1/deploy/projects/[^/]+/vars$").at(-1).query.get("environment"), d.environment);
  const level = listed.find((v) => v.name === "LOG_LEVEL");
  const key = listed.find((v) => v.name === "STRIPE_KEY");
  assert.deepEqual([level.object, level.value, level.secret, level.used_by, level.change.kind, level.change.state, level.changed_by.you],
    ["deploy_var", "debug", false, [d.id], "add", "waiting", true]);
  assert.deepEqual([key.value, key.secret, key.from_secrets, key.set_by], [null, true, true, null]);
  assert.ok(!JSON.stringify(listed).includes("sk_live_never_in_a_variable"));
  // changed, and removed - one only waiting to be added is let go at once
  await client.deployments.changeVariable(p, "LOG_LEVEL", { value: "info" });
  assert.deepEqual(api.requests("PATCH", "/v1/deploy/projects/[^/]+/vars/LOG_LEVEL$").at(-1).json(), { value: "info" });
  assert.deepEqual(await client.deployments.removeVariable(p, "STRIPE_KEY"), []);
  assert.deepEqual((await client.deployments.variables(p)).map((v) => v.value), ["info"]);
  // nothing changes before Deploy; applied, the deployment gets it
  await client.deployments.apply(p);
  await client.deployments.wait(d.id);
  assert.deepEqual((await client.deployments.variables(p)).map((v) => [v.name, v.value, v.change]), [["LOG_LEVEL", "info", null]]);
  const removed = await client.deployments.removeVariable(p, "LOG_LEVEL", { service: d.id, environment: d.environment });
  const asked = api.requests("DELETE", "/v1/deploy/projects/[^/]+/vars/LOG_LEVEL$").at(-1).query;
  assert.deepEqual([asked.get("service"), asked.get("environment")], [d.id, d.environment]);
  assert.deepEqual(removed.map((c) => [c.kind, c.before, c.after]), [["var", { value: "info" }, null]]);
  assert.deepEqual((await client.deployments.variables(p)).map((v) => v.change?.kind), ["remove"]);
  await assert.rejects(client.deployments.variables(""), TypeError);
  await assert.rejects(client.deployments.addVariable(p, "lower", { value: "x", used_by: [d.id] }), TypeError);
  await assert.rejects(client.deployments.addVariable(p, "API_URL", { value: "x", used_by: d.id }), TypeError);
  await assert.rejects(client.deployments.changeVariable(p, "9LIVES", { value: "x" }), TypeError);
  await assert.rejects(client.deployments.removeVariable(p, ""), TypeError);
});

test("a service is added from an image, or built from its Dockerfile, as a deployment is", async (t) => {
  const { api, client } = await setup(t);
  const p = await client.deployments.createProject({ name: "stack" });
  const image = { source: { image: "registry.example.com/team/web:3", username: "acme", password_secret: "REGISTRY_TOKEN" } };
  const web = await client.deployments.addService(p.id, image);
  assert.deepEqual(adds(api).at(-1).json(), image);
  assert.deepEqual([web.source.kind, web.source.image, web.port_from_image], ["image", "registry.example.com/team/web:3", true]);
  const built = { name: "tool", source: { url: "https://github.com/acme/tool" }, dockerfile: "Dockerfile" };
  const tool = await client.deployments.addService(p.id, built);
  assert.deepEqual(adds(api).at(-1).json(), built);
  assert.deepEqual([tool.dockerfile, tool.build], ["Dockerfile", ""]);
});

test("a service is added to a project, and the first is deployed at once", async (t) => {
  const { api, client } = await setup(t);
  const p = await client.deployments.createProject({ name: "shop", place: "helsinki" });
  const env = p.environments[0].id;
  const asked = {
    name: "web", kind: "app", source: { connection: "code_1", repo: "acme/shop" }, root: "apps/web", branch: "main", build: "npm ci", start: "npm start",
    port: 3000, cpus: 4, region: "helsinki", secrets: ["API_KEY"], keep_awake: true, health_path: "/health", push_deploys: false, previews: true,
    previews_get_secrets: false, environment: env,
  };
  const web = await client.deployments.addService(p.id, asked);
  const seen = adds(api).at(-1);
  assert.equal(seen.path, `/v1/deploy/projects/${p.id}/services`);
  assert.deepEqual(seen.json(), asked);
  assert.ok(seen.headers["idempotency-key"]);
  assert.equal(web.lastResponse.status, 201);
  // (the first of its Production: deployed at once, in its project's team and place, and reached at its project's address)
  assert.deepEqual([web.deploy_project, web.environment, web.project, web.region, web.root, web.state, web.run.why],
    [p.id, env, p.project, "helsinki", "apps/web", "building", "first"]);
  assert.equal((await client.deployments.wait(web.id)).url, "https://shop.run.wheelmachine.ai");
  assert.deepEqual(await client.deployments.changes(p.id), []);
  // a key given is the key sent
  await client.deployments.addService(p.id, { source: { url: "https://github.com/acme/api" }, start: "./app", port: 8080, name: "api" }, { idempotencyKey: "add-api-1" });
  assert.equal(adds(api).at(-1).headers["idempotency-key"], "add-api-1");
  await assert.rejects(client.deployments.addService("", { source: { url: "https://github.com/acme/x" }, start: "x", port: 1 }), TypeError);
});

test("a service added beside others waits for Deploy, and goes with its change", async (t) => {
  const { api, client } = await setup(t);
  const p = await client.deployments.createProject({ name: "shop" });
  const web = await client.deployments.addService(p.id, { source: { url: "https://github.com/acme/web" }, start: "npm start", port: 3000, name: "web" });
  await client.deployments.wait(web.id);
  const svc = await client.deployments.addService(p.id, { source: { connection: "code_1", repo: "acme/shop" }, root: "services/api", start: "./app", port: 8080, name: "api" });
  // nothing of it runs until Deploy: it waits, with the change that adds it
  assert.deepEqual([svc.state, svc.run, svc.root, svc.url], ["waiting_for_deploy", null, "services/api", null]);
  const added = await client.deployments.changes(p.id);
  assert.deepEqual(added.map((c) => [c.kind, c.service, c.field, c.before, c.after, c.words, c.state, c.run]),
    [["add", svc.id, null, null, null, "api is added", "waiting", null]]);
  await assert.rejects(client.deployments.redeploy(svc.id), (e) => e instanceof ConflictError && e.detail === "it is added with the next Deploy: press Deploy");
  const whole = await client.deployments.project(p.id);
  assert.deepEqual([whole.services.map((s) => s.id), whole.instances.map((i) => i.service), whole.state, whole.url],
    [[web.id, svc.id], [web.id], "live", "https://shop.run.wheelmachine.ai"]);
  assert.deepEqual((await client.deployments.projects())[0].services.map((s) => [s.name, s.state]), [["web", "live"], ["api", "waiting_for_deploy"]]);
  // Deploy begins its first run; live, it is reached at its own name and its project's
  const done = await client.deployments.apply(p.id);
  assert.deepEqual(done.services.map((s) => [s.service, s.state, s.changes]), [[svc.id, "deploying", [added[0].id]]]);
  const first = await client.deployments.get(svc.id);
  assert.deepEqual([first.state, first.run.why], ["building", "first"]);
  assert.equal((await client.deployments.wait(svc.id)).url, "https://api-shop.run.wheelmachine.ai");
  assert.deepEqual(await client.deployments.changes(p.id), []);
  // two services of a project are never called alike
  await assert.rejects(client.deployments.addService(p.id, { source: { url: "https://github.com/acme/other" }, start: "x", port: 1, name: "api" }),
    (e) => e instanceof ConflictError && e.detail === "This project has a service called api already: give it another name.");
  // one of files gets them once Deploy has begun its first run; its change discarded, it is deleted, never having run
  const docs = await client.deployments.addService(p.id, { source: { upload: true }, start: "npx serve", port: 3000, name: "docs" });
  assert.deepEqual(adds(api).at(-1).json(), { source: { upload: true }, start: "npx serve", port: 3000, name: "docs" });
  await assert.rejects(client.deployments.sendFiles(docs.id, new TextEncoder().encode("a tar archive")),
    (e) => e instanceof ConflictError && e.detail === "it is added with the next Deploy: press Deploy, then send its files");
  assert.equal(api.deploySent.has(docs.id), false);
  await client.deployments.discard(p.id, (await client.deployments.changes(p.id))[0].id);
  await assert.rejects(client.deployments.get(docs.id), NotFoundError);
  assert.deepEqual([(await client.deployments.project(p.id)).services.map((s) => s.name), await client.deployments.changes(p.id)], [["web", "api"], []]);
});

test("a service that cannot be added says why", async (t) => {
  const { api, client } = await setup(t);
  const p = await client.deployments.createProject({ name: "shop", place: "helsinki" });
  const repo = { source: { url: "https://github.com/acme/shop" }, start: "npm start", port: 3000 };
  for (const [asked, words] of [
    [{ kind: "worker" }, "a worker has no web address: leave port out"],
    [{ kind: "cron" }, "kind is app, worker or job"],
    [{ environment: `den_${"0".repeat(26)}` }, "a service is added to Production: leave environment out"],
    [{ region: "frankfurt" }, "a service runs where its project runs: leave region out"],
    [{ root: "../web" }, "root is a folder of the repository, such as apps/web"],
    [{ source: { upload: true }, root: "apps/web" }, "root is a folder of a repository: files and templates have none"],
    [{ source: { image: "example/shop:1" }, start: undefined, port: undefined, root: "apps/web" }, "root is a folder of a repository: an image has none"],
    [{ source: undefined, template: "next-go-api" }, "Next.js + Go API is a project of several services: make a project from it (POST /v1/deploy/projects)"],
  ]) {
    await assert.rejects(client.deployments.addService(p.id, { ...repo, ...asked }), (e) => e instanceof BadRequestError && e.detail === words, JSON.stringify(asked));
  }
  await assert.rejects(client.deployments.addService("dpj_01jb2xk3n4p5q6r7s8t9v0w1x2", repo), (e) => e instanceof NotFoundError && e.detail === "no such deploy project");
  assert.deepEqual((await client.deployments.project(p.id)).services, []);
  // a template of one service is added as one
  const site = await client.deployments.addService(p.id, { template: "nextjs", name: "site" });
  assert.deepEqual(adds(api).at(-1).json(), { template: "nextjs", name: "site" });
  assert.deepEqual([site.template, site.source.kind, site.state, site.root], ["nextjs", "upload", "building", null]);
});

test("a worker and a scheduled job are added as services", async (t) => {
  const { api, client } = await setup(t);
  const p = await client.deployments.createProject({ name: "shop" });
  await client.deployments.addService(p.id, { source: { url: "https://github.com/acme/shop" }, start: "npm start", port: 3000, name: "web" });
  const job = await client.deployments.addService(p.id, {
    source: { url: "https://github.com/acme/shop" }, start: "python3 report.py", name: "report", kind: "job", schedule: "0 2 * * *", time_limit_s: 600,
  });
  assert.deepEqual(adds(api).at(-1).json(), {
    source: { url: "https://github.com/acme/shop" }, start: "python3 report.py", name: "report", kind: "job", schedule: "0 2 * * *", time_limit_s: 600,
  });
  assert.deepEqual([job.runs_as, job.schedule, job.time_limit_s, job.state, job.url, job.port], ["job", "0 2 * * *", 600, "waiting_for_deploy", null, null]);
  const queue = await client.deployments.addService(p.id, { source: { url: "https://github.com/acme/shop" }, start: "python3 worker.py", name: "queue", kind: "worker" });
  assert.deepEqual([queue.runs_as, queue.keep_awake, queue.schedule, queue.time_limit_s], ["worker", true, null, null]);
  // a template says how its service runs
  await assert.rejects(client.deployments.addService(p.id, { template: "nextjs", kind: "job" }),
    (e) => e instanceof BadRequestError && e.detail === "a template says how it runs: leave kind out");
});

test("a service whose answer was lost is given back, not added twice", async (t) => {
  const { api, client } = await setup(t);
  const p = await client.deployments.createProject({ name: "shop" });
  api.fault("POST", "/services$", { drop: "after" });
  const d = await client.deployments.addService(p.id, { source: { url: "https://github.com/acme/shop" }, start: "npm start", port: 3000, name: "web" });
  const keys = adds(api).map((s) => s.headers["idempotency-key"]);
  assert.equal(keys.length, 2);
  assert.equal(keys[0], keys[1]);
  assert.deepEqual([d.lastResponse.status, d.lastResponse.replayed], [201, true]);
  assert.deepEqual((await client.deployments.project(p.id)).services.map((s) => s.id), [d.id]);
});

test("a project is made from a template of several services, wired to each other", async (t) => {
  const { api, client } = await setup(t);
  const p = await client.deployments.createProject({ name: "stack", template: "next-go-api" });
  const sent = api.requests("POST", "/v1/deploy/projects$").at(-1);
  assert.deepEqual(sent.json(), { name: "stack", template: "next-go-api" });
  assert.ok(sent.headers["idempotency-key"]);
  assert.equal(p.lastResponse.status, 201);
  // each of its services deployed at once, in the template's order
  const [web, svc] = p.services;
  assert.deepEqual(p.services.map((s) => [s.name, s.template, s.framework, s.source.kind, s.state, s.run.why]),
    [["web", "next-go-api/web", "next", "upload", "building", "first"], ["api", "next-go-api/api", "go", "upload", "building", "first"]]);
  assert.deepEqual([p.state, p.address, p.instances.map((i) => i.service)], ["building", "https://stack.run.wheelmachine.ai", [web.id, svc.id]]);
  const live = [];
  for (const s of p.services) live.push((await client.deployments.wait(s.id)).url);
  assert.deepEqual(live, ["https://stack.run.wheelmachine.ai", "https://api-stack.run.wheelmachine.ai"]);
  // wired: each names the other in its variables, shown as written and as each is resolved now
  const wired = Object.fromEntries((await client.deployments.variables(p.id)).map((v) => [v.name, [v.value, v.references, v.resolved, v.used_by]]));
  assert.deepEqual(wired, {
    API_URL: ["${{api.ADDRESS}}", ["api.ADDRESS"], "https://api-stack.run.wheelmachine.ai", [web.id]],
    WEB_ORIGIN: ["${{web.ADDRESS}}", ["web.ADDRESS"], "https://stack.run.wheelmachine.ai", [svc.id]],
  });
  assert.deepEqual(await client.deployments.changes(p.id), []);
  // a template that is not one, or opens later, is refused before anything is made
  for (const [template, words] of [["nope", "there is no template nope: GET /v1/deploy/templates lists them"], ["mysql", "MySQL opens later: it needs a private network between services."]]) {
    await assert.rejects(client.deployments.createProject({ name: "data", template }), (e) => e instanceof BadRequestError && e.detail === words, template);
  }
  assert.deepEqual((await client.deployments.projects()).map((x) => x.name), ["stack"]);
  // a template of one makes a project of one
  const one = await client.deployments.createProject({ name: "site", template: "nextjs" });
  assert.deepEqual(one.services.map((s) => [s.name, s.template]), [["next-app", "nextjs"]]);
});

test("a project is put on GitHub, a folder for each service", async (t) => {
  const { api, client } = await setup(t);
  const p = await client.deployments.createProject({ name: "shop", blocks: [{ kind: "frontend", template: "nextjs" }, { kind: "backend" }] });
  const moved = await client.deployments.putOnGitHub(p.id);
  assert.equal(api.requests("POST", "/github$").at(-1).json(), undefined, "nothing named: no body");
  assert.deepEqual(
    moved.services.map((s) => [s.name, s.source.kind, s.source.repo, s.root, s.push_deploys, s.needs]),
    [
      ["web", "repo", "acme/shop", "web", true, null],
      ["api", "repo", "acme/shop", "api", true, "Push its code to api/ of acme/shop and it deploys it."],
    ],
  );
  // once on GitHub, never again: in the API's words
  await assert.rejects(client.deployments.putOnGitHub(p.id), (e) =>
    e instanceof ConflictError && e.detail === "web deploys from a repository already: a project goes on GitHub from its files and templates.");
  // its name, its connection and whether it is private, as asked
  const blog = await client.deployments.createProject({ name: "blog", blocks: [{ kind: "frontend", template: "nextjs" }] });
  await client.deployments.putOnGitHub(blog.id, { connection: "code_1", name: "my-blog", private: false });
  assert.deepEqual(api.requests("POST", "/github$").at(-1).json(), { connection: "code_1", name: "my-blog", private: false });
  assert.deepEqual((await client.sizes()).deploy_github, { open: true, opens_later: null });
  api.githubLater = true;
  assert.deepEqual((await client.sizes()).deploy_github, { open: false, opens_later: "Opens later" });
  const docs = await client.deployments.createProject({ name: "docs", blocks: [{ kind: "frontend", template: "nextjs" }] });
  await assert.rejects(client.deployments.putOnGitHub(docs.id), (e) =>
    e instanceof ConflictError && e.detail === "Putting a project on GitHub opens later: until then its services take their code as files.");
});

test("a project is made of blocks at one press, each wired to the others", async (t) => {
  const { api, client } = await setup(t);
  const blocks = [{ kind: "worker" }, { kind: "frontend", template: "nextjs", instances: 2 }, { kind: "backend", name: "core" }];
  const p = await client.deployments.createProject({ name: "shop", blocks });
  assert.deepEqual(api.requests("POST", "/v1/deploy/projects$").at(-1).json(), { name: "shop", blocks });
  // in the order blocks are made: the one from a template deployed at once, an empty one waiting for its code
  const needs = "Send its files and it deploys them.";
  assert.deepEqual(p.services.map((s) => [s.name, s.runs_as, s.template, s.state, s.needs]),
    [["web", "app", "nextjs", "building", null], ["core", "app", null, "waiting_for_code", needs], ["worker", "worker", null, "waiting_for_code", needs]]);
  const [web, core, worker] = p.services;
  assert.deepEqual([p.instances.map((i) => i.service), p.address], [[web.id], "https://shop.run.wheelmachine.ai"]);
  assert.ok((await declared("Deployment")).includes("needs"));
  // wired by their addresses, by the names the blocks have
  const wired = Object.fromEntries((await client.deployments.variables(p.id)).map((v) => [v.name, [v.value, [...v.used_by].sort()]]));
  assert.deepEqual(wired, { API_URL: ["${{core.ADDRESS}}", [web.id, worker.id].sort()], WEB_ORIGIN: ["${{web.ADDRESS}}", [core.id]] });
  // an empty block's code comes as any files do, and it deploys them
  const sent = await client.deployments.sendFiles(core.id, new TextEncoder().encode("a tar archive"));
  assert.deepEqual([sent.state, sent.needs, sent.run.why], ["building", null, "files"]);
  // what a block cannot be is refused, before anything is made
  for (const [asked, words] of [
    [[{ kind: "queue" }], "kind is frontend, backend, worker, job or database"],
    [[{ kind: "frontend" }, { kind: "frontend" }], "One block of each kind: frontend is given twice."],
    [[{ kind: "backend", template: "nextjs" }], "Next.js is a frontend template: choose a backend one, or leave template out for an empty backend."],
    [[{ kind: "frontend", template: "next-go-api" }], "Next.js + Go API is a whole project, not a block: give it as template, without blocks."],
    [[{ kind: "database", template: "mysql" }], "MySQL opens later: it needs a private network between services."],
    [[{ kind: "database" }], "Database blocks open later: they need a private network between services."],
    [[{ kind: "backend", instances: 2 }], "An empty block runs one instance until its code is live: leave instances out."],
  ]) {
    await assert.rejects(client.deployments.createProject({ name: "data", blocks: asked }), (e) => e instanceof BadRequestError && e.detail === words, words);
  }
  await assert.rejects(client.deployments.createProject({ name: "data", template: "nextjs", blocks: [{ kind: "worker" }] }),
    (e) => e instanceof BadRequestError && e.detail === "Give blocks or a template, not both.");
  assert.deepEqual((await client.deployments.projects()).map((x) => x.name), ["shop"]);
});

test("a variable names another service, and is shown resolved", async (t) => {
  const { api, client } = await setup(t);
  const p = await client.deployments.createProject({ name: "shop" });
  const web = await client.deployments.addService(p.id, { source: { url: "https://github.com/acme/web" }, start: "npm start", port: 3000, name: "web" });
  await client.deployments.wait(web.id);
  const svc = await client.deployments.addService(p.id, { source: { url: "https://github.com/acme/api" }, start: "./app", port: 8080, name: "api" });
  await client.deployments.apply(p.id);
  await client.deployments.wait(svc.id);
  await client.deployments.addVariable(p.id, "LOG_LEVEL", { value: "debug", used_by: [svc.id] });
  const value = "${{api.ADDRESS}}/v1?port=${{ api.PORT }}&log=${{api.LOG_LEVEL}}";
  await client.deployments.addVariable(p.id, "API_URL", { value, used_by: [web.id] });
  assert.equal(api.requests("POST", "/vars$").at(-1).json().value, value);
  const rows = Object.fromEntries((await client.deployments.variables(p.id)).map((v) => [v.name, v]));
  assert.deepEqual([rows.API_URL.value, rows.API_URL.references, rows.API_URL.resolved],
    [value, ["api.ADDRESS", "api.PORT", "api.LOG_LEVEL"], "https://api-shop.run.wheelmachine.ai/v1?port=8080&log=debug"]);
  assert.deepEqual([rows.LOG_LEVEL.references, rows.LOG_LEVEL.resolved], [[], null]);
  // what cannot be resolved is refused as it is staged, in words to show as they are
  await client.secrets.set("DB_PASS", "not-a-real-one");
  await client.deployments.addVariable(p.id, "DB_PASS", { from_secrets: true, used_by: [svc.id] });
  for (const [asked, words] of [
    ["${{nope.ADDRESS}}", "no service of this environment is called nope"],
    ["${{api.NOPE}}", "api has no variable NOPE"],
    ["${{api.DB_PASS}}", "DB_PASS of api is a secret, and a secret is never passed on: give it to this service from Secrets"],
    ["${{api.PRIVATE_ADDRESS}}", "a service's private address is not given: use ${{api.ADDRESS}}"],
    ["${{api}}", "${{api}} names a service and one of its variables, such as ${{api.ADDRESS}}"],
    ["${{api.ADDRESS", "a reference ends with }}, such as ${{api.ADDRESS}}"],
  ]) {
    await assert.rejects(client.deployments.addVariable(p.id, "OTHER", { value: asked, used_by: [web.id] }),
      (e) => e instanceof BadRequestError && e.detail === words, asked);
  }
  // and one that would lead back to itself
  await client.deployments.addVariable(p.id, "B", { value: "plain", used_by: [svc.id] });
  await client.deployments.addVariable(p.id, "A", { value: "${{api.B}}", used_by: [web.id] });
  await assert.rejects(client.deployments.changeVariable(p.id, "B", { value: "${{web.A}}" }),
    (e) => e instanceof BadRequestError && e.detail === "B would refer back to itself: api.B → web.A → api.B");
  assert.equal((await client.deployments.variables(p.id)).some((v) => v.name === "OTHER"), false);
});

test("what several services add is declared as the answers say it", async (t) => {
  const { client } = await setup(t);
  const p = await client.deployments.createProject({ name: "shop" });
  const web = await client.deployments.addService(p.id, { source: { url: "https://github.com/acme/web" }, start: "npm start", port: 3000, name: "web" });
  const svc = await client.deployments.addService(p.id, { source: { connection: "code_1", repo: "acme/shop" }, root: "apps/api", start: "./app", port: 8080, name: "api" });
  await client.deployments.addVariable(p.id, "API_URL", { value: "${{api.ADDRESS}}/v1", used_by: [web.id] });
  const add = (await client.deployments.changes(p.id)).find((c) => c.kind === "add");
  const [url] = await client.deployments.variables(p.id);
  const stack = (await client.deployments.templates()).find((x) => x.id === "next-go-api");
  assert.deepEqual([svc.root, svc.state, svc.run, add.service, add.field, add.before, add.after, add.words],
    ["apps/api", "waiting_for_deploy", null, svc.id, null, null, null, "api is added"]);
  assert.deepEqual([url.value, url.references, url.resolved], ["${{api.ADDRESS}}/v1", ["api.ADDRESS"], "https://api-shop.run.wheelmachine.ai/v1"]);
  assert.deepEqual(stack.services[1], {
    name: "api", framework: "go", runtime: "go", build: "go build -o app .", start: "./app", port: 8080, size: "standard-4x-1gb",
    files: [".gitignore", "go.mod", "main.go"], variables: { WEB_ORIGIN: "${{web.ADDRESS}}" },
  });
  // each field of these answers is one the library declares, and each field it declares for them is in them
  assert.deepEqual(await declared("DeployTemplateService"), ["name", "framework", "runtime", "build", "start", "port", "size", "files", "variables"]);
  for (const [name, answer] of [["DeployChange", add], ["DeployVar", url], ["DeployTemplate", stack], ["DeployTemplateService", stack.services[0]]]) {
    const fields = await declared(name);
    assert.deepEqual([Object.keys(answer).filter((k) => !fields.includes(k)), fields.filter((k) => !(k in answer))], [[], []], name);
  }
  assert.ok((await declared("Deployment")).includes("root"));
});

test("an agent's service added meets the rule for adding services", async (t) => {
  const { api, client } = await setup(t);
  const p = await client.deployments.createProject({ name: "shop" });
  const web = await client.deployments.addService(p.id, { source: { url: "https://github.com/acme/web" }, start: "npm start", port: 3000, name: "web" });
  await client.deployments.wait(web.id);
  const svc = await client.deployments.addService(p.id, { source: { url: "https://github.com/acme/api" }, start: "./app", port: 8080, name: "api" });
  const [change] = await client.deployments.changes(p.id);
  api.asAgent = true;
  // Ask me, as its person set it: held, and nothing added
  api.deployRules.services = "ask";
  const docs = { source: { url: "https://github.com/acme/docs" }, start: "npx serve", port: 3000, name: "docs" };
  let held;
  await assert.rejects(client.deployments.addService(p.id, docs), (e) => {
    held = e.request;
    return e instanceof WaitingForApproval;
  });
  assert.deepEqual([held.rule, held.what, held.deployment, held.call.method, held.call.path, held.call.body],
    ["services", "Add the service docs", null, "POST", `/v1/deploy/projects/${p.id}/services`, docs]);
  // the change that adds a service, discarded, meets the same rule
  await assert.rejects(client.deployments.discard(p.id, change.id),
    (e) => e instanceof WaitingForApproval && e.request.rule === "services" && e.request.deployment === svc.id);
  assert.deepEqual((await client.deployments.project(p.id)).services.map((s) => s.name), ["web", "api"]);
  // Never refuses both
  api.deployRules.services = "never";
  await assert.rejects(client.deployments.addService(p.id, docs),
    (e) => e instanceof PermissionDeniedError && e.detail === "Your rules don't let agents add a service, or change a copy.");
  await assert.rejects(client.deployments.discard(p.id, change.id), PermissionDeniedError);
  assert.deepEqual((await client.deployments.changes(p.id)).map((c) => c.kind), ["add"]);
});

test("the activity says who did what and how it went, page after page", async (t) => {
  const { api, client } = await setup(t);
  const a = await client.deployments.create({ ...REPO, name: "shop" });
  const b = await client.deployments.create({ ...REPO, name: "api" });
  const events = [];
  for await (const e of client.deployments.activity({ limit: 1 })) events.push(e);
  // (a page of one each: the second asked for after the first's `next`)
  assert.deepEqual(api.requests("GET", "/v1/deploy/activity$").map((r) => [...r.query]), [[["limit", "1"]], [["limit", "1"], ["after", "2"]]]);
  assert.deepEqual(events.map((e) => [e.object, e.what, e.service.id, e.project.id]), [
    ["deploy_event", "Deployed api", b.id, b.deploy_project],
    ["deploy_event", "Deployed shop", a.id, a.deploy_project],
  ]);
  assert.deepEqual([events[0].who.kind, events[0].who.name, events[0].who.logo, events[0].result.words], ["person", "You", null, "Deploying 0%"]);
  const agents = [];
  for await (const e of client.deployments.activity({ who: "agents" })) agents.push(e);
  assert.deepEqual(agents, []);
  const found = [];
  for await (const e of client.deployments.activity({ project: a.deploy_project, search: "SHOP" })) found.push(e.what);
  assert.deepEqual(found, ["Deployed shop"]);
  assert.deepEqual([...api.requests("GET", "/v1/deploy/activity$").at(-1).query], [["project", a.deploy_project], ["search", "SHOP"]]);
});

test("a version says its commit's title, its steps, and what its code is", async (t) => {
  const { client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop" });
  assert.deepEqual([d.runtime, d.run.message, d.run.steps, d.run.took_ms], [null, null, null, null]);
  const live = await client.deployments.wait(d.id);
  assert.deepEqual([live.runtime, live.run.message], ["node", "Fix the cart total"]);
  assert.deepEqual(live.run.steps.map((s) => [s.step, s.state]), [["fetch", "done"], ["build", "done"], ["open", "done"]]);
  assert.deepEqual([live.run.steps[1].started_at, live.run.steps[1].ended_at], ["2026-10-23T07:00:02.000Z", "2026-10-23T07:04:59.500Z"]);
  // how long it took, from the call until it was live, and each step: a deploy timed with nothing else to run
  assert.deepEqual([live.run.took_ms, live.run.steps.map((s) => s.took_ms)], [300000, [2000, 297500, 500]]);
  assert.equal((await client.deployments.runs(d.id))[0].message, "Fix the cart total");
  const events = [];
  for await (const e of client.deployments.activity()) events.push(e.detail);
  assert.deepEqual(events, ["Fix the cart total"]);
});

test("its metrics are asked for their range and read whole", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop" });
  const m = await client.deployments.metrics(d.id, { range: "24h" });
  assert.deepEqual([...api.requests("GET", "/v1/deployments/[^/]+/metrics$").at(-1).query], [["range", "24h"]]);
  assert.deepEqual([m.object, m.range, m.step_s, m.services, m.points.length], ["deploy_metrics", "24h", 900, [d.id], 96]);
  // (a step before the first minute counted says nothing; one after it with no request says 0)
  const [before, quiet, last] = [m.points[0], m.points.at(-2), m.points.at(-1)];
  assert.deepEqual([before.requests, before.p95_ms, quiet.requests, quiet.p95_ms], [null, null, 0, null]);
  assert.deepEqual([last.requests, last.errors, last.refused, last.p50_ms, last.p90_ms, last.p95_ms, last.p99_ms, last.bytes_out, last.bytes_in],
    [12, 1, 1, 13.5, 27, 39, 88, 5300, 2100]);
  // its CPU, memory and files, the limit of its size, its disk's size and the share busy is said from
  assert.deepEqual([last.cpu_percent, last.memory_mb, last.disk_mb, before.cpu_percent, before.memory_mb, before.disk_mb, m.memory_limit_mb,
    m.disk_size_gb, m.busy_above_percent], [34.5, 610, 120.5, null, null, null, 4096, null, 85]);
  assert.equal(m.kept_since, quiet.at);
  await client.deployments.metrics(d.id);
  assert.deepEqual([...api.requests("GET", "/v1/deployments/[^/]+/metrics$").at(-1).query], []);
  const p = await client.deployments.projectMetrics(d.deploy_project, { range: "7d", service: d.id });
  assert.deepEqual([p.step_s, p.points.length, p.services], [3600, 168, [d.id]]);
  assert.deepEqual([...api.requests("GET", "/v1/deploy/projects/[^/]+/metrics$").at(-1).query], [["range", "7d"], ["service", d.id]]);
  await assert.rejects(client.deployments.projectMetrics(d.deploy_project, { service: "dep_01jb2xk3n4p5q6r7s8t9v0w1x2" }), NotFoundError);
  const every = await client.deployments.projectMetrics(d.deploy_project, { service: "all" });
  assert.deepEqual([every.services, [...api.requests("GET", "/v1/deploy/projects/[^/]+/metrics$").at(-1).query]], [[d.id], [["service", "all"]]]);
  await assert.rejects(client.deployments.metrics(""), TypeError);
});

test("a GitLab deployment's webhook is read, and given a new token", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "core" });
  const hook = await client.deployments.pushHook(d.id);
  assert.deepEqual([hook.object, hook.url], ["deploy_push_hook", `https://api.wheelmachine.ai/v1/webhooks/gitlab/${d.id}`]);
  assert.equal(api.requests("GET", "/push-hook$").length, 1);
  const renewed = await client.deployments.newPushHook(d.id);
  assert.equal(api.requests("POST", "/push-hook$").length, 1);
  assert.notEqual(renewed.token, hook.token);
  // (never in what is said of the deployment)
  assert.equal("push_hook" in (await client.deployments.get(d.id)), false);
  const address = await client.deployments.create({ source: { url: "https://github.com/acme/a" }, start: "x", port: 1, name: "a" });
  await assert.rejects(client.deployments.pushHook(address.id), NotFoundError);
});

test("how it builds is asked of a repository, or of files about to be sent", async (t) => {
  const { api, client } = await setup(t);
  const guess = await client.deployments.detect({ source: { connection: "code_1", repo: "acme/shop" }, branch: "main" });
  assert.deepEqual(api.requests("POST", "/detect$").at(-1).json(), { source: { connection: "code_1", repo: "acme/shop" }, branch: "main" });
  assert.deepEqual([guess.runtime, guess.start, guess.port], ["node", "npm start", 3000]);
  await client.deployments.detect({ files: { "package.json": "{}", "yarn.lock": null } });
  assert.deepEqual(api.requests("POST", "/detect$").at(-1).json(), { files: { "package.json": "{}", "yarn.lock": null } });
});

test("how it builds is asked with what it is to reach", async (t) => {
  // (code whose only build file is a Dockerfile is read as code for one that reaches less: an image reaches everything for now)
  const { api, client } = await setup(t);
  await client.deployments.detect({ source: { url: "https://github.com/acme/tool" }, reach: { to: "nothing" } });
  assert.deepEqual(api.requests("POST", "/detect$").at(-1).json(), { source: { url: "https://github.com/acme/tool" }, reach: { to: "nothing" } });
  await client.deployments.detect({ files: { Dockerfile: "FROM node" }, reach: { to: "names", names: ["api.example.com"] } });
  assert.deepEqual(api.requests("POST", "/detect$").at(-1).json(), { files: { Dockerfile: "FROM node" }, reach: { to: "names", names: ["api.example.com"] } });
});

test("how it builds is asked as code beside its Dockerfile", async (t) => {
  // (code with a Dockerfile in its top folder is suggested built from it, whatever is beside it: asked as code, it is read as code,
  // as when its build or start is given - and nothing is said of it where it is not asked)
  const { api, client } = await setup(t);
  await client.deployments.detect({ source: { url: "https://github.com/acme/board" } });
  assert.deepEqual(api.requests("POST", "/detect$").at(-1).json(), { source: { url: "https://github.com/acme/board" } });
  await client.deployments.detect({ source: { url: "https://github.com/acme/board" }, as_code: true });
  assert.deepEqual(api.requests("POST", "/detect$").at(-1).json(), { source: { url: "https://github.com/acme/board" }, as_code: true });
  await client.deployments.detect({ files: { "package.json": "{}", "bun.lock": null, Dockerfile: "FROM oven/bun:1" }, as_code: true });
  assert.deepEqual(api.requests("POST", "/detect$").at(-1).json(), { files: { "package.json": "{}", "bun.lock": null, Dockerfile: "FROM oven/bun:1" }, as_code: true });
});

test("what can be deployed is listed", async (t) => {
  const { api, client } = await setup(t);
  api.deployRepos = [{ object: "deploy_repo", connection: "code_1", provider: "github", host: "github.com", repo: "acme/shop", shared: true, updated_at: null }];
  const repos = await client.deployments.repos({ connection: "code_1" });
  assert.deepEqual([repos[0].repo, repos[0].shared], ["acme/shop", true]);
  assert.deepEqual(await client.deployments.repos({ connection: "code_2" }), []);
  const branches = await client.deployments.branches({ connection: "code_1", repo: "acme/shop" });
  assert.deepEqual([branches.default, branches.known, branches.data.map((b) => b.name)], ["main", true, ["main"]]);
});

test("a template is deployed by its id, and the templates are listed", async (t) => {
  const { api, client } = await setup(t);
  const [nextjs, stack, mysql] = await client.deployments.templates();
  assert.deepEqual([nextjs.id, nextjs.category, nextjs.available, nextjs.framework, nextjs.port, nextjs.default_name], ["nextjs", "Frontend", true, "next", 3000, "next-app"]);
  assert.deepEqual([nextjs.services, mysql.services], [[], []]);
  assert.deepEqual([mysql.available, mysql.opens_later, mysql.build, mysql.files], [false, "Needs a private network between services", null, []]);
  // the block of a project each can be made as: none for one of several services
  assert.deepEqual([nextjs.block, stack.block, mysql.block], ["frontend", null, "database"]);
  assert.ok((await declared("DeployTemplate")).includes("block"));
  // the size each starts at where none is given, the smallest that fits it: none for one that opens later, or of several services
  assert.deepEqual([nextjs.size, stack.size, mysql.size, stack.services.map((s) => s.size)], ["standard-4x-1gb", null, null, ["standard-4x-1gb", "standard-4x-1gb"]]);
  assert.ok((await declared("DeployTemplate")).includes("size"));
  // one of several services says each, and makes a project, never one deployment
  assert.deepEqual([stack.id, stack.available, stack.framework, stack.start, stack.port, stack.default_name, stack.files, stack.services.map((s) => s.name)],
    ["next-go-api", true, null, null, null, null, [], ["web", "api"]]);
  await assert.rejects(client.deployments.create({ template: "next-go-api" }),
    (err) => err instanceof BadRequestError && err.detail === "Next.js + Go API is a project of several services: make a project from it (POST /v1/deploy/projects)");
  // its id alone: no source, command or port the template says
  const d = await client.deployments.create({ template: "nextjs" });
  assert.deepEqual(made(api).at(-1).json(), { template: "nextjs" });
  assert.deepEqual([d.template, d.framework, d.source.kind, d.state, d.name], ["nextjs", "next", "upload", "building", "next-app"]);
  assert.equal((await client.deployments.wait(d.id)).state, "live");
  await client.deployments.create({ template: "nextjs", name: "shop", port: 8080 });
  assert.deepEqual(made(api).at(-1).json(), { template: "nextjs", name: "shop", port: 8080 });
  await assert.rejects(client.deployments.create({ template: "mysql" }), (err) => err instanceof BadRequestError && err.detail === "MySQL opens later: it needs a private network between services.");
});

test("a call while Deploy is shut says so", async (t) => {
  const { api, client } = await setup(t);
  api.deployClosed = true;
  await assert.rejects(client.deployments.list(), (err) => err instanceof WheelmachineError && err.code === "not_open");
});

test("files wait until it is ready for them", async (t) => {
  const { api, client } = await setup(t);
  api.deployFilesAfter = 3;
  const d = await client.deployments.create({ source: { upload: true }, start: "x", port: 1 });
  const sent = await client.deployments.sendFiles(d.id, new TextEncoder().encode("a tar archive"));
  assert.equal(sent.state, "building");
  assert.equal(api.deploySent.get(d.id).toString(), "a tar archive");
  // one that takes too long to be ready: told, with its id, and nothing sent
  api.deployFilesAfter = 1 << 30;
  const late = await client.deployments.create({ source: { upload: true }, start: "x", port: 1 });
  await assert.rejects(client.deployments.sendFiles(late.id, new TextEncoder().encode("x"), { readyTimeoutS: 0 }), (e) => e instanceof WaitTimeoutError && e.message.includes(late.id));
  assert.equal(api.deploySent.has(late.id), false);
});

test("files going up are given longer than a call usually is", async (t) => {
  const { api, client } = await setup(t, { timeout: 200 });
  const d = await client.deployments.create({ source: { upload: true }, start: "x", port: 1 });
  api.fault("PUT", "/files$", { delay: 500 });
  const sent = await client.deployments.sendFiles(d.id, new TextEncoder().encode("a tar archive"));
  assert.equal(sent.state, "building");
  // and as long as asked, when that is said
  const other = await client.deployments.create({ source: { upload: true }, start: "x", port: 1 });
  api.fault("PUT", "/files$", { delay: 500 });
  await assert.rejects(client.deployments.sendFiles(other.id, new TextEncoder().encode("x"), { timeout: 100, maxRetries: 0 }), APITimeoutError);
});

test("a domain is added with its records, checked, and taken off", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ source: { url: "https://github.com/acme/shop" }, start: "npm start", port: 3000 });
  const added = await client.deployments.addDomain(d.id, "Shop.Example.com");
  const seen = api.requests("POST", "/domains$").at(-1);
  assert.deepEqual(seen.json(), { name: "Shop.Example.com" });
  assert.ok(seen.headers["idempotency-key"]);
  assert.deepEqual([added.name, added.state, added.records.map((r) => r.type), added.lastResponse.status], ["shop.example.com", "waiting", ["CNAME", "TXT"], 201]);
  assert.deepEqual([added.records[0].value, added.records[1].name], ["domains.run.wheelmachine.ai", "_wheelmachine.shop.example.com"]);
  assert.equal((await client.deployments.checkDomain(d.id, "shop.example.com")).state, "waiting");
  api.domainsFound = true;
  const checked = await client.deployments.checkDomain(d.id, "shop.example.com");
  assert.deepEqual([checked.state, checked.records.map((r) => r.found), checked.verified_at !== null], ["active", [true, true], true]);
  assert.deepEqual((await client.deployments.domains(d.id)).map((x) => x.name), ["shop.example.com"]);
  await assert.rejects(client.deployments.addDomain(d.id, "shop.example.com"), ConflictError);
  await client.deployments.removeDomain(d.id, "shop.example.com");
  assert.deepEqual(await client.deployments.domains(d.id), []);
  await assert.rejects(client.deployments.removeDomain(d.id, "shop.example.com"), NotFoundError);
  await assert.rejects(client.deployments.checkDomain(d.id, ""), TypeError);
});

test("a TCP port is added at its address, listed, and taken off", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ source: { url: "https://github.com/acme/shop" }, start: "npm start", port: 3000, name: "shop" });
  // (until TCP ports open: none, said so, and an add refused in the API's words)
  const before = await client.deployments.tcpPorts(d.id);
  assert.deepEqual([before.data, before.open, before.opens_later], [[], false, "Opens later"]);
  assert.deepEqual((await client.sizes()).deploy_tcp, { open: false, opens_later: "Opens later" });
  await assert.rejects(client.deployments.addTCPPort(d.id, { port: 5432 }), (e) => e instanceof BadRequestError && e.message.includes("TCP ports open later."));
  api.tcpOpen = true;
  assert.deepEqual((await client.sizes()).deploy_tcp, { open: true, opens_later: null });
  const added = await client.deployments.addTCPPort(d.id, { port: 5432 });
  const seen = api.requests("POST", "/tcp-ports$").at(-1);
  assert.deepEqual(seen.json(), { port: 5432 });
  assert.ok(seen.headers["idempotency-key"]);
  assert.deepEqual([added.port, added.public_port, added.address, added.open, added.last_refused, added.lastResponse.status],
    [5432, 20000, "shop.run.wheelmachine.ai:20000", true, null, 201]);
  assert.deepEqual([added.taken, added.woke, added.last_woke_at], [0, 0, null]);
  const asked = await client.deployments.addTCPPort(d.id, { port: 1883, public_port: 24242 });
  assert.deepEqual(api.requests("POST", "/tcp-ports$").at(-1).json(), { port: 1883, public_port: 24242 });
  assert.equal(asked.address, "shop.run.wheelmachine.ai:24242");
  const listed = await client.deployments.tcpPorts(d.id);
  assert.deepEqual([listed.data.map((x) => x.port), listed.open, listed.opens_later], [[1883, 5432], true, null]);
  await assert.rejects(client.deployments.addTCPPort(d.id, { port: 5432 }), ConflictError);
  await client.deployments.removeTCPPort(d.id, 5432);
  assert.deepEqual((await client.deployments.tcpPorts(d.id)).data.map((x) => x.port), [1883]);
  await assert.rejects(client.deployments.removeTCPPort(d.id, 5432), NotFoundError);
  await assert.rejects(client.deployments.removeTCPPort(d.id, 0), TypeError);
  // (an agent's, under its person's rules - Production Ask me, as they set it: held, nothing done)
  api.asAgent = true;
  api.deployRules.prod = "ask";
  await assert.rejects(client.deployments.addTCPPort(d.id, { port: 6379 }),
    (e) => e instanceof WaitingForApproval && e.request.rule === "prod" && e.request.what === "Add a TCP port to shop");
  await assert.rejects(client.deployments.removeTCPPort(d.id, 1883), (e) => e instanceof WaitingForApproval && e.request.what === "Take a TCP port off shop");
  api.asAgent = false;
  assert.deepEqual((await client.deployments.tcpPorts(d.id)).data.map((x) => x.port), [1883]);
});

test("the rules agents deploy under are read", async (t) => {
  const { api, client } = await setup(t);
  const r = await client.deployments.rules();
  assert.deepEqual([r.object, r.rules, r.lastResponse.status], [
    "deploy_rules", { preview: "alone", prod: "alone", rollback: "alone", scale: "alone", limit: "ask", services: "alone", delete: "ask", terminal: "never" }, 200]);
  api.deployRules.prod = "ask";
  assert.equal((await client.deployments.rules()).rules.prod, "ask");
  assert.equal(api.requests("GET", "/v1/deploy/rules$").length, 2);
});

test("an agent's call its rules hold waits for a person's OK", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ source: { url: "https://github.com/acme/shop" }, start: "npm start", port: 3000, name: "shop" });
  await client.deployments.wait(d.id);
  api.asAgent = true;
  // (Production and services Ask me, and deleting Never, as its person set them)
  Object.assign(api.deployRules, { prod: "ask", services: "ask", delete: "never" });
  // Ask me: nothing is done, and the call is answered with the request it waits as
  let held;
  await assert.rejects(client.deployments.redeploy(d.id), (e) => {
    held = e;
    return e instanceof WaitingForApproval && e instanceof WheelmachineError;
  });
  const q = held.request;
  assert.ok(q.id.startsWith("rq_"));
  assert.deepEqual([held.message, held.status, held.name], [`Waiting for your approval: ${q.id}`, 202, "WaitingForApproval"]);
  assert.deepEqual([q.kind, q.way, q.state, q.waiting_on.who, q.rule, q.what, q.deployment, q.deploy_project, q.machine, q.lastResponse.status],
    ["deploy", "agent", "waiting", "person", "prod", "Redeploy shop", d.id, d.deploy_project, null, 202]);
  assert.deepEqual(q.call, { method: "POST", path: `/v1/deployments/${d.id}/redeploy`, body: null, status: null });
  assert.deepEqual(q.agent, { name: "Build Helper", kind: "registered", logo: null });
  assert.equal((await client.deployments.get(d.id)).run.why, "first");
  await assert.rejects(client.deployments.addDomain(d.id, "shop.example.com"),
    (e) => e instanceof WaitingForApproval && e.request.what === "Add a domain to shop" && e.request.call.body.name === "shop.example.com");
  assert.deepEqual(await client.deployments.domains(d.id), []);
  const p = d.deploy_project;
  for (const call of [() => client.deployments.update(d.id, { start: "npm run serve" }), () => client.deployments.newPushHook(d.id),
    () => client.deployments.removeDomain(d.id, "shop.example.com"),
    () => client.deployments.create({ source: { url: "https://github.com/acme/api" }, start: "x", port: 1, name: "api" }),
    () => client.deployments.stage(p, d.id, { port: 8080 }), () => client.deployments.discard(p, "chg_1"), () => client.deployments.apply(p)]) {
    await assert.rejects(call(), WaitingForApproval);
  }
  assert.deepEqual(await client.deployments.changes(p), []);
  // Never refuses it; Alone goes on as any call does
  await assert.rejects(client.deployments.delete(d.id), PermissionDeniedError);
  await assert.rejects(client.deployments.rollback(d.id), ConflictError);
  assert.equal((await client.deployments.list()).length, 1);
  // the request is read as it is now, in a person's own account too
  assert.equal((await client.requests.get(q.id)).what, "Redeploy shop");
  const listed = [];
  for await (const x of client.requests.list({ kind: "deploy", open: true })) listed.push(x);
  assert.equal(listed.length, 9);
  assert.deepEqual(listed.slice(0, 3).map((x) => x.what), ["Deploy the changes that wait in shop", "Discard a change of shop", "Change shop"]);
  assert.equal(api.requests("GET", "/v1/requests$").at(-1).query.toString(), "kind=deploy&open=true");
  assert.throws(() => client.requests.list({ kind: "fork" }), TypeError);
  // a project made, its settings, its variables, a deployment from a template and the project's alerts wait the same way;
  // deleting a project whole is refused, delete being Never as its person set it
  for (const call of [() => client.deployments.createProject({ name: "blog" }), () => client.deployments.updateProject(p, { protection: { per_minute: 200 } }),
    () => client.deployments.addVariable(p, "API_URL", { used_by: [d.id], value: "https://api.example.org" }),
    () => client.deployments.changeVariable(p, "LOG_LEVEL", { value: "info" }), () => client.deployments.removeVariable(p, "LOG_LEVEL", { service: d.id }),
    () => client.deployments.create({ template: "nextjs", name: "site" }), () => client.deployments.setAlerts(p, { alerts: { crash: false } })]) {
    await assert.rejects(call(), WaitingForApproval);
  }
  await assert.rejects(client.deployments.deleteProject(p), PermissionDeniedError);
  assert.deepEqual([(await client.deployments.list()).length, await client.deployments.changes(p)], [1, []]);
  const after = [];
  for await (const x of client.requests.list({ kind: "deploy", open: true })) after.push(x);
  assert.equal(after.length, 16);
});

test("the activity says how an agent's call went past its rule, and what waits", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ source: { url: "https://github.com/acme/shop" }, start: "npm start", port: 3000, name: "shop" });
  await client.deployments.wait(d.id);
  api.asAgent = true;
  api.deployRules.prod = "ask";
  const asked = [];
  for (const call of [() => client.deployments.redeploy(d.id), () => client.deployments.update(d.id, { port: 8080 })]) {
    await assert.rejects(call(), (e) => {
      asked.push(e.request.id);
      return e instanceof WaitingForApproval;
    });
  }
  api.decline(asked[0]);
  const pages = client.deployments.activity();
  assert.ok(pages instanceof DeployActivityPages);
  // (asked for before a page is: the first page is asked for then)
  assert.deepEqual((await pages.waiting()).map((q) => q.id), [asked[1]]);
  const events = [];
  for await (const e of pages) events.push(e);
  assert.deepEqual(events.map((e) => [e.action, e.what, e.who.kind]), [["request.decline", "Redeploy shop", "agent"], ["deploy.create", "Deployed shop", "person"]]);
  const no = events[0];
  assert.deepEqual([no.rule, no.approval, no.request, no.result.state, no.result.words],
    ["prod", { state: "declined", words: "Declined by you" }, asked[0], "not_done", "Not done"]);
  assert.deepEqual([events[1].rule, events[1].approval, events[1].request], [null, null, null]);
  // a list iterated first says what waits from the page it read, and asks for nothing more
  const seen = api.requests("GET", "/v1/deploy/activity$").length;
  assert.deepEqual((await pages.waiting()).map((q) => q.what), ["Change shop"]);
  assert.equal(api.requests("GET", "/v1/deploy/activity$").length, seen);
});

test("a disk is given, read and changed, and its files deleted only with its name", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ source: { url: "https://github.com/acme/db" }, start: "./db", port: 3306, name: "db", disk: { path: "/var/lib/mysql" } });
  assert.deepEqual(made(api).at(-1).json().disk, { path: "/var/lib/mysql" });
  assert.deepEqual([d.disk.path, d.disk.size_gb, d.disk.used_bytes, d.disk.full], ["/var/lib/mysql", 5, null, false]);
  assert.deepEqual(await declared("DeployDisk"), ["object", "path", "size_gb", "used_bytes", "measured_at", "full", "applied", "created_at"]);
  assert.ok((await declared("Deployment")).includes("disk"));
  // (one at /data, of 5 GB, as nothing else is said; none where none is asked for, and nothing sent for it)
  const other = await client.deployments.create({ source: { url: "https://github.com/acme/app" }, start: "./app", port: 8080, name: "app", disk: {} });
  assert.deepEqual(made(api).at(-1).json().disk, {});
  const none = await client.deployments.create({ source: { url: "https://github.com/acme/web" }, start: "./web", port: 8080, name: "web" });
  assert.equal("disk" in made(api).at(-1).json(), false);
  assert.equal(none.disk, null);
  const p = d.deploy_project;
  const seen = await client.deployments.disk(p, d.id);
  assert.deepEqual([seen.path, seen.used_bytes, seen.measured_at], ["/var/lib/mysql", 4096, "2026-10-23T07:10:00Z"]);
  const changed = await client.deployments.setDisk(p, d.id, { size_gb: 2 });
  assert.deepEqual(api.requests("PUT", "/disk$").at(-1).json(), { size_gb: 2 });
  assert.deepEqual([changed.path, changed.size_gb, changed.lastResponse.status], ["/var/lib/mysql", 2, 200]);
  const added = await client.deployments.setDisk(none.deploy_project, none.id);
  assert.deepEqual([added.path, added.size_gb, added.lastResponse.status], ["/data", 5, 201]);
  await assert.rejects(client.deployments.setDisk(p, d.id, { size_gb: 11 }), BadRequestError);
  // (its files go only with its name: its removal's, its deletion's)
  await assert.rejects(client.deployments.removeDisk(p, d.id, ""), TypeError);
  await assert.rejects(client.deployments.removeDisk(p, d.id, "Db"), BadRequestError);
  const gone = await client.deployments.removeDisk(p, d.id, "db");
  assert.equal(gone.path, "/var/lib/mysql");
  assert.equal(gone.applied, true);
  assert.equal(api.requests("DELETE", "/disk$").at(-1).query.get("confirm"), "db");
  await assert.rejects(client.deployments.disk(p, d.id), NotFoundError);
  assert.equal((await client.deployments.get(d.id)).disk, null);
  await assert.rejects(client.deployments.delete(other.id), BadRequestError);
  await client.deployments.delete(other.id, { confirm: "app" });
  assert.equal(api.requests("DELETE", `/v1/deployments/${other.id}$`).at(-1).query.get("confirm"), "app");
});
