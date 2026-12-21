/**
 * The API's objects, written by hand from its OpenAPI contract. Field names are the API's own (snake_case), so the
 * API's reference reads one to one; times are ISO 8601 strings in UTC, such as `2026-10-23T07:00:00Z`.
 */

import type { CICheck } from "./types_work.js";

/**
 * `starting` being made ready; `running`; `paused` memory kept, nothing running; `stopped` files kept, memory not;
 * `archived` files in storage; `recovering` a fault on our side stopped it, and it is being brought back; `deleted`; `failed` it
 * never came up, and `failure` says why - nothing is charged for it, and it is gone as a deleted machine is.
 */
export type MachineState = "starting" | "running" | "paused" | "stopped" | "archived" | "recovering" | "deleted" | "failed";

/** What a key may do. `cloud:*` holds all of the others. */
export type Scope =
  | "cloud:*"
  | "cloud:machines:read"
  | "cloud:machines:write"
  | "cloud:machines:exec"
  | "cloud:deployments:read"
  | "cloud:deployments:write"
  | "cloud:deployments:exec"
  | "cloud:sandboxes"
  | "cloud:sandboxes:apply"
  | "cloud:projects:write"
  | "cloud:keys:write"
  | "cloud:secrets:write"
  | "cloud:folders:read"
  | "cloud:folders:write";

export type KeyState = "active" | "revoked" | "expired";

/**
 * A person's role in an organisation: `owner` may do everything; `admin` everything but change owners; `billing` sees
 * what machines cost and the people, no machine, and changes nothing but a person's limit for the month; `member` makes
 * and uses machines in their teams - those they hold, and in a team they lead those its members hold. In a person's own
 * account they are its `owner`.
 */
export type Role = "owner" | "admin" | "billing" | "member";

/**
 * A team manager's level: `approver` sees the team's members' machines, watches their screens and decides the team's
 * hand-offs; `manager` also starts, stops, pauses and deletes those machines and puts people in the team; `full` also
 * decides its forks, sets its rules and makes approvers. None uses or forks a member's machine.
 */
export type Level = "approver" | "manager" | "full";

/**
 * How a team's machines are handed off: `free`; `ask`, with a manager's OK; `off`, not at all. Forks are `ask` or `off`
 * alone (`TeamRules.forks`).
 */
export type RuleWay = "free" | "ask" | "off";

/** An error's stable code. */
export type ErrorCode =
  | "invalid_request"
  | "unauthorized"
  | "key_revoked"
  | "key_expired"
  | "forbidden"
  | "not_found"
  | "conflict"
  | "project_not_empty"
  | "payment_required"
  | "rate_limited"
  | "limit_reached"
  | "unavailable"
  | "timeout"
  | "too_large"
  | "not_open"
  | "no_apps"
  | "internal"
  | "login_denied"
  | "login_expired"
  /** A risky step needs a code we e-mail the person, sent with `X-Confirm-Code`; or the one sent is not right. */
  | "confirm_required"
  | "confirm_wrong";

/** An error as the API gives it: `application/problem+json` (RFC 9457). */
export interface Problem {
  /** A link to the page that explains this `code`. */
  type: string;
  title: string;
  status: number;
  detail?: string;
  code: ErrorCode;
  request_id?: string;
  retry_after_s?: number;
  /** A command known never to have reached its machine, so that it is safe to send again. */
  not_run?: boolean;
  /** The limit that stopped the call, where one did. */
  limit?: LimitHit;
  /** What the code a risky step needs must be for, where it needs one (`confirm_required`, `confirm_wrong`). */
  confirm?: ConfirmAsk;
  /** SQL that writes, in a database: the id it is kept under for an hour - `databases.sql.outcome` says how it ended. */
  write_id?: string;
  /** SQL that writes, cut in the middle: whether the transaction it was in committed all the same (true: what it wrote is kept, never run it again; false: nothing of it is kept); left out where the database could not tell. */
  committed?: boolean;
}

/**
 * The limit that stopped a call: Wheelmachine's for the account, the account's own, a team's budget or a person's own;
 * of what, at what and how much is used (null when you are not shown them), when a limit for the month lifts, and who
 * can raise it.
 */
export interface LimitHit {
  scope: "wheelmachine" | "account" | "team" | "person";
  /** What was spent this month - `month_usd` in an account counted in dollars, `month` in one counted in pounds or euros. */
  measure: "month_usd" | "month" | "machines" | "vcpus" | "folders_bytes" | "file_bytes" | "folder_entries";
  /** The currency of a limit for the month's amounts: the account's. */
  currency?: Currency;
  limit: number | null;
  used: number | null;
  resets_at: string | null;
  raised_by: string[];
}

/**
 * The currency an account is counted in: its credit, its history, its limits and every price it is shown. Pounds
 * sterling for an account made in the United Kingdom, euros for one made in the euro area, US dollars for every other.
 * Every amount is said in it; each `*_usd` field beside one is the same amount in US dollars at Wheelmachine's rate,
 * kept for clients from before and deprecated.
 */
export type Currency = "USD" | "GBP" | "EUR";

/** Why a machine is paused, while a limit holds it so. */
export interface PauseReason {
  why: string;
  limit: LimitHit;
}

/** The account a call acts in: a person's own, or an organisation's. */
export interface Account {
  id: string;
  /** `person` for a person's own account; `org` for an organisation's. */
  kind?: "person" | "org";
  /** An organisation's name, or the person's in their own account. */
  name?: string;
}

/** A person, by their own account's id. Their e-mail address is said with the dashboard's sign-in only, never to a key. */
export interface Person {
  id: string;
  name: string;
  /** Their @handle, without its @: theirs alone; empty for a person not yet given one. */
  handle: string;
  email: string | null;
  github_login: string | null;
}

/** Whose a machine of an organisation is: the person who holds it, by their own account's id and their name. */
export interface HeldBy {
  id: string;
  name: string;
  /** Their @handle, without its @: theirs alone; empty for a person not yet given one. */
  handle: string;
  /** Their role there; null once they are no longer in it. */
  role: Role | null;
  /** Their level when they manage the machine's team; null otherwise. */
  level: Level | null;
}

/** A person, by their own account's id and their name alone. */
export interface PersonName {
  id: string;
  /** As they signed in with it; empty when they gave none. */
  name: string;
  /** Their @handle, without its @: theirs alone; empty for a person not yet given one. */
  handle: string;
}

/** A person's own limits in an organisation, beside the organisation's own: null is no limit of their own. */
export interface PersonLimits {
  /** The machines they may hold. */
  max_machines: number | null;
  /** The CPUs their machines may run at once. */
  max_vcpus: number | null;
  /** The organisation's currency, which `month_cap` is in. */
  currency: Currency;
  /** What their machines may come to in a month, in the organisation's currency. */
  month_cap: number | null;
  /** @deprecated The same amount in US dollars at Wheelmachine's rate; read `month_cap`. */
  month_cap_usd: number | null;
}

export interface Standing {
  /** False when the credit has run out, the month's limit is reached, or the account is on hold. */
  can_spend: boolean;
  /** The account's currency, which `balance` and `credit` are in. */
  currency: Currency;
  /** What is left to spend this month under the account's limit; null for an account with no monthly limit. */
  balance?: number | null;
  /** The account's credit left; null for an organisation's member, who does not read it. */
  credit?: number | null;
  /** @deprecated The same amount in US dollars at Wheelmachine's rate; read `balance`. */
  balance_usd?: number | null;
  /** @deprecated The same amount in US dollars at Wheelmachine's rate; read `credit`. */
  credit_usd?: number | null;
  /** Why it cannot spend, in words a person reads. */
  reason?: string;
}

/** An API key, never its secret. */
export interface Key {
  id: string;
  object: "key";
  name: string;
  scopes: Scope[];
  /** The projects it is limited to; empty for every project of the account. */
  projects: string[];
  /** Its first and last characters, to recognise it by. */
  shown: string;
  state: KeyState;
  rate_per_minute?: number | null;
  created_at: string;
  expires_at?: string | null;
  last_used_at?: string | null;
  /** In an organisation, the person who made it, by their own account's id; null in a person's own account. */
  made_by?: string | null;
}

/** A key just made, with its secret: shown in this answer only. */
export interface KeyCreated extends Key {
  secret: string;
}

/**
 * The account and key a call is made with: the account it acts in, the person behind it - the one who made the key -
 * and their role there; in an organisation, their teams and their own limits there too.
 */
export interface Me {
  object: "me";
  account: Account;
  person?: Person;
  /** Their role in the account; `owner` in their own. */
  role?: Role;
  /**
   * In an organisation, for a member, the projects of their teams - empty for one in no team yet; null for any other
   * role, and in a person's own account.
   */
  teams?: string[] | null;
  /** In an organisation, the person's own limits there; null in their own account. */
  limits?: PersonLimits | null;
  /** What the call holds. */
  scopes?: Scope[];
  key: Key;
  standing: Standing;
  /** In an organisation, their level in each team they manage, by its project; empty otherwise. */
  levels?: Record<string, Level>;
  /** The account's plan in short, once plans are open; absent until then, and null for an account with no plan. */
  plan?: PlanBrief | null;
}

/** An organisation as one of its people sees it. */
export interface Org {
  id: string;
  object: "org";
  name: string;
  /** Your role in it. */
  role: Role;
  /** You are its primary owner, the owner who transfers it. */
  primary_owner: boolean;
  created_at: string;
  /** How many people are in it. */
  people: number;
}

/** A line of the account's audit: what was done, to which thing, by whom, from where. */
export interface AuditEvent {
  id: string;
  object: "audit_event";
  at: string;
  /** Such as `machine.create`, `member.role` or `machine.terminal.open`. */
  action: string;
  /** What it was done to: a machine, a key, a person. */
  target: string;
  /**
   * Who did it, by their id and name; null for what Wheelmachine did by itself, and for Wheelmachine's staff.
   */
  person: { id: string; name: string } | null;
  /**
   * The key (`key_...`) or the sign-in (`ses_...`) it was done with; `system` for what Wheelmachine did by itself, `wheelmachine`
   * for Wheelmachine's staff.
   */
  by: string;
  /** Where it came from. */
  address: string;
  request_id: string;
  detail: Record<string, string>;
}

/** What a notice is about: its kind of thing (`deployment`, for the kinds there are now) and its id. */
export interface NoticeAbout {
  object: string;
  id: string;
}

/** Where to see to what a notice says, on the dashboard: its label and its address. */
export interface NoticeLink {
  label: string;
  url: string;
}

/**
 * One of the notices for your account: what it is about, and what to do.
 */
export interface Notice {
  object: "notice";
  id: string;
  /** What kind of notice it is; more kinds may come. */
  kind: string;
  about: NoticeAbout;
  /** A few words. */
  title: string;
  /** What happens, when, and what to do. */
  text: string;
  /** Where to do it, on the dashboard. */
  link: NoticeLink;
  /** When what it is about happens. */
  at: string;
  /** When it was told. */
  told_at: string;
  /** When you first marked it read; null while it is unread. */
  read_at: string | null;
}

export interface Project {
  id: string;
  object: "project";
  name: string;
  created_at: string;
}

export interface Size {
  cpus: number;
  memory_gb: number;
  disk_gb?: number;
}

export interface Location {
  city?: string;
  /** ISO 3166-1 alpha-2. */
  country?: string;
}

/** What a machine may reach on the internet. */
export interface NetworkPolicy {
  /**
   * `"open"` (the whole internet), `"closed"` (no internet in or out and no name lookups: a public port answers only as
   * a private one), or `"allowed"` (only `allow`). Whatever it is, your team's repositories and folders still work
   * where given.
   */
  internet: "open" | "closed" | "allowed";
  /**
   * For `"allowed"`: domain names (exact, or a leading `*.` for every name under it) for HTTP and HTTPS, and IPv4/IPv6
   * ranges (CIDRs) for other ports. Empty for `"open"` and `"closed"`.
   */
  allow: string[];
}

export interface Machine {
  id: string;
  object: "machine";
  name: string;
  project: string;
  /** In an organisation, the person who made it, by their own account's id; null in a person's own account. */
  made_by?: string | null;
  /** In an organisation, whose it is: the person who holds it, with their role there; null in a person's own account. */
  held_by?: HeldBy | null;
  /**
   * What you may do with it: `full` - you hold it and use it all - or `watch`: in an organisation, its owners and admins
   * and its team's managers see a member's machine and watch its screen, and never use it.
   */
  access?: "full" | "watch";
  state: MachineState;
  size?: Size | null;
  /** Where it runs now. */
  location?: Location | null;
  /** Its CPU as a multiple, 1, 2, 4, 8 or 16; null where its size is not known. */
  cpus?: number | null;
  /** Its size's memory: Ultra's 2 GB for each CPU; null where its size is not known. */
  memory_gb?: number | null;
  /** Its size by its ID in `client.sizes()`, such as `ultra-2x-4gb` or `standard-8x-2gb`; null where its size is not known. */
  size_id?: string | null;
  /** Its size's kind, `ultra` or `standard`; null where its size is not known. */
  kind?: "ultra" | "standard" | null;
  /** True: it pauses by itself once it is idle (nothing reached it for `idle_after_s`, its programs quiet as long). */
  sleep_when_idle: boolean;
  /** How long it must be idle before it pauses by itself; null when it never does. */
  idle_after_s?: number | null;
  /** True: its commands and terminals run as root unless one asks for its user; false: as its user unless one asks for root. */
  root?: boolean;
  labels: Record<string, string>;
  /** The names of the account's secrets its commands get as environment variables; never their values. */
  secrets?: string[];
  /**
   * The names of the account's AI keys - its secrets on every machine - that reach it: its commands get each as a
   * placeholder, and the key is added on the way out, only to the key's hosts.
   */
  ai_keys?: string[];
  /** What it may reach on the internet. */
  network: NetworkPolicy;
  /** Its files in storage are encrypted. */
  files_sealed: boolean;
  /** All the time it has run, which is what is charged. */
  running_seconds?: number;
  disk_bytes?: number;
  /** CPUs it used, about a minute's average, when running. */
  cpu_cores?: number;
  memory_bytes?: number;
  created_at: string;
  last_used_at?: string | null;
  /** How long making it ready took, when this answer made it ready (create, start, fork). */
  ready_ms?: number;
  /** Why it never came up, in plain words, when its `state` is `failed`. */
  failure?: string;
  /** Why it is paused, while a limit holds it so: the limit's words as you are told them, and the limit. */
  pause_reason?: PauseReason | null;
  /** It is being handed off, or cleared for the person it was forked for: every way into it is refused meanwhile. */
  clearing?: boolean;
  /** Where it came from, when another person's machine was its start: a fork of theirs, or handed off by them. */
  origin?: Origin | null;
  /**
   * In an organisation, who handed it off to the person who holds it: they watch it, and take it back whenever they choose
   * (`machines.takeBack`); its holder gives it back to them (`machines.giveBack`). Null when nobody did.
   */
  given_by?: PersonName | null;
}

/** Where a machine came from, when another person's machine was its start. */
export interface Origin {
  /** `fork`: a fork of another person's machine; `hand_off`: handed off by them. */
  kind: "fork" | "hand_off";
  /** The person whose machine it was. */
  from: PersonName;
  /** The name the machine it came from had then. */
  machine_name: string;
  at: string;
}

/**
 * A request's state: `waiting` on someone's OK (`waiting_on` says whose); `approved` and being carried out; `done`;
 * `failed` (`failure` says why); `declined`; `expired` after a day; `taken_back` by the one who asked.
 */
export type RequestState = "waiting" | "approved" | "done" | "failed" | "declined" | "expired" | "taken_back";

/**
 * What an agent may do on Deploy by itself under a rule of its account: `alone`, done as any call is; `ask`, held as a
 * request a person approves or declines, signed in; `never`, refused.
 */
export type DeployRuleWay = "alone" | "ask" | "never";

/**
 * What agents may do on Deploy by themselves in the account, rule by rule: those set, else the defaults. A person sets
 * them signed in to the dashboard. An agent's call is one made through the hosted MCP server (api.wheelmachine.ai/mcp),
 * signed in or with a key given to it: a key used as wm, wm-mcp and the libraries use one acts as its person, and meets none.
 */
export interface DeployRules {
  object: "deploy_rules";
  rules: {
    /** Anything done to a preview. */
    preview: DeployRuleWay;
    /** A service's changes, a redeploy, its files, its webhook's token, its domains and its TCP ports. */
    prod: DeployRuleWay;
    /** A roll back. */
    rollback: DeployRuleWay;
    /** Setting how a service scales: its fewest and most instances, and its budget for those added when it is busy. */
    scale: DeployRuleWay;
    /** Raising a limit: a service's budget for scaling, or its fewest instances. */
    limit: DeployRuleWay;
    /** A new service, project or copy of an environment, or a service's removal waiting for Deploy. */
    services: DeployRuleWay;
    /** Deleting for good: a service, its disk, an environment with its services, or a project whole. */
    delete: DeployRuleWay;
    /** Opening a terminal inside a service: `alone` or `never`, as it opens as it is asked for. */
    terminal: DeployRuleWay;
  };
}

/** An agent's call held under its account's rules: its method, its path and what it sent (any JSON, or null). */
export interface RequestCall {
  method: string;
  path: string;
  body: unknown;
  /** The API's status once it was made; null before. */
  status: number | null;
}

/** The agent whose call waits, as its person was shown it. */
export interface RequestAgent {
  name: string;
  kind: string;
  logo: string | null;
}

/**
 * A request, in an organisation, to fork a machine for someone or to hand it off to them: given by its holder (or one
 * above them), or asked for by the person who would get it - or a machine handed off, back with its giver, or a member's
 * fork of a machine they hold (`machines.fork`), made once it is approved.
 */
