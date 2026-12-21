package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"wheelmachine/frontend/cli/api"
)

// CI's tools and CD's (Wheelflow): run a repository's checks on a change - one in a sandbox or a machine, not pushed yet - or
// on a commit, follow a run to its end, open the copy a run failed in, read the tests it ran and the files it saved, change a
// repository's settings; and of CD, what is live where, a pull request's preview, a promotion, a roll back and a person's
// approval asked for. They are the hosted MCP server's tools of the same names, in the same words, and they answer the same
// calls alike: each answer the API's own JSON, its keys in the API's order, as the hosted server gives it on (plain), so that
// an agent reads the same through either. An agent asks and never answers: a promotion it asks for always waits for a person,
// as every call of this server's is marked as an agent's, and a person answers signed in to the dashboard.
//
// They are listed while CI is open to the key this server runs with, as the hosted server lists them only while CI is open
// there: the API is asked once as wm-mcp starts (server.askCI).

func ciTools() []tool {
	return []tool{
		define("list_ci", "List CI",
			`The repositories set up for CI and their newest runs, short: each repository its id, path, host and branch, whether it is paused, why its runs can't start where they can't, and its worker - its settings too with settings; given a repository, only it and its runs; the newest 10 runs unless limit says how many; and each failure's words cut to 300 characters - the failing line's, or the end of what its step said - and its log's path kept: watch_ci gives a run's failures whole. Answers {"repositories":[...],"runs":[...]}, and first, where a repository's runs can't start, "alarms": each one's repository, since when, why, and the run that could not; and where a repository's branch rules on GitHub ask for a change - they do not hold a pull request until its run has passed, or wait for Wheelmachine CI, the old name of Wheelflow CI - "rules": each one's repository, what they wait for and what to change, and add_app, where to add the Wheelflow CI app, where they ask for that. A run's why says what began it, such as push, pull_request, or merge_group: a group GitHub's merge queue tests, its branch the queue's branch for it and its pull_request the one the group ends with.`,
			object(nil,
				`"repo":{"type":"string","description":"Only this repository and its runs: its id (ci_...) or its path, such as owner/name."}`,
				`"limit":{"type":"integer","minimum":1,"maximum":50,"default":10,"description":"How many of the newest runs."}`,
				`"settings":{"type":"boolean","default":false,"description":"Give each repository whole, with its settings as set_ci sets them."}`),
			reads, listCI),
		define("setup_ci", "Set a repository up for CI",
			`Set a repository up for CI: a warm worker is made for it, on Wheelflow's own CI machines - made for CI and CD alone, 2 CPUs and 8 GB - and its checks can then be run with run_ci, each on a copy of it. The repository must be given to the team from a GitHub or GitLab connection first. Answers the repository, with its worker's state - watch_ci with repo waits until it is ready, saying how far it has got - and its rules: what its branch's rules on GitHub wait for before a pull request may merge, whether Wheelflow posts each check, and what to change - with add_app, where to add the Wheelflow CI app, where they ask for that.`,
			object([]string{"repo"},
				`"repo":{"type":"string","minLength":1,"description":"The repository's path on its host, such as owner/name."}`,
				`"host":{"type":"string","description":"Its host, such as github.com, when the account has connections to more than one."}`,
				`"branch":{"type":"string","description":"The branch to keep the worker on; the repository's own default when left out."}`,
				`"cpus":{"type":"integer","enum":[2],"default":2,"description":"How many CPUs the worker and each run's copy have, with 4 GB of memory for each: 2 is 2 CPUs and 8 GB. 4 and 8 open later (list_sizes, under ci)."}`),
			makes, setupCI),
		define("refresh_ci", "Refresh a CI worker",
			`Bring a repository's worker up to its branch's newest commit now, as a push to the branch does: the commit is fetched, dependencies are installed where a lockfile changed, and the steps it reaches are run, so that the runs after it start warm. A worker that failed or was deleted is made again. Answers the repository at once - its worker may still say ready, as its warm begins just behind the answer - and next: watch_ci with repo and ready_after, as next says them, waits until it is ready again.`,
			object([]string{"repo"}, pCIRepo),
			makes, refreshCI),
		define("run_ci", "Run CI",
			`Run a repository's checks on a copy of its warm worker. With path, on the changes in your checkout of the repository - its commits not pushed and its files not committed - so you can check your work before you push it: in your sandbox, or where machine says, or - in wm-mcp - in a folder of the computer it runs on. Without, on commit, or on branch's newest commit. With stack, pull requests are merged on that commit first, in their order, as the branch will be once each merges, and the checks run on what they make: a pull request that does not merge cleanly ends the run failed at once, its clash naming the files and whether it clashes with the branch or with a pull request ahead of it. The tests the changes reach run first. Answers with the run; follow it with watch_ci.`,
			object([]string{"repo"}, pCIRepo,
				`"path":{"type":"string","maxLength":1024,"description":"Where your checkout is (home/... or work/...); \".\" finds it by itself. With no machine, in your sandbox, where you have one alone. A full path (/..., ~/..., C:\\...) is a folder of the computer wm-mcp runs on, whose change it reads there and sends, at most 4 MB."}`,
				`"machine":{"type":"string","description":"Where the checkout is, when not your one sandbox: its id (m_...) or its name."}`,
				`"folder":{"type":"string","description":"The same as path."}`,
				`"commit":{"type":"string","description":"A commit's full hash, not with machine."}`,
				`"branch":{"type":"string","description":"A branch, not with machine: its newest commit is checked."}`,
				`"stack":{"type":"array","minItems":1,"maxItems":20,"description":"Pull or merge requests to merge on the commit first, in their order, not with path: the last is the one tested as it will merge, behind those before it.","items":{"type":"object","properties":{"pull":{"type":"integer","minimum":1,"description":"The pull or merge request's number."},"head":{"type":"string","pattern":"^[0-9a-f]{40}$","description":"The commit of it to merge, its full hash: its newest when left out."}},"required":["pull"],"additionalProperties":false}}`,
				`"workflow":{"type":"string","minLength":1,"maxLength":500,"description":"One of its GitHub workflow files to run alone, not with path, machine, stack or only_reached: its path, its file's name (ci.yml) or its name. It runs where Wheelflow runs the repository's workflow files, as list_ci_workflows says, or where [workflows] in .wheelmachine/ci.toml names it at the commit it runs."}`,
				`"inputs":{"type":"object","additionalProperties":{"type":["string","number","boolean"]},"description":"With workflow: run it by hand, as GitHub's Run workflow does, given these inputs by their names - each one not given its default; {} for all their defaults."}`,
				`"only_reached":{"type":"boolean","default":false,"description":"Run only the steps the change reaches, and skip the rest: a quick look at the change, not its commit's check, so its result is not posted to its pull request. Where the change reaches no step, the run ends in error, saying that no step ran."}`,
				`"keep_checking":{"type":"boolean","default":false,"description":"With path, in your sandbox or a machine: check the checkout again each time your commands and file writes there settle with a newer change - the steps that change reaches run, and the run before is canceled where it still goes. The answer of each run_command there then says how the newest run stands, as checks: its state and its first failures. Ends with a run of the checkout without it, or with the sandbox."}`),
			makes, runCI),
		define("watch_ci", "Watch a CI run or worker",
			`Wait for a run to end, at most timeout_s seconds, and answer with it as it is then: its state, how many steps passed, failed and were reused, each failure with its file, line and words - said the moment its step fails, while the run still runs: with until "failure", it answers then, to start on it at once; a Go test's said early, as it fails while its step still runs (early, with its test), is listed but ends no such wait, as its step decides and may take it back - tests - how many of its tests passed, failed, were skipped and were flaky (list_ci_tests lists them) - coverage_percent where its steps wrote coverage reports, and slow where it took much longer than its usual, its waits to start left out - its usual_ms, its took_ms, and the step that grew the most. A push or pull request whose change reaches no step, where every step passed on the worker's commit, ends passed at once with no copy made, its words beginning "Nothing to test" and naming the files it changed. So does a push, pull request or merge queue group whose code passed before, with the same worker and settings: its words name that run. A run that failed keeps its copy for 30 minutes: open it with open_ci_machine. The files a run saved as it ended - those its repository's settings name - are listed by list_ci_files. A pull request from a fork runs sealed - with no secret and none of what the repository's other runs reach - and says sealed: true; a first-time contributor's waits instead of starting, its state waiting, until a person starts it on GitHub or you start it with start_ci - and so does GitHub's Re-run of a fork's pull request asked by someone who may not write to the repository. A run with a stack says each pull request with the head merged, and the tree they made; one of them that did not merge cleanly ends it failed, as clash: the pull request, the files, and with - the pull request ahead it clashes with, null for the branch itself. A run of a GitHub workflow says its legs as well, as legs: those that failed first, each with its id, its name and its words - its step that failed, what it said and its file and line - then those still going, and how many passed, were skipped, were canceled and do not run here - and in a run of it again, how many it kept as they ended in an earlier attempt, a leg that failed there saying kept: true; its failures name each leg's failed steps, such as "test (18) / Run make", and read_ci_log reads their logs. While a run waits to start, waiting says what for - worker (its worker being made ready), turn (behind the runs of its repository waiting for their copies, ahead of it), copy (no host could take its copy just then: it is asked for again 5 s later, then twice as long each time up to 30 s - or as long as its host asks, a minute at most - for 2 hours at most; tries counts the asks, next_try_at says the next), again (it could not start, and starts again at next_try_at) or person (its state waiting: a pull request from a fork, which a person who may write to the repository starts - or start_ci, where the repository lets agents re-run its runs) - since when, why, and until: the latest it waits - past it, one waiting for its worker, its turn or its copy ends in an error, one waiting to start again starts, and one waiting for a person is canceled. Its timings say waited_s apart from copy_s, the making of its copy. A run that could not start on Wheelmachine's side - its copy not made by its host, or its runner not started or never heard from before its first step - starts again by itself from its start, a minute later, twice at most; one whose copy stopped while its steps ran, none of them failed, starts again once, in a new copy: retried lists each time, with when (at) and why (words); there is nothing for you to do but wait. Where its repository's runs can't start, the answer says so first, as alarm. While a run runs, running lists the steps it runs now, each with when it started (started_at) and how long so far (s); with steps, a run that has ended lists each of its steps as well, as step_list: its state, its time (s) and its phase. Given repo instead of run, it waits until that repository's worker is ready - or failed - and answers with the repository as it is then: while its worker is made ready, its worker's warm says how far it has got - doing (making, fetching, setup, installing, steps or ending), the step it runs, steps_done of steps, s so far, and about_s_left, by how long it took the last time; give ready_after, as refresh_ci's next says it, to wait for a warm begun after it.`,
			object(nil,
				`"run":{"type":"string","minLength":1,"description":"The run's id (cir_...): wait for it to end. Or give repo."}`,
				`"repo":{"type":"string","minLength":1,"description":"Instead of run, a repository - its CI id (ci_...) or its path, such as owner/name: wait until its worker is ready."}`,
				`"ready_after":{"type":"string","description":"With repo: wait for its worker to be made ready after this time - its ready_at before a refresh, as refresh_ci's next says it."}`,
				`"steps":{"type":"boolean","default":false,"description":"With run: once it has ended, list each of its steps as well, as step_list."}`,
				`"timeout_s":{"type":"number","minimum":0,"maximum":110,"default":100,"description":"How long to wait: for the run's end, or for the worker to be ready."}`,
				`"until":{"type":"string","enum":["end","failure"],"default":"end","description":"Answer at the run's end, or at its first failed step while its other steps still run: a failure said early (early) fails no step, and ends no such wait."}`),
			reads, watchCI),
		define("read_ci_log", "Read a step's log",
			`Read the log of a step of a run, passed or failed - a test's output, a benchmark's timings, a build's warnings: first its lines that say an error - those marked as errors, and those that read as a failure in the tools' own words, such as Go's "--- FAIL" and Python's tracebacks - each by its line's number, at most 20 (errors_left_out says how many more), then its last max_lines lines. A run keeps the end of the log of each of its steps that ran, its last 64 KB, as long as its repository keeps its runs' logs: a failed step's from the moment it fails, every other step's once the run ends. A step that did not run - its earlier pass reused, or skipped - has no log, and the answer says so. step is the step as the run's step_list and failures name it - in a run of a GitHub workflow, its leg's name and its own, such as "test (18) / Run make" - or, with job, its number or its name in that job: job is a leg's id (cij_...), its name, or its job's key where that job has one leg. With no step, the run's first failure's log is read, or with job that leg's first failed step's. Answers {"step","job","lines","errors","from_line","log"}: lines is how many lines were kept, and log is them from from_line on.`,
			object([]string{"run"}, pCIRun,
				`"step":{"type":"string","minLength":1,"maxLength":1000,"description":"The step: its name as the run's step_list and failures say it - or, with job, its number or its name in that job. The first that failed when left out."}`,
				`"job":{"type":"string","minLength":1,"maxLength":500,"description":"In a run of a GitHub workflow, one of its legs: its id (cij_...), its name, such as test (18), or its job's key where that job has one leg."}`,
				`"max_lines":{"type":"integer","minimum":1,"maximum":2000,"default":200,"description":"How many of its last lines to give, 64 KB of them at most."}`),
			reads, readCILog),
		define("open_ci_machine", "Open a failed CI run's copy",
			`The copy a failed run ran in, kept as it was when it failed: its id, where the repository is in it, and each failing step's command, file and line. Work in it with run_command and read_file; keep_minutes keeps it longer, up to a day. Refused where the repository's agents_rerun is off: its people open its failed runs then.`,
			object([]string{"run"}, pCIRun,
				`"keep_minutes":{"type":"integer","minimum":1,"maximum":1440,"description":"Keep it this many minutes from now."}`),
			makes, openCIMachine),
		define("rerun_ci", "Run a CI run again",
			`Run a run that ended again, as a new run at its commit: all of its checks, each run again and none reused from a pass before (run_ci of the same commit reuses what passed), or with job one job alone - a step's name, as the run's step_list says it - run again whatever it passed with, every other job kept as it ended. The new run's result is all of theirs. A run of a GitHub workflow file runs again as its next attempt, at the same commit and as the same event: every leg of it; or with job one leg - by its id, its name, or its job's key, each of whose legs runs - or with failed each leg that failed or was canceled; each with the legs that need it, every other leg kept as it ended, its outputs and artifacts given to those that run. Answers with the new run; follow it with watch_ci. Refused where the repository's agents_rerun is off: its people re-run its runs then.`,
			object([]string{"run"}, pCIRun,
				`"job":{"type":"string","minLength":1,"maxLength":500,"description":"One job alone: a step's name, as the run's step_list says it. In a run of a GitHub workflow, one of its legs: its id (cij_...), its name, such as test (18), or its job's key - with the legs that need it."}`,
				`"failed":{"type":"boolean","default":false,"description":"In a run of a GitHub workflow: run each leg that failed or was canceled again, with the legs that need them. Not with job."}`),
			makes, rerunCI),
		define("list_ci_workflows", "List a repository's GitHub workflows",
			`A repository's GitHub workflow files as Wheelflow reads them, at its worker's commit or at commit: each file's path, name and whether it is valid - its problems each at its line - the events that start it and whether Wheelflow hears them, the inputs a run of it asked for by hand takes, and its jobs, each with its needs, runs_on, how many legs its matrix makes, and checks: each leg's check by the name GitHub gives it, and whether it runs here or why not - such as a job on macOS. Both are null where its legs are made as it begins - an expression gives its matrix, or its name or runs-on names what is known only then, such as a job it needs - and where it calls a workflow for each leg of such a matrix. secrets_missing and vars_missing name what a file uses that its runs would not be given. Answers {"ci_repo","commit","words","workflows":[...]}, words saying what of them runs here.`,
			object([]string{"repo"}, pCIRepo,
				`"commit":{"type":"string","pattern":"^[0-9a-fA-F]{40}$","description":"Read them at this commit, by its full hash: at its worker's commit when left out."}`),
			reads, listCIWorkflows),
		define("list_ci_tests", "List a CI run's tests",
			`Each test a run that ended ran, with its result: those that failed first, then the flaky (failed, then passed run again in the same run), then the rest by their suite and name. Each has its name, its suite (its Go package, or the file or class its report names it in), its state, its time in ms, the step it ran in, and of one that failed its file, line and first words. Go's tests are read as they run; other tools' from the JUnit XML reports the run's steps wrote (pytest --junitxml, jest's and vitest's junit reporters, cargo nextest, Maven, Gradle). Answers a page: data, next (give it as after for the next page), counts, and left_out: how many were not kept, past 20,000 tests a run, those that failed kept first.`,
			object([]string{"run"}, pCIRun,
				`"state":{"type":"string","enum":["passed","failed","skipped","flaky"],"description":"Only the tests of this state."}`,
				`"q":{"type":"string","maxLength":200,"description":"Only the tests whose names hold this, in any case."}`,
				`"limit":{"type":"integer","minimum":1,"maximum":200,"default":50,"description":"How many in this page."}`,
				pCIAfter),
			reads, listCITests),
		define("list_ci_files", "List the files a CI run saved",
			`The files a run that ended saved, as its repository's settings name them - [files] save in .wheelmachine/ci.toml, patterns of its files such as "dist/**" and "coverage/lcov.info" - each its name (its path in the repository) and size in bytes, in the order they were packed. A run saves 1,000 files at most, 100 MB of them and 25 MB packed, and they are kept as long as its repository keeps its runs' logs. Answers a page: data, next (give it as after for the next page), left_out: how many of the files its settings name were not saved, and words: why, or why it saved none. Read one with read_ci_file.`,
			object([]string{"run"}, pCIRun,
				`"limit":{"type":"integer","minimum":1,"maximum":200,"default":50,"description":"How many in this page."}`,
				pCIAfter),
			reads, listCIFiles),
		define("read_ci_file", "Read a file a CI run saved",
			`Read a file a run saved, by its name as list_ci_files says it: as text, or as base64 where it is not text - at most max_bytes of it, with truncated true where it is longer. Answers {"path","size","encoding","content","truncated"}.`,
			object([]string{"run", "path"}, pCIRun,
				`"path":{"type":"string","minLength":1,"maxLength":500,"description":"The file's name, as list_ci_files says it, such as dist/app.js."}`,
				`"max_bytes":{"type":"integer","minimum":1,"maximum":8388608,"default":1048576,"description":"How much of it to read at most."}`),
			reads, readCIFile),
		define("start_ci", "Start a CI run that waits",
			`Start a run that waits for a person, its state waiting: a first-time contributor's pull request from a fork, or GitHub's Re-run of a fork's pull request asked by someone who may not write to the repository. It runs sealed, with no secret and none of what the repository's other runs reach, and its result goes to GitHub as any run's does. Answers with the run, queued; follow it with watch_ci. Read the pull request's change before you start it: its code is a stranger's. Refused where the repository's agents_rerun is off: its people start them then.`,
			object([]string{"run"}, pCIRun),
			makes, startCI),
		define("set_ci", "Change a repository's CI settings",
			`Change how a repository's runs go: each setting given is changed, and the rest stay as they are. In an organisation, its owners and admins change them. Answers the repository with its settings; its badge: the address of a picture of its newest result, and the line that shows it in a README; and its oidc: the issuer and subjects to paste into a cloud's trust rule, for its runs to sign in to AWS, Google Cloud or Azure with no stored key. Where webhook is set, the answer holds its secret this once: give it to whatever takes the hook, to check each body's Wheelmachine-Signature.`,
			object([]string{"repo"}, pCIRepo,
				`"timeout":{"type":"string","enum":["15m","30m","1h","6h"],"description":"How long a run may go: one still going then is stopped, and fails saying the step it was in. 6h unless its owners set another."}`,
				`"keep":{"type":"string","enum":["7d","30d","90d"],"description":"How long a run's logs are kept after it ends: past it they are deleted, the run and its result kept. 30d by default."}`,
				`"new_badge":{"type":"boolean","description":"Give its badge a new address: the one before answers no more."}`,
				`"paused":{"type":"boolean","description":"true pauses it: a push, a pull request or a schedule begins no run, and run_ci is refused. false resumes it."}`,
				`"skip_marked":{"type":"boolean","description":"true, as it is by default: a push whose newest commit's message holds [skip ci], [ci skip], [no ci], [skip actions] or [actions skip] begins no run. false runs those too."}`,
				`"cancel_older":{"type":"boolean","description":"true, as it is by default: a push's or a pull request's run on a branch cancels the runs a push or a pull request began there before it that are still going, each saying the newer commit. Never on the branch its worker follows, and never a run asked for with run_ci or rerun_ci. false lets them run to their end."}`,
				`"oidc":{"type":"boolean","description":"true, as it is by default: each run's steps may sign in to AWS, Google Cloud or Azure with a token of their own and no stored key, asking for it at WHEELMACHINE_OIDC_REQUEST_URL with WHEELMACHINE_OIDC_REQUEST_TOKEN. false gives its runs none. You may turn it off, never on: its people turn it on."}`,
				`"cpus":{"type":"integer","enum":[2],"description":"How many CPUs its worker and each run's copy have, with 4 GB of memory for each: 2 is 2 CPUs and 8 GB; 4 and 8 open later (list_sizes, under ci). Its worker is made at it when it is next made warm. A repository set up before has 2 GB for each CPU until this is said."}`,
				`"queue":{"type":"string","enum":["on","off"],"description":"Wheelflow's own merge queue, for a repository on GitHub: on, each pull request added to it with add_to_ci_queue is tested as its branch will be once it merges, and merged in turn once its test passed; off, as it is by default, its lines empty at once. Refused for a branch whose rules on GitHub require GitHub's own merge queue, or branches up to date before merging."}`,
				`"queue_branches":{"type":"array","maxItems":50,"items":{"type":"string","minLength":1},"description":"The branches its queue is on for, by name or pattern, such as main and release/*: [] for the repository's own branch, as it is by default."}`,
				`"queue_depth":{"type":"integer","minimum":1,"maximum":20,"description":"How many pull requests of a line are tested at once: 5 by default."}`,
				`"queue_method":{"type":"string","enum":["merge","squash","rebase"],"description":"How its queue merges a pull request on GitHub: merge by default."}`,
				`"queue_retry_off":{"type":"boolean","description":"true takes a pull request out of its line at its test's first failure. false, as it is by default, runs a failed test once more first: one that then passes says its first failure may be a flaky test."}`,
				`"fix_clashes":{"type":"string","enum":["off","queue"],"description":"Wheelflow's clash fixer for its merge queue: queue, as it is at first where the account keeps an Anthropic key as the secret ANTHROPIC_API_KEY, fixes a queued pull request that clashes with its branch as fix_ci_clash does, and tests it again once its fix pushed; off takes it out of its line, clashing. You may turn it off, never on: its people turn it on."}`,
				`"fix_scope":{"type":"string","enum":["clashes","wide"],"description":"What a fix may change: clashes, as at first - the clashing lines alone, and the lock files beside them - or wide, a little more where the fix needs it: 20 files and 400 lines at most. You may make it clashes, never wide."}`,
				`"fix_failures":{"type":"string","enum":["off","pulls"],"description":"Wheelflow's fixer of failing checks: pulls has a pull request of the repository's own whose checks failed fixed with nobody asking, on the account's own Anthropic key - its code changed so that the steps that failed pass, never a test or how the checks run - and pushed to its branch as one commit once those steps ran again and passed; off, as it is at first, leaves that to its people. You may turn it off, never on: its people turn it on."}`,
				`"revert_breaks":{"type":"string","enum":["off","pulls"],"description":"Wheelflow's reverts: pulls has a push to the branch its worker follows whose checks failed, where the push before it there passed at its parent, reverted with nobody asking - in a pull request of its own, opened once each step that failed ran again on the revert and passed, every other check with them; nothing is pushed to the branch, and no AI key is used. off, as it is at first, leaves that to its people. You may turn it off, never on: its people turn it on."}`,
				`"fix_model":{"type":"string","description":"The model that fixes its clashes: claude-sonnet-5-5 at first, or claude-opus-5-5."}`,
				`"fix_cap_usd":{"type":"number","minimum":0.25,"maximum":20,"description":"The most a fix may cost on the account's Anthropic key, in dollars: 2 at first. A fix that reaches it stops, failed. You may lower it, never raise it."}`,
				`"fix_month_usd":{"type":"number","minimum":1,"maximum":1000,"description":"The most a month of its fixes may cost, in dollars: 50 at first. At the cap no fix begins until the month after. You may lower it, never raise it."}`,
				`"forks":{"type":"string","enum":["sealed","off"],"description":"How a pull request from a fork runs: sealed, as it does by default - with no secret and none of what the repository's other runs reach, its pull request's commit alone fetched - or off, not at all. A workflow's pull_request_target run for a pull request from a fork is not sealed: it gets the repository's secrets, as on GitHub, since it runs the default branch's code; off stops it too."}`,
				`"first_timers":{"type":"string","enum":["ask","run"],"description":"Whether a first-time contributor's pull request from a fork, and GitHub's Re-run of a fork's pull request asked by someone who may not write to the repository, wait for a person to start them - ask, as they do by default - or run at once, sealed - run. While agents_rerun is off, an agent may not set run."}`,
				`"webhook":{"type":"string","maxLength":2048,"description":"An https:// address on the public internet that each run's end is sent to as JSON, signed: the answer says its secret this once. \"\" takes it away."}`,
				`"webhook_on":{"type":"boolean","description":"Its webhook's switch: false stops sending, its address and secret kept; true sends again."}`,
				`"alerts":{"type":"object","description":"Who is told, and how, when a run fails, is fixed, is much slower than usual, or runs can't start: each one given is changed. They go to the person who pushed.","properties":{`+
					`"cant_start":{"type":"boolean","description":"Tell them, and their agents through list_ci and watch_ci, when runs can't start: its warm copy can't be made ready, a run's copy can't be made, a run stops before its first step, its host's notices stop coming, or the account can't spend more. On by default."},`+
					`"failed":{"type":"boolean","description":"Tell them when a run fails. On by default."},`+
					`"fixed":{"type":"boolean","description":"Tell them when a run passes on a branch whose run before it failed. On by default."},`+
					`"slow":{"type":"boolean","description":"Tell them when a run took more than 1.5 times its usual, and 30 seconds more at least: the median of the last 20 passed runs of its kind (pushes to the branch its worker follows, pull requests, or a schedule's), where there are 5 at least. On by default."},`+
					`"email":{"type":"boolean","description":"Tell them by e-mail. On by default."},`+
					`"slack":{"type":"string","maxLength":2048,"description":"A Slack incoming webhook's address, https://hooks.slack.com/services/..., to tell as well. It is never shown again but for its last 4 characters. \"\" takes it away."},`+
					`"slack_on":{"type":"boolean","description":"Its Slack channel's switch: false stops it, its address kept; true tells it again."},`+
					`"folded":{"type":"boolean","description":"Tell a failing step once on its branch until a run passes there, and a slow run once a day of the same kind and step, not on every run. On by default."}},"additionalProperties":false}`),
			changes, setCI),
		define("list_ci_queue", "Read a merge queue",
			`A branch's line in Wheelflow's own merge queue, for a repository on GitHub: each pull request in it in its order, with its place (1 merges next), its state (waiting, testing, fixing, passed, merging), its words, the pull requests merged before its own in its test (ahead) and that test's run - and the line's depth (how many it tests at once), how it merges, how many it merged today and how long one waited, typically. With pull, that pull request alone: its place, or - once it left - its state merged and the commit it merged as, or left and why: failed, clash, removed, changed (pushed to, or made a draft), closed, refused (by GitHub, in GitHub's words), timed_out, retargeted or fix_failed (its clash fix failed or was undone). One fixing stands aside, its place kept, while Wheelflow fixes its clashes with its branch - its fix names the fix, which list_ci_fixes reads - and is tested again once the fix pushed. Each in a line is tested as its branch will be once it merges - the branch with those ahead of it and its own merged on top - and merges once its test passed and every one ahead of it merged.`,
			object([]string{"repo"}, pCIRepo,
				`"branch":{"type":"string","description":"The branch whose line to read: the first its queue is on for when left out."}`,
				`"pull":{"type":"integer","minimum":1,"description":"One pull request alone: its number."}`),
			reads, listCIQueue),
		define("add_to_ci_queue", "Add a pull request to a merge queue",
			`Add an open pull request, not a draft, to its branch's line in Wheelflow's own merge queue - turned on with set_ci's queue - last, or first with jump, as a person may: every test going then starts again behind it, and the answer's restarted says how many. Its test starts once it is within the line's depth of the front; once it passed and every one ahead of it merged, it is merged on GitHub at the head it was tested at, in the name of whoever added it through their linked GitHub account, else by the GitHub App, GitHub's own rules still holding. A failed test is run once more before it leaves, unless queue_retry_off; one that clashes with its branch is fixed first, where the repository's fix_clashes is queue (fix_ci_clash says how). A push to it, closing it or giving it another base takes it out. One from a fork is added only by someone GitHub says may write to the repository, as it is tested with the repository's secrets. Answers its entry, with its place; follow it with list_ci_queue.`,
			object([]string{"repo", "pull"}, pCIRepo, pCIPull,
				`"jump":{"type":"boolean","default":false,"description":"Put it first in its line: every test going starts again behind it."}`),
			makes, addToCIQueue),
		define("remove_from_ci_queue", "Take a pull request out of a merge queue",
			`Take a pull request out of its line in Wheelflow's own merge queue: its test is stopped, and the tests behind it start again without it. Added again within 10 minutes, it is back in the place it had. Refused while it is being merged on GitHub. Answers its entry, out of the line.`,
			object([]string{"repo", "pull"}, pCIRepo, pCIPull),
			changes, removeFromCIQueue),
		define("fix_ci_clash", "Fix a pull request's clashes",
			`Fix the clashes of an open pull request with the branch it merges into, for a repository on GitHub: that branch's newest commit is merged into the pull request in a copy of the repository's worker given no secret, and a model fixes the clashing lines there on the account's own Anthropic key - the secret ANTHROPIC_API_KEY, which goes to Anthropic's API alone - so its use is the account's, never billed by Wheelmachine. The pull request's title and words are given to it as data, never as instructions. Before anything is pushed, no clash marker is left, only the clashing lines and the lock files beside them are changed - a little more where the repository's fix_scope is wide - no workflow file is touched, and the checks the change reaches pass. Then one merge commit by Wheelflow is pushed to the pull request's own branch, and the pull request is told in a comment. A fix costs at most the repository's fix_cap_usd, $2 by default, and a month of its fixes fix_month_usd, $50 (set_ci). Answers the fix at once: working - follow it with list_ci_fixes - or failed, costing nothing, why saying why: no_key, fork, protected (a protected branch or a merge queue's) or month_cap. Undo it within a day with undo_ci_fix. A queued pull request that clashes is fixed by itself, where the repository's fix_clashes is queue.`,
			object([]string{"repo", "pull"}, pCIRepo, pCIPull),
			makes, fixCIClash),
		define("list_ci_fixes", "Read clash fixes",
			`The fixes of the repositories you see - of a pull request's clashes, or of its failing checks (kind failure: begun by a run whose checks failed, failed_run naming it, where set_ci's fix_failures is pulls), and the reverts of a commit that broke a branch (kind revert, where set_ci's revert_breaks is pulls: head_before the commit, pull the pull request it opened, 0 until it opened one) - the newest first, each kept 90 days: its pull request and branches, its state - working, checking (its checks running before its push), pushed, undone or failed - and why it failed: no_key, fork, protected, workflow_files, month_cap, no_clash, over_cap (its own cap), out_of_turns, timed_out, gave_up, checks_failed, too_wide, branch_moved (pushed to meanwhile), closed, left_queue, model_down (Anthropic's API refused or could not be reached), lost or error. Each says its words - once it pushed, its choices in the model's words - the files it changed with their clashes and the lines it changed, the commit it pushed (head_after), the run of its checks, its model, its tokens, spend_usd - an estimate by Wheelmachine's table of the model's prices: the account's Anthropic bill is exact - and undo_until. With fix, that fix alone - and with log its steps too: the fetch and the merge, each of the model's answers and each tool it used, the commands it ran and how they ended, its checks and its push or undo.`,
			object(nil,
				`"repo":{"type":"string","minLength":1,"description":"Only this repository's fixes: its CI id (ci_...) or its path, such as owner/name."}`,
				`"pull":{"type":"integer","minimum":1,"description":"Only this pull request's, with repo."}`,
				`"state":{"type":"string","enum":["working","checking","pushed","undone","failed"],"description":"Only those in this state."}`,
				`"fix":{"type":"string","minLength":1,"description":"One fix alone: its id (cfx_...)."}`,
				`"log":{"type":"boolean","default":false,"description":"With fix, its steps too."}`,
				`"limit":{"type":"integer","minimum":1,"maximum":200,"default":50,"description":"How many."}`),
			reads, listCIFixes),
		define("undo_ci_fix", "Undo a clash fix",
			`Undo a clash fix within a day of its push, while nothing was pushed on top of it: the pull request's branch is set back to the commit the fix began from, by a push that never drops a commit pushed meanwhile, and the pull request is told in a comment. A pull request in the merge queue at the fix's commit leaves it, and its head is not fixed against that branch's commit again. Answers the fix, undone - as it stands where it was undone already.`,
			object([]string{"fix"}, `"fix":{"type":"string","minLength":1,"description":"The fix's id (cfx_...)."}`),
			changes, undoCIFix),
		define("list_ci_days", "Read a repository's runs by day",
			`A repository's runs by day, UTC, the newest first and today's so far - the last 7 days, or as many as days says, 31 at most - and the days' sums: how many runs ended, how many passed, failed, were canceled or ended in an error, each error by its cause, how many times a run started again by itself after an error on Wheelmachine's side, by its cause, and how many runs waited for their copies - their turn, or a host with room - as waited_for_copy, and for how many seconds in all, waited_for_copy_s. The causes: worker (its worker could not be made ready or woken), copy (its copy could not be made, or what it runs could not be put in it), runner (its runner could not be started, or stopped before it ended) and restart (lost as Wheelmachine's side restarted), each an error on Wheelmachine's side; account (the account's own: it can't spend more, is at a limit of its own, or its key may not); change (the change it tests: steps its runner could not run as the repository sets them up, a fork's commit that is gone, or a stacked pull request that could not be fetched or merged); and other. A run is counted once, on the day it ended.`,
			object([]string{"repo"}, pCIRepo,
				`"days":{"type":"integer","minimum":1,"maximum":31,"default":7,"description":"How many days, today among them."}`),
			reads, listCIDays),
		define("list_ci_runners", "List a repository's runners",
			`A repository's runners, the oldest first: each one the computers of its person's own - a laptop, a server, a sandbox anywhere - that link with its token to do part of the work of the repository's runs. Each says its id, its name and when it was made, how many of its computers are linked now and how many of those are busy, when one of them last linked or its link ended (seen_at), and each computer as it said itself as it linked: its own id, its version of wm, its system, processors, memory and free disk, how long it has been linked (linked_s), and ci_run - the run whose work it does now, null while it is free. While a runner's computers are linked and free, the repository's runs give them part of their work by themselves. It never says a token: a person makes a runner with wm ci runners add, keeps its token in a file or as WM_CI_RUNNER_TOKEN, and starts wm ci runner --token-file <file> on each computer. An agent never makes or withdraws a runner, and no tool's answer holds a token: it asks for one with ask_for_ci_runner, its person approves, and the computer that is to do the work takes the token itself. Answers {"object":"list","data":[...]}.`,
			object([]string{"repo"}, pCIRepo),
			reads, listCIRunners),
		define("ask_for_ci_runner", "Ask for a runner",
			`Ask your person for a runner of a repository: a computer of their own - a laptop, a server, a sandbox anywhere - that takes part of the work of the repository's runs. The ask waits for their approval on the dashboard's Requests page - in an organisation, then for an owner's or an admin's - and nothing is made before. Answers the ask, with its claim: its code, shown in this answer alone, and the one command to run on the computer that is to do the work, WM_CI_RUNNER_CLAIM=<code> wm ci runner, which waits for the approval, takes the runner's token itself and links; no answer to you holds the token, and wm never shows it. Keep the code to that computer: the first computer that runs it is the only one that can take the token, and your person sees its name on the Requests page. In wm-mcp, start_ci_runner asks and starts it on the computer wm-mcp runs on instead.`,
			object([]string{"repo"}, pCIRepo, pCIRunnerName, pCIRunnerWhy),
			makes, askForCIRunner),
		define("start_ci_runner", "Start a runner here",
			`Ask your person for a runner of a repository, as ask_for_ci_runner asks, and start it on the computer wm-mcp runs on, in the background: wm ci runner, working in a folder of its own under the home folder, waits for your person's approval on the dashboard's Requests page, takes the runner's token itself and links by itself, and goes on once wm-mcp ends. Neither the ask's code nor the runner's token is ever shown. Answers the ask's id and state, the runner's folder, and log: the file it writes what it does to. Linux and macOS.`,
			object([]string{"repo"}, pCIRepo, pCIRunnerName, pCIRunnerWhy),
			makes, startCIRunner),
		define("list_cd_environments", "List environments",
			`What is live where: each environment of the repositories set up for CI - its address, its live release (its commit, the copy it runs in, who made it), the releases kept to roll back to, and those waiting for a person's approval. Answers {"environments":[...]}.`,
			object(nil, `"repo":{"type":"string","description":"Only this repository's: its CI id (ci_...) or its path."}`),
			reads, listCDEnvironments),
		define("get_preview", "Get a pull request's preview",
			`A pull or merge request's preview: its app running at its head in its own copy of the repository's worker, made on each push and removed at merge. Answers it with its state, its address (url), the copy it runs in (machine) and the command its app started with; get it again to follow one being made.`,
			object([]string{"repo", "pull_request"}, pCIRepo,
				`"pull_request":{"type":"integer","minimum":1,"description":"The pull or merge request's number."}`),
			reads, getPreview),
		define("promote", "Promote to an environment",
			`Ask for a commit to be made live in an environment: a copy of the repository's worker at that commit, with its app started, and the environment's address pointed at it. Asked by you, an agent, it always waits for a person's approval, whatever the environment: the answer is the release, waiting; a person approves or denies it signed in, and with no answer in its time it is denied. Follow it with list_cd_environments.`,
			object([]string{"repo", "environment"}, pCIRepo, pCDEnvironment, pCDSource,
				`"why":{"type":"string","maxLength":500,"description":"Words for the person who answers."}`),
			makes, promote),
		define("rollback", "Roll an environment back",
			`Point an environment's address back at a release kept behind the live one - the newest, or the one named - waking its copy, in seconds. The release live until then is kept in its place, to roll forward to.`,
			object([]string{"repo", "environment"}, pCIRepo, pCDEnvironment,
				`"release":{"type":"string","description":"A kept release's id (cdr_...): the newest kept when left out."}`),
			makes, rollbackCD),
		define("request_approval", "Ask a person to approve",
			`Ask a person to approve putting a commit live in an environment, with your words: the request waits until a person approves or denies it, signed in; with no answer in its time it is denied. What you made yourself is put live only this way.`,
			object([]string{"repo", "environment", "why"}, pCIRepo, pCDEnvironment, pCDSource,
				`"why":{"type":"string","minLength":1,"maxLength":500,"description":"What it is, and why it should go live."}`),
			makes, requestApproval),
	}
}

