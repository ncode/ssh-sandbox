# Verify broker access

Run `make verify-access` once on Linux KVM and once on Apple silicon, then run `make check-access-reports` offline. A successful native run covers one backend. Both reports must match the intended source revision, acceptance attempt, model, tuples and provider pins. Keep the inputs and results private. The reports check completeness and consistency and rely on a trusted operator and test host.

## Prepare a clean candidate

Use a clean checkout of the same reviewed commit on each disposable test host. Choose a fresh attempt once and transfer those two values privately to both hosts and the verifier. With the optional hosted Linux job, use the [workflow procedure](#manual-linux-workflow) instead to generate the attempt.

```sh
export ACCESS_CANDIDATE="$(git rev-parse HEAD)"
export ACCESS_ATTEMPT="$(openssl rand -hex 16)"
```

Use the [native release prerequisites](../README.md#release-verification) and Python 3.9 or later. Each run needs a private IPv4 interface and sufficient memory for two simultaneous guests. Set `VM_KERNEL` to an uncompressed compatible native kernel, `VM_KERNEL_SHA256` to its independently recorded SHA-256 and `VM_IMAGE` to an Alpine reference pinned by digest. Pick an image for the host architecture. The following index includes both supported Linux architectures.

```sh
export VM_IMAGE=docker.io/library/alpine@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f
```

- Linux requires x86-64 or ARM64, working KVM, Cloud Hypervisor on the executable search path, and OpenSSL 3 or later.
- Apple silicon requires hardware virtualization, the native build and signing tools, Lima 2.3 or later, OpenSSH and room for a temporary Linux VM. The Mac builds, signs and runs the service and boots the test guests. Only the providers run in the helper. A hosted Mac without guest virtualization cannot cover this backend.

### Prepare the local bundle separately

Use a private directory outside the checkout. The [manifest](../scripts/access-fixtures.json) pins the Linux [SPIRE release](https://github.com/spiffe/spire/releases/tag/v1.17.0), [OpenFGA release](https://github.com/openfga/openfga/releases/tag/v1.23.1) and the [Ubuntu helper image](https://cloud-images.ubuntu.com/releases/noble/release-20261017/SHA256SUMS). The verifier checks the staged copies before use. It never fetches providers or substitutes a newer helper image. Go dependencies and the base OCI image still need to be available.

```sh
umask 077
export ACCESS_BUNDLE="$(mktemp -d)"
case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) exit 1 ;;
esac
(
  set -e
  cd "$ACCESS_BUNDLE"
  curl -fsSLO --retry 3 "https://github.com/spiffe/spire/releases/download/v1.17.0/spire-1.17.0-linux-$arch-musl.tar.gz"
  curl -fsSLO --retry 3 "https://github.com/openfga/openfga/releases/download/v1.23.1/openfga_1.23.1_linux_$arch.tar.gz"
  if [ "$(uname -s)" = Darwin ]; then
    curl -fsSLO --retry 3 https://cloud-images.ubuntu.com/releases/noble/release-20261017/ubuntu-24.04-server-cloudimg-arm64.img
  fi
)
```

Keep a verified copy of the dated image. If upstream retires it, recover the same bytes from an approved archive or review new pins and repeat both runs.

## Run and pair

Start in a fresh shell without manual provider settings, test overrides or cross-build settings. Pick a fresh destination in an existing private directory outside the checkout. Use one output file per backend.

```sh
export ACCESS_REPORT="$ACCESS_BUNDLE/$(uname -s).json"
make verify-access
```

The runner validates the clean revision, stages the verified kernel, builds the native binary once, checks the Mac signature and entitlement, and checks guest prerequisites. Each run has an independent SPIRE server and agent with two-minute leaves and an authenticated in-memory OpenFGA store per remote case. The Mac uses a new Lima home in plain mode, without host mounts or a forwarded SSH agent. It forwards the private Workload API socket and a loopback TLS listener. The fixture attests the forwarding process. Validate production workload registration separately.

The suite compares packaged readiness results with simultaneous shell and service decisions for RAM and ext4, static policy and OpenFGA, TLS and SPIFFE mutual TLS. It checks private audit attribution, renewal metrics, direct and inherited grants, alternate grants, sandbox separation, real rotation, independent outage controls and relay rollback. A controller Check must see final grant removal within ten seconds of starting the write. Last client data and stream closure each have a separate 30-second limit from visibility. Zero last-data time with a false data flag means no later write was observed.

The runner waits for suite exit and cleanup before publishing a versioned report to a new file. The report records the input image digest separately from the transient guest image. Transfer both JSON files privately to the verifier. Use the same candidate checkout and the original expected values. Supply both report paths explicitly.

```sh
export ACCESS_LINUX_REPORT="$results/Linux.json"
export ACCESS_MAC_REPORT="$results/Darwin.json"
make check-access-reports
```

The verifier needs the checked-in manifest, model and tuples and reads only the two named reports. It requires all eight distinct rows, sixteen successful transport measurements, zero denied accepts, all named controls, bounded timings and successful cleanup. Platform artifacts, kernels, binaries and images may differ. The check never contacts a provider or boots a VM. It does not publish a release.

## Manual Linux workflow

The optional **Verify broker access** workflow runs only on a manual dispatch from the trusted default branch. The workflow uses a fresh hosted KVM runner with read-only repository access. Use the exact commit shown by that run. It generates a fresh attempt and seals only the successful Linux report for the operator. Artifact readers can access the ciphertext for one day.

Use OpenSSL 3 or later to create a disposable recipient in a private directory. Supply the single base64 line as the workflow's `recipient` input. It contains only a one-time public certificate. Never upload the private key.

```sh
umask 077
openssl req -x509 -newkey rsa:3072 -nodes -days 2 -subj /CN=access-report \
  -keyout recipient.key -out recipient.pem
openssl x509 -in recipient.pem -outform DER | openssl base64 -A
```

Download the `access-linux` artifact from that fresh run, unpack it into an empty private directory, and decrypt it locally. Verify that the run used the intended source revision before recording its attempt. Keep the expected pair for the Mac run and subsequent verification.

```sh
openssl cms -decrypt -binary -inform DER -in linux.cms -recip recipient.pem \
  -inkey recipient.key -out Linux.json
export ACCESS_LINUX_REPORT="$PWD/Linux.json"
export ACCESS_ATTEMPT="$(python3 -c 'import json; print(json.load(open("Linux.json"))["attempt"])')"
```

## Manual fixtures and failure recovery

The manual target now prints a JSON object with `cases` and `rows` on success. Update consumers of the previous line-oriented summary. Manual results omit managed provenance and cannot supply either half of a report pair.

Use [`make test-access`](../README.md#broker-acceptance-and-rollback) to diagnose a single run with your own isolated fixtures. Both paths give only the controller permission to create stores, install models, change relationships and delete its own stores. Packaged clients receive a fresh private bearer and trust file for an HTTPS handler restricted to the current store's pinned higher-consistency Checks. The controller reads the real provider independently and can still clean up during the broker outage control. This is a test-only permission boundary. It assumes a trusted local account and does not prove same-user filesystem isolation or provider-native production roles.

A missing prerequisite, timeout, skipped case, changed binary, missing observation or cleanup failure blocks acceptance. Keep diagnostics private. Normal shutdown reaps owned processes and discards the temporary provider state. A cleanup error is reported separately from the first failure. The manual path leaves caller-owned providers running. After host loss or an unclean stop, discard the disposable test environment, including any remaining helper VM, stores, sockets, keys and logs. Verify that no old guest, worker or listener remains. Preserve unrelated instances and the original verified input bundle. Retry both backends with a new attempt and fresh report destinations. Never reuse partial results.
