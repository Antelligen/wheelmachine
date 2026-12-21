# Changelog

`wheelmachine`, the Wheelmachine library for TypeScript and JavaScript. Each release is tagged `ts-v<version>`.

## 0.1.6

- CI and CD are open to every account: this README tells of `client.ci` - a repository's checks, run on copies of a worker
  kept warm for it - and `client.cd`, and the API's description published with this release has their routes.
- `makeRepository(connection, { name, private, description, project, access })` makes a new repository on a connected
  GitHub account or GitLab group - private unless `private: false`, with a README - and gives it to a team at once, to push
  to unless `access: "read"`: the team named, or your one team (`CodeRepoMade`). An organisation's owners and admins make
  them, and a person in their own account; their agents make private ones. Where the team could not be given it yet,
  `grant` is null and `note` says what to do. Like other calls that make something, it carries an Idempotency-Key, so a
  retry never makes two.
- `grantEveryRepository(project, connection, access)` gives a team every repository a connection reaches, now and later, as
  one grant, to `read` or to `write` (push) too: those who give a team a repository give it this. A team's grants
  (`teamCode`, `code`) list it with `"*"` for its `repo`, and `revokeCode` takes it away. Where a team is given a repository
  alone too, the grant that gives more holds. In a person's own account, a connection made now gives each of their teams
  every repository it reaches, to push too.
- `ci.runners` reaches a repository's runners - computers of your own that do part of the work of its runs:
  `ci.runners.list(ciRepoId)` lists them, never their tokens, each with how many of its computers are linked now and busy,
  and each computer as it said itself as it linked (`CIRunner`, `CIRunnerComputer`); `ci.runners.create(ciRepoId, { name })`
  makes one and answers it with its token, `wmcr_...`, in that answer alone - keep it as a secret - and is never sent again,
  as a call sent again could make a second runner; and `ci.runners.delete(ciRepoId, ciRunnerId)` withdraws one. Making and
  withdrawing a runner are a person's calls, never an agent's; a Code Mode program lists runners alone.
- `ci.runners.ask(repo, { name, why })` asks your person for a runner of a repository - `repo` its CI id or its path - with
  an agent's key too: the ask waits for their approval on the dashboard's Requests page, in an organisation then for an
  owner's or an admin's, and answers with its `claim` in that answer alone: its code, `wmcc_...`, and the one command that
  takes the runner's token on the computer that is to do the work, `WM_CI_RUNNER_CLAIM=<code> wm ci runner`, the code in its
  environment and never on its command line. `ci.runners.claim(code, { pair, computer })` claims it with that code in place
  of the key, and `pair`, a secret of the computer's own, the same at every claim of the code: the first claim pairs the ask
  with that computer, named by `computer`, and a claim with another `pair` is refused (`ConflictError`). It answers
  `waiting` while the ask waits, then the runner and its token, once (`CIRunnerClaim`). A request (`MachineRequest`) of kind
  `runner` says the repository, the runner's name, whether it was claimed and the computer its claim is paired with, in
  `ci_repo`, `runner_name`, `claimed` and `computer`, and `requests.list({ kind: "runner" })` lists them: approve one only
  when that computer is yours. A Code Mode program asks for a runner, and never claims one.
- `requests.askForRepository({ team, repo, access })` asks, in an organisation, that a team of yours be given a repository
  of its code, to read or with `access: "write"` to push to it too: it waits for your own OK in the dashboard, then for a
  full manager of the team, an owner or an admin. A request (`MachineRequest`) says the repository, the access and the
  connection it named in `repo`, `access` and `connection`; once approved, `result` is the team's grant of it, or `failure`
  says why it could not be given.
- A run waiting to start says what for in its `waiting` (`CIWaiting`) - its worker, its turn, a host to take its copy, to
  start again, or a person to start it (a pull request from a fork) - with since when, why, how many times its copy was
  asked for and when next, how many runs are ahead of it, and `until`, the latest it waits. Its `timings.waited_s` is how
  long it waited to start, apart from `copy_s`, the making of its copy; a slow run's `took_ms` leaves its waits out. A
  day's runs (`CIDayCounts`) say how many waited for their copies, `waited_for_copy`, and for how long,
  `waited_for_copy_s`.
- `ci.repos.wait(id, { ready_after, timeout_s })` waits until a repository's worker is ready - made ready after
  `ready_after`, its `worker.ready_at` before a refresh, whose warm begins just behind its answer - or `failed`, and answers
  the repository. While it is made ready, its `worker.warm` (`CIWarm`) says how far it has got: what it is doing, the step
  it runs, how many of its steps have ended of how many, how long so far, and about how long is left. A run's `running` says
  the steps it runs now, each with when it began and how long so far (`CIRun`).
- `ci.runs.log(ciRunId, step, { job })` reads what any step of a run that ran printed, passed or failed - a test's output, a
  benchmark's timings - as a run now keeps every such step's log: `step` as its `step_list` names it. A step that did not run -
  its earlier pass reused, or skipped - has no log, and is refused (404), saying so.
- `ci.repos.days(id, { days })` reads a repository's runs by day, UTC - the last 7, or up to 31 - in its `days`, the newest
  first and today's so far, with their sums: how many passed, failed, were canceled or ended in an error, each error by its
  cause in `error_causes`, and how many times a run started again by itself after an error on Wheelmachine's side,
  `started_again`. `CIDays` and `CIDay` say each.
- `databases.signin.set(id, settings)` takes every sign-in setting - `two_factor`, `email_links`, `site_url`,
  `allowed_return_addresses` and `allow_deployments` beside `confirm_email` - each one given, the rest as they are; `true` or
  `false` alone still turns confirming e-mail addresses on or off. `DatabaseSignIn` says each setting the API answers:
  two-factor codes, codes and links by e-mail, each provider and text messages - never a secret - the callback address, and
  where sign-in sends people back to.
- A database change its rules hold for its person's OK - a key's, by default - is never taken for done. `databases.signin.set`,
  `databases.update`, `databases.pause`, `databases.resume`, `databases.undelete`, `databases.webhooks.make` and
  `databases.connectors.make` answer the request (`kind` `database`) in their answer's place, as `setReaders` and
  `changeBucket` do, typed `T | MachineRequest`; `databases.delete`, `databases.webhooks.delete` and
  `databases.connectors.delete`, which answer nothing once done, throw `WaitingForApproval` with the request. Before, a held
  delete returned as if it were done, and a held pause, resume or undelete as if it were the database.
