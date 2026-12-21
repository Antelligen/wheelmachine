/** The shapes of sandboxes, jobs, file links, CI, CD and Code Mode, as the API answers them. */

import type { MachineState, NetworkPolicy } from "./types.js";

export interface SandboxAgent { name: string; logo: string | null }

export interface Sandbox {
  object: "sandbox";
  id: string;
  /** The machine it was made from; null for one made from the template. */
  machine: string | null;
  /** The template it was made from, for one made with no machine: `"default"`. */
  template?: "default";
  name: string;
  /** `"starting"` on an answer given while it was still being made (a 202): it goes on being made and runs once it is ready. */
  state: MachineState;
  agent: SandboxAgent | null;
  doing: string | null;
  secrets: boolean;
  network: unknown;
  /** Its commands and terminals run as root unless one asks for its user. */
  root?: boolean;
  live?: boolean;
  frozen_ms?: number;
  ready_ms?: number;
  /** Which it was, on the answer that made it: `"live"`, with the machine's memory, its programs running on, or `"files"`, from its files alone. */
  copy?: "live" | "files";
  /** How it was made, in one short line, on the answer that made it. */
  how?: string;
  /** Its disk in GB, on the answer that made it. */
  disk_gb?: number;
  created_at: string;
}

export interface SandboxCreateParams {
  /** The machine to make it from: its id (`m_...`) or its name. Left out, a new machine from the template, with no machine first. */
  from?: string;
  /** What it is for, in a few words (at most 120), shown beside the sandbox. */
  task?: string;
  name?: string;
  agent?: string;
  /** Give it the machine's secrets too (false). */
  secrets?: boolean;
  network?: NetworkPolicy;
  /** How long to wait for it to be running, in seconds: 60 when left out, 240 at most. Still being made then, it is answered `"starting"` and goes on being made. */
  wait_s?: number;
  /**
   * How it is made. `"auto"` (the default) copies the machine's memory too, so its programs run on in the sandbox, when
   * that is quick, and only its files when that would hold a large or busy machine still for long. `"live"` always
   * copies the memory, however long that takes. `"files"` copies only its files, ready in about a second.
   */
  copy?: "auto" | "files" | "live";
  /** Run its commands and terminals as root unless one asks for its user; as its machine's when left out, and as its user for one from the template. */
  root?: boolean;
  /** Its disk in GB: at least a machine's (20) and at most 100; its machine's when left out. */
  disk_gb?: number;
}

export interface ChangedFile {
  path: string;
  change: "added" | "modified" | "deleted";
  binary: boolean;
  lines_added?: number | null;
  lines_removed?: number | null;
}
export interface ChangedRepository {
  path: string;
  branch: string | null;
  new?: boolean;
  commits: Array<{ id: string; title: string }>;
  files: ChangedFile[];
  /** The lines changed, as git shows them; empty with `diff: false`. */
  diff: string;
}
export interface SandboxChanges {
  object: "changes";
  sandbox: string;
  machine: string;
  repositories: ChangedRepository[];
  files: ChangedFile[];
  truncated: boolean;
}
export interface SandboxChangesParams {
  /** false leaves the lines changed out. */
  diff?: boolean;
}

export type ConflictChoice = "machine" | "sandbox" | "both";
export interface SandboxApplyParams {
  /** What a conflict comes to: `stop` (default) writes nothing; `machine`, `sandbox` or `both` settle every one. */
  on_conflict?: "stop" | ConflictChoice;
  /** By a file's path: what its conflict comes to, before `on_conflict`. */
  choose?: Record<string, ConflictChoice>;
  /** Write nothing; say what would be done. */
  dry_run?: boolean;
  /** Keep the sandbox once applied. */
  keep?: boolean;
}
/** One place two sides changed the same lines of a file: where its first mark is in the file as it now stands, and each side's lines (cut at 30, `cut`). */
export interface ClashRegion { line: number; end_line: number; sandbox: string[]; machine: string[]; cut: boolean }
/** A file that clashed: why; where its clashing lines are marked in the sandbox, each region, and the machine's own change to it as a unified diff (at most 200 lines). Never the file whole. */
export interface ClashFile {
  path: string;
  why: string;
  marked: boolean;
  regions: ClashRegion[];
  regions_cut: boolean;
  machine_diff: string | null;
  machine_diff_cut: boolean;
}
/** What an apply that clashed hands its agent, its sandbox already brought up to date with the machine. */
export interface ApplyClash { sandbox_updated: boolean; files: ClashFile[]; came_in: string[]; next: string }
export interface SandboxApplied {
  object: "applied";
  sandbox: string;
  machine: string;
  /** `applied`: it all landed. `conflicts`: files clashed, so nothing landed - `update` the sandbox, fix them, apply again. `checked`: a dry run. */
  state: "applied" | "conflicts" | "checked";
  /** The apply's id, which the machine's person may undo until `undo_until` (24 hours); null where nothing landed. */
  apply: string | null;
  undo_until: string | null;
  /** In one line, what happened. */
  message: string;
  /** Set where files clashed and nothing landed: the sandbox is already up to date, so fix the marked lines and apply again. */
  clash?: ApplyClash | null;
  applied: Array<{ path: string; change: "added" | "modified" | "deleted"; merged: boolean; lines_added: number | null; lines_removed: number | null }>;
  /** Where the sandbox's commits went: as commits, on the branch `kept_as` of the machine's repository, and `moved` where its own branch was taken up to them. */
  commits: Array<{
    repository: string;
    branch: string | null;
    kept_as: string | null;
    moved: boolean;
    count: number;
    commits: Array<{ id: string; title: string }>;
    note: string | null;
  }>;
  conflicts: Array<{ path: string; why: string; settled: ConflictChoice | null }>;
  sandbox_deleted: boolean;
  ms?: number;
}
export interface SandboxUpdated {
  object: "update";
  sandbox: string;
  machine: string;
  /** No file clashed. */
  clean: boolean;
  updated: Array<{ path: string; change: "added" | "modified" | "deleted"; merged: boolean }>;
  /** Files whose clashing lines are marked in the sandbox: fix them there, then apply again. */
  clashes: ClashFile[];
  message: string;
  ms?: number;
}
export interface SandboxApplyRecord {
  object: "apply";
  id: string;
  sandbox: string;
  machine: string;
  agent: { name: string; logo: string | null } | null;
  state: "applied" | "partly" | "undone";
  files: Array<{ path: string; change: "added" | "modified" | "deleted"; merged: boolean }>;
  commits: SandboxApplied["commits"];
  summary: string;
  can_undo: boolean;
  undo_until: string;
  undone_at: string | null;
  created_at: string;
}
export interface SandboxUndone {
  object: "undo";
  apply: string;
  machine: string;
  state: "undone" | "partly";
  restored: string[];
  left: Array<{ path: string; why: string }>;
  message: string;
}
export interface SandboxSave {
  object: "save";
  id: string;
  sandbox: string;
  created_at: string;
  before_rewind: boolean;
  frozen_ms?: number;
}
export interface SandboxRewound { object: "rewound"; sandbox: string; save: string; before: SandboxSave; ms?: number }

export interface Job {
  object: "job";
  id: string;
  machine: string;
  command: string[];
  state: "running" | "exited" | "stopped" | "lost";
  exit_code: number | null;
  started_at: string;
  ended_at: string | null;
  log_bytes: number;
}
export interface JobStartParams {
  command?: string[];
  /** A line for `sh -lc`. */
  shell?: string;
  env?: Record<string, string>;
  cwd?: string;
}
export interface JobRead extends Job { log: string; offset: number; next_offset: number }
export interface JobGetParams {
  /** Where in the log to read from; negative counts from its end. */
  offset?: number;
  max_bytes?: number;
  /** Wait up to this many seconds (at most 600) for the job to end, then answer as it stands. */
  wait_s?: number;
}

export interface FileLink {
  object: "transfer";
  /** The link: it needs no key, so keep it as you would one. */
  url: string;
  method: "GET" | "PUT";
  machine: string;
  path: string;
  archive: "tar" | "tar.gz" | null;
  expires_at: string;
  most_bytes: number | null;
}
export interface FileLinkParams {
  /** `tar` or `tar.gz`: the whole folder at `path`. */
  archive?: "tar" | "tar.gz";
  /** Seconds until it runs out, 60 to 3600 (900). */
  expires_in_s?: number;
}

