# SSH Sandbox

A disposable Linux microVM for every SSH connection.

Connect over SSH to get a fresh Linux shell backed by an OCI image. Apple silicon Macs use Virtualization.framework. Linux hosts use Cloud Hypervisor with KVM. Disconnecting discards the guest and its writes. The guest includes its own SSH server.

## Quick start on macOS

You'll need an Apple silicon Mac running macOS 13 or later, Go 1.26.0 or later, and Xcode or the Command Line Tools. The first build may download Go modules.

```sh
make
cp config.example.yaml config.yaml
```

`make` builds and embeds the Linux guest bootstrap, then signs the macOS binary with the virtualization entitlement. If you re-sign the package, include the same entitlement. The service checks its signature before contacting the image registry. Edit [the example config](config.example.yaml) you copied to `config.yaml`:

- `microvm.image`: a Linux ARM64 OCI image with `/bin/sh`. The example uses Alpine. The image supplies the filesystem, not the Linux kernel; its entrypoint and command are not run.
- `microvm.ssh_public_key`: the path to a file containing one OpenSSH public key. An inline key comment and surrounding blank lines are allowed. Options and additional records are rejected. If you need a key, run `ssh-keygen -t ed25519`.
- `microvm.kernel.path`: the path to an uncompressed ARM64 Linux `Image`. The kernel needs built-in initramfs, virtio PCI, block, console and vsock, devtmpfs, tmpfs, procfs, sysfs and Unix PTY support. Guest-local TCP requires built-in IPv4 support. The unprivileged shell readiness check uses Linux PID namespaces. Foreground job cleanup uses guest kernel support for pidfds (Linux 5.3 or later). The default disk-backed root also needs built-in ext4.