- The library reaches the database settings the API has and it had not. `databases.security(id)` checks what lets a database's
  API callers past its row rules - each risk with why, the thing it is in and the one line that ends it - as the MCP tool
  `check_database_security` does. `databases.webhooks.calls(id, webhookId)` reads a webhook's last 20 calls.
  `databases.signin.setWay(id, way, settings)` turns a provider or text messages on or off, and `databases.signin.setSSO(id,
  settings)` sets single sign-on. `databases.network` reads who may connect and who is blocked (`get`), sets who may (`set`)
  and lifts a block (`unblock`). `databases.sql.moveInDump(id, { from })` moves another database in by its dump, as the MCP
  tool `move_in_dump` does (`DatabaseImport` says a restore's `mode`, `format` and `restore`). A key's change waits for its
  person's OK, as the database's rules say: the request comes in its answer's place, and `unblock` throws
  `WaitingForApproval`. Code Mode's `wm` gains `databases.security`, `databases.webhooks.list`, `databases.webhooks.calls` and
  `databases.sql.moveInDump`; and `databases.agents.rules`, `databases.tables.readers` and `setReaders`, and
  `databases.imports.putFile`, which it listed while a program's token was refused their routes, now reach them.
- `ci.runs.start({ ci_repo, machine, keep_checking: true })` keeps checking the checkout in a machine or a sandbox: each time
  the commands and file writes there settle with a change not checked yet, a run of only the steps it reaches starts by itself,
  the run before it canceled where it still goes. Each command's answer there says how the newest run stands, as `checks`
  (`CICheck`), and a run says `keep_checking`.
- Wheelflow runs a repository's checks on its own CI machines, made for CI and CD alone: 2 CPUs and 8 GB, 4 GB of memory for
  each CPU. `ci.repos.create()` makes a repository's worker at it, and `ci.repos.update(id, { cpus: 2 })` moves one set up
  before - with 2 GB for each CPU - to it, from when its worker is next made warm; 4 and 8 CPUs open later, and `cpus` takes
  2 alone until then. `CIRepo` says its memory beside its CPUs (`memory_gb`), and `client.sizes()` lists CI's own sizes, with
  their prices, under `ci`.
- `databases.sql.pages(id, sql)` reads past the first 1,000 rows: the database keeps the whole of the read's last result - up to
  100,000 rows or 32 MiB, for an hour - and the answer's `next_cursor` says where it goes on; `databases.sql.next(id, cursor)`
  answers each page after it, with its own `next_cursor` while more follows. A page is read from what was kept, never by running
  the SQL again. `DatabaseSqlResult` says `next_cursor`, and `as` says `masked` too.
- A write's outcome is never lost: `databases.sql.execute` keeps each write an hour under its `write_id` - your own, given in
  `DatabaseExecuteParams`, or one made for it - in its answer (`DatabaseSqlResult.write_id`) and in its error (`writeId`).
  Asked again under the same `write_id`, it is not run again: the first one's answer comes back. `databases.sql.outcome(id,
  writeId)` says how a write ended - its own answer as it came, a `ConflictError` while it still runs, a `NotFoundError` where
  none of that id is kept - and a write cut in the middle says whether its transaction committed all the same
  (`committed`).
- `ci.queue` is Wheelflow's own merge queue, for a repository on GitHub. `ci.repos.update(id, { queue: "on" })` turns it on for
  the branch its worker follows, or for `queue_branches` (names or patterns); `queue_depth` says how many of a line are tested at
  once (5 at first, 20 at most), `queue_method` how it merges - `merge`, `squash` or `rebase` - and `queue_retry_off` takes a
  pull request whose test failed out at once, where at first it runs once more. `CIRepo` says each. `ci.queue.add(id, { pull })`
  adds an open pull request to its branch's line, and `{ pull, jump: true }` puts it first - an agent's as a person's - the
  answer's `restarted` saying how many tests started again for it; `ci.queue.get(id, { branch })` reads a line (`CIQueue`),
  `ci.queue.entry(id, pull)` a pull request's place or why it left (`CIQueueEntry`), and `ci.queue.remove(id, pull)` takes one
  out - added again within 10 minutes, it is back in its place. Each is tested as its branch will be once it merges, in a run
  whose `why` is `queue`, and merged on GitHub at the head tested, in the name of whoever added it through their linked GitHub
  account, else by Wheelmachine's GitHub App. A push to it takes it out; one from a fork is tested with the repository's
  secrets, and added only by someone GitHub says may write to the repository.
- `ci.fixes` is Wheelflow's clash fixer, for a repository on GitHub. `ci.fixes.create({ ci_repo, pull })` fixes a pull request's
  clashes with the branch it merges into: a model fixes the clashing lines on the account's own Anthropic key - its secret
  `ANTHROPIC_API_KEY` - in a copy of the repository's worker given no secret, and once no marker is left, only what
  `fix_scope` allows was changed and the checks the change reaches pass, one merge commit by Wheelflow is pushed to the pull
  request's own branch. It answers at once, `working`, or `failed` where it could not begin, costing nothing (`CIFix.why`).
  `ci.fixes.list({ ci_repo, pull, state, limit })`, `ci.fixes.get(id)` and `ci.fixes.log(id)` read them (`CIFix`,
  `CIFixLog`), and `ci.fixes.undo(id)` sets the pull request's branch back within a day, while nothing was pushed on top.
  `CIRepo` and `CIRepoUpdateParams` gain `fix_clashes` (`"queue"` fixes a queued pull request that clashes, at first where the
  account keeps the key), `fix_scope`, `fix_model`, `fix_cap_usd` ($2 at first) and `fix_month_usd` ($50); `CIRepo` says
  `fixes_month_usd` too. A queued pull request's entry is `fixing` while it is fixed, says its `fix`, and may leave as
  `fix_failed`. The model's use is the account's: Wheelmachine bills none of it, and `spend_usd` is an estimate.
- `ci.repos.update(id, { fix_failures: "pulls" })` has a pull request of the repository's own whose checks failed fixed with
  nobody asking, on the account's own Anthropic key: its code changed so that the steps that failed pass - never a test or how
  the checks run - and one commit by Wheelflow pushed to its branch once those steps ran again and passed. Only a person turns
  it on; an agent may turn it off. `CIRepo` says `fix_failures` (`CIFixFailures`); a `CIFix` says its `kind` (`CIFixKind`,
  `clash` or `failure`) and its `failed_run`, the run whose checks failed; one begun this way was started by `checks`, and its
  log has a `checkout` step where a clash's has its merge.
- `ci.repos.update(id, { revert_breaks: "pulls" })` has a push to the branch the repository's worker follows whose checks
  failed, where the push before it passed at its parent, reverted with nobody asking: in a pull request of its own, opened once
  each step that failed ran again on the revert and passed, every other check with them. Nothing is pushed to the branch
  itself, and no model is asked. Only a person turns it on; an agent may turn it off. `CIRepo` says `revert_breaks`
  (`CIRevertBreaks`); such a `CIFix`'s `kind` is `revert`, its `head_before` the commit it reverts, its `failed_run` the run that
  failed there and its `pull` the pull request it opened (0 until it opened one); it is never undone, and its log has `revert`
  and `pull` steps.
- `ci.workflows.list(ciRepoId, { commit })` reads a repository's GitHub workflow files as Wheelflow reads them, at its
  worker's commit or at `commit`: each a `CIWorkflow`, with whether GitHub would run it, its problems at their lines, the
  events that start it and whether Wheelflow hears them (`CIWorkflowTrigger`), the inputs a run asked for by hand takes, and
  its jobs (`CIWorkflowJob`) - each leg of a job's matrix one check, named as GitHub names it (`test (ubuntu-24.04, 20)`),
  saying whether it runs here, or why not. `secrets_missing` names the secrets a file reads that its runs are not given.
  Code Mode's `wm.ci.workflows.list()` is the same.
- `CIRun.workflow` is the GitHub workflow file a run is a run of - `{ path, name }`, null for a run of the checks Wheelflow
  finds - with its `event`, its `title`, its `number` among its workflow's runs, as GitHub's `run_number`, and its `attempt`.
  `ci.runs.get()` says its `jobs` (`CIJob`): each leg, a job or one combination of its matrix, named as GitHub names its
  check, with its `state` - `not_run` where Wheelflow does not run it, as its `words` say. A leg that failed says its first
  step that failed in its `words`; the first of a run's that failed keeps its copy, as its `machine` and the run's. Its
  `actions` are each action its jobs use, `{ uses, sha }`, with the commit it was pinned at as the run began: every leg runs
  that commit, so a tag moved while the run goes changes nothing it runs. Each leg says its `steps` (`CIJobStep`: number,
  name, state, seconds, and its words where it failed), its `failures`, its `outputs` and how many `annotations` it made;
  the run's `failures` are its legs' failed steps, named as their jobs' (`test (18) / Run make`).
- `ci.runs.rerun(ciRunId)` runs a run of a GitHub workflow again as its next `attempt`: all of it, as GitHub's Re-run all jobs
  does; or with `job`, one leg - its id, its name or its job's key, each of whose legs runs - or with `failed: true`
  (`CIRunRerunParams.failed`), each leg that failed or was canceled, as Re-run of a job and Re-run failed jobs do, each with the
  legs that need it. Every other leg is kept as it ended, its `reused_from` the leg it ran as and its `attempt` the one it ran
  in, and gives those that run its outputs and artifacts.
- `ci.runs.log(ciRunId, step, { job })` reads the end of a failed step's log in a workflow's run: `step` as the run's
  `failures` name it, or, with `job` (`CIRunLogParams`), the step's number or name in that job. Its third argument is now
  these params, and the request's options are its fourth.
- `ci.runs.start({ ci_repo, workflow, inputs })` and `ci.run({ repo, workflow, inputs })` run a workflow file by hand, as
  GitHub's Run workflow does: as the `workflow_dispatch` event, given those inputs - `{}` for their defaults - each typed as
  its input is declared. `CIRun.inputs` says the inputs a run was given, null for any other run.
- `ci.runs.start({ ci_repo, workflow: "ci.yml" })` and `ci.run({ repo, workflow })` run one of a repository's GitHub workflow
  files alone - by its path, its file's name or its name - at the commit, or at a branch's newest: every job of it, as a push
  of that commit runs it, each leg a check of its own on GitHub. The run is answered with its `jobs`. Code Mode's
  `wm.ci.run()` and `wm.ci.runs.start()` take it too.
- `ci.runs.start({ ci_repo, stack: [{ pull: 12 }, { pull: 13, head }] })` and `ci.run({ repo, stack })` merge pull requests on
  the commit first, one after another in their order - as the branch will be once each merges - and run the checks on what
  they make. `CIRun.stack` says each pull request with the `head` merged, `CIRun.tree` the tree they made, and `CIRun.clash`
  the one that did not merge cleanly, which ends the run failed: its `files`, and `with`, the pull request ahead of it it
  clashes with, null for the branch itself.
- `CIRun.why` is `merge_group` for a group GitHub's merge queue tests: its `branch` is the queue's branch for it
  (`gh-readonly-queue/main/pr-7-...`), and its `pull_request` the pull request the group ends with.
- `CIRun.why` says every reason the API gives: `schedule` for a schedule's run, and `rerun` for one GitHub's Re-run began,
  which runs a commit that ended again. A fork's pull request's runs again at once only where its commit ran before and
  whoever asked may write to the repository; else it is `waiting`, as a first-time contributor's is, its `words`
  `Waiting: a Re-run of a fork's pull request. Run it?`.
