// A machine's apps: listed, turned on and off, and fresh one-time links into the web ones. A link and an app's own
// token are secrets: they are tested, never printed.

import assert from "node:assert/strict";
import { test } from "node:test";

import { BadRequestError, ConflictError, NotFoundError, UnavailableError, pictureBytes } from "../dist/index.js";
import { APP_TOKEN, setup } from "./fake-api.mjs";

async function rig(t) {
  const s = await setup(t);
  const machine = await s.client.machines.create();
  return { ...s, machine };
}

const LINK = /^https:\/\/6901-[0-9a-z]{26}\.run\.wheelmachine\.ai\/\.wheelmachine\/link\/[A-Za-z0-9_-]{20,}$/;

test("the apps are listed as the machine says them", async (t) => {
  const { api, client, machine } = await rig(t);
  const apps = await client.apps.list(machine.id);
  assert.equal(api.seen.at(-1).path, `/v1/machines/${machine.id}/apps`);
  const by = Object.fromEntries(apps.map((a) => [a.name, a]));
  assert.deepEqual(
    { ...by.desktop },
    {
      object: "app",
      machine: machine.id,
      name: "desktop",
      title: "Desktop",
      kind: "web",
      logo: "https://app.wheelmachine.ai/assets/apps/desktop.png",
      port: 6901,
      path: "/vnc.html?autoconnect=1&resize=remote&reconnect=1",
      on: false,
      running: false,
      command: null,
      added: true,
      url: `https://6901-${machine.id.slice(2)}.run.wheelmachine.ai`,
    },
  );
  assert.deepEqual([by.ollama.kind, by.ollama.port, by.ollama.url], ["service", null, null]);
  // an AI app is in the machine once it is wanted, and says its size meanwhile
  assert.deepEqual([by.ollama.added, by.ollama.bytes, by.codex.added, by.codex.bytes], [false, 412000000, true, undefined]);
  assert.deepEqual([by.codex.kind, by.codex.command, by.codex.on, by.codex.running], ["agent", "codex", true, false]);
  assert.deepEqual([by.gemini.kind, by.gemini.command, by.gemini.on], ["terminal", "gemini", null]);
});

test("an agent started before the machine's AI keys changed says so", async (t) => {
  const { api, client, machine } = await rig(t);
  const listed = async () => Object.fromEntries((await client.apps.list(machine.id)).map((a) => [a.name, a]));
  assert.equal("keys_changed" in (await listed()).codex, false); // (a machine that does not say it)
  Object.assign(api.apps.get(machine.id).get("codex"), { running: true, keys_changed: true });
  const by = await listed();
  assert.equal(by.codex.keys_changed, true);
  assert.equal("keys_changed" in by.desktop, false);
});

test("a web app turned on answers a link into its private address; turned off, it takes the port it opened", async (t) => {
  const { api, client, machine } = await rig(t);
  const on = await client.apps.turnOn(machine.id, "desktop", { access_s: 600 });
  const sent = api.requests("POST", "/apps/desktop/on$").at(-1);
  assert.deepEqual(sent.json(), { access_s: 600 });
  assert.equal(sent.headers["idempotency-key"], undefined);
  assert.equal(on.lastResponse.status, 200);
  assert.deepEqual([on.on, on.running, on.access_s, on.token], [true, true, 600, undefined]);
  assert.match(on.link, LINK);
  assert.deepEqual((await client.ports.list(machine.id)).map((p) => [p.port, p.public]), [[6901, false]]);
  const off = await client.apps.turnOff(machine.id, "desktop");
  assert.equal(api.requests("POST", "/apps/desktop/off$").at(-1).body.length, 0);
  assert.deepEqual([off.on, off.link], [false, undefined]);
  assert.deepEqual(await client.ports.list(machine.id), []);
  // a service opens nothing, and its turning on carries no body when nothing is asked
  const ollama = await client.apps.turnOn(machine.id, "ollama");
  assert.equal(api.requests("POST", "/apps/ollama/on$").at(-1).body.length, 0);
  assert.deepEqual([ollama.on, ollama.link, ollama.added], [true, undefined, true]);
  assert.deepEqual(await client.ports.list(machine.id), []);
});

