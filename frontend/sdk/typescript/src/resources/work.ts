/**
 * `client.sandboxes`, `client.jobs` and `client.files`: what an agent works with. A sandbox is a copy of a machine;
 * it is a machine of its own too, so its commands and files go through the machine routes with its id.
 */

import { type Core, withResponse } from "../core.js";
import { WheelmachineError } from "../errors.js";
import type { FileData } from "../files.js";
import type {
  CreateOptions, ExecParams, ExecResult, Machine, Page, RequestOptions, WithResponse,
} from "../types.js";
import type {
  FileLink, FileLinkParams, Job, JobGetParams, JobRead, JobStartParams, Sandbox, SandboxApplied, SandboxApplyParams, SandboxApplyRecord, SandboxUpdated, SandboxUndone,
  SandboxChanges, SandboxChangesParams, SandboxCreateParams, SandboxRewound, SandboxSave,
} from "../types_work.js";
import type { Machines } from "./machines.js";
import { given, id, keyFor } from "./shared.js";

const MACHINE_ID = /^m_[0-9a-z]{26}$/;
const LONGEST_HOLD_S = 240;

export class Sandboxes {
  readonly #core: Core;
  readonly #machines: Machines;

  /** @internal */
  constructor(core: Core, machines: Machines) {
    this.#core = core;
    this.#machines = machines;
  }