export interface CIRepo {
  object: "ci_repo";
  id: string;
  repo: string;
  host: string;
  provider: "github" | "gitlab";
  branch: string;
  project: string;
  /** How many CPUs its worker and each run's copy have. */
  cpus: number;
  /** Their memory, in GB: 4 for each CPU on Wheelflow's own CI machines - 8 for 2 CPUs - or 2 for each where it was set up before them and its `cpus` not said since. */
  memory_gb: number;
  worker: { machine: string | null; state: "making" | "warming" | "ready" | "failed"; commit: string | null; warming_commit: string | null; ready_at: string | null; warm_s: number | null; words: string | null; behind?: CIWorkerBehind | null; warm?: CIWarm | null };
  /** How long a run may go before it is stopped and fails, saying the step it was in. */
  timeout: CITimeout;
  /** How long a run's logs are kept after it ends: past it they are deleted, the run and its result kept. */
  keep: CIKeep;
  /** Paused: a push, a pull request or a schedule begins no run of it, and a run asked for is refused. */
  paused: boolean;
  /** Whether a push whose newest commit's message holds `[skip ci]`, `[ci skip]`, `[no ci]`, `[skip actions]` or `[actions skip]` begins no run: `true` at first. */
  skip_marked: boolean;
  /** Whether a push's or a pull request's run on a branch cancels the runs a push or a pull request began there before it that are still going - never on the branch its worker follows: `true` at first. */
  cancel_older: boolean;
  /** Whether agents may run its runs again and open a failed run where it failed - refused to an agent, never to a person, while it is `false`: `true` at first. */
  agents_rerun: boolean;
  /** How a pull request from a fork runs: `"sealed"` (at first) - with no secret and none of what the repository's other runs reach - or `"off"`, not at all. A workflow's `pull_request_target` run of a fork's pull request is never sealed: it gets the repository's secrets, since it runs the default branch's code. `"off"` stops it too. */
  forks: CIForks;
  /** Whether a first-time contributor's pull request from a fork, and GitHub's Re-run of a fork's pull request asked by someone who may not write to the repository, wait for a person to start them (`"ask"`, at first) or run at once, sealed (`"run"`). */
  first_timers: CIFirstTimers;
  /** Wheelflow's own merge queue, for a repository on GitHub: `"on"` for the branches `queue_branches` says, `"off"` at first. `ci.queue` adds pull requests to it and reads its lines. */
  queue: "on" | "off";
  /** The branches its queue is on for, names or patterns - `*`, `**` and `?` the wildcards: the branch its worker follows where none were set. */
  queue_branches: string[];
  /** How many of a line are tested at once: 5 at first. */
  queue_depth: number;
  /** How its queue merges pull requests: `"merge"` at first. */
  queue_method: CIQueueMethod;
  /** Whether a pull request whose test failed leaves at once, its test not run once more: `false` at first. */
  queue_retry_off: boolean;
  /** Wheelflow's clash fixer for its merge queue: `"queue"` - at first, where the account keeps an Anthropic key as the secret `ANTHROPIC_API_KEY` - fixes a queued pull request that clashes with its branch (`ci.fixes`), and `"off"` takes it out, clashing. */
  fix_clashes: CIFixClashes;
  /** What a fix may change: the clashing lines alone, and the lock files beside them (`"clashes"`, at first), or a little more (`"wide"`). */
  fix_scope: CIFixScope;
  /** Whether Wheelflow fixes a pull request's failing checks with nobody asking: `"off"` at first, or `"pulls"`. */
  fix_failures: CIFixFailures;
  /** Whether Wheelflow reverts a push that broke the branch its worker follows, in a pull request of its own: `"off"` at first, or `"pulls"`. */
  revert_breaks: CIRevertBreaks;
  /** The model that fixes its clashes: `"claude-sonnet-5-5"` at first. */
  fix_model: string;
  /** The most a fix may cost on the account's Anthropic key, in dollars: 2 at first. */
  fix_cap_usd: number;
  /** The most a month of its fixes may cost, in dollars: 50 at first. */
  fix_month_usd: number;
  /** What its fixes cost this month, UTC, in dollars: an estimate by Wheelmachine's table of the model's prices. */
  fixes_month_usd: number;
  /** Its webhook: the address each run's end is sent to, signed, and whether it is on - `null` for none. */
  webhook: CIWebhook | null;
  /** That its runs can't start, since when and why - or, a while after, that they start again (`fixed_at`): `null` for neither. */
  alarm: CIAlarm | null;
  /** What its branch's rules on GitHub wait for before a pull request may merge, whether Wheelflow posts each check so that it counts, and what to change in words: `null` where it is not on GitHub or they were not read yet. */
  rules: CIRules | null;
  /** Its alerts: of what, how, and that they go to the person who pushed. */
  alerts: CIAlerts;
  /** Its badge: the address of a picture of its newest result, read with no key, and the README line that shows it. */
  badge: CIBadge | null;
  /** Its runs' cloud sign-in: whether their steps may sign in to AWS, Google Cloud or Azure with no stored key, and the issuer and subjects to paste into a cloud's trust rule. */
  oidc: CIOIDC | null;
  created_at: string;
}
/** A repository's runs' cloud sign-in. Each run's steps find `WHEELMACHINE_OIDC_REQUEST_URL` and `WHEELMACHINE_OIDC_REQUEST_TOKEN`, and ask there for a token for the audience a cloud names. */
export interface CIOIDC {
  /** Whether its runs are given tokens: `true` at first. */
  on: boolean;
  /** The account's own issuer, as each token's `iss` says it: what a cloud's trust rule names. It never changes. */
  issuer: string;
  /** The subject its runs on the branch its worker follows say, `repo:<owner>/<repo>:ref:refs/heads/<branch>`: `null` until that branch is known. */
  subject: string | null;
  /** The subject a pull request's runs say, `repo:<owner>/<repo>:pull_request`. */
  pull_request_subject: string;
}
/** Why a repository's runs can't start, since when, and the run that could not; `fixed_at`, when they started again. */
export interface CIAlarm {
  since: string;
  words: string;
  run: string | null;
  fixed_at: string | null;
}
/** How far a worker has got while it is made ready (`making` or `warming`): `null` otherwise. */
export interface CIWarm {
  /** `making`: its machine is made. `fetching`: its branch's newest commit is fetched. `setup`: its settings' `[setup]` runs. `installing`: its dependencies are installed and its services started. `steps`: its steps run. `ending`: its steps have run, and it is made ready for runs. */
  doing: "making" | "fetching" | "setup" | "installing" | "steps" | "ending";
  /** The step it runs now: the first begun of those running. */
  step: string | null;
  /** How many of its steps have ended. */
  steps_done: number;
  /** How many steps it runs: 0 until it has said. */
  steps: number;
  /** How many seconds it has taken so far. */
  s: number;
  /** About how many seconds are left, by how long it took the last time: `null` for its first, and once it is past that. */
  about_s_left: number | null;
}
export interface CIRepoWaitParams {
  /** The whole wait, seconds (120, at most 3600): a worker still being made ready then is answered as it stands. */
  timeout_s?: number;
  /** Wait for its worker to be made ready after this time: its `worker.ready_at` before a refresh, whose warm begins just behind its answer. */
  ready_after?: string;
}

/** How far a repository's worker is behind its branch: runs start from copies of it, so each run of a worker behind also builds and tests what its branch changed since. Null where it is at its branch's newest push. */
export interface CIWorkerBehind {
  /** Its branch's newest commit pushed. */
  commit: string;
  /** How many commits that has that the worker's commit has not: `null` on a host other than GitHub, and until GitHub has said. */
  commits: number | null;
  /** When the first push it has not had came. */
  since: string;
}

