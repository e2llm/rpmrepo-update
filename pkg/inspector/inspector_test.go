package inspector

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/sassoftware/go-rpmutils"

	"github.com/e2llm/rpmrepo-update/pkg/metadata"
)

func TestDepFlagsToString(t *testing.T) {
	tests := []struct {
		flags   uint32
		want    string
		wantPre bool
	}{
		{0, "", false},
		{rpmutils.RPMSENSE_EQUAL, "EQ", false},
		{rpmutils.RPMSENSE_LESS, "LT", false},
		{rpmutils.RPMSENSE_GREATER, "GT", false},
		{rpmutils.RPMSENSE_LESS | rpmutils.RPMSENSE_EQUAL, "LE", false},
		{rpmutils.RPMSENSE_GREATER | rpmutils.RPMSENSE_EQUAL, "GE", false},
		{rpmutils.RPMSENSE_PREREQ, "", true},
		{rpmutils.RPMSENSE_EQUAL | rpmutils.RPMSENSE_PREREQ, "EQ", true},
	}

	for _, tt := range tests {
		got, pre := depFlagsToString(tt.flags)
		if got != tt.want {
			t.Errorf("depFlagsToString(%d) = %q, want %q", tt.flags, got, tt.want)
		}
		if pre != tt.wantPre {
			t.Errorf("depFlagsToString(%d) pre = %v, want %v", tt.flags, pre, tt.wantPre)
		}
	}
}

func TestInspectRPM(t *testing.T) {
	const path = "../../testdata/rpmrepo-fixture-1.0-1.noarch.rpm"
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := InspectRPM(path, data, info, "sha256", "packages/fixture.rpm")
	if err != nil {
		t.Fatal(err)
	}
	if pkg.NEVRA() != "rpmrepo-fixture-1.0-1.noarch" || pkg.License != "MIT" ||
		pkg.SizePackage != uint64(len(data)) || pkg.Location != "packages/fixture.rpm" ||
		pkg.HeaderStart <= 0 || pkg.HeaderEnd <= pkg.HeaderStart || pkg.HeaderEnd >= len(data) {
		t.Fatalf("unexpected package metadata: %+v", pkg)
	}
	wantRequire := metadata.Relation{Name: "rpmrepo-runtime", Flags: "GE", Epoch: 2, Ver: "3.4", Rel: "5"}
	wantProvide := metadata.Relation{Name: "rpmrepo-virtual", Flags: "EQ", Epoch: 1, Ver: "2.0", Rel: "3"}
	if !slices.Contains(pkg.Requires, wantRequire) || !slices.Contains(pkg.Provides, wantProvide) {
		t.Fatalf("requires %v, provides %v", pkg.Requires, pkg.Provides)
	}
	if !slices.Contains(pkg.Files, metadata.File{Type: "dir", Path: "/usr/share/rpmrepo-fixture"}) ||
		len(pkg.Changelogs) != 1 || pkg.Changelogs[0].Text != "- Add the fixture." {
		t.Fatalf("files %v, changelogs %v", pkg.Files, pkg.Changelogs)
	}
}

// TestInspectRPMInvalidData tests that InspectRPM returns an error for invalid data
func TestInspectRPMInvalidData(t *testing.T) {
	invalidData := []byte("not a valid RPM file")

	// Create a mock FileInfo
	mockInfo := mockFileInfo{size: int64(len(invalidData))}

	_, err := InspectRPM("test.rpm", invalidData, mockInfo, "sha256", "test.rpm")
	if err == nil {
		t.Error("InspectRPM should return error for invalid RPM data")
	}
}

// TestInspectRPMEmptyData tests that InspectRPM returns an error for empty data
func TestInspectRPMEmptyData(t *testing.T) {
	mockInfo := mockFileInfo{size: 0}

	_, err := InspectRPM("test.rpm", []byte{}, mockInfo, "sha256", "test.rpm")
	if err == nil {
		t.Error("InspectRPM should return error for empty RPM data")
	}
}

// mockFileInfo implements fs.FileInfo for testing
type mockFileInfo struct {
	size int64
}

func (m mockFileInfo) Name() string       { return "test.rpm" }
func (m mockFileInfo) Size() int64        { return m.size }
func (m mockFileInfo) Mode() os.FileMode  { return 0o644 }
func (m mockFileInfo) ModTime() time.Time { return time.Now() }
func (m mockFileInfo) IsDir() bool        { return false }
func (m mockFileInfo) Sys() interface{}   { return nil }