export interface MachineRequest {
  id: string;
  object: "request";
  /**
   * `repo` for a repository asked for a team; `deploy` for an agent's call held under its account's rules; `database` for an
   * agent's step of a database's its person decides; `runner` for a runner asked for a CI repository (`ci.runners.ask`).
   */
  kind: "fork" | "hand_off" | "repo" | "deploy" | "database" | "runner";
  /**
   * `give`: by the machine's holder or one above them - and a member's fork of their own machine, its `holder` and
   * `receiver` both them; `ask`: by the one who would get it; `back`: a machine handed off, back with the one who handed
   * it off - taken back by them (`asked_by` is the `receiver`), or given back by its holder; `agent`: an agent's call held
   * under its account's rules; `team`: a repository asked for a team, its `from_team` (its `holder` and `receiver` both the
   * person who asked); `runner`: a runner asked for, its `holder` and `receiver` both the person who asked.
   */
  way: "give" | "ask" | "back" | "agent" | "team" | "runner";
  /** The machine, by its name when it was picked and by its id to those who reach it; null while an ask waits for its holder's pick. */
  machine: { id: string | null; name: string } | null;
  holder: PersonName;
  /** Who gets the machine, or the fork. */
  receiver: PersonName;
  asked_by: PersonName;
  /** The machine's team, by its project. */
  from_team: string | null;
  /** The team it goes into, when it is another. */
  to_team: string | null;
  why: string;
  state: RequestState;
  /**
   * Whose OK it waits on - the person who made the key (`asker`, by name: one given or asked with a key, as every call of this library
   * is, which they approve signed in to the dashboard), its holder's (by name), a manager's (for a fork, a full
   * manager's, an owner's or an admin's) or an admin's - or, for an agent's call held under its account's rules, a person
   * who could make it themselves (`person`); null once it waits no more.
   */
  waiting_on: { who: "asker" | "holder" | "manager" | "admin" | "person"; name: string | null } | null;
  decided_by: PersonName | null;
  decision_why: string;
  /** The fork, by its id, once it is made; for a repository, the team's grant of it, once it is given. */
  result: string | null;
  /**
   * A fork from one of the machine's backups: that backup's id; null for a fork of the machine as it is, and for a
   * hand-off.
   */
  backup: string | null;
  /** A fork from a backup asked at another size: its CPUs; null for the machine's own size. */
  cpus: number | null;
  /** Why it could not be carried out. */
  failure: string | null;
  /** The machine started again on the way, its programs ended. */
  restarted: boolean;
  /** Wheelmachine keys found in it as it was cleared, and revoked. */
  keys_revoked: number;
  created_at: string;
  expires_at: string;
  done_at: string | null;
  /**
   * An agent's call held under its account's rules (kind `deploy`): the rule it waits under, such as `prod`; null for every
   * other kind, as are the fields after it.
   */
  rule?: string | null;
  /** What the call does, in plain words, such as `Redeploy shop`. */
  what?: string | null;
  /** The call as the agent made it, and the API's status once it was made. */
  call?: RequestCall | null;
  /** The agent, as its person was shown it when they connected it. */
  agent?: RequestAgent | null;
  /** The deployment it is done to; null for one not made yet. */
  deployment?: string | null;
  deploy_project?: string | null;
  /** An agent's step of a database's (kind `database`): the database. */
  database?: string | null;
  /** An agent's step of a database's: done by its rule alone, asking nobody. */
  alone?: boolean;
  /**
   * An agent's step of a database's, once done: the call that puts it back as it was just before it, which a person makes signed
   * in, and when they did; null for every other request, and for a step nothing puts back.
   */
  undo?: { method: string; path: string; body: unknown; words: string; undone_at: string | null; undone_by: string | null } | null;
  /**
   * A repository asked for a team (kind `repo`): its path on its host, such as `acme/api`; null for every other kind, as are
   * the fields after it.
   */
  repo?: string | null;
  /** The access asked: `read`, or `write` to push to it too. */
  access?: "read" | "write" | null;
  /** The connection it named; null where it named none, and the one that reaches it is found as it is approved. */
  connection?: string | null;
  /**
   * A runner asked for a CI repository (kind `runner`): the repository by its CI id - its path is `repo` - null for every
   * other kind, as are the fields after it. `result` is the runner, once it is made.
   */
  ci_repo?: string | null;
  /** The runner's name. */
  runner_name?: string | null;
  /** Whether the computer that is to do the work has claimed it, with its code. */
  claimed?: boolean | null;
  /**
   * The computer its claim is paired with - the first to claim it - by the name it gave, `a computer` where it gave none; null
   * until a computer claims it. Approve it only when that is a computer of yours.
   */
  computer?: string | null;
  /** In the ask's own answer alone, never again: its claim (`ci.runners.ask`). */
  claim?: RunnerClaim;
}

/**
 * The claim of a runner asked for, in the ask's answer alone: the code the computer that is to do the work claims the runner's
 * token with - keep it as a secret until it is used - the one command that does it there, and when the ask runs out unless a
 * person approves it.
 */
export interface RunnerClaim {
  /** `wmcc_...`. */
  code: string;
  /** `WM_CI_RUNNER_CLAIM=wmcc_... wm ci runner`: run once on that computer, the code in its environment and never on its command line, it waits for the approval, keeps the runner's token in a file only its user can read, and links. */
  command: string;
  expires_at: string;
}

/**
 * A team's rules, in an organisation: those set, else the defaults - hand-offs and forks `ask`, open internet on, no
 * budget.
 */
export interface TeamRules {
  object: "team_rules";
  project: string;
  /** Whether its machines are handed off freely, with a manager's OK, or not at all. */
  hand_offs: RuleWay;
  /**
   * Whether its members fork its machines - every fork, of their own machine or for another person, waiting for the OK
   * of a full manager of the team, an owner or an admin (`ask`) - or not at all (`off`). Never `free`.
   */
  forks: "ask" | "off";
  /** Whether its machines may have open internet; one open already stays open until changed. */
  open_internet: boolean;
  /** The organisation's currency, which `month_budget` and `spent` are in. */
  currency: Currency;
  /** What its machines may come to in a month, in the organisation's currency; null for no budget. */
  month_budget: number | null;
  /** @deprecated The same amount in US dollars at Wheelmachine's rate; read `month_budget`. */
  month_budget_usd: number | null;
  /** What its machines came to this month: shown to its managers, owners, admins and billing; null to its members. */
  spent: number | null;
  /** @deprecated The same amount in US dollars at Wheelmachine's rate; read `spent`. */
  spent_usd: number | null;
  /** Its machines whose internet is open; null as `spent` is. */
  open_machines: number | null;
  /** `any`, until a team chooses its models. */
  models: string;
  set_by: PersonName | null;
  set_at: string | null;
  /**
   * The largest machine it holds, in CPUs: a bigger one is not made, forked, moved or handed into it, nor started in
   * it. Null for no rule.
   */
  max_machine_vcpus: number | null;
  /** The longest its machines stay up idle before they sleep, in seconds. Null for no rule. */
  idle_max_seconds: number | null;
  /**
   * Whether its machines' ports may be opened to the whole internet (`on`), only shared by a five-minute link
   * (`links_only`), or neither (`off`).
   */
  public_ports: "on" | "links_only" | "off";
}

/**
 * A backup: a machine's files as they were when it was taken. `machines.fork(backup.machine, { backup })` makes a new
 * machine from it, at the machine's size or another.
 */
export interface Backup {
  id: string;
  object: "backup";
  machine: string;
  note?: string;
  created_at: string;
}

/** What a command wrote and how it ended. */
export interface ExecResult {
  exit_code: number;
  /** Left out when `binary_output` was asked for: then the bytes are in `stdout_base64`. */
  stdout?: string;
  stdout_base64?: string;
  stderr: string;
  duration_ms: number;
  /**
   * True when the output was too long to come back whole: cut, past 8 MiB of a stream or as little as 5 MiB of one that is
   * mostly <, >, & or control characters, or left out when it could not be brought back. `exit_code` is the command's either way.
   */
  truncated: boolean;
  /** Where checkouts in the machine are kept checking (`keep_checking` of `ci.runs.start`): how the newest run of each stands. */
  checks?: CICheck[];
}

/** A picture of a machine's desktop. It shows whatever was on the screen, so take care where it goes. */
export interface ScreenPicture {
  width: number;
  height: number;
  /** How far it was drawn down: 0.5 is half the desktop's size each way. */
  scale: number;
  format: "png" | "jpeg";
  /** The picture's file, as base64. */
  data_base64: string;
}

/** A picture to take of a machine's desktop. */
export interface ScreenPictureParams {
  /** 1, or one over a whole number up to 8 (0.5 when left out: 1440 x 900). */
  scale?: number;
  format?: "png" | "jpeg";
  /** A part of the screen, in pixels of a picture at this scale. */
  region?: { x?: number; y?: number; w?: number; h?: number };
}

/** One thing to do on a machine's desktop. `x` and `y` are pixels of a picture of the whole screen at the call's scale. */
export type ScreenAction =
  | { type: "click"; x: number; y: number; button?: "left" | "middle" | "right"; count?: number }
  | { type: "move"; x: number; y: number }
  | { type: "drag"; x: number; y: number; to_x: number; to_y: number; button?: "left" | "middle" | "right" }
  | { type: "scroll"; x: number; y: number; dx?: number; dy?: number }
  | { type: "keys"; keys: string[] }
  | { type: "type"; text: string }
  | { type: "wait"; ms: number };

/** What to do on a machine's desktop in one call, in order. */
export interface ScreenActionsParams {
  /** 1 to 64 actions. */
  actions: ScreenAction[];
  /** The scale places are given at, and the picture's (0.5 when left out). */
  scale?: number;
  /** Answer with a picture of the whole screen once the actions are done. */
  picture?: boolean;
  /** How long to wait before that picture (ms, 0 to 10000; 500). */
  settle_ms?: number;
}

/** How many actions on a machine's desktop were done, all of them, and the picture when one was asked for. */
export interface ScreenActionsDone {
  done: number;
  picture?: ScreenPicture;
}

/**
 * What a machine used, a point a step. A point a minute is kept for up to the last day: `kept_since` is how far back
 * that goes (null: nothing kept).
 */
export interface MachineMetrics {
  object: "metrics";
  machine: string;
  step_s: number;
  /** What `cpu_percent` is a share of. */
  cpus: number | null;
  kept_since: string | null;
  points: MetricsPoint[];
}

/** One step of a machine: null for a number that could not be read, and for the rates of a step that covers none. */
export interface MetricsPoint {
  at: string;
  /** Its CPUs' use, a share of its own size, 0 to 100. */
  cpu_percent: number | null;
  /** The most memory it held in the step. */
  memory_bytes: number | null;
  memory_limit_bytes: number | null;
  disk_read_bps: number | null;
  disk_write_bps: number | null;
  net_rx_bps: number | null;
  net_tx_bps: number | null;
}

/**
 * A secret as the API shows it: its name, the machines and the deployments given it and how it is kept - never its
 * value, which is not shown again.
 */
export interface Secret {
  object: "secret";
  name: string;
  /** The machines that name it, that the key in use can see. */
  machines: string[];
  /** The deployments whose app and commands get it, that the key in use can see, by id. */
  deployments: string[];
  /** Set when it is kept outside the machines; null for an ordinary secret, whose value reaches them. */
  outside: Outside | null;
  /**
   * On every machine of the account that may send it somewhere, not only on those that name it: an AI key is, unless
   * it was set with `every_machine: false`.
   */
  every_machine: boolean;
  created_at: string;
  /** When its value was last set. */
  updated_at: string;
}

/**
 * How a secret kept outside the machines is sent - never its value, which never enters a machine: the machine holds a
 * placeholder, and the value is added on the way out, only to `hosts`.
 */
export interface Outside {
  /** The preset it follows (`client.secrets.presets()`), an AI key's; null for a policy of its own. */
  preset: string | null;
  hosts: string[];
  /** The first of `headers`. */
  header: string;
  format: string;
  /** Every request header its value goes in. */
  headers: HeaderRule[];
  /** Query parameters whose value may carry it. */
  query: string[];
}

/** A request header a secret kept outside the machines goes in, and how it is written there: `{value}` once. */
export interface HeaderRule {
  name: string;
  format: string;
}

/**
 * A model provider's key as the API knows it by its names: set under one of `names`, a secret is kept outside the
 * machines, on every one of them, and sent only to `hosts`.
 */
export interface SecretPreset {
  object: "secret_preset";
  id: string;
  /** The provider, as people know it. */
  title: string;
  names: string[];
  hosts: string[];
  headers: HeaderRule[];
  query: string[];
}

/** A policy of its own, for a secret kept outside the machines. */
export interface OutsideSet {
  hosts: string[];
  header: string;
  /** How the value is written, with `{value}` once; `{value}` by default. */
  format?: string;
}

/** What a redeploy fetches, beside the call's own options. */
export interface RedeployOptions extends RequestOptions {
  /**
   * A commit one of its runs shows (`DeployRun.commit`), or its first 7 characters or more: that commit is fetched again
   * as it was, wherever its branch is now - a failed version's too. Left out: its branch as it is now. A deployment of
   * files has none.
   */
  commit?: string;
}

/** How a secret is kept, beside its value; each left out is the API's default for the name. */
export interface SecretSetOptions extends RequestOptions {
  /**
   * `true`: the name's preset (an AI key). `false`: an ordinary secret, its value in the machines given it, for a tool
   * that needs the real value. An object: a policy of its own. Left out: the name's preset when it has one.
   */
  outside?: boolean | OutsideSet;
  /** `false`: only on the machines given it. Left out: true for an AI key, false for any other secret. */
  every_machine?: boolean;
}

/** A port of a machine open at a web address of its own; HTTP, WebSockets and streams pass through. */
export interface Port {
  object: "port";
  machine: string;
  port: number;
  /**
   * True: anyone may reach the address. False: only a call with an API key that can see the machine, and a browser
   * that opened a link made for it; anyone else is answered 401.
   */
  public: boolean;
  /** `https://<port>-<the machine's id without m_>.run.wheelmachine.ai`. */
  url: string;
  created_at: string;
}

/** A link just made, that lets one browser into a private address for a while: shown in this answer only. */
export interface PortLink {
  object: "port_link";
  machine: string;
  port: number;
  /** Opens once, within five minutes. Shown in this answer only. */
  url: string;
  /** When the link stops opening, if it was not opened. */
  expires_at: string;
  /** How long the browser that opens it may reach the address (seconds). */
  access_s: number;
}

/**
 * `web`: a page at the machine's private web address for its port; `service`: reached from inside the machine alone;
 * `agent`: an agent with a session of its own in the machine's terminal, running its `command`; `terminal`: an agent run
 * in its terminal by typing its `command`.
 */
export type AppKind = "web" | "service" | "agent" | "terminal";

/**
 * An app in a machine, as the machine says it is now. `link` (with `expires_at` and `access_s`) comes in the answer
 * to turning a web app on and to `link()`; `token` in the answer to turning on an app that has one of its own. Each
 * is shown in that answer only: keep them out of logs.
 */
/** An app, and whether it is on in the new machines the account makes (`client.apps.listForNewMachines()`). */
export interface AccountApp {
  object: "account_app";
  name: string;
  title: string;
  kind: "web" | "service" | "agent";
  /** A link to the app's logo, a square picture. */
  logo: string | null;
  /** Whether it comes on in the account's new machines; always true for an app every new machine comes with. */
  on: boolean;
  /** Whether every new machine comes with it, so that it is not turned on or off. */
  default: boolean;
}

export interface App {
  object: "app";
  machine: string;
  name: string;
  title: string;
  kind: AppKind;
  /** A link to the app's logo, a square picture; null where the app has none. */
  logo: string | null;
  /** Whether it is turned on; null for a terminal agent, which runs while it is typed. */
  on: boolean | null;
  /** Whether it runs now - for an agent, whether its session does; null for a terminal agent. */
  running: boolean | null;
  /** Where it listens inside the machine, when that is said. */
  port: number | null;
  /** A web app's own page on its address. */
  path: string | null;
  /** A web app's private address: `https://<port>-<the machine's id without m_>.run.wheelmachine.ai`. */
  url: string | null;
  /** What an agent's session runs, or what to type in the machine's terminal to run a terminal agent. */
  command: string | null;
  /**
   * Whether it is in the machine. The AI apps are added when they are wanted: turning one on adds it, and turning it off takes
   * it out, its own settings kept. Every other app is always in the machine.
   */
  added: boolean;
  /** For an AI app: how much of the machine's disk it takes, or would take once added (bytes). Left out when the machine does not say it. */
  bytes?: number;
  /**
   * For an agent: whether its session, which runs, began with other AI keys than the machine has now. Turned off and on
   * again, its next session begins with them. Left out when the machine does not say it.
   */
  keys_changed?: boolean;
  /**
   * For an agent, and a web app with an agent of its own: the providers whose AI keys it can use, in the order it takes
   * them. Left out when the machine does not say them.
   */
  suppliers?: string[];
  /** With `suppliers`: what it last started on, provider/model; null when it has not started yet, or picks its own model. */
  model?: string | null;
  /** With `suppliers`: who chose what it last started on. */
  model_by?: "chosen" | "team" | "default" | "agent" | null;
  /** With `suppliers`: whether it runs on another model than the one chosen for it now. */
  model_changed?: boolean;
  /** A link that lets one browser into the app's address once, within five minutes, landing on its page. */
  link?: string;
  /** When `link` stops opening, if it was not opened. */
  expires_at?: string;
  /** How long the browser that opens `link` may reach the address (seconds). */
  access_s?: number;
  /** The app's own token, which its page asks for: in the answer to turning it on alone. */
  token?: string;
}

/** A key's or a connected agent's leave on a machine (`client.apps.givePermission()`): `apps`, to add and remove its AI apps. */
export interface MachinePermission {
  object: "machine_permission";
  machine: string;
  /** The key or connected agent it is given to, by its id and its name. */
  holder: { id: string; kind: "key" | "connected_agent"; name: string; logo: string | null };
  permission: "apps";
  /** In an organisation, the person who gave it; null for the account's own person. */
  given_by: string | null;
  given_at: string;
}

/** An AI app an agent added to a person's machine, or removed from it, which its person can undo for 24 hours. */
export interface AppChange {
  object: "app_change";
  id: string;
  machine: string;
  app: string;
  title: string;
  change: "added" | "removed";
  /** The agent that made it, as its key or connection was named. */
  agent: { name: string; logo: string | null };
  /** "Codex added Ollama". */
  summary: string;
  can_undo: boolean;
  undo_until: string;
  undone_at: string | null;
  created_at: string;
}

/** A place a machine can be asked to run near. */
/** A code host connected to the account: a GitHub App installation, a GitLab group, or a person on Bitbucket. */
export interface CodeConnection {
  object: "code_connection";
  id: string;
  provider: "github" | "gitlab" | "bitbucket";
  host: string;
  name: string;
  suspended: boolean;
  added_at: string;
}

/** A repository a team is given: to `read`, or to `write` (push) too. */
export interface CodeGrant {
  object: "code_grant";
  id: string;
  project: string;
  connection: string;
  host: string;
  /** The repository's path, or `"*"`: every repository the connection reaches, now and later. */
  repo: string;
  access: "read" | "write";
  granted_at: string;
}

/** The account's code hosts, and the repositories given to the teams the caller is in. */
export interface Code {
  object: "code";
  github: boolean;
  /** Whether Bitbucket can be connected: false until it opens. */
  bitbucket: boolean;
  connections: CodeConnection[];
  grants: CodeGrant[];
}

/** A new repository, as `makeRepository` asks for one. */
export interface MakeRepositoryParams {
  /** Its name: letters, digits, dots, dashes and underscores, at most 100. */
  name: string;
  /** True unless false is given. A public one is made signed in, or with a key that holds `cloud:projects:write`. */
  private?: boolean;
  /** One line, shown with it on GitHub or GitLab: at most 350 characters. */
  description?: string;
  /** The team given it, by its id or its name; left out, your one team. */
  project?: string;
  /** What the team's machines may do with it: `read`, or `write` (push) too, the default. */
  access?: "read" | "write";
}

/** A repository made, and its team's grant of it: null where it could not be given yet, as `note` says. */
export interface CodeRepoMade {
  object: "code_repo_made";
  connection: string;
  host: string;
  /** Its path on its host, such as `acme/api`. */
  repo: string;
  /** Its address. */
  url: string;
  private: boolean;
  grant: CodeGrant | null;
  /** Where it could not be given to the team yet: why, and what to do. */
  note: string | null;
}

/** A folder given to a team (a project, in a person's own account): to `view`, or to `edit`. */
export interface FolderGrant {
  object: "folder_grant";
  folder: string;
  folder_name: string;
  project: string;
  access: "view" | "edit";
  granted_at: string;
}

