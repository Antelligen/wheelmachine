// A deploy project's chats: the Slack and Discord channels and Telegram chats its alerts go to - connected with a webhook's
// address or a bot's token in the body of that one call alone, never shown again - listed, changed, taken away and tested.

import assert from "node:assert/strict";
import { test } from "node:test";
import { inspect } from "node:util";

import { BadRequestError, ConflictError, NotFoundError, PermissionDeniedError, RateLimitError, WaitingForApproval } from "../dist/index.js";
import { setup } from "./fake-api.mjs";

const REPO = { source: { connection: "code_1", repo: "acme/shop" }, start: "npm start", port: 3000 };
// Made-up addresses and a made-up token, nobody's, put together as the tests run so that no line holds one whole.
const SLACK = "https://hooks." + "slack.com/services/" + "T0MADE" + "UP1/" + "B0MADE" + "UP2/" + "madeupSlack" + "Hook9x4Q";
const DISCORD = "https://discord." + "com/api/webhooks/" + "1234" + "56789/" + "made-up_" + "Discord" + "Hook".repeat(3);
const TELEGRAM = "1234" + "5678:" + "AA" + "made_up-" + "Telegram" + "Token".repeat(4);
const SECRETS = [SLACK, DISCORD, TELEGRAM];
// a Telegram group's id, which is no secret
const GROUP = "-1001234567890";

/** Everything an object or an error shows, its hidden parts too. */
const shown = (x) => inspect(x, { depth: 8, showHidden: true });

/** Whether a webhook's address or a bot's token went anywhere but the body of a call that connected a chat. */
function carriedElsewhere(api) {
  const connects = (s) => s.method === "POST" && /^\/v1\/deploy\/projects\/[^/]+\/chats$/.test(s.path);
  return api.seen.some((s) => SECRETS.some((secret) => s.path.includes(secret) || [...s.query.values()].some((v) => v.includes(secret))
    || Object.values(s.headers).some((v) => String(v).includes(secret)) || (!connects(s) && s.body.includes(secret))));
}

/** A fake API with one deployment, shop, and its project's chats' path. */
async function shop(t) {
  const { api, client, sleeps, make } = await setup(t);
  const d = await client.deployments.create({ ...REPO, name: "shop" });
  return { api, client, sleeps, make, project: d.deploy_project, path: `/v1/deploy/projects/${d.deploy_project}/chats` };
}

test("a chat is connected, listed, changed, tested and taken away", async (t) => {
  const { api, client, project, path } = await shop(t);
  assert.deepEqual(await client.deployments.chats(project), []);
  const ops = await client.deployments.addChat(project, { kind: "slack", webhook_url: SLACK, name: "#ops", news: ["deploy_live"] });
  assert.match(ops.id, /^dch_/);
  assert.deepEqual(ops, { object: "deploy_chat", id: ops.id, kind: "slack", name: "#ops", ends: SLACK.slice(-4), chat_id: null, alerts: true,
    news: ["deploy_live"], on: true, state: "on", paused_at: null, why: null, last_sent_at: null, added_by: "acc_you", created_at: "2026-11-21T09:58:00Z" });
  assert.equal(ops.lastResponse.status, 201);
  assert.deepEqual(api.requests("POST", `${path}$`).at(-1).json(), { kind: "slack", name: "#ops", webhook_url: SLACK, news: ["deploy_live"] });
  const group = await client.deployments.addChat(project, { kind: "telegram", bot_token: TELEGRAM, chat_id: GROUP, alerts: false });
  assert.deepEqual([group.kind, group.chat_id, group.alerts, group.news, group.ends], ["telegram", GROUP, false, [], TELEGRAM.slice(-4)]);
  assert.deepEqual(api.requests("POST", `${path}$`).at(-1).json(), { kind: "telegram", bot_token: TELEGRAM, chat_id: GROUP, alerts: false });
  const channel = await client.deployments.addChat(project, { kind: "discord", webhook_url: DISCORD });
  assert.deepEqual(api.requests("POST", `${path}$`).at(-1).json(), { kind: "discord", webhook_url: DISCORD });
  // (each reached the API whole)
  assert.deepEqual([ops, group, channel].map((c) => api.chatSecrets.get(c.id)), [SLACK, TELEGRAM, DISCORD]);

  const listed = await client.deployments.chats(project);
  assert.deepEqual(listed.map((c) => c.id), [ops.id, group.id, channel.id]);
  assert.deepEqual([listed[1].chat_id, listed[2].chat_id], [GROUP, null]);
  assert.equal([...api.requests("GET", `${path}$`).at(-1).query.keys()].length, 0);

  // changed at once, with only what is asked for sent
  const off = await client.deployments.changeChat(project, ops.id, { on: false, news: ["deploy_live", "deploy_fails"] });
  assert.deepEqual([off.on, off.state, off.news, off.name, off.lastResponse.status], [false, "off", ["deploy_live", "deploy_fails"], "#ops", 200]);
  assert.deepEqual(api.requests("PATCH", `${path}/${ops.id}$`).at(-1).json(), { news: ["deploy_live", "deploy_fails"], on: false });
  await client.deployments.changeChat(project, ops.id, { name: "", news: [] });
  assert.deepEqual(api.requests("PATCH", `${path}/`).at(-1).json(), { name: "", news: [] });
  // a chat paused after its failed tries says why, and goes on once it is turned on again
  const why = "Telegram answered 403 (Forbidden: bot was kicked from the group chat)";
  api.pauseChat(group.id, why);
  const paused = (await client.deployments.chats(project))[1];
  assert.deepEqual([paused.state, paused.on, paused.paused_at, paused.why], ["paused", true, "2026-11-21T10:10:00Z", why]);
  const again = await client.deployments.changeChat(project, group.id, { on: true });
  assert.deepEqual([again.state, again.paused_at], ["on", null]);

  // a test goes at once, on or off, and says whether it went and, if not, why
  const sent = await client.deployments.testChat(project, ops.id);
  assert.deepEqual([sent, sent.lastResponse.status], [{ object: "deploy_chat_test", sent: true, why: null }, 200]);
  const asked = api.requests("POST", `${path}/${ops.id}/test$`).at(-1);
  assert.deepEqual([asked.body.length, [...asked.query.keys()].length], [0, 0]);
  api.chatsRefuse = "Discord answered 404 (Unknown Webhook)";
  const failed = await client.deployments.testChat(project, channel.id);
  assert.deepEqual([failed.sent, failed.why], [false, "Discord answered 404 (Unknown Webhook)"]);

  // taken away, with its address
  assert.equal(await client.deployments.removeChat(project, channel.id), undefined);
  assert.equal(api.requests("DELETE", `${path}/${channel.id}$`).length, 1);
  assert.deepEqual((await client.deployments.chats(project)).map((c) => c.id), [ops.id, group.id]);
  assert.equal(api.chatSecrets.has(channel.id), false);

  // what a chat is connected with is never shown again, nor sent anywhere else
  for (const words of [JSON.stringify([ops, group, channel, listed, sent]), shown([ops, group, channel, listed, sent, failed])]) {
    for (const secret of SECRETS) assert.equal(words.includes(secret), false);
  }
  assert.equal(carriedElsewhere(api), false);
});