/** What a repository's branch rules on GitHub wait for, read from its rulesets and the branch's own protection. */
export interface CIRules {
  branch: string;
  checks: CIRuleCheck[];
  /** What the rules mean for its pull requests, and what to change where something should be. */
  words: string;
  /** Whether the words ask for a change: the rules don't hold a pull request until its run has passed, or they wait for Wheelmachine CI, the old name of Wheelflow CI. */
  asks: boolean;
  /** Where to add the Wheelflow CI app to the repository on GitHub, where the words ask for that: `null` where they do not. */
  add_app: string | null;
  read_at: string;
}
/** A check a repository's branch rules wait for: the app it must come from where a rule names one (`null` for any), and whether Wheelflow posts it so that it counts. */
export interface CIRuleCheck {
  name: string;
  from: string | null;
  posted: boolean;
}
/** Who is told, and how, when a run fails, is fixed, is much slower than usual, or runs can't start: the person who pushed. */
export interface CIAlerts {
  /** Told to them, and to their agents through `list_ci` and `watch_ci`, when runs can't start. */
  cant_start: boolean;
  to: "pusher";
  failed: boolean;
  /** A run that passed on a branch whose run before it failed. */
  fixed: boolean;
  /** A run that took more than 1.5 times its usual, and 30 seconds more at least (`CIRun.slow`). */
  slow: boolean;
  email: boolean;
  /** Its Slack channel, by its host and its last 4 characters alone: `null` for none. */
  slack: CISlack | null;
  /** A failing step told once on its branch until a run passes there, and a slow run once a day of the same kind and step. */
  folded: boolean;
}
export interface CISlack {
  host: string;
  ends: string;
  on: boolean;
}
/** Its alerts to change: each given is changed, the rest stay as they are. Each is on at first. */
export interface CIAlertsUpdateParams {
  cant_start?: boolean;
  failed?: boolean;
  fixed?: boolean;
  slow?: boolean;
  email?: boolean;
  /** A Slack incoming webhook's address, `https://hooks.slack.com/services/...`, they go to as well: never shown again but for its last 4 characters. `""` takes it away. */
  slack?: string;
  /** Its Slack channel's switch: `false` stops it, its address kept. */
  slack_on?: boolean;
  folded?: boolean;
}
export interface CIBadge {
  url: string;
  markdown: string;
}
export type CITimeout = "15m" | "30m" | "1h" | "6h";
export type CIKeep = "7d" | "30d" | "90d";
export type CIForks = "sealed" | "off";
export type CIFirstTimers = "ask" | "run";
export type CIQueueMethod = "merge" | "squash" | "rebase";
export type CIFixClashes = "off" | "queue";
export type CIFixScope = "clashes" | "wide";
/** Wheelflow's fixer of failing checks: `"off"` (at first), or `"pulls"`, which fixes a pull request's failing checks with nobody asking. */
export type CIFixFailures = "off" | "pulls";
/** Wheelflow's reverts: `"off"` (at first), or `"pulls"`, which reverts a push that broke the branch its worker follows in a pull request of its own. */
export type CIRevertBreaks = "off" | "pulls";
/** What a fix fixes: a pull request's clashes with its branch, its failing checks, or a push that broke its branch (`"revert"`). */
export type CIFixKind = "clash" | "failure" | "revert";
/** A repository's settings to change: each given is changed, the rest stay as they are. */
export interface CIRepoUpdateParams {
  /** How long a run may go before it is stopped and fails, saying the step it was in. */
  timeout?: CITimeout;
  /** How long a run's logs are kept after it ends. */
  keep?: CIKeep;
  /** `true` gives its badge a new address: the one before answers no more. */
  new_badge?: boolean;
  /** `true` pauses it - a push, a pull request or a schedule begins no run, and a run asked for is refused - and `false` resumes it. */
  paused?: boolean;
  /** `true` (as at first): a push whose newest commit's message holds `[skip ci]` or the like begins no run; `false` runs those too. */
  skip_marked?: boolean;
  /** `true` (as at first): a push's or a pull request's run on a branch cancels the runs a push or a pull request began there before it that are still going, each saying the newer commit - never on the branch its worker follows, nor a run asked for with `ci.runs.start()` or `ci.runs.rerun()`; `false` lets them run to their end. */
  cancel_older?: boolean;
  /** `true` (as at first): agents may run its runs again, or one job of a run, and open a failed run where it failed; `false` refuses each to an agent (403), never to a person. Only a person changes it. */
  agents_rerun?: boolean;
  /** `"sealed"` (as at first): a pull request from a fork runs with no secret, none of what the repository's other runs reach, and its pull request's commit alone fetched; `"off"` runs none. A workflow's `pull_request_target` run of a fork's pull request is never sealed: it gets the repository's secrets, since it runs the default branch's code. `"off"` stops it too. */
  forks?: CIForks;
  /** `"ask"` (as at first): a first-time contributor's pull request from a fork, and GitHub's Re-run of a fork's pull request asked by someone who may not write to the repository, wait for a person to start them (`ci.runs.startWaiting()`, or Run it on GitHub); `"run"` starts them at once, sealed - refused to an agent while `agents_rerun` is off. */
  first_timers?: CIFirstTimers;
  /** `true` (as at first): each run's steps may sign in to AWS, Google Cloud or Azure with a token of their own, no key stored; `false` gives them none. An agent may turn it off, never on. */
  oidc?: boolean;
  /** `"on"`: Wheelflow's own merge queue, for a repository on GitHub, on for the branches `queue_branches` says - refused (409) for a branch whose rules on GitHub require GitHub's own merge queue, or branches up to date before merging; `"off"` (as at first) takes every pull request out. */
  queue?: "on" | "off";
  /** The branches its queue is on for, names or patterns - `*`, `**` and `?` the wildcards; `[]` for the branch its worker follows, as at first. */
  queue_branches?: string[];
  /** How many of a line are tested at once, 1 to 20: 5 at first. */
  queue_depth?: number;
  /** How its pull requests are merged: `"merge"` (as at first), `"squash"` or `"rebase"`. Each merge's tree must be the tree its test ended at, or every test starts again on the branch's new head. */
  queue_method?: CIQueueMethod;
  /** `true` takes a pull request whose test failed out at once; `false` (as at first) runs a failed test once more before it leaves. */
  queue_retry_off?: boolean;
  /** `"queue"`: Wheelflow's clash fixer fixes a queued pull request that clashes with its branch, on the account's own Anthropic key, and tests it again once its fix pushed; `"off"` takes it out of its line, clashing. An agent may turn it off, never on (403). */
  fix_clashes?: CIFixClashes;
  /** `"clashes"` (as at first): a fix changes the clashing lines alone, and the lock files beside them; `"wide"`, a little more where it needs it - 20 files and 400 lines at most. An agent may make it `"clashes"`, never `"wide"` (403). */
  fix_scope?: CIFixScope;
  /** `"pulls"`: where the account keeps an Anthropic key as the secret `ANTHROPIC_API_KEY`, a pull request of the repository's own whose checks failed is fixed with nobody asking - its code changed so that the steps that failed pass, never a test nor how the checks run, and pushed to its branch as one commit once those steps ran again and passed; undone within a day, and under the same caps as a clash's fix. `"off"`, as at first, leaves that to its people. An agent may turn it off, never on (403). */
  fix_failures?: CIFixFailures;
  /** `"pulls"`: a push to the branch its worker follows whose checks failed, where the push before it there passed at its parent, is reverted with nobody asking - in a pull request of its own, opened once each step that failed ran again on the revert and passed, every other check with them; nothing is pushed to the branch itself, and no key is needed. `"off"`, as at first, leaves that to its people. An agent may turn it off, never on (403). */
  revert_breaks?: CIRevertBreaks;
  /** The model that fixes its clashes: `"claude-sonnet-5-5"` (as at first) or `"claude-opus-5-5"`. */
  fix_model?: string;
  /** The most a fix may cost on the account's Anthropic key, in dollars, 0.25 to 20: a fix that reaches it stops, failed (`over_cap`). An agent may lower it, never raise it (403). */
  fix_cap_usd?: number;
  /** The most a month of its fixes may cost, in dollars, 1 to 1000: told at 80% and at the cap, where no fix begins until the month after. An agent may lower it, never raise it (403). */
  fix_month_usd?: number;
  /** How many CPUs its worker and each run's copy have, on Wheelflow's own CI machines, with 4 GB of memory for each: 2 is 2 CPUs and 8 GB; 4 and 8 open later. Its worker is made at it when it is next made warm. A repository set up before has 2 GB for each CPU until this is said. */
  cpus?: 2;
  /** An `https://` address each run's end is sent to as JSON, signed: the answer's `webhook.secret` says its secret this once. `""` takes it away. */
  webhook?: string;
  /** Its webhook's switch: `false` stops sending, its address and secret kept. */
  webhook_on?: boolean;
  /** Who is told, and how, when a run fails, is fixed, or runs can't start. */
  alerts?: CIAlertsUpdateParams;
}
/** A repository's webhook. Each body is signed: `Wheelmachine-Signature: sha256=` and its HMAC-SHA256 under `secret`, in hex. */
export interface CIWebhook {
  url: string;
  on: boolean;
  /** In the answer that set its address alone, never again. */
  secret?: string;
}
export interface CIRepoCreateParams {
  /** The repository's path on its host, such as `owner/name`. */
  repo: string;
  /** Its host, such as `github.com`, when the account has connections to more than one. */
  host?: string;
  /** The branch the worker follows; the repository's own default when left out. */
  branch?: string;
  /** The team (project) it is set up for. */
  project?: string;
  /** How many CPUs the worker and each run's copy have, on Wheelflow's own CI machines - made for CI and CD alone - with 4 GB of memory for each: 2 (the default) is 2 CPUs and 8 GB; 4 and 8 open later. */
  cpus?: 2;
}
/** A runner of a repository's: a token its person's own computers - a sandbox of any provider's, a server, a laptop - start `wm ci runner` with, to do part of the work of the repository's runs. */
export interface CIRunner {
  object: "ci_runner";
  /** `crn_...`. */
  id: string;
  ci_repo: string;
  name: string;
  /** Its token, `wmcr_...`: in the answer that made it alone. Keep it as a secret. */
  token?: string;
  /** How many of its computers are linked now. */
  linked: number;
  /** How many of them do a run's work now. */
  busy: number;
  /** Its computers linked now, the soonest first. */
  computers: CIRunnerComputer[];
  created_at: string;
  /** When one of its computers last linked, or its link last ended; null before the first. */
  seen_at: string | null;
}
/** A computer linked with a runner's token, as it said itself as it linked. */
export interface CIRunnerComputer {
  /** The computer's own id, kept across its links. */
  id: string;
  /** The version of `wm` it runs. */
  version: string;
  os: string;
  arch: string;
  cpus: number;
  memory_mb: number;
  disk_free_mb: number;
  /** The run whose work it does now; null while it is free. */
  ci_run: string | null;
  /** How long it has been linked, in seconds. */
  linked_s: number;
}
/** A runner to make for a repository. */
export interface CIRunnerCreateParams {
  /** What it is called, 64 characters at most; `runner` where left out. */
  name?: string;
}
/** A runner to ask for (`ci.runners.ask`). */
export interface CIRunnerAskParams {
  /** What it is called, 64 characters at most; `runner` where left out. */
  name?: string;
  /** Words for the person who approves it, 280 characters at most. */
  why?: string;
}
/** A claim of a runner asked for (`ci.runners.claim`): what this computer sends. */
export interface CIRunnerClaimParams {
  /**
   * A secret of this computer's own, 32 to 128 letters, digits, `-` and `_`, the same at every claim of the code: the first claim
   * pairs the ask with this computer, and a claim with another is refused.
   */
  pair: string;
  /** This computer's name, as the ask shows it to the person who approves it: letters, digits, `.`, `_` and `-`, 64 at most. */
  computer?: string;
}
/**
 * A claim of a runner asked for (`ci.runners.claim`): `waiting` while its ask waits for a person - claim again after
 * `retry_after_s` - or `claimed`, with the runner and a token for it, in this answer alone.
 */
