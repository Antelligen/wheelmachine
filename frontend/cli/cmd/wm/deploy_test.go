package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// "machine" as a word of its own, or a machine's id: what is said of a deployment holds neither (the wheelmachine.ai of
// its address is no such word).
var machineWord = regexp.MustCompile(`(?i)\bmachines?\b|\bm_[0-9a-z]`)

func fastDeploy(t *testing.T) {
	t.Helper()
	was := deployPollEvery
	deployPollEvery = time.Millisecond
	t.Cleanup(func() { deployPollEvery = was })
}

func aFolder(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "My Shop")
	for name, text := range map[string]string{"package.json": `{"scripts":{"start":"node ."}}`, "index.js": "1", ".env": "S=1", "node_modules/x/a.js": "2", "lib/b.js": "3"} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Until Deploy opens, wm's help says nothing of it, and each of its own commands says it is not open yet.
func TestHelpOffersDeployOnlyOnceItOpens(t *testing.T) {
	if api.DeployOpen {
		t.Skip("Deploy is open")
	}
	h := newHarness(t)
	if r := h.wm("", "-h").must(t, 0); strings.Contains(strings.ToLower(r.stdout), "deploy") {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "help").must(t, 0); strings.Contains(strings.ToLower(r.stdout), "deploy") {
		t.Fatalf("%s", r.stdout)
	}
	for _, args := range [][]string{{"deploy", "-h"}, {"deployments", "-h"}, {"deployments", "ls", "-h"}, {"help", "deploy"}} {
		if r := h.wm("", args...).must(t, 0); !strings.Contains(r.stdout, "Not open yet") {
			t.Fatalf("%v:\n%s", args, r.stdout)
		}
	}
}

// Once Deploy is open, wm's help lists its commands in the column the others are in: a name too long for it has its
// words on the next line.
func TestHelpListsDeploysCommandsInTheColumnOfTheRest(t *testing.T) {
	if !api.DeployOpen {
		t.Skip("Deploy is not open")
	}
	h := newHarness(t)
	out := h.wm("", "-h").must(t, 0).stdout
	at := strings.Index(out, "list, make, pause")
	_, part, _ := strings.Cut(out, "\nDeploy:\n")
	part, _, _ = strings.Cut(part, "\n\n")
	if at < 0 || part == "" {
		t.Fatalf("%s", out)
	}
	// (the column of the machines' first line)
	col := at - (strings.LastIndex(out[:at], "\n") + 1)
	for _, line := range strings.Split(part, "\n") {
		if len(line) > col && (line[col-1] != ' ' || line[col] == ' ') {
			t.Errorf("%q is not in the column at %d", line, col)
		}
	}
}

// A deployment is no machine: what wm says of one - as it is, its JSON, the help of every command of Deploy - names no
// machine and no machine's id. (A team's machine types keep their name, and its JSON the name of a run's first step,
// "step": "machine", which wm says as "prepare".)
func TestADeploymentIsNoMachine(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	said := map[string]string{}
	runs := [][]string{{"deployments", "get", "shop"}, {"deployments", "get", "shop", "--json"}, {"deployments", "ls", "--json"},
		{"deploy", "-h"}, {"deployments", "-h"}, {"deployments", "domains", "-h"}}
	for name := range deploymentCommands {
		runs = append(runs, []string{"deployments", name, "-h"})
	}
	for name := range domainCommands {
		runs = append(runs, []string{"deployments", "domains", name, "-h"})
	}
	runs = append(runs, []string{"deployments", "chats", "-h"})
	for name := range chatCommands {
		runs = append(runs, []string{"deployments", "chats", name, "-h"})
	}
	for _, args := range runs {
		r := h.wm("", args...).must(t, 0)
		said[strings.Join(args, " ")] = r.stdout + r.stderr
	}
	for args, out := range said {
		out = strings.ReplaceAll(strings.Join(strings.Fields(out), " "), `"step": "machine"`, "")
		if machineWord.MatchString(strings.ReplaceAll(out, "machine type", "")) {
			t.Errorf("wm %s:\n%s", args, out)
		}
	}
	if !strings.Contains(said["deployments get shop"], "Port:") || !strings.Contains(said["deployments get shop --json"], `"id": "dep_`) {
		t.Fatalf("%v", said)
	}
}

func TestDeploySaysItIsNotOpen(t *testing.T) {
	h := newHarness(t)
	h.api.Deploy.Closed = true
	r := h.wm("", "deployments", "ls").must(t, 1)
	if !strings.Contains(r.stderr, "Deploy is not open yet") {
		t.Fatalf("%s", r.stderr)
	}
	r = h.wm("", "deploy", "https://github.com/acme/shop").must(t, 1)
	if !strings.Contains(r.stderr, "Deploy is not open yet") {
		t.Fatalf("%s", r.stderr)
	}
	// said before a folder is packed, or anything is said of it
	r = h.wm("", "deploy", aFolder(t)).must(t, 1)
	if !strings.Contains(r.stderr, "Deploy is not open yet") || strings.Contains(r.stderr, "Left out") || strings.Contains(r.stderr, "What goes") {
		t.Fatalf("%s", r.stderr)
	}
	r = h.wm("", "deployments", "redeploy", "dep_01jb2xk3n4p5q6r7s8t9v0w1x2", "--files", aFolder(t)).must(t, 1)
	if !strings.Contains(r.stderr, "Deploy is not open yet") || strings.Contains(r.stderr, "Left out") || strings.Contains(r.stderr, "What goes") {
		t.Fatalf("%s", r.stderr)
	}
}

func TestDeployingAFolderSendsItWithoutWhatStaysHere(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	r := h.wm("", "deploy", aFolder(t)).must(t, 0)
	asked := h.api.DeployAsked()
	if len(asked) != 1 {
		t.Fatalf("%+v", asked)
	}
	a := asked[0]
	if !a.Source.Upload || a.Name != "my-shop" || a.Build != "npm ci" || a.Start != "npm start" || a.Port != 3000 {
		t.Fatalf("%+v", a)
	}
	var d api.Deployment
	if j := h.wm("", "deployments", "get", "my-shop", "--json").must(t, 0); json.Unmarshal([]byte(j.stdout), &d) != nil {
		t.Fatalf("%s", j.stdout)
	}
	sent := h.api.DeployFiles(d.ID)
	if !slices.Contains(sent, "index.js") || !slices.Contains(sent, "lib/b.js") || slices.Contains(sent, ".env") || slices.Contains(sent, "node_modules/x/a.js") {
		t.Fatalf("%v", sent)
	}
	if !strings.Contains(r.stderr, "Left out: .env, node_modules/") || !strings.Contains(r.stderr, "Start: npm start") || !strings.Contains(r.stderr, "Building...") {
		t.Fatalf("%s", r.stderr)
	}
	if !strings.Contains(r.stdout, "live") || !strings.Contains(r.stdout, ".run.wheelmachine.ai") {
		t.Fatalf("%s", r.stdout)
	}
}

func TestDeployingTheFolderHereIsTheDefault(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	t.Chdir(aFolder(t))
	// (nobody here to be asked: the folder you happen to be in goes only when that is said)
	if r := h.wm("", "deploy", "-q").must(t, 2); !strings.Contains(r.stderr, "--yes") || len(h.api.DeployAsked()) != 0 {
		t.Fatalf("%s", r.stderr)
	}
	h.wm("", "deploy", "-q", "--yes").must(t, 0)
	if asked := h.api.DeployAsked(); len(asked) != 1 || !asked[0].Source.Upload {
		t.Fatalf("%+v", asked)
	}
}

func TestDeployingTwiceMakesOneDeployment(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	dir := aFolder(t)
	t.Chdir(dir)
	h.wm("", "deploy", "--yes").must(t, 0)
	r := h.wm("", "deploy", "--yes").must(t, 2)
	if !strings.Contains(r.stderr, "my-shop") || !strings.Contains(r.stderr, "wm deployments redeploy dep_") || !strings.Contains(r.stderr, "wm deployments set dep_") || !strings.Contains(r.stderr, "--files") || !strings.Contains(r.stderr, "--name") {
		t.Fatalf("%s", r.stderr)
	}
	if asked := h.api.DeployAsked(); len(asked) != 1 {
		t.Fatalf("%+v", asked)
	}
	// and in any case, and of a repository or an address by the name it would get
	h.wm("", "deploy", "--yes", "--name", "MY-SHOP").must(t, 2)
	h.wm("", "deploy", "https://github.com/acme/shop.git").must(t, 0)
	if r := h.wm("", "deploy", "https://github.com/other/shop").must(t, 2); strings.Contains(r.stderr, "--files") {
		t.Fatalf("%s", r.stderr)
	}
	// another name is another deployment
	h.wm("", "deploy", "--yes", "--name", "second").must(t, 0)
	if asked := h.api.DeployAsked(); len(asked) != 3 {
		t.Fatalf("%+v", asked)
	}
}

