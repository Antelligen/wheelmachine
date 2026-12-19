package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// The settings files of a folder are those a deploy of it sends: every wheelmachine.toml none of its .gitignore files nor the
// options leave out, of the names that stay here none, never a link - the shallowest first, each read whole up to one byte past
// what the API reads, so that it says a longer one is too long. The one at its top is read alone the same way; and a file named
// to be checked is read only where it is a file.
func TestSettingsFilesAreThoseADeploySends(t *testing.T) {
	long := strings.Repeat("#", deployConfigMost+10)
	dir := writeTree(t, map[string]string{
		"wheelmachine.toml":                    "port = 3000\n",
		"web/wheelmachine.toml":                "port = 3001\n",
		"apps/api/wheelmachine.toml":           long,
		"old/wheelmachine.toml":                "port = 1\n",
		"web/node_modules/x/wheelmachine.toml": "port = 2\n",
		"docs/wheelmachine.toml.example":       "port = 3\n",
		"skip/wheelmachine.toml":               "port = 4\n",
		".gitignore":                           "old/\n",
	})
	outside := writeTree(t, map[string]string{"wheelmachine.toml": "port = 5\n"})
	if err := os.MkdirAll(filepath.Join(dir, "linked"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "wheelmachine.toml"), filepath.Join(dir, "linked", "wheelmachine.toml")); err != nil {
		t.Fatal(err)
	}
	files, err := FolderSettingsFiles(dir, FolderOptions{Exclude: []string{"skip/"}})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range files {
		paths = append(paths, f.Path)
	}
	if want := []string{"wheelmachine.toml", "web/wheelmachine.toml", "apps/api/wheelmachine.toml"}; !slices.Equal(paths, want) {
		t.Fatalf("%q, not %q", paths, want)
	}
	if files[0].Text != "port = 3000\n" || len(files[2].Text) != deployConfigMost+1 {
		t.Fatalf("%q %d", files[0].Text, len(files[2].Text))
	}
	// without the .gitignore, what it names goes too - never what stays here whatever is said
	files, err = FolderSettingsFiles(dir, FolderOptions{NoGitignore: true})
	if err != nil {
		t.Fatal(err)
	}
	paths = nil
	for _, f := range files {
		paths = append(paths, f.Path)
	}
	if !slices.Contains(paths, "old/wheelmachine.toml") || !slices.Contains(paths, "skip/wheelmachine.toml") ||
		slices.Contains(paths, "web/node_modules/x/wheelmachine.toml") || slices.Contains(paths, "linked/wheelmachine.toml") {
		t.Fatalf("%q", paths)
	}
	// the top one alone: there, left out, a link
	if text, has, err := FolderSettingsFile(dir, FolderOptions{}); err != nil || !has || text != "port = 3000\n" {
		t.Fatalf("%q %v %v", text, has, err)
	}
	if _, has, err := FolderSettingsFile(dir, FolderOptions{Exclude: []string{"wheelmachine.toml"}}); err != nil || has {
		t.Fatalf("left out: %v %v", has, err)
	}
	if _, has, err := FolderSettingsFile(filepath.Join(dir, "linked"), FolderOptions{}); err != nil || has {
		t.Fatalf("a link: %v %v", has, err)
	}
	if _, has, err := FolderSettingsFile(filepath.Join(dir, "docs"), FolderOptions{}); err != nil || has {
		t.Fatalf("none: %v %v", has, err)
	}
	if text, err := SettingsFileOf(filepath.Join(dir, "web", "wheelmachine.toml")); err != nil || text != "port = 3001\n" {
		t.Fatalf("%q %v", text, err)
	}
	if _, err := SettingsFileOf(filepath.Join(dir, "linked", "wheelmachine.toml")); err == nil || !strings.Contains(err.Error(), "never through a link") {
		t.Fatalf("a link read: %v", err)
	}
}

