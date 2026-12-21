// A note naming a cheaper size: a deployment read alone - `deployments.get()`, and its wait - says, once it has run a day at its
// size, a cheaper size its last day shows would do and what it would come to (`size_note`); its size is never changed by it.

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

const SAID = "It used at most 90 MB and 1% CPU in the last day: standard-2x-512mb would come to $4.20 if left on all month, not $36.50.";

test("a deployment read alone says the note naming a cheaper size", async (t) => {
  assert.deepEqual(await declared("DeploySizeNote"), { size: "string", currency: "Currency", month: "number", month_now: "number",
    memory_mb: "number", cpu_percent: "number", words: "string" });
  assert.equal((await declared("Deployment")).size_note, "DeploySizeNote | null");
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ source: { url: "https://github.com/acme/shop" }, start: "x", port: 3000, name: "shop", size: "ultra-2x-4gb" });
  assert.equal((await client.deployments.wait(d.id)).size_note ?? null, null);
  const note = { size: "standard-2x-512mb", currency: "USD", month: 4.2, month_now: 36.5, memory_mb: 90, cpu_percent: 1, words: SAID };
  api.deploySizeNote = note;
  const got = await client.deployments.get(d.id);
  assert.deepEqual(got.size_note, note);
  // (its size never changed by it)
  assert.equal(got.plan?.size, "ultra-2x-4gb");
});
