// A deployment's own variables, given as it is made: sent as the API takes them, and refused by the fake as the API refuses them.

import assert from "node:assert/strict";
import { test } from "node:test";

import { BadRequestError, NotFoundError } from "../dist/index.js";
import { setup } from "./fake-api.mjs";

const REPO = { source: { url: "https://github.com/acme/shop" }, start: "npm start", port: 3000 };

test("create and addService send its variables", async (t) => {
  const { api, client } = await setup(t);
  await client.deployments.create({ ...REPO, name: "shop", variables: { LOG_LEVEL: "debug", EMPTY: "" } });
  assert.deepEqual(api.requests("POST", "/v1/deployments$").at(-1).json().variables, { LOG_LEVEL: "debug", EMPTY: "" });
  const p = await client.deployments.createProject({ name: "stack" });
  await client.deployments.addService(p.id, { source: { url: "https://github.com/acme/api" }, start: "./app", port: 8080, variables: { MODE: "strict" } });
  assert.deepEqual(api.requests("POST", "/v1/deploy/projects/[^/]+/services$").at(-1).json().variables, { MODE: "strict" });
});

test("a name that is not one, or is given a secret too, is refused", async (t) => {
  const { client } = await setup(t);
  for (const [variables, secrets, words] of [
    [{ "log level": "x" }, undefined, "a variable's name is capitals, digits and _, not beginning with a digit, at most 64: API_URL"],
    [{ API_KEY: "x" }, ["API_KEY"], "API_KEY is given in both variables and secrets: give it in one of them"],
  ]) {
    await assert.rejects(client.deployments.create({ ...REPO, variables, secrets }), (e) => e instanceof BadRequestError && e.detail === words);
  }
  assert.deepEqual(await client.deployments.list(), []);
});

test("create and addService link a database of the account", async (t) => {
  const { api, client } = await setup(t);
  api.databases.set("db_01jb2xk3n4p5q6r7s8t9v0w1x2", "teamboard");
  const d = await client.deployments.create({ ...REPO, name: "board", database: "teamboard", variables: { VITE_SUPABASE_ANON_KEY: "own" } });
  assert.equal(api.requests("POST", "/v1/deployments$").at(-1).json().database, "teamboard");
  const listed = Object.fromEntries((await client.deployments.variables(d.deploy_project)).map((v) => [v.name, v]));
  assert.deepEqual(listed.SUPABASE_URL.from_database, { database: "db_01jb2xk3n4p5q6r7s8t9v0w1x2", name: "teamboard", value: "address" });
  assert.equal(listed.VITE_SUPABASE_PUBLISHABLE_KEY.from_database.value, "public_key");
  assert.equal(listed.SUPABASE_ANON_KEY.value, null);
  assert.equal(listed.VITE_SUPABASE_ANON_KEY.value, "own");
  assert.equal(listed.VITE_SUPABASE_ANON_KEY.from_database, null);
  const p = await client.deployments.createProject({ name: "stack" });
  await client.deployments.addService(p.id, { source: { url: "https://github.com/acme/api" }, start: "./app", port: 8080, database: "db_01jb2xk3n4p5q6r7s8t9v0w1x2" });
  assert.equal(api.requests("POST", "/v1/deploy/projects/[^/]+/services$").at(-1).json().database, "db_01jb2xk3n4p5q6r7s8t9v0w1x2");
});

test("a database that is not the account's is no such database", async (t) => {
  const { client } = await setup(t);
  await assert.rejects(client.deployments.create({ ...REPO, database: "no-such-board" }), (e) => e instanceof NotFoundError && e.detail === "no such database");
  assert.deepEqual(await client.deployments.list(), []);
});