// From the moment a deployment is made its id is said, whatever goes wrong next and whatever was asked, and trying again
// is pointed at it: never a second deployment, charged, for the same app.
func TestADeploymentMadeIsNeverLost(t *testing.T) {
	fastDeploy(t)
	dir := aFolder(t)
	h := newHarness(t)
	h.api.Refuse = func(q *http.Request) *fakeapi.Refusal {
		if q.Method == http.MethodPut {
			return &fakeapi.Refusal{Status: 400, Code: "invalid_request", Detail: "the files are not a tar archive"}
		}
		return nil
	}
	for _, flags := range [][]string{{}, {"-q"}, {"--json"}} {
		r := h.wm("", append([]string{"deploy", dir, "--name", "shop-" + strconv.Itoa(len(flags)+len(strings.Join(flags, "")))}, flags...)...).must(t, 1)
		if !strings.Contains(r.stderr, "Made shop-") || !strings.Contains(r.stderr, "the files are not a tar archive") || !strings.Contains(r.stderr, "is made and waits for its files: wm deployments redeploy dep_") {
			t.Fatalf("%v: %s", flags, r.stderr)
		}
	}
	h.api.Refuse = nil
	made := len(h.api.DeployAsked())
	r := h.wm("", "deploy", dir, "--name", "shop-0").must(t, 2)
	if !strings.Contains(r.stderr, "wm deployments redeploy dep_") || len(h.api.DeployAsked()) != made {
		t.Fatalf("%s", r.stderr)
	}
	// what it says to do then works
	h.wm("", "deployments", "redeploy", "shop-0", "--files", dir).must(t, 0)

	// following it goes wrong
	h = newHarness(t)
	h.api.Refuse = func(q *http.Request) *fakeapi.Refusal {
		if q.Method == http.MethodGet && strings.HasPrefix(q.URL.Path, "/v1/deployments/dep_") {
			return &fakeapi.Refusal{Status: 400, Code: "invalid_request", Detail: "no"}
		}
		return nil
	}
	r = h.wm("", "deploy", "https://github.com/acme/shop").must(t, 1)
	if !strings.Contains(r.stderr, "is made: wm deployments get dep_") {
		t.Fatalf("%s", r.stderr)
	}
}

// A deploy waiting to start - busy just now - says so once, as it begins to wait, in the API's own words - and goes on by itself,
// saying each step after; a program reading it is told what it waits for.
func TestADeployWaitingToStartSaysSoOnceAndGoesOnByItself(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.api.Deploy.RoomAfter = 3
	r := h.wm("", "deploy", "https://github.com/acme/shop").must(t, 0)
	const said = "Waiting to start. Busy just now. It starts by itself as soon as it can."
	if strings.Count(r.stderr, said) != 1 || strings.Index(r.stderr, said) > strings.Index(r.stderr, "Building...") ||
		strings.Count(r.stderr, "Getting ready...") != 1 || machineWord.MatchString(r.stderr) {
		t.Fatalf("%s", r.stderr)
	}
	// (asked not to wait, as it waits: its run says so to a program, and to a person as what it waits for now)
	h = newHarness(t)
	h.api.Deploy.RoomAfter = 1 << 30
	id := strings.TrimSpace(h.wm("", "deploy", "https://github.com/acme/shop", "--no-wait", "-q").must(t, 0).stdout)
	var d api.Deployment
	if err := json.Unmarshal([]byte(h.wm("", "deployments", "get", id, "--json").must(t, 0).stdout), &d); err != nil {
		t.Fatal(err)
	}
	if d.Run == nil || d.Run.WaitingFor == nil || *d.Run.WaitingFor != "room" {
		t.Fatalf("%+v", d.Run)
	}
	if out := h.wm("", "deployments", "get", id).must(t, 0).stdout; !strings.Contains(out, "Busy just now. It starts by itself as soon as it can.") {
		t.Fatalf("%s", out)
	}
}

// Files wait until it is ready for them, rather than go all the way to be refused; and once they have gone, nobody is told
// the run waits for them.
func TestFilesWaitUntilItIsReady(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.api.Deploy.FilesAfter = 3
	r := h.wm("", "deploy", aFolder(t)).must(t, 0)
	if strings.Count(r.stderr, "Getting ready...") != 1 || strings.Contains(r.stderr, "Waiting for its files") || !strings.Contains(r.stderr, "Sending 3 files") ||
		machineWord.MatchString(r.stderr) {
		t.Fatalf("%s", r.stderr)
	}
	if !slices.Contains(h.api.DeployFiles(strings.TrimSpace(h.wm("", "deployments", "get", "my-shop", "-q").must(t, 0).stdout)), "index.js") {
		t.Fatal("nothing was sent")
	}
	// one that takes too long to be ready: told, with what to do
	h = newHarness(t)
	h.api.Deploy.FilesAfter = 1 << 30
	r = h.wm("", "deploy", aFolder(t), "--timeout", "5ms").must(t, 1)
	if !strings.Contains(r.stderr, "not ready for its files yet") || !strings.Contains(r.stderr, "wm deployments redeploy dep_") || machineWord.MatchString(r.stderr) {
		t.Fatalf("%s", r.stderr)
	}
	if sent := h.api.DeployFiles(strings.TrimSpace(h.wm("", "deployments", "get", "my-shop", "-q").must(t, 0).stdout)); len(sent) != 0 {
		t.Fatalf("files were sent: %v", sent)
	}
}

// What is not said is read from its files, each on its own: --start and --port say nothing of how it builds.
func TestABuildNotSaidIsRead(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--start", "go run .", "--port", "8080").must(t, 0)
	a := h.api.DeployAsked()[0]
	if a.Build != "npm ci" || a.Start != "go run ." || a.Port != 8080 {
		t.Fatalf("%+v", a)
	}
}

func TestWhatGoesIsShownFirstAndWhatStaysIsAlwaysSaid(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	dir := aFolder(t)
	r := h.wm("", "deploy", dir, "--name", "a").must(t, 0)
	if !strings.Contains(r.stderr, "What goes from "+dir+": 3 files, ") || !strings.Contains(r.stderr, "index.js, lib/ (1 file), package.json") {
		t.Fatalf("%s", r.stderr)
	}
	r = h.wm("", "deploy", dir, "--name", "b", "--json").must(t, 0)
	var d struct {
		ID      string   `json:"id"`
		LeftOut []string `json:"left_out"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &d); err != nil || !slices.Equal(d.LeftOut, []string{".env", "node_modules/"}) || d.ID == "" {
		t.Fatalf("%v %s", err, r.stdout)
	}
	r = h.wm("", "deploy", dir, "--name", "c", "-q").must(t, 0)
	if !strings.Contains(r.stderr, "Left out: .env, node_modules/") || !strings.HasPrefix(r.stdout, "dep_") || strings.Count(r.stdout, "\n") != 1 {
		t.Fatalf("%s %s", r.stdout, r.stderr)
	}
	// nothing goes, and nothing need be known of the account
	dry := newHarness(t)
	delete(dry.env, api.EnvAPIKey)
	r = dry.wm("", "deploy", dir, "--dry-run").must(t, 0)
	if !slices.Equal(lines(r.stdout), []string{"index.js", "lib/b.js", "package.json"}) || !strings.Contains(r.stderr, "Left out: .env, node_modules/") || len(dry.api.DeployAsked()) != 0 {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	r = dry.wm("", "deploy", dir, "--dry-run", "--json").must(t, 0)
	var what struct {
		Files   int      `json:"files"`
		Bytes   int64    `json:"bytes"`
		Paths   []string `json:"paths"`
		LeftOut []string `json:"left_out"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &what); err != nil || what.Files != 3 || len(what.Paths) != 3 || len(what.LeftOut) != 2 {
		t.Fatalf("%v %s", err, r.stdout)
	}
	dry.wm("", "deploy", "https://github.com/acme/shop", "--dry-run").must(t, 2)
}

func TestAFolderLeavesOutWhatItIsToldTo(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	dir := aFolder(t)
	for name, text := range map[string]string{".gitignore": "secrets.txt\ngenerated/\n", "secrets.txt": "S", "generated/a.js": "1", "old.bak": "1", "id_rsa": "K", ".npmrc": "T", "a.pem": "P"} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h.wm("", "deploy", dir, "--name", "a", "--exclude", "*.bak", "--exclude", "lib/").must(t, 0)
	sent := h.api.DeployFiles(strings.TrimSpace(h.wm("", "deployments", "get", "a", "-q").must(t, 0).stdout))
	for _, gone := range []string{"secrets.txt", "generated/a.js", "old.bak", "lib/b.js", "id_rsa", ".npmrc", "a.pem", ".env"} {
		if slices.Contains(sent, gone) {
			t.Errorf("%s went: %v", gone, sent)
		}
	}
	h.wm("", "deploy", dir, "--name", "b", "--no-gitignore").must(t, 0)
	sent = h.api.DeployFiles(strings.TrimSpace(h.wm("", "deployments", "get", "b", "-q").must(t, 0).stdout))
	if !slices.Contains(sent, "secrets.txt") || !slices.Contains(sent, "generated/a.js") || slices.Contains(sent, "id_rsa") {
		t.Fatalf("%v", sent)
	}
	// and redeploying goes by the same words
	h.wm("", "deployments", "redeploy", "a", "--files", dir, "--exclude", "index.js").must(t, 0)
	sent = h.api.DeployFiles(strings.TrimSpace(h.wm("", "deployments", "get", "a", "-q").must(t, 0).stdout))
	if slices.Contains(sent, "index.js") || !slices.Contains(sent, "lib/b.js") {
		t.Fatalf("%v", sent)
	}
	h.wm("", "deployments", "redeploy", "a", "--exclude", "index.js").must(t, 2)
	h.wm("", "deploy", "https://github.com/acme/shop", "--exclude", "x").must(t, 2)
}

