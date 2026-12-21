// The price list of 2026-11-20, as the library says it: the kinds Standard and Ultra (`standard`, `ultra`), each size by its ID
// (`ultra-2x-4gb`, `standard-2x-512mb`), a machine's sizes and a deployment's each with whether it can be made now and why not - each
// with its CPU as a multiple, and a memory that may be under a GB - and a deployment's plan by the same names.

import assert from "node:assert/strict";
import { readdir, readFile } from "node:fs/promises";
import { test } from "node:test";

import { BadRequestError } from "../dist/index.js";
import { setup } from "./fake-api.mjs";

// The built types, as a person's editor reads them.
const builtTypes = () => readFile(new URL("../dist/types.d.ts", import.meta.url), "utf8");

// An interface of the built types: its fields, each with the type it is declared as.
async function declared(name) {
  const found = new RegExp(`^export interface ${name} \\{$([\\s\\S]*?)^\\}$`, "m").exec(await builtTypes());
  assert.ok(found, `${name} is declared`);
  return Object.fromEntries([...found[1].matchAll(/^\s+(\w+)\??: ([^;]+);$/gm)].map((m) => [m[1], m[2]]));
}

test("the types say the new kinds, and what a size that opens later says", async () => {
  const machine = await declared("MachineSize");
  assert.deepEqual(Object.keys(machine), ["cpus", "memory_gb", "size", "kind", "currency", "price_per_hour", "price_per_hour_usd", "price_per_month",
    "price_per_month_usd", "available", "opens_later"]);
  assert.deepEqual([machine.cpus, machine.kind, machine.available, machine.opens_later], ["number | null", '"standard" | "ultra"', "boolean", "string | null"]);
  const price = await declared("DeployPrice");
  assert.deepEqual(Object.keys(price), ["size", "vcpus", "memory_gb", "kind", "hour", "month", "available", "opens_later"]);
  assert.deepEqual([price.vcpus, price.kind], ["number | null", '"standard" | "ultra"']);
  assert.equal((await declared("DeployPlan")).kind, '"standard" | "ultra"');
});

test("the sizes are answered by their new names, each saying whether it can be made", async (t) => {
  const { client } = await setup(t);
  const sizes = await client.sizes();
  assert.deepEqual(sizes.data.filter((s) => s.available).map((s) => [s.size, s.kind, s.cpus, s.memory_gb, s.price_per_hour, s.price_per_month]),
    [["ultra-2x-4gb", "ultra", 2, 4, 0.05, 36.5], ["ultra-4x-8gb", "ultra", 4, 8, 0.1, 73], ["ultra-8x-16gb", "ultra", 8, 16, 0.2, 146]]);
  assert.deepEqual(sizes.data.filter((s) => !s.available).map((s) => [s.size, s.kind, s.cpus, s.opens_later]),
    [["ultra-1x-2gb", "ultra", 1, "Ultra CPU 1X · 2 GB opens later."], ["standard-8x-2gb", "standard", 8, "Standard opens later."],
      ["standard-8x-4gb", "standard", 8, "Standard opens later."]]);
  // (Standard has its CPU multiple too, and a memory under a GB is said as it is: 512 MB is 0.5)
  assert.deepEqual(sizes.deploy.filter((p) => p.available).map((p) => [p.size, p.kind, p.vcpus, p.memory_gb, p.hour, p.month]), [
    ["standard-2x-512mb", "standard", 2, 0.5, 0.0058, 4.2], ["standard-4x-1gb", "standard", 4, 1, 0.0115, 8.4],
    ["standard-6x-1.5gb", "standard", 6, 1.5, 0.0173, 12.6], ["standard-8x-2gb", "standard", 8, 2, 0.023, 16.8],
    ["ultra-1x-2gb", "ultra", 1, 2, 0.025, 18.25], ["ultra-2x-4gb", "ultra", 2, 4, 0.05, 36.5], ["ultra-4x-8gb", "ultra", 4, 8, 0.1, 73],
    ["ultra-6x-12gb", "ultra", 6, 12, 0.15, 109.5], ["ultra-8x-16gb", "ultra", 8, 16, 0.2, 146]]);
  assert.deepEqual(sizes.deploy.filter((p) => !p.available).map((p) => [p.size, p.vcpus, p.memory_gb, p.hour, p.month, p.opens_later]),
    [["standard-1x-256mb", 1, 0.25, 0.0029, 2.1, "Opens later"]]);
  for (const size of sizes.data) {
    assert.deepEqual(Object.keys(size).sort(), ["available", "cpus", "currency", "kind", "memory_gb", "opens_later", "price_per_hour", "price_per_hour_usd",
      "price_per_month", "price_per_month_usd", "size"]);
  }
});