test("an app's own token comes in the answer to turning it on, and in no other", async (t) => {
  const { client, machine } = await rig(t);
  const on = await client.apps.turnOn(machine.id, "openclaw");
  assert.equal(on.token, APP_TOKEN);
  const linked = await client.apps.link(machine.id, "openclaw");
  assert.equal(linked.lastResponse.status, 201);
  assert.equal(linked.token, undefined);
  assert.match(linked.link, /^https:\/\/18789-/);
});

test("a turning off whose answer was lost is sent again; a turning on or a link never is", async (t) => {
  const { api, client, machine, sleeps } = await rig(t);
  api.fault("POST", "/off$", { drop: "after" });
  assert.equal((await client.apps.turnOff(machine.id, "desktop")).on, false);
  assert.equal(api.requests("POST", "/off$").length, 2);
  for (const [call, path] of [
    [() => client.apps.turnOn(machine.id, "desktop"), "/on$"],
    [() => client.apps.link(machine.id, "desktop"), "/link$"],
  ]) {
    api.fault("POST", path, { status: 503, code: "unavailable", retryAfter: 1 });
    await assert.rejects(call(), UnavailableError);
    assert.equal(api.requests("POST", path).length, 1);
  }
  assert.equal(sleeps.length, 1);
});

test("a link is made for a web app that is on, and for no other app", async (t) => {
  const { client, machine } = await rig(t);
  await assert.rejects(client.apps.link(machine.id, "editor"), (e) => e instanceof ConflictError && e.code === "conflict");
  await client.apps.turnOn(machine.id, "editor");
  assert.match((await client.apps.link(machine.id, "editor")).link, /^https:\/\/13337-/);
  await assert.rejects(client.apps.link(machine.id, "ollama"), (e) => e.status === 400);
});

test("a machine with no apps is told so, and an app it does not have is not found", async (t) => {
  const { api, client, machine, sleeps } = await rig(t);
  await assert.rejects(client.apps.turnOn(machine.id, "nope"), (e) => e instanceof NotFoundError && e.detail === "no such app in this machine");
  api.oldMachines.add(machine.id);
  for (const call of [
    () => client.apps.list(machine.id),
    () => client.apps.turnOn(machine.id, "desktop"),
    () => client.apps.turnOff(machine.id, "desktop"),
    () => client.apps.link(machine.id, "desktop"),
  ]) {
    await assert.rejects(call(), (e) => e instanceof ConflictError && e.status === 409 && e.code === "no_apps" && /has no apps/.test(e.detail));
  }
  assert.deepEqual(sleeps, []);
});

test("what is not an app's name is refused before anything is sent", async (t) => {
  const { api, client, machine } = await rig(t);
  const before = api.seen.length;
  for (const bad of ["Desktop", "desk top", "../keys", "", "a".repeat(33), 7]) {
    await assert.rejects(client.apps.turnOn(machine.id, bad), TypeError);
  }
  await assert.rejects(client.apps.list(""), TypeError);
  assert.equal(api.seen.length, before);
});

test("an app is shown on the machine's screen, once it is on", async (t) => {
  const { api, client, machine } = await rig(t);
  await assert.rejects(client.apps.show(machine.id, "openclaw"), (e) => e instanceof ConflictError && /is off/.test(e.message));
  await client.apps.turnOn(machine.id, "openclaw");
  const shown = await client.apps.show(machine.id, "openclaw");
  const sent = api.requests("POST", "/apps/openclaw/show$").at(-1);
  assert.equal(sent.body.length, 0);
  assert.deepEqual([shown.name, shown.on, shown.link, shown.token], ["openclaw", true, undefined, undefined]);
  await assert.rejects(client.apps.show(machine.id, "Not An App"), TypeError);
});

test("a picture of a machine's desktop is asked for as it is said, and read back", async (t) => {
  const { api, client, machine } = await rig(t);
  const picture = await client.machines.screenshot(machine.id, { scale: 0.25, format: "jpeg", region: { x: 1, y: 2, w: 30, h: 40 } });
  const seen = api.seen.at(-1);
  assert.equal(seen.path, `/v1/machines/${machine.id}/screen/picture`);
  assert.deepEqual(Object.fromEntries(seen.query), { scale: "0.25", format: "jpeg", x: "1", y: "2", w: "30", h: "40" });
  assert.deepEqual([picture.width, picture.height, picture.scale, picture.format], [720, 450, 0.25, "jpeg"]);
  assert.equal(Buffer.from(pictureBytes(picture)).toString(), "the picture's file");
  assert.equal((await client.machines.screenshot(machine.id)).width, 1440);
  assert.deepEqual(Object.fromEntries(api.seen.at(-1).query), {});
});