The [Firecracker CI kernel](https://s3.amazonaws.com/spec.ccfc.min/firecracker-ci/20261125-454a9e84e707-0/aarch64/vmlinux-6.18.62) was tested on Apple silicon. It's a demonstration artifact, not a production kernel or an automatic download.

Start the service:

```sh
./ssh-sandbox --config config.yaml serve
```

In another terminal, connect with the matching private key. Verify the SSH host key against the fingerprint printed by `serve` before trusting it.

```sh
ssh -i "$HOME/.ssh/id_ed25519" -p 2222 shell@127.0.0.1
```

## How it works

```mermaid
sequenceDiagram
    participant C as SSH client
    participant R as OCI registry
    box Host
        participant S as serve
        participant A as Local cache
        participant W as VM worker
    end
    participant G as Linux guest

    Note over S,W: 1. Server startup
    S->>A: Check cached resolution for a pin or offline tag
    opt Online tag or missing pinned archive
        S->>R: Resolve image for host architecture
    end
    alt Cache miss
        S->>R: Fetch OCI layers
        S->>A: Cache rootfs by digest
    end
    S->>S: Load or create persistent SSH host key
    S->>S: Prepare initramfs<br/>Listen for TCP

    Note over C,G: 2. Each admitted connection
    C->>S: Open TCP connection
    S->>W: Start worker with lifetime and startup pipes
    W->>S: Report worker-owned state directory
    Note over W,G: Attach read-only rootfs archive<br/>and a private disk by default
    W->>G: Boot kernel and Go init<br/>using the host hypervisor
    G->>G: Set hostname<br/>Unpack image and provision account
    S->>W: Wait on Unix socket
    W->>G: Connect to SSH on vsock port 22
    Note over C,G: Relay SSH end to end over TCP, Unix socket and vsock
    G->>G: Authenticate, apply optional dotfiles<br/>and start a non-root shell

    Note over C,G: 3. Teardown
    C-->>S: Disconnect
    S->>W: Cancel and reap worker
    W->>W: Delete VM state and disk
```

- **Shared across guests:** `serve` resolves the image at startup and reuses a flattened archive by digest. The archive (limited to 1 GiB) is stored in the service account’s cache directory. Each server keeps the validated kernel open until shutdown. Replace the configured path atomically and restart the service to select a new kernel. Each server prepares its initramfs in an unlinked file and passes a read-only descriptor to its workers. The operating system releases it when its last user exits. Older releases could leave named `sshvm-initramfs-*.cpio` files in the temporary directory. Remove an old file individually after confirming the server that created it and its workers have stopped.
- **Host-key recovery:** The persistent identity directory is `$HOME/Library/Application Support/ssh-sandbox` on macOS and `${XDG_CONFIG_HOME:-$HOME/.config}/ssh-sandbox` on Linux. Back up this directory privately. It keeps a private `ssh_host_ed25519_key` and a stable `.host-key.lock`. A fully prepared read-only identity directory can reuse its canonical key when the pending name is absent, with or without an existing lock. On restart, a valid unpublished `.ssh_host_ed25519_key.pending` is promoted if the canonical key is absent. A partial candidate is regenerated. Stop all publishers before rotating the canonical key. When upgrading, inspect legacy `.host-key-*` entries individually after all old publishers have stopped. Verify the owner, permissions and inode against the canonical file before removing a confirmed leftover. Preserve the canonical key and lock file.
- **Private to each VM:** The guest unpacks the archive into a writable root filesystem and restores file ownership and ordinary permissions from the image before login. Regular files and image directories retain their modification times, except where guest setup changes them. System files owned by root stay root-owned, and the login user can write to their home directory. Programs in the same guest can communicate over IPv4 loopback and share objects in `/dev/shm`. Its private tmpfs uses guest memory on demand up to 64 MiB. The VM has no external network adapter or host directory mount. The chroot includes read-only `/proc` and `/sys`, hides other users' processes with `hidepid=2`, and makes SSH terminals available under `/dev/pts`.
- **Deleted on disconnect, shutdown, or loss of the serving process:** The worker and its VM are torn down, and the private disk file is removed. The host cache remains. SSH multiplexing reuses one TCP connection, so multiplexed sessions share one VM.

### Reclaim space from retired images

The service keeps one completed root filesystem archive per resolved image digest. The 1 GiB limit applies to each archive. Image updates can therefore grow the cache over time.

1. Locate the cache for the account running the service. On macOS it is `$HOME/Library/Caches/ssh-container-on-demand`. On Linux it is `${XDG_CACHE_HOME:-$HOME/.cache}/ssh-container-on-demand`. Use the home and environment of the service account.
2. Record the platform image digests used by current deployments and any versions you intend to roll back to. The startup log prints the resolved digest when preparing or reusing an image. A tag can move, and a multi-platform index digest can differ from its selected image digest.
3. Drain connections, stop every service sharing that cache, and wait for its workers to exit. For each confirmed retired digest, identify the individual regular file. For example, an image logged as `sha256:<hex>` uses `rootfs-v3-sha256-<hex>.tar`. Remove only that exact file. The small `pin-v1-linux-*` and `tag-v1-linux-*` symlinks record resolved pins and tags and retain no archive data. They can stay in place when pruning. Leave archives with unknown provenance in place.
4. Preserve `ssh_host_ed25519_key`, `.host-key.lock`, `.ssh_host_ed25519_key.pending` and all export staging entries. Restart the services. Selecting a pruned digest again requires registry access and rebuilds its archive. Clients continue to use the same SSH host key.

## Configuration

Set these optional values under `microvm:` in your config file:

| Setting | Default | What it controls |
| --- | --- | --- |
| `username` | `shell` | SSH login name and writable home directory (`/home/<username>`). |
| `uid` | `1000` | Non-root UID and primary GID. The guest provisions matching `/etc/passwd` and `/etc/group` entries. |
| `shell` | `/bin/sh` | Absolute login shell path in the image. Both this shell and `/bin/sh` must pass readiness. SSH commands still run through `/bin/sh -c`. |
| `offline` | `false` | Use only verified local image and Git records. See [offline startup](#offline-startup). |
| `dotfiles` | omitted | Optional [home directory setup](#dotfiles) shared by sessions in a VM. |
| `cpus` | `1` | vCPUs per VM. |
| `memory_mib` | `512` | RAM in MiB, assigned at boot. Use `0` for automatic sizing. RAM roots reserve space for page-rounded file contents, inode and directory metadata, guest startup and writable space. The tmpfs block limit uses half the assigned RAM. ARM64 Images with unspecified page size use a conservative 64 KiB estimate. |
| `disk_size_mib` | `1024` | Capacity in MiB of the private sparse ext4 disk. Use `0` for a RAM-backed writable root instead. |

On macOS, each guest must fit Virtualization.framework’s per-VM limit. At startup, the resolved memory per guest multiplied by `--max-connections` must also fit installed physical RAM. This applies to automatic and explicit memory in both storage modes.

On Linux, startup compares the total configured guest memory (`memory_mib` times `--max-connections`) with physical RAM and the tightest visible cgroup v1 or v2 hard memory limit, rounded down to MiB. Workers check their own allocation against the current ceiling again before launch. Capacity errors identify the requested allocation, ceiling and limiting source. Namespace boundaries can hide outer limits. Budget extra memory for the backend and other processes.

The default login starts in `/home/shell`. If you set `username`, use that name in your SSH command. Each guest's hostname is picked from the [bundled Brazilian mythology list](internal/microvm/brazilian_mythology_names.txt), normalized for Linux and given a suffix to distinguish concurrent VMs, for example `pirarucu-2750431623`. The guest writes that name to `/etc/hostname` and maps it and `localhost` to `127.0.0.1` in its private `/etc/hosts`. Other aliases and IPv6 records remain available. Both files must be absent or regular files of at most 1 MiB. On Debian, use `getent -A ahostsv4 localhost` to check IPv4 resolution. The default address configuration filter can exclude loopback-only guests.

A digest-pinned image can restart offline after its first successful online preparation with this release. The cache records the selected Linux platform manifest for that repository, pin and architecture. By default, mutable tags require registry access at each startup. Explicit offline mode permits cached tag resolutions. An older archive without a resolution record needs one online lookup. A read-only cache must already contain the record for offline use. The service validates the archive before listening in both storage modes.

Cold OCI preparation allows up to 200,000 index entries and 256 MiB of accounted metadata, including temporary layer overlap. Relative symlinks that traverse above the guest root produce an image preparation error. In a shared cache, simultaneous starts for the same digest share one export. Different digests can export concurrently. Writable cache preparation reclaims interrupted versioned exports, including exports of other digests. Older `.export-*` directories have no ownership lease. To reclaim one, stop all service processes that use that cache, verify the individual directory, its owner and its contents, and remove only that confirmed staging directory. The first start with this exporter rebuilds older cached archives by image digest.

A disk must be at least the flattened archive size plus 128 MiB and no larger than 64 GiB. The service also checks that ext4 can supply the file slots and blocks the image needs. Increase `disk_size_mib` if startup reports insufficient capacity. Automatic memory sizing happens only before boot. With a RAM-backed root, it increases the allocation for larger images.

`serve` listens on `127.0.0.1:2222` by default. Set `--listen` to change it, `--max-connections` to change the maximum number of concurrent guests (default `2`), or `--boot-timeout` to change how long it waits for guest SSH (default `30s`). Excess TCP connections are closed. After the guest SSH server accepts a connection, the client has 30 seconds to authenticate. Authenticated connections can remain idle. Because a VM boots before the client's SSH key is checked, don't expose the listener directly to untrusted clients.

## Dotfiles

Choose one source under `microvm.dotfiles`. For local files use `directory: /absolute/path/to/dotfiles`. For Git use a credential-free HTTPS or SSH URL.

```yaml
microvm:
  dotfiles:
    repository: https://example.com/dotfiles.git
    ref: main
    cache: true
    install: setup.sh
    timeout: 30s
```

The host uses go-git at service startup. Omit `ref` for the default branch, select a branch or tag, or pin a reviewed full commit ID. Qualify ambiguous names with `refs/heads/` or `refs/tags/`. A server may decline to provide an unadvertised commit. Private HTTPS uses the service account’s noninteractive Git credential helper through `git credential fill`. For SSH use `ssh://git@example.com/owner/dotfiles.git`, a running agent with the key loaded, and a verified known-hosts entry. HTTPS redirects are disabled. Keep passwords and tokens out of URLs.

**Every authenticated guest can read the selected files.** Use a dedicated source. Local directories include untracked files and the contents of checked-out submodules, which may contain secrets. Git sources skip submodule entries. A login profile can execute code even without an installer. A mutable ref lets upstream changes affect future guests after restart. Each guest receives a private copy and discards edits on disconnect.

- Omit `install` to copy into the home directory. Matching regular files are replaced. Conflicting types and destination symlinks fail setup.
- With `install`, the guest creates a fresh `~/.dotfiles` and runs the named regular file with `/bin/sh` there as the guest account. An existing staging path fails setup. The script handles installation, has no interactive input or external network, and must use tools already in the image. Output is discarded.
- Setup runs once after authentication, before the first shell or command. Concurrent sessions wait. Failure blocks that VM’s sessions. Installer timeout (default `30s`) discards the VM.
- Snapshots allow 10,000 entries and 32 MiB of file contents. Git ref advertisements are limited to 4 MiB. Git transfer and decoded object budgets are each 64 MiB with at most 50,000 objects. Git metadata is excluded at every depth. Submodules and LFS objects are not downloaded. Keep relative symlink targets inside the snapshot. Special files and privileged bits fail preparation.

Git snapshots are private to the service account under `~/Library/Caches/ssh-sandbox-dotfiles-v1` on macOS and `${XDG_CACHE_HOME:-$HOME/.cache}/ssh-sandbox-dotfiles-v1` on Linux. Set `cache: false` to bypass persistent reads and writes. Existing data remains. To clear it, stop all services sharing that cache, verify the directory and remove only that dedicated dotfiles tree. Local sources are reread on every startup.

## Offline startup

Prepare the selected image and Git source online first. Set `microvm.offline: true` and restart to skip registry, Git and credential lookups. Missing or invalid records fail locally. Git caching must be enabled for an offline repository. A local directory must remain readable.

Online starts check mutable refs and propagate refresh failures. Valid digest pins and cached exact Git commits can skip remote lookup. A read-only image cache can serve an online tag hit without recording a changed mapping. Check startup warnings before disconnecting. Offline mode uses the last matching saved resolutions, which can be stale. Image and Git updates publish independently, so a failed Git refresh can leave a newer image with older dotfiles. Pin both revisions for repeatable restarts.

## Quick start on Linux

Use an x86-64 or ARM64 Linux host with Go 1.26.0 or later, an accessible `/dev/kvm`, and the `cloud-hypervisor` executable on `PATH`. [Cloud Hypervisor installation and kernel guide](https://www.cloudhypervisor.org/docs/prologue/quick-start/).

```sh
make
cp config.example.yaml config.yaml
```

Set `microvm.ssh_public_key` to your public key, `microvm.image` to an OCI image matching the host architecture, and `microvm.kernel.path` to a compatible guest kernel. On x86-64, preflight checks the physical entry in the Xen PVH note before downloading the image. Use a PVH-capable ELF kernel on x86-64 or an uncompressed Linux `Image` on ARM64. Enable the built-in Linux drivers described in the macOS setup, including the virtio console and vsock.

```sh
./ssh-sandbox --config config.yaml serve
```

Connect with the SSH command from the macOS quick start.

The Linux backend attaches the cached OCI archive read-only, creates private ext4 storage when configured, and relays SSH via Cloud Hypervisor's Unix socket. The guest has no NIC or host filesystem share. [Cloud Hypervisor vsock protocol](https://raw.githubusercontent.com/cloud-hypervisor/cloud-hypervisor/main/docs/vsock.md).

## Upgrades and rollbacks

When upgrading from `ssh-container-on-demand`, update your service command to `ssh-sandbox`. Without `--config`, the daemon looks for `~/.ssh-sandbox` with a supported configuration extension, then the former `~/.ssh-container-on-demand` name. A dangling configuration symlink stops discovery. Repair or remove the link, or select a file explicitly with `--config`.

On first use the new release imports the validated legacy cache key into persistent storage, retaining the original for rollback. A new installation generates its key in persistent storage. Before rolling back after cache removal, a new installation, or a key rotation, provision the current private key at the older release’s canonical cache path with service-account ownership and mode 0600. Verify the trusted fingerprint before resuming service.

The daemon launches a worker from its installed executable for each connection. The worker arguments and inherited file descriptors can change between releases. Use this order for both an upgrade and a rollback.

1. Build or stage the target release at a separate path. Keep the current executable available for rollback.
2. Drain active SSH connections, then stop every service using the executable. Wait for graceful shutdown to finish reaping workers. Stopping a service ends its remaining disposable sessions.
3. Replace the installed executable and restart the service with the same configuration, service account and persistent identity directory.
4. Connect using the previously trusted host key and run a command such as `id -u`. Successful authentication and the configured UID verify that the restarted daemon can launch its worker.

## Development with OpenSpec

The [current specifications](openspec/specs/) describe shipped behavior. Active changes include a rationale, design, acceptance scenarios, and implementation checklist. The [archive](openspec/changes/archive/) preserves completed changes. From the repository root, run `openspec list` to see pending work, `openspec show <change-name>` to read a proposal, and `openspec validate --all --strict` to check the specifications.

Concurrent release builds can share a checkout when each invocation selects its own output, for example `make build GOOS=linux GOARCH=amd64 BINARY=service-amd64` and `make build GOOS=linux GOARCH=arm64 BINARY=service-arm64`. Each invocation embeds a private guest input. Run `make test-packages` with Python 3 to verify the actual bytes of overlapping Linux packages. The standalone `make guest-bootstrap` target still writes the guest program to `internal/microvm/assets/guest-bootstrap`.

Run the real-VM smoke test with Python 3 on Apple silicon or Linux KVM with a compatible guest kernel and an Alpine image for the host architecture. Use an image digest to repeat a run with exactly the same base filesystem. The test serves its fixture by digest from a temporary loopback registry and launches the built executable through `serve` with a private cache and fresh SSH keys. It checks ownership, nested terminals and process cleanup in both storage modes. An isolated build missing its embedded bootstrap must fail during startup.

```sh
make test-vm VM_KERNEL=/path/to/kernel VM_IMAGE=docker.io/library/alpine:3.22
```

The ordinary `go test ./...` and `go test -race ./...` suites use a worker substitute.

Pull requests and pushes to `master` run on standard GitHub-hosted runners. CI runs vet and race tests on Linux x86-64, Linux ARM64, and Apple silicon. It checks both Linux release packages, validates OpenSpec, and verifies the signed macOS binary and its virtualization entitlement. A separate Linux x86-64 job boots the packaged service with KVM, exercises SSH in both storage modes, and checks memory admission under live cgroup limits. The workflow pins the hypervisor, guest kernel, and Alpine image. [GitHub's Apple silicon runners do not support nested virtualization](https://docs.github.com/en/actions/reference/runners/github-hosted-runners#limitations-for-arm64-macos-runners), so the native macOS guest boot remains a separate release check.

### Release verification

Before publishing a release, run `make release-check` for the candidate revision on both an Apple silicon Mac and a Linux KVM host. Set `VM_KERNEL` to a compatible local kernel, `VM_KERNEL_SHA256` to its expected checksum recorded with the fixture, and `VM_IMAGE` to a matching Alpine image reference pinned by digest. The target copies the kernel into a private temporary directory, verifies that copy against the supplied digest, builds the release executable for the native host, and boots the verified copy in both storage modes. The target requires explicit passes for kernel preflight, both storage modes, and writable-root isolation on two independent SSH connections in each mode. A test filter that omits a required case fails verification. Require both native runs to pass before publishing.

## Experimental host-authenticated SSH

For a login-only broker, remove `microvm.ssh_public_key` and add this mapping under `microvm`. Use a YAML or JSON file with unique fields, no aliases and offline mode disabled.

```yaml
access:
  sandbox: build
  principals:
    - id: reader
      public_key: /example/reader.pub
  policy:
    static:
      login: [reader]
```

Each principal needs a distinct raw public key. The login list grants access to the configured guest username. Restart to change enrollment. The host can inspect plaintext and verifies the client before starting a VM. Pending handshakes share the VM limit and have 30 seconds to authenticate. Up to 16 concurrent sessions share a connection and guest. Forwarding is disabled.

Use a separate listener address for rollout. Independently verify the logged access fingerprint before enrolling it in known hosts. The access key lives in the sibling `ssh-sandbox-access` configuration directory and follows the same backup and rotation procedure as the relay key. Only disposable SSH credentials enter guest boot images in this mode. To roll back, drain and stop the access listener and restore the original configuration and pinned relay identity. Never disable host key verification.

### Access decisions and expiration

The host checks each verified login before boot and renews it after 20 seconds, including while idle. Checks have a two-second budget. A denial, timeout or expired lease ends the affected access. Each allow lasts at most 30 seconds from check dispatch. Data already sent and completed operations cannot be recalled. Static policy is fixed at startup. Stop the serving process to revoke access immediately, verify guest teardown, and restart with the updated policy.

The broker emits best-effort JSON audit records on standard error. Keep these records private. Once SSH authentication succeeds, a random connection ID links a principal alias to decisions and teardown. Failed handshakes leave both fields empty. A full 256-record queue drops events so cleanup can proceed. The next delivered record reports accumulated losses in `Dropped`.

For static policy, `Revision` is a fresh generation for each broker startup. For OpenFGA, it is the pinned authorization model ID, including on failures. A revision alone does not establish that a Check ran. Restarts and relationship edits can preserve the model ID while decisions change. Keep the provider's relationship history and deployment records separately. Earlier binaries use a startup generation for both modes, so consult the deployed version when comparing records across upgrades or rollbacks.

### Fixed TLS services

To grant a service, replace the policy in the access example and add a sibling services list. Use a dedicated upstream, literal unicast address and PEM trust file. The ordinary VM suite skips the temporary TLS fixture when no private IPv4 interface is available. The access suite requires it.

```yaml
policy:
  static:
    login: [reader]
    connect:
      app: [reader]
services:
  - id: app
    guest_port: 9090
    address: "192.0.2.1:443"
    tls:
      server_name: app.example.org
      ca_file: /example/app-ca.pem
```

Connect to 127.0.0.1 port 9090 inside the guest using the upstream application protocol in plaintext. The host initiates TLS and checks the certificate. No guest NIC or host mount is added. Every process in the VM can exercise the entire service grant. Guest root can simulate readiness once a shell or command is requested. Keep management interfaces, general proxies, tunnels and unsafe application operations out of the grant. Enforce application permissions upstream.

Each stream gets a separate renewable authorization. Each connection allows 16 pending or active streams and 32 opens per second with burst 32. Dial and TLS setup share five seconds. A blocked control channel can retire the connection. Drain connections before changing routes or trust files.

### Host SPIFFE mutual TLS

Under `access`, configure one local Workload API source. Protect the socket and its parent directories. Register the broker using trusted workload selectors with only the required upstream permissions. Use separate deployments for different trust scopes. The credential represents the broker. The upstream cannot infer the SSH user from it.

```yaml
spiffe:
  socket: /example/workload.sock
  client_id: spiffe://example.org/broker
```

Replace the service's entire `tls` mapping with the following mapping. Require TLS 1.3 and client certificate authentication on the upstream.

```yaml
spiffe:
  peer_id: spiffe://example.org/app
```

Startup requires one matching, valid X.509 identity within ten seconds. Both IDs must belong to the same trust domain. Federation and CRL processing are unsupported. A CRL-bearing response disables these routes. Use short lifetimes. Ordinary leaf rotation with unchanged roots and no earlier expiry preserves established streams until their original deadlines. Bundle changes, identity removal, shorter lifetime or detected agent loss close affected streams. A silent partition can persist until detected or credentials expire. For incident response stop the broker, revoke registration, rotate compromised material, update upstream trust and verify fresh issuance before restarting. No plaintext fallback is available.

### OpenFGA policy

Install the [model](internal/microvm/testdata/openfga/model.json) in an isolated store using the authorization models API. Pin the returned model ID when writing [example tuples](internal/microvm/testdata/openfga/tuples.json). Verify that reader can log in and reach app in build, other can only log in, and neither can use app in another sandbox. The broker performs checks only. Replace the entire static policy with the following mapping using the actual store and model IDs.

```yaml
policy:
  openfga:
    endpoint: https://authorization.example.org
    store_id: "<store-id>"
    model_id: "<model-id>"
    token_file: /example/authorization.token
```

Use a dedicated check-only bearer token in a regular file owned by the service user with mode 0600. System roots are the default. For private PKI, set `ca_file` alongside `token_file` to use only that PEM trust bundle. Protect the parent directories. Restart after replacing the token, then invalidate the old one.

Every check requests higher consistency. Replication delay precedes the 30-second revocation bound. Removing membership leaves any alternate grants intact. Provider outages can close active shells. Each connection has four concurrent service checks, including one reserved for renewal. The broker permits 32 concurrent checks with four slots reserved for login and another four protected from new service opens. During rollback restore a previously verified model ID and compatible tuples, then restart. There is no automatic fallback.

### Check access before serving

Run `check-access` under the service account with the same configuration, filesystem permissions, workload registration and check-only policy credential as `serve`. The usual `--config` selection applies. Supply an enrolled principal and an expected login decision. To check a service, expect login to succeed and supply both service options. Use one known allow and one known denial. For example, with the example OpenFGA grants and both principals enrolled, run

```sh
ssh-sandbox check-access --principal reader --expect-login allow --service app --expect-connect allow
ssh-sandbox check-access --principal other --expect-login allow --service app --expect-connect deny
```

The command checks local enrollment and trust files, waits up to ten seconds for configured SPIFFE material, then checks login and optionally the service. Each decision has a two-second budget within a 15-second live probe deadline. Static policy needs no OpenFGA connection. A provider failure always fails the command, even when denial was expected.

Standard output contains one version 1 JSON result. An expected service denial can produce

```json
{"version":1,"config":"valid","result":"pass","workload":"skipped","login":"allow","connect":"deny"}
```

Only `pass` exits zero. Exit 1 indicates `invalid_input`, `invalid_config`, `mismatch`, `unavailable`, `timeout`, `cancelled` or an output failure. Treat missing results as failures. A step can be `skipped` when absent or unreached. Other configuration states are `valid` and `invalid`. Workload states are `ready` and `unavailable`. Login and connect report observed `allow`, `deny` or `error`.

The check opens no SSH listener, starts no guest, writes no keys, dials no application service and grants no leases. Validate SSH key possession, VM startup, application connectivity and the provider role independently. A later login makes fresh checks.

### Optional access metrics

Use `serve --access-metrics` for a broker whose private diagnostic collector can separate JSON snapshots with `kind` equal to `access_metrics` and `version` equal to 1 from ordinary audit events and log messages. Relay mode rejects the flag. Samples carry a UTC `time` at startup and every 30 seconds. Counters start over with each broker. No aliases or provider identifiers are included.

| Field | Interpretation |
| --- | --- |
| `decisions` | Counts by `login` or `service`, then `grant` or `renew`, then outcome. Sum `deny`, `unavailable`, `timeout` and `expired` under `renew` for failed renewals. Track `allow` and owner `cancelled` separately. |
| `latency_ms` | Same scope and phase. Each array gives cumulative counts at or below 50, 250, 1000 and 2000 milliseconds, then the total. Includes queueing. Expiry before dispatch adds no sample. |
| `active_leases` | Current login and service grants, including setup. Renewals keep the same lease. |
| `workload`, `expires_in_seconds` | `disabled`, `unavailable` or `ready`. Only a ready source reports whole seconds left on the current verified client chain. Existing streams keep their original deadlines. |
| `audit_dropped_total` | Cumulative audit events lost to queue pressure or failed writes. Each event's `Dropped` field still reports pending losses. |

Monitor sample freshness. The shared writer skips missed intervals if standard error stalls. A failed metrics write leaves audit loss counts unchanged. Remove the flag to disable metrics and remove the preflight invocation before rolling back to a binary without these options.

### Broker acceptance and rollback

Before enabling access, follow the [paired acceptance procedure](docs/access-acceptance.md). Run `make verify-access` on Linux KVM and Apple silicon with the same clean candidate and fresh attempt, then run `make check-access-reports` offline. Keep the existing `test-vm` and release checks. Missing fixtures, failed controls, incomplete runs and failed teardown block acceptance. Keep reports and diagnostics private.

For a manual diagnostic run, use `make test-access` on an isolated test machine with a private IPv4 interface. Supply `VM_KERNEL` and `VM_IMAGE` as for the VM suite. The following variables select disposable fixtures only. Never point them at production credentials or a shared store.

| Variable | Fixture |
| --- | --- |
| ACCESS_SOCKET | Absolute local Unix socket for a throwaway SPIRE 1.17.0 agent. Register the test process and broker for both `spiffe://example.org/client` and `spiffe://example.org/app` with two-minute X.509 lifetimes. The test expects a new leaf within 80 seconds. |
| ACCESS_FGA | Loopback HTTPS origin using 127.0.0.1 and a dedicated in-memory OpenFGA 1.23.1 process with bearer authentication. Disable the playground and bind all provider listeners locally. |
| ACCESS_CA | Absolute PEM file for the fixture HTTPS issuer. The certificate must cover the loopback IP. |
| ACCESS_TOKEN | Absolute private file with a disposable token authorized to create and delete test stores, install models, write tuples and check decisions. Keep administrative credentials out of real broker deployments. |

Only the fixture controller receives the administrative token. Both `check-access` and `serve` use a separate credential restricted to Checks on the current store and model. The suite deletes its own stores and leaves manual providers running. After a hard interruption destroy the isolated providers and their temporary state. Discard throwaway keys. Check that the listener, upstream connections, workers and private disk state are gone. Use the [acceptance record](openspec/access-acceptance.md) to compare sanitized results.

For rollout, pin both listener fingerprints independently and prewarm the relay image. Canary one principal and one dedicated upstream. Verify a positive request and an independent denied principal before adding grants. During an incident stop the broker, restrict upstream ingress, invalidate policy credentials and remove compromised registrations. Verify termination before reopening the original relay with its cached image, offline mode, original public key configuration and pinned relay host key. Keep the broker disabled until fresh provider checks and the matrix pass.