func TestAHomeFolderOrAFolderOfSettingsIsNotSent(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	home := h.env["HOME"]
	settings := filepath.Join(h.env["XDG_CONFIG_HOME"], "wheelmachine")
	for _, dir := range []string{home, filepath.Join(home, ".ssh"), settings} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"deploy", dir, "--yes"}, {"deployments", "redeploy", "x", "--files", dir, "--yes"}, {"deploy", dir, "--dry-run"}} {
			if r := h.wm("", args...).must(t, 2); !strings.Contains(r.stderr, dir) {
				t.Fatalf("%v: %s", args, r.stderr)
			}
		}
	}
	t.Chdir(home)
	if r := h.wm("", "deploy", "--yes").must(t, 2); !strings.Contains(r.stderr, "home folder") {
		t.Fatalf("%s", r.stderr)
	}
	if asked := h.api.DeployAsked(); len(asked) != 0 {
		t.Fatalf("%+v", asked)
	}
}

func TestAFolderNamedByALinkIsSent(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(aFolder(t), link); err != nil {
		t.Fatal(err)
	}
	h.wm("", "deploy", link).must(t, 0)
	if !slices.Contains(h.api.DeployFiles(strings.TrimSpace(h.wm("", "deployments", "get", "link", "-q").must(t, 0).stdout)), "index.js") {
		t.Fatal("nothing went")
	}
}

// What an app wrote, or a repository suggests, goes to a terminal without what the terminal would act on.
func TestEscapeSequencesAreNotPassedOn(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.api.Deploy.Guess.Start = "npm start \x1b]52;c;QUJD\x07\x1b[31m!"
	h.api.Deploy.Log = "one\x1b[2J\r\ntwo\x1b]0;title\x07\x9b\tthree"
	r := h.wm("", "deploy", "https://github.com/acme/shop").must(t, 0)
	if strings.Contains(r.stderr, "\x1b") || !strings.Contains(r.stderr, "Start: npm start !") {
		t.Fatalf("%q", r.stderr)
	}
	r = h.wm("", "deployments", "logs", "shop").must(t, 0)
	if strings.Contains(r.stdout, "\x1b") || strings.Contains(r.stdout, "\x9b") || !strings.HasPrefix(r.stdout, "one\ntwo") || !strings.Contains(r.stdout, "\tthree\n") {
		t.Fatalf("%q", r.stdout)
	}
	// --json has it as it is, escaped by JSON
	r = h.wm("", "deployments", "logs", "shop", "--json").must(t, 0)
	if strings.Contains(r.stdout, "\x1b") || !strings.Contains(r.stdout, `\u001b[2J`) {
		t.Fatalf("%q", r.stdout)
	}
}

// --follow prints an app's lines as they come, from its last ones, each with its time and what it wrote to stderr on stderr,
// asking from where each answer ended, until the app is not running; --stream asks for one stream, --json gives each line
// as it is, one a line.
func TestAnAppsLinesAreFollowed(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	at := time.Date(2026, 11, 14, 10, 18, 2, 114e6, time.UTC)
	out, errs := "stdout", "stderr"
	h.api.Deploy.Lines = []api.DeployLogLine{
		{At: &at, Stream: &out, Instance: 1, Text: "listening"},
		{At: &at, Stream: &errs, Instance: 1, Text: "TypeError: \x1b[31mnull"},
		{At: &at, Stream: &out, Instance: 1, Text: "GET /"},
		{Instance: 1, Text: "started before"},
	}
	h.api.Deploy.LinesEach = 2
	h.wm("", "deploy", "https://github.com/acme/shop").must(t, 0)
	r := h.wm("", "deployments", "logs", "shop", "--kind", "app", "--follow").must(t, 0)
	if r.stdout != "2026-11-14T10:18:02.114Z  listening\n2026-11-14T10:18:02.114Z  GET /\nstarted before\n" ||
		!strings.Contains(r.stderr, "2026-11-14T10:18:02.114Z  TypeError: null\n") || !strings.Contains(r.stderr, "The app is not running.") {
		t.Fatalf("%q %q", r.stdout, r.stderr)
	}
	var since []string
	for _, req := range h.api.Requests() {
		if strings.HasSuffix(req.Path, "/logs") && req.Query.Get("kind") == "app" && req.Query.Has("since") {
			since = append(since, req.Query.Get("since"))
		}
	}
	if !slices.Equal(since, []string{"", "c_2"}) {
		t.Fatalf("asked from %q", since)
	}
	r = h.wm("", "deployments", "logs", "shop", "--kind", "app", "--follow", "--stream", "stderr", "--json").must(t, 0)
	if lines := strings.Split(strings.TrimSpace(r.stdout), "\n"); len(lines) != 1 || !strings.Contains(lines[0], `"stream":"stderr"`) ||
		!strings.Contains(lines[0], `"at":"2026-11-14T10:18:02.114Z"`) || !strings.Contains(lines[0], `\u001b[31mnull`) {
		t.Fatalf("%q", r.stdout)
	}
	for _, bad := range [][]string{{"--follow"}, {"--kind", "app", "--stream", "stderr"}, {"--kind", "app", "--follow", "--stream", "all"}} {
		h.wm("", append([]string{"deployments", "logs", "shop"}, bad...)...).must(t, 2)
	}
}

// --requests prints a deployment's request log, a line a request, oldest first - what anyone who visits it can make it say, as
// a terminal may be given it - and on stderr when some were not kept; --status and --path ask for only those; --follow asks
// again from where each answer ended; --json gives the answer as it is.
func TestADeploymentsRequestLogIsPrinted(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	at := time.Date(2026, 11, 22, 10, 0, 30, 123e6, time.UTC)
	ok, fail, one := 200, 502, 1
	h.api.Deploy.Requests = []api.DeployRequestLine{
		{At: at, Method: "GET", Path: "/cart", Status: &ok, MS: 12.44, BytesIn: 412, BytesOut: 5120, RequestID: "req_01", Instance: &one},
		{At: at, Method: "POST", Path: "/pay\x1b[2J", Status: &fail, MS: 30001, BytesIn: 2100, BytesOut: 0, RequestID: "req_02"},
	}
	h.api.Deploy.NotKept = []api.DeployRequestsNotKept{{At: at.Truncate(time.Second), Count: 50}}
	h.wm("", "deploy", "https://github.com/acme/shop").must(t, 0)
	r := h.wm("", "deployments", "logs", "shop", "--requests").must(t, 0)
	got := lines(r.stdout)
	if len(got) != 2 || !strings.HasPrefix(got[0], "2026-11-22T10:00:30.123Z  GET     200    12.4 ms") || !strings.Contains(got[0], "412 B in") ||
		!strings.Contains(got[0], "5.0 KiB out") || !strings.HasSuffix(got[0], "#1   req_01  /cart") ||
		!strings.Contains(got[1], "POST    502  30001.0 ms") || !strings.HasSuffix(got[1], "-    req_02  /pay") || strings.Contains(r.stdout, "\x1b") {
		t.Fatalf("%q", r.stdout)
	}
	if !strings.Contains(r.stderr, "50 requests not kept at 2026-11-22T10:00:30Z") {
		t.Fatalf("%q", r.stderr)
	}
	r = h.wm("", "deployments", "logs", "shop", "--requests", "--status", "5xx", "--path", "/pay").must(t, 0)
	if got := lines(r.stdout); len(got) != 1 || !strings.Contains(got[0], "req_02") {
		t.Fatalf("%q", r.stdout)
	}
	last := h.api.Requests()[len(h.api.Requests())-1]
	if last.Query.Get("kind") != "requests" || last.Query.Get("status") != "5xx" || last.Query.Get("path") != "/pay" || last.Query.Has("since") {
		t.Fatalf("asked %v", last.Query)
	}
	r = h.wm("", "deployments", "logs", "shop", "--requests", "--json").must(t, 0)
	if !strings.Contains(r.stdout, `"object": "deploy_request_lines"`) || !strings.Contains(r.stdout, `"not_kept"`) {
		t.Fatalf("%q", r.stdout)
	}
	// --follow: from where each answer ended
	h.api.Deploy.RequestsEach = 1
	was := requestsFollowAsks
	requestsFollowAsks = 3
	t.Cleanup(func() { requestsFollowAsks = was })
	r = h.wm("", "deployments", "logs", "shop", "--requests", "--follow").must(t, 0)
	if got := lines(r.stdout); len(got) != 2 || !strings.Contains(got[0], "req_01") || !strings.Contains(got[1], "req_02") {
		t.Fatalf("%q", r.stdout)
	}
	var since []string
	for _, req := range h.api.Requests() {
		if strings.HasSuffix(req.Path, "/logs") && req.Query.Get("kind") == "requests" && req.Query.Get("status") == "" {
			since = append(since, req.Query.Get("since"))
		}
	}
	if len(since) < 3 || !slices.Equal(since[len(since)-3:], []string{"", "1", "2"}) {
		t.Fatalf("asked from %q", since)
	}
	for _, bad := range [][]string{{"--requests", "--kind", "app"}, {"--requests", "--status", "6xx"}, {"--status", "5xx"}, {"--path", "/x"},
		{"--requests", "--run", "dpr_01"}} {
		h.wm("", append([]string{"deployments", "logs", "shop"}, bad...)...).must(t, 2)
	}
}

