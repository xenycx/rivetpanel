// Package hostfiles gives administrators access to the host's file system:
// the host's root is mounted into the panel (RIVET_HOST_ROOT) and every
// operation stays inside it through an os.Root. Changes are refused for the
// system's own directories, Docker's data, and folders running containers
// (the panel's among them) have mounted.
package hostfiles

import (
	"container/heap"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/xenycx/rivetpanel/internal/domain"
)

// Limits.
const (
	maxItemsCount  = 10000
	MaxListEntries = 5000
	MaxReadBytes   = 1 << 20 // the text viewer and editor
	MaxWriteBytes  = 1 << 20
	scanTimeout    = 2 * time.Minute
)

// systemPaths can be read but never changed, nor anything in them.
var systemPaths = []string{"/proc", "/sys", "/dev", "/boot", "/etc", "/usr", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32",
	"/run", "/var/lib/docker", "/var/lib/containerd", "/snap", "/lost+found"}

// pseudoTop are top-level folders whose sizes are not scanned.
var pseudoTop = map[string]bool{"proc": true, "sys": true, "dev": true, "run": true}

// Mounts reports the bind-mount sources of running containers on the host:
// all of them, and the panel's own.
type Mounts interface {
	BindSources(ctx context.Context) (all, self []string, err error)
}

// FS is the host file system as administrators see it.
type FS struct {
	root   *os.Root
	dir    string
	Mounts Mounts // nil: no container mounts are protected beyond the system paths
	// Protect are host paths that are never changed, nor anything in them
	// or anything holding them (the panel's database, keys and data).
	Protect []string
}

// Open opens the host root mounted at dir.
func Open(dir string) (*FS, error) {
	if dir == "" || !path.IsAbs(dir) {
		return nil, fmt.Errorf("host root %q must be an absolute path", dir)
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("host root: %w", err)
	}
	return &FS{root: r, dir: dir}, nil
}

// Close releases the root.
func (f *FS) Close() error { return f.root.Close() }

// Entry is one file or folder.
type Entry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Type      string `json:"type"` // dir, file, symlink, other
	Size      int64  `json:"size"` // bytes; for a folder after a scan, the space it takes
	ModTimeMS int64  `json:"mod_time_ms"`
	Mode      string `json:"mode"`
	Target    string `json:"target,omitempty"` // a symbolic link's target
	Protected bool   `json:"protected,omitempty"`
	// Items is how many entries a folder (or a link to one) holds, up to
	// maxItemsCount; -1 when it cannot be read.
	Items int `json:"items"`
	// LinkDir marks a symbolic link that points to a folder.
	LinkDir bool `json:"link_dir,omitempty"`
	Skipped bool `json:"skipped,omitempty"` // not scanned (system pseudo-folder)
}

// Clean validates a host path and returns it cleaned ("/var/log").
func Clean(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		p = "/"
	}
	if !strings.HasPrefix(p, "/") || strings.ContainsRune(p, 0) || len(p) > 4096 {
		return "", domain.Invalid("the path must be absolute, such as /var/log")
	}
	return path.Clean(p), nil
}

func rel(p string) string {
	if p == "/" {
		return "."
	}
	return strings.TrimPrefix(p, "/")
}

func under(p, dir string) bool {
	return p == dir || dir == "/" || strings.HasPrefix(p, dir+"/")
}

// systemProtected reports whether p may never be changed.
func systemProtected(p string) bool {
	if p == "/" || strings.Count(p, "/") == 1 {
		return true // the root and every top-level folder itself
	}
	for _, s := range systemPaths {
		if under(p, s) {
			return true
		}
	}
	return false
}

func entryOf(name, p string, info fs.FileInfo) Entry {
	e := Entry{Name: name, Path: p, Size: info.Size(), ModTimeMS: info.ModTime().UnixMilli(), Mode: info.Mode().String()}
	switch m := info.Mode(); {
	case m.IsDir():
		e.Type, e.Size = "dir", 0
	case m.IsRegular():
		e.Type = "file"
	case m&fs.ModeSymlink != 0:
		e.Type = "symlink"
	default:
		e.Type = "other"
	}
	return e
}

