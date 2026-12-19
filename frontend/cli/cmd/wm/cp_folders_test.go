package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// A folder goes up whole with -r - its files at any depth, as they are - into the folder named in the machine, or into one
// of its own name under a path ending in /; and comes down whole the same way, made where it is not there.
func TestCopyAFolderToAndFromAMachine(t *testing.T) {
	h := newHarness(t)
	web := h.api.AddMachine("web", api.StateRunning)
	dir := t.TempDir()
	proj := filepath.Join(dir, "proj")
	blob := bytes.Repeat([]byte{0, 1, 2, 0xff}, 4096)
	for name, body := range map[string][]byte{"a.txt": []byte("hello\n"), "sub/deeper/b.bin": blob} {
		p := filepath.Join(proj, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h.wm("", "cp", "-r", proj, "web:work/app").must(t, 0)
	for name, body := range map[string][]byte{"work/app/a.txt": []byte("hello\n"), "work/app/sub/deeper/b.bin": blob} {
		if got, ok := h.api.File(web.ID, name); !ok || !bytes.Equal(got, body) {
			t.Fatalf("%s went up as %d bytes (%v)", name, len(got), ok)
		}
	}
	req, _ := h.api.Last(http.MethodPut, "/v1/machines/"+web.ID+"/files")
	if req.Query.Get("archive") != "tar.gz" || req.Query.Get("path") != "work/app" || req.Header.Get("Content-Length") == "" {
		t.Fatalf("sent %v %v", req.Query, req.Header)
	}
	// into a folder of its own name, under a path ending in /
	h.wm("", "cp", "-r", proj, "web:home/").must(t, 0)
	if got, ok := h.api.File(web.ID, "home/proj/a.txt"); !ok || string(got) != "hello\n" {
		t.Fatalf("home/proj/a.txt: %q %v", got, ok)
	}

	// and down again, made where it is not there
	out := filepath.Join(dir, "back")
	h.wm("", "cp", "-r", "web:work/app", out).must(t, 0)
	if got, err := os.ReadFile(filepath.Join(out, "sub", "deeper", "b.bin")); err != nil || !bytes.Equal(got, blob) {
		t.Fatalf("came down as %d bytes (%v)", len(got), err)
	}
	if req, _ := h.api.Last(http.MethodGet, "/v1/machines/"+web.ID+"/files"); req.Query.Get("archive") != "tar.gz" || req.Query.Get("path") != "work/app" {
		t.Fatalf("asked %v", req.Query)
	}
	// ...into a folder of its own name, under a path ending in a separator
	h.wm("", "cp", "-r", "web:work/app", dir+string(os.PathSeparator)).must(t, 0)
	if got, err := os.ReadFile(filepath.Join(dir, "app", "a.txt")); err != nil || string(got) != "hello\n" {
		t.Fatalf("app/a.txt: %q %v", got, err)
	}

	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"cp", "-r", filepath.Join(proj, "a.txt"), "web:work/x"}, 2, "is a file: copy it without -r"},
		{[]string{"cp", "-r", "-", "web:work/x"}, 2, "a folder is copied from a folder"},
		{[]string{"cp", "-r", "web:work/app", "-"}, 2, "a folder is copied to a folder"},
		{[]string{"cp", "-r", "web:work/none", filepath.Join(dir, "none")}, 1, "no such folder: work/none"},
	} {
		if r := h.wm("", c.args...).must(t, c.code); !strings.Contains(r.stderr, c.want) {
			t.Fatalf("%v: %q, want %q", c.args, r.stderr, c.want)
		}
	}
}

// An archive's names never take what is unpacked outside its folder: one that climbs out is refused, and so is a file put
// through a link the archive made to somewhere else. A link inside is made as it is.
func TestAFolderIsUnpackedInsideItsFolderAlone(t *testing.T) {
	archive := func(entries ...tar.Header) *bytes.Buffer {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		tw := tar.NewWriter(z)
		for _, h := range entries {
			h := h
			body := []byte("x")
			if h.Typeflag == tar.TypeReg {
				h.Size = int64(len(body))
			}
			if err := tw.WriteHeader(&h); err != nil {
				t.Fatal(err)
			}
			if h.Typeflag == tar.TypeReg {
				_, _ = tw.Write(body)
			}
		}
		_ = tw.Close()
		_ = z.Close()
		return &b
	}
	outside := t.TempDir()
	for _, c := range []struct {
		name    string
		entries []tar.Header
		says    string
	}{
		{"climbs out", []tar.Header{{Name: "../escaped", Typeflag: tar.TypeReg, Mode: 0o644}}, "outside its folder"},
		{"through a link", []tar.Header{{Name: "out", Typeflag: tar.TypeSymlink, Linkname: outside},
			{Name: "out/escaped", Typeflag: tar.TypeReg, Mode: 0o644}}, "through a link"},
	} {
		if runtime.GOOS == "windows" && c.name == "through a link" {
			continue
		}
		dir := filepath.Join(t.TempDir(), "into")
		_, err := unpackFolder(archive(c.entries...), dir)
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Fatalf("%s: %v", c.name, err)
		}
		if _, err := os.Stat(filepath.Join(outside, "escaped")); err == nil {
			t.Fatalf("%s: a file was written outside", c.name)
		}
	}
	if runtime.GOOS != "windows" {
		dir := filepath.Join(t.TempDir(), "into")
		left, err := unpackFolder(archive(tar.Header{Name: "a.txt", Typeflag: tar.TypeReg, Mode: 0o755},
			tar.Header{Name: "latest", Typeflag: tar.TypeSymlink, Linkname: "a.txt"}), dir)
		if err != nil || left != 0 {
			t.Fatalf("%v, %d links left out", err, left)
		}
		if l, err := os.Readlink(filepath.Join(dir, "latest")); err != nil || l != "a.txt" {
			t.Fatalf("the link: %q %v", l, err)
		}
		if st, err := os.Stat(filepath.Join(dir, "a.txt")); err != nil || st.Mode().Perm()&0o100 == 0 {
			t.Fatalf("a.txt lost its way of running: %v %v", st, err)
		}
	}
}
