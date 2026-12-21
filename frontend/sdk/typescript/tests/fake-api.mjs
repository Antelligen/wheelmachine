// A stand-in for the Wheelmachine API on 127.0.0.1, for the tests: no network.
//
// It answers the way the API does - problem+json errors with a code and the call's id, X-Request-Id and RateLimit
// headers, pages of {object, data, next} followed with ?after=, 201/202 on create, Idempotency-Key replays - and
// refuses a field it does not know, so a test fails when the library sends something the API would refuse. Faults can be
// set on a route: a status, an answer that never comes (before or after the call was acted on), or a slow answer.

import { createHash, randomBytes } from "node:crypto";
import http from "node:http";

import { Wheelmachine } from "../dist/index.js";

export const KEY = "ak_live_" + "a".repeat(40);
export const REVOKED_KEY = "ak_live_" + "r".repeat(40);

const TITLES = {
  invalid_request: "The request is not right",
  unauthorized: "No key, or a key that does not work",
  key_revoked: "This key was revoked",
  not_found: "Not found",
  conflict: "Not possible in the state it is in",
  project_not_empty: "The project still holds machines or deployments",
  rate_limited: "Too many calls just now",
  limit_reached: "A limit is reached",
  unavailable: "Not available just now",
  timeout: "Not in time",
  not_open: "Not open yet",
  no_apps: "This machine has no apps",
  login_denied: "The sign-in was refused",
  login_expired: "The sign-in's code is no longer good",
};

/** the apps a machine made since apps came carries, as each is when the machine is new */
const APPS_NO_LOGO = [
  { name: "desktop", title: "Desktop", kind: "web", port: 6901, path: "/vnc.html?autoconnect=1&resize=remote&reconnect=1", on: false, running: false, command: null, added: true },
  { name: "editor", title: "Code editor", kind: "web", port: 13337, path: "/", on: false, running: false, command: null, added: true },
  { name: "openclaw", title: "OpenClaw", kind: "web", port: 18789, path: "/", on: false, running: false, command: null, added: true },
  { name: "ollama", title: "Ollama", kind: "service", port: null, path: null, on: false, running: false, command: null, added: false, bytes: 412000000 },
  { name: "codex", title: "Codex", kind: "agent", port: null, path: null, on: true, running: false, command: "codex", added: true },
  { name: "gemini", title: "Gemini CLI", kind: "terminal", port: null, path: null, on: null, running: null, command: "gemini", added: true },
];
const APPS = APPS_NO_LOGO.map((a) => ({ ...a, logo: `https://app.wheelmachine.ai/assets/apps/${a.name}.png` }));
/** the apps a new account's machines come with, and the AI apps it may turn on, as GET /v1/apps lists them: [name, title, kind, comes with every machine] */
const ACCOUNT_APPS = [
  ["tools", "Agent tools", "service", true], ["cloud", "Local cloud", "service", true], ["desktop", "Screen", "web", true],
  ["editor", "Code editor", "web", true], ["docker", "Docker", "service", true], ["codex", "Codex", "agent", false],
  ["gemini", "Gemini CLI", "agent", false], ["qwen", "Qwen Code", "agent", false], ["aider", "Aider", "agent", false],
  ["goose", "Goose", "agent", false], ["hermes", "Hermes Agent", "agent", false], ["openclaw", "OpenClaw", "web", false],
  ["ollama", "Ollama", "service", false],
];
/** what turning openclaw on answers in `token`: made up, nobody's */
export const APP_TOKEN = "oc" + "0123456789abcdef".repeat(2);

// The price list, as GET /v1/sizes answers it: each of Machines' sizes and of Deployments' - its ID, its CPU as a multiple, its
// GB of memory, its hour and its month in dollars, and why it cannot be made yet (null when it can).
const MACHINE_SIZES = [
  ["ultra-1x-2gb", 1, 2, 0.025, 18.25, "Ultra CPU 1X · 2 GB opens later."], ["ultra-2x-4gb", 2, 4, 0.05, 36.5, null], ["ultra-4x-8gb", 4, 8, 0.1, 73, null],
  ["ultra-8x-16gb", 8, 16, 0.2, 146, null], ["standard-8x-2gb", 8, 2, 0.023, 16.8, "Standard opens later."], ["standard-8x-4gb", 8, 4, 0.0395, 28.8, "Standard opens later."],
];
// CI's own sizes, listed apart from a machine's (`ci`): 2 CPUs and 8 GB open, the two made ready opening later.
const CI_SIZES = [
  ["ultra-2x-8gb", 2, 8, 0.1, 73, null], ["ultra-4x-16gb", 4, 16, 0.2, 146, "CI's 4 CPUs and 16 GB opens later."],
  ["ultra-8x-32gb", 8, 32, 0.4, 292, "CI's 8 CPUs and 32 GB opens later."],
];
const DEPLOY_SIZES = [
  ["standard-1x-256mb", 1, 0.25, 0.0029, 2.1, "Opens later"], ["standard-2x-512mb", 2, 0.5, 0.0058, 4.2, null],
  ["standard-4x-1gb", 4, 1, 0.0115, 8.4, null], ["standard-6x-1.5gb", 6, 1.5, 0.0173, 12.6, null], ["standard-8x-2gb", 8, 2, 0.023, 16.8, null],
  ["ultra-1x-2gb", 1, 2, 0.025, 18.25, null], ["ultra-2x-4gb", 2, 4, 0.05, 36.5, null], ["ultra-4x-8gb", 4, 8, 0.1, 73, null],
  ["ultra-6x-12gb", 6, 12, 0.15, 109.5, null], ["ultra-8x-16gb", 8, 16, 0.2, 146, null],
];

// What one instance at a size comes to, as the API says it of a deployment (DeployEstimate): its hour and its month left on, in
// dollars, and the line saying both; null for a size the list does not price.
const estimateOf = (size) => {
  const sized = DEPLOY_SIZES.find((s) => s[0] === size);
  if (!sized) return null;
  const [, , , hour, month] = sized;
  let hourly = hour.toFixed(4).replace(/0+$/, "");
  hourly += "0".repeat(Math.max(0, 2 - hourly.split(".")[1].length));
  return { size, instances: 1, currency: "USD", hour, month,
    words: `About $${month.toFixed(2)} if left on all month: $${hourly} an hour, charged by the second while it runs.` };
};

// IDs as a refusal names them: "a, b or c".
const saidOr = (ids) => (ids.length > 1 ? `${ids.slice(0, -1).join(", ")} or ${ids.at(-1)}` : ids.join(""));