export interface CIRunnerClaim {
  object: "ci_runner_claim";
  state: "waiting" | "claimed";
  /** The ask, `rq_...`. */
  request: string;
  /** While it waits: the seconds to wait before claiming again. */
  retry_after_s?: number;
  /** Once claimed: the runner. */
  runner?: CIRunner;
  /** Once claimed: the runner's token, `wmcr_...`, in this answer alone. Keep it as a secret: `wm ci runner --token-file` links with it. */
  token?: string;
}
/** `waiting`: a first-time contributor's pull request from a fork - or GitHub's Re-run of a fork's pull request, where its commit never ran here or whoever asked may not write to the repository - which starts once a person starts it (`ci.runs.startWaiting()`, or Run it on GitHub) and ends `canceled` after 30 days. */
export type CIRunState = "waiting" | "queued" | "running" | "passed" | "failed" | "error" | "canceled";
export interface CIRun {
  object: "ci_run";
  id: string;
  ci_repo: string;
  repo: string;
  /** What began it: `merge_group` is a group GitHub's merge queue tests, on the queue's branch for it; `queue` a test of Wheelflow's own merge queue (`ci.queue`), its branch the line's and its `stack` what it tests; `schedule` is a schedule's - the repository's, or a workflow's cron - `release` a release on GitHub, its branch the release's tag, `tag` a tag's push on GitHub, its branch the tag, `workflow_run` a run of another workflow here as it was requested, began or ended, on the default branch, and `rerun` GitHub's Re-run of its check, which runs a commit that ended again. */
  why: "api" | "machine" | "push" | "pull_request" | "merge_request" | "merge_group" | "queue" | "schedule" | "release" | "tag" | "workflow_run" | "rerun";
  /** Its branch - for a group of GitHub's merge queue, the queue's branch for it (`gh-readonly-queue/main/pr-7-...`), never the branch it merges into; for a release's or a tag's push's run, its tag; for a `pull_request_target` run, the repository's default branch, whose workflow file and code it ran. */
  branch: string | null;
  /** The commit it ran - for a `pull_request_target` run, the default branch's newest commit as the pull request's event came, never the pull request's own, whose head its checks are on. */
  commit: string | null;
  base: string | null;
  /** The pull or merge request's number - for a group of GitHub's merge queue, the pull request it ends with, and for a run with a stack, its stack's last. */
  pull_request: number | null;
  from_machine: string | null;
  /** Whether its checkout is checked again each time its machine settles with a newer change (`keep_checking` of `ci.runs.start`): true of the run that asked it, and of each run it started. */
  keep_checking: boolean;
  state: CIRunState;
  words: string | null;
  machine: string | null;
  machine_kept_until: string | null;
  /** `copy_s` is the making of its copy; `waited_s` how long it waited to start - for its worker, to start again, its turn, or a host with room for its copy - null until it starts. */
  timings: { copy_s: number | null; waited_s: number | null; first_failure_s: number | null; total_s: number | null };
  steps: { total: number; passed: number; failed: number; reused: number };
  /** Its failed steps. In a workflow's run, each of its jobs' failed steps (20 at most), named as its job's: `test (18) / Run make`. */
  failures: Array<{
    step: string; file: string | null; line: number | null; words: string; log: string | null;
    /**
     * Said early, while its step still runs: a Go test is said as it fails, and where a repository's settings build its Go tests
     * with the race detector, the tests of the test files a change edits also run built without it, as soon as they are built.
     * The first of a step's tests that fails is said at once. Its step decides: its own failure takes this one's place, or, where
     * the step passes - a test that failed beside others and passed run again alone - this one is taken away. Never true of a run
     * that has ended. Only where true.
     */
    early?: boolean;
    /** The test that failed, of a failure said early. Only where early is true. */
    test?: string;
  }>;
  /** The steps it runs now, in the order they began, each with when it began and how many seconds it has run so far: empty once it ends. */
  running?: Array<{ step: string; started_at: string; s: number }>;
  /** What it waits for while it waits to start, with no copy yet: null otherwise. */
  waiting: CIWaiting | null;
  /** Each step: `phase` "kept" is a step a job's run kept as it ended in the run it runs again (`rerun_of`). `ci.runs.log(run, step)` reads the end of each one's log that ran, passed or failed. */
  step_list?: Array<{ step: string; state: "passed" | "failed" | "reused" | "skipped"; s: number; phase: "first" | "rest" | "reused" | "kept" }>;
  created_at: string;
  started_at: string | null;
  ended_at: string | null;
  /** The run this one runs again, and the one job of it run again alone (`job`); null for a run of its own. */
  rerun_of: string | null;
  job: string | null;
  /** How much of the code its tests ran, to one decimal, where its steps wrote coverage reports; absent where they wrote none. */
  coverage_percent?: number;
  /** By how much it was slower than its usual - the median of its repository's last 20 passed runs of its kind - where it took more than 1.5 times that, and 30 seconds more at least; null otherwise. */
  slow: CISlow | null;
  /** How many of its tests passed, failed, were skipped and were flaky - Go's, and those of the JUnit XML reports its steps wrote; `ci.runs.tests()` lists them. Null while it is going, and where it told of none. */
  tests: CITestCounts | null;
  /** Whether it ran sealed: a pull request's from a fork, with no secret and none of what the repository's other runs reach, its pull request's commit alone fetched. Never a `pull_request_target` run, which runs the repository's own code. */
  sealed: boolean;
  /** The pull requests merged on its commit before its checks ran, in their order, each with the head merged - null until it was fetched, where none was asked; empty for a run of its commit alone. A run with a stack is never said on GitHub or GitLab, sent to its webhook, told in alerts or shown on its badge. */
  stack: Array<{ pull: number; head: string | null }>;
  /** The git tree its stack ended at: the files its checks ran on. Null until then, and for a run with no stack. */
  tree: string | null;
  /** The pull request of its stack that did not merge cleanly, which ended it failed with none of its steps run; null for none. */
  clash: CIClash | null;
  /** Each time it was started again by itself, as the same run, after it could not start on Wheelmachine's side - its worker not woken, its copy of the worker not made, or its runner not started in it or never heard from before its first step: when, and why. Twice at most, a minute apart; never after a refusal of the account's own. Empty for none. */
  retried: CIRetry[];
  /** The GitHub workflow file it is a run of - its path and name - null for a run of the checks Wheelflow finds. A repository with workflow files runs its workflows alone: a run of each workflow an event starts, with a check of its own on GitHub for each leg. */
  workflow: { path: string; name: string } | null;
  /** The GitHub event it ran as - `push` (a tag's push too), `pull_request`, `pull_request_target`, `merge_group`, `schedule`, `release` or `workflow_run`; `workflow_dispatch` for one asked for with `inputs` - null for a run of the checks Wheelflow finds. Only a private repository's pull requests start a `pull_request_target` run, as GitHub blocks the event in a public repository by default. */
  event: string | null;
  /** The inputs a run asked for by hand was given, each typed as its input is; null for any other run. */
  inputs: Record<string, string | number | boolean> | null;
  /** Its title, as GitHub shows a workflow's run: its `run-name`, its expressions weighed with the `github` and `inputs` contexts - or, where that says nothing, the pull request's title, or the head commit's first line. */
  title: string | null;
  /** Its number among its workflow's runs in the repository, from 1, as GitHub's `run_number` - never from 1 again; and its attempt, from 1, a run of it again being the next. */
  number: number | null;
  attempt: number | null;
  /** Each of its legs, in their order: in a workflow's run read alone (`ci.runs.get()`). */
  jobs?: CIJob[];
  /** Each action its jobs use - and those its composite actions use - and each workflow of another repository they call (`uses` as its job says it: `acme/flows/.github/workflows/build.yml@v1`), with the commit it was pinned at - an action's as the run began, a workflow's as the run was made - so a tag moved while the run goes changes nothing it runs: in a workflow's run read alone (`ci.runs.get()`), where it uses any. A local action (`./path`) runs at the run's own commit, and a workflow of the repository's own at its caller's, and neither is among them. */
  actions?: Array<{ uses: string; sha: string }>;
}
/** A time a run was started again by itself: when (ISO 8601), and why. */
export interface CIRetry {
  at: string;
  words: string;
}
/** `waiting`: for the jobs it needs. `skipped`: a job it needs did not pass, or its `if` said not to. `not_run`: Wheelflow does not run it, as its words say, and its check on GitHub is neutral; the rest of the run runs. */
export type CIJobState = "queued" | "waiting" | "running" | "passed" | "failed" | "canceled" | "skipped" | "not_run";
/** A leg of a workflow's run: a job, or one combination of its matrix, with a check of its own on GitHub named as GitHub names it (`name`, such as `test (ubuntu-24.04, 20)`). A job whose legs are made as it begins is one leg until then, named as its file writes it, its words saying so, with a check only where its run waits for a person to start it: that leg is its first once they are made, the rest after the run's legs. */
export interface CIJob {
  id: string;
  /** Its job's key in the file's `jobs`; of a job of a workflow another calls, under the key of the job that calls it (`call/build`). */
  key: string;
  /** Its check's name; of a job of a workflow another calls, after the name of the job that calls it (`call / build`). */
  name: string;
  /** Its matrix's values; null for a job with no matrix, and for a job's one leg until its legs are made. */
  matrix: Record<string, unknown> | null;
  /** The jobs that end before it starts, by their keys: of a job of a workflow another calls, those of its own workflow, or else those the job that calls it needs. */
  needs: string[];
  /** Its `runs-on` labels. */
  runs_on: string[];
  state: CIJobState;
  /** Why it was not run, or skipped, or what stopped it - such as one that came to its job's concurrency group after it - or, queued, what it waits for there, or, where it failed, its first step that failed and what that said. */
  words: string | null;
  /** The attempt of its run it ran in: its run's own, or an earlier one's where it was kept as it ended there (`reused_from`). */
  attempt: number;
  /** The copy of the repository's worker it ran in, where its run keeps it: the first of its run's legs that failed keeps its copy as the run's `machine`, until that copy is deleted. */
  machine: string | null;
  machine_kept_until: string | null;
  started_at: string | null;
  ended_at: string | null;
  took_s: number | null;
  /** What its steps wrote to their summary. */
  summary: string | null;
  /** The leg of an earlier attempt of its run it was kept from, as it ended there, and not run again: in a run of it again that ran only some of its legs (`job` or `failed`). */
  reused_from: string | null;
  /** Each of its steps, as GitHub numbers and names a job's: empty until it ended, and for a job not run. `ci.runs.log(run, step, { job })` reads the end of each one's log that ran, passed or failed. */
  steps: CIJobStep[];
  /** Its failed steps, by their names in it: `ci.runs.log(run, step, { job })` reads the end of each one's log. */
  failures: Array<{ step: string; file: string | null; line: number | null; words: string; log: string | null }>;
  /** Its outputs, as the jobs that need it are given them. */
  outputs: Record<string, string>;
  /** How many errors, warnings and notices it said - ten of each a step and fifty in all at most, as GitHub keeps them - each on its check on GitHub, at the lines it names. */
  annotations: number;
}
/** A step of a leg, as GitHub numbers them from 1 (Set up job first) and names them (`Run make test`): how it went, how long it took in seconds, and where it failed, what it said - at its file and line, or its first error. */
export interface CIJobStep {
  number: number;
  name: string;
  state: "passed" | "failed" | "canceled" | "skipped";
  s: number;
  words: string | null;
}
/** `ci.runs.log()`'s: in a workflow's run, the job the step is in - a leg's id, its name as its check is named (`test (18)`), or its job's key where that job has one leg. */
export interface CIRunLogParams {
  job?: string;
}
/** A pull request of a run's stack that did not merge cleanly: the head tried, the files it clashes in (100 at most), and `with`, the pull request ahead of it that it clashes with - it merges cleanly without it - or null where it clashes with the branch itself. */
export interface CIClash {
  pull: number;
  head: string;
  files: string[];
  with: number | null;
}
/** A pull request to merge on a run's commit before its checks run: its number, and the commit of it to merge - its newest as the run begins where left out. */
export interface CIStackParam {
  pull: number;
  head?: string;
}
/** A branch's line in Wheelflow's own merge queue: its pull requests in their order - place 1 merges next - each tested as the branch will be once it merges, with those ahead of it merged on top. */
export interface CIQueue {
  object: "ci_queue";
  ci_repo: string;
  repo: string;
  branch: string;
  /** Whose queue it is: Wheelflow's own. */
  by: "wheelflow";
  /** Whether the repository's queue is on for this branch. */
  on: boolean;
  /** How many of its line are tested at once (`queue_depth`). */
  depth: number;
  /** How it merges its pull requests (`queue_method`). */
  method: CIQueueMethod;
  /** Whether its repository is paused: nothing is tested or merged, every place kept. */
  paused: boolean;
  /** How many of its line are tested now. */
  testing: number;
  /** How many of its line wait for their test. */
  waiting: number;
  /** The commit its tests are on: the branch's head as the queue last read it. */
  tip: string | null;
  /** What is said of the line as a whole, such as what holds it or why every test started again. */
  words: string | null;
  /** Its pull requests, in their order. */
  entries: CIQueueEntry[];
  /** How many it merged today, UTC. */
  merged_today: number;
  /** How long a pull request waited from added to merged: the median of the last week's, of 50 at most. */
  typical_wait_ms: number | null;
}
/** `fixing` while Wheelflow fixes its clashes with its branch (`fix_clashes`): it stands aside, its place kept, and is tested again once its fix pushed. */
export type CIQueueEntryState = "waiting" | "testing" | "fixing" | "passed" | "merging" | "merged" | "left";
/** Why a pull request left its line: its test failed (run once more first, unless `queue_retry_off`), it clashes with its branch, it was taken out, it was pushed to or made a draft, it was closed, GitHub refused to merge it, its test ran out of time, it was given another base, or its clash fix failed or was undone. */
export type CIQueueLeft = "failed" | "clash" | "removed" | "changed" | "closed" | "refused" | "timed_out" | "retargeted" | "fix_failed";
/** A pull request in a line of Wheelflow's own merge queue: its place, or why it left - kept 30 days. */
export interface CIQueueEntry {
  object: "ci_queue_entry";
  ci_repo: string;
  repo: string;
  pull: number;
  title: string;
  /** The pull request's page on GitHub. */
  url: string | null;
  /** The pull request's own branch. */
  pull_branch: string;
  /** Its head as it was added: a push to it takes it out. */
  head: string;
  /** The branch it merges into: its line's. */
  branch: string;
  /** Whether it comes from a fork: tested with the repository's secrets all the same. */
  fork: boolean;
  /** Its place in its line: 1 merges next. Null once it left. */
  place: number | null;
  state: CIQueueEntryState;
  /** Why it left: null while it is in line or merged. */
  why: CIQueueLeft | null;
  /** How it stands, in a sentence, such as "Testing on main with #11 and #12 ahead". */
  words: string;
  /** The pull requests merged before its own in its test, in their order. */
  ahead: number[];
  /** Its test's run, going or the last: a CI run whose `why` is `queue`. */
  run: string | null;
  /** The commit its test is on. */
  tested_on: string | null;
  /** The commit GitHub merged it as. */
  merged_as: string | null;
  /** The clash fix working on it, or the last that did (`ci.fixes.get`): null for none. */
  fix: string | null;
  /** Who added it. */
  added_by: CIQueueAdder;
  /** Whether it was put first. */
  jumped: boolean;
  added_at: string;
  /** When its first test started. */
  started_at: string | null;
  /** When it merged or left. */
  ended_at: string | null;
  /** In the answer to an add with `jump` alone: how many tests started again for it. */
  restarted?: number;
}
/** Who added a pull request to a line: the person, their key, and their agent - null where a person did. */
export interface CIQueueAdder {
  person: string | null;
  key: string | null;
  agent: string | null;
}
/** The line to read: a branch's, the first the queue is on for where none is given. */
export interface CIQueueGetParams {
  branch?: string;
}
/** How many runs ended - passed, failed, canceled, or in an error, each error by its cause - and how many times a run started again by itself after an error on Wheelmachine's side, by its cause. */
export interface CIDayCounts {
  runs: number;
  passed: number;
  failed: number;
  canceled: number;
  errors: number;
  /** The errors by cause - `worker`, `copy`, `runner`, `restart`, `account`, `change` or `other` - each there where it is not 0. */
  error_causes: Record<string, number>;
  started_again: number;
  started_again_causes: Record<string, number>;
  /** How many runs waited for their copies - their turn, or a host with room - and for how many seconds all told. */
  waited_for_copy: number;
  waited_for_copy_s: number;
}
/** One day's runs of a repository, UTC. */
export interface CIDay extends CIDayCounts {
  /** As `2026-12-10`. */
  day: string;
}
/** A repository's runs by day: the days' sums, and each day, the newest first - today's so far. */
export interface CIDays extends CIDayCounts {
  object: "ci_days";
  ci_repo: string;
  repo: string;
  /** The first day counted. */
  since: string;
  /** The last day counted: today, UTC. */
  until: string;
  days: CIDay[];
}
/** How many days of a repository's runs to read, today among them: 7 by default, 31 at most. */
export interface CIDaysParams {
  days?: number;
}
/** A pull request to add to its branch's line. */
export interface CIQueueAddParams {
  /** The pull request's number. */
  pull: number;
  /** `true` puts it first in its line: every test going starts again, and the answer's `restarted` says how many. */
  jump?: boolean;
}
/** A fix's state: the model at work in its copy; its checks running before its push; pushed; that push undone; or failed, saying why. */
export type CIFixState = "working" | "checking" | "pushed" | "undone" | "failed";
/**
 * Why a fix failed. Costing nothing, before the model is asked: the account keeps no Anthropic key, the pull request comes from a
 * fork, its branch is protected or a merge queue's, its clash or its merge touches a workflow file, the month's cap was reached, or
 * it merges cleanly - nothing to fix. Then: it reached its cap, its 40 answers or its 15 minutes; the model gave up; the checks
 * failed - or, for failing checks, a step that failed did not run again and pass; the clash or the fix is past what a fix takes on;
 * the pull request's branch moved, or it was closed, or it left the merge queue; Anthropic's API could not be reached or refused
 * the key; the service restarted; or anything else.
 */
