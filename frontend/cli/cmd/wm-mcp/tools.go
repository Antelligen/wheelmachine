package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"wheelmachine/frontend/cli/api"
)

// tool is a tool as tools/list shows it, and what calling it does.
type tool struct {
	Name        string          `json:"name"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Annotations annotations     `json:"annotations"`

	run func(ctx context.Context, client func() (*api.Client, error), args json.RawMessage) (any, error)
}

// annotations say how a tool behaves, as hints for the client.
type annotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    bool   `json:"readOnlyHint"`
	DestructiveHint bool   `json:"destructiveHint"`
	IdempotentHint  bool   `json:"idempotentHint"`
	OpenWorldHint   bool   `json:"openWorldHint"`
}

var (
	reads        = annotations{ReadOnlyHint: true, IdempotentHint: true}
	makes        = annotations{}                                            // adds something new each call
	changes      = annotations{IdempotentHint: true}                        // to a state; again is the same
	destroys     = annotations{DestructiveHint: true, IdempotentHint: true} // takes something away
	runsAnything = annotations{DestructiveHint: true, OpenWorldHint: true}  // a command can do anything, reach anywhere
	makesOutside = annotations{OpenWorldHint: true}                         // adds something new each call, on another service
)

// checker is arguments that check themselves before anything is called.
type checker interface{ check() error }

// define makes a tool whose arguments decode into an A, are checked, and are then given to do with the client.
func define[A any](name, title, description string, schema json.RawMessage, ann annotations,
	do func(ctx context.Context, c *api.Client, a *A) (any, error)) tool {
	ann.Title = title
	return tool{Name: name, Title: title, Description: description, InputSchema: schema, Annotations: ann,
		run: func(ctx context.Context, client func() (*api.Client, error), raw json.RawMessage) (any, error) {
			var a A
			if err := decodeArgs(raw, &a); err != nil {
				return nil, err
			}
			if ch, ok := any(&a).(checker); ok {
				if err := ch.check(); err != nil {
					return nil, err
				}
			}
			var c *api.Client
			if _, open := any(&a).(needsNoKey); !open {
				var err error
				if c, err = client(); err != nil {
					return nil, err
				}
			}
			out, err := do(ctx, c, &a)
			// (a call of Deploy's that an agent's rules make wait for approval is answered, not failed: tools_deploy.go)
			if held, ok := heldAnswer(ctx, c, err); ok {
				return held, nil
			}
			return out, err
		}}
}

// needsNoKey is arguments of a tool that calls no API, and so works before anyone has signed in.
type needsNoKey interface{ needsNoKey() }

// object is a JSON Schema for arguments: these properties, these required, no others.
func object(required []string, props ...string) json.RawMessage {
	s := `{"type":"object","properties":{` + strings.Join(props, ",") + `}`
	if len(required) > 0 {
		s += `,"required":["` + strings.Join(required, `","`) + `"]`
	}
	return json.RawMessage(s + `,"additionalProperties":false}`)
}

const (
	pMachine = `"machine":{"type":"string","minLength":1,"description":"The machine's id (m_...) or its name."}`
	pName    = `"name":{"type":"string","maxLength":80,"description":"A name for people; ids are made by the API."}`
	pLabels  = `"labels":{"type":"object","maxProperties":32,"additionalProperties":{"type":"string","maxLength":200},"description":"Labels, from name to value."}`
	pWaitS   = `"wait_s":{"type":"number","minimum":0,"maximum":600,"default":60,"description":"How long to wait for it to run before answering with state starting, in seconds."}`
	pPath    = `"path":{"type":"string","maxLength":1024,"pattern":"^(home|work)/","description":"A path in the machine: home/... (its home) or work/... (where commands start)."}`
	pSecrets = `"secrets":{"type":"array","maxItems":200,"uniqueItems":true,"items":{"type":"string","pattern":"^[A-Z_][A-Z0-9_]{0,63}$"},"description":"Names of the account's secrets (list_secrets) that every command run in the machine gets as environment variables. Needs a key with the cloud:secrets:write scope, of the whole account."}`
	pApp     = `"app":{"type":"string","pattern":"^[a-z0-9-]{1,32}$","description":"The app's name, as list_apps gives it, such as desktop."}`
	pAccess  = `"access_s":{"type":"integer","minimum":60,"maximum":3600,"default":1800,"description":"How long the browser that opens the link may reach the app, in seconds."}`
	pScale   = `"scale":{"type":"number","minimum":0.125,"maximum":1,"default":0.5,"description":"How far the picture is drawn down: 1, or one over a whole number up to 8. The desktop is 2880 x 1800 pixels, so 0.5 gives 1440 x 900."}`
	pNetwork = `"network":{"type":"object","additionalProperties":false,"required":["internet"],"properties":{"internet":{"type":"string","enum":["open","closed","allowed"],"description":"open (the whole internet), closed (no internet in or out and no name lookups: a public port answers only as a private one), or allowed (only what allow lists). Whatever it is, your team's repositories and folders still work where given."},"allow":{"type":"array","maxItems":64,"items":{"type":"string","maxLength":253},"description":"For allowed only: domain names (exact, or a leading *. for every name under it) for HTTP and HTTPS, and IPv4/IPv6 ranges (CIDRs) for other ports."}},"description":"What it may reach on the internet."}`
	pRun     = `"run":{"type":"string","pattern":"^run_[0-9a-z]{26}$","description":"The run's id (run_...), as run_code answered it."}`
	pSandbox = `"sandbox":{"type":"string","minLength":1,"description":"The sandbox's id (m_...), as create_sandbox gave it, or its name."}`
)

// A sandbox's machine, or none: one made from the template.
const pMachineOrTemplate = `"machine":{"type":"string","minLength":1,"description":"The machine's id (m_...) or its name; left out, the template: a new machine with no machine first."}`

// A link's (download_link, upload_link): a file's path, or a folder's - home and work themselves among them - the folder's
// archive, and how long until it runs out.
const (
	pLinkPath = `"path":{"type":"string","maxLength":1024,"pattern":"^(home|work)(/|$)","description":"A path in the machine: home/... (its home) or work/... (where commands start); with archive, home or work itself too."}`
	pArchive  = `"archive":{"type":"string","enum":["tar","tar.gz"],"description":"A folder, as one archive of this form."}`
	pExpires  = `"expires_in_s":{"type":"integer","minimum":60,"maximum":3600,"default":900,"description":"How long until the link runs out, in seconds."}`
	// a job's (start_job, get_job, stop_job)
	pJob = `"job":{"type":"string","pattern":"^job_[0-9a-z]{26}$","description":"The job's id (job_...), as start_job answered it."}`
)

// tools is every tool, as tools.json holds them; offered is those tools/list gives - CI's among them while CI is open to the key
// this server runs with (server.askCI) - and a team's databases' before CI's where they are open to the key's account
// (server.go databasesOpenTo).
func tools() []tool {
	return slices.Concat(baseTools(), deployTools(), databaseTools(), ciTools())
}

// What wm-mcp never lists, whatever key it runs with (the owner, 2026-11-28): an agent creates, pauses and deletes a person's
// machines and never reaches inside them, and works in its own sandboxes. What starts, stops, forks, backs up, gives secrets to
// or sets the network of a machine of theirs is the console's, `wm`'s and the API's, with a key of their own.
var heldOut = map[string]bool{
	"start_machine": true, "stop_machine": true, "fork_machine": true, "backup_machine": true, "list_backups": true,
	"list_secrets": true, "give_secrets": true, "set_network": true,
}

func offered() []tool {
	all := baseTools()
	if deployListed {
		all = append(all, deployTools()...)
	}
	all = append(all, ciTools()...)
	out := all[:0:0]
	for _, t := range all {
		if !heldOut[t.Name] {
			out = append(out, t)
		}
	}
	return out
}

// Whether tools/list gives Deploy's tools. (A variable for the tests of what they do; never set elsewhere.)
var deployListed = api.DeployOpen

func baseTools() []tool {
	return []tool{
		define("search_docs", "Search the docs",
			"Look in Wheelmachine's docs rather than guess a flag, a route or a limit. Give query, a question or some words: it answers the "+
				"best few pages, each with its title, address and a short passage. Give page, one of those addresses, to read that page or "+
				"that part of it.",
			object(nil,
				`"query":{"type":"string","minLength":1,"maxLength":500,"description":"A question or some words, in English."}`,
				`"page":{"type":"string","minLength":1,"maxLength":300,"description":"An address from an answer, to read instead of searching."}`,
				`"limit":{"type":"integer","minimum":1,"maximum":10,"default":5,"description":"The most answers given."}`),
			reads, searchDocs),
		define("list_machines", "List machines",
			"List the account's machines, newest first, a page at a time; narrow by project, state or labels. Answers "+
				`{"object":"list","data":[machine...],"next":...}: give next as after for the page after it; next is null on the last page.`,
			object(nil,
				`"project":{"type":"string","description":"Only this project's machines: its id (prj_...) or its name."}`,
				`"state":{"type":"string","enum":["starting","running","paused","stopped","archived","recovering","failed"],"description":"Only machines in this state; failed lists the ones that never came up, each with its failure saying why."}`,
				`"labels":{"type":"object","additionalProperties":{"type":"string"},"description":"Only machines carrying every one of these labels."}`,
				`"limit":{"type":"integer","minimum":1,"maximum":200,"default":50,"description":"Machines on the page."}`,
				`"after":{"type":"string","description":"The next of the page before."}`),
			reads, listMachines),
		define("create_machine", "Make a machine",
			"Make a machine and answer with it once it runs, usually in about a second; every argument may be left "+
				"out. If that takes longer than wait_s, it is answered with "+
				"state starting: follow it with get_machine. One that never comes up says state failed, and failure says why. It is charged by "+
				"the second while it runs, and pauses by itself "+
				"once it is idle - nothing has reached it for idle_after_s and its programs have been quiet as long, so work "+
				"left running in the background keeps it going; with sleep_when_idle false it never pauses by itself.",
			object(nil, pName,
				`"project":{"type":"string","description":"Its project: an id (prj_...) or a name; the account's first when left out."}`,
				`"region":{"type":"string","description":"A region id from list_regions to run near."}`,
				`"size":{"type":"string","enum":["ultra-1x-2gb","ultra-2x-4gb","ultra-4x-8gb","ultra-8x-16gb","standard-8x-2gb","standard-8x-4gb"],"description":"Its size by its ID in list_sizes, at that size's price: Ultra CPU 1X to 8X with 2 GB for each, or Standard CPU 8X with 2 or 4 GB; in place of cpus."}`,
				`"cpus":{"type":"integer","enum":[1,2,4,8],"default":2,"description":"Its CPU size, Ultra: 1 for CPU 1X with 2 GB, 2 for CPU 2X with 4 GB, 4 for CPU 4X with 8 GB, 8 for CPU 8X with 16 GB. Or say size."}`,
				pLabels,
				`"sleep_when_idle":{"type":"boolean","default":true,"description":"False: it never pauses by itself, and runs (charged) until it is paused or stopped."}`,
				`"idle_after_s":{"type":"integer","minimum":1800,"maximum":86400,"default":1800,"description":"How long it must be idle before it pauses by itself: 1800 (30 minutes, the least) to 86400."}`,
				`"desktop":{"type":"boolean","default":false,"description":"Turn its desktop on behind the answer, so that a first take_screenshot finds it ready. It is off otherwise, and its first start can take up to a minute."}`,
				`"root":{"type":"boolean","default":false,"description":"Run its commands and terminals as root unless one asks for its user (run_command with root false). Its user has sudo either way."}`,
				pSecrets, pNetwork, pWaitS),
			makes, createMachine),
		define("get_machine", "Get a machine",
			"One machine as it is now: its state, size, location, labels and running time, and its disk as the machine sees "+
				"it (disk: used_bytes and size_bytes), with a warning when it is 85% full or more.",
			object([]string{"machine"}, pMachine), reads, getMachine),
		define("run_command", "Run a command",
			"Run a command in a machine and answer with its exit_code, stdout and stderr. Give command (the program and its "+
				"arguments, run without a shell) or shell (a line for sh -lc, with pipes and redirections), not both. A paused "+
				"machine is woken for it. A command may run 10 minutes: use start_job for anything longer than 10 "+
				"minutes. The answer carries disk (used_bytes and size_bytes, as the machine sees it), and a warning when it is 85% "+
				"full or more. A non-zero exit_code is the command's own answer, not an error. Long output is cut, and "+
				"truncated says so: write big output to a file and read the part you need.",
			object([]string{"machine"}, pMachine,
				`"command":{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":4096,"description":"The program and its arguments, such as [\"python3\", \"-c\", \"print(2+2)\"]."}`,
				`"shell":{"type":"string","minLength":1,"maxLength":131072,"description":"A line of shell, such as \"ls -la | wc -l\"."}`,
				`"cwd":{"type":"string","description":"Where it starts, an absolute path; the work folder when left out."}`,
				`"env":{"type":"object","maxProperties":256,"additionalProperties":{"type":"string"},"description":"Environment variables for it."}`,
				`"root":{"type":"boolean","description":"true runs it as root and false as the machine's user, inside the machine only; left out, it runs as the machine runs its commands: as root on a machine made with root, else as its user."}`,
				`"max_output_bytes":{"type":"integer","minimum":1024,"maximum":8388608,"default":65536,"description":"The most of each of stdout and stderr given back."}`),
			runsAnything, runCommand),
		define("read_file", "Read a file",
			"Read a file in a machine; a paused machine is woken for it. Text comes as it is (encoding text); any other bytes "+
				"come as base64 (encoding base64). At most max_bytes are given back, and truncated says when the file holds more. "+
				"Use download_link for a binary or large file.",
			object([]string{"machine", "path"}, pMachine, pPath,
				`"max_bytes":{"type":"integer","minimum":1,"maximum":8388608,"default":1048576,"description":"The most bytes given back."}`),
			reads, readFile),
		define("write_file", "Write a file",
			"Write text to a file in a machine, making the folders on the way; a file already there is replaced. A paused "+
				"machine is woken for it. Use upload_link for a binary or large file.",
			object([]string{"machine", "path", "content"}, pMachine, pPath,
				`"content":{"type":"string","description":"The file's text, whole."}`),
			destroys, writeFile),
		define("download_link", "Link to download a file",
			"A link that downloads a file of a machine - or, with archive, a folder as one archive - once, with no key, before "+
				"expires_in_s runs out. Run the answer's command on the computer the file is for: its bytes go straight there, never "+
				"through these words. A paused machine is woken when the link is used. read_file is for text you read.",
			object([]string{"machine", "path"}, pMachine, pLinkPath, pArchive, pExpires),
			annotations{ReadOnlyHint: true}, downloadLink),
		define("upload_link", "Link to upload a file",
			"A link that uploads one file into a machine at path, replacing one there - or, with archive, a tar or tar.gz "+
				"archive unpacked into the folder at path - once, with no key, before expires_in_s runs out: at most 5 GiB, its "+
				"length known as it starts. Run the answer's command where the file is, its name in place of FILE. write_file is for "+
				"text you write. A paused machine is woken when the link is used.",
			object([]string{"machine", "path"}, pMachine, pLinkPath, pArchive, pExpires),
			annotations{DestructiveHint: true}, uploadLink),
		define("start_job", "Start a job",
			"Start a long command in a machine and leave it running there: it has no time limit, and goes on when this call ends. "+
				"Give command (the program and its arguments, run without a shell) or shell (a line for sh -lc), not both. It "+
				"answers at once with the job: follow it with get_job, and end it with stop_job. What it writes, stdout "+
				"and stderr together, goes to its log in the machine.",
			object([]string{"machine"}, pMachine,
				`"command":{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":4096,"description":"The program and its arguments, such as [\"python3\", \"train.py\"]."}`,
				`"shell":{"type":"string","minLength":1,"maxLength":131072,"description":"A line of shell, such as \"make all > build.log\"."}`,
				`"cwd":{"type":"string","description":"Where it starts, an absolute path; the work folder when left out."}`,
				`"env":{"type":"object","maxProperties":256,"additionalProperties":{"type":"string"},"description":"Environment variables for it."}`),
			runsAnything, startJob),
		define("get_job", "Get a job",
			"How a job stands - running; exited, with its exit_code; stopped; or lost, when its machine stopped under it - and "+
				"its log from offset, as text: read on from next_offset. A negative offset counts from the log's end. Without "+
				"job, the machine's jobs, the newest first. Give wait_s to be answered when the job ends, with its exit_code and the "+
				"end of its log, rather than asking again and again; it answers with the job still running when wait_s runs out. "+
				"The answer carries disk, and a warning when the machine's disk is 85% full or more.",
			object([]string{"machine"}, pMachine, pJob,
				`"offset":{"type":"integer","default":0,"description":"Where in its log to read from, in bytes; below 0, from its end."}`,
				`"max_bytes":{"type":"integer","minimum":1,"maximum":1048576,"default":65536,"description":"The most of its log given back."}`,
				`"wait_s":{"type":"number","minimum":0,"maximum":600,"default":0,"description":"How long to wait for the job to end before answering, in seconds. It answers as soon as the job ends; with no offset, its log is then the last part of it."}`),
			reads, getJob),
		define("stop_job", "Stop a job",
			"Stop a job and everything it started: it is asked to end, and made to after 5 seconds. A job that has ended is "+
				"answered as it is.",
			object([]string{"machine", "job"}, pMachine, pJob),
			destroys, stopJob),
		define("pause_machine", "Pause a machine",
			"Pause a machine with its memory kept: nothing runs and no running time is charged. start_machine brings it back where it was.",
			object([]string{"machine"}, pMachine), changes, pauseMachine),
		define("start_machine", "Start a machine",
			"Run a paused, stopped or archived machine again, and answer once it runs; when that takes longer than "+
				"wait_s, it is answered with state starting.",
			object([]string{"machine"}, pMachine, pWaitS), changes, startMachine),
		define("stop_machine", "Stop a machine",
			"Stop a machine: its files stay; its memory and what was running do not. start_machine runs it again.",
			object([]string{"machine"}, pMachine), destroys, stopMachine),
		define("fork_machine", "Fork a machine",
			"Fork a machine: a new machine of its own, made from it as it is now - or, with "+
				"backup, from one of its backups, starting afresh from its files, at the original's size or the one cpus asks. "+
				"Its name is the original's with -fork after it, and its labels the original's, unless given. In an "+
				"organisation, a member's fork is not made at once: it waits for the OK of a full manager of the machine's "+
				"team, an owner or an admin - and first for the OK of the person who made the key in the dashboard, as this server asks with a "+
				`key. The answer is then the request ("object":"request", its id rq_..., not a machine's), with a note `+
				"saying what it waits for; the fork is made, named, labelled and sized as asked, once it is approved.",
			object([]string{"machine"}, pMachine, pName, pLabels,
				`"backup":{"type":"string","minLength":1,"description":"One of the machine's backups to make the fork from: its id (list_backups), or latest for its newest. Left out, the fork is of the machine as it is now."}`,
				`"size":{"type":"string","enum":["ultra-1x-2gb","ultra-2x-4gb","ultra-4x-8gb","ultra-8x-16gb","standard-8x-2gb","standard-8x-4gb"],"description":"Only with backup: the fork's size by its ID in list_sizes; the original's when left out (and without cpus). A fork of the machine as it is now is always the original's size."}`,
				`"cpus":{"type":"integer","enum":[1,2,4,8],"description":"Only with backup: the fork's CPUs, Ultra with 2 GB of memory each; the original's when left out. Or say size. A fork of the machine as it is now is always the original's size."}`,
				pWaitS),
			makes, forkMachine),
		define("backup_machine", "Back up a machine",
			"Keep a machine's files as they are now, not what runs in it: fork_machine with backup makes a new machine from "+
				"them later, at the machine's size or another. Answers the backup, with the id to give fork_machine.",
			object([]string{"machine"}, pMachine, `"note":{"type":"string","maxLength":200,"description":"A note to know it by."}`),
			makes, backupMachine),
		define("list_backups", "List backups",
			"Backups, newest first: a machine's, or with no machine given, those of every machine this key reaches. Give an "+
				`id to fork_machine as backup. Answers {"object":"list","data":[backup...]}.`,
			object(nil,
				`"machine":{"type":"string","minLength":1,"description":"Only this machine's backups: its id (m_...) or its name."}`,
				`"limit":{"type":"integer","minimum":1,"maximum":200,"default":100,"description":"The most backups given."}`),
			reads, listBackups),
		define("delete_machine", "Delete a machine",
			"Delete a machine. For a person's machine, it is kept for 24 hours, stored, and its person can restore it in that time - say so "+
				"to them, with when (restorable_until): you cannot restore it, and nothing is asked first. A machine that cannot be stored "+
				"for the day is not deleted, and the answer says why. Your own sandbox is deleted for good, with its files and backups.",
			object([]string{"machine"}, pMachine), destroys, deleteMachine),
		define("list_regions", "List regions",
			"Places you can ask a machine to run in; give an id to create_machine as region. A machine says where it "+
				"actually runs in its location.",
			object(nil), reads, listRegions),
		define("list_sizes", "List sizes",
			"The sizes, each by its ID with what an hour of it comes to, and a month of 730 hours, in the account's currency: "+
				"Machines' under data - give an ID to create_machine or fork_machine as size - and Deploy's under deploy - give one "+
				"to deploy_app or deploy_service as size - and Wheelflow's own CI machines' under ci, made for CI and CD alone: a "+
				"repository's worker and its runs' copies, set with setup_ci or set_ci as cpus, never a machine's size. Each list "+
				"is its own product's, at its own prices. One that cannot be had yet says available false, and why in opens_later.",
			object(nil), reads, listSizes),
		define("list_secrets", "List secrets",
			"The account's secrets by name, each with the machines and the deployments given it - never a value: values are set "+
				"by a person (wm secrets set, or the API), never through these tools. A machine's commands get each secret it was given "+
				"as an environment variable of that name; a variable given to run_command in env wins over a secret of the "+
				"same name. One kept outside the machines (outside) holds only a placeholder in a machine, and its value is "+
				"sent to outside.hosts alone. An AI key - outside.preset set, such as ANTHROPIC_API_KEY or OPENAI_API_KEY - "+
				"is on every machine (every_machine) unless it was set for the machines given it: a machine's ai_keys names "+
				"the ones that reach it, and the agents in it use them as they are.",
			object(nil), reads, listSecrets),
		define("give_secrets", "Give a machine secrets",
			"Say which of the account's secrets a machine gets, by their names: every command run in it gets each as an "+
				"environment variable of that name. The names given take the place of the ones it had; an empty list takes "+
				"them all away. Each must be set already (list_secrets). Answers with the machine.",
			object([]string{"machine", "secrets"}, pMachine,
				`"secrets":{"type":"array","maxItems":200,"uniqueItems":true,"items":{"type":"string","pattern":"^[A-Z_][A-Z0-9_]{0,63}$"},"description":"Every secret it is to get, by name; [] for none. Giving needs a key with the cloud:secrets:write scope, of the whole account."}`),
			changes, giveSecrets),
		define("set_network", "Set a machine's internet",
			"Set what a machine may reach on the internet - open (the whole internet), closed (no internet in or out "+
				"and no name lookups: a public port answers only as a private one), or allowed only to the names and "+
				"ranges you list. Whatever it is, your team's repositories and folders still work where given. It takes "+
				"effect at once, without a restart. "+
				"Answers with the machine.",
			object([]string{"machine", "network"}, pMachine, pNetwork),
			changes, setNetwork),
		define("list_apps", "List a machine's apps",
			"The apps a machine carries and whether each is on: web apps (a desktop, a code editor, an agent's own page) "+
				"reached at the machine's private web address for their port, services reached from inside the machine "+
				"(a model server at its own address there), and agents that each keep a session of their own in the "+
				"machine's terminal. Each has a logo (a link). An agent with keys_changed true began its session before the machine's AI keys changed: "+
				"turning it off and on again starts it with them, in a new session. A new machine has the desktop, the local cloud and the "+
				"code editor on; the AI apps and Ollama are not in it (added false, with their size in bytes) until turned on - for the "+
				"account's new machines with set_new_machine_app, or for this one; the code editor is always on. Answers "+
				`{"object":"list","data":[app...]}.`,
			object([]string{"machine"}, pMachine), reads, listApps),
		define("turn_app_on", "Turn an app on",
			"Turn an app on. An AI app or Ollama that is not in the machine (added false) is added first: it may take up to three minutes "+
				"in all. A web app answers a link that lets one browser into its private address once, within five "+
				"minutes, landing on its page: give it to the person, and do not keep it. An app with a token of its own "+
				"answers it this once, in token. Each call makes a new link. In a person's machine, not a sandbox, you add and remove "+
				"the AI apps alone, and only with the leave its person gives on the machine's Apps page; the person can undo each "+
				"for 24 hours.",
			object([]string{"machine", "app"}, pMachine, pApp, pAccess), makes, turnAppOn),
		define("turn_app_off", "Turn an app off",
			"Turn an app off, which frees the machine's memory. An AI app or Ollama is taken out of the machine (added false), its "+
				"own settings kept for when it is added again. A web app's address is closed with it when it was opened "+
				"for the app and is still private; an agent's session ends. The code editor (editor) is always on: turning "+
				"it off is refused (conflict).",
			object([]string{"machine", "app"}, pMachine, pApp), changes, turnAppOff),
		define("list_new_machine_apps", "List the apps new machines come with",
			"Every app, each with its logo and whether it is on in the machines the account makes from now on. A new machine comes with "+
				"the agent tools, the local cloud, the screen, the code editor and Docker (default true), and with the AI apps (Codex, "+
				"Gemini CLI, Qwen Code, Aider, Goose, Hermes Agent and OpenClaw) and Ollama off until they are turned on with "+
				"set_new_machine_app. Machines already made keep their apps. Answers "+
				`{"object":"list","data":[account_app...]}.`,
			object(nil), reads, listNewMachineApps),
		define("set_new_machine_app", "Turn an app on or off in new machines",
			"Turn an AI app, or Ollama, on or off in the machines the account makes from now on, once each runs; machines already made "+
				"keep their apps (turn_app_on and turn_app_off change one machine's). What every new machine comes with is not turned "+
				"on or off here (conflict). In an organisation, an owner's or an admin's to set. Answers with the app.",
			object([]string{"app", "on"}, pApp,
				`"on":{"type":"boolean","description":"true to have it on in new machines, false to have it off."}`),
			changes, setNewMachineApp),
		define("show_app", "Show an app on the machine's screen",
			"Open an app on the machine's own desktop - its window, signed in where it signs in - so a person who "+
				"watches the machine's screen in the dashboard sees it there, with nothing to open or approve. It may "+
				"take up to two minutes. Answers with the app.",
			object([]string{"machine", "app"}, pMachine, pApp), changes, showApp),
		define("open_app", "Open a web app",
			"A fresh link into a web app that is on - its address opened private first when it is not open: it lets one "+
				"browser into the app's private address once, within five minutes, landing on its page. Give it to the "+
				"person, and do not keep it. Each call makes a new link.",
			object([]string{"machine", "app"}, pMachine, pApp, pAccess), makes, openApp),
		define("take_screenshot", "See a machine's desktop",
			"See a machine's desktop as a picture, with its width and height in pixels. A paused machine is woken for it, "+
				"and its desktop turned on, which can take up to a minute the first time. It shows whatever is on the "+
				"screen, and goes on to whichever model provider reads this result: close what should not be seen.",
			object([]string{"machine"}, pMachine, pScale,
				`"format":{"type":"string","enum":["png","jpeg"],"default":"png","description":"png is exact, and what to read small text from; jpeg is smaller for a screen of photographs."}`,
				`"region":{"type":"object","additionalProperties":false,"properties":{"x":{"type":"integer","minimum":0},"y":{"type":"integer","minimum":0},"w":{"type":"integer","minimum":1},"h":{"type":"integer","minimum":1}},"description":"Only this part of the screen, in pixels of a picture at this scale; to the screen's edge when w or h is left out."}`),
			changes, takeScreenshot),
		define("use_screen", "Work a machine's desktop",
			"Work a machine's desktop in order: click, drag, scroll, press keys, type, wait. x and y are pixels of a picture "+
				"of the whole screen at the same scale. All the actions are checked before the first. With then_screenshot, a "+
				"picture comes back after settle_ms: it shows whatever is on the screen, and goes on to whichever model provider reads "+
				"this result. We never keep or log what is typed, but your model wrote it, so its provider has seen it. Letters of every "+
				"language and emoji can be typed, but characters that aren't on an English keyboard, such as accents, Russian, Chinese or emoji, can come out wrong. "+
				"Take a picture after typing them to check; a password box can't be checked this way. "+
				"A call that fails part of the way says how many actions were done: look at the screen before you try again.",
			object([]string{"machine", "actions"}, pMachine,
				`"actions":{"type":"array","minItems":1,"maxItems":64,"description":"What to do, in order.","items":{"type":"object","additionalProperties":false,"required":["type"],"properties":{`+
					`"type":{"type":"string","enum":["click","move","drag","scroll","keys","type","wait"],"description":"click and move need x and y; drag x, y, to_x and to_y; scroll x, y and dx or dy; keys keys; type text; wait ms."},`+
					`"x":{"type":"integer","minimum":0},"y":{"type":"integer","minimum":0},`+
					`"to_x":{"type":"integer","minimum":0,"description":"Where a drag ends."},"to_y":{"type":"integer","minimum":0,"description":"Where a drag ends."},`+
					`"button":{"type":"string","enum":["left","middle","right"],"default":"left"},`+
					`"count":{"type":"integer","minimum":1,"maximum":3,"default":1,"description":"2 for a double click."},`+
					`"dx":{"type":"integer","minimum":-100,"maximum":100,"description":"Notches to scroll to the right, or to the left below 0."},`+
					`"dy":{"type":"integer","minimum":-100,"maximum":100,"description":"Notches to scroll down, or up below 0."},`+
					`"keys":{"type":"array","minItems":1,"maxItems":8,"items":{"type":"string"},"description":"Keys pressed together, such as [\"ctrl\", \"c\"]. A key is a character, or one of enter, tab, escape, backspace, delete, insert, home, end, pageup, pagedown, up, down, left, right, space, ctrl, shift, alt, super, menu, capslock, printscreen, f1 to f12."},`+
					`"text":{"type":"string","description":"What to type: at most 4096 characters a call."},`+
					`"ms":{"type":"integer","minimum":0,"maximum":10000,"description":"How long to wait."}}}}`,
				pScale,
				`"then_screenshot":{"type":"boolean","default":false,"description":"Answer with a picture of the whole screen, at this scale, once the actions are done."}`,
				`"settle_ms":{"type":"integer","minimum":0,"maximum":10000,"default":500,"description":"How long to wait before that picture, so that the screen has caught up."}`),
			runsAnything, useScreen),
		define("list_repositories", "List a machine's repositories",
			"The GitHub, GitLab and Bitbucket repositories a machine reaches now: each one's access, read or write; linked, whether the "+
				"person who holds the machine has linked their own account there; and can_push, whether a push will go, which on a company's "+
				"own GitLab needs no link. protected_branches are the branches no machine pushes to. A machine reaches them whatever its "+
				"internet.",
			object([]string{"machine"}, pMachine), reads, listRepositories),
		define("open_pull_request", "Open a pull request",
			"Open a pull request from a branch, as the last step of your work. Only the person who holds the machine may ask. This does not "+
				"merge, approve or close anything: people do. head is a branch of the same repository that the team's machines may push to; forks "+
				"are not taken. base may be a protected branch. On GitHub, push the branch first: it opens at once under the holder's own linked "+
				"account, and answers its number and url. On GitLab it answers opened false and run: a line of git to run in your clone with "+
				"run_command, as your last push, which opens a merge request and prints its address. That push has to send new commits, and goes "+
				"under the holder's linked account, or on a company's own GitLab its group's token. A body with a line beginning with /, with spaces "+
				"before it or not, is refused on GitLab, which would run that line as a command: write \\/ to show one.",
			object([]string{"machine", "repository", "head", "base", "title"}, pMachine,
				`"repository":{"type":"string","minLength":1,"maxLength":512,"description":"Its path on its host, as list_repositories gives it, such as acme/api."}`,
				`"host":{"type":"string","maxLength":253,"description":"Its host, only where the same path is on two of them, such as github.com."}`,
				`"head":{"type":"string","minLength":1,"maxLength":200,"description":"The branch with the changes."}`,
				`"base":{"type":"string","minLength":1,"maxLength":200,"description":"The branch to merge them into, such as main."}`,
				`"title":{"type":"string","minLength":1,"maxLength":255,"description":"One line saying what it changes."}`,
				`"body":{"type":"string","maxLength":60000,"description":"What it changes and how it was tested, at most 60000 bytes. On GitLab, no line of it may begin with /."}`,
				`"draft":{"type":"boolean","default":false,"description":"Open it as a draft."}`),
			makesOutside, openPullRequest),
		define("list_code", "List the account's code",
			"The account's code: whether GitHub, GitLab and Bitbucket can be connected, its connections to them, the repositories "+
				"given to your teams - each with its team, host, connection and access, read or write - the branches no machine "+
				"pushes to (protected_branches), and your own linked accounts (links). In an organisation, its owners and admins "+
				"connect the hosts and give teams repositories, as a team's full managers may; in a person's own account, the person "+
				"does, and a connection they make gives their teams every repository it reaches. A grant whose repo is * is every "+
				"repository its connection reaches, now and later. Given a connection, the repositories it reaches instead, which "+
				"only those who give teams repositories may see. It never says a token.",
			object(nil,
				`"connection":{"type":"string","minLength":1,"description":"A connection's id (code_...), as this tool lists them: list the repositories it reaches instead."}`),
			reads, listCode),
		define("list_team_repositories", "List a team's repositories",
			"The repositories a team was given, each with its host, connection and access, read or write; one whose repo is * "+
				"is every repository its connection reaches, now and later. Its machines and sandboxes reach these, and git in "+
				"them works on these alone of what the account connects.",
			object([]string{"team"},
				`"team":{"type":"string","minLength":1,"description":"The team: its id (prj_...) or its name."}`),
			reads, listTeamRepositories),
		define("ask_for_repository", "Ask for a repository for a team",
			"In an organisation, ask that a team you are in be given a repository of the account's code, to read or to write, "+
				"saying why. A person decides it: it waits for your person's own OK, signed in to the dashboard, then for a full "+
				"manager of the team, an owner or an admin - one OK where your person is one of them. Approved, the team is given "+
				"it, and its machines and sandboxes reach it. Whether a connection reaches the repository is not said as it is "+
				"asked: an ask for one that none reaches fails once it is approved, saying why. Asking again for the same "+
				"repository while it waits answers the same ask. An agent never approves it.",
			object([]string{"team", "repo"},
				`"team":{"type":"string","minLength":1,"description":"The team: its id (prj_...) or its name."}`,
				`"repo":{"type":"string","minLength":1,"description":"The repository's path on its host, such as acme/api."}`,
				`"access":{"type":"string","enum":["read","write"],"default":"read","description":"read to clone and pull it; write to push to it too."}`,
				`"connection":{"type":"string","minLength":1,"description":"A connection's id (code_...), as list_code lists them: only where more than one could reach the same path."}`,
				`"why":{"type":"string","maxLength":280,"description":"Why the team needs it, which the person deciding reads."}`),
			makes, askForRepository),
		define("make_repository", "Make a repository for a team",
			"Make a new repository on a code host the account connects - a GitHub organisation or person's own account, or a GitLab "+
				"group - and give it to a team at once, so its machines and sandboxes clone it and push to it straight away. It has a "+
				"README on its default branch: push a branch of your own to it and open a pull request (open_pull_request). An "+
				"organisation's owners and admins make repositories, and a person in their own account, and their agents; a member is "+
				"refused. It is private: a public one (private false) takes a key that holds cloud:projects:write. Not on Bitbucket; on "+
				"GitLab, the group's token must hold the api scope. Where the team could not be given it yet, grant is null and note "+
				"says what to do.",
			object([]string{"connection", "name"},
				`"connection":{"type":"string","minLength":1,"description":"A connection's id (code_...), as list_code lists them: a GitHub account or a GitLab group."}`,
				`"name":{"type":"string","minLength":1,"maxLength":100,"description":"Its name: letters, digits, dots, dashes and underscores."}`,
				`"team":{"type":"string","minLength":1,"description":"The team given it: its id (prj_...) or its name. Left out, your one team."}`,
				`"private":{"type":"boolean","default":true,"description":"False makes it public, with a key that holds cloud:projects:write."}`,
				`"access":{"type":"string","enum":["read","write"],"default":"write","description":"write to push to it too; read to clone and pull it alone."}`,
				`"description":{"type":"string","maxLength":350,"description":"One line, shown with it on GitHub or GitLab."}`),
			makesOutside, makeRepository),
		define("whoami", "Who am I",
			"The account and API key in use: the key's scopes and projects, and whether the account can spend.",
			object(nil), reads, whoami),
		define("get_rules", "Read the rules agents work under",
			"What each product lets agents do in this account, before acting: for each product this key reaches, what each thing does, "+
				"the scope it asks, and whether an agent does it alone, asks a person first (ask) or never - and on Deploy the rules your "+
				"person set, in the dashboard's words (Alone, Ask me, Never). A product the key does not reach is listed with reached false, "+
				"and nothing more.",
			object(nil), reads, getRules),
		define("list_workspaces", "List workspaces",
			"Where the key's person works: their own account and each organisation they are in, with their role in each and how "+
				"many people an organisation has. A key works in the one it was made in alone (key_works_here); a key made in an "+
				"organisation lists that one alone, as what else its person is in is theirs to see. Answers "+
				`{"object":"list","data":[workspace...],"next":null}.`,
			object(nil), reads, listWorkspaces),
		// a machine's sandboxes, for an agent to work in apart from it (tools_sandboxes.go)
		define("create_sandbox", "Make a sandbox",
			"Make a sandbox for an agent to work in. With no machine, a new one from the template, in one call - nothing of any "+
				"machine in it, and nothing to apply its changes to (secrets and copy are left out). Of a machine: "+
				"a fork of it, ready in a few seconds, with its files and - where "+
				"that is quick - its programs as they are now; none of its secrets unless secrets is true, and the machine's internet "+
				"unless network says otherwise. copy says how: auto, the default, copies its programs too when that is quick, and only "+
				"its files when that would hold a large or busy machine still for long; live always copies its programs, however long "+
				"it takes; files never does. The answer says which it was (copy) and how, in one line (how). Its id is a machine's: "+
				"give it as machine to run_command, read_file and write_file, and work there freely. Then sandbox_changes shows what "+
				"changed, and apply_sandbox copies the changes into the machine and deletes the sandbox; delete_sandbox throws them "+
				"away. save_sandbox and rewind_sandbox go back to an earlier point. It is charged for what it uses while it runs, by "+
				"the second: its memory, 256 MB at the least, and its processor time - never more an hour than its size. A sandbox nothing is "+
				"done in for 24 hours is deleted; in the last hour before, its answers carry deletes_at, and keep_sandbox gives it 24 "+
				"hours more. It answers within wait_s: the sandbox; or, still being made, its id with state starting - it goes on "+
				"being made, list_sandboxes shows it, and it runs once ready; or an error saying why and when to try again - never no "+
				"answer.",
			object(nil, pMachineOrTemplate,
				`"name":{"type":"string","maxLength":80,"description":"Its name; the machine's with -sandbox after it when left out."}`,
				`"agent":{"type":"string","maxLength":40,"description":"Who works in it, as people know it, such as codex: the dashboard shows its mark beside the sandbox."}`,
				`"doing":{"type":"string","maxLength":120,"description":"What it is doing, in a few words, shown beside the sandbox."}`,
				`"secrets":{"type":"boolean","default":false,"description":"Give it the machine's secrets too; it gets none of them otherwise."}`,
				`"copy":{"type":"string","enum":["auto","files","live"],"default":"auto","description":"How it is made: auto copies its programs too when that is quick, and only its files when that would hold a large or busy machine still for long; live always copies its programs, however long it takes; files copies only its files, ready in about a second."}`,
				`"root":{"type":"boolean","description":"Run its commands and terminals as root unless one asks for its user; as the machine's run when left out, and as its user for one from the template."}`,
				`"disk_gb":{"type":"integer","minimum":20,"maximum":100,"description":"Its disk in GB: at least a machine's (20) and at most 100; the machine's when left out."}`,
				pNetwork, pWaitS),
			makes, createSandbox),
		define("list_sandboxes", "List a machine's sandboxes",
			"A machine's sandboxes not yet applied or deleted, newest first, each with who works in it and what it is doing; "+
				"with no machine, those made from the template. "+
				`Answers {"object":"list","data":[sandbox...]}.`,
			object(nil, pMachineOrTemplate), reads, listSandboxes),
		define("sandbox_changes", "See a sandbox's changes",
			"What changed in a sandbox since it was made: each git repository in its work folder - its files changed, committed "+
				"or not, its new commits and, unless diff is false, the lines changed, as git shows them - and the files changed "+
				"outside any repository. Ignored files, and folders of installed packages and caches, are left out. Read it before "+
				"apply_sandbox. A paused sandbox is woken for it.",
			object([]string{"sandbox"}, pSandbox,
				`"diff":{"type":"boolean","default":true,"description":"false to leave out the lines changed: each repository's diff is then empty."}`),
			reads, sandboxChanges),
		define("apply_sandbox", "Apply a sandbox's changes",
			"Copy a sandbox's changes into the machine it was made from at once, all of it or none, then delete the sandbox unless "+
				"keep is true. Text the machine changed meanwhile in other places is merged. Where the same lines clash, or a file "+
				"that is not text was changed on both sides, nothing lands, and the sandbox is brought up to date at once, as "+
				"update_sandbox does: the machine's other files come in and the clashing lines are marked. The answer (state conflicts) "+
				"gives, in clash, each clashing file with its path, why, each clashing region (its line in the file as it now stands, the "+
				"sandbox's lines and the machine's) and the machine's own change to the file as a diff, then the files that came in, and "+
				"in message and clash.next the one next step: fix the marked lines, then apply_sandbox again - no call of update_sandbox "+
				"or read of the whole file is needed. Commits made in the "+
				"sandbox arrive as commits: on the branch sandbox/<name> of the machine's repository, and the machine's own branch "+
				"is taken up to them when it had not moved. The answer's message says in one line what happened; the machine's "+
				"person can undo an applied sandbox for 24 hours, which is not a tool of yours. With dry_run, nothing is written "+
				"and the answer says what would be (state checked). on_conflict and choose settle clashes for callers of before: "+
				"leave them out.",
			object([]string{"sandbox"}, pSandbox,
				`"on_conflict":{"type":"string","enum":["stop","machine","sandbox","both"],"default":"stop","description":"What a clash comes to. stop: nothing lands. machine: the machine's file stays as it is. sandbox: the sandbox's is written over it. both: a text file gets both sides between conflict markers, as git writes them; any other keeps the machine's, with the sandbox's beside it as <name>.sandbox."}`,
				`"choose":{"type":"object","maxProperties":10000,"additionalProperties":{"type":"string","enum":["machine","sandbox","both"]},"description":"By a file's path, as the answer lists it: what its clash comes to, before on_conflict."}`,
				`"dry_run":{"type":"boolean","default":false,"description":"Write nothing; answer what would be done."}`,
				`"keep":{"type":"boolean","default":false,"description":"Keep the sandbox once applied."}`),
			runsAnything, applySandbox),
		define("update_sandbox", "Update a sandbox from its machine",
			"Bring the machine's latest files into a sandbox, merged with the sandbox's own changes, and set the sandbox's start to "+
				"that point, so that sandbox_changes and apply_sandbox tell only your own work on top of them. Where the same lines "+
				"clash they are marked in the file as git marks them (<<<<<<< sandbox, =======, >>>>>>> machine) and listed in "+
				"clashes with why, each clashing region and the machine's own change to the file: fix those files in the sandbox, then apply_sandbox again. Text changed in other places is merged. "+
				"Say clean true with nothing in clashes: there was no clash. The machine's own commits do not come into the sandbox. "+
				"Use it when apply_sandbox says files clashed, or before a long piece of work is applied.",
			object([]string{"sandbox"}, pSandbox),
			changes, updateSandbox),
		define("save_sandbox", "Save a sandbox",
			"Save a sandbox as it is now - its memory and its files, its programs running - as a point to go back to with "+
				"rewind_sandbox. It stands still for a few milliseconds. Answers the save, with the id to give rewind_sandbox.",
			object([]string{"sandbox"}, pSandbox), makes, saveSandbox),
		define("list_sandbox_saves", "List a sandbox's saves",
			"A sandbox's saves, oldest first. One with before_rewind true was made by a rewind, just before it: rewind to it to "+
				`undo that rewind. Answers {"object":"list","data":[save...]}.`,
			object([]string{"sandbox"}, pSandbox), reads, listSandboxSaves),
		define("rewind_sandbox", "Rewind a sandbox",
			"Rewind a sandbox to one of its saves: its memory and its files go back to the save, its programs carrying on from "+
				"there. It is saved first, as it stands (before, in the answer): rewind to that save to undo it.",
			object([]string{"sandbox", "save"}, pSandbox,
				`"save":{"type":"string","minLength":1,"description":"The save's id, as save_sandbox or list_sandbox_saves gives it."}`),
			changes, rewindSandbox),
		define("keep_sandbox", "Keep a sandbox",
			"Give a sandbox another 24 hours. A sandbox nothing is done in for 24 hours - no command, file call, screen or apply - is "+
				"deleted; in the last hour before, it and list_sandboxes carry deletes_at, and this clears it. Answers the sandbox.",
			object([]string{"sandbox"}, pSandbox), changes, keepSandbox),
		define("delete_sandbox", "Delete a sandbox",
			"Delete a sandbox, its files and its saves, for good: nothing of it reaches the machine it was made from. To keep its "+
				"changes, apply_sandbox them first.",
			object([]string{"sandbox"}, pSandbox), destroys, deleteSandbox),
		// Code Mode: one short program against the typed library, run beside the API (tools_codemode.go)
		define("search_api", "Search the typed API",
			"Find the typed calls a Code Mode program is written with: the TypeScript declarations - signature, and its one line of words - of "+
				"the library's functions and types that match the words, the best first, a few KB at most. With no words, the namespaces of wm "+
				"(machines, sandboxes, jobs, files, ci, cd), one line each. Read what matches before writing a program for run_code.",
			object(nil,
				`"q":{"type":"string","maxLength":500,"description":"A few words, such as sandbox run, ci wait or upload link. Left out: the namespaces."}`),
			reads, searchAPI),
		define("run_code", "Run a program (Code Mode)",
			"Run one short TypeScript program that does many things at once, instead of one tool call at a time: use it for many steps, for "+
				"many sandboxes at once, and for loops over results - say, ten sandboxes made, a command run in each, the results gathered and the "+
				"sandboxes deleted, in one call, with only what the program returns coming back. A single call - one command, one file - stays with "+
				"the ordinary tools. The code is the body of an async function given wm, a client signed in as you with machines, sandboxes, jobs, "+
				"files and CI/CD to read: `const s = await Promise.all([1, 2, 3].map(i => wm.sandboxes.create({ from: \"dev\", task: `try ${i}` }))); "+
				"return await Promise.all(s.map(x => wm.sandboxes.run(x.id, \"npm test\")));`. Call search_api first for the signatures; types are stripped, "+
				"not checked. It answers {id, state, result, logs, error, calls, duration_ms}: state running, done, failed, stopped or timed_out; "+
				"result is what the program returned, as JSON; logs its console's last 64 KB; error the message and the program's own line; calls how many "+
				"API calls by route, every failed one in full, and the slowest. Still running at wait_s, it answers with state running: get_code_run waits "+
				"for it. It runs in a sandbox of your own, which reaches the API alone; its calls are yours - the same checks, limits and audit - and a "+
				"sandboxes-only key's program reaches sandboxes only. Limits of a run: the code 256 KB, 32 calls at once, 2,000 calls, 100 sandboxes made, "+
				"the answer 1 MB; each says which it is and how to stay under it.",
			object([]string{"code"},
				`"code":{"type":"string","minLength":1,"maxLength":262144,"description":"The body of an async function given wm: await calls, and return what you want back."}`,
				`"timeout_s":{"type":"number","minimum":1,"maximum":3600,"default":300,"description":"How long the program may run, in seconds; a program past it is stopped."}`,
				`"wait_s":{"type":"number","minimum":0,"maximum":600,"default":120,"description":"How long to wait for it to end before answering with state running, in seconds."}`),
			runsAnything, runCode),
		define("get_code_run", "Read a Code Mode run",
			"A Code Mode run, as run_code answers it, waiting up to wait_s seconds for it to end first: use it for a run that was still running.",
			object([]string{"run"}, pRun,
				`"wait_s":{"type":"number","minimum":0,"maximum":600,"default":0,"description":"How long to wait for it to end, in seconds."}`),
			reads, getCodeRun),
		define("stop_code_run", "Stop a Code Mode run",
			"Stop a Code Mode run: its program is asked to end, and made to after 5 seconds. One that has ended is answered as it is.",
			object([]string{"run"}, pRun), changes, stopCodeRun),
		define("list_code_runs", "List your Code Mode runs",
			"Your key's last 50 Code Mode runs, the newest first, each with its state and how long it took; read one with get_code_run for its answer "+
				"and its console. Answers {\"object\":\"list\",\"data\":[run...]}.",
			object(nil), reads, listCodeRuns),
	}
}

// inputError is arguments that are not right: the model can put them right.
type inputError struct{ msg string }

func (e *inputError) Error() string { return e.msg }

func inputf(format string, args ...any) error { return &inputError{msg: fmt.Sprintf(format, args...)} }

// decodeArgs reads a tool's arguments: a JSON object with no argument the tool does not know.
func decodeArgs(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var te *json.UnmarshalTypeError
		if errors.As(err, &te) {
			if te.Field == "" {
				return inputf("the arguments are a JSON object")
			}
			return inputf("%s must be %s", te.Field, kindOf(te.Type))
		}
		if name, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
			return inputf("no argument %s here", name)
		}
		return inputf("the arguments are not a JSON object")
	}
	if dec.More() {
		return inputf("the arguments are one JSON object")
	}
	return nil
}