// The check is asked with what is given and nothing more - files, or a source and its branch, and what it is held to - and
// answered as the API answers it, again where a try fails; the file of what runs is asked with ?vars=1 only where variables are
// asked for, of a deployment whose id can be one.
func TestTheConfigRoutesAreAskedAsTheAPITakesThem(t *testing.T) {
	var mu sync.Mutex
	var asked, sent []string
	fails := 1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		at := r.Method + " " + r.URL.Path
		if r.URL.RawQuery != "" {
			at += "?" + r.URL.RawQuery
		}
		asked, sent = append(asked, at), append(sent, string(raw))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v1/deploy/config/check" && fails > 0:
			fails--
			writeProblem(w, 503, CodeUnavailable, "not available just now", "")
		case r.URL.Path == "/v1/deploy/config/check":
			_, _ = w.Write([]byte(`{"object":"deploy_config_check","ok":false,"commit":"abc1234","files":[{"path":"web/wheelmachine.toml",` +
				`"problems":[{"line":4,"column":8,"setting":"port","words":"port is a number, such as 3000"}]}],"services":[{"service":"dep_1",` +
				`"name":"web","file":"web/wheelmachine.toml","changes":[{"setting":"start","line":3,"before":null,"after":null,` +
				`"words":"Start command changes"}],"kept":["health_path"],"needs_missing":["SENTRY_DSN"]}],"missing":[{"name":"worker",` +
				`"file":"worker/wheelmachine.toml","add":{"name":"worker","kind":"worker","root":"worker","start":"node worker.js"}}],` +
				`"undescribed":[{"service":"dep_2","name":"api","file":"api/wheelmachine.toml"}]}`))
		case r.URL.Path == "/v1/deployments/dep_1/config":
			_, _ = w.Write([]byte(`{"object":"deploy_config_written","path":"web/wheelmachine.toml","text":"port = 3000\n"}`))
		default:
			writeProblem(w, 404, CodeNotFound, "no such route", "")
		}
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	out, err := c.CheckDeployConfig(ctx, DeployConfigCheckAsk{Files: []DeployConfigFileSent{{Path: "web/wheelmachine.toml", Text: "port = \"3000\"\n"}},
		DeployProject: "dpj_1"})
	if err != nil {
		t.Fatal(err)
	}
	if out.OK || len(out.Files) != 1 || out.Files[0].Problems[0].Column != 8 || out.Commit == nil || *out.Commit != "abc1234" ||
		out.Services == nil || (*out.Services)[0].Changes[0].Line == nil || *(*out.Services)[0].Changes[0].Line != 3 ||
		(*out.Services)[0].NeedsMissing[0] != "SENTRY_DSN" || out.Missing == nil || (*out.Missing)[0].Add.Kind != "worker" ||
		out.Undescribed == nil || (*out.Undescribed)[0].Name != "api" {
		t.Fatalf("%+v", out)
	}
	add := (*out.Missing)[0].Add.Service("")
	if add.Name != "worker" || add.Kind != "worker" || add.Root != "worker" || add.Start != "node worker.js" || add.Port != 0 || add.Environment != "" {
		t.Fatalf("%+v", add)
	}
	// (as the API answered it: the same JSON, read back)
	again, _ := json.Marshal(out)
	var back map[string]any
	if json.Unmarshal(again, &back) != nil || back["services"] == nil || back["missing"] == nil || back["commit"] != "abc1234" {
		t.Fatalf("%s", again)
	}
	if _, err := c.CheckDeployConfig(ctx, DeployConfigCheckAsk{Source: &DeployConfigSource{URL: Ptr("https://github.com/acme/shop")}, Branch: "next",
		Deployment: "dep_1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.DeploymentConfig(ctx, "dep_1", true); err != nil {
		t.Fatal(err)
	}
	written, err := c.DeploymentConfig(ctx, "dep_1", false)
	if err != nil || written.Path != "web/wheelmachine.toml" || written.Text != "port = 3000\n" {
		t.Fatalf("%+v %v", written, err)
	}
	if _, err := c.DeploymentConfig(ctx, "../dep_1", false); err == nil {
		t.Fatal("an id that cannot be one is asked")
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"POST /v1/deploy/config/check", "POST /v1/deploy/config/check", "POST /v1/deploy/config/check",
		"GET /v1/deployments/dep_1/config?vars=1", "GET /v1/deployments/dep_1/config"}
	if !slices.Equal(asked, want) {
		t.Fatalf("%q", asked)
	}
	if sent[1] != `{"files":[{"path":"web/wheelmachine.toml","text":"port = \"3000\"\n"}],"deploy_project":"dpj_1"}` ||
		sent[2] != `{"source":{"url":"https://github.com/acme/shop"},"branch":"next","deployment":"dep_1"}` {
		t.Fatalf("%q", sent)
	}
}