/** A team folder, or a person's own (My files), as you may use it: `size` sees how much it keeps, alone. */
export interface SharedFolder {
  object: "shared_folder";
  id: string;
  kind: "team" | "own";
  name: string;
  person: { id: string; name: string } | null;
  /** A person's own: when they left the organisation; it goes 30 days after (`goes_at`). */
  left_at: string | null;
  goes_at: string | null;
  access: "edit" | "view" | "size";
  teams: FolderGrant[];
  /** What it keeps, its Trash included. */
  bytes: number;
  changed_at: string | null;
  made_at: string;
}

/** The folders you see - your own first - and, to those who are told, what the account keeps in them and may. */
export interface FolderList {
  object: "list";
  /** Whether folders are set up here. */
  on: boolean;
  data: SharedFolder[];
  used_bytes?: number;
  cap_bytes?: number;
  file_most_bytes: number;
}

/** A file or a folder in a folder. */
export interface FolderEntry {
  name: string;
  type: "file" | "folder";
  size: number;
  changed_at: string;
  /** Who changed it last - from one of their machines too. */
  changed_by: { id: string; name: string } | null;
}

/** One page of what is in one folder of a folder: folders first, then files, each by name. */
export interface FolderListing {
  object: "shared_listing";
  folder: string;
  path: string;
  entries: FolderEntry[];
  /** Where the next page starts, as `after`; null after the last. */
  next: string | null;
}

/** A page of a folder's listing: at most `limit` entries (1 to 1000), from the `next` of the page before. */
export interface FolderListParams {
  after?: string | null;
  limit?: number;
}

/** What one deletion put in a folder's Trash: put back from there until `goes_at`. */
export interface FolderTrash {
  object: "shared_trash";
  id: string;
  folder: string;
  path: string;
  type: "file" | "folder";
  bytes: number;
  deleted_at: string;
  deleted_by: { id: string; name: string } | null;
  goes_at: string;
}

export interface Region {
  id: string;
  city: string;
  country: string;
}

/**
 * A size a machine comes in, by its ID - `ultra-2x-4gb` is Ultra, CPU 2X, 4 GB; `standard-8x-2gb` is
 * Standard, CPU 8X, 2 GB - and what an hour of it running comes to - what its time is counted at - and a month of it: 730 hours, never
 * charged by itself (null at a size the price list does not price). One that cannot be made yet is listed with the rest:
 * `available` is false, and `opens_later` says why.
 */
export interface MachineSize {
  /** Its CPU as a multiple: 2 is CPU 2X. Set for Standard too. */
  cpus: number | null;
  memory_gb: number;
  size: string;
  /** `standard` or `ultra`. */
  kind: "standard" | "ultra";
  currency: Currency;
  price_per_hour: number;
  price_per_hour_usd: number;
  price_per_month: number | null;
  price_per_month_usd: number | null;
  /** A machine can be made at it now. */
  available: boolean;
  /** Why a machine cannot be made at it yet, in plain words; null when it can. */
  opens_later: string | null;
}

/**
 * What a deployment of a size comes to: an hour of it, to the millionth, counted by the second as it runs; a month by the
 * hour, to compare, never sold; and whether it can be deployed now, and if not, why it opens later.
 */
export interface DeployPrice {
  /** Its size by its ID: `ultra-2x-4gb` is Ultra, CPU 2X, 4 GB; `standard-2x-512mb` is Standard, CPU 2X, 512 MB. The old IDs (`std-2c4g`, `lite-512m`) are still taken in requests. */
  size: string;
  /** Its CPU as a multiple: 2 is CPU 2X. */
  vcpus: number | null;
  /** Its memory, in GB: 0.25 is 256 MB. */
  memory_gb: number;
  /** `standard` or `ultra`. */
  kind: "standard" | "ultra";
  hour: number;
  month: number;
  available: boolean;
  opens_later: string | null;
}

/** Whether a deployment may be made from an image, or built from its code's Dockerfile, yet: `open` once it may; until then `opens_later` says so, and each is refused. */
export interface DeployImagesState {
  open: boolean;
  opens_later: string | null;
}

/** Whether a deployment may have TCP ports yet: `open` once it may; until then `opens_later` says so in the words to show beside them ("Opens later"), and an add is refused. */
export interface DeployTCPState {
  open: boolean;
  opens_later: string | null;
}

/**
 * `client.sizes()`: each size a machine comes in (`data`), and what a deployment of each size comes to
 * (`deploy`) - in `currency`, the account's - one that cannot be made yet listed with the rest, saying why; whether a
 * deployment may be made from an image or a Dockerfile yet (`deploy_images`); and whether one may have TCP ports yet
 * (`deploy_tcp`).
 */
export interface SizeList {
  object: "list";
  currency: Currency;
  data: MachineSize[];
  /** The sizes of Wheelflow's own CI machines - a repository's worker, its runs' copies and its CD's machines - made for CI and CD alone, never a machine's size: `available` where a repository may be set to it (`cpus`), `opens_later` where it may not yet. */
  ci: MachineSize[];
  deploy: DeployPrice[];
  deploy_images: DeployImagesState;
  /** Whether a project can be put on GitHub yet (`deployments.putOnGitHub()`): shown before it opens. */
  deploy_github: DeployImagesState;
  deploy_tcp: DeployTCPState;
}

export interface UsageLine {
  machine: string;
  /** The machine's name. */
  name?: string;
  project?: string;
  /** In an organisation, the person who made the machine; null in a person's own account. */
  made_by?: string | null;
  /** In an organisation, whose the machine is; null in a person's own account. */
  held_by?: HeldBy | null;
  running_seconds: number;
  /** What it came to, in the account's currency. */
  amount: number;
  /** What it came to in US dollars, as it is counted. */
  usd: number;
}

/** A deployment's running time and cost in the month, with the deploy project it is a service of. */
export interface DeploymentUsageLine {
  deployment: string;
  /** The deployment's name. */
  name?: string;
  project?: string;
  /** The deploy project it is a service of; null for one in none. */
  deploy_project?: string | null;
  /** In an organisation, the person who made the deployment; null in a person's own account. */
  made_by?: string | null;
  /** In an organisation, whose the deployment is; null in a person's own account. */
  held_by?: HeldBy | null;
  running_seconds: number;
  /** What it came to, in the account's currency. */
  amount: number;
  /** What it came to in US dollars, as it is counted. */
  usd: number;
}

/**
 * Each machine's and each deployment's running time and cost in a month: in the account's currency at Wheelmachine's
 * rate now, and in US dollars as it is counted (`*_usd`).
 */
export interface Usage {
  object: "usage";
  month: string;
  currency: Currency;
  total: number;
  total_usd: number;
  machines: UsageLine[];
  /** Each deployment's running time and cost, never among `machines`; `total` adds both. */
  deployments: DeploymentUsageLine[];
  /** What the account's folders came to in the month: to those who watch its money, null to anyone else. */
  folders?: number | null;
  folders_usd?: number | null;
}

/**
 * What an entry of the credit is: `welcome` the free credit your own account gets - 5 of its currency; `machine_time`
 * running time of a day (UTC): a machine's or a deployment's; `folders` what the account's folders kept a day;
 * `purchase` credit bought, paid through Paddle (and a disputed payment that came back); `refund` credit refunded
 * through Paddle, or disputed with a bank; `staff_credit` and `staff_debit` credit Wheelmachine's staff put in or took
 * back.
 */
export type CreditEntryKind = "welcome" | "machine_time" | "folders" | "purchase" | "refund" | "staff_credit" | "staff_debit";

/** Credit put in (`amount` above zero) or taken (below). */
export interface CreditEntry {
  id: string;
  object: "credit_entry";
  kind: CreditEntryKind;
  /** In the account's currency, to the millionth. */
  amount: number;
  /** @deprecated The same amount in US dollars at Wheelmachine's rate; read `amount`. */
  amount_usd: number;
  /** What it is, in words a person reads. */
  reason: string;
  /** The machine whose running time it is; null for any other entry. */
  machine: string | null;
  /** That machine's name, a deleted one's too. */
  machine_name: string | null;
  /** The deployment whose running time it is; null for any other entry. */
  deployment: string | null;
  /** That deployment's name, a deleted one's too. */
  deployment_name: string | null;
  at: string;
  /** When it last changed: a day's running time grows until the day ends; no other entry changes. */
  updated_at: string;
}

/**
 * The account's credit - prepaid usage credit for Wheelmachine alone, counted in the account's currency - and a page of
 * its entries, the newest first. At zero or below the account cannot spend: its machines are paused, and none starts.
 */
export interface CreditBalance {
  object: "credit";
  /** The account it is: your own, or the organisation's. */
  account: string;
  /** The currency it is counted in. */
  currency: Currency;
  /** Whether the currency is fixed, by the account's first purchase or by Wheelmachine's support; until then `client.credit.setCurrency` changes it. */
  currency_fixed: boolean;
  /** The credit left, in the account's currency, to the millionth. */
  balance: number;
  /** @deprecated The same amount in US dollars at Wheelmachine's rate; read `balance`. */
  balance_usd: number;
  empty: boolean;
  /**
   * Whether credit can be bought here (`client.credit.buy`), in which amounts - of the account's currency, one at a
   * time - and what Paddle.js is opened with in a browser: Paddle's environment and its client-side token, made to be
   * given to browsers. Closed, no amounts and no Paddle. (`amounts_usd`, deprecated: the same numbers.) `other`, where
   * it is set, is any whole amount from its `min` to its `max`, in one payment; null where only the four are bought.
   */
  buy: {
    open: boolean;
    amounts: number[];
    amounts_usd: number[];
    paddle: { environment: "sandbox" | "live"; client_token: string } | null;
    other?: CreditOther | null;
  };
  /**
   * Whether its use is taken now: `on`; `from` an account made before billing began, not charged before `from` (null
   * until its notice has gone out); `off` not charged at all.
   */
  charging?: { state: "on" | "from" | "off"; from: string | null };
  /** Below this the credit is running low, and those who buy it are e-mailed once. */
  low?: number;
  /** @deprecated The same amount in US dollars at Wheelmachine's rate; read `low`. */
  low_usd?: number;
  /**
   * The free credit your own account is still to get - 5 of its currency (`amount`; `usd`, deprecated, in dollars) -
   * once you link a GitHub account at least `github_min_days` old on the dashboard's Code page (`too_new_until`: the
   * one linked is old enough then); null when there is none to get.
   */
  free_credit?: { amount: number; usd: number; needs: "github"; github_min_days: number; too_new_until: string | null } | null;
  data: CreditEntry[];
  /** Where the page after this one begins, as `after`; null for the last. */
  next: string | null;
  /**
   * The account's plan in short, once plans are open; absent until then, and null for an account with no plan. With a
   * plan the credit is drawn only once nothing is left of the plan's included usage, and `empty` alone stops nothing.
   */
  plan?: PlanBrief | null;
}

/**
 * An account's plan in short, as `client.me()`, `client.credit.get()` and `client.limits()` carry it once plans are
 * open: which it is and where it is at - and, to those shown the account's credit, what is left of its included usage,
 * and its extra usage against its spending limit (`extra_limit` null for no limit too).
 */
export interface PlanBrief {
  id: "trial" | "pro" | "team" | "business" | "enterprise";
  name: string;
  /** `waiting` a free trial that has not started; `active`; `over`. */
  state: "waiting" | "active" | "over";
  /** When the period under way ends; null for a plan that is not active. */
  period_end: string | null;
  included_left: number | null;
  extra_used: number | null;
  extra_limit: number | null;
}

/**
 * The account's plan: a month's price that includes the same in usage, spent on anything. Every amount is in the
 * account's currency (`currency`). Each field of the plan is null for an account with no plan, which runs on its credit.
 */
export interface Plan {
  object: "billing_plan";
  /** The account it is: your own, or the organisation's. */
  account: string;
  plan: PlanBrief["id"] | null;
  name: string | null;
  /**
   * `waiting` a free trial that has not started (`waits` says what for); `active` usage is drawn from it; `over` it has
   * ended (`over` says when and why).
   */
  state: PlanBrief["state"] | null;
  currency: Currency;
  /** A month of it; 0 for a free trial, null where it is agreed with us. */
  price: number | null;
  /** The period under way; null while a trial waits. */
  period: { start: string; end: string } | null;
  /** The usage the period includes: what is left of it ends with the period. */
  included: { amount: number; used: number; left: number } | null;
  /** What the period has drawn from the account's credit, once nothing was left of its included usage. */
  credit_used: number | null;
  /**
   * Extra usage, counted once neither included usage nor credit is left: its spending limit (0 for never, null for no
   * limit), what is left under it, and whether the limit was set (`client.billing.setPlanLimit`) or is the plan's own.
   */
  extra: { used: number; limit: number | null; left: number | null; limit_set: boolean } | null;
  pays_by_invoice: boolean;
  /**
   * What a plan that has not started waits for: `github` a free trial's GitHub account, at least `github_min_days` old,
   * linked on the dashboard's Code page (`too_new_until`: the one linked is old enough then; both null for any other);
   * `payment` an organisation's first month paid; `setup` Enterprise set up with you.
   */
  waits: { needs: "github" | "payment" | "setup"; github_min_days: number | null; too_new_until: string | null } | null;
  /**
   * When a plan that is over ended, why - `days` a free trial's 30 days passed, `used` its usage was used up, `had` its
   * person had a free trial before, `cancelled` it was cancelled and its last period ended - and until when the
   * account's machines, apps and databases are kept.
   */
  over: { at: string; why: "days" | "used" | "had" | "cancelled"; kept_until: string } | null;
  /** Why nothing starts now, in words to show; null while the plan lets things run. */
  reason: string | null;
  /** What the plan allows; null for an account with no plan. */
  allows: PlanAllows | null;
  /** An organisation's people under its plan; null for your own account. */
  people: PlanPeople | null;
  /** How a plan paid for through Paddle stands; null for any other. */
  billing: PlanBilling | null;
  /** The plans there are to choose: a month of each, the usage it includes, and what it allows. */
  plans: Array<{ id: "pro" | "team" | "business"; name: string; price: number; included: number; allows: PlanAllows }>;
}

/**
 * How a plan paid for through Paddle stands: Paddle's word for it, when a cancelled plan ends (the end of its period),
 * and the plan a change down makes it when the period ends.
 */
export interface PlanBilling {
  by: "paddle";
  /**
   * `active`; `past_due` or `paused` its last payment did not go through, and until it does no extra usage is drawn;
   * `canceled` it has ended.
   */
  status: "active" | "trialing" | "past_due" | "paused" | "canceled";
  cancels_at: string | null;
  changes_to: "pro" | "team" | "business" | null;
}

/**
 * A period's bill, for an account that pays for its plan by invoice: billed once as the period ends, due 30 days on, in
 * its currency. A period that ended early, its plan changed, is billed for the part of the month it ran, or the
 * included usage it used where that is more, and never for more than a whole month. `url` is where it is read and
 * paid: null while it has no page.
 */
export interface PlanInvoice {
  object: "invoice";
  id: string;
  plan: "pro" | "team" | "business" | "enterprise";
  currency: "USD" | "GBP" | "EUR";
  /** The period billed: its end, or when it ended where that was sooner. */
  period: { start: string; end: string };
  lines: PlanInvoiceLine[];
  total: number;
  /** `open`: not paid yet. */
  status: "open";
  made_at: string;
  due_at: string;
  url: string | null;
}

/**
 * A line of a bill: `plan` the plan's month, or the part of it the period ran; `people` an organisation's people beyond
 * what its plan includes, 10 a month each (`quantity` says how many); `extra` the period's extra usage.
 */
export interface PlanInvoiceLine {
  what: "plan" | "people" | "extra";
  quantity: number;
  amount: number;
}

/**
 * An organisation's people under its plan: those its plan includes (null for no number of its own), those it has, how
 * many are beyond, and what each beyond comes to a month. Nobody is refused for it.
 */
export interface PlanPeople {
  included: number | null;
  members: number;
  extra: number;
  each: number;
}

/** What a plan allows. A call past it is refused with `forbidden`, in words that say which plan has it. */
export interface PlanAllows {
  /** The largest machine, and the largest app; null for none of the plan's own. */
  largest: { cpus: number; memory_gb: number } | null;
  /** The apps - projects of Deploy, each with its services - it keeps; null for no limit. */
  apps: number | null;
  custom_domains: boolean;
  previews: boolean;
  /**
   * The GB of folders it includes, free. Folders keep up to this or 25 GB, whichever is more; what they keep beyond what
   * is included is usage.
   */
  folders_gb: number;
  /** The days a build log is kept after its run ended. */
  logs_days: number;
}

/**
 * The other amount: any whole amount of the account's currency from `min` to `max`, bought in one payment on one price
 * at Paddle (`price_id`), so many of it. `max` is the account's own most now: a new account pays up to 1,000 in all, the
 * four amounts too, until one of its purchases has been paid for 14 days and not refunded or charged back, so `max` is
 * what is left of it, and none is offered once less than 10 is left; then up to 25,000 a payment. `raise`
 * says how it rises - to `max`, `at` (null while no such purchase is paid), `after_days` after one is - and is null once
 * it has.
 */
export interface CreditOther {
  price_id: string;
  min: number;
  max: number;
  raise?: { max: number; at: string | null; after_days: number } | null;
}

/**
 * A checkout started to buy credit. Nothing is charged until it is paid in Paddle's checkout - `checkout.url` opens it
 * on the dashboard's Billing page, for a person signed in there - and `amount` of credit, in the account's currency, is
 * there once Paddle says the payment is complete.
 */
export interface CreditPurchase {
  object: "credit_purchase";
  id: string;
  /** The account the credit is for. */
  account: string;
  currency: Currency;
  amount: number;
  /** @deprecated The same amount in US dollars at Wheelmachine's rate; read `amount`. */
  amount_usd: number;
  checkout: {
    provider: "paddle";
    environment: "sandbox" | "live";
    client_token: string;
    /** The account's currency: each price is in it. */
    currency: Currency;
    /** Paddle's id for the purchase's transaction, or null while it has none: a purchase can have one before it is paid. */
    transaction_id: string | null;
    /**
     * Paddle's price of this purchase's amount and how many of it the checkout is opened with (1 of one of the four
     * amounts' prices; the amount itself of the other amount's), the four amounts' prices, and the other amount where
     * it is offered.
     */
    price_id: string;
    quantity?: number;
    prices: { amount: number; amount_usd: number; price_id: string }[];
    other?: CreditOther | null;
    /** What Paddle's checkout is opened with, so that its payment names this purchase. */
    custom_data: Record<string, string>;
    url: string;
  };
  created_at: string;
}

/** A page of the credit's entries: how many (1 to 200; 50 when left out). */
export interface CreditParams {
  limit?: number;
}

