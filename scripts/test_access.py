"""Synthetic access checks. No guest, agent, policy server or live credentials."""
import contextlib
import io
import json
import os
import signal
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import access_report as evidence
import access_providers
import verify_access as runner
from vm_inputs import stage_kernel

CANDIDATE = "1" * 40
ATTEMPT = "2" * 32


def sample_row(name):
    policy, root = evidence.ROWS[name]
    observed = dict(bytes=26, denied_accepts=0)
    checks = ["preflight", "audit", "teardown", "metrics" if root == "ram" else "metrics-off"]
    row = dict(version=1, policy=policy, root=root, checks=checks, tls=observed, mtls=observed.copy())
    if policy == "remote":
        checks.extend(["separation", "grants", "outage" if root == "ram" else "login-loss"])
        row["revocation"] = dict(visibility_ns=100, post_visibility_data=False, last_data_ns=0,
                                 closure_ns=30_000_000_000)
    elif root == "ext4":
        checks.append("rotation")
    return row


def observations():
    return dict(cases=sorted(evidence.CASES), rows={name: sample_row(name) for name in evidence.ROWS})


def example(backend):
    arch = "amd64" if backend == "linux" else "arm64"
    native = dict(backend=backend, arch=arch, kernel="3" * 64, image="4" * 64, binary="5" * 64,
                  artifacts=evidence.artifacts(backend, arch))
    return dict(version=1, candidate=CANDIDATE, attempt=ATTEMPT, fixtures=evidence.definitions(),
                native=native, observations=observations(), cleanup="pass")


