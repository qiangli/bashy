"""TaaS A/O/C scenario: supervisor and synthetic clients. Run only inside the disposable image.

C is the container host (offerer): its door and the real outpost. A and O are
members who reach C's offer apps through the front (outpost signs the stamp).
A second BASHY_HOME door plays O's owned host for the peer path and for the
symmetry check. No LLM anywhere: a fake OpenAI-compatible server answers the
model, a stub answers the agent, and transcribe is a registered script.

T1 (usage rollups) and T2 (mounted tools) checks run only with TAAS_T1=1 and
TAAS_T2=1, so the gate can run before both stories land. The toolbox check
(Sprint 756) runs last and only with TAAS_TOOLBOX=1: it needs a bashy with
typed approvals and run.py's /toolbox and /gomodcache mounts.
"""
import base64
import json
import os
from pathlib import Path
import secrets
import shutil
import subprocess
import sys
import threading
import time
from datetime import datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.error import HTTPError
from urllib.parse import parse_qs, urlsplit
from urllib.request import Request, urlopen

sys.path.insert(0, "/group-shaping")
from sandbox import check, ready, run  # noqa: E402  the group-shaping helpers

FRONT = "http://127.0.0.1:18880"
ORIGIN = "http://127.0.0.1:18881"
ADMIN = "127.0.0.1:18882"
MODEL_PORT = 18890
C_PORT, O_PORT = 24556, 24600
OWNER, A, O, NON_MEMBER = [f"{n}@example.invalid" for n in ("c", "a", "o", "member")]
TOKEN = secrets.token_hex(24)
GRANTED = threading.Event()
HOME = Path.home()
C_HOME, O_HOME, A_HOME = HOME / ".bashy", HOME / "o-host", HOME / "a-host"
CONFIG = HOME / ".config/matrix/agent.json"
MODEL, AGENT, CAP = "fake-model", "helper", 64
RANGE_BYTES = 10  # the raw Range request below asks for bytes=0-9
OFFERS = (MODEL, "stt", AGENT, "files-docs", "files-outside", "files-offers", "files-in")
T1, T2 = os.environ.get("TAAS_T1") == "1", os.environ.get("TAAS_T2") == "1"
LEDGER = os.environ.get("TAAS_LEDGER") == "1"
TOOLBOX = os.environ.get("TAAS_TOOLBOX") == "1"
WAIT = float(os.environ.get("TAAS_WAIT", "15"))
PROBE, UNSHARED = "probe", "probe-unshared"  # toolbox tools: one shared with A, one not
calls = {}  # (principal, tool) -> list of usage dicts the callers saw

# L1's fleet.CoordinationBase / ResolveCloud settings. Keep the switch here
# until the reporting code is on the public main branch.
LEDGER_BASE_ENV = "BASHY_CLOUDBOX_URL"
LEDGER_TOKEN_ENV = "BASHY_FLEET_TOKEN"
ACCOUNT_TOKENS = {OWNER: secrets.token_hex(24), O: secrets.token_hex(24), A: secrets.token_hex(24)}
LEDGER_PATH = "/api/v1/usage/ledger"
REPORT_PATH = "/api/v1/usage/reports"


def ledger_rows(entries, account, query):
    """Latest append-only entries, reconciled before query grouping."""
    latest = {}
    for entry in entries:
        latest[entry["key"]] = entry
    offerers = [e for e in latest.values() if e["side"] == "offerer"]
    callers = [e for e in latest.values() if e["side"] == "caller"]
    rows = []
    side = query.get("side", ["offerer"])[0]
    selected = callers if side == "caller" else offerers
    by = query.get("by", ["tool"])[0]
    for entry in selected:
        row = entry["row"]
        if side == "caller" and entry["account"] != account:
            continue
        if side != "caller" and (account != OWNER or row["host"] != "c-host"):
            continue
        counterparty = row.get("counterparty", "") if side != "caller" else "member:" + account
        other = next((e["row"] for e in (offerers if side == "caller" else callers)
                      if e["row"]["host"] == row["host"] and e["row"]["hour"] == row["hour"]
                      and e["row"]["tool"] == row["tool"] and e["row"]["digest"] == row["digest"]
                      and e["row"]["unit"] == row["unit"]
                      and (counterparty == "member:" + e["account"] if side != "caller"
                           else e["row"].get("counterparty") == counterparty)), None)
        if side == "caller":
            offer, caller = other, row
        else:
            offer, caller = row, other
        if counterparty.startswith("peer:"):
            caller = None
        status = ("matched" if offer and caller and
                  (offer["calls"], offer["units"]) == (caller["calls"], caller["units"])
                  else "mismatch" if offer and caller else "offerer_only" if offer else "caller_only")
        if any(query.get(field) and query[field][0] != (counterparty if field == "counterparty" else row[field])
               for field in ("host", "tool", "counterparty")):
            continue
        if query.get("since") and row["hour"] < query["since"][0]:
            continue
        if query.get("until") and row["hour"] >= query["until"][0]:
            continue
        rows.append({"host": row["host"], "tool": row["tool"], "offer_class": row["offer_class"],
                     "unit": row["unit"], "counterparty": counterparty, "hour": row["hour"],
                     "calls": offer["calls"] if offer else 0, "units": offer["units"] if offer else 0,
                     "caller_calls": caller["calls"] if caller else 0,
                     "caller_units": caller["units"] if caller else 0,
                     "offerer": bool(offer), "caller": bool(caller), "status": status})
    # dhnt-usage-v1 grouping (plan section 3): every row is per tool; by adds
    # one dimension; the digest and the dimensions by does not name stay empty.
    groups = {}
    for r in rows:
        key = {"tool": r["tool"], "offer_class": r["offer_class"], "unit": r["unit"], "host": "",
               "hour": "", "counterparty": "", "digest": ""}
        if by == "host":
            key["host"] = r["host"]
        elif by == "hour":
            key["hour"] = r["hour"]
        elif by == "member":
            key["counterparty"] = r["counterparty"]
        g = groups.setdefault(tuple(sorted(key.items())), dict(key, calls=0, units=0, caller_calls=0,
                                                              caller_units=0, offerer=False, caller=False,
                                                              discrepant=False))
        for field in ("calls", "units", "caller_calls", "caller_units"):
            g[field] += r[field]
        g["offerer"] |= r["offerer"]
        g["caller"] |= r["caller"]
        g["discrepant"] |= r["status"] != "matched"
    rows = []
    for g in groups.values():
        g["status"] = ("offerer_only" if not g["caller"] else "caller_only" if not g["offerer"]
                       else "mismatch" if g["discrepant"] else "matched")
        for field in ("offerer", "caller", "discrepant"):
            del g[field]
        rows.append(g)
    return sorted(rows, key=lambda r: (r["tool"], r["host"], r["hour"], r["counterparty"], r["unit"]))


