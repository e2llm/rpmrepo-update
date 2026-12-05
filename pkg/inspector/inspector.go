package inspector

import (
	"bytes"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"syscall"

	"github.com/sassoftware/go-rpmutils"

	"github.com/e2llm/rpmrepo-update/pkg/metadata"
)

// InspectRPM reads the RPM headers and hashes the exact bytes to be published.
func InspectRPM(rpmPath string, rpmData []byte, info fs.FileInfo, checksumAlg, destRelPath string) (metadata.Package, error) {
	h, err := rpmutils.ReadHeader(bytes.NewReader(rpmData))
	if err != nil {
		return metadata.Package{}, fmt.Errorf("parse rpm %s: %w", rpmPath, err)
	}
	nevra, err := h.GetNEVRA()
	if err != nil {
		return metadata.Package{}, fmt.Errorf("read NEVRA from %s: %w", rpmPath, err)
	}
	epoch, err := strconv.Atoi(nevra.Epoch)
	if err != nil {
		return metadata.Package{}, fmt.Errorf("read epoch from %s: %w", rpmPath, err)
	}
	pkgID, err := metadata.ComputeChecksum(rpmData, checksumAlg)
	if err != nil {
		return metadata.Package{}, fmt.Errorf("checksum rpm %s: %w", rpmPath, err)
	}
	headerRange := h.GetRange()
	out := metadata.Package{
		Name:         nevra.Name,
		Arch:         nevra.Arch,
		Epoch:        epoch,
		Version:      nevra.Version,
		Release:      nevra.Release,
		TimeFile:     info.ModTime().Unix(),
		SizePackage:  uint64(len(rpmData)),
		Location:     destRelPath,
		PkgID:        pkgID,
		ChecksumType: checksumAlg,
		HeaderStart:  headerRange.Start,
		HeaderEnd:    headerRange.End,
	}

	// These descriptive tags are optional. Summaries and descriptions can contain
	// several translations, which the repository has historically joined with newlines.
	summary, _ := h.GetStrings(rpmutils.SUMMARY)
	description, _ := h.GetStrings(rpmutils.DESCRIPTION)
	out.Summary = strings.Join(summary, "\n")
	out.Description = strings.Join(description, "\n")
	out.License, _ = h.GetString(rpmutils.LICENSE)
	out.Vendor, _ = h.GetString(rpmutils.VENDOR)
	if groups, _ := h.GetStrings(rpmutils.GROUP); len(groups) > 0 {
		out.Group = groups[0]
	}
	out.BuildHost, _ = h.GetString(rpmutils.BUILDHOST)
	out.SourceRPM, _ = h.GetString(rpmutils.SOURCERPM)
	out.URL, _ = h.GetString(rpmutils.URL)
	out.Packager, _ = h.GetString(rpmutils.PACKAGER)
	buildTime, _ := h.GetUint32(rpmutils.BUILDTIME)
	out.TimeBuild = int64(buildTime)
	out.SizeInstalled, _ = h.GetUint64Fallback(rpmutils.SIZE, rpmutils.LONGSIZE)
	out.SizeArchive, _ = h.GetUint64Fallback(rpmutils.SIG_PAYLOADSIZE, rpmutils.SIG_LONGARCHIVESIZE)
	if out.SizeArchive == 0 {
		out.SizeArchive, _ = h.GetUint64(rpmutils.ARCHIVESIZE)
	}

	for _, group := range []struct {
		dest                   *[]metadata.Relation
		names, flags, versions int
	}{
		{&out.Provides, rpmutils.PROVIDENAME, rpmutils.PROVIDEFLAGS, rpmutils.PROVIDEVERSION},
		{&out.Requires, rpmutils.REQUIRENAME, rpmutils.REQUIREFLAGS, rpmutils.REQUIREVERSION},
		{&out.Conflicts, rpmutils.CONFLICTNAME, rpmutils.CONFLICTFLAGS, rpmutils.CONFLICTVERSION},
		{&out.Obsoletes, rpmutils.OBSOLETENAME, rpmutils.OBSOLETEFLAGS, rpmutils.OBSOLETEVERSION},
	} {
		*group.dest, err = readRelations(h, group.names, group.flags, group.versions)
		if err != nil {
			return metadata.Package{}, fmt.Errorf("read dependency tags from %s: %w", rpmPath, err)
		}
	}
	files, err := h.GetFiles()
	if err != nil {
		return metadata.Package{}, fmt.Errorf("read files from %s: %w", rpmPath, err)
	}
	for _, f := range files {
		entry := metadata.File{Path: f.Name()}
		if f.Flags()&rpmutils.RPMFILE_GHOST != 0 {
			entry.Type = "ghost"
		} else if f.Mode()&syscall.S_IFMT == syscall.S_IFDIR {
			entry.Type = "dir"
		}
		out.Files = append(out.Files, entry)
	}
	times, _ := h.GetUint32s(rpmutils.CHANGELOGTIME)
	names, _ := h.GetStrings(rpmutils.CHANGELOGNAME)
	texts, _ := h.GetStrings(rpmutils.CHANGELOGTEXT)
	for i := range min(len(times), len(names), len(texts)) {
		out.Changelogs = append(out.Changelogs, metadata.Changelog{Author: names[i], Date: int64(times[i]), Text: texts[i]})
	}
	return out, nil
}

func readRelations(h *rpmutils.RpmHeader, nameTag, flagsTag, versionTag int) ([]metadata.Relation, error) {
	if !h.HasTag(nameTag) {
		return nil, nil
	}
	names, err := h.GetStrings(nameTag)
	if err != nil {
		return nil, err
	}
	flags, err := h.GetUint32s(flagsTag)
	if err != nil {
		return nil, err
	}
	versions, err := h.GetStrings(versionTag)
	if err != nil {
		return nil, err
	}
	if len(names) != len(flags) || len(names) != len(versions) {
		return nil, fmt.Errorf("inconsistent lengths for dependency tags %d, %d, %d", nameTag, flagsTag, versionTag)
	}
	relations := make([]metadata.Relation, len(names))
	for i, name := range names {
		version := versions[i]
		var epoch int
		if e, rest, ok := strings.Cut(version, ":"); ok {
			epoch, err = strconv.Atoi(e)
			if err != nil {
				return nil, fmt.Errorf("dependency %s epoch: %w", name, err)
			}
			version = rest
		}
		ver, rel, _ := strings.Cut(version, "-")
		comparison, pre := depFlagsToString(flags[i])
		relations[i] = metadata.Relation{Name: name, Flags: comparison, Epoch: epoch, Ver: ver, Rel: rel, Pre: pre}
	}
	return relations, nil
}

func depFlagsToString(flags uint32) (string, bool) {
	pre := flags&rpmutils.RPMSENSE_PREREQ != 0
	switch flags & (rpmutils.RPMSENSE_LESS | rpmutils.RPMSENSE_GREATER | rpmutils.RPMSENSE_EQUAL) {
	case rpmutils.RPMSENSE_LESS | rpmutils.RPMSENSE_EQUAL:
		return "LE", pre
	case rpmutils.RPMSENSE_GREATER | rpmutils.RPMSENSE_EQUAL:
		return "GE", pre
	case rpmutils.RPMSENSE_LESS:
		return "LT", pre
	case rpmutils.RPMSENSE_GREATER:
		return "GT", pre
	case rpmutils.RPMSENSE_EQUAL:
		return "EQ", pre
	default:
		return "", pre
	}
}