export type CIFixWhy =
  | "no_key" | "fork" | "protected" | "workflow_files" | "month_cap" | "no_clash" | "over_cap" | "out_of_turns" | "timed_out"
  | "gave_up" | "checks_failed" | "too_wide" | "branch_moved" | "closed" | "left_queue" | "model_down" | "lost" | "error";
/**
 * A fix: a pull request's clashes with the branch it merges into - or, where the repository's `fix_failures` is `"pulls"`, its
 * failing checks - fixed by a model on the account's own Anthropic key in a copy of the repository's worker given no secret,
 * checked, and pushed to the pull request's own branch as one commit by Wheelflow - a merge, for a clash - or failed, saying why.
 * Where its `revert_breaks` is `"pulls"`, a push that broke the branch its worker follows is reverted the same way, asking no
 * model, in a pull request it opens (`kind` `"revert"`).
 */
export interface CIFix {
  object: "ci_fix";
  id: string;
  ci_repo: string;
  repo: string;
  /** The pull request's number: for a revert, the pull request it opened - 0 until it opened one. */
  pull: number;
  /** The pull request's page on GitHub: null for a revert until it opened one. */
  url: string | null;
  /** The pull request's own branch: the one the fix pushes to - for a revert, `wheelflow/revert-<commit>`, its own. */
  pull_branch: string;
  /** The branch it merges into: for a revert, the branch the commit it reverts broke. */
  branch: string;
  /** That branch's commit it was fixed against: for a revert, the branch's head it was reverted on. */
  target: string | null;
  /** What it fixes: the pull request's clashes with its branch, its failing checks (`fix_failures`), or a push that broke its branch, reverted in a pull request of its own (`revert_breaks`). */
  kind: CIFixKind;
  /** The CI run whose failed steps it fixes - for a revert, the run that failed at the commit it reverts; null for a clash. */
  failed_run: string | null;
  state: CIFixState;
  /** Why it failed: null but where it did. */
  why: CIFixWhy | null;
  /** What it says: what it chose, once it pushed; why, where it failed. */
  words: string;
  /** The files it changed. */
  files: CIFixFile[];
  /** The pull request's head as the fix began: for a revert, the commit it reverts. */
  head_before: string;
  /** The commit it pushed: for a clash, a merge by Wheelflow, its first parent `head_before`; for failing checks, a commit by Wheelflow on `head_before`; for a revert, a commit by Wheelflow on `target`. */
  head_after: string | null;
  /** The CI run of the checks it passed before its push. */
  run: string | null;
  /** The model that worked it: `""` for a revert, which asks none. */
  model: string;
  /** The model's tokens, on the account's Anthropic key. */
  tokens: CIFixTokens;
  /** What its tokens cost, in dollars: an estimate by Wheelmachine's table of the model's prices, the account's Anthropic bill the exact one. Wheelmachine bills none of it. */
  spend_usd: number;
  /** How many answers of the model it took. */
  turns: number;
  /** How long it took, once it ended. */
  took_ms: number;
  /** The merge queue's entry it fixes: null for one asked for. */
  queue_entry: string | null;
  started_by: CIFixStarter;
  created_at: string;
  ended_at: string | null;
  /** Until when it can be undone, once it pushed: a day after. Null for a revert, which is never undone: its pull request is closed. */
  undo_until: string | null;
}
/** A file a fix changed: how many clashes it had - 0 in a fix of failing checks - how many lines the fix changed in it, and what it chose there. */
export interface CIFixFile {
  path: string;
  clashes: number;
  lines: number;
  chose: string;
}
export interface CIFixTokens {
  input: number;
  output: number;
  cache_write: number;
  cache_read: number;
}
/** Who began a fix: a person, an agent, the merge queue or a run whose checks failed (`fix_failures`, `revert_breaks`) - and the person, their key and their agent. */
export interface CIFixStarter {
  by: "person" | "agent" | "queue" | "checks";
  person: string | null;
  key: string | null;
  agent: string | null;
}
/** What a fix ran and wrote, step by step - 3 MB at most, `cut` saying where it was cut. Never a key: none goes where it runs. */
export interface CIFixLog {
  object: "ci_fix_log";
  ci_fix: string;
  steps: CIFixStep[];
  cut: boolean;
}
/** A step of a fix: its copy made, the fetch, and the merge - or, for failing checks, the checkout of the pull request's head, and for a revert the revert itself - each of the model's answers and each tool it used, the checks of its fix, and its push or undo - for a revert, its push and the pull request it opened. */
export interface CIFixStep {
  at: string;
  kind: "copy" | "fetch" | "merge" | "checkout" | "revert" | "model" | "tool" | "verify" | "checks" | "push" | "pull" | "undo" | "cut";
  /** What it was, such as the command it ran or the file it wrote. */
  what: string;
  /** How its command ended, where it ran one. */
  code?: number;
  took_ms: number;
  /** The end of what it printed, 4 KB at most. */
  output?: string;
}
/** A pull request whose clashes with its branch to fix. */
export interface CIFixCreateParams {
  /** The repository's CI id (`ci_...`). */
  ci_repo: string;
  /** The pull request's number. */
  pull: number;
}
/** The fixes to list: of a repository, of its pull request, in a state - the newest first. */
export interface CIFixListParams {
  ci_repo?: string;
  /** With `ci_repo`. */
  pull?: number;
  state?: CIFixState;
  /** How many, 1 to 200: 50 at first. */
  limit?: number;
}
/**
 * A change not pushed, sent whole - as `wm ci run` sends the change in a checkout on a person's own computer - and run as a change
 * read in a machine is: on the commit it grew from, with no secret, its `why` `"machine"` and its `from_machine` null.
 */