class Satellite(BaseHTTPRequestHandler):
    """The fake satellite's grant copy (cloudboxfake accounts): A and O are in support."""

    # Host share rules (outpost apps share) are stored here; the audience the
    # gate checks comes from the static grant copy below, as in group shaping.
    shares = []
    changes = 0  # share writes so far; moves the grant copy's revision in the toolbox run
    ledger = []  # append-only: corrections add an entry with supersedes
    ledger_lock = threading.Lock()

    def account(self):
        token = self.headers.get("Authorization", "").removeprefix("Bearer ")
        return next((name for name, bearer in ACCOUNT_TOKENS.items() if token == bearer), None)

    def send_json(self, status, data):
        raw = json.dumps(data).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def do_POST(self):
        if self.path == REPORT_PATH:
            account = self.account()
            if not account:
                self.send_error(401)
                return
            try:
                report = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))))
                side, rows = report["side"], report["rows"]
                if report["schema"] != "dhnt-usage-report-v1" or side not in ("offerer", "caller"):
                    raise ValueError("bad schema or side")
                if side == "offerer" and (account != OWNER or report.get("reporter_host") != "c-host" or
                                          any(r.get("host") != "c-host" for r in rows)):
                    self.send_error(403)
                    return
                now = datetime.now(timezone.utc)
                for row in rows:
                    hour = datetime.fromisoformat(row["hour"].replace("Z", "+00:00"))
                    if (hour.minute or hour.second or hour.microsecond or hour + timedelta(hours=1, minutes=5) > now
                            or row["unit"] not in ("call", "token", "seconds", "bytes")
                            or row["calls"] < 0 or row["units"] < 0
                            or not all(row.get(k) for k in ("host", "tool", "digest", "offer_class"))
                            or side == "offerer" and not row.get("counterparty")):
                        raise ValueError("bad row")
            except (KeyError, ValueError, TypeError) as exc:
                self.send_json(400, {"error": str(exc)})
                return
            counts = {"accepted": 0, "unchanged": 0, "corrected": 0}
            with Satellite.ledger_lock:
                for row in rows:
                    key = (account, side, row["host"], row["hour"], row["tool"],
                           row["digest"], row["unit"], row.get("counterparty", ""))
                    old = next((e for e in reversed(Satellite.ledger) if e["key"] == key), None)
                    if old and (old["row"]["calls"], old["row"]["units"]) == (row["calls"], row["units"]):
                        counts["unchanged"] += 1
                        continue
                    seq = len(Satellite.ledger) + 1
                    Satellite.ledger.append({"seq": seq, "supersedes": old["seq"] if old else None,
                                             "key": key, "account": account, "side": side, "row": row})
                    counts["corrected" if old else "accepted"] += 1
            self.send_json(200, dict(schema="dhnt-usage-report-result-v1", **counts))
            return
        parts = self.path.split("/")
        if len(parts) != 6 or parts[1:4] != ["api", "v1", "hosts"] or parts[5] != "shares":
            self.send_error(404)
            return
        rule = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
        share = dict(rule, id=f"share-{len(Satellite.shares) + 1}", host=parts[4],
                     created="2026-11-28T00:00:00Z")
        Satellite.shares.append(share)
        Satellite.changes += 1
        self.send_json(201, {"share": share})

    def do_DELETE(self):
        share_id = self.path.rsplit("/", 1)[-1]
        Satellite.shares = [s for s in Satellite.shares if s["id"] != share_id]
        Satellite.changes += 1
        self.send_response(204)
        self.end_headers()

    def do_GET(self):
        if urlsplit(self.path).path == LEDGER_PATH:
            account = self.account()
            if not account:
                self.send_error(401)
                return
            query = parse_qs(urlsplit(self.path).query)
            by = query.get("by", ["tool"])[0]
            if by not in ("tool", "member", "hour", "host") or query.get("side", ["offerer"])[0] not in ("offerer", "caller"):
                self.send_error(400)
                return
            with Satellite.ledger_lock:
                rows = ledger_rows(Satellite.ledger, account, query)
            self.send_json(200, {"schema": "dhnt-usage-ledger-v1", "since": query.get("since", [""])[0],
                                 "until": query.get("until", [""])[0], "by": by, "rows": rows})
            return
        if self.path.endswith("/shares") and self.path.startswith("/api/v1/hosts/"):
            self.send_json(200, {"shares": [s for s in Satellite.shares if self.path.split("/")[4] == s["host"]]})
            return
        if self.path != "/api/v1/hosts/self/grants" or self.headers.get("Authorization") != "Bearer " + TOKEN:
            self.send_error(401 if self.path.endswith("/grants") else 404)
            return
        data = {"host": "c-host", "owner": OWNER, "revision": 1,
                "members": [{"email": A, "circle": "company"}, {"email": O, "circle": "company"},
                            {"email": NON_MEMBER, "circle": "company"}],
                "groups": {"support": [A, O]},
                "apps": {"offer-" + name: [{"groups": ["support"]}] for name in OFFERS}}
        if TOOLBOX:
            # A toolbox tool has no static rule: its audience is the share
            # store, as on a real satellite. Outpost keeps a copy until its
            # revision changes, so every share write moves the revision.
            for share in Satellite.shares:
                data["apps"].setdefault(share["app"], []).append(
                    {k: share.get(k) or [] for k in ("circles", "groups", "emails")})
            data["revision"] += Satellite.changes
        GRANTED.set()
        raw = json.dumps(data).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def log_message(self, *_):
        pass