- A pull request from a fork runs its checks sealed - with no secret, none of what the repository's other runs reach, and its
  pull request's commit alone fetched, from the repository's own ref for it - and `CIRun.sealed` says so. A first-time
  contributor's waits instead of starting: its `state` is `waiting`, a new `CIRunState`, until a person starts it with
  `ci.runs.startWaiting(id)` - refused to an agent (403) while the repository's `agents_rerun` is off - or with Run it on its
  GitHub check run, and one nobody starts in 30 days ends `canceled`. `ci.repos.update(id, { forks: "off" })` runs none, and
  `{ first_timers: "run" }` starts a first-time contributor's at once; `CIRepo.forks` and `CIRepo.first_timers` say them,
  `sealed` and `ask` at first.
- `CIRepo.oidc` says a repository's runs' cloud sign-in: whether their steps may sign in to AWS, Google Cloud or Azure with a
  token of their own and no stored key (`on`, `true` at first), the account's own issuer, and the subjects its runs say -
  `repo:<owner>/<repo>:ref:refs/heads/<branch>` on the branch its worker follows, and `repo:<owner>/<repo>:pull_request` -
  to paste into a cloud's trust rule. `ci.repos.update(id, { oidc: false })` gives its runs no token; an agent may turn it off,
  never on. A run's steps find `WHEELMACHINE_OIDC_REQUEST_URL` and `WHEELMACHINE_OIDC_REQUEST_TOKEN` in their environment.
- `ci.runs.files(id)` lists the files a run saved as it ended, page after page as it is iterated (`CIFile`: each its name, its
  path in the repository, and its size), and `ci.runs.file(id, name)` gives one's bytes: those of its checkout its repository's
  settings name in `[files] save`, such as `["dist/**", "coverage/lcov.info"]` - 1,000 files at most, 100 MB of them and 25 MB
  packed - kept as long as its logs (`keep`).
- `CIRun.tests` says how many of a run's tests passed, failed, were skipped and were flaky (failed, then passed run again in the
  same run): Go's, and those of the JUnit XML reports its steps wrote - pytest's `--junitxml`, jest's and vitest's junit
  reporters, cargo nextest's, Maven's and Gradle's - which `[tests] reports` in its settings names, else any `junit*.xml` or
  `TEST-*.xml`. `ci.runs.tests(id, { state, q })` lists them page after page as it is iterated (`CITest`): those that failed
  first, each with its file, line and first words, then the flaky, then the rest. They are kept as long as its logs (`keep`).
- `CIRun.slow` says by how much a run that passed or failed was slower than its usual - `usual_ms`, `took_ms`, and the step
  that grew the most with `step_more_ms` - where it took more than 1.5 times the median of its repository's last 20 passed runs
  of its kind, and 30 seconds more at least; `null` otherwise. `ci.repos.update(id, { alerts: { slow: false } })` stops telling
  it, and `CIAlerts.slow` says whether it is told, `true` at first.
- `ci.repos.update(id, { agents_rerun: false })` keeps agents from running a repository's runs again and from opening its
  failed runs: each is refused to an agent (403), naming the setting, and never to a person; only a person changes it.
  `CIRepo.agents_rerun` says which, `true` at first.
- A push's or a pull request's run on a branch cancels the runs a push or a pull request began there before it that are still
  going, each saying the newer commit - never on the branch a repository's worker follows, nor a run asked for with
  `ci.runs.start()` or `ci.runs.rerun()`. `ci.repos.update(id, { cancel_older: false })` lets them run to their end, and
  `CIRepo.cancel_older` says which it does.
- `ci.repos.update(id, { alerts: {...} })` changes who is told, and how, when a run fails, is fixed, or a repository's runs
  can't start: `failed`, `fixed`, `cant_start`, `email` and `folded`, each on at first, and `slack`, a Slack incoming webhook's
  address they go to as well, never shown again but for its last 4 characters (`""` takes it away), with `slack_on`, its switch.
  They go to the person who pushed. `CIRepo.alerts` says them, and `CIRepo.alarm` why its runs can't start and since when.
- `ci.repos.update(id, { webhook: "https://..." })` sends each run's end to that address as JSON, signed -
  `Wheelmachine-Signature` is `sha256=` and the body's HMAC-SHA256 under the hook's secret, which the answer's `webhook.secret`
  says this once. `{ webhook_on: false }` stops sending, and `{ webhook: "" }` takes it away; `CIRepo.webhook` says its address
  and switch.
- `ci.repos.update(id, { cpus: 8 })` changes the size of a repository's worker and its runs' copies - 2, 4 or 8 CPUs, with 2 GB
  each - from when its worker is next made warm.
- A push whose newest commit's message holds `[skip ci]`, `[ci skip]`, `[no ci]`, `[skip actions]` or `[actions skip]` begins
  no run. `ci.repos.update(id, { skip_marked: false })` runs them too, and `CIRepo.skip_marked` says it.
- `ci.repos.update(id, { paused: true })` pauses a repository: a push, a pull request or a schedule begins no run of it, and
  `ci.runs.start()` and `ci.runs.rerun()` are refused (409), naming the setting. `{ paused: false }` resumes it, and
  `CIRepo.paused` says it.
- `CIRepo.badge` is a picture of how a repository's newest run on the branch its worker follows went - passing, failing or
  running - read with no key at `badge.url`, an address holding a token of its own; `badge.markdown` is the line that shows it in a
  README. `ci.repos.update(id, { new_badge: true })` gives it a new address, and the one before answers no more.
- `ci.repos.update(id, { keep: "90d" })` sets how long a repository's runs' logs are kept after they end - `7d`, `30d` or `90d`,
  `30d` by default - past which they are deleted, the runs and their results kept. `ci.runs.log()` reads a failed step's log for
  that long, not only while the run's copy is kept. `CIRepo.keep` says it.
- `ci.repos.update(id, { timeout: "1h" })` changes a repository's settings: `timeout` is how long a run may go - `15m`, `30m`,
  `1h` or `6h` - before it is stopped and fails, saying "Stopped after 1 h, in" the step it was in. `CIRepo.timeout` says it: `30m`
  for a repository set up now, `1h` for one set up before. In an organisation, its owners and admins change it.
- `ci.run({ repo, path })` runs a repository's checks and waits for the end: with `path` (`"."` the folder this runs in), the
  changes in that checkout, not pushed yet, taken from where it runs - in a computer of the account's in the cloud, or a sandbox,
  which `WHEELMACHINE_MACHINE_ID` names - or from `machine`; with `commit` or `branch`, that commit. It answers the run as it ended,
  with `failure`, its first failure or `null` (`CIRunResult`).
