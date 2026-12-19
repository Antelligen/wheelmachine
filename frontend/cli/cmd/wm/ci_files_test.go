// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// wm ci files lists the files a run saved, each its name and size, and what the run said of those it left out - nothing in those
// words that moves what follows; --get writes one whole beside you under its own name, into a folder --to names or to the file it
// names, or to the output with -, asking for it by its whole name.
func TestCIFilesListsWhatARunSavedAndGetsOne(t *testing.T) {
	h := newHarness(t)
	h.api.CIFiles("cir_1", map[string]string{"dist/app.js": "console.log(1)\n", "coverage/lcov.info": "TN:\n", "dist/a b/c.css": "a{}"}, 2,
		"2 of the files [files] save names were not saved: 2 links or what is no plain file, never saved.\x1b[31m")
	r := h.wm("", "ci", "files", "cir_1").must(t, 0)
	for _, want := range []string{"NAME", "SIZE", "coverage/lcov.info", "dist/a b/c.css", "dist/app.js", "15 B", "2 links or what is no plain file"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q in:\n%s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "\x1b") {
		t.Fatalf("the run's words moved what follows them:\n%q", r.stdout)
	}
	r = h.wm("", "ci", "files", "cir_1", "--quiet").must(t, 0)
	if r.stdout != "coverage/lcov.info\ndist/a b/c.css\ndist/app.js\n" {
		t.Fatalf("%q", r.stdout)
	}
	if r := h.wm("", "ci", "files", "cir_1", "--json").must(t, 0); !strings.Contains(r.stdout, `"left_out": 2`) || !strings.Contains(r.stdout, `"name": "dist/app.js"`) {
		t.Fatalf("%s", r.stdout)
	}

	here := t.TempDir()
	t.Chdir(here)
	h.wm("", "ci", "files", "cir_1", "--get", "dist/app.js").must(t, 0)
	if b, err := os.ReadFile(filepath.Join(here, "app.js")); err != nil || string(b) != "console.log(1)\n" {
		t.Fatalf("%q %v", b, err)
	}
	into := filepath.Join(here, "out")
	if err := os.Mkdir(into, 0o755); err != nil {
		t.Fatal(err)
	}
	h.wm("", "ci", "files", "cir_1", "--get", "dist/a b/c.css", "--to", into).must(t, 0)
	if b, err := os.ReadFile(filepath.Join(into, "c.css")); err != nil || string(b) != "a{}" {
		t.Fatalf("%q %v", b, err)
	}
	h.wm("", "ci", "files", "cir_1", "--get", "coverage/lcov.info", "--to", filepath.Join(here, "lcov.txt")).must(t, 0)
	if b, err := os.ReadFile(filepath.Join(here, "lcov.txt")); err != nil || string(b) != "TN:\n" {
		t.Fatalf("%q %v", b, err)
	}
	if r := h.wm("", "ci", "files", "cir_1", "--get", "dist/app.js", "--to", "-").must(t, 0); r.stdout != "console.log(1)\n" {
		t.Fatalf("%q", r.stdout)
	}

	if r := h.wm("", "ci", "files", "cir_1", "--get", "dist/gone.js").must(t, 1); !strings.Contains(r.stderr, "no file of that name") {
		t.Fatalf("%s", r.stderr)
	}
	if _, err := os.Stat(filepath.Join(here, "gone.js")); !os.IsNotExist(err) {
		t.Fatalf("a file no run saved was written: %v", err)
	}
	if r := h.wm("", "ci", "files", "cir_1", "--to", "x").must(t, 2); !strings.Contains(r.stderr, "--get") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "ci", "files", "cir_9").must(t, 1); !strings.Contains(r.stderr, "no such CI run") {
		t.Fatalf("%s", r.stderr)
	}
}

// wm ci files reads page after page up to --limit, says where there are more than it listed, and says why a run saved none.
func TestCIFilesReadsPageAfterPageAndSaysWhyNone(t *testing.T) {
	h := newHarness(t)
	files := map[string]string{}
	for i := range 230 {
		files[fmt.Sprintf("dist/%03d.js", i)] = "x"
	}
	h.api.CIFiles("cir_1", files, 0, "")
	r := h.wm("", "ci", "files", "cir_1", "--quiet").must(t, 0)
	if got := lines(r.stdout); len(got) != 230 || got[0] != "dist/000.js" || got[229] != "dist/229.js" {
		t.Fatalf("%d: %v", len(got), got)
	}
	r = h.wm("", "ci", "files", "cir_1", "--limit", "210").must(t, 0)
	if !strings.Contains(r.stdout, "dist/209.js") || strings.Contains(r.stdout, "dist/210.js") || !strings.Contains(r.stdout, "more than these 210") {
		t.Fatalf("%s", r.stdout)
	}

	h.api.CIFiles("cir_2", nil, 0, "This run saved no file: the files a run saves as it ends are those its repository's settings name, [files] save in .wheelmachine/ci.toml.")
	r = h.wm("", "ci", "files", "cir_2").must(t, 0)
	if strings.Contains(r.stdout, "NAME") || !strings.Contains(r.stdout, "[files] save") {
		t.Fatalf("%s", r.stdout)
	}
}