class FakeModel(BaseHTTPRequestHandler):
    """A tiny OpenAI-compatible server: a fixed answer with fixed usage."""

    def do_GET(self):
        self.reply({"object": "list", "data": [{"id": MODEL, "object": "model"}]})

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
        print("fake model", self.path, json.dumps(body)[:200], flush=True)
        self.reply({"id": "cmpl-1", "object": "chat.completion", "model": body.get("model", MODEL),
                    "choices": [{"index": 0, "finish_reason": "stop",
                                 "message": {"role": "assistant", "content": "fake answer"}}],
                    "usage": {"prompt_tokens": 7, "completion_tokens": 3, "total_tokens": 10}})

    def reply(self, data):
        raw = json.dumps(data).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def log_message(self, *_):
        pass


TRANSCRIBE = f"""name: stt
kind: command
synopsis: transcribe an audio file (fake provider)
script: |
  in=""; while [ $# -gt 0 ]; do case $1 in --input) in=$2; shift 2;; *) shift;; esac; done
  n=$(wc -c < "$in")
  printf 'transcript of %s bytes\\n' "$n" > out.txt
  printf '{{"text":"transcript of %s bytes","seconds":1}}\\n' "$n"
effects: [read]
unit: {'call' if LEDGER else 'seconds'}
output: file:out.txt
args:
  flags:
    - name: input
      type: string
      required: true
"""
UNTYPED = """name: untyped
kind: command
synopsis: a command with no args schema
script: echo untyped
effects: [read]
"""


def as_host(home, port):
    env = dict(os.environ, BASHY_HOME=str(home), BASHY_LLM_PORT=str(port), FAKE_MODEL_KEY="fake-key")
    if LEDGER:
        account = {C_HOME: OWNER, O_HOME: O, A_HOME: A}[home]
        env.update({LEDGER_BASE_ENV: ORIGIN, LEDGER_TOKEN_ENV: ACCOUNT_TOKENS[account]})
    return env


def cli(env, *args, ok=True):
    """Run bashy and print the command and its output as evidence."""
    print("+ bashy", *args, flush=True)
    proc = subprocess.run(["bashy", *args], env=env, capture_output=True, text=True, timeout=120)
    print(proc.stdout + proc.stderr, flush=True)
    if ok and proc.returncode:
        raise AssertionError(f"bashy {' '.join(args)} exited {proc.returncode}")
    return proc


def cli_json(env, *args):
    return json.loads(cli(env, *args).stdout)


def http(method, url, body=None, hdr=None):
    """(status, headers, bytes) for one request; errors return their status."""
    data = json.dumps(body).encode() if body is not None else None
    req = Request(url, data, dict({"Content-Type": "application/json"}, **(hdr or {})), method=method)
    try:
        with urlopen(req, timeout=120) as res:
            status, headers, raw = res.status, res.headers, res.read()
    except HTTPError as exc:
        status, headers, raw = exc.code, exc.headers, exc.read()
    print(method, url, status, raw[:400].decode(errors="replace"), flush=True)
    return status, headers, raw


def member(user, app, path, method="POST", body=None, hdr=None, mount="offer-"):
    """A member's request to C's offer app (or, with mount="", any app) through the front."""
    h = {"X-Forwarded-Prefix": "/app/" + mount + app}
    if user:
        h["X-Periscope-User"] = user
    return http(method, FRONT + "/app/" + mount + app + path, body, dict(h, **(hdr or {})))


def member_call(user, name, args, expect=200):
    status, _, raw = member(user, name, "/offers/" + name, body={"args": args})
    check(status == expect, f"{user or 'anonymous'} calls {name} through the front: HTTP {status}")
    if status == 200:
        reply = json.loads(raw)
        calls.setdefault((user, name), []).append(reply.get("usage"))
        return reply
    return raw.decode(errors="replace")


def prompt_args(definition, target):
    """Fill the definition's required string arguments with a short prompt."""
    props = definition["input"].get("properties", {})
    return {k: "say hello" for k in definition["input"].get("required", [])
            if k != target and props.get(k, {}).get("type", "string") == "string"}


def start_outpost():
    proc = subprocess.Popen(["outpost", "start"])
    ready(proc, 18880)
    return proc


def door(env, port):
    proc = subprocess.Popen(["bashy", "llm", "serve", "--no-engine", "--port", str(port)], env=env)
    ready(proc, port)
    return proc


def peer(owner_env, caller_env, owner_name, caller_name, owner_port, commands):
    """Mint a scoped peer credential on the owner door and save it in the caller's peers file."""
    cred = cli(owner_env, "llm", "peer", "add", caller_name, "--share", "allow").stdout.strip().splitlines()[-1]
    cli(owner_env, "llm", "peer", "set", caller_name, *sum((["--command", c] for c in commands), []))
    path = Path(caller_env["BASHY_HOME"]) / "toolcmd/peers.json"
    path.parent.mkdir(parents=True, exist_ok=True)
    peers = json.loads(path.read_text()) if path.exists() else {"peers": {}}
    peers["peers"][owner_name] = {"url": f"http://127.0.0.1:{owner_port}", "credential": cred}
    path.write_text(json.dumps(peers))
    path.chmod(0o600)
    return cred


def restart_outpost(proc):
    """Reload the real daemon so the offer apps added through its CLI are served."""
    proc.terminate()
    proc.wait(timeout=30)
    GRANTED.clear()
    proc = start_outpost()
    check(GRANTED.wait(WAIT), "grants fetched after the offer apps were added")
    return proc


def until(what, probe):
    """Poll probe until it returns a truthy value; TAAS_WAIT bounds the wait."""
    deadline = time.monotonic() + WAIT
    while True:
        got = probe()
        if got:
            return got
        if time.monotonic() >= deadline:
            raise AssertionError(f"timed out after {WAIT:g}s waiting for {what}")
        time.sleep(.5)


