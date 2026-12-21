/**
 * `client.ci` and `client.cd`: a repository's checks and where its commits are live. Reading, and starting, waiting for,
 * cancelling and re-running checks, setting a repository up and removing it, adding pull requests to its merge queue and
 * taking them out, fixing a pull request's clashes and undoing a fix, and asking for a runner, are for agents' keys too;
 * promoting, rolling back, approving and denying, and making and withdrawing a repository's runners, are for people's keys.
 */

import { type Core, withResponse } from "../core.js";
import { WheelmachineError } from "../errors.js";
import { env, nodeFiles } from "../runtime.js";
import { PageIterator } from "../pagination.js";
import type { CreateOptions, Page, RequestOptions, WithResponse } from "../types.js";
import type {
  CDEnvironment, CDPreview, CIRepoCreateParams, CDPreviewListParams, CDPromoteParams, CDRelease, CDReleaseListParams, CIRepo, CIRepoUpdateParams, CIRepoWaitParams,
  CIFile, CIFileListParams, CIFix, CIFixCreateParams, CIFixListParams, CIFixLog, CIQueue, CIQueueAddParams, CIQueueEntry, CIQueueGetParams,
  CIRun, CIRunListParams, CIRunLogParams, CIRunParams, CIRunRerunParams, CIRunResult, CIRunStartParams, CIRunWaitParams, CITest, CITestListParams,
  CIWorkflowList, CIWorkflowListParams, CIDays, CIDaysParams, CIRunner, CIRunnerAskParams, CIRunnerClaim, CIRunnerClaimParams,
  CIRunnerCreateParams,
} from "../types_work.js";
import type { MachineRequest } from "../types.js";
import { given, id, keyFor } from "./shared.js";

const ENDED = new Set(["passed", "failed", "error", "canceled"]);
// a computer's own secret a runner's claim is paired with, and the name it gives itself, as the API takes them
const CLAIM_PAIR = /^[A-Za-z0-9_-]{32,128}$/;
const COMPUTER_NAME = /^[A-Za-z0-9._-]{1,64}$/;

function query(params: object): Array<[string, string]> {
  return Object.entries(params).filter(([, v]) => v !== undefined).map(([k, v]) => [k, String(v)]);
}

// Whether a wait answers at a run's first failed step (until "failure") rather than at its end ("end", as when it is left out).
function untilFailure(until: string | undefined): boolean {
  if (until !== undefined && until !== "end" && until !== "failure") throw new WheelmachineError('until is "end" or "failure"');
  return until === "failure";
}

// Whether a run has failed a step, as a wait until its first failure waits for. A failure said early (`early`) fails no step:
// its step still runs and decides, and where it passes - a Go test that failed beside others and passed run again alone, as a
// flaky test does - the failure is taken back.
function stepFailed(run: CIRun): boolean {
  return (run.steps?.failed ?? 0) > 0 || (run.failures ?? []).some((f) => !f.early);
}

export class CIRepos {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** The repositories set up for CI that you reach, each with the state of its worker. */
  async list(options: RequestOptions = {}): Promise<CIRepo[]> {
    const { data } = await this.#core.json<Page<CIRepo>>({ method: "GET", path: "/v1/ci/repos", options });
    return data?.data ?? [];
  }

  /** A repository set up for CI, and its worker. */
  async get(ciRepoId: string, options: RequestOptions = {}): Promise<WithResponse<CIRepo>> {
    const { data, info } = await this.#core.json<CIRepo>({ method: "GET", path: `/v1/ci/repos/${id(ciRepoId, "ciRepoId")}`, options });
    return withResponse(data ?? ({} as CIRepo), info);
  }

