/**
 * `client.billing`: the account's plan - a month's price that includes the same in usage, spent on anything. Running
 * time is drawn from the plan's included usage first, then from the account's credit (`client.credit`), then as extra
 * usage up to the spending limit; at the limit nothing new starts, and what runs is paused and kept. In an organisation
 * the plan is the organisation's: read by its owners, admins and billing (PermissionDeniedError for anyone else, and
 * for a key limited to some projects).
 *
 * Not open yet: until it is, each call's error has the `code` `not_open`.
 */

import { type Core, withResponse } from "../core.js";
import type { Plan, PlanInvoice, RequestOptions, WithResponse } from "../types.js";

export class Billing {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /**
   * The plan: which it is and where it is at, its period, the usage it includes with what is used and left, what it has
   * drawn from the credit, and its extra usage against its spending limit. `plan` is null for an account with no plan,
   * which runs on its credit.
   */
  async plan(options: RequestOptions = {}): Promise<Plan> {
    const { data } = await this.#core.json<Plan>({ method: "GET", path: "/v1/billing/plan", options });
    return data as Plan;
  }

  /**
   * The spending limit, set: the most extra usage a period of the plan may come to, in the account's currency - 0 for
   * never, null for the plan's own again, its price. In your own account, you set it; in an organisation, its owners,
   * and billing signed in to the dashboard. A free trial never bills extra usage and has none to set (ConflictError).
   * The plan, as it is then.
   */
  async setPlanLimit(limit: number | null, options: RequestOptions = {}): Promise<WithResponse<Plan>> {
    const { data, info } = await this.#core.json<Plan>({ method: "PUT", path: "/v1/billing/plan/limit", json: { limit }, options });
    return withResponse(data ?? ({} as Plan), info);
  }

  /**
   * The bills of an account that pays for its plan by invoice, the newest first - none for one that does not. Each
   * period is billed once as it ends: the plan's month, an organisation's people beyond its plan, and the period's
   * extra usage, due 30 days on.
   */
  async invoices(options: RequestOptions = {}): Promise<PlanInvoice[]> {
    const { data } = await this.#core.json<{ data: PlanInvoice[] }>({ method: "GET", path: "/v1/billing/invoices", options });
    return data?.data ?? [];
  }
}