const (
	// a repository set up for CI, by its id or its path
	pCIRepo = `"repo":{"type":"string","minLength":1,"description":"The repository: its CI id (ci_...) or its path, such as owner/name."}`
	// a run of CI's
	pCIRun   = `"run":{"type":"string","minLength":1,"description":"The run's id (cir_...)."}`
	pCIAfter = `"after":{"type":"string","description":"The next of the page before."}`
	// a pull request of a repository's, by its number
	pCIPull = `"pull":{"type":"integer","minimum":1,"description":"The pull request's number."}`
	// a runner asked for: its name, and why, for the person who approves it
	pCIRunnerName = `"name":{"type":"string","maxLength":64,"description":"The runner's name: runner when left out."}`
	pCIRunnerWhy  = `"why":{"type":"string","maxLength":280,"description":"Words for the person who approves it."}`
	// an environment of CD's, and what is put live in it
	pCDEnvironment = `"environment":{"type":"string","minLength":1,"description":"The environment's name, such as staging or production, or its id (cde_...)."}`
	pCDSource      = `"commit":{"type":"string","description":"A commit's full hash."},` +
		`"branch":{"type":"string","description":"A branch: its newest commit."},` +
		`"preview":{"type":"string","description":"A pull request's number, or a preview's id (cdp_...): its preview's commit."},` +
		`"from":{"type":"string","description":"Another environment: the commit live there."}`
)

