/**
 * `client.deployments`: apps put on the internet from a repository on GitHub, GitLab or Bitbucket, the https address of
 * a public one, or files, each at a public address.
 */

import { type Core, withResponse } from "../core.js";
import { WaitTimeoutError, WaitingForApproval } from "../errors.js";
import { type FileData, fileBody } from "../files.js";
import type {
  CreateOptions,
  DeleteOptions,
  DeployAutoscaling,
  DeployAutoscalingSetOptions,
  DeployDisk,
  DeployDiskParams,
  DeployBranchList,
  DeployChange,
  DeployChangesDeploy,
  DeployEnvironment,
  DeployEnvironmentCreateParams,
  DeployBranchesParams,
  DeployDetectParams,
  DeployGuess,
  DeployImage,
  DeployImagePushParams,
  DeployLinesParams,
  DeployLog,
  DeployLogLines,
  DeployLogsParams,
  DeployRequestLines,
  DeployRequestLinesParams,
  DeployActivityParams,
  DeployAlerts,
  DeployAlertsSetParams,
  DeployChat,
  DeployChatAddParams,
  DeployChatChangeParams,
  DeployChatTest,
  DeployEvent,
  DeployGitHubParams,
  DeployJobRun,
  DeployMetrics,
  DeployMetricsParams,
  DeployProjectMetricsParams,
  DeployName,
  DeployProject,
  DeployProjectCreateParams,
  DeployProjectUpdateParams,
  DeployPushHook,
  DeployRepo,
  DeployReposParams,
  DeployRules,
  DeployRun,
  DeployScalingSetParams,
  DeployServiceCreateParams,
  DeployStageParams,
  DeployTemplate,
  DeployVar,
  DeployVarAddParams,
  DeployVarChangeParams,
  DeployVarRemoveParams,
  Deployment,
  DeploymentCreateParams,
  DeploymentListParams,
  DeploymentUpdateParams,
  DeploymentWaitParams,
  Domain,
  MachineRequest,
  Page,
  RedeployOptions,
  RequestOptions,
  ResponseInfo,
  SendFilesOptions,
  TCPPort,
  TCPPortAddParams,
  TCPPortList,
  WithResponse,
} from "../types.js";
import { PageIterator } from "../pagination.js";
import { given, id, keyFor } from "./shared.js";

const UPLOAD_RULE = "upload_limit_mb is a whole number of MB from 1 to 512, or 0 for none but the 512 MB every request has";

/** The settings given, their upload limit checked before anything is sent, in the API's own words. */
function uploadChecked<T extends { upload_limit_mb?: number }>(params: T): T {
  const mb = params.upload_limit_mb;
  if (mb !== undefined && (!Number.isInteger(mb) || mb < 0 || mb > 512)) throw new RangeError(UPLOAD_RULE);
  return params;
}

const IDLE_AFTER_RULE = "idle_after_s is from 300 (5 minutes) to 86400 (a day)";

/** The settings given, their time to wait idle before sleeping checked before anything is sent, in the API's own words. */
function idleAfterChecked<T extends { idle_after_s?: number }>(params: T): T {
  const s = params.idle_after_s;
  if (s !== undefined && (!Number.isInteger(s) || s < 300 || s > 86400)) throw new RangeError(IDLE_AFTER_RULE);
  return params;
}

const VAR_NAME = /^[A-Z_][A-Z0-9_]{0,63}$/;

/** A variable's name, as an app gets it in its environment: a secret's is written so too. */
function varName(name: string): string {
  if (typeof name !== "string" || !VAR_NAME.test(name)) {
    throw new TypeError("a variable's name is capitals, digits and _, not beginning with a digit, such as API_URL");
  }
  return name;
}

/** The deployments a variable is for, by id. */
function deploymentIds(ids: readonly string[], what: string): string[] {
  if (!Array.isArray(ids)) throw new TypeError(`${what} is a list of deployment ids, such as [deployment.id]`);
  return ids.map(String);
}

/** Watch paths as the API takes them: a list of patterns, empty for every push - one alone is no list, and is refused. */
function watchOf<T extends { watch?: readonly string[] }>(params: T): T {
  if (params.watch !== undefined && (!Array.isArray(params.watch) || !params.watch.every((p) => typeof p === "string"))) {
    throw new TypeError('watch is a list of file patterns, such as ["api/**", "!**/*.md"]');
  }
  return params;
}

/** The deploy news a chat takes, as a list of their names: one name alone is no list, and is refused. */
function chatNews(news: readonly string[] | undefined): string[] | undefined {
  if (news === undefined) return undefined;
  if (!Array.isArray(news) || !news.every((n) => typeof n === "string" && n !== "")) {
    throw new TypeError('news is a list of deploy news, such as ["deploy_live", "deploy_fails"]');
  }
  return [...news];
}

/** Throws WaitingForApproval for an agent's call on Deploy its account's rules hold: answered 202 with a request. */
function held(data: unknown, info: ResponseInfo): void {
  if (info.status === 202 && typeof data === "object" && data !== null && (data as { object?: unknown }).object === "request") {
    throw new WaitingForApproval(withResponse(data as MachineRequest, info));
  }
}

/** A page of Deploy's activity, and what waits for the reader to decide. */
type ActivityPage = { items: DeployEvent[]; next: string | null; waiting: MachineRequest[] };

/**
 * Deploy's activity, page after page as it is iterated, and `waiting()`: the agents' calls waiting that you may decide, as
 * its first page says them.
 */
export class DeployActivityPages extends PageIterator<DeployEvent> {
  readonly #first: (after: null) => Promise<ActivityPage>;
  readonly #seen: { waiting: MachineRequest[] | null };

  /** @internal */
  constructor(fetch: (after: string | null) => Promise<ActivityPage>) {
    const seen: { waiting: MachineRequest[] | null } = { waiting: null };
    super(async (after) => {
      const page = await fetch(after);
      if (after === null) seen.waiting = page.waiting;
      return page;
    });
    this.#first = fetch;
    this.#seen = seen;
  }