// A build of Next.js, Go or Rust, as the API reads one where nothing else says what it is (deploy_plans.go deployBuildsGo and on).
const BUILDS_MORE = /(?:^|[\s;&|(])(?:go\s+build|cargo\s+build|(?:npm|pnpm|yarn|bun)(?:\s+run)?\s+build|(?:npx\s+|bunx\s+)?next\s+build)\b/;

// The size a deployment that names none is made at, as the API makes it (deploy_plans.go deploySizeOfNone): the smallest that
// fits what it is - by its template's framework, else its image, else its Dockerfile, else its build. Standard CPU 4X · 1 GB for
// Next.js, Go, Rust and a Dockerfile, Ultra CPU 2X · 4 GB for MySQL's image, Standard CPU 2X · 512 MB for the rest.
function deployFits(framework, image, dockerfile, build) {
  if (framework) return ["next", "go", "rust"].includes(framework) ? "standard-4x-1gb" : "standard-2x-512mb";
  if (image) return /^(?:docker\.io\/)?(?:library\/)?mysql(?:[:@]|$)/.test(image) ? "ultra-2x-4gb" : "standard-2x-512mb";
  return dockerfile || BUILDS_MORE.test(build ?? "") ? "standard-4x-1gb" : "standard-2x-512mb";
}

// A deployment's size as the API takes it (deploy_plans.go): plan.size by its ID - said once, not with cpus or type, and one
// that is open - else Ultra at cpus, CPU 2X for a type; where none of them is said, `fits`, the smallest that fits what it is
// (deployFits). Its ID and its CPU.
function deploySizeOf(b, fits) {
  const plan = only(b.plan, ["size"]);
  if (plan.size === undefined && b.cpus === undefined && b.type === undefined) return [fits, DEPLOY_SIZES.find((s) => s[0] === fits)[1]];
  if (plan.size === undefined) {
    const cpus = b.cpus ?? 2;
    return [`ultra-${cpus}x-${2 * cpus}gb`, cpus];
  }
  if (b.cpus !== undefined || b.type !== undefined) throw new Problem(400, "invalid_request", "say its size once: plan.size, or cpus or type");
  const sized = DEPLOY_SIZES.find((s) => s[0] === plan.size);
  if (!sized) throw new Problem(400, "invalid_request", `plan.size is a size as GET /v1/sizes lists them under deploy: ${saidOr(DEPLOY_SIZES.map((s) => s[0]))}`);
  if (sized[5] !== null) {
    const kind = sized[0].split("-")[0];
    const memory = sized[2] < 1 ? `${sized[2] * 1024} MB` : `${sized[2]} GB`;
    throw new Problem(400, "invalid_request", `${kind[0].toUpperCase()}${kind.slice(1)} CPU ${sized[1]}X · ${memory} opens later. Choose ${saidOr(DEPLOY_SIZES.filter((s) => s[5] === null).map((s) => s[0]))}.`);
  }
  return [sized[0], sized[1]];
}

// A deployment's size in words, as the API says it in a change: "Standard · CPU 2X · 512 MB".
function sizeWords(size) {
  const sized = DEPLOY_SIZES.find((s) => s[0] === size);
  if (!sized) return size ?? "";
  const kind = sized[0].split("-")[0];
  return `${kind[0].toUpperCase()}${kind.slice(1)} · CPU ${sized[1]}X · ${sized[2] < 1 ? `${sized[2] * 1024} MB` : `${sized[2]} GB`}`;
}

// A deployment's new size, as the API takes one (deploy_size.go): plan.size, of Deployments' list and open now; never a preview's,
// nor one made from a type. Its ID and its CPU.
function sizeChangeOf(d, plan) {
  if (d.kind === "preview") throw new Problem(400, "invalid_request", "a preview follows its pull request: change its size on the deployment it was made from");
  if (only(plan, ["size"]).size === undefined) {
    throw new Problem(400, "invalid_request", `plan.size is its new size, as GET /v1/sizes lists them under deploy: ${saidOr(DEPLOY_SIZES.filter((s) => s[5] === null).map((s) => s[0]))}`);
  }
  if (d.type) throw new Problem(400, "invalid_request", "one made from a type is the size the type says");
  return deploySizeOf({ plan }, null);
}

// A deployment at a size: its plan, its CPU and what it comes to.
const sizedAt = (size) => ({ plan: { kind: size.split("-")[0], size }, cpus: DEPLOY_SIZES.find((s) => s[0] === size)[1], estimate: estimateOf(size) });

// A part of the API's table of AI keys (GET /v1/secrets/presets), as much of it as the tests ask.
const PRESETS = [
  { object: "secret_preset", id: "anthropic", title: "Anthropic", names: ["ANTHROPIC_API_KEY"], hosts: ["api.anthropic.com"],
    headers: [{ name: "x-api-key", format: "{value}" }, { name: "authorization", format: "Bearer {value}" }], query: [] },
  { object: "secret_preset", id: "gemini", title: "Gemini", names: ["GEMINI_API_KEY", "GOOGLE_API_KEY"], hosts: ["generativelanguage.googleapis.com"],
    headers: [{ name: "x-goog-api-key", format: "{value}" }, { name: "authorization", format: "Bearer {value}" }], query: ["key"] },
];

/** the models of the account's AI keys, and the agents of its machines, as GET /v1/models and /v1/agents answer them */
const MODELS = [
  { object: "model", id: "openai/gpt-6.1-sol", supplier: "openai", model: "gpt-6.1-sol", name: "gpt-6.1-sol", created_at: null, retiring_at: null,
    agents: ["codex", "aider"],
    price: { input_per_million_usd: 2, output_per_million_usd: 10, source: "OpenAI", url: "https://developers.openai.com/api/docs/pricing", as_of: "2026-11-02" },
    intelligence: { score: 1481, source: "LMArena text leaderboard", url: "https://lmarena.ai/leaderboard/text", license: "CC BY 4.0", as_of: "2026-10-28" } },
  { object: "model", id: "deepseek/deepseek-v4-pro", supplier: "deepseek", model: "deepseek-v4-pro", name: "DeepSeek-V4-Pro", created_at: null,
    retiring_at: null, agents: ["aider"],
    price: { input_per_million_usd: 1.32, output_per_million_usd: 3.96, source: "DeepSeek", url: "https://api-docs.deepseek.com/quick_start/pricing", as_of: "2026-11-02" },
    intelligence: null },
];
const SUPPLIERS = [
  { object: "model_supplier", id: "openai", title: "OpenAI", key: "OPENAI_API_KEY", whose: "account", state: "listed", listed_at: "2026-10-23T07:00:00Z",
    detail: null },
  { object: "model_supplier", id: "deepseek", title: "DeepSeek", key: "DEEPSEEK_API_KEY", whose: "account", state: "unreachable",
    listed_at: "2026-10-23T06:20:00Z", detail: "DeepSeek did not answer; this list is from 40 minutes ago." },
];
const AGENTS = [
  { name: "codex", title: "Codex", suppliers: [{ id: "openai", title: "OpenAI", default: null }] },
  { name: "aider", title: "Aider", suppliers: [{ id: "openai", title: "OpenAI", default: "gpt-6.1-sol" }, { id: "deepseek", title: "DeepSeek", default: null }] },
];

const CREATES = [
  ["POST", /^\/v1\/machines$/],
  ["POST", /^\/v1\/machines\/[^/]+\/(fork|copy)$/],
  ["POST", /^\/v1\/machines\/[^/]+\/(fork-for|hand-off|take-back|give-back)$/],
  ["POST", /^\/v1\/requests$/],
  ["POST", /^\/v1\/machines\/[^/]+\/backups$/],
  ["POST", /^\/v1\/machines\/[^/]+\/pull-requests$/],
  ["POST", /^\/v1\/code\/connections\/[^/]+\/repos$/],
  ["POST", /^\/v1\/projects$/],
  ["POST", /^\/v1\/keys$/],
  ["POST", /^\/v1\/deploy\/projects\/[^/]+\/services$/],
];

class Problem extends Error {
  constructor(status, code, detail, retryAfter, confirm) {
    super(detail);
    this.status = status;
    this.code = code;
    this.detail = detail;
    this.retryAfter = retryAfter;
    this.confirm = confirm;
  }
}

function only(body, allowed) {
  if (body === undefined || body === null) return {};
  if (typeof body !== "object" || Array.isArray(body)) throw new Problem(400, "invalid_request", "the body is not JSON");
  for (const k of Object.keys(body)) {
    if (!allowed.includes(k)) throw new Problem(400, "invalid_request", `no field "${k}" here`);
  }
  return body;
}

/**
 * A deployment's own variables as the API takes them as it is made (taken out of `b`): each a plain value by a variable's name,
 * none given from Secrets as well - refused in the API's words before anything is made, never saying a value. Kept as its
 * variables live.
 */
function madeVariables(b) {
  const given = b.variables ?? {};
  delete b.variables;
  if (typeof given !== "object" || Array.isArray(given)) throw new Problem(400, "invalid_request", "variables must be an object");
  for (const name of Object.keys(given).sort()) {
    if (!/^[A-Z_][A-Z0-9_]{0,63}$/.test(name)) {
      throw new Problem(400, "invalid_request", "a variable's name is capitals, digits and _, not beginning with a digit, at most 64: API_URL");
    }
    if (["PORT", "HOST", "PATH", "HOME"].includes(name) || name.startsWith("WM_DEPLOY_")) {
      throw new Problem(400, "invalid_request", `${name} is set by Wheelmachine as the app starts: the app reads PORT for the port it listens on`);
    }
    if ((b.secrets ?? []).includes(name)) {
      throw new Problem(400, "invalid_request", `${name} is given in both variables and secrets: give it in one of them`);
    }
    if (typeof given[name] !== "string") throw new Problem(400, "invalid_request", `variables.${name} must be text`);
  }
  return new Map(Object.entries(given).map(([name, value]) => [name, { value }]));
}

/** The names a database linked to a deployment gives it, as the API gives them: its address, then its public key. */
const DATABASE_NAMES = [["SUPABASE_URL", "address"], ["NEXT_PUBLIC_SUPABASE_URL", "address"], ["VITE_SUPABASE_URL", "address"],
  ["SUPABASE_ANON_KEY", "public_key"], ["SUPABASE_PUBLISHABLE_KEY", "public_key"], ["NEXT_PUBLIC_SUPABASE_ANON_KEY", "public_key"],
  ["NEXT_PUBLIC_SUPABASE_PUBLISHABLE_KEY", "public_key"], ["VITE_SUPABASE_ANON_KEY", "public_key"], ["VITE_SUPABASE_PUBLISHABLE_KEY", "public_key"]];

/**
 * A health check timeout asked, as the API reads it: its seconds, or null for none - refused out of its bounds, and for a
 * worker or a job, which have no address to check.
 */
function healthTimeout(given, runsAs) {
  if (runsAs !== "app") {
    throw new Problem(400, "invalid_request", `${runsAs === "job" ? "a scheduled job" : "a worker"} has no web address to check: leave health_timeout_s out`);
  }
  if (given === null) return null;
  if (!Number.isInteger(given) || given < 10 || given > 900) {
    throw new Problem(400, "invalid_request", "health_timeout_s is a whole number of seconds from 10 to 900, or null for none");
  }
  return given;
}

/** ...and a change of it in words, as the API says it: Health check timeout: Off → 5 min. */
function healthTimeoutWords(before, after) {
  const said = (n) => {
    if (!n) return "Off";
    if (n % 60 === 0) return `${n / 60} min`;
    return n < 60 ? `${n} s` : `${Math.floor(n / 60)} min ${n % 60} s`;
  };
  return `Health check timeout: ${said(before)} → ${said(after)}`;
}

/**
 * A command before it starts, as the API keeps it and refuses it: a command as a start command is one, trimmed - null for none,
 * as "" and spaces alone are.
 */
function beforeStartOf(given) {
  if (given === undefined || given === null) return null;
  if (typeof given !== "string") {
    throw new Problem(400, "invalid_request", 'before_start is a command, such as "npm run migrate", or null for none');
  }
  const command = given.trim();
  if (new TextEncoder().encode(command).length > 4096 || command.includes("\0")) {
    throw new Problem(400, "invalid_request", "before_start is a command of at most 4096 bytes");
  }
  return command || null;
}

/** ...and a change of it in words, as the API says it: never the command, which only who reads its commands reads. */
function beforeStartWords(was, will) {
  if (!was && will) return "Command before it starts: none → set";
  if (!will) return "Command before it starts: set → none";
  return "Command before it starts changes";
}

/** What each chat is connected with must look like, as the API checks it. */
const CHAT_SHAPES = {
  slack: /^https:\/\/hooks\.slack\.com\/services\/[A-Z0-9]{4,40}\/[A-Z0-9]{4,40}\/[A-Za-z0-9]{8,80}$/,
  discord: /^https:\/\/(?:discord|discordapp|canary\.discord|ptb\.discord)\.com\/api\/webhooks\/[0-9]{5,25}\/[A-Za-z0-9_-]{20,120}$/,
  bot_token: /^[0-9]{3,20}:[A-Za-z0-9_-]{30,60}$/,
  chat_id: /^(?:-?[0-9]{1,20}|@[A-Za-z][A-Za-z0-9_]{3,31})$/,
};
const CHAT_NEWS = ["deploy_live", "deploy_fails", "rolled_back", "job_fails"];

/** A chat's name, what it takes and whether it is on, set as given, each checked as the API checks it. */
function chatSettings(row, b) {
  if ("name" in b) {
    const name = typeof b.name === "string" ? b.name.trim() : null;
    if (name === null || name.length > 80 || [...name].some((c) => c < " " || c === "\x7f")) {
      throw new Problem(400, "invalid_request", "name is at most 80 characters, on one line");
    }
    row.name = name;
  }
  for (const k of ["alerts", "on"]) {
    if (k in b) {
      if (typeof b[k] !== "boolean") throw new Problem(400, "invalid_request", `${k} must be true or false`);
      row[k] = b[k];
    }
  }
  if ("news" in b) {
    if (!Array.isArray(b.news)) throw new Problem(400, "invalid_request", "news must be a list");
    const news = [];
    for (const n of b.news) {
      if (!CHAT_NEWS.includes(n)) throw new Problem(400, "invalid_request", `no deploy news "${n}": they are deploy_live, deploy_fails, rolled_back and job_fails`);
      if (news.includes(n)) throw new Problem(400, "invalid_request", `${n} is in news twice`);
      news.push(n);
    }
    row.news = news;
  }
}

// What a deployment can reach, as the API keeps it and says it: everything where nothing is said; the API's checks of each name
// are its own, and not repeated here.
/**
 * A deployment's watch paths, as the API keeps them and refuses them: a list of at most 20 patterns, each trimmed, for a
 * repository of a connection; null or left out for none. How each pattern matches is the API's own, and not repeated here.
 */
function watchOf(v, kind) {
  if (v === undefined || v === null) return [];
  if (!Array.isArray(v) || !v.every((x) => typeof x === "string")) {
    throw new Problem(400, "invalid_request", 'watch is a list of file patterns, such as ["api/**", "!**/*.md"]');
  }
  if (v.length > 20) throw new Problem(400, "invalid_request", "watch holds at most 20 patterns");
  const out = [];
  for (const x of v.map((x) => x.trim())) {
    if (x === "") throw new Problem(400, "invalid_request", "a pattern of watch is empty: leave it out");
    if ([...x].length > 200) throw new Problem(400, "invalid_request", "a pattern of watch is at most 200 characters");
    if (x === "!") throw new Problem(400, "invalid_request", "! alone leaves out nothing: say what it leaves out, such as !**/*.md");
    if (x.replace(/^!/, "").split("/").includes("..")) {
      throw new Problem(400, "invalid_request", `${x} goes up a folder with ..: begin it with / to start from the repository's top`);
    }
    out.push(x);
  }
  if (out.length > 0 && kind !== "repo") {
    throw new Problem(400, "invalid_request", "watch is for a repository of a GitHub, GitLab or Bitbucket connection: an address and files send no pushes");
  }
  return out;
}

/** Watch paths in a change's words. */
const watchWords = (w) => (w.length === 0 ? "every file" : w.length === 1 ? "1 pattern" : `${w.length} patterns`);

function reachOf(v) {
  if (v === undefined || v === null) return { to: "everything", names: [] };
  const r = only(v, ["to", "names"]);
  if (!["everything", "names", "nothing"].includes(r.to)) throw new Problem(400, "invalid_request", "reach.to is everything, names or nothing");
  if (r.to !== "names") {
    if (r.names?.length) throw new Problem(400, "invalid_request", "reach.names is only for names: leave it out for everything and nothing");
    return { to: r.to, names: [] };
  }
  const names = (r.names ?? []).map((n) => String(n).trim().toLowerCase());
  if (names.length === 0) throw new Problem(400, "invalid_request", "Only these names needs at least one name.");
  return { to: "names", names };
}

// An image's name as a registry names it, in full - Docker Hub's named, a tag given where none is - or null where it is none, with
// a tag and no digest.
function imageFullName(s) {
  if (typeof s !== "string" || s === "" || s.length > 255 || /[@\s]/.test(s) || s.includes("://")) return null;
  let [name, tag] = [s, "latest"];
  const at = s.lastIndexOf(":");
  if (at > s.lastIndexOf("/")) [name, tag] = [s.slice(0, at), s.slice(at + 1)];
  if (name === "" || tag === "") return null;
  let parts = name.split("/");
  if (parts.length === 1 || (!/[.:]/.test(parts[0]) && parts[0] !== "localhost")) {
    if (parts.length === 1) parts = ["library", ...parts];
    parts = ["docker.io", ...parts];
  }
  return `${parts.join("/")}:${tag}`;
}

// An upload limit as the API takes one, refused in its words: a whole number of MB from 1 to 512, or 0 for none but the 512 MB
// every request has - and none but 0 for a worker or a job, which have no web address.
/**
 * A time to wait with no visit before sleeping, asked at a making or after (undefined where none is said), refused in the API's
 * words and in the order it checks them: only one that sleeps when idle has one - a worker always runs, a job sleeps between
 * its runs, one made from a type sleeps as the type says, one kept awake never does - from 5 minutes to a day. `sleeps` is
 * whether it sleeps when idle once asked.
 */
function idleAfterChecked(after, runsAs, typed, keepAwake, sleeps) {
  if (after === undefined) return;
  if (runsAs === "worker") throw new Problem(400, "invalid_request", "a worker always runs: leave idle_after_s out");
  if (runsAs === "job") throw new Problem(400, "invalid_request", "a scheduled job sleeps between its runs: leave idle_after_s out");
  if (typed) throw new Problem(400, "invalid_request", "one made from a type sleeps as the type says: leave idle_after_s out");
  if (keepAwake === true) throw new Problem(400, "invalid_request", "with keep_awake true it never sleeps: leave idle_after_s out");
  if (!sleeps) throw new Problem(400, "invalid_request", "idle_after_s is for one that sleeps when idle: send keep_awake false with it");
  if (typeof after !== "number" || !Number.isInteger(after) || after < 300 || after > 86400) {
    throw new Problem(400, "invalid_request", "idle_after_s is from 300 (5 minutes) to 86400 (a day)");
  }
}

/**
 * How long it waits with no visit before it sleeps, as the API says it: the time it was given, half an hour where none was,
 * while it sleeps when idle; null where it never does so by itself - kept awake, a worker or a scheduled job.
 */
function idleAfterShown(d, after) {
  if (d.keep_awake || d.runs_as === "worker" || d.runs_as === "job") return null;
  return after || 1800;
}

function uploadLimitOf(v, runsAs) {
  if (typeof v !== "number" || !Number.isInteger(v) || v < 0 || v > 512) {
    throw new Problem(400, "invalid_request", "upload_limit_mb is a whole number of MB from 1 to 512, or 0 for none but the 512 MB every request has");
  }
  if (v !== 0 && runsAs !== "app") {
    throw new Problem(400, "invalid_request", `${runsAs === "job" ? "a scheduled job" : "a worker"} has no web address: leave upload_limit_mb out`);
  }
  return v;
}

function readBody(req) {
  return new Promise((resolve, reject) => {
    const parts = [];
    req.on("data", (c) => parts.push(c));
    req.on("end", () => resolve(Buffer.concat(parts)));
    req.on("error", reject);
  });
}

const pause = (ms) => new Promise((r) => setTimeout(r, ms));
/**
 * A deployment's metrics, as the API answers them: its range's points, the last one's 12 requests - one an error, one
 * refused - with its CPU at 34.5%, 610 MB held and its files at 120.5 MB, the one before with none, and nothing counted
 * before that; its size's 4,096 MB a deployment, and no disk.
 */
function deployMetrics(ds, query) {
  const range = query.get("range") ?? "1h";
  const steps = { "1h": [60, 60], "6h": [300, 72], "24h": [900, 96], "7d": [3600, 168] };
  if (!(range in steps)) throw new Problem(400, "invalid_request", "range is 1h, 6h, 24h or 7d");
  const [step, n] = steps[range];
  const points = [];
  for (let i = 0; i < n; i++) {
    const at = new Date(Date.UTC(2026, 10, 14) + i * step * 1000).toISOString().replace(".000Z", "Z");
    const p = { at, requests: null, errors: null, refused: null, p50_ms: null, p90_ms: null, p95_ms: null, p99_ms: null, bytes_out: null,
      bytes_in: null, cpu_percent: null, memory_mb: null, disk_mb: null };
    if (i === n - 2) Object.assign(p, { requests: 0, errors: 0, refused: 0, bytes_out: 0, bytes_in: 0 });
    if (i === n - 1) Object.assign(p, { requests: 12, errors: 1, refused: 1, p50_ms: 13.5, p90_ms: 27, p95_ms: 39, p99_ms: 88, bytes_out: 5300,
      bytes_in: 2100, cpu_percent: 34.5, memory_mb: 610, disk_mb: 120.5 });
    points.push(p);
  }
  return {
    object: "deploy_metrics", range, step_s: step, services: ds.map((d) => d.id), kept_since: points[n - 2].at, points,
    memory_limit_mb: 4096 * ds.length, disk_size_gb: null, busy_above_percent: 85,
  };
}

/** Who did what Deploy's activity says here: you. */
const deployWho = { kind: "person", id: "you@example.com", name: "You", handle: null, logo: null };

/** How a service scales as it is made: one instance - its Most 3 more than its Fewest at most - and 10 of the account's currency
 * a month for those added when busy; null for a worker and a scheduled job, which run as one instance. */
function scalingAtFirst(d) {
  if (d.runs_as === "worker" || d.runs_as === "job") return null;
  const s = { min: 1, max: 1, most: 4, budget: 10, spent: 0, currency: "USD", state: "", words: "" };
  scalingSays(s, d.keep_awake);
  return s;
}

/**
 * A scaling's state and words, as its numbers and its deployment's sleeping make them: one that pauses when idle scales as any
 * other, and says that it sleeps only while it runs one instance.
 */
function scalingSays(s, awake) {
  if (s.min === s.max) Object.assign(s, { state: "fixed", words: `Runs ${s.min === 1 ? "1 instance" : `${s.min} instances`}, as Fewest and Most are the same.` });
  else Object.assign(s, { state: "on", words: `Scales by itself from ${s.min} to ${s.max} instances.` });
  if (!awake && s.max > 1) s.words += " It pauses when idle only while it runs one instance.";
}

/** Whether a service scales with its project's autoscaling switch on: not a worker nor a scheduled job, which run as one
 * instance, nor one with a disk, which its one instance holds. */
function autoscales(d) {
  return d.runs_as !== "worker" && d.runs_as !== "job" && !d.disk;
}

export class FakeAPI {
  constructor() {
    this.seen = [];
    this.faults = [];
    this.machines = new Map();
    /** the credit as GET /v1/credit answers it: what is left, and its entries, the newest first; and whether credit can
     * be bought (POST /v1/credit/purchases) */
    this.buyOpen = false;
    /** the other amount, where it is offered: any whole amount from its min to its max, on its price so many times */
    this.buyOther = null;
    /** the account's plan as GET /v1/billing/plan answers it; null, as the stand-in starts: plans are not open, both of
     * their routes answer 501 not_open, and no answer names a plan */
    this.plan = null;
    /** the account's bills as GET /v1/billing/invoices answers them, the newest first: not open while there is no plan */
    this.invoices = [];
    /** the credit's balance, in the account's currency (`currency`; fixed once `currencyFixed`), and each currency's
     * units to a dollar, as the API says its `*_usd` amounts by */
    this.creditUSD = 5;
    this.currency = "USD";
    this.currencyFixed = false;
    this.rates = { USD: 1, GBP: 0.8, EUR: 0.9 };
    this.creditEntries = [{ id: "ce_" + "w".repeat(26), object: "credit_entry", kind: "welcome", amount_usd: 5,
      reason: "Free credit to start with", machine: null, machine_name: null, deployment: null, deployment_name: null, at: "2026-10-23T12:00:00Z",
      updated_at: "2026-10-23T12:00:00Z" }];
    this.projects = new Map();
    this.keys = new Map();
    this.files = new Map();
    // My files' files, by path
    this.folderFiles = new Map();
    /** every backup taken, the oldest first */
    this.backups = [];
    /** what a machine reaches of its team's repositories, as GET /v1/machines/{id}/repositories answers them */
    this.repositories = [];
    /** by name: the value as it reached the API (never in an answer), and when it was made and set */
    this.secrets = new Map();
    /** the model chosen, by agent ("*": every agent), as GET /v1/agents shows it */
    this.chosen = new Map();
    /** the organisation's lists of the models its people may use, as /v1/models/allowed keeps them; and the one that holds
     * the key's own choices, which the models listed, the agents and a choice stand by */
    this.allowed = [];
    this.heldTo = null;
    /** each machine's points, by its id, as GET /v1/machines/{id}/metrics answers them */
    this.metrics = new Map();
    this.openPorts = new Map();
    /** each machine's apps, by name, made as APPS the first time they are asked for; the machines with no apps
     * came, which have none; and the ports an app opened as it was turned on, by machine and port: the app's name */
    this.apps = new Map();
    this.oldMachines = new Set();
    this.appPorts = new Map();
    /** the keys and connected agents let add and remove each machine's AI apps, and what agents added and removed there,
     * newest first: by machine */
    this.permissions = new Map();
    this.appChanges = new Map();
    /** the links made, without their secrets */
    this.links = [];
    this.idem = new Map();
    this.execs = [];
    this.screenActions = [];
    this.connections = 0;
    /** close every connection after its answer without saying so, as a server that times idle ones out does */
    this.closeAfterAnswer = false;
    /** every new machine answers 202, still starting, until a wait finds it running */
    this.startSlowly = false;
    /** false: web addresses are not served yet, and opening a port or making a link answers 503 not_open */
    this.addressesServed = true;
    /** programs signing in through the browser, by device code; `decide` says what the person did at each ask (from 1) */
    this.logins = new Map();
    this.decide = () => "approved";
    /** the organisation the one key that works was made in, with the person who made it, their role, teams and limits
     * there ({ id, name, person, role, teams, limits }); null for a key of a person's own account */
    this.org = null;
    /** what GET /v1/orgs answers a key of a person's own account */
    this.orgs = [];
    /** the account's events, the newest first, as GET /v1/audit pages them and GET /v1/audit/export gives them */
    this.audit = [];
    /** the key's person's notices, the newest first, as GET /v1/notices pages them; POST /v1/notices/{id}/read marks one
     * read, keeping the time it was first */
    this.notices = [];
    /** the organisation's other people a machine is given to, or asked of, by id ({ id, name, email, github_login }); the
     * requests to fork a machine for one of them or hand it off, by id; each team's rules as set, by its project; and
     * whether a fork for someone or a hand-off waits for a manager - as the rules' Ask has it - or is done at once */
    this.people = new Map();
    this.machineRequests = new Map();
    this.rules = new Map();
    this.givesWait = false;
    this.n = 0;
    this.sockets = new Set();
    this.deployClosed = false;
    // what each project put on GitHub was asked with, oldest first; and whether that opens later here
    this.githubAsked = [];
    this.githubLater = false;
    this.deployStuck = false;
    // how many looks at a new deployment of files find it still getting ready to run the app: files sent until then are refused
    this.deployFilesAfter = 0;
    this.deployImagesOpen = false;
    // what the live run in a deployment's runs says of its app's starts again once it ended by itself: null for none
    this.deployRestarts = null;
    // what a deployment read alone - GET, and its wait - says of a cheaper size its last day shows would do: null for none
    this.deploySizeNote = null;
    this.deployments = [];
    // each scheduled job's runs, the newest first, by its id
    this.jobRuns = new Map();
    // the changes that wait for Deploy, and those being deployed, the oldest first
    this.deployChanges = [];
    // each deployment's variables as they are live, by name: a plain value or an address another sets (a secret it gets by
    // name is on its list of secrets)
    this.deployVars = new Map();
    // the account's databases a deployment may be linked to as it is made: each one's name by its id (set by a test)
    this.databases = new Map();
    // the deploy projects made empty, alone, the oldest first
    this.deployAlone = [];
    // the copies made of each deploy project's Production, by project, the oldest first
    this.deployEnvs = new Map();
    // how many times each deployment's GitLab webhook was given a new token
    this.deployHooks = new Map();
    // each deployment's newest push of a version as an image, by its id; what each push was asked, the oldest first; and the
    // words a push fails with, where pushes fail
    this.deployImages = new Map();
    this.deployPushes = [];
    this.deployPushFails = null;
    this.deployRuns = new Map();
    this.deploySent = new Map();
    this.deployRepos = [];
    // what a deployment can start from: one is deployed by its id, one that opens later refused; one of several services
    // makes a project (POST /v1/deploy/projects with template), never one deployment
    this.deployTemplates = [
      {
        object: "deploy_template", id: "nextjs", name: "Next.js", category: "Frontend", block: "frontend", kinds: ["web"], marks: ["next"], available: true,
        opens_later: null, framework: "next", runtime: "node", build: "npm install && npm run build", start: "npm start", runs_as: "app", port: 3000,
        default_name: "next-app", dockerfile: null, size: "standard-4x-1gb", files: [".gitignore", "app/layout.js", "app/page.js", "package.json"],
        services: [],
      },
      {
        object: "deploy_template", id: "next-go-api", name: "Next.js + Go API", category: "Full stack", block: null, kinds: ["web", "api"], marks: ["next", "go"],
        available: true, opens_later: null, framework: null, runtime: null, build: null, start: null, runs_as: null, port: null, default_name: null,
        dockerfile: null, size: null, files: [],
        services: [
          { name: "web", framework: "next", runtime: "node", build: "npm ci && npm run build", start: "npm start", port: 3000, size: "standard-4x-1gb",
            files: [".gitignore", "app/hello.js", "app/layout.js", "app/page.js", "package-lock.json", "package.json"],
            variables: { API_URL: "${{api.ADDRESS}}" } },
          { name: "api", framework: "go", runtime: "go", build: "go build -o app .", start: "./app", port: 8080, size: "standard-4x-1gb",
            files: [".gitignore", "go.mod", "main.go"], variables: { WEB_ORIGIN: "${{web.ADDRESS}}" } },
        ],
      },
      {
        object: "deploy_template", id: "mysql", name: "MySQL", category: "Data", block: "database", kinds: ["mysql"], marks: ["mysql"], available: false,
        opens_later: "Needs a private network between services", framework: null, runtime: null, build: null, start: null, runs_as: null, port: null,
        default_name: null, dockerfile: null, size: null, files: [], services: [],
      },
    ];
    // each deployment's own domains; a check finds their records while domainsFound
    this.domains = new Map();
    this.domainsFound = false;
    // each deployment's TCP ports, and whether they are open yet
    this.tcpPorts = new Map();
    this.tcpOpen = false;
    this.pausedFrom = new Map(); // (a paused deployment's state before it was paused)
    // the account's rules for agents on Deploy, as GET /v1/deploy/rules answers them; while asAgent, the calls are an
    // agent's, made through the hosted MCP server's sign-in, and meet them: Ask me holds a write as a request of kind
    // deploy (deployRequests, by id), Never refuses it
    this.deployRules = { preview: "alone", prod: "alone", rollback: "alone", scale: "alone", limit: "ask", services: "alone", delete: "ask", terminal: "never" };
    this.asAgent = false;
    // each deploy project's autoscaling switch, on or off, and when it was last turned (by project)
    this.autoscale = new Map();
    this.autoscaleAt = new Map();
    // the deployments whose scaling its person set: the switch never takes one past its Most
    this.scalingSet = new Set();
    this.deployRequests = new Map();
    // the chats each deploy project's alerts go to (by project); what each was connected with, kept as it came (by chat), and
    // when it was last tested; while chatsRefuse says why, a test does not go
    this.deployChats = new Map();
    this.chatSecrets = new Map();
    this.chatTested = new Map();
    this.chatsRefuse = null;
    this.firstProject = this.addProject("Default").id;
    this.server = http.createServer((req, res) => {
      this.handle(req, res).catch((err) => {
        res.destroy(err);
      });
    });
    this.server.on("connection", (socket) => {
      this.connections += 1;
      socket.setNoDelay(true);
      this.sockets.add(socket);
      socket.on("close", () => this.sockets.delete(socket));
    });
  }

  async start() {
    await new Promise((resolve) => this.server.listen(0, "127.0.0.1", resolve));
    return this;
  }

  async stop() {
    for (const s of this.sockets) s.destroy();
    await new Promise((resolve) => this.server.close(resolve));
  }

  get url() {
    return `http://127.0.0.1:${this.server.address().port}`;
  }

  fault(method, path, opts = {}) {
    const f = { method, pattern: new RegExp(path), times: 1, ...opts };
    this.faults.push(f);
    return f;
  }

  requests(method, path) {
    const re = new RegExp(path);
    return this.seen.filter((s) => s.method === method && re.test(s.path));
  }

  next() {
    this.n += 1;
    return this.n;
  }

  addProject(name) {
    const p = { id: `prj_${String(this.next()).padStart(26, "0")}`, object: "project", name, created_at: "2026-10-23T07:00:00Z" };
    this.projects.set(p.id, p);
    return p;
  }

  addMachine({ name = "", project, labels, state = "running" } = {}) {
    const m = {
      id: `m_${String(this.next()).padStart(26, "0")}`,
      object: "machine",
      name,
      project: project ?? this.firstProject,
      state,
      size: { cpus: 2, memory_gb: 4, disk_gb: 32 },
      location: { city: "Helsinki", country: "FI" },
      cpus: 2,
      memory_gb: 4,
      sleep_when_idle: true,
      idle_after_s: 1800,
      labels: { ...(labels ?? {}) },
      secrets: [],
      network: { internet: "open", allow: [] },
      files_sealed: true,
      running_seconds: 1.5,
      created_at: "2026-10-23T07:00:00Z",
      last_used_at: null,
      made_by: this.madeBy(),
      held_by: this.heldBy(),
    };
    this.machines.set(m.id, m);
    return m;
  }

  /** Who what is made now is said to be made by: in an organisation, the person who made the key. */
  madeBy() {
    return this.org ? this.org.person.id : null;
  }

  /** Whose what is made now is said to be: in an organisation, the person who made the key, with their role there. */
  heldBy() {
    return this.org ? { id: this.org.person.id, name: this.org.person.name, role: this.org.role, level: null } : null;
  }

  keyView(n = 1) {
    return {
      id: `key_${n.toString(16).padStart(16, "0")}`,
      object: "key",
      name: "test",
      scopes: ["cloud:*"],
      projects: [],
      shown: "ak_live_aaaa…aaaa",
      state: "active",
      rate_per_minute: null,
      created_at: "2026-10-23T07:00:00Z",
      expires_at: null,
      last_used_at: null,
      made_by: this.madeBy(),
    };
  }

  problem(rid, p) {
    const doc = {
      type: `https://docs.wheelmachine.ai/errors/${p.code}`,
      title: TITLES[p.code] ?? "",
      status: p.status,
      detail: p.detail,
      code: p.code,
      request_id: rid,
    };
    const extra = { "content-type": "application/problem+json" };
    if (p.confirm) doc.confirm = p.confirm;
    if (p.notRun) doc.not_run = true;
    if (p.retryAfter) {
      doc.retry_after_s = p.retryAfter;
      extra["retry-after"] = String(Math.ceil(p.retryAfter));
    }
    return [p.status, doc, extra];
  }

  send(req, res, rid, status, payload, extra = {}, close = false) {
    let data;
    const headers = { "x-request-id": rid, "ratelimit-policy": '"key";q=600;w=60', ratelimit: '"key";r=599;t=1', ...extra };
    if (Buffer.isBuffer(payload)) {
      data = payload;
      headers["content-type"] ??= "application/octet-stream";
    } else if (payload === null || payload === undefined) {
      data = Buffer.alloc(0);
    } else {
      data = Buffer.from(JSON.stringify(payload));
      headers["content-type"] ??= "application/json";
    }
    if (close) headers.connection = "close";
    if (status !== 204) headers["content-length"] = String(data.length);
    res.writeHead(status, headers);
    if (this.closeAfterAnswer) res.on("finish", () => req.socket.end());
    res.end(status === 204 ? undefined : data);
  }

  async handle(req, res) {
    const url = new URL(req.url, "http://fake");
    const path = url.pathname;
    const method = req.method;
    const rid = `req_${String(this.next()).padStart(6, "0")}`;
    const headers = req.headers;
    const files = /^\/v1\/machines\/([^/]+)\/files$/.exec(path);
    if (method === "PUT" && files && !this.machines.has(files[1])) {
      // refused before the body is read, as the API does, and the connection closed
      this.seen.push({ method, path, query: url.searchParams, headers, body: Buffer.alloc(0), rid });
      this.send(req, res, rid, ...this.problem(rid, new Problem(404, "not_found", "no such machine")), true);
      return;
    }
    if ((headers["transfer-encoding"] ?? "").includes("chunked")) {
      await readBody(req);
      this.seen.push({ method, path, query: url.searchParams, headers, body: Buffer.alloc(0), rid });
      this.send(req, res, rid, ...this.problem(rid, new Problem(411, "invalid_request", "say how long the body is")), true);
      return;
    }
    const body = await readBody(req);
    const seen = { method, path, query: url.searchParams, headers, body, rid, json: () => (body.length ? JSON.parse(body) : undefined) };
    this.seen.push(seen);

    // a program signing in has no key yet
    const signingIn = method === "POST" && (path === "/v1/login/devices" || path === "/v1/login/devices/token");
    if (!signingIn && headers.authorization !== `Bearer ${KEY}`) {
      const code = headers.authorization === `Bearer ${REVOKED_KEY}` ? "key_revoked" : "unauthorized";
      this.send(req, res, rid, ...this.problem(rid, new Problem(401, code, "this key is not known")));
      return;
    }

    const fault = this.faults.find((f) => f.times > 0 && f.method === method && f.pattern.test(path));
    if (fault) {
      fault.times -= 1;
      if (fault.delay) await pause(fault.delay);
      if (fault.drop === "before") {
        req.socket.destroy();
        return;
      }
      if (fault.raw) {
        this.send(req, res, rid, fault.status ?? 502, Buffer.from(fault.raw[1]), { "content-type": fault.raw[0] });
        return;
      }
      if (fault.status) {
        const p = new Problem(fault.status, fault.code ?? "conflict", fault.detail ?? "a fault set by the test", fault.retryAfter);
        p.notRun = fault.notRun;
        this.send(req, res, rid, ...this.problem(rid, p));
        return;
      }
    }

    const [status, payload, extra] = this.idempotent(method, path, url.searchParams, headers, body, rid);
    if (fault?.drop === "after") {
      req.socket.destroy(); // acted on, and the answer lost
      return;
    }
    this.send(req, res, rid, status, payload, extra);
  }

  idempotent(method, path, query, headers, body, rid) {
    const key = headers["idempotency-key"];
    const create = CREATES.some(([m, p]) => m === method && p.test(path));
    if (!key || !create) return this.route(method, path, query, headers, body, rid);
    const digest = createHash("sha256").update(`${method} ${path}\n`).update(body).digest("hex");
    const kept = this.idem.get(key);
    if (kept) {
      if (kept.digest !== digest) {
        return this.problem(rid, new Problem(422, "invalid_request", "this Idempotency-Key was used with a different request"));
      }
      return [kept.status, kept.payload, { ...kept.extra, "idempotent-replayed": "true" }];
    }
    const [status, payload, extra] = this.route(method, path, query, headers, body, rid);
    if (status < 500 && status !== 429) {
      this.idem.set(key, { digest, status, payload, extra: extra.location ? { location: extra.location } : {} });
    }
    return [status, payload, extra];
  }

  // an amount in the account's currency, in dollars at its rate - as the API says each `*_usd` amount
  usd(v) {
    return v === null || v === undefined ? v : Math.round((v / this.rates[this.currency]) * 1e6) / 1e6;
  }

  // GET /v1/usage/limits as the API answers it, with the account's own limit as last set
  limitsAnswer() {
    const cap = this.ownLimit ?? null;
    const percent = cap ? Math.floor((12.5 / cap) * 100) : null;
    return {
      object: "usage_limits", month: "2026-10", currency: this.currency, resets_at: "2026-11-01T00:00:00Z", alert_percents: [50, 75, 90, 100],
      account: { name: "Test", kind: "person", currency: this.currency, month_cap: cap, month_cap_usd: this.usd(cap), in_force_amount: cap,
        in_force_usd: this.usd(cap), in_force: cap === null ? "" : "account", spent: 12.5, spent_usd: this.usd(12.5), percent,
        limited: cap !== null, set_by: null, set_at: null, wheelmachine: { month_cap: null, month_cap_usd: null, max_machines: 100, max_vcpus: null },
        changed_by: ["owner"], you_change: true },
      teams: [], people: [], yours: cap === null ? [] : [{ scope: "account", name: "Test", limit: cap, limit_usd: this.usd(cap), spent: 12.5,
        spent_usd: this.usd(12.5), percent, reached: false }],
      passed: [],
    };
  }

  // GET /v1/credit as the API answers it: its amounts in the account's currency, and in dollars beside them
  creditAnswer(data, next) {
    const buy = this.buyOpen ? { open: true, amounts: [10, 25, 50, 100], amounts_usd: [10, 25, 50, 100], paddle: { environment: "sandbox", client_token: "test_madeup0123" },
      other: this.buyOther }
      : { open: false, amounts: [], amounts_usd: [], paddle: null, other: null };
    const entries = data.map((e) => ({ ...e, amount: e.amount ?? e.amount_usd, amount_usd: this.usd(e.amount ?? e.amount_usd) }));
    return { object: "credit", account: "acct_test", currency: this.currency, currency_fixed: this.currencyFixed, balance: this.creditUSD,
      balance_usd: this.usd(this.creditUSD), empty: this.creditUSD <= 0, buy, low: 1, low_usd: this.usd(1), data: entries, next,
      ...(this.plan ? { plan: this.planBrief() } : {}) };
  }

  // the stand-in's plan in short, as /v1/me, /v1/credit and /v1/usage/limits say it: null for an account with none
  planBrief() {
    const p = this.plan ?? {};
    if (!p.plan) return null;
    return { id: p.plan, name: p.name, state: p.state, period_end: p.period?.end ?? null, included_left: p.included?.left ?? null,
      extra_used: p.extra?.used ?? null, extra_limit: p.extra?.limit ?? null };
  }

  route(method, path, query, headers, raw, rid) {
    let body;
    try {
      body = raw.length && (headers["content-type"] ?? "").startsWith("application/json") ? JSON.parse(raw) : undefined;
    } catch {
      return this.problem(rid, new Problem(400, "invalid_request", "the body is not JSON"));
    }
    try {
      // (the call's headers, for the routes that read one: a risky step's code)
      this.headers = headers;
      const [status, payload, extra] = this.routes(method, path, query, body, raw);
      return [status, this.withAIKeys(payload), extra];
    } catch (err) {
      if (err instanceof Problem) return this.problem(rid, err);
      throw err;
    }
  }

  page(query) {
    const limit = Number(query.get("limit") ?? "50");
    if (!(limit >= 1 && limit <= 200)) throw new Problem(400, "invalid_request", "limit is between 1 and 200");
    return [limit, query.get("after")];
  }

  /** Backups as the API lists them, the newest first and as many as `limit` (100 when left out): one machine's, or
   * every machine's; a deleted machine's go with it. */
  backupsOf(query, machine) {
    const limit = Number(query.get("limit") ?? "100");
    if (!(limit >= 1 && limit <= 200)) throw new Problem(400, "invalid_request", "limit is between 1 and 200");
    return [...this.backups].reverse()
      .filter((b) => (machine === undefined || b.machine === machine) && this.machines.get(b.machine).state !== "deleted")
      .slice(0, limit);
  }

  machine(id) {
    const m = this.machines.get(id);
    if (!m) throw new Problem(404, "not_found", "no such machine");
    return m;
  }

  inOrg() {
    if (!this.org) throw new Problem(409, "conflict", "Only an organisation's machines are handed off");
  }

  /** A person of the organisation by their id, e-mail address or GitHub login, as the API finds them. */
  teammate(who) {
    for (const p of [...this.people.values(), ...(this.org ? [this.org.person] : [])]) {
      if (who && [p.id, p.email, p.github_login].includes(who)) return { id: p.id, name: p.name };
    }
    throw new Problem(404, "not_found", "no such teammate");
  }

  rulesOf(project) {
    return { object: "team_rules", project, hand_offs: "ask", forks: "ask", open_internet: true, month_budget_usd: null,
      spent_usd: 0, open_machines: 0, models: "any", set_by: null, set_at: null, ...(this.rules.get(project) ?? {}) };
  }

  newRequest(kind, way, mach, holder, receiver, why) {
    const me = this.org.person;
    const q = { id: `rq_${String(this.next()).padStart(26, "0")}`, object: "request", kind, way,
      machine: mach ? { id: mach.id, name: mach.name } : null, holder: { id: holder.id, name: holder.name },
      receiver: { id: receiver.id, name: receiver.name }, asked_by: { id: me.id, name: me.name }, from_team: mach ? mach.project : null,
      to_team: null, why, state: "waiting", waiting_on: null, decided_by: null, decision_why: "", result: null, backup: null,
      cpus: null, failure: null, restarted: false, keys_revoked: 0, created_at: "2026-10-27T07:00:00Z", expires_at: "2026-10-28T07:00:00Z",
      done_at: null };
    this.machineRequests.set(q.id, q);
    return q;
  }

  /** A repository asked for a team of the person's, as the API takes it: waiting on the OK of the person who made the key (approve()),
   * then on a full manager of the team; a team the person is not in is no such team. */
  askRepo(body) {
    if (!this.org) {
      throw new Problem(409, "conflict", "repositories are asked for in an organisation: in your own account, you give a project its repositories yourself");
    }
    const b = only(body, ["kind", "team", "repo", "access", "connection", "why"]);
    if (!b.team || !b.repo || (b.access !== "read" && b.access !== "write")) {
      throw new Problem(400, "invalid_request", "team, repo and access (read or write) are each required");
    }
    if (!this.projects.has(b.team) || !(this.org.teams ?? []).includes(b.team)) throw new Problem(404, "not_found", "no such team");
    const me = this.org.person;
    for (const r of this.machineRequests.values()) {
      if (r.state === "waiting" && r.kind === "repo" && r.from_team === b.team && r.repo.toLowerCase() === b.repo.toLowerCase()) return [200, r, {}];
    }
    const q = this.newRequest("repo", "team", null, me, me, b.why ?? "");
    Object.assign(q, { from_team: b.team, repo: b.repo, access: b.access, connection: b.connection ?? null, waiting_on: { who: "asker", name: me.name } });
    return [201, q, { location: `/v1/requests/${q.id}` }];
  }

  /** A machine forked for a teammate, or handed off to them, with a key: waiting on the OK of the person who made the key (approve()), then
   * done, or waiting on a manager when gives wait; refused where the team's rules say Off, and for the person who holds
   * it already. */
  give(mach, kind, body) {
    this.inOrg();
    const b = only(body, ["to", "team", "why"]);
    if (!b.to) throw new Problem(400, "invalid_request", "to is the teammate: their id, e-mail address or GitHub login");
    const receiver = this.teammate(b.to);
    const holder = mach.held_by ?? { id: "", name: "" };
    if (receiver.id === holder.id) throw new Problem(409, "conflict", "it is theirs already");
    const rule = this.rulesOf(mach.project)[kind === "fork" ? "forks" : "hand_offs"];
    if (rule === "off") {
      throw new Problem(403, "forbidden", `${kind === "fork" ? "Forks" : "Hand-offs"}: Off in ${this.projects.get(mach.project).name}`);
    }
    for (const r of this.machineRequests.values()) {
      if (r.state === "waiting" && r.kind === kind && r.machine?.id === mach.id && r.receiver.id === receiver.id) return [200, r, {}];
    }
    const q = this.newRequest(kind, "give", mach, holder, receiver, b.why ?? "");
    if (b.team) {
      if (!this.projects.has(b.team)) throw new Problem(404, "not_found", "no such project of theirs");
      q.to_team = b.team;
    }
    q.waiting_on = { who: "asker", name: q.asked_by.name };
    return [201, q, { location: `/v1/requests/${q.id}` }];
  }

  /** A machine handed off, back with the one who handed it off - taken back by them, or given back by its holder - with a
   * key: waiting on the OK of the person who made the key (approve()); refused for one handed off by nobody, and for its holder taking it
   * back. */
  back(mach, taking, body) {
    this.inOrg();
    const b = only(body ?? {}, ["team"]);
    const me = { id: this.org.person.id, name: this.org.person.name };
    const holder = mach.held_by ?? { id: "", name: "" };
    if (taking && holder.id === me.id) throw new Problem(409, "conflict", "it is yours already");
    if (taking && mach.given_by?.id !== me.id) throw new Problem(403, "forbidden", "only the person who handed this machine off takes it back");
    if (!taking && !mach.given_by) throw new Problem(409, "conflict", "it was not handed to you: there is nobody to give it back to");
    const q = this.newRequest("hand_off", "back", mach, holder, mach.given_by ?? me, "");
    if (b.team) q.to_team = b.team;
    q.waiting_on = { who: "asker", name: q.asked_by.name };
    return [201, q, { location: `/v1/requests/${q.id}` }];
  }

  /** The backup a fork is asked from, by its id - the machine's newest for `latest` - checked with the size asked of it
   * as the API checks them; null for a fork of the machine as it is, which keeps its size. */
  forkFrom(mach, b) {
    if (b.cpus === 16) throw new Problem(400, "invalid_request", "16 CPUs are not offered yet: choose 2, 4 or 8");
    if (b.cpus !== undefined && ![2, 4, 8].includes(b.cpus)) throw new Problem(400, "invalid_request", "cpus is 2, 4 or 8");
    if (b.backup === undefined) {
      if (b.cpus !== undefined) {
        throw new Problem(400, "invalid_request", "cpus is only for a fork from a backup: a fork of the machine as it is now keeps its size");
      }
      return null;
    }
    const its = [...this.backups].reverse().find((x) => x.machine === mach.id && (b.backup === "latest" || x.id === b.backup));
    if (its) return its.id;
    if (b.backup !== "latest") throw new Problem(404, "not_found", "no such backup");
    throw new Problem(409, "conflict", "no backup of it yet: back it up first");
  }

  /** A member's fork of a machine they hold - of it as it is, or from one of its backups - but a full manager's of its
   * team, with a key: nothing made, but a request of theirs to them, its backup and size as asked, answered 202 and
   * waiting on the OK of the person who made the key (approve()), then on a full manager's; the one there is when asked again while it
   * waits; refused where the team's rules say Off. */
  ownFork(mach, backup, cpus) {
    const me = { id: this.org.person.id, name: this.org.person.name };
    if (this.rulesOf(mach.project).forks === "off") throw new Problem(403, "forbidden", `Forks: Off in ${this.projects.get(mach.project).name}`);
    for (const r of this.machineRequests.values()) {
      if (r.state === "waiting" && r.kind === "fork" && r.machine?.id === mach.id && r.receiver.id === me.id) return [200, r, {}];
    }
    const q = this.newRequest("fork", "give", mach, me, me, "");
    Object.assign(q, { backup, cpus, waiting_on: { who: "asker", name: me.name } });
    return [202, q, { location: `/v1/requests/${q.id}` }];
  }

  /** The OK of the person who made the key, of a request that waits for it, as they give it signed in to the dashboard: an ask then waits
   * for its holder's pick; a member's own fork for a full manager; a hand-off for a manager when gives wait and the team's
   * rules ask, else it is carried out - a fork made for its receiver, or the machine theirs, paused. */
  approve(requestId) {
    const q = this.machineRequests.get(requestId);
    if (q?.state !== "waiting" || q.waiting_on?.who !== "asker") throw new Error(`no request ${requestId} waits for the person who made the key`);
    if (q.kind === "repo") {
      // (a repository asked for a team waits for a full manager of it, an owner or an admin)
      q.waiting_on = { who: "manager", name: null };
      return q;
    }
    if (q.way === "ask") {
      q.waiting_on = { who: "holder", name: q.holder.name };
      return q;
    }
    if (q.kind === "fork" && q.holder.id === q.receiver.id) {
      // (every member's fork waits for a full manager, whatever givesWait says)
      q.waiting_on = { who: "manager", name: null };
      return q;
    }
    const mach = this.machines.get(q.machine.id);
    const rule = this.rulesOf(mach.project)[q.kind === "fork" ? "forks" : "hand_offs"];
    if (this.givesWait && rule === "ask") {
      q.waiting_on = { who: "manager", name: null };
      return q;
    }
    const given = { id: q.receiver.id, name: q.receiver.name, role: "member", level: null };
    const origin = { kind: q.kind, from: q.holder, machine_name: mach.name, at: "2026-10-27T07:00:00Z" };
    if (q.kind === "fork") {
      const made = this.addMachine({ name: `${mach.name}-fork`, project: q.to_team ?? mach.project, labels: mach.labels });
      Object.assign(made, { held_by: given, origin });
      q.result = made.id;
    } else if (q.way === "back") {
      Object.assign(mach, { held_by: given, origin: null, given_by: null, state: "paused" });
    } else {
      Object.assign(mach, { held_by: given, origin, given_by: q.holder, state: "paused" });
      if (q.to_team) mach.project = q.to_team;
    }
    Object.assign(q, { state: "done", waiting_on: null, decided_by: q.asked_by, done_at: "2026-10-27T07:00:01Z" });
    return q;
  }

  secretView(name) {
    const kept = this.secrets.get(name);
    const used = [...this.machines.values()].filter((m) => m.state !== "deleted" && m.secrets.includes(name)).map((m) => m.id).sort();
    const deployed = this.deployments.filter((d) => d.secrets.includes(name)).map((d) => d.id).sort();
    return { object: "secret", name, machines: used, deployments: deployed, outside: kept.outside ?? null, every_machine: !!kept.every_machine,
      created_at: kept.created_at, updated_at: kept.updated_at };
  }

  // How a secret is kept, as the API says it: `outside` left out (or null) the name's preset when it has one, true the
  // preset (refused for a name with none), false an ordinary secret, an object a policy of its own; `every_machine`
  // left out true for a preset's, and only for a secret kept outside.
  keptAs(name, b) {
    const preset = PRESETS.find((p) => p.names.includes(name));
    const asPreset = preset && { preset: preset.id, hosts: preset.hosts, header: preset.headers[0].name, format: preset.headers[0].format,
      headers: preset.headers, query: preset.query };
    let outside;
    if (b.outside === undefined || b.outside === null) outside = asPreset ?? null;
    else if (b.outside === true) {
      if (!asPreset) throw new Problem(400, "invalid_request", `${name} is not a name the API knows as an AI key`);
      outside = asPreset;
    } else if (b.outside === false) outside = null;
    else if (typeof b.outside === "object" && Array.isArray(b.outside.hosts) && b.outside.header) {
      const format = b.outside.format || "{value}";
      outside = { preset: null, hosts: [...b.outside.hosts], header: b.outside.header, format, headers: [{ name: b.outside.header, format }], query: [] };
    } else throw new Problem(400, "invalid_request", "`outside` is true, false, or an object of hosts, header and format");
    let every = b.every_machine;
    if (every === undefined) every = !!(outside && outside.preset);
    if (typeof every !== "boolean") throw new Problem(400, "invalid_request", "every_machine must be bool");
    if (every && !outside) throw new Problem(400, "invalid_request", "only a secret kept outside the machines can be on every machine");
    return { outside, every };
  }

  // A machine as answered, with the AI keys that reach it as the API says them: an open machine every key on every
  // machine, one that reaches only its list those with a host on it, a closed one none.
  withAIKeys(payload) {
    if (payload && payload.object === "list" && Array.isArray(payload.data)) return { ...payload, data: payload.data.map((x) => this.withAIKeys(x)) };
    if (!(payload && payload.object === "machine")) return payload;
    const net = payload.network ?? { internet: "open", allow: [] };
    const reaches = (outside) => {
      if (payload.state === "deleted" || net.internet === "closed") return false;
      if (net.internet !== "allowed") return true;
      return outside.hosts.some((h) => net.allow.some((a) => a === h || (a.startsWith("*.") && (h === a.slice(2) || h.endsWith(a.slice(1))))));
    };
    const ai_keys = [...this.secrets.keys()].sort().filter((n) => {
      const kept = this.secrets.get(n);
      return kept.every_machine && kept.outside && reaches(kept.outside);
    });
    return { ...payload, ai_keys };
  }

  secretNames(names) {
    if (names === undefined) return undefined;
    if (!Array.isArray(names)) throw new Problem(400, "invalid_request", "secrets is a list of names");
    for (const n of names) {
      if (!this.secrets.has(n)) throw new Problem(400, "invalid_request", `no secret ${n}: set it first (PUT /v1/secrets/${n})`);
    }
    return [...new Set(names)].sort();
  }

  /** A port as the API takes one: a whole number from 1 to 65535 (in a path, its digits). */
  port(value) {
    if (!Number.isInteger(value) || value < 1 || value > 65535) throw new Problem(400, "invalid_request", "a port is a whole number from 1 to 65535");
    return value;
  }

  /** Deploy, as the API answers it: a run ends at a wait, or goes on for ever while `deployStuck`. */
  deployRoutes(method, path, query, body, raw) {
    if (this.deployClosed) throw new Problem(501, "not_open", "Deploy is not open yet");
    const held = this.deployRuled(method, path, body);
    if (held) return held;
    if (/^\/v1\/deployments\/[^/]+\/domains(?:\/|$)/.test(path)) return this.domainRoutes(method, path, body);
    if (/^\/v1\/deployments\/[^/]+\/tcp-ports(?:\/|$)/.test(path)) return this.tcpPortRoutes(method, path, body);
    const list = (data) => [200, { object: "list", data, next: null }, {}];
    const asked = (name) => query.get(name) ?? undefined;
    if (path === "/v1/deployments" && method === "GET") {
      return list(this.deployments.filter((d) => !asked("project") || d.project === asked("project")).reverse());
    }
    if (path === "/v1/deployments" && method === "POST") {
      const b = { ...only(body, ["name", "project", "source", "template", "branch", "build", "start", "port", "cpus", "plan", "type", "region", "secrets",
        "keep_awake", "idle_after_s", "runs_as", "schedule", "time_limit_s", "health_timeout_s", "dockerfile", "reach", "disk", "upload_limit_mb", "watch",
        "before_start", "variables", "database"]) };
      const variables = madeVariables(b);
      for (const [name, src] of this.linked(b, variables)) variables.set(name, src);
      const d = this.deploymentFrom(b);
      this.beginFirstRun(d);
      this.deployments.push(d);
      if (variables.size > 0) this.deployVars.set(d.id, variables);
      return [201, d, {}];
    }
    if (path === "/v1/deployments/detect" && method === "POST") {
      const b = only(body, ["source", "branch", "files", "reach", "as_code", "image"]);
      if (b.image !== undefined) {
        // (an image by its name, asked alone: the size a deployment of it starts at, as create() makes it with none, and nothing
        // read of it - as the API says it)
        if (Object.keys(b).length > 1) throw new Problem(400, "invalid_request", 'give an image alone: {"image": "mysql:8.4"}');
        return [200, { object: "deploy_guess", runtime: "docker", framework: null, build: "", start: "", port: 0, note: null, dockerfile: null,
          size: deployFits(null, b.image, null, null) }, {}];
      }
      if (!b.source && b.files == null) throw new Problem(400, "invalid_request", "say which code");
      return [200, { object: "deploy_guess", runtime: "node", build: "npm ci", start: "npm start", port: 3000, note: null, size: "standard-2x-512mb" }, {}];
    }
    if (path === "/v1/deployments/repos" && method === "GET") {
      return list(this.deployRepos.filter((r) => !asked("connection") || r.connection === asked("connection")));
    }
    if (path === "/v1/deployments/branches" && method === "GET") {
      return [200, { object: "list", data: [{ object: "deploy_branch", name: "main", commit: "abc" }], default: "main", known: true, next: null }, {}];
    }
    const m = /^\/v1\/deployments\/([^/]+)(?:\/([a-z-]+))?$/.exec(path);
    if (!m) throw new Problem(404, "not_found", "no such route");
    const d = this.deployments.find((x) => x.id === m[1]);
    if (!d) throw new Problem(404, "not_found", "no such deployment");
    const action = m[2];
    if (action === undefined && method === "GET") {
      if (d.state === "waiting_for_files" && d.run.step === "machine" && --this.deployFilesAfter <= 0) d.run.step = "files";
      return [200, this.readAlone(d), {}];
    }
    if (action === undefined && method === "PATCH") {
      const { plan, idle_after_s: idleAfter, ...b } = only(body, ["name", "branch", "build", "start", "port", "keep_awake", "idle_after_s", "auto_roll",
        "schedule", "time_limit_s", "health_timeout_s", "dockerfile", "image", "username", "password_secret", "reach", "upload_limit_mb", "watch",
        "before_start", "plan"]);
      // (how long it waits idle before it sleeps: checked before anything of the change is made, against whether it sleeps once
      // it is - and the time it has kept where it sleeps on with none said, half an hour where it is let sleep with none)
      const sleeps = b.keep_awake === undefined ? !d.keep_awake : b.keep_awake === false;
      idleAfterChecked(idleAfter, d.runs_as ?? "app", Boolean(d.type), b.keep_awake, sleeps);
      const after = idleAfter ?? (sleeps && !d.keep_awake ? d.idle_after_s : null);
      // (its size: moved by a run of its live version, begun now - never while it is paused or a deploy of it goes)
      let size;
      if (plan !== undefined) {
        [size] = sizeChangeOf(d, plan);
        if (size === d.plan?.size) size = undefined;
        else if (d.state === "paused") throw new Problem(409, "conflict", "it is paused: resume it first, then change its size");
        else if (d.run && d.run.ended_at === null) throw new Problem(409, "conflict", "a deploy of it is under way: change its size once it ends");
      }
      if (b.watch !== undefined) b.watch = watchOf(b.watch, d.source.kind);
      if (b.before_start !== undefined) {
        b.before_start = beforeStartOf(b.before_start);
        if (b.before_start && d.kind === "preview") throw new Problem(400, "invalid_request", "a preview never runs a command before it starts");
      }
      if ((b.schedule !== undefined || b.time_limit_s !== undefined) && d.runs_as !== "job") throw new Problem(400, "invalid_request", "schedule is for a scheduled job");
      if (b.health_timeout_s !== undefined) b.health_timeout_s = healthTimeout(b.health_timeout_s, d.runs_as ?? "app");
      if (b.upload_limit_mb !== undefined) uploadLimitOf(b.upload_limit_mb, d.runs_as ?? "app");
      for (const k of ["image", "username", "password_secret"]) {
        if (k in b) {
          d.source[k] = b[k] || null;
          delete b[k];
        }
      }
      if (b.reach !== undefined) b.reach = reachOf(b.reach);
      Object.assign(d, b);
      d.idle_after_s = idleAfterShown(d, after);
      if (b.schedule !== undefined) d.schedule = b.schedule || null;
      if (size !== undefined) {
        Object.assign(d, sizedAt(size));
        if (d.live_run) this.beginDeployRun(d, "restart", "unpack");
      }
      return [200, d, {}];
    }
    if (action === undefined && method === "DELETE") {
      if (d.disk && query.get("confirm") !== d.name) {
        throw new Problem(400, "invalid_request", "It has a disk: deleting it deletes every file on its disk. To delete it, say its name in confirm.");
      }
      this.deployments.splice(this.deployments.indexOf(d), 1);
      this.deployChanges = this.deployChanges.filter((c) => c.service !== d.id);
      this.deployVars.delete(d.id);
      return [204, null, {}];
    }
    if (action === "redeploy" && method === "POST") {
      const b = only(body ?? {}, ["commit"]);
      if (d.state === "waiting_for_deploy") throw new Problem(409, "conflict", "it is added with the next Deploy: press Deploy");
      if (d.run && d.run.ended_at === null) throw new Problem(409, "conflict", "a deploy of it is under way: wait for it to end");
      let commit = null;
      if (b.commit !== undefined) {
        const asked = String(b.commit).toLowerCase();
        commit = (this.deployRuns.get(d.id) ?? []).map((r) => r.commit).find((c) => asked.length >= 7 && c && c.startsWith(asked)) ?? null;
        if (commit === null) throw new Problem(400, "invalid_request", `commit ${asked} is not one this deployment has deployed: its runs show those it has`);
      }
      this.beginDeployRun(d, "redeploy", "fetch");
      d.run.commit = commit;
      return [202, d, {}];
    }
    if ((action === "pause" || action === "resume") && method === "POST") {
      // (a pause, said until it is resumed; asked again, the same)
      if (action === "pause" && d.state !== "paused") {
        this.pausedFrom.set(d.id, d.state);
        d.state = "paused";
      } else if (action === "resume" && d.state === "paused") {
        d.state = this.pausedFrom.get(d.id) ?? "live";
        this.pausedFrom.delete(d.id);
      }
      return [200, d, {}];
    }
    if (action === "rollback" && method === "POST") {
      const b = only(body ?? {}, ["run"]);
      if (d.run && d.run.ended_at === null) throw new Problem(409, "conflict", "a deploy of it is under way: wait for it to end");
      const kept = (this.deployRuns.get(d.id) ?? []).filter((r) => r.state === "live").slice(0, 3);
      const to = kept.slice(1).find((r) => b.run === undefined || r.id === b.run);
      if (to === undefined) throw new Problem(409, "conflict", "that version is no longer kept: it keeps the live version and the two before it");
      this.beginDeployRun(d, "rollback", "unpack");
      d.run.rollback_to = to.id;
      return [202, d, {}];
    }
    if (action === "restart" && method === "POST") {
      // (the live version started again as it is: its run's version the live one's release, its commit the live one's)
      only(body ?? {}, []);
      if (d.run && d.run.ended_at === null) throw new Problem(409, "conflict", "a deploy of it is under way: wait for it to end");
      if (d.runs_as === "job") throw new Problem(409, "conflict", "a scheduled job has nothing running to restart: it runs on its schedule, or when it is run now");
      const live = (this.deployRuns.get(d.id) ?? []).find((r) => r.id === d.live_run);
      if (live === undefined) throw new Problem(409, "conflict", "it has no version live to restart: deploy it first");
      this.beginDeployRun(d, "restart", "unpack");
      Object.assign(d.run, { rollback_to: live.rollback_to ?? live.id, commit: live.commit });
      return [202, d, {}];
    }
    if (action === "files" && method === "PUT") {
      if (d.state === "waiting_for_deploy") throw new Problem(409, "conflict", "it is added with the next Deploy: press Deploy, then send its files");
      if (d.run && d.run.ended_at === null && d.run.step === "machine") throw new Problem(409, "conflict", "it is not ready for its files yet: send them again in a moment");
      this.deploySent.set(d.id, Buffer.from(raw));
      if (d.state === "waiting_for_code") {
        // (an empty block's code, come at last: its first run)
        Object.assign(d, { state: "building", needs: null });
      }
      if (d.state === "waiting_for_files") {
        d.state = "building";
        d.run.step = "fetch";
      } else {
        this.beginDeployRun(d, "files", "fetch");
      }
      return [202, d, {}];
    }
    if (action === "wait" && method === "GET") {
      if (this.deployStuck) throw new Problem(408, "timeout", "it is still deploying");
      if (d.run && d.run.ended_at === null) {
        for (const r of this.deployRuns.get(d.id) ?? []) r.live = false;
        // (built in 12 s here; a rollback builds nothing)
        Object.assign(d.run, { state: "live", ended_at: "2026-10-23T07:05:00Z", live: true, build_s: d.run.rollback_to ? null : 12, took_ms: 300000 });
        // (a repository's fetched with its commit's title, in three steps; files' with none)
        const fetched = d.source.kind !== "upload";
        Object.assign(d.run, {
          message: fetched ? "Fix the cart total" : null,
          steps: [
            { step: "fetch", state: "done", started_at: "2026-10-23T07:00:00.000Z", ended_at: "2026-10-23T07:00:02.000Z", took_ms: 2000 },
            { step: "build", state: "done", started_at: "2026-10-23T07:00:02.000Z", ended_at: "2026-10-23T07:04:59.500Z", took_ms: 297500 },
            { step: "open", state: "done", started_at: "2026-10-23T07:04:59.500Z", ended_at: "2026-10-23T07:05:00.000Z", took_ms: 500 },
          ],
        });
        // (the address of its project's name, for the first service of its project; every other's, its own name and its
        // project's)
        Object.assign(d, {
          state: "live", live_at: "2026-10-23T07:05:00Z", url: this.serviceAddress(d), live_run: d.run.id,
          runtime: fetched ? "node" : null,
        });
        // (the changes its run deployed, applied: a variable to its variables, or its list of secrets; a service added, added
        // once its first run is done)
        for (const c of this.deployChanges.filter((x) => x.run === d.run.id)) {
          if (c.kind === "var") this.varApplied(d, c.field, c.after);
          else if (c.field === "size") Object.assign(d, sizedAt(c.after));
          else if (c.field === "keep_awake" && c.after !== d.keep_awake) {
            // (let sleep, it waits half an hour, as the API has it; kept awake, none - its time kept while it sleeps on)
            d.keep_awake = c.after;
            d.idle_after_s = idleAfterShown(d, null);
          } else if (c.kind !== "add") d[c.field] = c.after;
        }
        this.deployChanges = this.deployChanges.filter((x) => x.run !== d.run.id);
      }
      return [200, this.readAlone(d), {}];
    }
    if (action === "runs" && method === "GET") {
      const runs = this.deployRuns.get(d.id) ?? [];
      const live = runs.filter((r) => r.state === "live").slice(0, 3);
      for (const r of runs) r.kept = live.includes(r);
      if (this.deployRestarts === null) return list(runs);
      return list(runs.map((r) => ({ ...r, restarts: r.id === d.live_run ? this.deployRestarts : null })));
    }
    if (action === "logs" && method === "GET" && asked("kind") === "requests") {
      const at = Number(asked("since") ?? 0);
      const want = asked("status") ?? "";
      const lines = [0, 1, 2].filter((i) => i >= at).map((i) => ({ at: `2026-11-22T10:00:3${i}.123Z`, method: "GET", path: `/cart/${i}`, status: i % 2 ? 502 : 200,
        ms: 12.4 + i, bytes_in: 412, bytes_out: 5120, request_id: `req_${i}`, instance: i % 2 ? null : 1 }));
      return [200, { object: "deploy_request_lines", kind: "requests", lines: lines.filter((l) => !want || want.includes(`${Math.floor(l.status / 100)}xx`)),
        not_kept: query.has("since") ? [] : [{ at: "2026-11-22T10:00:30Z", count: 50 }], next: "3", more: false }, {}];
    }
    if (action === "logs" && method === "GET" && query.has("since")) {
      const at = asked("since") ? Number(asked("since").slice(2)) : 0;
      const want = asked("stream") ?? "all";
      const lines = [0, 1, 2].filter((i) => i >= at).map((i) => ({ at: `2026-10-23T07:05:0${i}.000Z`, stream: i % 2 ? "stderr" : "stdout", instance: 1, text: `line ${i}` }));
      return [200, { object: "deploy_log_lines", kind: "app", run: d.run.id, lines: lines.filter((l) => want === "all" || l.stream === want),
        next: "c_3", more: false, missed: false, done: false }, {}];
    }
    if (action === "metrics" && method === "GET") return [200, deployMetrics([d], query), {}];
    if (action === "logs" && method === "GET") {
      return [200, { object: "deploy_log", kind: asked("kind") ?? "build", run: asked("run") ?? d.run.id, text: "built", done: true }, {}];
    }
    if (action === "image" && method === "POST") {
      // (a version pushed as an image, as the API begins a push: the live version, or one it keeps; one push at a time)
      const b = only(body ?? {}, ["to", "username", "password_secret", "run"]);
      const to = imageFullName(b.to);
      if (to === null) {
        throw new Problem(400, "invalid_request",
          "to is where it is pushed, as a registry names an image, such as ghcr.io/acme/web:1: a tag, never a digest, which the registry gives it");
      }
      if (!b.username !== !b.password_secret) {
        throw new Problem(400, "invalid_request", 'a registry is signed in to with both: {"username": "acme", "password_secret": "REGISTRY_TOKEN"}');
      }
      if (d.live_run === null) throw new Problem(409, "conflict", "it has no version live to push: deploy it first");
      if (this.deployImages.get(d.id)?.state === "pushing") throw new Problem(409, "conflict", "a push of it is under way: wait for it to end");
      const run = b.run ?? d.live_run;
      const kept = (this.deployRuns.get(d.id) ?? []).filter((r) => r.state === "live").slice(0, 3);
      if (!kept.some((r) => r.id === run)) throw new Problem(409, "conflict", "that version is no longer kept: it keeps the live version and the two before it");
      const push = { object: "deploy_image", id: `dpi_${String(this.next()).padStart(26, "0")}`, state: "pushing", to, run, digest: null, size_bytes: null,
        base: null, failure: null, started_at: "2026-10-23T07:10:00Z", ended_at: null };
      this.deployImages.set(d.id, push);
      this.deployPushes.push(b);
      return [202, { ...push }, {}];
    }
    if (action === "image" && method === "GET") {
      // (its newest push, ended at the first look: pushed - with what the registry keeps it as, and for a version of code the base
      // it was put on - or failed, in the words deployPushFails says)
      const push = this.deployImages.get(d.id);
      if (push === undefined) throw new Problem(404, "not_found", `it has not been pushed as an image: push it first (POST /v1/deployments/${d.id}/image)`);
      if (push.state === "pushing") {
        push.ended_at = "2026-10-23T07:11:00Z";
        if (this.deployPushFails) {
          Object.assign(push, { state: "failed", failure: this.deployPushFails });
        } else {
          Object.assign(push, { state: "pushed", digest: `sha256:${createHash("sha256").update(`${push.id} ${push.to}`).digest("hex")}`, size_bytes: 48 << 20,
            base: d.source.kind === "image" || d.dockerfile ? null : "node:22-trixie-slim" });
        }
      }
      return [200, { ...push }, {}];
    }
    if (action === "push-hook" && (method === "GET" || method === "POST")) {
      if (d.source.kind !== "repo") throw new Problem(404, "not_found", "it has no webhook: only a deployment of a repository on GitLab takes its pushes through one");
      if (method === "POST") this.deployHooks.set(d.id, (this.deployHooks.get(d.id) ?? 0) + 1);
      return [200, { object: "deploy_push_hook", url: `https://api.wheelmachine.ai/v1/webhooks/gitlab/${d.id}`, token: `hook-${d.id}-${this.deployHooks.get(d.id) ?? 0}` }, {}];
    }
    throw new Problem(404, "not_found", "no such route");
  }

  /**
   * A template as the API takes one: one of the list that can be deployed now - and, for one deployment, of one service: one
   * of several makes a project (`whole`).
   */
  templateOf(tid, whole = false) {
    const template = this.deployTemplates.find((t) => t.id === tid);
    if (!template) throw new Problem(400, "invalid_request", `there is no template ${tid}: GET /v1/deploy/templates lists them`);
    if (!template.available) {
      const why = template.opens_later ?? "";
      throw new Problem(400, "invalid_request", `${template.name} opens later: it ${why.slice(0, 1).toLowerCase()}${why.slice(1)}.`);
    }
    if (template.services.length > 0 && !whole) {
      throw new Problem(400, "invalid_request", `${template.name} is a project of several services: make a project from it (POST /v1/deploy/projects)`);
    }
    return template;
  }

  /**
   * A deployment as the API makes one from what it is asked (`b`, its fields checked): a project of its own around it, called
   * as it is, and no run yet - not kept.
   */
  deploymentFrom(b) {
    let src = only(b.source, ["connection", "repo", "url", "upload", "image", "username", "password_secret"]);
    // (a template, as the API takes one: its own files, and what it says where nothing is said)
    let template = null;
    if (b.template !== undefined) {
      if (Object.keys(src).length > 0 || b.branch !== undefined) throw new Problem(400, "invalid_request", "a template brings its own files: leave source and branch out");
      template = this.templateOf(b.template);
      src = { upload: true };
      for (const k of ["build", "start", "port"]) b[k] ??= template[k];
      b.name ??= template.default_name;
    }
    if (Boolean(src.connection) !== Boolean(src.repo) || [src.repo, src.url, src.upload, src.image].filter(Boolean).length !== 1) {
      throw new Problem(400, "invalid_request", "say which code");
    }
    const runsAs = b.runs_as ?? template?.runs_as ?? "app";
    if (!["app", "worker", "job"].includes(runsAs)) throw new Problem(400, "invalid_request", "runs_as is app, worker or job");
    if (runsAs !== "app" && b.port !== undefined && template?.runs_as !== runsAs) {
      throw new Problem(400, "invalid_request", `${runsAs === "job" ? "a scheduled job" : "a worker"} has no web address: leave port out`);
    }
    if (runsAs !== "job" && (b.schedule !== undefined || b.time_limit_s !== undefined)) throw new Problem(400, "invalid_request", "schedule is for a scheduled job");
    const timeout = b.health_timeout_s === undefined ? null : healthTimeout(b.health_timeout_s, runsAs);
    idleAfterChecked(b.idle_after_s, runsAs, Boolean(b.type), b.keep_awake, b.keep_awake === false);
    const beforeStart = beforeStartOf(b.before_start);
    // (one that runs an image - of an image, or built from its Dockerfile - runs its image's own command on the port its image
    // says, where none is given)
    const images = Boolean(src.image) || b.dockerfile !== undefined;
    if (Boolean(src.username) !== Boolean(src.password_secret)) {
      throw new Problem(400, "invalid_request", "a private image is signed in to with both: username and password_secret");
    }
    if (!images && (!b.start || (runsAs === "app" && !b.port))) throw new Problem(400, "invalid_request", "say how the app starts, and on which port");
    const [size, cpus] = deploySizeOf(b, deployFits(template?.framework, src.image, b.dockerfile, b.build));
    const n = this.next();
    const kind = src.upload ? "upload" : src.url ? "url" : src.image ? "image" : "repo";
    const d = {
      object: "deployment", id: `dep_${String(n).padStart(26, "0")}`, name: b.name ?? "app", project: b.project ?? this.firstProject, held_by: null,
      deploy_project: `dpj_${String(n).padStart(26, "0")}`, environment: `den_${String(n).padStart(26, "0")}`,
      kind: "production", source: { kind, provider: null, connection: src.connection ?? null, host: null, repo: src.repo ?? null, url: src.url ?? null,
        image: src.image ?? null, username: src.username ?? null, password_secret: src.password_secret ?? null },
      dockerfile: b.dockerfile ?? null, port_from_image: images && runsAs === "app" && !b.port, digest: null,
      branch: b.branch ?? null, commit: null, build: b.build ?? "", start: b.start ?? "", port: b.port ?? 0, cpus, type: null, region: b.region ?? null,
      plan: { kind: size.split("-")[0], size }, estimate: estimateOf(size),
      keep_awake: b.keep_awake ?? runsAs !== "job", secrets: b.secrets ?? [], url: null,
      state: kind === "upload" && !template ? "waiting_for_files" : "building", last_status: null, run: null,
      created_at: "2026-10-23T07:00:00Z", updated_at: "2026-10-23T07:00:00Z", live_at: null,
      live_run: null, asleep: false, restarts_24h: 0, restarted_at: null, runtime: null,
      template: template?.id ?? null, framework: template?.framework ?? null, root: null,
      runs_as: runsAs, schedule: null, next_run_at: null, time_limit_s: null, last_job_run: null, health_timeout_s: timeout, before_start: beforeStart, reach: reachOf(b.reach), needs: null,
      watch: watchOf(b.watch, kind),
      disk: b.disk === undefined ? null : this.diskMade(null, b.disk),
      upload_limit_mb: uploadLimitOf(b.upload_limit_mb ?? 0, runsAs),
    };
    if (runsAs !== "app") d.port = null;
    if (runsAs === "worker") d.keep_awake = true;
    if (runsAs === "job") Object.assign(d, { schedule: b.schedule || null, time_limit_s: b.time_limit_s ?? 3600 });
    d.idle_after_s = idleAfterShown(d, b.idle_after_s);
    d.scaling = scalingAtFirst(d);
    return d;
  }

  /** A deployment's first run begun: one of files waits for them (a template's are sent by the API itself: nothing waits for them). */
  beginFirstRun(d) {
    const files = d.source.kind === "upload" && !d.template;
    d.state = files ? "waiting_for_files" : "building";
    this.beginDeployRun(d, "first", files && !this.deployFilesAfter ? "files" : "machine");
  }

  /**
   * The variables a database of the account gives a deployment linked to it as it is made (taken out of `b`), by its id or its
   * name: each name its own variables and secrets do not give. Another, or none, is no such database, nothing made.
   */
  linked(b, variables) {
    const asked = b.database;
    delete b.database;
    if (!asked) return new Map();
    const found = [...this.databases].find(([id, name]) => asked === id || asked === name);
    if (found === undefined) throw new Problem(404, "not_found", "no such database");
    return new Map(DATABASE_NAMES.filter(([name]) => !variables.has(name) && !(b.secrets ?? []).includes(name))
      .map(([name, value]) => [name, { from_database: { database: found[0], name: found[1], value } }]));
  }

  /**
   * A service added to a project, as the API adds one: in its Production, its team and its place - deployed at once where
   * Production has none, else waiting for Deploy, with a change of kind add.
   */
  addService(project, alone, ds, body) {
    const b = { ...only(body, ["name", "kind", "source", "template", "root", "branch", "build", "dockerfile", "start", "port", "cpus", "plan", "type",
      "region", "secrets", "keep_awake", "idle_after_s", "health_path", "health_timeout_s", "push_deploys", "previews", "previews_get_secrets", "schedule",
      "time_limit_s", "environment", "reach", "disk", "upload_limit_mb", "watch", "before_start", "variables", "database"]) };
    const variables = madeVariables(b);
    for (const [name, src] of this.linked(b, variables)) variables.set(name, src);
    if (b.kind !== undefined) {
      // (the kind of service, how it runs: an app unless it says a worker or a job - a template says its own)
      if (!["app", "worker", "job"].includes(b.kind)) throw new Problem(400, "invalid_request", "kind is app, worker or job");
      const template = this.deployTemplates.find((t) => t.id === b.template);
      if (template && (template.runs_as ?? "app") !== b.kind) throw new Problem(400, "invalid_request", "a template says how it runs: leave kind out");
      b.runs_as = b.kind;
    }
    delete b.kind;
    const first = ds[0];
    const env = first ? first.environment : alone.environments[0].id;
    const place = first ? first.region : alone.place;
    if ((b.environment ?? env) !== env) throw new Problem(400, "invalid_request", "a service is added to Production: leave environment out");
    if (![undefined, "", place].includes(b.region)) throw new Problem(400, "invalid_request", "a service runs where its project runs: leave region out");
    delete b.environment;
    delete b.region;
    let root = String(b.root ?? "").trim();
    delete b.root;
    if (root === ".") root = "";
    if (root && (root.length > 200 || root.startsWith("/") || root.endsWith("/")
      || root.split("/").some((part) => part === "." || part === ".." || !/^[A-Za-z0-9._-]+$/.test(part)))) {
      throw new Problem(400, "invalid_request", "root is a folder of the repository, such as apps/web");
    }
    if (root && (b.template !== undefined || b.source?.upload)) throw new Problem(400, "invalid_request", "root is a folder of a repository: files and templates have none");
    if (root && b.source?.image) throw new Problem(400, "invalid_request", "root is a folder of a repository: an image has none");
    const d = this.deploymentFrom(b);
    const others = ds.filter((x) => x.environment === env);
    if (others.some((x) => x.name === d.name)) {
      throw new Problem(409, "conflict", `This project has a service called ${d.name} already: give it another name.`);
    }
    Object.assign(d, {
      project: first ? first.project : alone.project, deploy_project: project, environment: env, region: place, root: root || null,
      health_path: b.health_path ?? null, push_deploys: b.push_deploys ?? d.source.kind === "repo", previews: b.previews ?? false,
      previews_get_secrets: b.previews_get_secrets ?? false,
    });
    if (others.length > 0) {
      // (nothing of it runs until Deploy: the change that adds it waits, and Deploy begins its first run)
      d.state = "waiting_for_deploy";
      this.deployments.push(d);
      this.deployChanges.push({
        object: "deploy_change", id: `chg_${String(this.next()).padStart(26, "0")}`, project, environment: env, service: d.id, kind: "add", field: null,
        before: null, after: null, words: `${d.name} is added`, state: "waiting", run: null, failure: null, replaced: null,
        by: { kind: "person", id: "acc_first", name: "Ada", handle: "ada", logo: null }, created_at: "2026-10-23T07:00:00Z",
      });
    } else {
      this.beginFirstRun(d);
      this.deployments.push(d);
    }
    // (its own variables at once, not changes that wait)
    if (variables.size > 0) this.deployVars.set(d.id, variables);
    return [201, d, { location: `/v1/deployments/${d.id}` }];
  }

  /** The name of a deployment's project: as it was made, for one made alone; else as its first deployment is called. */
  projectName(d) {
    const alone = this.deployAlone.find((p) => p.id === d.deploy_project);
    if (alone) return alone.name;
    return (this.deployments.find((x) => x.deploy_project === d.deploy_project) ?? d).name;
  }

  /** The address of a deployment's project's name, as the API gives it. */
  nameAddress(d) {
    return `https://${this.projectName(d).toLowerCase()}.run.wheelmachine.ai`;
  }

  /**
   * The address a service is reached at: the first of its project's Production at its project's name, every other at its own
   * name and its project's.
   */
  serviceAddress(d) {
    const first = this.deployments.find((x) => x.deploy_project === d.deploy_project && x.environment === d.environment) ?? d;
    if (first.id === d.id) return this.nameAddress(d);
    return `https://${d.name.toLowerCase()}-${this.projectName(d).toLowerCase()}.run.wheelmachine.ai`;
  }

  /**
   * A deploy project's environments, as the API answers them: its Production with the services of it, then each copy made of
   * it - here with no service of its own: this stand-in copies none - its first app at an
   * address of its own, its name's and its project's.
   */
  deployEnvRoutes(method, pid, which, body) {
    const view = this.deployProjectOf(pid, true);
    const envs = [
      ...view.environments.map((e) => ({ ...e, from: null, address: view.address, ready_ms: null,
        services: view.services.filter((x) => x.kind === "production" && x.environment === e.id).map((x) => x.id) })),
      ...(this.deployEnvs.get(pid) ?? []).map((e) => ({ ...e })),
    ];
    const at = envs.find((e) => e.id === which);
    if (which !== undefined && !at) throw new Problem(404, "not_found", "no such environment in this project");
    if (method === "GET") return which === undefined ? [200, { object: "list", data: envs, next: null }, {}] : [200, at, {}];
    if (method === "DELETE" && at) {
      if (at.kind === "production") throw new Problem(409, "conflict", "Production can't be deleted: delete the project instead.");
      this.deployEnvs.set(pid, this.deployEnvs.get(pid).filter((e) => e.id !== which));
      return [204, null, {}];
    }
    if (method !== "POST" || which !== undefined) throw new Problem(405, "invalid_request", "not a route");
    const b = only(body, ["name", "from"]);
    const name = typeof b.name === "string" ? b.name.trim() : "";
    if (!/^[a-z0-9]+(-[a-z0-9]+)*$/.test(name) || name.length > 20) {
      throw new Problem(400, "invalid_request", "Name it: small letters, digits and single dashes, at most 20, such as staging.");
    }
    if (/^pr-[0-9]+$/.test(name)) throw new Problem(400, "invalid_request", `Names such as ${name} are for pull requests' previews: give it another.`);
    if ("from" in b && !(typeof b.from === "string" && b.from.startsWith("den_"))) {
      throw new Problem(400, "invalid_request", "from is an environment of the project, by its id (den_...)");
    }
    const src = "from" in b ? envs.find((e) => e.id === b.from) : envs[0];
    if (!src) throw new Problem(404, "not_found", "no such environment in this project");
    if (src.kind === "preview") throw new Problem(409, "conflict", "A preview follows its pull request and isn't copied: copy Production or another environment.");
    if (envs.some((e) => e.name === name)) throw new Problem(409, "conflict", `This project has an environment called ${name} already.`);
    if (src.kind === "production" && src.services.length === 0) throw new Problem(409, "conflict", "Production has no services yet: add one, then copy it.");
    const e = { object: "deploy_environment", id: `den_${String(this.next()).padStart(26, "0")}`, name, kind: "copy", from: src.id, pull_request: null,
      address: `https://${name}-${view.name}.run.wheelmachine.ai`, services: [], ready_ms: null, created_at: "2026-11-14T09:00:00Z" };
    this.deployEnvs.set(pid, [...(this.deployEnvs.get(pid) ?? []), e]);
    return [201, e, { location: `/v1/deploy/projects/${pid}/environments/${e.id}` }];
  }

  /** A deploy project as the API shows it: one with no service as it was made, alone; else by its first service. */
  deployProjectOf(id, whole) {
    const first = this.deployments.find((x) => x.deploy_project === id);
    if (first) return this.deployProject(first, whole);
    const alone = this.deployAlone.find((p) => p.id === id);
    if (whole) return alone;
    const { environments: _environments, instances: _instances, ...p } = alone;
    return p;
  }

  /**
   * A deploy project as the API shows it, by its first service (`d`): its state and address that one's, its last deploy the
   * newest of any of its services', with every service it has; one made alone as it was made, its name, team, place and
   * Production.
   */
  deployProject(d, whole) {
    const ds = this.deployments.filter((x) => x.deploy_project === d.deploy_project);
    const alone = this.deployAlone.find((p) => p.id === d.deploy_project);
    const newest = ds.filter((x) => x.run !== null).sort((a, b) => (a.run.id < b.run.id ? 1 : -1))[0];
    const run = newest?.run;
    const p = {
      object: "deploy_project", id: d.deploy_project, name: this.projectName(d), project: alone ? alone.project : d.project,
      place: alone ? alone.place : d.region, state: d.state, url: d.url, address: this.nameAddress(d),
      last_deploy: run ? { run: run.id, service: newest.id, why: run.why, state: run.state, by: null, pushed_by: null, who: deployWho, at: run.created_at,
        progress: run.ended_at === null ? run.progress : null } : null,
      month_usd: 0, created_at: alone ? alone.created_at : d.created_at,
    };
    if (!whole) return { ...p, services: ds.map((x) => ({ object: "deploy_service", id: x.id, name: x.name, kind: x.kind, state: x.state, asleep: x.asleep })) };
    return {
      ...p,
      environments: alone ? alone.environments
        : [{ object: "deploy_environment", id: d.environment, name: "production", kind: "production", pull_request: null, created_at: d.created_at }],
      services: ds,
      // (a service that waits to be added runs nothing yet)
      instances: ds.filter((x) => x.state !== "waiting_for_deploy" && x.state !== "waiting_for_code")
        .map((x) => ({ object: "deploy_instance", service: x.id, number: 1, kind: "first", created_at: x.created_at })),
    };
  }

  /** The account's rules for agents on Deploy: read with a key; set signed in to the dashboard alone. */
  deployRulesRoutes(method) {
    if (this.deployClosed) throw new Problem(501, "not_open", "Deploy is not open yet");
    if (method === "PUT") throw new Problem(403, "forbidden", "this is done signed in to the dashboard, not with a key");
    if (method !== "GET") throw new Problem(404, "not_found", "no such route");
    return [200, { object: "deploy_rules", rules: { ...this.deployRules } }, {}];
  }

  /**
   * An agent's write meets its rule, as the API has it: a service added, or the change that adds one discarded, the rule for
   * adding services; a deletion, delete. Alone goes on (undefined); Never refuses; Ask me holds it, nothing done, and answers 202
   * with its request.
   */
  deployRuled(method, path, body) {
    if (!this.asAgent || method === "GET" || path === "/v1/deployments/detect" || path.endsWith("/check")) return undefined;
    // (a push of a version as an image changes nothing of the deployment: it meets no rule, as the API has it)
    if (/^\/v1\/deployments\/[^/]+\/image$/.test(path)) return undefined;
    const m = /^\/v1\/deployments\/([^/]+)(?:\/([a-z-]+))?/.exec(path);
    let d = m ? this.deployments.find((x) => x.id === m[1]) : undefined;
    let action = m ? m[2] : undefined;
    let rule = path === "/v1/deployments" ? "services" : action === "rollback" ? "rollback" : method === "DELETE" && action === undefined ? "delete"
      : "prod";
    // (a project's changes: each staged, discarded or deployed as a change of its service; a removal staged as a service added,
    // as it deletes nothing until Deploy is pressed)
    const staged = /^\/v1\/deploy\/projects\/([^/]+)\/(changes|services|deploy)(?:\/([^/]+))?$/.exec(path);
    if (staged) {
      action = { changes: "discard", services: "stage", deploy: "deploy" }[staged[2]];
      d = this.deployments.find((x) => x.deploy_project === staged[1] && (staged[2] !== "services" || staged[3] === x.id));
      rule = action === "stage" && body?.remove === true ? "services" : "prod";
      // (a service added, and the change that adds it discarded: the rule for adding services)
      const change = action === "discard" ? this.deployChanges.find((c) => c.id === staged[3]) : undefined;
      if (method === "POST" && staged[2] === "services" && staged[3] === undefined) {
        action = "add";
        rule = "services";
      } else if (change?.kind === "add") {
        d = this.deployments.find((x) => x.id === change.service) ?? d;
        rule = "services";
      }
    }
    // (a project made, as a service added; its settings, its alerts and its variables, as a change of its service; deleted whole,
    // delete)
    const whole = /^\/v1\/deploy\/projects(?:\/([^/]+)(\/vars(?:\/[^/]+)?|\/alerts)?)?$/.exec(path);
    if (whole) {
      action = whole[2] === undefined ? "project" : whole[2] === "/alerts" ? "alerts" : "vars";
      rule = whole[1] === undefined ? "services" : method === "DELETE" && action === "project" ? "delete" : "prod";
    }
    // (how a service scales: scale; raising its budget, the stricter of scale and limit)
    const scaled = /^\/v1\/deploy\/projects\/([^/]+)\/services\/([^/]+)\/scaling$/.exec(path);
    if (scaled) {
      action = "scaling";
      rule = "scale";
      d = this.deployments.find((x) => x.deploy_project === scaled[1] && x.id === scaled[2]);
      if (typeof body?.budget === "number" && d && body.budget > (d.scaling?.budget ?? 0)) {
        const order = ["alone", "ask", "never"];
        if (order.indexOf(this.deployRules.limit) > order.indexOf(this.deployRules.scale)) rule = "limit";
      }
    }
    // (a project's autoscaling turned on: the stricter of scale and limit, as it adds instances no budget covers - a call on the
    // project as a whole, by its name)
    const switched = /^\/v1\/deploy\/projects\/([^/]+)\/autoscaling$/.exec(path);
    if (switched) {
      action = "autoscale";
      d = this.deployments.find((x) => x.deploy_project === switched[1]);
      const order = ["alone", "ask", "never"];
      rule = order.indexOf(this.deployRules.limit) > order.indexOf(this.deployRules.scale) ? "limit" : "scale";
    }
    // (a project's chats, each a change of its alerts: prod - and one connected is refused where it would wait, as a call that
    // waits never keeps a secret)
    const chats = /^\/v1\/deploy\/projects\/([^/]+)\/chats(?:\/[^/]+(\/test)?)?$/.exec(path);
    if (chats) {
      d = this.deployments.find((x) => x.deploy_project === chats[1]);
      action = path.endsWith("/chats") ? "chat_add" : "chat";
      rule = "prod";
    }
    const value = this.deployRules[rule];
    if (value === "alone") return undefined;
    if (value === "never") {
      const words = { services: "Your rules don't let agents add a service, or change a copy.", rollback: "Your rules don't let agents roll back.",
        delete: "Your rules don't let agents delete a service, a disk, an environment or a project.", limit: "Your rules don't let agents raise a service's limits.",
        scale: "Your rules don't let agents scale a service." };
      throw new Problem(403, "forbidden", words[rule] ?? "Your rules don't let agents deploy to Production.");
    }
    if (action === "files") throw new Problem(403, "forbidden", "Your rules make agents ask first here, and files sent can't wait for an OK.");
    if (action === "chat_add") {
      throw new Problem(403, "forbidden", "Your rules make agents ask first here, and a chat's webhook or bot token can't wait for an OK: a call that waits "
        + "never keeps a secret. Your person can connect it.");
    }
    const name = d ? d.name : body?.name ?? "a service";
    const doing = { redeploy: "Redeploy ", rollback: "Roll back ", restart: "Restart ", domains: method === "POST" ? "Add a domain to " : "Take a domain off ",
      "tcp-ports": method === "POST" ? "Add a TCP port to " : "Take a TCP port off ",
      stage: "Change ", discard: "Discard a change of ", deploy: "Deploy the changes that wait in ", add: "Add the service ",
      project: { POST: "Make the project ", PATCH: "Change the settings of ", DELETE: "Delete the project " }[method], vars: "Change the variables of ",
      alerts: "Change the alerts of " }[action ?? ""];
    let what = (doing ?? { POST: "Deploy ", PATCH: "Change ", DELETE: "Delete " }[method] ?? "Change ") + name;
    if (action === "scaling") what = `Change how ${name} scales`;
    if (action === "autoscale") what = `Turn on autoscaling for ${d ? this.projectName(d) : "a project"}`;
    if (action === "chat") what = `${{ PATCH: "Change a chat", DELETE: "Take away a chat" }[method] ?? "Send a test to a chat"} the alerts of ${name} go to`;
    const me = { id: "acc_00000000000000000000000you", name: "You", handle: null };
    const q = {
      id: `rq_${String(this.next()).padStart(26, "0")}`, object: "request", kind: "deploy", way: "agent", machine: null, holder: me, receiver: me, asked_by: me,
      from_team: d ? d.project : this.firstProject, to_team: null, why: "", state: "waiting", waiting_on: { who: "person", name: null },
      decided_by: null, decision_why: "", result: null, backup: null, cpus: null, failure: null, restarted: false, keys_revoked: 0,
      created_at: "2026-11-14T07:00:00Z", expires_at: "2026-11-15T07:00:00Z", done_at: null, rule, what,
      call: { method, path, body: body ?? null, status: null }, agent: { name: "Build Helper", kind: "registered", logo: null },
      deployment: d && action !== "autoscale" ? d.id : null, deploy_project: d ? d.deploy_project : null,
    };
    this.deployRequests.set(q.id, q);
    return [202, q, { location: `/v1/requests/${q.id}` }];
  }

  /** A person's No to an agent's held call, signed in to the dashboard: nothing is done. */
  decline(requestId) {
    const q = this.deployRequests.get(requestId);
    if (!q || q.state !== "waiting") throw new Error(`no request ${requestId} waits`);
    Object.assign(q, { state: "declined", waiting_on: null, decided_by: { ...q.asked_by }, done_at: "2026-11-14T07:05:00Z" });
    return q;
  }

  /**
   * Deploy's activity, as the API answers it: each deployment's first deploy, by you, the newest first, a page at a time - of
   * one project, of people or agents alone, and those whose words hold a search; an agent's held call a person declined; and,
   * on the first page, the held calls that wait.
   */
  deployActivityRoutes(method, query) {
    if (this.deployClosed) throw new Problem(501, "not_open", "Deploy is not open yet");
    if (method !== "GET") throw new Problem(404, "not_found", "no such route");
    const who = query.get("who") ?? "everyone";
    if (!["everyone", "people", "agents"].includes(who)) throw new Problem(400, "invalid_request", "who is everyone, people or agents");
    const search = (query.get("search") ?? "").toLowerCase();
    const project = query.get("project");
    const after = Number(query.get("after") ?? Infinity);
    const limit = Number(query.get("limit") ?? 50);
    const people = this.deployments.map((d, i) => ({
      object: "deploy_event", id: String(i + 1), at: d.created_at, action: "deploy.create", what: `Deployed ${d.name}`, who: deployWho,
      project: { id: d.deploy_project, name: d.name }, service: { id: d.id, name: d.name }, run: d.run ? d.run.id : null,
      result: { state: "deploying", progress: 0, words: "Deploying 0%" }, detail: d.run ? d.run.message : null, rule: null, approval: null,
      request: null,
    }));
    // (an agent's held call a person declined: said by the agent, with the rule it met and who said no)
    const agents = [...this.deployRequests.values()]
      .sort((a, b) => (a.id < b.id ? -1 : 1))
      .map((r, i) => ({
        object: "deploy_event", id: String(this.deployments.length + i + 1), at: r.done_at, action: "request.decline", what: r.what,
        who: { kind: "agent", id: null, name: r.agent.name, handle: null, logo: null }, project: r.deploy_project ? { id: r.deploy_project, name: null } : null,
        service: { id: r.deployment ?? "", name: null }, run: null, result: { state: "not_done", progress: null, words: "Not done" }, detail: null,
        rule: r.rule, approval: { state: "declined", words: "Declined by you" }, request: r.id, state: r.state,
      }))
      .filter((e) => e.state === "declined")
      .map(({ state: _state, ...e }) => e);
    const events = [...people, ...agents]
      .filter((e) => (e.who.kind === "agent" ? who !== "people" : who !== "agents") && e.what.toLowerCase().includes(search) &&
        (!project || e.project?.id === project) && Number(e.id) < after)
      .reverse();
    // what waits for the reader to decide, on the first page: as it is said to a person signed in (a key is told none)
    const waiting = after === Infinity ? [...this.deployRequests.values()].filter((r) => r.state === "waiting").sort((a, b) => (a.id < b.id ? 1 : -1)) : [];
    return [200, { object: "list", data: events.slice(0, limit), next: events.length > limit ? events[limit - 1].id : null, waiting }, {}];
  }

  /** A project put on GitHub, as the API puts one: a repository of its name (or the name asked) in acme's GitHub, each of its
   * services deploying from its folder there - or refused, as the API refuses it. */
  putOnGitHub(pid, ds, body) {
    this.githubAsked.push({ ...body });
    if (this.githubLater) throw new Problem(409, "conflict", "Putting a project on GitHub opens later: until then its services take their code as files.");
    for (const d of ds) {
      if (d.source.kind === "repo" || d.source.kind === "url") {
        throw new Problem(409, "conflict", `${d.name} deploys from a repository already: a project goes on GitHub from its files and templates.`);
      }
    }
    const repo = `acme/${body.name ?? this.deployProjectOf(pid, false).name}`;
    for (const d of ds) {
      d.source = { kind: "repo", provider: "github", connection: "code_1", host: "github.com", repo, url: null, image: null, username: null, password_secret: null };
      d.root = d.name;
      d.push_deploys = true;
      if (d.state === "waiting_for_code") d.needs = `Push its code to ${d.name}/ of ${repo} and it deploys it.`;
    }
    return [200, this.deployProjectOf(pid, true), {}];
  }

  /**
   * Deploy's projects, as the API answers them: each deployment made alone the service of a project of its own, in its
   * Production, with one instance - and those made empty, alone, or from a template, with the services added to them; their
   * changes that wait for Deploy, a change a setting; and their metrics. Deleting one deletes its deployments.
   */
  deployProjectRoutes(method, path, query, body) {
    if (this.deployClosed) throw new Problem(501, "not_open", "Deploy is not open yet");
    if (method === "POST" && path === "/v1/deploy/projects") return this.deployRuled(method, path, body) ?? this.makeDeployProject(body ?? {});
    const list = (data) => [200, { object: "list", data, next: null }, {}];
    if (path === "/v1/deploy/projects" && method === "GET") {
      const alone = [...this.deployAlone].reverse().map((p) => p.id);
      const own = [...new Set(this.deployments.map((d) => d.deploy_project).filter((id) => !alone.includes(id)))].reverse();
      return list([...alone, ...own].map((id) => this.deployProjectOf(id, false)));
    }
    const m = /^\/v1\/deploy\/projects\/([^/]+)(?:\/(changes|services|deploy|metrics|vars|environments|github)(?:\/([^/]+))?)?$/.exec(path);
    const alone = m ? this.deployAlone.find((p) => p.id === m[1]) : undefined;
    const ds = m ? this.deployments.filter((x) => x.deploy_project === m[1]) : [];
    if (!alone && ds.length === 0) throw new Problem(404, "not_found", "no such deploy project");
    const [, pid, what, which] = m;
    const held = this.deployRuled(method, path, body);
    if (held) return held;
    if (what === undefined && method === "GET") return [200, this.deployProjectOf(pid, true), {}];
    if (what === "environments") return this.deployEnvRoutes(method, pid, which, body);
    if (what === "services" && which === undefined && method === "POST") return this.addService(pid, alone, ds, body);
    if (what === "github" && which === undefined && method === "POST") return this.putOnGitHub(pid, ds, body ?? {});
    if (what === undefined && method === "DELETE") {
      this.deployAlone = this.deployAlone.filter((p) => p.id !== pid);
      this.deployEnvs.delete(pid);
      this.deployments = this.deployments.filter((d) => d.deploy_project !== pid);
      this.deployChanges = this.deployChanges.filter((c) => c.project !== pid);
      return [204, null, {}];
    }
    if (what === "metrics" && which === undefined && method === "GET") {
      const service = query.get("service") ?? undefined;
      const seen = ds.filter((x) => service === undefined || service === "all" || x.id === service);
      if (seen.length === 0) throw new Problem(404, "not_found", "no such deployment");
      return [200, deployMetrics(seen, query), {}];
    }
    if (what === "changes" && which === undefined && method === "GET") {
      const env = query.get("environment") ?? undefined;
      return list(this.deployChanges.filter((c) => c.project === pid && (env === undefined || c.environment === env)));
    }
    if (what === "changes" && which !== undefined && method === "DELETE") {
      const c = this.deployChanges.find((x) => x.project === pid && x.id === which);
      if (!c) throw new Problem(404, "not_found", "no such change");
      if (c.run !== null) throw new Problem(409, "conflict", "it is being deployed: once its run ends it is applied, or waits again");
      this.deployChanges.splice(this.deployChanges.indexOf(c), 1);
      const d = ds.find((x) => x.id === c.service);
      if (c.kind === "add" && d !== undefined && d.live_run === null) {
        // (a service never deployed goes with the change that was to add it)
        this.deployments.splice(this.deployments.indexOf(d), 1);
        this.deployChanges = this.deployChanges.filter((x) => x.service !== d.id);
        this.deployVars.delete(d.id);
      }
      return [204, null, {}];
    }
    if (what === "services" && which !== undefined && method === "PATCH") {
      const d = ds.find((x) => x.id === which);
      if (!d) throw new Problem(404, "not_found", "no such deployment");
      const fields = ["name", "branch", "build", "start", "port", "health_timeout_s", "keep_awake", "health_path", "push_deploys", "previews",
        "previews_get_secrets", "reach", "upload_limit_mb", "watch", "before_start"];
      const { remove, plan, ...b } = only(body, [...fields, "remove", "plan"]);
      const size = plan === undefined ? undefined : sizeChangeOf(d, plan)[0];
      if (b.before_start !== undefined) b.before_start = beforeStartOf(b.before_start);
      if (b.reach !== undefined) b.reach = reachOf(b.reach);
      if (b.health_timeout_s !== undefined) b.health_timeout_s = healthTimeout(b.health_timeout_s, d.runs_as ?? "app");
      if (b.upload_limit_mb !== undefined) uploadLimitOf(b.upload_limit_mb, d.runs_as ?? "app");
      if (b.watch !== undefined) b.watch = watchOf(b.watch, d.source.kind);
      if (remove !== undefined && (Object.keys(b).length > 0 || size !== undefined)) {
        throw new Problem(400, "invalid_request", "remove goes alone: a deployment to be removed takes no other change");
      }
      if (remove === undefined && Object.keys(b).length === 0 && size === undefined) throw new Problem(400, "invalid_request", "say what to change");
      if (remove !== undefined) this.keepChange(d, "remove", null, remove, `${d.name} is removed`);
      for (const f of fields) {
        if (f === "watch" && f in b) this.keepChange(d, "settings", f, b[f], `Watch paths: ${watchWords(d.watch ?? [])} → ${watchWords(b[f])}`);
        else if (f === "before_start" && f in b) this.keepChange(d, "settings", f, b[f], beforeStartWords(d[f], b[f]));
        else if (f in b) this.keepChange(d, "settings", f, b[f], f === "health_timeout_s" ? healthTimeoutWords(d[f], b[f]) : `${f}: ${d[f] ?? ""} → ${b[f]}`);
      }
      if (size !== undefined) this.keepChange(d, "settings", "size", size, `Size: ${sizeWords(d.plan?.size)} → ${sizeWords(size)}`, d.plan?.size ?? null);
      return list(this.deployChanges.filter((c) => c.service === d.id));
    }
    if (what === "deploy" && which === undefined && method === "POST") {
      const env = only(body, ["environment"]).environment ?? (ds.length > 0 ? ds[0].environment : alone.environments[0].id);
      const services = [];
      for (const d of ds) {
        const waiting = this.deployChanges.filter((c) => c.service === d.id && c.environment === env && c.run === null);
        if (waiting.length === 0) continue;
        const one = { service: d.id, state: "waiting", run: null, changes: waiting.map((c) => c.id), words: "" };
        if (waiting.some((c) => c.kind === "remove")) {
          this.deployments.splice(this.deployments.indexOf(d), 1);
          this.deployChanges = this.deployChanges.filter((c) => c.service !== d.id);
          Object.assign(one, { state: "removed", words: "Removed" });
        } else if (d.run && d.run.ended_at === null) {
          one.words = "A deploy of it is under way: its changes wait. Deploy again once it ends.";
        } else {
          // (a service added: its first run, which waits for its files as any first run does)
          if (waiting.some((c) => c.kind === "add")) this.beginFirstRun(d);
          else this.beginDeployRun(d, "changes", "fetch");
          for (const c of waiting) Object.assign(c, { state: "deploying", run: d.run.id, failure: null });
          Object.assign(one, { state: "deploying", run: d.run.id, words: `Deploying ${waiting.length} changes` });
        }
        services.push(one);
      }
      if (services.length === 0) throw new Problem(409, "conflict", "Nothing waits for Deploy.");
      if (services.every((one) => one.state === "waiting")) throw new Problem(409, "conflict", services[0].words);
      return [202, { object: "deploy_changes", project: pid, environment: env, services }, {}];
    }
    if (what === "vars") return this.deployVarRoutes(method, pid, ds, which, query, body);
    throw new Problem(404, "not_found", "no such route");
  }

  /**
   * A project's variables, as the API answers them: as its deployments will get them once what waits is deployed, one row a
   * name and what it is; and each added, changed or removed as a change that waits for Deploy, one a deployment.
   */
  deployVarRoutes(method, pid, all, which, query, body) {
    const b = method === "POST" || method === "PATCH" ? only(body, ["name", "value", "from_secrets", "secret", "set_by", "used_by", "environment"]) : {};
    if (all.length === 0) {
      // (a project made empty: no service to get one)
      if (method === "GET" && which === undefined) return [200, { object: "list", data: [], next: null }, {}];
      throw new Problem(404, "not_found", "no such service in this environment");
    }
    const env = b.environment ?? query.get("environment") ?? all[0].environment;
    const ds = all.filter((d) => d.environment === env);
    const list = (data) => [200, { object: "list", data, next: null }, {}];
    if (method === "GET" && which === undefined) return list(this.varRows(ds));
    const name = method === "POST" && which === undefined ? b.name : which;
    if (typeof name !== "string" || !/^[A-Z_][A-Z0-9_]{0,63}$/.test(name) || ["PORT", "HOST", "PATH", "HOME"].includes(name)) {
      throw new Problem(400, "invalid_request", "a variable's name is capitals, digits and _, not beginning with a digit, at most 64: API_URL");
    }
    if (b.secret === true && "value" in b) throw new Problem(400, "invalid_request", "a secret's value goes in Secrets, never here: set it there, then add it with from_secrets");
    const given = [...new Set([...["value", "from_secrets", "set_by"].filter((k) => b[k] !== undefined && b[k] !== false), ...(b.secret === true ? ["from_secrets"] : [])])];
    if (given.length > 1) throw new Problem(400, "invalid_request", "give one of value, from_secrets or set_by");
    let src = given.length === 1 ? { [given[0]]: given[0] === "from_secrets" ? true : b[given[0]] } : null;
    if (src?.from_secrets && !this.secrets.has(name)) {
      throw new Problem(400, "invalid_request", `there is no secret ${name} in Secrets: set it there first, then add it here`);
    }
    const usedBy = b.used_by;
    if (usedBy !== undefined && (!Array.isArray(usedBy) || usedBy.length === 0)) {
      throw new Problem(400, "invalid_request", "used_by names the services that get it, by their ids: at least one");
    }
    for (const i of usedBy ?? []) if (!ds.some((d) => d.id === i)) throw new Problem(404, "not_found", `no such service in this environment: ${i}`);
    const nexts = new Map(ds.map((d) => [d.id, this.varNext(d, name)]));
    const holders = ds.map((d) => d.id).filter((i) => nexts.get(i) !== null);
    const wanted = new Map();
    if (method === "POST" && which === undefined) {
      if (src === null || usedBy === undefined) throw new Problem(400, "invalid_request", "give its value, or from_secrets, or set_by, and used_by");
      for (const i of usedBy) wanted.set(i, src);
    } else if (method === "PATCH" && which !== undefined) {
      if (holders.length === 0) throw new Problem(404, "not_found", "no such variable: add it first");
      if (src === null && usedBy === undefined) throw new Problem(400, "invalid_request", "say what changes: value, from_secrets, set_by or used_by");
      if (src === null) {
        if (new Set(holders.map((i) => JSON.stringify(nexts.get(i)))).size > 1) {
          throw new Problem(400, "invalid_request", "its services get it otherwise, one from another: say what it is");
        }
        src = nexts.get(holders[0]);
      }
      const targets = usedBy ?? holders;
      for (const i of targets) wanted.set(i, src);
      for (const i of holders) if (!targets.includes(i)) wanted.set(i, null);
    } else if (method === "DELETE" && which !== undefined) {
      const one = query.get("service") ?? undefined;
      for (const i of holders) if (one === undefined || one === i) wanted.set(i, null);
      if (wanted.size === 0) throw new Problem(404, "not_found", "no such variable");
    } else {
      throw new Problem(404, "not_found", "no such route");
    }
    // (a plain value that names other services, checked for each service that is to get it, before anything is kept)
    for (const d of ds) {
      const after = wanted.get(d.id);
      if (after && typeof after.value === "string") this.refsChecked(d, name, after.value);
    }
    for (const d of ds) if (wanted.has(d.id)) this.keepVarChange(d, name, wanted.get(d.id));
    return list(this.deployChanges.filter((c) => c.project === pid && c.kind === "var" && c.field === name));
  }

  /**
   * The references in a plain value, in order, as the API reads them - `${{api.ADDRESS}}`: where each is, the service it names
   * and the variable. Refused where one is not written as one is.
   */
  refsOf(value) {
    const out = [];
    let i = 0;
    for (;;) {
      const at = value.indexOf("${{", i);
      if (at < 0) return out;
      let end = value.indexOf("}}", at + 3);
      if (end < 0) throw new Problem(400, "invalid_request", "a reference ends with }}, such as ${{api.ADDRESS}}");
      end += 2;
      const raw = value.slice(at, end);
      const inner = raw.slice(3, -2).trim();
      let service = inner;
      let variable = "";
      if (inner.includes(".")) {
        const dot = inner.lastIndexOf(".");
        service = inner.slice(0, dot).trim();
        variable = inner.slice(dot + 1).trim();
      }
      if (!service || !/^[A-Z_][A-Z0-9_]{0,63}$/.test(variable)) {
        throw new Problem(400, "invalid_request", raw + " names a service and one of its variables, such as ${{" + (service || "api") + ".ADDRESS}}");
      }
      out.push([at, end, service, variable]);
      i = end;
    }
  }

  /** The references of a value as a list shows them: none for one with none, or one not written as they are. */
  refsSaid(value) {
    if (typeof value !== "string") return [];
    try {
      return this.refsOf(value);
    } catch (e) {
      if (e instanceof Problem) return [];
      throw e;
    }
  }

  /** The services of a deployment's project in its environment, itself among them. */
  envServices(d) {
    return this.deployments.filter((x) => x.deploy_project === d.deploy_project && x.environment === d.environment);
  }

  /**
   * A plain value of a service (`d`) with each service it names resolved, as it would be deployed now - an address, a port, or
   * a variable, itself resolved so; null where one cannot be (a service that is not there, a variable it has not, a secret, a
   * value that leads back to itself).
   */
  resolved(d, value, path) {
    let out = "";
    let last = 0;
    for (const [at, end, service, variable] of this.refsSaid(value)) {
      out += value.slice(last, at);
      last = end;
      const to = this.envServices(d).find((x) => x.name === service);
      if (to === undefined || variable === "PRIVATE_ADDRESS") return null;
      if (variable === "ADDRESS") {
        out += this.serviceAddress(to);
        continue;
      }
      if (variable === "PORT") {
        out += String(to.port);
        continue;
      }
      if (path.some(([i, v]) => i === to.id && v === variable) || path.length > 8) return null;
      const src = this.varNext(to, variable);
      if (src === null || src.from_secrets) return null;
      if (src.set_by) {
        const setter = this.deployments.find((x) => x.id === src.set_by);
        if (setter === undefined) return null;
        out += this.serviceAddress(setter);
        continue;
      }
      const got = this.resolved(to, src.value ?? "", [...path, [to.id, variable]]);
      if (got === null) return null;
      out += got;
    }
    return out + value.slice(last);
  }

  /**
   * Whether variable `name` of service `d` may be the plain value `value`, for the services it names, as the API checks it as
   * it is staged: each a service of its environment, and its address, its port or a variable of its - never a secret, and
   * with no way back to this one.
   */
  refsChecked(d, name, value) {
    const services = this.envServices(d);
    for (const [, , service, variable] of this.refsOf(value)) {
      if (variable === "PRIVATE_ADDRESS") {
        throw new Problem(400, "invalid_request", "a service's private address is not given: use ${{" + service + ".ADDRESS}}");
      }
      const to = services.find((x) => x.name === service);
      if (to === undefined) throw new Problem(400, "invalid_request", `no service of this environment is called ${service}`);
      if (variable === "ADDRESS" || variable === "PORT") continue;
      const src = this.varNext(to, variable);
      if (src === null) throw new Problem(400, "invalid_request", `${to.name} has no variable ${variable}`);
      if (src.from_secrets) {
        throw new Problem(400, "invalid_request", `${variable} of ${to.name} is a secret, and a secret is never passed on: give it to this service from Secrets`);
      }
    }
    const same = (a, b) => a[0] === b[0] && a[1] === b[1];
    const start = [d.id, name];
    const back = (v, path) => {
      for (const [, , service, variable] of this.refsSaid(v)) {
        const to = services.find((x) => x.name === service);
        if (to === undefined || ["ADDRESS", "PORT", "PRIVATE_ADDRESS"].includes(variable)) continue;
        const at = [to.id, variable];
        if (same(at, start)) return [...path, at];
        if (path.some((p) => same(p, at)) || path.length > 8) continue;
        const src = this.varNext(to, variable);
        if (src === null || src.from_secrets || src.set_by || src.value == null) continue;
        const found = back(src.value, [...path, at]);
        if (found) return found;
      }
      return null;
    };
    const loop = back(value, [start]);
    if (loop) {
      const names = new Map(services.map((x) => [x.id, x.name]));
      throw new Problem(400, "invalid_request", `${name} would refer back to itself: ${loop.map(([i, v]) => `${names.get(i)}.${v}`).join(" → ")}`);
    }
  }

  /** What a deployment gets of a variable live: a plain value or an address, or a secret of its list; null for none. */
  varLive(d, name) {
    const kept = this.deployVars.get(d.id)?.get(name);
    if (kept !== undefined) return { ...kept };
    return d.secrets.includes(name) ? { from_secrets: true } : null;
  }

  /** Its variables' changes not applied yet, by name: the one that waits, else the one being deployed. */
  varPending(d) {
    const out = new Map();
    for (const c of this.deployChanges) {
      if (c.service === d.id && c.kind === "var" && (c.run === null || !out.has(c.field))) out.set(c.field, c);
    }
    return out;
  }

  /** What it will get of a variable once every change of it is deployed. */
  varNext(d, name) {
    const c = this.varPending(d).get(name);
    return c !== undefined ? c.after : this.varLive(d, name);
  }

  varRows(ds) {
    const rows = new Map();
    for (const d of ds) {
      const pending = this.varPending(d);
      const names = new Set([...(this.deployVars.get(d.id)?.keys() ?? []), ...d.secrets, ...pending.keys()]);
      for (const name of [...names].sort()) {
        const c = pending.get(name);
        let src = this.varLive(d, name);
        let kind = null;
        if (c !== undefined && c.after === null) {
          if (src === null) continue;
          kind = "remove";
        } else if (c !== undefined) {
          kind = src !== null ? "change" : "add";
          src = c.after;
        }
        const key = JSON.stringify([name, src, kind, c?.state ?? null]);
        let row = rows.get(key);
        if (row === undefined) {
          const secret = src.from_secrets === true;
          const live = c === undefined;
          row = {
            object: "deploy_var", name, environment: d.environment, value: src.value ?? null, secret, from_secrets: secret, set_by: src.set_by ?? null,
            from_database: src.from_database ?? null,
            used_by: [], references: [], resolved: null, change: live ? null : { kind, state: c.state, changes: [] },
            changed_at: secret && live ? null : "2026-10-23T07:00:00Z",
            changed_by: secret && live ? null : { kind: "person", id: "acc_first", name: "Ada", handle: "ada", logo: null, you: true },
          };
          // (a plain value that names other services: what it names, and what it would be deployed as now)
          const refs = this.refsSaid(src.value);
          if (refs.length > 0) {
            row.references = refs.map(([, , s, v]) => `${s}.${v}`);
            row.resolved = this.resolved(d, src.value, [[d.id, name]]);
          }
          rows.set(key, row);
        }
        row.used_by.push(d.id);
        if (c !== undefined) row.change.changes.push(c.id);
      }
    }
    return [...rows.values()].sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
  }

  /**
   * A change of a deployment's variable kept to wait, in place of one that waits for it - or, where it makes it what it will
   * be once the deploy under way ends (what is live, where none is), that one let go.
   */
  keepVarChange(d, name, after) {
    const before = this.varLive(d, name);
    const was = this.deployChanges.find((c) => c.service === d.id && c.run === null && c.kind === "var" && c.field === name);
    if (was) this.deployChanges.splice(this.deployChanges.indexOf(was), 1);
    const deploying = this.deployChanges.find((c) => c.service === d.id && c.run !== null && c.kind === "var" && c.field === name);
    if (JSON.stringify(after) === JSON.stringify(deploying ? deploying.after : before)) return;
    const words = after === null ? `Variable ${name} is removed` : before !== null ? `Variable ${name} changes` : `Variable ${name} is added`;
    this.deployChanges.push({
      object: "deploy_change", id: `chg_${String(this.next()).padStart(26, "0")}`, project: d.deploy_project, environment: d.environment, service: d.id,
      kind: "var", field: name, before, after, words, state: "waiting", run: null, failure: null,
      replaced: was ? { after: was.after, by: was.by, created_at: was.created_at } : null,
      by: { kind: "person", id: "acc_first", name: "Ada", handle: "ada", logo: null }, created_at: "2026-10-23T07:00:00Z",
    });
  }

  /** A variable's change, gone live: a name is one thing - a secret on its list, or a plain value or an address. */
  varApplied(d, name, after) {
    if (!this.deployVars.has(d.id)) this.deployVars.set(d.id, new Map());
    const kept = this.deployVars.get(d.id);
    kept.delete(name);
    d.secrets = d.secrets.filter((n) => n !== name);
    if (after?.from_secrets) d.secrets = [...d.secrets, name].sort();
    else if (after !== null) kept.set(name, { ...after });
  }

  /**
   * A change of the deployment kept to wait, in place of one that waits for the same setting - or, given what is live now
   * (a removal: false), that one let go.
   */
  keepChange(d, kind, field, after, words, before = field === null ? null : (d[field] ?? null)) {
    const was = this.deployChanges.find((c) => c.service === d.id && c.run === null && c.kind === kind && c.field === field);
    if (was) this.deployChanges.splice(this.deployChanges.indexOf(was), 1);
    if (JSON.stringify(after) === JSON.stringify(before) || (kind === "remove" && after === false)) return;
    this.deployChanges.push({
      object: "deploy_change", id: `chg_${String(this.next()).padStart(26, "0")}`, project: d.deploy_project, environment: d.environment, service: d.id,
      kind, field, before, after: kind === "remove" ? null : after, words, state: "waiting", run: null, failure: null,
      replaced: was ? { after: was.after, by: was.by, created_at: was.created_at } : null,
      by: { kind: "person", id: "acc_first", name: "Ada", handle: "ada", logo: null }, created_at: "2026-10-23T07:00:00Z",
    });
  }

  /** Whether a project here has this name: one made alone, or a deployment's. */
  deployProjectNamed(name) {
    return this.deployAlone.some((p) => p.name === name) || this.deployments.some((d) => this.projectName(d).toLowerCase() === name);
  }

  /**
   * A project made alone: in its Production, at its name's address - empty, or from a template with each of its services, in
   * its order, each given the variables that wire it to the others, and each one's first run begun (a template of one makes a
   * project of one).
   */
  /** The blocks asked for, checked as the API checks them, in the order they are made. */
  blocksChecked(asked) {
    const kinds = ["frontend", "backend", "worker", "job", "database"];
    const names = { frontend: "web", backend: "api", worker: "worker", job: "job", database: "db" };
    if (!Array.isArray(asked) || asked.length < 1 || asked.length > kinds.length) {
      throw new Problem(400, "invalid_request", 'blocks is one to five blocks, such as [{"kind": "frontend", "template": "nextjs"}]');
    }
    const out = [];
    for (const a of asked) {
      only(a, ["kind", "template", "name", "instances"]);
      if (!kinds.includes(a.kind)) throw new Problem(400, "invalid_request", "kind is frontend, backend, worker, job or database");
      if (out.some((b) => b.kind === a.kind)) throw new Problem(400, "invalid_request", `One block of each kind: ${a.kind} is given twice.`);
      const b = { kind: a.kind, name: a.name ?? names[a.kind], template: null, instances: 1 };
      if (a.template !== undefined) {
        const t = this.templateOf(a.template, true);
        if (t.services.length > 0 || t.block === null) {
          throw new Problem(400, "invalid_request", `${t.name} is a whole project, not a block: give it as template, without blocks.`);
        }
        if (t.block !== a.kind) {
          throw new Problem(400, "invalid_request", `${t.name} is a ${t.block} template: choose a ${a.kind} one, or leave template out for an empty ${a.kind}.`);
        }
        b.template = t;
      }
      if (a.kind === "database") throw new Problem(400, "invalid_request", "Database blocks open later: they need a private network between services.");
      if (a.instances !== undefined) {
        if (b.template === null) throw new Problem(400, "invalid_request", "An empty block runs one instance until its code is live: leave instances out.");
        if (!Number.isInteger(a.instances) || a.instances < 1 || a.instances > 10) throw new Problem(400, "invalid_request", "instances is 1 to 10");
        b.instances = a.instances;
      }
      if (out.some((x) => x.name === b.name)) throw new Problem(400, "invalid_request", `Two blocks are called ${b.name}: give each a name of its own.`);
      out.push(b);
    }
    return out.sort((x, y) => kinds.indexOf(x.kind) - kinds.indexOf(y.kind));
  }

  /**
   * A project's blocks made, as the API makes them: one from a template deployed at once, an empty one waiting for its code with
   * nothing to run - each wired to the others by their addresses.
   */
  blocksProject(p, blocks) {
    const names = Object.fromEntries(blocks.map((b) => [b.kind, b.name]));
    const made = [];
    for (const b of blocks) {
      const t = b.template;
      const runsAs = { worker: "worker", job: "job" }[b.kind] ?? "app";
      let d;
      if (t !== null) {
        d = this.deploymentFrom({ name: b.name, source: { upload: true }, build: t.build ?? "", start: t.start, port: t.port });
        Object.assign(d, { template: t.id, framework: t.framework });
        made.push(d);
      } else {
        // (asked as one of files with a start, which it has not yet: none until its code says)
        d = this.deploymentFrom({ name: b.name, source: { upload: true }, runs_as: runsAs, start: "-", ...(runsAs === "app" ? { port: 1 } : {}) });
        Object.assign(d, { start: "", port: runsAs === "app" ? null : d.port, state: "waiting_for_code", needs: "Send its files and it deploys them." });
      }
      Object.assign(d, { project: p.project, deploy_project: p.id, environment: p.environments[0].id, region: p.place });
      const wiring = {};
      if (["frontend", "worker", "job"].includes(b.kind) && names.backend) wiring.API_URL = `\${{${names.backend}.ADDRESS}}`;
      if (b.kind === "backend" && names.frontend) wiring.WEB_ORIGIN = `\${{${names.frontend}.ADDRESS}}`;
      this.deployments.push(d);
      this.deployVars.set(d.id, new Map(Object.entries(wiring).map(([k, value]) => [k, { value }])));
    }
    for (const d of made) this.beginFirstRun(d);
  }

  makeDeployProject(body) {
    const { name, place } = only(body, ["name", "place", "project", "template", "blocks"]);
    if (typeof name !== "string" || name.length > 40 || !/^[a-z0-9]+(-[a-z0-9]+)*$/.test(name)) {
      throw new Problem(400, "invalid_request", "Small letters, digits and single dashes, at most 40.");
    }
    if (place !== undefined && place !== "" && place !== "helsinki") {
      throw new Problem(400, "invalid_request", "That place is not open: choose one of the places listed.");
    }
    if (body.template !== undefined && body.blocks !== undefined) throw new Problem(400, "invalid_request", "Give blocks or a template, not both.");
    const template = body.template !== undefined ? this.templateOf(body.template, true) : null;
    const blocks = body.blocks !== undefined ? this.blocksChecked(body.blocks) : null;
    if (this.deployProjectNamed(name)) throw new Problem(409, "conflict", `You have a project called ${name} already.`);
    const n = String(this.next()).padStart(26, "0");
    const p = {
      object: "deploy_project", id: `dpj_${n}`, name, project: body.project ?? "prj_default", place: place || null, state: null, url: null,
      address: `https://${name}.run.wheelmachine.ai`, last_deploy: null, month_usd: 0, created_at: "2026-11-14T09:00:00Z",
      environments: [{ object: "deploy_environment", id: `den_${n}`, name: "production", kind: "production", pull_request: null, created_at: "2026-11-14T09:00:00Z" }],
      services: [], instances: [],
    };
    this.deployAlone.push(p);
    if (template !== null) {
      const parts = template.services.length > 0 ? template.services : [{ ...template, name: template.default_name, variables: {} }];
      const made = parts.map((s) => {
        const d = this.deploymentFrom({ name: s.name, source: { upload: true }, build: s.build ?? "", start: s.start, port: s.port });
        Object.assign(d, {
          project: p.project, deploy_project: p.id, environment: p.environments[0].id, region: p.place, framework: s.framework,
          template: template.services.length > 0 ? `${template.id}/${s.name}` : template.id,
        });
        this.deployments.push(d);
        this.deployVars.set(d.id, new Map(Object.entries(s.variables).map(([k, value]) => [k, { value }])));
        return d;
      });
      for (const d of made) this.beginFirstRun(d);
      return [201, this.deployProjectOf(p.id, true), { location: `/v1/deploy/projects/${p.id}` }];
    }
    if (blocks !== null) {
      this.blocksProject(p, blocks);
      return [201, this.deployProjectOf(p.id, true), { location: `/v1/deploy/projects/${p.id}` }];
    }
    return [201, p, { location: `/v1/deploy/projects/${p.id}` }];
  }

  /** Whether a name is free: not a name's shape, Wheelmachine's own, a project's here already, or free. */
  deployNameRoutes(method, path) {
    if (this.deployClosed) throw new Problem(501, "not_open", "Deploy is not open yet");
    const label = decodeURIComponent(path.slice("/v1/deploy/names/".length));
    if (method !== "GET" || !label || label.includes("/")) throw new Problem(404, "not_found", "no such route");
    const out = { object: "deploy_name", label, free: false, why: null, address: null };
    if (label.length > 40 || !/^[a-z0-9]+(-[a-z0-9]+)*$/.test(label)) out.why = "Small letters, digits and single dashes, at most 40.";
    else if (["api", "app", "www", "admin", "docs"].includes(label) || label.includes("wheelmachine")) out.why = "That name is reserved.";
    else if (this.deployProjectNamed(label)) out.why = "That name is taken.";
    else Object.assign(out, { free: true, address: `https://${label}.run.wheelmachine.ai` });
    return [200, out, {}];
  }

  /** A deployment's TCP ports: refused in the API's words until `tcpOpen`, then added at a public port from 20000 on, or the one asked for, listed by the port inside, and taken off. */
  tcpPortRoutes(method, path, body) {
    const m = /^\/v1\/deployments\/([^/]+)\/tcp-ports(?:\/([^/]+))?$/.exec(path);
    if (!m) throw new Problem(404, "not_found", "no such route");
    const d = this.deployments.find((x) => x.id === m[1]);
    if (!d) throw new Problem(404, "not_found", "no such deployment");
    const mine = this.tcpPorts.get(d.id) ?? [];
    this.tcpPorts.set(d.id, mine);
    const given = m[2];
    if (given === undefined && method === "GET") {
      return [200, { object: "list", data: [...mine].sort((a, b) => a.port - b.port), next: null, open: this.tcpOpen,
        opens_later: this.tcpOpen ? null : "Opens later" }, {}];
    }
    if (given === undefined && method === "POST") {
      const asked = only(body, ["port", "public_port"]);
      if (!this.tcpOpen) throw new Problem(400, "invalid_request", "TCP ports open later.");
      if (!Number.isInteger(asked.port) || asked.port < 1 || asked.port > 65535) {
        throw new Problem(400, "invalid_request", "port is the port its app listens on: a number from 1 to 65535");
      }
      if (mine.some((x) => x.port === asked.port)) throw new Problem(409, "conflict", `port ${asked.port} has a TCP port already`);
      const taken = new Set([...this.tcpPorts.values()].flatMap((kept) => kept.map((x) => x.public_port)));
      if (asked.public_port !== undefined && taken.has(asked.public_port)) {
        throw new Problem(409, "conflict", `public port ${asked.public_port} is taken: pick another, or leave public_port out`);
      }
      let pub = asked.public_port ?? 20000;
      while (asked.public_port === undefined && taken.has(pub)) pub++;
      const x = {
        object: "tcp_port", deployment: d.id, port: asked.port, public_port: pub, host: "shop.run.wheelmachine.ai",
        address: `shop.run.wheelmachine.ai:${pub}`, open: true, connections: 0, taken: 0, woke: 0, last_woke_at: null, refused: 0, last_refused: null, created_at: "2026-11-21T07:00:00Z",
      };
      mine.push(x);
      return [201, x, {}];
    }
    const x = mine.find((y) => String(y.port) === given);
    if (!x || method !== "DELETE") throw new Problem(404, "not_found", "no such TCP port on this deployment");
    mine.splice(mine.indexOf(x), 1);
    return [204, null, {}];
  }

  /** A deployment's own domains: added with the two records to make, found at a check while `domainsFound`, and taken off. */
  domainRoutes(method, path, body) {
    const m = /^\/v1\/deployments\/([^/]+)\/domains(?:\/([^/]+)(?:\/(check))?)?$/.exec(path);
    if (!m) throw new Problem(404, "not_found", "no such route");
    const d = this.deployments.find((x) => x.id === m[1]);
    if (!d) throw new Problem(404, "not_found", "no such deployment");
    const mine = this.domains.get(d.id) ?? [];
    this.domains.set(d.id, mine);
    const [, , name, check] = m;
    if (name === undefined && method === "GET") return [200, { object: "list", data: mine, next: null }, {}];
    if (name === undefined && method === "POST") {
      const asked = String(only(body, ["name"]).name ?? "").trim().toLowerCase().replace(/\.$/, "");
      if (!asked.includes(".")) throw new Problem(400, "invalid_request", "a domain is a name such as shop.example.com");
      if ([...this.domains.values()].some((kept) => kept.some((x) => x.name === asked))) {
        throw new Problem(409, "conflict", `this account has ${asked} on a deployment already: take it off there first`);
      }
      const x = {
        object: "deployment_domain", name: asked, deployment: d.id, state: "waiting", url: `https://${asked}`,
        records: [{ type: "CNAME", name: asked, value: "domains.run.wheelmachine.ai", found: false },
          { type: "TXT", name: `_wheelmachine.${asked}`, value: "wheelmachine-verify=abc", found: false }],
        note: null, checked_at: null, verified_at: null, created_at: "2026-10-23T07:00:00Z",
      };
      mine.push(x);
      return [201, x, {}];
    }
    const x = mine.find((y) => y.name === decodeURIComponent(name ?? ""));
    if (!x) throw new Problem(404, "not_found", "no such domain on this deployment");
    if (check && method === "POST") {
      x.checked_at = "2026-10-23T07:01:00Z";
      if (this.domainsFound) {
        Object.assign(x, { state: "active", verified_at: "2026-10-23T07:01:00Z" });
        for (const r of x.records) r.found = true;
      }
      return [200, x, {}];
    }
    if (!check && method === "DELETE") {
      mine.splice(mine.indexOf(x), 1);
      return [204, null, {}];
    }
    throw new Problem(404, "not_found", "no such route");
  }

  /**
   * A deploy project read whole, with its settings, and its settings changed as the API changes them: its protection kept
   * here, pushes and previews its deployment's own, of a repository alone. One made empty has no deployment: read, its
   * pushes and previews are off; changed, it is refused until something is deployed in it.
   */
  deploySettingsRoutes(method, path, body) {
    const held = this.deployRuled(method, path, body);
    if (held) return held;
    this.deployProtection ??= new Map();
    const [status, p] = this.deployProjectRoutes("GET", path);
    const d = this.deployments.find((x) => x.deploy_project === p.id);
    const settings = () => ({
      ...p,
      protection: { on: true, per_minute: 600, under_attack: false, slowed_today: 0, addresses_today: 0, ...this.deployProtection.get(p.id) },
      pushes: { deploy_on_push: d?.push_deploys ?? false, previews: d?.previews ?? false },
    });
    if (method === "GET") return [status, settings(), {}];
    if (d === undefined) {
      throw new Problem(409, "conflict", "this project has no service yet: its settings can be changed once something is deployed in it");
    }
    const { protection, pushes } = body ?? {};
    if (protection === undefined && pushes === undefined) throw new Problem(400, "invalid_request", "say what to change: protection, pushes or both");
    const n = protection?.per_minute;
    if (n !== undefined && !(Number.isInteger(n) && n >= 100 && n <= 10000 && n % 100 === 0)) {
      throw new Problem(400, "invalid_request", "per_minute is how many requests a minute one address may make: 100 to 10,000, in steps of 100");
    }
    if (d.source.kind !== "repo" && (pushes?.deploy_on_push || pushes?.previews)) {
      throw new Problem(400, "invalid_request", "deploy_on_push is for a service deployed from a repository on GitHub, GitLab or Bitbucket: this project has none");
    }
    if (protection) this.deployProtection.set(p.id, { ...this.deployProtection.get(p.id), ...protection });
    if (pushes && d.source.kind === "repo") {
      if (pushes.deploy_on_push !== undefined) d.push_deploys = pushes.deploy_on_push;
      if (pushes.previews !== undefined) d.previews = pushes.previews;
    }
    return [200, settings(), {}];
  }

  /**
   * How a service scales, set at once as the API sets it: its fewest and most instances, from 1 to the most, and the month's
   * budget for those added when it is busy, 5 to 200 - what is left out stays. A worker or a scheduled job runs as one instance
   * (400); one that pauses when idle scales as any other.
   */
  /**
   * A project's autoscaling switch, as the API has it: read - what it does to each service, and what that costs - and turned,
   * {"on": true|false}. On takes the code its person is e-mailed (step autoscale_on, to the project) while a code is asked
   * (this.confirmCode), an agent's call meeting its person's rules on scaling and limits, the stricter, first; off takes none.
   * Each service that scales says it while it is on.
   */
  autoscalingRoutes(method, path, project, body) {
    const ds = this.deployments.filter((x) => x.deploy_project === project);
    if (ds.length === 0) throw new Problem(404, "not_found", "no such deploy project");
    if (method === "PUT") {
      const b = only(body, ["on"]);
      if (typeof b.on !== "boolean") throw new Problem(400, "invalid_request", 'say on: {"on": true} or {"on": false}');
      const was = this.autoscale.get(project) ?? false;
      if (b.on && !was) {
        const held = this.deployRuled(method, path, body);
        if (held) return held;
        if (this.confirmCode) {
          const ask = { step: "autoscale_on", account: "acc_01jb2xk3n4p5q6r7s8t9v0w1x2", to: project };
          const said = this.headers["x-confirm-code"];
          if (!said) throw new Problem(403, "confirm_required", "this needs a code we e-mail you", undefined, ask);
          if (said !== this.confirmCode) throw new Problem(403, "confirm_wrong", "that code is not right: 4 tries left", undefined, ask);
        }
      }
      if (b.on !== was) {
        this.autoscale.set(project, b.on);
        this.autoscaleAt.set(project, "2026-11-29T10:00:00Z");
        for (const d of ds) {
          if (!d.scaling || !autoscales(d)) continue;
          d.scaling.autoscaling = b.on;
          scalingSays(d.scaling, d.keep_awake);
          const most = this.autoscaleCeiling(d);
          if (b.on && most > d.scaling.min) {
            Object.assign(d.scaling, { state: "auto", words: `Autoscaling is on: from ${d.scaling.min} to ${most} instances, as busy as it is.` });
          } else if (b.on) {
            const n = d.scaling.min === 1 ? "1 instance" : `${d.scaling.min} instances`;
            d.scaling.words = `Autoscaling is on, but it runs ${n}, as its Fewest and Most are the same.`;
          }
        }
      }
    } else if (method !== "GET") {
      throw new Problem(405, "method_not_allowed", "GET or PUT");
    }
    return [200, this.autoscalingOf(project, ds), {}];
  }

  /**
   * The most instances a service runs with its project's switch on: its own Most where its scaling was set, never more than 100;
   * 100 where it never was.
   */
  autoscaleCeiling(d) {
    return this.scalingSet.has(d.id) && d.scaling ? Math.min(d.scaling.max, 100) : 100;
  }

  /**
   * The switch as the API shows it: each service - its size, an hour of one of its instances at its size's price and the most
   * instances it runs, where it scales; why it stays at one where not - the most of any of them (100 where none scales), and what
   * they come to an hour, each at its most.
   */
  autoscalingOf(project, ds) {
    const services = [];
    const scales = [];
    const stays = [];
    const kept = [];
    let most = 0;
    let top = 0;
    for (const d of ds) {
      const ceiling = this.autoscaleCeiling(d);
      const v = { id: d.id, name: d.name, scales: autoscales(d) && ceiling > 1 };
      if (v.scales) {
        const size = d.plan?.size ?? "ultra-2x-4gb";
        const [, cpus, memory, hour] = DEPLOY_SIZES.find((x) => x[0] === size) ?? [size, 2, 4, 0.05];
        const kind = size.split("-")[0];
        v.size = `${kind[0].toUpperCase()}${kind.slice(1)} · CPU ${cpus}X · ${memory >= 1 ? `${memory} GB` : `${Math.round(memory * 1024)} MB`}`;
        v.hour = hour;
        v.most = ceiling;
        const fewest = d.scaling?.min ?? 1;
        if (ceiling <= fewest) kept.push(`${d.name} stays at ${fewest}.`);
        else scales.push(d.name);
        most += hour * ceiling;
        top = Math.max(top, ceiling);
      } else {
        v.stays = d.runs_as === "worker" ? "a worker" : d.runs_as === "job" ? "a scheduled job" : d.disk ? "it has a disk" : "its Most is 1";
        stays.push(d.name);
      }
      services.push(v);
    }
    const listed = (names) => (names.length === 1 ? names[0] : `${names.slice(0, -1).join(", ")} and ${names.at(-1)}`);
    let words = scales.length === 0 ? "None of its services scales now."
      : `${listed(scales)} ${scales.length === 1 ? "gets" : "get"} more instances when busy, and fewer when quiet.`;
    for (const k of kept) words += ` ${k}`;
    if (stays.length > 0) words += ` ${listed(stays)} ${stays.length === 1 ? "stays" : "stay"} at one.`;
    return { object: "deploy_autoscaling", deploy_project: project, on: this.autoscale.get(project) ?? false, most: top || 100, currency: "USD", services,
      hour_most: Math.round(most * 100) / 100, words, changed_at: this.autoscaleAt.get(project) ?? null };
  }

  scalingRoutes(method, path, project, service, body) {
    const d = this.deployments.find((x) => x.deploy_project === project && x.id === service);
    if (!d || method !== "PUT") throw new Problem(404, "not_found", "no such deployment");
    const held = this.deployRuled(method, path, body);
    if (held) return held;
    const b = body && typeof body === "object" ? body : {};
    if (Object.keys(b).length === 0 || Object.keys(b).some((k) => !["min", "max", "budget"].includes(k))) {
      throw new Problem(400, "invalid_request", "say what to change: min, max or budget");
    }
    if (d.runs_as === "worker" || d.runs_as === "job") {
      throw new Problem(400, "invalid_request", `It is a ${d.runs_as === "worker" ? "worker" : "scheduled job"}, which runs as one instance.`);
    }
    const s = { ...d.scaling };
    for (const k of ["min", "max"]) {
      if (b[k] === undefined) continue;
      if (!Number.isInteger(b[k])) throw new Problem(400, "invalid_request", `${k} is a whole number of instances`);
      s[k] = b[k];
    }
    if (b.budget !== undefined) {
      if (typeof b.budget !== "number" || b.budget < 5 || b.budget > 200) throw new Problem(400, "invalid_request", "A budget is from 5 to 200 a month.");
      s.budget = Math.round(b.budget * 100) / 100;
    }
    // (Most from Fewest to 3 more, and 10 at most: refused in the API's words)
    if (b.min !== undefined && s.min < 1) throw new Problem(400, "invalid_request", "min is 1 at least");
    if (b.max !== undefined && s.max < 1) throw new Problem(400, "invalid_request", "max is 1 at least");
    if (s.max > 10) throw new Problem(400, "invalid_request", "a service runs at most 10 instances: max is 10 at most");
    if (s.min > s.max) {
      throw new Problem(400, "invalid_request", b.max !== undefined ? `max is at least min (${s.min})` : `min is at most max (${s.max})`);
    }
    if (s.max > s.min + 3) {
      throw new Problem(400, "invalid_request", b.max !== undefined ? `max is at most 3 more than min (${s.min + 3})` : `min is at least 3 fewer than max (${s.max - 3})`);
    }
    s.most = Math.min(s.min + 3, 10);
    scalingSays(s, d.keep_awake);
    d.scaling = s;
    this.scalingSet.add(d.id);
    return [200, d, {}];
  }

  /**
   * A scheduled job's runs, as the API answers them, and Run now: begun at once, and ended - succeeded, exit 0 - the next time its
   * runs are read. A service of another project is no such deployment.
   */
  /** A disk as the API keeps one: at /data, of 5 GB, but for what is asked - a size a whole number from 1 to 10. */
  diskMade(was, asked) {
    const b = only(asked ?? {}, ["path", "size_gb"]);
    if (b.size_gb !== undefined && !(Number.isInteger(b.size_gb) && b.size_gb >= 1 && b.size_gb <= 10)) {
      throw new Problem(400, "invalid_request", "A disk's size_gb is a whole number of GB from 1 to 10: it is kept within the space of its service.");
    }
    return { ...(was ?? { object: "deploy_disk", path: "/data", size_gb: 5, used_bytes: null, measured_at: null, full: false, applied: true, created_at: "2026-10-23T07:00:00Z" }), ...b };
  }

  /** A service's disk, as the API answers it: none to another project, and its removal only with its service's name. */
  diskRoutes(method, project, service, query, body) {
    const d = this.deployments.find((x) => x.deploy_project === project && x.id === service);
    if (!d) throw new Problem(404, "not_found", "no such deployment");
    const was = d.disk ?? null;
    if (method === "PUT") {
      d.disk = this.diskMade(was, body);
      return [was ? 200 : 201, d.disk, {}];
    }
    if (!was) throw new Problem(404, "not_found", "It has no disk.");
    if (method === "GET") {
      // (measured as it is asked)
      d.disk = { ...was, used_bytes: 4096, measured_at: "2026-10-23T07:10:00Z" };
      return [200, d.disk, {}];
    }
    if (method === "DELETE") {
      if (query.get("confirm") !== d.name) {
        throw new Problem(400, "invalid_request", "Removing its disk deletes every file on it. To remove it, say the service's name in confirm.");
      }
      const gone = d.disk;
      d.disk = null;
      return [200, gone, {}];
    }
    throw new Problem(405, "method_not_allowed", "no such route");
  }

  jobRunsRoutes(method, project, service, body) {
    const d = this.deployments.find((x) => x.deploy_project === project && x.id === service);
    if (!d) throw new Problem(404, "not_found", "no such deployment");
    const kept = this.jobRuns.get(service) ?? [];
    this.jobRuns.set(service, kept);
    if (method === "GET") {
      for (const x of kept) {
        if (x.state === "running") Object.assign(x, { state: "succeeded", ended_at: "2026-10-23T07:00:14Z", exit_code: 0, took_ms: 14000, tail: "Sent 12 reports.\n" });
      }
      return [200, { object: "list", data: kept, next: null }, {}];
    }
    if (method !== "POST") throw new Problem(404, "not_found", "no such route");
    if (body !== undefined && body !== null) throw new Problem(400, "invalid_request", "Run now takes no body");
    if (d.runs_as !== "job") throw new Problem(409, "conflict", `Run now is for a scheduled job: this one runs as ${d.runs_as === "worker" ? "a worker" : "an app"}`);
    if (kept.some((x) => x.state === "starting" || x.state === "running")) throw new Problem(409, "conflict", "a run of it is going now: one runs at a time");
    const run = {
      object: "deploy_job_run", id: `djr_${String(this.next()).padStart(26, "0")}`, deployment: service, why: "hand",
      by: { kind: "person", id: "acc_you", name: "You", handle: "you", logo: null }, state: "running", due_at: null, late_s: 0,
      started_at: "2026-10-23T07:00:00Z", ended_at: null, exit_code: null, took_ms: null, time_limit_s: d.time_limit_s ?? 3600, words: null, tail: "",
      version: d.live_run, created_at: "2026-10-23T07:00:00Z",
    };
    kept.unshift(run);
    return [202, run, {}];
  }
  /**
   * A deploy project's alerts, as the API answers and sets them: all on, sent to the person behind the key until they are set
   * - and only ever to that address here; an empty project's set once something is deployed in it.
   */
  deployAlertsRoutes(method, path, body) {
    this.deployAlerts ??= new Map();
    const [, p] = this.deployProjectRoutes("GET", path.replace(/\/alerts$/, ""));
    // (set by an agent, it meets the rules as the project's settings do)
    const held = this.deployRuled(method, path, body);
    if (held) return held;
    const you = "you@example.com";
    const yours = { name: "You · @you", person: "acc_you" };
    const now = () => structuredClone(this.deployAlerts.get(p.id) ?? {
      object: "deploy_alerts", alerts: { crash: true, deploy_fails: true, busy: true, errors: true, agent_asks: true, job_fails: false, scaling_held: false },
      send_to: [{ kind: "email", to: you, ...yours, on: true }],
    });
    if (method === "GET") return [200, now(), {}];
    if (!this.deployments.some((x) => x.deploy_project === p.id)) {
      throw new Problem(409, "conflict", "this project has no service yet: its settings can be changed once something is deployed in it");
    }
    const { alerts, send_to: sendTo } = body ?? {};
    if (alerts === undefined && sendTo === undefined) throw new Problem(400, "invalid_request", "say what to change: alerts, send_to or both");
    const a = now();
    for (const [k, v] of Object.entries(alerts ?? {})) {
      if (!(k in a.alerts) || typeof v !== "boolean") throw new Problem(400, "invalid_request", `no alert "${k}": they are crash, deploy_fails, busy, errors, agent_asks, job_fails and scaling_held`);
      a.alerts[k] = v;
    }
    if (sendTo !== undefined) {
      if (sendTo.length > 20) throw new Problem(400, "invalid_request", "send_to holds at most 20 addresses");
      const sent = [];
      for (const x of sendTo) {
        const to = String(x.to ?? "").trim().toLowerCase();
        if (x.kind !== "email") throw new Problem(400, "invalid_request", "alerts go by e-mail alone for now: kind is email");
        // (by the address, by the person as GET shows them, or by both, the same person)
        if ((to !== "" && to !== you) || (x.person !== undefined && x.person !== yours.person) || (to === "" && x.person === undefined)) {
          throw new Problem(400, "invalid_request", `${to || x.person} is not the e-mail of someone here who sees this project: alerts go only to the people of this account, at the address they sign in with`);
        }
        if (sent.length > 0) throw new Problem(400, "invalid_request", `${to || x.person} is in send_to twice`);
        sent.push({ kind: "email", to: you, ...yours, on: x.on ?? true });
      }
      a.send_to = sent;
    }
    this.deployAlerts.set(p.id, a);
    return [200, now(), {}];
  }

  /**
   * The chats a deploy project's alerts go to, as the API keeps them: each connected by a Slack or a Discord webhook's address,
   * or a Telegram bot's token and its chat - kept here as it came (chatSecrets), never in an answer, which says its last 4
   * characters - changed, taken away and tested: a test goes unless chatsRefuse says why not, one a chat in 10 seconds. An
   * agent's call meets the prod rule once the API's other checks are made, as the API has it.
   */
  deployChatsRoutes(method, path, project, chat, test, body) {
    if (this.deployClosed) throw new Problem(501, "not_open", "Deploy is not open yet");
    const served = this.deployments.some((x) => x.deploy_project === project);
    if (!served && !this.deployAlone.some((p) => p.id === project)) throw new Problem(404, "not_found", "no such deploy project");
    if (!this.deployChats.has(project)) this.deployChats.set(project, []);
    const chats = this.deployChats.get(project);
    if (method === "GET" && chat === undefined) return [200, { object: "list", data: structuredClone(chats) }, {}];
    const found = chats.find((c) => c.id === chat);
    if (chat !== undefined && !found) throw new Problem(404, "not_found", "no such chat");
    if (!served) throw new Problem(409, "conflict", "this project has no service yet: its settings can be changed once something is deployed in it");
    if (method === "POST" && chat === undefined) {
      const b = only(body, ["kind", "name", "webhook_url", "bot_token", "chat_id", "alerts", "news", "on"]);
      const kind = b.kind;
      if (!["slack", "discord", "telegram"].includes(kind)) throw new Problem(400, "invalid_request", "kind is slack, discord or telegram");
      if ("on" in b) throw new Problem(400, "invalid_request", "a chat is on as it is connected: turn it off with PATCH");
      let secret;
      let telegram = null;
      if (kind === "telegram") {
        if ("webhook_url" in b) throw new Problem(400, "invalid_request", "a Telegram chat takes bot_token and chat_id, with no webhook_url");
        secret = String(b.bot_token ?? "").trim();
        telegram = String(b.chat_id ?? "").trim();
        if (!CHAT_SHAPES.bot_token.test(secret)) {
          throw new Problem(400, "invalid_request", "bot_token is your Telegram bot's token, as @BotFather gives it: digits, a colon, then letters and digits");
        }
        if (!CHAT_SHAPES.chat_id.test(telegram)) {
          throw new Problem(400, "invalid_request", "chat_id is the Telegram chat's id - digits, a group's with - before them - or its @name");
        }
      } else {
        if ("bot_token" in b || "chat_id" in b) {
          throw new Problem(400, "invalid_request", `a ${kind === "slack" ? "Slack" : "Discord"} chat takes webhook_url alone, with no bot_token or chat_id`);
        }
        secret = String(b.webhook_url ?? "").trim();
        if (!CHAT_SHAPES[kind].test(secret)) {
          throw new Problem(400, "invalid_request", kind === "slack"
            ? "webhook_url is a Slack incoming webhook's address, as Slack shows it: https://hooks.slack.com/services/..."
            : "webhook_url is a Discord webhook's address, as Discord shows it: https://discord.com/api/webhooks/..., or the same at discordapp.com, canary.discord.com or ptb.discord.com");
        }
        secret = secret.replace(/^https:\/\/(?:discordapp|canary\.discord|ptb\.discord)\.com\//, "https://discord.com/");
      }
      const row = { object: "deploy_chat", id: "", kind, name: "", ends: secret.slice(-4), chat_id: telegram, alerts: true, news: [], on: true,
        state: "on", paused_at: null, why: null, last_sent_at: null, added_by: "acc_you", created_at: "2026-11-21T09:58:00Z" };
      chatSettings(row, b);
      if (chats.length >= 10) throw new Problem(409, "conflict", "a project's alerts go to at most 10 chats: take one away first");
      const held = this.deployRuled(method, path, body);
      if (held) return held;
      row.id = `dch_${String(this.next()).padStart(26, "0")}`;
      this.chatSecrets.set(row.id, secret);
      chats.push(row);
      return [201, structuredClone(row), {}];
    }
    if (!found) throw new Problem(404, "not_found", "no such route");
    if (method === "PATCH" && !test) {
      const b = only(body, ["name", "alerts", "news", "on", "kind", "webhook_url", "bot_token", "chat_id"]);
      if (["kind", "webhook_url", "bot_token", "chat_id"].some((k) => k in b)) {
        throw new Problem(400, "invalid_request", "a chat's kind and address stay as they were connected: take it away and connect it again");
      }
      if (!["name", "alerts", "news", "on"].some((k) => k in b)) throw new Problem(400, "invalid_request", "say what to change: name, alerts, news or on");
      const after = structuredClone(found);
      chatSettings(after, b);
      const held = this.deployRuled(method, path, body);
      if (held) return held;
      if (b.on === true) after.paused_at = null; // (turned on, a chat paused takes what comes from then on)
      after.state = !after.on ? "off" : after.paused_at ? "paused" : "on";
      Object.assign(found, after);
      return [200, structuredClone(found), {}];
    }
    if (method === "DELETE" && !test) {
      const held = this.deployRuled(method, path, body);
      if (held) return held;
      chats.splice(chats.indexOf(found), 1);
      this.chatSecrets.delete(found.id);
      return [204, null, {}];
    }
    if (method === "POST" && test) {
      const held = this.deployRuled(method, path, body);
      if (held) return held;
      const now = performance.now();
      const last = this.chatTested.get(found.id);
      if (last !== undefined && now - last < 10000) throw new Problem(429, "rate_limited", "one test a chat in 10 seconds: try again in a moment", 10);
      this.chatTested.set(found.id, now);
      return [200, { object: "deploy_chat_test", sent: this.chatsRefuse === null, why: this.chatsRefuse }, {}];
    }
    throw new Problem(404, "not_found", "no such route");
  }

  /** A chat paused as the API pauses one after 5 failed tries in a row, saying why: on, and sent nothing more. */
  pauseChat(chatId, why) {
    for (const chats of this.deployChats.values()) {
      for (const c of chats) if (c.id === chatId && c.on) Object.assign(c, { state: "paused", paused_at: "2026-11-21T10:10:00Z", why });
    }
  }

  // A deployment as it is read alone (GET, and its wait): with the note deploySizeNote says, where it is set.
  readAlone(d) {
    return this.deploySizeNote === null ? d : { ...d, size_note: this.deploySizeNote };
  }

  beginDeployRun(d, why, step) {
    const run = {
      object: "deploy_run", id: `dpr_${String(this.next()).padStart(26, "0")}`, why, state: "working", step, kept: false, rollback_to: null, progress: 0,
      // (deployRoom: a run waiting to start, busy just now, as the API says it)
      note: this.deployRoom ? "Busy just now. It starts by itself as soon as it can." : null, waiting_for: this.deployRoom ? "room" : null, failure: null, commit: null, branch: null, files: null, created_at: "2026-10-23T07:00:00Z", started_at: null, ended_at: null,
      pushed_by: null, live: false, who: deployWho, build_s: null, took_ms: null, message: null, steps: null,
    };
    d.run = run;
    this.deployRuns.set(d.id, [run, ...(this.deployRuns.get(d.id) ?? [])]);
  }

  portRoutes(method, mid, at, link, body) {
    if (this.machine(mid).state === "deleted") throw new Problem(404, "not_found", "no such machine");
    if (at === undefined && method === "GET") {
      const data = [...this.openPorts.values()].filter((p) => p.machine === mid).sort((a, b) => a.port - b.port);
      return [200, { object: "list", data }, {}];
    }
    if (at === undefined && method === "POST") {
      const b = only(body, ["port", "public"]);
      const port = this.port(b.port);
      if (b.public !== undefined && typeof b.public !== "boolean") throw new Problem(400, "invalid_request", "public is true or false");
      if (!this.addressesServed) throw new Problem(503, "not_open", "web addresses are not served yet");
      this.appPorts.delete(`${mid} ${port}`);
      const was = this.openPorts.get(`${mid} ${port}`);
      const p = was ?? { object: "port", machine: mid, port, public: false, url: `https://${port}-${mid.slice(2)}.run.wheelmachine.ai`, created_at: "2026-10-23T07:00:00Z" };
      p.public = b.public ?? false; // made public or private as asked: private when left out
      this.openPorts.set(`${mid} ${port}`, p);
      return [was ? 200 : 201, { ...p }, {}];
    }
    if (at === undefined) throw new Problem(404, "not_found", "no such route");
    const port = this.port(/^[0-9]{1,5}$/.test(at) ? Number(at) : NaN);
    if (!link && method === "DELETE") {
      this.openPorts.delete(`${mid} ${port}`); // not open: 204 all the same
      this.appPorts.delete(`${mid} ${port}`);
      return [204, null, {}];
    }
    if (link && method === "POST") {
      const b = only(body, ["access_s", "path"]);
      const access = b.access_s ?? 1800;
      if (!Number.isInteger(access) || access < 60 || access > 3600) throw new Problem(400, "invalid_request", "access_s is between 60 and 3600");
      const where = b.path ?? "/";
      if (typeof where !== "string" || !where.startsWith("/") || where.length > 2048) throw new Problem(400, "invalid_request", "a path begins with /");
      if (!this.addressesServed) throw new Problem(503, "not_open", "web addresses are not served yet");
      const open = this.openPorts.get(`${mid} ${port}`);
      if (!open) throw new Problem(404, "not_found", "that port is not open");
      this.links.push({ machine: mid, port, access_s: access, path: where });
      const url = `${open.url}/.wheelmachine/link/${randomBytes(24).toString("base64url")}`;
      return [201, { object: "port_link", machine: mid, port, url, expires_at: "2026-10-23T07:05:00Z", access_s: access }, {}];
    }
    throw new Problem(404, "not_found", "no such route");
  }

  /** The apps new machines come with: listed, and the AI apps and Ollama turned on and off for the machines made from now on. */
  accountAppRoutes(method, name, verb, body) {
    this.newApps ??= new Set();
    const shown = ([n, title, kind, always]) => ({
      object: "account_app", name: n, title, kind, logo: `https://app.wheelmachine.ai/assets/apps/${n}.png`, on: always || this.newApps.has(n), default: always,
    });
    if (name === undefined) {
      if (method !== "GET") throw new Problem(404, "not_found", "no such route");
      return [200, { object: "list", data: ACCOUNT_APPS.map(shown) }, {}];
    }
    if (method !== "POST") throw new Problem(404, "not_found", "no such route");
    only(body, []);
    const app = ACCOUNT_APPS.find((a) => a[0] === name);
    if (!app) throw new Problem(404, "not_found", "no such app");
    if (app[3]) throw new Problem(409, "conflict", `${app[1]} comes with every new machine: it is not turned on or off here`);
    if (verb === "on") this.newApps.add(name);
    else this.newApps.delete(name);
    return [200, shown(app), {}];
  }

  /**
   * A machine's apps: listed, turned on (a web app's port opened private when it is not, and a new link into it;
   * openclaw's token, once) and off (the port closed when it was opened for the app and is still private), and a new
   * link into a web app that is on (its port opened private first when it is not). A machine with no apps
   * has none (409 no_apps).
   */
  appRoutes(method, mid, name, verb, body) {
    if (this.machine(mid).state === "deleted") throw new Problem(404, "not_found", "no such machine");
    if (this.oldMachines.has(mid)) throw new Problem(409, "no_apps", "this machine has no apps; make a new machine to have them");
    if (!this.apps.has(mid)) {
      const url = (a) => (a.kind === "web" ? `https://${a.port}-${mid.slice(2)}.run.wheelmachine.ai` : null);
      this.apps.set(mid, new Map(APPS.map((a) => [a.name, { object: "app", machine: mid, ...a, url: url(a) }])));
    }
    const held = this.apps.get(mid);
    if (name === undefined) {
      if (method !== "GET") throw new Problem(404, "not_found", "no such route");
      return [200, { object: "list", data: [...held.values()] }, {}];
    }
    if (method !== "POST") throw new Problem(404, "not_found", "no such route");
    const app = held.get(name);
    if (!app) throw new Problem(404, "not_found", "no such app in this machine");
    const b = only(body, verb === "off" || verb === "show" ? [] : ["access_s"]);
    const access = b.access_s ?? 1800;
    if (!Number.isInteger(access) || access < 60 || access > 3600) throw new Problem(400, "invalid_request", "access_s is between 60 and 3600");
    if (verb === "show") {
      // shown on the machine's screen when it is on: nothing opened, linked or given
      if (app.on === false) throw new Problem(409, "conflict", `${name} could not be shown on the machine's screen: ${app.title} is off: turn it on first`);
      return [200, { ...app }, {}];
    }
    if (verb === "link" && app.kind !== "web") throw new Problem(400, "invalid_request", `${app.title} has no web address`);
    if (verb === "link" && !app.on) throw new Problem(409, "conflict", `${app.title} is off: turn it on first`);
    if (verb !== "link" && app.kind !== "terminal") app.on = app.running = verb === "on";
    // (an AI app the machine adds when it is wanted, which says its size: added as it is turned on, taken out as it is turned off)
    if (verb !== "link" && app.bytes !== undefined) app.added = verb === "on";
    const answer = { ...app };
    const at = `${mid} ${app.port}`;
    if (app.kind === "web" && verb !== "off") {
      if (!this.openPorts.has(at)) {
        this.openPorts.set(at, { object: "port", machine: mid, port: app.port, public: false, url: app.url, created_at: "2026-10-23T07:00:00Z" });
        this.appPorts.set(at, name);
      }
      this.links.push({ machine: mid, port: app.port, access_s: access, path: app.path });
      Object.assign(answer, { link: `${app.url}/.wheelmachine/link/${randomBytes(24).toString("base64url")}`, expires_at: "2026-10-23T07:05:00Z", access_s: access });
    }
    if (app.kind === "web" && verb === "off" && this.appPorts.get(at) === name && !this.openPorts.get(at)?.public) {
      this.openPorts.delete(at);
      this.appPorts.delete(at);
    }
    if (verb === "on" && name === "openclaw") answer.token = APP_TOKEN;
    return [verb === "link" ? 201 : 200, answer, {}];
  }

  /**
   * Who may add and remove a machine's AI apps: listed, given to a key of the account's or a connected agent (any ags_ id
   * here, named Codex) - again, the same - and taken away.
   */
  permissionRoutes(method, mid, holder, body) {
    if (this.machine(mid).state === "deleted") throw new Problem(404, "not_found", "no such machine");
    const held = this.permissions.get(mid) ?? [];
    this.permissions.set(mid, held);
    if (holder === undefined) {
      if (method !== "GET") throw new Problem(404, "not_found", "no such route");
      return [200, { object: "list", data: held }, {}];
    }
    const i = held.findIndex((p) => p.holder.id === holder);
    if (method === "DELETE") {
      if (i < 0) throw new Problem(404, "not_found", "no such permission on this machine");
      held.splice(i, 1);
      return [204, null, {}];
    }
    if (method !== "PUT") throw new Problem(404, "not_found", "no such route");
    const b = only(body, ["permission"]);
    if (b.permission !== "apps") throw new Problem(400, "invalid_request", 'permission is "apps": add and remove the machine\'s AI apps');
    const key = this.keys.get(holder);
    if (!key && !holder.startsWith("ags_")) throw new Problem(404, "not_found", "no such key or connected agent");
    if (i >= 0) return [200, held[i], {}];
    const p = {
      object: "machine_permission", machine: mid, holder: { id: holder, kind: key ? "key" : "connected_agent", name: key ? key.name : "Codex", logo: null },
      permission: "apps", given_by: null, given_at: "2026-10-23T09:30:00Z",
    };
    held.push(p);
    return [200, p, {}];
  }

  /**
   * What agents added to a machine and removed from it, newest first, and an undo of one while it can be: an app added is
   * taken out again, one removed added back.
   */
  appChangeRoutes(method, mid, change, body) {
    if (this.machine(mid).state === "deleted") throw new Problem(404, "not_found", "no such machine");
    const changes = this.appChanges.get(mid) ?? [];
    if (change === undefined) {
      if (method !== "GET") throw new Problem(404, "not_found", "no such route");
      return [200, { object: "list", data: changes }, {}];
    }
    if (method !== "POST") throw new Problem(404, "not_found", "no such route");
    only(body, []);
    const x = changes.find((c) => c.id === change);
    if (!x) throw new Problem(404, "not_found", "no such change");
    if (x.undone_at !== null) throw new Problem(409, "conflict", "this change is undone already");
    if (!x.can_undo) throw new Problem(409, "conflict", "this change can no longer be undone: an agent's change can be undone for 24 hours");
    const app = this.apps.get(mid)?.get(x.app);
    if (app) app.added = app.on = app.running = x.change === "removed";
    Object.assign(x, { can_undo: false, undone_at: "2026-10-23T12:00:00Z" });
    return [200, { ...x }, {}];
  }

  /** Your notices, as the API answers them: the newest first, a page at a time, the unread alone with unread=true. */
  noticeList(query) {
    const unread = query.get("unread") ?? "false";
    if (unread !== "true" && unread !== "false") throw new Problem(400, "invalid_request", "unread is true or false");
    const [limit, after] = this.page(query);
    let rows = this.notices;
    if (after !== null) {
      const i = rows.findIndex((n) => n.id === after);
      if (i < 0) throw new Problem(400, "invalid_request", "after is the `next` of the page before");
      rows = rows.slice(i + 1);
    }
    rows = rows.filter((n) => unread === "false" || n.read_at === null);
    return [200, { object: "list", data: rows.slice(0, limit), next: rows.length > limit ? rows[limit - 1].id : null }, {}];
  }

  /** One of your notices marked read, the time it was first kept; one the fake does not hold is no such notice. */
  noticeRead(noticeId, body) {
    only(body, []);
    const n = this.notices.find((x) => x.id === noticeId);
    if (!n) throw new Problem(404, "not_found", "no such notice");
    n.read_at ??= "2026-10-23T12:00:00Z";
    return [200, n, {}];
  }

  /**
   * The audit, as the API reads it: in an organisation by its owners and admins alone; a page of it, the newest first,
   * or the whole of a year at most as a file - CSV quoted as the API quotes it, or JSON.
   */
  auditRoutes(isExport, query) {
    if (this.org && !["owner", "admin"].includes(this.org.role)) throw new Problem(403, "forbidden", "your role in this organisation does not allow this");
    const format = query.get("format");
    if (isExport && format !== "csv" && format !== "json") throw new Problem(400, "invalid_request", "say format=csv or format=json");
    const when = {};
    for (const name of ["since", "until"]) {
      const given = query.get(name);
      when[name] = null;
      if (given) {
        const t = Date.parse(given);
        if (!/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)$/.test(given) || Number.isNaN(t)) {
          throw new Problem(400, "invalid_request", `${name} is a time like 2026-10-01T00:00:00Z`);
        }
        when[name] = t;
      }
    }
    if (isExport) {
      const span = 366 * 24 * 3600 * 1000;
      const until = when.until ?? Date.parse("2026-10-23T12:00:00Z");
      const since = when.since ?? until - span;
      if (!(since < until) || until - since > span) throw new Problem(400, "invalid_request", "an export covers a year at most, from since to until");
      Object.assign(when, { since, until });
    }
    const person = query.get("person");
    const action = query.get("action") ?? "";
    let rows = this.audit.filter((e) => (person === null || e.person?.id === person) && e.action.startsWith(action) &&
      (when.since === null || Date.parse(e.at) >= when.since) && (when.until === null || Date.parse(e.at) < when.until));
    if (!isExport) {
      const [limit, after] = this.page(query);
      if (after !== null) {
        const i = rows.findIndex((e) => e.id === after);
        if (i < 0) throw new Problem(400, "invalid_request", "after is the `next` of the page before");
        rows = rows.slice(i + 1);
      }
      return [200, { object: "list", data: rows.slice(0, limit), next: rows.length > limit ? rows[limit - 1].id : null }, {}];
    }
    const named = { "content-disposition": `attachment; filename="audit-acct_test.${format}"` };
    if (format === "json") return [200, rows, named];
    // every field quoted, and one a spreadsheet would run as a formula begun with ', so that it is shown, never run
    const line = (...fields) => fields.map((f) => `"${(/^[=+\-@\t\r]/.test(f) ? "'" + f : f).replaceAll('"', '""')}"`).join(",") + "\r\n";
    let csv = line("id", "at", "action", "target", "person", "person_name", "by", "address", "request_id", "detail");
    for (const e of rows) {
      const detail = Object.keys(e.detail).sort().map((k) => `${k}=${e.detail[k]}`).join("; ");
      csv += line(e.id, e.at, e.action, e.target, e.person?.id ?? "", e.person?.name ?? "", e.by, e.address, e.request_id, detail);
    }
    return [200, Buffer.from(csv), { ...named, "content-type": "text/csv; charset=utf-8" }];
  }

  policy(network) {
    if (network === undefined || network === null) return undefined;
    only(network, ["internet", "allow"]);
    if (!["open", "closed", "allowed"].includes(network.internet)) {
      throw new Problem(400, "invalid_request", 'network.internet is "open", "closed" or "allowed"');
    }
    const allow = network.allow ?? [];
    if (network.internet !== "allowed" && allow.length > 0) {
      throw new Problem(400, "invalid_request", 'network.allow is only for "allowed"');
    }
    return { internet: network.internet, allow: [...allow] };
  }

  /** The agents as the API shows them with the choices made: an agent's own, then the one for every agent where it can
   * use its provider, else its default with its first provider's key. */
  agentList() {
    const held = this.heldTo ? this.heldTo.models : null;
    const data = AGENTS.map((a) => {
      const first = a.suppliers[0];
      const v = { object: "agent", ...a, model: null, chosen_by: null, note: null, starts_on: first.default ? `${first.id}/${first.default}` : null,
        state: first.default ? "default" : "own" };
      let taken = false;
      for (const [who, by] of [[a.name, "you"], ["*", "every_agent"]]) {
        const model = this.chosen.get(who);
        if (model && a.suppliers.some((x) => x.id === model.split("/")[0]) && (!held || held.includes(model))) {
          Object.assign(v, { model, chosen_by: by, starts_on: model, state: "chosen" });
          taken = true;
          break;
        }
      }
      if (held && !taken) {
        // limited to a list, with no choice it holds: the list's first model it can use, else none
        const at = held.find((m) => a.suppliers.some((x) => x.id === m.split("/")[0]));
        if (at) Object.assign(v, { model: at, chosen_by: "allowed", starts_on: at, state: "chosen" });
        else Object.assign(v, { state: "not_allowed", note: `None of the models you may use works with ${a.title}.` });
      }
      return v;
    });
    let every = this.chosen.get("*");
    if (every && held && !held.includes(every)) every = undefined;
    return { object: "list", data, every_agent: every ? { model: every, chosen_by: "you" } : null, allowed: this.heldTo };
  }

  routes(method, path, query, body, raw) {
    const route = `${method} ${path}`;
    if (route === "POST /v1/login/devices") {
      const b = only(body, ["name", "scopes", "account"]);
      if (b.account !== undefined && !/^acc_[0-9a-z]{26}$/.test(b.account)) {
        throw new Problem(400, "invalid_request", "account is an organisation's id, acc_ and 26 letters and digits");
      }
      const device = "wmd_" + "d".repeat(40) + this.logins.size;
      this.logins.set(device, { name: b.name ?? "A program", scopes: b.scopes ?? ["cloud:*"], asks: 0, done: false });
      return [200, { object: "device_login_start", device_code: device, user_code: "BCDF-GHJK", verification_uri: this.url + "/device",
        expires_in: 600, expires_at: "2026-10-23T12:10:00Z", interval: 5 }, {}];
    }
    if (route === "POST /v1/login/devices/token") {
      const login = this.logins.get(only(body, ["device_code"]).device_code ?? "");
      if (!login) throw new Problem(404, "not_found", "no such sign-in: start again");
      if (login.done) throw new Problem(410, "login_expired", "this sign-in was used already: start again");
      login.asks += 1;
      const said = this.decide(login.asks);
      if (said === "pending") return [202, { object: "device_login", state: "pending", interval: 5 }, {}];
      if (said === "denied") throw new Problem(403, "login_denied", "the sign-in was refused at the dashboard");
      if (said === "expired") throw new Problem(410, "login_expired", "this sign-in's code expired: start again");
      if (said === "slow") throw new Problem(429, "rate_limited", "ask once every 5 seconds", 5);
      if (said === "full") {
        login.done = true;
        throw new Problem(429, "limit_reached", "an account holds at most 50 API keys; revoke one first");
      }
      login.done = true;
      return [201, { ...this.keyView(this.next()), name: login.name, scopes: login.scopes, secret: KEY }, {}];
    }
    if (route === "GET /v1/me") {
      const me = { object: "me", account: { id: "acct_test", kind: "person", name: "Test Person" },
        person: { id: "acct_test", name: "Test Person", email: null, github_login: null }, role: "owner", teams: null, limits: null,
        scopes: ["cloud:*"], key: this.keyView(), standing: { can_spend: true, currency: this.currency, balance: 10, balance_usd: this.usd(10),
          credit: this.creditUSD, credit_usd: this.usd(this.creditUSD) }, levels: {} };
      if (this.org) {
        Object.assign(me, { account: { id: this.org.id, kind: "org", name: this.org.name }, person: this.org.person, role: this.org.role,
          teams: this.org.teams, limits: this.org.limits, levels: this.org.levels ?? {} });
      }
      if (this.plan) me.plan = this.planBrief();
      return [200, me, {}];
    }
    if (route === "GET /v1/billing/invoices") {
      if (!this.plan) throw new Problem(501, "not_open", "Plans are not open yet");
      return [200, { object: "list", data: this.invoices.map((b) => ({ ...b, object: "invoice" })) }, {}];
    }
    if (route === "GET /v1/billing/plan" || route === "PUT /v1/billing/plan/limit") {
      if (!this.plan) throw new Problem(501, "not_open", "Plans are not open yet");
      if (method === "PUT") {
        const b = only(body, ["limit"]);
        if (!("limit" in b) || !(b.limit === null || (typeof b.limit === "number" && b.limit >= 0))) {
          throw new Problem(400, "invalid_request", "say limit: the most extra usage a period may come to, 0 for never, or null for the plan's own");
        }
        if (this.plan.plan === "trial") throw new Problem(409, "conflict", "A free trial never bills extra usage. Choose a plan to set a spending limit.");
        const limit = b.limit === null ? this.plan.price : b.limit;
        this.plan.extra = { ...(this.plan.extra ?? { used: 0 }), limit, limit_set: b.limit !== null };
        this.plan.extra.left = Math.max(limit - this.plan.extra.used, 0);
      }
      return [200, { ...this.plan, object: "billing_plan", account: "acct_test" }, {}];
    }
    if (route === "GET /v1/orgs") {
      if (this.org) throw new Problem(403, "forbidden", "an organisation's key does not list the other organisations of the person who made it");
      return [200, { object: "list", data: this.orgs }, {}];
    }
    if (route === "GET /v1/audit" || route === "GET /v1/audit/export") return this.auditRoutes(path.endsWith("/export"), query);
    if (route === "GET /v1/notices") return this.noticeList(query);
    const marked = /^\/v1\/notices\/([^/]+)\/read$/.exec(path);
    if (marked && method === "POST") return this.noticeRead(decodeURIComponent(marked[1]), body);
    if (route === "GET /v1/regions") {
      return [200, { object: "list", data: [{ id: "mumbai", city: "Mumbai", country: "IN" }, { id: "helsinki", city: "Helsinki", country: "FI" }] }, {}];
    }
    if (route === "GET /v1/sizes") {
      // (the price list of 2026-11-20: a machine's sizes and a deployment's, those that cannot be made yet listed with the
      // rest, saying why)
      const machineSize = ([size, cpus, memory_gb, hour, month, later]) => ({ cpus, memory_gb, size, kind: size.split("-")[0],
        currency: "USD", price_per_hour: hour, price_per_hour_usd: hour, price_per_month: month, price_per_month_usd: month,
        available: later === null, opens_later: later });
      const data = MACHINE_SIZES.map(machineSize);
      const ci = CI_SIZES.map(machineSize);
      const deploy = DEPLOY_SIZES.map(([size, vcpus, memory_gb, hour, month, later]) => ({ size, vcpus, memory_gb, kind: size.split("-")[0],
        hour, month, available: later === null, opens_later: later }));
      const images = { open: this.deployImagesOpen, opens_later: this.deployImagesOpen ? null : "Opens later" };
      const github = { open: !this.githubLater, opens_later: this.githubLater ? "Opens later" : null };
      const tcp = { open: this.tcpOpen, opens_later: this.tcpOpen ? null : "Opens later" };
      return [200, { object: "list", currency: "USD", data, ci, deploy, deploy_images: images, deploy_github: github, deploy_tcp: tcp }, {}];
    }
    if (route === "GET /v1/credit") {
      const [limit, after] = this.page(query);
      const start = after === null ? 0 : Number(after);
      const data = this.creditEntries.slice(start, start + limit);
      const next = start + limit < this.creditEntries.length ? String(start + limit) : null;
      return [200, this.creditAnswer(data, next), {}];
    }
    if (route === "PUT /v1/credit/currency") {
      const b = only(body, ["currency"]);
      if (!["USD", "GBP", "EUR"].includes(b.currency)) throw new Problem(400, "invalid_request", "say currency: USD, GBP or EUR");
      if (this.currencyFixed) throw new Problem(409, "conflict", "this account's currency is fixed: Wheelmachine's support can change it if it was set wrongly");
      this.currency = b.currency;
      return [200, this.creditAnswer([], null), {}];
    }
    if (route === "POST /v1/credit/purchases") {
      const b = only(body, ["amount", "amount_usd"]);
      if (!this.buyOpen) throw new Problem(501, "not_open", "buying credit is not open yet");
      if (b.amount === undefined && b.amount_usd !== undefined && this.currency !== "USD") {
        throw new Problem(400, "invalid_request", "this account is counted in another currency: send amount");
      }
      const amount = b.amount ?? b.amount_usd;
      const other = this.buyOther;
      const four = [10, 25, 50, 100].includes(amount);
      if (!four && !(other && Number.isInteger(amount) && amount >= other.min && amount <= other.max)) {
        throw new Problem(400, "invalid_request", other ? `amount is a whole number from ${other.min} to ${other.max}` : "amount is 10, 25, 50 or 100");
      }
      const prices = [10, 25, 50, 100].map((a) => ({ amount: a, amount_usd: a, price_id: "pri_" + String(a).padStart(26, "0") }));
      return [201, { object: "credit_purchase", id: "cp_" + "t".repeat(26), account: "acct_test", currency: this.currency, amount,
        amount_usd: this.usd(amount),
        checkout: { provider: "paddle", environment: "sandbox", client_token: "test_madeup0123", currency: this.currency, transaction_id: null,
          price_id: four ? "pri_" + String(amount).padStart(26, "0") : other.price_id, quantity: four ? 1 : amount, prices, other,
          custom_data: { wheelmachine_account: "acct_test", wheelmachine_purchase: "cp_" + "t".repeat(26) },
          url: "https://app.wheelmachine.ai/billing?purchase=cp_" + "t".repeat(26) }, created_at: "2026-11-02T09:30:00Z" }, {}];
    }
    if (route === "GET /v1/folders") {
      let bytes = 0;
      for (const b of this.folderFiles.values()) bytes += b.length;
      return [200, { object: "list", on: true, file_most_bytes: 5000000000, data: [{ object: "shared_folder", id: "fld_own", kind: "own", name: "My files", person: null,
        left_at: null, goes_at: null, access: "edit", teams: [], bytes, changed_at: null, made_at: "2026-11-04T10:00:00Z" }] }, {}];
    }
    const fm = /^\/v1\/folders\/fld_own\/(list|files|move)$/.exec(path);
    if (fm) {
      const where = query.get("path") ?? "";
      if (fm[1] === "files" && method === "PUT") {
        this.folderFiles.set(where, raw);
        return [200, { name: where.split("/").at(-1), type: "file", size: raw.length, changed_at: "2026-11-04T10:00:00Z", changed_by: { id: "acc_1", name: "Ada" } }, {}];
      }
      if (fm[1] === "files" && (method === "GET" || method === "DELETE")) {
        const got = this.folderFiles.get(where);
        if (!got) throw new Problem(404, "not_found", `no file is at ${where}`);
        if (method === "GET") return [200, got, { "content-type": "application/octet-stream" }];
        this.folderFiles.delete(where);
        return [200, { object: "shared_trash", id: "ftr_1", folder: "fld_own", path: where, type: "file", bytes: 0, deleted_at: "2026-11-04T10:00:00Z", deleted_by: null,
          goes_at: "2026-12-04T10:00:00Z" }, {}];
      }
      if (fm[1] === "list") {
        // a page of `limit` entries at most, from the place in the listing `after` says
        const entries = [...this.folderFiles.entries()].sort().map(([name, b]) => ({ name, type: "file", size: b.length, changed_at: "2026-11-04T10:00:00Z", changed_by: null }));
        const start = Number(query.get("after") ?? 0);
        const end = start + Number(query.get("limit") ?? (entries.length || 1));
        return [200, { object: "shared_listing", folder: "fld_own", path: where, entries: entries.slice(start, end), next: end < entries.length ? String(end) : null }, {}];
      }
      if (fm[1] === "move") {
        this.folderFiles.set(body.to, this.folderFiles.get(body.from));
        this.folderFiles.delete(body.from);
        return [200, { object: "shared_moved", folder: "fld_own", path: body.to }, {}];
      }
    }
    if (route === "GET /v1/code") {
      return [200, { object: "code", github: true, bitbucket: false, connections: [{ object: "code_connection", id: "code_1", provider: "github", host: "github.com", name: "acme", suspended: false, added_at: "2026-11-03T10:00:00Z" }], grants: [] }, {}];
    }
    if (route === "GET /v1/code/connections/code_1/repos") return [200, { object: "list", data: [{ object: "code_repo", repo: "acme/api", host: "github.com", connection: "code_1" }] }, {}];
    const made = path.match(/^\/v1\/code\/connections\/([^/]+)\/repos$/);
    if (method === "POST" && made) {
      if (made[1] !== "code_1") throw new Problem(404, "not_found", "no such connection");
      const b = only(body, ["name", "private", "description", "project", "access"]);
      if (b.name === "api") throw new Problem(409, "conflict", "acme has a repository called api already: give the new one another name");
      const repo = "acme/" + b.name;
      return [201, { object: "code_repo_made", connection: "code_1", host: "github.com", repo, url: "https://github.com/" + repo, private: b.private ?? true,
        grant: { object: "code_grant", id: "cg_2", project: b.project ?? "prj_00000000000000000000000001", connection: "code_1", host: "github.com", repo,
          access: b.access ?? "write", push: null, granted_at: "2026-11-03T10:00:00Z" }, note: null }, {}];
    }
    if (method === "PUT" && path.startsWith("/v1/projects/") && path.endsWith("/code")) {
      return [200, { object: "code_grant", id: "cg_1", project: path.split("/")[3], connection: body?.connection, host: "github.com", repo: body?.repo, access: body?.access, granted_at: "2026-11-03T10:00:00Z" }, {}];
    }
    if (route === "GET /v1/usage/limits") return [200, { ...this.limitsAnswer(), ...(this.plan ? { plan: this.planBrief() } : {}) }, {}];
    if (route === "PUT /v1/usage/limits/account") {
      const b = only(body, ["month_cap", "month_cap_usd"]);
      if (!("month_cap" in b) && "month_cap_usd" in b && this.currency !== "USD") {
        throw new Problem(400, "invalid_request", "this account is counted in another currency: set month_cap");
      }
      this.ownLimit = ("month_cap" in b ? b.month_cap : b.month_cap_usd) ?? null;
      return [200, this.limitsAnswer(), {}];
    }
    if (route === "GET /v1/usage") {
      const project = query.get("project");
      const lines = [...this.machines.values()]
        .filter((m) => project === null || m.project === project)
        .map((m) => ({ machine: m.id, name: m.name, project: m.project, made_by: m.made_by, held_by: m.held_by, running_seconds: 60,
          amount: Math.round(0.01 * this.rates[this.currency] * 1e4) / 1e4, usd: 0.01 }));
      // a deployment's line beside the machines', never among them: 120 s each here
      const deployed = this.deployments
        .filter((d) => project === null || d.project === project)
        .map((d) => ({ deployment: d.id, name: d.name, project: d.project, deploy_project: d.deploy_project, made_by: null, held_by: d.held_by,
          running_seconds: 120, amount: Math.round(0.02 * this.rates[this.currency] * 1e4) / 1e4, usd: 0.02 }));
      const total = Math.round((lines.length + 2 * deployed.length) * 100) / 10000;
      return [200, { object: "usage", month: query.get("month") ?? "2026-10", currency: this.currency, machines: lines, deployments: deployed,
        total: Math.round(total * this.rates[this.currency] * 1e4) / 1e4, total_usd: total }, {}];
    }

    if (route === "GET /v1/projects") {
      const [limit, after] = this.page(query);
      const rows = [...this.projects.values()].filter((p) => after === null || p.id > after).sort((a, b) => (a.id < b.id ? -1 : 1));
      const page = rows.slice(0, limit);
      return [200, { object: "list", data: page, next: rows.length > limit ? page[page.length - 1].id : null }, {}];
    }
    if (route === "POST /v1/projects") {
      const b = only(body, ["name"]);
      if (!b.name) throw new Problem(400, "invalid_request", "a project needs a name");
      const p = this.addProject(b.name);
      return [201, p, { location: `/v1/projects/${p.id}` }];
    }
    let m = /^\/v1\/projects\/([^/]+)$/.exec(path);
    if (m) {
      const p = this.projects.get(m[1]);
      if (!p) throw new Problem(404, "not_found", "no such project");
      if (method === "GET") return [200, p, {}];
      if (method === "PATCH") {
        p.name = only(body, ["name"]).name ?? p.name;
        return [200, p, {}];
      }
      if (method === "DELETE") {
        if ([...this.machines.values()].some((x) => x.project === p.id && x.state !== "deleted")) {
          throw new Problem(409, "project_not_empty", "delete its machines first");
        }
        this.projects.delete(p.id);
        return [204, null, {}];
      }
    }

    m = /^\/v1\/projects\/([^/]+)\/rules$/.exec(path);
    if (m && method === "GET") {
      this.inOrg();
      if (!this.projects.has(m[1])) throw new Problem(404, "not_found", "no such project");
      return [200, this.rulesOf(m[1]), {}];
    }

    // the requests to fork a machine for someone, or hand it off
    if (route === "GET /v1/requests") {
      const kind = query.get("kind");
      if (kind !== null && kind !== "deploy") throw new Problem(400, "invalid_request", "kind is deploy, or left out for forks and hand-offs");
      if (kind === null) this.inOrg();
      const [limit, after] = this.page(query);
      let rows = [...(kind ? this.deployRequests : this.machineRequests).values()].sort((a, b) => (a.id < b.id ? 1 : -1));
      if (query.get("open") === "true") rows = rows.filter((r) => r.state === "waiting" || r.state === "approved");
      const of = query.get("machine");
      if (of) rows = rows.filter((r) => r.machine?.id === of || r.result === of);
      if (after !== null) rows = rows.filter((r) => r.id < after);
      const page = rows.slice(0, limit);
      return [200, { object: "list", data: page, next: rows.length > limit ? page[page.length - 1].id : null }, {}];
    }
    if (route === "POST /v1/requests" && body?.kind === "repo") return this.askRepo(body);
    if (route === "POST /v1/requests") {
      this.inOrg();
      const b = only(body, ["kind", "of", "team", "why"]);
      if (b.kind !== "fork" && b.kind !== "hand_off") throw new Problem(400, "invalid_request", "kind is fork or hand_off");
      const holder = this.teammate(b.of);
      for (const r of this.machineRequests.values()) {
        if (r.state === "waiting" && r.way === "ask" && r.kind === b.kind && r.holder.id === holder.id) return [200, r, {}];
      }
      const q = this.newRequest(b.kind, "ask", null, holder, this.org.person, b.why ?? "");
      // (made with a key: the OK of the person who made the key first, in the dashboard - approve() here)
      q.waiting_on = { who: "asker", name: this.org.person.name };
      return [201, q, { location: `/v1/requests/${q.id}` }];
    }
    m = /^\/v1\/requests\/([^/]+)$/.exec(path);
    // (an agent's held call: read in any account)
    if (m && method === "GET" && this.deployRequests.has(m[1])) return [200, this.deployRequests.get(m[1]), {}];
    if (m) {
      this.inOrg();
      const r = this.machineRequests.get(m[1]);
      if (!r) throw new Problem(404, "not_found", "no such request");
      if (method === "GET") return [200, r, {}];
      if (method === "DELETE") {
        if (r.asked_by.id !== this.org.person.id) throw new Problem(403, "forbidden", `Only ${r.asked_by.name} takes it back`);
        if (r.state === "waiting") Object.assign(r, { state: "taken_back", waiting_on: null, decided_by: { ...r.asked_by } });
        else if (r.state !== "taken_back") throw new Problem(409, "conflict", "Decided already");
        return [200, r, {}];
      }
    }

    if (route === "GET /v1/keys") return [200, { object: "list", data: [...this.keys.values()] }, {}];
    if (route === "POST /v1/confirm-codes") {
      const b = only(body, ["step", "org", "to", "account"]);
      return [201, { ...b, object: "confirm_code", expires_at: "2026-11-04T15:30:00Z", sent_to: "a…@example.com" }, {}];
    }
    if (route === "POST /v1/keys") {
      const b = only(body, ["name", "scopes", "projects", "expires_at", "rate_per_minute"]);
      // a key with full access, while a code is asked: the one the test set (this.confirmCode)
      if (this.confirmCode && (b.scopes ?? []).includes("cloud:*")) {
        const ask = { step: "full_access_key", account: "acc_01jb2xk3n4p5q6r7s8t9v0w1x2" };
        const said = this.headers["x-confirm-code"];
        if (!said) throw new Problem(403, "confirm_required", "this needs a code we e-mail you", undefined, ask);
        if (said !== this.confirmCode) throw new Problem(403, "confirm_wrong", "that code is not right: 4 tries left", undefined, ask);
      }
      const k = { ...this.keyView(this.next()), name: b.name, scopes: b.scopes ?? [], projects: b.projects ?? [], expires_at: b.expires_at ?? null, rate_per_minute: b.rate_per_minute ?? null };
      this.keys.set(k.id, k);
      return [201, { ...k, secret: "ak_live_" + "s".repeat(40) }, { location: `/v1/keys/${k.id}` }];
    }
    m = /^\/v1\/keys\/([^/]+)$/.exec(path);
    if (m && method === "DELETE") {
      if (!this.keys.delete(m[1])) throw new Problem(404, "not_found", "no such key");
      return [204, null, {}];
    }

    // secrets: never a value in an answer
    // the models of the keys, and the model each agent starts on
    if (route === "GET /v1/models") {
      const agent = AGENTS.find((a) => a.name === query.get("agent"));
      if (query.get("agent") !== null && !agent) throw new Problem(404, "not_found", "no such agent");
      const providers = agent ? agent.suppliers.map((x) => x.id) : null;
      const held = this.heldTo ? this.heldTo.models : null;
      return [200, { object: "list", data: MODELS.filter((m) => (!providers || providers.includes(m.supplier)) && (!held || held.includes(m.id))),
        suppliers: SUPPLIERS.filter((x) => !providers || providers.includes(x.id)), allowed: this.heldTo }, {}];
    }
    // the organisation's lists of the models its people may use: its owners' and admins'
    if (path === "/v1/models/allowed" || path.startsWith("/v1/models/allowed/")) {
      if (!this.org) throw new Problem(409, "conflict", "lists of the models people may use are an organisation's: a person's own account keeps none");
      if (!["owner", "admin"].includes(this.org.role)) throw new Problem(403, "forbidden", "the models people may use are set by the organisation's owners and admins");
      if (route === "GET /v1/models/allowed") return [200, { object: "list", data: this.allowed }, {}];
      const at = /^\/v1\/models\/allowed\/(?:(organisation)|(teams|roles|people)\/([^/]+))$/.exec(path);
      if (at && (method === "PUT" || method === "DELETE")) {
        const level = { teams: "team", roles: "role", people: "person" }[at[2]] ?? "organisation";
        const lid = level === "organisation" ? this.org.id : decodeURIComponent(at[3]);
        if (level === "role" && !["member", "approver", "manager", "full"].includes(lid)) throw new Problem(404, "not_found", "no such role");
        this.allowed = this.allowed.filter((x) => !(x.level === level && x.id === lid));
        if (method === "DELETE") return [204, null, {}];
        const models = only(body, ["models"]).models;
        if (!Array.isArray(models) || models.length < 1 || models.length > 10) throw new Problem(400, "invalid_request", "name the models people may use in `models`, one to 10");
        if (models.some((x) => !MODELS.some((m) => m.id === x))) throw new Problem(400, "invalid_request", "the provider does not list that model for the organisation's key");
        const name = level === "organisation" ? this.org.name
          : level === "role" ? { member: "Members", approver: "Approvers", manager: "Team managers", full: "Full managers" }[lid] : "";
        const row = { object: "allowed_models", level, id: lid, name, models, set_by: { id: this.org.person.id, name: this.org.person.name },
          set_at: "2026-11-02T09:00:00Z" };
        this.allowed.push(row);
        return [200, row, {}];
      }
    }
    if (route === "GET /v1/agents") return [200, this.agentList(), {}];
    const choice = /^\/v1\/agents\/(?:([^/]+)\/)?model$/.exec(path);
    if (choice && (method === "PUT" || method === "DELETE")) {
      const who = choice[1] ?? "*";
      const agent = AGENTS.find((a) => a.name === who);
      if (who !== "*" && !agent) throw new Problem(404, "not_found", "no such agent");
      if (method === "DELETE") {
        this.chosen.delete(who);
        return [204, null, {}];
      }
      const model = only(body, ["model"]).model;
      if (!MODELS.some((m) => m.id === model)) throw new Problem(400, "invalid_request", "the provider does not list that model for your key");
      if (this.heldTo && !this.heldTo.models.includes(model)) {
        throw new Problem(403, "forbidden", `${model} is not one of the models you may use: ${this.heldTo.models.join(", ")}`);
      }
      if (agent && !agent.suppliers.some((x) => x.id === String(model).split("/")[0])) {
        throw new Problem(400, "invalid_request", `${agent.title} cannot use that provider's models`);
      }
      if (who === "*") this.chosen.clear();
      this.chosen.set(who, model);
      const list = this.agentList();
      return [200, who === "*" ? list : list.data.find((a) => a.name === who), {}];
    }
    if (route === "GET /v1/secrets/presets") return [200, { object: "list", data: PRESETS }, {}];
    if (route === "GET /v1/secrets") {
      return [200, { object: "list", data: [...this.secrets.keys()].sort().map((n) => this.secretView(n)) }, {}];
    }
    m = /^\/v1\/secrets\/([^/]+)$/.exec(path);
    if (m) {
      const name = m[1];
      if (!/^[A-Z_][A-Z0-9_]{0,63}$/.test(name)) throw new Problem(400, "invalid_request", "a secret's name is capitals, digits and _");
      if (method === "PUT") {
        const b = only(body, ["value", "outside", "every_machine"]);
        if (typeof b.value !== "string" || b.value === "" || Buffer.byteLength(b.value) > 32768) {
          throw new Problem(400, "invalid_request", "give the secret's value in `value`, at most 32 KiB");
        }
        const { outside, every } = this.keptAs(name, b);
        const made = !this.secrets.has(name);
        const kept = this.secrets.get(name) ?? { created_at: "2026-10-23T07:00:00Z" };
        Object.assign(kept, { value: b.value, updated_at: "2026-10-23T07:01:00Z", outside, every_machine: every });
        this.secrets.set(name, kept);
        return [made ? 201 : 200, this.secretView(name), {}];
      }
      if (method === "DELETE") {
        if (!this.secrets.delete(name)) throw new Problem(404, "not_found", "no such secret");
        for (const mach of this.machines.values()) mach.secrets = mach.secrets.filter((n) => n !== name);
        return [204, null, {}];
      }
    }

    if (route === "GET /v1/machines") {
      const [limit, after] = this.page(query);
      let rows = [...this.machines.values()].filter((x) => x.state !== "deleted").sort((a, b) => (a.id < b.id ? 1 : -1));
      if (query.get("project")) rows = rows.filter((x) => x.project === query.get("project"));
      if (query.get("state")) rows = rows.filter((x) => x.state === query.get("state"));
      for (const label of query.getAll("label")) {
        const at = label.indexOf("=");
        rows = rows.filter((x) => x.labels[label.slice(0, at)] === label.slice(at + 1));
      }
      if (after !== null) rows = rows.filter((x) => x.id < after);
      const page = rows.slice(0, limit);
      return [200, { object: "list", data: page, next: rows.length > limit ? page[page.length - 1].id : null }, {}];
    }
    if (route === "POST /v1/machines") {
      const b = only(body, ["name", "project", "region", "cpus", "labels", "secrets", "network", "sleep_when_idle", "idle_after_s", "desktop", "root",
        "wait_s"]);
      const secrets = this.secretNames(b.secrets);
      const network = this.policy(b.network);
      if (b.cpus === 16) throw new Problem(400, "invalid_request", "16 CPUs are not offered yet: choose 2, 4 or 8");
      if (b.cpus !== undefined && ![2, 4, 8].includes(b.cpus)) throw new Problem(400, "invalid_request", "cpus is 2, 4 or 8");
      const starting = b.wait_s === 0 || this.startSlowly;
      const made = this.addMachine({ name: b.name ?? "", project: b.project, labels: b.labels, state: starting ? "starting" : "running" });
      made.secrets = secrets ?? [];
      if (network) made.network = network;
      if (b.cpus !== undefined) Object.assign(made, { cpus: b.cpus, memory_gb: 2 * b.cpus, size: { cpus: b.cpus, memory_gb: 2 * b.cpus, disk_gb: 32 } });
      if (b.sleep_when_idle === false) Object.assign(made, { sleep_when_idle: false, idle_after_s: null });
      else if (b.idle_after_s !== undefined) made.idle_after_s = b.idle_after_s;
      made.root = b.root === true;
      return [starting ? 202 : 201, starting ? { ...made } : { ...made, ready_ms: 12.5 }, { location: `/v1/machines/${made.id}` }];
    }
    if (route === "GET /v1/backups") return [200, { object: "list", data: this.backupsOf(query) }, {}];

    m = /^\/v1\/machines\/([^/]+)\/(fork-for|hand-off)$/.exec(path);
    if (m && method === "POST") return this.give(this.machine(m[1]), m[2] === "fork-for" ? "fork" : "hand_off", body);
    m = /^\/v1\/machines\/([^/]+)\/(take-back|give-back)$/.exec(path);
    if (m && method === "POST") return this.back(this.machine(m[1]), m[2] === "take-back", body);
    m = /^\/v1\/machines\/([^/]+)\/screen\/(picture|actions)$/.exec(path);
    if (m) {
      const mach = this.machine(m[1]);
      mach.state = "running";
      const picture = (scale, format) => ({
        width: Math.floor(2880 * scale),
        height: Math.floor(1800 * scale),
        scale,
        format,
        data_base64: Buffer.from("the picture's file").toString("base64"),
      });
      if (method === "GET" && m[2] === "picture") {
        return [200, picture(Number(query.get("scale") ?? 0.5), query.get("format") ?? "png"), {}];
      }
      if (method === "POST" && m[2] === "actions") {
        const b = only(body, ["actions", "scale", "picture", "settle_ms"]);
        if (!b.actions?.length || b.actions.length > 64) throw new Problem(400, "invalid_request", "actions holds 1 to 64 actions");
        this.screenActions.push(b);
        const out = { done: b.actions.length };
        if (b.picture) out.picture = picture(b.scale ?? 0.5, "png");
        return [200, out, {}];
      }
      throw new Problem(404, "not_found", "no such route");
    }
    m = /^\/v1\/apps(?:\/([^/]+)\/(on|off))?$/.exec(path);
    if (m) return this.accountAppRoutes(method, m[1], m[2], body);
    m = /^\/v1\/machines\/([^/]+)\/apps(?:\/([^/]+)\/(on|off|link|show))?$/.exec(path);
    if (m) return this.appRoutes(method, m[1], m[2], m[3], body);
    m = /^\/v1\/machines\/([^/]+)\/permissions(?:\/([^/]+))?$/.exec(path);
    if (m) return this.permissionRoutes(method, m[1], m[2], body);
    m = /^\/v1\/machines\/([^/]+)\/app-changes(?:\/([^/]+)\/undo)?$/.exec(path);
    if (m) return this.appChangeRoutes(method, m[1], m[2], body);
    m = /^\/v1\/deploy\/projects\/[^/]+$/.exec(path);
    if (m && (method === "GET" || method === "PATCH") && !this.deployClosed) return this.deploySettingsRoutes(method, path, body);
    m = /^\/v1\/deploy\/projects\/[^/]+\/alerts$/.exec(path);
    if (m && (method === "GET" || method === "PUT") && !this.deployClosed) return this.deployAlertsRoutes(method, path, body);
    m = /^\/v1\/deploy\/projects\/([^/]+)\/chats(?:\/([^/]+)(\/test)?)?$/.exec(path);
    if (m) return this.deployChatsRoutes(method, path, m[1], m[2], m[3] !== undefined, body);
    m = /^\/v1\/deploy\/projects\/([^/]+)\/services\/([^/]+)\/runs$/.exec(path);
    if (m && !this.deployClosed) return this.jobRunsRoutes(method, m[1], m[2], body);
    m = /^\/v1\/deploy\/projects\/([^/]+)\/services\/([^/]+)\/disk$/.exec(path);
    if (m && !this.deployClosed) return this.diskRoutes(method, m[1], m[2], query, body);
    m = /^\/v1\/deploy\/projects\/([^/]+)\/services\/([^/]+)\/scaling$/.exec(path);
    if (m && !this.deployClosed) return this.scalingRoutes(method, path, m[1], m[2], body);
    m = /^\/v1\/deploy\/projects\/([^/]+)\/autoscaling$/.exec(path);
    if (m && !this.deployClosed) return this.autoscalingRoutes(method, path, m[1], body);
    if (path === "/v1/deployments" || path.startsWith("/v1/deployments/")) return this.deployRoutes(method, path, query, body, raw);
    if (path === "/v1/deploy/activity") return this.deployActivityRoutes(method, query);
    if (path === "/v1/deploy/rules") return this.deployRulesRoutes(method);
    if (path === "/v1/deploy/projects" || path.startsWith("/v1/deploy/projects/")) return this.deployProjectRoutes(method, path, query, body);
    if (path.startsWith("/v1/deploy/names/")) return this.deployNameRoutes(method, path);
    if (path === "/v1/deploy/templates" && method === "GET") {
      if (this.deployClosed) throw new Problem(501, "not_open", "Deploy is not open yet");
      return [200, { object: "list", data: this.deployTemplates, next: null }, {}];
    }
    m = /^\/v1\/machines\/([^/]+)\/ports(?:\/([^/]+)(\/link)?)?$/.exec(path);
    if (m) return this.portRoutes(method, m[1], m[2], m[3] !== undefined, body);
    m = /^\/v1\/machines\/([^/]+)(?:\/([a-z-]+))?$/.exec(path);
    if (!m) throw new Problem(404, "not_found", "no such route");
    const [, mid, action] = m;
    const mach = this.machine(mid);
    if (action === undefined) {
      if (method === "GET") return [200, mach, {}];
      if (method === "PATCH") {
        const b = only(body, ["name", "labels", "secrets", "network"]);
        if ("secrets" in b) mach.secrets = this.secretNames(b.secrets);
        if (b.network !== undefined) mach.network = this.policy(b.network);
        if ("name" in b) mach.name = b.name;
        for (const [k, v] of Object.entries(b.labels ?? {})) {
          if (v === null) delete mach.labels[k];
          else mach.labels[k] = v;
        }
        return [200, mach, {}];
      }
      if (method === "DELETE") {
        mach.state = "deleted";
        return [204, null, {}];
      }
    }
    // (a deleted machine has no backups)
    if (method === "GET" && action === "backups") return [200, { object: "list", data: this.backupsOf(query, mid) }, {}];
    if (mach.state === "deleted") throw new Problem(404, "not_found", "no such machine");
    if (method === "POST" && ["start", "pause", "stop", "archive"].includes(action)) {
      only(body, action === "start" ? ["wait_s"] : []);
      mach.state = { start: "running", pause: "paused", stop: "stopped", archive: "archived" }[action];
      return [200, mach, {}];
    }
    if (method === "POST" && (action === "fork" || action === "copy")) {
      const b = only(body, ["name", "labels", "backup", "cpus", "wait_s"]);
      const backup = this.forkFrom(mach, b);
      if (this.org?.role === "member" && this.org.levels?.[mach.project] !== "full") return this.ownFork(mach, backup, b.cpus ?? null);
      const cp = this.addMachine({ name: b.name ?? mach.name, project: mach.project, labels: b.labels ?? mach.labels });
      cp.secrets = [...mach.secrets];
      // the original's size, or the one asked of a fork from a backup
      const cpus = b.cpus ?? mach.cpus;
      Object.assign(cp, { cpus, memory_gb: 2 * cpus, size: { cpus, memory_gb: 2 * cpus, disk_gb: 32 } });
      return [201, { ...cp, ready_ms: 3 }, { location: `/v1/machines/${cp.id}` }];
    }
    if (method === "POST" && action === "backups") {
      const b = only(body, ["note"]);
      const made = { id: `20261023t070000z-${this.next()}`, object: "backup", machine: mid, note: b.note ?? "", created_at: "2026-10-23T07:00:00Z" };
      this.backups.push(made);
      return [201, made, {}];
    }
    if (method === "GET" && action === "repositories") {
      return [200, { object: "list", data: this.repositories, protected_branches: ["main", "master", "release/**"] }, {}];
    }
    if (method === "POST" && action === "pull-requests") {
      const b = only(body, ["repository", "host", "head", "base", "title", "body", "draft"]);
      const r = this.repositories.find((x) => x.repository === b.repository && x.access === "write");
      if (!r) throw new Problem(404, "not_found", "this machine does not reach that repository");
      const made = { object: "pull_request", opened: true, provider: r.provider, host: r.host, repository: r.repository, head: b.head, base: b.base,
        draft: b.draft ?? false, number: null, url: null, run: null, note: null };
      if (r.provider === "gitlab") return [200, { ...made, opened: false, run: `git push -o merge_request.create origin ${b.head}`, note: "Nothing is open yet." }, {}];
      const number = this.next();
      return [201, { ...made, number, url: `https://${r.host}/${r.repository}/pull/${number}` }, {}];
    }
    if (method === "GET" && action === "metrics") {
      const step = query.get("step") ?? "60";
      if (!["60", "300", "3600"].includes(step)) throw new Problem(400, "invalid_request", "step is whole minutes from 1 to 60");
      const points = this.metrics.get(mid) ?? [];
      return [200, { object: "metrics", machine: mid, step_s: Number(step), cpus: mach.cpus, kept_since: points[0]?.at ?? null, points }, {}];
    }
    if (method === "GET" && action === "wait") {
      const want = query.get("state");
      if (want === "running" && mach.state === "starting") mach.state = "running";
      if (mach.state === want) return [200, mach, {}];
      throw new Problem(408, "timeout", `the machine is ${mach.state}, not ${want}`);
    }
    if (method === "POST" && action === "exec") {
      const b = only(body, ["command", "shell", "env", "cwd", "user", "binary_output"]);
      if (Boolean(b.command?.length) === Boolean(b.shell)) throw new Problem(400, "invalid_request", "give `command` or `shell`, not both");
      this.execs.push(b);
      const argv = b.command ?? ["/bin/sh", "-lc", b.shell];
      mach.state = "running";
      const out = { exit_code: 0, stderr: "", duration_ms: 3.2, truncated: false };
      if (argv[0] === "exit") Object.assign(out, { exit_code: Number(argv[1]), stderr: "bye\n" });
      if (b.binary_output) out.stdout_base64 = Buffer.from([0, 1, 255, ...Buffer.from("binary")]).toString("base64");
      else out.stdout = argv[0] === "echo" ? `${argv.slice(1).join(" ")}\n` : `ran ${JSON.stringify(argv)}\n`;
      return [200, out, {}];
    }
    if (action === "files") {
      const where = query.get("path") ?? "";
      if (!/^(home|work)\/.+/.test(where)) throw new Problem(400, "invalid_request", "a path begins with home/ or work/");
      if (method === "PUT") {
        this.files.set(`${mid} ${where}`, raw);
        return [204, null, {}];
      }
      if (method === "GET") {
        const got = this.files.get(`${mid} ${where}`);
        if (!got) throw new Problem(404, "not_found", "no such file in the machine");
        return [200, got, { "content-type": "application/octet-stream" }];
      }
    }
    throw new Problem(404, "not_found", "no such route");
  }
}

/** A fake API of a test's own, and a client of it whose pauses are counted, never slept. */
export async function setup(t, options = {}) {
  const api = await new FakeAPI().start();
  const sleeps = [];
  const make = (opts = {}) => {
    const client = new Wheelmachine({ apiKey: KEY, baseURL: api.url, ...options, ...opts });
    client._sleep = async (ms) => {
      sleeps.push(ms);
    };
    client._jitter = () => 0.5;
    return client;
  };
  t.after(() => api.stop());
  return { api, sleeps, client: make(), make };
}

/** A port on this computer that nothing listens on. */
export async function closedPort() {
  const s = http.createServer();
  await new Promise((resolve) => s.listen(0, "127.0.0.1", resolve));
  const { port } = s.address();
  await new Promise((resolve) => s.close(resolve));
  return port;
}