  /** Sets a repository up for CI: a warm worker is made for it, on Wheelflow's own CI machines - made for CI and CD alone, 2 CPUs and 8 GB - and it answers at once, the worker `making`; follow it with `get` until it is `ready`. The repository must be given to the team from a GitHub or GitLab connection first. */
  async create(params: CIRepoCreateParams, options: CreateOptions = {}): Promise<WithResponse<CIRepo>> {
    const { data, info } = await this.#core.json<CIRepo>({
      method: "POST", path: "/v1/ci/repos", json: given(params), idempotencyKey: await keyFor(options), options,
    });
    return withResponse(data ?? ({} as CIRepo), info);
  }

  /** Changes a repository's settings: each given is changed, the rest stay as they are. `timeout` is how long a run may go before it is stopped and fails, saying the step it was in; `keep`, how long a run's logs are kept after it ends; `new_badge`, a new address for its badge, the one before answering no more; `paused`, whether a push, a pull request or a schedule begins a run, and a run asked for is refused; `skip_marked`, whether a push whose newest commit says `[skip ci]` or the like begins none; `cancel_older`, whether a push's or a pull request's run on a branch cancels the older runs a push or a pull request began there that are still going, never on the branch its worker follows; `agents_rerun`, whether agents may run its runs again and open a failed run where it failed, refused to an agent and never to a person while it is off; `forks`, whether a pull request from a fork runs sealed or not at all; `first_timers`, whether a first-time contributor's, and GitHub's Re-run of a fork's pull request asked by someone who may not write to the repository, wait for a person to start them; `oidc`, whether each run's steps may sign in to AWS, Google Cloud or Azure with a token of their own and no stored key - never a sealed run's - which an agent may turn off and never on; `queue`, Wheelflow's own merge queue on or off, for a repository on GitHub, and `queue_branches`, `queue_depth`, `queue_method` and `queue_retry_off`, the branches it is on for, how many pull requests it tests at once, how it merges them and whether a failed test is not run once more (`ci.queue`); `cpus`, the size of its worker and its runs' copies on Wheelflow's own CI machines - 2, 2 CPUs and 8 GB; 4 and 8 open later - from when its worker is next made warm; `webhook`, where each run's end is sent, signed under a secret the answer says this once, and `webhook_on`, its switch; `alerts`, who is told, and how, when a run fails, is fixed, or runs can't start - the person who pushed, by e-mail and in a Slack channel shown again by its last 4 characters alone. In an organisation, its owners and admins change them. */
  async update(ciRepoId: string, params: CIRepoUpdateParams, options: RequestOptions = {}): Promise<WithResponse<CIRepo>> {
    const { data, info } = await this.#core.json<CIRepo>({ method: "PATCH", path: `/v1/ci/repos/${id(ciRepoId, "ciRepoId")}`, json: given(params), options });
    return withResponse(data ?? ({} as CIRepo), info);
  }

  /** Stops checking a repository: its worker is deleted, and every copy of it still kept. */
  async delete(ciRepoId: string, options: RequestOptions = {}): Promise<void> {
    await this.#core.send({ method: "DELETE", path: `/v1/ci/repos/${id(ciRepoId, "ciRepoId")}`, options });
  }

  /** Brings a repository's worker up to its branch's newest commit now, as a push to the branch does, so that the runs after it start warm. Dependencies are installed where a lockfile changed and the steps the commit reaches are run; a worker that failed or was deleted is made again. It answers at once, before its warm begins - its worker may still say `ready` - so wait for it with `wait`, giving its `worker.ready_at` here as `ready_after`. */
  async refresh(ciRepoId: string, options: RequestOptions = {}): Promise<WithResponse<CIRepo>> {
    const { data, info } = await this.#core.json<CIRepo>({ method: "POST", path: `/v1/ci/repos/${id(ciRepoId, "ciRepoId")}/refresh`, options });
    return withResponse(data ?? ({} as CIRepo), info);
  }

  /**
   * Waits until a repository's worker is ready - made ready after `ready_after`, where it is given: its `worker.ready_at` before a
   * refresh - or `failed`, and answers the repository. `timeout_s` is the whole wait (120, at most 3600): a worker still being made
   * ready then is answered as it stands, its `worker.warm` saying how far it has got.
   */
  async wait(ciRepoId: string, params: CIRepoWaitParams = {}, options: RequestOptions = {}): Promise<WithResponse<CIRepo>> {
    const total = Math.min(Math.max(params.timeout_s ?? 120, 0), 3600);
    const until = Date.now() + total * 1000;
    const after = params.ready_after === undefined ? undefined : Date.parse(params.ready_after);
    if (after !== undefined && Number.isNaN(after)) throw new WheelmachineError("ready_after is a time, as its worker's ready_at says one");
    for (;;) {
      const left = Math.max(0, Math.ceil((until - Date.now()) / 1000));
      const step = Math.min(left, 60);
      const q: Array<[string, string]> = [["timeout_s", String(step)]];
      if (params.ready_after !== undefined) q.push(["ready_after", params.ready_after]);
      const { data, info } = await this.#core.json<CIRepo>({
        method: "GET", path: `/v1/ci/repos/${id(ciRepoId, "ciRepoId")}/wait`, query: q, timeout: this.#core.held(step), options,
      });
      const repo = data ?? ({} as CIRepo);
      const w = repo.worker;
      const ready = w?.state === "ready" && (after === undefined || (w.ready_at !== null && Date.parse(w.ready_at) > after));
      if (ready || w?.state === "failed" || Date.now() >= until) return withResponse(repo, info);
    }
  }

  /** A repository's runs by day, UTC - the last 7, or `days` of them up to 31 - the newest first and today's so far, with the days' sums: how many passed, failed, were canceled or ended in an error, each error by its cause (`worker`, `copy`, `runner` or `restart`, on Wheelmachine's side; `account`, `change` or `other`), and how many times a run started again by itself after an error on Wheelmachine's side. */
  async days(ciRepoId: string, params: CIDaysParams = {}, options: RequestOptions = {}): Promise<WithResponse<CIDays>> {
    const { data, info } = await this.#core.json<CIDays>({
      method: "GET", path: `/v1/ci/repos/${id(ciRepoId, "ciRepoId")}/days`, query: query(params), options,
    });
    return withResponse(data ?? ({} as CIDays), info);
  }
}

/**
 * A repository's runners of its person's own: each a token that computers of theirs - a sandbox of any provider's, a server, a
 * laptop - start `wm ci runner` with, to do part of the work of the repository's runs. Listing them is for agents' keys too;
 * making and withdrawing one is for a person's key alone, never an agent's - in an organisation, its owners' and admins'.
 */
export class CIRunners {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** A repository's runners, the oldest first, never their tokens: how many of each one's computers are linked now and busy, and each computer as it said itself as it linked. A computer says its system, processors, memory and free disk, and the run it works on. */
  async list(ciRepoId: string, options: RequestOptions = {}): Promise<CIRunner[]> {
    const { data } = await this.#core.json<Page<CIRunner>>({ method: "GET", path: `/v1/ci/repos/${id(ciRepoId, "ciRepoId")}/runners`, options });
    return data?.data ?? [];
  }