  /**
   * Makes a sandbox: a copy of a machine, with its files and, where `copy` says so, its programs as they are now. `from` is
   * the machine's id or its name; `task` says what the sandbox is for. It gets none of the machine's secrets unless
   * `secrets` is true. `copy` says how it is made: `"auto"` (the default) copies the machine's memory too, so its programs
   * run on in the sandbox, when that is quick, and only its files when that would hold a large or busy machine still for
   * long; `"live"` always copies the memory, however long that takes; `"files"` copies only its files. The answer says
   * which it was (`copy`) and how, in one short line (`how`). Its commands and terminals run as the machine's do - as root
   * on a machine made with `root` - unless `root` says otherwise, and `disk_gb` gives it a bigger disk than its machine's, up
   * to 100 GB. Still being made as `wait_s` ends, it is answered with `state` `"starting"` (a 202, not an error): it goes on
   * being made, is listed, and runs once it is ready. A refusal says why in its `detail`. A retry after a lost connection
   * never makes two.
   *
   * With no `from`, it is made from the template: a new machine, in one call, with nothing of any machine in it and nothing to
   * apply its changes to (`secrets` and `copy` are of a machine's sandbox, and are left out). It runs as its user unless `root`
   * is true.
   */
  async create(params: SandboxCreateParams = {}, options: CreateOptions = {}): Promise<WithResponse<Sandbox>> {
    const asked = params?.wait_s;
    const sent = asked !== undefined && asked > LONGEST_HOLD_S ? LONGEST_HOLD_S : asked;
    if (params?.from === undefined) {
      if (params?.secrets !== undefined || params?.copy !== undefined) throw new TypeError("secrets and copy are of a machine's sandbox: give from, or leave them out");
      const { data, info } = await this.#core.json<Sandbox>({
        method: "POST",
        path: "/v1/sandboxes",
        json: given({
          name: params?.name, agent: params?.agent, doing: params?.task, network: params?.network, wait_s: sent, root: params?.root,
          disk_gb: params?.disk_gb,
        }) ?? {},
        idempotencyKey: await keyFor(options),
        timeout: this.#core.held(sent ?? 60),
        options,
      });
      return withResponse(data ?? ({} as Sandbox), info);
    }
    if (typeof params.from !== "string" || params.from === "") throw new TypeError("from is a machine's id or name");
    const machine = await this.#machineId(params.from, options);
    const { data, info } = await this.#core.json<Sandbox>({
      method: "POST",
      path: `/v1/machines/${id(machine, "from")}/sandboxes`,
      json: given({
        name: params.name, agent: params.agent, doing: params.task, secrets: params.secrets, network: params.network, wait_s: sent,
        copy: params.copy, root: params.root, disk_gb: params.disk_gb,
      }) ?? {},
      idempotencyKey: await keyFor(options),
      timeout: this.#core.held(sent ?? 60),
      options,
    });
    return withResponse(data ?? ({} as Sandbox), info);
  }

  /** The sandboxes of one machine (`from`: its id or name) that are not yet applied or deleted, newest first; with no `from`, those made from the template. */
  async list(from?: string, options: RequestOptions = {}): Promise<Sandbox[]> {
    if (from === undefined) {
      const { data } = await this.#core.json<Page<Sandbox>>({ method: "GET", path: "/v1/sandboxes", options });
      return data?.data ?? [];
    }
    const machine = await this.#machineId(from, options);
    const { data } = await this.#core.json<Page<Sandbox>>({ method: "GET", path: `/v1/machines/${id(machine, "from")}/sandboxes`, options });
    return data?.data ?? [];
  }

  /** A sandbox. */
  async get(sandboxId: string, options: RequestOptions = {}): Promise<WithResponse<Sandbox>> {
    const { data, info } = await this.#core.json<Sandbox>({ method: "GET", path: `/v1/sandboxes/${id(sandboxId, "sandboxId")}`, options });
    return withResponse(data ?? ({} as Sandbox), info);
  }

  /**
   * Runs a command in the sandbox and gives what it wrote: the words as a list (no shell), or a line for `sh -lc` as a string. It
   * runs as the sandbox runs its commands - as root where it was made so - unless `user` says otherwise. At most 10 minutes.
   */
  async run(sandboxId: string, command: string | string[] | ExecParams, options: RequestOptions = {}): Promise<WithResponse<ExecResult>> {
    const params: ExecParams = typeof command === "string" ? { shell: command } : Array.isArray(command) ? { command } : command;
    return this.#machines.exec(sandboxId, params, options);
  }

  /** Reads a file of the sandbox (`work/...` or `home/...`) as text. */
  async readFile(sandboxId: string, path: string, options: RequestOptions = {}): Promise<string> {
    const bytes = await this.#machines.readFile(sandboxId, path, options);
    return new TextDecoder().decode(bytes);
  }

  /** Writes a file in the sandbox (`work/...` or `home/...`), making the folders on the way. */
  async writeFile(sandboxId: string, path: string, data: FileData | string, options: RequestOptions = {}): Promise<void> {
    await this.#machines.writeFile(sandboxId, path, typeof data === "string" ? new TextEncoder().encode(data) : data, options);
  }

  /** What changed in the sandbox since it was made: each repository's files, commits and lines, and the files outside any. `diff: false` leaves the lines out. */
  async changes(sandboxId: string, params: SandboxChangesParams = {}, options: RequestOptions = {}): Promise<WithResponse<SandboxChanges>> {
    const { data, info } = await this.#core.json<SandboxChanges>({
      method: "GET",
      path: `/v1/sandboxes/${id(sandboxId, "sandboxId")}/changes`,
      query: params.diff === undefined ? [] : [["diff", String(params.diff)]],
      options,
    });
    return withResponse(data ?? ({} as SandboxChanges), info);
  }

  /** Saves the sandbox as it is now, memory and files: a point to `rewind` to. */
  async save(sandboxId: string, options: RequestOptions = {}): Promise<WithResponse<SandboxSave>> {
    const { data, info } = await this.#core.json<SandboxSave>({ method: "POST", path: `/v1/sandboxes/${id(sandboxId, "sandboxId")}/saves`, once: true, options });
    return withResponse(data ?? ({} as SandboxSave), info);
  }

  /** The sandbox's saves, oldest first. */
  async saves(sandboxId: string, options: RequestOptions = {}): Promise<SandboxSave[]> {
    const { data } = await this.#core.json<Page<SandboxSave>>({ method: "GET", path: `/v1/sandboxes/${id(sandboxId, "sandboxId")}/saves`, options });
    return data?.data ?? [];
  }

  /** Rewinds the sandbox to one of its saves; it is saved first as it stands (`before`), to undo the rewind. */
  async rewind(sandboxId: string, save: string, options: RequestOptions = {}): Promise<WithResponse<SandboxRewound>> {
    const { data, info } = await this.#core.json<SandboxRewound>({
      method: "POST", path: `/v1/sandboxes/${id(sandboxId, "sandboxId")}/rewind`, json: { save: (id(save, "save"), save) }, once: true, options,
    });
    return withResponse(data ?? ({} as SandboxRewound), info);
  }

  /**
   * Copies the sandbox's changes into the machine it was made from, at once and all of it or none: the only way anything of a
   * sandbox reaches the machine. Text changed in different places is merged; where the same lines clash, or a file that is not
   * text was changed on both sides, nothing lands, and the sandbox is brought up to date at once, as `update` does: the answer's
   * `clash` gives each clashing file with its regions (lines in the file as it now stands, the sandbox's and the machine's) and the
   * machine's own change as a diff, the files that came in, and the next step - fix the marked lines, then apply again. `message` says in one line what happened; `apply` and `undo_until` name the
   * apply the machine's person may undo for 24 hours; `commits` says where the sandbox's commits went. `on_conflict` and
   * `choose` settle clashes by path, for callers of before. `dry_run` writes nothing and says what would be done. The sandbox is
   * deleted once applied, unless `keep` is true.
   */
  async apply(sandboxId: string, params: SandboxApplyParams = {}, options: RequestOptions = {}): Promise<WithResponse<SandboxApplied>> {
    const { data, info } = await this.#core.json<SandboxApplied>({
      method: "POST", path: `/v1/sandboxes/${id(sandboxId, "sandboxId")}/apply`, json: given(params) ?? {}, once: true, timeout: this.#core.held(240), options,
    });
    return withResponse(data ?? ({} as SandboxApplied), info);
  }

  /**
   * Brings the machine's latest files into the sandbox, merged with the sandbox's own changes (the clashing lines marked as git
   * marks them), and sets the sandbox's start to that point: fix the files in `clashes` there, then apply again.
   */
  async update(sandboxId: string, options: RequestOptions = {}): Promise<WithResponse<SandboxUpdated>> {
    const { data, info } = await this.#core.json<SandboxUpdated>({
      method: "POST", path: `/v1/sandboxes/${id(sandboxId, "sandboxId")}/update`, json: {}, once: true, timeout: this.#core.held(240), options,
    });
    return withResponse(data ?? ({} as SandboxUpdated), info);
  }

  /** What sandboxes applied to a machine, newest first: each apply's files and commits, and whether it can still be undone. */
  async applies(machineId: string, options: RequestOptions = {}): Promise<SandboxApplyRecord[]> {
    const { data } = await this.#core.json<{ data: SandboxApplyRecord[] }>({ method: "GET", path: `/v1/machines/${id(machineId, "machineId")}/applies`, options });
    return data?.data ?? [];
  }

  /**
   * Puts back what an apply wrote into a machine, for 24 hours after it: a person's call - a key that reaches sandboxes alone is
   * refused. A file changed in the machine since is left as it is and listed in `left`, unless `putBack` names its path (`work/...`).
   */
  async undo(machineId: string, applyId: string, params: { putBack?: string[] } = {}, options: RequestOptions = {}): Promise<WithResponse<SandboxUndone>> {
    const { data, info } = await this.#core.json<SandboxUndone>({
      method: "POST", path: `/v1/machines/${id(machineId, "machineId")}/applies/${id(applyId, "applyId")}/undo`,
      json: params.putBack ? { put_back: params.putBack } : {}, once: true, timeout: this.#core.held(240), options,
    });
    return withResponse(data ?? ({} as SandboxUndone), info);
  }

  /** Applies the changes and keeps the sandbox (`apply` with `keep: true`). */
  keep(sandboxId: string, params: Omit<SandboxApplyParams, "keep"> = {}, options: RequestOptions = {}): Promise<WithResponse<SandboxApplied>> {
    return this.apply(sandboxId, { ...params, keep: true }, options);
  }

  /** Deletes the sandbox, its files and its saves. Nothing of it reaches the machine it was made from. */
  async delete(sandboxId: string, options: RequestOptions = {}): Promise<void> {
    await this.#core.send({ method: "DELETE", path: `/v1/sandboxes/${id(sandboxId, "sandboxId")}`, options });
  }

  async #machineId(from: string, options: RequestOptions): Promise<string> {
    if (MACHINE_ID.test(from)) return from;
    const found: Machine[] = [];
    for await (const m of this.#machines.list({}, options)) if (m.name === from) found.push(m);
    if (found.length === 0) throw new WheelmachineError(`no machine of yours is named "${from}": give its id (m_...) or its exact name`);
    if (found.length > 1) throw new WheelmachineError(`more than one machine is named "${from}": give its id (m_...)`);
    return found[0]!.id;
  }
}