func kindOf(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return "a string"
	case reflect.Bool:
		return "true or false"
	case reflect.Int, reflect.Int64:
		return "a whole number"
	case reflect.Float64:
		return "a number"
	case reflect.Slice:
		return "an array of " + strings.TrimPrefix(kindOf(t.Elem()), "a ") + "s"
	case reflect.Map, reflect.Struct:
		return "an object"
	}
	return "something else"
}

// failure is what a tool answers when it fails: the API's status, code, detail and request id, as it gave them.
type failure struct {
	Status      int     `json:"status,omitempty"`
	Code        string  `json:"code"`
	Detail      string  `json:"detail"`
	RequestID   string  `json:"request_id,omitempty"`
	RetryAfterS float64 `json:"retry_after_s,omitempty"`
	Deployment  string  `json:"deployment,omitempty"` // one made by the call that failed after it
}

func failureOf(err error) failure {
	var made *madeError
	if errors.As(err, &made) {
		f := failureOf(made.err)
		f.Deployment, f.Detail = made.id, f.Detail+" ("+made.id+": "+made.next+")"
		return f
	}
	var ie *inputError
	var ae *api.Error
	var ce *api.ConnError
	switch {
	case errors.As(err, &ie):
		return failure{Code: api.CodeInvalidRequest, Detail: ie.msg}
	case errors.Is(err, api.ErrNoKey):
		return failure{Code: api.CodeUnauthorized,
			Detail: "no API key: set " + api.EnvAPIKey + " in this server's environment, or run `wm login` on this computer"}
	case errors.As(err, &ae):
		f := failure{Status: ae.Status, Code: ae.Code, Detail: ae.Detail, RequestID: ae.RequestID}
		if f.Code == "" {
			f.Code = codeOfStatus(ae.Status)
		}
		if f.Detail == "" {
			f.Detail = strings.ToLower(http.StatusText(ae.Status))
		}
		if ae.HasRetryAfter() {
			f.RetryAfterS = ae.RetryAfter.Seconds()
		}
		return f
	case errors.As(err, &ce):
		return failure{Code: api.CodeUnavailable, Detail: ce.Error()}
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return failure{Code: api.CodeTimeout, Detail: "the call ended before it was answered"}
	}
	if p := (*docsProblem)(nil); errors.As(err, &p) {
		return failure{Status: p.Status, Code: p.Code, Detail: p.Detail, RetryAfterS: p.RetryAfterS}
	}
	return failure{Code: api.CodeInternal, Detail: err.Error()}
}