/** Every limit for the month that applies to the account, as you may see it, and how near each is. */
export interface UsageLimits {
  object: "usage_limits";
  month: string;
  /** The account's currency: every amount is in it; each `*_usd` amount, deprecated, is the same in US dollars. */
  currency: Currency;
  /** When limits for the month start again: the first of the next month, 00:00 UTC. */
  resets_at: string;
  alert_percents: number[];
  account: {
    name: string;
    kind: "person" | "org";
    currency: Currency;
    /** The account's own limit; null for none, or when you are not shown it. */
    month_cap: number | null;
    month_cap_usd: number | null;
    /** The lower of its own and Wheelmachine's: the one that applies. */
    in_force_amount: number | null;
    in_force_usd: number | null;
    in_force: "account" | "wheelmachine" | "";
    spent: number | null;
    spent_usd: number | null;
    percent: number | null;
    limited: boolean;
    set_by: { id: string; name: string } | null;
    set_at: string | null;
    wheelmachine: { month_cap: number | null; month_cap_usd: number | null; max_machines: number; max_vcpus: number | null };
    changed_by: string[];
    you_change: boolean;
  };
  teams: Array<{
    id: string; name: string; month_budget: number | null; month_budget_usd: number | null; spent: number | null; spent_usd: number | null;
    percent: number | null; yours: boolean;
    changed_by: string[]; you_change: boolean;
  }>;
  people: Array<{
    person: { id: string; name: string }; role: string; month_cap: number | null; month_cap_usd: number | null; spent: number | null;
    spent_usd: number | null; percent: number | null;
    max_machines: number | null; max_vcpus: number | null; changed_by: string[]; you_change: boolean;
  }>;
  yours: Array<{
    scope: LimitHit["scope"]; name: string; limit: number | null; limit_usd: number | null; spent: number | null; spent_usd: number | null;
    percent: number | null; reached: boolean;
  }>;
  passed: Array<{ scope: "account" | "team" | "person"; name: string; percent: number; at: string }>;
  /**
   * The account's plan in short, with its spending limit to those who watch its money, once plans are open; absent
   * until then, and null for an account with no plan.
   */
  plan?: PlanBrief | null;
}

/** A page of a list, as the API gives it; `next` goes in `after` for the page after. */
export interface Page<T> {
  object: "list";
  data: T[];
  next?: string | null;
}

// --- what calls take ---------------------------------------------------------------------------------------------

export interface MachineCreateParams {
  /** For people; ids are made by the API. */
  name?: string;
  /** Its project; the account's first project when left out. */
  project?: string;
  /** A region `id` from `client.regions()` to run near. */
  region?: string;
  /** Its CPUs, 1, 2, 4 or 8 (2), Ultra with 2 GB of memory each; 16 is not offered yet. Or say `size`. */
  cpus?: 1 | 2 | 4 | 8;
  /** Its size by its ID in `client.sizes()`, in place of `cpus`: Ultra CPU 1X to 8X, or Standard CPU 8X with 2 or 4 GB. */
  size?: MachineSizeID;
  labels?: Record<string, string>;
  /**
   * Names of the account's secrets every command run in it gets as environment variables (`client.secrets`). Giving
   * them needs a key with the `cloud:secrets:write` scope, of the whole account.
   */
  secrets?: string[];
  /**
   * What it may reach on the internet: `{ internet: "open" | "closed" | "allowed", allow: [...] }`.
   * Left out, the machine is open. `allow` is empty for open and closed.
   */
  network?: NetworkPolicy;
  /**
   * True (the default): it pauses by itself once it is idle - nothing has reached it for `idle_after_s` and its
   * programs have been quiet as long, so a job left running keeps it going. False: it never pauses by itself, and runs
   * (and is charged) until it is paused or stopped.
   */
  sleep_when_idle?: boolean;
  /** How long it must be idle before it pauses by itself (seconds, 1800 to 86400; 1800: half an hour, and never less). */
  idle_after_s?: number;
  /** Turn its desktop on behind the answer, so that a first `screenshot()` finds it ready. */
  desktop?: boolean;
  /**
   * Run its commands and terminals as root, unless one asks for its user (`exec(id, { ..., user: "user" })`). Its user has
   * `sudo` either way.
   */
  root?: boolean;
  /** How long to wait for it to be running before answering with it `starting` (seconds, 0 to 600; 60). */
  wait_s?: number;
}

export interface MachineListParams {
  project?: string;
  state?: MachineState;
  /** Machines holding every one of these labels. */
  labels?: Record<string, string>;
  /** How many come in each page (1 to 200; 50). */
  limit?: number;
}

export interface MachineUpdateParams {
  name?: string;
  /** Labels merge: a label given `null` is taken off. */
  labels?: Record<string, string | null>;
  /** Every secret it is to get, by name: the list takes the place of the one it had, and `[]` takes them all away. */
  secrets?: string[];
  /**
   * Its internet policy, said whole: it takes the place of the one it had. A running machine's policy changes at
   * once, without a restart.
   */
  network?: NetworkPolicy;
}

export interface MachineMetricsParams {
  /** From when: a Date, or how long ago as the API writes it (`"6h"`, `"15m"`, `"1d"`); the last hour, a day at most. */
  since?: string | Date;
  /** How long each point covers, in seconds: whole minutes from 60 to 3600 (60). */
  step?: number;
}

export interface MachineStartParams {
  wait_s?: number;
}

export interface MachineForkParams {
  name?: string;
  labels?: Record<string, string>;
  /**
   * One of its backups to make the fork from, starting afresh from its files: a `Backup`, its id, or `"latest"` for its
   * newest. Left out, the fork is of the machine as it is now, at its size.
   */
  backup?: string | Backup;
  /**
   * Only with `backup`: the fork's CPUs, 1, 2, 4 or 8, Ultra with 2 GB of memory each - or `size` - the machine's own
   * when left out.
   */
  cpus?: 1 | 2 | 4 | 8;
  /** Only with `backup`: the fork's size by its ID in `client.sizes()`, in place of `cpus`. */
  size?: MachineSizeID;
  wait_s?: number;
}

/** A size a machine is made at, by its ID in `client.sizes()`. */
export type MachineSizeID = "ultra-1x-2gb" | "ultra-2x-4gb" | "ultra-4x-8gb" | "ultra-8x-16gb" | "standard-8x-2gb" | "standard-8x-4gb";

/** @deprecated `MachineForkParams`, by the name it had before. */
export type MachineCopyParams = MachineForkParams;

/** Whom a machine is forked for, or handed off to, in an organisation. */
export interface GiveParams {
  /** The teammate: their id, e-mail address or GitHub login. */
  to: string;
  /** The team of theirs it goes into, when it is another than the machine's. */
  team?: string;
  why?: string;
}

/** Where a machine handed off goes back to the one who handed it off. */
export interface BackParams {
  /** The team of theirs it goes into, when it should be another than where it is or was handed off from. */
  team?: string;
}

/** An ask of a teammate for a fork of one of their machines, or for one of them: they pick which as they approve. */
export interface RequestAskParams {
  kind: "fork" | "hand_off";
  /** The teammate whose machine: their id, e-mail address or GitHub login. */
  of: string;
  /** The team of yours it goes into, when it is another than the machine's. */
  team?: string;
  why?: string;
}

/** A repository asked for a team of yours (`requests.askForRepository`). */
export interface RepositoryAskParams {
  /** The team it is for, by its id. */
  team: string;
  /** Its path on its host, such as `acme/api`. */
  repo: string;
  /** `read` (the default) to clone and pull it, `write` to push to it too. */
  access?: "read" | "write";
  /** The connection it is given from, where more than one reaches the same path. */
  connection?: string;
  why?: string;
}

export interface RequestListParams {
  /**
   * `deploy`: agents' calls on Deploy held under their account's rules, in any account, instead of forks and hand-offs;
   * `database`: agents' steps of databases their person decides; `runner`: runners asked for CI repositories, in any account.
   */
  kind?: "deploy" | "database" | "runner";
  /** With `kind` `database`: those of this database alone. */
  database?: string;
  /** True: those still waiting or being carried out alone. */
  open?: boolean;
  /** Those of one machine: its own, and the forks made of it. */
  machine?: string;
  limit?: number;
}

export interface MachineBackupParams {
  /** At most 200 characters. */
  note?: string;
}

/** A repository a machine reaches: to `read`, or to `write` (push) too. */
export interface MachineRepository {
  object: "machine_repository";
  provider: "github" | "gitlab" | "bitbucket";
  host: string;
  /** Its path on its host, such as `acme/api`. */
  repository: string;
  access: "read" | "write";
  /** Whether the person who holds the machine has their own account linked there, and it still works. */
  linked: boolean;
  /** Whether a push will go: to `write`, with their account linked - or none needed, on a company's own GitLab. */
  can_push: boolean;
  /** The team's own rule for pushes to it; null for any branch the account does not protect, and its tags. */
  push: { branches: string[]; tags: boolean } | null;
}

/** The repositories a machine reaches now, and the branches no machine of the account pushes to. */
export interface MachineRepositories {
  object: "list";
  data: MachineRepository[];
  protected_branches: string[];
}

export interface PullRequestParams {
  /** Its path on its host, such as `acme/api`. */
  repository: string;
  /** Its host, only where the same path is on two of them. */
  host?: string;
  /** The branch with the changes: of the same repository, one the team's machines may push to. */
  head: string;
  /** The branch to merge them into; it may be a protected one. */
  base: string;
  /** One line, at most 255 characters. */
  title: string;
  /** At most 60000 bytes. On GitLab, no line of it may begin with `/`. */
  body?: string;
  draft?: boolean;
}

/**
 * A pull request opened from a machine (`opened`, on GitHub: its `number` and `url`) - or, on GitLab, `run`: the line of
 * git to run in the clone in the machine, which opens a merge request as it pushes, and a `note` saying so.
 */
export interface PullRequest {
  object: "pull_request";
  opened: boolean;
  provider: "github" | "gitlab";
  host: string;
  repository: string;
  head: string;
  base: string;
  draft: boolean;
  number: number | null;
  url: string | null;
  run: string | null;
  note: string | null;
}

export interface BackupListParams {
  /** How many at most (1 to 200; 100). */
  limit?: number;
}

export interface MachineWaitParams {
  /** Seconds to wait for the state (60). Waits longer than one call can hold are asked for again. */
  timeout_s?: number;
}

/** Give `command` (the words, no shell) or `shell` (a line for `sh -lc`), not both. */
export interface ExecParams {
  command?: string[];
  shell?: string;
  env?: Record<string, string>;
  /** Where it starts; the work folder when left out. */
  cwd?: string;
  /** Whom it runs as; left out, as the machine runs its commands: as root on one made with `root`, else as its user. */
  user?: "user" | "root";
  /** Give stdout as base64 in `stdout_base64`. */
  binary_output?: boolean;
}

export interface PortOpenParams {
  /**
   * True: anyone may reach the address. False, or left out: only calls with an API key that can see the machine,
   * and browsers that opened a link made for it. A port open already is made public or private as this says.
   */
  public?: boolean;
}

export interface PortLinkParams {
  /** How long the browser that opens the link may reach the address (seconds, 60 to 3600; 1800). */
  access_s?: number;
  /** Where on the address the link lands: a path beginning with `/`, a query may follow it; `/` when left out. */
  path?: string;
}

export interface AppLinkParams {
  /** How long the browser that opens the link may reach the app's address (seconds, 60 to 3600; 1800). */
  access_s?: number;
}

export interface ProjectCreateParams {
  name: string;
}

export interface ProjectUpdateParams {
  name: string;
}

export interface ProjectListParams {
  limit?: number;
}

export interface KeyCreateParams {
  name: string;
  scopes: Scope[];
  /** Projects to limit it to; every project of the account when left out. */
  projects?: string[];
  /** When it stops working: an RFC 3339 time, or a Date. */
  expires_at?: string | Date;
  rate_per_minute?: number;
}

export interface UsageParams {
  /** `YYYY-MM`, or a Date in that month (UTC); this month when left out. */
  month?: string | Date;
  project?: string;
}

/** What the audit is narrowed by; each may be left out. */
export interface AuditQueryParams {
  /** One person's events, by their id. */
  person?: string;
  /** The events whose action begins with this, such as `"machine."` or `"member."`. */
  action?: string;
  /** From this time on: a Date, or an RFC 3339 time. */
  since?: string | Date;
  /** Before this time: a Date, or an RFC 3339 time. */
  until?: string | Date;
}

export interface AuditListParams extends AuditQueryParams {
  /** How many come in each page (1 to 200; 50). */
  limit?: number;
}

export interface AuditExportParams extends AuditQueryParams {
  /** `"csv"` (the default): every field quoted, and one a spreadsheet would run begun with `'`; or `"json"`. */
  format?: "csv" | "json";
}

export interface NoticeListParams {
  /** Those you have not read alone. */
  unread?: boolean;
  /** How many come in each page (1 to 200; 50). */
  limit?: number;
}

// --- what the library adds ----------------------------------------------------------------------------------------

/** The key's rate as an answer gave it (the `RateLimit` and `RateLimit-Policy` headers). */
export interface RateLimit {
  /** Calls a minute the key may make. */
  limit: number | null;
  windowSeconds: number | null;
  /** Calls that could be made at once now. */
  remaining: number | null;
  /** Seconds until the whole allowance is back. */
  resetSeconds: number | null;
}

/** How an answer came. */
export interface ResponseInfo {
  status: number;
  /** This call's id: give it when you ask us about a call. */
  requestId: string | null;
  /** True when the API gave a create call's first answer again (the same Idempotency-Key). */
  replayed: boolean;
  rateLimit: RateLimit | null;
}

/** An object a call answered with, with how that answer came in `lastResponse` (not enumerable, so not in JSON). */
export type WithResponse<T> = T & { readonly lastResponse: ResponseInfo };

export interface RequestOptions {
  /** Milliseconds this call may take; calls the API holds by design get the time they need on top. */
  timeout?: number;
  maxRetries?: number;
  /** Stops the call, and any retry of it, when it aborts. */
  signal?: AbortSignal;
}

/** A delete's own options: one whose disk's files go with it is deleted only with its name in `confirm`. */
export interface DeleteOptions extends RequestOptions {
  confirm?: string;
}

export interface CreateOptions extends RequestOptions {
  /** The key that makes retries of this create safe; one is made for each call when left out. */
  idempotencyKey?: string;
}

/** A key's own options: a key with full access (`cloud:*`) carries the code we e-mail its person. */
export interface KeyCreateOptions extends CreateOptions {
  /** The 6-digit code `client.confirmCodes.send` had e-mailed for it. */
  confirmCode?: string;
}

/** What a confirm code is for: a risky step, and what of it the code is bound to - as an error's `confirm` says it. */
export interface ConfirmAsk {
  step: "close_account" | "delete_org" | "hand_over" | "make_owner" | "full_access_key" | "key_making_key" | "secrets_key";
  org?: string;
  to?: string;
  account?: string;
}

/** A confirm code on its way: what it is for, when it stops working, and the address it went to, in part. */
export interface ConfirmCodeSent extends ConfirmAsk {
  object: "confirm_code";
  expires_at: string;
  sent_to: string;
}

export interface ReadFileOptions extends RequestOptions {
  /** A local path to stream the file into (written whole or not at all), or a WritableStream. */
  to?: string | WritableStream<Uint8Array>;
}

export interface ExportOptions extends RequestOptions {
  /**
   * A local path to stream the file into (written whole or not at all; a new one readable by you only), or a
   * WritableStream.
   */
  to?: string | WritableStream<Uint8Array>;
}

export interface WriteFileOptions extends RequestOptions {
  /** The length of a stream: needed for a ReadableStream or an async iterable, whose length is not known. */
  contentLength?: number;
}

export interface SendFilesOptions extends WriteFileOptions {
  /** How long to wait for the deployment to be ready for them, in seconds: 600 when left out. */
  readyTimeoutS?: number;
}

/** A model one of the account's AI keys can use, as its provider lists it; `id` is its provider and the provider's own id for it. */
export interface Model {
  object: "model";
  id: string;
  supplier: string;
  model: string;
  name: string;
  created_at: string | null;
  /** When its provider says it is to be retired. */
  retiring_at: string | null;
  /** The agents of the account's machines that can use its provider's models. */
  agents: string[];
  /** What it costs, as the provider that bills for it lists it; null where that is not known. */
  price: ModelPrice | null;
  /** Its score on LMArena's text leaderboard; null where the board has none for it. */
  intelligence: ModelIntelligence | null;
}

/**
 * A model's list price: a million tokens in and a million out, in US dollars, as the provider that bills for it
 * (`source`) lists it at `url`, checked on `as_of` (a day). It is paid to that provider with the account's own key:
 * Wheelmachine charges nothing for a model.
 */
export interface ModelPrice {
  input_per_million_usd: number;
  output_per_million_usd: number;
  source: string;
  url: string;
  as_of: string;
}

/**
 * A model's score on LMArena's text leaderboard: the best it has there at any effort, as a whole number, higher
 * better - the board (`source`) at `url`, its `license`, and the day it was published (`as_of`).
 */
export interface ModelIntelligence {
  score: number;
  source: string;
  url: string;
  license: string;
  as_of: string;
}

/** A provider of the account's AI keys, and how its list stands; `detail` says it in words when it is not `listed`. */
export interface ModelSupplier {
  object: "model_supplier";
  id: string;
  title: string;
  /** The name of the AI key its list is read with. */
  key: string;
  whose: "account" | "organisation";
  state: "listed" | "refused" | "busy" | "unreachable" | "unlisted";
  listed_at: string | null;
  detail: string | null;
}

/** The models of the account's AI keys, and their providers. */
export interface ModelList {
  object: "list";
  /**
   * The account's currency, and what a US dollar is in it at Wheelmachine's rate (1 in an account counted in dollars):
   * a provider's dollar price shown beside it as a guide ("$2, about £1.60"). The price itself is the provider's, in dollars.
   */
  currency?: Currency;
  rate?: number;
  data: Model[];
  suppliers: ModelSupplier[];
  /** The list of the models the caller may use that applies to them - its models alone are in `data` then; null when none does. */
  allowed: AllowedModels | null;
}

/** What a list of allowed models is kept for: the whole organisation, a team, a role or one person. */
export type AllowedLevel = "organisation" | "team" | "role" | "person";

/**
 * A list of the models an organisation's people may use, as its owners and admins keep it - for the whole organisation,
 * a team, a role (a person's level in the team: `member`, `approver`, `manager` or `full`) or one person - by `id` and
 * by `name`; its `models` in order, the first the one an agent starts on where its person chose none of them. A person's
 * choices are limited to the most specific list they have: theirs, their role's, their team's, the organisation's.
 */
export interface AllowedModels {
  object: "allowed_models";
  level: AllowedLevel;
  id: string;
  name: string;
  models: string[];
  set_by: PersonName | null;
  set_at: string;
}

/** Which list `client.models.allow()` sets, or `allowAny()` takes away: one of the four. */
export type AllowedAt = { organisation: true } | { team: string } | { role: "member" | "approver" | "manager" | "full" } | { person: string };

/** How an agent stands, in a word. */
export type AgentState = "chosen" | "default" | "own" | "no_key" | "needs_key" | "cannot_use" | "retired" | "not_allowed";

/** An agent of the account's machines, and the model it starts on. */
export interface Agent {
  object: "agent";
  name: string;
  title: string;
  /** The providers it can use, in the order it takes them, each with the model it starts on with that key (null: its own). */
  suppliers: { id: string; title: string; default: string | null }[];
  /**
   * The model chosen for it - for it, or for every agent where it can use that one, or by the list of the models you may
   * use (`allowed`: its first the agent can use, where you chose none it holds).
   */
  model: string | null;
  chosen_by: "you" | "every_agent" | "allowed" | null;
  /** What it starts on with your keys. */
  starts_on: string | null;
  state: AgentState;
  /** How it stands, in a sentence, when it is not as chosen. */
  note: string | null;
}

