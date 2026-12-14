# velactl Runtime Contract

`velactl` is the only lifecycle manager inside generated Linux packages.

Dagger generates runtime inputs only:

```text
rendered/velactl-runtime.json
rendered/docker-compose.yml
rendered/install-config.json
rendered/build-lock.json
rendered/workloads.json
systemd/*.service
components/*
```

Dagger must not generate:

```text
install.sh
start.sh
stop.sh
uninstall.sh
```

## Commands

Recommended command surface:

```bash
velactl doctor --manifest rendered/velactl-runtime.json
velactl install --manifest rendered/velactl-runtime.json [--skip-docker-load] [--backup-data]
velactl start --manifest rendered/velactl-runtime.json
velactl stop --manifest rendered/velactl-runtime.json
velactl restart --manifest rendered/velactl-runtime.json
velactl status --manifest rendered/velactl-runtime.json [--json]
velactl restore --manifest rendered/velactl-runtime.json [--list | --backup <path>]
velactl upgrade --package <archive.tar.gz|dir> [--sha256 <hex>] [--install-dir <dir>] [--backup-data] [--skip-docker-load] [--force] [--no-rollback] [--yes] [--json]
velactl uninstall --manifest rendered/velactl-runtime.json
```

`install`, `start`, `stop`, `restart`, `status`, `upgrade`, and `uninstall` run environment checks first. `doctor` runs checks only.

Implemented CLI features:

- Cobra-based subcommands, help, and shell completion
- colored and aligned check/status output
- progress spinner for external commands
- interactive install directory prompt
- automatic backup before install and upgrade (skipping `preservePaths` by default unless `--backup-data` is passed)
- automatic offline Docker image import (`docker load -i`, skippable with `--skip-docker-load`)
- protected runtime paths (`preservePaths`, default `["data", "logs"]`) preserved across reinstalls and upgrades
- declarative in-place `upgrade` with SHA-256 verification and automatic rollback on failure
- dynamic sudo re-exec only when systemd/root privileges are actually required (pure Docker deployments run non-root without elevation)

Shell completion:

```bash
./velactl completion bash | sudo tee /etc/bash_completion.d/velactl >/dev/null
./velactl completion zsh > "${fpath[1]}/_velactl"
./velactl completion fish > ~/.config/fish/completions/velactl.fish
```

Interactive install:

```bash
./velactl install --interactive
```

If `--install-dir` is not provided, `velactl install` uses this default order:

```text
runtime manifest installDir -> /opt/lsap
```

Before installing, `velactl` shows the default install directory and asks the user to confirm or edit it. Use `--yes` for non-interactive installs.

Override target directory:

```bash
./velactl install --install-dir /opt/customer-lsap
```

During `install`, `velactl` syncs the extracted package directory into `installDir` before installing systemd units. Later lifecycle commands should be run from the installed directory or with `--manifest <installDir>/rendered/velactl-runtime.json`.

If the target install directory already exists and is not empty, `velactl install` warns and asks for confirmation before continuing. With `--yes`, it continues and still performs the configured backup unless `--no-backup` is set.

Backup behavior:

```bash
./velactl install --backup-dir /data/package-backups
./velactl install --no-backup
```

By default, if `installDir` already exists, `velactl install` copies it to:

```text
<parent>/.velactl-backups/<installDirName>-YYYYMMDD-HHMMSS
```

### Restore and Structured Status

List available backups or restore a previous install snapshot:

```bash
./velactl restore --list [--backup-dir /data/package-backups] [--json]
./velactl restore [--backup /opt/.velactl-backups/lsap-20261207-120000] --yes
./velactl restore --dry-run --json
```

`velactl restore` validates that the selected backup contains a valid `rendered/velactl-runtime.json`, stops active workloads in the current installation, creates a safety snapshot `<installDirName>-pre-restore-YYYYMMDD-HHMMSS` before replacing files, restores the target directory, and re-installs any systemd units from the restored snapshot.

`velactl status --json` emits a single valid JSON object (`schemaVersion: "velactl.status/v1"`) containing `ok`, `doctor`, and per-workload structured status (`id`, `runtime`, `target`, `state`, `detail`) with no mixed plain text on stdout. When `ok` is `false` (any doctor check or workload is unhealthy), `velactl status` exits with code `2`.