// codeOfStatus is a code for an answer that carried none.
func codeOfStatus(status int) string {
	switch {
	case status == 400 || status == 411 || status == 422:
		return api.CodeInvalidRequest
	case status == 401:
		return api.CodeUnauthorized
	case status == 402:
		return api.CodePaymentRequired
	case status == 403:
		return api.CodeForbidden
	case status == 404:
		return api.CodeNotFound
	case status == 408 || status == 504:
		return api.CodeTimeout
	case status == 409:
		return api.CodeConflict
	case status == 413:
		return api.CodeTooLarge
	case status == 429:
		return api.CodeRateLimited
	case status >= 500:
		return api.CodeUnavailable
	}
	return api.CodeInternal
}

func needMachine(m string) error {
	if strings.TrimSpace(m) == "" {
		return inputf("give the machine: its id (m_...) or its name")
	}
	return nil
}

func checkWait(w *float64) error {
	if w != nil && (*w < 0 || *w > 600) {
		return inputf("wait_s is between 0 and 600")
	}
	return nil
}

func checkPath(p string) error {
	if !strings.HasPrefix(p, "home/") && !strings.HasPrefix(p, "work/") {
		return inputf("path begins home/ (the machine's home) or work/ (where commands start), not %q", p)
	}
	return nil
}

