"""Loopback profile and MCP fixtures for the field-loop visitor."""
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import socket
import subprocess
import threading
import time
from contextlib import contextmanager
from urllib.request import ProxyHandler, Request, build_opener


@contextmanager
def visitor_site(binary, app, ops, home, store, admin_email, intake_agent):
    """Serve the shipped site MCP with a fake pairing and local circle store."""
    token = "field-loop-profile-fixture"
    profile = {"id": "p-field-serving", "visibility": "members",
               "cards": {"team": {
                   "links": [f"{store}#bashy-circle-storage=team"],
               }}}

    class ProfileHandler(BaseHTTPRequestHandler):
        def do_GET(self):
            if self.path != "/api/v1/profile" or self.headers.get(
                    "Authorization") != f"Bearer {token}":
                self.send_error(404)
                return
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(json.dumps(profile).encode())

        def log_message(self, *_):
            pass

    with ThreadingHTTPServer(("127.0.0.1", 0), ProfileHandler) as profile_server:
        base = f"http://127.0.0.1:{profile_server.server_port}"
        config = home / "site-config"
        pairing = config / "matrix" / "agent.json"
        pairing.parent.mkdir(parents=True)
        pairing.write_text(json.dumps({
            "agent_name": "field-loop-site",
            "cloudbox": {"host": "field-loop-site", "portal_url": base,
                         "token": token, "owner_email": "field-loop-serving@example.invalid"},
            "apps": [{"name": app, "require_login": False}],
        }))
        pairing.chmod(0o600)
        scope = hashlib.sha256(f"{base}\0{token}".encode()).hexdigest()
        state = Path(os.environ["BASHY_HOME"])
        (state / "contacts.json").write_text(json.dumps({scope: {
            "cards": {},
            "members": {"p-field-admin": admin_email},
            "circles": {"p-field-admin": "team"},
        }}))
        site = home / "site"
        site.mkdir()
        (site / "site.json").write_text(json.dumps({"visitor_questions": True}))
        env = dict(os.environ, XDG_CONFIG_HOME=str(config),
                   BASHY_FLEET_DIR=str(home / ".config" / "bashy"),
                   BASHY_AGENT=intake_agent, BASHY_CIRCLE_STORAGE_TEST_LOCAL="1")
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            addr = f"127.0.0.1:{sock.getsockname()[1]}"
        profile_thread = threading.Thread(target=profile_server.serve_forever)
        profile_thread.start()
        try:
            with (home / "site-mcp.log").open("w+") as log:
                proc = subprocess.Popen(
                    [str(binary), "mcp", "serve", "--transport", "http",
                     "--listen", addr, "--tools", "site", "--site-dir", str(site),
                     "--site-app", app, "--outpost"],
                    cwd=ops, env=env, stdout=log, stderr=subprocess.STDOUT,
                )
                try:
                    wait_for_site(proc, addr, log)
                    yield SiteClient(f"http://{addr}/mcp").call
                finally:
                    if proc.poll() is None:
                        proc.kill()
                    proc.wait(timeout=10)
        finally:
            profile_server.shutdown()
            profile_thread.join()


def wait_for_site(proc, addr, log):
    port = int(addr.rsplit(":", 1)[1])
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline and proc.poll() is None:
        try:
            with socket.create_connection(("127.0.0.1", port), timeout=0.5):
                return
        except OSError:
            time.sleep(0.1)
    log.seek(0)
    raise AssertionError(f"site MCP failed to listen: {log.read()}")


class SiteClient:
    def __init__(self, endpoint):
        self.endpoint = endpoint
        self.opener = build_opener(ProxyHandler({}))
        self.headers = {"Content-Type": "application/json",
                        "Accept": "application/json, text/event-stream"}
        self.sequence = 0
        result = self.post("initialize", {
            "protocolVersion": "2025-06-18", "capabilities": {},
            "clientInfo": {"name": "field-loop-visitor", "version": "1"},
        })
        self.headers["MCP-Protocol-Version"] = result["protocolVersion"]
        self.post("notifications/initialized", {}, notification=True)

    def post(self, method, params, notification=False):
        message = {"jsonrpc": "2.0", "method": method, "params": params}
        if not notification:
            self.sequence += 1
            message["id"] = self.sequence
        req = Request(self.endpoint, json.dumps(message).encode(), self.headers)
        with self.opener.open(req, timeout=45) as resp:
            session_id = resp.headers.get("Mcp-Session-Id")
            if session_id:
                self.headers["Mcp-Session-Id"] = session_id
            if notification:
                return None
            if resp.headers.get_content_type() != "text/event-stream":
                payload = json.load(resp)
            else:
                for line in resp:
                    if line.startswith(b"data: "):
                        payload = json.loads(line[6:])
                        if payload.get("id") == self.sequence:
                            break
                else:
                    raise AssertionError(f"site MCP returned no {method} reply")
        if "error" in payload:
            raise AssertionError(f"{method}: {payload['error']}")
        return payload["result"]

    def call(self, name, arguments):
        result = self.post("tools/call", {"name": name, "arguments": arguments})
        if result.get("isError") or "structuredContent" not in result:
            raise AssertionError(f"{name}: {result}")
        return result["structuredContent"]
