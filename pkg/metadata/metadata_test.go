package metadata

import (
	"bytes"
	"reflect"
	"testing"
	"time"
)

func TestRenderParseRoundTrip(t *testing.T) {
	pkgs := []Package{
		{
			Name:         "foo",
			Arch:         "x86_64",
			Version:      "1.0",
			Release:      "1",
			ChecksumType: "sha256",
			PkgID:        "abcdef",
			Files: []File{
				{Path: "/usr/bin/foo"},
			},
		},
	}
	primaryXML, filelistsXML, otherXML, err := RenderCoreXML(pkgs)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	outPkgs, err := ParsePackagesFromXML(primaryXML, filelistsXML, otherXML)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(outPkgs) != 1 {
		t.Fatalf("expected 1 package, got %d", len(outPkgs))
	}
	got := outPkgs[0]
	if got.Name != "foo" || got.Arch != "x86_64" {
		t.Fatalf("unexpected package: %+v", got)
	}
	if len(got.Files) != 1 || got.Files[0].Path != "/usr/bin/foo" {
		t.Fatalf("unexpected files: %+v", got.Files)
	}
}

func TestBuildEmptyCoreFiles(t *testing.T) {
	now := time.Unix(0, 0)
	files, repomd, err := BuildEmptyCoreFiles("sha256", now)
	if err != nil {
		t.Fatalf("BuildEmptyCoreFiles: %v", err)
	}
	if len(files) != 3 {
		t.Fatalf("expected 3 core files, got %d", len(files))
	}
	if repomd.Revision == "" {
		t.Fatalf("expected revision to be set")
	}
}

func TestBuildEmptyCoreFilesSHA512(t *testing.T) {
	now := time.Unix(0, 0)
	files, _, err := BuildEmptyCoreFiles("sha512", now)
	if err != nil {
		t.Fatalf("BuildEmptyCoreFiles with sha512: %v", err)
	}
	if len(files) != 3 {
		t.Fatalf("expected 3 core files, got %d", len(files))
	}
	// SHA512 checksums are 128 hex chars
	for _, f := range files {
		if len(f.Checksum) != 128 {
			t.Errorf("expected SHA512 checksum (128 chars), got %d chars", len(f.Checksum))
		}
	}
}

func TestBuildEmptyCoreFilesInvalidChecksum(t *testing.T) {
	now := time.Unix(0, 0)
	_, _, err := BuildEmptyCoreFiles("md5", now)
	if err == nil {
		t.Fatal("expected error for unsupported checksum algorithm")
	}
}

func TestComputeChecksum(t *testing.T) {
	data := []byte("hello world")

	sha256sum, err := ComputeChecksum(data, "sha256")
	if err != nil {
		t.Fatalf("ComputeChecksum sha256: %v", err)
	}
	if len(sha256sum) != 64 {
		t.Errorf("expected 64 hex chars for sha256, got %d", len(sha256sum))
	}

	sha512sum, err := ComputeChecksum(data, "sha512")
	if err != nil {
		t.Fatalf("ComputeChecksum sha512: %v", err)
	}
	if len(sha512sum) != 128 {
		t.Errorf("expected 128 hex chars for sha512, got %d", len(sha512sum))
	}
}

func TestComputeChecksumUnsupported(t *testing.T) {
	_, err := ComputeChecksum([]byte("data"), "md5")
	if err == nil {
		t.Fatal("expected error for unsupported algorithm")
	}
}

func TestSupportedChecksum(t *testing.T) {
	tests := []struct {
		alg  string
		want bool
	}{
		{"sha256", true},
		{"SHA256", true},
		{"sha512", true},
		{"SHA512", true},
		{"md5", false},
		{"sha1", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := SupportedChecksum(tt.alg); got != tt.want {
			t.Errorf("SupportedChecksum(%q) = %v, want %v", tt.alg, got, tt.want)
		}
	}
}

func TestRenderParseRoundTripEmpty(t *testing.T) {
	// Test with empty package list
	primaryXML, filelistsXML, otherXML, err := RenderCoreXML([]Package{})
	if err != nil {
		t.Fatalf("render empty: %v", err)
	}

	outPkgs, err := ParsePackagesFromXML(primaryXML, filelistsXML, otherXML)
	if err != nil {
		t.Fatalf("parse empty: %v", err)
	}
	if len(outPkgs) != 0 {
		t.Fatalf("expected 0 packages, got %d", len(outPkgs))
	}
}

func TestRenderParseRoundTripMultiple(t *testing.T) {
	pkgs := []Package{
		{
			Name:         "foo",
			Arch:         "x86_64",
			Version:      "1.0",
			Release:      "1",
			ChecksumType: "sha256",
			PkgID:        "abcdef123",
		},
		{
			Name:         "bar",
			Arch:         "noarch",
			Version:      "2.0",
			Release:      "1",
			ChecksumType: "sha256",
			PkgID:        "fedcba321",
		},
	}

	primaryXML, filelistsXML, otherXML, err := RenderCoreXML(pkgs)
	if err != nil {
		t.Fatalf("render: %v", err)
	}

	outPkgs, err := ParsePackagesFromXML(primaryXML, filelistsXML, otherXML)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(outPkgs) != 2 {
		t.Fatalf("expected 2 packages, got %d", len(outPkgs))
	}
}

func TestRenderParseRoundTripWithDeps(t *testing.T) {
	pkgs := []Package{
		{
			Name:         "foo",
			Arch:         "x86_64",
			Version:      "1.0",
			Release:      "1",
			ChecksumType: "sha256",
			PkgID:        "abcdef",
			License:      "MIT", Vendor: "example", Group: "test", SourceRPM: "foo.src.rpm",
			BuildHost: "builder", HeaderStart: 96, HeaderEnd: 2048,
			Conflicts: []Relation{{Name: "oldfoo"}},
			Obsoletes: []Relation{{Name: "olderfoo", Flags: "LT", Ver: "1"}},
			Requires: []Relation{
				{Name: "bar", Flags: "GE", Ver: "1.0"},
			},
			Provides: []Relation{
				{Name: "foo", Flags: "EQ", Ver: "1.0", Rel: "1"},
			},
		},
	}

	primaryXML, filelistsXML, otherXML, err := RenderCoreXML(pkgs)
	if err != nil {
		t.Fatalf("render: %v", err)
	}

	// An independent producer can bind the RPM namespace to any prefix.
	primaryXML = bytes.ReplaceAll(primaryXML, []byte("rpm:"), []byte("r:"))
	primaryXML = bytes.ReplaceAll(primaryXML, []byte("xmlns:rpm="), []byte("xmlns:r="))
	outPkgs, err := ParsePackagesFromXML(primaryXML, filelistsXML, otherXML)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(outPkgs) != 1 {
		t.Fatalf("expected 1 package, got %d", len(outPkgs))
	}
	if !reflect.DeepEqual(outPkgs[0], pkgs[0]) {
		t.Errorf("package changed on round-trip:\ngot  %+v\nwant %+v", outPkgs[0], pkgs[0])
	}
}
