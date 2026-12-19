package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// A folder copied whole, as one archive: tar.gz both ways. Going up, it is packed here first, into a file beside the
// others of this computer's own, so that its length is known as it starts; coming down, it is unpacked as it comes. What is
// unpacked here stays inside the folder it goes to: a name that climbs out, or a link that would take a later file
// elsewhere, is refused.

// uploadFolder sends a folder of this computer to a folder of a machine: its contents into dst, made where it is not
// there - or, for a dst ending in / (or home or work), into a folder of its own name there.
func (a *app) uploadFolder(ctx context.Context, local, machine, dst string) error {
	if !inMachine(dst) {
		return usagef("a path in a machine begins home/ or work/, not %q", dst)
	}
	if local == "-" {
		return usagef("a folder is copied from a folder: name it")
	}
	st, err := os.Stat(local)
	if err != nil {
		return fmt.Errorf("%s could not be opened: %w", local, unwrapPath(err))
	}
	if !st.IsDir() {
		return usagef("%s is a file: copy it without -r", local)
	}
	if folder(dst) {
		name := filepath.Base(filepath.Clean(local))
		if name == "." || name == string(os.PathSeparator) || strings.HasSuffix(name, ":") {
			return usagef("name the folder in the machine to copy %s into: %s:%s<name>", local, machine, strings.TrimSuffix(dst, "/")+"/")
		}
		dst = strings.TrimSuffix(dst, "/") + "/" + name
	}
	c, id, err := a.machine(ctx, machine)
	if err != nil {
		return err
	}
	packed, err := os.CreateTemp("", "wm-cp-*.tar.gz")
	if err != nil {
		return err
	}
	defer os.Remove(packed.Name())
	defer packed.Close()
	if err := packFolder(local, packed); err != nil {
		return err
	}
	size, err := packed.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if _, err := packed.Seek(0, io.SeekStart); err != nil {
		return err
	}
	var body io.Reader = packed
	var m *meter
	if a.showMeter(false) {
		m = newMeter(a.stderr, "copying to "+id+":"+dst, size, time.Now)
		body = &metered{r: packed, m: m}
	}
	err = c.WriteFolder(ctx, id, dst, "tar.gz", body, size)
	if m != nil {
		m.finish()
	}
	return err
}

// downloadFolder brings a folder of a machine to this computer: its contents into local, made where it is not there - or,
// for a local ending in a separator, into a folder of its own name there.
func (a *app) downloadFolder(ctx context.Context, machine, src, local string) error {
	if !inMachine(src) {
		return usagef("a path in a machine begins home/ or work/, not %q", src)
	}
	if local == "-" {
		return usagef("a folder is copied to a folder: name it")
	}
	src = strings.TrimSuffix(src, "/")
	if strings.HasSuffix(local, "/") || strings.HasSuffix(local, string(os.PathSeparator)) {
		local = filepath.Join(local, path.Base(src))
	}
	c, id, err := a.machine(ctx, machine)
	if err != nil {
		return err
	}
	file, err := c.ReadFolder(ctx, id, src, "tar.gz")
	if err != nil {
		return err
	}
	defer file.Close()
	var body io.Reader = file
	var m *meter
	if a.showMeter(false) {
		m = newMeter(a.stderr, "copying "+id+":"+src, file.Size, time.Now)
		body = &metered{r: file, m: m}
	}
	left, err := unpackFolder(body, local)
	if m != nil {
		m.finish()
	}
	if left > 0 && err == nil {
		fmt.Fprintf(a.stderr, "%d links were left out: this computer does not let them be made here\n", left)
	}
	return err
}

// packFolder writes the folder as a tar.gz: each folder, file and link by its name from the folder down.
func packFolder(dir string, w io.Writer) error {
	z := gzip.NewWriter(w)
	tw := tar.NewWriter(z)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil || rel == "." {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		link := ""
		if info.Mode()&fs.ModeSymlink != 0 {
			if link, err = os.Readlink(p); err != nil {
				return err
			}
		} else if !info.IsDir() && !info.Mode().IsRegular() {
			return nil // (a socket, a pipe, a device: nothing a copy carries)
		}
		h, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		h.Name = filepath.ToSlash(rel)
		if info.IsDir() {
			h.Name += "/"
		}
		// (whose they are here means nothing in the machine)
		h.Uid, h.Gid, h.Uname, h.Gname = 0, 0, "", ""
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, io.LimitReader(f, info.Size()))
		return err
	})
	if err != nil {
		return fmt.Errorf("the folder could not be packed: %w", unwrapPath(err))
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return z.Close()
}

// unpackFolder writes a tar.gz's folders, files and links into dir, made where it is not there. Nothing goes outside dir: a
// name that climbs out is refused, and so is a file whose folder a link of the archive has taken elsewhere. Links are made
// where the computer allows them, and left out where it does not (Windows, unless it lets this user make them).
// It answers how many links were left out.
func unpackFolder(r io.Reader, dir string) (int, error) {
	z, err := gzip.NewReader(r)
	if err != nil {
		return 0, errors.New("what came is not a tar.gz archive")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, fmt.Errorf("%s could not be made: %w", dir, unwrapPath(err))
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return 0, err
	}
	root, _ = filepath.Abs(root)
	inside := func(p string) bool {
		rel, err := filepath.Rel(root, p)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
	}
	tr := tar.NewReader(z)
	linksLeft := 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return linksLeft, fmt.Errorf("the archive came cut short: %w", err)
		}
		name := path.Clean("/" + strings.TrimPrefix(h.Name, "./"))
		if name == "/" {
			continue
		}
		if strings.Contains(h.Name, "..") && strings.Contains("/"+h.Name+"/", "/../") {
			return linksLeft, fmt.Errorf("the archive names %q, outside its folder", h.Name)
		}
		target := filepath.Join(root, filepath.FromSlash(name))
		// (its folder as it is on disk now, links of the archive followed: still inside)
		parent, err := filepath.EvalSymlinks(filepath.Dir(target))
		if err != nil {
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return linksLeft, fmt.Errorf("%s could not be made: %w", filepath.Dir(target), unwrapPath(err))
			}
			if parent, err = filepath.EvalSymlinks(filepath.Dir(target)); err != nil {
				return linksLeft, err
			}
		}
		if !inside(parent) {
			return linksLeft, fmt.Errorf("the archive's %q would be written outside its folder, through a link", h.Name)
		}
		target = filepath.Join(parent, filepath.Base(target))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return linksLeft, fmt.Errorf("%s could not be made: %w", target, unwrapPath(err))
			}
		case tar.TypeReg:
			mode := fs.FileMode(0o644)
			if h.FileInfo().Mode().Perm()&0o111 != 0 {
				mode = 0o755
			}
			if st, err := os.Lstat(target); err == nil && !st.Mode().IsRegular() {
				return linksLeft, fmt.Errorf("%s is in the way, and is not a file", target)
			}
			if err := writeWholeAs(target, io.LimitReader(tr, h.Size), mode); err != nil {
				return linksLeft, err
			}
		case tar.TypeSymlink:
			if runtime.GOOS == "windows" {
				linksLeft++
				continue
			}
			_ = os.Remove(target)
			if err := os.Symlink(h.Linkname, target); err != nil {
				linksLeft++
			}
		}
	}
	return linksLeft, nil
}
