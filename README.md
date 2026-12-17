# rpmrepo-update

[![Go Version](https://img.shields.io/badge/Go-1.26.12+-00ADD8?logo=go)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

A fast, incremental RPM repository metadata updater written in Go. Add or remove packages from YUM/DNF repositories without downloading the entire repo.

## Why?

A CI job can publish a new package directly to an S3 or MinIO repository. The updater reads the active primary, filelists and other XML indexes and inspects the incoming RPMs. Existing RPM payloads stay in storage.

## Quick Example

```bash
# Add new RPM to S3-hosted repo — no full sync needed
rpmrepo-update --backend s3 --repo-root s3://my-bucket/repo add ./my-package-1.0.0.rpm
```

## Features

- **Incremental updates** - Add or remove RPMs without syncing entire repositories
- **Multiple backends** - Supports local filesystem and S3 (including S3-compatible storage like MinIO)
- **Conditional publication** - S3 compares the manifest ETag when replacing `repomd.xml`
- **GPG signing** - Sign repository metadata and RPM packages
- **Checksum support** - SHA-256 and SHA-512 checksums
- **Dry-run mode** - Preview changes before applying them

Update time and memory scale with the size of the repository metadata and incoming RPMs. To reduce repeated work, add a batch of RPMs in one command.

## Installation

### Release binaries

v1.3.4 includes binaries for Linux and macOS on amd64 and arm64, and Windows on amd64. Each release includes a `SHA256SUMS` manifest. Run the appropriate example in an empty directory. [Download v1.3.4](https://github.com/e2llm/rpmrepo-update/releases/tag/v1.3.4)

**Linux and macOS**

```sh
(
  set -eu
  case "$(uname -s)-$(uname -m)" in
    Linux-x86_64)  asset=rpmrepo-update-linux-amd64 ;;
    Linux-aarch64|Linux-arm64) asset=rpmrepo-update-linux-arm64 ;;
    Darwin-x86_64) asset=rpmrepo-update-darwin-amd64 ;;
    Darwin-arm64)  asset=rpmrepo-update-darwin-arm64 ;;
    *) echo "No release binary for this platform" >&2; exit 1 ;;
  esac
  base=https://github.com/e2llm/rpmrepo-update/releases/download/v1.3.4
  curl -fLO "$base/$asset"
  curl -fLO "$base/SHA256SUMS"
  awk -v name="$asset" '$2 == name { print; count++ } END { exit (count != 1) }' SHA256SUMS > selected.sha256
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum -c selected.sha256
  else
    shasum -a 256 -c selected.sha256
  fi
  sudo mkdir -p /usr/local/bin
  sudo install -m 0755 "$asset" /usr/local/bin/rpmrepo-update
  /usr/local/bin/rpmrepo-update --version
)
```

**Windows PowerShell**

```powershell
$ErrorActionPreference = 'Stop'
$base = 'https://github.com/e2llm/rpmrepo-update/releases/download/v1.3.4'
$asset = 'rpmrepo-update-windows-amd64.exe'
Invoke-WebRequest "$base/$asset" -OutFile $asset
Invoke-WebRequest "$base/SHA256SUMS" -OutFile SHA256SUMS
$entry = Get-Content SHA256SUMS | Where-Object { ($_ -split '\s+')[-1] -eq $asset }
if (!$entry -or (Get-FileHash $asset -Algorithm SHA256).Hash -ne ($entry -split '\s+')[0]) {
    throw "Checksum verification failed for $asset"
}
& ".\$asset" --version
```

The release binary prints `v1.3.4`. On Windows, repository signing requires GPG4Win. RPM re-signing requires `rpmsign` on a supported Unix host.

### From source

Use Go 1.26.12 or Go 1.27.5 and later to install the tagged public module.

```sh
go install github.com/e2llm/rpmrepo-update/cmd/rpmrepo-update@v1.3.4
```

### Upgrading existing repositories

Filesystem repositories use the opened `--repo-root` for repository paths. Use relative symlinks whose targets stay inside that directory. Local input RPMs supplied to `add` can come from your build directory. Go library callers should close the filesystem backend after use. [v1.3.4 release notes](CHANGELOG.md#v134)

Since v1.3.2, the updater preserves RPM requirements and provides when another package is added or removed. If earlier updates already dropped dependency fields, regenerate the affected metadata from the original RPMs.

## Quick Start

### Initialize a New Repository

```bash
# Local filesystem
rpmrepo-update --backend fs --repo-root /var/www/yum/myrepo init --checksum sha256

# S3/MinIO
rpmrepo-update --backend s3 --repo-root s3://packages/myrepo init --checksum sha256
```

### Add RPM Packages

```bash
rpmrepo-update --backend s3 --repo-root s3://packages/myrepo add ./myapp-1.0.0-1.el9.x86_64.rpm
```

### Remove Packages

```bash
rpmrepo-update --backend s3 --repo-root s3://packages/myrepo remove --delete-files myapp-1.0.0-1.el9.x86_64.rpm
```

### Validate Repository

```bash
rpmrepo-update --backend s3 --repo-root s3://packages/myrepo check
```

## Real-World CI/CD Example

A typical setup: build RPMs in CI, publish to S3-hosted YUM repo, clients install via `dnf`.

```
┌─────────────────┐     ┌──────────────────┐     ┌─────────────────┐
│   CI Pipeline   │────▶│  rpmrepo-update  │────▶│  S3 / MinIO     │
│   (build RPM)   │     │  (update repo)   │     │  (yum repo)     │
└─────────────────┘     └──────────────────┘     └────────┬────────┘
                                                          │
                                                          ▼
                                                 ┌─────────────────┐
                                                 │   YUM Clients   │
                                                 │  (dnf install)  │
                                                 └─────────────────┘
```

### Repository Structure

```
s3://packages/myapp/el9/x86_64/
├── myapp-2.0.0-1.el9.x86_64.rpm
├── myapp-1.9.0-1.el9.x86_64.rpm
└── repodata/
    ├── repomd.xml
    ├── <checksum>-primary.xml.gz
    ├── <checksum>-filelists.xml.gz
    └── <checksum>-other.xml.gz
```

### GitLab CI Example

```yaml
stages:
  - build
  - publish

build-rpm:
  stage: build
  image: rockylinux/rockylinux:9
  script:
    - dnf install -y rpm-build rpmdevtools
    - rpmbuild -bb myapp.spec
    - mkdir -p artifacts
    - cp ~/rpmbuild/RPMS/*/*.rpm artifacts/
  artifacts:
    paths:
      - artifacts/*.rpm

publish-yum:
  stage: publish
  resource_group: packages-myapp-el9-x86_64
  image: alpine:latest
  needs:
    - build-rpm
  variables:
    REPO_ROOT: "s3://packages/myapp/el9/x86_64"
    AWS_REGION: us-east-1
  before_script:
    - apk add --no-cache curl
    - |
      base=https://github.com/e2llm/rpmrepo-update/releases/download/v1.3.4
      asset=rpmrepo-update-linux-amd64
      curl -fsSLO "$base/$asset"
      curl -fsSLO "$base/SHA256SUMS"
      awk -v name="$asset" '$2 == name { print; count++ } END { exit (count != 1) }' SHA256SUMS > selected.sha256
      sha256sum -c selected.sha256
      chmod +x "$asset" && mv "$asset" /usr/local/bin/rpmrepo-update
  script:
    - |
      /usr/local/bin/rpmrepo-update --backend s3 \
        --repo-root "$REPO_ROOT" \
        add --replace-existing artifacts/*.rpm
  rules:
    - if: '$CI_COMMIT_TAG =~ /^v[0-9]+/'
```

### GitHub Actions Example

```yaml
publish-rpm:
  concurrency:
    group: packages-myapp-el9-x86_64
    queue: max
  runs-on: ubuntu-latest
  steps:
    - uses: actions/checkout@v7

    - name: Download RPM artifact
      uses: actions/download-artifact@v8
      with:
        name: rpm-package

    - name: Install rpmrepo-update
      run: |
        base=https://github.com/e2llm/rpmrepo-update/releases/download/v1.3.4
        asset=rpmrepo-update-linux-amd64
        curl -fsSLO "$base/$asset"
        curl -fsSLO "$base/SHA256SUMS"
        awk -v name="$asset" '$2 == name { print; count++ } END { exit (count != 1) }' SHA256SUMS > selected.sha256
        sha256sum -c selected.sha256
        sudo install -m 0755 "$asset" /usr/local/bin/rpmrepo-update

    - name: Publish to YUM repo
      env:
        AWS_REGION: us-east-1
        AWS_ACCESS_KEY_ID: ${{ secrets.S3_ACCESS_KEY }}
        AWS_SECRET_ACCESS_KEY: ${{ secrets.S3_SECRET_KEY }}
      run: |
        /usr/local/bin/rpmrepo-update --backend s3 \
          --s3-endpoint https://s3.example.com \
          --repo-root s3://packages/myapp/el9/x86_64 \
          add --replace-existing ./*.rpm
```

### Client Configuration

Create `/etc/yum.repos.d/myapp.repo`:

```ini
[myapp]
name=My Application
baseurl=https://s3.example.com/packages/myapp/el9/$basearch
enabled=1
gpgcheck=0
```

Then install:

```bash
dnf install myapp
```

## S3 Backend

Works with AWS S3 and S3-compatible storage (MinIO, etc.):

```bash
export AWS_REGION=us-east-1
export AWS_ACCESS_KEY_ID=your-key
export AWS_SECRET_ACCESS_KEY=your-secret

# AWS S3
rpmrepo-update --backend s3 \
  --repo-root s3://my-bucket/yum/el9/x86_64 \
  add package.rpm

# MinIO or other S3-compatible
rpmrepo-update --backend s3 \
  --s3-endpoint https://minio.example.com \
  --repo-root s3://packages/el9/x86_64 \
  add package.rpm
```

## Publication and concurrency

The updater publishes checksum-named core metadata before replacing `repomd.xml`. On S3, an update uses the ETag of the manifest it read. RPM uploads, detached signatures and deletion of old metadata use separate requests. Serialize jobs that write to the same repository. After a failed publication, check the repository before retrying.

The supported core format is gzip-compressed XML with SHA-256 or SHA-512 checksums. The `check` command reads the manifest and each core index once, verifies checksums and sizes, and parses those verified bytes. On a populated repository, it also lists the RPMs and checks each referenced path individually. RPM payload digests and GPG signatures need separate verification.

## GPG Signing

```bash
# Sign repository metadata
rpmrepo-update \
  --backend s3 --repo-root s3://packages/repo \
  --sign-repodata --gpg-key KEYID \
  add package.rpm

# Re-sign RPMs before adding
rpmrepo-update \
  --backend s3 --repo-root s3://packages/repo \
  --sign-rpms --gpg-key KEYID \
  add package.rpm
```

## Command Reference

Place global options before the command, and command options before the first package name.

### Global Flags

| Flag | Description |
|------|-------------|
| `--backend` | Backend type: `fs` (filesystem) or `s3` |
| `--repo-root` | Repository root path or S3 URI |
| `--s3-endpoint` | Custom S3 endpoint URL (for MinIO, etc.) |
| `--s3-region` | S3 region (defaults to AWS SDK configuration) |
| `--s3-disable-etag` | Disable ETag-based conflict detection (for R2, etc.) |
| `--log-level` | Log level: `error`, `info`, `debug` |
| `--output` | Output format: `text`, `json` |
| `--sign-repodata` | Sign repomd.xml with GPG |
| `--sign-rpms` | Re-sign RPMs before adding (Linux only) |
| `--gpg-key` | GPG key ID for signing |

### Commands

#### `init`
Create an empty repository.
```bash
rpmrepo-update --repo-root /path/to/repo init [--checksum sha256|sha512] [--force]
```

#### `add`
Add RPM packages to the repository.
```bash
rpmrepo-update --repo-root /path/to/repo add [--replace-existing] [--dry-run] [--dest-prefix path] <rpm-files...>
```

#### `remove`
Remove packages from the repository.
```bash
rpmrepo-update --repo-root /path/to/repo remove [--by-nevra] [--delete-files] [--dry-run] <identifiers...>
```

#### `check`
Validate repository integrity.
```bash
rpmrepo-update --repo-root /path/to/repo --output json check
```

## Requirements

- Source builds require Go 1.26.12 or Go 1.27.5 and later. Prebuilt binaries run directly.
- For GPG signing: `gpg` command available in PATH
- For RPM re-signing: `rpmsign` command available in PATH

## License

MIT License - see [LICENSE](LICENSE) for details.
