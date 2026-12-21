// Nothing of a deployment is reserved: a service is paid by the hour as it runs (the owner, 2026-11-21). The library offers
// no way to reserve one, to read or change a plan, or to list renewals; a deployment's plan says its kind and its size; and
// what a deployment of each kind and size comes to is an hour and a month alone.

import assert from "node:assert/strict";
import { readdir, readFile } from "node:fs/promises";
import { test } from "node:test";

import { VERSION } from "../dist/index.js";
import { setup } from "./fake-api.mjs";

const SAID = /reserv|quarter|renew|discount|% off/i;

// The built types, as a person's editor reads them.
const builtTypes = () => readFile(new URL("../dist/types.d.ts", import.meta.url), "utf8");

// The fields the library declares an answer or a call has, by name, as its built types say them.
async function declared(name) {
  const found = new RegExp(`^export interface ${name} \\{$([\\s\\S]*?)^\\}$`, "m").exec(await builtTypes());
  assert.ok(found, `${name} is declared`);
  return [...found[1].matchAll(/^\s+(\w+)\??:/gm)].map((m) => m[1]);
}

test("deployments offer no way to reserve a plan or renew one", async (t) => {
  const { api, client } = await setup(t);
  for (const name of ["reserve", "plan", "changePlan", "renewals"]) {
    assert.equal(typeof client.deployments[name], "undefined", name);
  }
  const create = await declared("DeploymentCreateParams");
  for (const name of ["plan", "renews"]) {
    assert.ok(!create.includes(name), `create() takes ${name}`);
  }
  // and a deployment made sends no plan, as 0.1.5 sent none
  await client.deployments.create({ source: { url: "https://github.com/acme/shop" }, start: "x", port: 3000, cpus: 4 });
  assert.equal(api.requests("POST", "/v1/deployments$").at(-1).json().plan, undefined);
});

test("no type says a period, a renewal or a share off", async () => {
  const types = await builtTypes();
  for (const name of ["DeploymentPlan", "DeploymentPlanChangeParams", "DeployRenewal", "DeployRenewalItem", "DeployRenewalList", "DeployPlansState",
    "DeployPlanParams"]) {
    assert.equal(new RegExp(`^export (interface|type) ${name}\\b`, "m").test(types), false, name);
  }
  assert.deepEqual(await declared("DeployPlan"), ["kind", "size"]);
  assert.deepEqual(await declared("DeployPrice"), ["size", "vcpus", "memory_gb", "kind", "hour", "month", "available", "opens_later"]);
  assert.ok(!(await declared("SizeList")).includes("deploy_plans"));
  // a service added takes what create() takes but its project and how it runs
  assert.match(types, /^export interface DeployServiceCreateParams extends Omit<DeploymentCreateParams, "project" \| "runs_as"> \{$/m);
});

test("a deployment's price is an hour and a month", async (t) => {
  const { client } = await setup(t);
  const sizes = await client.sizes();
  const [small, std] = [sizes.deploy[0], sizes.deploy.find((p) => p.available)];
  assert.deepEqual([std.kind, std.size, std.hour, std.month, std.available, std.opens_later], ["standard", "standard-2x-512mb", 0.0058, 4.2, true, null]);
  assert.deepEqual([small.kind, small.size, small.hour, small.month, small.available, small.opens_later], ["standard", "standard-1x-256mb", 0.0029, 2.1, false, "Opens later"]);
  const ultra = sizes.deploy.find((p) => p.size === "ultra-2x-4gb");
  assert.deepEqual([ultra.kind, ultra.hour, ultra.month, ultra.available], ["ultra", 0.05, 36.5, true]);
  // (the stand-in answers as the API does now)
  for (const price of sizes.deploy) {
    assert.deepEqual(Object.keys(price).sort(), ["available", "hour", "kind", "memory_gb", "month", "opens_later", "size", "vcpus"]);
  }
  assert.equal("deploy_plans" in sizes, false);
});

test("the library says nothing of reserving", async () => {
  const files = [];
  for (const folder of ["../src/", "../src/resources/"]) {
    for (const name of (await readdir(new URL(folder, import.meta.url))).filter((n) => n.endsWith(".ts")).sort()) {
      files.push(new URL(folder + name, import.meta.url));
    }
  }
  files.push(new URL("../README.md", import.meta.url));
  for (const file of files) {
    (await readFile(file, "utf8")).split("\n").forEach((line, i) => {
      assert.equal(SAID.test(line), false, `${file.pathname.split("/").slice(-2).join("/")}:${i + 1}: ${line.trim()}`);
    });
  }
  // nor what this release will say it brings: the first part of the changelog, the next release's or, once the version is
  // raised to tag it, this one's - never a part of a release made before it
  const coming = (await readFile(new URL("../CHANGELOG.md", import.meta.url), "utf8")).split("\n## ")[1];
  const head = coming.split("\n", 1)[0];
  if (/^\d+(\.\d+)*$/.test(head)) {
    const [a, b] = [head, VERSION].map((v) => v.split(".").map(Number));
    const later = a.map((n, i) => n - (b[i] ?? 0)).find((d) => d !== 0) ?? a.length - b.length;
    assert.ok(later >= 0, "the first part is a release made");
  }
  for (const line of coming.split("\n")) {
    assert.equal(SAID.test(line), false, line.trim());
  }
});
