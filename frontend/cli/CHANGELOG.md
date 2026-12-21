# Changelog

`wm`, the Wheelmachine command line, and `wm-mcp`, its MCP server for agents. Each release is tagged `wm-v<version>`.

## 0.1.7

- CI and CD are open to every account: `wm -h` names `wm ci` and `wm cd`, the README tells of them, and `wm-mcp` lists
  their tools wherever the API says CI is open to its key, as it does now for every key.
- `wm-mcp` gains `list_ci_runners`, which the hosted MCP server has too: an agent reads a repository's runners - computers
  of the person's own that do part of the work of its runs - and the computers linked with each, never a token.
- A runner can be asked for: `wm ci runners ask <repo>`, with `--name` and `--why`, asks, and a person approves the ask on
  the dashboard's Requests page - in an organisation, an owner or an admin too. Its answer is the one command to run on the
  computer that is to do the work, `WM_CI_RUNNER_CLAIM=<code> wm ci runner` - the code in its environment, never on a
  command line others on the computer can read - which waits for the approval, takes the runner's token once, keeps it in a
  file only that computer's user can read under wm's own folder, and links with it: wm never shows the token. The code can
  be given on the first line of a file named by `--claim-file`, or with `--claim`, too; started again with the same code,
  it links with the token it kept. The first computer that claims a code is the only one that can take its token: each
  claim says a secret of that computer's own - made from a key wm keeps in its folder, which only that computer's user can
  read - and its name, which the Requests page shows, and a claim from another computer is told that another claimed it
  first. `wm requests --runners` lists such asks, with the computer that claimed each. `wm-mcp` gains `ask_for_ci_runner`,
  which the hosted MCP server has too, to ask and answer that command; and `start_ci_runner`, its own, which asks and starts
  that command on its own computer, in the background, never answering the code or the token, and never handing the runner
  the key wm-mcp calls the API with. The Go client has `AskCIRunner`, `ClaimCIRunner` and `ListRunnerRequests`.
- `wm-mcp` gains `list_code` and `list_team_repositories`, which the hosted MCP server has too: an agent reads the account's
  code hosts, the repositories given to its person's teams and, for those who give teams repositories, what a connection
  reaches - never a token. The words it gives agents say who connects code and gives it to teams.
- `wm requests ask repo <owner/name> --team <team>` asks, in an organisation, that a team of yours be given a repository of
  its code, to read - or with `--write` to push to it too: it waits for your own OK in the dashboard, then for a full manager
  of the team, an owner or an admin. `wm requests` lists such asks, and shows what came of one. `wm-mcp` gains
  `ask_for_repository`, which the hosted MCP server has too: an agent asks the same way, and never decides.
- `wm code make <connection> <name>` makes a new repository on a connected GitHub account or GitLab group, with a
  README, and gives it to a team at once, so its machines and agents work on it straight away: private unless
  `--public`, given to the team `--team` names - left out, your one team - to push to unless `--read`, and with
  `--description` its one line. In an organisation its owners and admins make repositories, and in your own account you
  do; an agent's key makes private ones alone. `wm-mcp` gains `make_repository`, which the hosted MCP server has too,
  and the Go client `MakeRepository`.
- `wm code grant <team> <connection> every <read|write>` gives a team every repository a connection reaches, now and
  later, as one grant: `wm code` lists it as every repository of that connection, and `wm code revoke` takes it away.
  Where a team is given a repository alone too, the grant that gives more holds. In your own account, a connection you
  make gives your teams every repository it reaches, to push too. The Go client's `GrantCode` takes `api.EveryRepo` for
  it, and `wm-mcp`'s `list_team_repositories` says such a grant with `*` for its repository.

## 0.1.6

- `wm ci runner` links a computer of your own - a laptop, a server, a sandbox anywhere - to a repository's runner, and the
  computer then takes part of the repository's CI runs, a share of their steps at a time, until it is stopped or the runner
  is withdrawn. It takes the runner's token from `WM_CI_RUNNER_TOKEN`, or from the first line of a file named by
  `--token-file`, never from the command line, where anyone on the computer can read it; and it does not pass
  `WM_CI_RUNNER_TOKEN` on to the commands it runs. `--dir` names the folder it works in, and `--id` the computer's name
  among the runner's.
- `wm ci runners <repo>` lists a repository's runners: each one's id, name and when it was made, how many of its computers
  are linked and how many of those are busy, and each computer as it said itself. `wm ci runners add <repo>` makes one,
  named with `--name`, and shows its token this once, with how to start a computer with it;
  `wm ci runners rm <repo> <runner>` withdraws one, and its token works no more. A person makes and withdraws runners, never
  an agent - in an organisation, its owners and admins. The Go client has `CIRunners`, `CreateCIRunner`, `DeleteCIRunner`,
  `CIRunner` and `CIRunnerComputer`.
- A run waiting to start says what for in its `waiting` - its worker, its turn, a host to take its copy, to start again,
  or a person to start it (a pull request from a fork) - with since when, why, how many times its copy was asked for and
  when next, how many runs are ahead of it, and the latest it waits; `watch_ci` and `wm ci show` say it. Its
  `timings.waited_s` is how long it waited to start, apart from `copy_s`, the making of its copy, and a slow run's time
  leaves its waits out. `wm ci days` and `list_ci_days` say how many runs waited for their copies, and for how long. The
  Go client has `CIRun.Waiting`, `CIWaiting` and `Timings.WaitedS`.
- `wm-mcp`'s `watch_ci`, as the hosted MCP server's, waits for a repository's worker to be ready, given `repo` in place of
  `run` - made ready after `ready_after`, which `refresh_ci`'s answer now says in its `next`. Its answer says how far the
  worker's warm has got: what it is doing, the step it runs, how many of its steps have ended of how many, how long so far,
  and about how long is left. A run says the steps it runs now in its `running`, and with `steps` one that has ended lists
  each of its steps. The Go client has `WaitCIRepo`, `CIWorker.Warm` and `CIRun.Running`.
- `wm ci log` and the agents' `read_ci_log`, in `wm-mcp` as in the hosted MCP server, read the end of the log of any step of a
  run that ran, passed or failed - a test's output, a benchmark's timings - as a run now keeps every such step's: by its name
  with `--step` (`step`), or in a run of a GitHub workflow by its job and its number or its name. A step that did not run - its
  earlier pass reused, or skipped - has no log, and the answer says so.
- `wm ci days <repo>` shows a repository's runs by day, UTC - the last 7, or `--days` up to 31: how many passed, failed, were
  canceled or ended in an error, each error by its cause, and how many times a run started again by itself after an error on
  Wheelmachine's side - and how many of its errors were on Wheelmachine's side, 1 in how many runs. Agents read the same through
  `list_ci_days`, in `wm-mcp` as in the hosted MCP server.
- `watch_ci` says that a push, a pull request or a group of GitHub's merge queue whose code passed before, with the same worker
  and settings, ends passed at once, its words naming that run, as the API's runs say.
- `wm ci queue` is Wheelflow's own merge queue, for a repository on GitHub: `wm ci set <repo> --queue on` turns it on, and
  `--queue-branches main,release/*`, `--queue-depth`, `--queue-method merge|squash|rebase` and `--queue-retry on|off` set the
  branches it is on for, how many of a line it tests at once, how it merges and whether a failed test runs once more.
  `wm ci queue add <repo> <pr>` adds a pull request to its branch's line - first with `--jump`, saying how many tests started
  again - `wm ci queue <repo>` shows a line, `wm ci queue show <repo> <pr>` one pull request's place or why it left, and
  `wm ci queue rm <repo> <pr>` takes one out: added again within 10 minutes, it is back in its place. Each is tested as its
  branch will be once it merges, and merged on GitHub at the head tested, in the name of whoever added it through their linked
  GitHub account, else by Wheelmachine's GitHub App. `wm ci runs` says `queue` and the pull requests a test of it merges, and
  `wm ci show` `Wheelflow's merge queue: #12 into main`. Agents reach it through `list_ci_queue`, `add_to_ci_queue`,
  `remove_from_ci_queue` and `set_ci`, in `wm-mcp` as in the hosted MCP server.
- `wm ci fix <repo> <pr>` is Wheelflow's clash fixer, for a repository on GitHub: a model fixes a pull request's clashes with
  the branch it merges into on the account's own Anthropic key - its secret `ANTHROPIC_API_KEY` - in a copy of the
  repository's worker given no secret, and once no marker is left, only the clashing lines were changed and the checks the
  change reaches pass, one merge commit by Wheelflow is pushed to the pull request's own branch. It answers at once;
  `--watch` follows it to its end. `wm ci fixes [<repo>]` lists them (`--pr`, `--state`), `wm ci fix show <fix> [--log]`
  reads one - what it chose, each file it changed, the run of its checks, what it cost, and each step it took - and
  `wm ci fix undo <fix>` sets the pull request's branch back within a day, while nothing was pushed on top. `wm ci set`
  takes `--fix-clashes queue|off`, whether a queued pull request that clashes is fixed, `--fix-scope clashes|wide`,
  `--fix-model`, `--fix-cap` ($2 at first) and `--fix-month` ($50); `wm ci show` says them, and what the fixes cost this
  month, and `wm ci queue show` a queued pull request's fix. The model's use is the account's: Wheelmachine bills none of
  it. Agents reach it through `fix_ci_clash`, `list_ci_fixes`, `undo_ci_fix` and `set_ci`, in `wm-mcp` as in the hosted MCP
  server.