def rpc_reply(raw):
    """The JSON-RPC reply in a streamable HTTP body: plain JSON or SSE data lines."""
    text = raw.decode(errors="replace").strip()
    lines = [text] if text.startswith("{") else [
        line[5:].strip() for line in text.splitlines() if line.startswith("data:")]
    for line in lines:
        try:
            message = json.loads(line)
        except ValueError:
            continue
        if isinstance(message, dict) and "id" in message:
            return message
    return {}


def mcp_call(user, app, tool=None, args=None):
    """(status, result) of an MCP session on app's /mcp through the front.

    Initializes a new session and, with a tool, calls it. A refused or failed
    step returns its HTTP status and None.
    """
    hdr = {"Accept": "application/json, text/event-stream"}

    def post(body):
        return member(user, app, "/mcp", body=dict(body, jsonrpc="2.0"), hdr=hdr, mount="")

    status, headers, raw = post({"id": 1, "method": "initialize", "params": {
        "protocolVersion": "2025-06-18", "capabilities": {},
        "clientInfo": {"name": "taas-e2e", "version": "1"}}})
    result = rpc_reply(raw).get("result")
    if status != 200 or tool is None or result is None:
        return status, result if status == 200 else None
    if headers.get("Mcp-Session-Id"):
        hdr["Mcp-Session-Id"] = headers["Mcp-Session-Id"]
    hdr["Mcp-Protocol-Version"] = result.get("protocolVersion", "2025-06-18")
    status, _, _ = post({"method": "notifications/initialized"})
    if status >= 300:
        return status, None
    status, _, raw = post({"id": 2, "method": "tools/call", "params": {"name": tool, "arguments": args or {}}})
    return status, rpc_reply(raw).get("result") if status == 200 else None


def echoed(reply):
    """True when (status, result) is the echo tool's structured result for hello."""
    status, result = reply
    return status == 200 and ((result or {}).get("structuredContent") or {}).get("stdout") == "hello\n"


def local_mcp_offer_ledger(c):
    """Call the default typed tool on C's real MCP HTTP server."""
    port = 24570
    proc = subprocess.Popen(["bashy", "mcp", "serve", "--transport", "http", "--listen",
                             f"127.0.0.1:{port}"], env=c)
    try:
        ready(proc, port)
        headers = {"Accept": "application/json, text/event-stream"}

        def post(message):
            return http("POST", f"http://127.0.0.1:{port}/mcp", dict(message, jsonrpc="2.0"), headers)

        status, response_headers, raw = post({"id": 1, "method": "initialize", "params": {
            "protocolVersion": "2025-06-18", "capabilities": {},
            "clientInfo": {"name": "taas-ledger-e2e", "version": "1"}}})
        check(status == 200, "C's MCP server initialized")
        if response_headers.get("Mcp-Session-Id"):
            headers["Mcp-Session-Id"] = response_headers["Mcp-Session-Id"]
        headers["Mcp-Protocol-Version"] = rpc_reply(raw)["result"].get("protocolVersion", "2025-06-18")
        status, _, _ = post({"method": "notifications/initialized"})
        check(status < 300, "C's MCP session initialized")
        status, _, raw = post({"id": 2, "method": "tools/call", "params": {
            "name": "offer_ledger", "arguments": {"by": "member"}}})
        result = rpc_reply(raw).get("result") or {}
        check(status == 200 and not result.get("isError"), "offer_ledger MCP tool answered on C")
        # Registered typed tools answer with the run envelope {exit_code,
        # stderr, stdout}; offer_ledger's stdout is the dhnt-usage-ledger-v1 document.
        envelope = result.get("structuredContent") or {}
        check(envelope.get("exit_code") == 0, f"offer_ledger MCP run succeeded: {envelope.get('stderr', '')}")
        return json.loads(envelope.get("stdout") or "{}")
    finally:
        proc.terminate()
        proc.wait(timeout=30)


def unit_status(c, name):
    return cli_json(c, "service", "status", name, "--json")["units"][0]


