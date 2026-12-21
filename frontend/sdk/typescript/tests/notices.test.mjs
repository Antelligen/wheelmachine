// Your notices: what is coming to your deployments, read page after page - the unread alone when asked - and one marked
// read, by its id.

import assert from "node:assert/strict";
import { test } from "node:test";

import { NotFoundError } from "../dist/index.js";
import { setup } from "./fake-api.mjs";

/** The n-th notice of a deployment's, told a day after the one before. */
function notice(n, readAt = null) {
  return { object: "notice", id: `ntc_${n}`, kind: "deploy_renews", about: { object: "deployment", id: "dep_1" },
    title: `shop renews in ${8 - n} days`, text: "Nothing to do.", link: { label: "See it", url: "https://app.wheelmachine.ai/deploy" },
    at: "2026-10-30T09:00:00Z", told_at: `2026-10-2${n}T09:00:00Z`, read_at: readAt };
}

test("notices come newest first, page after page, and the unread alone", async (t) => {
  const { api, client } = await setup(t);
  api.notices = [notice(3), notice(2, "2026-10-22T10:00:00Z"), notice(1)];
  const got = [];
  for await (const n of client.notices.list({ limit: 2 })) got.push(n);
  assert.deepEqual(got.map((n) => n.id), ["ntc_3", "ntc_2", "ntc_1"]);
  const n = got[0];
  assert.deepEqual([n.object, n.kind, n.about, n.title, n.link, n.at, n.told_at, n.read_at], ["notice", "deploy_renews",
    { object: "deployment", id: "dep_1" }, "shop renews in 5 days", { label: "See it", url: "https://app.wheelmachine.ai/deploy" },
    "2026-10-30T09:00:00Z", "2026-10-23T09:00:00Z", null]);
  assert.equal(got[1].read_at, "2026-10-22T10:00:00Z");
  // (a page of two, then the rest asked for after the first's `next`)
  assert.deepEqual(api.requests("GET", "/v1/notices$").map((r) => [...r.query]), [[["limit", "2"]], [["limit", "2"], ["after", "ntc_2"]]]);
  const unread = [];
  for await (const x of client.notices.list({ unread: true })) unread.push(x.id);
  assert.deepEqual(unread, ["ntc_3", "ntc_1"]);
  assert.deepEqual([...api.requests("GET", "/v1/notices$").at(-1).query], [["unread", "true"]]);
});

test("a notice is marked read by its id, and one not yours is not found", async (t) => {
  const { api, client } = await setup(t);
  api.notices = [notice(2), notice(1)];
  const n = await client.notices.read("ntc_2");
  assert.deepEqual([n.id, n.read_at, n.lastResponse.status], ["ntc_2", "2026-10-23T12:00:00Z", 200]);
  const unread = [];
  for await (const x of client.notices.list({ unread: true })) unread.push(x.id);
  assert.deepEqual(unread, ["ntc_1"]);
  await assert.rejects(client.notices.read("ntc_9"), NotFoundError);
  await assert.rejects(client.notices.read(""), TypeError);
});
