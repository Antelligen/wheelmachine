/**
 * `client.apps`: the apps a machine carries, turned on and off - a desktop and a code editor in the browser, an
 * agent's own page, a model server inside the machine, and agents run in its terminal. Each call asks the machine, so
 * a paused one is woken for it.
 */

import { type Core, withResponse } from "../core.js";
import type { AccountApp, App, AppChange, AppLinkParams, MachinePermission, Page, RequestOptions, WithResponse } from "../types.js";
import { given, id } from "./shared.js";

/** How long the API may hold turning an app on (seconds): an AI app not in the machine is added first, and the app starts. */
const HOLDS_APP_ON = 180;
/** How long the API may hold showing an app on the machine's screen (seconds): its desktop may start first. */
const HOLDS_APP_SHOW = 120;

/** An app's name, checked before anything is sent: as the machine's list of apps gives it, such as `desktop`. */
function appName(value: string): string {
  if (typeof value !== "string" || !/^[a-z0-9-]{1,32}$/.test(value)) {
    throw new TypeError("app is an app's name, such as desktop: lower-case letters, digits and -, at most 32");
  }
  return value;
}

export class Apps {
  readonly #core: Core;

  /** @internal */
  constructor(core: Core) {
    this.#core = core;
  }

  /** The machine's apps, whether each is on, and whether each AI app is in the machine (`added`) and its size (`bytes`). */
  async list(machineId: string, options: RequestOptions = {}): Promise<App[]> {
    const { data } = await this.#core.json<Page<App>>({
      method: "GET",
      path: `/v1/machines/${id(machineId, "machineId")}/apps`,
      options,
    });
    return data?.data ?? [];
  }

  /**
   * Every app, and whether it is on in the machines the account makes from now on. A new machine comes with the agent tools,
   * the local cloud, the screen, the code editor and Docker, and with the AI apps and Ollama off.
   */
  async listForNewMachines(options: RequestOptions = {}): Promise<AccountApp[]> {
    const { data } = await this.#core.json<Page<AccountApp>>({ method: "GET", path: "/v1/apps", options });
    return data?.data ?? [];
  }

  /**
   * Turns an AI app, or Ollama, on in the machines the account makes from now on; machines already made keep their apps.
   * Turning on one that is on is not an error. An app every new machine comes with is refused with ConflictError.
   */
  async turnOnForNewMachines(app: string, options: RequestOptions = {}): Promise<WithResponse<AccountApp>> {
    const { data, info } = await this.#core.json<AccountApp>({
      method: "POST",
      path: `/v1/apps/${appName(app)}/on`,
      repeatable: true,
      options,
    });
    return withResponse(data ?? ({} as AccountApp), info);
  }

  /**
   * Turns an AI app, or Ollama, off in the machines the account makes from now on; machines already made keep their apps.
   * Turning off one that is off is not an error.
   */
  async turnOffForNewMachines(app: string, options: RequestOptions = {}): Promise<WithResponse<AccountApp>> {
    const { data, info } = await this.#core.json<AccountApp>({
      method: "POST",
      path: `/v1/apps/${appName(app)}/off`,
      repeatable: true,
      options,
    });
    return withResponse(data ?? ({} as AccountApp), info);
  }

  /**
   * Turns an app on. An AI app that is not in the machine (`added` false) is added first: it may take up to three minutes in
   * all. A web app's port is opened private when it is not open, and the answer carries a one-time `link` that
   * lands on its page: the browser that opens it may reach the address for `access_s` seconds (1800). An app with a
   * token of its own answers it once, in `token`. The answer is shown once, so a call that may have reached the API
   * is never sent again; only one that could not go out at all is.
   */
  async turnOn(machineId: string, app: string, params: AppLinkParams = {}, options: RequestOptions = {}): Promise<WithResponse<App>> {
    const { data, info } = await this.#core.json<App>({
      method: "POST",
      path: `/v1/machines/${id(machineId, "machineId")}/apps/${appName(app)}/on`,
      json: given(params),
      once: true,
      timeout: this.#core.held(HOLDS_APP_ON),
      options,
    });
    return withResponse(data ?? ({} as App), info);
  }

  /**
   * Turns an app off. An AI app is taken out of the machine (`added` false), its own settings kept for when it is added
   * again. A web app's port is closed with it when turning it on opened it and it is still private; a
   * port you opened yourself, or made public, stays open. Turning off an app that is off is not an error, so a call
   * that lost its connection is sent again. The code editor is always on: turning it off is refused with
   * ConflictError.
   */
  async turnOff(machineId: string, app: string, options: RequestOptions = {}): Promise<WithResponse<App>> {
    const { data, info } = await this.#core.json<App>({
      method: "POST",
      path: `/v1/machines/${id(machineId, "machineId")}/apps/${appName(app)}/off`,
      repeatable: true,
      options,
    });
    return withResponse(data ?? ({} as App), info);
  }

  /**
   * Shows an app on the machine's own screen: its window opened on the desktop, signed in where it signs in, for a
   * person who watches that screen in the dashboard. It may take up to two minutes. Showing an app that is shown already
   * does no harm, so a call that lost its connection is sent again.
   */
  async show(machineId: string, app: string, options: RequestOptions = {}): Promise<WithResponse<App>> {
    const { data, info } = await this.#core.json<App>({
      method: "POST",
      path: `/v1/machines/${id(machineId, "machineId")}/apps/${appName(app)}/show`,
      repeatable: true,
      timeout: this.#core.held(HOLDS_APP_SHOW),
      options,
    });
    return withResponse(data ?? ({} as App), info);
  }

  /**
   * The keys and connected agents that may add and remove the machine's AI apps. A person's call: an agent's is refused with
   * PermissionDeniedError.
   */
  async listPermissions(machineId: string, options: RequestOptions = {}): Promise<MachinePermission[]> {
    const { data } = await this.#core.json<Page<MachinePermission>>({
      method: "GET",
      path: `/v1/machines/${id(machineId, "machineId")}/permissions`,
      options,
    });
    return data?.data ?? [];
  }

  /**
   * Lets a key (`key_...`) or a connected agent (`ags_...`) add and remove the machine's AI apps, and nothing else of the
   * machine's; each app it adds or removes is listed by `listChanges`, for you to undo for 24 hours. A person's call. Giving it
   * again is not an error.
   */
  async givePermission(machineId: string, holderId: string, options: RequestOptions = {}): Promise<WithResponse<MachinePermission>> {
    const { data, info } = await this.#core.json<MachinePermission>({
      method: "PUT",
      path: `/v1/machines/${id(machineId, "machineId")}/permissions/${id(holderId, "holderId")}`,
      json: { permission: "apps" },
      repeatable: true,
      options,
    });
    return withResponse(data ?? ({} as MachinePermission), info);
  }

  /** Takes a key's or a connected agent's leave on the machine away, at once. */
  async takePermission(machineId: string, holderId: string, options: RequestOptions = {}): Promise<void> {
    await this.#core.send({ method: "DELETE", path: `/v1/machines/${id(machineId, "machineId")}/permissions/${id(holderId, "holderId")}`, options });
  }

  /** The AI apps agents added to the machine and removed from it, newest first, and whether each can still be undone. */
  async listChanges(machineId: string, options: RequestOptions = {}): Promise<AppChange[]> {
    const { data } = await this.#core.json<Page<AppChange>>({
      method: "GET",
      path: `/v1/machines/${id(machineId, "machineId")}/app-changes`,
      options,
    });
    return data?.data ?? [];
  }

  /**
   * Undoes an agent's change, for 24 hours after it: an app it added is taken out again, and one it removed is added back. A
   * person's call. It may take up to three minutes, as turning the app on does, and is sent once.
   */
  async undoChange(machineId: string, changeId: string, options: RequestOptions = {}): Promise<WithResponse<AppChange>> {
    const { data, info } = await this.#core.json<AppChange>({
      method: "POST",
      path: `/v1/machines/${id(machineId, "machineId")}/app-changes/${id(changeId, "changeId")}/undo`,
      json: {},
      once: true,
      timeout: this.#core.held(HOLDS_APP_ON),
      options,
    });
    return withResponse(data ?? ({} as AppChange), info);
  }

  /**
   * A fresh one-time `link` into a web app that is on, made as a port's link is: it opens once, within five minutes,
   * and lands on the app's page. Each call makes a new link, so a call that may have reached the API is never sent
   * again.
   */
  async link(machineId: string, app: string, params: AppLinkParams = {}, options: RequestOptions = {}): Promise<WithResponse<App>> {
    const { data, info } = await this.#core.json<App>({
      method: "POST",
      path: `/v1/machines/${id(machineId, "machineId")}/apps/${appName(app)}/link`,
      json: given(params),
      once: true,
      options,
    });
    return withResponse(data ?? ({} as App), info);
  }
}
