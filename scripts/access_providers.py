"""Run the Linux fixtures in a new private directory until the controller closes stdin."""
import http.client
import json
import os
import select
import signal
import socket
import ssl
import subprocess
import sys
import time
from pathlib import Path


def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def ready(check, children):
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        if any(p.poll() is not None for p in children):
            raise RuntimeError("provider exited")
        try:
            if check():
                return True
        except (OSError, subprocess.SubprocessError, http.client.HTTPException):
            pass
        if select.select([sys.stdin], [], [], 0.25)[0]:
            # Closing the control pipe requests shutdown even during startup.
            return False
    raise TimeoutError("provider readiness")


def run(*argv):
    return subprocess.check_output(argv, timeout=5, stdin=subprocess.DEVNULL)


def provision(port, children):
    def start(*args, **env):
        children.append(subprocess.Popen(args, stdin=subprocess.DEVNULL, stdout=sys.stderr,
                                         env=dict(PATH=os.environ["PATH"], HOME=str(Path.cwd()), **env)))

    run("openssl", "req", "-newkey", "rsa:2048", "-nodes", "-x509", "-days", "1",
        "-subj", "/CN=fixture", "-addext", "subjectAltName=IP:127.0.0.1",
        "-keyout", "tls.key", "-out", "tls.pem")
    token = Path("admin").read_text()
    start("./openfga", "run", "--datastore-engine=memory", "--playground-enabled=false",
          "--metrics-enabled=false", "--grpc-addr=127.0.0.1:" + str(free_port()),
          "--http-addr=127.0.0.1:" + str(port), "--http-tls-enabled=true",
          "--http-tls-key", str(Path("tls.key").absolute()),
          "--http-tls-cert", str(Path("tls.pem").absolute()),
          "--authn-method=preshared", OPENFGA_AUTHN_PRESHARED_KEYS=token)

    def policy_ready():
        conn = http.client.HTTPSConnection("127.0.0.1", port, timeout=2,
                                           context=ssl.create_default_context(cafile="tls.pem"))
        try:
            conn.request("GET", "/stores", headers={"Authorization": "Bearer " + token})
            return conn.getresponse().status == 200
        finally:
            conn.close()

    if not ready(policy_ready, children):
        return
    bind = free_port()
    Path("server.conf").write_text("""
server {
  bind_address = "127.0.0.1"
  bind_port = %d
  trust_domain = "example.org"
  data_dir = "./server"
  default_x509_svid_ttl = "2m"
}
plugins {
  DataStore "sql" {
    plugin_data {
      database_type = "sqlite3"
      connection_string = "./server/store.sqlite3"
    }
  }
  KeyManager "disk" { plugin_data { keys_path = "./server/keys.json" } }
  NodeAttestor "join_token" { plugin_data {} }
}
""" % bind)
    Path("agent.conf").write_text("""
agent {
  data_dir = "./agent"
  trust_domain = "example.org"
  server_address = "127.0.0.1"
  server_port = %d
  trust_bundle_path = "./bundle.pem"
}
plugins {
  KeyManager "disk" { plugin_data { directory = "./agent" } }
  NodeAttestor "join_token" { plugin_data {} }
  WorkloadAttestor "unix" { plugin_data {} }
}
""" % bind)
    private = str(Path("private.sock").absolute())
    public = str(Path("api.sock").absolute())
    start("./spire-server", "run", "-config", "server.conf", "-socketPath", private)

    def server(command, action, *options):
        return run("./spire-server", command, action, "-socketPath", private, *options)

    if not ready(lambda: Path(private).is_socket() and server("bundle", "show"), children):
        return
    Path("bundle.pem").write_bytes(server("bundle", "show"))
    agent = "spiffe://example.org/agent"
    join = server("token", "generate", "-spiffeID", agent, "-ttl", "60")
    Path("join").write_bytes(join.split()[-1])
    ids = ("spiffe://example.org/client", "spiffe://example.org/app")
    for identity in ids:
        server("entry", "create", "-parentID", agent, "-spiffeID", identity,
               "-selector", "unix:uid:" + str(os.getuid()), "-x509SVIDTTL", "120")
    start("./spire-agent", "run", "-config", "agent.conf", "-joinTokenFile", "join",
          "-socketPath", public)

    def workload_ready():
        if not Path(public).is_socket():
            return False
        os.chmod(public, 0o600)
        report = run("./spire-agent", "api", "fetch", "x509", "-socketPath", public)
        return all(identity.encode() in report for identity in ids)

    if not ready(workload_ready, children):
        return
    print(json.dumps(Path("tls.pem").read_text()), flush=True)
    while not select.select([sys.stdin], [], [], 1)[0]:
        if any(p.poll() is not None for p in children):
            raise RuntimeError("provider exited")


def stop(children):
    failed = False
    for p in reversed(children):
        if p.poll() is not None:
            failed = True
            continue
        try:
            p.terminate()
            try:
                if p.wait(timeout=5) not in (0, -signal.SIGTERM):
                    failed = True
            except subprocess.TimeoutExpired:
                failed = True
                p.kill()
                p.wait(timeout=3)
        except (OSError, subprocess.SubprocessError):
            failed = True
    return not failed


if __name__ == "__main__":
    os.umask(0o077)
    owned = []
    try:
        provision(int(sys.argv[1]), owned)
    finally:
        if not stop(owned):
            print("provider cleanup incomplete", file=sys.stderr)
            if sys.exc_info()[0] is None:
                sys.exit(1)