  /**
   * For a person's key, never an agent's: makes a runner for a repository, called `name` - `runner` where it is left out - and
   * answers it with its token, `wmcr_...`, in this answer alone: keep it as a secret. Start `wm ci runner` on each computer that is
   * to do the repository's runs' work, the token in its environment as `WM_CI_RUNNER_TOKEN` or in a file named with `--token-file`,
   * never on its command line. It is sent once: a call sent again could make two runners, the token of one of them seen by nobody.
   * A repository has 64 runners at most (409).
   */
  async create(ciRepoId: string, params: CIRunnerCreateParams = {}, options: RequestOptions = {}): Promise<WithResponse<CIRunner>> {
    const { data, info } = await this.#core.json<CIRunner>({
      method: "POST", path: `/v1/ci/repos/${id(ciRepoId, "ciRepoId")}/runners`, json: given(params), once: true, options,
    });
    return withResponse(data ?? ({} as CIRunner), info);
  }

  /** For a person's key, as making one is: withdraws a repository's runner. Its token opens nothing after this, and each of its computers' links ends: a run's part one of them was doing is done again elsewhere. */
  async delete(ciRepoId: string, ciRunnerId: string, options: RequestOptions = {}): Promise<void> {
    await this.#core.send({ method: "DELETE", path: `/v1/ci/repos/${id(ciRepoId, "ciRepoId")}/runners/${id(ciRunnerId, "ciRunnerId")}`, options });
  }

  /**
   * Asks the key's person for a runner of a repository - `repo` is its CI id (`ci_...`) or its path, such as `acme/api` - for an
   * agent's key too. The ask waits for the person's approval, signed in to the dashboard's Requests page, and in an organisation
   * then for an owner's or an admin's; nothing is made before. Answers the ask, with its `claim` in this answer alone: the code
   * the computer that is to do the work claims the runner's token with, and the one command that does it there,
   * `WM_CI_RUNNER_CLAIM=<code> wm ci runner`, the code in its environment and never on its command line. Keep the code as a
   * secret until it is used: whoever holds it can claim the runner on a computer of theirs, until the first computer to claim it
   * is paired with the ask - which the ask names (`computer`) for the person who approves it. A key has 5 asks for runners
   * waiting at most (ConflictError).
   */
  async ask(repo: string, params: CIRunnerAskParams = {}, options: CreateOptions = {}): Promise<WithResponse<MachineRequest>> {
    if (typeof repo !== "string" || repo.trim() === "") {
      throw new TypeError("repo is the repository: its CI id (ci_...) or its path, such as acme/api");
    }
    const { data, info } = await this.#core.json<MachineRequest>({
      method: "POST",
      path: "/v1/requests",
      json: given({ kind: "runner", repo, name: params.name, why: params.why }),
      idempotencyKey: await keyFor(options),
      options,
    });
    return withResponse(data ?? ({} as MachineRequest), info);
  }

  /**
   * Claims the runner an ask made, with the ask's code (`wmcc_...`) in place of the client's key: one call. `pair` is a secret of
   * this computer's own - 32 to 128 letters, digits, `-` and `_` - sent at every claim of the code, the same each time: keep it
   * with the code. The first claim pairs the ask with this computer, and the ask names it to the person who approves it by
   * `computer`, its name (letters, digits, `.`, `_` and `-`); a claim with another `pair` is refused after (ConflictError). While
   * the ask waits it answers `waiting`, to be claimed again after `retry_after_s`; once a person approved it, within the hour, it
   * answers `claimed`, with the runner and a fresh token for it, once - keep it as a secret - and the code opens nothing after. A
   * code used, declined, run out or taken back, or of an ask whose asker no longer has it, is not found (NotFoundError), in the
   * same words whatever it is. It is sent once: a claim lost on the way may have used the code.
   */
  async claim(code: string, params: CIRunnerClaimParams, options: RequestOptions = {}): Promise<WithResponse<CIRunnerClaim>> {
    if (typeof code !== "string" || !code.trim().startsWith("wmcc_")) {
      throw new TypeError("code is the claim's code, wmcc_..., as the ask for the runner answered it");
    }
    const { pair, computer } = params ?? ({} as CIRunnerClaimParams);
    if (typeof pair !== "string" || !CLAIM_PAIR.test(pair)) {
      throw new TypeError("pair is a secret of this computer's own: 32 to 128 letters, digits, - and _, the same at every claim of the code");
    }
    if (computer !== undefined && (typeof computer !== "string" || !COMPUTER_NAME.test(computer))) {
      throw new TypeError("computer is this computer's name: letters, digits, '.', '_' and '-', up to 64");
    }
    const { data, info } = await this.#core.json<CIRunnerClaim>({
      method: "POST", path: "/v1/ci/runners/claim", json: given({ pair, computer }), key: code.trim(), once: true, options,
    });
    return withResponse(data ?? ({} as CIRunnerClaim), info);
  }
}

export class CIWorkflows {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /**
   * A repository's GitHub workflow files, as Wheelflow reads them, at its worker's commit or at `commit`: each file's problems at
   * their lines - GitHub runs no file with one - the events that start it and whether Wheelflow hears them, the inputs a run
   * asked for by hand takes, and its jobs, each leg's check named as GitHub names it and saying whether it runs here, or why not.
   * `secrets_missing` names the secrets a file reads that its runs are not given. A repository on GitLab has none.
   */
  async list(ciRepoId: string, params: CIWorkflowListParams = {}, options: RequestOptions = {}): Promise<WithResponse<CIWorkflowList>> {
    const { data, info } = await this.#core.json<CIWorkflowList>({
      method: "GET", path: `/v1/ci/repos/${id(ciRepoId, "ciRepoId")}/workflows`, query: query(params), options,
    });
    return withResponse(data ?? ({} as CIWorkflowList), info);
  }
}