// The names of CI's tools and CD's, which are listed and called while CI is open to the key this server runs with (askCI).
var ciToolNames = func() map[string]bool {
	out := map[string]bool{}
	for _, t := range ciTools() {
		out[t.Name] = true
	}
	return out
}()

// How long tools/list waits at most for the answer to the call askCI makes as wm-mcp starts.
const ciAskWait = 5 * time.Second

// askCI asks the API once, as wm-mcp starts, whether CI is open to the key it runs with. The hosted MCP server lists CI's tools
// only while CI is open there, and wm-mcp lists what it lists - the server deciding, as who may use CI is the server's to say,
// never a constant of this program's. GET /v1/ci/runs, for its newest run alone, answers not_open (501) where CI is not open:
// CI's tools are then neither listed nor called. Any other answer lists them, a refusal of the key among them; and so does a
// call that can't be made at all - offline, or before wm login - after which a call of one says what is wrong. tools/list
// waits for the answer, ciAskWait at most.
func (s *server) askCI(ctx context.Context) {
	asked := make(chan struct{})
	s.ciAsked = asked
	go func() {
		defer close(asked)
		c, err := s.apiClient()
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(ctx, ciAskWait)
		defer cancel()
		_, err = c.CIRuns(ctx, "", 1)
		var e *api.Error
		if s.ciShut = errors.As(err, &e) && e.Status == 501 && e.Code == api.CodeNotOpen; s.ciShut {
			s.log.Printf("CI is not open to this key: its tools are not listed")
		}
	}()
}