### Offline Docker Image Loading & Protected Paths

- **`preservePaths`** (from `rendered/velactl-runtime.json`, defaulting to `["data", "logs"]`):
  - Re-installing or upgrading into an existing `installDir` preserves existing files and directories under `preservePaths` without overwriting them.
  - Pre-install and pre-upgrade backups skip `preservePaths` by default to prevent large databases or logs from exhausting disk space; pass `--backup-data` to include them.
- **Offline Docker images**:
  - Components with `type == "docker-image"` and `!extract` are imported automatically via `docker load -i` during `install` and `upgrade`. Pass `--skip-docker-load` to skip importing images.

### Declarative In-Place Upgrade & Auto-Rollback

```bash
./velactl upgrade --package /path/to/product-1.1.0.tar.gz --sha256 <expected-sha256> --yes
./velactl upgrade --package /path/to/product-1.1.0.tar.gz --dry-run --json
```

`velactl upgrade` validates archive integrity (optional `--sha256`), rejects cross-product overwrites and accidental downgrades/same-version runs (unless `--force`), snapshots the current installation, syncs new files while preserving `preservePaths`, loads offline Docker images, restarts workloads, and runs post-upgrade health checks. If switching, starting, or health verification fails (and `--no-rollback` is not set), `velactl` automatically restores the pre-upgrade snapshot and restarts the previous version, emitting a single `velactl.upgrade/v1` JSON object under `--json`.

The current implementation lives in:

```text
velactl/
```

Build for Linux:

```bash
cd velactl
GOOS=linux GOARCH=amd64 go build -o ../dist/velactl .
```

During packaging, `VELACTL_BUILD_CMD` should place the binary at the package context root:

```bash
VELACTL_SOURCE_DIR=/path/to/vela/velactl
DAGGER_LINUX_BASE_IMAGE=golang:1.25-alpine
VELACTL_BUILD_CMD='cd /workspace/context/velactl-src && GOOS=linux GOARCH=amd64 go build -o "$OUTPUT_DIR/velactl" .'
```

The generated package should contain:

```text
velactl
rendered/velactl-runtime.json
```

## Runtime Manifest

`rendered/velactl-runtime.json` is generated by Dagger.

```json
{
  "schemaVersion": "velactl.runtime/v1",
  "productId": "lsap",
  "version": "latest",
  "installDir": "/opt/lsap",
  "files": {
    "compose": "rendered/docker-compose.yml",
    "systemdDir": "systemd",
    "config": "rendered/install-config.json",
    "buildLock": "rendered/build-lock.json",
    "workloads": "rendered/workloads.json"
  },
  "workloads": [
    {
      "id": "location-guard",
      "runtime": "docker",
      "composeService": "location-guard"
    },
    {
      "id": "location-worker",
      "runtime": "systemd",
      "unitName": "lsap-location-worker.service"
    }
  ]
}
```

## Docker Workloads

`velactl` should manage Docker workloads through Docker Compose.

Required behavior:

- detect `docker compose` first, then fallback to `docker-compose`
- run `compose up -d` for docker workloads during `start`
- run `compose down` or service-level stop during `stop`
- include compose service status in `status`
- validate that Docker daemon is reachable before install/start/status

## systemd Workloads

`velactl` should manage systemd workloads from `systemd/*.service`.

Required behavior:

- install unit files into `/etc/systemd/system`
- run `systemctl daemon-reload`
- run `systemctl enable <unit>` during install
- run `systemctl start/stop/status <unit>` for lifecycle commands
- run `systemctl disable --now <unit>` and remove unit files during uninstall

## CentOS Support

CentOS is supported with these assumptions:

- CentOS 7, 8, Stream 8, Stream 9, Rocky Linux, AlmaLinux
- systemd is present
- Docker Engine or a compatible Docker CLI is installed when Docker workloads are enabled
- `docker compose` plugin is preferred; legacy `docker-compose` is accepted

`velactl doctor` should detect OS details from:

```text
/etc/os-release
```

Minimum checks for CentOS-like distributions:

- `ID` in `centos`, `rhel`, `rocky`, `almalinux`
- `VERSION_ID` is supported by policy
- `systemctl` exists and systemd is PID 1, or systemd commands are usable
- SELinux status is reported when `getenforce` exists
- firewalld status is reported when `firewall-cmd` exists

