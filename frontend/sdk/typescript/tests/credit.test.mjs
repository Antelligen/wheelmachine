// The credit: what is left, its entries a page at a time, /v1/me saying what is left, and buying credit.

import assert from "node:assert/strict";
import { test } from "node:test";

import { setup } from "./fake-api.mjs";

function entry(n, extra = {}) {
  return { id: "ce_" + String(n).repeat(26).slice(0, 26), object: "credit_entry", kind: "staff_credit", amount_usd: n, reason: `credit ${n}`,
    machine: null, machine_name: null, deployment: null, deployment_name: null, at: "2026-11-02T09:30:00Z", updated_at: "2026-11-02T09:30:00Z", ...extra };
}

test("the credit and its latest entries", async (t) => {
  const { api, client } = await setup(t);
  api.creditUSD = 4.8688;
  api.creditEntries.unshift(entry(1, { kind: "machine_time", amount_usd: -0.1312, reason: "Running time", machine: "m_" + "1".repeat(26),
    machine_name: "trainer" }));
  const credit = await client.credit.get({ limit: 1 });
  assert.deepEqual([credit.account, credit.balance_usd, credit.empty, credit.buy.open, credit.next], ["acct_test", 4.8688, false, false, "1"]);
  assert.deepEqual([credit.data.length, credit.data[0].kind, credit.data[0].machine_name], [1, "machine_time", "trainer"]);
  assert.equal(api.seen.at(-1).query.get("limit"), "1");
  assert.equal((await client.me()).standing.credit_usd, 4.8688);
});

test("a deployment's running time is an entry that names it", async (t) => {
  const { api, client } = await setup(t);
  api.creditEntries.unshift(entry(1, { kind: "machine_time", amount_usd: -0.02, reason: "Running time", deployment: "dep_" + "1".repeat(26),
    deployment_name: "shop" }));
  const credit = await client.credit.get();
  assert.deepEqual(credit.data.map((e) => [e.kind, e.machine, e.machine_name, e.deployment, e.deployment_name]),
    [["machine_time", null, null, "dep_" + "1".repeat(26), "shop"], ["welcome", null, null, null, null]]);
});

test("every entry, page after page", async (t) => {
  const { api, client } = await setup(t);
  for (const n of [1, 2, 3]) api.creditEntries.unshift(entry(n));
  const reasons = [];
  for await (const e of client.credit.entries({ limit: 2 })) reasons.push(e.reason);
  assert.deepEqual(reasons, ["credit 3", "credit 2", "credit 1", "Free credit to start with"]);
  assert.deepEqual(api.seen.filter((s) => s.path === "/v1/credit").map((s) => s.query.get("after")), [null, "2"]);
});

test("credit run out says so", async (t) => {
  const { api, client } = await setup(t);
  api.creditUSD = -0.04;
  const credit = await client.credit.get();
  assert.deepEqual([credit.empty, credit.balance_usd], [true, -0.04]);
});

test("credit is bought in Paddle's checkout", async (t) => {
  const { api, client } = await setup(t);
  await assert.rejects(client.credit.buy(25), (err) => err.code === "not_open");
  assert.deepEqual((await client.credit.get()).buy, { open: false, amounts: [], amounts_usd: [], paddle: null, other: null });
  api.buyOpen = true;
  const credit = await client.credit.get();
  assert.deepEqual([credit.buy.open, credit.buy.amounts_usd, credit.buy.paddle?.environment], [true, [10, 25, 50, 100], "sandbox"]);
  const purchase = await client.credit.buy(25);
  assert.deepEqual([purchase.object, purchase.amount_usd, purchase.account, purchase.checkout.provider, purchase.checkout.environment],
    ["credit_purchase", 25, "acct_test", "paddle", "sandbox"]);
  assert.equal(purchase.checkout.url, "https://app.wheelmachine.ai/billing?purchase=" + purchase.id);
  const sent = api.seen.at(-1);
  assert.deepEqual([sent.method, sent.path], ["POST", "/v1/credit/purchases"]);
  assert.ok(sent.headers["idempotency-key"], "a purchase is a create: it carries an Idempotency-Key");
  await assert.rejects(client.credit.buy(30), (err) => err.code === "invalid_request");
});

test("any whole amount is bought where the other amount is offered", async (t) => {
  const { api, client } = await setup(t);
  api.buyOpen = true;
  assert.equal((await client.credit.get()).buy.other, null);
  const pack = await client.credit.buy(25);
  assert.deepEqual([pack.checkout.quantity, pack.checkout.other], [1, null]);
  await assert.rejects(client.credit.buy(1234), (err) => err.code === "invalid_request" && err.detail === "amount is 10, 25, 50 or 100");
  api.buyOther = { price_id: "pri_" + "o".repeat(26), min: 10, max: 25000 };
  assert.deepEqual((await client.credit.get()).buy.other, { price_id: "pri_" + "o".repeat(26), min: 10, max: 25000 });
  const purchase = await client.credit.buy(1234);
  assert.deepEqual([purchase.amount, purchase.checkout.price_id, purchase.checkout.quantity, purchase.checkout.other?.max],
    [1234, "pri_" + "o".repeat(26), 1234, 25000]);
  assert.deepEqual(api.seen.at(-1).json(), { amount: 1234 });
  await assert.rejects(client.credit.buy(25001), (err) => err.detail === "amount is a whole number from 10 to 25000");
  // a new account's: up to 1,000 for now, rising to 25,000 at its day
  api.buyOther = { price_id: "pri_" + "o".repeat(26), min: 10, max: 1000, raise: { max: 25000, at: "2026-11-28T09:30:00Z", after_days: 14 } };
  assert.deepEqual((await client.credit.get()).buy.other?.raise, { max: 25000, at: "2026-11-28T09:30:00Z", after_days: 14 });
  await assert.rejects(client.credit.buy(1001), (err) => err.detail === "amount is a whole number from 10 to 1000");
});

test("an account counted in pounds: its credit, a purchase and its limit in pounds, and its currency changed until it is fixed", async (t) => {
  const { api, client } = await setup(t);
  api.buyOpen = true;
  let credit = await client.credit.get();
  assert.deepEqual([credit.currency, credit.currency_fixed, credit.balance, credit.buy.amounts], ["USD", false, 5, [10, 25, 50, 100]]);
  credit = await client.credit.setCurrency("GBP");
  assert.deepEqual([credit.currency, credit.balance, credit.balance_usd], ["GBP", 5, 6.25]);
  assert.deepEqual([api.seen.at(-1).method, api.seen.at(-1).path, api.seen.at(-1).json()], ["PUT", "/v1/credit/currency", { currency: "GBP" }]);
  const purchase = await client.credit.buy(25);
  assert.deepEqual([purchase.currency, purchase.amount, purchase.amount_usd, purchase.checkout.currency, purchase.checkout.prices[1].amount],
    ["GBP", 25, 31.25, "GBP", 25]);
  assert.deepEqual(api.seen.at(-1).json(), { amount: 25 });
  const set = await client.setMonthLimit(160);
  assert.deepEqual([set.currency, set.account.month_cap, set.account.month_cap_usd, set.yours[0].limit], ["GBP", 160, 200, 160]);
  const me = await client.me();
  assert.deepEqual([me.standing.currency, me.standing.credit, me.standing.credit_usd], ["GBP", 5, 6.25]);
  api.currencyFixed = true;
  await assert.rejects(client.credit.setCurrency("EUR"), (err) => err.status === 409 && err.code === "conflict");
});