test("a deployment's plan is said by the new names", async (t) => {
  const { client } = await setup(t);
  const made = await client.deployments.create({ source: { url: "https://github.com/acme/shop" }, start: "x", port: 3000, cpus: 4 });
  assert.deepEqual(made.plan, { kind: "ultra", size: "ultra-4x-8gb" });
  const plain = await client.deployments.create({ source: { url: "https://github.com/acme/blog" }, start: "x", port: 3000 });
  assert.deepEqual(plain.plan, { kind: "standard", size: "standard-2x-512mb" });
});

test("a deployment that names no size is made at the size that fits it", async (t) => {
  const { client, api } = await setup(t);
  // detect says it, as the API does, and so does each template - each service of one of several its own
  const guess = await client.deployments.detect({ source: { url: "https://github.com/acme/site" } });
  assert.deepEqual([guess.build, guess.size], ["npm ci", "standard-2x-512mb"]);
  const templates = Object.fromEntries((await client.deployments.templates()).map((tpl) => [tpl.id, tpl]));
  assert.deepEqual([templates.nextjs.size, templates["next-go-api"].size, templates["next-go-api"].services.map((s) => s.size), templates.mysql.size],
    ["standard-4x-1gb", null, ["standard-4x-1gb", "standard-4x-1gb"], null]);
  // with none of size, cpus and type, nothing of its size is sent: the API makes it at the one that fits what it is
  for (const [asked, size] of [
    [{ template: "nextjs" }, "standard-4x-1gb"],
    [{ source: { url: "https://github.com/acme/api" }, build: "go build -o app .", start: "./app", port: 8080 }, "standard-4x-1gb"],
    [{ source: { url: "https://github.com/acme/web" }, build: "npm ci && npm run build", start: "npm start", port: 3000 }, "standard-4x-1gb"],
    [{ source: { url: "https://github.com/acme/site" }, build: "npm ci", start: "npm start", port: 3000 }, "standard-2x-512mb"],
    [{ source: { image: "mysql:8.4" } }, "ultra-2x-4gb"],
    [{ source: { image: "valkey/valkey:8.1" } }, "standard-2x-512mb"],
  ]) {
    const made = await client.deployments.create(asked);
    const sent = api.requests("POST", "/v1/deployments$").at(-1).json();
    assert.deepEqual(["plan" in sent, "cpus" in sent, made.plan?.size], [false, false, size], JSON.stringify(asked));
  }
});

test("detect says the size an image starts at", async (t) => {
  // of an image by its name alone, the size create() makes it at where it names none, as the API says it - MySQL's at Ultra
  // CPU 2X · 4 GB, which its first start needs, another at Standard CPU 2X · 512 MB - with nothing read of it
  assert.equal((await declared("DeployDetectParams")).image, "string");
  const { client, api } = await setup(t);
  for (const [image, size] of [["mysql:8.4", "ultra-2x-4gb"], ["valkey/valkey:8.1", "standard-2x-512mb"]]) {
    const guess = await client.deployments.detect({ image });
    assert.deepEqual(api.requests("POST", "/detect$").at(-1).json(), { image });
    assert.deepEqual([guess.size, guess.runtime, guess.framework, guess.build, guess.start, guess.port, guess.dockerfile],
      [size, "docker", null, "", "", 0, null]);
    const made = await client.deployments.create({ source: { image } });
    assert.equal(made.plan?.size, size);
  }
  // asked alone: beside anything else it is refused, in the API's words
  await assert.rejects(client.deployments.detect({ image: "mysql:8.4", branch: "main" }),
    (err) => err instanceof BadRequestError && err.detail === 'give an image alone: {"image": "mysql:8.4"}');
});

test("a deployment says what it comes to", async (t) => {
  // its size, the instances it is priced for, its currency, an hour of them and a month left on all month, and a line saying both
  assert.deepEqual(Object.keys(await declared("DeployEstimate")), ["size", "instances", "currency", "hour", "month", "words"]);
  assert.equal((await declared("Deployment")).estimate, "DeployEstimate | null");
  // as the stand-in answers it, as the API does: a deployment made at a size, and a service added at one, each saying its own
  const { client } = await setup(t);
  const made = await client.deployments.create({ source: { url: "https://github.com/acme/shop" }, start: "x", port: 3000, size: "ultra-2x-4gb" });
  assert.deepEqual(made.estimate, { size: "ultra-2x-4gb", instances: 1, currency: "USD", hour: 0.05, month: 36.5,
    words: "About $36.50 if left on all month: $0.05 an hour, charged by the second while it runs." });
  const added = await client.deployments.addService(made.deploy_project, { source: { url: "https://github.com/acme/api" }, name: "api", start: "./api",
    port: 8080, size: "standard-2x-512mb" });
  assert.deepEqual(added.estimate, { size: "standard-2x-512mb", instances: 1, currency: "USD", hour: 0.0058, month: 4.2,
    words: "About $4.20 if left on all month: $0.0058 an hour, charged by the second while it runs." });
});