export class Jobs {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** Starts a command in a machine (or a sandbox) and leaves it running, with no time limit: `{ command: [...] }` or `{ shell: "..." }`. Read it with `get`. A retry never starts two. */
  async start(machineId: string, params: JobStartParams, options: CreateOptions = {}): Promise<WithResponse<Job>> {
    if ((params.command === undefined) === (params.shell === undefined)) throw new TypeError("give command (a list of words) or shell (a line for sh), one of the two");
    const { data, info } = await this.#core.json<Job>({
      method: "POST", path: `/v1/machines/${id(machineId, "machineId")}/jobs`, json: given(params) ?? {}, idempotencyKey: await keyFor(options), options,
    });
    return withResponse(data ?? ({} as Job), info);
  }

  /** A job, and a part of its log. With `wait_s` (at most 600) it waits for the job to end first, then answers as it stands. */
  async get(machineId: string, jobId: string, params: JobGetParams = {}, options: RequestOptions = {}): Promise<WithResponse<JobRead>> {
    const query: Array<[string, string]> = [];
    if (params.offset !== undefined) query.push(["offset", String(params.offset)]);
    if (params.max_bytes !== undefined) query.push(["max_bytes", String(params.max_bytes)]);
    const wait = Math.min(Math.max(params.wait_s ?? 0, 0), 600);
    if (wait > 0) query.push(["wait_s", String(wait)]);
    const { data, info } = await this.#core.json<JobRead>({
      method: "GET", path: `/v1/machines/${id(machineId, "machineId")}/jobs/${id(jobId, "jobId")}`, query, options,
    });
    return withResponse(data ?? ({} as JobRead), info);
  }

  /** A machine's jobs, the newest first, at most 100. */
  async list(machineId: string, options: RequestOptions = {}): Promise<Job[]> {
    const { data } = await this.#core.json<Page<Job>>({ method: "GET", path: `/v1/machines/${id(machineId, "machineId")}/jobs`, options });
    return data?.data ?? [];
  }

  /** Stops a job and everything it started. One that has ended is answered as it is. */
  async stop(machineId: string, jobId: string, options: RequestOptions = {}): Promise<WithResponse<Job>> {
    const { data, info } = await this.#core.json<Job>({ method: "POST", path: `/v1/machines/${id(machineId, "machineId")}/jobs/${id(jobId, "jobId")}/stop`, repeatable: true, options });
    return withResponse(data ?? ({} as Job), info);
  }
}

export class Files {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** A link to upload one file to `path` of a machine (or a sandbox), or with `archive` an archive unpacked into a folder: `curl -fsS -T file URL`. It works once, needs no key, and runs out; keep it out of logs. */
  async uploadLink(machineId: string, path: string, params: FileLinkParams = {}, options: RequestOptions = {}): Promise<WithResponse<FileLink>> {
    return this.#link(machineId, path, "PUT", params, options);
  }

  /** A link to download the file at `path`, or with `archive` the folder as one archive: `curl -fsS -o out URL`. It works once, needs no key, and runs out; keep it out of logs. */
  async downloadLink(machineId: string, path: string, params: FileLinkParams = {}, options: RequestOptions = {}): Promise<WithResponse<FileLink>> {
    return this.#link(machineId, path, "GET", params, options);
  }

  async #link(machineId: string, path: string, method: "GET" | "PUT", params: FileLinkParams, options: RequestOptions) {
    const { data, info } = await this.#core.json<FileLink>({
      method: "POST", path: `/v1/machines/${id(machineId, "machineId")}/transfers`, json: given({ path, method, ...params }), once: true, options,
    });
    return withResponse(data ?? ({} as FileLink), info);
  }
}
