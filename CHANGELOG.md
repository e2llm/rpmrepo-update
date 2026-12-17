# Changelog

## v1.3.4

- Rebuild with Go 1.27.5 to address security issues in HTTP, JSON and multipart processing. Replace existing v1.3.3 binaries to pick up these fixes.
- Update the AWS SDK for Go, S3 transfer manager, Smithy, compression and Go crypto and system dependencies. No CLI changes.
- For source builds, use Go 1.26.12 or Go 1.27.5 and later.

## v1.3.3

- Confine filesystem repository operations to the opened repository directory. Relative links that resolve inside the repository work for file access. Use relative in-tree targets for repository symlinks.
- `check` reads `repomd.xml` and each of the three core indexes once. It parses the same XML bytes whose checksums and sizes it verified. On S3 this saves three metadata GETs per successful check. Populated repositories still receive an RPM listing and one existence check per referenced package.
- Go library callers can release the filesystem directory handle with `FSBackend.Close()`.

## v1.3.2

- Preserve requirements, provides, conflicts, obsoletes and RPM header fields for existing packages when adding or removing another package.
- Compute each re-signed RPM’s size, checksum and header range from the bytes published to the repository.
- Reject unknown metadata before writing in strict mode. Publish the updated manifest before deleting removed RPMs.
- Update the AWS S3 SDK and transfer manager. Read RPM headers with go-rpmutils v0.5.0, removing the deprecated OpenPGP dependency. Source builds require Go 1.26 or later. Release binaries are built with Go 1.27.x.
- Include `SHA256SUMS` with the five Linux, macOS and Windows binaries. Both vulnerability scans and the real-RPM regression tests run in CI.

**Upgrading existing repositories.** If an earlier update dropped dependency fields, regenerate the affected metadata from the original RPMs. The fix preserves fields present in the index on subsequent updates.

## v1.3.1

- Security (Go stdlib): rebuilt on Go 1.25.11 — fixes `crypto/x509` quadratic hostname verification (CVE-2026-27145) and `net/textproto` error injection (CVE-2026-42507)
- Security (deps): bump `golang.org/x/crypto` v0.49.0 -> v0.52.0
- No functional changes

## v1.3.0

- Sign repomd.xml on `add` and `remove` when `--sign-repodata` is set (contribution by Jared Hamlin, #4)
- Fix CVE-2025-22869: bump golang.org/x/crypto to v0.49.0
- S3: migrate from deprecated `feature/s3/manager` to `feature/s3/transfermanager`
- Build: Go 1.25

## v1.2.1

- FS backend: Create files with 0644 permissions instead of 0600 (fixes #2)

## v1.2.0

- Build: Add Windows binary (amd64)
- S3: Add `--s3-region` flag to override AWS region
- S3: Add `--s3-disable-etag` flag for R2 and other S3-compatible storage without full ETag support

Note: On Windows, `--sign-rpms` is not available (requires rpmsign). `--sign-repodata` requires GPG4Win.

## v1.1.0

- S3: Use Upload Manager for multipart upload support (fixes large RPM uploads to MinIO)
- S3: Clean up temp files after successful copy
- Build: Static binaries (CGO_ENABLED=0) for Alpine/musl compatibility

## v1.0.0

- Initial release
- Backends: filesystem (`fs`) and S3 (`s3`) with MinIO support
- Commands: `init`, `add`, `remove`, `check`
- S3 atomic updates via ETag-based conflict detection
- GPG signing support for repodata and RPMs
- SHA-256 and SHA-512 checksum support
- Multi-arch binaries: linux/amd64, linux/arm64, darwin/amd64, darwin/arm64