export class CIRuns {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** CI runs, the newest first; `ci_repo` keeps to one repository's, `limit` is 1 to 200 (50). */
  async list(params: CIRunListParams = {}, options: RequestOptions = {}): Promise<CIRun[]> {
    const { data } = await this.#core.json<Page<CIRun>>({ method: "GET", path: "/v1/ci/runs", query: query(params), options });
    return data?.data ?? [];
  }

  /** A CI run, with each failure and the steps' counts. */
  async get(ciRunId: string, options: RequestOptions = {}): Promise<WithResponse<CIRun>> {
    const { data, info } = await this.#core.json<CIRun>({ method: "GET", path: `/v1/ci/runs/${id(ciRunId, "ciRunId")}`, options });
    return withResponse(data ?? ({} as CIRun), info);
  }

  /** Starts a run of a repository's checks, at `commit`, at a `branch`'s newest commit, or on the followed branch - with `stack`, pull requests merged on it first, in their order; with `workflow`, one of its GitHub workflow files alone, and with `inputs` too, by hand, as GitHub's Run workflow runs it - or on a `change` not pushed, sent whole. It answers at once: follow it with `wait`. */
  async start(params: CIRunStartParams, options: CreateOptions = {}): Promise<WithResponse<CIRun>> {
    const { data, info } = await this.#core.json<CIRun>({
      method: "POST", path: "/v1/ci/runs", json: given(params), idempotencyKey: await keyFor(options), options,
    });
    return withResponse(data ?? ({} as CIRun), info);
  }

  /**
   * Waits until the run has ended (`passed`, `failed`, `error` or `canceled`) and answers it. `timeout_s` is the whole
   * wait (120, at most 3600): a run still going then is answered as it stands, so look at its `state`. With `until: "failure"`
   * it answers at the run's first failed step too, said the moment the step fails, while its other steps still run: its
   * `failures` hold it, its `state` still `running`. A failure said early (`early`, with its `test`) is held there too, but
   * answers no such wait: it fails no step, and its step, still running, decides - and takes it back where it passes. Each wait
   * says how many failures were seen, as one said early ends no step.
   */
  async wait(ciRunId: string, params: CIRunWaitParams = {}, options: RequestOptions = {}): Promise<WithResponse<CIRun>> {
    const atFailure = untilFailure(params.until);
    const total = Math.min(Math.max(params.timeout_s ?? 120, 0), 3600);
    const until = Date.now() + total * 1000;
    let since = params.since;
    let state = params.state;
    let failures = params.failures;
    for (;;) {
      const left = Math.max(0, Math.ceil((until - Date.now()) / 1000));
      const step = Math.min(left, 60);
      const q: Array<[string, string]> = [["timeout_s", String(step)]];
      if (since !== undefined) q.push(["since", String(since)]);
      if (state !== undefined) q.push(["state", state]);
      if (failures !== undefined) q.push(["failures", String(failures)]);
      const { data, info } = await this.#core.json<CIRun>({
        method: "GET", path: `/v1/ci/runs/${id(ciRunId, "ciRunId")}/wait`, query: q, timeout: this.#core.held(step), options,
      });
      const run = data ?? ({} as CIRun);
      // (a failure said early fails no step: its run's failures hold it, while its step still runs, and a wait until a failure
      // goes on past it to a step's own - stepFailed)
      const said = run.failures?.length ?? 0;
      if (ENDED.has(run.state) || Date.now() >= until || (atFailure && stepFailed(run))) return withResponse(run, info);
      since = (run.steps?.passed ?? 0) + (run.steps?.failed ?? 0);
      state = run.state;
      failures = said;
    }
  }

  /**
   * What a step printed, passed or failed, as text - its last 64 KB - for as long as the repository keeps its runs' logs (`keep`);
   * `step` is the name the run gives it in its `step_list`. In a workflow's run, `step` is its job's name and its own
   * (`test (18) / Run make`), as its `failures` name a failed one - or, with `job`, the step's number or its name in that job. A
   * step that did not run - its earlier pass reused, or skipped - has no log: that is refused (404), saying so.
   */
  async log(ciRunId: string, step: string, params: CIRunLogParams = {}, options: RequestOptions = {}): Promise<string> {
    const query: Array<[string, string]> = [["step", step]];
    if (params.job !== undefined) query.push(["job", params.job]);
    const answer = await this.#core.send({ method: "GET", path: `/v1/ci/runs/${id(ciRunId, "ciRunId")}/log`, query, accept: "text/plain", options });
    return new TextDecoder().decode(answer.bytes);
  }

  /**
   * Each test a run that ended ran, with its result, page after page as it is iterated: those that failed first, then the flaky
   * (failed, then passed run again in the same run), then the rest by their suite and name - Go's, and those of the JUnit XML
   * reports its steps wrote. `state` keeps to one state, `q` to the tests whose names hold it; `limit` is how many come in each
   * page (1 to 200). Kept for as long as the repository keeps its runs' logs (`keep`); a run still going is refused (409).
   */
  tests(ciRunId: string, params: CITestListParams = {}, options: RequestOptions = {}): PageIterator<CITest> {
    const path = `/v1/ci/runs/${id(ciRunId, "ciRunId")}/tests`;
    const base = query(params);
    return new PageIterator<CITest>(async (after) => {
      const q: Array<[string, string]> = after === null ? base : [...base, ["after", after]];
      const { data } = await this.#core.json<Page<CITest>>({ method: "GET", path, query: q, options });
      return { items: data?.data ?? [], next: data?.next || null };
    });
  }

  /**
   * The files a run saved as it ended, page after page as it is iterated: those of its checkout its repository's settings name in
   * `[files] save` (in `.wheelmachine/ci.toml`), such as `"dist/**"` and `"coverage/lcov.info"`, each its name and size, in the
   * order they were packed - 1,000 files at most, 100 MB of them and 25 MB packed. `limit` is how many come in each page (1 to
   * 200). Kept for as long as the repository keeps its runs' logs (`keep`); a run still going is refused (409).
   */
  files(ciRunId: string, params: CIFileListParams = {}, options: RequestOptions = {}): PageIterator<CIFile> {
    const path = `/v1/ci/runs/${id(ciRunId, "ciRunId")}/files`;
    const base = query(params);
    return new PageIterator<CIFile>(async (after) => {
      const q: Array<[string, string]> = after === null ? base : [...base, ["after", after]];
      const { data } = await this.#core.json<Page<CIFile>>({ method: "GET", path, query: q, options });
      return { items: data?.data ?? [], next: data?.next || null };
    });
  }

  /** The bytes of a file a run saved, by its name as `files()` gives it, such as `dist/app.js`. */
  async file(ciRunId: string, name: string, options: RequestOptions = {}): Promise<Uint8Array> {
    const answer = await this.#core.send({
      method: "GET",
      path: `/v1/ci/runs/${id(ciRunId, "ciRunId")}/files/${id(name, "name")}`,
      accept: "application/octet-stream",
      options,
    });
    return answer.bytes;
  }

  /** Stops a run, and deletes its copy. One that has ended is answered as it is. */
  async cancel(ciRunId: string, options: RequestOptions = {}): Promise<WithResponse<CIRun>> {
    const { data, info } = await this.#core.json<CIRun>({ method: "POST", path: `/v1/ci/runs/${id(ciRunId, "ciRunId")}/cancel`, repeatable: true, options });
    return withResponse(data ?? ({} as CIRun), info);
  }

  /**
   * Runs a run that ended again, as a new run at its commit: all of its checks, each run again and none reused from a pass before,
   * or with `job` (a step's name, as `step_list` says it) that one job alone, run again whatever it passed with, every other job
   * kept as it ended - and the new run's result is all of theirs. A run of a GitHub workflow runs again as its next `attempt`: all
   * of it; or with `job` one leg - its id, its name or its job's key - or with `failed` each leg that failed or was canceled, each
   * with the legs that need it, every other leg kept as it ended (`reused_from`) and giving those that run its outputs and
   * artifacts. It answers at once: follow it with `wait`.
   */
  async rerun(ciRunId: string, params: CIRunRerunParams = {}, options: CreateOptions = {}): Promise<WithResponse<CIRun>> {
    const { data, info } = await this.#core.json<CIRun>({
      method: "POST", path: `/v1/ci/runs/${id(ciRunId, "ciRunId")}/rerun`, json: given(params) ?? {}, idempotencyKey: await keyFor(options), options,
    });
    return withResponse(data ?? ({} as CIRun), info);
  }

  /**
   * Starts a run that waits for a person (`state` `"waiting"`): a first-time contributor's pull request from a fork, or GitHub's
   * Re-run of a fork's pull request asked by someone who may not write to the repository. It runs sealed - with no secret and
   * none of what the repository's other runs reach - and answers at once, queued: follow it with `wait`. Refused to an agent
   * while the repository's `agents_rerun` is off, and where the run waits no longer (409).
   */
  async startWaiting(ciRunId: string, options: RequestOptions = {}): Promise<WithResponse<CIRun>> {
    const { data, info } = await this.#core.json<CIRun>({ method: "POST", path: `/v1/ci/runs/${id(ciRunId, "ciRunId")}/start`, options });
    return withResponse(data ?? ({} as CIRun), info);
  }
}

