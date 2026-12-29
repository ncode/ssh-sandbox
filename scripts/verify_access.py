"""Run one native, opt-in access check. All diagnostics are private to the run."""
import contextlib
import json
import os
import platform
import plistlib
import secrets
import select
import shutil
import signal
import subprocess
import sys
import tarfile
import tempfile
import time
from pathlib import Path

import access_report as evidence
from access_providers import free_port
from vm_inputs import digest, stage_kernel

SCRIPTS = Path(__file__).resolve().parent
PROVIDERS = SCRIPTS / "access_providers.py"
TARGET = "./internal/microvm"
CLEANUP_FAILURE = "Additional cleanup failure. Discard the isolated environment."


def native():
    backend = platform.system().lower()
    arch = {"aarch64": "arm64", "arm64": "arm64", "x86_64": "amd64"}[platform.machine()]
    files = evidence.artifacts(backend, arch)
    if any(key.startswith(("SSHVM_", "SPIRE_", "SPIFFE_", "OPENFGA_")) or
           (key.startswith("ACCESS_") and key not in {
               "ACCESS_BUNDLE", "ACCESS_REPORT", "ACCESS_CANDIDATE", "ACCESS_ATTEMPT",
               "ACCESS_LINUX_REPORT", "ACCESS_MAC_REPORT"})
           for key in os.environ):
        raise ValueError()
    return backend, arch, files


def stage_bundle(stage, bundle, files):
    tools = stage / "tools"
    tools.mkdir(mode=0o700)
    for name, expected in files.items():
        source, copy = bundle / name, stage / name
        evidence.require(source.is_file())
        shutil.copyfile(source, copy)
        evidence.require(digest(copy) == expected)
        if name in evidence.PINS["helper"]:
            continue
        members = ["openfga"] if name.startswith("openfga") else [
            "spire-" + evidence.PINS["spire"] + "/bin/" + exe for exe in ("spire-server", "spire-agent")]
        with tarfile.open(copy, "r:gz") as archive:
            for name in members:
                binary = tools / Path(name).name
                with archive.extractfile(name) as src, binary.open("xb") as dst:
                    shutil.copyfileobj(src, dst)
                binary.chmod(0o700)
    (tools / "admin").write_text(secrets.token_hex(32))
    (tools / "admin").chmod(0o600)
    return tools


def reap(child):
    # The test runner, go test and the packaged workers share this private group.
    try:
        os.killpg(child.pid, signal.SIGTERM)
        deadline = time.monotonic() + 8
        while time.monotonic() < deadline:
            # The runner can exit before the service has removed worker state.
            child.poll()
            # Darwin can report EPERM while the last child is exiting.
            with contextlib.suppress(PermissionError):
                os.killpg(child.pid, 0)
            time.sleep(0.05)
        os.killpg(child.pid, signal.SIGKILL)
    except ProcessLookupError:
        pass
    child.wait(timeout=5)


def run(argv, timeout, env, log):
    proc = subprocess.Popen(argv, env=env, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                            stderr=log, start_new_session=True)
    try:
        output = proc.communicate(timeout=timeout)[0]
        if proc.returncode:
            raise RuntimeError()
        return output
    except BaseException:
        try:
            reap(proc)
        except (OSError, subprocess.SubprocessError, KeyboardInterrupt):
            print(CLEANUP_FAILURE, file=sys.stderr)
        raise
    finally:
        proc.stdout.close()


class Cleanup(contextlib.ExitStack):
    failed = False

    def own(self, fn, *args):
        def clean():
            try:
                fn(*args)
            except (Exception, KeyboardInterrupt):
                self.failed = True
        self.callback(clean)


def close_provider(child):
    try:
        child.stdin.close()
        if child.wait(timeout=22):
            raise RuntimeError()
    except BaseException:
        reap(child)
        raise
    finally:
        child.stdout.close()


def remove_helper(env, log):
    instance = Path(env["LIMA_HOME"]) / "fixture"
    if instance.exists():
        run(["limactl", "delete", "--force", "fixture"], 60, env, log)
        evidence.require(not instance.exists())


