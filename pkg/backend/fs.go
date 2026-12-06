package backend

import (
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type FSBackend struct {
	root string

	mu     sync.Mutex
	dir    *os.Root
	closed bool
}

// NewFSBackend opens the configured root on first use. The first write can
// create a missing root. Call Close when finished with the backend.
func NewFSBackend(root string) *FSBackend {
	return &FSBackend{root: root}
}

func (b *FSBackend) RepoRoot() string {
	return b.root
}

// rootDir pins the caller-selected directory for all subsequent operations.
func (b *FSBackend) rootDir(ctx context.Context, create bool) (*os.Root, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil, fs.ErrClosed
	}
	if b.dir == nil {
		name := filepath.Clean(b.root)
		if create {
			if err := os.MkdirAll(name, 0o755); err != nil {
				return nil, err
			}
		}
		root, err := os.OpenRoot(name)
		if err != nil {
			return nil, err
		}
		b.dir = root
	}
	return b.dir, nil
}

// Close releases the open repository directory.
func (b *FSBackend) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	if b.dir == nil {
		return nil
	}
	err := b.dir.Close()
	b.dir = nil
	return err
}

func (b *FSBackend) ListRepodata(ctx context.Context) ([]string, error) {
	root, err := b.rootDir(ctx, false)
	if err != nil {
		return nil, err
	}
	entries, err := fs.ReadDir(root.FS(), "repodata")
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		paths = append(paths, "repodata/"+entry.Name())
	}
	return paths, nil
}

func (b *FSBackend) ReadFile(ctx context.Context, path string) ([]byte, error) {
	root, err := b.rootDir(ctx, false)
	if err != nil {
		return nil, err
	}
	return root.ReadFile(filepath.FromSlash(path))
}

func (b *FSBackend) Exists(ctx context.Context, path string) (bool, error) {
	root, err := b.rootDir(ctx, false)
	if err == nil {
		_, err = root.Stat(filepath.FromSlash(path))
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (b *FSBackend) ListRPMs(ctx context.Context) ([]string, error) {
	root, err := b.rootDir(ctx, false)
	if err != nil {
		return nil, err
	}
	var rpms []string
	err = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && path == "repodata" {
			return fs.SkipDir
		}
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".rpm") {
			rpms = append(rpms, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rpms, nil
}

func (b *FSBackend) WriteFile(ctx context.Context, path string, data []byte) (err error) {
	name := filepath.FromSlash(path)
	if !filepath.IsLocal(name) {
		return &fs.PathError{Op: "write", Path: path, Err: fs.ErrInvalid}
	}
	root, err := b.rootDir(ctx, true)
	if err != nil {
		return err
	}
	dir := filepath.Dir(name)
	// Keep the temporary file, rename, and cleanup in the same directory.
	parent, err := root.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		parent, err = root.OpenRoot(dir)
	}
	if err != nil {
		return err
	}
	defer func() { _ = parent.Close() }()
	tmpName := ".tmp-rpmrepo-" + rand.Text()
	tmp, err := parent.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = parent.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return parent.Rename(tmpName, filepath.Base(name))
}

func (b *FSBackend) DeleteFile(ctx context.Context, path string) error {
	root, err := b.rootDir(ctx, false)
	if err == nil {
		err = root.Remove(filepath.FromSlash(path))
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