- `CIRun.coverage_percent` says how much of the code a run's tests ran, to one decimal, where its steps wrote coverage reports
  (Go's `-cover`, `coverage.xml`, `lcov.info`, `coverage-summary.json`); a run whose steps wrote none has no such field.
- `ci.runs.rerun(id, { job })` runs a run that ended again through the API's own route: all of its checks, or with `job` (a step's
  name, as `step_list` says it) that one job alone, every other job kept as it ended - and the new run's result is all of theirs.
  `ci.runs.start()` takes `job` with `commit` too. `CIRun.rerun_of` and `CIRun.job` say what a run runs again; a kept step's
  `phase` is `kept`.
- `deployments.create()` and `deployments.addService()` take `variables`, such as `{ LOG_LEVEL: "debug" }`: a deployment's own
  variables as it is made, which its first build and its first start have, with nothing to apply. A name given in `secrets` too is
  refused: a name goes in one of the two.
- `deployments.create()` and `deployments.addService()` take `database`, a database of the account by its name or its id: its
  build and every start get the database's address and its public key, under the names apps written with supabase-js read them by.
  A name given in `variables` or `secrets` keeps its own value. `DeployVar.from_database` (`DeployVarDatabase`) says which
  database and which of its values a variable is, never the key.
- `idle_after_s` in `deployments.create()`, `deployments.addService()` and `deployments.update()`: how long a deployment
  that sleeps when idle (`keep_awake: false`) waits with no visit before it sleeps, from 300 seconds (5 minutes) to 86400 (a
  day), 1800 when left out. `update()` changes it at once, and its app is not started again; `stage()` takes none, as it never
  waits for Deploy. `Deployment.idle_after_s` reads it back, null while it is kept awake. A time outside its range, or not a
  whole number, throws a `RangeError` before anything is sent, in the API's words.
- `Deployment.estimate` says what a deployment comes to at its size, in your account's currency: `hour`, an hour of the
  instances serving now, `month`, those left on all month, and `words`, both in a line ("About $4.20 if left on all month:
  $0.0058 an hour, charged by the second while it runs.") - as `deployments.create()` and `deployments.addService()` answer,
  and wherever a deployment is read (`DeployEstimate`).
- `size` in `deployments.update()` changes a deployment's size after it is made, by its ID: a run starts at once that moves it there while its
  live version serves on - a worker, and an app with a disk, stop first - and it is charged at the new size by the second from
  then. `deployments.stage()` takes `size` too, and the run Deploy starts moves it.
- `DeployRun.restarts` says, of the live run in `deployments.runs()`, how many times its app was started again once it ended by
  itself, when it last was and the exit code it had ended with (`DeployRestarts`); the app's log says each as it comes: "Started
  again 0.4 s after it ended."
- `Deployment.size_note`, of a deployment read alone - `deployments.get()`, and its wait - names a cheaper size its last day shows
  would do, once it has run a day at its size, and what it would cost (`DeploySizeNote`): "It used at most 90 MB and 1% CPU in the
  last day: standard-2x-512mb would come to $4.20 if left on all month, not $36.50." Its size is never changed by itself.
- A deployment that names no size - none of `size`, `cpus` and `type` in `deployments.create()` and `deployments.addService()` -
  is made at the smallest size that fits what it is: Standard CPU 2X · 512 MB for most, Standard CPU 4X · 1 GB for a Next.js, Go
  or Rust build and for one from a Dockerfile, and Ultra CPU 2X · 4 GB for MySQL. It was Ultra CPU 2X · 4 GB for all, as if `cpus`
  were 2. `DeployGuess.size` says it of code before it is deployed (`deployments.detect()`), to give as `size`, and
  `DeployTemplate.size` of a template - for one of several services, each of its `services` its own. Of an image,
  `deployments.detect({ image: "mysql:8.4" })` says it, the image given alone by its name and nothing read of it.
- `DatabaseLiveTable.deletes` (`DatabaseLiveDeletes`): whether a live table's deletes reach the people its row rules let read it,
  and where they do not, why and the one line of SQL that mends it - from `databases.liveTables.list()` and `set()`.
- `databases.wait()` asks the API for whole seconds, rounded up, as `deployments.wait()` does, so the time it asks for no
  longer depends on the moment it is sent.
- `ci.repos.refresh()` brings a repository's CI worker up to its branch's newest commit now, as a push to the branch does, so the
  runs after it start warm; it answers at once, the worker `warming`.
- No machine is made with hardware beyond its size, and nothing offers any: the client no longer lists it or takes it in
  `machines.create()`, and `Machine`, `MachineRequest`, `TeamRules`, `PersonLimits`, `LimitHit` and `Scope` no longer carry a
  field, a measure or a scope of it.
- A deployment's size by its ID: `size` on `deployments.create()` and `deployments.addService()` (a `DeploySizeID`, such as
  `standard-2x-512mb` or `ultra-6x-12gb`) makes one at any size `client.sizes()` lists under `deploy` as available, Standard or Ultra,
  in place of `cpus` or `type`; a size said with either throws before anything is sent. `cpus` takes 1 and 6 too, for Ultra CPU 1X ·
  2 GB and 6X · 12 GB.
- `deployments.autoscaling()` and `deployments.setAutoscaling()`: a deploy project's autoscaling switch, read - what it does to
  each service, what an hour of each costs and the most instances each runs (`DeployAutoscaling`, `DeployAutoscaleService` and its
  `most`) - and turned on with the code we e-mail you (`confirmCode`), or off with none.
- `DeployScaling.autoscaling`, and the state `auto`: whether its project's autoscaling switch is on, so that it runs from its
  fewest up to 100 instances - up to its own most, where its scaling was set - as busy as it is.
- `machines.create({ root: true })` makes a machine whose commands and terminals run as root, unless one asks for its user
  (`exec(id, { ..., user: "user" })`); `Machine.root` says which a machine is. `exec()` left without `user` runs as the machine
  runs its commands: as root on a machine made with `root`, else as its user, who has `sudo`.
- `sandboxes.create()` takes `root` - as its machine's when left out - and `disk_gb`, a disk bigger than its machine's, up to 100
  GB; `Sandbox.root` says it, and the answer that made it its `disk_gb`.
- `client.databases`: Wheelbase's databases (create, list, get, update, delete, undelete, wait, pause, resume, connect, activity, password, checkName) and
  `sql` (run, check, execute), `migrations`, `keys`, `links`, `agents`, `liveTables`, `storage` (buckets and files), `cors`, `signin` (whether its sign-in confirms e-mail addresses), `queries` and `emails`; a Code Mode program
  has them as `wm.databases`, as far as its key's database scopes go, and without a person's steps (pause, resume, undelete, password).
- `client.databases.forks` (create, list): a fork of a database, a copy of it as it is to build and test in; a Code Mode program has it as `wm.databases.forks`.
- `client.databases.catalog` (get, set): a database's catalog - each table's and column's description, owner and tags, and each column's mask, how a key or an agent reads it (`email`, `partial`, `hash`, `redact`, `null`, `none`); private columns are masked by themselves, and a person alone takes a mask off. A Code Mode program has it as `wm.databases.catalog`.
- `client.databases.snapshots` (list, create, restore): a database's snapshots, the last 10 of a day, and Undo in one step - a restore takes a snapshot of it as it is first, which undoes the restore; `sql.execute()` and `migrations.apply()` answer the `snapshot` taken before them, with `would_destroy` where the SQL destroys data, and run it without a confirm (`confirm_destructive` is taken and changes nothing). A Code Mode program has them as `wm.databases.snapshots`.
- `client.databases.rules` (list, set, delete, check): a database's rules, each a name and one SELECT returning the rows that break
  it, which every agent's change is checked against - a change that breaks one is taken back by itself, and `sql.execute()`,
  `migrations.apply()` and `migrations.propose()` answer `broken_rules`, with their first rows, and `taken_back`. A Code Mode program
  has them as `wm.databases.rules`.
- `client.databases.schedules` (list, set, delete, runs, run): SQL that runs by itself in a database on a schedule - a cron line in
  UTC, or `@hourly` and its kind - one statement or a list of steps run in order in one transaction, each run held to the database's
  rules: a step that fails, or a rule that breaks, takes the run back by itself, and its run names the step or the rule. `set()`
  with `{ active: false }` pauses one. A Code Mode program has them as `wm.databases.schedules`.