  /**
   * The agents' calls on Deploy waiting that you may decide, signed in to the dashboard, the newest first: at most 20, and
   * none to a key. The first page is asked for here when it is not yet.
   */
  async waiting(): Promise<MachineRequest[]> {
    if (this.#seen.waiting === null) this.#seen.waiting = (await this.#first(null)).waiting;
    return [...this.#seen.waiting];
  }
}

/** The longest the API waits in one call for a run to end. */
const LONGEST_HOLD_S = 600;

/**
 * How long files going up are given, by default, in milliseconds: the hour the API gives them, and a margin. A call's
 * timeout covers the whole of it, even while its bytes are moving, and 500 MB on a slow line takes a while.
 */
const SEND_FILES_MS = 65 * 60 * 1000;

/**
 * How long files wait by default for the deployment to be ready for them, in seconds, and how often it is looked at, in
 * milliseconds.
 */
const READY_TIMEOUT_S = 600;
const READY_POLL_MS = 2000;

// A deployment's disk's own route.
function diskPath(projectId: string, deploymentId: string): string {
  return `/v1/deploy/projects/${id(projectId, "projectId")}/services/${id(deploymentId, "deploymentId")}/disk`;
}

/**
 * A size by its ID as the API takes it, its plan's - `{ plan: { size: "standard-2x-512mb" } }` - said once, never with `cpus` or
 * `type`: no plan is sent where no size is said, as 0.1.5 sent none.
 */
function sizedAs<T extends { size?: string; cpus?: number; type?: string }>(params: T): Omit<T, "size"> & { plan?: { size: string } } {
  const { size, ...rest } = params;
  if (size === undefined) return rest;
  if (typeof size !== "string" || size === "") throw new TypeError("size is a size's ID, as client.sizes() lists them under deploy, such as standard-2x-512mb");
  if (params.cpus !== undefined || params.type !== undefined) throw new TypeError("say its size once: size, cpus or type");
  return { ...rest, plan: { size } };
}

/** A health check timeout as it is made with: 0 is none, left out. */
function madeWith<T extends { health_timeout_s?: number }>(params: T): T {
  return params.health_timeout_s === 0 ? { ...params, health_timeout_s: undefined } : params;
}

/** ...and as it is changed: 0 turns it off, as null does. */
function changedWith<T extends { health_timeout_s?: number | null }>(params: T): T {
  return params.health_timeout_s === 0 ? { ...params, health_timeout_s: null } : params;
}

function query(params: object): [string, string][] | undefined {
  const out = Object.entries(params)
    .filter(([, v]) => v !== undefined && v !== "")
    .map(([k, v]): [string, string] => [k, String(v)]);
  return out.length > 0 ? out : undefined;
}

/**
 * `client.deployments`: apps put on the internet, each at a public address. A call that changes something throws
 * WaitingForApproval where an agent's call waits for a person's OK under its account's rules (`rules()`).
 */
export class Deployments {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /**
   * Makes a deployment and begins its first run, which goes on after this answer: `wait()` follows it. Its code comes
   * from a repository of one of your connections (`source: { connection, repo }`), a public repository's https address
   * (`source: { url }`), files (`source: { upload: true }`, then `sendFiles()`), or a template of one service (`template`,
   * an id from `templates()`), whose files are sent for you - one of several services makes a project:
   * `createProject({ name, template })` - or it is an image ready in a registry (`source: { image }`, a private one with
   * `username` and `password_secret`). `dockerfile` builds code from the Dockerfile at that path in it. Both are
   * refused while `deploy_images` in `client.sizes()` is not open. `start` is what
   * starts it, with its port in `$PORT` and `HOST` as 0.0.0.0, and `port` the port it listens on: both are needed but for a
   * template, which says them - and its build and its name - where they are left out, and for an image or code built from
   * its Dockerfile, which runs its image's own command on the port its image says; `detect()` suggests them. Its size is
   * `size`, by its ID, `cpus` for one of Ultra's, or `type`, one of its team's; where none is said, the smallest size that
   * fits what it is: Standard CPU 2X · 512 MB for most, more for a build that needs more, as `detect()` says in `size`. It is
   * charged by the second while it runs, as its size is priced: an app runs all the time unless `keep_awake` is false, when it
   * sleeps once nobody has visited for 30 minutes - or `idle_after_s` seconds, from 300 to 86400 - and its app is quiet, and
   * its next visit wakes it. Its builds are free until the first version is live, up to 3 hours a day for the account; after
   * that, new versions build beside the live one. A retry after a lost connection never makes two.
   */
  async create(params: DeploymentCreateParams, options: CreateOptions = {}): Promise<WithResponse<Deployment>> {
    return this.#write({
      method: "POST",
      path: "/v1/deployments",
      json: given(madeWith(uploadChecked(idleAfterChecked(watchOf(sizedAs(params)))))),
      idempotencyKey: await keyFor(options),
      options,
    });
  }

  /** The deployments you see, the newest first, each with its current or last run. */
  async list(params: DeploymentListParams = {}, options: RequestOptions = {}): Promise<Deployment[]> {
    const { data } = await this.#core.json<Page<Deployment>>({ method: "GET", path: "/v1/deployments", query: query(params), options });
    return data?.data ?? [];
  }

  async get(deploymentId: string, options: RequestOptions = {}): Promise<WithResponse<Deployment>> {
    return this.#object({ method: "GET", path: `/v1/deployments/${id(deploymentId, "deploymentId")}`, options });
  }

  /**
   * Your deploy projects, the newest first: each app you deploy, its deployments its services - with its Production's
   * state and address, its last deploy and what it came to this month.
   */
  async projects(options: RequestOptions = {}): Promise<DeployProject[]> {
    const { data } = await this.#core.json<Page<DeployProject>>({ method: "GET", path: "/v1/deploy/projects", options });
    return data?.data ?? [];
  }

  /**
   * One deploy project (`dpj_...`), with its environments, its deployments as `get()` shows each, the instances they have
   * now and its settings.
   */
  async project(projectId: string, options: RequestOptions = {}): Promise<WithResponse<DeployProject>> {
    return this.#object({ method: "GET", path: `/v1/deploy/projects/${id(projectId, "projectId")}`, options });
  }

