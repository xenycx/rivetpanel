package hostfiles

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

type mounts struct{ all, self []string }

func (m mounts) BindSources(context.Context) ([]string, []string, error) { return m.all, m.self, nil }

func setup(t *testing.T) (*FS, string) {
	t.Helper()
	dir := t.TempDir()
	for _, d := range []string{"home/u/protected", "etc", "var/log/app", "home/u/old", "home/u/panel/data", "srv/app/data", "home/u/keep"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for f, n := range map[string]int{"etc/passwd": 10, "var/log/app/big.log": 50000, "var/log/app/small.log": 10, "home/u/old/a.tar": 20000, "home/u/panel/data/db": 100} {
		if err := os.WriteFile(filepath.Join(dir, f), make([]byte, n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// A link from a home folder into /etc must not open a way to change it.
	if err := os.Symlink("../../etc", filepath.Join(dir, "home/u/etc-link")); err != nil {
		t.Fatal(err)
	}
	fs, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { fs.Close() })
	fs.Protect = []string{"/home/u/protected"}
	fs.Mounts = mounts{all: []string{"/srv/app/data", "/home/u/panel/data", "/"}, self: []string{"/home/u/panel/data", "/"}}
	return fs, dir
}

func TestDeleteRefusals(t *testing.T) {
	fs, dir := setup(t)
	ctx := context.Background()
	for _, p := range []string{"/", "/home", "/etc/passwd", "/proc/1", "/var/lib/docker/overlay2",
		"/home/u/etc-link/passwd", // through a symbolic link
		"/srv/app",                // holds a running container's mount
		"/srv/app/data",           // a running container's mount
		"/home/u/panel/data/db",   // inside the panel's own mount
		"/srv/app/data/x.yml",     // inside another running container's mount
		"/home/u/protected/db",    // a statically protected panel folder
		"relative/path"} {
		if _, err := fs.Delete(ctx, p); err == nil {
			t.Errorf("delete %s was allowed", p)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "etc/passwd")); err != nil {
		t.Fatal("a protected file was deleted")
	}
	freed, err := fs.Delete(ctx, "/home/u/old")
	if err != nil {
		t.Fatal(err)
	}
	if freed <= 0 {
		t.Errorf("freed %d", freed)
	}
	if _, err := os.Stat(filepath.Join(dir, "home/u/old")); !os.IsNotExist(err) {
		t.Fatal("folder still exists")
	}
	// Deleting the link itself is fine: its target stays.
	if _, err := fs.Delete(ctx, "/home/u/etc-link"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "etc/passwd")); err != nil {
		t.Fatal("deleting a link removed its target")
	}
}

func TestUsageAndLargest(t *testing.T) {
	fs, _ := setup(t)
	ctx := context.Background()
	entries, total, _, err := fs.Usage(ctx, "/var/log/app")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Name != "big.log" || total < entries[0].Size {
		t.Fatalf("usage %+v total %d", entries, total)
	}
	files, _, err := fs.Largest(ctx, "/", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Path != "/var/log/app/big.log" || files[1].Path != "/home/u/old/a.tar" {
		t.Fatalf("largest %+v", files)
	}
}

func TestWriteMkdirRename(t *testing.T) {
	fs, dir := setup(t)
	ctx := context.Background()
	if err := fs.Write(ctx, "/home/u/keep/note.txt", []byte("hi")); err != nil {
		t.Fatal(err)
	}
	if err := fs.Write(ctx, "/etc/hosts", []byte("x")); err == nil {
		t.Fatal("writing /etc was allowed")
	}
	if err := fs.Mkdir(ctx, "/home/u/keep/sub"); err != nil {
		t.Fatal(err)
	}
	if err := fs.Rename(ctx, "/home/u/keep/note.txt", "/home/u/keep/sub/note.txt"); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "home/u/keep/sub/note.txt")); err != nil || string(b) != "hi" {
		t.Fatalf("read %q %v", b, err)
	}
	if err := fs.Rename(ctx, "/home/u/keep/sub/note.txt", "/etc/note.txt"); err == nil {
		t.Fatal("moving into /etc was allowed")
	}
	data, _, err := fs.Read("/etc/passwd")
	if err != nil || len(data) != 10 {
		t.Fatalf("reading a protected file: %v", err)
	}
}

type failingMounts struct{}

func (failingMounts) BindSources(context.Context) ([]string, []string, error) {
	return nil, nil, os.ErrPermission
}

func TestChangesFailClosedWithoutMounts(t *testing.T) {
	fs, _ := setup(t)
	fs.Mounts = failingMounts{}
	if _, err := fs.Delete(context.Background(), "/home/u/old"); err == nil {
		t.Fatal("deleted although the container mounts were unknown")
	}
}

func TestDeleteInsideForeignMountBlocked(t *testing.T) {
	fs, dir := setup(t)
	if err := os.WriteFile(filepath.Join(dir, "srv/app/data/x.yml"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Delete(context.Background(), "/srv/app/data/x.yml"); err == nil {
		t.Fatal("deleted a file inside a running container's mount")
	}
}

func TestListCountsItemsAndFollowsFolderLinks(t *testing.T) {
	fs, dir := setup(t)
	if err := os.Symlink("var", filepath.Join(dir, "varlink")); err != nil {
		t.Fatal(err)
	}
	list, _, err := fs.List("/")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Entry{}
	for _, e := range list {
		got[e.Name] = e
	}
	if got["home"].Items != 1 || got["var"].Items != 1 {
		t.Fatalf("items: home %d var %d", got["home"].Items, got["var"].Items)
	}
	if l := got["varlink"]; !l.LinkDir || l.Items != 1 {
		t.Fatalf("folder link: %+v", l)
	}
	if list[len(list)-1].Type == "dir" {
		t.Fatal("folders are not listed first")
	}
}