type machineArgs struct {
	Machine string `json:"machine"`
}

func (a *machineArgs) check() error { return needMachine(a.Machine) }

type listArgs struct {
	Project string            `json:"project"`
	State   string            `json:"state"`
	Labels  map[string]string `json:"labels"`
	Limit   *int              `json:"limit"`
	After   string            `json:"after"`
}

func (a *listArgs) check() error {
	if a.Limit != nil && (*a.Limit < 1 || *a.Limit > 200) {
		return inputf("limit is between 1 and 200")
	}
	if a.State != "" && !slices.Contains(api.States, a.State) {
		return inputf("no state %q: the states are %s", a.State, strings.Join(api.ListedStates, ", "))
	}
	return nil
}

func listMachines(ctx context.Context, c *api.Client, a *listArgs) (any, error) {
	p := api.ListMachinesParams{State: a.State, Labels: a.Labels, Limit: 50, After: a.After}
	if a.Limit != nil {
		p.Limit = *a.Limit
	}
	if a.Project != "" {
		id, err := c.FindProject(ctx, a.Project)
		if err != nil {
			return nil, err
		}
		p.Project = id
	}
	page, err := c.ListMachines(ctx, p)
	if err != nil {
		return nil, err
	}
	if page.Data == nil {
		page.Data = []api.Machine{}
	}
	return page, nil
}

