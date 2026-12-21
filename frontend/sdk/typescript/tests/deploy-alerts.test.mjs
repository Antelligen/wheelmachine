// A deploy project's alerts: each of the seven on or off, and the e-mail addresses they go to - read, and set with only what
// is asked for sent.

import assert from "node:assert/strict";
import { test } from "node:test";

import { BadRequestError, ConflictError, NotFoundError } from "../dist/index.js";
import { setup } from "./fake-api.mjs";

const REPO = { source: { connection: "code_1", repo: "acme/shop" }, start: "npm start", port: 3000 };

test("a deploy project's alerts are read and set", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop" });
  const got = await client.deployments.alerts(d.deploy_project);
  assert.deepEqual(got.alerts, { crash: true, deploy_fails: true, busy: true, errors: true, agent_asks: true, job_fails: false, scaling_held: false });
  assert.deepEqual(got.send_to, [{ kind: "email", to: "you@example.com", name: "You · @you", person: "acc_you", on: true }]);

  const set = await client.deployments.setAlerts(d.deploy_project, { alerts: { busy: false, errors: false }, send_to: [{ to: "you@example.com", on: false }] });
  assert.deepEqual([set.alerts.busy, set.alerts.errors, set.alerts.crash, set.send_to, set.lastResponse.status],
    [false, false, true, [{ kind: "email", to: "you@example.com", name: "You · @you", person: "acc_you", on: false }], 200]);
  const path = `/v1/deploy/projects/${d.deploy_project}/alerts`;
  assert.deepEqual(api.requests("PUT", path).at(-1).json(),
    { alerts: { busy: false, errors: false }, send_to: [{ kind: "email", to: "you@example.com", on: false }] });
  // (a scheduled job's failed run: off until it is turned on)
  assert.equal((await client.deployments.setAlerts(d.deploy_project, { alerts: { job_fails: true } })).alerts.job_fails, true);
  assert.deepEqual(api.requests("PUT", path).at(-1).json(), { alerts: { job_fails: true } });
  // (and the budget for scaling holding a service: off until it is turned on, too)
  assert.equal((await client.deployments.setAlerts(d.deploy_project, { alerts: { scaling_held: true } })).alerts.scaling_held, true);
  assert.deepEqual(api.requests("PUT", path).at(-1).json(), { alerts: { scaling_held: true } });
  await client.deployments.setAlerts(d.deploy_project, { send_to: [{ to: "you@example.com" }], alerts: { crash: undefined } });
  assert.deepEqual(api.requests("PUT", path).at(-1).json(), { send_to: [{ kind: "email", to: "you@example.com", on: true }] });
  // an entry sent back as it was read - its address null where it is not shown - goes by its person
  await client.deployments.setAlerts(d.deploy_project, { send_to: [{ ...got.send_to[0], to: null, on: false }] });
  assert.deepEqual(api.requests("PUT", path).at(-1).json(), { send_to: [{ kind: "email", person: "acc_you", on: false }] });
  const nowhere = await client.deployments.setAlerts(d.deploy_project, { send_to: [] });
  assert.deepEqual(nowhere.send_to, []);
  assert.deepEqual((await client.deployments.alerts(d.deploy_project)).send_to, []);

  // what the API refuses, as it says it
  await assert.rejects(client.deployments.setAlerts(d.deploy_project, { send_to: [{ to: "someone@example.com" }] }), (e) =>
    e instanceof BadRequestError && /sees this project/.test(e.message));
  await assert.rejects(client.deployments.alerts("dpj_01jb2xk3n4p5q6r7s8t9v0w1x2"), NotFoundError);
  const empty = await client.deployments.createProject({ name: "lab" });
  assert.equal((await client.deployments.alerts(empty.id)).alerts.busy, true);
  await assert.rejects(client.deployments.setAlerts(empty.id, { alerts: { busy: false } }), ConflictError);
  // what cannot be an alert, refused before anything is asked
  const asked = api.requests("PUT", "/v1/deploy/projects/").length;
  for (const bad of [{}, { alerts: {} }, { alerts: { busy: "no" } }, { send_to: "you@example.com" }, { send_to: [{ on: false }] }, { send_to: [3] },
    { send_to: [{ to: "" }] }, { send_to: [{ to: "you@example.com", on: "yes" }] },
    { send_to: Array.from({ length: 21 }, (_, i) => ({ to: `p${i}@example.com` })) }]) {
    await assert.rejects(client.deployments.setAlerts(d.deploy_project, bad), /say what to change|true or false|send_to/);
  }
  await assert.rejects(client.deployments.setAlerts("", { alerts: { busy: true } }), TypeError);
  assert.equal(api.requests("PUT", "/v1/deploy/projects/").length, asked);
});
