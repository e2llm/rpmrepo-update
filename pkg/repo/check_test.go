package repo

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/e2llm/rpmrepo-update/pkg/metadata"
)

type observedCheckBackend struct {
	*memBackend
	reads     map[string]int
	listCalls int
	statPaths []string
}

func (b *observedCheckBackend) ReadFile(ctx context.Context, path string) ([]byte, error) {
	b.reads[path]++
	return b.memBackend.ReadFile(ctx, path)
}

func (b *observedCheckBackend) ListRPMs(ctx context.Context) ([]string, error) {
	b.listCalls++
	return b.memBackend.ListRPMs(ctx)
}

func (b *observedCheckBackend) Exists(ctx context.Context, path string) (bool, error) {
	b.statPaths = append(b.statPaths, path)
	return b.memBackend.Exists(ctx, path)
}

func TestCheckReadsEachIndexOnce(t *testing.T) {
	for _, tc := range []struct {
		name      string
		populated bool
	}{
		{"empty", false},
		{"populated", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			store := newMemBackend()
			repo := New(store)
			if err := repo.InitRepo(ctx, "sha256", false); err != nil {
				t.Fatal(err)
			}
			var wantStats []string
			wantLists := 0
			if tc.populated {
				if err := repo.AddRPMs(ctx, []string{testRPM}, false, false, false); err != nil {
					t.Fatal(err)
				}
				wantStats = []string{filepath.Base(testRPM)}
				wantLists = 1
			} else {
				// An empty index skips RPM inventory, even after a metadata-only removal.
				store.files["leftover.rpm"] = []byte("unreferenced")
			}

			const manifest = "repodata/repomd.xml"
			md, err := metadata.ParseRepoMD(store.files[manifest])
			if err != nil {
				t.Fatal(err)
			}
			wantReads := map[string]int{manifest: 1}
			for _, entry := range md.Data {
				wantReads[entry.Location.Href] = 1
			}
			b := &observedCheckBackend{memBackend: store, reads: make(map[string]int)}
			if err := New(b).Check(ctx); err != nil {
				t.Fatal(err)
			}
			if len(wantReads) != 4 || !maps.Equal(b.reads, wantReads) {
				t.Errorf("read calls: got %v, want %v", b.reads, wantReads)
			}
			if b.listCalls != wantLists || !slices.Equal(b.statPaths, wantStats) {
				t.Errorf("inventory: got %d lists and %v stats, want %d and %v", b.listCalls, b.statPaths, wantLists, wantStats)
			}
		})
	}
}

func TestCheckKeepsIndexSizeErrors(t *testing.T) {
	ctx := t.Context()
	b := newMemBackend()
	r := New(b)
	if err := r.InitRepo(ctx, "sha512", false); err != nil {
		t.Fatal(err)
	}
	md, err := metadata.LoadRepoMD(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	primary, filelists, _ := metadata.GetCoreData(md)
	primary.Size++
	filelists.OpenSize++
	b.files["repodata/repomd.xml"], err = metadata.MarshalRepoMD(md)
	if err != nil {
		t.Fatal(err)
	}
	err = r.Check(ctx)
	if err == nil || !strings.Contains(err.Error(), "core primary size mismatch") ||
		!strings.Contains(err.Error(), "core filelists open-size mismatch") {
		t.Fatalf("expected both size errors, got %v", err)
	}
}