- `wm ci set <repo> --fix-failures pulls` has a pull request of the repository's own whose checks failed fixed with nobody
  asking, on the account's own Anthropic key: its code changed so that the steps that failed pass - never a test or how the
  checks run - and one commit by Wheelflow pushed to its branch once those steps ran again and passed. Only a person turns it
  on; an agent may turn it off (`set_ci`'s `fix_failures`). `wm ci show` says it, `wm ci fixes` says what each fix took on -
  clashes or failing checks - and `wm ci fix show` the run whose checks failed.
- `wm ci set <repo> --revert-breaks pulls` has a push to the branch the repository's worker follows whose checks failed,
  where the push before it passed at its parent, reverted with nobody asking: in a pull request of its own, opened once each
  step that failed ran again on the revert and passed, every other check with them. Nothing is pushed to the branch itself,
  and no model is asked. Only a person turns it on; an agent may turn it off (`set_ci`'s `revert_breaks`). `wm ci fixes`
  lists a revert as one, and `wm ci fix show` says the commit it reverts, the run that failed there and the pull request it
  opened.
- `wm ci workflows <repo> [--commit <sha>]` lists a repository's GitHub workflow files as Wheelflow reads them: each file's
  events with their filters, its problems at their lines - GitHub runs no file with one - the secrets it reads that its runs
  are not given, and each check its jobs make, one a leg of a job's matrix, named as GitHub names it, with whether it runs
  here, or why not.
- `wm ci show` says a run of a GitHub workflow file - the file, its run's number and attempt, the event it ran as and its
  title - and lists its legs, those that failed first, each with its state, how long it took and what was said of it; it
  counts the legs that passed and failed where a run of the checks Wheelflow finds counts its steps. `wm ci watch` lists
  them too as the run ends.
- `wm ci log <run> [--job <name>] [--step <n|name>]` prints the end of a failed step's log, its last 64 KB: with no
  `--step`, the run's first failure's - or with `--job`, in a run of a GitHub workflow, that job's first failed step's.
  `--step` names the step as the run's failures say it, such as `test (18) / Run make`, or with `--job` by its number or its
  name. An agent's `read_ci_log` reads it with the lines that say an error first, each by its number, and `watch_ci` says a
  workflow's run's legs, those that failed first.
- `wm ci rerun` runs a run of a GitHub workflow file again whole, as GitHub's Re-run all jobs does: as its next attempt, of the
  same commit and event, with the same jobs and the actions its run pinned. `rerun_ci` does too.
- `wm ci rerun <run> --job <leg>` runs one leg of a GitHub workflow's run again - by its id, its name, such as `test (18)`, or
  its job's key, each of whose legs runs - and `--failed` each leg that failed or was canceled, as GitHub's Re-run of a job and
  Re-run failed jobs do: each with the legs that need it, every other leg kept as it ended and giving those that run its
  outputs and artifacts. `wm ci show` says each leg kept, with the attempt it ran in. `rerun_ci` takes `failed` too, and
  `watch_ci` says how many legs a run kept.
- `wm ci run <repo> --workflow deploy.yml --input environment=staging` runs a workflow file by hand, as GitHub's Run workflow
  does: as the `workflow_dispatch` event, given each input as `name=value` and each one not given its default - `--by-hand`
  alone gives each its default. An input the file does not declare, one required left out, or a value not of its input's
  type is refused, saying so. `wm ci show` says the inputs a run was given, and `run_ci` takes `inputs` too.
- `wm ci run <repo> --workflow ci.yml` runs one of a repository's GitHub workflow files alone - by its path, its file's name or
  its name - at `--commit`, or at `--branch`'s newest: every job of it, as a push of that commit runs it, each leg a check of
  its own on GitHub. It says the run's workflow and number. `run_ci` takes `workflow` too.
- `wm ci run <repo> --stack 12,13` merges pull requests on the commit first, one after another in their order - as the branch
  will be once each merges - and runs the checks on what they make; `12@<commit>` merges that commit of one, and its newest
  where none is named. A pull request that does not merge cleanly ends the run failed at once. `wm ci runs` says the stack
  beside why it ran, such as `api +#12 +#13`, and `wm ci show` each head merged, the tree they made, and a clash: the pull
  request, what it clashes with - the branch, or a pull request ahead of it - and the files. `run_ci` takes `stack` too.
- Each group GitHub's merge queue tests runs on its own, on the queue's branch for it: `wm ci runs` says `merge_group` and the
  pull request the group ends with, such as `merge_group #7`, and `wm ci show` says `GitHub's merge queue: #7 into main`.
- A pull request from a fork runs its checks sealed - with no secret, none of what the repository's other runs reach, and its
  pull request's commit alone fetched, from the repository's own ref for it: `wm ci runs` says `sealed` beside why it ran,
  and `wm ci show` says it. A first-time contributor's waits for a person instead of starting: `wm ci start <run> --watch`
  starts it - as Run it on its GitHub check run does, for someone who may write to the repository - and `wm ci watch` of one
  still waiting says so, with how to start it. A Re-run on GitHub of a fork's pull request by someone who may not write to
  the repository waits the same way. One nobody starts in 30 days ends, canceled. `wm ci set <repo> --forks off`
  runs none, and `--first-timers run` starts a first-time contributor's at once; each command that shows a repository says
  which it does.
- `wm ci set <repo> --secrets-to workflows` keeps a repository's secrets to the jobs of its workflow files, where a step gets
  only the secrets it names, as on GitHub; a run of the checks Wheelflow finds gets none. `all`, as at first, gives them to
  every run. Each command that shows a repository says it beside its secrets.
- `wm ci set <repo> --oidc on|off` says whether a repository's runs may sign in to AWS, Google Cloud or Azure with no stored
  key: each run's steps ask for a token of their own at `WHEELMACHINE_OIDC_REQUEST_URL` with
  `WHEELMACHINE_OIDC_REQUEST_TOKEN`, as GitHub Actions' steps do. On at first. `wm ci show <repo>`, by its path or its id, shows
  a repository's settings and the issuer and subjects a cloud's trust rule names - its issuer
  (`https://api.wheelmachine.ai/v1/ci/oidc/<account>`), `repo:<owner>/<repo>:ref:refs/heads/<branch>` for its branch's runs
  and `repo:<owner>/<repo>:pull_request` for a pull request's - to paste into it. With an agent's key, `--oidc off` is taken
  and `--oidc on` refused while it is off: its people turn it on.
- `wm ci files <run>` lists the files a run saved as it ended, each its name and size: those of its checkout its repository's
  settings name in `[files] save`, such as `["dist/**", "coverage/lcov.info"]` - 1,000 files at most, 100 MB of them and 25 MB
  packed - and says why any it names were left out. `--get <name>` writes one of them whole beside you under its own name, or
  where `--to` says (`-` for the output).
- `wm ci tests <run>` lists each test a run ran, those that failed first: its suite, its state - passed, failed, skipped, or
  flaky where it failed and then passed run again in the same run - and how long it took; and of one that failed, where it
  failed and what it said. `--failed` lists those that failed alone, `--state` those of one state, `--name` those with a part in
  their names, and `--limit` how many at most. Go's tests are read as they run, and any other tool's from the JUnit XML reports
  the steps write. `wm ci show` says how many passed, failed, were skipped and were flaky.
- A run much slower than its usual says so: `wm ci runs` shows its usual beside what it took, and `wm ci show` says by how much
  and which step grew the most, such as "2 min 10 s, where it takes 48 s; go test ./api took 1 min 10 s more". Its usual is the
  median of the repository's last 20 passed runs of its kind - pushes to the branch its worker follows, pull requests, or a
  schedule's - where there are 5 at least, and a run is slow where it took more than 1.5 times that, and 30 seconds more at
  least. `wm ci set <repo> --alert-slow off` stops telling the person who pushed, and `on`, as it is at first, tells them again.
- A push or a pull request whose change reaches none of a repository's steps - a README, prose no step reads, files outside
  the folders `only` keeps to - ends passed at once with no copy of its worker made, where every step passed on the commit its
  worker was last made ready at: `wm ci runs` says "nothing to test" where it counts a run's steps, and `wm ci show` says its
  words, with the files it changed, such as "Nothing to test: the change reaches no step (README.md)". A change to
  `.wheelmachine/`, a lockfile or a build file, a push by force or a branch's first push, and runs on GitLab run their steps.
- `wm ci set <repo> --agents-rerun off` keeps agents from running a repository's runs again and from opening its failed runs -
  keeping them longer, making a sandbox of one, or working in it - each refused to an agent, naming the setting; a person is
  never refused, and only a person changes it. `on`, as it is at first, lets agents again; each command that shows a
  repository says which it does.
- A push's or a pull request's run on a branch cancels the runs a push or a pull request began there before it that are still
  going, each saying the newer commit that canceled it. The branch a repository's worker follows is never canceled this way, nor
  is a run asked for with `wm ci run` or `wm ci rerun`. `wm ci set <repo> --cancel-older off` lets them run to their end, and
  `on` cancels them again; each command that shows a repository says which it does.
- `wm ci set <repo>` sets a repository's alerts, each `on` at first or `off`: `--alert-failed`, `--alert-fixed` and
  `--alert-cant-start` say what the person who pushed is told of - a run that failed, a run that passed on a branch whose run
  before it failed, and that runs can't start - `--alert-email` whether by e-mail, and `--alert-folded` whether a failing step is
  told once on its branch until a run passes there. `--slack <address>` tells a Slack channel as well, by its incoming webhook,
  shown again only by its last 4 characters; `--slack off` and `on` are its switch, and `--slack none` takes it away. `wm ci ls`
  says first where a repository's runs can't start, and each command that shows a repository says that and its alerts.
- `wm ci set <repo> --webhook <address>` sends each run's end to an `https://` address of yours as JSON, signed: the
  `Wheelmachine-Signature` header is `sha256=` and the body's HMAC-SHA256 under the hook's secret, which the command shows this
  once. `--webhook off` and `on` are its switch, and `--webhook none` takes it away.
- Wheelflow runs a repository's checks on its own CI machines, made for CI and CD alone: 2 CPUs and 8 GB, 4 GB of memory for
  each CPU. `wm ci setup` makes a repository's worker at it, and `wm ci set <repo> --cpus 2` moves one set up before - with
  2 GB for each CPU - to it: its worker is made at it when it is next made warm - a push to its branch, or `wm ci refresh` -
  and its runs' copies are made at it from then. 4 and 8 CPUs open later. Each command that shows a repository says its size
  with its memory, `wm sizes` lists CI's sizes in a table of their own with their prices, and agents read the same through
  `setup_ci`, `set_ci` and `list_sizes` (under `ci`), in `wm-mcp` as in the hosted MCP server.
- A push whose newest commit's message holds `[skip ci]`, `[ci skip]`, `[no ci]`, `[skip actions]` or `[actions skip]`, in any
  case, begins no run, nor does a GitLab merge request whose newest commit's message holds one. `wm ci set <repo> --skip-marked
  off` runs them too, and `on` skips them again; each command that shows a repository says which it does.
- `wm ci set <repo> --pause` pauses a repository: a push, a pull request or a schedule begins no run of it, and `wm ci run` and
  `wm ci rerun` are refused, saying how it is resumed. `--resume` resumes it. Each command that shows a repository says when it is
  paused.
- Each command that shows a CI repository says its badge - the address of a picture of its newest result on the branch its
  worker follows, read with no key - and the README line that shows it. `wm ci set <repo> --new-badge` gives it a new address,
  and the one before answers no more.
- `wm ci set <repo> --keep 7d|30d|90d` sets how long a repository's runs' logs are kept after they end, `30d` by default: past it
  they are deleted, the runs and their results kept. Each command that shows a repository says it.
- `wm ci set <repo> --timeout 15m|30m|1h|6h` sets how long a repository's runs may go: one still going then is stopped, and fails
  saying "Stopped after 30 min, in" the step it was in. `30m` for a repository set up now, `1h` for one set up before, as each
  command that shows a repository says. In an organisation, its owners and admins change it.
- `wm ci run` with nothing named, in a folder where you work on a repository in your computer in the cloud or a sandbox, checks
  the changes there - the commits not pushed and the files not committed - on the commit they grew from: the repository is the
  checkout's origin, the computer the one `WHEELMACHINE_MACHINE_ID` names (every command, job and terminal there is given it), and
  `--path` another folder there. `--machine` and `--folder` work as before.
- `wm ci show` says a run's coverage, such as `coverage 71.3%`, where its steps wrote coverage reports.
- `wm ci rerun <run> [--job <name>] [--watch]` runs a run that ended again, as a new run at its commit: all of its checks, or with
  `--job` one job alone (a step's name, as `wm ci show` lists it), every other job kept as it ended. `wm ci show` says what a run
  runs again.
- `wm deploy --var NAME=value` (repeat for more; `NAME=` for an empty value) gives a deployment, or a service with `--into`, variables
  of its own as it is made: its first build and its first start have them, with nothing to apply. `wm-mcp`'s `deploy_app` and
  `deploy_service` take `variables`, and the Go client's `DeploymentCreate` and `DeployServiceCreate` have `Variables`. A name
  given with `--secret` too is refused: a name goes in one of the two.
- `wm deploy --database NAME` links a deployment, or a service with `--into`, to a database of the account, by its name or its id:
  its build and every start get the database's address and its public key, under the names apps written with supabase-js read
  them by (`SUPABASE_URL`, `SUPABASE_ANON_KEY`, `SUPABASE_PUBLISHABLE_KEY`, and their `NEXT_PUBLIC_` and `VITE_` forms). A name
  given with `--var` or `--secret` keeps its own value. `wm-mcp`'s `deploy_app` and `deploy_service` take `database`, the Go
  client's `DeploymentCreate` and `DeployServiceCreate` have `Database`, and `DeployVar.FromDatabase` says which database and
  which of its values a variable is, never the key.
- `wm deploy --idle-after 15m` and `wm deployments set --idle-after`: a deployment that sleeps when idle sleeps once nobody
  has visited for as long as it says, from 5m to 24h, in whole seconds, rather than after 30 minutes; it turns Sleep when idle
  on too, and it is refused beside `--always-on`, for a worker or a job, and with `--stage`, as it changes at once and its app
  is not started again. `wm deployments get` says "Sleeps when idle: after 15m 00s with no visit". `wm-mcp`'s `deploy_app`,
  `deploy_service` and `change_deployment` take it as `idle_after_s`, in seconds, as the API does, and `get_deployment` reads
  it back; the Go client's `Deployment`, `DeploymentCreate`, `DeploymentChange` and `DeployServiceCreate` have `IdleAfterS`
  (`DeployIdleAfterLeast`, `DeployIdleAfterMost`).
- `wm-mcp`'s `deploy_app` and `deploy_service` answer what the deployment comes to at its size, in the account's currency, as
  the API says it (`estimate`): an hour, a month left on all month, and a line saying both - "About $4.20 if left on all month:
  $0.0058 an hour, charged by the second while it runs." `wm deploy --json` says it too, and the Go client's `Deployment` has
  `Estimate` (`DeployEstimate`).
- `wm deployments set --size <ID>` and `wm-mcp`'s `change_deployment` `size`: a deployment's size changed after it is made. A
  run starts at once that moves it to the new size while its live version serves on - a worker, and an app with a disk, stop
  first - and it is charged at the new size by the second from then; with `--stage` (`stage`) the change waits for Deploy with
  its project's others. The Go client's `DeploymentChange.Plan` (`DeploySizeChange`).
- `wm-mcp`'s `deployment_runs` says, of the live run, how many times its app was started again once it ended by itself, when it
  last was and the exit code it had ended with (`restarts`), as the API says it; the app's log, which `deployment_logs` reads,
  says each as it comes: "Started again 0.4 s after it ended." `wm deployments runs --json` says it too, and the Go client's
  `DeployRun` has `Restarts` (`DeployRestarts`).
- `wm-mcp`'s `get_deployment` says, once a deployment has run a day at its size, a cheaper size its metrics of that day show would
  do, and what it would cost, as the API says it of a deployment read alone (`size_note`): "It used at most 90 MB and 1% CPU in
  the last day: standard-2x-512mb would come to $4.20 if left on all month, not $36.50." Its size is never changed by itself.
  `wm deployments get --json` says it too, and the Go client's `Deployment` has `SizeNote` (`DeploySizeNote`).
- A deployment that names no size - none of `--size`, `--cpus` and `--type` in `wm deploy`, nor of `size`, `cpus` and `type` in
  `wm-mcp`'s `deploy_app` and `deploy_service` - is made at the smallest size that fits what it is: Standard CPU 2X · 512 MB for
  most, Standard CPU 4X · 1 GB for a Next.js, Go or Rust build and for one from a Dockerfile, and Ultra CPU 2X · 4 GB for MySQL.
  It was Ultra CPU 2X · 4 GB for all. `detect_app` says it as `size`, and `wm deploy`, `deploy_app` and `deploy_service` make code
  they read at it; the Go client's `DeployGuess`, `DeployTemplate` and `DeployTemplateService` have `Size`, and its `DeployDetect`
  has `Image`, an image by its name asked alone, whose guess says the size it starts at. `cpus` has no default
  now in `deploy_app` and `deploy_service`, nor in `wm deploy --cpus`'s help: an agent's client that fills in a default no longer
  makes Ultra CPU 2X of one that said none.
- `wm-mcp` has every tool of a team's databases (Wheelbase) that the hosted MCP server has, with the same names, arguments, words
  and answers, each made of calls to the public API: it lists them where Wheelbase is open to the key's account. A step your rules
  keep for a person answers its request, with a link to show them, and waits for their OK; `wm-mcp` never approves one itself.
  The Go client's `Raw`, a call by its route answered as it came, `FindDatabase` and `IsDatabaseID`.
- No machine is made with hardware beyond its size, and nothing offers any: `wm` no longer lists it or takes it in `wm machines create`,
  `wm-mcp`'s `create_machine` no longer takes it, and `wm me`, `wm machines get` and `wm projects rules` no longer say a limit,
  a size or a rule of it.
- `wm deployments autoscaling <project> [on | off]`, and `wm-mcp`'s `deploy_autoscaling` and `set_deploy_autoscaling`: a project's
  autoscaling switch, read - what it does to each service, what an hour of each costs and the most instances each runs - and
  turned. It says how many each at most only where that is the same for all of them, else what they come to an hour alone. On
  takes the code we e-mail you, which `wm` asks for as it does for a key with full access; an agent never has it, so `wm-mcp`
  tells it to leave turning it on to its person. Off takes none. The Go client's `DeployAutoscaling()`, `SetDeployAutoscaling()`
  and `DeployAutoscaleService.Most`.
- The Go client's `DeployScaling.Autoscaling`, and the state `api.DeployScalingAuto`: whether its project's autoscaling switch is
  on, so that it runs from its fewest up to 100 instances - up to its own most, where its scaling was set - as busy as it is.
  `wm deployments scale` and `wm-mcp`'s `scale_deployment` say how a deployment scales now: as many instances at once as carry
  it, within seconds of its growing busy, and what it no longer needs given back after 5 quiet minutes.
- `wm machines create --root` makes a machine whose commands and terminals run as root, unless one asks for its user:
  `wm exec`, `wm sh` and `wm ssh` take `--root=false` for that, and left without `--root` run as the machine runs them. Its view
  says so. `wm sandbox new` takes `--root` - as its machine's when left out - and `--disk-gb`, a disk bigger than its machine's, up
  to 100 GB. `wm-mcp`'s `create_machine` takes `root`, `create_sandbox` takes `root` and `disk_gb`, and `run_command`'s `root`
  left out runs as the machine runs its commands. The Go client's `MachineCreate.Root`, `SandboxCreate.Root` and `DiskGB`, and
  `Machine.Root`, `Sandbox.Root` and `DiskGB`, carry them.
- `wm-mcp` tells an agent first what Deploy is and which tools deploy, change and read an app, and that each run says how long it
  took (`run.took_ms`) and each of its steps, and the request log how each visit was answered: a deploy is timed by them, with
  nothing else to run. `deploy_app`, `redeploy`, `rollback_deployment` and `restart_service` say it too. The Go client's
  `DeployRun.TookMS` and `DeployStep.TookMS` carry them.
- `wm-mcp`'s `get_rules`, and the Go client's `GetRules` (`GET /v1/rules`): what each product lets agents do in the account, to
  read before acting - for each product the key reaches, what each of its rules does, the scope it asks, and whether an agent
  does it alone, asks a person first or never, and on Deploy the rules its person set there. A product the key does not reach is
  listed with `reached` false, and nothing more.
- `wm keys create <name> --scope agents` makes the key for an agent, one key for all an agent may do: it works in sandboxes of your
  machines and applies their changes, creates, pauses and deletes your machines, runs your checks, and deploys and runs your apps,
  and never reaches inside a machine (`wm keys create agent --scope agents --expires 30d`). It holds `cloud:sandboxes`,
  `cloud:sandboxes:apply`, `cloud:machines:lifecycle`, `cloud:ci`, `cloud:cd:read` and Deploy's three, as an agent signed in
  through the browser does.
- `wm keys create <name> --scope deployments` makes a key of Deploy's own three scopes, `cloud:deployments:read`,
  `cloud:deployments:write` and `cloud:deployments:exec`: it deploys, changes, rolls back and runs your apps, and never reaches a
  machine. Each is given alone too (`--scope deployments:read`), and the Go client names them `api.ScopeDeploymentsRead`,
  `api.ScopeDeploymentsWrite` and `api.ScopeDeploymentsExec`. Deploy asks these now, not the machines' scopes: a key of the
  machines' scopes alone no longer deploys. A key made before was given them beside its machines' scopes, so it deploys as it did;
  a new key that deploys, or a `wm login --scope` for one, names them.
- `wm code search <words>`, `wm code run <file.ts | ->`, `wm code runs` and `wm code stop <run>`: Code Mode, one short TypeScript program
  that does many things at once, run beside the API. The result is printed (`--json` for the whole answer); `--timeout` and `--wait`
  say how long it may run and how long to wait. `wm-mcp` has the same as tools: `search_api`, `run_code`, `get_code_run`,
  `stop_code_run` and `list_code_runs`, and the Go client has `SearchCode`, `RunCode`, `CodeRun`, `CodeRuns` and `StopCodeRun`.
- `wm-mcp`'s `set_variable` takes a plain `value`, beside `from_secrets` and `set_by` - one of the three. A value that looks
  like a secret is refused: keep it in Secrets, then set the variable with `from_secrets`. With `apply`, on unless set to
  `false`, the variable is deployed at once when its change is the only one waiting in its environment; else it says how many
  other changes wait, and `apply_deploy_changes` deploys them all together.
- `wm-mcp` marks each of its calls as an agent's (`X-Agent: wm-mcp`), so its person's rules for agents on Deploy hold for it
  as for an agent of the hosted MCP server: a call they make wait answers with its request and the link where its person
  approves or declines it, for the agent to show them before it waits. `wm` never marks its calls. The Go client has
  `WithAgentMark` and `HeaderAgent`; a mark only adds rules to a call, never takes any away.
- `wm-mcp`'s `deploy_request` takes `wait_s`, up to 600: it answers within seconds of the call being decided, or as it stands once that
  time is up.
- `wm deploy` and `wm deployments set` take `--health-timeout <seconds>`, from 10 to 900: a new version of an app goes live only
  once its health check answers with a 2xx or 3xx within that time, and the live one goes on where it does not. `0` or `off`
  turns it off, when any answer within two minutes will do. `wm deployments get` shows it, and `--stage` keeps it for Deploy.
  `wm-mcp`'s `change_deployment` takes `health_timeout_s` (0 to turn it off), and the Go client's `Deployment` has `HealthTimeoutS`.
- Watch paths: `wm deployments set <deployment> --watch 'api/**' --watch '/shared/**'` deploys it only on a push that changes a
  file one of the patterns matches - from its folder, or from the repository's top with a leading `/`; `!` leaves files out.
  `--watch ''` takes them off, and every push deploys it again. `wm deployments get` shows them while it has some; `wm-mcp`'s
  `change_deployment` takes `watch`; the Go client's `Deployment`, `DeploymentCreate`, `DeploymentChange` and
  `DeployServiceCreate` have `Watch`.
- `wm deployments push-image <deployment> <to>`, and `wm deploy push-image`, pushes a version of a deployment to a registry -
  GitHub's, Docker Hub, your own - as a standard container image, to run wherever containers run: its live version, or one it
  keeps with `--run`. A private registry is signed in to with `--username` and `--password-secret`. It waits until it is pushed
  and says what the registry keeps it as, or answers once it is begun with `--no-wait`; with no `<to>`, it says how the newest
  push stands. `wm-mcp`'s `push_image` does the same for an agent, and the Go client has `PushDeploymentImage` and
  `DeploymentImage`.
- A command before it starts: `wm deploy` and `wm deployments set` take `--before-start <command>`, such as
  `--before-start 'npm run migrate'`, run once before each new version starts - after its build, in its folder with its
  variables and secrets - while the live version keeps serving. A rollback, a restart and a preview never run it; if it
  fails, the new version does not start and the live one goes on. `--before-start ''` takes it off; `wm deployments get`
  shows it while it has one, and a run's steps name it `before start`. `wm-mcp`'s `change_deployment` takes `before_start`;
  the Go client's `Deployment`, `DeploymentCreate`, `DeploymentChange` and `DeployServiceCreate` have `BeforeStart`, and
  `DeployStepBefore` is the step's name.
- Sandboxes: `wm sandbox new <machine>` makes a fork of a machine for an agent to work in, without its secrets unless
  `--secrets`; its id is a machine's, so `wm exec`, `wm sh`, `wm cp` and `wm ssh` work in it. `wm sandbox changes` shows
  what changed in it - each repository's files and new commits, then the lines - and `wm sandbox apply` copies the changes
  into the machine and deletes it: merged where the machine changed other lines of a file, and held back by a conflict,
  nothing written, until `--choose` or `--on-conflict` says what it comes to (`--dry-run` shows it first). `wm sandbox save`,
  `saves` and `rewind` go back to a save; `ls`, `get` and `rm` list, show and delete sandboxes. `wm run <machine> --sandbox
  -- <command>` runs a command in a new sandbox - at a terminal in a terminal of its own, then asking whether to apply what it
  changed; elsewhere as `wm exec` does, applying it with `--apply`. `wm-mcp` has `create_sandbox`, `list_sandboxes`,
  `sandbox_changes`, `apply_sandbox`, `save_sandbox`, `list_sandbox_saves`, `rewind_sandbox` and `delete_sandbox`. The Go
  client has `CreateSandbox` and the rest, and `Machine.Sandbox`, which `wm machines get` shows as `sandbox of`.
- `wm sandbox new --copy auto|files|live` says how a sandbox is made: `auto`, the default, copies the machine's memory too, so its
  programs run on in the sandbox, when that is quick, and only its files when that would hold a large or busy machine still for
  long; `live` always copies the memory; `files` never does. It shows which it was, and how, in one line (`copied`). One still
  being made when `--wait` ends is shown `starting`, goes on being made, and runs once it is ready (`wm sandbox get` shows it).
  `wm-mcp`'s `create_sandbox` takes `copy`, and the Go client has `SandboxCreate.Copy`, `Sandbox.Copy` and `Sandbox.How`.
- `wm deployments get` shows a service's `Private address`, such as `api.internal`, when it has one; the Go client's `Deployment` has `PrivateAddress`.
- Sizes are Standard and Ultra, named like `ultra-2x-4gb` (CPU 2X, 4 GB), and `wm sizes` lists them that way; the old IDs are still taken. The Go client has `SizeUltra`, and `SizeStandard` is now `standard`.
- `wm-mcp`'s `change_deploy_project` takes `under_attack`, which an agent may turn on whatever its person's rules say;
  `deployment_logs` reads a deployment's request log with `kind` `requests`, narrowed by `since`, `limit`, `status` and `path`;
  and `deployment_metrics` names each number it gives, `p90_ms`, `bytes_in`, `disk_mb` and `disk_size_gb` among them.
- Protection from floods is off for every project until it is turned on: `wm deployments projects set <project> --protection`
  turns it on, `--per-minute` sets how many requests a minute one address may make. A project's apps take any number of
  requests from one address by default, and an app still holds 2,000 open from one address and 6,000 from all its visitors.
- `wm deployments restart <deployment>` starts a deployment's live version again, as it is, with new instances: nothing is
  fetched or built, and the live one answers every visit until the new one takes them. It follows the run to its end, or
  answers once it is begun with `--no-wait`. `wm-mcp`'s `restart_service` does the same for an agent, and the Go client has
  `RestartDeployment`.
- `wm-mcp` has a tool for each thing done with a deployment's variables, domains, TCP ports, instances and disk, a
  project's environments and Deploy's templates, in place of one tool doing several by an `action`: `list_variables`,
  `set_variable`, `delete_variable`; `list_domains`, `add_domain`, `check_domain`, `delete_domain`; `list_tcp_ports`,
  `add_tcp_port`, `delete_tcp_port`; `add_instance`, `remove_instance`; `get_disk`, `add_disk`, `change_disk`,
  `delete_disk`; `list_environments`, `copy_environment`, `get_environment`, `delete_environment`; `search_templates`,
  `describe_template` and `deploy_template`, which makes a project from a template (`create_deploy_project` makes an empty
  one). `deployment_variables`, `deployment_domains`, `deployment_tcp_ports`, `deployment_instances`, `deployment_disk`,
  `deploy_environments` and `list_deploy_templates` are gone.
- `wm-mcp` has `list_workspaces`: the key's person's own account and each organisation they are in, with their role in
  each, and which one the key works in; and `get_deployment_diagnosis`: why a deployment's newest failed run failed - the
  step, the lines of its log that say why, the cause - and one line on what to change.
- A deployment runs all the time unless it is asked to sleep when idle: `wm deploy` and `wm deployments set` take
  `--sleep-when-idle` for that, and `--always-on` still works. `wm deployments get` says "Sleeps when idle" for one that
  does. `wm-mcp`'s `keep_awake` is true when left out. The Go client's `DeploymentCreate.KeepAwake` and
  `DeployServiceCreate.KeepAwake` are `*bool`, left out when nil.
- `wm deployments pause <deployment>` stops its app until `wm deployments resume <deployment>` starts it again; `wm-mcp` has
  `pause_deployment` and `resume_deployment`. The Go client has `PauseDeployment`, `ResumeDeployment` and the state
  `DeployPaused`.
- `wm deployments projects new <name>` makes a project of blocks, one of each kind: `--frontend`, `--backend`, `--worker`
  and `--job`, each a template's id or `empty` (`--database` opens later). Those from a template are deployed at once and
  followed until they are live, `--instances backend=3` asking for an app's instances; an empty one waits for its code
  (`waiting_for_code`), which `wm deployments redeploy <id> --files <folder>` sends, and says what it needs. Each is wired to
  the others by their addresses: `API_URL` as `${{api.ADDRESS}}`, `WEB_ORIGIN` as `${{web.ADDRESS}}`. The Go client has
  `DeployProjectCreate.Blocks` (`DeployBlock`), `Deployment.Needs`, `DeployTemplate.Block` and the state
  `DeployWaitingForCode`.
- `wm deployments projects github <project>` puts a project of files on GitHub, in a repository made for it - private
  unless `--public`, named after the project unless `--name` - with a folder for each service, each then deploying from its
  folder as pushes change it; `--connection` picks the GitHub account where there are several. It opens later: until
  then it is refused in plain words. Its key needs `cloud:projects:write` as well; run again after a stop, it goes on in the
  repository it made. The Go client has `PutDeployProjectOnGitHub` and `SizeList.DeployGitHub`.
- `wm-mcp` has `deploy_project_map`: a project as an agent builds it - each block's state and address, where its code goes
  and how a change of it is deployed, what it still needs, the blocks it reaches and its variables by name, never a value.
  The project's Settings give a line to paste into an agent that has it. The Go client has `Deployment.Links`.
- Images and Dockerfiles are no longer described as opening later: `wm deploy`'s help says `--image`, `--username`,
  `--password-secret` and `--dockerfile` as they work now.
- A project holds several services, such as a web app and its API, each at its own address. `wm deploy --into <project>`
  adds one, from a repository - with `--root apps/api`, one folder of it, for a repository of several apps - an address, a
  folder or a template: deployed at once in an empty project, else waiting for Deploy, which `wm deployments apply` presses
  (a folder's files are sent once it has: `wm deployments redeploy --files`). `wm deployments discard` of the change that
  adds one deletes it. `wm deployments projects new <name> --template next-go-api` makes a project of a template's
  services, each deployed at once and wired to the others, and follows each to its end; `wm deployments templates` says
  which templates are made so. A variable's plain value may name another service: `'API_URL=${{api.ADDRESS}}'`, or its name
  inside the project, `${{api.PRIVATE_ADDRESS}}` (`api.internal`), and
  `wm deployments vars ls` shows what it comes to now. `wm deployments get` shows a service's folder. `wm-mcp` has
  `deploy_service`. The Go client has `AddDeployService` (`DeployServiceCreate`), `DeployProjectCreate.Template`,
  `Deployment.Root`, `DeployTemplate.Services` (`DeployTemplateService`), `DeployVar.References` and `Resolved`, the state
  `DeployWaitingForDeploy` and the change kind `add`.
- `wm sizes` lists the sizes a machine comes in, and what an hour and a month of each come to, in the account's currency;
  then what an hour and a month of a deployment of each size come to. A size is named by its ID - `std-2c4g` is
  Standard with 2 vCPUs and 4 GB, `lite-512m` Lite with 512 MB - and one that cannot be made yet is listed with the
  rest, saying why. The Go client has `Sizes` (`SizeList`, `MachineSize` and `DeployPrice`, each with `Available` and
  `OpensLater`; a Lite size's vCPUs are nil, and `MemoryGB` may be under 1) and the kinds `SizeStandard` and `SizeLite`.
- A deployment says its plan - its kind (`std`) and its size (`std-2c4g`), paid by the hour as it runs - and
  `wm deployments get --json` shows it. The Go client has `Deployment.Plan` (`DeployPlan`: `Kind`, `Size`) and
  `DeploymentCreate.Plan` (`DeployPlanCreate`).
- A deployment can run as several instances at its one address: `wm deployments instances <deployment> add` adds one - another
  copy of its live version, built from the same commit with the same variables and secrets - and `remove` takes the newest
  away. Either applies at once. `Deployment.Instances` says how many answer, and the Go client has `AddDeployInstance` and
  `RemoveDeployInstance`. A deployment's metrics say how many instances answer (`DeployMetrics.Instances`), and their CPU and
  memory are the average of its instances. Each instance is charged by the hour at its size's price.
- `wm-mcp` has `deployment_instances`: an agent adds or takes away one instance of a deployment, and when its person's rules make it ask first, the call waits for their OK. `AddDeployInstance` and `RemoveDeployInstance` return a `*WaitingForApproval` for such a call.
- A deployment no longer shows a machine: `machine` left the deployment and its project's instances
  (`Deployment.Machine` and `DeployInstance.Machine` in the Go client), what a deployment runs on is no longer among your
  machines (`wm machines ls`, `list_machines`), and no machine command, tool or route reaches it. Use the deployment's
  own commands, tools and routes, by its id (`dep_...`) or its name. `wm deployments get` prints no Machine line, a run
  getting ready says "Getting ready", and Deploy's help and tools no longer call a deployment a machine. A deployment is
  a service, not a machine. How it runs now is the deployment's own to say (`RunningState`: running, paused, stopped,
  archived, starting or recovering), beside whether it is asleep.
- What a deployment ran for, and the secrets it gets, are said as a deployment's: `wm usage` lists deployments under a
  heading of their own after the machines (`Usage.Deployments` in the Go client, each line with its deploy project),
  `wm credit` puts a deployment's running time in a column of its own (`CreditEntry.Deployment` and `DeploymentName`),
  and `wm secrets ls` and `wm secrets set` say the deployments given a secret (`Secret.Deployments`).
- `wm credit buy` takes any whole amount from 10 to 25,000 (`wm credit buy 1,234`) where the account offers the other
  amount, which `wm credit` then says; 10, 25, 50 and 100 are bought as before. A new account pays up to 1,000 in all
  until one of its purchases has been paid for 14 days, and `wm credit` says what is left and when that rises. The Go client's
  `Buying.Other` and a purchase's `Checkout.Other` say the other amount (`CreditOther`, its `Raise` a `CreditRaise`), and
  `Checkout.Quantity` how many of its price the checkout is opened with.
- `wm deploy --template <id>` deploys a template - Next.js, React with Vite, Astro, Remix, SvelteKit, FastAPI, Django,
  Flask, Express, Go, Rust, a Node.js app or a site of plain files: its files are sent for you, and it builds and starts as
  the template says, unless you say otherwise. `wm deployments templates` lists them, and says why of those that open
  later. `wm-mcp`'s `deploy_app` takes `template`, and the Go client has `DeployTemplates` and `DeploymentCreate.Template`.
  A deployment says the template it was made from (`Template`) and what its code is built with (`Framework`, such as
  `next` or `django`), and so does a guess of how code builds (`DeployGuess.Framework`).
- `wm deployments logs <deployment> --kind app --follow` prints the app's lines as they come, from its last ones, each
  with its time, what it writes to stderr and when it ended on stderr, until it stops running; `--stream stdout|stderr`
  gives one of them and `--json` each line as it is. The Go client has `DeploymentLines`.
- A deployment of a repository of your connections is deployed again on each push to its branch (`--push-deploys`, on
  unless turned off, in `wm deploy` and `wm deployments set`), and a pull request on GitHub into its branch can get a
  preview of its own (`--previews`; `--previews-get-secrets` gives previews its secrets). `wm deployments push-hook`
  prints a GitLab deployment's webhook and its token, and `--new` gives it a new token. `wm-mcp`'s `deploy_app` takes
  `push_deploys` and `previews`, and the Go client has `DeploymentPushHook` and `NewDeploymentPushHook`.
- `wm deployments rollback` makes an earlier version of a deployment live again: the one live before the live one, or the
  one a run made (`dpr_...`) that it keeps - the live version and the two before it. Nothing is fetched or built: it
  starts beside the live version, with the deployment's settings and secrets as they are now. `wm deployments runs` says
  which versions are kept.
- `wm-mcp` lists Deploy's eleven tools: `rollback_deployment`, `deployment_runs`, `deployment_domains`,
  `deployment_variables` and `deploy_request` are new.
- Agents deploy under your account's rules. `wm deployments rules` says each - `preview`, `prod`, `rollback`, `scale`,
  `limit`, `services` and `delete` - and whether agents do it alone, ask you first, or never; a person sets them signed in
  to the dashboard. An agent's call is one made through the hosted MCP server (api.wheelmachine.ai/mcp), signed in or
  with a key given to it: a key used as wm, wm-mcp and the libraries use one acts as its person, so `wm`'s and
  `wm-mcp`'s own calls never wait.
- A call that asks first is not done: it waits for a person's approval, and runs out in a day. A deployment, domain,
  project or variable command answered so prints `Waiting for your approval: rq_...` and exits 0 (`--json` prints the
  request). `wm requests --deploy` lists those calls, and `wm requests approve` and `decline` decide one - a person does
  that signed in to the dashboard, so the API refuses a key. `wm-mcp` calls the API with its own key, as its person, so
  its calls never wait; its `deploy_request` reads how a call made through the hosted MCP server
  (api.wheelmachine.ai/mcp) stands.
- The Go client has `GetDeployRules`, `ListDeployRequests`, `GetRequest`, `ApproveRequest` and `DeclineRequest`. Its
  deployment, domain, project, variable and staged-change write methods return a `*WaitingForApproval` holding the
  request, and a `Request` of kind `deploy` says its `Rule`, `What`, `Call`, `Agent`, `Deployment` and `DeployProject`.
  `DeployActivity` answers a `DeployActivityPage`, whose `Waiting` lists the calls you may decide, and a `DeployEvent`
  says its `Rule`, `Approval` and `Request`.
- A deployment's new version starts beside the live one, which goes on answering at its address until the new one does;
  one that does not answer within two minutes is stopped, and the live one goes on. `wm deployments redeploy` and
  `wm-mcp`'s `redeploy` say so.
- The Go client has `RollbackDeployment`, and a `DeployRun` says `Kept` and `RollbackTo`.
- A deployment can show at a domain of yours, such as `shop.example.com`. `wm deployments domains add` prints the two
  records to make in its DNS, and keep: a CNAME that points it here and a TXT record that proves it is yours. Once both
  are found the domain gets a certificate of its own, and then shows what the deployment's address shows. `check` checks
  its records now, `ls` lists a deployment's domains and how each stands, and `rm` takes one off. `wm-mcp` has
  `deployment_domains` for the four, and the Go client `ListDomains`, `AddDomain`, `CheckDomain` and `RemoveDomain`.
- A deployment says the deploy project it is a service of and its environment there (`deploy_project`, `environment`),
  and the Go client has `ListDeployProjects` and `GetDeployProject`: each app you deploy is a project, with its
  deployments in its environments - Production, and a preview for each pull request that gets one.
- `wm deployments projects get` shows a deploy project's settings - its protection from floods of requests, what it
  slowed today, and whether pushes deploy it and pull requests get previews - and `set` changes them at once:
  `--protection=false` slows no address (the server's own limits stay on), `--per-minute` sets how many requests a
  minute one address may make (100 to 10,000, in steps of 100), and `--push-deploys` and `--previews` are set on each of
  its deployments that can take them. A project is named by its id or its name, or by a deployment of it. The Go client
  has `UpdateDeployProject`, and a `DeployProject` read alone says `Protection` and `Pushes`.
- A deployment's address is its deploy project's name: `https://shop.run.wheelmachine.ai`, or the name with a dash and
  four letters or digits after it where another project has it. `wm deploy` and `wm deployments` show it, and a
  `DeployProject` says it from the moment it is made (`Address`).
- `wm deployments activity` says what was done to your deploy projects, the newest first: when, who - a person, an agent
  you connected by its name, or Wheelmachine - what, and how it went (`--who people` or `agents`, `--search`,
  `--project`). The Go client has `DeployActivity` and `AllDeployActivity`, and a project's last deploy says who did it
  (`Who`).
- A deployment's settings can wait for Deploy: `wm deployments set --stage` and `rm --stage` keep the changes, and
  nothing changes until `wm deployments apply` deploys each deployment with changes once, with all of them, and deletes
  one to be removed - asking first, as `rm` does, unless given `--yes`; where a run fails, the live version stays as it
  was and its changes wait again, saying why. `wm deployments changes` lists what waits and `discard` lets one go. `set`
  without `--stage` changes a deployment at once, as before. The Go client has `ListDeployChanges`, `StageDeployChange`,
  `DiscardDeployChange` and `DeployChanges`, and a run's `Why` may be `changes`.
- `wm deployments runs` says which version is live, how long each build took and who began each run - a person, an
  agent you connected, who pushed, or Wheelmachine. `wm deployments get` says the live run, and whether the app is asleep
  or was started again in the last 24 hours. The Go client has `Deployment.LiveRun`, `Asleep`, `Restarts24h` and
  `RestartedAt`, `DeployRun.Live`, `Who` and `BuildS`, a project's last deploy says how far it is (`Progress`), and the
  list of projects gives each one's deployments with their state and whether they are asleep (`Services`).
- `wm deployments runs` says the title of the commit each run fetched, and `wm deployments get` its run's title, each
  step with how long it took, and what its code is (`Runtime`: node, python, go, rust, docker or static). The Go client
  has `DeployRun.Message` and `Steps` (each a `DeployStep`), `Deployment.Runtime` and `DeployEvent.Detail`, each deploy's
  title in the activity.
- wm's tables and details show a space for a mark that turns text right to left or hides it, as they do for a tab or
  a line break, so a commit's title or a name shows what it holds.
- `wm deployments projects` makes and deletes deploy projects whole: `new <name>` makes an empty one, at the address of
  its name at once (`--place`, `--project`), which stays until it is deleted; `rm` deletes a project with every deployment
  in it, its previews too, and all their files - only for someone who may delete each of them; `name` says whether a name
  is free, and if not, why; `ls` lists them. The Go client has `CreateDeployProject`, `DeleteDeployProject`,
  `FindDeployProject` and `GetDeployName`.
- `wm notices` lists the notices for your account, the newest first (`--unread` for those you have not read), and
  `wm notices read` marks one read, for you alone. The Go client has `Notices`, `AllNotices` and `ReadNotice`.
- `wm deployments set --auto-roll` rolls a deployment back by itself when its app crashes 3 times in 10 minutes, to the
  newest earlier version it keeps known to have been live 10 minutes or more with no crash - once for each
  version that goes live; `--auto-roll=false` stops it. It changes at once, and is refused with `--stage`. `wm deployments
  get` says it is on, and that a version was rolled back so, and `wm deployments runs` names such a run `by itself`. The
  Go client has `AutoRoll`, and a `DeployRun` says `ByItself` and `EndedWhy`.
- `wm deployments redeploy --commit` fetches a commit one of its runs shows again, as it was, wherever its branch is
  now - a failed version's too - and builds it as a redeploy does; its first 7 characters are enough. Only a commit the
  deployment has run, and not for a deployment of files. `wm-mcp`'s `redeploy` takes `commit`, and the Go client has
  `RedeployCommit`.
- `wm deployments metrics` says what a deployment's address was asked, and how it answered, a line a step over the last
  hour, 6 hours, day or 7 days (`--range`): its requests, its app's errors (500 or more), those Wheelmachine answered in
  its app's place, how long its app took to begin answering (p50, p95, p99), the bytes it sent, and its CPU use and the
  most memory it held. A deployment says when its app is busy, why and for how long (`wm deployments get`). The Go client
  has `DeploymentMetrics`, `DeployProjectMetrics` and `Deployment.Busy`.
- A deployment's variables: `wm deployments vars ls` lists what its app gets in its environment as it starts - a plain
  value, a secret by its name from Secrets (never its value), or the address of a deployment of the same environment -
  with the deployments that get each, what waits, and when each changed and who changed it. `wm deployments vars set <deployment> NAME=value`, `--from-secrets NAME` and `--set-by
  <deployment> NAME` give it one, and `unset` takes one away, each a change that waits for `wm deployments apply`. A
  secret named this way that is no longer in Secrets when it is applied refuses the deploy, saying so. `wm-mcp` has
  `deployment_variables` to list them, give one from Secrets or the address of a deployment of the same environment, and
  take one away - it takes no secret's value - and the Go client `ListDeployVars`, `AddDeployVar`, `ChangeDeployVar` and
  `RemoveDeployVar`;
  a `DeployChange`'s `Kind` may be `var`.
- `wm deployments projects alerts` shows a deploy project's alerts - each on or off - and the addresses they are e-mailed
  to, and sets them at once: `--on` and `--off` take the alerts' names (`crash`, `deploy_fails`, `busy`, `errors`,
  `agent_asks`), and `--to` where they go in place of where they went, each an address someone in the account who sees
  the project signs in with (`--to ''` sends them nowhere). All are on as a project is made, and go to the person who
  deployed it until set. Each address is shown by its person's name and @handle, the address itself where the organisation's
  members list shows it to you. The Go client has `GetDeployAlerts` and `SetDeployAlerts`; a `DeployAlertTo` has `Name` and
  `Person`, and is taken back by `Person` where its `To` is not shown. An agent's call of `SetDeployAlerts` meets the `prod`
  rule and, waiting for approval, returns a `*WaitingForApproval`, as Deploy's other writes do.
- `wm deploy --runs-as worker` keeps an app's start command running all the time, with no web address, and starts it again
  if it ends; `--runs-as job` runs it on `--schedule` - five fields as cron reads them, in UTC, its runs at least 5 minutes
  apart - or by hand, each run held to `--time-limit` (1h when left out; from 1m to 24h), and it sleeps between its runs.
  How it runs is chosen as it is made. `wm deployments set --schedule` and `--time-limit` change a job's; `wm deployments
  get` says how it runs, its schedule in words, its next run in your time, and how its last run went.
- `wm deployments run <job>` runs a scheduled job now, once, and waits for it to end: it says its exit code and the end of
  what it printed, and exits 1 where the run failed or was stopped (`--no-wait` does not wait). `wm deployments job-runs
  <job>` lists its last runs, the newest first. One run goes at a time: a run due while one goes is kept skipped, and says
  why.
- `wm deployments projects alerts` has `job_fails`: a scheduled job's run failed, or was stopped at its time limit. It is off
  until you turn it on.
- wm-mcp's `deploy_app` takes `runs_as`, `schedule` and `time_limit_s`; `run_job` runs a scheduled job now and waits for it
  to end, and `job_runs` lists its runs. The Go client has `RunDeployJob`, `DeployJobRuns` and `DeployJobRun`, and
  `Deployment`'s `RunsAs`, `Schedule`, `NextRunAt`, `TimeLimitS` and `LastJobRun`.
- A deploy project's alerts go to Slack and Discord channels and Telegram chats as well as by e-mail: `wm deployments chats
  add <project> slack` (or `discord`) connects a channel by the address of an incoming webhook made in it, and `add
  <project> telegram --chat-id <id>` a chat by your own bot's token. The address or the token is asked for at a terminal
  without being shown as you type, or read from standard input - never taken from the command line - and is never shown
  again but for its last 4 characters. `--name` names it, `--news` picks the deploy news it takes as well (`deploy_live`,
  `deploy_fails`, `rolled_back`, `job_fails`) and `--no-alerts` gives it that news alone. `wm deployments chats ls` lists a
  project's chats and says why one is paused; `set` changes a chat's `--name`, `--news` and `--alerts`, and turns it `--on`
  or `--off`; `test` sends it a test message now and says whether it went, exiting 1 where it did not (one test a chat every
  10 seconds); `rm` takes it away. A chat is paused after 5 failed tries in a row, until it is turned on again. wm-mcp has
  `deployment_chats` for all five; an agent may connect a chat only while its person's `prod` rule lets it act alone, as a
  call that waits for approval never keeps a secret. The Go client has `ListDeployChats`, `AddDeployChat`,
  `UpdateDeployChat`, `DeleteDeployChat`, `TestDeployChat` and `FindDeployChat`; a change, a test or a removal an agent's
  rules hold returns a `*WaitingForApproval`.
- `wm deployments scale <deployment>` says how a deployment scales by itself as it gets busy and quiet - its fewest and most
  instances, and what the instances it adds when busy may come to in a month, with what they have come to so far - and
  `--min`, `--max` and `--budget` set them, at once. It adds an instance by itself when it is busy, about 2 to 4 minutes
  after it becomes so, and gives one back by itself once it has been quiet 10 minutes, one at a time, and stops those it
  added once they would pass the budget, until the next month or a higher budget. One that pauses when idle scales the same
  way, and sleeps only while it runs one instance; a worker and a scheduled job run as one instance. `wm deployments get`
  says how it scales, and `wm deployments projects alerts` has `scaling_held`, off until you turn it on.
- wm-mcp's `scale_deployment` sets how a deployment scales by itself and answers how it scales now. The Go client has
  `SetDeployScaling` (`DeployScalingChange`), `Deployment.Scaling` (`DeployScaling`, its `State` one of `DeployScalingFixed`,
  `DeployScalingOn`, `DeployScalingHeld` and `DeployScalingWaiting`) and the alert's `ScalingHeld`. An
  agent's call of `SetDeployScaling` meets the `scale` rule, and one raising the budget the `limit` rule too; waiting for
  approval, it returns a `*WaitingForApproval`, as Deploy's other writes do.
- A deployment's TCP ports, for an app that speaks something other than HTTP - a database, a message broker, a game's
  server: `wm deployments tcp-ports add <deployment> <port>` reaches the port its app listens on from anywhere, at a public
  port of its own (`--public` asks for one), every byte both ways as it is sent; `ls` lists them with the connections open
  at each and those refused, and `rm` takes one off. TCP ports open later: until then an add is refused and the list says
  so. `wm-mcp` has `deployment_tcp_ports`. The Go client has `ListTCPPorts`, `AddTCPPort` and `RemoveTCPPort` (`TCPPort`,
  `TCPPorts`, `TCPPortRefusal`), and `SizeList.DeployTCP` (`DeployTCPState`) says whether they are open yet.
- `wm deploy env new staging <project>` copies a deploy project's Production - or another of its environments, with
  `--from` - into a new environment: every service of it, with its settings, its plain variables and its secrets by name,
  deployed at once from the version live there, nothing built, at an address of its own,
  `https://staging-<project>.run.wheelmachine.ai`, and with no domain; what it copies is left as it is. wm follows each
  service until it is live, or says why it is not (`--no-wait`: it does not). `wm deployments envs ls` lists a project's
  environments - Production, each copy, each pull request's preview - `get` shows one, and `rm` deletes one with every
  service of it, asked first (`--yes`: not); Production goes only with its project. `wm deploy env` is the same as `wm
  deployments envs`. Each service of a copy is charged as every service is, and an account holds only so many copies and
  previews at once. wm-mcp has `deploy_environments` to list, copy and delete them, under the person's `services` rule.
  The Go client has `ListDeployEnvironments`, `GetDeployEnvironment`, `CreateDeployEnvironment`
  (`DeployEnvironmentCreate`), `DeleteDeployEnvironment` and `FindDeployEnvironment`; `DeployEnvironment` has `From`,
  `Address`, `Services` and `ReadyMS`, and a deployment's `Kind` may be `copy`.
- `wm-mcp` has a tool for each of Deploy's actions it had none for: `list_deploy_projects`, `get_deploy_project`,
  `create_deploy_project`, `change_deploy_project`, `delete_deploy_project` (only with the project's name in `confirm`),
  `get_deploy_alerts`, `set_deploy_alerts`, `change_deployment` (at once, or with `stage` kept to wait for Deploy),
  `list_deploy_changes`, `discard_deploy_change`, `apply_deploy_changes` (it presses Deploy), `deployment_metrics`,
  `list_deploy_templates`, `detect_app`, `list_deploy_repositories`, `list_deploy_branches`, `check_deploy_name`,
  `deploy_activity` and `get_deploy_rules`. The Go client has `DeployBranches` (`DeployBranches`, `DeployBranch`).
  `deploy_app` no longer says that images and Dockerfiles open later: it says what each does.
- `wm deployments projects set <project> --under-attack` puts a deploy project under attack: visitors' browsers pass a short
  check before its apps, and programs calling them are told to wait; `--under-attack=false` takes it out, and
  `wm deployments projects get` says which. The Go client has `DeployProtection.UnderAttack` and
  `DeployProtectionChange.UnderAttack`.
- Settings files, when they open: `wm deployments config check`, `diff`, `pull` and `apply` - and `wm deploy config`, the
  same - check the `wheelmachine.toml` files of a service's code as a deploy checks them, each problem with its file, line and
  column; say what a deploy of the files here - or, with `--branch`, of those pushed - would change in what runs; write the file
  of what runs (`--vars` with its plain variables, never one that looks like a secret; never over a file without `--force`);
  and apply a project's pushed files, adding the services they describe that it lacks and redeploying each whose file changes
  what runs, asked first, never removing one. `wm deploy` of a folder with a `wheelmachine.toml` deploys it as the file says,
  guessing nothing it sets, and refuses a flag that says otherwise. Until settings files open, none of it is in wm's help, and each command answers as one that is not
  there. The Go client has `CheckDeployConfig` (`DeployConfigCheckAsk`, `DeployConfigCheck`), `DeploymentConfig`
  (`DeployConfigWritten`), `FolderSettingsFiles`, `FolderSettingsFile`, `SettingsFileOf` and `DeployConfigOpen`.
- `wm deploy` of a folder, and `wm-mcp`'s, tell the API of an app of one file as it reads one in a repository: its program -
  `server.js`, `index.ts`, `main.py` and the like - with its words, for the port it names, and Bun's and Deno's files by name; and
  a `start.sh`, `run.sh`, Next.js config or Deno config with theirs. However many there are, what is told stays within what the API takes of the
  call. The Go client's `FolderDetect` the same.
- `wm deploy`, and `wm-mcp`'s `deploy_app` and `deploy_service`, build code with a Dockerfile in its top folder from it, as the API
  suggests, whatever code is beside it; given a build or a start, they ask for it as code, and build it as code. The Go client's
  `DeployDetect` has `AsCode`.
- `wm-mcp` has CI's tools and CD's, as the hosted server has them, in the same words and answering alike: `list_ci`, `setup_ci`,
  `refresh_ci`, `run_ci`, `watch_ci`, `open_ci_machine`, `rerun_ci`, `list_ci_tests`, `list_ci_files`, `read_ci_file`,
  `start_ci` and `set_ci`; and `list_cd_environments`, `get_preview`, `promote`, `rollback` and `request_approval`. Each is made
  of the API's calls with its own key, marked as an agent's: a promotion it asks for waits for a person. It lists them where CI
  is open to its key, as the API says once as it starts. The Go client's `KeepAnswer` keeps the JSON a call was answered with,
  as it was sent.
- `wm ci run` on your own computer does in a checkout what it does in a machine's: the change there - its commits not pushed
  and its files not committed - is read here, with an index of its own so that nothing of the checkout's is touched, and sent
  whole, 4 MB at most, to run on the commit it grew from. `--path` names the checkout's folder; `--commit` and `--branch` still
  run a pushed commit, and outside a checkout of the repository named its branch's newest runs, as ever. `wm-mcp`'s `run_ci`
  given a full path - `/...`, `~/...`, `C:\...` - reads the change in that folder of the computer it runs on and sends it the
  same way. The Go client's `CIChangeOf` reads such a change, and `CIRunCreate.Change` sends it.
- A run says each failure the moment its step fails, while its other steps still run. `wm ci watch <run> --until failure`
  ends there, with exit code 1, saying the failure and that the run goes on, and `wm ci run`, `wm ci rerun` and `wm ci start`
  take `--watch --until failure` too. `wm-mcp`'s `watch_ci` takes `until`, `"end"` or `"failure"`, as the hosted server's does.
- A failure can be said early, while its step still runs: a Go test as it fails, and, where the repository's settings build its
  tests with `-race`, a test the change breaks, built without it. `wm ci watch` shows it with its test, as one its step still
  decides, and then the step's own failure when it comes, and `wm ci show` shows it so too. `--until failure` goes on past it to
  a failed step: it fails no step, and its step may take it back - a test that failed beside others and passed run again alone.
  Each wait says how many failures were seen, as one said early ends no step, and `wm-mcp`'s `watch_ci` with `until`
  `"failure"` answers at a failed step too, as the hosted server's does. The Go client's `CIFailure` has `Early` and `Test`,
  `CIRun.StepFailed` says whether a run has failed a step, and `WaitCIRun` sends the failures seen.
- The AI apps and Ollama are added to a machine when they are wanted. `wm apps ls` says which are not in the machine, with how
  much of its disk each would take; `wm apps on` adds one first, which may take up to three minutes in all, and `wm apps off`
  takes it out again, its own settings kept. `wm apps new on` adds one to the machines you make from now on. `wm apps allow`,
  `wm apps allowed` and `wm apps disallow` let a key or a connected agent add and remove one machine's AI apps, and say who
  may; `wm apps changes` lists what agents added and removed there, and `wm apps undo` undoes one, for 24 hours. The Go
  client has `App.Added`, `App.Bytes`, `ListMachinePermissions`, `GiveMachinePermission`, `TakeMachinePermission`,
  `ListAppChanges` and `UndoAppChange`, and `wm-mcp`'s `turn_app_on` and `turn_app_off` say how they add and take out.

## 0.1.5

- Deploy is open: `wm deploy` puts an app on the internet from the folder you are in, a repository of your connections or
  a public repository's https address, on a machine of its own at a public address, and `wm deployments` lists, reads,
  changes, redeploys and deletes deployments. Both are in wm's help now, and no longer say they are not open yet.
- `wm-mcp` lists Deploy's six tools: `deploy_app`, `list_deployments`, `get_deployment`, `redeploy`, `delete_deployment`
  and `deployment_logs`. It sends a folder only from where it was started or the folders named in
  `WHEELMACHINE_DEPLOY_ROOTS`, never a home folder or one of settings.
- `wm machines repos` says which repositories a machine reaches, to read or to push too, and whether a push will go, and
  `wm machines pull-request` opens a pull request from a branch: on GitHub at once, under the name of the person who holds
  the machine, and on GitLab it prints the line of git to run in the machine's clone, which opens a merge request as it
  pushes. Only the person who holds the machine may open one, and neither merges, approves or closes anything.
  `wm-mcp` has `list_repositories` and `open_pull_request`, and the Go client `MachineRepositories` and `OpenPullRequest`.
- `wm-mcp` has `search_docs`: it looks in the docs and reads a page of them, so that an agent need not guess a flag or a
  route. It needs no key, and keeps a copy of the docs to use when they cannot be reached.
- A machine pauses no sooner than 30 minutes idle, and one set to less now waits 30 minutes. `wm machines create`'s
  `--idle-after` is 30m to 24h, and 30m when left out, where it was 5m; `wm-mcp`'s `create_machine` takes `idle_after_s`
  from 1800, and 1800 when left out.
- A machine whose internet is `closed` now has none, in or out, and no name lookups: a public port of it answers only as a
  private one. Whatever a machine's internet, its team's repositories and folders still work where given. The words of
  `wm` and `wm-mcp` say so.
- Built with Go 1.27.4, for its security fixes.

## 0.1.4

- `wm` sees a machine's desktop and works it: `wm machines screenshot` writes a picture of it to a file, `click` and
  `scroll` act at places read off a picture, and `type` and `keys` type and press keys. `wm machines create --desktop`
  turns the desktop on behind the answer, so that a first picture finds it ready.
- `wm-mcp` has two new tools, `take_screenshot` and `use_screen`, for an agent to see a machine's desktop as a picture and
  work it: click, drag, scroll, press keys, type and wait. A picture shows whatever is on the screen and goes on to your
  agent's model provider. `take_screenshot` wakes a paused machine and turns its desktop on, so it is not marked as only
  reading: an agent that runs reading tools without asking still asks before it. `create_machine` takes `desktop`.
- A click, a key or a word is never sent again by `wm`, `wm-mcp` or the Go client once it may have reached the API, not
  even when refused for a moment, so it is never done twice.
- Characters that aren't on an English keyboard, such as accents, Russian, Chinese or emoji, can come out wrong when typed.
  Take a picture after typing them to check; a password box can't be checked this way.
- The Go client has `TakeScreenPicture` and `WorkScreen`, and `MachineCreate` has `Desktop`.
- When a command's output was too long, `wm exec` and `wm sh` say whether it was cut or left out. They said it was cut at
  8 MiB even when none of it came back: it can be cut at as little as 5 MiB, or left out when it cannot be brought back,
  and the command's exit code is kept either way. The Go client's `ExecResult.Truncated` says the same.

## 0.1.3

- An account counted in pounds or euros reads its balance, its credit and its prices in that currency.
- `wm credit currency` says the account's currency and changes it, until your first purchase or until we change it for
  you. `wm credit buy 25` now buys 25 of that currency.
- `closed` now says what still works, and the words across `wm` and `wm-mcp` are plainer.

## 0.1.2

First release.

- `wm` drives the whole Wheelmachine API from a terminal: machines, commands, files, ports and their links, apps,
  secrets, network rules, metrics, keys, projects, organisations, requests and the audit.
- `wm-mcp` offers machines to any MCP client as tools, over standard input and output.
- Builds for Linux, macOS and Windows, on amd64 and arm64, each archive checked by the release's `SHA256SUMS`.