// Stat describes one path without following a final symbolic link.
func (f *FS) Stat(p string) (Entry, error) {
	p, err := Clean(p)
	if err != nil {
		return Entry{}, err
	}
	info, err := f.root.Lstat(rel(p))
	if err != nil {
		return Entry{}, notFound(err)
	}
	e := entryOf(path.Base(p), p, info)
	if e.Type == "symlink" {
		e.Target, _ = f.root.Readlink(rel(p))
	}
	e.Protected = systemProtected(p)
	return e, nil
}

// List returns a folder's entries, folders first.
func (f *FS) List(p string) ([]Entry, bool, error) {
	p, err := Clean(p)
	if err != nil {
		return nil, false, err
	}
	d, err := f.root.Open(rel(p))
	if err != nil {
		return nil, false, notFound(err)
	}
	defer d.Close()
	names, err := d.Readdirnames(MaxListEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false, domain.Invalid("this is not a folder that can be listed")
	}
	more := len(names) > MaxListEntries
	if more {
		names = names[:MaxListEntries]
	}
	out := make([]Entry, 0, len(names))
	for _, n := range names {
		cp := path.Join(p, n)
		info, err := f.root.Lstat(rel(cp))
		if err != nil {
			continue
		}
		e := entryOf(n, cp, info)
		if e.Type == "symlink" {
			e.Target, _ = f.root.Readlink(rel(cp))
			if ti, err := f.root.Stat(rel(cp)); err == nil && ti.IsDir() {
				e.LinkDir = true
			}
		}
		if e.Type == "dir" || e.LinkDir {
			e.Items = f.count(cp)
		}
		e.Protected = systemProtected(cp)
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		di, dj := out[i].Type == "dir" || out[i].LinkDir, out[j].Type == "dir" || out[j].LinkDir
		if di != dj {
			return di
		}
		return out[i].Name < out[j].Name
	})
	return out, more, nil
}

// Read returns up to MaxReadBytes of a regular file.
func (f *FS) Read(p string) (data []byte, truncated bool, err error) {
	rc, size, err := f.OpenFile(p)
	if err != nil {
		return nil, false, err
	}
	defer rc.Close()
	data, err = io.ReadAll(io.LimitReader(rc, MaxReadBytes))
	return data, size > MaxReadBytes, err
}

// OpenFile opens a regular file for download.
func (f *FS) OpenFile(p string) (io.ReadCloser, int64, error) {
	p, err := Clean(p)
	if err != nil {
		return nil, 0, err
	}
	info, err := f.root.Lstat(rel(p))
	if err != nil {
		return nil, 0, notFound(err)
	}
	if !info.Mode().IsRegular() {
		return nil, 0, domain.Invalid("only regular files can be opened")
	}
	fh, err := f.root.Open(rel(p))
	if err != nil {
		return nil, 0, notFound(err)
	}
	return fh, info.Size(), nil
}

// checkChange refuses changing p: system paths, paths through symbolic
// links, folders running containers mounted (or that hold one), and
// anything inside the panel's own mounts.
func (f *FS) checkChange(ctx context.Context, p string) error {
	if systemProtected(p) {
		return domain.Invalid(p + " is a system or top-level location; it can be viewed but not changed here")
	}
	// Walk the parents with Lstat: a link in the middle could point anywhere.
	parts := strings.Split(strings.TrimPrefix(path.Dir(p), "/"), "/")
	cur := ""
	for _, part := range parts {
		if part == "" {
			continue
		}
		cur += "/" + part
		info, err := f.root.Lstat(rel(cur))
		if err != nil {
			return notFound(err)
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return domain.Invalid(cur + " is a symbolic link; open the folder it points to instead")
		}
	}
	for _, s := range f.Protect {
		if s = path.Clean(s); s != "/" && (under(p, s) || under(s, p)) {
			return domain.Invalid(p + " holds the panel's own data or configuration")
		}
	}
	if f.Mounts == nil {
		return nil
	}
	all, self, err := f.Mounts.BindSources(ctx)
	if err != nil {
		// Fail closed: without knowing what containers use, change nothing.
		return fmt.Errorf("could not check which folders containers use: %w", err)
	}
	for _, s := range self {
		if path.Clean(s) == "/" {
			continue // the host root mount this file manager works through
		}
		if under(p, path.Clean(s)) || under(path.Clean(s), p) {
			return domain.Invalid(p + " holds the panel's own data or configuration")
		}
	}
	for _, s := range all {
		if s = path.Clean(s); s == "/" {
			continue
		}
		if under(p, s) || under(s, p) {
			return domain.Invalid(p + " is in (or holds) " + s + ", which a running container uses; stop or remove that container first")
		}
	}
	return nil
}

