// How a deployment scales by itself: read from it, and set at once with only what is asked for sent; refused before anything
// is asked where it cannot be, and as the API says it where it is not; an agent's call under its rules.

import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";

import { BadRequestError, PermissionDeniedError, WaitingForApproval } from "../dist/index.js";
import { setup } from "./fake-api.mjs";

const REPO = { source: { connection: "code_1", repo: "acme/shop" }, start: "npm start", port: 3000 };

test("a deployment's scaling is read, and set at once", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop", keep_awake: true });
  assert.deepEqual(d.scaling, { min: 1, max: 1, most: 4, budget: 10, spent: 0, currency: "USD", state: "fixed", words: "Runs 1 instance, as Fewest and Most are the same." });
  const path = `/v1/deploy/projects/${d.deploy_project}/services/${d.id}/scaling$`;
  const got = await client.deployments.setScaling(d.deploy_project, d.id, { min: 1, max: 4, budget: 20.004 });
  assert.deepEqual(api.requests("PUT", path).at(-1).json(), { min: 1, max: 4, budget: 20 });
  assert.deepEqual([got.id, got.scaling.max, got.scaling.budget, got.scaling.state, got.scaling.words, got.lastResponse.status],
    [d.id, 4, 20, "on", "Scales by itself from 1 to 4 instances.", 200]);
  // only what is given is sent, and the rest stays
  const again = await client.deployments.setScaling(d.deploy_project, d.id, { budget: 35.5, min: undefined });
  assert.deepEqual(api.requests("PUT", path).at(-1).json(), { budget: 35.5 });
  assert.deepEqual([again.scaling.max, again.scaling.budget], [4, 35.5]);
  assert.deepEqual((await client.deployments.get(d.id)).scaling.max, 4);

  // what it does not take, before anything is asked
  for (const wrong of [{}, { min: 0 }, { max: 2.5 }, { min: "2" }, { budget: 4.99 }, { budget: 201 }, { budget: Number.NaN }]) {
    await assert.rejects(client.deployments.setScaling(d.deploy_project, d.id, wrong), (e) => e instanceof TypeError || e instanceof RangeError,
      JSON.stringify(wrong));
  }
  assert.equal(api.requests("PUT", path).length, 2);
  // what the API refuses, in its words: Most at most 3 more than Fewest - up to 3 extra instances - and 10 at most
  await assert.rejects(client.deployments.setScaling(d.deploy_project, d.id, { min: 5 }), (e) =>
    e instanceof BadRequestError && e.message.includes("min is at most max (4)"));
  await assert.rejects(client.deployments.setScaling(d.deploy_project, d.id, { max: 5 }), (e) =>
    e instanceof BadRequestError && e.message.includes("max is at most 3 more than min (4)"));
  await assert.rejects(client.deployments.setScaling(d.deploy_project, d.id, { max: 11 }), (e) =>
    e instanceof BadRequestError && e.message.includes("a service runs at most 10 instances: max is 10 at most"));
  assert.equal((await client.deployments.get(d.id)).scaling.most, 4);

  // one that sleeps when idle - as its person may ask - scales as any other, and says when it pauses; a worker runs one instance
  const blog = await client.deployments.create({ ...REPO, name: "blog", keep_awake: false });
  assert.equal(blog.keep_awake, false);
  assert.deepEqual([blog.scaling.state, blog.scaling.words], ["fixed", "Runs 1 instance, as Fewest and Most are the same."]);
  const scaled = (await client.deployments.setScaling(blog.deploy_project, blog.id, { max: 3 })).scaling;
  assert.deepEqual([scaled.min, scaled.max, scaled.state, scaled.words],
    [1, 3, "on", "Scales by itself from 1 to 3 instances. It pauses when idle only while it runs one instance."]);
  const worker = await client.deployments.create({ source: { url: "https://github.com/acme/queue" }, name: "queue", start: "python3 worker.py", runs_as: "worker" });
  assert.equal(worker.scaling, null);
  await assert.rejects(client.deployments.setScaling(worker.deploy_project, worker.id, { max: 2 }), (e) =>
    e instanceof BadRequestError && e.message.includes("It is a worker, which runs as one instance."));

  // the library says all the API says of it
  const types = await readFile(new URL("../dist/types.d.ts", import.meta.url), "utf8");
  const declared = /^export interface DeployScaling \{$([\s\S]*?)^\}$/m.exec(types);
  assert.ok(declared);
  assert.deepEqual([...declared[1].matchAll(/^\s+(\w+)\??:/gm)].map((m) => m[1]), ["min", "max", "most", "budget", "spent", "currency", "state", "words", "autoscaling"]);
});

test("an agent's call meets the scale rule, and one raising the budget the limit rule too", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop", keep_awake: true });
  api.asAgent = true;
  // Alone at first: done
  assert.equal((await client.deployments.setScaling(d.deploy_project, d.id, { max: 3 })).scaling.max, 3);
  // a budget raised meets limit too, Ask me at first: held, and nothing done
  let held;
  await assert.rejects(client.deployments.setScaling(d.deploy_project, d.id, { budget: 50 }), (e) => {
    held = e;
    return e instanceof WaitingForApproval;
  });
  assert.deepEqual([held.request.rule, held.request.what, held.request.call.body], ["limit", "Change how shop scales", { budget: 50 }]);
  // lowered, it does not
  assert.equal((await client.deployments.setScaling(d.deploy_project, d.id, { budget: 8 })).scaling.budget, 8);
  // Never refuses it
  api.deployRules.scale = "never";
  await assert.rejects(client.deployments.setScaling(d.deploy_project, d.id, { min: 2 }), (e) =>
    e instanceof PermissionDeniedError && e.message.includes("Your rules don't let agents scale a service."));
  api.asAgent = false;
  const read = (await client.deployments.get(d.id)).scaling;
  assert.deepEqual([read.min, read.max, read.budget], [1, 3, 8]);
});
