// The account's plan: read, its spending limit set, said in short by /v1/me, the credit and the limits - and not open
// until plans are.

import assert from "node:assert/strict";
import { test } from "node:test";

import { ConflictError, WheelmachineError } from "../dist/index.js";
import { setup } from "./fake-api.mjs";

const PRO = () => ({
  plan: "pro", name: "Pro", state: "active", currency: "GBP", price: 16,
  period: { start: "2026-11-21T10:00:00Z", end: "2026-12-21T10:00:00Z" },
  included: { amount: 16, used: 6.4, left: 9.6 }, credit_used: 1.5,
  extra: { used: 2, limit: 16, left: 14, limit_set: false }, pays_by_invoice: true, waits: null, over: null, reason: null,
  allows: { largest: { cpus: 8, memory_gb: 16 }, apps: null, custom_domains: true, previews: true, folders_gb: 100, logs_days: 7 },
  plans: [
    { id: "pro", name: "Pro", price: 16, included: 16, allows: { largest: { cpus: 8, memory_gb: 16 }, apps: null, custom_domains: true, previews: true, folders_gb: 100, logs_days: 7 } },
    { id: "team", name: "Team", price: 79.2, included: 79.2, allows: { largest: { cpus: 8, memory_gb: 16 }, apps: null, custom_domains: true, previews: true, folders_gb: 500, logs_days: 30 } },
  ],
});

test("until plans are open the answer is not_open, and nothing names a plan", async (t) => {
  const { client } = await setup(t);
  await assert.rejects(client.billing.plan(), (err) => err instanceof WheelmachineError && err.status === 501 && err.code === "not_open" &&
    err.detail === "Plans are not open yet");
  await assert.rejects(client.billing.setPlanLimit(10), (err) => err.code === "not_open");
  assert.equal((await client.me()).plan, undefined);
  assert.equal((await client.credit.get()).plan, undefined);
  assert.equal((await client.limits()).plan, undefined);
});

test("the plan, its period and what it has drawn", async (t) => {
  const { api, client } = await setup(t);
  api.plan = PRO();
  const plan = await client.billing.plan();
  assert.deepEqual([plan.object, plan.account, plan.plan, plan.name, plan.state, plan.currency, plan.price],
    ["billing_plan", "acct_test", "pro", "Pro", "active", "GBP", 16]);
  assert.deepEqual(plan.period, { start: "2026-11-21T10:00:00Z", end: "2026-12-21T10:00:00Z" });
  assert.deepEqual([plan.included, plan.credit_used, plan.extra], [{ amount: 16, used: 6.4, left: 9.6 }, 1.5, { used: 2, limit: 16, left: 14, limit_set: false }]);
  assert.deepEqual([plan.pays_by_invoice, plan.waits, plan.over, plan.reason], [true, null, null, null]);
  assert.deepEqual(plan.plans.map((p) => [p.id, p.price, p.included]), [["pro", 16, 16], ["team", 79.2, 79.2]]);
  // what it allows, and what each plan offered does
  assert.deepEqual(plan.allows, { largest: { cpus: 8, memory_gb: 16 }, apps: null, custom_domains: true, previews: true, folders_gb: 100, logs_days: 7 });
  assert.deepEqual(plan.plans.map((p) => [p.id, p.allows.folders_gb, p.allows.logs_days]), [["pro", 100, 7], ["team", 500, 30]]);
  assert.deepEqual([api.seen.at(-1).method, api.seen.at(-1).path], ["GET", "/v1/billing/plan"]);
  // in short, wherever an answer says it
  const brief = { id: "pro", name: "Pro", state: "active", period_end: "2026-12-21T10:00:00Z", included_left: 9.6, extra_used: 2, extra_limit: 16 };
  assert.deepEqual((await client.me()).plan, brief);
  assert.deepEqual((await client.credit.get()).plan, brief);
  assert.deepEqual((await client.limits()).plan, brief);
});

test("the spending limit is set and taken away", async (t) => {
  const { api, client } = await setup(t);
  api.plan = PRO();
  const set = await client.billing.setPlanLimit(40);
  assert.deepEqual(set.extra, { used: 2, limit: 40, left: 38, limit_set: true });
  assert.deepEqual([api.seen.at(-1).method, api.seen.at(-1).path, api.seen.at(-1).json()], ["PUT", "/v1/billing/plan/limit", { limit: 40 }]);
  assert.equal((await client.billing.setPlanLimit(0)).extra.limit, 0);
  const own = await client.billing.setPlanLimit(null);
  assert.deepEqual([own.extra.limit, own.extra.limit_set], [16, false]);
  assert.deepEqual(api.seen.at(-1).json(), { limit: null });
});