test("each way to work a desktop says what it should", async (t) => {
  const { api, client, machine } = await rig(t);
  const done = await client.machines.useScreen(machine.id, {
    actions: [{ type: "click", x: 10, y: 20 }, { type: "wait", ms: 5 }],
    scale: 1,
    picture: true,
    settle_ms: 100,
  });
  assert.equal(done.done, 2);
  assert.deepEqual([done.picture.width, done.picture.height], [2880, 1800]);
  assert.deepEqual(api.screenActions.at(-1), {
    actions: [{ type: "click", x: 10, y: 20 }, { type: "wait", ms: 5 }],
    scale: 1,
    picture: true,
    settle_ms: 100,
  });
  assert.equal((await client.machines.click(machine.id, { x: 1, y: 2, button: "right", count: 2, scale: 0.5 })).done, 1);
  assert.deepEqual(api.screenActions.at(-1), { actions: [{ type: "click", x: 1, y: 2, button: "right", count: 2 }], scale: 0.5 });
  assert.equal((await client.machines.type(machine.id, "héllo")).picture, undefined);
  assert.deepEqual(api.screenActions.at(-1), { actions: [{ type: "type", text: "héllo" }] });
  await client.machines.keys(machine.id, ["ctrl", "s"]);
  assert.deepEqual(api.screenActions.at(-1), { actions: [{ type: "keys", keys: ["ctrl", "s"] }] });
  await client.machines.scroll(machine.id, { x: 5, y: 6, dy: -3 });
  assert.deepEqual(api.screenActions.at(-1), { actions: [{ type: "scroll", x: 5, y: 6, dy: -3 }] });
  await assert.rejects(client.machines.useScreen(machine.id, { actions: "wait" }), TypeError);
  await assert.rejects(client.machines.useScreen(machine.id, { actions: [] }), BadRequestError);
});

test("actions are never sent again once they may have reached the API", async (t) => {
  const { api, client, machine, sleeps } = await rig(t);
  // a click or a word must not happen twice: not even for a refusal that says to try again
  let sent = 0;
  for (const [status, code] of [[429, "rate_limited"], [503, "unavailable"], [504, "timeout"]]) {
    api.fault("POST", "/screen/actions$", { status, code, retryAfter: 1 });
    await assert.rejects(client.machines.type(machine.id, "pay"));
    sent += 1;
    assert.equal(api.requests("POST", "/screen/actions$").length, sent);
    assert.deepEqual(sleeps, []);
  }
  // a picture is only asked for, and is
  api.fault("GET", "/screen/picture$", { status: 429, code: "rate_limited", retryAfter: 1 });
  assert.equal((await client.machines.screenshot(machine.id)).width, 1440);
  assert.deepEqual(sleeps, [1000]);
});

test("a machine can be made with its desktop", async (t) => {
  const { api, client } = await setup(t);
  await client.machines.create({ desktop: true });
  assert.deepEqual(api.seen.at(-1).json(), { desktop: true });
});

test("the apps for new machines are listed, and the AI apps turned on and off for them", async (t) => {
  const { api, client } = await setup(t);
  const apps = await client.apps.listForNewMachines();
  assert.equal(api.seen.at(-1).path, "/v1/apps");
  const by = Object.fromEntries(apps.map((a) => [a.name, a]));
  assert.deepEqual([by.cloud.on, by.cloud.default, by.codex.on, by.codex.default], [true, true, false, false]);
  assert.match(by.codex.logo, /\/assets\/apps\/codex\.png$/);
  const on = await client.apps.turnOnForNewMachines("codex");
  assert.deepEqual([on.name, on.on], ["codex", true]);
  assert.equal(api.seen.at(-1).path, "/v1/apps/codex/on");
  assert.equal((await client.apps.listForNewMachines()).find((a) => a.name === "codex").on, true);
  const off = await client.apps.turnOffForNewMachines("codex");
  assert.equal(off.on, false);
  await assert.rejects(client.apps.turnOnForNewMachines("editor"), ConflictError);
  await assert.rejects(client.apps.turnOnForNewMachines("nosuch"), NotFoundError);
  await assert.rejects(client.apps.turnOnForNewMachines("Bad Name"), TypeError);
});