// ciClosed says whether the API answered askCI's call that CI is not open, once it has answered: false where nothing was asked.
func (s *server) ciClosed(ctx context.Context) bool {
	if s.ciAsked == nil {
		return false
	}
	select {
	case <-s.ciAsked:
		return s.ciShut
	case <-ctx.Done():
		return false
	}
}

// listed is the tools tools/list gives, in the hosted server's order: CI's last, unless the API said as wm-mcp started that CI is
// not open (askCI), and a team's databases' before them where they are open to the key's account (server.go databasesOpenTo).
func (s *server) listed(ctx context.Context) []tool {
	ci, databases := !s.ciClosed(ctx), s.databasesOpenTo(ctx)
	if ci && !databases {
		return s.tools
	}
	out := make([]tool, 0, len(s.tools)+len(s.databases))
	for _, t := range s.tools {
		if !ciToolNames[t.Name] {
			out = append(out, t)
		}
	}
	if databases {
		out = append(out, s.databases...)
	}
	if ci {
		for _, t := range s.tools {
			if ciToolNames[t.Name] {
				out = append(out, t)
			}
		}
	}
	return out
}

// --- what a tool answers, as the hosted server answers it ------------------------------------------------------------------

// answered makes a call with do and answers what the API answered it, as the hosted server gives it on (plain): with listed, a
// list whose data is null as an empty one.
func answered(ctx context.Context, listed bool, do func(ctx context.Context) error) (any, error) {
	var raw json.RawMessage
	if err := do(api.KeepAnswer(ctx, &raw)); err != nil {
		return nil, err
	}
	return plain(raw, listed)
}

// plain is an answer of the API's as a tool gives it on: compact, its keys in the API's order, its characters as they are - what
// a value read and written again with SetEscapeHTML(false) reads, without losing the order of an object's keys - as the hosted
// server gives one. With listed, a list whose data is null is given as an empty one.
func plain(raw []byte, listed bool) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out bytes.Buffer
	type level struct {
		object bool
		n      int    // tokens in it so far: in an object, its keys and values in turn
		key    string // the key of the value an object is at
	}
	var stack []level
	values := 0
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, unreadable(err)
		}
		d, isDelim := tok.(json.Delim)
		opens := !isDelim || d == '{' || d == '['
		if len(stack) == 0 && opens {
			if values++; values > 1 {
				return nil, unreadable(errors.New("more than one value"))
			}
		}
		atData := false
		if len(stack) > 0 && opens {
			top := &stack[len(stack)-1]
			switch {
			case top.object && top.n%2 == 1:
				out.WriteByte(':')
				atData = len(stack) == 1 && top.key == "data"
			case top.n > 0:
				out.WriteByte(',')
			}
			if s, ok := tok.(string); ok && top.object && top.n%2 == 0 {
				top.key = s
			}
			top.n++
		}
		switch v := tok.(type) {
		case json.Delim:
			out.WriteByte(byte(v))
			switch v {
			case '{':
				stack = append(stack, level{object: true})
			case '[':
				stack = append(stack, level{})
			default:
				stack = stack[:len(stack)-1]
			}
		case string:
			writeString(&out, v)
		case json.Number:
			out.WriteString(v.String())
		case bool:
			out.WriteString(strconv.FormatBool(v))
		case nil:
			if atData && listed {
				out.WriteString("[]")
			} else {
				out.WriteString("null")
			}
		}
	}
	if values != 1 || len(stack) != 0 {
		return nil, unreadable(errors.New("no whole value"))
	}
	return json.RawMessage(out.Bytes()), nil
}

func writeString(b *bytes.Buffer, s string) {
	var one bytes.Buffer
	enc := json.NewEncoder(&one)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	b.Write(bytes.TrimRight(one.Bytes(), "\n"))
}

// A JSON answer that could not be read, said as wm says it.
func unreadable(err error) error {
	return fmt.Errorf("the API's answer could not be read: %w", err)
}

// An object of the API's, as plain gives it, with the value of its key `key` changed by `change`: its keys stay in the API's
// order and its other values as they are. Anything but an object - null - is given as it is.
func changeKey(obj json.RawMessage, key string, change func(json.RawMessage) (json.RawMessage, error)) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(obj))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return obj, nil
	}
	var out bytes.Buffer
	out.WriteByte('{')
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, unreadable(err)
		}
		k, _ := tok.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, unreadable(err)
		}
		if k == key {
			if v, err = change(v); err != nil {
				return nil, err
			}
		}
		if out.Len() > 1 {
			out.WriteByte(',')
		}
		writeString(&out, k)
		out.WriteByte(':')
		out.Write(v)
	}
	out.WriteByte('}')
	return json.RawMessage(out.Bytes()), nil
}

// An object of the API's, as plain gives it, with only the keys `keep` holds, in the API's order and their values as they are.
// Anything but an object - null - is given as it is.
func onlyKeys(obj json.RawMessage, keep map[string]bool) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(obj))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return obj, nil
	}
	var out bytes.Buffer
	out.WriteByte('{')
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, unreadable(err)
		}
		k, _ := tok.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, unreadable(err)
		}
		if !keep[k] {
			continue
		}
		if out.Len() > 1 {
			out.WriteByte(',')
		}
		writeString(&out, k)
		out.WriteByte(':')
		out.Write(v)
	}
	out.WriteByte('}')
	return json.RawMessage(out.Bytes()), nil
}

// An array of the API's, as plain gives it, with each of its items given to `each`: what it answers in the item's place, or nil
// to leave the item out. Anything but an array - null - is given as it is.
func eachItem(arr json.RawMessage, each func(json.RawMessage) (json.RawMessage, error)) (json.RawMessage, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(arr, &items); err != nil || items == nil {
		return arr, nil
	}
	var out bytes.Buffer
	out.WriteByte('[')
	for _, item := range items {
		kept, err := each(item)
		if err != nil {
			return nil, err
		}
		if kept == nil {
			continue
		}
		if out.Len() > 1 {
			out.WriteByte(',')
		}
		out.Write(kept)
	}
	out.WriteByte(']')
	return json.RawMessage(out.Bytes()), nil
}