class Reports(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.mac = self.root / "mac"
        self.linux = self.root / "linux"
        env = mock.patch.dict(os.environ, dict(ACCESS_CANDIDATE=CANDIDATE, ACCESS_ATTEMPT=ATTEMPT,
                                              ACCESS_LINUX_REPORT=str(self.linux), ACCESS_MAC_REPORT=str(self.mac)),
                              clear=True)
        env.start()
        self.addCleanup(env.stop)

    def test_pair(self):
        linux = example("linux")
        evidence.publish(self.linux, linux)
        with self.assertRaises((ValueError, OSError)):
            evidence.verify_pair()
        evidence.publish(self.mac, example("darwin"))
        evidence.verify_pair()
        for key in ("ACCESS_CANDIDATE", "ACCESS_ATTEMPT"):
            with mock.patch.dict(os.environ, {key: "9" * len(os.environ[key])}):
                with self.assertRaises(ValueError):
                    evidence.verify_pair()
        with self.assertRaises(FileExistsError):
            evidence.publish(self.linux, example("darwin"))
        self.assertEqual(evidence.read(self.linux), linux)
        self.assertEqual(self.linux.stat().st_mode & 0o777, 0o600)
        self.assertEqual(set(self.root.iterdir()), {self.mac, self.linux})
        self.mac.write_bytes(self.linux.read_bytes())
        with self.assertRaises(ValueError):
            evidence.verify_pair()

    def test_bad_evidence(self):
        invalid = [
            ("version", 2), ("version", True), ("attempt", "6" * 32), ("candidate", "6" * 40),
            ("cleanup", "failed"), ("fixtures.model", "7" * 64), ("fixtures.openfga", "0"),
            ("native.arch", "unknown"), ("native.arch", "arm64"), ("native.artifacts", {}),
            ("native.binary", "private"), ("native.image", None), ("native.kernel", "0" * 64),
            ("native.diagnostic", "private"), ("observations.rows", {}), ("observations.cases", []),
            ("observations.cases", sorted(evidence.CASES) + ["TestAccessMatrix"]),
        ]
        prefix = "observations.rows.TestAccessMatrix/remote-0."
        invalid.extend((prefix + key, value) for key, value in [
            ("checks", []), ("policy", "static"), ("root", "ext4"), ("tls.bytes", 0), ("mtls.bytes", True),
            ("mtls.denied_accepts", 1), ("tls.denied_accepts", False), ("tls.bytes", 1.0), ("mtls", {}),
            ("revocation.closure_ns", 30_000_000_001), ("revocation.visibility_ns", 10_000_000_001),
            ("revocation.post_visibility_data", True), ("revocation.last_data_ns", -1),
            ("revocation.last_data_ns", 30_000_000_001), ("revocation", {}), ("audit", "private"),
        ])
        for path, replacement in invalid:
            data = example("linux")
            keys = path.split(".")
            dest = data
            for key in keys[:-1]:
                dest = dest[key]
            dest[keys[-1]] = replacement
            with self.subTest(path=path), self.assertRaises(ValueError):
                evidence.publish(self.linux, data)
            self.assertFalse(self.linux.exists())
        for data in (b'{"version":1,"version":1}', b'{"a":{"b":1,"b":2}}', b' ' * 32769 + b'{}'):
            self.mac.write_bytes(data)
            with self.assertRaises(ValueError):
                evidence.read(self.mac)

    def test_events(self):
        example_rows = observations()
        attrs = [dict(Package="fixture", Test=name, Action="attr", Key="access_row", Value=json.dumps(row))
                 for name, row in example_rows["rows"].items()]
        passes = [dict(Package="fixture", Action="pass", Test=name) for name in example_rows["cases"]]
        events = attrs + passes + [dict(Package="fixture", Action="pass")]

        def collect(items):
            return evidence.collect(map(json.dumps, items), "fixture")

        self.assertEqual(collect(events), example_rows)
        for items in (events[1:], events[:-1], [attrs[0], *events], [passes[-1], *events],
                      [*events, events[-1]], [dict(attrs[0], Package="other"), *events[1:]],
                      [dict(passes[0], Action="skip"), *events], [dict(passes[0], Action="fail"), *events],
                      [dict(attrs[0], Value="private"), *events[1:]], [dict(passes[0], Package="other"), *events]):
            with self.assertRaises(ValueError):
                collect(items)

    def test_inputs(self):
        # A freshly retrieved Linux report may already be set on the Mac.
        with mock.patch("platform.system", return_value="Darwin"), mock.patch("platform.machine", return_value="arm64"):
            self.assertEqual(runner.native()[:2], ("darwin", "arm64"))
        with mock.patch.dict(os.environ, {"ACCESS_FGA": "fixture"}), self.assertRaises(ValueError):
            runner.native()
        with self.assertRaises(ValueError):
            evidence.artifacts("darwin", "amd64")
        with self.assertRaises(ValueError):
            stage_kernel(self.root)
        (self.root / "source").write_bytes(b"fixture")
        with mock.patch.dict(os.environ, VM_IMAGE="fixture@sha256:" + "1" * 64,
                             VM_KERNEL=str(self.root / "source"), VM_KERNEL_SHA256="bad"):
            with self.assertRaises(ValueError):
                stage_kernel(self.root)
        for name in ("source", "absent"):
            stage = self.root / (name + "-stage")
            stage.mkdir()
            with self.assertRaises(ValueError):
                runner.stage_bundle(stage, self.root, {name: "a" * 64})

    def test_failed_publication(self):
        with mock.patch("os.link", side_effect=OSError()), self.assertRaises(OSError):
            evidence.publish(self.mac, example("darwin"))
        self.assertEqual(list(self.root.iterdir()), [])
        temporary = tempfile.NamedTemporaryFile

        @contextlib.contextmanager
        def late_failure(**opts):
            with temporary(**opts) as tmp:
                yield tmp
            raise OSError()

        with mock.patch("tempfile.NamedTemporaryFile", late_failure), self.assertRaises(OSError):
            evidence.publish(self.mac, example("darwin"))
        self.assertFalse(self.mac.exists())

        link = os.link

        def interrupted_link(src, dst):
            link(src, dst)
            raise KeyboardInterrupt()

        with mock.patch("os.link", side_effect=interrupted_link), self.assertRaises(KeyboardInterrupt):
            evidence.publish(self.mac, example("darwin"))
        self.assertEqual(list(self.root.iterdir()), [])


class Lifecycle(unittest.TestCase):
    def test_controller_closed_during_readiness(self):
        with mock.patch("select.select", return_value=([sys.stdin], [], [])):
            self.assertFalse(access_providers.ready(lambda: False, []))
            self.assertTrue(access_providers.ready(lambda: True, []))

    def test_secondary_cleanup_failure(self):
        with self.assertRaises(TimeoutError), runner.Cleanup() as cleanup:
            cleanup.own(mock.Mock(side_effect=KeyboardInterrupt()))
            raise TimeoutError()
        self.assertTrue(cleanup.failed)
        err = io.StringIO()
        with mock.patch("subprocess.Popen") as popen, mock.patch.object(runner, "reap", side_effect=TimeoutError()):
            popen.return_value.communicate.side_effect = KeyboardInterrupt()
            with contextlib.redirect_stderr(err), self.assertRaises(KeyboardInterrupt):
                runner.run(["fixture"], 1, {}, None)
        self.assertIn("cleanup failure", err.getvalue())

    def test_partial_provider_cleanup(self):
        first, last = mock.Mock(), mock.Mock()
        for child in (first, last):
            child.poll.return_value = None
            child.wait.return_value = 0
        last.wait.side_effect = subprocess.TimeoutExpired("fixture", 5)
        self.assertFalse(access_providers.stop([first, last]))
        first.terminate.assert_called_once()
        last.kill.assert_called_once()

    def test_fragmented_readiness(self):
        with mock.patch("select.select", return_value=([1], [], [])):
            with mock.patch("os.read", side_effect=[b'"first', b'second"\n']):
                self.assertEqual(runner.read_ready(1), "firstsecond")
            for parts in ([b""], [b"x" * 4096]):
                with mock.patch("os.read", side_effect=parts), self.assertRaises(ValueError):
                    runner.read_ready(1)

    def test_controller(self):
        with tempfile.TemporaryDirectory() as parent:
            root = Path(parent)
            source = root / "caller"
            source.write_bytes(b"untouched")
            stages, releases = [], []
            env = dict(PATH=os.environ["PATH"], ACCESS_REPORT=str(root / "output"),
                       ACCESS_CANDIDATE=CANDIDATE, ACCESS_ATTEMPT=ATTEMPT, ACCESS_BUNDLE=str(root),
                       VM_IMAGE="fixture@sha256:" + "1" * 64)

            def command(argv, timeout, settings, log):
                if argv[:2] == ["go", "env"]:
                    return b"linux\namd64\nlinux\namd64\n"
                if argv[0] == "make":
                    Path(argv[-1].split("=", 1)[1]).write_bytes(b"binary")
                if argv[0] == sys.executable:
                    if failure in ("suite", "both"):
                        raise RuntimeError("private diagnostic")
                    if failure == "interrupt":
                        raise KeyboardInterrupt()
                    if failure == "mutated":
                        Path(settings["SSHVM_TEST_BINARY"]).write_bytes(b"changed")
                    return json.dumps(observations()).encode()

            def kernel(stage):
                (stage / "kernel").write_bytes(b"kernel")
                return runner.digest(stage / "kernel"), "1" * 64

            def providers(stage, tools, backend, cleanup, log):
                stages.append(stage)
                self.assertFalse((root / "output").exists())
                cleanup.own(releases.append, stage)
                if failure in ("both", "cleanup"):
                    cleanup.own(mock.Mock(side_effect=OSError("private cleanup")))
                if failure == "startup":
                    raise TimeoutError()
                return {}

            with contextlib.ExitStack() as stack:
                stack.enter_context(mock.patch.dict(os.environ, env, clear=True))
                stack.enter_context(mock.patch.object(runner, "native",
                                                      return_value=("linux", "amd64", evidence.artifacts("linux", "amd64"))))
                stack.enter_context(mock.patch.object(runner, "check_source"))
                stack.enter_context(mock.patch.object(runner, "stage_kernel", side_effect=kernel))
                stack.enter_context(mock.patch.object(runner, "stage_bundle"))
                stack.enter_context(mock.patch.object(runner, "providers", side_effect=providers))
                stack.enter_context(mock.patch.object(runner, "run", side_effect=command))
                for failure in ("startup", "suite", "cleanup", "both", "interrupt", "mutated", "", ""):
                    err = io.StringIO()
                    with contextlib.redirect_stderr(err), contextlib.redirect_stdout(io.StringIO()):
                        result = runner.verify()
                    self.assertEqual(result, int(bool(failure)), failure)
                    self.assertNotIn("private", err.getvalue())
                    self.assertEqual(stages, releases)
                    self.assertFalse(stages[-1].exists())
                    self.assertEqual(source.read_bytes(), b"untouched")
                    self.assertEqual((root / "output").exists(), not failure)
                    if failure == "both":
                        self.assertIn("packaged matrix", err.getvalue())
                        self.assertIn("cleanup failure", err.getvalue())
                    if failure == "interrupt":
                        self.assertIn("interrupted during packaged matrix", err.getvalue())
                    if not failure:
                        (root / "output").unlink()
            self.assertEqual(len(set(stages)), 8)

    def test_interrupt_during_command(self):
        previous = signal.signal(signal.SIGALRM, runner.interrupt)
        try:
            signal.setitimer(signal.ITIMER_REAL, 0.2)
            with self.assertRaises(KeyboardInterrupt):
                runner.run([sys.executable, "-c", "import time; time.sleep(2)"],
                           5, os.environ, subprocess.DEVNULL)
        finally:
            signal.setitimer(signal.ITIMER_REAL, 0)
            signal.signal(signal.SIGALRM, previous)

    def test_stuck_child(self):
        proc = subprocess.Popen([sys.executable, "-c",
                                 "import signal, time\nsignal.signal(signal.SIGTERM, signal.SIG_IGN)\n"
                                 "print('ready', flush=True)\ntime.sleep(30)"],
                                stdout=subprocess.PIPE, start_new_session=True)
        with proc:
            self.assertEqual(proc.stdout.readline(), b"ready\n")
            runner.reap(proc)
            self.assertIsNotNone(proc.poll())

    def test_no_helper_deletion_outside_private_home(self):
        with tempfile.TemporaryDirectory() as directory:
            env = dict(LIMA_HOME=directory)
            (Path(directory) / "existing").mkdir()
            with mock.patch.object(runner, "run") as call:
                runner.remove_helper(env, None)
            call.assert_not_called()
            self.assertTrue((Path(directory) / "existing").is_dir())


if __name__ == "__main__":
    unittest.main()
