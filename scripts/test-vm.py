"""Run the packaged VM tests and require each release-critical pass."""
import json
import os
import subprocess
import sys


def main():
    if sys.argv[1:] not in ([], ["--access"]):
        sys.exit("usage: test-vm.py [--access]")
    target = "./internal/microvm"
    package = subprocess.check_output(["go", "list", "-f", "{{.ImportPath}}", target],
                                      text=True).strip()
    access = sys.argv[1:] == ["--access"]
    required = {"TestRealGuestSessions"}
    required.update("TestRealGuestSessions/broker-" + suffix
                    for suffix in ("0", "512", "egress", "interrupt-boot", "interrupt-output"))
    if access:
        os.environ["SSHVM_ACCESS_TEST"] = "1"
        required.update(("TestAccessMatrix", "TestRealGuestSessions/worker-loss"))
        required.update("TestAccessMatrix/" + case for case in (
            "relay", "parent-loss", "watch-faults", "early-activation", "offline-rollback",
            "static-0", "static-512", "remote-0", "remote-512"))
        # Go splits top-level alternatives into independent test paths.
        pattern = "^TestAccessMatrix$|^TestRealGuestSessions$/^(broker-.*|worker-loss)$"
    else:
        required.update(("TestPackagedKernelPreflight",
                         "TestRealGuestSessions/ext4", "TestRealGuestSessions/ram",
                         "TestRealGuestSessions/ext4/writable-root-isolation",
                         "TestRealGuestSessions/ram/writable-root-isolation"))
        pattern = "^(TestRealGuestSessions|TestPackagedKernelPreflight)$"
    command = ["go", "test", "-json", "-count=1", "-run", pattern, target]
    no_private_ip = False
    with subprocess.Popen(command, stdout=subprocess.PIPE) as test:
        for line in test.stdout:
            event = json.loads(line)
            if not access:
                sys.stdout.write(event.get("Output", ""))
            if event.get("Package") != package:
                continue
            name = event.get("Test")
            action = event["Action"]
            if access and name in required:
                # Report only fixture outcomes. Go diagnostics can contain local paths and logs.
                if action in ("pass", "fail", "skip"):
                    print(name, action, flush=True)
                if action == "attr" and event["Key"] == "access":
                    print(event["Value"], flush=True)
            if not access and name == "TestRealGuestSessions/broker-egress":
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