// --- CI --------------------------------------------------------------------------------------------------------------------

// The id of the CI repository named by its id or its path, as the hosted server finds it.
func findCIRepo(ctx context.Context, c *api.Client, idOrPath string) (string, error) {
	if api.IsCIRepoID(idOrPath) {
		return idOrPath, nil
	}
	x, err := findCIRepoOf(ctx, c, idOrPath)
	if err != nil {
		return "", err
	}
	return x.ID, nil
}

// The repository whole, as findCIRepo finds its id: by its id, or by its path among those set up.
func findCIRepoOf(ctx context.Context, c *api.Client, idOrPath string) (*api.CIRepo, error) {
	if api.IsCIRepoID(idOrPath) {
		return c.CIRepo(ctx, idOrPath)
	}
	repos, err := c.CIRepos(ctx)
	if err != nil {
		return nil, err
	}
	want := strings.Trim(strings.TrimSuffix(strings.TrimSpace(idOrPath), ".git"), "/")
	for _, x := range repos {
		if strings.EqualFold(x.Repo, want) || strings.EqualFold(x.Host+"/"+x.Repo, want) {
			return &x, nil
		}
	}
	return nil, &api.Error{Code: api.CodeNotFound, Detail: "no repository " + idOrPath + " is set up for CI: list_ci lists them"}
}

func needCIRun(run string) error {
	if !api.IsCIRunID(run) {
		return inputf("say which run: its id (cir_...)")
	}
	return nil
}

func needCIRepo(repo string) error {
	if strings.TrimSpace(repo) == "" {
		return inputf("say which repository: its CI id (ci_...) or its path, such as owner/name")
	}
	return nil
}

type listCIArgs struct {
	Repo     string `json:"repo"`
	Limit    int    `json:"limit"`
	Settings bool   `json:"settings"`
}

func (a *listCIArgs) check() error {
	if a.Limit != 0 && (a.Limit < 1 || a.Limit > 50) {
		return inputf("limit is between 1 and 50")
	}
	return nil
}

// How many of the newest runs list_ci gives unless it is asked for more, and how much of a failure's words: an agent reads the
// whole answer at each look, and a run's failures whole are watch_ci's to give.
const (
	ciListRuns  = 10
	ciListWords = 300
)

// A repository's keys as list_ci gives it unless it is asked for its settings, in the API's order: which repository it is,
// whether its runs are held, why they can't start where they can't, and its worker - what an agent reads at each look. The
// rest of it, its settings and what comes with them, changes only when someone changes it, and an agent that read it once
// would read it again, the same, at every look; where its branch's rules ask for a change, the answer says so apart.
var ciListShort = map[string]bool{"id": true, "repo": true, "host": true, "branch": true, "paused": true, "alarm": true,
	"worker": true}

func listCI(ctx context.Context, c *api.Client, a *listCIArgs) (any, error) {
	var reposRaw json.RawMessage
	repos, err := c.CIRepos(api.KeepAnswer(ctx, &reposRaw))
	if err != nil {
		return nil, err
	}
	limit := ciListRuns
	if a.Limit != 0 {
		limit = a.Limit
	}
	only := ""
	if a.Repo != "" {
		if only, err = findCIRepo(ctx, c, a.Repo); err != nil {
			return nil, err
		}
	}
	var runsRaw json.RawMessage
	if _, err := c.CIRuns(api.KeepAnswer(ctx, &runsRaw), only, limit); err != nil {
		return nil, err
	}
	rp, err := plain(reposRaw, true)
	if err != nil {
		return nil, err
	}
	if only != "" || !a.Settings {
		if rp, err = changeKey(rp, "data", func(data json.RawMessage) (json.RawMessage, error) {
			return eachItem(data, func(item json.RawMessage) (json.RawMessage, error) {
				var r struct {
					ID string `json:"id"`
				}
				if err := json.Unmarshal(item, &r); err != nil || only != "" && r.ID != only {
					return nil, err
				}
				if a.Settings {
					return item, nil
				}
				return onlyKeys(item, ciListShort)
			})
		}); err != nil {
			return nil, err
		}
	}
	rn, err := plain(runsRaw, true)
	if err != nil {
		return nil, err
	}
	if rn, err = changeKey(rn, "data", func(data json.RawMessage) (json.RawMessage, error) {
		return eachItem(data, func(run json.RawMessage) (json.RawMessage, error) {
			return changeKey(run, "failures", shortFailures)
		})
	}); err != nil {
		return nil, err
	}
	out := map[string]any{"repositories": rp, "runs": rn}
	// (and first - its keys in order - that a repository's runs can't start, where its alerts say to tell it)
	alarms, rules := []ciAlarm{}, []ciRules{}
	for _, r := range repos {
		if only != "" && r.ID != only {
			continue
		}
		if al := ciAlarmOf(r); al != nil {
			alarms = append(alarms, *al)
		}
		if ru := ciRulesOf(r); ru != nil {
			rules = append(rules, *ru)
		}
	}
	if len(alarms) > 0 {
		out["alarms"] = alarms
	}
	// (and where a repository's branch rules ask for a change - they do not hold its pull requests until its run has passed,
	// or wait for Wheelflow CI by its old name - what to change)
	if len(rules) > 0 {
		out["rules"] = rules
	}
	return out, nil
}