export interface CIChangeParam {
  /** The full hash of the commit on the repository's host the change grew from. */
  base: string;
  /** Its branch; left out where none is checked out. */
  branch?: string;
  /** What the checkout holds beyond `base` - its commits not pushed and its files not committed, new ones too - as one patch, as `git diff --binary` writes it, in base64: 4 MB at most, before base64. */
  patch: string;
}
/** How many of a run's tests passed, failed, were skipped, and were flaky: failed, then passed run again in the same run. */
export interface CITestCounts {
  passed: number;
  failed: number;
  skipped: number;
  flaky: number;
}
export type CITestState = "passed" | "failed" | "skipped" | "flaky";
/** A test a run ran, with its result. */
export interface CITest {
  object: "ci_test";
  /** As its tool names it: a Go test's subtests as `TestName/case`. */
  name: string;
  /** Its Go package, or the file or class its report names it in. */
  suite: string;
  state: CITestState;
  /** How long it took, in milliseconds. */
  ms: number;
  /** The run's step it ran in, as `step_list` names it; null for a report's. */
  step: string | null;
  /** Of one that failed or was flaky: the file of the repository it failed in, the line, and what it said, its first words. */
  file: string | null;
  line: number | null;
  words: string | null;
}
/** `ci.runs.tests()`'s: only those of a state, only those whose names hold `q` (in any case), and how many come in each page (1 to 200). */
export interface CITestListParams {
  state?: CITestState;
  q?: string;
  limit?: number;
}
/** A file a run saved as it ended - one its repository's settings name in `[files] save` - by its name, its path in the repository, and its size in bytes. */
export interface CIFile {
  object: "ci_file";
  name: string;
  size: number;
}
/** `ci.runs.files()`'s: how many come in each page (1 to 200). */
export interface CIFileListParams {
  limit?: number;
}
/** A repository's GitHub workflow files, as Wheelflow reads them, in their paths' order: `commit` is the commit they were read at, empty where they were read at its branch's newest, and `words` what of them runs here, empty where they run as they say. */
export interface CIWorkflowList {
  object: "ci_workflows";
  ci_repo: string;
  commit: string;
  words: string;
  workflows: CIWorkflow[];
}
/** A workflow file: whether GitHub would run it - false where it has a problem, each at its line - the events that start it, the inputs a run of it asked for by hand takes, its jobs, and the secrets and vars it reads that its runs are not given. */
export interface CIWorkflow {
  /** Its path in the repository: `.github/workflows/ci.yml`. */
  path: string;
  /** Its name, or its path where it gives none, as GitHub shows it. */
  name: string;
  valid: boolean;
  problems: Array<{ line: number; words: string }>;
  triggers: CIWorkflowTrigger[];
  inputs: CIWorkflowInput[];
  jobs: CIWorkflowJob[];
  secrets_missing: string[];
  vars_missing: string[];
}
/** An event that starts a workflow: whether Wheelflow hears it - where not, so in words - its types, GitHub's own where the file gives none, and its filters, each null where it is not given. `pull_request_target` is heard, but in a public repository a pull request starts none: GitHub blocks the event there by default, and Wheelflow does not read a repository's own policy that may allow it. */
export interface CIWorkflowTrigger {
  event: string;
  heard: boolean;
  words: string;
  types: string[] | null;
  branches: string[] | null;
  branches_ignore: string[] | null;
  tags: string[] | null;
  tags_ignore: string[] | null;
  paths: string[] | null;
  paths_ignore: string[] | null;
}
/** An input a run of a workflow asked for by hand takes (`workflow_dispatch`); `options` are a choice's. */
export interface CIWorkflowInput {
  name: string;
  description: string;
  type: string;
  required: boolean;
  default: string;
  options: string[] | null;
}
/** A job of a workflow: the jobs it needs, the labels it runs on, how many legs its matrix makes - null where they are made as it begins, an expression giving its matrix, its name or its runs-on - whether any of them runs here, why not where one does not, and each leg's check. */
export interface CIWorkflowJob {
  key: string;
  name: string;
  needs: string[];
  runs_on: string[];
  legs: number | null;
  runs_here: boolean;
  words: string;
  checks: CIWorkflowCheck[] | null;
}
/** A leg's check: its name as GitHub gives it (`test (ubuntu-24.04, 20)`), and whether it runs here, or why not. */
export interface CIWorkflowCheck {
  name: string;
  runs_here: boolean;
  words: string;
}
/** `ci.workflows.list()`'s: the commit to read them at, by its full hash; the worker's when left out. */
export interface CIWorkflowListParams {
  commit?: string;
}
/**
 * What a run waits for as it waits to start: `worker`, its worker made ready; `turn`, its turn among its repository's runs
 * waiting for their copies; `copy`, a host with room for its copy - asked for again 5 s later, then twice as long each time up to
 * 30 s, or as long as its host asks, a minute at most, for 2 hours at most; `again`, to start again after it could not start;
 * `person`, its state `waiting`: a pull request from a fork, waiting for a person who may write to the repository to start it.
 */