def remove_stage(stage):
    # Keep Lima's private control files available if forced deletion failed.
    evidence.require(not (stage / "lima/fixture").exists())
    shutil.rmtree(stage)


def bridge(stage, tools, env, port, cleanup, log):
    # A private Lima home keeps existing instances, SSH configuration and mounts out.
    home = stage / "lima"
    home.mkdir(mode=0o700)
    env = dict(env, LIMA_HOME=str(home))
    image, checksum = next(iter(evidence.PINS["helper"].items()))
    config = stage / "fixture.yaml"
    config.write_text(json.dumps(dict(
        vmType="vz", arch="aarch64", plain=True, cpus=2, memory="2GiB", disk="8GiB",
        mounts=[], propagateProxyEnv=False, ssh=dict(forwardAgent=False, loadDotSSHPubKeys=False),
        images=[dict(location=str(stage / image), arch="aarch64", digest="sha256:" + checksum)])))
    cleanup.own(remove_helper, env, log)
    run(["limactl", "start", "-y", "--timeout=4m", str(config)], 270, env, log)
    ssh_config = home / "fixture/ssh.config"
    host = "lima-fixture"
    remote = "/tmp/providers"
    ssh = ["ssh", "-F", ssh_config, "-S", "none", "-o", "BatchMode=yes"]
    run([*ssh, host, "mkdir", "-m", "700", remote], 15, env, log)
    run(["scp", "-q", "-F", ssh_config, PROVIDERS, *tools.iterdir(), host + ":" + remote + "/"],
        90, env, log)
    return [*ssh, "-o", "ExitOnForwardFailure=yes",
            "-L", str(tools / "api.sock") + ":" + remote + "/api.sock",
            "-L", "127.0.0.1:%d:127.0.0.1:%d" % (port, port),
            host, "cd " + remote + " && exec python3 -I access_providers.py " + str(port)]


def read_ready(fd):
    deadline = time.monotonic() + 120
    data = bytearray()
    while not data.endswith(b"\n"):
        remaining = deadline - time.monotonic()
        if remaining <= 0 or not select.select([fd], [], [], remaining)[0]:
            raise TimeoutError()
        part = os.read(fd, 4096 - len(data))
        evidence.require(part and len(data) + len(part) < 4096)
        data.extend(part)
    return json.loads(data)


def providers(stage, tools, backend, cleanup, log):
    port = free_port()
    env = dict(PATH=os.environ["PATH"], HOME=str(stage))
    command = [sys.executable, "-I", PROVIDERS, str(port)]
    if backend == "darwin":
        command = bridge(stage, tools, env, port, cleanup, log)
    child = subprocess.Popen(command, cwd=tools, env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                             stderr=log, start_new_session=True)
    cleanup.own(close_provider, child)
    certificate = read_ready(child.stdout.fileno())
    evidence.require(certificate.startswith("-----BEGIN CERTIFICATE-----") and child.poll() is None)
    ca = stage / "provider.pem"
    ca.write_text(certificate)
    api = tools / "api.sock"
    evidence.require(api.is_socket())
    api.chmod(0o600)
    return dict(ACCESS_SOCKET=str(api), ACCESS_FGA="https://127.0.0.1:" + str(port),
                ACCESS_CA=str(ca), ACCESS_TOKEN=str(tools / "admin"))


def check_source(env, log, candidate):
    revision = run(["git", "rev-parse", "HEAD"], 15, env, log).decode().strip()
    changes = run(["git", "status", "--porcelain", "--untracked-files=normal"], 30, env, log)
    evidence.require(revision == candidate and not changes)