/**
 * Wheelflow's own merge queue, for a repository on GitHub whose `queue` is on: for each branch it is on for, a line of pull requests,
 * each tested as the branch will be once it merges - with those ahead of it merged on top, the first `queue_depth` at once - and
 * merged on GitHub once its test passed and every pull request ahead of it merged, by `queue_method`, in the name of whoever added it
 * through their linked GitHub account, else by Wheelmachine's GitHub App. Its check run "Wheelflow queue" says how each stands.
 */
export class CIQueues {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** A branch's line - `branch`, else the first the queue is on for: its pull requests in their order, place 1 merging next; how many are tested and how many wait; how many it merged today, and how long one waited from added to merged. */
  async get(ciRepoId: string, params: CIQueueGetParams = {}, options: RequestOptions = {}): Promise<WithResponse<CIQueue>> {
    const { data, info } = await this.#core.json<CIQueue>({
      method: "GET", path: `/v1/ci/repos/${id(ciRepoId, "ciRepoId")}/queue`, query: query(params), options,
    });
    return withResponse(data ?? ({} as CIQueue), info);
  }

  /** A pull request's newest entry: its place in its line, or why it left - kept 30 days. */
  async entry(ciRepoId: string, pull: number, options: RequestOptions = {}): Promise<WithResponse<CIQueueEntry>> {
    const { data, info } = await this.#core.json<CIQueueEntry>({
      method: "GET", path: `/v1/ci/repos/${id(ciRepoId, "ciRepoId")}/queue/${pullOf(pull)}`, options,
    });
    return withResponse(data ?? ({} as CIQueueEntry), info);
  }

  /**
   * Adds an open pull request, not a draft, to the line of the branch it merges into, last - or first, with `jump`, as a person
   * may and an agent too: every test going then starts again, and the answer's `restarted` says how many. A push to it takes it
   * out. One from a fork is tested with the repository's secrets, and added only by someone GitHub says may write to the
   * repository, through their linked account. One in line already is answered as it stands; one taken out and added again within
   * 10 minutes is back in its place.
   */
  async add(ciRepoId: string, params: CIQueueAddParams, options: RequestOptions = {}): Promise<WithResponse<CIQueueEntry>> {
    const { data, info } = await this.#core.json<CIQueueEntry>({
      method: "POST", path: `/v1/ci/repos/${id(ciRepoId, "ciRepoId")}/queue`, json: given(params), options,
    });
    return withResponse(data ?? ({} as CIQueueEntry), info);
  }

  /** Takes a pull request out of its line, why `removed`, its test stopped: the tests behind it start again without it. Added again within 10 minutes, it is back in its place. Refused (409) while it is being merged. */
  async remove(ciRepoId: string, pull: number, options: RequestOptions = {}): Promise<WithResponse<CIQueueEntry>> {
    const { data, info } = await this.#core.json<CIQueueEntry>({
      method: "DELETE", path: `/v1/ci/repos/${id(ciRepoId, "ciRepoId")}/queue/${pullOf(pull)}`, options,
    });
    return withResponse(data ?? ({} as CIQueueEntry), info);
  }
}