def toolbox_checks(c):
    """Sprint 756: toolbox tools on C are apps; a member reaches only the one shared with them."""
    # /toolbox is mounted read-only; register a writable copy with toolbox's
    # own register.sh, so the launcher's Go fence may build where it likes.
    source = HOME / "toolbox"
    shutil.copytree("/toolbox", source)
    cli(c, str(source / "register.sh"))

    # bashy supervisord keeps the tools' units up and outpost publishes what
    # it reports active. The built-in process units are no part of this
    # scenario and the sandbox has no network: disable them, so the monitor
    # runs only the two tool units.
    for unit in cli_json(c, "service", "list", "--json")["items"]:
        if unit.get("provider") == "process" and unit.get("enabled"):
            cli(c, "service", "disable", unit["name"])
    monitor = subprocess.Popen(["bashy", "supervisord"], env=c)
    until("bashy supervisord to answer its status socket",
          lambda: monitor.poll() is None and cli_json(c, "service", "status", "--json")["monitor"]["running"])

    def toolbox(*args, expect=0):
        """Run the registered toolbox command; its --json output is one object on one line."""
        proc = cli(c, "toolbox", *args, ok=False)
        if proc.returncode != expect:
            raise AssertionError(f"toolbox {' '.join(args)} exited {proc.returncode}, want {expect}")
        return json.loads(proc.stdout.strip().splitlines()[-1])

    # The person decides the grant: no agent identity on the allow.
    person = {k: v for k, v in c.items() if k != "BASHY_AGENT"}
    for name in (PROBE, UNSHARED):
        # --json goes before the server command; everything after -- is the server's.
        added = toolbox("add", name, "--json", "--", "bashy", "mcp", "serve", "--tools", "echo")
        check(added["kind"] == "mcp" and added["registered"] and not added["granted"],
              f"toolbox add {name} registered an MCP tool with nothing granted")
        asked = toolbox("grant", name, "--json", expect=6)
        check(asked.get("approval") and not asked["granted"],
              f"toolbox grant {name} raised approval {asked.get('approval')} and granted nothing")
        cli(person, "approve", "allow", asked["approval"])
        check(toolbox("grant", name, "--json")["granted"], f"toolbox grant {name} recorded the grant the person allowed")
        unit = cli_json(c, "service", "show", name, "--json")
        app = (unit.get("expose") or {}).get("app") or {}
        check(app.get("require_login") and unit.get("exec", [])[1:3] == ["serve", name],
              f"tool {name} is a bashy service unit behind toolbox serve, published as an app that requires login")

    run("outpost", "apps", "share", PROBE, "--email", A)
    # The owner always passes the grant, so the owner's answer shows when
    # outpost has published each unit; no member result depends on timing.
    for name in (PROBE, UNSHARED):
        until(f"outpost to publish app {name}", lambda: mcp_call(OWNER, name)[0] == 200)
        check(unit_status(c, name)["state"] == "active", f"unit {name} is active and published as outpost app {name}")

    # (1) the shared member calls the tool. The first call may race the grant
    # copy outpost pulls again after the share.
    until(f"A's call to {PROBE}", lambda: echoed(mcp_call(A, PROBE, "echo", {"args": ["hello"]})))
    check(True, f"A called tool echo on app {PROBE}'s /mcp through the front: stdout hello")
    # (2) a member the tool is not shared with.
    status, _ = mcp_call(NON_MEMBER, PROBE, "echo", {"args": ["hello"]})
    check(status in (401, 403), f"{NON_MEMBER} is refused app {PROBE}: HTTP {status}")
    # (3) a granted tool that is not shared stays with the owner.
    status, _ = mcp_call(A, UNSHARED, "echo", {"args": ["hello"]})
    check(status == 403, f"A is refused the granted but unshared tool {UNSHARED}: HTTP {status}")
    # (4) the unit restarts and the share still holds.
    before = unit_status(c, PROBE).get("pid")
    cli(c, "service", "restart", PROBE)

    def new_pid():
        status = unit_status(c, PROBE)
        return status.get("state") == "active" and status.get("pid") != before and status.get("pid")

    after = until(f"unit {PROBE} to be active again in a new process", new_pid)
    until(f"A's call to {PROBE} after the restart", lambda: echoed(mcp_call(A, PROBE, "echo", {"args": ["hello"]})))
    check(True, f"after bashy service restart {PROBE} (pid {before} -> {after}) A's call still returns stdout hello")

    monitor.terminate()
    monitor.wait(timeout=30)


def ledger_checks(c, o, a):
    """Sprint 740 G4: real metered calls, closed-hour reports and owner query."""
    # These calls are served by C's real door. The front's synthetic members
    # stand in for A/O clients; copy its measured usage into their caller logs.
    definition = json.loads(member(O, MODEL, f"/offers/{MODEL}?definition", "GET")[2])["definition"]
    for _ in range(2):
        member_call(O, MODEL, prompt_args(definition, "model"))
    for _ in range(2):
        member_call(O, "stt", {"input": "bashy://o/files-in/in.wav"})
    for _ in range(3):
        member_call(O, "files-docs", {"op": "read", "path": "readme.txt"})

    audit_path = C_HOME / "broker/audit.jsonl"
    audit = [json.loads(line) for line in audit_path.read_text().splitlines()]
    chosen = []
    expected = {(O, MODEL): 3, (O, "stt"): 2, (O, "files-docs"): 3, (A, "stt"): 1}
    for (account, tool), count in expected.items():
        found = [r for r in audit if r.get("principal") == "member:" + account
                 and r.get("tool") == tool and 200 <= r.get("status", 0) < 300]
        check(len(found) >= count, f"C measured {count} {tool} calls by {account}")
        chosen.extend((account, row) for row in found[-count:])

    hour = (datetime.now(timezone.utc) - timedelta(hours=2)).replace(minute=0, second=0, microsecond=0)
    end = hour + timedelta(hours=1)
    stamp = (hour + timedelta(minutes=10)).isoformat().replace("+00:00", "Z")
    # Append copies, preserving every measurement and digest, with only the
    # time changed. The live calls remain in the current, open hour.
    with audit_path.open("a") as audit_file:
        for account, record in chosen:
            record = dict(record, time=stamp)
            audit_file.write(json.dumps(record) + "\n")
            caller_home = O_HOME if account == O else A_HOME
            caller_path = caller_home / "remote-usage.jsonl"
            caller_path.parent.mkdir(parents=True, exist_ok=True)
            caller_row = {"time": stamp, "host": "c-host", "tool": record["tool"],
                          "class": record["offer_class"], "unit": record["unit"],
                          "units": record["units"], "digest": record["digest"]}
            with caller_path.open("a") as caller_file:
                caller_file.write(json.dumps(caller_row) + "\n")

    # L1's report flags send the closed-hour copies. Local usage is filtered
    # to exactly that hour; current-hour calls do not enter this comparison.
    cli(c, "offer", "usage", "--report")
    cli(o, "remote", "usage", "--report")
    cli(a, "remote", "usage", "--report")
    ledger = cli_json(c, "offer", "ledger", "--json", "--by", "member")
    rows = ledger["rows"]
    check(len(rows) == 4 and all(r["status"] == "matched" for r in rows),
          f"C's ledger has four matched tool/caller rows: {rows}")
    for account in (O, A):
        local = cli_json(c, "offer", "usage", "--by", "tool", "--peer", "member:" + account,
                         "--since", hour.isoformat().replace("+00:00", "Z"),
                         "--until", end.isoformat().replace("+00:00", "Z"), "--json")
        per_tool = {r["tool"]: r for r in local}
        for row in (r for r in rows if r["counterparty"] == "member:" + account):
            measured = per_tool[row["tool"]]
            check((row["calls"], row["units"]) == (measured["calls"], measured["units"][row["unit"]])
                  and (row["caller_calls"], row["caller_units"]) == (row["calls"], row["units"]),
                  f"ledger equals C's local {row['tool']} usage for {account}")

    mcp = local_mcp_offer_ledger(c)
    check(mcp.get("rows") == rows, "offer_ledger MCP rows equal C's CLI ledger rows")
    snapshot = json.dumps(rows, sort_keys=True)
    entries = len(Satellite.ledger)
    for env, verb in ((c, "offer"), (o, "remote"), (a, "remote")):
        cli(env, verb, "usage", "--report")
    check(len(Satellite.ledger) == entries and
          json.dumps(cli_json(c, "offer", "ledger", "--json", "--by", "member")["rows"], sort_keys=True) == snapshot,
          "second report leaves append-only entries and ledger unchanged")

    # A corrected caller total is another entry for the same key. The source
    # file is hand-edited in effect by sending that row with a changed total.
    caller = next(e["row"] for e in Satellite.ledger if e["side"] == "caller"
                  and e["account"] == O and e["row"]["tool"] == "stt")
    changed = dict(caller, units=caller["units"] + 1)
    status, _, raw = http("POST", ORIGIN + REPORT_PATH,
                          {"schema": "dhnt-usage-report-v1", "side": "caller", "reporter_host": "o-host", "rows": [changed]},
                          {"Authorization": "Bearer " + ACCOUNT_TOKENS[O]})
    check(status == 200 and json.loads(raw)["corrected"] == 1, "hand-edited caller total appends a correction")
    mismatched = cli_json(c, "offer", "ledger", "--json", "--by", "member")["rows"]
    check(sum(r["status"] == "mismatch" for r in mismatched) == 1,
          "corrected caller total is a mismatch")

    # The earlier real peer-direct transcribe has no cloudbox caller identity.
    peer_record = next(r for r in audit if r.get("principal") == "peer:o" and r.get("tool") == "stt")
    peer_row = {"hour": hour.isoformat().replace("+00:00", "Z"), "host": "c-host",
                "tool": peer_record["tool"], "offer_class": peer_record["offer_class"],
                "unit": peer_record["unit"], "digest": peer_record["digest"], "counterparty": "peer:o",
                "calls": 1, "units": peer_record["units"]}
    status, _, raw = http("POST", ORIGIN + REPORT_PATH,
                          {"schema": "dhnt-usage-report-v1", "side": "offerer", "reporter_host": "c-host", "rows": [peer_row]},
                          {"Authorization": "Bearer " + ACCOUNT_TOKENS[OWNER]})
    check(status == 200 and json.loads(raw)["accepted"] == 1, "real peer-direct call is reported")
    check(any(r["counterparty"] == "peer:o" and r["status"] == "offerer_only"
              for r in cli_json(c, "offer", "ledger", "--json", "--by", "member")["rows"]),
          "peer-direct call is offerer_only")

    check(not cli_json(o, "offer", "ledger", "--json", "--by", "member")["rows"],
          "O cannot query C's owner ledger rows")
    caller_view = cli_json(o, "offer", "ledger", "--side", "caller", "--json", "--by", "member")
    check({r["tool"] for r in caller_view["rows"]} == {MODEL, "stt", "files-docs"},
          "O's caller-side ledger includes only O's three tools")
    status, _, _ = http("POST", ORIGIN + REPORT_PATH,
                        {"schema": "dhnt-usage-report-v1", "side": "offerer", "reporter_host": "c-host", "rows": [peer_row]},
                        {"Authorization": "Bearer " + ACCOUNT_TOKENS[O]})
    check(status == 403, "O's offerer report for C's host is refused 403")