func TestASecretsValueIsNotSent(t *testing.T) {
	h := newHarness(t)
	r := h.wm("", "deploy", "https://github.com/acme/shop", "--secret", "KEY=hunter2").must(t, 2)
	if strings.Contains(r.stderr, "hunter2") || !strings.Contains(r.stderr, "not its value") {
		t.Fatalf("%s", r.stderr)
	}
	if _, asked := h.api.Last(http.MethodPost, "/v1/deployments"); asked {
		t.Fatal("it was sent")
	}
}

func TestDeployingARepositoryFindsItsConnection(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.api.Deploy.Repos = []api.DeployRepo{{Connection: "code_a", Repo: "acme/shop"}, {Connection: "code_a", Repo: "acme/both"}, {Connection: "code_b", Repo: "acme/both"}}
	h.wm("", "deploy", "acme/shop", "--branch", "main").must(t, 0)
	if a := h.api.DeployAsked()[0]; a.Source.Connection != "code_a" || a.Source.Repo != "acme/shop" || a.Branch != "main" {
		t.Fatalf("%+v", a)
	}
	r := h.wm("", "deploy", "acme/both").must(t, 2)
	if !strings.Contains(r.stderr, "code_a, code_b") {
		t.Fatalf("%s", r.stderr)
	}
	h.wm("", "deploy", "acme/both", "--connection", "code_b").must(t, 0)
	if a := h.api.DeployAsked()[1]; a.Source.Connection != "code_b" {
		t.Fatalf("%+v", a)
	}
	r = h.wm("", "deploy", "acme/none").must(t, 1)
	if !strings.Contains(r.stderr, "no repository acme/none") {
		t.Fatalf("%s", r.stderr)
	}
}

func TestDeployingAnAddressAsksNothingItWasTold(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop", "--build", "", "--start", "go run .", "--port", "8080", "--cpus", "4",
		"--secret", "A,B", "--always-on", "--region", "helsinki").must(t, 0)
	a := h.api.DeployAsked()[0]
	if a.Source.URL != "https://github.com/acme/shop" || a.Name != "shop" || a.Build != "" || a.Start != "go run ." || a.Port != 8080 || a.CPUs != 4 ||
		!slices.Equal(a.Secrets, []string{"A", "B"}) || a.KeepAwake == nil || !*a.KeepAwake || a.Region != "helsinki" {
		t.Fatalf("%+v", a)
	}
	if _, asked := h.api.Last(http.MethodPost, "/v1/deployments/detect"); asked {
		t.Fatal("it was told how it builds and starts")
	}
}

func TestDeployThatCannotReadHowItStartsAsks(t *testing.T) {
	h := newHarness(t)
	h.api.Deploy.Guess.Start = ""
	r := h.wm("", "deploy", "https://github.com/acme/shop").must(t, 2)
	if !strings.Contains(r.stderr, "--start and --port") || len(h.api.DeployAsked()) != 0 {
		t.Fatalf("%s", r.stderr)
	}
}

func TestDeployWordsItCannotUse(t *testing.T) {
	h := newHarness(t)
	for _, args := range [][]string{
		{"deploy", "./no-such"},
		{"deploy", "shop"},
		{"deploy", "a", "b"},
		{"deploy", "https://github.com/acme/shop", "--connection", "code_a"},
		{"deploy", aFolder(t), "--branch", "main"},
		{"deploy", "https://github.com/acme/shop", "--port", "70000"},
		{"deployments", "logs", "x", "--kind", "other"},
		{"deployments", "set", "x"},
		{"deployments", "set", "x", "--port", "0"},
		{"deployments", "no-such"},
	} {
		h.wm("", args...).must(t, 2)
	}
	if len(h.api.DeployAsked()) != 0 {
		t.Fatal("something was made")
	}
}