/**
 * Wheelflow's clash fixer, for a repository on GitHub: a pull request's clashes with the branch it merges into, fixed by a model on
 * the account's own Anthropic key - its secret `ANTHROPIC_API_KEY`, which goes to Anthropic's API alone - in a copy of the
 * repository's worker given no secret. Before anything is pushed, no clash marker is left, only what the repository's `fix_scope`
 * allows is changed, no workflow file is touched, and the checks the change reaches pass; then one merge commit by Wheelflow is
 * pushed to the pull request's own branch, and the pull request is told in a comment. Where a repository's `fix_failures` is
 * `"pulls"`, a pull request of its own whose checks failed is fixed the same way, with nobody asking: its code changed so that the
 * steps that failed pass - never a test or how the checks run - and one commit pushed once those steps ran again and passed; such a
 * fix's `kind` is `"failure"`, and its `failed_run` the run whose checks failed. Where its `revert_breaks` is `"pulls"`, a push that
 * broke the branch its worker follows is reverted in a pull request of its own, asking no model: its `kind` is `"revert"`, its
 * `head_before` the commit it reverts, and its `pull` the pull request it opened - 0 until it opened one; it is never undone. The
 * model's use is the account's, on its key: Wheelmachine bills none of it, and `spend_usd` is an estimate.
 */
export class CIFixes {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Fixes a pull request's clashes with its branch, by whoever may run the repository's checks - an agent as a person. Answers at once, 201: `working` - follow it with `get` - or `failed` where it could not begin, costing nothing, `why` saying why: `no_key`, `fork`, `protected` or `month_cap`. A pull request with a fix going, or whose head was tried against its branch's commit already, is refused (409); an account's fourth fix at once too (429). */
  async create(params: CIFixCreateParams, options: CreateOptions = {}): Promise<WithResponse<CIFix>> {
    if (!params?.ci_repo) throw new WheelmachineError("ci_repo is the repository's CI id (ci_...)");
    pullOf(params.pull);
    const { data, info } = await this.#core.json<CIFix>({
      method: "POST", path: "/v1/ci/fixes", json: given(params), idempotencyKey: await keyFor(options), options,
    });
    return withResponse(data ?? ({} as CIFix), info);
  }

  /** The fixes of the repositories you reach - of clashes, and of failing checks - the newest first, each kept 90 days: of one repository, of its pull request, in a state. */
  async list(params: CIFixListParams = {}, options: RequestOptions = {}): Promise<CIFix[]> {
    if (params.pull !== undefined) {
      pullOf(params.pull);
      if (!params.ci_repo) throw new WheelmachineError("pull goes with ci_repo: a pull request's number is its repository's");
    }
    const { data } = await this.#core.json<Page<CIFix>>({ method: "GET", path: "/v1/ci/fixes", query: query(params), options });
    return data?.data ?? [];
  }

  /** A fix, as it stands. */
  async get(ciFixId: string, options: RequestOptions = {}): Promise<WithResponse<CIFix>> {
    const { data, info } = await this.#core.json<CIFix>({ method: "GET", path: `/v1/ci/fixes/${id(ciFixId, "ciFixId")}`, options });
    return withResponse(data ?? ({} as CIFix), info);
  }

  /** What a fix ran and wrote, step by step: its copy made, the fetch and the merge, each of the model's answers and each tool it used, the checks of its fix, and its push or undo. Never a key. */
  async log(ciFixId: string, options: RequestOptions = {}): Promise<WithResponse<CIFixLog>> {
    const { data, info } = await this.#core.json<CIFixLog>({ method: "GET", path: `/v1/ci/fixes/${id(ciFixId, "ciFixId")}/log`, options });
    return withResponse(data ?? ({} as CIFixLog), info);
  }

  /** Undoes a fix within a day of its push, while nothing was pushed on top of it: the pull request's branch set back to `head_before`, by a push that never drops a commit pushed meanwhile (409 where one was). A pull request in the merge queue at the fix's commit leaves it. Answers the fix, `undone` - as it stands where it was undone already. A revert is never undone (409): close its pull request instead. */
  async undo(ciFixId: string, options: RequestOptions = {}): Promise<WithResponse<CIFix>> {
    const { data, info } = await this.#core.json<CIFix>({ method: "POST", path: `/v1/ci/fixes/${id(ciFixId, "ciFixId")}/undo`, options });
    return withResponse(data ?? ({} as CIFix), info);
  }
}

