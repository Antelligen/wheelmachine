// How long a deployment that sleeps when idle waits with no visit before it sleeps: sent as it is made, as a service is added
// to a project and as it is changed, and read back; refused before anything is asked where it is out of its range, and as the
// API says it where the API refuses it.

import assert from "node:assert/strict";
import { test } from "node:test";

import { BadRequestError } from "../dist/index.js";
import { setup } from "./fake-api.mjs";

const REPO = { source: { connection: "code_1", repo: "acme/shop" }, start: "npm start", port: 3000 };
const RANGE = "idle_after_s is from 300 (5 minutes) to 86400 (a day)";

test("a deployment sleeps after the time its person chose", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "blog", keep_awake: false, idle_after_s: 600 });
  const sent = api.requests("POST", "/v1/deployments$").at(-1).json();
  assert.deepEqual([sent.keep_awake, sent.idle_after_s], [false, 600]);
  assert.deepEqual([d.keep_awake, d.idle_after_s], [false, 600]);
  assert.equal((await client.deployments.get(d.id)).idle_after_s, 600);

  // changed at once: only what is given is sent
  const changed = await client.deployments.update(d.id, { idle_after_s: 1800 });
  assert.deepEqual(api.requests("PATCH", "/v1/deployments/").at(-1).json(), { idle_after_s: 1800 });
  assert.equal(changed.idle_after_s, 1800);

  // a service added to a project
  const svc = await client.deployments.addService(d.deploy_project, { ...REPO, name: "api", keep_awake: false, idle_after_s: 900 });
  const added = api.requests("POST", `/v1/deploy/projects/${d.deploy_project}/services$`).at(-1).json();
  assert.deepEqual([added.keep_awake, added.idle_after_s], [false, 900]);
  assert.equal(svc.idle_after_s, 900);

  // left out: nothing is sent, and one that sleeps waits half an hour; one kept awake says none
  const docs = await client.deployments.create({ ...REPO, name: "docs", keep_awake: false });
  assert.equal("idle_after_s" in api.requests("POST", "/v1/deployments$").at(-1).json(), false);
  assert.equal(docs.idle_after_s, 1800);
  const shop = await client.deployments.create({ ...REPO, name: "shop" });
  assert.equal(shop.idle_after_s, null);

  // out of its range, or not a whole number: refused before anything is asked, in the API's words
  const asked = api.requests("PATCH", "/v1/deployments/").length;
  for (const wrong of [299, 86401, 0, 600.5, "600", Number.NaN]) {
    await assert.rejects(client.deployments.update(d.id, { idle_after_s: wrong }), (e) => e instanceof RangeError && e.message === RANGE, String(wrong));
    await assert.rejects(client.deployments.create({ ...REPO, name: "late", keep_awake: false, idle_after_s: wrong }),
      (e) => e instanceof RangeError && e.message === RANGE, String(wrong));
  }
  assert.equal(api.requests("PATCH", "/v1/deployments/").length, asked);

  // what the API refuses, in its words: a time for one kept awake
  await assert.rejects(client.deployments.update(shop.id, { idle_after_s: 600 }),
    (e) => e instanceof BadRequestError && /send keep_awake false with it/.test(e.message));
  await assert.rejects(client.deployments.update(d.id, { keep_awake: true, idle_after_s: 600 }),
    (e) => e instanceof BadRequestError && /with keep_awake true it never sleeps/.test(e.message));
});