// Delete removes a file or a folder with everything in it and returns the
// space it took.
func (f *FS) Delete(ctx context.Context, p string) (int64, error) {
	p, err := Clean(p)
	if err != nil {
		return 0, err
	}
	if err := f.checkChange(ctx, p); err != nil {
		return 0, err
	}
	info, err := f.root.Lstat(rel(p))
	if err != nil {
		return 0, notFound(err)
	}
	var freed int64
	if info.IsDir() {
		freed, _, _ = f.size(ctx, p, deviceOf(info))
	} else {
		freed = usage(info)
	}
	if err := f.root.RemoveAll(rel(p)); err != nil {
		return 0, fmt.Errorf("delete %s: %w", p, err)
	}
	return freed, nil
}

// Write replaces a file's content (or creates the file), keeping its mode.
func (f *FS) Write(ctx context.Context, p string, data []byte) error {
	p, err := Clean(p)
	if err != nil {
		return err
	}
	if len(data) > MaxWriteBytes {
		return domain.Invalid("files over 1 MiB cannot be edited here")
	}
	if err := f.checkChange(ctx, p); err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	if info, err := f.root.Lstat(rel(p)); err == nil {
		if !info.Mode().IsRegular() {
			return domain.Invalid("only regular files can be edited")
		}
		mode = info.Mode().Perm()
	}
	fh, err := f.root.OpenFile(rel(p), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := fh.Write(data); err != nil {
		fh.Close()
		return err
	}
	return fh.Close()
}

// Mkdir creates a folder.
func (f *FS) Mkdir(ctx context.Context, p string) error {
	p, err := Clean(p)
	if err != nil {
		return err
	}
	if err := f.checkChange(ctx, p); err != nil {
		return err
	}
	return f.root.Mkdir(rel(p), 0o755)
}

// Rename moves a file or folder.
func (f *FS) Rename(ctx context.Context, from, to string) error {
	from, err := Clean(from)
	if err != nil {
		return err
	}
	if to, err = Clean(to); err != nil {
		return err
	}
	for _, p := range []string{from, to} {
		if err := f.checkChange(ctx, p); err != nil {
			return err
		}
	}
	if _, err := f.root.Lstat(rel(to)); err == nil {
		return domain.Invalid(to + " already exists")
	}
	return f.root.Rename(rel(from), rel(to))
}

// Usage returns a folder's entries with the space each takes (folders are
// scanned, staying on their own file system), largest first. partial is set
// when the scan ran out of time.
func (f *FS) Usage(ctx context.Context, p string) (entries []Entry, total int64, partial bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()
	list, _, err := f.List(p)
	if err != nil {
		return nil, 0, false, err
	}
	p, _ = Clean(p)
	for i := range list {
		e := &list[i]
		info, err := f.root.Lstat(rel(e.Path))
		if err != nil {
			continue
		}
		switch {
		case e.Type == "dir" && p == "/" && pseudoTop[e.Name]:
			e.Skipped = true
		case e.Type == "dir":
			n, cut, _ := f.size(ctx, e.Path, deviceOf(info))
			e.Size, partial = n, partial || cut
		default:
			e.Size = usage(info)
		}
		total += e.Size
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Size > list[j].Size })
	return list, total, partial, nil
}