/** A pull request's number, as a path says it. */
function pullOf(pull: number): string {
  if (!Number.isInteger(pull) || pull <= 0) throw new WheelmachineError("pull is a pull request's number, such as 12");
  return String(pull);
}

/**
 * A checkout's folder as the API says one where this runs - `home/...` or `work/...` - from a folder of it: its top, where `.git`
 * is; `"."`, the checkout found by itself, where it is under neither.
 */
async function folderHere(given: string): Promise<string> {
  const { fs, path } = await nodeFiles();
  let d = path.resolve(given);
  let top: string | undefined;
  for (;;) {
    try {
      const head = await fs.open(path.join(d, ".git", "HEAD"), "r");
      await head.close();
      top = d;
      break;
    } catch {
      // (no checkout's top here: the folder above)
    }
    const up = path.dirname(d);
    if (up === d) break;
    d = up;
  }
  if (top === undefined) return ".";
  for (const [name, root] of [["WHEELMACHINE_HOME", "home"], ["WHEELMACHINE_MACHINE_TREE", "work"]] as const) {
    const base = env(name);
    if (!base) continue;
    const b = path.resolve(base);
    if (top.startsWith(b + "/") || top.startsWith(b + "\\")) return `${root}/${top.slice(b.length + 1).replace(/\\/g, "/")}`;
  }
  return ".";
}

export class Ci {
  readonly repos: CIRepos;
  readonly runners: CIRunners;
  readonly runs: CIRuns;
  readonly workflows: CIWorkflows;
  readonly queue: CIQueues;
  readonly fixes: CIFixes;

  /** @internal */
  constructor(core: Core) {
    this.repos = new CIRepos(core);
    this.runners = new CIRunners(core);
    this.runs = new CIRuns(core);
    this.workflows = new CIWorkflows(core);
    this.queue = new CIQueues(core);
    this.fixes = new CIFixes(core);
  }

  /**
   * Runs a repository's checks and waits for the run to end. With `path` - a folder of its checkout, `"."` the one this program
   * runs in - the changes there are checked: its commits not pushed and its files not committed, on the commit they grew from,
   * taken from where this runs, in a computer of the account's in the cloud or a sandbox (`WHEELMACHINE_MACHINE_ID` says which),
   * or from `machine`. With `commit` or `branch` instead, that commit or the branch's newest; with none, the followed branch's.
   * With `stack`, pull requests are merged on that commit first, in their order, as the branch will be once each merges.
   * With `workflow`, one of its GitHub workflow files runs alone at that commit, as a push of it runs it - or, with `inputs` too,
   * by hand, as GitHub's Run workflow runs it, given those inputs.
   * It answers the run as it ended - or, with `until: "failure"`, at its first failed step, while its other steps still run: its
   * `state`, and `failure`, its first failure - a failed step's before one said early, of a step still running - or null.
   */
  async run(params: CIRunParams, options: CreateOptions = {}): Promise<WithResponse<CIRunResult>> {
    const { repo, path, timeout_s, commit, branch, stack, only_reached, workflow, inputs, until } = params;
    untilFailure(until);
    let machine = params.machine;
    let folder: string | undefined;
    if ((path !== undefined || machine) && (commit || branch)) {
      throw new WheelmachineError("give path, or commit or branch: the changes in a checkout are checked on the commit they grew from");
    }
    if ((path !== undefined || machine) && stack?.length) {
      throw new WheelmachineError("give path, or stack: a stack's pull requests are merged on a pushed commit");
    }
    if (workflow && (path !== undefined || machine || stack?.length || only_reached)) {
      throw new WheelmachineError("give workflow, or path, stack or only_reached: workflow runs every job of a workflow file at a pushed commit");
    }
    if (inputs !== undefined && !workflow) {
      throw new WheelmachineError("give inputs with workflow: they are a workflow file's");
    }
    if (path !== undefined && !machine) {
      machine = env("WHEELMACHINE_MACHINE_ID");
      if (!machine) {
        throw new WheelmachineError(
          "path is a folder where this runs, in a computer of the account's in the cloud or a sandbox, and none says so here " +
            "(WHEELMACHINE_MACHINE_ID): give machine too, and path where the checkout is there",
        );
      }
      folder = await folderHere(path);
    } else if (path !== undefined) {
      folder = path;
    }
    const ciRepo = repo.startsWith("ci_") ? repo : await this.#repoId(repo, options);
    const begun = await this.runs.start({ ci_repo: ciRepo, commit, branch, machine, folder, only_reached, stack, workflow, inputs }, options);
    const ended = await this.runs.wait(begun.id, { timeout_s: timeout_s ?? 3600, until }, options);
    // (a failed step's failure first: one said early, of a step still running, is no step's failure yet - stepFailed)
    const failures = ended.failures ?? [];
    return Object.assign(ended, { failure: failures.find((f) => !f.early) ?? failures[0] ?? null });
  }