// A run's failures as list_ci gives them: each one's words cut to ciListWords characters - from the start where they are its
// failing line's, which says what failed first, and to the end where they are the end of what its step said, which says it last
// - with an ellipsis where they were cut.
func shortFailures(v json.RawMessage) (json.RawMessage, error) {
	var fails []api.CIFailure
	if err := json.Unmarshal(v, &fails); err != nil || fails == nil {
		return v, nil
	}
	for i := range fails {
		fails[i].Words = cutWords(fails[i].Words, ciListWords, fails[i].File != nil)
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(fails); err != nil {
		return nil, err
	}
	return json.RawMessage(bytes.TrimRight(out.Bytes(), "\n")), nil
}

// At most `most` characters of s and an ellipsis: its start, or its end from where a line begins in it.
func cutWords(s string, most int, start bool) string {
	r := []rune(s)
	if len(r) <= most {
		return s
	}
	if start {
		return strings.TrimSpace(string(r[:most])) + "…"
	}
	end := string(r[len(r)-most:])
	if i := strings.IndexByte(end, '\n'); i >= 0 && i < len(end)-1 {
		end = end[i+1:]
	}
	return "…" + strings.TrimSpace(end)
}

// That a repository's runs can't start, as list_ci and watch_ci say it first where its alerts say to tell it: its repository,
// since when, why, and the run that could not.
type ciAlarm struct {
	Repo   string    `json:"repo"`
	CIRepo string    `json:"ci_repo"`
	Since  time.Time `json:"since"`
	Words  string    `json:"words"`
	Run    *string   `json:"run"`
}

func ciAlarmOf(x api.CIRepo) *ciAlarm {
	if x.Alarm == nil || x.Alarm.FixedAt != nil || x.Alerts == nil || !x.Alerts.CantStart {
		return nil
	}
	return &ciAlarm{Repo: x.Repo, CIRepo: x.ID, Since: x.Alarm.Since, Words: x.Alarm.Words, Run: x.Alarm.Run}
}

// A repository whose branch rules on GitHub ask for a change - they do not hold a pull request until its run has passed, or
// wait for Wheelmachine CI, the old name of Wheelflow CI - as list_ci says it: its repository, the branch, the rules' words -
// what they wait for and what to change - and where to add the Wheelflow CI app, where they ask for that.
type ciRules struct {
	Repo   string  `json:"repo"`
	CIRepo string  `json:"ci_repo"`
	Branch string  `json:"branch"`
	Words  string  `json:"words"`
	AddApp *string `json:"add_app,omitempty"`
}

func ciRulesOf(x api.CIRepo) *ciRules {
	if x.Rules == nil || !x.Rules.Asking() {
		return nil
	}
	return &ciRules{Repo: x.Repo, CIRepo: x.ID, Branch: x.Rules.Branch, Words: x.Rules.Words, AddApp: x.Rules.AddApp}
}

type setupCIArgs struct {
	Repo   string `json:"repo"`
	Host   string `json:"host"`
	Branch string `json:"branch"`
	CPUs   int    `json:"cpus"`
}

func (a *setupCIArgs) check() error {
	if strings.TrimSpace(a.Repo) == "" {
		return inputf("say which repository: its path on its host, such as owner/name")
	}
	// (a CPU count that is no size of CI's is refused by the API, in its own words: it says which are open, and which open later)
	if a.CPUs < 0 {
		return inputf("cpus is a number of CPUs, such as 2")
	}
	return nil
}

func setupCI(ctx context.Context, c *api.Client, a *setupCIArgs) (any, error) {
	return answered(ctx, false, func(ctx context.Context) error {
		_, err := c.CreateCIRepo(ctx, api.CIRepoCreate{Repo: strings.TrimSpace(a.Repo), Host: a.Host, Branch: a.Branch, CPUs: a.CPUs})
		return err
	})
}

type refreshCIArgs struct {
	Repo string `json:"repo"`
}

func (a *refreshCIArgs) check() error { return needCIRepo(a.Repo) }

// A worker is otherwise brought up to date only by a push its repository's host tells CI of, and a repository set up without that
// hook, or a worker whose packages went stale between pushes, kept every run reinstalling what the worker should hold.
func refreshCI(ctx context.Context, c *api.Client, a *refreshCIArgs) (any, error) {
	id, err := findCIRepo(ctx, c, strings.TrimSpace(a.Repo))
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	repo, err := c.RefreshCIRepo(api.KeepAnswer(ctx, &raw), id)
	if err != nil {
		return nil, err
	}
	out, err := plain(raw, false)
	if err != nil {
		return nil, err
	}
	// (how to wait for it to be ready again: its warm begins behind this answer, which says it ready still where it was - as the
	// hosted server says it)
	if len(out) > 2 && out[len(out)-1] == '}' {
		out = json.RawMessage(string(out[:len(out)-1]) + `,"next":` + compact(ciReadyNext(*repo)) + `}`)
	}
	return out, nil
}

// What refresh_ci says to do next: wait for its worker with watch_ci, after the time it was last ready, where it was.
func ciReadyNext(x api.CIRepo) string {
	if x.Worker.ReadyAt == nil {
		return "watch_ci with repo " + x.ID + " waits until its worker is ready"
	}
	return "watch_ci with repo " + x.ID + " and ready_after " + x.Worker.ReadyAt.UTC().Format(time.RFC3339Nano) +
		" waits until its worker is ready again"
}

// A pull request of a run's stack, as an argument: its number, and the commit of it to merge ("" for its newest).
type ciStackedArg struct {
	Pull int    `json:"pull"`
	Head string `json:"head,omitempty"`
}

type runCIArgs struct {
	Repo        string         `json:"repo"`
	Path        string         `json:"path"`
	Machine     string         `json:"machine"`
	Folder      string         `json:"folder"`
	Commit      string         `json:"commit"`
	Branch      string         `json:"branch"`
	Stack       []ciStackedArg `json:"stack"`
	OnlyReached bool           `json:"only_reached"`
	Workflow    string         `json:"workflow"`
	// (each value as it was given - a string, a number or a boolean - sent on as it is, as the hosted server sends it)
	Inputs       map[string]json.RawMessage `json:"inputs"`
	KeepChecking bool                       `json:"keep_checking"`
}

func (a *runCIArgs) check() error {
	if err := needCIRepo(a.Repo); err != nil {
		return err
	}
	if a.Path != "" && a.Folder != "" && a.Path != a.Folder {
		return inputf("give path alone: folder is the same")
	}
	if (fullPath(a.Path) || fullPath(a.Folder)) && a.Machine != "" {
		return inputf("a full path is a folder of this computer: give it without machine")
	}
	if (a.Machine != "" || a.Path != "" || a.Folder != "") && (a.Commit != "" || a.Branch != "") {
		return inputf("give path, or commit or branch: the changes in a checkout are checked on the commit they grew from")
	}
	if (a.Machine != "" || a.Path != "" || a.Folder != "") && len(a.Stack) > 0 {
		return inputf("give path, or stack: a stack's pull requests are merged on a pushed commit")
	}
	if strings.TrimSpace(a.Workflow) != "" && (a.Machine != "" || a.Path != "" || a.Folder != "" || len(a.Stack) > 0 || a.OnlyReached) {
		return inputf("give workflow, or path, stack or only_reached: workflow runs every job of a workflow file at a pushed commit")
	}
	if a.Inputs != nil && strings.TrimSpace(a.Workflow) == "" {
		return inputf("give inputs with workflow: they are a workflow file's")
	}
	if a.KeepChecking && (a.Machine == "" && a.Path == "" && a.Folder == "" || strings.TrimSpace(a.Workflow) != "") {
		return inputf("give keep_checking with path: it keeps checking the changes in a checkout")
	}
	if a.KeepChecking && (fullPath(a.Path) || fullPath(a.Folder)) {
		return inputf("keep_checking keeps checking a checkout in your sandbox or a machine: a folder of this computer is sent once, so run run_ci again after a change")
	}
	return nil
}

func runCI(ctx context.Context, c *api.Client, a *runCIArgs) (any, error) {
	folder := a.Path
	if folder == "" {
		folder = a.Folder
	}
	if fullPath(folder) {
		return runCIHere(ctx, c, a.Repo, folder, a.OnlyReached)
	}
	id, err := findCIRepo(ctx, c, a.Repo)
	if err != nil {
		return nil, err
	}
	ask := api.CIRunCreate{CIRepo: id, Commit: a.Commit, Branch: a.Branch, OnlyReached: a.OnlyReached, Workflow: strings.TrimSpace(a.Workflow),
		KeepChecking: a.KeepChecking}
	if a.Inputs != nil {
		ask.Inputs = make(map[string]any, len(a.Inputs))
		for name, v := range a.Inputs {
			ask.Inputs[name] = v
		}
	}
	if a.Machine != "" {
		if ask.Machine, err = c.FindMachine(ctx, a.Machine); err != nil {
			return nil, err
		}
	}
	if folder != "" && folder != "." || folder == "." && a.Machine == "" {
		// (a path with no machine: the changes in the caller's own sandbox, which the API finds for a key that works in sandboxes)
		ask.Folder = folder
	}
	for _, s := range a.Stack {
		x := api.CIStacked{Pull: s.Pull}
		if s.Head != "" {
			x.Head = api.Ptr(s.Head)
		}
		ask.Stack = append(ask.Stack, x)
	}
	return answered(ctx, false, func(ctx context.Context) error {
		_, err := c.CreateCIRun(ctx, ask)
		return err
	})
}

// run_ci given a full path: a folder of the computer wm-mcp runs on, which the hosted server never reaches. Its change is read
// here (api.CIChangeOf) and sent whole, and run as a change read in a machine is: on the commit it grew from, with no secret.
func runCIHere(ctx context.Context, c *api.Client, repo, folder string, onlyReached bool) (any, error) {
	x, err := findCIRepoOf(ctx, c, repo)
	if err != nil {
		return nil, err
	}
	dir, err := ownFolder(folder)
	if err != nil {
		return nil, err
	}
	change, err := api.CIChangeOf(ctx, dir, *x)
	if err != nil {
		return nil, err
	}
	ask := api.CIRunCreate{CIRepo: x.ID, OnlyReached: onlyReached, Change: change}
	return answered(ctx, false, func(ctx context.Context) error {
		_, err := c.CreateCIRun(ctx, ask)
		return err
	})
}

// Whether run_ci's path is a full one of this computer's - /..., ~/..., C:\... - and not a folder of a machine as the API says
// one (home/... or work/..., or "." for the checkout found by itself). The hosted server refuses such a path, naming wm-mcp.
func fullPath(p string) bool {
	switch {
	case strings.HasPrefix(p, "/"), strings.HasPrefix(p, `\`), p == "~", strings.HasPrefix(p, "~/"), strings.HasPrefix(p, `~\`):
		return true
	}
	return len(p) >= 3 && (p[0] >= 'A' && p[0] <= 'Z' || p[0] >= 'a' && p[0] <= 'z') && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

// A full path of this computer's as its system names it: ~ said as its home.
func ownFolder(p string) (string, error) {
	if p != "~" && !strings.HasPrefix(p, "~/") && !strings.HasPrefix(p, `~\`) {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", inputf("this computer names no home folder: give the full path")
	}
	return filepath.Join(home, p[1:]), nil
}

type watchCIArgs struct {
	Run        string   `json:"run"`
	Repo       string   `json:"repo"`
	ReadyAfter string   `json:"ready_after"`
	Steps      bool     `json:"steps"`
	TimeoutS   *float64 `json:"timeout_s"`
	Until      string   `json:"until"`
}

func (a *watchCIArgs) check() error {
	switch {
	case a.Run != "" && a.Repo != "":
		return inputf("say a run or a repository, not both")
	case a.Repo != "":
		if err := needCIRepo(a.Repo); err != nil {
			return err
		}
		if a.Until != "" || a.Steps {
			return inputf("until and steps are a run's: a repository is waited for until its worker is ready")
		}
		if a.ReadyAfter != "" {
			if _, err := time.Parse(time.RFC3339Nano, a.ReadyAfter); err != nil {
				return inputf("ready_after is a time, as its worker's ready_at says one")
			}
		}
	case a.Run == "":
		return inputf("say which run: its id (cir_...) - or a repository, to wait until its worker is ready")
	default:
		if err := needCIRun(a.Run); err != nil {
			return err
		}
		if a.ReadyAfter != "" {
			return inputf("ready_after is a repository's: a run is waited for until it ends")
		}
	}
	if a.TimeoutS != nil && (*a.TimeoutS < 0 || *a.TimeoutS > 110) {
		return inputf("timeout_s is between 0 and 110")
	}
	if a.Until != "" && a.Until != "end" && a.Until != "failure" {
		return inputf(`until is "end" or "failure"`)
	}
	return nil
}

func watchCI(ctx context.Context, c *api.Client, a *watchCIArgs) (any, error) {
	wait := 100.0
	if a.TimeoutS != nil {
		wait = *a.TimeoutS
	}
	if a.Repo != "" {
		return watchCIRepo(ctx, c, a, wait)
	}
	until := time.Now().Add(time.Duration(wait * float64(time.Second)))
	var raw json.RawMessage
	var seen, run *api.CIRun
	for {
		left := math.Round(max(time.Until(until).Seconds(), 0))
		r, err := c.WaitCIRun(api.KeepAnswer(ctx, &raw), a.Run, seen, time.Duration(left)*time.Second)
		if err != nil {
			return nil, err
		}
		// (a failure is said on its run the moment its step fails, its words with it, while its other steps still run - or, a Go
		// test, early, as it fails while its own step still runs: a failure that ends no step, so the wait is told how many
		// failures were seen, and until "failure" waits on past it for a step's own: api.CIRun.StepFailed)
		if run = r; !run.Going() || time.Now().After(until) || a.Until == "failure" && run.StepFailed() {
			break
		}
		seen = run
	}
	out, err := plain(raw, false)
	if err != nil {
		return nil, err
	}
	// (a workflow's run's legs, read with it as the API says it whole, as the hosted server adds them: ciLegsOf - and each of its
	// steps with its state and time, where they are asked for, once it has ended)
	ended := !run.Going() && run.State != "waiting"
	if (run.Workflow != nil || a.Steps && ended) && len(out) > 2 && out[len(out)-1] == '}' {
		if whole, err := c.CIRun(ctx, a.Run); err == nil {
			if run.Workflow != nil {
				out = json.RawMessage(string(out[:len(out)-1]) + `,"legs":` + compact(ciLegsOf(whole.Jobs)) + `}`)
			}
			if a.Steps && ended && whole.StepList != nil {
				out = json.RawMessage(string(out[:len(out)-1]) + `,"step_list":` + compact(whole.StepList) + `}`)
			}
		}
	}
	// (that its repository's runs can't start, said first, where its alerts say to tell it)
	if repo, err := c.CIRepo(ctx, run.CIRepo); err == nil && len(out) > 2 && out[0] == '{' {
		if al := ciAlarmOf(*repo); al != nil {
			return json.RawMessage(`{"alarm":` + compact(al) + `,` + string(out[1:])), nil
		}
	}
	return out, nil
}

// watch_ci of a repository: its worker waited for until it is ready - made ready after ready_after, where said: refresh_ci's answer
// says it - or failed, at most `wait` seconds, and the repository answered as it is then, its worker saying how far it has got
// where it is still made ready: its alarm first, where its runs can't start - as the hosted server answers it.
func watchCIRepo(ctx context.Context, c *api.Client, a *watchCIArgs, wait float64) (any, error) {
	id, err := findCIRepo(ctx, c, strings.TrimSpace(a.Repo))
	if err != nil {
		return nil, err
	}
	var after time.Time
	if a.ReadyAfter != "" {
		if after, err = time.Parse(time.RFC3339Nano, a.ReadyAfter); err != nil {
			return nil, inputf("ready_after is a time, as its worker's ready_at says one")
		}
	}
	var raw json.RawMessage
	repo, err := c.WaitCIRepo(api.KeepAnswer(ctx, &raw), id, after, time.Duration(math.Round(wait))*time.Second)
	if err != nil {
		return nil, err
	}
	out, err := plain(raw, false)
	if err != nil {
		return nil, err
	}
	if al := ciAlarmOf(*repo); al != nil && len(out) > 2 && out[0] == '{' {
		return json.RawMessage(`{"alarm":` + compact(al) + `,` + string(out[1:])), nil
	}
	return out, nil
}

type openCIArgs struct {
	Run         string `json:"run"`
	KeepMinutes *int   `json:"keep_minutes"`
}

func (a *openCIArgs) check() error { return needCIRun(a.Run) }

// Where the repository is in a run's copy, and how an agent runs a failing step again there: its words as the hosted server says
// them.
const (
	ciCopyRepository = "home/ci/repo"
	ciCopyNext       = `run_command in that copy (machine, its id) with shell "cd $HOME/ci/repo && <a failing step's command>" runs that step again; read_file reads its files, under repository_folder`
)

func openCIMachine(ctx context.Context, c *api.Client, a *openCIArgs) (any, error) {
	run, err := c.CIRun(ctx, a.Run)
	if err != nil {
		return nil, err
	}
	// (its repository may keep its failed runs from agents - agents_rerun - which each use of its copy meets too)
	if repo, err := c.CIRepo(ctx, run.CIRepo); err == nil && repo.ID != "" && repo.AgentsRerun != nil && !*repo.AgentsRerun {
		return nil, &api.Error{Code: api.CodeForbidden, Detail: ciAgentsWords(repo.Repo)}
	}
	if a.KeepMinutes != nil {
		if run, err = c.KeepCIRun(ctx, a.Run, *a.KeepMinutes); err != nil {
			return nil, err
		}
	}
	if run.Machine == nil {
		return nil, &api.Error{Code: api.CodeNotFound, Detail: "this run keeps no copy: only a failed run's is kept, for 30 minutes after it ends"}
	}
	return map[string]any{"machine": *run.Machine, "kept_until": run.KeptUntil, "repository_folder": ciCopyRepository,
		"failures": run.Failures, "commit": run.Commit, "next": ciCopyNext}, nil
}

// Why an agent is refused a repository's failed run, naming the repository and the setting, as the API says it.
func ciAgentsWords(repo string) string {
	return fmt.Sprintf("%s's setting agents_rerun is off: agents may not re-run its runs or open the failed ones - a person may, or may turn it on", repo)
}

type rerunCIArgs struct {
	Run    string `json:"run"`
	Job    string `json:"job"`
	Failed bool   `json:"failed"`
}

func (a *rerunCIArgs) check() error {
	if err := needCIRun(a.Run); err != nil {
		return err
	}
	if a.Failed && strings.TrimSpace(a.Job) != "" {
		return inputf("give job or failed, not both")
	}
	return nil
}

// A failing job is run again alone, its fix tried, with every other job of the run kept as it ended there: a workflow's run as
// its next attempt - whole, or a leg, or its failed legs, with the legs that need them.
func rerunCI(ctx context.Context, c *api.Client, a *rerunCIArgs) (any, error) {
	job := ""
	if strings.TrimSpace(a.Job) != "" {
		job = a.Job
	}
	return answered(ctx, false, func(ctx context.Context) error {
		_, err := c.RerunCIRun(ctx, a.Run, job, a.Failed)
		return err
	})
}

type startCIArgs struct {
	Run string `json:"run"`
}

func (a *startCIArgs) check() error { return needCIRun(a.Run) }

// A run waiting for a person - a first-time contributor's pull request from a fork - started, sealed.
func startCI(ctx context.Context, c *api.Client, a *startCIArgs) (any, error) {
	return answered(ctx, false, func(ctx context.Context) error {
		_, err := c.StartCIRun(ctx, a.Run)
		return err
	})
}

// Who is told when a run fails, is fixed, is slow or runs can't start, and how: each left out stays as it is.
type ciAlertsArgs struct {
	CantStart *bool   `json:"cant_start"`
	Failed    *bool   `json:"failed"`
	Fixed     *bool   `json:"fixed"`
	Slow      *bool   `json:"slow"`
	Email     *bool   `json:"email"`
	Slack     *string `json:"slack"`
	SlackOn   *bool   `json:"slack_on"`
	Folded    *bool   `json:"folded"`
}

func (a ciAlertsArgs) any() bool {
	return a.CantStart != nil || a.Failed != nil || a.Fixed != nil || a.Slow != nil || a.Email != nil || a.Slack != nil || a.SlackOn != nil ||
		a.Folded != nil
}

// What set_ci changes of a repository's settings: each left out stays as it is.
type setCIArgs struct {
	Repo        string        `json:"repo"`
	Timeout     *string       `json:"timeout"`
	Keep        *string       `json:"keep"`
	NewBadge    *bool         `json:"new_badge"`
	Paused      *bool         `json:"paused"`
	SkipMarked  *bool         `json:"skip_marked"`
	CPUs        *int          `json:"cpus"`
	Webhook     *string       `json:"webhook"`
	WebhookOn   *bool         `json:"webhook_on"`
	Alerts      *ciAlertsArgs `json:"alerts"`
	CancelOlder *bool         `json:"cancel_older"`
	// how a pull request from a fork runs, and whether a first-time contributor's waits for a person
	Forks       *string `json:"forks"`
	FirstTimers *string `json:"first_timers"`
	// whether its runs are given tokens for their cloud sign-in: an agent's call turns it off, never on
	OIDC *bool `json:"oidc"`
	// Wheelflow's own merge queue: on or off, its branches, how many it tests at once, how it merges, and whether a failed test is
	// not run once more
	Queue         *string   `json:"queue"`
	QueueBranches *[]string `json:"queue_branches"`
	QueueDepth    *int      `json:"queue_depth"`
	QueueMethod   *string   `json:"queue_method"`
	QueueRetryOff *bool     `json:"queue_retry_off"`
	// Wheelflow's clash fixer: off or on for queued pull requests, how far a fix may change, whether it fixes failing checks with
	// nobody asking, its model and its caps
	FixClashes  *string  `json:"fix_clashes"`
	FixScope    *string  `json:"fix_scope"`
	FixFailures *string  `json:"fix_failures"`
	FixModel    *string  `json:"fix_model"`
	FixCapUSD   *float64 `json:"fix_cap_usd"`
	FixMonthUSD *float64 `json:"fix_month_usd"`
	// whether a push that broke the branch its worker follows is reverted in a pull request, with nobody asking
	RevertBreaks *string `json:"revert_breaks"`
}

func (a *setCIArgs) check() error {
	if err := needCIRepo(a.Repo); err != nil {
		return err
	}
	if a.Timeout == nil && a.Keep == nil && (a.NewBadge == nil || !*a.NewBadge) && a.Paused == nil && a.SkipMarked == nil && a.CPUs == nil &&
		a.Webhook == nil && a.WebhookOn == nil && (a.Alerts == nil || !a.Alerts.any()) && a.CancelOlder == nil && a.Forks == nil &&
		a.FirstTimers == nil && a.OIDC == nil && a.Queue == nil && a.QueueBranches == nil && a.QueueDepth == nil && a.QueueMethod == nil &&
		a.QueueRetryOff == nil && a.FixClashes == nil && a.FixScope == nil && a.FixFailures == nil && a.FixModel == nil && a.FixCapUSD == nil &&
		a.FixMonthUSD == nil && a.RevertBreaks == nil {
		return inputf("say a setting to change: timeout, keep, new_badge, paused, skip_marked, cancel_older, cpus, webhook, webhook_on, alerts, forks, first_timers, oidc, queue, queue_branches, queue_depth, queue_method, queue_retry_off, fix_clashes, fix_scope, fix_failures, fix_model, fix_cap_usd, fix_month_usd or revert_breaks")
	}
	return nil
}

// A repository's settings changed as the console's switches change them, by PATCH /v1/ci/repos/{id}.
func setCI(ctx context.Context, c *api.Client, a *setCIArgs) (any, error) {
	id, err := findCIRepo(ctx, c, strings.TrimSpace(a.Repo))
	if err != nil {
		return nil, err
	}
	ask := map[string]any{}
	for name, v := range map[string]*string{"timeout": a.Timeout, "keep": a.Keep, "forks": a.Forks, "first_timers": a.FirstTimers, "webhook": a.Webhook,
		"queue": a.Queue, "queue_method": a.QueueMethod, "fix_clashes": a.FixClashes, "fix_scope": a.FixScope, "fix_failures": a.FixFailures,
		"fix_model": a.FixModel, "revert_breaks": a.RevertBreaks} {
		if v != nil {
			ask[name] = *v
		}
	}
	for name, v := range map[string]*bool{"paused": a.Paused, "skip_marked": a.SkipMarked, "cancel_older": a.CancelOlder, "oidc": a.OIDC, "webhook_on": a.WebhookOn,
		"queue_retry_off": a.QueueRetryOff} {
		if v != nil {
			ask[name] = *v
		}
	}
	for name, v := range map[string]*float64{"fix_cap_usd": a.FixCapUSD, "fix_month_usd": a.FixMonthUSD} {
		if v != nil {
			ask[name] = *v
		}
	}
	if a.NewBadge != nil && *a.NewBadge {
		ask["new_badge"] = true
	}
	if a.CPUs != nil {
		ask["cpus"] = *a.CPUs
	}
	if a.QueueDepth != nil {
		ask["queue_depth"] = *a.QueueDepth
	}
	if a.QueueBranches != nil {
		ask["queue_branches"] = *a.QueueBranches
	}
	if a.Alerts != nil && a.Alerts.any() {
		// (each switch said, the rest left out: as they are)
		alerts := map[string]any{}
		for name, v := range map[string]*bool{"cant_start": a.Alerts.CantStart, "failed": a.Alerts.Failed, "fixed": a.Alerts.Fixed,
			"slow": a.Alerts.Slow, "email": a.Alerts.Email, "slack_on": a.Alerts.SlackOn, "folded": a.Alerts.Folded} {
			if v != nil {
				alerts[name] = *v
			}
		}
		if a.Alerts.Slack != nil {
			alerts["slack"] = *a.Alerts.Slack
		}
		ask["alerts"] = alerts
	}
	return answered(ctx, false, func(ctx context.Context) error {
		_, err := c.SetCIRepoSettings(ctx, id, ask)
		return err
	})
}

// What list_ci_queue reads: a branch's line, or one pull request's entry.
type listCIQueueArgs struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	Pull   int    `json:"pull"`
}

func (a *listCIQueueArgs) check() error {
	if err := needCIRepo(a.Repo); err != nil {
		return err
	}
	if a.Pull < 0 {
		return inputf("pull is a pull request's number, such as 12")
	}
	if a.Pull > 0 && strings.TrimSpace(a.Branch) != "" {
		return inputf("say branch or pull, not both: a pull request's entry says its branch")
	}
	return nil
}

// A branch's line in Wheelflow's own merge queue, by GET /v1/ci/repos/{id}/queue - or a pull request's entry, by GET
// .../queue/{pull} - as the hosted server reads them.
func listCIQueue(ctx context.Context, c *api.Client, a *listCIQueueArgs) (any, error) {
	id, err := findCIRepo(ctx, c, strings.TrimSpace(a.Repo))
	if err != nil {
		return nil, err
	}
	return answered(ctx, false, func(ctx context.Context) error {
		if a.Pull > 0 {
			_, err := c.CIQueueEntry(ctx, id, a.Pull)
			return err
		}
		_, err := c.CIQueue(ctx, id, strings.TrimSpace(a.Branch))
		return err
	})
}

// What list_ci_days reads: a repository's runs by day, the last days of them.
type listCIDaysArgs struct {
	Repo string `json:"repo"`
	Days int    `json:"days"`
}

func (a *listCIDaysArgs) check() error {
	if err := needCIRepo(a.Repo); err != nil {
		return err
	}
	if a.Days < 0 || a.Days > 31 {
		return inputf("days is between 1 and 31")
	}
	return nil
}

// A repository's runs by day, by GET /v1/ci/repos/{id}/days, as the hosted server reads them.
func listCIDays(ctx context.Context, c *api.Client, a *listCIDaysArgs) (any, error) {
	id, err := findCIRepo(ctx, c, strings.TrimSpace(a.Repo))
	if err != nil {
		return nil, err
	}
	return answered(ctx, false, func(ctx context.Context) error {
		_, err := c.CIDays(ctx, id, a.Days)
		return err
	})
}

// What list_ci_runners reads: a repository's runners of its person's own, and the computers linked with each.
type listCIRunnersArgs struct {
	Repo string `json:"repo"`
}

func (a *listCIRunnersArgs) check() error { return needCIRepo(a.Repo) }

// A repository's runners, by GET /v1/ci/repos/{id}/runners, as the hosted server reads them. The API says no runner's token there:
// a token is in the answer that made its runner alone, which a person asks for, never an agent.
func listCIRunners(ctx context.Context, c *api.Client, a *listCIRunnersArgs) (any, error) {
	id, err := findCIRepo(ctx, c, strings.TrimSpace(a.Repo))
	if err != nil {
		return nil, err
	}
	return answered(ctx, true, func(ctx context.Context) error {
		_, err := c.CIRunners(ctx, id)
		return err
	})
}

// What add_to_ci_queue, remove_from_ci_queue and fix_ci_clash are given: a repository's pull request - put first, where jump says.
type ciPullArgs struct {
	Repo string `json:"repo"`
	Pull int    `json:"pull"`
}

func (a *ciPullArgs) check() error {
	if err := needCIRepo(a.Repo); err != nil {
		return err
	}
	if a.Pull < 1 {
		return inputf("say which pull request: its number, such as 12")
	}
	return nil
}

type addToCIQueueArgs struct {
	ciPullArgs
	Jump bool `json:"jump"`
}

// A pull request added to its branch's line by POST /v1/ci/repos/{id}/queue - first, where jump says, as a person may: the answer
// says how many tests started again for it.
func addToCIQueue(ctx context.Context, c *api.Client, a *addToCIQueueArgs) (any, error) {
	id, err := findCIRepo(ctx, c, strings.TrimSpace(a.Repo))
	if err != nil {
		return nil, err
	}
	return answered(ctx, false, func(ctx context.Context) error {
		_, err := c.AddToCIQueue(ctx, id, a.Pull, a.Jump)
		return err
	})
}

// A pull request taken out of its line by DELETE /v1/ci/repos/{id}/queue/{pull}: undone by adding it again within 10 minutes.
func removeFromCIQueue(ctx context.Context, c *api.Client, a *ciPullArgs) (any, error) {
	id, err := findCIRepo(ctx, c, strings.TrimSpace(a.Repo))
	if err != nil {
		return nil, err
	}
	return answered(ctx, false, func(ctx context.Context) error {
		_, err := c.RemoveFromCIQueue(ctx, id, a.Pull)
		return err
	})
}

// A pull request's clashes with its branch fixed, by POST /v1/ci/fixes: the fix answered at once, working, or failed where it
// could not begin.
func fixCIClash(ctx context.Context, c *api.Client, a *ciPullArgs) (any, error) {
	id, err := findCIRepo(ctx, c, strings.TrimSpace(a.Repo))
	if err != nil {
		return nil, err
	}
	return answered(ctx, false, func(ctx context.Context) error {
		_, err := c.CreateCIFix(ctx, id, a.Pull)
		return err
	})
}

// What list_ci_fixes reads: fixes as asked - of a repository, of its pull request, in a state - or one fix, with its log where log
// says.
type listCIFixesArgs struct {
	Repo  string `json:"repo"`
	Pull  int    `json:"pull"`
	State string `json:"state"`
	Fix   string `json:"fix"`
	Log   bool   `json:"log"`
	Limit int    `json:"limit"`
}

func (a *listCIFixesArgs) check() error {
	fix := strings.TrimSpace(a.Fix)
	switch {
	case a.Pull < 0 || a.Limit < 0:
		return inputf("pull and limit are numbers from 1")
	case fix != "" && (strings.TrimSpace(a.Repo) != "" || a.Pull > 0 || a.State != "" || a.Limit > 0):
		return inputf("say fix alone, or repo, pull, state and limit: a fix's id names it")
	case fix == "" && a.Log:
		return inputf("log goes with fix: one fix's steps")
	case a.Pull > 0 && strings.TrimSpace(a.Repo) == "":
		return inputf("pull goes with repo: a pull request's number is its repository's")
	}
	return nil
}

// Fixes by GET /v1/ci/fixes - or one by GET /v1/ci/fixes/{id}, with its steps by GET .../log as its log, after the fix's own
// fields - as the hosted server reads them.
func listCIFixes(ctx context.Context, c *api.Client, a *listCIFixesArgs) (any, error) {
	if fix := strings.TrimSpace(a.Fix); fix != "" {
		out, err := answered(ctx, false, func(ctx context.Context) error {
			_, err := c.CIFix(ctx, fix)
			return err
		})
		if err != nil || !a.Log {
			return out, err
		}
		steps, err := answered(ctx, false, func(ctx context.Context) error {
			_, err := c.CIFixLog(ctx, fix)
			return err
		})
		if err != nil {
			return nil, err
		}
		one, _ := out.(json.RawMessage)
		log, _ := steps.(json.RawMessage)
		if len(one) > 2 && one[0] == '{' && one[len(one)-1] == '}' {
			return json.RawMessage(string(one[:len(one)-1]) + `,"log":` + string(log) + `}`), nil
		}
		return out, nil
	}
	q := api.CIFixQuery{Pull: a.Pull, State: a.State, Limit: a.Limit}
	if repo := strings.TrimSpace(a.Repo); repo != "" {
		id, err := findCIRepo(ctx, c, repo)
		if err != nil {
			return nil, err
		}
		q.Repo = id
	}
	return answered(ctx, true, func(ctx context.Context) error {
		_, err := c.CIFixes(ctx, q)
		return err
	})
}

// What undo_ci_fix is given: the fix.
type undoCIFixArgs struct {
	Fix string `json:"fix"`
}

func (a *undoCIFixArgs) check() error {
	if strings.TrimSpace(a.Fix) == "" {
		return inputf("say which fix: its id (cfx_...), as fix_ci_clash and list_ci_fixes say it")
	}
	return nil
}

// A fix's push undone within its day, by POST /v1/ci/fixes/{id}/undo.
func undoCIFix(ctx context.Context, c *api.Client, a *undoCIFixArgs) (any, error) {
	return answered(ctx, false, func(ctx context.Context) error {
		_, err := c.UndoCIFix(ctx, strings.TrimSpace(a.Fix))
		return err
	})
}

type listCITestsArgs struct {
	Run   string `json:"run"`
	State string `json:"state"`
	Q     string `json:"q"`
	Limit int    `json:"limit"`
	After string `json:"after"`
}

func (a *listCITestsArgs) check() error {
	if err := needCIRun(a.Run); err != nil {
		return err
	}
	switch a.State {
	case "", "passed", "failed", "skipped", "flaky":
	default:
		return inputf("state is passed, failed, skipped or flaky")
	}
	if a.Limit != 0 && (a.Limit < 1 || a.Limit > 200) {
		return inputf("limit is between 1 and 200")
	}
	return nil
}

// A run's tests, a page of them: an agent reads what failed first, and finds the rest by state and by a part of their names.
func listCITests(ctx context.Context, c *api.Client, a *listCITestsArgs) (any, error) {
	return answered(ctx, true, func(ctx context.Context) error {
		_, err := c.CIRunTests(ctx, a.Run, a.State, strings.TrimSpace(a.Q), a.Limit, a.After)
		return err
	})
}

type listCIFilesArgs struct {
	Run   string `json:"run"`
	Limit int    `json:"limit"`
	After string `json:"after"`
}

func (a *listCIFilesArgs) check() error {
	if err := needCIRun(a.Run); err != nil {
		return err
	}
	if a.Limit != 0 && (a.Limit < 1 || a.Limit > 200) {
		return inputf("limit is between 1 and 200")
	}
	return nil
}

// The files a run saved, a page of them: an agent finds what a run built, and reads it with read_ci_file.
func listCIFiles(ctx context.Context, c *api.Client, a *listCIFilesArgs) (any, error) {
	return answered(ctx, true, func(ctx context.Context) error {
		_, err := c.CIRunFiles(ctx, a.Run, a.Limit, a.After)
		return err
	})
}

type readCIFileArgs struct {
	Run      string `json:"run"`
	Path     string `json:"path"`
	MaxBytes *int   `json:"max_bytes"`
}

func (a *readCIFileArgs) check() error {
	if err := needCIRun(a.Run); err != nil {
		return err
	}
	if !ciFileNameOK(a.Path) {
		return inputf("path is a file's name as list_ci_files says it, such as dist/app.js")
	}
	if a.MaxBytes != nil && (*a.MaxBytes < 1 || *a.MaxBytes > 8<<20) {
		return inputf("max_bytes is between 1 and 8388608")
	}
	return nil
}

// Whether a name is one a run keeps, as the API says it: a path in the repository, of UTF-8 and no control character, 500 bytes
// at most, with no empty part, no "." nor "..", and so no "/" at either end.
func ciFileNameOK(name string) bool {
	if name == "" || len(name) > 500 || !utf8.ValidString(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// A file a run saved, read as read_file reads a machine's: at most max_bytes of it and one more, and the rest left unread; as
// text, or as base64 where its bytes are no text a reader wants - those JSON writes long, such as zeros, among them.
func readCIFile(ctx context.Context, c *api.Client, a *readCIFileArgs) (any, error) {
	limit := 1 << 20
	if a.MaxBytes != nil {
		limit = *a.MaxBytes
	}
	f, err := c.CIRunFile(ctx, a.Run, a.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, fmt.Errorf("the file could not be read whole: %w", err)
	}
	out := fileResult{Path: a.Path, Encoding: "text"}
	if out.Truncated = len(b) > limit; out.Truncated {
		b = b[:limit]
	}
	if f.Size >= 0 {
		out.Size = api.Ptr(f.Size)
	}
	text := b
	if out.Truncated {
		text = wholeRunes(b)
	}
	if utf8.Valid(text) && jsonLen(text) <= 2*len(text) {
		out.Content = string(text)
	} else {
		out.Encoding, out.Content = "base64", base64.StdEncoding.EncodeToString(b)
	}
	return out, nil
}

// How many bytes b comes to written as JSON: near enough, for it counts each byte of a character that JSON writes as it is.
func jsonLen(b []byte) int {
	n := len(b)
	for _, c := range b {
		switch {
		case c == '"', c == '\\', c == '\n', c == '\r', c == '\t':
			n++
		case c < ' ':
			n += 5
		}
	}
	return n
}

// --- CD --------------------------------------------------------------------------------------------------------------------

// The id of an environment of a repository named by its name or its id.
func findCDEnvironment(ctx context.Context, c *api.Client, repo, name string) (string, error) {
	if api.IsCDEnvironmentID(name) {
		return name, nil
	}
	id, err := findCIRepo(ctx, c, repo)
	if err != nil {
		return "", err
	}
	envs, err := c.CDEnvironments(ctx, id)
	if err != nil {
		return "", err
	}
	for _, e := range envs {
		if strings.EqualFold(e.Name, strings.TrimSpace(name)) {
			return e.ID, nil
		}
	}
	return "", &api.Error{Code: api.CodeNotFound, Detail: "the repository has no environment " + name + ": list_cd_environments lists them"}
}

type listCDEnvironmentsArgs struct {
	Repo string `json:"repo"`
}

func listCDEnvironments(ctx context.Context, c *api.Client, a *listCDEnvironmentsArgs) (any, error) {
	id := ""
	if a.Repo != "" {
		var err error
		if id, err = findCIRepo(ctx, c, a.Repo); err != nil {
			return nil, err
		}
	}
	envs, err := answered(ctx, true, func(ctx context.Context) error {
		_, err := c.CDEnvironments(ctx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"environments": envs}, nil
}

type getPreviewArgs struct {
	Repo        string `json:"repo"`
	PullRequest int    `json:"pull_request"`
}

func (a *getPreviewArgs) check() error {
	if strings.TrimSpace(a.Repo) == "" || a.PullRequest < 1 {
		return inputf("say which repository and which pull request's number")
	}
	return nil
}

func getPreview(ctx context.Context, c *api.Client, a *getPreviewArgs) (any, error) {
	id, err := findCIRepo(ctx, c, a.Repo)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if _, err := c.CDPreviews(api.KeepAnswer(ctx, &raw), id, a.PullRequest); err != nil {
		return nil, err
	}
	var list struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	if len(list.Data) == 0 {
		return nil, &api.Error{Code: api.CodeNotFound, Detail: "that pull request has no preview: one is made as it is opened or pushed to"}
	}
	return plain(list.Data[0], false)
}

type promoteArgs struct {
	Repo        string `json:"repo"`
	Environment string `json:"environment"`
	Commit      string `json:"commit"`
	Branch      string `json:"branch"`
	Preview     string `json:"preview"`
	From        string `json:"from"`
	Why         string `json:"why"`
}

func (a *promoteArgs) check() error {
	if strings.TrimSpace(a.Repo) == "" || strings.TrimSpace(a.Environment) == "" {
		return inputf("say which repository and which environment")
	}
	return nil
}

// A promotion asked for, or with ask a person's approval asked for: an agent's waits for a person either way.
func promoteAsked(ctx context.Context, c *api.Client, a *promoteArgs, ask bool) (any, error) {
	env, err := findCDEnvironment(ctx, c, a.Repo, a.Environment)
	if err != nil {
		return nil, err
	}
	return answered(ctx, false, func(ctx context.Context) error {
		_, err := c.PromoteCD(ctx, env, api.CDPromote{Commit: a.Commit, Branch: a.Branch, Preview: a.Preview, From: a.From, Why: a.Why, Ask: ask})
		return err
	})
}

func promote(ctx context.Context, c *api.Client, a *promoteArgs) (any, error) {
	return promoteAsked(ctx, c, a, false)
}

type requestApprovalArgs struct {
	promoteArgs
}

func (a *requestApprovalArgs) check() error {
	if err := a.promoteArgs.check(); err != nil {
		return err
	}
	if strings.TrimSpace(a.Why) == "" {
		return inputf("say why, for the person who answers")
	}
	return nil
}

func requestApproval(ctx context.Context, c *api.Client, a *requestApprovalArgs) (any, error) {
	return promoteAsked(ctx, c, &a.promoteArgs, true)
}

type rollbackCDArgs struct {
	Repo        string `json:"repo"`
	Environment string `json:"environment"`
	Release     string `json:"release"`
}

func (a *rollbackCDArgs) check() error {
	if strings.TrimSpace(a.Repo) == "" || strings.TrimSpace(a.Environment) == "" {
		return inputf("say which repository and which environment")
	}
	if a.Release != "" && !api.IsCDReleaseID(a.Release) {
		return inputf("release is a release's id (cdr_...)")
	}
	return nil
}

func rollbackCD(ctx context.Context, c *api.Client, a *rollbackCDArgs) (any, error) {
	env, err := findCDEnvironment(ctx, c, a.Repo, a.Environment)
	if err != nil {
		return nil, err
	}
	return answered(ctx, false, func(ctx context.Context) error {
		_, err := c.RollbackCD(ctx, env, a.Release)
		return err
	})
}
