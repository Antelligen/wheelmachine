// A deploy project's autoscaling switch: read - what it does to each service, and what that costs - turned on with the code we
// e-mail its person, and off with none; an agent's call to turn it on meets its person's rules on scaling and limits, the
// stricter.

import assert from "node:assert/strict";
import { test } from "node:test";

import { PermissionDeniedError, WaitingForApproval } from "../dist/index.js";
import { setup } from "./fake-api.mjs";

const REPO = { source: { connection: "code_1", repo: "acme/shop" }, start: "npm start", port: 3000 };

test("a project's switch is read, and turned on with the code we e-mail", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop", keep_awake: true });
  const sw = await client.deployments.autoscaling(d.deploy_project);
  assert.deepEqual([sw.object, sw.deploy_project, sw.on, sw.most, sw.currency, sw.changed_at, sw.lastResponse.status],
    ["deploy_autoscaling", d.deploy_project, false, 100, "USD", null, 200]);
  assert.deepEqual(sw.services, [{ id: d.id, name: "shop", scales: true, size: "Standard · CPU 2X · 512 MB", hour: 0.0058, most: 100 }]);
  assert.deepEqual([sw.hour_most, sw.words], [0.58, "shop gets more instances when busy, and fewer when quiet."]);

  // on, without its code: refused, and the refusal says what to ask for
  api.confirmCode = "482913";
  const refused = await client.deployments.setAutoscaling(d.deploy_project, true).catch((e) => e);
  assert.ok(refused instanceof PermissionDeniedError);
  assert.equal(refused.code, "confirm_required");
  assert.deepEqual(refused.confirm, { step: "autoscale_on", account: "acc_01jb2xk3n4p5q6r7s8t9v0w1x2", to: d.deploy_project });
  assert.equal((await client.confirmCodes.send(refused.confirm)).step, "autoscale_on");
  const wrong = await client.deployments.setAutoscaling(d.deploy_project, true, { confirmCode: "111111" }).catch((e) => e);
  assert.equal(wrong.code, "confirm_wrong");
  assert.equal((await client.deployments.autoscaling(d.deploy_project)).on, false);
  // with it: on, and its service says so
  const on = await client.deployments.setAutoscaling(d.deploy_project, true, { confirmCode: "482913" });
  const sent = api.requests("PUT", `/v1/deploy/projects/${d.deploy_project}/autoscaling$`).at(-1);
  assert.deepEqual([sent.json(), sent.headers["x-confirm-code"]], [{ on: true }, "482913"]);
  assert.equal(on.on, true);
  assert.ok(on.changed_at);
  const scaling = (await client.deployments.get(d.id)).scaling;
  assert.deepEqual([scaling.autoscaling, scaling.state, scaling.words], [true, "auto", "Autoscaling is on: from 1 to 100 instances, as busy as it is."]);
  // on again: nothing asked
  assert.equal((await client.deployments.setAutoscaling(d.deploy_project, true)).on, true);
  // off: no code, and its service scales as its own scaling says again
  assert.equal((await client.deployments.setAutoscaling(d.deploy_project, false)).on, false);
  assert.equal(api.requests("PUT", `/v1/deploy/projects/${d.deploy_project}/autoscaling$`).at(-1).headers["x-confirm-code"], undefined);
  const back = (await client.deployments.get(d.id)).scaling;
  assert.deepEqual([back.autoscaling, back.state], [false, "fixed"]);
  // what it does not take, before anything is asked
  const asked = api.seen.length;
  for (const notSaid of [1, "on", null, undefined]) {
    await assert.rejects(client.deployments.setAutoscaling(d.deploy_project, notSaid), TypeError, String(notSaid));
  }
  assert.equal(api.seen.length, asked);
});

test("a most its person set is its ceiling", async (t) => {
  const { client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop", keep_awake: true });
  // set to 4 at most: it runs up to 4 with the switch on, its hour counted at 4
  await client.deployments.setScaling(d.deploy_project, d.id, { max: 4 });
  let sw = await client.deployments.autoscaling(d.deploy_project);
  assert.deepEqual([sw.most, sw.hour_most, sw.services.map((s) => [s.scales, s.most])], [4, 0.02, [[true, 4]]]);
  await client.deployments.setAutoscaling(d.deploy_project, true);
  const scaling = (await client.deployments.get(d.id)).scaling;
  assert.deepEqual([scaling.state, scaling.words], ["auto", "Autoscaling is on: from 1 to 4 instances, as busy as it is."]);
  // set to 1 and 1: it stays at one, as its Most is 1
  await client.deployments.setScaling(d.deploy_project, d.id, { max: 1 });
  sw = await client.deployments.autoscaling(d.deploy_project);
  assert.deepEqual([sw.most, sw.hour_most, sw.services.map((s) => [s.scales, s.most, s.stays])], [100, 0, [[false, undefined, "its Most is 1"]]]);
});

test("a worker stays at one", async (t) => {
  const { client } = await setup(t);
  const worker = await client.deployments.create({ source: { url: "https://github.com/acme/queue" }, name: "queue", start: "python3 worker.py", runs_as: "worker" });
  const sw = await client.deployments.autoscaling(worker.deploy_project);
  assert.deepEqual(sw.services.map((s) => [s.name, s.scales, s.stays]), [["queue", false, "a worker"]]);
  assert.deepEqual([sw.hour_most, sw.words], [0, "None of its services scales now. queue stays at one."]);
});

test("an agent's call to turn it on meets the stricter of scale and limit", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop", keep_awake: true });
  api.asAgent = true;
  // Ask me - limit's, as nobody set it, the stricter: held, in words, nothing turned
  let held;
  await assert.rejects(client.deployments.setAutoscaling(d.deploy_project, true), (e) => {
    held = e;
    return e instanceof WaitingForApproval;
  });
  assert.deepEqual([held.request.rule, held.request.what, held.request.call.body], ["limit", "Turn on autoscaling for shop", { on: true }]);
  assert.equal((await client.deployments.autoscaling(d.deploy_project)).on, false);
  // Never refuses it in the rule's words
  api.deployRules.limit = "never";
  await assert.rejects(client.deployments.setAutoscaling(d.deploy_project, true), (e) =>
    e instanceof PermissionDeniedError && e.message.includes("Your rules don't let agents raise a service's limits."));
  // Alone: on, where no code is asked
  Object.assign(api.deployRules, { scale: "alone", limit: "alone" });
  assert.equal((await client.deployments.setAutoscaling(d.deploy_project, true)).on, true);
  // off meets no rule
  Object.assign(api.deployRules, { scale: "never", limit: "never" });
  assert.equal((await client.deployments.setAutoscaling(d.deploy_project, false)).on, false);
});