func TestADeployThatFailsSaysWhyAndExitsSo(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.api.Deploy.Fails = "the build ended with exit code 1"
	r := h.wm("", "deploy", "https://github.com/acme/shop").must(t, 1)
	if !strings.Contains(r.stdout, "failed") || !strings.Contains(r.stdout, "the build ended with exit code 1") || !strings.Contains(r.stderr, "wm deployments logs dep_") {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
}

func TestDeployWithoutWaitingAnswersAtOnce(t *testing.T) {
	h := newHarness(t)
	h.api.Deploy.Stuck = true
	r := h.wm("", "deploy", "https://github.com/acme/shop", "--no-wait", "--json").must(t, 0)
	var d api.Deployment
	if json.Unmarshal([]byte(r.stdout), &d) != nil || d.State != api.DeployBuilding || r.stderr != "" && strings.Contains(r.stderr, "Fetching") {
		t.Fatalf("%s %s", r.stdout, r.stderr)
	}
	// and one given a time says it is still going, with how to follow it
	fastDeploy(t)
	r = h.wm("", "deploy", "https://github.com/acme/other", "--timeout", "5ms").must(t, 1)
	if !strings.Contains(r.stderr, "still deploying") {
		t.Fatalf("%s", r.stderr)
	}
}

// A version's title, its steps with how long each took, and what its code is, as the API says them.
func TestARunsTitleStepsAndRuntimeAreShown(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.api.Deploy.Message, h.api.Deploy.Runtime = "Fix the cart total", "node"
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	got := h.wm("", "deployments", "get", "shop").must(t, 0).stdout
	for _, want := range []string{"Runtime:", "node", "Message:", "Fix the cart total", "Steps:", "prepare 1s"} {
		if !strings.Contains(got, want) {
			t.Fatalf("no %q in %q", want, got)
		}
	}
	runs := lines(h.wm("", "deployments", "runs", "shop").must(t, 0).stdout)
	if len(runs) != 2 || !strings.Contains(runs[0], "MESSAGE") || !strings.Contains(runs[1], "Fix the cart total") {
		t.Fatalf("%q", runs)
	}
	var d api.Deployment
	if r := h.wm("", "deployments", "get", "shop", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil || d.Runtime == nil ||
		*d.Runtime != "node" || d.Run == nil || d.Run.Message == nil || len(d.Run.Steps) == 0 || d.Run.Steps[0].EndedAt == nil {
		t.Fatalf("%s", r.stdout)
	}
	// a step that goes on, so far; one that failed, said so
	now := time.Date(2026, 11, 14, 10, 0, 0, 0, time.UTC)
	ended := now.Add(-41 * time.Second)
	steps := []api.DeployStep{{Step: "fetch", State: "done", StartedAt: now.Add(-42200 * time.Millisecond), EndedAt: &ended},
		{Step: "build", State: "working", StartedAt: ended}}
	if got := stepsTook(steps, now); got != "fetch 1.2s, build 41s so far" {
		t.Fatalf("%q", got)
	}
	steps[1].State, steps[1].EndedAt = "failed", &now
	if got := stepsTook(steps, now); got != "fetch 1.2s, build 41s, failed" {
		t.Fatalf("%q", got)
	}
}

func TestDeploymentsAreListedReadChangedAndDeleted(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.api.Deploy.Log = "built\n"
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	h.wm("", "deploy", "https://github.com/acme/blog", "--name", "blog").must(t, 0)
	got := lines(h.wm("", "deployments", "ls").must(t, 0).stdout)
	if len(got) != 3 || !strings.HasPrefix(got[0], "ID") || !strings.Contains(got[1], "blog") || !strings.Contains(got[2], "shop") {
		t.Fatalf("%q", got)
	}
	ids := lines(h.wm("", "deployments", "ls", "-q").must(t, 0).stdout)
	if len(ids) != 2 || !strings.HasPrefix(ids[0], "dep_") {
		t.Fatalf("%q", ids)
	}
	var list []api.Deployment
	if r := h.wm("", "deployments", "ls", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &list) != nil || len(list) != 2 {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "get", "shop", "-q").must(t, 0); r.stdout != ids[1]+"\n" {
		t.Fatalf("%q", r.stdout)
	}
	if r := h.wm("", "deployments", "get", "no-such").must(t, 1); !strings.Contains(r.stderr, "no-such") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "logs", "shop").must(t, 0); r.stdout != "built\n" {
		t.Fatalf("%q", r.stdout)
	}
	if _, ok := h.api.Last(http.MethodGet, "/v1/deployments/"+ids[1]+"/logs"); !ok {
		t.Fatal("no log was asked for")
	}
	r := h.wm("", "deployments", "redeploy", "shop").must(t, 0)
	if !strings.Contains(r.stdout, "live") {
		t.Fatalf("%s", r.stdout)
	}
	runs := lines(h.wm("", "deployments", "runs", "shop").must(t, 0).stdout)
	// (the live one said so, the one before it kept; each with its build's time and who began it)
	if len(runs) != 3 || !strings.Contains(runs[0], "KEPT") || !strings.Contains(runs[0], "BUILD") || !strings.Contains(runs[0], "BY") ||
		!strings.Contains(runs[1], "redeploy") || strings.Fields(runs[1])[4] != "live" || !strings.Contains(runs[1], "12s") ||
		!strings.Contains(runs[2], "first") || strings.Fields(runs[2])[4] != "yes" || !strings.Contains(runs[2], "You") {
		t.Fatalf("%q", runs)
	}
	if r := h.wm("", "deployments", "get", "shop").must(t, 0); !strings.Contains(r.stdout, "Live run") || strings.Contains(r.stdout, "Asleep") {
		t.Fatalf("%s", r.stdout)
	}
	// back to the version before, and to a run named; one that is not kept, refused as the API refuses it
	first := strings.Fields(runs[2])[0]
	if r := h.wm("", "deployments", "rollback", "shop").must(t, 0); !strings.Contains(r.stdout, "live") || !strings.Contains(r.stderr, "Putting that version in place") {
		t.Fatalf("%s %s", r.stdout, r.stderr)
	}
	if seen, ok := h.api.Last(http.MethodPost, "/v1/deployments/"+ids[1]+"/rollback"); !ok || len(seen.Body) != 0 {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	if r := h.wm("", "deployments", "rollback", "shop", "dpr_01jb2xk3n4p5q6r7s8t9v0w1x2").must(t, 1); !strings.Contains(r.stderr, "no longer kept") {
		t.Fatalf("%s", r.stderr)
	}
	h.wm("", "deployments", "rollback", "shop", first, "--no-wait").must(t, 0)
	if seen, ok := h.api.Last(http.MethodPost, "/v1/deployments/"+ids[1]+"/rollback"); !ok || !strings.Contains(string(seen.Body), first) {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	var d api.Deployment
	if r := h.wm("", "deployments", "set", "shop", "--port", "9000", "--always-on", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil || d.Port != 9000 || !d.KeepAwake {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "set", "shop", "--always-on=false", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil || d.Port != 9000 || d.KeepAwake {
		t.Fatalf("%s", r.stdout)
	}
	// rolled back by itself after 3 crashes in 10 minutes: on, said by get, and off - nothing else asked to change
	if r := h.wm("", "deployments", "set", "shop", "--auto-roll").must(t, 0); !strings.Contains(r.stdout, "Roll back by itself") {
		t.Fatalf("%s", r.stdout)
	}
	if seen, ok := h.api.Last(http.MethodPatch, "/v1/deployments/"+ids[1]); !ok || strings.TrimSpace(string(seen.Body)) != `{"auto_roll":true}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	if r := h.wm("", "deployments", "get", "shop").must(t, 0); !strings.Contains(r.stdout, "yes, after 3 crashes in 10 min") {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "set", "shop", "--auto-roll=false", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil || d.AutoRoll || d.Port != 9000 {
		t.Fatalf("%s", r.stdout)
	}
	// never kept to wait for wm deployments apply: with --stage it is refused, before anything is asked
	if r := h.wm("", "deployments", "set", "shop", "--stage", "--auto-roll").must(t, 2); !strings.Contains(r.stderr, "without --stage") {
		t.Fatalf("%s", r.stderr)
	}
	// deleted only once it is said to be
	h.wm("no\n", "deployments", "rm", "shop").must(t, 2)
	if got := lines(h.wm("", "deployments", "ls", "-q").must(t, 0).stdout); len(got) != 2 {
		t.Fatalf("%q", got)
	}
	if r := h.wm("", "deployments", "rm", "--yes", "shop", "blog").must(t, 0); len(lines(r.stdout)) != 2 {
		t.Fatalf("%q", r.stdout)
	}
	if r := h.wm("", "deployments", "ls").must(t, 0); len(lines(r.stdout)) != 1 {
		t.Fatalf("%q", r.stdout)
	}
}

// A change kept with --stage waits, and nothing of the deployment changes until wm deployments apply deploys it, all in one
// run; a setting given what is live again takes its change back, one is discarded, and one whose run fails waits again,
// saying why, its live version as it was. rm --stage deletes a deployment only at apply. Without --stage, set changes a
// deployment at once, through the route it always used.
func TestChangesWaitForApply(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	id := strings.TrimSpace(h.wm("", "deployments", "get", "shop", "-q").must(t, 0).stdout)
	portOf := func() api.Deployment {
		t.Helper()
		var d api.Deployment
		if r := h.wm("", "deployments", "get", "shop", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil {
			t.Fatalf("%s", r.stdout)
		}
		return d
	}
	r := h.wm("", "deployments", "set", "shop", "--stage", "--port", "8080", "--start", "node app.js").must(t, 0)
	if got := lines(r.stdout); len(got) != 3 || !strings.HasPrefix(got[0], "ID") || !strings.Contains(r.stdout, "port") ||
		!strings.Contains(r.stdout, "start") || !strings.Contains(got[1], "shop") || !strings.Contains(got[1], "waiting") {
		t.Fatalf("%q", got)
	}
	if d := portOf(); d.Port != 3000 || text(d.Start) == "node app.js" {
		t.Fatalf("changed before apply: %+v", d)
	}
	if _, ok := h.api.Last(http.MethodPatch, "/v1/deployments/"+id); ok {
		t.Fatal("--stage changed it at once")
	}
	// the port given what is live again: its change goes; the start command's is discarded
	h.wm("", "deployments", "set", "shop", "--stage", "--port", "3000").must(t, 0)
	var list []api.DeployChange
	if r := h.wm("", "deployments", "changes", "shop", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &list) != nil || len(list) != 1 ||
		list[0].Field == nil || *list[0].Field != "start" || list[0].State != "waiting" || list[0].Service != id {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "discard", "shop", list[0].ID).must(t, 0); r.stdout != list[0].ID+"\n" {
		t.Fatalf("%q", r.stdout)
	}
	if r := h.wm("", "deployments", "changes", "shop", "-q").must(t, 0); r.stdout != "" {
		t.Fatalf("%q", r.stdout)
	}
	if r := h.wm("", "deployments", "apply", "shop").must(t, 1); !strings.Contains(r.stderr, "Nothing waits") {
		t.Fatalf("%s", r.stderr)
	}
	// applied: one run, the change live with it
	h.wm("", "deployments", "set", "shop", "--stage", "--port", "8080").must(t, 0)
	if r := h.wm("", "deployments", "apply", "shop").must(t, 0); !strings.Contains(r.stdout, "live") {
		t.Fatalf("%s %s", r.stdout, r.stderr)
	}
	if d := portOf(); d.Port != 8080 || d.Run == nil || d.Run.Why != "changes" || d.Run.State != "live" {
		t.Fatalf("applied: %+v", d)
	}
	if r := h.wm("", "deployments", "changes", "shop", "-q").must(t, 0); r.stdout != "" {
		t.Fatalf("still waiting: %q", r.stdout)
	}
	// a run that fails: the live version as it was, the change waiting again with why
	h.api.Deploy.Fails = "It did not answer."
	h.wm("", "deployments", "set", "shop", "--stage", "--port", "9000").must(t, 0)
	h.wm("", "deployments", "apply", "shop").must(t, 1)
	h.api.Deploy.Fails = ""
	if r := h.wm("", "deployments", "changes", "shop").must(t, 0); !strings.Contains(r.stdout, "waiting") || !strings.Contains(r.stderr, "It did not answer.") {
		t.Fatalf("%s %s", r.stdout, r.stderr)
	}
	if d := portOf(); d.Port != 8080 {
		t.Fatalf("a failed run changed it: %+v", d)
	}
	// deleted only at apply
	if r := h.wm("", "deployments", "rm", "--stage", "shop").must(t, 0); r.stdout != id+"\n" {
		t.Fatalf("%q", r.stdout)
	}
	if got := h.wm("", "deployments", "ls", "-q").must(t, 0).stdout; got != id+"\n" {
		t.Fatalf("deleted before apply: %q", got)
	}
	// (asked first, as rm asks)
	if r := h.wm("", "deployments", "apply", "shop", "--no-wait").must(t, 2); !strings.Contains(r.stderr, "--yes") {
		t.Fatalf("applied a removal without asking: %s", r.stderr)
	}
	if got := h.wm("", "deployments", "ls", "-q").must(t, 0).stdout; got != id+"\n" {
		t.Fatalf("deleted without being asked: %q", got)
	}
	if r := h.wm("", "deployments", "apply", "--yes", "shop", "--no-wait").must(t, 0); !strings.Contains(r.stdout, "removed") {
		t.Fatalf("%s", r.stdout)
	}
	if got := h.wm("", "deployments", "ls", "-q").must(t, 0).stdout; got != "" {
		t.Fatalf("not deleted at apply: %q", got)
	}
	// without --stage, as it always was: at once, through PATCH /v1/deployments/{id}
	h.wm("", "deploy", "https://github.com/acme/blog", "--name", "blog").must(t, 0)
	var d api.Deployment
	if r := h.wm("", "deployments", "set", "blog", "--port", "9000", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil || d.Port != 9000 {
		t.Fatalf("%s", r.stdout)
	}
	if _, ok := h.api.Last(http.MethodPatch, "/v1/deployments/"+d.ID); !ok {
		t.Fatal("set without --stage did not change it at once")
	}
}

func TestRedeployingSendsNewFiles(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	dir := aFolder(t)
	h.wm("", "deploy", dir, "--name", "shop").must(t, 0)
	if err := os.WriteFile(filepath.Join(dir, "new.js"), []byte("4"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.wm("", "deployments", "redeploy", "shop", "--files", dir).must(t, 0)
	id := strings.TrimSpace(h.wm("", "deployments", "get", "shop", "-q").must(t, 0).stdout)
	if !slices.Contains(h.api.DeployFiles(id), "new.js") {
		t.Fatalf("%v", h.api.DeployFiles(id))
	}
}

func TestRedeployingACommitAsksForItAgain(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	const commit = "4f2a9c1e0b7d3a5c6e8f9a1b2c3d4e5f60718293"
	h.api.Deploy.Commit = commit
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	id := strings.TrimSpace(h.wm("", "deployments", "get", "shop", "-q").must(t, 0).stdout)
	h.api.Deploy.Commit = ""
	var d api.Deployment
	if r := h.wm("", "deployments", "redeploy", "shop", "--commit", commit[:7], "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil ||
		d.Run == nil || d.Run.Commit == nil || *d.Run.Commit != commit {
		t.Fatalf("%s", r.stdout)
	}
	if seen, ok := h.api.Last(http.MethodPost, "/v1/deployments/"+id+"/redeploy"); !ok || string(seen.Body) != `{"commit":"4f2a9c1"}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	// one it never ran, refused as the API refuses it; and never with a folder
	if r := h.wm("", "deployments", "redeploy", "shop", "--commit", "0123456789abcdef").must(t, 1); !strings.Contains(r.stderr, "is not one this deployment has deployed") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "redeploy", "shop", "--commit", commit, "--files", aFolder(t)).must(t, 2); !strings.Contains(r.stderr, "not both") {
		t.Fatalf("%s", r.stderr)
	}
	// a commit left blank is refused, never taken for its branch
	for _, blank := range []string{"", "   "} {
		if r := h.wm("", "deployments", "redeploy", "shop", "--commit", blank).must(t, 2); !strings.Contains(r.stderr, "leave it out") {
			t.Fatalf("%q: %s", blank, r.stderr)
		}
	}
	// and with none, nothing is sent: its branch as it is now
	h.wm("", "deployments", "redeploy", "shop").must(t, 0)
	if seen, ok := h.api.Last(http.MethodPost, "/v1/deployments/"+id+"/redeploy"); !ok || len(seen.Body) != 0 {
		t.Fatalf("%v %q", ok, seen.Body)
	}
}

func TestAGitLabDeploymentsWebhookIsReadAndGivenANewToken(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.api.Deploy.Repos = []api.DeployRepo{{Connection: "code_g", Provider: "gitlab", Repo: "team/core"}, {Connection: "code_h", Provider: "github", Repo: "acme/shop"}}
	h.wm("", "deploy", "team/core", "--name", "core").must(t, 0)
	h.wm("", "deploy", "acme/shop", "--name", "shop").must(t, 0)
	id := strings.TrimSpace(h.wm("", "deployments", "get", "core", "-q").must(t, 0).stdout)
	r := h.wm("", "deployments", "push-hook", "core").must(t, 0)
	if !strings.Contains(r.stdout, "https://api.wheelmachine.ai/v1/webhooks/gitlab/"+id) || !strings.Contains(r.stdout, "Token:") {
		t.Fatalf("%s", r.stdout)
	}
	token := strings.TrimSpace(h.wm("", "deployments", "push-hook", "core", "-q").must(t, 0).stdout)
	// a new one: asked of the API, and said with what to do with it
	r = h.wm("", "deployments", "push-hook", "core", "--new").must(t, 0)
	if _, ok := h.api.Last(http.MethodPost, "/v1/deployments/"+id+"/push-hook"); !ok || strings.Contains(r.stdout, token) || !strings.Contains(r.stderr, "GitLab") {
		t.Fatalf("%s %s", r.stdout, r.stderr)
	}
	var hook api.DeployPushHook
	if r := h.wm("", "deployments", "push-hook", "core", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &hook) != nil || hook.Token == "" || hook.Token == token {
		t.Fatalf("%s", r.stdout)
	}
	// none for a repository on GitHub, which sends its own pushes; and never in what is said of a deployment
	if r := h.wm("", "deployments", "push-hook", "shop").must(t, 1); !strings.Contains(r.stderr, "no webhook") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "get", "core", "--json").must(t, 0); strings.Contains(r.stdout, hook.Token) || strings.Contains(r.stdout, "push_hook") {
		t.Fatalf("%s", r.stdout)
	}
}

func TestTheRepositoriesThatCanBeDeployedAreListed(t *testing.T) {
	h := newHarness(t)
	h.api.Deploy.Repos = []api.DeployRepo{{Connection: "code_a", Provider: "github", Repo: "acme/shop", Shared: true}, {Connection: "code_b", Provider: "gitlab", Repo: "acme/blog"}}
	got := lines(h.wm("", "deployments", "repos").must(t, 0).stdout)
	if len(got) != 3 || !strings.Contains(got[1], "acme/shop") || !strings.HasSuffix(got[1], "yes") || !strings.HasSuffix(got[2], "no") {
		t.Fatalf("%q", got)
	}
	if got := lines(h.wm("", "deployments", "repos", "--connection", "code_b", "-q").must(t, 0).stdout); len(got) != 1 || got[0] != "acme/blog" {
		t.Fatalf("%q", got)
	}
}

// wm deployments activity says who did what and how it went, the newest first; people's or agents' alone, a search and one
// project's, as asked of the API; and a wrong --who before anything is asked.
func TestDeploymentsActivitySaysWhoDidWhat(t *testing.T) {
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop.git").must(t, 0)
	h.wm("", "deploy", "https://github.com/acme/api").must(t, 0)
	out := lines(h.wm("", "deployments", "activity").must(t, 0).stdout)
	if len(out) != 3 || !strings.Contains(out[0], "RESULT") || !strings.Contains(out[1], "Deployed api") || !strings.Contains(out[1], "You") ||
		!strings.Contains(out[2], "Deployed shop") || !strings.Contains(out[2], "Deploying 0%") {
		t.Fatalf("%q", out)
	}
	if seen, ok := h.api.Last(http.MethodGet, "/v1/deploy/activity"); !ok || seen.Query.Get("limit") != "50" || seen.Query.Has("who") {
		t.Fatalf("%v %v", ok, seen.Query)
	}
	if out := lines(h.wm("", "deployments", "activity", "--who", "agents").must(t, 0).stdout); len(out) != 1 {
		t.Fatalf("agents: %q", out)
	}
	h.wm("", "deployments", "activity", "--search", "SHOP", "--project", "dpj_1", "--limit", "1").must(t, 0)
	if seen, _ := h.api.Last(http.MethodGet, "/v1/deploy/activity"); seen.Query.Get("search") != "SHOP" || seen.Query.Get("project") != "dpj_1" ||
		seen.Query.Get("limit") != "1" {
		t.Fatalf("%v", seen.Query)
	}
	if r := h.wm("", "deployments", "activity", "--who", "robots").must(t, 2); !strings.Contains(r.stderr, "--who") {
		t.Fatalf("%s", r.stderr)
	}
}

// A template is deployed by its id alone: its files, how it builds and starts and its name are the API's to give, so nothing of
// them is sent and nothing is read first - but what is said here, which goes as said. It is not made twice under its name.
func TestATemplateIsDeployedByItsID(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	r := h.wm("", "deploy", "--template", "nextjs").must(t, 0)
	asked := h.api.DeployAsked()
	if len(asked) != 1 || asked[0].Template != "nextjs" || asked[0].Source != (api.DeploySourceCreate{}) || asked[0].Name != "" ||
		asked[0].Build != "" || asked[0].Start != "" || asked[0].Port != 0 {
		t.Fatalf("%+v", asked)
	}
	if _, read := h.api.Last(http.MethodPost, "/v1/deployments/detect"); read {
		t.Fatal("a template's files were read for how it builds")
	}
	for _, want := range []string{"next-app", "Template:", "nextjs", "Framework:", "next", "live"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q in %s", want, r.stdout)
		}
	}
	// its name taken already: refused before anything is made
	if r := h.wm("", "deploy", "--template", "nextjs").must(t, 2); !strings.Contains(r.stderr, "next-app") || !strings.Contains(r.stderr, "--name") {
		t.Fatalf("%s", r.stderr)
	}
	h.wm("", "deploy", "--template", "go", "--name", "api", "--start", "./app --quiet", "--port", "9000", "--build", "go build -o app .").must(t, 0)
	if a := h.api.DeployAsked()[1]; a.Template != "go" || a.Name != "api" || a.Start != "./app --quiet" || a.Port != 9000 || a.Build != "go build -o app ." {
		t.Fatalf("%+v", a)
	}
	// one there is not, and one that opens later, in the API's words
	if r := h.wm("", "deploy", "--template", "rails").must(t, 1); !strings.Contains(r.stderr, "there is no template rails") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deploy", "--template", "mysql").must(t, 1); !strings.Contains(r.stderr, "MySQL opens later: it needs a private network between services.") {
		t.Fatalf("%s", r.stderr)
	}
	if len(h.api.DeployAsked()) != 2 {
		t.Fatalf("%+v", h.api.DeployAsked())
	}
}

func TestATemplateTakesNothingOfAFolderOrARepository(t *testing.T) {
	h := newHarness(t)
	for _, args := range [][]string{
		{"deploy", "--template", "nextjs", "acme/shop"},
		{"deploy", "--template", "nextjs", "."},
		{"deploy", "--template", "nextjs", "--branch", "main"},
		{"deploy", "--template", "nextjs", "--connection", "code_a"},
		{"deploy", "--template", "nextjs", "--previews"},
		{"deploy", "--template", "nextjs", "--exclude", "*.log"},
		{"deploy", "--template", "nextjs", "--dry-run"},
		{"deploy", "--template", "nextjs", "--start", " "},
		{"deploy", "--template", "nextjs", "--build", ""},
	} {
		h.wm("", args...).must(t, 2)
	}
	if len(h.api.DeployAsked()) != 0 {
		t.Fatal("something was made")
	}
}

// The templates are listed in the API's order: those that open later say why, and one of several services names them.
func TestTheTemplatesAreListed(t *testing.T) {
	h := newHarness(t)
	got := lines(h.wm("", "deployments", "templates").must(t, 0).stdout)
	if len(got) != 5 || !strings.Contains(got[0], "CATEGORY") || !strings.HasPrefix(got[1], "nextjs") || !strings.HasSuffix(got[1], "yes") ||
		!strings.HasPrefix(got[3], "next-go-api") || !strings.HasSuffix(got[3], "yes, as a project of web and api") ||
		!strings.HasPrefix(got[4], "mysql") || !strings.HasSuffix(got[4], "opens later: needs a private network between services") {
		t.Fatalf("%q", got)
	}
	if got := lines(h.wm("", "deployments", "templates", "-q").must(t, 0).stdout); !slices.Equal(got, []string{"nextjs", "go", "next-go-api", "mysql"}) {
		t.Fatalf("%q", got)
	}
	var list []api.DeployTemplate
	if r := h.wm("", "deployments", "templates", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &list) != nil || len(list) != 4 ||
		list[0].Port == nil || *list[0].Port != 3000 || len(list[0].Services) != 0 || len(list[2].Services) != 2 || !list[2].Available ||
		list[3].Available || list[3].OpensLater == nil {
		t.Fatalf("%s", r.stdout)
	}
	h.wm("", "deployments", "templates", "x").must(t, 2)
}

// wm deployments metrics says a line a step counted - the steps before its first minute left out - with its requests, its
// app's errors, its answers of 400 to 499 and its errors' share, those answered in its app's place, its reply times, the data
// in and out, and what its files take; its disk's size after them, and each version that went live; the range asked of the
// API; a wrong range refused before anything is asked.
func TestDeploymentsMetricsSaysEachStepCounted(t *testing.T) {
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop.git").must(t, 0)
	id := strings.TrimSpace(h.wm("", "deployments", "get", "shop", "-q").must(t, 0).stdout)
	r := h.wm("", "deployments", "metrics", "shop").must(t, 0)
	out := lines(r.stdout)
	if len(out) != 3 || !strings.Contains(out[0], "REQUESTS") || !strings.Contains(out[0], "P95") || !strings.Contains(out[0], "CPU") ||
		!strings.Contains(out[0], "MEMORY") || !strings.Contains(out[2], "12") || !strings.Contains(out[2], "39 ms") ||
		!strings.Contains(out[2], "5.2 KiB") || !strings.Contains(out[2], "34.5%") || !strings.Contains(out[2], "610.0 MiB") ||
		!strings.Contains(out[1], "-") {
		t.Fatalf("%q", out)
	}
	if !strings.Contains(out[0], "P90") || !strings.Contains(out[0], "IN") || !strings.Contains(out[0], "FILES") || !strings.Contains(out[2], "27 ms") ||
		!strings.Contains(out[2], "2.1 KiB") || !strings.Contains(out[2], "120.0 MiB") || !strings.Contains(r.stderr, "Its disk is 5 GB.") {
		t.Fatalf("%q %q", out, r.stderr)
	}
	if !strings.Contains(out[0], "4XX") || !strings.Contains(out[0], "ERRORS %") || !strings.Contains(out[2], "9.1%") ||
		!strings.Contains(r.stderr, "(UTC): push 4f9c2e1, started beside the live version: no gap") {
		t.Fatalf("%q %q", out, r.stderr)
	}
	if seen, ok := h.api.Last(http.MethodGet, "/v1/deployments/"+id+"/metrics"); !ok || seen.Query.Get("range") != "1h" {
		t.Fatalf("%v %v", ok, seen.Query)
	}
	h.wm("", "deployments", "metrics", "shop", "--range", "7d").must(t, 0)
	if seen, _ := h.api.Last(http.MethodGet, "/v1/deployments/"+id+"/metrics"); seen.Query.Get("range") != "7d" {
		t.Fatalf("%v", seen.Query)
	}
	var m api.DeployMetrics
	if j := h.wm("", "deployments", "metrics", "shop", "--range", "24h", "--json").must(t, 0); json.Unmarshal([]byte(j.stdout), &m) != nil ||
		m.StepS != 900 || len(m.Points) != 96 || m.Points[95].P95MS == nil || *m.Points[95].P95MS != 39 || m.MemoryLimitMB == nil ||
		*m.MemoryLimitMB != 4096 || m.BusyAbovePercent != 85 || m.Points[95].MemoryMB == nil || *m.Points[95].MemoryMB != 610 {
		t.Fatalf("%+v", m)
	}
	if r := h.wm("", "deployments", "metrics", "shop", "--range", "2h").must(t, 2); !strings.Contains(r.stderr, "--range") {
		t.Fatalf("%s", r.stderr)
	}
}

// A call an agent's rules make ask first is answered with its request, nothing done: wm says it waits for approval and exits 0, and
// --json gives the request. (A key's calls never wait so: the stand-in answers as the API answers an agent's, for what wm makes of
// one.) Those waiting are listed with --deploy, apart from forks and hand-offs, and a decision made with a key is refused in the
// API's words.
func TestACallWaitingForApprovalIsSaidAndIsNoFailure(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	h.api.HoldDeployCalls(true)
	for _, args := range [][]string{
		{"deployments", "redeploy", "shop"},
		{"deployments", "rollback", "shop"},
		{"deployments", "restart", "shop"},
		{"deployments", "set", "shop", "--port", "9000"},
		{"deployments", "push-hook", "shop", "--new"},
		{"deployments", "domains", "add", "shop", "shop.example.com"},
		{"deployments", "domains", "rm", "shop", "shop.example.com"},
		{"deployments", "rm", "--yes", "shop"},
		{"deployments", "set", "shop", "--stage", "--port", "9000"},
		{"deployments", "discard", "shop", "chg_1"},
		{"deployments", "apply", "--yes", "shop"},
		{"deployments", "vars", "set", "shop", "API_URL=https://api.example.org"},
		{"deployments", "vars", "unset", "shop", "LOG_LEVEL"},
		{"deployments", "projects", "set", "shop", "--per-minute", "200"},
		{"deployments", "projects", "rm", "--yes", "shop"},
		{"deployments", "projects", "new", "blog"},
		{"deploy", "--template", "nextjs", "--name", "site"},
		{"deploy", "https://github.com/acme/blog", "--name", "blog"},
	} {
		r := h.wm("", args...).must(t, 0)
		if !strings.HasPrefix(r.stdout, "Waiting for your approval: rq_") || !strings.Contains(r.stderr, "runs out in a day") {
			t.Fatalf("%v:\n%s\n%s", args, r.stdout, r.stderr)
		}
	}
	var q api.Request
	if r := h.wm("", "deployments", "redeploy", "shop", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &q) != nil || q.Kind != api.RequestDeploy ||
		q.Call == nil || q.Call.Method != http.MethodPost || q.What == nil || *q.What != "Redeploy shop" {
		t.Fatalf("%s", r.stdout)
	}
	// nothing was done
	if got := lines(h.wm("", "deployments", "ls", "-q").must(t, 0).stdout); len(got) != 1 {
		t.Fatalf("%q", got)
	}
	got := lines(h.wm("", "requests", "--deploy").must(t, 0).stdout)
	if len(got) != 20 || !strings.Contains(got[0], "AGENT") || !strings.Contains(got[1], "Redeploy shop") || !strings.Contains(got[1], "Build Helper") ||
		!strings.Contains(got[1], "Waiting for approval") || !strings.Contains(got[2], "Deploy a service") {
		t.Fatalf("%q", got)
	}
	if seen, _ := h.api.Last(http.MethodGet, "/v1/requests"); seen.Query.Get("kind") != "deploy" || seen.Query.Get("open") != "true" {
		t.Fatalf("%v", seen.Query)
	}
	if got := lines(h.wm("", "requests", "ls", "--deploy", "--all", "-q").must(t, 0).stdout); len(got) != 19 || got[0] != q.ID {
		t.Fatalf("%q", got)
	}
	if r := h.wm("", "requests").must(t, 0); len(lines(r.stdout)) != 1 {
		t.Fatalf("forks and hand-offs: %q", r.stdout)
	}
	if r := h.wm("", "requests", "approve", q.ID, "--why", "fine").must(t, 1); !strings.Contains(r.stderr, "signed in to the dashboard") {
		t.Fatalf("%s", r.stderr)
	}
	if seen, ok := h.api.Last(http.MethodPost, "/v1/requests/"+q.ID+"/approve"); !ok || string(seen.Body) != `{"why":"fine"}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	h.wm("", "requests", "decline", q.ID).must(t, 1)
	if _, ok := h.api.Last(http.MethodPost, "/v1/requests/"+q.ID+"/decline"); !ok {
		t.Fatal("not asked")
	}
	h.wm("", "requests", "approve").must(t, 2)
}

// wm deployments rules says each rule, what it covers and what agents may do, in words; --json the API's answer, -q a line each.
func TestTheRulesForAgentsAreSaid(t *testing.T) {
	h := newHarness(t)
	got := lines(h.wm("", "deployments", "rules").must(t, 0).stdout)
	if len(got) != 9 || !strings.HasPrefix(got[0], "RULE") || !strings.HasPrefix(got[1], "preview") || !strings.Contains(got[1], "Alone") ||
		!strings.Contains(got[2], "Alone") || !strings.Contains(got[5], "Ask me") || !strings.Contains(got[7], "Ask me") ||
		!strings.Contains(got[7], "deleting for good") || !strings.Contains(got[7], "an environment") ||
		!strings.HasPrefix(got[8], "terminal") || !strings.Contains(got[8], "Never") || !strings.Contains(got[8], "a terminal inside a service") {
		t.Fatalf("%q", got)
	}
	var r api.DeployRules
	if out := h.wm("", "deployments", "rules", "--json").must(t, 0).stdout; json.Unmarshal([]byte(out), &r) != nil || r.Object != "deploy_rules" ||
		r.Rules.Services != api.AgentsAlone || r.Rules.Delete != api.AgentsAsk {
		t.Fatalf("%s", out)
	}
	if out := lines(h.wm("", "deployments", "rules", "-q").must(t, 0).stdout); len(out) != 8 || out[1] != "prod alone" || out[6] != "delete ask" ||
		out[7] != "terminal never" {
		t.Fatalf("%q", out)
	}
	if r := h.wm("", "deployments", "rules", "-h").must(t, 0); !strings.Contains(strings.Join(strings.Fields(r.stdout), " "), "signed in to the dashboard") {
		t.Fatalf("%s", r.stdout)
	}
}

// A worker and a scheduled job are deployed with no port, whatever their files suggest; a job's schedule and time limit are
// sent, shown, and changed; Run now runs it and follows it to its end, a failed run exiting so; and its runs are listed.
func TestAWorkerAndAScheduledJobAreDeployedAndAJobIsRunNow(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	r := h.wm("", "deploy", "https://github.com/acme/report", "--name", "report", "--runs-as", "job", "--schedule", "0 2 * * *",
		"--time-limit", "30m", "--start", "python3 report.py").must(t, 0)
	asked := h.api.DeployAsked()
	if len(asked) != 1 || asked[0].RunsAs != "job" || asked[0].Schedule != "0 2 * * *" || asked[0].TimeLimitS != 1800 || asked[0].Port != 0 ||
		asked[0].Start != "python3 report.py" {
		t.Fatalf("%+v", asked)
	}
	for _, want := range []string{"Runs as:", "a scheduled job", "Schedule:", "every day at 02:00 UTC", "Time limit:", "30 min"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q in %s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "Address:") || strings.Contains(r.stdout, "Port:") || machineWord.MatchString(r.stdout+r.stderr) {
		t.Fatalf("%s%s", r.stdout, r.stderr)
	}
	h.wm("", "deploy", "https://github.com/acme/queue", "--name", "queue", "--runs-as", "worker", "--start", "python3 worker.py").must(t, 0)
	if a := h.api.DeployAsked()[1]; a.RunsAs != "worker" || a.Port != 0 || a.Schedule != "" {
		t.Fatalf("%+v", a)
	}
	h.api.Deploy.Templates = append(h.api.Deploy.Templates, fakeapi.JobTemplate)
	h.wm("", "deploy", "--template", "job", "--schedule", "0 * * * *").must(t, 0)
	if a := h.api.DeployAsked()[2]; a.Template != "job" || a.Schedule != "0 * * * *" || a.Port != 0 || a.RunsAs != "" {
		t.Fatalf("%+v", a)
	}
	// what wm takes, before anything is asked
	for _, args := range [][]string{{"--runs-as", "cron"}, {"--runs-as", "job", "--time-limit", "30s"}, {"--runs-as", "job", "--time-limit", "25h"},
		{"--runs-as", "job", "--time-limit", "90.5s"}} {
		h.wm("", append([]string{"deploy", "https://github.com/acme/other", "--start", "x"}, args...)...).must(t, 2)
	}
	if len(h.api.DeployAsked()) != 3 {
		t.Fatalf("%+v", h.api.DeployAsked())
	}
	// Run now, followed to its end, with what it printed last
	h.api.Deploy.JobTail = "Sent 12 reports.\n"
	r = h.wm("", "deployments", "run", "report").must(t, 0)
	if !strings.Contains(r.stdout, "succeeded") || !strings.Contains(r.stdout, "(exit 0)") || !strings.Contains(r.stdout, "Sent 12 reports.") ||
		!strings.Contains(r.stderr, "Running report: djr_") {
		t.Fatalf("%s%s", r.stdout, r.stderr)
	}
	h.api.Deploy.JobEnds, h.api.Deploy.JobExit, h.api.Deploy.JobTail = "failed", 3, "Traceback: no such table\n"
	if r := h.wm("", "deployments", "run", "report").must(t, 1); !strings.Contains(r.stdout, "failed") || !strings.Contains(r.stdout, "(exit 3)") {
		t.Fatalf("%s%s", r.stdout, r.stderr)
	}
	runs := lines(h.wm("", "deployments", "job-runs", "report").must(t, 0).stdout)
	if len(runs) != 3 || !strings.Contains(runs[0], "WHY") || !strings.Contains(runs[1], "failed") || !strings.Contains(runs[1], "by hand") ||
		!strings.Contains(runs[1], "You") || !strings.Contains(runs[2], "succeeded") {
		t.Fatalf("%q", runs)
	}
	var list []api.DeployJobRun
	if r := h.wm("", "deployments", "job-runs", "report", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &list) != nil || len(list) != 2 ||
		list[0].ExitCode == nil || *list[0].ExitCode != 3 {
		t.Fatalf("%s", r.stdout)
	}
	// Run now is a scheduled job's alone, in the API's words
	if r := h.wm("", "deployments", "run", "queue").must(t, 1); !strings.Contains(r.stderr, "Run now is for a scheduled job: this one runs as a worker") {
		t.Fatalf("%s", r.stderr)
	}
	// its schedule taken away - by hand alone from then on - and its time limit changed
	r = h.wm("", "deployments", "set", "report", "--schedule", "", "--time-limit", "2h").must(t, 0)
	id := strings.TrimSpace(h.wm("", "deployments", "get", "report", "-q").must(t, 0).stdout)
	req, _ := h.api.Last(http.MethodPatch, "/v1/deployments/"+id)
	if string(req.Body) != `{"schedule":"","time_limit_s":7200}` || !strings.Contains(r.stdout, "by hand") || !strings.Contains(r.stdout, "2 h") {
		t.Fatalf("%s %s", r.stdout, req.Body)
	}
	h.wm("", "deployments", "set", "report", "--time-limit", "10s").must(t, 2)
}