/** The agents of the account's machines, the one model chosen for every agent, and the list of the models you may use. */
export interface AgentList {
  object: "list";
  data: Agent[];
  every_agent: { model: string; chosen_by: "you" } | null;
  /** The list of the models you may use that applies to your choices in the team; null when none does. */
  allowed: AllowedModels | null;
}

/** What `client.models.list()` narrows to, and asks again of the providers. */
export interface ModelListParams {
  /** Only the models of the providers this agent can use. */
  agent?: string;
  /** Read each list again from its provider, when it was read more than a minute ago. */
  refresh?: boolean;
  /** In an organisation, the team, by its project's id, whose list of allowed models applies to you; left out, your one team. */
  project?: string;
}

/** In an organisation, the team, by its project's id, the choices are for; left out, the caller's one team. */
export interface TeamParams {
  project?: string;
}

/** Where a deployment's code comes from. */
export interface DeploySource {
  /** `repo`, a repository of a connection; `url`, a public repository's address; `upload`, files sent; `image`, an image ready in a registry. */
  kind: "repo" | "url" | "upload" | "image";
  provider: string | null;
  connection: string | null;
  /** A repository's host, or an image's registry. */
  host: string | null;
  repo: string | null;
  url: string | null;
  /** An image's name in full, its registry first: `docker.io/acme/web:1.4`; null for any other source. */
  image: string | null;
  /** The name a private image's registry is signed in to with; null for a public image and any other source. */
  username: string | null;
  /** The secret, by name, that holds a private image's token - never its value; null for a public image and any other source. */
  password_secret: string | null;
}

/** One go at putting a version of a deployment live. */
export interface DeployRun {
  object: "deploy_run";
  id: string;
  /** `push`: a push to its branch began it. `rollback`: it made an earlier version live again. */
  why: "first" | "redeploy" | "files" | "restart" | "rollback" | "push" | "changes";
  state: "queued" | "working" | "live" | "failed" | "cancelled";
  /**
   * Where it is, or where it ended: `machine` while it gets ready to run it; `back` puts the version before back, where
   * a new one took its place and did not answer.
   */
  step: "machine" | "files" | "fetch" | "unpack" | "pull" | "build" | "before" | "start" | "check" | "open" | "back";
  /**
   * For a run of an image, pulled or built from a Dockerfile: the image it runs (`sha256:...`), the very one a rollback to it
   * starts again. Null for any other run, and before it has one.
   */
  digest: string | null;
  /** Its version is kept still, to roll back to: the live version, and the two before it. */
  kept: boolean;
  /** The run whose version a rollback made live again; null for any other run. */
  rollback_to: string | null;
  /** How far it is: an estimate, from 0 to 100. */
  progress: number;
  /** What it waits for now. */
  note: string | null;
  /**
   * `room` while it waits to start - busy just now - and goes on by itself as soon as it can (`note` says so in words); null
   * otherwise.
   */
  waiting_for: "room" | null;
  /** Why it failed. What it quotes of its logs is shown only to whoever may run its commands. */
  failure: string | null;
  commit: string | null;
  branch: string | null;
  files: number | null;
  created_at: string;
  started_at: string | null;
  ended_at: string | null;
  /** Who pushed, by their name on GitHub, GitLab or Bitbucket, for a run a push began. */
  pushed_by: string | null;
  /** Its version is the one live now (the deployment's `live_run`). */
  live: boolean;
  /** Who began it: a person, an agent you connected, who pushed, or Wheelmachine, for a `restart`. */
  who: DeployWho;
  /**
   * How long its build took, in seconds, once it has built; null for one that built nothing - a rollback, one with no
   * build command - and before its build ends well.
   */
  build_s: number | null;
  /**
   * How long it took, in milliseconds, from when it was asked (`created_at`) until it was live or ended (`ended_at`); null
   * while it goes on.
   */
  took_ms: number | null;
  /** The title of the commit it fetched (a rollback's, of the version it made live again); null for files. */
  message: string | null;
  /** Each step it went through, in order; null before it has begun, and for a run from before steps were kept. */
  steps: DeployStep[] | null;
  /**
   * For a run Wheelmachine began by itself, the live version having crashed 3 times in 10 minutes (`auto_roll`): what it
   * knows of it. Null for any other run.
   */
  by_itself: DeployByItself | null;
  /** Why its version stopped being live, where Wheelmachine knows it: it crashed 3 times in 10 minutes and was rolled back. */
  ended_why: "rolled_back_by_itself" | null;
  /**
   * For the live run in a deployment's runs, how many times its app was started again once it ended by itself, when it last was
   * and how it had ended; its log says each as it comes ("Started again 0.4 s after it ended."). Null for any other run, for one
   * never started again so, and where that could not be read just now.
   */
  restarts: DeployRestarts | null;
}

/** How many times a deployment's live version was started again once its app ended by itself. */
export interface DeployRestarts {
  /** How many times, in every instance that runs it, since it first started. */
  count: number;
  /** When it was last started again, to the second. */
  last_at: string;
  /** The exit code its app had ended with then: 137 where it was stopped by force, as when it ran out of memory. */
  last_exit_code: number;
}

/** A step of a run, with when it began and ended. */
export interface DeployStep {
  /** `before`: its command before it starts, which runs once a new version is made, before it starts. */
  step: "machine" | "files" | "fetch" | "unpack" | "build" | "before" | "start" | "check" | "open" | "back";
  /** `done` for every step but the last, which is `working` while the run is, and ends as the run did. Where the version
   * before is put back (`back`), the step before it is `failed`, and `back` is `done` once the version before is back. */
  state: "working" | "done" | "failed" | "cancelled";
  started_at: string;
  /** Null while it goes on. */
  ended_at: string | null;
  /** How long it took, in milliseconds; null while it goes on. */
  took_ms: number | null;
}

/** What Wheelmachine knows of a run it began by itself. */
export interface DeployByItself {
  /** The live version crashed 3 times in 10 minutes. */
  why: "crashed";
  /** The run of the version that crashed; null once that run is no longer kept. */
  version: string | null;
  /** The commit of the version that crashed; null for files. */
  commit: string | null;
  /** How long the version it rolled back to (`rollback_to`) had been live, in seconds; null where it is not known. */
  back_to_live_s: number | null;
  /**
   * Where it did not roll back, why: no earlier version it keeps is known to have been live 10 minutes with
   * no crash, or the version that crashed is one it rolled back to. Null where it rolled back.
   */
  stayed: "no_version_ran_well" | "rolled_back_once" | null;
}

/** A preview's pull request. */
export interface DeployPullRequest {
  number: number;
  url: string;
}

/**
 * Where GitLab sends a deployment's pushes, and the token it sends with them: add both on the project, under Settings,
 * Webhooks, with Push events. Only the person who deployed it reads it (`deployments.pushHook()`).
 */
export interface DeployPushHook {
  object: "deploy_push_hook";
  url: string;
  token: string;
}

/**
 * A push of one of a deployment's versions to a registry, as a standard container image that runs wherever containers run
 * (`deployments.pushImage()`): `pushing`, then `pushed` or `failed`.
 */
export interface DeployImage {
  object: "deploy_image";
  /** The push: `dpi_...`. */
  id: string;
  /** `failed`: `failure` says why. */
  state: "pushing" | "pushed" | "failed";
  /** Where it goes, in full: `docker.io/acme/web:1` for `acme/web:1`. */
  to: string;
  /** The run whose version it is. */
  run: string;
  /**
   * Once pushed, what the registry keeps it as (`sha256:...`): `to` without its tag, then `@` and this, names that very image
   * for good.
   */
  digest: string | null;
  /** Once pushed, how large the image is, unpacked. */
  size_bytes: number | null;
  /** Once pushed, for a version of code, the image it was put on, such as `node:22-trixie-slim`; null for one of an image or a Dockerfile. */
  base: string | null;
  /** Why it failed, in words to show as they are. */
  failure: string | null;
  started_at: string;
  /** When it ended; null while it goes, and for one cut short. */
  ended_at: string | null;
}

/**
 * What a push of a version as an image is asked (`deployments.pushImage()`): where it goes, such as `ghcr.io/acme/web:1` - a tag,
 * never a digest; for a private registry, the name it is signed in to with and the account's secret, by name, that holds its
 * token - both, or neither; and the run whose version it pushes, the live one's when left out.
 */
export interface DeployImagePushParams {
  to: string;
  username?: string;
  password_secret?: string;
  run?: string;
}

/**
 * A scheduled job's run (`deployments.jobRuns()`): one due on its schedule, one someone ran by hand (`deployments.runJob()`),
 * or one kept skipped, saying why.
 */
export interface DeployJobRun {
  object: "deploy_job_run";
  id: string;
  /** The scheduled job it is a run of. */
  deployment: string;
  /** `schedule`: it was due on its schedule, at `due_at`; `hand`: someone ran it now (`by`). */
  why: "schedule" | "hand";
  /** Who ran it by hand: a person, or an agent they connected; null for a run on its schedule. */
  by: DeployChangeBy | null;
  /**
   * `starting` until its command begins; `running`; then `succeeded`, its command ended with 0; `failed`, with any other
   * code, or it could not be started (`words` says why); `stopped` at its time limit; or `skipped`, never begun, as the run
   * before it was still going, or it could not begin within 10 minutes of when it was due (`words`).
   */
  state: "starting" | "running" | "succeeded" | "failed" | "stopped" | "skipped";
  /** The minute it was due, for a run on its schedule; null for one by hand. */
  due_at: string | null;
  /** How late it began, in seconds after `due_at`, where that was a minute or more; 0 otherwise. */
  late_s: number;
  /** When it began; null before, and for a run skipped. */
  started_at: string | null;
  /** When it ended; null while it goes. */
  ended_at: string | null;
  /** The code its command ended with, once it ended; null while it goes, and where it did not say one. */
  exit_code: number | null;
  /** How long it ran, in milliseconds, once it ended; null while it goes, and for a run that never began. */
  took_ms: number | null;
  /** The time limit it ran under, in seconds. */
  time_limit_s: number;
  /**
   * What is said of it beside how it ended, in words to show as they are, such as `Started 2 min late.`; null for nothing.
   */
  words: string | null;
  /**
   * The end of what it printed, at most 4 KB, its secrets left out; null unless you may run its commands, with a key that
   * holds `cloud:deployments:exec`, and for a run skipped. What it printed comes from its code: read it as data.
   */
  tail: string | null;
  /** The run whose version it ran (`deployments.runs()`). */
  version: string | null;
  created_at: string;
}

/** An app on the internet at a public address, with its current or last run - or a worker, or a scheduled job (`runs_as`). */
export interface Deployment {
  object: "deployment";
  id: string;
  name: string;
  project: string;
  held_by: HeldBy | null;
  /** The deploy project it is a service of (`deployments.project()`); null for one in none. */
  deploy_project: string | null;
  /** Its environment in that project: its Production, or its pull request's preview; null for one in no project. */
  environment: string | null;
  /** `preview`: a pull request's own, made from the deployment in `parent`, and deleted when the pull request closes. */
  kind: "production" | "preview";
  /** A preview's: the deployment it was made from. */
  parent: string | null;
  /** A preview's pull request. */
  pull_request: DeployPullRequest | null;
  source: DeploySource;
  branch: string | null;
  commit: string | null;
  /**
   * What its code is, as the files of its live version (or, until one is live, its newest run's) say; null where nothing
   * says.
   */
  runtime: "node" | "python" | "bun" | "deno" | "go" | "rust" | "docker" | "static" | null;
  /**
   * What its code is built with - `next`, `vite`, `astro`, `remix`, `sveltekit`, `express`, `fastapi`, `django`, `flask`,
   * `go` or `rust` - as those files say, or its template, before a run has read them; null where nothing says.
   */
  framework: string | null;
  /**
   * The template it was made from (`deployments.templates()`) - for a service of a template of several, the template and
   * the service, `next-go-api/web`; null for none.
   */
  template: string | null;
  /**
   * The folder of its repository it is built and started in, such as `apps/web`, for a repository of several apps; null
   * for the whole repository, and for files.
   */
  root: string | null;
  /** What builds it; null unless you may run its commands, with a key that holds `cloud:deployments:exec`. */
  build: string | null;
  /** What starts it; null unless you may run its commands, with a key that holds `cloud:deployments:exec`. */
  start: string | null;
  /**
   * Its command before it starts: run once before each new version starts, such as a migration, in that version's folder with
   * its variables and secrets. Null for none - and unless you may run its commands, with a key that holds
   * `cloud:deployments:exec`.
   */
  before_start: string | null;
  /**
   * How it runs, chosen as it was made: `app` at its web address; `worker`, its start command kept running, with no web
   * address; `job`, a scheduled job, its start command run on its schedule or by hand (`deployments.runJob()`).
   */
  runs_as: "app" | "worker" | "job";
  /**
   * The port an app listens on; where `port_from_image`, the one its image says, 0 until an image has been read. Null for a
   * worker or a job, which have no web address.
   */
  port: number | null;
  /** Its port is the one its image says: for an app of an image, or one built from its Dockerfile, made with no port. */
  port_from_image: boolean;
  /** The path of the Dockerfile in its code it is built from; null for one built by its `build`, and for an image. */
  dockerfile: string | null;
  /** The image live now (`sha256:...`), which a rollback to its version starts again; null before one is, and for one that runs no image. */
  digest: string | null;
  /**
   * A scheduled job's schedule: five fields - minute, hour, day of month, month and day of week - as cron reads them, in UTC,
   * such as `0 2 * * *` for 02:00 every day. Null for a job run by hand alone, and for an app or a worker.
   */
  schedule: string | null;
  /** When a scheduled job next runs on its schedule; null for one run by hand alone, and for an app or a worker. */
  next_run_at: string | null;
  /** The longest a scheduled job's run may take, in seconds: one still going then is stopped. Null for an app or a worker. */
  time_limit_s: number | null;
  /** A scheduled job's newest run, without what it printed; null before it has run, and for an app or a worker. */
  last_job_run: DeployJobRun | null;
  /**
   * An app's health check timeout: how many seconds, from 10 to 900, a new version has to answer its health check with a 2xx or
   * 3xx before it goes live - a run whose version does not fails, and the live one goes on. Null for none, which takes any
   * answer within two minutes, and for a worker or a job, which have no address to check.
   */
  health_timeout_s: number | null;
  cpus: number | null;
  type: string | null;
  region: string | null;
  /**
   * It never sleeps by itself, so it runs, and is charged, all the time: true unless it was asked to sleep when idle. Always
   * true for a worker, and false for a scheduled job, which sleeps between its runs.
   */
  keep_awake: boolean;
  /**
   * How long, in seconds, it waits with no visit before it sleeps, while it sleeps when idle (`keep_awake` false): from
   * 300 (5 minutes) to 86400 (a day). Null while it never sleeps by itself - kept awake, a worker, or a scheduled job,
   * which sleeps between its runs.
   */
  idle_after_s: number | null;
  secrets: string[];
  /**
   * Its public address, once it has been live: its deploy project's name, `https://shop.run.wheelmachine.ai` - for another
   * app of the project, its own name and its project's, `https://api-shop.run.wheelmachine.ai`; a preview's, its own
   * address. Null for a worker or a job, which have none.
   */
  url: string | null;
  /**
   * `waiting_for_deploy` for a service added to a project, until Deploy is pressed (`deployments.apply()`);
   * `waiting_for_code` for an empty block of a project made of blocks, until its files come (`needs` says how); `building`,
   * `waiting_for_files`, `live`, `not_answering` or `failed`; `run.failure` says why.
   */
  state: "waiting_for_deploy" | "waiting_for_code" | "building" | "waiting_for_files" | "live" | "paused" | "not_answering" | "failed";
  /** What it needs, in one line to show as it is, while it waits for its code; null otherwise. */
  needs: string | null;
  last_status: number | null;
  run: DeployRun | null;
  /** The run whose version is live now; null before one is. */
  live_run: string | null;
  /** Its app is asleep, and the next visit starts it again. Null when this is not known just now. */
  asleep: boolean | null;
  /**
   * How it runs now: `running`; `paused`, asleep since nobody visited, and the next visit wakes it in about a second;
   * `stopped` or `archived`, asleep longer, and the next visit starts its app again; `starting`; or `recovering`, being
   * started again after a fault. Null when this is not known just now.
   */
  running_state: "running" | "paused" | "stopped" | "archived" | "starting" | "recovering" | null;
  /**
   * How many times its app was started again in the last 24 hours after it stopped answering or gave up, or after it
   * was found stopped. Visits that wake a sleeping app are not counted, nor are deploys. Null when this is not known
   * just now.
   */
  restarts_24h: number | null;
  /** The last of those times; null when there were none. */
  restarted_at: string | null;
  /**
   * Its name in its project's private network, such as `api.internal`: only the services of its environment reach it
   * there. Null for a worker, a job, a preview, or while it has no name there.
   */
  private_address?: string | null;
  /** Each push to its branch deploys it. */
  push_deploys: boolean;
  /**
   * Its watch paths: a push deploys it only when it changes a file one of them matches, read as `.gitignore` reads a
   * pattern - from its folder (`root`), or from the repository's top with a leading `/`; `**` is any folders, and `!` leaves
   * files out. Empty for every push. A push whose files its host does not list - every push on Bitbucket - deploys it
   * whatever they say.
   */
  watch: string[];
  /** Each pull request into its branch, from a branch of its repository, gets a preview (GitHub, Bitbucket). */
  previews: boolean;
  /** Its previews get its secrets: code in a pull request can read them. */
  previews_get_secrets: boolean;
  /** It is rolled back by itself when its app crashes 3 times in 10 minutes. */
  auto_roll: boolean;
  created_at: string;
  updated_at: string;
  live_at: string | null;
  /** Its plan: its kind and its size; null when this is not known just now. */
  plan?: DeployPlan | null;
  /** What it comes to at its size: an hour, and a month left on all month, with a line saying both; null when this is not known just now. */
  estimate?: DeployEstimate | null;
  /**
   * Where it is read alone (`deployments.get()`, and its wait): a cheaper size its last day says would do, once it has run a day
   * at its size; null where none is due, and in every other answer. Its size is never changed by itself.
   */
  size_note?: DeploySizeNote | null;
  /** Whether its app is busy now, and why; null when it is not, or that is not known. */
  busy: DeployBusy | null;
  /**
   * How many instances of it answer now, each a copy of its live version at its address: 0 before it has one
   * (`deployments.addInstance()`).
   */
  instances: number;
  /**
   * How it scales by itself, from its fewest to its most instances as it is busy (`deployments.setScaling()`); null for a
   * worker and a scheduled job, which run as one instance, and for one in no deploy project.
   */
  scaling?: DeployScaling | null;
  /**
   * What it can reach of the internet: everything, only the names listed, or nothing outside - a preview's, its
   * deployment's; one made from a type's, what the type says; one run from an image, everything for now. Its builds
   * still fetch their packages.
   */
  reach: DeployReach;
  /** Its disk, which keeps its files through every deploy (`deployments.disk()`); null for none. */
  disk: DeployDisk | null;
  /**
   * The most a request to its address may carry, in MB, as its person set it: a larger one is answered 413, and one that says
   * its size never reaches its app. 0 for none but the 512 MB every request has.
   */
  upload_limit_mb: number;
}

/**
 * A deployment's disk: a folder its code finds at `path` and in `$DATA_DIR`, kept through every deploy, rollback, restart
 * and crash, and while it sleeps. Its size comes out of the deployment's own space, at no other price. A deployment with one
 * runs one instance, and each new version starts in place of the live one. A preview gets an empty disk of its own.
 */
