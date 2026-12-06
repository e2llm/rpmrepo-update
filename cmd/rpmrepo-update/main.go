package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/e2llm/rpmrepo-update/pkg/backend"
	"github.com/e2llm/rpmrepo-update/pkg/repo"
)

var version = "dev"

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	root := flag.NewFlagSet("rpmrepo-update", flag.ContinueOnError)
	root.SetOutput(os.Stderr)

	var backendType string
	var repoRoot string
	var logLevel string
	var outputFormat string
	var showVersion bool
	var signRepodata bool
	var gpgKey string
	var signRPMs bool
	var s3Endpoint string
	var s3Region string
	var s3DisableETag bool
	root.StringVar(&backendType, "backend", "fs", "backend to use (fs, s3)")
	root.StringVar(&repoRoot, "repo-root", "", "repository root path or URI")
	root.StringVar(&logLevel, "log-level", "info", "log level (info, debug)")
	root.StringVar(&outputFormat, "output", "text", "output format for commands that support it (text, json)")
	root.BoolVar(&showVersion, "version", false, "print version and exit")
	root.BoolVar(&signRepodata, "sign-repodata", false, "sign repomd.xml with gpg (requires --gpg-key or default key)")
	root.StringVar(&gpgKey, "gpg-key", "", "GPG key ID to use when signing (default: gpg defaults)")
	root.BoolVar(&signRPMs, "sign-rpms", false, "re-sign RPMs before adding (GPG)")
	root.StringVar(&s3Endpoint, "s3-endpoint", "", "S3 endpoint URL for S3-compatible storage (e.g., MinIO)")
	root.StringVar(&s3Region, "s3-region", "", "S3 region (defaults to AWS SDK configuration)")
	root.BoolVar(&s3DisableETag, "s3-disable-etag", false, "disable ETag-based conflict detection (for R2, etc.)")
	root.Usage = func() {
		_, _ = fmt.Fprintf(root.Output(), "Usage: rpmrepo-update [global flags] <command> [args]\n")
		_, _ = fmt.Fprintf(root.Output(), "Commands: init, add, remove, check\n\n")
		root.PrintDefaults()
	}

	if err := root.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if showVersion {
		_, _ = fmt.Fprintf(os.Stdout, "%s\n", version)
		return nil
	}

	remaining := root.Args()
	if len(remaining) == 0 {
		root.Usage()
		return fmt.Errorf("missing command")
	}

	s3Opts := s3Options{endpoint: s3Endpoint, region: s3Region, disableETag: s3DisableETag}
	switch remaining[0] {
	case "init":
		return runInit(ctx, backendType, repoRoot, s3Opts, logLevel, signRepodata, gpgKey, remaining[1:])
	case "add":
		return runAdd(ctx, backendType, repoRoot, s3Opts, logLevel, signRPMs, signRepodata, gpgKey, remaining[1:])
	case "remove":
		return runRemove(ctx, backendType, repoRoot, s3Opts, logLevel, signRepodata, gpgKey, remaining[1:])

	case "check":
		return runCheck(ctx, backendType, repoRoot, s3Opts, logLevel, outputFormat, remaining[1:])
	default:
		return fmt.Errorf("unknown command %q", remaining[0])
	}
}

type s3Options struct {
	endpoint    string
	region      string
	disableETag bool
}

func runInit(ctx context.Context, backendType, repoRoot string, s3Opts s3Options, logLevel string, signRepodata bool, gpgKey string, args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	var checksum string
	var force bool
	fs.StringVar(&checksum, "checksum", "sha256", "checksum algorithm (sha256 or sha512)")
	fs.BoolVar(&force, "force", false, "overwrite existing repomd.xml")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if repoRoot == "" {
		return fmt.Errorf("--repo-root is required")
	}
	b, err := buildBackend(ctx, backendType, repoRoot, s3Opts)
	if err != nil {
		return err
	}
	defer closeBackend(b)
	r, err := newRepoWithLogger(b, logLevel)
	if err != nil {
		return err
	}
	r.SignRepodata = signRepodata
	r.GPGKey = gpgKey
	if err := r.InitRepo(ctx, checksum, force); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(os.Stdout, "initialized repo at %s (checksum: %s)\n", repoRoot, checksum)
	return nil
}

