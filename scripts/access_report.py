"""Validate only the versioned, public-safe observations from the access matrix."""
import json
import os
import re
import sys
import tempfile
from pathlib import Path

from vm_inputs import digest

MANIFEST = Path(__file__).with_name("access-fixtures.json")
MODEL = MANIFEST.parent.parent / "internal/microvm/testdata/openfga"
PINS = json.loads(MANIFEST.read_bytes())
ROWS = {"TestAccessMatrix/" + policy + "-" + disk: (policy, root)
        for policy in ("static", "remote") for disk, root in (("0", "ram"), ("512", "ext4"))}
CASES = {"TestAccessMatrix", "TestRealGuestSessions", *ROWS}
CASES.update("TestAccessMatrix/" + name for name in (
    "providers", "relay", "parent-loss", "watch-faults", "early-activation", "offline-rollback"))
CASES.update("TestRealGuestSessions/" + name for name in (
    "broker-0", "broker-512", "broker-egress", "broker-interrupt-boot", "broker-interrupt-output", "worker-loss"))
MAX_SIZE = 32768


class Incomplete(ValueError):
    pass


def require(condition):
    if not condition:
        raise ValueError("invalid or incomplete access evidence")


def unique(pairs):
    result = dict(pairs)
    require(len(result) == len(pairs))
    return result


def decode(data):
    require(len(data) <= MAX_SIZE)
    return json.loads(data, object_pairs_hook=unique)


def read(path):
    require(path.is_file())
    with path.open("rb") as source:
        return decode(source.read(MAX_SIZE + 1))


def fields(obj, keys):
    require(type(obj) is dict and obj.keys() == set(keys.split()))


def number(value, lower, upper):
    require(type(value) is int and lower <= value <= upper)


def hex_value(value, length):
    require(isinstance(value, str) and len(value) == length and re.fullmatch("[0-9a-f]+", value)
            and value != "0" * length)
    return value


def expected():
    return (hex_value(os.environ.get("ACCESS_CANDIDATE"), 40),
            hex_value(os.environ.get("ACCESS_ATTEMPT"), 32))


def artifacts(backend, arch):
    require((backend, arch) in (("darwin", "arm64"), ("linux", "arm64"), ("linux", "amd64")))
    files = PINS["artifacts"][arch].copy()
    if backend == "darwin":
        files.update(PINS["helper"])
    return files


def definitions():
    return dict(spire=PINS["spire"], openfga=PINS["openfga"], manifest=digest(MANIFEST),
                model=digest(MODEL / "model.json"), tuples=digest(MODEL / "tuples.json"))


def check_row(name, row):
    policy, root = ROWS[name]
    timing = " revocation" if policy == "remote" else ""
    fields(row, "version policy root tls mtls checks" + timing)
    number(row["version"], 1, 1)
    require((row["policy"], row["root"]) == (policy, root))
    checks = ["preflight", "audit", "teardown", "metrics" if root == "ram" else "metrics-off"]
    if policy == "remote":
        checks.extend(["separation", "grants", "outage" if root == "ram" else "login-loss"])
        rev = row["revocation"]
        fields(rev, "visibility_ns post_visibility_data last_data_ns closure_ns")
        number(rev["visibility_ns"], 0, 10_000_000_000)
        number(rev["closure_ns"], 1, 30_000_000_000)
        number(rev["last_data_ns"], 0, rev["closure_ns"])
        require(rev["post_visibility_data"] is (rev["last_data_ns"] > 0))
    elif root == "ext4":
        checks.append("rotation")
    require(row["checks"] == checks)
    for key in ("tls", "mtls"):
        fields(row[key], "bytes denied_accepts")
        number(row[key]["bytes"], 1, 4096)
        number(row[key]["denied_accepts"], 0, 0)


def check_observations(data):
    fields(data, "cases rows")
    require(data["cases"] == sorted(CASES))
    rows = data["rows"]
    require(type(rows) is dict and rows.keys() == ROWS.keys())
    for name in ROWS:
        check_row(name, rows[name])


def collect(lines, package):
    passed, rows = set(), {}
    complete = False
    for line in lines:
        event = json.loads(line, object_pairs_hook=unique)
        action = event["Action"]
        name = event.get("Test")
        if action in ("pass", "fail", "skip", "attr"):
            require(event.get("Package") == package and not complete)
        if action == "attr" and event["Key"] == "access_row":
            require(name in ROWS and name not in passed and name not in rows)
            rows[name] = decode(event["Value"])
            check_row(name, rows[name])
        if action in ("pass", "fail", "skip"):
            if name is None:
                require(action == "pass")
                complete = True
            else:
                require(name in CASES and name not in passed)
                if action != "pass":
                    raise Incomplete("missing pass for " + name)
                passed.add(name)
    if CASES - passed:
        raise Incomplete("missing passes for " + ", ".join(sorted(CASES - passed)))
    require(complete)
    observations = dict(cases=sorted(passed), rows=rows)
    check_observations(observations)
    return observations


def validate(report, backend, candidate, attempt):
    fields(report, "version candidate attempt fixtures native observations cleanup")
    number(report["version"], 1, 1)
    require(report["candidate"] == hex_value(candidate, 40) and report["attempt"] == hex_value(attempt, 32))
    require(report["fixtures"] == definitions() and report["cleanup"] == "pass")
    native = report["native"]
    fields(native, "backend arch binary kernel image artifacts")
    require(native["backend"] == backend and native["artifacts"] == artifacts(backend, native["arch"]))
    for key in ("binary", "kernel", "image"):
        hex_value(native[key], 64)
    check_observations(report["observations"])


def publish(path, report):
    validate(report, report["native"]["backend"], *expected())
    encoded = json.dumps(report, sort_keys=True, separators=(",", ":")) + "\n"
    require(len(encoded) <= MAX_SIZE)
    owned = None
    try:
        with tempfile.NamedTemporaryFile(dir=path.parent, mode="w") as tmp:
            tmp.write(encoded)
            tmp.flush()
            os.fsync(tmp.fileno())
            owned = os.fstat(tmp.fileno())
            os.link(tmp.name, path)
    except BaseException:
        # A signal can arrive after link succeeds but before it returns.
        try:
            if owned and os.path.samestat(path.lstat(), owned):
                path.unlink()
        except FileNotFoundError:
            pass
        raise


def verify_pair():
    candidate, attempt = expected()
    for backend, key in (("linux", "ACCESS_LINUX_REPORT"), ("darwin", "ACCESS_MAC_REPORT")):
        validate(read(Path(os.environ[key])), backend, candidate, attempt)


if __name__ == "__main__":
    try:
        verify_pair()
    except (OSError, ValueError, TypeError, KeyError, RecursionError):
        sys.exit("access acceptance incomplete")
    print("Paired access acceptance passed on Linux KVM and Apple silicon.")