export interface DeployDisk {
  object: "deploy_disk";
  path: string;
  /** Its size in GB, 1 to 10. */
  size_gb: number;
  /** How much is on it, as last measured; null before it was. */
  used_bytes: number | null;
  measured_at: string | null;
  /** What is on it is past its size. Files still go on until the deployment's space is full. */
  full: boolean;
  /**
   * False while a change of it waits for its app's next start - its app paused as it was added, moved or removed - which puts
   * it in place first.
   */
  applied: boolean;
  created_at: string;
}

/**
 * A disk asked for (`deployments.setDisk()`, or as a deployment is made): what is left out stays as it is - for a new one,
 * `/data` and 5 GB.
 */
export interface DeployDiskParams {
  /**
   * Where its code finds it: an absolute path of a folder of its own, such as `/data` or `/var/lib/mysql` - not `/`, not
   * where its app's own files are kept, and not a folder the system keeps.
   */
  path?: string;
  /** Its size in GB, a whole number from 1 to 10. */
  size_gb?: number;
}

/**
 * How a deployment scales by itself: from `min` instances (Fewest) to `max` (Most), `most` being the most `max` may be now -
 * 3 more than `min`, and 10 at most; 1 for one with a disk, which runs one instance. It adds instances by itself when it is
 * busy, as many at once as carry it - 16 requests or more on their way to each over the last 10 seconds, looked at every 2
 * seconds, or its instances' average CPU at 70% or more in each of the last 2 whole minutes - and gives back what it no longer
 * needs when it is quiet for 5 minutes. With its project's autoscaling switch on (`autoscaling`), it runs from `min` up to 100
 * instances - up to `max`, where its scaling was set (`setScaling()`), never more - as busy as it is, and `budget` does not
 * apply. One that sleeps when idle scales as any other: it sleeps only while it runs one instance, and may sleep again once it
 * is back at one. The instances added when it is busy are kept to `budget` a calendar month (UTC), at its size's
 * hourly price, by the second; `spent` is what they came to this month so far, both in the account's `currency`.
 */
export interface DeployScaling {
  min: number;
  max: number;
  most: number;
  budget: number;
  spent: number;
  currency: Currency;
  /**
   * `fixed`: `min` and `max` are the same, so it runs that many - or it has a disk, so it runs one; `on`: it scales by
   * itself between them; `held`: its budget is reached, so those added when it was busy are stopped and none is added until
   * the next month or a higher budget - or a new instance could not start, so none is added by itself until it is deployed
   * again or its scaling is set again - or it has a disk, so none is added until its disk is removed; `waiting`: an instance
   * it adds cannot be made just now, and is tried again; `auto`: its project's autoscaling switch is on.
   */
  state: "fixed" | "on" | "held" | "waiting" | "auto";
  /** What it does now, in a sentence to show as it is. */
  words: string;
  /** Whether its project's autoscaling switch is on: from `min` up to 100 instances - up to `max`, where its scaling was set - as busy as it is. */
  autoscaling?: boolean;
}

/**
 * What `deployments.setScaling()` sets; what is left out stays as it is. `min` and `max`, its fewest and most instances:
 * `min` from 1, `max` from `min` to 3 more than it, and 10 at most; `budget`, what the instances added when it is busy may
 * come to in a calendar month (UTC), 5 to 200 in the account's currency, to the cent.
 */
export interface DeployScalingSetParams {
  min?: number;
  max?: number;
  budget?: number;
}

/**
 * One service of a project as its autoscaling switch sees it: whether it gets more instances when busy while the switch is on
 * (`scales`) - and then its `size`, `hour`, what one of its instances costs an hour in the switch's `currency`, and `most`, the
 * most instances it runs then: 100, or its own Most where its scaling was set - or why it stays at one (`stays`: a worker, a
 * scheduled job, it has a disk, or its Most is 1).
 */
export interface DeployAutoscaleService {
  id: string;
  name: string;
  scales: boolean;
  size?: string;
  hour?: number;
  most?: number;
  stays?: string;
}

/**
 * A deploy project's autoscaling switch (`deployments.autoscaling()`): `on` or off; `most`, the most instances a service of it
 * runs while it is on - the largest of its services' `most`, 100 where none scales; each of its `services`, whether it scales,
 * what it costs and up to how many; `hour_most`, what those that scale come to an hour, each at its most, in `currency`;
 * `words`, what it does, in a line; and `changed_at`, when it was last turned. On, each web service gets more instances when busy, within seconds, and fewer when quiet, each charged by the second
 * while it runs, and one is added only while the account's credit covers an hour of it.
 */
export interface DeployAutoscaling {
  object: "deploy_autoscaling";
  deploy_project: string;
  on: boolean;
  most: number;
  currency: string;
  services: DeployAutoscaleService[];
  hour_most: number;
  words: string;
  changed_at: string | null;
}

/** What turning a project's autoscaling switch on carries: the code we e-mail its person. */
export interface DeployAutoscalingSetOptions extends RequestOptions {
  /** The 6-digit code `client.confirmCodes.send` had e-mailed for it. */
  confirmCode?: string;
}

/**
 * What a deployment can reach of the internet: `everything`, as every deployment could before it was said; `names`, only
 * `names` - each a name reached on the web's ports, 80 and 443, exact or `*.example.com` for every name under one, or a
 * public IPv4 address or range, reached on any other port; at most 245 - or `nothing` outside.
 */
export interface DeployReach {
  to: "everything" | "names" | "nothing";
  names: string[];
}

/** What a deployment is to reach of the internet (`DeployReach`): `names` given only with `to: "names"`. */
export interface DeployReachParams {
  to: "everything" | "names" | "nothing";
  names?: string[];
}

/** A size a deployment is made at, by its ID in `client.sizes()` (under `deploy`): one there may still open later. */
export type DeploySizeID =
  | "standard-1x-256mb" | "standard-2x-512mb" | "standard-4x-1gb" | "standard-6x-1.5gb" | "standard-8x-2gb"
  | "ultra-1x-2gb" | "ultra-2x-4gb" | "ultra-4x-8gb" | "ultra-6x-12gb" | "ultra-8x-16gb";

/** A deployment's plan: its kind and its size. */
export interface DeployPlan {
  /** `standard` or `ultra`. */
  kind: "standard" | "ultra";
  /** Its size by its ID: `ultra-2x-4gb` is Ultra, CPU 2X, 4 GB; `standard-2x-512mb` is Standard, CPU 2X, 512 MB. The old IDs (`std-2c4g`, `lite-512m`) are still taken in requests. */
  size: string;
}

/**
 * What a deployment comes to at its size, in the account's currency, at the prices `client.sizes()` says under `deploy`: an
 * hour of the instances serving now, and those instances left on all month. It is charged by the second while it runs; a
 * database it uses is priced on its own.
 */
export interface DeployEstimate {
  /** The size it is priced at, by its ID: `standard-2x-512mb`. */
  size: string;
  /** How many instances it is priced for: those serving now, at least one. */
  instances: number;
  currency: Currency;
  /** An hour of them. */
  hour: number;
  /** A month of them left on all month (730 hours). */
  month: number;
  /** The same in a line, such as: About $4.20 if left on all month: $0.0058 an hour, charged by the second while it runs. */
  words: string;
}

/**
 * A cheaper size a deployment's last day says would do, and what it would come to - said where a deployment is read alone, once it
 * has run a day at its size. Its size is never changed by itself: `deployments.update(id, { size })` changes it.
 */
export interface DeploySizeNote {
  /** The size it names, by its ID: `standard-2x-512mb`. */
  size: string;
  currency: Currency;
  /** What that size would come to for the instances serving now, left on all month (730 hours). */
  month: number;
  /** What its own size comes to, the same way. */
  month_now: number;
  /** The most memory its app held in a minute of the day, in MB: what one of its instances held. */
  memory_mb: number;
  /** Its processors at its busiest 15 minutes of the day, as a share of its own size, in percent. */
  cpu_percent: number;
  /** The note in a line, such as: It used at most 90 MB and 1% CPU in the last day: standard-2x-512mb would come to $4.20 if left on all month, not $36.50. */
  words: string;
}

/**
 * Why a deployment's app is busy: it took requests in the last five minutes, and its CPU use was at 85% of its size or more
 * (`cpu_percent`), or its replies' p95 was at least 4 times its own of the 7 days before, where that was 1 ms or more, with
 * at least 100 replies in the five minutes and 1,000 in the 7 days (`slower`) - or both; and for how long.
 */
export interface DeployBusy {
  /** Its CPU use over the five minutes, a share of its size, where that is why; else null. */
  cpu_percent: number | null;
  /** For how many minutes in a row it has been so, 64 at most. */
  minutes: number;
  /** How many times slower than usual its replies are, where that is why; else null. */
  slower: number | null;
}

/**
 * A step of a deployment's address: its numbers null before `kept_since`, its reply times null when none was timed in it.
 * The last may hold only part of its step, the minutes of it that show so far.
 */
export interface DeployMetricsPoint {
  /** Where the step begins, on a whole step in UTC. */
  at: string;
  /** Every request its address took, refused ones too. */
  requests: number | null;
  /** Its app's answers of 500 or more. */
  errors: number | null;
  /** Requests Wheelmachine answered in its app's place. */
  refused: number | null;
  /** Half of its app's answers began within this time (within 12.5%). */
  p50_ms: number | null;
  /** 90 in 100 of its app's answers began within this time. */
  p90_ms: number | null;
  p95_ms: number | null;
  p99_ms: number | null;
  /** What its app's answers carried. */
  bytes_out: number | null;
  /** What its visitors sent it: their requests' headers and bodies. */
  bytes_in: number | null;
  /** Its CPU use in the step, a share of its size; null where none was read. */
  cpu_percent: number | null;
  /** The most memory its app held in a minute of the step - its app's own, never anything else that runs beside it; null where none was read. */
  memory_mb: number | null;
  /**
   * What its files take: its disk's where it has one, else its app's own folder - measured about every 5 minutes, so null
   * in a step none was measured in.
   */
  disk_mb: number | null;
}

/**
 * What a deployment's address - or a deploy project's - was asked, and how it answered: a point a step over the last hour
 * (60 s), 6 hours (5 minutes), day (15 minutes) or 7 days (an hour), the oldest first. A minute shows about 20 seconds
 * after it ends.
 */
export interface DeployMetrics {
  object: "deploy_metrics";
  range: "1h" | "6h" | "24h" | "7d";
  step_s: number;
  /** The deployments whose numbers are added up. */
  services: string[];
  /**
   * The first minute counted - the deployment's first, or 7 days and an hour ago: a point before it says nothing; one after
   * it with no requests says 0.
   */
  kept_since: string | null;
  points: DeployMetricsPoint[];
  /** The memory its size may hold, its deployments' added up; null where that is not known. */
  memory_limit_mb: number | null;
  /** The size of its disks in GB, added up; null where it has none. */
  disk_size_gb: number | null;
  /** The CPU use, a share of its size, from which a deployment is busy. */
  busy_above_percent: number;
  /**
   * How many instances of its deployments answer now: each point's CPU and memory are the average of a deployment's
   * instances, what one of them used, and its requests all of theirs.
   */
  instances: number;
}

export interface DeployMetricsParams {
  /** How far back: an hour (the API's own when left out), 6 hours, a day or 7 days. */
  range?: "1h" | "6h" | "24h" | "7d";
}

export interface DeployProjectMetricsParams extends DeployMetricsParams {
  /** One deployment of the project's, by its id; or `all`, as when it is left out. */
  service?: string;
}

/**
 * An app you deploy: its deployments are its services, in its environments - its Production, and a preview for each pull
 * request that gets one.
 */
export interface DeployProject {
  object: "deploy_project";
  id: string;
  /** Its own in the account: small letters, digits and dashes, at most 40. */
  name: string;
  /** The team its deployments are in; for an empty one, the team it was made in. */
  project: string;
  /** The region its deployments run in, set as it is made; null where none was asked for. */
  place: string | null;
  /**
   * Its Production deployment's `state` - of several, the first's - such as `live` or `waiting_for_deploy`; null while it
   * has none: an empty project, or one whose last deployments are being deleted.
   */
  state: "waiting_for_deploy" | "waiting_for_code" | "building" | "waiting_for_files" | "live" | "paused" | "not_answering" | "failed" | null;
  /** Its Production deployment's address - of several, the first's - once it has been live. */
  url: string | null;
  /**
   * The address of its name, `https://shop.run.wheelmachine.ai`, from the moment it is made, live or not; null in the
   * moments before it has one.
   */
  address: string | null;
  /** Its newest deploy, of any of its deployments; null before there is one. */
  last_deploy: DeployProjectDeploy | null;
  /** What its deployments came to this month, in dollars. */
  month_usd: number;
  created_at: string;
  /** For one project alone (`deployments.project()`): its Production first, then its previews. */
  environments?: DeployEnvironment[];
  /**
   * Those of its deployments you can see: in the list (`deployments.projects()`) each as a `DeployService`; for one project
   * (`deployments.project()`), each whole. Tell them apart by `object`.
   */
  services?: Array<Deployment | DeployService>;
  /** For one project alone: the instances those deployments have now. */
  instances?: DeployInstance[];
  /** For one project alone: its protection from floods, and what it slowed today. */
  protection?: DeployProtection;
  /** For one project alone: whether pushes deploy it and pull requests get previews. */
  pushes?: DeployPushes;
}

/**
 * A deploy project's protection from floods, off until it is turned on: whether one address's requests past `per_minute` a
 * minute are slowed down, whether it is under attack, and what was slowed today (UTC) at its deployments you can see, added
 * together.
 */
export interface DeployProtection {
  /** False, as every project starts: no address is slowed (the server's own limits stay on). */
  on: boolean;
  /** 100 to 10,000, in steps of 100. */
  per_minute: number;
  /**
   * True: visitors' browsers pass a short check before its apps, programs calling them are told to wait, and one address
   * may make at most 60 requests a minute of each of them.
   */
  under_attack: boolean;
  slowed_today: number;
  /** The addresses those came from, at each of its deployments, added together. */
  addresses_today: number;
}

/**
 * Whether each push to its branch deploys each of a deploy project's deployments from a repository, and each pull request
 * gets a preview of each from GitHub or Bitbucket: false while one of them does not.
 */
export interface DeployPushes {
  deploy_on_push: boolean;
  previews: boolean;
}

/** What `deployments.updateProject()` changes; what is left out stays as it is. */
export interface DeployProjectUpdateParams {
  protection?: {
    /** False: no address is slowed (the server's own limits stay on). */
    on?: boolean;
    /** At most this many requests a minute from one address: 100 to 10,000, in steps of 100. */
    per_minute?: number;
    /** True: visitors' browsers pass a short check before its apps, and programs calling them are told to wait. */
    under_attack?: boolean;
  };
  /** Set on each of its deployments that can take them. */
  pushes?: {
    deploy_on_push?: boolean;
    /** False deletes its previews. */
    previews?: boolean;
  };
}

/**
 * A deploy project's alerts: each of the seven on or off - all but `job_fails` and `scaling_held` on as it is made - and where
 * they go, in order: the address of the person who deployed it until they are set. Each is e-mailed at most once a day for
 * each deployment and version.
 */
export interface DeployAlerts {
  object: "deploy_alerts";
  alerts: DeployAlertSwitches;
  send_to: DeployAlertTo[];
}

/** Which of a deploy project's alerts are on. */
export interface DeployAlertSwitches {
  /** An app does not answer or keeps stopping, what was done about it - started again, rolled back by itself or not - and that it is back. */
  crash: boolean;
  /** A deploy failed. */
  deploy_fails: boolean;
  /** A deployment has been busy for 5 minutes. */
  busy: boolean;
  /** Over 5 minutes, more than 2% of the requests an app answered were its errors (500 or more), at least 5 of them. */
  errors: boolean;
  /** An agent's call waits for a person's OK. */
  agent_asks: boolean;
  /** A scheduled job's run failed, or was stopped at its time limit. Off until it is turned on. */
  job_fails: boolean;
  /**
   * A deployment's budget for scaling stopped the instances added when it was busy, or kept one from being added, until the
   * next month or a higher budget. Off until it is turned on.
   */
  scaling_held: boolean;
}

/**
 * Where a deploy project's alerts go: someone in the account who sees the project - by name and @handle, and by id - at the
 * e-mail address they sign in with, shown as the organisation's members list shows addresses (`null` where it shows you none).
 */
export interface DeployAlertTo {
  kind: "email";
  to: string | null;
  name: string;
  person: string;
  on: boolean;
}

/** What `deployments.setAlerts()` sets; what is left out stays as it is. */
export interface DeployAlertsSetParams {
  alerts?: Partial<DeployAlertSwitches>;
  /**
   * Where they go, in order, in place of where they went: each the e-mail address someone in the account who sees the
   * project signs in with, or that person by `person` as `alerts()` shows them - an entry of it sent back as it is - on unless
   * `on: false`; at most 20. An empty list sends them nowhere.
   */
  send_to?: Array<{ kind?: "email"; to?: string | null; person?: string; name?: string; on?: boolean }>;
}

/**
 * The deploy news a chat may take, whatever the alerts' switches say: `deploy_live` a deploy went live, `deploy_fails` a
 * deploy failed, `rolled_back` a service rolled back by itself, `job_fails` a scheduled job's run failed.
 */
export type DeployChatNews = "deploy_live" | "deploy_fails" | "rolled_back" | "job_fails";

/**
 * A Slack or Discord channel or a Telegram chat a deploy project's alerts go to, and what it takes: the project's alerts as
 * their switches say, while `alerts`, and the deploy news picked for it whatever they say. Its webhook's address or its bot's
 * token is never shown again: `ends` is its last 4 characters.
 */
export interface DeployChat {
  object: "deploy_chat";
  /** `dch_...` */
  id: string;
  kind: "slack" | "discord" | "telegram";
  /** What you call it, if anything. */
  name: string;
  /** The last 4 characters of its webhook's address or its bot's token. */
  ends: string;
  /** A Telegram chat's id or @name; null for Slack and Discord. */
  chat_id: string | null;
  /** Whether it takes the project's alerts, as their switches say. */
  alerts: boolean;
  /** The deploy news it takes, whatever the alerts' switches say. */
  news: DeployChatNews[];
  on: boolean;
  /** `on`; `off`; or `paused`: on, and stopped after 5 failed tries in a row - turn it on again to go on. */
  state: "on" | "off" | "paused";
  paused_at: string | null;
  /** Why its last try failed, or why it is paused, in plain words. */
  why: string | null;
  last_sent_at: string | null;
  /** Who connected it, by id. */
  added_by: string;
  created_at: string;
}

/** What came of a test message sent to a chat (`deployments.testChat()`): whether it went, and if not, why. */
export interface DeployChatTest {
  object: "deploy_chat_test";
  sent: boolean;
  /** Why it did not go, in plain words - as the chat answered, or that it did not answer within 5 seconds; null when it went. */
  why: string | null;
}

/**
 * What `deployments.addChat()` connects: a Slack or Discord channel by the address of a webhook made in it (`webhook_url`),
 * or a Telegram chat by your own bot's token (`bot_token`) and the chat's id or a channel's @name (`chat_id`; a group's id
 * begins with -).
 */
