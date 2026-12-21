/**
 * `client.codeMode`: Code Mode. One short program, written against this library's typed calls, runs beside the API in a
 * sandbox of its own, and only what it returns comes back - so ten sandboxes made, a command run in each and the
 * results gathered take one call, not thirty.
 */

import { type Core, withResponse } from "../core.js";
import type { Page, RequestOptions, WithResponse } from "../types.js";
import type { CodeRun, CodeRunParams, CodeSearchResult } from "../types_work.js";
import { id } from "./shared.js";

export class CodeMode {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /**
   * Runs a program: `code` is the body of an async function that is given `wm`, a client signed in as you with machines,
   * sandboxes, jobs, files and CI/CD, and what it `return`s comes back as `result`. TypeScript runs as written, with no
   * type check. Still going after `wait_s` (120, at most 600), it answers with `state` "running": follow it with `get`.
   * Limits per run: the code 256 KB, 32 calls at once, 2,000 calls, 100 sandboxes made, an answer of 1 MB; `timeout_s`
   * (300, at most 3600) ends it.
   */
  async run(params: CodeRunParams, options: RequestOptions = {}): Promise<WithResponse<CodeRun>> {
    if (typeof params?.code !== "string" || params.code === "") throw new TypeError("code is the program's text");
    const wait = Math.min(Math.max(params.wait_s ?? 120, 0), 600);
    const { data, info } = await this.#core.json<CodeRun>({
      method: "POST",
      path: "/v1/code/runs",
      json: { code: params.code, timeout_s: params.timeout_s, wait_s: wait },
      once: true,
      timeout: this.#core.held(wait),
      options,
    });
    return withResponse(data ?? ({} as CodeRun), info);
  }

  /** A run, waiting up to `wait_s` seconds (0 to 600) for it to end first. */
  async get(runId: string, params: { wait_s?: number } = {}, options: RequestOptions = {}): Promise<WithResponse<CodeRun>> {
    const wait = Math.min(Math.max(params.wait_s ?? 0, 0), 600);
    const { data, info } = await this.#core.json<CodeRun>({
      method: "GET",
      path: `/v1/code/runs/${id(runId, "runId")}`,
      query: wait > 0 ? [["wait_s", String(wait)]] : [],
      timeout: this.#core.held(wait),
      options,
    });
    return withResponse(data ?? ({} as CodeRun), info);
  }

  /** Your key's runs, the newest first. */
  async runs(options: RequestOptions = {}): Promise<CodeRun[]> {
    const { data } = await this.#core.json<Page<CodeRun>>({ method: "GET", path: "/v1/code/runs", options });
    return data?.data ?? [];
  }

  /** Stops a run. One that has ended is answered as it is. */
  async stop(runId: string, options: RequestOptions = {}): Promise<WithResponse<CodeRun>> {
    const { data, info } = await this.#core.json<CodeRun>({ method: "POST", path: `/v1/code/runs/${id(runId, "runId")}/stop`, repeatable: true, options });
    return withResponse(data ?? ({} as CodeRun), info);
  }

  /** The TypeScript declarations of the typed calls that match the words, the best first; with no words, the namespaces. Read them before writing a program. */
  async search(q = "", options: RequestOptions = {}): Promise<WithResponse<CodeSearchResult>> {
    const { data, info } = await this.#core.json<CodeSearchResult>({ method: "GET", path: "/v1/code/search", query: q === "" ? [] : [["q", q]], options });
    return withResponse(data ?? ({} as CodeSearchResult), info);
  }
}