func runAdd(ctx context.Context, backendType, repoRoot string, s3Opts s3Options, logLevel string, signRPMs bool, signRepodata bool, gpgKey string, args []string) error {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var replaceExisting bool
	var dryRun bool
	var duplicatePolicy string
	var allowUnknown bool
	var destPrefix string
	fs.BoolVar(&replaceExisting, "replace-existing", false, "replace packages with the same NEVRA")
	fs.BoolVar(&dryRun, "dry-run", false, "show planned changes without writing")
	fs.StringVar(&duplicatePolicy, "on-duplicate", "error", "behavior when NEVRA exists (error|replace)")
	fs.BoolVar(&allowUnknown, "allow-unknown", true, "preserve unknown metadata types instead of error")
	fs.StringVar(&destPrefix, "dest-prefix", "", "destination prefix for RPMs inside repo (default: basename in root)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if repoRoot == "" {
		return fmt.Errorf("--repo-root is required")
	}
	rpmPaths := fs.Args()
	if len(rpmPaths) == 0 {
		return fmt.Errorf("add requires at least one RPM path")
	}
	b, err := buildBackend(ctx, backendType, repoRoot, s3Opts)
	if err != nil {
		return err
	}
	defer closeBackend(b)
	r, err := newRepoWithLogger(b, logLevel)
	if err != nil {
		return err
	}
	if duplicatePolicy == "replace" {
		replaceExisting = true
	} else if duplicatePolicy != "error" {
		return fmt.Errorf("invalid --on-duplicate %q", duplicatePolicy)
	}
	r.AllowUnknown = allowUnknown
	r.DestPrefix = destPrefix
	r.SignRepodata = signRepodata
	r.GPGKey = gpgKey
	if err := r.AddRPMs(ctx, rpmPaths, replaceExisting, dryRun, signRPMs); err != nil {
		return err
	}
	if dryRun {
		for _, p := range rpmPaths {
			_, _ = fmt.Fprintf(os.Stdout, "would add %s\n", p)
		}
	} else {
		for _, p := range rpmPaths {
			_, _ = fmt.Fprintf(os.Stdout, "added %s\n", p)
		}
	}
	return nil
}

func runRemove(ctx context.Context, backendType, repoRoot string, s3Opts s3Options, logLevel string, signRepodata bool, gpgKey string, args []string) error {
	fs := flag.NewFlagSet("remove", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var deleteFiles bool
	var byNEVRA bool
	var dryRun bool
	var allowUnknown bool
	fs.BoolVar(&deleteFiles, "delete-files", false, "delete matching RPM files")
	fs.BoolVar(&byNEVRA, "by-nevra", false, "treat identifiers as NEVRA instead of filenames")
	fs.BoolVar(&dryRun, "dry-run", false, "show planned changes without writing")
	fs.BoolVar(&allowUnknown, "allow-unknown", true, "preserve unknown metadata types instead of error")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if repoRoot == "" {
		return fmt.Errorf("--repo-root is required")
	}
	ids := fs.Args()
	if len(ids) == 0 {
		return fmt.Errorf("remove requires at least one identifier")
	}
	b, err := buildBackend(ctx, backendType, repoRoot, s3Opts)
	if err != nil {
		return err
	}
	defer closeBackend(b)
	r, err := newRepoWithLogger(b, logLevel)
	if err != nil {
		return err
	}
	r.AllowUnknown = allowUnknown
	r.SignRepodata = signRepodata
	r.GPGKey = gpgKey
	if err := r.RemoveRPMs(ctx, ids, byNEVRA, deleteFiles, dryRun); err != nil {
		return err
	}
	if dryRun {
		for _, id := range ids {
			_, _ = fmt.Fprintf(os.Stdout, "would remove %s\n", id)
		}
	} else {
		for _, id := range ids {
			_, _ = fmt.Fprintf(os.Stdout, "removed %s\n", id)
		}
	}
	return nil
}

func runCheck(ctx context.Context, backendType, repoRoot string, s3Opts s3Options, logLevel, outputFormat string, args []string) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if repoRoot == "" {
		return fmt.Errorf("--repo-root is required")
	}
	b, err := buildBackend(ctx, backendType, repoRoot, s3Opts)
	if err != nil {
		return err
	}
	defer closeBackend(b)
	r, err := newRepoWithLogger(b, logLevel)
	if err != nil {
		return err
	}
	result := r.CheckDetailed(ctx)
	if result.Err != nil {
		return result.Err
	}
	switch outputFormat {
	case "text":
		for _, w := range result.Warnings {
			_, _ = fmt.Fprintf(os.Stdout, "warn: %s\n", w)
		}
		_, _ = fmt.Fprintf(os.Stdout, "repo ok at %s\n", repoRoot)
	case "json":
		if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
			return fmt.Errorf("encode json: %w", err)
		}
	default:
		return fmt.Errorf("unknown output format %q", outputFormat)
	}
	return nil
}

func buildBackend(ctx context.Context, backendType, repoRoot string, s3Opts s3Options) (backend.Backend, error) {
	switch backendType {
	case "fs":
		return backend.NewFSBackend(repoRoot), nil
	case "s3":
		return backend.NewS3Backend(ctx, repoRoot, s3Opts.endpoint, s3Opts.region, s3Opts.disableETag)
	default:
		return nil, fmt.Errorf("backend %q not implemented", backendType)
	}
}

func closeBackend(b backend.Backend) {
	if closer, ok := b.(io.Closer); ok {
		_ = closer.Close()
	}
}

func newRepoWithLogger(b backend.Backend, level string) (*repo.Repo, error) {
	r := repo.New(b)
	switch strings.ToLower(level) {
	case "error":
		r.WithLogger(io.Discard)
	case "info", "debug":
		// future: emit debug logs.
	default:
		return nil, fmt.Errorf("unknown log level %q", level)
	}
	return r, nil
}