test("what the API refuses it says, and never with what was given", async (t) => {
  const { api, client, sleeps, make, project } = await shop(t);
  const nobody = "dpj_01jb2xk3n4p5q6r7s8t9v0w1x2";
  for (const call of [() => client.deployments.chats(nobody), () => client.deployments.addChat(nobody, { kind: "slack", webhook_url: SLACK })]) {
    await assert.rejects(call(), (e) => e instanceof NotFoundError && e.detail === "no such deploy project");
  }
  const ops = await client.deployments.addChat(project, { kind: "slack", webhook_url: SLACK });
  const missing = "dch_01jb2xk3n4p5q6r7s8t9v0w1x2";
  for (const call of [() => client.deployments.changeChat(project, missing, { on: false }), () => client.deployments.removeChat(project, missing),
    () => client.deployments.testChat(project, missing)]) {
    await assert.rejects(call(), (e) => e instanceof NotFoundError && e.status === 404 && e.detail === "no such chat");
  }

  // an address of another place, or one cut short, is refused in the API's words, which never repeat what was given
  for (const [kind, given] of [["slack", SLACK.slice(0, -12)], ["slack", DISCORD], ["discord", SLACK]]) {
    await assert.rejects(client.deployments.addChat(project, { kind, webhook_url: given }), (e) =>
      e instanceof BadRequestError && /^webhook_url is a/.test(e.detail) && !shown(e).includes(given) && !String(e).includes(given));
  }
  await assert.rejects(client.deployments.addChat(project, { kind: "telegram", bot_token: TELEGRAM, chat_id: "the group" }), (e) =>
    e instanceof BadRequestError && /^chat_id is the Telegram chat's id/.test(e.detail) && !shown(e).includes(TELEGRAM));
  await assert.rejects(client.deployments.changeChat(project, ops.id, { news: ["deploy_live", "deploy_live"] }), (e) =>
    e instanceof BadRequestError && e.detail === "deploy_live is in news twice");

  // an empty project has no chats until something is deployed in it, and a project has at most 10
  const empty = await client.deployments.createProject({ name: "lab" });
  assert.deepEqual(await client.deployments.chats(empty.id), []);
  await assert.rejects(client.deployments.addChat(empty.id, { kind: "slack", webhook_url: SLACK }), ConflictError);
  for (let i = 0; i < 9; i++) await client.deployments.addChat(project, { kind: "discord", webhook_url: DISCORD });
  await assert.rejects(client.deployments.addChat(project, { kind: "discord", webhook_url: DISCORD }), (e) =>
    e instanceof ConflictError && /at most 10 chats/.test(e.detail));
  assert.equal((await client.deployments.chats(project)).length, 10);

  // one test a chat in 10 seconds: one asked sooner is sent again after the wait the API asks for, and refused at the last
  await client.deployments.testChat(project, ops.id);
  const slept = sleeps.length;
  await assert.rejects(client.deployments.testChat(project, ops.id), (e) =>
    e instanceof RateLimitError && e.status === 429 && e.code === "rate_limited" && e.retryAfter === 10);
  assert.deepEqual(sleeps.slice(slept), [10000, 10000, 10000]);
  assert.equal(api.requests("POST", `/${ops.id}/test$`).length, 5);
  // (with no retries, refused at once)
  await assert.rejects(make({ maxRetries: 0 }).deployments.testChat(project, ops.id), RateLimitError);
  assert.deepEqual([api.requests("POST", `/${ops.id}/test$`).length, sleeps.length], [6, slept + 3]);
  assert.equal(carriedElsewhere(api), false);
});

test("an agent's call on a chat meets the prod rule", async (t) => {
  const { api, client, project, path } = await shop(t);
  const ops = await client.deployments.addChat(project, { kind: "slack", webhook_url: SLACK, name: "#ops" });
  api.asAgent = true;
  // Ask me, as its person set it: a chat is not connected, as a call that waits never keeps a secret...
  api.deployRules.prod = "ask";
  await assert.rejects(client.deployments.addChat(project, { kind: "telegram", bot_token: TELEGRAM, chat_id: GROUP }), (e) =>
    e instanceof PermissionDeniedError && /a call that waits never keeps a secret/.test(e.detail));
  assert.deepEqual((await client.deployments.chats(project)).map((c) => c.id), [ops.id]);
  // ...and a chat's changes, its removal and its test wait for a person's OK, with nothing done
  let held;
  await assert.rejects(client.deployments.changeChat(project, ops.id, { on: false }), (e) => {
    held = e;
    return e instanceof WaitingForApproval;
  });
  const q = held.request;
  assert.deepEqual([held.status, q.lastResponse.status, q.kind, q.state, q.rule, q.what, q.deploy_project, q.call.method, q.call.path, q.call.body],
    [202, 202, "deploy", "waiting", "prod", "Change a chat the alerts of shop go to", project, "PATCH", `${path}/${ops.id}`, { on: false }]);
  for (const [call, what] of [[() => client.deployments.removeChat(project, ops.id), "Take away a chat the alerts of shop go to"],
    [() => client.deployments.testChat(project, ops.id), "Send a test to a chat the alerts of shop go to"]]) {
    await assert.rejects(call(), (e) => e instanceof WaitingForApproval && e.request.what === what && e.request.call.body === null);
  }
  assert.deepEqual((await client.deployments.chats(project)).map((c) => [c.id, c.on, c.state]), [[ops.id, true, "on"]]);
  assert.equal(api.chatTested.size, 0);
  // Never refuses them; Alone goes on as any call does
  api.deployRules.prod = "never";
  await assert.rejects(client.deployments.changeChat(project, ops.id, { on: false }), (e) =>
    e instanceof PermissionDeniedError && e.detail === "Your rules don't let agents deploy to Production.");
  api.deployRules.prod = "alone";
  assert.equal((await client.deployments.addChat(project, { kind: "discord", webhook_url: DISCORD })).kind, "discord");
  assert.equal((await client.deployments.changeChat(project, ops.id, { on: false })).on, false);
  assert.equal(carriedElsewhere(api), false);
});

test("what cannot be a chat is refused before anything is asked", async (t) => {
  const { api, client, project } = await shop(t);
  const ops = await client.deployments.addChat(project, { kind: "slack", webhook_url: SLACK });
  const asked = api.seen.length;
  for (const bad of [{ kind: "email", webhook_url: SLACK }, { kind: "slack" }, { kind: "slack", webhook_url: "" }, { kind: "slack", webhook_url: SLACK, chat_id: GROUP },
    { kind: "discord", webhook_url: DISCORD, bot_token: TELEGRAM }, { kind: "telegram", bot_token: TELEGRAM }, { kind: "telegram", chat_id: GROUP },
    { kind: "telegram", bot_token: TELEGRAM, chat_id: GROUP, webhook_url: SLACK }, { kind: "slack", webhook_url: SLACK, alerts: "yes" },
    { kind: "slack", webhook_url: SLACK, news: "deploy_live" }, { kind: "slack", webhook_url: SLACK, news: [1] }, { kind: "slack", webhook_url: SLACK, name: 3 }]) {
    await assert.rejects(client.deployments.addChat(project, bad), (e) => e instanceof TypeError && !SECRETS.some((s) => shown(e).includes(s)));
  }
  for (const bad of [{}, { on: "no" }, { alerts: 1 }, { news: "deploy_live" }, { name: undefined, on: undefined }]) {
    await assert.rejects(client.deployments.changeChat(project, ops.id, bad), TypeError);
  }
  for (const call of [() => client.deployments.chats(""), () => client.deployments.addChat("", { kind: "slack", webhook_url: SLACK }),
    () => client.deployments.changeChat(project, "", { on: true }), () => client.deployments.removeChat(project, ""),
    () => client.deployments.testChat("", ops.id)]) {
    await assert.rejects(call(), TypeError);
  }
  assert.equal(api.seen.length, asked);
  assert.equal(carriedElsewhere(api), false);
});