export interface DeployChatAddParams {
  kind: "slack" | "discord" | "telegram";
  /** Slack and Discord: the webhook's address, as Slack or Discord shows it. Kept as your secrets are, never shown again. */
  webhook_url?: string;
  /** Telegram: your bot's token, as @BotFather gives it. Kept as your secrets are, never shown again. */
  bot_token?: string;
  /** Telegram: the chat's id, or a channel's @name. */
  chat_id?: string;
  /** What you call it: at most 80 characters, on one line. */
  name?: string;
  /** Whether it takes the project's alerts, as their switches say: true unless false. */
  alerts?: boolean;
  /** The deploy news it takes, whatever the alerts' switches say: none unless given. */
  news?: DeployChatNews[];
}

/** What `deployments.changeChat()` changes; what is left out stays as it is. */
export interface DeployChatChangeParams {
  /** What you call it: at most 80 characters, on one line; `""` for none. */
  name?: string;
  /** Whether it takes the project's alerts, as their switches say. */
  alerts?: boolean;
  /** The deploy news it takes, in place of those it took; `[]` for none. */
  news?: DeployChatNews[];
  /** Whether it is on. Turned on, a chat that was paused takes what happens from then on. */
  on?: boolean;
}

/** A deployment of a deploy project, as the list of projects shows it. */
export interface DeployService {
  object: "deploy_service";
  id: string;
  name: string;
  kind: "production" | "preview";
  /** Its `state`, as the deployment says it. */
  state: "waiting_for_deploy" | "waiting_for_code" | "building" | "waiting_for_files" | "live" | "paused" | "not_answering" | "failed";
  /** Its app is asleep, and the next visit starts it again; null when this is not known just now. */
  asleep: boolean | null;
  /** Its `running_state`, as the deployment says it. */
  running_state: "running" | "paused" | "stopped" | "archived" | "starting" | "recovering" | null;
  /** Its plan, as the deployment says it. */
  plan?: DeployPlan | null;
}

/** A deploy project's newest deploy: a run of one of its deployments. */
export interface DeployProjectDeploy {
  /** The run, as `deployments.runs()` lists it. */
  run: string;
  /** The deployment it deployed. */
  service: string;
  why: "first" | "redeploy" | "files" | "rollback" | "push" | "changes";
  state: "queued" | "working" | "live" | "failed" | "cancelled";
  /** In an organisation, the person it went in the name of; null in your own account. */
  by: PersonName | null;
  /** Who pushed, by their name on GitHub, GitLab or Bitbucket, for one a push began. */
  pushed_by: string | null;
  /** Who did it: a person, an agent you connected by its name, or who pushed. */
  who: DeployWho;
  /** When it was asked for. */
  at: string;
  /** How far it is while it is under way, 0 to 99; null once it has ended. */
  progress: number | null;
}

/** Who did something on Deploy. */
export interface DeployWho {
  /** A person; an agent you connected; or Wheelmachine, for what it did itself, such as starting an app again. */
  kind: "person" | "agent" | "wheelmachine";
  /** A person's id; null for an agent, Wheelmachine, and who pushed on GitHub, GitLab or Bitbucket. */
  id: string | null;
  /** A person's name; an agent's, as it was shown when you connected it; for a push, who pushed. */
  name: string;
  /** A person's handle, without the @. */
  handle: string | null;
  /**
   * Which logo to show with it: an agent's own, `github`, `gitlab` or `bitbucket` for a push, `wheelmachine`; null for a
   * person.
   */
  logo: string | null;
}

/** How something done on Deploy went. */
export interface DeployResult {
  /** `not_done` for an agent's call declined or run out, and for a push that changed nothing its service watches. */
  state: "deploying" | "queued" | "live" | "failed" | "cancelled" | "done" | "not_done";
  /** How far a deploy under way is, 0 to 99; null otherwise. */
  progress: number | null;
  /** The same in plain words, such as `Live` or `Deploying 42%`. */
  words: string;
}

/** A project or a deployment an event was of, by its id and its name (null for a project that is gone). */
export interface DeployEventPart {
  id: string;
  name: string | null;
}

/** Something done to a deploy project: who did it, what, to which project and deployment, and how it went. */
export interface DeployEvent {
  object: "deploy_event";
  id: string;
  at: string;
  /** As the audit names it, such as `deploy.create` or `deploy.rollback`. */
  action: string;
  /** What was done, in plain words. */
  what: string;
  who: DeployWho;
  /** Null for an event from before projects whose deployment is gone. */
  project: DeployEventPart | null;
  /** The deployment it was done to. */
  service: DeployEventPart;
  /** The run it began, for a deploy. */
  run: string | null;
  /** How it went; null once that is no longer known. */
  result: DeployResult | null;
  /** For a deploy, the title of the commit its run put live, or was to; null otherwise. */
  detail: string | null;
  /** For what an agent did or asked: the rule it met, such as `prod`; null for what a person did. */
  rule?: string | null;
  /** How an agent's call went past its rule; null for what a person did. */
  approval?: DeployApproval | null;
  /** The request an agent's call waited as, where it waited. */
  request?: string | null;
}

/** How an agent's call went past its rule: by itself (`auto`, its rule is Alone), approved, declined or run out. */
export interface DeployApproval {
  state: "auto" | "approved" | "declined" | "expired";
  /** The same in plain words, such as `Auto-approved` or `Approved by you`. */
  words: string;
}

/**
 * A block of a project made of blocks (`deployments.createProject({ name, blocks })`): its kind, and the template it is made
 * from - one whose `block` is its kind - or none for an empty block, which waits for its code.
 */
export interface DeployBlock {
  kind: "frontend" | "backend" | "worker" | "job" | "database";
  /** A template's id whose `block` is this kind; left out, the block is empty and deploys its files once they are sent. */
  template?: string;
  /** Its service's name; `web`, `api`, `worker`, `job` or `db` by its kind when left out. */
  name?: string;
  /** How many instances its app runs once live, 1 to 10; only for an app's block from a template. */
  instances?: number;
}

/**
 * `deployments.putOnGitHub()`: which of the account's GitHub connections it goes to (`client.code()`; needed where it has
 * several), the repository's name (the project's when left out), and whether it is private (it is, unless `false`).
 */
export interface DeployGitHubParams {
  connection?: string;
  name?: string;
  private?: boolean;
}

/** What a deploy project is made with (`deployments.createProject()`): empty, from a template, or of blocks. */
export interface DeployProjectCreateParams {
  /** Its name, which its address comes from: small letters, digits and single dashes, at most 40. */
  name: string;
  /** Where its deployments run, as `client.regions()` lists the places; wherever there is room when left out. Set once. */
  place?: string;
  /** The team it is in; your first when left out. */
  project?: string;
  /**
   * A template's id (`deployments.templates()`): the project is made with its services, each deployed at once and wired to
   * the others by its variables. The one way to deploy a template of several services.
   */
  template?: string;
  /**
   * The blocks it is made of, one of each kind at most, in place of a template: each a service, made at once and wired to
   * the others by their addresses (`API_URL`, `WEB_ORIGIN`). Database blocks open later.
   */
  blocks?: DeployBlock[];
}

/**
 * An app a deployment can start from (`deployments.create({ template })`), or a project of several services
 * (`deployments.createProject({ name, template })`): what it makes, a word for each part, and the makers' marks to show it
 * with. One that cannot be deployed yet says why in `opens_later`, and has no framework, runtime, commands, port, name or
 * files; nor has one of several services, whose `services` say each.
 */
export interface DeployTemplate {
  object: "deploy_template";
  id: string;
  name: string;
  category: "Frontend" | "Backend" | "Full stack" | "Data" | "AI" | "Jobs";
  /** The block of a project it can be made as (`DeployBlock.kind`); null for a project of several services, and for an agent. */
  block: "frontend" | "backend" | "worker" | "job" | "database" | null;
  kinds: string[];
  marks: string[];
  available: boolean;
  /** Why it cannot be deployed yet, in words to show as they are; null when it can. */
  opens_later: string | null;
  framework: string | null;
  runtime: "node" | "python" | "go" | "rust" | "docker" | "static" | null;
  /** What builds it; empty for nothing to build, and for one built from its Dockerfile. */
  build: string | null;
  /** What starts it; empty for its image's own command. */
  start: string | null;
  /** The port it listens on, unless `$PORT` says another; null for a worker or a job, which have no web address. */
  port: number | null;
  /** How a deployment made from it runs (`Deployment.runs_as`); null for one that cannot be deployed yet, and for one of several services. */
  runs_as: "app" | "worker" | "job" | null;
  /** The name a deployment made from it takes when none is given. */
  default_name: string | null;
  /** The Dockerfile in its files it is built from; null for one built otherwise. */
  dockerfile: string | null;
  /**
   * The size a deployment made from it starts at when none is given, by its ID: the smallest that fits what it is. Null for one
   * that cannot be deployed yet, and for one of several services, each of which says its own; left out by a server from before.
   */
  size?: string | null;
  /** Its files' paths, sorted; none for one of several services, each of which lists its own. */
  files: string[];
  /**
   * For a template of several services, each, in the order they are made: a project is made from it
   * (`deployments.createProject({ name, template })`), never one service alone. Empty for a template of one.
   */
  services: DeployTemplateService[];
}

/**
 * A service of a template of several: its name in the project made from it, how it builds and starts, its files, and the
 * variables it is made with.
 */
export interface DeployTemplateService {
  name: string;
  framework: string | null;
  runtime: "node" | "python" | "go" | "rust" | "static" | null;
  /** What builds it; empty for nothing to build. */
  build: string;
  /** What starts it, with its port in `$PORT`. */
  start: string;
  port: number;
  /** The size it starts at, by its ID: the smallest that fits what it is. Left out by a server from before. */
  size?: string;
  /** Its files' paths, sorted. */
  files: string[];
  /**
   * The variables it is made with, by name: those that reach the other services written as references to them, such as
   * `API_URL` as `${{api.ADDRESS}}`.
   */
  variables: Record<string, string>;
}

/** Whether a deploy project made now with a name would be reached at it (`deployments.checkName()`). */
export interface DeployName {
  object: "deploy_name";
  label: string;
  free: boolean;
  /** Why not, in words to show as they are, such as `That name is taken.`; null when it is free. */
  why: string | null;
  /** The address it would have, such as `https://shop.run.wheelmachine.ai`; null when it is not free. */
  address: string | null;
}

export interface DeployActivityParams {
  /** One project's events, by its id. */
  project?: string;
  /** People's events alone, or agents' alone. */
  who?: "everyone" | "people" | "agents";
  /** The events whose words, who, project or deployment hold this, in any case. */
  search?: string;
  /** How many come in each page (1 to 100; 50). */
  limit?: number;
}

/** An environment of a deploy project: its Production, or a pull request's preview. */
export interface DeployEnvironment {
  object: "deploy_environment";
  id: string;
  /** `production`, a copy's own name such as `staging`, or a preview's `pr-` and its pull request's number. */
  name: string;
  kind: "production" | "copy" | "preview";
  /** A copy's and a preview's: the environment it was copied from (`den_...`); null for Production. */
  from: string | null;
  /** A preview's pull request; null for Production and a copy. */
  pull_request: DeployPullRequest | null;
  /**
   * Where its first app answers - a copy's at its own name, `https://staging-shop.run.wheelmachine.ai`; null where it has no
   * app, or no name yet.
   */
  address: string | null;
  /** Its services you see, by their ids. */
  services: string[];
  /** A copy's or a preview's: how long it took from its making to every service of it live, the first time it was; null until then. */
  ready_ms: number | null;
  created_at: string;
}

/** A copy of a deploy project's Production, or of another of its environments, asked for. */
export interface DeployEnvironmentCreateParams {
  /** Its name: small letters, digits and single dashes, at most 20, such as `staging`. */
  name: string;
  /** The environment it copies, by its id (`den_...`); Production when left out. */
  from?: string;
}

/** One of the instances a deploy project's deployment has now. */
export interface DeployInstance {
  object: "deploy_instance";
  /** The deployment it runs. */
  service: string;
  number: number;
  kind: "first";
  created_at: string;
}

/** Who made a change: a person, or an agent they connected. */
export interface DeployChangeBy {
  kind: "person" | "agent";
  /** A person's id; null for an agent. */
  id: string | null;
  /** A person's name; an agent's, as it was shown when it was connected. */
  name: string;
  /** A person's handle, without the @. */
  handle: string | null;
  /** An agent's logo; null for a person. */
  logo: string | null;
}

/** A change to a deployment that waits for Deploy (`deployments.apply()`), or is being deployed. */
export interface DeployChange {
  object: "deploy_change";
  id: string;
  /** The deploy project. */
  project: string;
  /** The environment of the deployment it changes. */
  environment: string;
  /** The deployment it changes. */
  service: string;
  /**
   * `settings`: one of its settings; `var`: one of its variables (`deployments.variables()`); `remove`: it is deleted; `add`:
   * a service added to the project (`deployments.addService()`), deployed for the first time - discarded, the service is
   * deleted.
   */
  kind: "settings" | "var" | "remove" | "add";
  /**
   * The setting it changes, as `deployments.update()` names it - `name`, `branch`, `build`, `start`, `before_start`, `port`,
   * `health_timeout_s`, `keep_awake`, `health_path`, `upload_limit_mb`, `push_deploys`, `watch`, `previews`,
   * `previews_get_secrets`, `schedule` or `time_limit_s`; for a variable, its name; null for a removal and for a service
   * added.
   */
  field: string | null;
  /**
   * What the setting is now; null for a removal, for a service added, and for a command or a health path you can't read.
   * For a variable, what it is now; null where the deployment has none.
   */
  before: string | number | boolean | string[] | DeployVarIs | null;
  /**
   * What it becomes; null for a removal, for a service added, and for a command or a health path you can't read. For a
   * variable, what it becomes; null where it is removed.
   */
  after: string | number | boolean | string[] | DeployVarIs | null;
  /** The change in plain words, such as `Port: 3000 → 8080`. */
  words: string;
  state: "waiting" | "deploying";
  /** The run deploying it; null while it waits, and for a removal being done, which has none. */
  run: string | null;
  /** Why its last deploy failed, when it did: the live version stayed as it was, and it waits again. */
  failure: string | null;
  /** The change that waited for the same setting before it, which it took the place of; null for none. */
  replaced: { after: string | number | boolean | DeployVarIs | null; by: DeployChangeBy; created_at: string } | null;
  by: DeployChangeBy;
  created_at: string;
}

/** What Deploy did with the changes that waited in an environment (`deployments.apply()`). */
export interface DeployChangesDeploy {
  object: "deploy_changes";
  project: string;
  environment: string;
  /** Each deployment that had changes waiting. */
  services: DeployChangesService[];
}

/** What became of one deployment's changes as Deploy was pressed. */
export interface DeployChangesService {
  /** The deployment. */
  service: string;
  /**
   * `deploying`: its run is begun, with all its changes; `removed`: it is deleted; `waiting`: it could not be deployed
   * now, and its changes wait (`words` says why).
   */
  state: "deploying" | "removed" | "waiting";
  /** The run deploying its changes; null otherwise. */
  run: string | null;
  /** The changes it took, by id. */
  changes: string[];
  /** What became of it, in plain words. */
  words: string;
}

/** What a variable is, as a change of one says it: a plain value, the secret of the same name from Secrets, or a deployment's address. */
export type DeployVarIs = { value: string } | { from_secrets: true } | { set_by: string };

/**
 * A variable of a deploy project, as its deployments get it as their apps start (`deployments.variables()`): one a name and
 * what it is, with the deployments that get it so. Never a secret's value.
 */
export interface DeployVar {
  object: "deploy_var";
  name: string;
  /** The environment. */
  environment: string;
  /**
   * Its plain value, as it was written - one that names another service, such as `${{api.ADDRESS}}`, too; null for a
   * secret, and for an address another deployment sets.
   */
  value: string | null;
  /** Its value is a secret, and is never shown. */
  secret: boolean;
  /** It is the secret of the same name, from Secrets: each start opens it there. */
  from_secrets: boolean;
  /** The deployment whose address it is, by its id; null otherwise. */
  set_by: string | null;
  /** The deployments that get it so, by their ids. */
  used_by: string[];
  /**
   * What its plain value names of the project's other services, each as `service.VARIABLE`, such as `api.ADDRESS`; empty
   * for a value that names none.
   */
  references: string[];
  /**
   * Its plain value with each service it names resolved, as it would be deployed now: `${{api.ADDRESS}}/v1` as
   * `https://api-shop.run.wheelmachine.ai/v1`. Null for a value that names none, and where one cannot be resolved - a
   * variable named that is a secret now, a service that is gone. It is resolved again at each deploy.
   */
  resolved: string | null;
  /**
   * A change of it that waits for Deploy, or is being deployed, for these deployments: it is shown as it will be. Null where
   * they get it as shown.
   */
  change: DeployVarChange | null;
  /** When it last changed - for a change that waits, when it was made; null for a secret, whose list keeps no time. */
  changed_at: string | null;
  /** Who changed it last; null where `changed_at` is. */
  changed_by: DeployVarBy | null;
  /**
   * For a value of a database of the account it is linked to (`database` as it is made): which database, and which value -
   * its address, or its public key, read as each build and start begins. Null for every other.
   */
  from_database?: DeployVarDatabase | null;
}

/** Where a variable a database of the account gives comes from: the database, and which of its values. Never the value. */
export interface DeployVarDatabase {
  /** The database, by its id. */
  database: string;
  /** Its name as it is now; null where it is gone, or in a team the key does not reach. */
  name: string | null;
  value: "address" | "public_key";
}

/** A change of a variable that waits for Deploy, or is being deployed, for the deployments of its row. */
export interface DeployVarChange {
  /**
   * `add`: they get it once it is deployed; `change`: they get it so in place of what they get now; `remove`: they get it
   * now, and no longer once it is deployed.
   */
  kind: "add" | "change" | "remove";
  state: "waiting" | "deploying";
  /** The changes, by id, as `deployments.changes()` lists them. */
  changes: string[];
}

/** Who changed a variable: a person, or an agent they connected - and whether it was you. */
export interface DeployVarBy extends DeployChangeBy {
  you: boolean;
}

/**
 * A variable given to deployments (`deployments.addVariable()`): one of `value`, a plain value; `from_secrets: true`, the
 * secret of the same name from Secrets, whose value is never sent here; or `set_by`, a deployment of the same environment
 * whose address it is. A plain value may name another service of the environment, by its name, and its address, its port,
 * its name inside the project, or one of its variables - `${{api.ADDRESS}}`, `${{api.PORT}}`,
 * `${{api.PRIVATE_ADDRESS}}` (`api.internal`) or `${{api.LOG_LEVEL}}` - resolved at each deploy; a
 * service that is not one of the environment's, a variable it has not, a secret, and a value that would lead back to itself
 * are refused (`BadRequestError`).
 */
export interface DeployVarAddParams {
  /** The deployments that get it, by their ids. */
  used_by: string[];
  value?: string;
  from_secrets?: boolean;
  set_by?: string;
  /** The environment (`den_...`); Production when left out. */
  environment?: string;
}

/**
 * A variable changed (`deployments.changeVariable()`): what it is, for every deployment that gets it - at most one of
 * `value`, `from_secrets` or `set_by` - and, given, which deployments get it: those named get it, the others that do no longer.
 */