type createArgs struct {
	Name          string            `json:"name"`
	Project       string            `json:"project"`
	Region        string            `json:"region"`
	CPUs          int               `json:"cpus"`
	Size          string            `json:"size"`
	Labels        map[string]string `json:"labels"`
	Secrets       []string          `json:"secrets"`
	SleepWhenIdle *bool             `json:"sleep_when_idle"`
	IdleAfterS    *int              `json:"idle_after_s"`
	Network       *api.Network      `json:"network"`
	Desktop       bool              `json:"desktop"`
	Root          bool              `json:"root"`
	WaitS         *float64          `json:"wait_s"`
}

func (a *createArgs) check() error {
	if err := checkSecretNames(a.Secrets); err != nil {
		return err
	}
	if err := checkNetwork(a.Network); err != nil {
		return err
	}
	return checkWait(a.WaitS)
}

func createMachine(ctx context.Context, c *api.Client, a *createArgs) (any, error) {
	mc := api.MachineCreate{Name: a.Name, Region: a.Region, CPUs: a.CPUs, Size: a.Size, Labels: a.Labels, Secrets: a.Secrets,
		Network: a.Network, SleepWhenIdle: a.SleepWhenIdle, IdleAfterS: a.IdleAfterS, Desktop: a.Desktop, Root: a.Root, WaitS: a.WaitS}
	if a.Project != "" {
		id, err := c.FindProject(ctx, a.Project)
		if err != nil {
			return nil, err
		}
		mc.Project = id
	}
	return c.CreateMachine(ctx, mc)
}