- `client.databases.migrations.propose()`: a migration checked by Leak Proof, tried on a copy of the database and then applied by itself
  as `migrations.apply()` applies one, undone by `client.databases.snapshots.restore()`; it answers how far it went (`result`), Leak
  Proof's `findings`, and what it changes (`diff`, with its `summary` in one line). A Code Mode program has it as
  `wm.databases.migrations.propose`.
- `client.databases.history` (get, restore): a database's history, every change kept 7 days by itself, and the whole database brought back to any moment of it - one of `databases.snapshots` taken of it as it is first, which undoes it. A Code Mode program has it as `wm.databases.history`.
- `client.databases.memory` (remember, recall, list, forget): an agent's memories kept in the database itself, private to its person,
  recalled by their words and, with an embedding of your own, by meaning, each with its score; nothing to set up first. A Code Mode
  program has them as `wm.databases.memory`.
- `client.databases.dashboards` (list, get, make, run, remove, restore): a database's dashboards of charts from SQL, which its people see in the console - one made or replaced whole in one call, up to 24 tiles, each kind picked from its columns where it is left out; a run answers each tile's rows or its error; a removal is kept 7 days and undone with `restore`. A Code Mode program has them as `wm.databases.dashboards`.
- `client.databases.tables` (list, get) and `client.databases.rows` (list, add, change, remove): a database's tables, one described
  whole, and a page of a table's rows - filtered, in order, with how many there are, a bigint past 2^53 and a numeric as their text -
  added, changed and removed by their primary keys, with no SQL to write. Each change answers what undoes it: the rows added, which
  `rows.remove()` takes away by their keys; the rows changed with `before`, which `rows.change()` puts back; the rows removed, which
  `rows.add()` with `{ overriding: true }` puts back as they were, their own keys and all. A Code Mode program has them as
  `wm.databases.tables` and `wm.databases.rows`.
- `client.databases.analytics` (list, set): which tables keep a column copy for fast reports, how fresh each copy is, and switching one on or
  off; `sql.analytics()` runs one SELECT on the copies, and `sql.execute()` takes `engine`. A Code Mode program has them as
  `wm.databases.analytics` and `wm.databases.sql.analytics`.
- `client.databases.functions` (list, deploy, get, files, delete, restore, logs): a database's server functions, each answering at its own
  address; a deploy keeps the version before it and a delete keeps the files a day, and `restore()` is the Undo of either.
  `client.databases.functionSecrets` (list, set, delete) gives them secrets by name, a value never said back. A Code Mode program has
  them as `wm.databases.functions` and `wm.databases.functionSecrets`.
- `client.databases.buckets` (list, set, delete), `client.databases.exports` (list, create) and `client.databases.imports` (list,
  create): buckets of your own storage linked to a database by name, its rows written to one as Parquet, CSV or JSON, and Parquet, CSV,
  JSON or Iceberg files loaded from one - or one public file - into a table.
  An import that replaces or makes a table names the snapshot taken before it, which `databases.snapshots.restore()` undoes it with.
  A Code Mode program has them as `wm.databases.buckets`, `wm.databases.exports` and `wm.databases.imports`.
- `DeployRun.took_ms` and `DeployStep.took_ms`: how long a run took, in milliseconds, from the call until it was live or ended, and
  each of its steps; null while it goes on.
- `Scope` has Deploy's own three, `cloud:deployments:read`, `cloud:deployments:write` and `cloud:deployments:exec`: what a key that
  deploys and runs your apps holds, and which reach no machine. Deploy asks these now, not the machines' scopes: a key of the
  machines' scopes alone no longer deploys. A key made before was given them beside its machines' scopes, so it deploys as it did.
