// A deployment's size changed after it is made: at once with `update({ size })` - a run of its live version moves it there - or
// kept for Deploy with `stage(..., { size })`; sent as the API takes it, its plan's size; refused before anything is sent where it is
// not a size's ID, and in the API's words where it cannot change now.

import assert from "node:assert/strict";
import { test } from "node:test";

import { BadRequestError, ConflictError } from "../dist/index.js";
import { setup } from "./fake-api.mjs";

test("a deployment's size is changed at once, and kept for Deploy", async (t) => {
  const { api, client } = await setup(t);
  const d = await client.deployments.create({ source: { url: "https://github.com/acme/shop" }, start: "npm start", port: 3000, name: "shop" });
  assert.equal(d.plan?.size, "standard-2x-512mb");
  // while its first deploy goes, refused in the API's words
  await assert.rejects(client.deployments.update(d.id, { size: "standard-4x-1gb" }),
    (e) => e instanceof ConflictError && e.detail === "a deploy of it is under way: change its size once it ends");
  await client.deployments.wait(d.id);
  const changed = await client.deployments.update(d.id, { size: "standard-4x-1gb" });
  assert.deepEqual(api.requests("PATCH", `/v1/deployments/${d.id}`).at(-1).json(), { plan: { size: "standard-4x-1gb" } });
  assert.deepEqual([changed.plan, changed.run?.why, changed.estimate?.size, changed.estimate?.month],
    [{ kind: "standard", size: "standard-4x-1gb" }, "restart", "standard-4x-1gb", 8.4]);
  await client.deployments.wait(d.id);
  // kept for Deploy: said in words, and made as Deploy is pressed
  const p = d.deploy_project;
  const waiting = await client.deployments.stage(p, d.id, { size: "ultra-2x-4gb" });
  assert.deepEqual(api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/").at(-1).json(), { plan: { size: "ultra-2x-4gb" } });
  assert.deepEqual(waiting.map((c) => [c.field, c.before, c.after, c.words]),
    [["size", "standard-4x-1gb", "ultra-2x-4gb", "Size: Standard · CPU 4X · 1 GB → Ultra · CPU 2X · 4 GB"]]);
  assert.equal((await client.deployments.get(d.id)).plan?.size, "standard-4x-1gb");
  await client.deployments.apply(p);
  assert.equal((await client.deployments.wait(d.id)).plan?.size, "ultra-2x-4gb");
  // not a size's ID: refused before anything is sent; one that opens later, in the API's words
  const asked = api.seen.length;
  for (const bad of ["", 2]) {
    await assert.rejects(client.deployments.update(d.id, { size: bad }), TypeError);
    await assert.rejects(client.deployments.stage(p, d.id, { size: bad }), TypeError);
  }
  assert.equal(api.seen.length, asked);
  await assert.rejects(client.deployments.update(d.id, { size: "standard-1x-256mb" }), (e) => e instanceof BadRequestError && e.detail.includes("opens later"));
});