export interface CIWaiting {
  for: "worker" | "turn" | "copy" | "again" | "person";
  since: string;
  /** Why, in words: "No host could take it just then." Null where it says no more. */
  why: string | null;
  /** How many times its copy was asked for so far - or, waiting to start again, how many times it started again. */
  tries: number;
  /** When its copy is asked for next, or it starts again; null otherwise. */
  next_try_at: string | null;
  /** How many runs of its repository are ahead of it, waiting for their copies. */
  ahead: number;
  /** The latest it waits: past it, one waiting for its worker, its turn or its copy ends with why, one waiting to start again starts, and one waiting for a person is canceled. */
  until: string;
}
/** By how much a run was slower than its usual, in milliseconds, and the step that grew the most against its own usual: `step` and `step_more_ms` null where its steps are not timed. */
export interface CISlow {
  usual_ms: number;
  /** What it took, its waits to start left out - as its usual's runs are. */
  took_ms: number;
  step: string | null;
  step_more_ms: number | null;
}
/** A step that failed in a run: where, as its output says it, and the words around that. */
export type CIFailure = CIRun["failures"][number];
/** How a checkout kept checking stands, as the answer of a command run in its machine says it (`checks`): the newest run of its change, and its first failures, 3 at most. */
export interface CICheck {
  ci_run: string;
  ci_repo: string;
  state: CIRunState;
  words: string | null;
  failures: CIFailure[];
}
/** `ci.run()`'s: what to check, and how long to wait for the end. */
export interface CIRunParams {
  /** The repository: its CI id (`ci_...`) or its path, such as `owner/name`. */
  repo: string;
  /**
   * A folder of its checkout, `"."` the one this program runs in: the changes there are checked - its commits not pushed and its
   * files not committed, on the commit they grew from - taken from where this runs, in a computer of the account's in the cloud
   * or a sandbox (`WHEELMACHINE_MACHINE_ID` says which). With `machine`, where the checkout is there (`home/...` or `work/...`).
   */
  path?: string;
  /** Takes the changes from another place than where this runs: its id. */
  machine?: string;
  /** A commit to check instead, or a branch's newest; with none of these, the followed branch's newest. */
  commit?: string;
  branch?: string;
  /** Pull requests merged on that commit first, one after another in their order - as the branch will be once each merges - not with `path`: the last is the one tested, behind those before it. */
  stack?: CIStackParam[];
  only_reached?: boolean;
  /** One of its GitHub workflow files to run alone - its path, its file's name (`ci.yml`) or its name - at that commit, every job of it, as a push of the commit runs it: not with `path`, `machine`, `stack` or `only_reached`. */
  workflow?: string;
  /** With `workflow`: run it by hand, as GitHub's Run workflow does (`workflow_dispatch`), given these inputs by their names - each one not given its default; `{}` for all their defaults. */
  inputs?: Record<string, string | number | boolean>;
  /** The whole wait, in seconds (3600, the most): a run still going then is answered as it stands. */
  timeout_s?: number;
  /** Answer at the run's end (`"end"`, as at first), or at its first failed step too, while its other steps still run (`"failure"`): a failure said early fails no step, and is not answered. */
  until?: "end" | "failure";
}
/** A run as `ci.run()` answers it, once it ended: a run, with `failure`, its first failure - a failed step's before one said early - or null, beside its `failures`. */
export type CIRunResult = CIRun & { failure: CIFailure | null };
export interface CIRunListParams { ci_repo?: string; limit?: number }
export interface CIRunStartParams {
  ci_repo: string;
  commit?: string;
  branch?: string;
  base?: string;
  /** Where a checkout of the repository holds the change, by its id: not with commit or branch. */
  machine?: string;
  folder?: string;
  only_reached?: boolean;
  /** With `machine` or `folder` alone: keep checking the checkout. Each time the commands run and the files written there settle with a change not checked yet, a run of only the steps it reaches starts by itself, the run before it canceled where it still goes, and each command's answer there says how the newest run stands, as `checks`. Ends with a run of the checkout without it, with the machine deleted or its sandbox ended, and a day after its last run. */
  keep_checking?: boolean;
  /** One job alone, by a step's name, run again at `commit` (which it needs): every other job kept as it ended in that commit's newest run that passed or failed. */
  job?: string;
  /** Pull requests merged on the commit first, one after another in their order - as the branch will be once each merges - 20 at most, not with `machine`, `folder` or `job`: the last is the one tested, behind those before it. One that does not merge cleanly ends the run failed at once, as its `clash` says. */
  stack?: CIStackParam[];
  /** One of its GitHub workflow files run alone - its path, its file's name (`ci.yml`) or its name - every job of it, as a push of the commit runs it, each leg a check of its own on GitHub: the run is answered with its `jobs`. For a repository on GitHub, where Wheelflow runs workflow files; not with `machine`, `folder`, `change`, `job`, `stack` or `only_reached`. */
  workflow?: string;
  /** With `workflow`: run it by hand, as GitHub's Run workflow does - as the `workflow_dispatch` event, which its `on` must name - given these inputs by their names, `{}` for their defaults. Each is one the file declares (`ci.workflows.list`): a `boolean` true or false, a `number` a number, a `choice` one of its options, any other a string; one not given is given its default, and one required with no default must be given. */
  inputs?: Record<string, string | number | boolean>;
  /** A change not pushed, sent whole, alone: with none of `commit`, `branch`, `base`, `machine`, `folder`, `job`, `stack` or `workflow`. */
  change?: CIChangeParam;
}
export interface CIRunRerunParams {
  /** One job alone, by a step's name as `step_list` says it: run again whatever it passed with, every other job kept as it ended. In a run of a GitHub workflow, one of its legs - its id, its name, or its job's key, each of whose legs runs - with the legs that need it, every other kept as it ended. */
  job?: string;
  /** In a run of a GitHub workflow: each leg that failed or was canceled, with the legs that need them, every other kept as it ended. Not with `job`. */
  failed?: boolean;
}
export interface CIRunWaitParams {
  /** The longest one call waits, seconds (60, at most 120). */
  timeout_s?: number;
  /** How many steps had passed or failed when you last saw it. */
  since?: number;
  state?: string;
  /** How many failures it had said when you last saw it: a failure said early ends no step. */
  failures?: number;
  /** Answer at the run's end (`"end"`, as at first), or at its first failed step too - said the moment the step fails, while its other steps still run - (`"failure"`): a failure said early fails no step, and is not answered. */
  until?: "end" | "failure";
}