test("an AI app turned on is added to the machine first, and turned off it is taken out", async (t) => {
  const { client, machine, sleeps } = await rig(t);
  const on = await client.apps.turnOn(machine.id, "ollama");
  assert.deepEqual([on.added, on.on, on.bytes], [true, true, 412000000]);
  const off = await client.apps.turnOff(machine.id, "ollama");
  assert.deepEqual([off.added, off.on], [false, false]);
  assert.deepEqual(sleeps, []);
});

test("a key or a connected agent is let add and remove a machine's AI apps, listed, and its leave taken away", async (t) => {
  const { api, client, machine } = await rig(t);
  assert.deepEqual(await client.apps.listPermissions(machine.id), []);
  const key = await client.keys.create({ name: "builder", scopes: ["cloud:machines:exec"] });
  const given = await client.apps.givePermission(machine.id, key.id);
  const sent = api.requests("PUT", `/permissions/${key.id}$`).at(-1);
  assert.equal(sent.path, `/v1/machines/${machine.id}/permissions/${key.id}`);
  assert.deepEqual(sent.json(), { permission: "apps" });
  assert.deepEqual([given.object, given.holder.id, given.holder.kind, given.holder.name, given.permission], [
    "machine_permission", key.id, "key", "builder", "apps",
  ]);
  // given again: as it is
  assert.equal((await client.apps.givePermission(machine.id, key.id)).given_at, given.given_at);
  const agent = await client.apps.givePermission(machine.id, "ags_01jb2xk3n4p5q6r7s8t9v0w1x2");
  assert.deepEqual([agent.holder.kind, agent.holder.name], ["connected_agent", "Codex"]);
  assert.deepEqual((await client.apps.listPermissions(machine.id)).map((p) => p.holder.id), [key.id, agent.holder.id]);
  await client.apps.takePermission(machine.id, key.id);
  assert.equal(api.seen.at(-1).method, "DELETE");
  assert.deepEqual((await client.apps.listPermissions(machine.id)).map((p) => p.holder.id), [agent.holder.id]);
  await assert.rejects(client.apps.takePermission(machine.id, key.id), NotFoundError);
  await assert.rejects(client.apps.givePermission(machine.id, "key_nosuch"), NotFoundError);
  await assert.rejects(client.apps.givePermission(machine.id, ""), TypeError);
});

test("an agent's change of a machine's apps is listed, and undone once while it can be", async (t) => {
  const { api, client, machine, sleeps } = await rig(t);
  assert.deepEqual(await client.apps.listChanges(machine.id), []);
  await client.apps.turnOn(machine.id, "ollama");
  const change = {
    object: "app_change", id: "apc_01jb2xk3n4p5q6r7s8t9v0w1x2", machine: machine.id, app: "ollama", title: "Ollama", change: "added",
    agent: { name: "Codex", logo: null }, summary: "Codex added Ollama", can_undo: true, undo_until: "2026-10-24T09:30:00Z",
    undone_at: null, created_at: "2026-10-23T09:30:00Z",
  };
  api.appChanges.set(machine.id, [change]);
  const listed = await client.apps.listChanges(machine.id);
  assert.equal(api.seen.at(-1).path, `/v1/machines/${machine.id}/app-changes`);
  assert.deepEqual(listed.map((c) => [c.summary, c.can_undo]), [["Codex added Ollama", true]]);
  const undone = await client.apps.undoChange(machine.id, change.id);
  assert.equal(api.seen.at(-1).path, `/v1/machines/${machine.id}/app-changes/${change.id}/undo`);
  assert.deepEqual(api.seen.at(-1).json(), {});
  assert.deepEqual([undone.can_undo, typeof undone.undone_at], [false, "string"]);
  assert.equal((await client.apps.list(machine.id)).find((a) => a.name === "ollama").added, false);
  await assert.rejects(client.apps.undoChange(machine.id, change.id), ConflictError);
  await assert.rejects(client.apps.undoChange(machine.id, "apc_nosuch"), NotFoundError);
  assert.deepEqual(sleeps, []);
});
