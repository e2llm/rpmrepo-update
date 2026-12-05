# rpmrepo-update

[![Go Version](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go)](https://go.dev/)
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

### Pre-built Binaries (Recommended)

Download the latest release:

```bash
# Linux (amd64)
curl -fL https://github.com/e2llm/rpmrepo-update/releases/latest/download/rpmrepo-update-linux-amd64 -o rpmrepo-update
chmod +x rpmrepo-update
sudo mv rpmrepo-update /usr/local/bin/

# Linux (arm64)
curl -fL https://github.com/e2llm/rpmrepo-update/releases/latest/download/rpmrepo-update-linux-arm64 -o rpmrepo-update
chmod +x rpmrepo-update
sudo mv rpmrepo-update /usr/local/bin/

# macOS (Apple Silicon)
curl -fL https://github.com/e2llm/rpmrepo-update/releases/latest/download/rpmrepo-update-darwin-arm64 -o rpmrepo-update
chmod +x rpmrepo-update
sudo mv rpmrepo-update /usr/local/bin/

# Windows (amd64) - PowerShell
Invoke-WebRequest -Uri https://github.com/e2llm/rpmrepo-update/releases/latest/download/rpmrepo-update-windows-amd64.exe -OutFile rpmrepo-update.exe
```

> **Note**: On Windows, `--sign-rpms` is not available (requires `rpmsign`). `--sign-repodata` requires GPG4Win.

Or download a specific version from [Releases](https://github.com/e2llm/rpmrepo-update/releases).

### From Source

Requires Go 1.26+:

```bash
go install github.com/e2llm/rpmrepo-update/cmd/rpmrepo-update@latest
```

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
    - curl -fL https://github.com/e2llm/rpmrepo-update/releases/latest/download/rpmrepo-update-linux-amd64 -o /usr/local/bin/rpmrepo-update
    - chmod +x /usr/local/bin/rpmrepo-update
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
        curl -fL https://github.com/e2llm/rpmrepo-update/releases/latest/download/rpmrepo-update-linux-amd64 -o /usr/local/bin/rpmrepo-update
        chmod +x /usr/local/bin/rpmrepo-update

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

The supported core format is gzip-compressed XML with SHA-256 or SHA-512 checksums. The `check` command verifies core metadata checksums and sizes and checks RPM paths in populated repositories. RPM payload digests and GPG signatures need separate verification.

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

- Go 1.26 or later
- For GPG signing: `gpg` command available in PATH
- For RPM re-signing: `rpmsign` command available in PATH

## License

MIT License - see [LICENSE](LICENSE) for details.