func getMachine(ctx context.Context, c *api.Client, a *machineArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	return c.GetMachine(ctx, id)
}

type commandArgs struct {
	Machine        string            `json:"machine"`
	Command        []string          `json:"command"`
	Shell          *string           `json:"shell"`
	Cwd            string            `json:"cwd"`
	Env            map[string]string `json:"env"`
	Root           *bool             `json:"root"`
	MaxOutputBytes *int              `json:"max_output_bytes"`
}

func (a *commandArgs) check() error {
	if err := needMachine(a.Machine); err != nil {
		return err
	}
	hasShell := a.Shell != nil && strings.TrimSpace(*a.Shell) != ""
	switch {
	case len(a.Command) > 0 && hasShell:
		return inputf("give command or shell, not both")
	case len(a.Command) == 0 && !hasShell:
		return inputf(`say what to run: command, such as ["ls", "-la"], or shell, such as "ls -la | wc -l"`)
	}
	if a.MaxOutputBytes != nil && (*a.MaxOutputBytes < 1024 || *a.MaxOutputBytes > 8<<20) {
		return inputf("max_output_bytes is between 1024 and 8388608")
	}
	return nil
}

// commandResult is how a command ended and what it wrote.
type commandResult struct {
	ExitCode   int     `json:"exit_code"`
	Stdout     string  `json:"stdout"`
	Stderr     string  `json:"stderr"`
	DurationMS float64 `json:"duration_ms"`
	Truncated  bool    `json:"truncated"`
	// how the machine's checkouts kept checking stand, where it has any (run_ci keep_checking)
	Checks []api.CICheck `json:"checks,omitempty"`
}

func runCommand(ctx context.Context, c *api.Client, a *commandArgs) (any, error) {
	req := api.ExecRequest{Command: a.Command, Cwd: a.Cwd, Env: a.Env}
	if len(a.Command) == 0 {
		req.Shell = *a.Shell
	}
	// (root true as root, false as the machine's user, left out as the machine runs its commands)
	if a.Root != nil {
		req.User = "user"
		if *a.Root {
			req.User = "root"
		}
	}
	limit := 65536
	if a.MaxOutputBytes != nil {
		limit = *a.MaxOutputBytes
	}
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	res, err := c.Exec(ctx, id, req)
	if err != nil {
		return nil, err
	}
	stdout, cutOut := clip(res.Stdout, limit)
	stderr, cutErr := clip(res.Stderr, limit)
	return commandResult{ExitCode: res.ExitCode, Stdout: stdout, Stderr: stderr, DurationMS: res.DurationMS,
		Truncated: res.Truncated || cutOut || cutErr, Checks: res.Checks}, nil
}

// clip keeps at most limit bytes of s: its start and its end, cut on whole characters, with what was left out said.
func clip(s string, limit int) (string, bool) {
	if len(s) <= limit {
		return s, false
	}
	head := limit / 2
	for head > 0 && !utf8.RuneStart(s[head]) {
		head--
	}
	tail := len(s) - (limit - head)
	for tail < len(s) && !utf8.RuneStart(s[tail]) {
		tail++
	}
	return s[:head] + fmt.Sprintf("\n[... %d bytes left out ...]\n", tail-head) + s[tail:], true
}

type readArgs struct {
	Machine  string `json:"machine"`
	Path     string `json:"path"`
	MaxBytes *int   `json:"max_bytes"`
}

func (a *readArgs) check() error {
	if err := needMachine(a.Machine); err != nil {
		return err
	}
	if a.MaxBytes != nil && (*a.MaxBytes < 1 || *a.MaxBytes > 8<<20) {
		return inputf("max_bytes is between 1 and 8388608")
	}
	return checkPath(a.Path)
}

// fileResult is a file read: its bytes as text, or as base64 when they are not text.
type fileResult struct {
	Path      string `json:"path"`
	Size      *int64 `json:"size,omitempty"`
	Encoding  string `json:"encoding"`
	Content   string `json:"content"`
	Truncated bool   `json:"truncated"`
}

func readFile(ctx context.Context, c *api.Client, a *readArgs) (any, error) {
	limit := 1 << 20
	if a.MaxBytes != nil {
		limit = *a.MaxBytes
	}
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	f, err := c.ReadFile(ctx, id, a.Path)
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
	switch {
	case f.Size >= 0:
		out.Size = api.Ptr(f.Size)
	case !out.Truncated:
		out.Size = api.Ptr(int64(len(b)))
	}
	text := b
	if out.Truncated {
		text = wholeRunes(b)
	}
	if utf8.Valid(text) {
		out.Content = string(text)
	} else {
		out.Encoding, out.Content = "base64", base64.StdEncoding.EncodeToString(b)
	}
	return out, nil
}

// wholeRunes leaves off a character cut in two at the end.
func wholeRunes(b []byte) []byte {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				return b[:i]
			}
			break
		}
	}
	return b
}

type writeArgs struct {
	Machine string  `json:"machine"`
	Path    string  `json:"path"`
	Content *string `json:"content"`
}

func (a *writeArgs) check() error {
	if err := needMachine(a.Machine); err != nil {
		return err
	}
	if a.Content == nil {
		return inputf("give the content to write; it may be empty")
	}
	return checkPath(a.Path)
}

func writeFile(ctx context.Context, c *api.Client, a *writeArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	if err := c.WriteFile(ctx, id, a.Path, strings.NewReader(*a.Content), int64(len(*a.Content))); err != nil {
		return nil, err
	}
	return map[string]any{"machine": id, "path": a.Path, "bytes": len(*a.Content), "written": true}, nil
}

// linkArgs are a link's: the machine, the path, a folder's archive, and how long until it runs out.
type linkArgs struct {
	Machine    string  `json:"machine"`
	Path       string  `json:"path"`
	Archive    *string `json:"archive"`
	ExpiresInS *int    `json:"expires_in_s"`
}

func (a *linkArgs) check() error {
	if err := needMachine(a.Machine); err != nil {
		return err
	}
	if a.Archive != nil && *a.Archive != "tar" && *a.Archive != "tar.gz" {
		return inputf("archive is tar or tar.gz")
	}
	if a.ExpiresInS != nil && (*a.ExpiresInS < 60 || *a.ExpiresInS > 3600) {
		return inputf("expires_in_s is between 60 and 3600")
	}
	if a.Archive != nil && (a.Path == "home" || a.Path == "work") {
		return nil
	}
	return checkPath(a.Path)
}

// linkResult is a link made, with the command that uses it.
type linkResult struct {
	api.Transfer
	Command string `json:"command"`
}

func downloadLink(ctx context.Context, c *api.Client, a *linkArgs) (any, error) {
	return makeLink(ctx, c, a, "GET")
}

func uploadLink(ctx context.Context, c *api.Client, a *linkArgs) (any, error) {
	return makeLink(ctx, c, a, "PUT")
}

func makeLink(ctx context.Context, c *api.Client, a *linkArgs, method string) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	t, err := c.CreateTransfer(ctx, id, api.TransferCreate{Path: a.Path, Method: method, Archive: a.Archive, ExpiresInS: a.ExpiresInS})
	if err != nil {
		return nil, err
	}
	return linkResult{Transfer: *t, Command: linkCommand(*t)}, nil
}

// linkCommand is the line that uses a link with curl: a download into a file of its own name, an upload of FILE.
func linkCommand(t api.Transfer) string {
	if t.Method == "PUT" {
		return "curl -fsS -T FILE '" + t.URL + "'"
	}
	name := path.Base(t.Path)
	if t.Archive != nil {
		name += "." + *t.Archive
	}
	return "curl -fsS -o '" + strings.ReplaceAll(name, "'", "_") + "' '" + t.URL + "'"
}

// jobStartArgs are start_job's: what to run, as run_command takes it, but root and a cap on its output.
type jobStartArgs struct {
	Machine string            `json:"machine"`
	Command []string          `json:"command"`
	Shell   *string           `json:"shell"`
	Cwd     string            `json:"cwd"`
	Env     map[string]string `json:"env"`
}

func (a *jobStartArgs) check() error {
	if err := needMachine(a.Machine); err != nil {
		return err
	}
	hasShell := a.Shell != nil && strings.TrimSpace(*a.Shell) != ""
	switch {
	case len(a.Command) > 0 && hasShell:
		return inputf("give command or shell, not both")
	case len(a.Command) == 0 && !hasShell:
		return inputf(`say what to run: command, such as ["python3", "train.py"], or shell, such as "make all > build.log"`)
	}
	return nil
}

func startJob(ctx context.Context, c *api.Client, a *jobStartArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	return c.StartJob(ctx, id, api.JobStart{Command: a.Command, Shell: a.Shell, Cwd: a.Cwd, Env: a.Env})
}

// jobArgs name a job of a machine - get_job's without one names them all - and where in its log to read.
type jobArgs struct {
	Machine  string `json:"machine"`
	Job      string `json:"job"`
	Offset   *int64 `json:"offset"`
	MaxBytes *int   `json:"max_bytes"`
	// get_job only: seconds to wait for the job to end, 0 to 600
	WaitS *float64 `json:"wait_s"`
}

func (a *jobArgs) check() error {
	if err := needMachine(a.Machine); err != nil {
		return err
	}
	if a.MaxBytes != nil && (*a.MaxBytes < 1 || *a.MaxBytes > 1<<20) {
		return inputf("max_bytes is between 1 and 1048576")
	}
	return checkWait(a.WaitS)
}

func getJob(ctx context.Context, c *api.Client, a *jobArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	if a.Job == "" {
		if a.Offset != nil || a.MaxBytes != nil || a.WaitS != nil {
			return nil, inputf("offset, max_bytes and wait_s are for one job: name it")
		}
		jobs, err := c.ListJobs(ctx, id)
		if err != nil {
			return nil, err
		}
		if jobs == nil {
			jobs = []api.Job{}
		}
		return map[string]any{"object": "list", "data": jobs}, nil
	}
	var offset int64
	if a.Offset != nil {
		offset = *a.Offset
	}
	most := 0
	if a.MaxBytes != nil {
		most = *a.MaxBytes
	}
	var wait time.Duration
	if a.WaitS != nil {
		wait = time.Duration(*a.WaitS * float64(time.Second))
	}
	return c.GetJobWait(ctx, id, a.Job, offset, most, wait)
}

func stopJob(ctx context.Context, c *api.Client, a *jobArgs) (any, error) {
	if a.Job == "" {
		return nil, inputf("say which job: its id, as start_job answered it")
	}
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	return c.StopJob(ctx, id, a.Job)
}

func pauseMachine(ctx context.Context, c *api.Client, a *machineArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	return c.PauseMachine(ctx, id)
}

type startArgs struct {
	Machine string   `json:"machine"`
	WaitS   *float64 `json:"wait_s"`
}

func (a *startArgs) check() error {
	if err := needMachine(a.Machine); err != nil {
		return err
	}
	return checkWait(a.WaitS)
}

