/**
 * `client.notices`: the notices for your account - the one the key acts in - each with what to do. Yours are those about
 * what you hold there and, to its owners, admins and billing, all of the account's; in your own account, all of them.
 */

import { type Core, withResponse } from "../core.js";
import { PageIterator } from "../pagination.js";
import type { Notice, NoticeListParams, Page, RequestOptions, WithResponse } from "../types.js";
import { id } from "./shared.js";

export class Notices {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /**
   * The newest first, page after page as it is iterated. `unread: true` gives those you have not read alone; `limit` is
   * how many come in each page (1 to 200).
   */
  list(params: NoticeListParams = {}, options: RequestOptions = {}): PageIterator<Notice> {
    const base: Array<[string, string]> = [];
    if (params.unread) base.push(["unread", "true"]);
    if (params.limit !== undefined) base.push(["limit", String(params.limit)]);
    return new PageIterator<Notice>(async (after) => {
      const query: Array<[string, string]> = after === null ? base : [...base, ["after", after]];
      const { data } = await this.#core.json<Page<Notice>>({ method: "GET", path: "/v1/notices", query, options });
      return { items: data?.data ?? [], next: data?.next || null };
    });
  }

  /**
   * Marks one of your notices read, for you alone - another person it is for still sees it unread - and gives it back
   * with `read_at` set: the time you first did, kept however often it is marked again. One that is not yours is not
   * found (NotFoundError), whether it is there or not.
   */
  async read(noticeId: string, options: RequestOptions = {}): Promise<WithResponse<Notice>> {
    const { data, info } = await this.#core.json<Notice>({
      method: "POST",
      path: `/v1/notices/${id(noticeId, "noticeId")}/read`,
      repeatable: true,
      options,
    });
    return withResponse(data ?? ({} as Notice), info);
  }
}
