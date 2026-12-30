"""Run the packaged VM tests and require each release-critical pass."""
import json
import os
import subprocess
import sys


def build_env():
    return {k: v for k, v in os.environ.items()
            if not k.startswith(("ACCESS_", "SSHVM_", "MAKE", "MFLAGS", "OPENFGA_"))}


def run_access(package, target):
    import access_report

    # Go splits top-level alternatives into independent test paths.
    pattern = "^TestAccessMatrix$|^TestRealGuestSessions$/^(broker-.*|worker-loss)$"
    command = ["go", "test", "-json", "-count=1", "-timeout=15m", "-run", pattern, target]
    env = build_env()
    for key in ("ACCESS_TOKEN", "ACCESS_CA", "ACCESS_FGA", "ACCESS_SOCKET",
                "SSHVM_TEST_KERNEL", "SSHVM_TEST_BINARY", "SSHVM_TEST_IMAGE"):
        if key in os.environ:
            env[key] = os.environ[key]
    with subprocess.Popen(command, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                          env=dict(env, SSHVM_ACCESS_TEST="1")) as test:
        try:
            result = access_report.collect(test.stdout, package)
        except (ValueError, KeyError, TypeError, RecursionError) as exc:
            # Let the test process finish teardown even on a bad event.
            for _ in test.stdout:
                pass
            if isinstance(exc, access_report.Incomplete):
                sys.exit(str(exc))
            sys.exit("access observations incomplete")
        if test.wait() != 0:
            sys.exit("access suite failed")
    print(json.dumps(result, sort_keys=True))
    return 0


def main():
    if sys.argv[1:] == ["--access", "--build"]:
        if subprocess.run(["make", "build", "BINARY=" + os.environ["SSHVM_TEST_BINARY"]],
                          env=build_env(), stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode:
            sys.exit("access package build failed")
        sys.argv.pop()
    if sys.argv[1:] not in ([], ["--access"]):
        sys.exit("usage: test-vm.py [--access]")
    target = "./internal/microvm"
    access = sys.argv[1:] == ["--access"]
    package = subprocess.run(["go", "list", "-f", "{{.ImportPath}}", target], stdout=subprocess.PIPE,
                             env=build_env() if access else None, stderr=subprocess.DEVNULL if access else None, text=True)
    if package.returncode or not package.stdout.strip():
        sys.exit("VM test package unavailable")
    package = package.stdout.strip()
    if access:
        return run_access(package, target)

    required = {"TestRealGuestSessions", "TestPackagedKernelPreflight",
                "TestRealGuestSessions/ext4", "TestRealGuestSessions/ram",
                "TestRealGuestSessions/ext4/writable-root-isolation",
                "TestRealGuestSessions/ram/writable-root-isolation"}
    required.update("TestRealGuestSessions/broker-" + suffix
                    for suffix in ("0", "512", "egress", "interrupt-boot", "interrupt-output"))
    pattern = "^(TestRealGuestSessions|TestPackagedKernelPreflight)$"
    command = ["go", "test", "-json", "-count=1", "-run", pattern, target]
    no_private_ip = False
    with subprocess.Popen(command, stdout=subprocess.PIPE) as test:
        for line in test.stdout:
            event = json.loads(line)
            sys.stdout.write(event.get("Output", ""))
            if event.get("Package") != package:
                continue
            name = event.get("Test")
            action = event["Action"]
            if name == "TestRealGuestSessions/broker-egress":
                if action == "attr" and event["Key"] == "fixture" and event["Value"] == "no-private-ipv4":
                    no_private_ip = True
                if action == "skip" and no_private_ip:
                    required.discard(name)
            if action == "pass":
                required.discard(name)
        failed = test.wait() != 0
    if required:
        print("Missing passing VM tests: " + ", ".join(sorted(required)), file=sys.stderr)
        return 1
    return int(failed)


if __name__ == "__main__":
    sys.exit(main())