  async #repoId(repo: string, options: RequestOptions): Promise<string> {
    const want = repo.replace(/^\/+|\/+$/g, "").replace(/\.git$/, "").toLowerCase();
    for (const r of await this.repos.list(options)) {
      if (r.repo.toLowerCase() === want || `${r.host}/${r.repo}`.toLowerCase() === want) return r.id;
    }
    throw new WheelmachineError(`no repository ${repo} is set up for CI: ci.repos.list() lists them`);
  }
}

export class CDEnvironments {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** What is live where: each environment of the repositories you reach (or of `ciRepo`), with its address, live release and the releases kept to roll back to. */
  async list(ciRepo?: string, options: RequestOptions = {}): Promise<CDEnvironment[]> {
    const { data } = await this.#core.json<Page<CDEnvironment>>({ method: "GET", path: "/v1/cd/environments", query: query({ ci_repo: ciRepo }), options });
    return data?.data ?? [];
  }

  /** An environment, and what is live there. */
  async get(cdEnvId: string, options: RequestOptions = {}): Promise<WithResponse<CDEnvironment>> {
    const { data, info } = await this.#core.json<CDEnvironment>({ method: "GET", path: `/v1/cd/environments/${id(cdEnvId, "cdEnvId")}`, options });
    return withResponse(data ?? ({} as CDEnvironment), info);
  }

  /** For a person's key: promotes a commit to the environment. It answers the release being made, or waiting for a person's approval (`state` "waiting"). */
  async promote(cdEnvId: string, params: CDPromoteParams = {}, options: CreateOptions = {}): Promise<WithResponse<CDRelease>> {
    const { data, info } = await this.#core.json<CDRelease>({
      method: "POST", path: `/v1/cd/environments/${id(cdEnvId, "cdEnvId")}/promote`, json: given(params) ?? {}, idempotencyKey: await keyFor(options), options,
    });
    return withResponse(data ?? ({} as CDRelease), info);
  }

  /** For a person's key: points the environment back at a release kept behind the live one (the newest when `release` is left out). */
  async rollback(cdEnvId: string, release?: string, options: RequestOptions = {}): Promise<WithResponse<CDRelease>> {
    const { data, info } = await this.#core.json<CDRelease>({
      method: "POST", path: `/v1/cd/environments/${id(cdEnvId, "cdEnvId")}/rollback`, json: given({ release }) ?? {}, once: true, timeout: this.#core.held(120), options,
    });
    return withResponse(data ?? ({} as CDRelease), info);
  }
}

export class CDReleases {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Releases, the newest first: of a repository, an environment, or in one state (`waiting` is what waits for a person). */
  async list(params: CDReleaseListParams = {}, options: RequestOptions = {}): Promise<CDRelease[]> {
    const { data } = await this.#core.json<Page<CDRelease>>({ method: "GET", path: "/v1/cd/releases", query: query(params), options });
    return data?.data ?? [];
  }

  /** A release. */
  async get(cdReleaseId: string, options: RequestOptions = {}): Promise<WithResponse<CDRelease>> {
    const { data, info } = await this.#core.json<CDRelease>({ method: "GET", path: `/v1/cd/releases/${id(cdReleaseId, "cdReleaseId")}`, options });
    return withResponse(data ?? ({} as CDRelease), info);
  }

  /** For a person's key: approves a release that waits, and it is made. An agent's key is refused. */
  async approve(cdReleaseId: string, options: RequestOptions = {}): Promise<WithResponse<CDRelease>> {
    const { data, info } = await this.#core.json<CDRelease>({ method: "POST", path: `/v1/cd/releases/${id(cdReleaseId, "cdReleaseId")}/approve`, once: true, options });
    return withResponse(data ?? ({} as CDRelease), info);
  }

  /** For a person's key: denies a release that waits, and nothing is made. An agent's key is refused. */
  async deny(cdReleaseId: string, options: RequestOptions = {}): Promise<WithResponse<CDRelease>> {
    const { data, info } = await this.#core.json<CDRelease>({ method: "POST", path: `/v1/cd/releases/${id(cdReleaseId, "cdReleaseId")}/deny`, once: true, options });
    return withResponse(data ?? ({} as CDRelease), info);
  }
}

export class CDPreviews {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Pull requests' previews, the newest first; `ci_repo` and `pull_request` narrow them. */
  async list(params: CDPreviewListParams = {}, options: RequestOptions = {}): Promise<CDPreview[]> {
    const { data } = await this.#core.json<Page<CDPreview>>({ method: "GET", path: "/v1/cd/previews", query: query(params), options });
    return data?.data ?? [];
  }

  /** A preview. */
  async get(cdPreviewId: string, options: RequestOptions = {}): Promise<WithResponse<CDPreview>> {
    const { data, info } = await this.#core.json<CDPreview>({ method: "GET", path: `/v1/cd/previews/${id(cdPreviewId, "cdPreviewId")}`, options });
    return withResponse(data ?? ({} as CDPreview), info);
  }
}

export class Cd {
  readonly environments: CDEnvironments;
  readonly releases: CDReleases;
  readonly previews: CDPreviews;

  /** @internal */
  constructor(core: Core) {
    this.environments = new CDEnvironments(core);
    this.releases = new CDReleases(core);
    this.previews = new CDPreviews(core);
  }
}
