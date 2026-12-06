package backend

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
)

func symlinkForTest(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		const privilegeNotHeld = syscall.Errno(1314) // Windows ERROR_PRIVILEGE_NOT_HELD
		if runtime.GOOS == "windows" && (errors.Is(err, fs.ErrPermission) || errors.Is(err, privilegeNotHeld)) {
			t.Skipf("symlink unavailable: %v", err)
		}
		t.Fatal(err)
	}
}

func TestFSBackendConfinement(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	b := newTestFSBackend(t, root)
	if err := b.WriteFile(ctx, "inside.rpm", []byte("inside")); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(base, "other")
	if err := os.Mkdir(other, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(other, "marker.rpm")
	if err := os.WriteFile(outside, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}

	checkBlocked := func(t *testing.T, name string) {
		t.Helper()
		if _, err := b.ReadFile(ctx, name); err == nil {
			t.Error("read outside repository succeeded")
		}
		if _, err := b.Exists(ctx, name); err == nil {
			t.Error("stat outside repository succeeded")
		}
		if err := b.WriteFile(ctx, name, []byte("new")); err == nil {
			t.Error("write outside repository succeeded")
		}
		if err := b.DeleteFile(ctx, name); err == nil {
			t.Error("delete outside repository succeeded")
		}
		data, err := os.ReadFile(outside)
		if err != nil || string(data) != "original" {
			t.Fatalf("sibling file changed: %q, %v", data, err)
		}
	}
	t.Run("parent", func(t *testing.T) { checkBlocked(t, "../other/marker.rpm") })
	t.Run("absolute", func(t *testing.T) { checkBlocked(t, outside) })
	t.Run("leaf symlink", func(t *testing.T) {
		link := filepath.Join(root, "leaf")
		symlinkForTest(t, outside, link)
		if _, err := b.ReadFile(ctx, "leaf"); err == nil {
			t.Fatal("read followed an outside link")
		}
		// Remove and atomic replacement operate on the link entry itself.
		if err := b.DeleteFile(ctx, "leaf"); err != nil {
			t.Fatal(err)
		}
		symlinkForTest(t, outside, link)
		if err := b.WriteFile(ctx, "leaf", []byte("local")); err != nil {
			t.Fatal(err)
		}
		got, err := b.ReadFile(ctx, "leaf")
		if err != nil || string(got) != "local" {
			t.Fatalf("replacement file: %q, %v", got, err)
		}
		got, err = os.ReadFile(outside)
		if err != nil || string(got) != "original" {
			t.Fatalf("sibling file changed: %q, %v", got, err)
		}
	})
	t.Run("directory symlink", func(t *testing.T) {
		symlinkForTest(t, filepath.Join("..", "other"), filepath.Join(root, "alias"))
		checkBlocked(t, "alias/marker.rpm")
		if err := b.WriteFile(ctx, "alias/new/file", []byte("new")); err == nil {
			t.Fatal("created a directory through an outside link")
		}
		if _, err := os.Stat(filepath.Join(other, "new")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("unexpected sibling directory: %v", err)
		}
		rpms, err := b.ListRPMs(ctx)
		if err != nil || !slices.Equal(rpms, []string{"inside.rpm"}) {
			t.Fatalf("RPM inventory: %v, %v", rpms, err)
		}
		symlinkForTest(t, "alias", filepath.Join(root, "repodata"))
		if _, err := b.ListRepodata(ctx); err == nil {
			t.Error("listed repodata through an outside link")
		}
	})
}

func TestFSBackendRelativeLinksAndAtomicWrites(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	b := newTestFSBackend(t, root)
	if err := b.WriteFile(ctx, "store/pkg.rpm", []byte("first")); err != nil {
		t.Fatal(err)
	}
	symlinkForTest(t, "store", filepath.Join(root, "packages"))
	if err := b.WriteFile(ctx, "packages/pkg.rpm", []byte("second")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "views"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlinkForTest(t, filepath.Join("..", "packages", "pkg.rpm"), filepath.Join(root, "views", "latest.rpm"))
	got, err := b.ReadFile(ctx, "views/latest.rpm")
	if err != nil || string(got) != "second" {
		t.Fatalf("read internal link: %q, %v", got, err)
	}
	if err := b.DeleteFile(ctx, "views/latest.rpm"); err != nil {
		t.Fatal(err)
	}
	if exists, err := b.Exists(ctx, "packages/pkg.rpm"); err != nil || !exists {
		t.Fatalf("unlink affected target: exists=%v, err=%v", exists, err)
	}
	if err := b.WriteFile(ctx, "store", []byte("file")); err == nil {
		t.Fatal("file replaced a populated directory")
	}
	matches, err := filepath.Glob(filepath.Join(root, ".tmp-rpmrepo-*"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("temporary files after failed rename: %v, %v", matches, err)
	}
}

func TestFSBackendRootLifetime(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	root := filepath.Join(base, "nested", "repo")
	b := newTestFSBackend(t, root)
	if exists, err := b.Exists(ctx, "pkg.rpm"); exists || err != nil {
		t.Fatalf("missing root: exists=%v, err=%v", exists, err)
	}
	if err := b.DeleteFile(ctx, "pkg.rpm"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a read or delete created the root: %v", err)
	}
	if err := b.WriteFile(ctx, "pkg.rpm", []byte("original")); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" { // Windows keeps an open directory from being renamed.
		if err := os.Rename(root, filepath.Join(base, "moved")); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(root, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got, err := b.ReadFile(ctx, "pkg.rpm")
	if err != nil || string(got) != "original" {
		t.Fatalf("lost the opened root: %q, %v", got, err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ReadFile(ctx, "pkg.rpm"); !errors.Is(err, fs.ErrClosed) {
		t.Fatalf("read after Close: %v", err)
	}
}