  /**
   * Makes a deploy project, in its Production environment, and gives it its name's address at once:
   * `https://<name>.run.wheelmachine.ai` where that is free, else the name with four letters or digits after it
   * (`checkName()` says which beforehand). Its place is set once. Without `template` it is empty, and stays so until
   * `addService()` or `deleteProject()`. With `template`, an id from `templates()`, it is made with the template's services,
   * each deployed at once, each counted as one of your deployments, and each given the variables that wire it to the
   * others, such as `API_URL` as `${{api.ADDRESS}}`: the one way to deploy a template of several services. With `blocks`, in
   * place of a template, it is made of up to five blocks at once - a `frontend`, a `backend`, a `worker`, a `job` - each from
   * a template whose `block` is its kind, or empty: an empty block is `waiting_for_code`, nothing of it runs or is charged,
   * and it deploys its files once `sendFiles()` sends them, starting as they say. Each is wired to the others by their
   * addresses: the frontend's, the worker's and the job's `API_URL` is the backend's, the backend's `WEB_ORIGIN` the
   * frontend's. Database blocks open later. A retry after a lost connection never makes two.
   */
  async createProject(params: DeployProjectCreateParams, options: CreateOptions = {}): Promise<WithResponse<DeployProject>> {
    return this.#write({
      method: "POST",
      path: "/v1/deploy/projects",
      json: given(params),
      idempotencyKey: await keyFor(options),
      options,
    });
  }

  /**
   * Puts a deploy project on GitHub: a repository made for it in the GitHub account its connection is installed on - named
   * after it unless `name` says, private unless `private` is false - with a folder for each of its services (`web/`, `api/`,
   * ...): a service from a template gets the template's files there, any other a `README.md` saying its code goes there.
   * Each service then deploys from its folder, and a push to it deploys it; one waiting for its code says so in `needs`.
   * Where the app on GitHub sees only the repositories chosen for it, and not the new one, it is refused saying to add it
   * there: called again once it is, it carries on in the repository it made. A repository of that name that is there
   * already is never used. Only the person who deployed the project's services does it, and in an organisation only as an
   * owner, an admin or a full manager of its team. The key needs `cloud:projects:write` as well; a full manager does it signed in to the
   * dashboard instead. Refused until it opens (`deploy_github` in `client.sizes()`).
   */
  async putOnGitHub(projectId: string, params: DeployGitHubParams = {}, options: CreateOptions = {}): Promise<WithResponse<DeployProject>> {
    return this.#write({
      method: "POST",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/github`,
      json: given(params),
      idempotencyKey: await keyFor(options),
      options,
    });
  }

  /**
   * Adds a service to a deploy project: it takes what `create()` takes but `project`, and it runs in its project's team
   * and place. Its code comes from a repository and its branch - with `root`, one folder of it, such as
   * `apps/web`, for a repository of several apps - from files (`source: { upload: true }`), or from a template of one
   * service; or it is an image ready in a registry (`source: { image }`), or code built from its `dockerfile`, as
   * `create()` takes them: it runs its image's own command on the port its image says, where `start` and `port` are left
   * out. It joins the project's Production. Where Production has no service yet, it is deployed at once, as `create()`
   * deploys one. Where it has, the service waits for Deploy: its `state` is `waiting_for_deploy`, and a change of kind
   * `add` waits in `changes()`. Nothing of it runs, and nothing is charged, until `apply()`; `discard()` of that change
   * deletes it. A service of files gets its files once Deploy has begun its first run. No two services of a project have
   * the same name, since a variable names another service by it (`${{api.ADDRESS}}`). `kind` says how it runs, as
   * `create()`'s `runs_as` does: `app` (the default), `worker` or `job`, a job with its `schedule` and `time_limit_s`; a
   * template says its own. The first app of Production is reached at its project's address, every other app at its own name
   * and its project's, `https://api-shop.run.wheelmachine.ai`; a worker or a job has no address. `reach` is what it can
   * reach of the internet, as `create()` takes it: its own, whatever the project's other services reach - everything, for
   * now, for one run from an image. Its size - `size`, `cpus` or `type` - is as `create()` takes it. A retry after a
   * lost connection never makes two.
   */
  async addService(projectId: string, params: DeployServiceCreateParams, options: CreateOptions = {}): Promise<WithResponse<Deployment>> {
    return this.#write({
      method: "POST",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/services`,
      json: given(madeWith(uploadChecked(idleAfterChecked(watchOf(sizedAs(params)))))),
      idempotencyKey: await keyFor(options),
      options,
    });
  }

  /**
   * Deletes a deploy project and everything in it: each of its deployments, as `delete()` deletes one - with all its
   * files - its previews too, and its environments. It cannot be undone. Refused, and nothing deleted, unless you may
   * delete each of its deployments - and, where one has a disk, unless `confirm` is the project's name.
   */
  async deleteProject(projectId: string, options: DeleteOptions = {}): Promise<void> {
    const { confirm, ...rest } = options;
    await this.#write({
      method: "DELETE",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}`,
      query: confirm ? [["confirm", confirm]] : undefined,
      options: rest,
    });
  }

  /**
   * A deploy project's environments you see, Production first: each copy of it and each pull request's preview, with the
   * services of it you see and the address its first app answers at.
   */
  async environments(projectId: string, options: RequestOptions = {}): Promise<DeployEnvironment[]> {
    const { data } = await this.#core.json<Page<DeployEnvironment>>({
      method: "GET",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/environments`,
      options,
    });
    return data?.data ?? [];
  }

  /** One environment of a deploy project (`den_...`). */
  async environment(projectId: string, environmentId: string, options: RequestOptions = {}): Promise<WithResponse<DeployEnvironment>> {
    return this.#object({
      method: "GET",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/environments/${id(environmentId, "environmentId")}`,
      options,
    });
  }

  /**
   * Copies a deploy project's Production - or the environment `from` names (`den_...`) - into a new environment, made whole:
   * every service of it, with its settings, its plain variables and its secrets by name, deployed at once from the version
   * live in the service it copies, nothing fetched or built; `wait()` follows each of its `services`, and one with nothing
   * live waits for Deploy. Its first app answers at an address of its own, `https://staging-shop.run.wheelmachine.ai`; it has
   * no domain, and the environment it copies is left as it is. Each service of it is charged as every service is, and it
   * counts as one of the copies and previews you have at once. A retry after a lost connection never makes two.
   */
  async createEnvironment(
    projectId: string,
    params: DeployEnvironmentCreateParams,
    options: CreateOptions = {},
  ): Promise<WithResponse<DeployEnvironment>> {
    return this.#write({
      method: "POST",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/environments`,
      json: given(params),
      idempotencyKey: await keyFor(options),
      options,
    });
  }

  /**
   * Deletes an environment of a deploy project but its Production - which goes only with `deleteProject()` - with every
   * service of it and all their files: its addresses answer nothing from then on. It cannot be undone. Refused, and nothing
   * deleted, unless you may delete each of its services.
   */
  async deleteEnvironment(projectId: string, environmentId: string, options: RequestOptions = {}): Promise<void> {
    await this.#write({
      method: "DELETE",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/environments/${id(environmentId, "environmentId")}`,
      options,
    });
  }

  /**
   * Every template, in the order to show them: those you can deploy now (`create({ template })`), each with how it builds and
   * starts; those of several services, each with its `services`, which make a project (`createProject({ name, template })`);
   * and those that open later, each with why.
   */
  async templates(options: RequestOptions = {}): Promise<DeployTemplate[]> {
    const { data } = await this.#core.json<Page<DeployTemplate>>({ method: "GET", path: "/v1/deploy/templates", options });
    return data?.data ?? [];
  }

  /**
   * Whether a deploy project made now with this name would be reached at it, and if not, why, in words to show as they
   * are. It never says whose project has a name.
   */
  async checkName(name: string, options: RequestOptions = {}): Promise<WithResponse<DeployName>> {
    return this.#object({ method: "GET", path: `/v1/deploy/names/${id(name, "name")}`, options });
  }

  /**
   * The changes that wait for Deploy in a deploy project, and those being deployed, the oldest first: of one environment
   * (`den_...`) alone, if one is given. A command's value shows only to whoever reads the deployment's commands.
   */
  async changes(projectId: string, environment?: string, options: RequestOptions = {}): Promise<DeployChange[]> {
    const { data } = await this.#core.json<Page<DeployChange>>({
      method: "GET",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/changes`,
      query: environment ? [["environment", environment]] : undefined,
      options,
    });
    return data?.data ?? [];
  }

  /**
   * Keeps changes of a deployment of the project to wait for Deploy (`apply()`), rather than make them at once as
   * `update()` does: the same checks, and the same refusals. Each setting given is a change of its own; one given what is
   * live now takes back its change that waits. `remove: true`, given alone, deletes the deployment at Deploy - for one with a
   * disk, whose files go with it, with its name in `confirm`; `remove: false` takes that back. Answers the deployment's
   * changes.
   */
  async stage(projectId: string, deploymentId: string, params: DeployStageParams, options: RequestOptions = {}): Promise<DeployChange[]> {
    const { confirm, ...changes } = uploadChecked(params);
    const { data } = await this.#write<Page<DeployChange>>({
      method: "PATCH",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/services/${id(deploymentId, "deploymentId")}`,
      query: confirm ? [["confirm", confirm]] : undefined,
      json: given(changedWith(watchOf(sizedAs(changes)))),
      options,
    });
    return data ?? [];
  }

  /**
   * A deployment's disk: where its code finds it, its size, and how much is on it - measured as it is asked, while it runs,
   * with a key that runs commands. Refused (`NotFoundError`) where it has none.
   */
  async disk(projectId: string, deploymentId: string, options: RequestOptions = {}): Promise<WithResponse<DeployDisk>> {
    return this.#object({ method: "GET", path: diskPath(projectId, deploymentId), options });
  }

  /**
   * Gives a deployment of the project a disk, or changes its path or its size: what is left out stays as it is - for a new
   * one, `/data` and 5 GB (1 to 10). Its code finds it at `path` and in `$DATA_DIR`, and its files are kept through every
   * deploy, rollback, restart and crash, and while it sleeps; its size comes out of the deployment's own space, at no other
   * price. It applies at once: its app is started again with it where it runs - while its app is paused, as it next starts,
   * `applied` false until then. A deployment with a disk runs one instance,
   * so one with more, or whose scaling's `max` is over 1, is refused (`ConflictError`); each new version of it starts in
   * place of the live one, whose address answers nothing for that moment. A preview gets an empty disk of its own.
   */
  async setDisk(projectId: string, deploymentId: string, params: DeployDiskParams = {}, options: RequestOptions = {}): Promise<WithResponse<DeployDisk>> {
    return this.#write({ method: "PUT", path: diskPath(projectId, deploymentId), json: given(params), repeatable: true, options });
  }

  /**
   * Deletes a deployment's disk with every file on it, which cannot be undone: `confirm` is the deployment's name. Where its
   * app runs, it is started again without it at once; while its app is paused, its files are deleted as it next starts.
   * Answers the disk removed: `applied` says which.
   */
  async removeDisk(projectId: string, deploymentId: string, confirm: string, options: RequestOptions = {}): Promise<WithResponse<DeployDisk>> {
    if (!confirm) throw new TypeError("confirm is the deployment's name: every file on its disk is deleted");
    return this.#write({ method: "DELETE", path: diskPath(projectId, deploymentId), query: [["confirm", confirm]], options });
  }

  /**
   * Adds an instance to a deployment of the project, at once: another copy of its live version at its address, built from
   * the same commit with the same variables and secrets, which takes requests once it answers. A deployment runs at most 10,
   * and sleeps only while it runs one; each is charged as the first is. Refused (`ConflictError`) with no live version yet, at
   * 10, or when another cannot be added just now. Answers the deployment: `instances` says how many answer.
   */
  async addInstance(projectId: string, deploymentId: string, options: RequestOptions = {}): Promise<WithResponse<Deployment>> {
    return this.#object({
      method: "POST",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/services/${id(deploymentId, "deploymentId")}/instances`,
      json: { add: 1 },
      once: true,
      options,
    });
  }

  /**
   * Takes the newest instance away from a deployment of the project, at once: what it was answering finishes first. Refused
   * (`ConflictError`) where it runs one alone. Answers the deployment.
   */
  async removeInstance(projectId: string, deploymentId: string, options: RequestOptions = {}): Promise<WithResponse<Deployment>> {
    return this.#object({
      method: "POST",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/services/${id(deploymentId, "deploymentId")}/instances`,
      json: { remove: 1 },
      once: true,
      options,
    });
  }

  /**
   * Sets how a deployment of the project scales by itself, at once - what is left out stays as it is: `min` and `max`, its
   * fewest and most instances (`min` from 1, `max` from `min` to 3 more than it - up to 3 extra instances, the most for now -
   * and 10 at most), and `budget`, what the instances added when it is busy may come to in a calendar month (UTC), 5 to 200
   * in the account's currency, to the cent. Between the two it adds instances by itself when it is busy, as many at once as
   * carry it - 16 requests or more on their way to each over the last 10 seconds, looked at every 2 seconds, or its instances'
   * average CPU at 70% or more in each of the last 2 whole minutes - and gives back what it no longer needs when it is quiet
   * for 5 minutes; once those it added would pass the budget, those stop until the next month or a higher budget. With its
   * project's autoscaling switch on (`setAutoscaling()`), it runs from `min` up to `max` once its scaling is set here - up to
   * 100 instances where it never was - and `budget` does not apply while it is on. One that sleeps when idle scales the same
   * way: it sleeps only while it runs one instance, and may sleep again once it is back at one.
   * Only the person who deployed it can. Refused (`BadRequestError`) for a worker or a scheduled job, which run as one
   * instance; and (`ConflictError`) where `min` or `max` over 1 would have one with a disk run more, as it runs one
   * instance. Answers the deployment: `scaling` says how it scales.
   */
  async setScaling(
    projectId: string,
    deploymentId: string,
    params: DeployScalingSetParams,
    options: RequestOptions = {},
  ): Promise<WithResponse<Deployment>> {
    const json = given({ min: params?.min, max: params?.max, budget: params?.budget });
    if (json === undefined) throw new TypeError("give min, max, budget, or more than one");
    for (const name of ["min", "max"] as const) {
      const n = json[name];
      if (n !== undefined && (typeof n !== "number" || !Number.isInteger(n) || n < 1)) {
        throw new RangeError(`${name} is a number of instances, from 1`);
      }
    }
    if (json.budget !== undefined) {
      if (typeof json.budget !== "number" || !(json.budget >= 5 && json.budget <= 200)) {
        throw new RangeError("budget is an amount from 5 to 200 in the account's currency");
      }
      json.budget = Math.round(json.budget * 100) / 100;
    }
    return this.#write({
      method: "PUT",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/services/${id(deploymentId, "deploymentId")}/scaling`,
      json,
      options,
    });
  }

  /**
   * A deploy project's autoscaling switch: whether it is on, what it does to each of its services, and what they cost an hour -
   * each instance, and all of them at their most.
   */
  async autoscaling(projectId: string, options: RequestOptions = {}): Promise<WithResponse<DeployAutoscaling>> {
    return this.#object({ method: "GET", path: `/v1/deploy/projects/${id(projectId, "projectId")}/autoscaling`, options });
  }

  /**
   * Turns a deploy project's autoscaling switch on or off, and answers it as it is then. On, each of its web services gets more
   * instances when busy, within seconds, and fewer when quiet, up to 100 - up to its own most, where its scaling was set
   * (`setScaling()`) - each charged by the second while it runs, at its size's price - and one is added only while the
   * account's credit covers an hour of it; a worker, a scheduled job and a service with a disk stay at one. On takes the code
   * we e-mail its person, as `confirmCode`: without one it is refused (a
   * PermissionDeniedError with code `confirm_required`, its `confirm` saying what for), and the code is sent with
   * `client.confirmCodes.send(error.confirm)`. Off takes none, and gives back at once what the switch added. Only the person
   * who deployed it can.
   */
  async setAutoscaling(projectId: string, on: boolean, options: DeployAutoscalingSetOptions = {}): Promise<WithResponse<DeployAutoscaling>> {
    if (typeof on !== "boolean") throw new TypeError("on is true or false");
    return this.#write({
      method: "PUT",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/autoscaling`,
      json: { on },
      confirmCode: options.confirmCode,
      options,
    });
  }

  /**
   * Runs a scheduled job of the project now, once: its live version's start command, whatever its schedule says. Answers as
   * the run begins; `jobRuns()` says how it goes. One run goes at a time: while one goes it is refused (`ConflictError`), as it
   * is for what is not a scheduled job, and before it has a live version. A run still going at its time limit is stopped.
   * Only the person who deployed it can. A retry after a lost connection never runs it twice.
   */
  async runJob(projectId: string, deploymentId: string, options: CreateOptions = {}): Promise<WithResponse<DeployJobRun>> {
    return this.#write({
      method: "POST",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/services/${id(deploymentId, "deploymentId")}/runs`,
      idempotencyKey: await keyFor(options),
      options,
    });
  }

  /**
   * A scheduled job's last 50 runs, the newest first: why each ran, and who ran it by hand; when it began and ended; its exit
   * code; how long it took; and the end of what it printed, to whoever may run its commands. Empty for what is not a scheduled
   * job.
   */
  async jobRuns(projectId: string, deploymentId: string, options: RequestOptions = {}): Promise<DeployJobRun[]> {
    const { data } = await this.#core.json<Page<DeployJobRun>>({
      method: "GET",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/services/${id(deploymentId, "deploymentId")}/runs`,
      options,
    });
    return data?.data ?? [];
  }

  /**
   * Discards a change that waits for Deploy: that of a service added (`add`) deletes the service, which never ran. One being
   * deployed is not discarded (`ConflictError`).
   */
  async discard(projectId: string, changeId: string, options: RequestOptions = {}): Promise<void> {
    await this.#write({ method: "DELETE", path: `/v1/deploy/projects/${id(projectId, "projectId")}/changes/${id(changeId, "changeId")}`, options });
  }

  /**
   * Presses Deploy: every change that waits in the environment (`den_...`; Production when none is given) is applied.
   * Each deployment with changes is deployed once, with all of them, its new version starting beside the live one; a
   * service added begins its first run; one to be removed is deleted. Where a run fails, the live version stays as it was
   * and its changes wait again. `wait()` follows each run. A call that may have reached the API is not sent again.
   */
  async apply(projectId: string, environment?: string, options: RequestOptions = {}): Promise<WithResponse<DeployChangesDeploy>> {
    return this.#write({
      method: "POST",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/deploy`,
      json: environment ? { environment } : undefined,
      once: true,
      options,
    });
  }

  /**
   * The variables a deploy project's deployments get as their apps start, in one environment (`den_...`; Production when none
   * is given): one a name and what it is, with the deployments that get it so. A plain value shows as it is - one that names
   * another service, such as `${{api.ADDRESS}}`, with what it names (`references`) and what it would be deployed as now
   * (`resolved`); a secret by its name alone, from Secrets, never its value. One a change waits for shows as it will be
   * (`change`).
   */
  async variables(projectId: string, environment?: string, options: RequestOptions = {}): Promise<DeployVar[]> {
    const { data } = await this.#core.json<Page<DeployVar>>({
      method: "GET",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/vars`,
      query: environment ? [["environment", environment]] : undefined,
      options,
    });
    return data?.data ?? [];
  }

  /**
   * Gives a variable to the deployments `used_by` names - added, or changed where one gets it otherwise - each a change that
   * waits for Deploy (`apply()`). Give one of `value`, a plain value; `from_secrets: true`, the secret of the same name from
   * Secrets, whose value is never sent here; or `set_by`, a deployment of the same environment whose address it is. A plain
   * value may name another service of the environment, as `DeployVarAddParams` says (`${{api.ADDRESS}}`). Answers the
   * variable's changes.
   */
  async addVariable(projectId: string, name: string, params: DeployVarAddParams, options: RequestOptions = {}): Promise<DeployChange[]> {
    const { data } = await this.#write<Page<DeployChange>>({
      method: "POST",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/vars`,
      json: given({ name: varName(name), ...params, used_by: deploymentIds(params.used_by, "used_by") }),
      repeatable: true,
      options,
    });
    return data ?? [];
  }

  /**
   * Changes a variable, each change waiting for Deploy: what it is - `value`, `from_secrets` or `set_by` - for every
   * deployment that gets it; and, given, which deployments get it (`used_by`): those named get it, the others that do no
   * longer. One given what is live takes its change back. A plain value may name another service, as `addVariable()` says.
   * Answers the variable's changes.
   */
  async changeVariable(projectId: string, name: string, params: DeployVarChangeParams, options: RequestOptions = {}): Promise<DeployChange[]> {
    const usedBy = params.used_by === undefined ? undefined : deploymentIds(params.used_by, "used_by");
    const { data } = await this.#write<Page<DeployChange>>({
      method: "PATCH",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/vars/${varName(name)}`,
      json: given({ ...params, used_by: usedBy }),
      options,
    });
    return data ?? [];
  }

  /**
   * Takes a variable from every deployment that gets it - or from the one `service` names - as a change that waits for
   * Deploy: its app keeps it until then. One that only waited to be added is let go at once. Answers the variable's changes.
   */
  async removeVariable(projectId: string, name: string, params: DeployVarRemoveParams = {}, options: RequestOptions = {}): Promise<DeployChange[]> {
    const { data } = await this.#write<Page<DeployChange>>({
      method: "DELETE",
      path: `/v1/deploy/projects/${id(projectId, "projectId")}/vars/${varName(name)}`,
      query: query(params),
      options,
    });
    return data ?? [];
  }

  /**
   * What was done to your deploy projects - each deploy, roll back, change, delete, push, preview and domain - the newest
   * first, page after page as it is iterated: who did it (a person, an agent you connected by its name, or Wheelmachine),
   * what, and how it went - for an agent's, the rule it met and who approved it. `project` is one project's id; `who` is
   * `"people"` or `"agents"` for theirs alone; `search` keeps the events whose words hold it; `limit` is how many come in
   * each page (1 to 100). Its `waiting()` is the agents' calls waiting that you may decide, signed in to the dashboard:
   * none to a key.
   */
  activity(params: DeployActivityParams = {}, options: RequestOptions = {}): DeployActivityPages {
    const base: Array<[string, string]> = [];
    for (const k of ["project", "who", "search"] as const) {
      const v = params[k];
      if (v !== undefined) base.push([k, v]);
    }
    if (params.limit !== undefined) base.push(["limit", String(params.limit)]);
    return new DeployActivityPages(async (after) => {
      const query: Array<[string, string]> = after === null ? base : [...base, ["after", after]];
      const { data } = await this.#core.json<Page<DeployEvent> & { waiting?: MachineRequest[] }>({ method: "GET", path: "/v1/deploy/activity", query, options });
      return { items: data?.data ?? [], next: data?.next || null, waiting: data?.waiting ?? [] };
    });
  }

  /**
   * What agents may do on Deploy by themselves in your account, rule by rule - `alone`, `ask` (each call waits for a
   * person's OK) or `never` - as it was set, else the default. A person sets them signed in to the dashboard; a key acts as
   * its person, and meets none.
   */
  async rules(options: RequestOptions = {}): Promise<WithResponse<DeployRules>> {
    return this.#object({ method: "GET", path: "/v1/deploy/rules", options });
  }

  /**
   * Changes its settings. Its name changes at once, as do `keep_awake`, `idle_after_s` - its app not started again -
   * `upload_limit_mb` and `watch` - its watch paths, in place of those it has, `[]` for every push; its branch, commands,
   * port and health check timeout (`health_timeout_s`, 0 or null turning it off) apply from its next run, as does its command
   * before each new version starts (`before_start`, empty for none). `previews: false` deletes its previews. Its `size`, by
   * its ID, changes by a run that starts at once: it moves there while its live version serves on, and it is charged at the
   * new size by the second from then. Only the person who deployed it can.
   */
  async update(deploymentId: string, params: DeploymentUpdateParams, options: RequestOptions = {}): Promise<WithResponse<Deployment>> {
    return this.#write({
      method: "PATCH",
      path: `/v1/deployments/${id(deploymentId, "deploymentId")}`,
      json: given(changedWith(uploadChecked(idleAfterChecked(watchOf(sizedAs(params)))))),
      options,
    });
  }

  /**
   * Changes a deploy project's settings, at once: its protection from floods of requests (off until turned on), and whether pushes deploy it and
   * pull requests get previews, set on each of its deployments that can take them. `pushes.previews: false` deletes its
   * previews. Only the person who deployed it can.
   */
  async updateProject(projectId: string, params: DeployProjectUpdateParams, options: RequestOptions = {}): Promise<WithResponse<DeployProject>> {
    const perMinute = params.protection?.per_minute;
    if (perMinute !== undefined && (!Number.isInteger(perMinute) || perMinute < 100 || perMinute > 10000 || perMinute % 100 !== 0)) {
      throw new RangeError("per_minute is 100 to 10,000, in steps of 100");
    }
    const attack = params.protection?.under_attack;
    if (attack !== undefined && typeof attack !== "boolean") throw new TypeError("under_attack is true or false");
    const json = given({ protection: given(params.protection ?? {}), pushes: given(params.pushes ?? {}) });
    if (json === undefined) throw new TypeError("say what to change: protection or pushes");
    return this.#write({ method: "PATCH", path: `/v1/deploy/projects/${id(projectId, "projectId")}`, json, options });
  }

  /** A deploy project's alerts, each on or off, and the e-mail addresses they go to: its holder's until they are set. */
  async alerts(projectId: string, options: RequestOptions = {}): Promise<WithResponse<DeployAlerts>> {
    return this.#object({ method: "GET", path: `/v1/deploy/projects/${id(projectId, "projectId")}/alerts`, options });
  }

  /**
   * Turns a deploy project's alerts on or off, at once - those left out stay as they are - and with `send_to` sets where
   * they go, in place of where they went: each the e-mail address someone in the account who sees the project signs in
   * with. An empty list sends them nowhere. Only the person who deployed it can.
   */
  async setAlerts(projectId: string, params: DeployAlertsSetParams, options: RequestOptions = {}): Promise<WithResponse<DeployAlerts>> {
    const alerts = given(params.alerts ?? {});
    for (const [name, on] of Object.entries(alerts ?? {})) {
      if (typeof on !== "boolean") throw new TypeError(`${name} is true or false`);
    }
    let sendTo: Array<{ kind: "email"; to?: string; person?: string; on: boolean }> | undefined;
    if (params.send_to !== undefined) {
      if (!Array.isArray(params.send_to)) throw new TypeError("send_to is a list of addresses");
      if (params.send_to.length > 20) throw new RangeError("send_to holds at most 20 addresses");
      sendTo = params.send_to.map((x) => {
        const to = typeof x?.to === "string" && x.to !== "" ? x.to : undefined;
        const person = typeof x?.person === "string" && x.person !== "" ? x.person : undefined;
        if ((to === undefined && person === undefined) || (x.on !== undefined && typeof x.on !== "boolean")) {
          throw new TypeError("each of send_to is { to: an address } or { person: an id }, with on?: true or false");
        }
        return { kind: "email" as const, ...(to !== undefined ? { to } : {}), ...(person !== undefined ? { person } : {}), on: x.on ?? true };
      });
    }
    const json = given({ alerts, send_to: sendTo });
    if (json === undefined) throw new TypeError("say what to change: alerts or send_to");
    return this.#write({ method: "PUT", path: `/v1/deploy/projects/${id(projectId, "projectId")}/alerts`, json, options });
  }

  /**
   * The Slack and Discord channels and Telegram chats a deploy project's alerts go to, in the order they were connected, each
   * with what it takes. A webhook's address or a bot's token is never shown again: `ends` is its last 4 characters.
   */
  async chats(projectId: string, options: RequestOptions = {}): Promise<DeployChat[]> {
    const { data } = await this.#core.json<Page<DeployChat>>({ method: "GET", path: `/v1/deploy/projects/${id(projectId, "projectId")}/chats`, options });
    return data?.data ?? [];
  }

  /**
   * Sends a deploy project's alerts to a chat too: a Slack or Discord channel by the address of a webhook made in it
   * (`webhook_url`), or a Telegram chat by your own bot's token (`bot_token`) and the chat's id or a channel's @name
   * (`chat_id`; a group's id begins with -). It takes the project's alerts as their switches say, unless `alerts: false`, and
   * the deploy news in `news` whatever they say. The address or token is kept as your secrets are and never shown again.
   * Nothing is sent until something happens, or `testChat()`. Only the person who deployed the project's services can; a
   * project has at most 10.
   */
  async addChat(projectId: string, params: DeployChatAddParams, options: RequestOptions = {}): Promise<WithResponse<DeployChat>> {
    const { kind, webhook_url: webhookUrl, bot_token: botToken, chat_id: chatId, name, alerts, news } = params;
    if (kind === "slack" || kind === "discord") {
      const which = kind === "slack" ? "Slack" : "Discord";
      if (botToken !== undefined || chatId !== undefined) throw new TypeError(`a ${which} chat takes webhook_url alone, with no bot_token or chat_id`);
      if (typeof webhookUrl !== "string" || webhookUrl === "") {
        throw new TypeError(`a ${which} chat takes webhook_url: the address of a webhook made in the channel`);
      }
    } else if (kind === "telegram") {
      if (webhookUrl !== undefined) throw new TypeError("a Telegram chat takes bot_token and chat_id, with no webhook_url");
      if (typeof botToken !== "string" || botToken === "" || typeof chatId !== "string" || chatId === "") {
        throw new TypeError("a Telegram chat takes bot_token, your bot's token, and chat_id, the chat's id or a channel's @name");
      }
    } else {
      throw new TypeError("kind is slack, discord or telegram");
    }
    if (alerts !== undefined && typeof alerts !== "boolean") throw new TypeError("alerts is true or false");
    if (name !== undefined && typeof name !== "string") throw new TypeError("name is a string");
    const json = given({ kind, name, webhook_url: webhookUrl, bot_token: botToken, chat_id: chatId, alerts, news: chatNews(news) });
    return this.#write({ method: "POST", path: `/v1/deploy/projects/${id(projectId, "projectId")}/chats`, json, options });
  }

  /**
   * Changes a chat a deploy project's alerts go to (`dch_...`, as `chats()` lists it), at once - what is left out stays as it
   * is: its `name` (`""` for none), whether it takes the project's alerts (`alerts`), the deploy news it takes (`news`, in
   * place of those it took; `[]` for none), and whether it is `on`. Turned on, a chat that was paused takes what happens from
   * then on. Its kind and address stay as they were connected: take it away (`removeChat()`) and connect it again to change
   * them.
   */
  async changeChat(projectId: string, chatId: string, params: DeployChatChangeParams, options: RequestOptions = {}): Promise<WithResponse<DeployChat>> {
    if (params.alerts !== undefined && typeof params.alerts !== "boolean") throw new TypeError("alerts is true or false");
    if (params.on !== undefined && typeof params.on !== "boolean") throw new TypeError("on is true or false");
    if (params.name !== undefined && typeof params.name !== "string") throw new TypeError("name is a string");
    const json = given({ name: params.name, alerts: params.alerts, news: chatNews(params.news), on: params.on });
    if (json === undefined) throw new TypeError("say what to change: name, alerts, news or on");
    return this.#write({ method: "PATCH", path: `/v1/deploy/projects/${id(projectId, "projectId")}/chats/${id(chatId, "chatId")}`, json, options });
  }

  /** Stops sending a deploy project's alerts to a chat: it is taken away with its address or token, and nothing that waits for it is sent. */
  async removeChat(projectId: string, chatId: string, options: RequestOptions = {}): Promise<void> {
    await this.#write({ method: "DELETE", path: `/v1/deploy/projects/${id(projectId, "projectId")}/chats/${id(chatId, "chatId")}`, options });
  }

  /**
   * Sends a short test message to a chat now, whether it is on or off, and answers whether it went and, if not, why - as the
   * chat answered, or that it did not answer within 5 seconds. A failed test pauses nothing. One test a chat every 10 seconds.
   */
  async testChat(projectId: string, chatId: string, options: RequestOptions = {}): Promise<WithResponse<DeployChatTest>> {
    return this.#write({ method: "POST", path: `/v1/deploy/projects/${id(projectId, "projectId")}/chats/${id(chatId, "chatId")}/test`, options });
  }

  /**
   * Deletes it and everything of it: its files and its versions. Its address answers nothing from then on. One with a disk,
   * whose files go with it, is deleted only with its name in `confirm`.
   */
  async delete(deploymentId: string, options: DeleteOptions = {}): Promise<void> {
    const { confirm, ...rest } = options;
    await this.#write({
      method: "DELETE",
      path: `/v1/deployments/${id(deploymentId, "deploymentId")}`,
      query: confirm ? [["confirm", confirm]] : undefined,
      options: rest,
    });
  }

  /**
   * Fetches its branch as it is now - or `commit`, one its runs show, as it was - or uses its files again, and builds it.
   * A build that fails leaves the live version running. Once built, the new version starts beside the live one, which
   * goes on answering at its address until the new one answers there; one that does not answer within two minutes is
   * stopped, and the live one goes on. `wait()` follows it. A service added that waits for Deploy is refused
   * (`ConflictError`): `apply()` deploys it. A call that may have reached the API is not sent again: a deployment has one
   * run at a time.
   */
  async redeploy(deploymentId: string, options: RedeployOptions = {}): Promise<WithResponse<Deployment>> {
    const { commit, ...request } = options;
    if (commit !== undefined && (typeof commit !== "string" || commit === "")) {
      throw new TypeError("commit must be a non-empty string");
    }
    return this.#write({
      method: "POST",
      path: `/v1/deployments/${id(deploymentId, "deploymentId")}/redeploy`,
      json: commit === undefined ? undefined : { commit },
      once: true,
      options: request,
    });
  }

  /**
   * Makes an earlier version it keeps live again - the live version and the two before it, whose runs say `kept`: the
   * one `run` made (`dpr_...`), else the one live before the live one. Nothing is fetched or built: it starts beside
   * the live version, with the deployment's settings and secrets as they are now. Only the person who deployed it can.
   * `wait()` follows it. A call that may have reached the API is not sent again.
   */
  async rollback(deploymentId: string, run?: string, options: RequestOptions = {}): Promise<WithResponse<Deployment>> {
    if (run !== undefined && (typeof run !== "string" || run === "")) {
      throw new TypeError("run must be a non-empty string");
    }
    return this.#write({
      method: "POST",
      path: `/v1/deployments/${id(deploymentId, "deploymentId")}/rollback`,
      json: run === undefined ? undefined : { run },
      once: true,
      options,
    });
  }

  /**
   * Starts its live version again, as it is, with new instances: nothing is fetched or built. The new one starts beside
   * the live one, which answers every visit until the new one is checked and takes them; its run says `why` `restart`,
   * and in `rollback_to` the run whose version it starts again. Only the person who deployed it can. `wait()` follows
   * it. A call that may have reached the API is not sent again.
   */
  async restart(deploymentId: string, options: RequestOptions = {}): Promise<WithResponse<Deployment>> {
    return this.#write({
      method: "POST",
      path: `/v1/deployments/${id(deploymentId, "deploymentId")}/restart`,
      once: true,
      options,
    });
  }

  /**
   * Pushes a version of it to a registry - GitHub's, Docker Hub, your own - as a standard container image, to run wherever
   * containers run: `docker run -p 3000:3000 -e PORT=3000 ghcr.io/acme/web:1`. `to` names it with a tag, never a digest: the
   * registry gives that. The live version, or `run`'s: one it keeps, the live version and the two before it. A version of an
   * image is pushed as that image, and one built from a Dockerfile as the image its build made; code is put on a public base
   * that matches what it runs on, with its start command and its port, and none of its variables or secrets: give them where
   * it runs (`docker run -e`). A system library its app needs beyond its base may need adding. A private registry is signed
   * in to with `username` and `password_secret`, the account's secret that holds its token, by name - both, or neither. The
   * live version goes on answering throughout. Answers once it is begun, `pushing`: `image()` says how it goes. Only the
   * person who deployed it can. A call that may have reached the API is not sent again.
   */
  async pushImage(deploymentId: string, params: DeployImagePushParams, options: RequestOptions = {}): Promise<WithResponse<DeployImage>> {
    if (typeof params?.to !== "string" || params.to === "") {
      throw new TypeError("to must be a non-empty string, such as ghcr.io/acme/web:1");
    }
    if ((params.username === undefined) !== (params.password_secret === undefined)) {
      throw new TypeError("a registry is signed in to with both username and password_secret");
    }
    if (params.run !== undefined && (typeof params.run !== "string" || params.run === "")) {
      throw new TypeError("run must be a non-empty string");
    }
    return this.#object({
      method: "POST",
      path: `/v1/deployments/${id(deploymentId, "deploymentId")}/image`,
      json: given(params),
      once: true,
      options,
    });
  }

  /**
   * Its newest push as an image of the last 7 days, as it stands: `pushing`, `pushed` - with `digest`, what the registry keeps
   * it as - or `failed`, saying why. A `NotFoundError` where it has none.
   */
  async image(deploymentId: string, options: RequestOptions = {}): Promise<WithResponse<DeployImage>> {
    return this.#object({ method: "GET", path: `/v1/deployments/${id(deploymentId, "deploymentId")}/image`, options });
  }

  /**
   * Stops its app, every instance of it, until `resume()` starts it again. Paused, its `state` is `paused`, no visit wakes
   * it - its address answers that it is paused, and its TCP ports refuse - and nothing of its compute is charged. A deploy,
   * a push or a rollback meanwhile waits, and goes live once it is resumed. Only the person who deployed it can. Asked
   * again, it answers the same.
   */
  async pause(deploymentId: string, options: RequestOptions = {}): Promise<WithResponse<Deployment>> {
    return this.#write({
      method: "POST",
      path: `/v1/deployments/${id(deploymentId, "deploymentId")}/pause`,
      once: true,
      options,
    });
  }

  /**
   * Starts a paused deployment again, with as many instances as it had, and answers once its app does. Refused
   * (`PaymentRequiredError`) while the account is out of credit, as a deploy is. Only the person who deployed it can.
   */
  async resume(deploymentId: string, options: RequestOptions = {}): Promise<WithResponse<Deployment>> {
    return this.#write({
      method: "POST",
      path: `/v1/deployments/${id(deploymentId, "deploymentId")}/resume`,
      once: true,
      options,
    });
  }

  /**
   * Sends a tar archive, or a gzipped one, as its files: its first, or new ones in place of its last. It is then built
   * and started. `data` is bytes, a Blob, a stream with `contentLength`, or a file on this computer as `{ path }`. Each
   * entry is a file or a folder inside the folder sent, with no link. At most 20,000 files, 100 MB a file and 500 MB in
   * all. Leave out what is not needed, and keys, tokens and settings: what goes can be read at its address if it is
   * served as plain files, so give its secrets by name. It waits first until the deployment is ready for them, at most
   * `readyTimeoutS` seconds (600), and is given an hour to go up unless `timeout` says otherwise. A service added that waits
   * for Deploy is refused (`ConflictError`) until `apply()` has begun its first run.
   */
  async sendFiles(deploymentId: string, data: FileData, options: SendFilesOptions = {}): Promise<WithResponse<Deployment>> {
    const { contentLength, readyTimeoutS, ...rest } = options;
    await this.#untilFilesWanted(deploymentId, readyTimeoutS ?? READY_TIMEOUT_S, rest);
    return this.#write({
      method: "PUT",
      path: `/v1/deployments/${id(deploymentId, "deploymentId")}/files`,
      body: fileBody(data, contentLength),
      timeout: SEND_FILES_MS,
      options: rest,
    });
  }

  /**
   * Waits while its run gets ready to run the app: the API holds a call only a minute for that, getting ready may take
   * longer, and it is better not to send it all to be refused.
   */
  async #untilFilesWanted(deploymentId: string, timeoutS: number, options: RequestOptions): Promise<void> {
    const { timeout: _ignored, ...looks } = options;
    const deadline = Date.now() + timeoutS * 1000;
    for (;;) {
      const now = await this.get(deploymentId, looks);
      if (!now.run || now.run.ended_at !== null || now.run.step !== "machine") return;
      const left = deadline - Date.now();
      if (left <= 0) {
        throw new WaitTimeoutError(`it is not ready for its files yet, so they were not sent: ${now.id} is made, and sendFiles() can be called again`, {
          status: 408,
          code: "timeout",
        });
      }
      await this.#core.pause(Math.min(READY_POLL_MS, left), options.signal);
    }
  }

  /**
   * Answers once its current run has ended (at once when it has none going): its `state` and its `run` say how it ended.
   * Fails with WaitTimeoutError when it is still deploying after `timeout_s` seconds (300). Waits longer than the API's
   * 600 seconds are asked for again.
   */
  async wait(deploymentId: string, params: DeploymentWaitParams = {}, options: RequestOptions = {}): Promise<WithResponse<Deployment>> {
    const total = params.timeout_s ?? 300;
    if (!(total >= 0)) throw new TypeError("timeout_s is a number of seconds, 0 or more");
    const path = `/v1/deployments/${id(deploymentId, "deploymentId")}/wait`;
    const deadline = Date.now() + total * 1000;
    for (;;) {
      const left = Math.max(0, (deadline - Date.now()) / 1000);
      const step = Math.min(left, LONGEST_HOLD_S);
      const began = Date.now();
      try {
        return await this.#object({ method: "GET", path, query: [["timeout_s", String(Math.ceil(step))]], timeout: this.#core.held(step), options });
      } catch (err) {
        if (!(err instanceof WaitTimeoutError) || left <= LONGEST_HOLD_S || Date.now() - began < (step - 1) * 1000) throw err;
      }
    }
  }

  /**
   * Its last 20 runs, the newest first. The live one says how many times its app was started again once it ended by itself,
   * when it last was and how it had ended (`restarts`).
   */
  async runs(deploymentId: string, options: RequestOptions = {}): Promise<DeployRun[]> {
    const { data } = await this.#core.json<Page<DeployRun>>({ method: "GET", path: `/v1/deployments/${id(deploymentId, "deploymentId")}/runs`, options });
    return data?.data ?? [];
  }

  /**
   * Its log: `kind: "build"`, a run's own, its last 256 KB (`run`, or its last run's); or `kind: "app"`, the end of what
   * the app itself writes, which wakes it. Only the person who deployed it can.
   */
  async logs(deploymentId: string, params: DeployLogsParams = {}, options: RequestOptions = {}): Promise<WithResponse<DeployLog>> {
    return this.#object({ method: "GET", path: `/v1/deployments/${id(deploymentId, "deploymentId")}/logs`, query: query(params), options });
  }

  /**
   * Its app's lines, each with its time and stream, after `since` - the `next` of the answer before, or empty for its last
   * lines. Asked with `since` empty, it wakes the app; with a `next` it does not, and while the app sleeps it gives no
   * lines, `done`, and the same `next`. Only the person who deployed it can.
   */
  async lines(deploymentId: string, params: DeployLinesParams = {}, options: RequestOptions = {}): Promise<WithResponse<DeployLogLines>> {
    const asked: Array<[string, string]> = [["kind", "app"], ["since", params.since ?? ""]];
    if (params.stream) asked.push(["stream", params.stream]);
    if (params.limit !== undefined) asked.push(["limit", String(params.limit)]);
    return this.#object({ method: "GET", path: `/v1/deployments/${id(deploymentId, "deploymentId")}/logs`, query: asked, options });
  }

  /**
   * Its request log: each request its address answered, one line - when it came, its method, its path (never its query
   * string), its status, how long it took, its bytes in and out, its id and the instance that answered - its last lines
   * (`since` left out or empty), or those kept after `since`: the `next` of the answer before, `"0"` for its first kept. At
   * most `limit` of them (200 by default), of the `status` classes asked (`"4xx,5xx"`), whose path holds `path`. At most 200
   * a second are kept: `not_kept` says when more came. It wakes nothing. Only the person who deployed it can.
   */
  async requestLines(deploymentId: string, params: DeployRequestLinesParams = {}, options: RequestOptions = {}): Promise<WithResponse<DeployRequestLines>> {
    const asked: Array<[string, string]> = [["kind", "requests"]];
    if (params.since) asked.push(["since", params.since]);
    if (params.limit !== undefined) asked.push(["limit", String(params.limit)]);
    if (params.status) asked.push(["status", params.status]);
    if (params.path) asked.push(["path", params.path]);
    return this.#object({ method: "GET", path: `/v1/deployments/${id(deploymentId, "deploymentId")}/logs`, query: asked, options });
  }

  /**
   * What its address was asked, and how it answered, a point a step over the last hour, 6 hours, day or 7 days (`range`;
   * an hour when left out): its requests, its app's errors (500 or more), those Wheelmachine answered in its app's place,
   * how long its app took to begin answering (p50, p90, p95 and p99, within 12.5%), the bytes it sent and those its visitors
   * sent it (`bytes_in`). A minute shows about 20 seconds after it ends, and is kept 7 days and an hour; the last point of a
   * step longer than a minute may hold only part of it. Each point says its CPU use, its memory and what its files take too
   * (`cpu_percent`, `memory_mb`, `disk_mb`: its disk's, of `disk_size_gb`, else its app's own folder, measured every 5
   * minutes).
   */
  async metrics(deploymentId: string, params: DeployMetricsParams = {}, options: RequestOptions = {}): Promise<WithResponse<DeployMetrics>> {
    return this.#object({ method: "GET", path: `/v1/deployments/${id(deploymentId, "deploymentId")}/metrics`, query: query(params), options });
  }

  /** As `metrics()`, added up over a deploy project's deployments you can see - or of one of them, by its id (`service`). */
  async projectMetrics(
    projectId: string,
    params: DeployProjectMetricsParams = {},
    options: RequestOptions = {},
  ): Promise<WithResponse<DeployMetrics>> {
    return this.#object({ method: "GET", path: `/v1/deploy/projects/${id(projectId, "projectId")}/metrics`, query: query(params), options });
  }

  /**
   * For a repository on GitLab: where GitLab sends its pushes, and the token it sends with them. Add both to the project
   * on GitLab, under Settings, Webhooks, with Push events. Only the person who deployed it can.
   */
  async pushHook(deploymentId: string, options: RequestOptions = {}): Promise<WithResponse<DeployPushHook>> {
    return this.#object({ method: "GET", path: `/v1/deployments/${id(deploymentId, "deploymentId")}/push-hook`, options });
  }

  /**
   * Gives its GitLab webhook a new token: the one before stops working at once, so put the new one on GitLab. Only the
   * person who deployed it can.
   */
  async newPushHook(deploymentId: string, options: RequestOptions = {}): Promise<WithResponse<DeployPushHook>> {
    return this.#write({ method: "POST", path: `/v1/deployments/${id(deploymentId, "deploymentId")}/push-hook`, options });
  }

  /**
   * How code most likely builds and starts, a suggestion to change: a repository's (`source`, `branch`), or that of files
   * about to be sent (`files`: by name, each with its contents, or null for one that is there, unread), with the smallest size
   * that fits it (`size`). Code with a Dockerfile in its top folder is suggested built from it (`dockerfile`), whatever code is
   * beside it; with `as_code`, as when its build or start is given, code beside its Dockerfile is suggested as code. With a
   * `reach` of less than everything, code with a Dockerfile is read as code: one run from an image reaches everything for now.
   * Or, of an `image` by its name, given alone, the size `create()` makes it at where it names none: `ultra-2x-4gb` for MySQL's.
   */
  async detect(params: DeployDetectParams, options: RequestOptions = {}): Promise<WithResponse<DeployGuess>> {
    return this.#object({ method: "POST", path: "/v1/deployments/detect", json: given(params), repeatable: true, options });
  }

  /** The repositories you may deploy into a team (your first when left out), the most recently pushed to first. */
  async repos(params: DeployReposParams = {}, options: RequestOptions = {}): Promise<DeployRepo[]> {
    const { data } = await this.#core.json<Page<DeployRepo>>({ method: "GET", path: "/v1/deployments/repos", query: query(params), options });
    return data?.data ?? [];
  }

  /** A repository's branches, and which is its default: of one of your connections (`connection` and `repo`), or a public one (`url`). */
  async branches(params: DeployBranchesParams, options: RequestOptions = {}): Promise<WithResponse<DeployBranchList>> {
    return this.#object({ method: "GET", path: "/v1/deployments/branches", query: query(params), options });
  }

  /** Its own domains, the first added first: how each stands, and the two records to make in its DNS. */
  async domains(deploymentId: string, options: RequestOptions = {}): Promise<Domain[]> {
    const { data } = await this.#core.json<Page<Domain>>({ method: "GET", path: `/v1/deployments/${id(deploymentId, "deploymentId")}/domains`, options });
    return data?.data ?? [];
  }

  /**
   * Adds your own domain, such as shop.example.com, and answers the two records to make in its DNS, and keep: a CNAME
   * that points it here, and a TXT record that proves it is yours. Once both are found it gets a certificate of its own,
   * and then is `active`: it shows what the deployment's address shows. At the top of a domain
   * (example.com), where most DNS hosts take no CNAME, use an ALIAS or ANAME record, or www.example.com. Only the person
   * who deployed it can. A deployment has at most 5, an account 20.
   */
  async addDomain(deploymentId: string, name: string, options: CreateOptions = {}): Promise<WithResponse<Domain>> {
    return this.#write({
      method: "POST",
      path: `/v1/deployments/${id(deploymentId, "deploymentId")}/domains`,
      json: { name },
      idempotencyKey: await keyFor(options),
      options,
    });
  }

  /** Checks a domain's records now, from its own name servers, so that one made a moment ago is found. */
  async checkDomain(deploymentId: string, name: string, options: RequestOptions = {}): Promise<WithResponse<Domain>> {
    return this.#object({
      method: "POST",
      path: `/v1/deployments/${id(deploymentId, "deploymentId")}/domains/${id(name, "name")}/check`,
      repeatable: true,
      options,
    });
  }

  /** Takes a domain off: from then on it shows nothing. Take its records out of your DNS too. */
  async removeDomain(deploymentId: string, name: string, options: RequestOptions = {}): Promise<void> {
    await this.#write({ method: "DELETE", path: `/v1/deployments/${id(deploymentId, "deploymentId")}/domains/${id(name, "name")}`, options });
  }

  /**
   * Its TCP ports, by the port its app listens on: the address that reaches each, the connections open at it, and those
   * refused with the last one's words. Until TCP ports open, `open` is false and `opens_later` says so.
   */
  async tcpPorts(deploymentId: string, options: RequestOptions = {}): Promise<WithResponse<TCPPortList>> {
    const got = await this.#object<TCPPortList>({ method: "GET", path: `/v1/deployments/${id(deploymentId, "deploymentId")}/tcp-ports`, options });
    got.data ??= [];
    return got;
  }

  /**
   * Reaches the port its app listens on from anywhere - for an app that speaks something other than HTTP, such as a
   * database, a message broker or a game's server - at a public port of its own, every byte both ways as it is sent, no TLS
   * added: `address`. Its public port is picked from 20000 to 29999, or is `public_port` where no other service has it. At
   * the port it is given as `PORT` it follows each new version, which is then checked by whether it listens there unless it
   * has a health path. A Production app only; at most 5 a deployment, and 20 an account. Only the person who deployed it
   * can. Until TCP ports open, refused.
   */
  async addTCPPort(deploymentId: string, params: TCPPortAddParams, options: CreateOptions = {}): Promise<WithResponse<TCPPort>> {
    return this.#write({
      method: "POST",
      path: `/v1/deployments/${id(deploymentId, "deploymentId")}/tcp-ports`,
      json: params.public_port === undefined ? { port: params.port } : { port: params.port, public_port: params.public_port },
      idempotencyKey: await keyFor(options),
      options,
    });
  }

  /**
   * Takes the TCP port at that port off: what is open at it is closed. Its public port is kept for the deployment 30 days:
   * adding the same port again then gets it back.
   */
  async removeTCPPort(deploymentId: string, port: number, options: RequestOptions = {}): Promise<void> {
    if (!Number.isInteger(port) || port < 1 || port > 65535) {
      throw new TypeError("port is the port its app listens on: a number from 1 to 65535");
    }
    await this.#write({ method: "DELETE", path: `/v1/deployments/${id(deploymentId, "deploymentId")}/tcp-ports/${port}`, options });
  }

  async #object<T extends object>(call: Parameters<Core["json"]>[0]): Promise<WithResponse<T>> {
    const { data, info } = await this.#core.json<T>(call);
    return withResponse((data ?? {}) as T, info);
  }

  /** A call that changes something: as #object, but held as an agent's call waiting for a person's OK. */
  async #write<T extends object>(call: Parameters<Core["json"]>[0]): Promise<WithResponse<T>> {
    const { data, info } = await this.#core.json<T>(call);
    held(data, info);
    return withResponse((data ?? {}) as T, info);
  }
}