def verify():
    cleanup = Cleanup()
    phase = "inputs"
    try:
        with cleanup:
            candidate, attempt = evidence.expected()
            backend, arch, files = native()
            dest = Path(os.environ["ACCESS_REPORT"]).absolute()
            evidence.require(dest.parent.is_dir() and not os.path.lexists(dest))
            stage = Path(tempfile.mkdtemp(prefix="access-", dir="/tmp"))
            cleanup.own(remove_stage, stage)
            log = cleanup.enter_context((stage / "private.log").open("wb"))
            env = {k: v for k, v in os.environ.items()
                   if k in {"HOME", "PATH", "GOPATH", "GOROOT", "GOCACHE", "GOMODCACHE", "SDKROOT",
                            "GOOS", "GOARCH", "DOCKER_CONFIG"}}
            env.update(TMPDIR=str(stage), CGO_ENABLED="1" if backend == "darwin" else "0",
                       GOENV="off", GOWORK="off")
            phase = "clean candidate"
            check_source(env, log, candidate)
            phase = "native prerequisites"
            go = run(["go", "env", "GOHOSTOS", "GOHOSTARCH", "GOOS", "GOARCH"], 15, env, log)
            evidence.require(go.decode().splitlines() == [backend, arch, backend, arch])
            if backend == "darwin":
                evidence.require(run(["sysctl", "-n", "kern.hv_support"], 10, env, log).strip() == b"1")
                for name in ("limactl", "ssh", "scp"):
                    evidence.require(shutil.which(name))
            else:
                evidence.require(shutil.which("openssl"))
            phase = "pinned inputs"
            kernel, image = stage_kernel(stage)
            tools = stage_bundle(stage, Path(os.environ["ACCESS_BUNDLE"]), files)
            phase = "native package"
            binary = stage / "service"
            run(["make", "build", "BINARY=" + str(binary)], 600, env, log)
            if backend == "darwin":
                run(["codesign", "--verify", "--strict", binary], 15, env, log)
                xml = run(["codesign", "--display", "--entitlements", "-", "--xml", binary], 15, env, log)
                evidence.require(plistlib.loads(xml).get("com.apple.security.virtualization") is True)
            inputs = dict(backend=backend, arch=arch, kernel=kernel, image=image,
                          binary=digest(binary), artifacts=files)
            test = dict(env, SSHVM_TEST_BINARY=str(binary), SSHVM_TEST_KERNEL=str(stage / "kernel"),
                        SSHVM_TEST_IMAGE=os.environ["VM_IMAGE"], SSHVM_ACCESS_TEST="1")
            phase = "VM prerequisites"
            run(["go", "test", "-count=1", "-run", "^TestAccessPrerequisites$", TARGET], 300, test, log)
            phase = "disposable providers"
            test.update(providers(stage, tools, backend, cleanup, log))
            phase = "packaged matrix"
            data = run([sys.executable, "-B", SCRIPTS / "test-vm.py", "--access"], 960, test, log)
            observations = evidence.decode(data)
            evidence.check_observations(observations)
            phase = "final provenance"
            check_source(env, log, candidate)
            evidence.require(digest(binary) == inputs["binary"] and digest(stage / "kernel") == kernel)
            fixtures = evidence.definitions()
            phase = "cleanup"
        evidence.require(not cleanup.failed)
        phase = "report publication"
        evidence.publish(dest, dict(version=1, candidate=candidate, attempt=attempt, fixtures=fixtures,
                                    native=inputs, observations=observations, cleanup="pass"))
    except (Exception, KeyboardInterrupt) as exc:
        outcome = "failed"
        if isinstance(exc, (InterruptedError, KeyboardInterrupt)):
            outcome = "interrupted"
        elif isinstance(exc, (TimeoutError, subprocess.TimeoutExpired)):
            outcome = "timed out"
        print("Access verification " + outcome + " during " + phase, file=sys.stderr)
        if cleanup.failed and phase != "cleanup":
            print(CLEANUP_FAILURE, file=sys.stderr)
        return 1
    print("Native access verification passed. Check both reports for paired acceptance.")
    return 0


def interrupt(signum, frame):
    signal.signal(signum, signal.SIG_IGN)
    # Pipe selectors retry InterruptedError and could let a cancelled run publish.
    raise KeyboardInterrupt()


if __name__ == "__main__":
    for sig in (signal.SIGTERM, signal.SIGHUP, signal.SIGINT):
        signal.signal(sig, interrupt)
    sys.exit(verify())