- Sandboxes, jobs, file links, CI, CD and Code Mode, as the API has them: `client.sandboxes` (create from a machine's id or name with a
  task, list, get, run, readFile, writeFile, changes, save, saves, rewind, apply with `dry_run`, `on_conflict`, `choose` and `keep`,
  keep, delete), `client.jobs` (start, get with `wait_s`, list, stop), `client.files` (uploadLink, downloadLink), `client.ci`
  (`repos`, and `runs`: list, get, start, wait, log, cancel, rerun) and `client.cd` (`environments`, `releases` and `previews` to read;
  promote, rollback, approve and deny are there for people's keys).
- `sandboxes.create()` takes `copy`: `"auto"`, the default, copies the machine's memory too, so its programs run on in the sandbox,
  when that is quick, and only its files when that would hold a large or busy machine still for long; `"live"` always copies the
  memory; `"files"` never does. `Sandbox.copy` says which it was, and `Sandbox.how` how, in one line. One still being made as
  `wait_s` ends is answered, not refused: its `state` is `"starting"`, and it runs once it is ready.
- `client.codeMode`: `run`, `get`, `stop`, `runs` and `search`. A program is the body of an async function given `wm`, a client signed in
  as your key, and runs beside the API; only what it returns comes back (the Code Mode page of the docs).
- A command before it starts: `deployments.update(deploymentId, { before_start: "npm run migrate" })` runs it once before each
  new version starts, such as a migration - in that version's folder, with its variables and secrets, while the live one goes
  on serving. One that fails, or runs past 30 minutes, starts nothing of that version. Rollbacks, restarts and previews never
  run it. `""` or `null` clears it; `create()`, `addService()` and `stage()` take it too, and `Deployment.before_start` is it,
  or `null`. A run's steps say `before` while it runs.
- `deployments.create()`, `addService()`, `update()` and `stage()` take `health_timeout_s`, from 10 to 900 seconds: a new version
  of an app goes live only once its health check answers with a 2xx or 3xx within that time, and the live one goes on where it
  does not. `0` or `null` turns it off, when any answer within two minutes will do. `Deployment.health_timeout_s` is it, or `null`.
- Watch paths: `deployments.update(deploymentId, { watch: ["api/**", "!**/*.md"] })` deploys it only on a push that changes
  a file one of the patterns matches - from its folder, or from the repository's top with a leading `/`; `!` leaves files
  out. `watch: []` takes them off, and every push deploys it again. `create()`, `addService()` and `stage()` take `watch`
  too, and `Deployment.watch` lists them.
- `deployments.pushImage(deploymentId, { to, username, password_secret, run })` pushes a version of a deployment - the live
  one, or `run`'s - to a registry as a standard container image (`DeployImage`), to run wherever containers run; a private
  registry is signed in to with `username` and `password_secret`, an account's secret by name. It answers once begun,
  `pushing`; `deployments.image(deploymentId)` says how its newest push stands: `pushed`, with `digest`, or `failed`, with
  `failure`.
- `Deployment.private_address` is a service's name in its project's private network, such as `api.internal`, or `null` for a worker, a job, a preview, or one with no name there.
- Sizes are Standard and Ultra, named like `ultra-2x-4gb` (CPU 2X, 4 GB): `kind` is `"standard"` or `"ultra"`, `cpus` is the CPU multiple for Standard too, and the old IDs are still taken in requests.
- A deploy project's protection from floods is off until it is turned on: `deployments.updateProject(projectId, { protection: { on: true,
  per_minute } })` turns it on, and `DeployProtection.on` is `false` for every project that has not.
- `deployments.restart(deploymentId)` starts a deployment's live version again, as it is, with new instances: nothing is
  fetched or built, and the live one answers every visit until the new one takes them. Its run says `why` `restart`, and
  in `rollback_to` the run whose version it starts again; `wait()` follows it.
- A deployment runs all the time unless it is made with `keep_awake: false`: then it sleeps once nobody has visited for
  30 minutes and its app is quiet. `deployments.pause(deploymentId)` stops its app until `deployments.resume(deploymentId)`
  starts it again; paused, its `state` is `"paused"`.
- `deployments.createProject({ name, blocks })` makes a project of blocks (`DeployBlock`), one of each kind - `frontend`,
  `backend`, `worker`, `job` (`database` opens later) - each from a template whose `block` (`DeployTemplate.block`) is its
  kind, or empty. Those from a template are deployed at once, an app's with the `instances` it asks for; an empty one waits
  for its code (`state` `waiting_for_code`, `Deployment.needs` saying what it needs) until `sendFiles()` sends it. Each is
  wired to the others by their addresses: `API_URL` as `${{api.ADDRESS}}`, `WEB_ORIGIN` as `${{web.ADDRESS}}`.
- `deployments.putOnGitHub(projectId)` puts a project of files on GitHub, in a repository made for it - private unless
  `private: false`, named after the project unless `name` - with a folder for each service, each then deploying from its
  folder as pushes change it; `connection` picks the GitHub account where there are several. It opens later
  (`deploy_github` in `client.sizes()`).
- Images and Dockerfiles are no longer described as opening later in the library's words.
- `client.sizes()` (`SizeList`) lists the sizes a machine comes in, and what an hour and a month of each come to
  (`MachineSize`), and what an hour and a month of a deployment of each size come to (`deploy`, each a `DeployPrice`).
  A size is named by its ID - `std-2c4g` is Standard with 2 vCPUs and 4 GB, `lite-512m` Lite with 512 MB - and its
  `kind` is `std` or `lite`. One that cannot be made yet is listed with the rest: `available` is false, and
  `opens_later` says why. Lite names no number of vCPUs (`cpus` and `vcpus` are null), and `memory_gb` may be under 1.
  A deployment's `plan` (`DeployPlan`) says its kind and its size by the same names.
- A deployment can run as several instances at its one address: `client.deployments.addInstance(projectId, deploymentId)`
  adds one - another copy of its live version, built from the same commit with the same variables and secrets - and
  `removeInstance()` takes the newest away. Either applies at once. `Deployment.instances` says how many answer, and
  `DeployMetrics.instances` how many of a deployment's metrics are averaged over. Each instance is charged by the hour
  at its size's price.
- A deployment no longer shows a machine, since a deployment is a service, not a machine. `machine` left `Deployment`
  and its project's instances (`DeployInstance`), no deployment is in `client.machines.list()` or in `usage()`'s
  `machines`, and no machine call reaches one (`NotFoundError`): use `client.deployments` with the deployment's id.
  `usage()` says each deployment's running time and cost in `deployments` (each a `DeploymentUsageLine`), and `total`
  adds both; a `CreditEntry` of a deployment's running time names it in `deployment` and `deployment_name`, its
  `machine` and `machine_name` null; and a `Secret` lists the deployments given it in `deployments`. How a deployment
  runs now is its own to say, beside `asleep`: `running_state` is `running`, `paused`, `stopped`, `archived`, `starting`
  or `recovering`, on a `Deployment` and a `DeployService`.
- `credit.buy()` takes any whole amount from 10 to 25,000 where the account offers the other amount: the credit's
  `buy.other` says it (`CreditOther`: `price_id`, `min`, `max`, `raise`), and a purchase's `checkout.other` too;
  `checkout.quantity` is how many of its price the checkout is opened with. A new account pays up to 1,000 in all until
  one of its purchases has been paid for 14 days: `max` is what is left, and `raise` says how it rises.
- `deployments.create({ template: "nextjs" })` deploys a template - Next.js, React with Vite, Astro, Remix, SvelteKit,
  FastAPI, Django, Flask, Express, Go, Rust, a Node.js app or a site of plain files: its files are sent for you, and it
  builds and starts as the template says, unless you say otherwise; `source`, `start` and `port` are needed but for a
  template. `deployments.templates()` lists them as `DeployTemplate`s, and says why of those that open later. A
  `Deployment` says the template it was made from (`template`) and what its code is built with (`framework`, such as
  `next` or `django`), and so does a `DeployGuess` (`framework`).
- `deployments.lines()` gives an app's lines, each with its time and its stream (stdout or stderr, and system for when
  the app ended), after the `next` of the answer before: ask with it every second or two to follow the app live, or with
  `stream: "stderr"` for its errors.
- `deployments.create()` and `update()` take `push_deploys`, `previews` and `previews_get_secrets`: a push to a
  deployment's branch deploys it again, and a pull request on GitHub into its branch gets a preview of its own.
  `deployments.pushHook()` gives a GitLab deployment's webhook and its token, and `newPushHook()` a new token for it.
- `client.deployments.rollback()` makes an earlier version of a deployment live again: the one live before the live one,
  or the one a run made (`run`) where it is kept - the live version and the two before it. Nothing is fetched or
  built: it starts beside the live version, with the deployment's settings and secrets as they are now. A
  `DeployRun`'s `kept` says its version is kept, its `rollback_to` names the run a rollback made live again, and its `why`
  may be `"rollback"`.
- A deployment's new version starts beside the live one, which goes on answering at its address until the new one does;
  one that does not answer within two minutes is stopped, and the live one goes on. `redeploy()` says so.
- A deployment can show at a domain of yours, such as `shop.example.com`. `deployments.addDomain()` answers the two
  records to make in its DNS, and keep: a CNAME that points it here and a TXT record that proves it is yours. Once both
  are found the domain gets a certificate of its own, and then shows what the deployment's address shows.
  `checkDomain()` checks its records now, `domains()` lists a deployment's domains and how each stands, and
  `removeDomain()` takes one off. Their types are `Domain` and `DomainRecord`.
- A `Deployment` says the deploy project it is a service of and its environment there (`deploy_project`, `environment`).
  `deployments.projects()` lists your deploy projects - each app you deploy, with Production's state and address, its
  last deploy and what it came to this month - and `deployments.project()` gives one with its environments, its
  deployments and their instances, as `DeployProject`.
- `deployments.updateProject()` changes a deploy project's settings at once: `protection.on: false` slows no address
  (the server's own limits stay on), `protection.per_minute` sets how many requests a minute one address may make before
  it is slowed down (100 to 10,000, in steps of 100), and `pushes.deploy_on_push` and `pushes.previews` are set on each
  of its deployments that can take them. A `DeployProject` read alone says its `protection`, with what it slowed today,
  and its `pushes`, as `DeployProtection` and `DeployPushes`.
- A deployment's `url` is its deploy project's name: `https://shop.run.wheelmachine.ai`, or the name with a dash and
  four letters or digits after it where another project has it. A `DeployProject` says it from the moment it is made
  (`address`).
- `deployments.activity()` gives what was done to your deploy projects, the newest first, page after page: who did it -
  a person, an agent you connected by its name, or Wheelmachine - what, and how it went, as `DeployEvent`; narrowed by
  `project`, `who` (`"people"` or `"agents"`) and `search`. A project's last deploy says who did it (`who`).
- A deployment's settings can wait for Deploy: `deployments.stage()` keeps changes of a deployment of a deploy project -
  and `remove: true` its removal - and nothing changes until `deployments.apply()` deploys each deployment with changes
  once, with all of them; where a run fails, the live version stays as it was and its changes wait again, saying why.
  `deployments.changes()` lists what waits, as `DeployChange`, and `discard()` lets one go. A run's `why` may be
  `changes`.
- A deployment says its live run (`live_run`), whether its app is asleep (`asleep`), and how many times its app was
  started again in the last 24 hours (`restarts_24h`, the last at `restarted_at`). Each run says whether it is the live
  one (`live`), who began it (`who`) and how long its build took (`build_s`). `deployments.projects()` gives each
  project's deployments with their state and whether they are asleep (`services`, each a `DeployService`), and how far
  its last deploy is (`last_deploy.progress`).
- A run says the title of the commit it fetched (`message`) and each step it went through, with when it began and ended
  (`steps`, each a `DeployStep`). A deployment says what its code is (`runtime`: `"node"`, `"python"`, `"go"`, `"rust"`,
  `"docker"` or `"static"`), and a `DeployEvent` each deploy's title (`detail`).
- `deployments.createProject()` makes an empty deploy project, at the address of its name at once, which stays until
  `deployments.deleteProject()` deletes it with every deployment in it, its previews too, and all their files - only for
  someone who may delete each of them. `deployments.checkName()` says whether a name is free, and if not, why, as
  `DeployName`.
- `client.notices.list()` gives the notices for your account, the newest first, page after page, as `Notice`
  (`unread: true` for those you have not read); `notices.read()` marks one read, for you alone.
- `deployments.update()` takes `auto_roll`: a deployment is rolled back by itself when its app crashes 3 times in 10
  minutes, to the newest earlier version it keeps known to have been live 10 minutes or more with no
  crash - once for each version that goes live. A `Deployment` says `auto_roll`, and a `DeployRun` says `by_itself` (a `DeployByItself`:
  the version that crashed, how long the one it went back to had been live, or why it did not roll back) and `ended_why`.