func startMachine(ctx context.Context, c *api.Client, a *startArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	return c.StartMachine(ctx, id, a.WaitS)
}

func stopMachine(ctx context.Context, c *api.Client, a *machineArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	return c.StopMachine(ctx, id)
}

type forkArgs struct {
	Machine string            `json:"machine"`
	Name    *string           `json:"name"`
	Labels  map[string]string `json:"labels"`
	Backup  string            `json:"backup"`
	CPUs    int               `json:"cpus"`
	Size    string            `json:"size"`
	WaitS   *float64          `json:"wait_s"`
}

func (a *forkArgs) check() error {
	if err := needMachine(a.Machine); err != nil {
		return err
	}
	if (a.CPUs != 0 || a.Size != "") && a.Backup == "" {
		return inputf("cpus and size are only for a fork from a backup: a fork of the machine as it is now keeps its size")
	}
	return checkWait(a.WaitS)
}

// forkWaits is a member's fork that waits for an OK, in an organisation: the request as the API gave it, and what it
// waits for in words, so that its id is never taken for a machine's.
type forkWaits struct {
	*api.Request
	Note string `json:"note"`
}

func forkMachine(ctx context.Context, c *api.Client, a *forkArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	f, err := c.ForkMachine(ctx, id, api.MachineFork{Name: a.Name, Labels: a.Labels, Backup: a.Backup, CPUs: a.CPUs, Size: a.Size, WaitS: a.WaitS})
	if err != nil {
		return nil, err
	}
	if f.Request == nil {
		return f.Machine, nil
	}
	note := "No machine is made yet: the fork waits for the OK of a full manager of the machine's team, an owner or an admin, " +
		"and is made once they approve it; list_machines shows it then."
	switch {
	case f.Request.State != "waiting":
		note = "No machine is made yet: the fork is approved and being made; list_machines shows it once it is."
	case f.Request.WaitingOn != nil && f.Request.WaitingOn.Who == "asker":
		note = "No machine is made yet: the fork waits for the OK of the person who made the key, signed in to the dashboard at " +
			"https://app.wheelmachine.ai/requests, then for the OK of a full manager of the machine's team, an owner or an admin, " +
			"and is made once they approve it; list_machines shows it then."
	}
	return forkWaits{Request: f.Request, Note: note}, nil
}

type backupArgs struct {
	Machine string `json:"machine"`
	Note    string `json:"note"`
}

func (a *backupArgs) check() error { return needMachine(a.Machine) }

func backupMachine(ctx context.Context, c *api.Client, a *backupArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	return c.BackupMachine(ctx, id, api.BackupCreate{Note: a.Note})
}

type backupsArgs struct {
	Machine string `json:"machine"` // every machine's when left out
	Limit   *int   `json:"limit"`
}

func (a *backupsArgs) check() error {
	if a.Limit != nil && (*a.Limit < 1 || *a.Limit > 200) {
		return inputf("limit is between 1 and 200")
	}
	return nil
}

func listBackups(ctx context.Context, c *api.Client, a *backupsArgs) (any, error) {
	limit := 0 // the API's own, 100
	if a.Limit != nil {
		limit = *a.Limit
	}
	var list *api.BackupList
	var err error
	if a.Machine == "" {
		list, err = c.ListBackups(ctx, limit)
	} else {
		var id string
		if id, err = c.FindMachine(ctx, a.Machine); err == nil {
			list, err = c.ListMachineBackups(ctx, id, limit)
		}
	}
	if err != nil {
		return nil, err
	}
	if list.Data == nil {
		list.Data = []api.Backup{}
	}
	return list, nil
}

func deleteMachine(ctx context.Context, c *api.Client, a *machineArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	kept, err := c.DeleteMachineKept(ctx, id)
	if err != nil {
		return nil, err
	}
	if kept != nil {
		return map[string]any{"machine": id, "deleted": true, "kept": true, "restorable_until": kept.RestorableUntil, "message": kept.Message}, nil
	}
	return map[string]any{"machine": id, "deleted": true, "kept": false}, nil
}

func checkSecretNames(names []string) error {
	for _, n := range names {
		if !api.ValidSecretName(n) {
			return inputf("%q is not a secret's name: capitals, digits and _, such as DATABASE_URL", n)
		}
	}
	return nil
}

func listSecrets(ctx context.Context, c *api.Client, _ *noArgs) (any, error) {
	list, err := c.Secrets(ctx)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []api.Secret{}
	}
	return struct {
		Object string       `json:"object"`
		Data   []api.Secret `json:"data"`
	}{"list", list}, nil
}

type giveArgs struct {
	Machine string    `json:"machine"`
	Secrets *[]string `json:"secrets"`
}

func (a *giveArgs) check() error {
	if err := needMachine(a.Machine); err != nil {
		return err
	}
	if a.Secrets == nil {
		return inputf("give secrets: every secret the machine is to get, by name; [] for none")
	}
	return checkSecretNames(*a.Secrets)
}

func giveSecrets(ctx context.Context, c *api.Client, a *giveArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	return c.UpdateMachine(ctx, id, api.MachineUpdate{Secrets: a.Secrets})
}

type networkArgs struct {
	Machine string       `json:"machine"`
	Network *api.Network `json:"network"`
}

func (a *networkArgs) check() error {
	if err := needMachine(a.Machine); err != nil {
		return err
	}
	if a.Network == nil {
		return inputf("set_network needs network: {\"internet\": \"open\"|\"closed\"|\"allowed\", \"allow\": [...]}")
	}
	return checkNetwork(a.Network)
}

type appArgs struct {
	Machine string `json:"machine"`
	App     string `json:"app"`
	AccessS *int   `json:"access_s"`
}

func (a *appArgs) check() error {
	if err := needMachine(a.Machine); err != nil {
		return err
	}
	if !api.ValidAppName(a.App) {
		return inputf("app is an app's name, as list_apps gives it, such as desktop")
	}
	if a.AccessS != nil && (*a.AccessS < 60 || *a.AccessS > 3600) {
		return inputf("access_s is between 60 and 3600")
	}
	return nil
}

func (a *appArgs) link() api.AppLinkCreate {
	if a.AccessS == nil {
		return api.AppLinkCreate{}
	}
	return api.AppLinkCreate{AccessS: *a.AccessS}
}

func listApps(ctx context.Context, c *api.Client, a *machineArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	apps, err := c.ListApps(ctx, id)
	if err != nil {
		return nil, err
	}
	if apps == nil {
		apps = []api.App{}
	}
	return map[string]any{"object": "list", "data": apps}, nil
}

func listRepositories(ctx context.Context, c *api.Client, a *machineArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	list, err := c.MachineRepositories(ctx, id)
	if err != nil {
		return nil, err
	}
	if list.Data == nil {
		list.Data = []api.MachineRepository{}
	}
	return list, nil
}