def scenario(c, o, a, outpost):
    # (1) local calls on C.
    reply = cli_json(c, "llm", "call", "--model", MODEL, "--prompt", "say hello", "--json")
    check("fake answer" in json.dumps(reply), "bashy llm call answers locally on C from the fake model")
    agent = cli(c, "delegate", "--json", "--agent", AGENT, "--max-tokens", str(CAP), "say hello", ok=False)
    check(agent.returncode == 0 or "token" in agent.stderr.lower(),
          f"the agent tool runs locally on C or names its token cap (exit {agent.returncode})")

    # (2) offers: one of each class; an internal verb and an untyped command are refused.
    for name, extra in (("llm", ["--limit", "0"]), ("stt", ["--limit", "2"]),
                        (AGENT, ["--token-cap", str(CAP)])):
        target = MODEL if name == "llm" else name
        out = cli_json(c, "offer", target, "--group", "support", *extra, "--json")
        check(out["consumer"] == "bashy remote call HOST " + target and out["class"] in ("model", "tool", "agent"),
              f"C offered {target} ({out['class']}, {out['unit']}): {out['consumer']}")
    for refused in ("cat", "untyped", "bash", "bashy", "sprint", "weave", "chat"):
        proc = cli(c, "offer", refused, "--group", "support", ok=False)
        check(proc.returncode and "cannot offer" in proc.stderr, f"offering {refused} is refused")

    # Folders: C's managed docs folder, an outside --path, HOME without --force.
    docs = C_HOME / "shared/docs"
    docs.mkdir(parents=True, exist_ok=True)
    (docs / "readme.txt").write_text("docs shared in place\n")
    (docs / "out").symlink_to("/etc")
    outside = HOME / "outside"
    outside.mkdir()
    (outside / "note.txt").write_text("outside path\n")
    (HOME / "secret.txt").write_text("not shared\n")
    cli(c, "files", "share", "docs", "--group", "support")
    cli(c, "files", "share", "outside", "--path", str(outside), "--group", "support")
    proc = cli(c, "files", "share", "home", "--path", str(HOME), ok=False)
    check(proc.returncode and "--force" in proc.stderr, "sharing HOME without --force is refused")

    outpost = restart_outpost(outpost)

    # (8) symmetry: O offers its in folder to C as a peer; C reads it.
    (O_HOME / "shared/in").mkdir(parents=True, exist_ok=True)
    (O_HOME / "shared/in/in.wav").write_bytes(b"RIFF" + bytes(60))
    cli(o, "files", "share", "in")
    peer(o, c, "o", "c", O_PORT, ["files-in"])
    got = cli(c, "files", "cat", "bashy://o/files-in/in.wav", ok=False)
    check(got.returncode == 0 and got.stdout.startswith("RIFF"), "O offered files-in to C and C read in.wav")
    peer(c, o, "c", "o", C_PORT, ["llm", MODEL, "stt", "files-offers", "files-docs"])

    # (3) member calls through the front.
    status, _, raw = member(A, MODEL, f"/offers/{MODEL}?definition", "GET")
    definition = json.loads(raw)["definition"]
    check(status == 200 and definition["class"] == "model", "A read the llm offer's typed definition")
    reply = member_call(A, MODEL, prompt_args(definition, "model"))
    check("fake answer" in json.dumps(reply), "A's wish ran on C's LLM through the offer")
    reply = member_call(O, MODEL, prompt_args(definition, "model"))
    check("fake answer" in json.dumps(reply), "O's call ran on C's LLM through the offer")
    reply = member_call(A, "stt", {"input": "bashy://o/files-in/in.wav"})
    refs = reply["result"].get("artifact_refs") or reply["result"].get("ArtifactRefs") or []
    check(refs and "/files-offers/" in refs[0]["uri"], f"transcribe returned an artifact URI {refs and refs[0]['uri']}")
    # --limit 2 counts per caller: A's second call passes, its third is refused.
    member_call(A, "stt", {"input": "bashy://o/files-in/in.wav"})
    member_call(A, "stt", {"input": "bashy://o/files-in/in.wav"}, expect=429)
    remote = cli(o, "remote", "call", "c", "stt", "--input", "bashy://o/files-in/in.wav", "--json")
    peer_reply = json.loads(remote.stdout)
    calls.setdefault(("peer:o", "stt"), []).append(peer_reply.get("usage"))
    uri = (peer_reply["result"].get("artifact_refs") or [{}])[0].get("uri", "")
    run_path = uri.split("/files-offers/", 1)[-1]
    status, headers, raw = http("GET", f"http://127.0.0.1:{C_PORT}/files/offers/{run_path}",
                                hdr={"Authorization": "Bearer " + json.loads(
                                    (O_HOME / "toolcmd/peers.json").read_text())["peers"]["c"]["credential"],
                                     "Range": "bytes=0-9"})
    check(status == 206 and raw == b"transcript" and "bytes 0-9/" in headers.get("Content-Range", ""),
          f"O ran bashy remote call c transcribe and streamed {uri} with a Range request")

    # A's agent reads C's folder in place; A reads the outside path.
    for name, path, want in (("docs", "readme.txt", "docs shared in place"), ("outside", "note.txt", "outside path")):
        reply = member_call(A, "files-" + name, {"op": "read", "path": path})
        check(want in base64.b64decode(reply["result"].get("data", "")).decode(),
              f"A read {path} from C's {name} share through the typed files tool")

    # (4) the agent offer stops at its cap.
    status, _, raw = member(O, AGENT, f"/offers/{AGENT}", body={"args": {"instruction": "say hello", "token_cap": CAP + 1}})
    check(status == 400 and b"exceeds offer cap" in raw, "an agent call above the offer's token cap is refused")
    status, _, raw = member(O, AGENT, f"/offers/{AGENT}", body={"args": {"instruction": "say hello"}})
    if status == 200:
        usage = json.loads(raw).get("usage") or {}
        calls.setdefault((O, AGENT), []).append(usage)
        total = int(usage.get("input", 0)) + int(usage.get("output", 0))
        check(total <= CAP, f"the agent call stayed within its cap: {total} <= {CAP} tokens")
    else:
        check(status == 400, f"the agent adapter refused a cap it cannot enforce: {raw[:200]!r} (recorded)")

    # (7) refusals.
    for user in (NON_MEMBER, None):
        status, _, _ = member(user, MODEL, f"/offers/{MODEL}", body={"args": {}})
        check(status in (401, 403), f"{user or 'anonymous'} is refused the llm offer: HTTP {status}")
    for bad in ("../secret.txt", "out/hostname"):
        status, _, _ = member(A, "files-docs", "/offers/files-docs", body={"args": {"op": "read", "path": bad}})
        check(400 <= status < 500, f"path escape {bad} is refused: HTTP {status}")
    status, _, _ = member(A, MODEL, "/offers/stt", body={"args": {}})
    check(status == 403, f"a command not offered on this app is refused: HTTP {status}")
    proc = cli(o, "remote", "call", "c", "untyped", ok=False)
    check(proc.returncode and "403" in proc.stderr + proc.stdout, "a peer calling a non-offered command is refused 403")

    # (6) T2: mounted tools.
    if T2:
        for name, args in (("stt", ["--input", "bashy://o/files-in/in.wav"]),
                           ("files-docs", ["--op", "ls"])):
            # Both hosts share one container, so mount under a local name.
            cli(o, "remote", "add", "c", name, "--as", "c-" + name)
            tools = cli_json(o, "mcp", "tools", "--json")
            # bashy-mcp-tools-v1: names in tools/registered, schemas in definitions.
            tools = tools.get("definitions", []) if isinstance(tools, dict) else tools
            mounted = [t for t in tools if t.get("name", "") == "c-" + name]
            check(mounted and mounted[0].get("inputSchema", {}).get("properties"),
                  f"bashy remote add c {name} shows a typed tool in bashy mcp tools")
            # A mounted tool is a registered command: a shell agent runs it by
            # name; an MCP client reaches the same record through mcp serve.
            out = cli(o, mounted[0]["name"], *args, ok=False)
            check(out.returncode == 0, f"a call through the mounted {name} works")
        cli(c, "offer", "stop", MODEL)
        cli(c, "offer", MODEL, "--group", "support", "--tag", "changed")
        cli(o, "remote", "add", "c", MODEL, "--as", "c-" + MODEL)
        cli(c, "offer", "stop", MODEL)
        cli(c, "offer", MODEL, "--group", "support", "--tag", "changed-again")
        out = cli(o, "c-" + MODEL, "--prompt", "say hello", ok=False)
        text = out.stdout + out.stderr
        # The caller compares its pinned digest first (and the door answers
        # 409 to a stale pin): either way the refusal names the fix.
        check(out.returncode and ("409" in text or "bashy remote add c " + MODEL in text),
              "a mounted tool whose definition digest changed is refused and names bashy remote add")

    # (5) T1: both doors meter every call in the offer's unit, with no price.
    if T1:
        by_tool = cli_json(c, "offer", "usage", "--by", "tool", "--json")
        by_member = cli_json(c, "offer", "usage", "--json")
        by_host = cli_json(o, "remote", "usage", "--json")
        text = json.dumps([by_tool, by_member, by_host])
        check("price" not in text and "usd" not in text.lower(), "no usage record carries a price")
        rows = {r.get("tool"): r for r in by_tool}
        for tool, unit in ((MODEL, "token"), ("stt", "call" if LEDGER else "seconds"), ("files-docs", "bytes")):
            units = (rows.get(tool) or {}).get("units") or {}
            check(units.get(unit, 0) > 0, f"bashy offer usage on C meters {tool} in {unit}: {units}")
        if AGENT in rows:
            check("token" in (rows[AGENT].get("units") or {}), f"bashy offer usage on C meters {AGENT} in token")
        else:
            print(f"note - {AGENT} has no usage: every agent call was refused at its token cap (recorded above)", flush=True)
        # The caller keeps a copy of every call it made through bashy. The
        # Range stream above was a raw HTTP request (1 call, RANGE_BYTES), so
        # C counts it for peer:o and O does not.
        mine = next((r for r in by_member if r.get("member") == "peer:o"), {})
        theirs = next((r for r in by_host if r.get("host") == "c"), {})
        m, t = mine.get("units") or {}, theirs.get("units") or {}
        check(mine and theirs and m.get("call" if LEDGER else "seconds") == t.get("call" if LEDGER else "seconds")
              and m.get("bytes", 0) == t.get("bytes", 0) + RANGE_BYTES
              and mine.get("calls") == theirs.get("calls", 0) + 1,
              f"bashy remote usage on O agrees with C for peer:o: C {mine} O {theirs} (+1 raw Range call of {RANGE_BYTES} bytes)")

    if LEDGER:
        ledger_checks(c, o, a)

    # Unshare: the folder offer is gone (403).
    cli(c, "files", "unshare", "docs")
    status, _, _ = member(A, "files-docs", "/offers/files-docs", body={"args": {"op": "ls"}})
    # unshare removes the offer app itself, so outpost answers 404 (unknown
    # app) rather than the door's 403: either way the folder is gone.
    check(status in (403, 404), f"a read after unshare is refused: HTTP {status}")

    # Toolbox (Sprint 756): after every check above, so it changes none of them.
    if TOOLBOX:
        toolbox_checks(c)