- `deployments.redeploy(id, { commit })` fetches a commit one of its runs shows again, as it was, wherever its branch is
  now - a failed version's too - and builds it as a redeploy does; its first 7 characters are enough. Only a commit the
  deployment has run, and not for a deployment of files.
- `deployments.metrics()` gives what a deployment's address was asked, and how it answered, a point a step over the last
  hour, 6 hours, day or 7 days (`range`): its requests, its app's errors (500 or more), those Wheelmachine answered in its
  app's place, how long its app took to begin answering (p50, p95, p99), the bytes it sent, and its CPU use and the most
  memory it held, as `DeployMetrics`. `deployments.projectMetrics()` adds up a deploy project's deployments, or gives one
  of them (`service`). A `Deployment`'s `busy` says when its app is busy, why and for how long (`DeployBusy`).
- A deploy project's variables: `deployments.variables()` lists what its deployments get as their apps start, as
  `DeployVar` - a plain value, a secret by its name from Secrets (never its value), or the address of a deployment of the same environment -
  with the deployments that get each. `addVariable()`, `changeVariable()` and `removeVariable()` make each a change that
  waits for Deploy, as `stage()` does; a `DeployChange`'s `kind` may be `"var"`, and its `field` a variable's name. A
  secret named this way that is no longer in Secrets when Deploy is pressed refuses the deploy, saying so.
- Agents deploy under their account's rules, each `alone`, `ask` or `never`: `preview`, `prod`, `rollback`, `scale`,
  `limit`, `services` and `delete`. `deployments.rules()` reads them as `DeployRules`; a person sets them signed in to the
  dashboard. Under `ask`, an agent's call to change a deployment or its domains is not done: it waits for a person's OK,
  and `WaitingForApproval` is thrown with the `request` it waits as - a `MachineRequest` of kind `deploy` with its `rule`,
  `what`, `call`, `agent`, `deployment` and `deploy_project`, which runs out in a day. `requests.list({ kind: "deploy" })`
  lists them. An agent's call is one made through the hosted MCP server (api.wheelmachine.ai/mcp), signed in or with a
  key given to it; a key used as wm, wm-mcp and the libraries use one acts as its person and never waits. A `DeployEvent` says the rule an agent's call met and how it went past it (`rule`, `approval`, `request`), and
  `deployments.activity()`'s `waiting()` lists the calls waiting that you may decide. `deployments.stage()`, `discard()`
  and `apply()` throw `WaitingForApproval` the same way, and so do `createProject()`, `updateProject()`,
  `deleteProject()`, `addVariable()`, `changeVariable()` and `removeVariable()`.
- `deployments.alerts()` gives a deploy project's alerts - each of the five on or off, and the addresses they are
  e-mailed to - as `DeployAlerts`, and `deployments.setAlerts()` turns them on or off (`alerts`: `crash`, `deploy_fails`,
  `busy`, `errors`, `agent_asks`) and sets where they go (`send_to`: addresses someone in the account who sees the project
  signs in with; an empty list sends them nowhere), at once. All are on as a project is made, and go to the person who
  deployed it until set. Each `DeployAlertTo` has the person's `name` and `person` (their id), and `to` is `null` where the
  organisation's members list shows you no address of theirs: give an entry back as it is, and it goes by its person. An
  agent's call of `setAlerts()` meets the `prod` rule and throws `WaitingForApproval` while it waits, as Deploy's other
  writes do.
- A deploy project holds several services: `deployments.addService(projectId, params)` (`DeployServiceCreateParams`) adds
  one to its Production, in its team and place - from a repository and its branch, with `root` for one folder of a
  repository of several apps (`Deployment.root`), from files, or from a template of one service. The first is deployed at
  once; one added beside others waits for Deploy (`state` `waiting_for_deploy`, and a `DeployChange` of kind `add`):
  nothing of it runs, and nothing is charged, until `apply()` begins its first run, and `discard()` of that change deletes
  it. No two services of a project have the same name. `kind` says how it runs, as `runs_as` does below: `app`, `worker`
  or `job`, a job with its `schedule` and `time_limit_s`. The first app of Production is reached at its project's
  address, every other app at its own name and its project's, `https://api-shop.run.wheelmachine.ai`; a worker or a job
  has none. A retry after a lost connection never adds two, and an agent's call meets the `services` rule.
- `deployments.createProject({ name, template })` makes a project from a template, with each of its services deployed at
  once and wired to the others by its variables. A template of several services (`DeployTemplate.services`, each a
  `DeployTemplateService`), such as `next-go-api`, is deployed only so; each service made from it says its template and
  its own name, `next-go-api/web`.
- A variable's plain value may name another service of its environment and its address, its port, its name inside the
  project once private networks open, or one of its variables - `${{api.ADDRESS}}`, `${{api.PORT}}`,
  `${{api.PRIVATE_ADDRESS}}` (`api.internal`), `${{api.LOG_LEVEL}}` - resolved at each deploy. `DeployVar.references`
  says what it names, and `resolved` what it would be deployed as now. A service that is not there, a variable it has
  not, a secret, and a value that would lead back to itself are refused as it is staged.
- A deployment can run as a worker or as a scheduled job, chosen as it is made (`runs_as`): `deployments.create({ runs_as:
  "worker" })` keeps its start command running all the time, with no web address, and starts it again if it ends;
  `runs_as: "job"` runs it on `schedule` - five fields as cron reads them, in UTC, its runs at least 5 minutes apart - or by
  hand, each run held to `time_limit_s` (an hour when left out; from 60 to 86400), and it sleeps between its runs.
  `update()` and `stage()` change a job's `schedule` and `time_limit_s`. `Deployment` says `runs_as`, `schedule`,
  `next_run_at`, `time_limit_s` and `last_job_run`; a worker's or a job's `port` is null, as its `url` is.
- `deployments.runJob(projectId, deploymentId)` runs a scheduled job now, once (`DeployJobRun`); `jobRuns()` lists its last
  50 runs, the newest first: why each ran and who ran it by hand, when it began and ended, its exit code, how long it took,
  and the end of what it printed. One run goes at a time: a run due while one goes is kept skipped, and says why.
- A deploy project's alerts have `job_fails`: a scheduled job's run failed, or was stopped at its time limit. It is off until
  it is turned on.
- `DeployTemplate.runs_as` says how a deployment made from a template runs: the worker and scheduled job templates can now be
  deployed.
- A deploy project's alerts can go to Slack and Discord channels and Telegram chats too, at most 10 a project:
  `deployments.addChat(projectId, { kind: "slack", webhook_url })` connects a channel by the address of a webhook made in
  it (`kind: "discord"` the same), and `addChat(projectId, { kind: "telegram", bot_token, chat_id })` a Telegram chat by
  your own bot's token and the chat's id (`DeployChatAddParams`). The address or token is sent in that call alone and never
  shown again: a `DeployChat` says its last 4 characters (`ends`). A chat takes the project's alerts as their switches say
  (`alerts: false`: it does not) and the deploy news picked for it whatever they say (`news`, each a `DeployChatNews`:
  `deploy_live`, `deploy_fails`, `rolled_back`, `job_fails`). `chats()` lists them; `changeChat()` changes a chat's
  `name`, `alerts`, `news` or `on` (`DeployChatChangeParams`); `removeChat()` takes one away; `testChat()` sends a test now
  and says whether it went and, if not, why (`DeployChatTest`), one a chat every 10 seconds. After 5 failed tries in a row
  a chat is paused (`state` `paused`, with `why`) until it is turned on again. An agent's change, removal or test of a
  chat meets the `prod` rule and throws `WaitingForApproval` while it waits; an agent cannot connect one where it would
  wait, as a call that waits never keeps a secret.
- `deployments.setScaling(projectId, deploymentId, { min, max, budget })` (`DeployScalingSetParams`) sets how a deployment
  scales by itself as it gets busy and quiet, at once: its fewest and most instances, and what the instances it adds when
  busy may come to in a calendar month, from 5 to 200 in the account's currency. What is left out stays. A deployment's
  `scaling` (`DeployScaling`) says them, what those instances have come to this month (`spent`), and how it stands
  (`state`: `fixed`, `on`, `held` or `waiting`, and its `words`); it is `null` for a worker or a scheduled job, which runs
  as one instance. One that pauses when idle scales the same way, and sleeps only while it runs one instance. A deploy
  project's alerts have `scaling_held`, off until it is turned on. An agent's call
  meets the `scale` rule, and one raising the budget the `limit` rule too, and throws `WaitingForApproval` while it waits.