// Largest returns the n largest files under a folder.
func (f *FS) Largest(ctx context.Context, p string, n int) ([]Entry, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()
	p, err := Clean(p)
	if err != nil {
		return nil, false, err
	}
	if n <= 0 || n > 200 {
		n = 50
	}
	info, err := f.root.Lstat(rel(p))
	if err != nil {
		return nil, false, notFound(err)
	}
	dev := deviceOf(info)
	h := &entryHeap{}
	partial := false
	_ = fs.WalkDir(f.root.FS(), rel(p), func(rp string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			partial = true
			return fs.SkipAll
		}
		if err != nil {
			return nil
		}
		hp := "/" + strings.TrimPrefix(rp, ".")
		if rp == "." {
			hp = "/"
		}
		hp = path.Clean(hp)
		if d.IsDir() {
			if p == "/" && pseudoTop[d.Name()] && path.Dir(hp) == "/" {
				return fs.SkipDir
			}
			if fi, err := d.Info(); err == nil && deviceOf(fi) != dev {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		e := entryOf(d.Name(), hp, fi)
		e.Size = usage(fi)
		e.Protected = systemProtected(hp)
		if h.Len() < n {
			heap.Push(h, e)
		} else if e.Size > (*h)[0].Size {
			(*h)[0] = e
			heap.Fix(h, 0)
		}
		return nil
	})
	out := make([]Entry, h.Len())
	for i := len(out) - 1; i >= 0; i-- {
		out[i] = heap.Pop(h).(Entry)
	}
	return out, partial, nil
}

// size is the space a folder takes on its own file system.
func (f *FS) size(ctx context.Context, p string, dev uint64) (int64, bool, error) {
	var total int64
	cut := false
	err := fs.WalkDir(f.root.FS(), rel(p), func(rp string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			cut = true
			return fs.SkipAll
		}
		if err != nil {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		if d.IsDir() && deviceOf(fi) != dev {
			return fs.SkipDir
		}
		total += usage(fi)
		return nil
	})
	return total, cut, err
}

func deviceOf(info fs.FileInfo) uint64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev) //nolint:unconvert // differs by platform
	}
	return 0
}

// usage is the space a file takes on disk (du), or its size.
func usage(info fs.FileInfo) int64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Blocks > 0 {
		return int64(st.Blocks) * 512
	}
	if info.IsDir() {
		return 0
	}
	return info.Size()
}

func notFound(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return domain.ErrNotFound
	}
	if errors.Is(err, fs.ErrPermission) {
		return domain.Invalid("permission denied")
	}
	return err
}

type entryHeap []Entry

func (h entryHeap) Len() int           { return len(h) }
func (h entryHeap) Less(i, j int) bool { return h[i].Size < h[j].Size }
func (h entryHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *entryHeap) Push(x any)        { *h = append(*h, x.(Entry)) }
func (h *entryHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

// SizeOf returns the space a file or folder takes, and whether it may be
// changed (the reason when not).
func (f *FS) SizeOf(ctx context.Context, p string) (Entry, string, error) {
	e, err := f.Stat(p)
	if err != nil {
		return Entry{}, "", err
	}
	info, err := f.root.Lstat(rel(e.Path))
	if err != nil {
		return Entry{}, "", notFound(err)
	}
	if e.Type == "dir" {
		ctx, cancel := context.WithTimeout(ctx, scanTimeout)
		defer cancel()
		e.Size, _, _ = f.size(ctx, e.Path, deviceOf(info))
	} else {
		e.Size = usage(info)
	}
	why := ""
	if err := f.checkChange(ctx, e.Path); err != nil {
		why = err.Error()
	}
	return e, why, nil
}

// count is how many entries a folder holds (capped), or -1.
func (f *FS) count(p string) int {
	d, err := f.root.Open(rel(p))
	if err != nil {
		return -1
	}
	defer d.Close()
	names, err := d.Readdirnames(maxItemsCount)
	if err != nil && !errors.Is(err, io.EOF) {
		return -1
	}
	return len(names)
}

// Disk reports the size and free space of the file system holding p.
func (f *FS) Disk(p string) (total, free uint64, err error) {
	p, err = Clean(p)
	if err != nil {
		return 0, 0, err
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(path.Join(f.dir, rel(p)), &st); err != nil {
		return 0, 0, err
	}
	return st.Blocks * uint64(st.Bsize), st.Bavail * uint64(st.Bsize), nil
}