export interface DeployVarChangeParams {
  value?: string;
  from_secrets?: boolean;
  set_by?: string;
  used_by?: string[];
  /** The environment (`den_...`); Production when left out. */
  environment?: string;
}

/** Where a variable is taken from (`deployments.removeVariable()`). */
export interface DeployVarRemoveParams {
  /** The one deployment to take it from; every deployment that gets it when left out. */
  service?: string;
  /** The environment (`den_...`); Production when left out. */
  environment?: string;
}

export interface DeploymentCreateParams {
  /**
   * Where its code comes from: `connection` and `repo`, `url`, or `upload: true` - or an image ready in a registry, `image`,
   * such as `ghcr.io/acme/api:1.4`, a private one with `username` and `password_secret`, the secret that holds its token, by
   * name. Needed unless `template` is given.
   */
  source?: {
    connection?: string;
    repo?: string;
    url?: string;
    upload?: boolean;
    image?: string;
    username?: string;
    password_secret?: string;
  };
  /** For code: the path of its Dockerfile in it, to build its image from, in place of `build`. */
  dockerfile?: string;
  /**
   * A template's id (`deployments.templates()`), in place of `source`: its files are sent for you, and it builds and starts as
   * the template says, and takes its name, where `build`, `start`, `port` and `name` are left out.
   */
  template?: string;
  /**
   * What starts it, with its port in `$PORT` and `HOST` as 0.0.0.0. Needed unless `template` is given, or it runs an image:
   * then what runs in its image in the place of its own command.
   */
  start?: string;
  /**
   * A command run once before each new version starts, such as a migration: in that version's folder, with its variables and
   * secrets, while the live one goes on serving. One that fails, or runs past 30 minutes, starts nothing of that version.
   * Rollbacks, restarts and previews never run it. None when left out or empty.
   */
  before_start?: string;
  /**
   * The port it listens on. Needed for an app unless `template` is given, or it runs an image: then 0 or left out for the one
   * its image says. Never for a worker or a job.
   */
  port?: number;
  /**
   * How it runs, chosen now for good: `app` (when left out) listens on `port` at its web address; `worker` runs its start
   * command all the time, with no web address, and is started again if it ends; `job` runs it on `schedule`, or by hand,
   * sleeping between its runs. A template says its own: leave this out with one.
   */
  runs_as?: "app" | "worker" | "job";
  /**
   * A scheduled job's schedule: five fields, as cron reads them, in UTC - `0 * * * *` every hour at :00, `0 2 * * *` every
   * day at 02:00, `0 9 * * 1` every Monday at 09:00. Its runs must be at least 5 minutes apart. Left out: it runs by hand
   * alone.
   */
  schedule?: string;
  /** A scheduled job's longest run, in seconds, from 60 to 86400: one still going then is stopped. An hour when left out. */
  time_limit_s?: number;
  /**
   * An app's health check timeout: how many seconds, from 10 to 900, a new version has to answer its health check with a 2xx or
   * 3xx before it goes live; a run whose version does not fails, and the live one goes on. None when left out or 0, which
   * takes any answer within two minutes.
   */
  health_timeout_s?: number;
  name?: string;
  project?: string;
  branch?: string;
  /** What builds it, run in its code's folder. */
  build?: string;
  /** Its CPU as one of Ultra's sizes, 1, 2, 4, 6 or 8, with 2 GB of memory each. Or say `size` or `type`; when all three are left out, the smallest size that fits what it is: Standard CPU 2X · 512 MB for most, as `detect()` says. */
  cpus?: 1 | 2 | 4 | 6 | 8;
  /**
   * Its size by its ID, one `client.sizes()` lists under `deploy` as `available`, such as `standard-2x-512mb` or
   * `ultra-6x-12gb`, in place of `cpus` or `type`. Sent as the API takes it, its plan's size.
   */
  size?: DeploySizeID;
  /** One of its team's types, by id or name, in place of `cpus` or `size`: it sets its size. */
  type?: string;
  region?: string;
  secrets?: string[];
  /**
   * Its own variables, each a plain value by its name, such as `{ LOG_LEVEL: "debug" }`: its first build and its first start
   * have them. Never a key or a password: give those by name in `secrets`. A name goes in one of the two.
   */
  variables?: Record<string, string>;
  /**
   * A database of the account to link it to, by its name or its id: its build and every start have the database's address
   * as `SUPABASE_URL` and its public key as `SUPABASE_ANON_KEY` and `SUPABASE_PUBLISHABLE_KEY`, each also with `NEXT_PUBLIC_`
   * and `VITE_` in front, for an app with supabase-js. A name given in `variables` or `secrets` keeps its own value.
   */
  database?: string;
  /**
   * False: it sleeps once nobody has visited for 30 minutes, or `idle_after_s`, and its app is quiet. It runs all the time
   * when left out.
   */
  keep_awake?: boolean;
  /**
   * With `keep_awake` false: how long, in seconds, it waits with no visit before it sleeps, from 300 (5 minutes) to 86400
   * (a day); 1800 when left out.
   */
  idle_after_s?: number;
  /** Each push to its branch deploys it: on for a repository of a connection when left out. */
  push_deploys?: boolean;
  /**
   * Its watch paths, as `Deployment.watch` reads them, such as `["api/**", "!*.md"]` (a name with no `/` matches in any
   * folder): a push deploys it only when it changes a file they match. Every push when left out or empty.
   */
  watch?: string[];
  /** Each pull request into its branch on GitHub or Bitbucket gets a preview of its own. */
  previews?: boolean;
  /** Its previews get its secrets: code in a pull request can read them. */
  previews_get_secrets?: boolean;
  /** What it can reach of the internet: everything when left out - and for now for one run from an image, or built from its Dockerfile. */
  reach?: DeployReachParams;
  /** A disk that keeps its files through every deploy (`deployments.setDisk()`): `{}` for one at `/data` of 5 GB. */
  disk?: DeployDiskParams;
  /**
   * The most a request to its address may carry, from 1 to 512 MB: a larger one is answered 413, and one that says its size
   * never reaches its app. Left out, or 0, any request up to 512 MB is passed on. Not for a worker or a job, which have no web
   * address.
   */
  upload_limit_mb?: number;
}

/**
 * A service added to a deploy project (`deployments.addService()`): what `create()` takes but `project` - it runs in its
 * project's team and place - and what kind of service it is, its folder and its environment. An image in its `source`,
 * or code built from its `dockerfile`, runs its image's own command on the port its image says, as `create()` runs one.
 */
export interface DeployServiceCreateParams extends Omit<DeploymentCreateParams, "project" | "runs_as"> {
  /**
   * Its name, which no other service of the project has: a variable names a service by it (`${{api.ADDRESS}}`). Its
   * repository's, address's or image's last part when left out, its template's `default_name`, or else `app`.
   */
  name?: string;
  /**
   * How it runs, as `create()`'s `runs_as` says: `app` (when left out), a service that answers at its address; `worker`; or
   * `job`, with its `schedule` and `time_limit_s`. A template says its own.
   */
  kind?: "app" | "worker" | "job";
  /** A template's id of one service (`deployments.templates()`), in place of `source`. */
  template?: string;
  /**
   * For a repository: the folder of it the service is built and started in, such as `apps/web`, for a repository of several
   * apps. The whole repository when left out.
   */
  root?: string;
  /** What a check of the app asks for; empty for its page. */
  health_path?: string;
  /** Its project's place, when given: a service runs where its project runs. */
  region?: string;
  /** Its project's Production (`den_...`), when given: other environments open later. */
  environment?: string;
}

export interface DeploymentUpdateParams {
  name?: string;
  branch?: string;
  build?: string;
  start?: string;
  /** Its command before each new version starts, as `create()` takes it, from its next run: empty or null for none. */
  before_start?: string | null;
  port?: number;
  keep_awake?: boolean;
  /**
   * How long, in seconds, one that sleeps when idle waits with no visit before it sleeps, from 300 (5 minutes) to 86400 (a
   * day): at once, and its app is not started again. With `keep_awake` false, one kept awake is let sleep after it.
   */
  idle_after_s?: number;
  push_deploys?: boolean;
  /** Its watch paths, as `Deployment.watch` reads them, in place of those it has: at once. Empty for every push. */
  watch?: string[];
  /** False deletes its previews. */
  previews?: boolean;
  previews_get_secrets?: boolean;
  /** Rolled back by itself to the version before that ran well when its app crashes 3 times in 10 minutes. Not for a scheduled job. */
  auto_roll?: boolean;
  /** For one built from its Dockerfile: that file's path in its code. */
  dockerfile?: string;
  /** For one of an image: the image its next runs pull. One of another registry keeps no sign-in unless `username` and `password_secret` are given with it. */
  image?: string;
  /** For one of an image, with `password_secret`: the name its registry is signed in to with; both empty for a public image. */
  username?: string;
  /** For one of an image, with `username`: the secret, by name, that signs in to its registry; both empty for a public image. */
  password_secret?: string;
  /** A scheduled job's schedule, as `create()` takes it; empty to run it by hand alone. */
  schedule?: string;
  /** A scheduled job's longest run, in seconds, from 60 to 86400. */
  time_limit_s?: number;
  /** An app's health check timeout, as `create()` takes it, from its next run: 0 or null turns it off. */
  health_timeout_s?: number | null;
  /** What it can reach of the internet: at once, or - while a deploy of it goes - as that ends. One run from an image reaches everything for now. */
  reach?: DeployReachParams;
  /** The most a request to its address may carry, from 1 to 512 MB, at once: a larger one is answered 413. 0 turns it off. */
  upload_limit_mb?: number;
  /**
   * Its size by its ID, one `client.sizes()` lists under `deploy` as `available`: changed by a run that starts at once, which
   * moves it there while its live version serves on - a worker, and an app with a disk, stop first - and it is charged at the new
   * size by the second from then. Never a preview's, nor one made from a type. Sent as the API takes it, its plan's size.
   */
  size?: DeploySizeID;
}

/**
 * Changes of a deployment that wait for Deploy (`deployments.stage()`): what `update()` changes at once - but `auto_roll`
 * and `idle_after_s`, which always change at once - each setting given a change of its own - one given what is live now
 * takes back its change that waits - or, alone, `remove: true`, which deletes it at Deploy (`false` takes that back).
 */
export interface DeployStageParams
  extends Omit<DeploymentUpdateParams, "auto_roll" | "idle_after_s" | "dockerfile" | "image" | "username" | "password_secret"> {
  /** What a check of the app asks for; empty for its page. */
  health_path?: string;
  remove?: boolean;
  /** With `remove: true`, for one with a disk, whose files go with it: its name. */
  confirm?: string;
}

export interface DeploymentListParams {
  /** Those of one team (a project) alone. */
  project?: string;
}

export interface DeploymentWaitParams {
  /** How long to wait, in seconds; 300 by default. */
  timeout_s?: number;
}

export interface DeployLogsParams {
  kind?: "build" | "app";
  /** With `build`, a run's own; its last run's when left out. */
  run?: string;
}

export interface DeployLinesParams {
  /** The `next` of the answer before; its last lines when left out or empty. */
  since?: string;
  /** Only the lines of one stream; both by default. */
  stream?: "stdout" | "stderr" | "all";
  /** The most lines an answer gives, from 1 to 1000; 200 by default. An answer also stops at 256 KB of lines. */
  limit?: number;
}

export interface DeployRequestLinesParams {
  /** The `next` of the answer before, or `"0"` for its first kept; its last lines when left out or empty. */
  since?: string;
  /** The most lines an answer gives, from 1 to 1000; 200 by default. */
  limit?: number;
  /** Only the requests answered with these classes of status, by commas, such as `"4xx,5xx"`. */
  status?: string;
  /** Only the requests whose path holds this, as it is written. */
  path?: string;
}

export interface DeployDetectParams {
  source?: { connection?: string; repo?: string; url?: string };
  branch?: string;
  files?: Record<string, string | null>;
  /**
   * What it is to reach, of which `to` alone is read: code with a Dockerfile is read as code where that is less than
   * everything, as one run from an image reaches everything for now.
   */
  reach?: DeployReachParams;
  /**
   * Read as code where a Dockerfile in its top folder is beside code of its own, such as a `package.json`: as when its build or
   * start is given, which then run as code, not its Dockerfile. Code whose only build file is its Dockerfile is suggested built
   * from it all the same.
   */
  as_code?: boolean;
  /**
   * An image ready in a registry, by its name as `source.image` in `deployments.create()` takes it, given alone: the guess then
   * says only `size`, the size `deployments.create()` makes it at where it names none (`ultra-2x-4gb` for MySQL's), nothing
   * being read of the image - its `runtime` `docker`, its build and start empty and its port 0, its own.
   */
  image?: string;
}

/** How code most likely builds and starts, to change as needed. */
export interface DeployGuess {
  object: "deploy_guess";
  /**
   * What its code is. A `package.json` beside Bun's `bun.lock` or `bun.lockb` is `bun`: installed, built and started with
   * Bun. A `deno.json` or `deno.jsonc` with a `start` task is `deno`: started with `deno task start`. An app of one file
   * with nothing to install - a lone `server.js`, `main.py` - is started as it is, nothing built.
   */
  runtime: "node" | "python" | "bun" | "deno" | "go" | "rust" | "static" | "docker" | "unknown";
  /** What it is built with, as a deployment's `framework` says it; null where nothing says. */
  framework: string | null;
  build: string;
  start: string;
  port: number;
  note: string | null;
  /**
   * The Dockerfile it is most likely built from, by its path in its code, to give as `dockerfile`: its build and start then
   * empty, and its port 0, its image's own. One in its top folder, whatever code is beside it, which `runtime` then says.
   * Null for code built otherwise, for code beside its Dockerfile asked `as_code`, for one asked to reach less than everything,
   * and while `deploy_images` in `client.sizes()` is not open.
   */
  dockerfile: string | null;
  /**
   * The smallest size that fits it, by its ID, to give as `size`: what `deployments.create()` makes one of it at that names no
   * size - `standard-2x-512mb` for most, more for a build that needs more, such as Next.js's, and `ultra-2x-4gb` for MySQL's
   * image. Left out by a server from before.
   */
  size?: string;
}

export interface DeployReposParams {
  /** The team; your first when left out. */
  project?: string;
  connection?: string;
}

/** A repository that can be deployed into a team. */
export interface DeployRepo {
  object: "deploy_repo";
  connection: string;
  provider: "github" | "gitlab" | "bitbucket";
  host: string;
  repo: string;
  /** Given to the team already; false: deploying it gives it to the team to read first. */
  shared: boolean;
  updated_at: string | null;
}

export interface DeployBranchesParams {
  connection?: string;
  repo?: string;
  url?: string;
}

export interface DeployBranch {
  object: "deploy_branch";
  name: string;
  commit: string;
}

/** A repository's branches. */
export interface DeployBranchList {
  object: "list";
  data: DeployBranch[];
  default: string | null;
  /** False for a public repository on a host none are read of: type the branch. */
  known: boolean;
  next: null;
}

/** A deployment's log: a run's own (`build`), or the end of what the app itself writes (`app`). */
export interface DeployLog {
  object: "deploy_log";
  kind: "build" | "app";
  run: string | null;
  text: string;
  /** With `build`, the run has ended; with `app`, the app is not running. */
  done: boolean;
}

/**
 * A line an app wrote: when, to the millisecond (RFC 3339, UTC), to which stream and by which of its instances. A
 * version started before lines came with times gives neither.
 */
export interface DeployLogLine {
  at: string | null;
  /** `system`: what Wheelmachine says of the app, such as when it ended. */
  stream: "stdout" | "stderr" | "system" | null;
  /** Which of its instances wrote it: 1. */
  instance: number;
  /** Cut at 16 KB, and then ending with "…". */
  text: string;
}

/** An app's lines after a place, oldest first. Ask again with `next` as `since` for the lines after them. */
export interface DeployLogLines {
  object: "deploy_log_lines";
  kind: "app";
  run: string | null;
  lines: DeployLogLine[];
  next: string;
  /** More lines are there already: ask again now. */
  more: boolean;
  /** Some lines came faster than they are kept, and are no longer there. */
  missed: boolean;
  /** The app is not running. */
  done: boolean;
}

/** A request its address answered, as its request log keeps it - never its query string, nor its visitor's address. */
export interface DeployRequestLine {
  /** When it came, to the millisecond. */
  at: string;
  method: string;
  /** Its path, without its query string. */
  path: string;
  /** The status its answer began with; null where it began with none, such as a WebSocket's. */
  status: number | null;
  /** How long it took, from when it came to the end of its answer. */
  ms: number;
  /** What its visitor sent: its headers and body. */
  bytes_in: number;
  /** What its answer carried. */
  bytes_out: number;
  /** Its id: the `X-Request-Id` its visitor was answered with - its app's own where it gave one. */
  request_id: string;
  /** Which of its instances answered it, 1 the first; null where Wheelmachine answered in its app's place. */
  instance: number | null;
}

/** A deployment's request log after a place, oldest first. Ask again with `next` for the lines kept after them. */
export interface DeployRequestLines {
  object: "deploy_request_lines";
  kind: "requests";
  lines: DeployRequestLine[];
  /** When requests came among these that were not kept - more than 200 in that second, or more at once than could be written - and how many. */
  not_kept: { at: string; count: number }[];
  next: string;
  /** More lines were kept already: ask again now. */
  more: boolean;
}

/** A record to make in a domain's DNS, and whether its last check found it. */
export interface DomainRecord {
  type: "CNAME" | "TXT";
  name: string;
  value: string;
  found: boolean;
}

/** A connection a TCP port refused or closed, and why. */
export interface TCPPortRefusal {
  at: string;
  why: string;
}

/**
 * One of a deployment's TCP ports: the port its app listens on (`port`), reached from anywhere at `address` - `host` and
 * `public_port` - every byte both ways as it is sent; whether it takes connections now (`open`), how many are open at it
 * (`connections`), how many it carried (`taken`), the times one woke the app, whoever connected, each wake once (`woke`, the
 * last at `last_woke_at`), and those it refused or closed (`refused`, the last one in `last_refused`).
 */
export interface TCPPort {
  object: "tcp_port";
  deployment: string;
  port: number;
  public_port: number;
  host: string;
  address: string;
  open: boolean;
  connections: number;
  taken: number;
  woke: number;
  last_woke_at: string | null;
  refused: number;
  last_refused: TCPPortRefusal | null;
  created_at: string;
}

/** A deployment's TCP ports, by the port its app listens on, and whether TCP ports are open yet: `opens_later` says so until they are. */
export interface TCPPortList {
  object: "list";
  data: TCPPort[];
  next: string | null;
  open: boolean;
  opens_later: string | null;
}

/** A TCP port to add: the port its app listens on, and the public port to reach it at where one is asked for (20000 to 29999). */
export interface TCPPortAddParams {
  port: number;
  public_port?: number;
}

/** One of a deployment's own domains, such as shop.example.com, with the two records to make in its DNS. */
export interface Domain {
  object: "deployment_domain";
  name: string;
  deployment: string;
  /** `waiting` for its records; `issuing`: both found, its certificate on its way; `active`: it shows what the deployment's address shows. */
  state: "waiting" | "issuing" | "active";
  url: string;
  records: DomainRecord[];
  /** What to do, or to know, when there is something. */
  note: string | null;
  checked_at: string | null;
  /** Since when its TXT record has proved it yours. */
  verified_at: string | null;
  created_at: string;
}