export type CDReleaseState = "waiting" | "denied" | "making" | "live" | "kept" | "failed" | "gone";
export interface CDRelease {
  object: "cd_release";
  id: string;
  environment: string;
  environment_name: string;
  ci_repo: string;
  repo: string;
  commit: string | null;
  from: string;
  state: CDReleaseState;
  words: string | null;
  machine: string | null;
  port: number | null;
  start: string | null;
  by: { person: unknown; agent: string | null };
  why: string | null;
  waits_until: string | null;
  answered_by: unknown;
  answered_at: string | null;
  copy_s: number | null;
  ready_s: number | null;
  made_at: string;
  live_at: string | null;
  ended_at: string | null;
}
export interface CDEnvironment {
  object: "cd_environment";
  id: string;
  ci_repo: string;
  repo: string;
  name: string;
  url: string;
  approval: boolean;
  wait_s: number;
  public: boolean;
  always_on: boolean;
  live: CDRelease | null;
  kept: CDRelease[];
  waiting: CDRelease[];
  created_at: string;
}
export interface CDPreview {
  object: "cd_preview";
  id: string;
  ci_repo: string;
  repo: string;
  pull_request: number;
  branch: string | null;
  commit: string | null;
  state: "making" | "live" | "failed" | "none" | "off" | "gone";
  words: string | null;
  machine: string | null;
  port: number | null;
  url: string | null;
  start: string | null;
  copy_s: number | null;
  ready_s: number | null;
  created_at: string;
  live_at: string | null;
  ended_at: string | null;
}
export interface CDReleaseListParams { ci_repo?: string; environment?: string; state?: CDReleaseState; limit?: number }
export interface CDPreviewListParams { ci_repo?: string; pull_request?: number }
export interface CDPromoteParams {
  commit?: string;
  branch?: string;
  preview?: string;
  from?: string;
  why?: string;
  ask?: boolean;
}

export type CodeRunState = "running" | "done" | "failed" | "stopped" | "timed_out";
export interface CodeRunParams {
  /** The body of an async function that is given `wm`; what it returns comes back as `result`. */
  code: string;
  /** Seconds the program may run (300, at most 3600). */
  timeout_s?: number;
  /** Seconds this call waits for it to end (120, at most 600). */
  wait_s?: number;
}
export interface CodeCalls {
  total: number;
  by_route: Record<string, number>;
  failed: Array<{ route: string; status: number; body: string }>;
  slowest: Array<{ route: string; ms: number }>;
  /** Where the time went, in milliseconds: turn, runner, put, start, run, collect; and whether a runner was made. */
  timing_ms?: Record<string, number | boolean>;
}
export interface CodeRun {
  object: "code_run";
  id: string;
  state: CodeRunState;
  result: unknown;
  logs: string;
  error: { message: string; line: number | null; limit?: string } | null;
  calls: CodeCalls;
  duration_ms: number;
  created_at?: string;
}
export interface CodeSearchHit { name: string; kind: "function" | "type"; declaration: string; doc: string }
export interface CodeSearchResult { object: "code_search"; q: string; text: string; hits?: CodeSearchHit[] }
