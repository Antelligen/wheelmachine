// A deploy project's settings: its protection from floods, what it slowed today, and whether pushes deploy it and pull
// requests get previews - read with the project, and changed with only what is asked for sent.

import assert from "node:assert/strict";
import { test } from "node:test";

import { BadRequestError, NotFoundError } from "../dist/index.js";
import { setup } from "./fake-api.mjs";

const REPO = { source: { connection: "code_1", repo: "acme/shop" }, start: "npm start", port: 3000 };

test("a deploy project's settings are read and changed", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop" });
  const one = await client.deployments.project(d.deploy_project);
  assert.deepEqual(one.protection, { on: true, per_minute: 600, under_attack: false, slowed_today: 0, addresses_today: 0 });
  assert.deepEqual(Object.keys(one.pushes).sort(), ["deploy_on_push", "previews"]);
  // (the list gives none of it)
  const [listed] = await client.deployments.projects();
  assert.deepEqual([listed.protection, listed.pushes], [undefined, undefined]);

  const got = await client.deployments.updateProject(d.deploy_project, { protection: { on: false, per_minute: 1200 }, pushes: { previews: true } });
  assert.deepEqual([got.protection.on, got.protection.per_minute, got.pushes.previews, got.lastResponse.status], [false, 1200, true, 200]);
  const sent = api.requests("PATCH", `/v1/deploy/projects/${d.deploy_project}$`);
  assert.deepEqual(sent.at(-1).json(), { protection: { on: false, per_minute: 1200 }, pushes: { previews: true } });
  await client.deployments.updateProject(d.deploy_project, { protection: { per_minute: 600, on: undefined } });
  assert.deepEqual(api.requests("PATCH", "/v1/deploy/projects/").at(-1).json(), { protection: { per_minute: 600 } });
  // under attack, sent alone, and taken out
  const attacked = await client.deployments.updateProject(d.deploy_project, { protection: { under_attack: true } });
  assert.deepEqual([attacked.protection.on, attacked.protection.per_minute, attacked.protection.under_attack], [false, 600, true]);
  assert.deepEqual(api.requests("PATCH", "/v1/deploy/projects/").at(-1).json(), { protection: { under_attack: true } });
  assert.equal((await client.deployments.updateProject(d.deploy_project, { protection: { under_attack: false } })).protection.under_attack, false);

  // what the API refuses, as it says it
  const address = await client.deployments.create({ source: { url: "https://github.com/acme/blog" }, start: "npm start", port: 3000, name: "blog" });
  await assert.rejects(client.deployments.updateProject(address.deploy_project, { pushes: { deploy_on_push: true } }), BadRequestError);
  await assert.rejects(client.deployments.updateProject("dpj_01jb2xk3n4p5q6r7s8t9v0w1x2", { protection: { on: true } }), NotFoundError);
  // what cannot be a setting, refused before anything is asked
  const asked = api.requests("PATCH", "/v1/deploy/projects/").length;
  for (const bad of [{}, { protection: {} }, { pushes: {} }, { protection: { per_minute: 150 } }, { protection: { per_minute: 20000 } },
    { protection: { per_minute: 0 } }, { protection: { per_minute: 600.5 } }, { protection: { under_attack: "on" } }]) {
    await assert.rejects(client.deployments.updateProject(d.deploy_project, bad), /say what to change|per_minute|under_attack/);
  }
  await assert.rejects(client.deployments.updateProject("", { protection: { on: true } }), TypeError);
  assert.equal(api.requests("PATCH", "/v1/deploy/projects/").length, asked);
});