CentOS-specific notes:

- CentOS 7 often has older Docker Compose packaging. Prefer bundling/declaring the Compose plugin requirement.
- If SELinux is enforcing, `velactl doctor` should warn when install paths or bind mounts need labels.
- If services need privileged ports or firewall openings, `velactl doctor` should report required changes before install.

## Privilege and Permission Model

`velactl` does not require every command to be started with `sudo`.

Commands that can usually run without root:

- `doctor` - reads environment state and reports missing permissions as checks.
- `status` - can run without root when `systemctl status` and Docker are readable by the current user.
- `completion` and `help` - never require root unless writing completion files into a system directory.

Commands that require root or equivalent privileges:

- `install` - writes the install directory, installs systemd unit files, and runs `systemctl daemon-reload`.
- `uninstall` - disables/removes systemd unit files and reloads systemd.
- `start`, `stop`, and `restart` - require root when any selected workload uses `systemd`.

Docker-only `start`, `stop`, `restart`, and `status` do not force root. They require access to the Docker daemon, which usually means one of:

- run through `sudo`
- run as root
- add the user to the Docker group according to the host policy

Root is detected with:

```text
effective uid == 0
```

The CLI supports dynamic privilege elevation on Linux. For commands that require root, if the current process is not root and `sudo` exists, `velactl` asks whether it should re-execute itself through `sudo`.

Examples:

```bash
./velactl install
./velactl restart --workload location-worker
```

If either command needs root, `velactl` prompts:

```text
install requires root privileges. Re-run with sudo?
```

For unattended installs, `--yes` allows automatic sudo re-exec without the confirmation prompt:

```bash
./velactl install --yes
```

For environments where auto-elevation is not allowed, use `--no-elevate`. In that mode, `velactl` exits with a clear error and the caller can decide whether to run `sudo ./velactl ...`.

```bash
./velactl install --no-elevate
```

Before lifecycle commands:

- root is recommended for systemd operations
- non-root status may be allowed only if Docker/systemd commands are readable
- if Docker workloads exist, current user must be root or in the Docker group

Required path checks:

- install directory parent exists or can be created
- install directory is writable during install
- config files are readable
- component files are readable
- systemd directory is readable
- `/etc/systemd/system` is writable during install/uninstall
- Docker socket is reachable when Docker workloads exist

## Environment Checks

`doctor` should return a structured result and non-zero exit code on blocking failures.

Recommended checks:

- OS family and version
- CPU architecture
- free disk space for install directory
- required ports availability
- required commands:
  - `systemctl` for systemd workloads
  - `docker` for docker workloads
  - `docker compose` or `docker-compose` for docker workloads
- Docker daemon connectivity
- systemd availability
- SELinux mode
- firewall service state
- existing service name conflicts
- existing container name conflicts
- existing install directory conflicts

Recommended severity:

- `error` - install/start should stop
- `warning` - operation can continue but needs attention
- `info` - diagnostic context

Example:

```json
{
  "ok": false,
  "checks": [
    {
      "id": "permission.root",
      "severity": "error",
      "message": "install requires root"
    },
    {
      "id": "docker.daemon",
      "severity": "error",
      "message": "Docker daemon is not reachable"
    },
    {
      "id": "selinux.mode",
      "severity": "warning",
      "message": "SELinux is enforcing; bind mount labels may be required"
    }
  ]
}
```

## Packaging Contract

The package must include `velactl` at the package root or in a documented bin path.

Recommended layout:

```text
velactl
rendered/velactl-runtime.json
rendered/docker-compose.yml
rendered/install-config.json
systemd/*.service
components/*
```

Users should run:

```bash
./velactl doctor --manifest rendered/velactl-runtime.json
./velactl install --manifest rendered/velactl-runtime.json
./velactl start --manifest rendered/velactl-runtime.json
```

For non-interactive provisioning:

```bash
./velactl install --yes --manifest rendered/velactl-runtime.json
./velactl start --yes --manifest rendered/velactl-runtime.json
```

## CLI Libraries

- `github.com/spf13/cobra` - command model, help, shell completion
- `github.com/AlecAivazis/survey/v2` - interactive prompts
- `github.com/charmbracelet/lipgloss` - colors and table formatting
- `github.com/briandowns/spinner` - progress indication