- `deployments.tcpPorts()`, `addTCPPort()` and `removeTCPPort()` (`TCPPortList`, `TCPPort`, `TCPPortRefusal`,
  `TCPPortAddParams`): a deployment's TCP ports, for an app that speaks something other than HTTP - a database, a message
  broker, a game's server - reached from anywhere at a public port of its own (`public_port` asks for one), every byte
  both ways as it is sent. TCP ports open later: until then an add is refused, and `client.sizes()` says so (`deploy_tcp`,
  a `DeployTCPState`).
- `deployments.createEnvironment(projectId, { name: "staging" })` copies a deploy project's Production - or the
  environment `from` names (`den_...`) - into a new environment (`DeployEnvironmentCreateParams`): every service of it,
  with its settings, its plain variables and its secrets by name, deployed at once from the version live there, nothing
  built, at an address of its own and with no domain; what it copies is left as it is. `wait()` follows each of its
  `services`. `environments()` lists a project's environments, `environment()` reads one, and `deleteEnvironment()`
  deletes one with every service of it; Production goes only with its project. A `DeployEnvironment` has `from`,
  `address`, `services` and `ready_ms`, its `kind` may be `copy`, and so may a deployment's. Each service of a copy is
  charged as every service is, and an account holds only so many copies and previews at once.
- `deployments.updateProject(project, { protection: { under_attack: true } })` puts a deploy project under attack:
  visitors' browsers pass a short check before its apps, and programs calling them are told to wait; `false` takes it
  out, and a project's `protection.under_attack` says which.
- `deployments.detect()` suggests code that is one program with nothing to install - a lone `server.js`, `index.ts` or `main.py` -
  started as it is, nothing built. `Deployment.runtime` and `DeployGuess.runtime` may be `bun` or `deno`: a `package.json` beside
  Bun's `bun.lock` or `bun.lockb` is installed, built and started with Bun, and a `deno.json` with a `start` task with its tasks.
- `deployments.detect()` suggests code with a Dockerfile in its top folder built from it (`dockerfile`), whatever code is beside it,
  which `runtime` says; `{ as_code: true }` suggests such code as code, as when its build or start is given.
- `ci.runs.start({ ci_repo, change: { base, branch, patch } })` runs a change not pushed, sent whole - as `wm ci run` sends
  the change in a checkout on your own computer: `base` the commit on the host it grew from, `branch` its branch, and `patch`
  what the checkout holds beyond that commit, as `git diff --binary` writes it, in base64, 4 MB at most before base64. It runs
  as a change read in a machine does, with no secret: its `why` is `machine`, and its `from_machine` null.
- `ci.runs.wait(id, { until: "failure" })` and `ci.run({ ..., until: "failure" })` answer at a run's first failure, said the
  moment its step fails, while its other steps still run: its `failures` hold it, its `state` still `running`. `until` is
  `"end"`, as when it is left out, or `"failure"`.
- A run's failure can be said early, while its step still runs: `early` is true, and `test` names the test that failed. Its
  step decides: its own failure takes its place, or, where the step passes, it is taken away. `ci.runs.wait` and `ci.run` with
  `until: "failure"` go on past it, to a failed step, and `ci.run`'s `failure` is a failed step's before one said early. Each
  wait says how many failures were seen: `failures` in `CIRunWaitParams`, as one said early ends no step.
- The AI apps and Ollama are added to a machine when they are wanted: `App.added` says whether one is in the machine, and
  `App.bytes` how much of its disk it takes, or would take. `apps.turnOn()` adds one first, which may take up to three minutes
  in all, and `apps.turnOff()` takes it out again, its own settings kept. `apps.givePermission(machineId, holderId)` lets a
  key or a connected agent add and remove one machine's AI apps, `apps.listPermissions()` lists who may and
  `apps.takePermission()` takes it away; `apps.listChanges()` lists the AI apps agents added and removed there, and
  `apps.undoChange()` undoes one, for 24 hours (`MachinePermission`, `AppChange`).
- A run of a workflow file's `event` can be `schedule`: a run one of the file's crons started, on the branch the
  repository's worker follows (`CIRun`).
- A run's `why` can be `tag`: a tag's push on GitHub, which starts each workflow whose `on.push` keeps the tag, at the tag's
  commit - its `branch` the tag, and its `event` `push` (`CIRun`).
- A run's `why` and `event` can be `workflow_run`: a run another workflow's run here started as it was requested, began or
  ended, as GitHub's `workflow_run` starts one - on the default branch, at its newest commit (`CIRun`).
- A run of a workflow file's `event` can be `pull_request_target`: a private repository's pull request's run of a file
  whose `on` takes it, with the file and the code of the repository's default branch - its `branch` and its `commit` -
  never the pull request's own, its checks on the pull request's head. It is never `sealed`: a fork's pull request's run
  gets the repository's secrets, unless `forks` is `off`. A public repository's pull requests start none, as GitHub blocks
  the event there by default (`CIRun`).

## 0.1.5

- Deploy is open: `client.deployments` puts an app on the internet from a repository of your connections, a public
  repository's https address or an archive of files (`sendFiles()`), on a machine of its own at a public address, and
  follows, reads, changes, redeploys and deletes it. Its calls no longer say they are not open yet.
- `client.machines.repositories()` says which repositories a machine reaches, to read or to push too, and whether a push
  will go, and `client.machines.openPullRequest()` opens a pull request from a branch: on GitHub at once, under the name
  of the person who holds the machine, and on GitLab its `run` is the line of git to run in the machine's clone, which
  opens a merge request as it pushes. Only the person who holds the machine may open one, a retry never opens two, and
  neither call merges, approves or closes anything. Their types are `MachineRepositories`, `PullRequestParams` and
  `PullRequest`.
- A machine pauses no sooner than 30 minutes idle, and one set to less now waits 30 minutes: `machines.create()`'s
  `idle_after_s` is 1800 when left out, where it was 300, and less is refused.
- A machine whose internet is `"closed"` now has none, in or out, and no name lookups: a public port of it answers only
  as a private one. Whatever a machine's internet, its team's repositories and folders still work where given.
  `NetworkPolicy.internet` says so.

## 0.1.4

- A machine's desktop, seen and worked: `client.machines.screenshot()` gives a picture of it (`pictureBytes()` gives its
  file); `click()` and `scroll()` act at places read off a picture, and `type()` and `keys()` type and press keys;
  `useScreen()` does several of these in order, with moves, drags and waits, and can give a picture after.
  `machines.create({ desktop: true })` turns the desktop on behind the answer, so that a first picture finds it ready.
- `useScreen()` and the calls made of it are never sent again once they may have reached the API, not even when refused
  for a moment, so a click or a word is never done twice.
- Characters that aren't on an English keyboard, such as accents, Russian, Chinese or emoji, can come out wrong when typed.
  Take a picture after typing them to check; a password box can't be checked this way.
- A command (`exec`) answered 503 is no longer sent again, unless the answer says it never reached its machine (`not_run`).
  It used to be sent up to four times in all, and it could run each time.
- The words on `ExecResult.truncated` say what it means: the output was too long, and was cut (past 8 MiB of a stream, or
  as little as 5 MiB) or left out when it could not be brought back, with `exit_code` still said. They said only that it
  was cut at 8 MiB.

## 0.1.3

- An account counted in pounds or euros reads its balance, its credit and its prices in that currency.
- `credit.balance`, `credit.currency` and each entry's `amount` are new. `balance_usd` and `amount_usd` still work, and
  are deprecated.
- `client.credit.setCurrency()` changes the account's currency, until your first purchase or until we change it for
  you. `client.credit.buy(25)` now buys 25 of that currency.
- `closed` now says what still works, and the words are plainer.

## 0.1.2

First release.

- The whole Wheelmachine API from TypeScript, method for method, with retries that never make two of anything.
- ES modules for Node 18 or later, calling the API with the runtime's own `fetch`; no dependencies.