def main():
    os.environ.update(PATH="/fixture:/tools:/go/bin:/python/bin:/usr/bin:/bin:/opt/bashy/bin",
                      BASHY_HOME=str(C_HOME), BASHY_HINTS="off", BASHY_LLM_PORT=str(C_PORT),
                      GIT_TERMINAL_PROMPT="0", USER="bashy", LOGNAME="bashy",
                      GOMAXPROCS="4", GOTOOLCHAIN="local", GOPROXY="off", GOWORK="off",
                      OUTPOST_ADMIN_ADDR=ADMIN, OUTPOST_INGRESS_TRUST_LOOPBACK="1")
    if TOOLBOX:
        # toolbox's Go fence builds offline from the lane's module cache with
        # the mounted Go. bashy otherwise provisions its own Go from go.dev;
        # BASHPP_GO is its documented way to name a host toolchain.
        os.environ.update(GOMODCACHE="/gomodcache", BASHPP_GO="/go/bin/go")
    started = time.monotonic()
    c, o, a = as_host(C_HOME, C_PORT), as_host(O_HOME, O_PORT), as_host(A_HOME, O_PORT)
    cache = HOME / ".cache/bashy/adapters/yoke"
    cache.mkdir(parents=True, exist_ok=True)
    shutil.copy("/tools/delegate", cache / "delegate")
    # The sealed image has no source tree, so the yoke adapters this gate
    # drives are prebuilt on the lane and installed in the adapter cache.
    for verb in ("llm", "offer", "files"):
        shutil.copy("/tools/adapter-" + verb, cache / verb)
    check(shutil.which("codex") == "/fixture/codex", "the one-shot agent stub is on PATH")
    for server, port in ((Satellite, 18881), (FakeModel, MODEL_PORT)):
        httpd = ThreadingHTTPServer(("127.0.0.1", port), server)
        threading.Thread(target=httpd.serve_forever, daemon=True).start()
    run("bashy", "tools", "set", "codex", "--set", "cli.binary=/fixture/codex")
    # The door passes a request through only to an API model with a key
    # reference (broker FleetAPI.ResolveAPI); the fake key lives in the env.
    cli(c, "model", "add", MODEL, "--provider", "openai-compat", "--kind", "api", "--api-key-ref", "FAKE_MODEL_KEY",
        "--base-url", f"http://127.0.0.1:{MODEL_PORT}/v1", "--upstream", MODEL)
    cli(c, "agent", "add", AGENT, "--tool", "codex", "--model", MODEL)
    for record in (TRANSCRIBE, UNTYPED):
        path = HOME / (record.split()[1] + ".yaml")
        path.write_text(record)
        cli(c, "commands", "add", str(path))
    CONFIG.parent.mkdir(parents=True, exist_ok=True)
    CONFIG.write_text(json.dumps({"agent_name": "c-host", "oauth2_email": OWNER, "portal_url": ORIGIN,
                                  "access_token": TOKEN, "token": secrets.token_hex(24),
                                  "server_addr": "127.0.0.1", "server_port": 18885, "remote_port": 18886,
                                  "local_addr": "127.0.0.1:18880", "apps": []}))
    CONFIG.chmod(0o600)
    outpost = start_outpost()
    check(GRANTED.wait(WAIT), "real outpost fetched the fake host grant copy")
    door(c, C_PORT)
    door(o, O_PORT)
    scenario(c, o, a, outpost)
    print(f"elapsed {time.monotonic() - started:.1f}s", flush=True)
    print("PASS taas a-o-c", flush=True)


if __name__ == "__main__":
    main()