test("a trial that waits, one that is over, and an account with no plan", async (t) => {
  const { api, client } = await setup(t);
  api.plan = { plan: "trial", name: "Free trial", state: "waiting", currency: "USD", price: 0, period: null, included: { amount: 0, used: 0, left: 0 },
    credit_used: 0, extra: { used: 0, limit: 0, left: 0, limit_set: false }, pays_by_invoice: false,
    waits: { needs: "github", github_min_days: 30, too_new_until: "2026-12-01T00:00:00Z" }, over: null,
    reason: "Your free trial starts when you link a GitHub account. Or choose a plan.", plans: [] };
  let plan = await client.billing.plan();
  assert.deepEqual([plan.state, plan.period, plan.waits], ["waiting", null, { needs: "github", github_min_days: 30, too_new_until: "2026-12-01T00:00:00Z" }]);
  await assert.rejects(client.billing.setPlanLimit(10), (err) => err instanceof ConflictError);
  api.plan = { ...api.plan, state: "over", waits: null, over: { at: "2026-12-21T10:01:00Z", why: "days", kept_until: "2027-01-20T10:01:00Z" },
    reason: "Choose a plan to keep going. Your machines, apps and databases are kept for 30 days." };
  plan = await client.billing.plan();
  assert.deepEqual([plan.state, plan.over.why, plan.over.kept_until], ["over", "days", "2027-01-20T10:01:00Z"]);
  api.plan = { plan: null, name: null, state: null, currency: "USD", price: null, period: null, included: null, credit_used: null, extra: null,
    pays_by_invoice: false, waits: null, over: null, reason: null, plans: [] };
  plan = await client.billing.plan();
  assert.deepEqual([plan.plan, plan.state, plan.included, plan.extra], [null, null, null, null]);
  assert.equal((await client.me()).plan, null);
});

test("an organisation's plan says its people and what it waits for", async (t) => {
  const { api, client } = await setup(t);
  api.plan = { plan: "team", name: "Team", state: "waiting", currency: "USD", price: 99, period: null, included: { amount: 99, used: 0, left: 0 },
    credit_used: 0, extra: { used: 0, limit: 99, left: 99, limit_set: false }, pays_by_invoice: false,
    waits: { needs: "payment", github_min_days: null, too_new_until: null }, over: null,
    reason: "This organisation's plan starts once its first month is paid.", people: { included: 10, members: 12, extra: 2, each: 10 }, plans: [] };
  const plan = await client.billing.plan();
  assert.deepEqual([plan.waits, plan.people], [{ needs: "payment", github_min_days: null, too_new_until: null }, { included: 10, members: 12, extra: 2, each: 10 }]);
});

test("a plan paid for through Paddle says how it stands, and one over for its cancel says why", async (t) => {
  const { api, client } = await setup(t);
  api.plan = { ...PRO(), billing: { by: "paddle", status: "past_due", cancels_at: "2026-12-21T10:00:00Z", changes_to: null } };
  let plan = await client.billing.plan();
  assert.deepEqual(plan.billing, { by: "paddle", status: "past_due", cancels_at: "2026-12-21T10:00:00Z", changes_to: null });
  api.plan = { ...PRO(), state: "over", billing: null, over: { at: "2026-12-21T10:00:00Z", why: "cancelled", kept_until: "2027-01-20T10:00:00Z" } };
  plan = await client.billing.plan();
  assert.deepEqual([plan.billing, plan.over.why], [null, "cancelled"]);
});

test("an account that pays by invoice reads its bills, the newest first", async (t) => {
  const { api, client } = await setup(t);
  await assert.rejects(client.billing.invoices(), (err) => err.code === "not_open");
  api.plan = { ...PRO(), plan: "team", name: "Team", currency: "EUR" };
  assert.deepEqual(await client.billing.invoices(), []);
  const bill = {
    id: "bill_2", plan: "team", currency: "EUR", period: { start: "2026-11-21T10:00:00Z", end: "2026-12-06T10:00:00Z" },
    lines: [{ what: "plan", quantity: 1, amount: 44.55 }, { what: "people", quantity: 2, amount: 9 }, { what: "extra", quantity: 1, amount: 7.5 }],
    total: 61.05, status: "open", made_at: "2026-12-06T10:01:00Z", due_at: "2027-01-05T10:01:00Z", url: null,
  };
  api.invoices = [bill];
  assert.deepEqual(await client.billing.invoices(), [{ ...bill, object: "invoice" }]);
});