type pullArgs struct {
	Machine    string `json:"machine"`
	Repository string `json:"repository"`
	Host       string `json:"host"`
	Head       string `json:"head"`
	Base       string `json:"base"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	Draft      bool   `json:"draft"`
}

func (a *pullArgs) check() error {
	if err := needMachine(a.Machine); err != nil {
		return err
	}
	if strings.TrimSpace(a.Repository) == "" || strings.TrimSpace(a.Head) == "" || strings.TrimSpace(a.Base) == "" || strings.TrimSpace(a.Title) == "" {
		return inputf("open_pull_request needs repository, head, base and title")
	}
	return nil
}

func openPullRequest(ctx context.Context, c *api.Client, a *pullArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	return c.OpenPullRequest(ctx, id, api.PullRequestCreate{Repository: a.Repository, Host: a.Host, Head: a.Head, Base: a.Base, Title: a.Title, Body: a.Body, Draft: a.Draft})
}

// What list_code is given: a connection, to list the repositories it reaches instead of the account's code.
type listCodeArgs struct {
	Connection string `json:"connection"`
}

// The account's code by GET /v1/code, or a connection's repositories by GET /v1/code/connections/{id}/repos: each the API's own
// answer to the caller, as the hosted server gives it on. Neither says a token: the API shows a connection's never, and a person's
// link by its login alone.
func listCode(ctx context.Context, c *api.Client, a *listCodeArgs) (any, error) {
	if connection := strings.TrimSpace(a.Connection); connection != "" {
		return answered(ctx, true, func(ctx context.Context) error {
			_, err := c.CodeRepos(ctx, connection)
			return err
		})
	}
	return answered(ctx, false, func(ctx context.Context) error {
		_, err := c.Code(ctx)
		return err
	})
}

// What list_team_repositories is given: the team, by its id or its name.
type teamCodeArgs struct {
	Team string `json:"team"`
}

func (a *teamCodeArgs) check() error {
	if strings.TrimSpace(a.Team) == "" {
		return inputf("say which team: its id (prj_...) or its name")
	}
	return nil
}

// The repositories a team was given, by GET /v1/projects/{id}/code: the API's own answer, as the hosted server gives it on. A team
// of another account's, or one the caller is not in, is no such project there.
func listTeamRepositories(ctx context.Context, c *api.Client, a *teamCodeArgs) (any, error) {
	id, err := c.FindProject(ctx, strings.TrimSpace(a.Team))
	if err != nil {
		return nil, err
	}
	return answered(ctx, true, func(ctx context.Context) error {
		_, err := c.TeamCode(ctx, id)
		return err
	})
}

// What ask_for_repository is given: the team, by its id or its name; the repository's path; the access, read unless write is
// asked; the connection, where more than one could reach the path; and why.
type askRepoArgs struct {
	Team       string `json:"team"`
	Repo       string `json:"repo"`
	Access     string `json:"access"`
	Connection string `json:"connection"`
	Why        string `json:"why"`
}

func (a *askRepoArgs) check() error {
	switch {
	case strings.TrimSpace(a.Team) == "":
		return inputf("say which team: its id (prj_...) or its name")
	case strings.TrimSpace(a.Repo) == "":
		return inputf("say which repository: its path on its host, such as acme/api")
	case a.Access != "" && a.Access != "read" && a.Access != "write":
		return inputf("access is read or write")
	}
	return nil
}

// A repository asked for a team, by POST /v1/requests: the API's own answer, the request, as the hosted server gives it on, with
// a note of what comes next.
func askForRepository(ctx context.Context, c *api.Client, a *askRepoArgs) (any, error) {
	team, err := c.FindProject(ctx, strings.TrimSpace(a.Team))
	if err != nil {
		return nil, err
	}
	ask := api.RequestAsk{Kind: api.RequestRepo, Team: team, Repo: strings.TrimSpace(a.Repo), Access: a.Access,
		Connection: strings.TrimSpace(a.Connection), Why: a.Why}
	if ask.Access == "" {
		ask.Access = "read"
	}
	var raw json.RawMessage
	if _, err := c.AskRequest(api.KeepAnswer(ctx, &raw), ask); err != nil {
		return nil, err
	}
	out, err := plain(raw, false)
	if err != nil {
		return nil, err
	}
	return dbWithNote(out, repoAskNote(raw)), nil
}

// What make_repository is given: the connection it is made on; its name; the team given it, by its id or its name - left out,
// the caller's one team; whether it is private, true unless false is given; the team's access, write unless read is asked; and
// a description of one line.
type makeRepoArgs struct {
	Connection  string  `json:"connection"`
	Name        string  `json:"name"`
	Team        string  `json:"team"`
	Private     *bool   `json:"private"`
	Access      string  `json:"access"`
	Description *string `json:"description"`
}

func (a *makeRepoArgs) check() error {
	switch {
	case strings.TrimSpace(a.Connection) == "":
		return inputf("say which connection: its id (code_...), as list_code lists them")
	case strings.TrimSpace(a.Name) == "":
		return inputf("say the new repository's name")
	case a.Access != "" && a.Access != "read" && a.Access != "write":
		return inputf("access is read or write")
	}
	return nil
}

// A repository made on a connection's host and given to a team at once, by POST /v1/code/connections/{id}/repos: the API's own
// answer, as the hosted server gives it on - where the team could not be given it yet, its note says what to do. Sent once, with
// an idempotency key its retries carry, so a retry never makes two.
func makeRepository(ctx context.Context, c *api.Client, a *makeRepoArgs) (any, error) {
	r := api.RepoCreate{Name: strings.TrimSpace(a.Name), Public: a.Private != nil && !*a.Private, Project: strings.TrimSpace(a.Team), Read: a.Access == "read"}
	if a.Description != nil {
		r.Description = *a.Description
	}
	return answered(ctx, false, func(ctx context.Context) error {
		_, err := c.MakeRepository(ctx, strings.TrimSpace(a.Connection), r)
		return err
	})
}

// What comes next of a repository asked, in the words both servers give an agent: whose OK it waits for, or how it went.
func repoAskNote(raw []byte) string {
	var q struct {
		State     string `json:"state"`
		WaitingOn *struct {
			Who string `json:"who"`
		} `json:"waiting_on"`
	}
	if json.Unmarshal(raw, &q) != nil {
		return ""
	}
	switch {
	case q.State == "done":
		return "The team is given it: list_team_repositories shows it."
	case q.State == "failed":
		return "It could not be given: failure says why."
	case q.State == "approved":
		return "It is approved and being given: list_team_repositories shows it once it is."
	case q.State != "waiting":
		return ""
	case q.WaitingOn != nil && q.WaitingOn.Who == "asker":
		return "The team is not given it yet: the ask waits for your person's own OK, signed in to the dashboard at " +
			"https://app.wheelmachine.ai/requests, then for a full manager of the team, an owner or an admin. " +
			"list_team_repositories shows it once it is given."
	}
	return "The team is not given it yet: the ask waits for the OK of a full manager of the team, an owner or an admin. " +
		"list_team_repositories shows it once it is given."
}

func turnAppOn(ctx context.Context, c *api.Client, a *appArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	return c.TurnAppOn(ctx, id, a.App, a.link())
}

func turnAppOff(ctx context.Context, c *api.Client, a *appArgs) (any, error) {
	if a.AccessS != nil {
		return nil, inputf("turn_app_off takes no access_s")
	}
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	return c.TurnAppOff(ctx, id, a.App)
}

func showApp(ctx context.Context, c *api.Client, a *appArgs) (any, error) {
	if a.AccessS != nil {
		return nil, inputf("show_app takes no access_s")
	}
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	return c.ShowApp(ctx, id, a.App)
}

func openApp(ctx context.Context, c *api.Client, a *appArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	return c.LinkApp(ctx, id, a.App, a.link())
}

func setNetwork(ctx context.Context, c *api.Client, a *networkArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	return c.UpdateMachine(ctx, id, api.MachineUpdate{Network: a.Network})
}

// checkNetwork is the thin client's own guard on a policy before the call (the API checks it fully).
func checkNetwork(n *api.Network) error {
	if n == nil {
		return nil
	}
	switch n.Internet {
	case "open", "closed", "allowed":
	default:
		return inputf("network.internet is open, closed or allowed")
	}
	if n.Internet != "allowed" && len(n.Allow) > 0 {
		return inputf("network.allow is only for internet allowed")
	}
	return nil
}

type noArgs struct{}

type newAppArgs struct {
	App string `json:"app"`
	On  *bool  `json:"on"`
}

func (a *newAppArgs) check() error {
	if a.On == nil {
		return inputf("on says true or false")
	}
	if !api.ValidAppName(a.App) {
		return inputf("app is an app's name, as list_new_machine_apps gives it, such as codex")
	}
	return nil
}

func listNewMachineApps(ctx context.Context, c *api.Client, _ *noArgs) (any, error) {
	apps, err := c.ListAccountApps(ctx)
	if err != nil {
		return nil, err
	}
	if apps == nil {
		apps = []api.AccountApp{}
	}
	return map[string]any{"object": "list", "data": apps}, nil
}

func setNewMachineApp(ctx context.Context, c *api.Client, a *newAppArgs) (any, error) {
	return c.SetAccountApp(ctx, a.App, *a.On)
}

func listRegions(ctx context.Context, c *api.Client, _ *noArgs) (any, error) {
	list, err := c.Regions(ctx)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []api.Region{}
	}
	return struct {
		Object string       `json:"object"`
		Data   []api.Region `json:"data"`
	}{"list", list}, nil
}

// list_sizes: GET /v1/sizes as it is, each product's list its own; a list the API leaves out given as an empty one.
func listSizes(ctx context.Context, c *api.Client, _ *noArgs) (any, error) {
	list, err := c.Sizes(ctx)
	if err != nil {
		return nil, err
	}
	if list.Data == nil {
		list.Data = []api.MachineSize{}
	}
	if list.Deploy == nil {
		list.Deploy = []api.DeployPrice{}
	}
	return list, nil
}

func whoami(ctx context.Context, c *api.Client, _ *noArgs) (any, error) { return c.Me(ctx) }

// What each product lets agents do in the account, as the API answers it: the hosted server's get_rules says the same.
func getRules(ctx context.Context, c *api.Client, _ *noArgs) (any, error) { return c.GetRules(ctx) }

// A place a person works in, as list_workspaces says it: their own account, or an organisation they are in. The hosted server
// says the same.
type workspace struct {
	ID           string `json:"id"`
	Object       string `json:"object"`
	Kind         string `json:"kind"` // person or org
	Name         string `json:"name"`
	Role         string `json:"role"`
	People       *int   `json:"people,omitempty"`
	KeyWorksHere bool   `json:"key_works_here"`
}

// What list_workspaces says with a key made in an organisation.
const workspacesOrgKey = "This key was made in an organisation and works there alone: what else its person is in is theirs to " +
	"see, with a key of their own account."

func listWorkspaces(ctx context.Context, c *api.Client, _ *noArgs) (any, error) {
	me, err := c.Me(ctx)
	if err != nil {
		return nil, err
	}
	here := workspace{ID: me.Account.ID, Object: "workspace", Kind: api.AccountPerson, Name: me.Account.Name, Role: me.Role, KeyWorksHere: true}
	if me.InOrg() {
		here.Kind = api.AccountOrg
		return map[string]any{"object": "list", "data": []workspace{here}, "next": nil, "note": workspacesOrgKey}, nil
	}
	orgs, err := c.Orgs(ctx)
	if err != nil {
		return nil, err
	}
	all := []workspace{here}
	for _, o := range orgs {
		people := o.People
		all = append(all, workspace{ID: o.ID, Object: "workspace", Kind: api.AccountOrg, Name: o.Name, Role: o.Role, People: &people})
	}
	return api.Page[workspace]{Object: "list", Data: all}, nil
}

// What tells this server to read the docs from anywhere but their own address.
const envDocsURL = "WHEELMACHINE_DOCS_URL"

// theDocs is the docs as search_docs reads them (docs.go), made when first needed, with a copy kept in this computer's cache
// folder for the next time this server starts. Its log goes where this server's does.
var theDocs = sync.OnceValue(func() *docsCopy {
	site := os.Getenv(envDocsURL)
	if site == "" {
		site = docsPublic
	}
	kept := ""
	if dir, err := os.UserCacheDir(); err == nil {
		kept = filepath.Join(dir, "wheelmachine", "docs-pages.json")
	}
	return newDocsCopy(site, kept, "wm-mcp/"+api.Version, log.New(os.Stderr, "wm-mcp: ", log.LstdFlags).Printf)
})

func searchDocs(ctx context.Context, _ *api.Client, a *docsArgs) (any, error) {
	return theDocs().answer(ctx, a)
}

// A picture and what is said of it, as a tool's value: an image block, and the rest of the answer in words beside it.
type pictured struct {
	said  any
	image content
}

// What a tool says of a picture beside it: everything but its bytes, which are the picture itself.
type pictureSaid struct {
	Done   *int    `json:"done,omitempty"`
	Width  int     `json:"width"`
	Height int     `json:"height"`
	Scale  float64 `json:"scale"`
	Format string  `json:"format"`
}

func pictureOf(p *api.ScreenPicture, done *int) *pictured {
	mime := "image/png"
	if p.Format == "jpeg" {
		mime = "image/jpeg"
	}
	return &pictured{said: pictureSaid{Done: done, Width: p.Width, Height: p.Height, Scale: p.Scale, Format: p.Format},
		image: content{Type: "image", Data: p.DataBase64, MimeType: mime}}
}

type screenshotArgs struct {
	Machine string   `json:"machine"`
	Scale   *float64 `json:"scale"`
	Format  string   `json:"format"`
	Region  *struct {
		X *int `json:"x"`
		Y *int `json:"y"`
		W *int `json:"w"`
		H *int `json:"h"`
	} `json:"region"`
}

func (a *screenshotArgs) check() error {
	if err := needMachine(a.Machine); err != nil {
		return err
	}
	if a.Format != "" && a.Format != "png" && a.Format != "jpeg" {
		return inputf("format is png or jpeg")
	}
	return nil
}

func takeScreenshot(ctx context.Context, c *api.Client, a *screenshotArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	p := api.ScreenPictureParams{Format: a.Format}
	if a.Scale != nil {
		p.Scale = *a.Scale
	}
	if a.Region != nil {
		p.Region = &api.ScreenRegion{}
		for _, field := range []struct {
			from *int
			to   *int
		}{{a.Region.X, &p.Region.X}, {a.Region.Y, &p.Region.Y}, {a.Region.W, &p.Region.W}, {a.Region.H, &p.Region.H}} {
			if field.from != nil {
				*field.to = *field.from
			}
		}
	}
	pic, err := c.TakeScreenPicture(ctx, id, p)
	if err != nil {
		return nil, err
	}
	return pictureOf(pic, nil), nil
}

type useScreenArgs struct {
	Machine        string             `json:"machine"`
	Actions        []api.ScreenAction `json:"actions"`
	Scale          *float64           `json:"scale"`
	ThenScreenshot bool               `json:"then_screenshot"`
	SettleMS       *int               `json:"settle_ms"`
}

func (a *useScreenArgs) check() error {
	if err := needMachine(a.Machine); err != nil {
		return err
	}
	if len(a.Actions) == 0 || len(a.Actions) > 64 {
		return inputf("actions holds 1 to 64 actions")
	}
	return nil
}

func useScreen(ctx context.Context, c *api.Client, a *useScreenArgs) (any, error) {
	id, err := c.FindMachine(ctx, a.Machine)
	if err != nil {
		return nil, err
	}
	done, err := c.WorkScreen(ctx, id, api.ScreenActions{Actions: a.Actions, Scale: a.Scale, Picture: a.ThenScreenshot, SettleMS: a.SettleMS})
	if err != nil {
		return nil, err
	}
	if done.Picture == nil {
		return map[string]int{"done": done.Done}, nil
	}
	return pictureOf(done.Picture, &done.Done), nil
}
