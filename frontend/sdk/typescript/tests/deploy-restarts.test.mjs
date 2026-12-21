// A crash and its restart, shown: a deployment's runs say, of the live run, how many times its app was started again once it ended
// by itself, when it last was and how it had ended (`restarts`); null for every other run, and where none was.

import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";

import { setup } from "./fake-api.mjs";

// An interface of the built types, as a person's editor reads them: its fields, each with the type it is declared as.
async function declared(name) {
  const types = await readFile(new URL("../dist/types.d.ts", import.meta.url), "utf8");
  const found = new RegExp(`^export interface ${name} \\{$([\\s\\S]*?)^\\}$`, "m").exec(types);
  assert.ok(found, `${name} is declared`);
  return Object.fromEntries([...found[1].matchAll(/^\s+(\w+)\??: ([^;]+);$/gm)].map((m) => [m[1], m[2]]));
}

test("the live run says how often its app was started again", async (t) => {
  assert.deepEqual(await declared("DeployRestarts"), { count: "number", last_at: "string", last_exit_code: "number" });
  assert.equal((await declared("DeployRun")).restarts, "DeployRestarts | null");
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ source: { url: "https://github.com/acme/shop" }, start: "x", port: 3000, name: "shop" });
  await client.deployments.wait(d.id);
  await client.deployments.redeploy(d.id);
  await client.deployments.wait(d.id);
  // never started again: none
  assert.deepEqual((await client.deployments.runs(d.id)).map((r) => [r.live, r.restarts ?? null]), [[true, null], [false, null]]);
  api.deployRestarts = { count: 2, last_at: "2026-12-05T08:00:00Z", last_exit_code: 1 };
  assert.deepEqual((await client.deployments.runs(d.id)).map((r) => [r.live, r.restarts]),
    [[true, { count: 2, last_at: "2026-12-05T08:00:00Z", last_exit_code: 1 }], [false, null]]);
});