test("a deployment and a service are made at a size by its ID", async (t) => {
  const { client, api } = await setup(t);
  const url = "https://github.com/acme/shop";
  // by its ID, sent as the API takes it - its plan's size, and no cpus - and made at it
  const made = await client.deployments.create({ source: { url }, start: "x", port: 3000, size: "standard-2x-512mb" });
  const sent = api.requests("POST", "/v1/deployments$").at(-1).json();
  assert.deepEqual([sent.plan, "cpus" in sent, "size" in sent], [{ size: "standard-2x-512mb" }, false, false]);
  assert.deepEqual(made.plan, { kind: "standard", size: "standard-2x-512mb" });
  // Ultra CPU 1X and 6X by cpus, as the API takes them now, with no plan sent
  for (const [cpus, size] of [[1, "ultra-1x-2gb"], [6, "ultra-6x-12gb"]]) {
    const d = await client.deployments.create({ source: { url }, start: "x", port: 3000, cpus });
    assert.equal(api.requests("POST", "/v1/deployments$").at(-1).json().plan, undefined);
    assert.equal(d.plan?.size, size);
  }
  // a service, as create() takes its size
  const p = made.deploy_project;
  const added = await client.deployments.addService(p, { source: { url: "https://github.com/acme/api" }, name: "api", start: "./api", port: 8080, size: "standard-4x-1gb" });
  const asked = api.requests("POST", "/v1/deploy/projects/[^/]+/services$").at(-1).json();
  assert.deepEqual([asked.plan, "cpus" in asked], [{ size: "standard-4x-1gb" }, false]);
  assert.deepEqual(added.plan, { kind: "standard", size: "standard-4x-1gb" });
  // a size said twice - with cpus or type - or not as an ID is refused before anything is sent
  const before = api.seen.length;
  for (const twice of [{ cpus: 2 }, { type: "big" }]) {
    await assert.rejects(client.deployments.create({ source: { url }, start: "x", port: 3000, size: "ultra-2x-4gb", ...twice }),
      (e) => e instanceof TypeError && e.message === "say its size once: size, cpus or type");
    await assert.rejects(client.deployments.addService(p, { source: { url }, start: "x", port: 1, size: "ultra-2x-4gb", ...twice }),
      (e) => e instanceof TypeError && e.message === "say its size once: size, cpus or type");
  }
  for (const bad of ["", 2]) {
    await assert.rejects(client.deployments.create({ source: { url }, start: "x", port: 3000, size: bad }), TypeError);
  }
  assert.equal(api.seen.length, before);
  // one that opens later, refused in the API's words, which name the sizes open now
  await assert.rejects(client.deployments.create({ source: { url }, start: "x", port: 3000, size: "standard-1x-256mb" }), (e) =>
    e instanceof BadRequestError && e.detail === "Standard CPU 1X · 256 MB opens later. Choose standard-2x-512mb, standard-4x-1gb, standard-6x-1.5gb, " +
      "standard-8x-2gb, ultra-1x-2gb, ultra-2x-4gb, ultra-4x-8gb, ultra-6x-12gb or ultra-8x-16gb.");
});

test("the types take a deployment's size by its ID, and Ultra's CPU 1X and 6X", async () => {
  const params = await declared("DeploymentCreateParams");
  assert.deepEqual([params.cpus, params.size], ["1 | 2 | 4 | 6 | 8", "DeploySizeID"]);
  const ids = (await builtTypes()).match(/export type DeploySizeID =([^;]+);/)?.[1].match(/"[^"]+"/g)?.map((s) => JSON.parse(s));
  assert.deepEqual(ids, ["standard-1x-256mb", "standard-2x-512mb", "standard-4x-1gb", "standard-6x-1.5gb", "standard-8x-2gb",
    "ultra-1x-2gb", "ultra-2x-4gb", "ultra-4x-8gb", "ultra-6x-12gb", "ultra-8x-16gb"]);
});

test("the library names no kind or size of before", async () => {
  const said = [];
  for (const folder of ["../src/", "../src/resources/"]) {
    for (const name of (await readdir(new URL(folder, import.meta.url))).filter((n) => n.endsWith(".ts")).sort()) {
      const lines = (await readFile(new URL(folder + name, import.meta.url), "utf8")).split("\n");
      lines.forEach((line, i) => {
        if (/"full" \| "shared"|(?<![-\w])[0-9]+c[0-9]+g\b|\bFull\b.*\bShared\b/.test(line)) said.push(`${name}:${i + 1}: ${line.trim()}`);
      });
    }
  }
  assert.deepEqual(said, []);
});
