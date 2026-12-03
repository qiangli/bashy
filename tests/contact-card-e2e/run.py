#!/usr/bin/env python3
"""Run the contact-card journey in two isolated Podman networks."""

import argparse
import json
import os
import shutil
from pathlib import Path
import secrets
import signal
import subprocess
import tempfile
import time
from urllib.parse import quote, urlencode


ROOT = Path(__file__).resolve().parents[2]
CONTROL = "http://contact-control:18080"
MODEL = "http://127.0.0.1:18082"
TEAM = "A Team"
FAMILY = "A Family"
PUBLIC = "A Public"
QUESTION = "What is your team name?"
OUTSIDE = "What is your family contact number?"
OWNER_MESSAGE = "This is for the owner."
STEPS = (
    "build_binaries",
    "sandbox_setup",
    "visibility_and_404_parity",
    "circle_card_isolation",
    "contact_sync_and_vcard",
    "scoped_agent_chat_and_task",
    "offline_queue_delivery_and_dedupe",
    "steward_switch_preserves_card_and_dm",
    "owner_message_and_outside_card",
    "ticket_refusals",
)


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def run(args, *, timeout=15, check=True, **kwargs):
    try:
        result = subprocess.run(
            args, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout, **kwargs
        )
    except subprocess.TimeoutExpired:
        # Never include argv, which may carry a fixture token.
        raise RuntimeError(f"{os.path.basename(str(args[0]))} timed out after {timeout:.0f}s") from None
    if check and result.returncode:
        # Never include argv, which may carry a fixture token.
        detail = result.stderr.strip() or result.stdout.strip()
        raise RuntimeError(detail[-1200:] or f"command exited {result.returncode}")
    return result


class Journey:
    def __init__(self, options, temp):
        self.options = options
        self.temp = temp
        self.deadline = 0.0
        prefix = f"contact-card-{secrets.token_hex(5)}"
        self.names = {side: f"{prefix}-{side}" for side in ("a", "b", "control")}
        self.networks = {side: f"{prefix}-net-{side}" for side in ("a", "b")}
        self.containers = []
        self.created_networks = []
        self.state = {side: temp / side for side in ("a", "b")}
        self.bin = temp / "bin"
        self.fixture = {}
        self.profile = ""

    def timeout(self, limit):
        remaining = self.deadline - time.monotonic()
        require(remaining > 0, "scenario time budget exhausted")
        return min(remaining, limit)

    def pod(self, *args, timeout=15, **kwargs):
        return run(["podman", *args], timeout=self.timeout(timeout), **kwargs).stdout

    def exec(self, side, *args, timeout=15, check=True, agent=None, fixture=None):
        env = []
        if args[0] == "/fixture/bashy":
            env += ["--env", f"BASHY_FLEET_TOKEN={self.owner(side)['token']}"]
        if agent is not None:
            env += ["--env", f"BASHY_AGENT={agent}"]
        if fixture is not None:
            env += ["--env", f"CONTACT_FIXTURE_MODE={fixture}"]
        return run(
            ["podman", "exec", *env, self.names[side], *args],
            timeout=self.timeout(timeout), check=check,
        )

    def bashy(self, side, *args, **kwargs):
        return self.exec(side, "/fixture/bashy", *args, **kwargs).stdout

    def wait(self, label, probe):
        deadline = min(self.deadline, time.monotonic() + self.options.wait)
        last = ""
        while time.monotonic() < deadline:
            try:
                result = probe()
                if result:
                    return result
            except (RuntimeError, ValueError, subprocess.TimeoutExpired) as exc:
                last = str(exc)[-400:]
            time.sleep(0.5)
        raise RuntimeError(f"timed out waiting for {label}" + (f" ({last})" if last else ""))

    def start_container(self, side, flags, command):
        self.pod(
            "run", "--detach", "--pull=never", "--user", "0", "--name", self.names[side],
            "--volume", f"{self.bin}:/fixture:ro,z", *flags,
            "--entrypoint", command[0], self.options.image, *command[1:],
        )
        self.containers.append(self.names[side])

    def background(self, side, label, *cmd):
        # sh receives the command as positional arguments, with a fixed log path.
        self.pod(
            "exec", "--detach", self.names[side], "/bin/sh", "-c",
            'log=$1; shift; exec "$@" >"$log" 2>&1', "fixture",
            f"/state/{label}.log", *cmd,
        )

    def request(self, side, path, *, token="", body=None, base=CONTROL):
        args = ["curl", "--silent", "--show-error", "--max-time", "5", "--include"]
        if token:
            args += ["--header", f"Authorization: Bearer {token}"]
        if body is not None:
            args += ["--header", "Content-Type: application/json", "--data-binary", json.dumps(body)]
        out = self.exec(side, *args, base + path).stdout
        headers, raw = out.split("\n\n", 1)
        return int(headers.splitlines()[0].split()[1]), headers.lower(), raw

    def get_json(self, side, path, *, base=CONTROL):
        status, _, raw = self.request(side, path, base=base)
        require(status == 200, f"{path} returned HTTP {status}")
        return json.loads(raw)

    def owner(self, side):
        return self.fixture["owners"][side]

    def build(self):
        self.bin.mkdir()
        env = dict(os.environ, GOWORK="off", GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", CGO_ENABLED="0")
        env.pop("BASHY_EXE", None)
        # Use the candidate sources, keeping all generated outputs in this run's scratch directory.
        for cwd, command in (
            (ROOT, ["sh", "scripts/go-product.sh", "build", "-o", str(self.bin / "bashy"), "./cmd/bashy"]),
            (ROOT.parent / "outpost", ["go", "build", "-o", str(self.bin / "outpost"), "./cmd/outpost"]),
            (ROOT, ["go", "test", "-c", "-o", str(self.bin / "contact-fixture"), "./tests/contact-card-e2e"]),
        ):
            run(command, cwd=cwd, env=env, timeout=300)
        cache = self.bin / "cache" / "yoke"
        cache.mkdir(parents=True)
        verbs = ("contacts", "herald", "inbox", "member", "peer", "profile")
        for verb in verbs:
            dest = self.bin / "yoke" / verb
            dest.mkdir(parents=True)
            shutil.copyfile(ROOT / "yoke" / verb / f"{verb}.bsh", dest / f"{verb}.bsh")
        run(["go", "build", "-o", str(cache) + "/", *(f"./{verb}" for verb in verbs)],
            cwd=ROOT / "yoke", env=env, timeout=300)

    def setup(self):
        self.deadline = time.monotonic() + self.options.seconds
        for network in self.networks.values():
            self.pod("network", "create", "--internal", network)
            self.created_networks.append(network)
        self.start_container(
            "control",
            ["--cap-drop=all", "--network", f"{self.networks['a']}:alias=contact-control",
             "--network", f"{self.networks['b']}:alias=contact-control",
             "--env", "CONTACT_FIXTURE_MODE=control"],
            ["/fixture/contact-fixture", "-test.run=^TestServeControl$"],
        )
        # Resolve the control fixture by address on each network, so the gate
        # does not depend on container DNS (CNI without a DNS plugin has none).
        control_ip = {
            side: self.pod("inspect", "--format",
                           "{{(index .NetworkSettings.Networks \"" + network + "\").IPAddress}}",
                           self.names["control"]).strip()
            for side, network in self.networks.items()
        }
        for side, directory in self.state.items():
            require(control_ip[side], f"control fixture has no address on network {side}")
            directory.mkdir()
            # A real host has a stable machine identity; minimal images do not.
            (directory / "machine-id").write_text(secrets.token_hex(16) + "\n")
            self.start_container(
                side,
                ["--network", self.networks[side], "--add-host", f"contact-control:{control_ip[side]}",
                 "--volume", f"{directory}:/state:Z",
                 "--volume", f"{directory / 'machine-id'}:/etc/machine-id:ro,Z",
                 "--workdir", "/state", "--env", "HOME=/state", "--env", "XDG_CONFIG_HOME=/state/config",
                 "--env", "XDG_CACHE_HOME=/state/cache", "--env", "BASHY_HOME=/state/bashy",
                 "--env", "BASHY_FLEET_DIR=/state/fleet", "--env", "BASHY_OFFLINE=1", "--env", "BASHY_ADAPTERS_ROOT=/fixture",
                 "--env", "BASHY_ADAPTER_CACHE=/fixture/cache",
                 "--env", "BASHY_FLEET_SEEDS=off", "--env", "BASHY_FORCE_AGENT_SHELL=0",
                 "--env", "BASHY_ACP=1", "--env", f"BASHY_CLOUDBOX_URL={CONTROL}",
                 "--env", "PATH=/state:/fixture:/usr/local/bin:/usr/bin:/bin",
                 "--env", "OUTPOST_BASHY_BIN=/fixture/bashy", "--env", f"OLLAMA_HOST={MODEL}",
                 "--env", "GENIE_MODEL_ID=contact-fixture", "--env", "BASHY_STEWARD_DAILY_USD=1",
                 "--env", "SSL_CERT_FILE=/state/fixture-ca.pem"],
                ["/bin/sh", "-c", "exec sleep 3600"],
            )
        self.fixture = self.wait("control fake on B", lambda: self.get_json("b", "/fixture"))
        require(self.get_json("a", "/fixture") == self.fixture, "A cannot reach the shared control fixture")
        # Trust only the fixture's self-signed certificate inside the sandbox.
        for directory in self.state.values():
            (directory / "fixture-ca.pem").write_text(self.fixture["tls_cert"])
        for side, directory in self.state.items():
            owner = self.owner(side)
            config = directory / "config" / "matrix" / "agent.json"
            config.parent.mkdir(parents=True)
            config.write_text(json.dumps({
                "agent_name": owner["host"], "server_addr": "contact-control", "server_port": 18080,
                "protocol": "websocket", "portal_url": CONTROL, "access_token": owner["token"],
                "cloudbox_ticket_pubkey": self.fixture["ticket_key"], "mesh_enabled": True,
                "mcp_bearer_token": f"fixture-mcp-{side}", "cloudbox": {
                    "host": owner["host"], "portal_url": CONTROL,
                    "token": owner["token"], "owner_email": owner["email"],
                },
            }))
        wrapper = self.state["a"] / "fixture-agent"
        wrapper.write_text(
            "#!/bin/sh\nCONTACT_FIXTURE_MODE=agent exec /fixture/contact-fixture -test.run='^TestAgent$'\n"
        )
        wrapper.chmod(0o755)
        self.exec("a", "/fixture/contact-fixture", "-test.run=^TestSeedAgents$", fixture="seed")
        invite = json.loads(self.bashy("a", "member", "add", self.owner("b")["email"], "--circle", "team", "--json"))
        self.bashy("b", "member", "accept", invite["invitation"]["id"], "--circle", "family")
        for circle, name in (("public", PUBLIC), ("team", TEAM), ("family", FAMILY)):
            self.bashy("a", "profile", "card", "set", "--circle", circle, f"display_name={name}")
        self.bashy("a", "profile", "card", "set", "--circle", "family", "phones=555-0100")
        self.bashy("a", "profile", "card", "agent", "add", "--circle", "team", "@steward",
                   "--sphere-chat", "--a2a", "https://contact-control:18443/agent-card")
        self.bashy("b", "profile", "card", "set", "--circle", "family", "display_name=B Family")
        self.bashy("b", "profile", "visibility", "members")
        status, _, raw = self.request("a", "/api/v1/profile", token=self.owner("a")["token"])
        require(status == 200, "owner profile read failed")
        self.profile = json.loads(raw)["id"]

    def view(self, side, viewer=None, profile=None, email=None):
        path = "/api/v1/profiles"
        if email is None:
            path += "/" + quote(profile or self.profile, safe="")
        else:
            path += "?" + urlencode({"email": email})
        token = self.owner(viewer)["token"] if viewer else ""
        return self.request(side, path, token=token)

    def privacy(self):
        self.bashy("a", "profile", "visibility", "private")
        for viewer in (None, "b", "observer"):
            hidden = self.view("b", viewer)
            missing = self.view("b", viewer, profile="missing")
            require(hidden[0] == missing[0] == 404 and hidden[2] == missing[2],
                    "private and unknown profile responses differ")
        for target in (self.owner("a")["email"], "missing@" + "example.invalid"):
            hidden = self.view("b", "b", email=target)
            require(hidden[0] == 404 and hidden[2] == missing[2], "email lookup broke 404 parity")
        self.bashy("a", "profile", "visibility", "members")
        require(self.view("b")[0] == 404, "anonymous viewer can read a members card")
        require(TEAM in self.view("b", "b")[2], "member cannot read the team card")
        self.bashy("a", "profile", "visibility", "public")
        status, headers, raw = self.view("b")
        require(status == 200 and PUBLIC in raw and TEAM not in raw and FAMILY not in raw,
                "anonymous viewer did not get only the public card")
        require("cache-control: private, no-store" in headers, "card can be cached")

    def circles(self):
        status, _, raw = self.view("b", "b")
        card = json.loads(raw)["card"]
        require(status == 200 and card["display_name"] == TEAM and FAMILY not in raw
                and PUBLIC not in raw and "555-0100" not in raw and "cards" not in json.loads(raw),
                "team view contains a field from another audience")
        self.bashy("a", "profile", "visibility", "members")

    def contacts(self):
        synced = self.bashy("b", "contacts", "sync", "--json")
        require(TEAM in synced and FAMILY not in synced, "sync selected the wrong card")
        vcard = self.bashy("b", "contacts", "export", "--format", "vcard")
        require("BEGIN:VCARD" in vcard and f"FN:{TEAM}" in vcard and "END:VCARD" in vcard,
                "vCard does not contain the team contact")
        require(all(value not in vcard for value in (self.owner("a")["email"], FAMILY, PUBLIC, "555-0100")),
                "vCard has an unpublished field")
        self.bashy("a", "contacts", "sync")

    def messages(self, side):
        other = "a" if side == "b" else "b"
        return json.loads(self.bashy(side, "sphere", "chat", "read", "--json", self.owner(other)["email"]))["messages"] or []

    def model_calls(self):
        return self.get_json("a", "/calls", base=MODEL) or []

    def scopes(self):
        self.background("b", "outpost", "/fixture/outpost", "start")
        self.wait("B chat service", lambda: isinstance(self.messages("b"), list))
        route = json.loads(self.bashy("b", "contacts", "reach", "--herald", "--json", self.profile))
        chat = ("sphere", "chat", "send", self.profile, QUESTION)
        task = ("herald", "send", route["herald"], "Run the fixture task", "--gate", "true", "--json")
        for args in (chat, task):
            denied = self.exec("b", "/fixture/bashy", *args, agent="b1", check=False)
            require(denied.returncode != 0 and "scope" in denied.stderr.lower(),
                    f"default agent scope was not enforced for {args[0]} {args[1]} (exit {denied.returncode}): "
                    f"{(denied.stderr or denied.stdout).strip()[-300:]}")
        require(self.get_json("b", "/task-calls") == 0, "a denied task reached the peer")
        for action in ("chat", "herald-send"):
            self.bashy("b", "contacts", "scope", "allow", "b1", action, self.profile)
        self.queued_id, state = self.bashy("b", *chat, agent="b1").strip().split()
        require(state == "queued", "chat was not queued while A was stopped")
        result = json.loads(self.bashy("b", *task, agent="b1"))
        require(result.get("text", "").strip() == "fixture task complete"
                and result["gate"]["ran"] and result["gate"]["passed"]
                and self.get_json("b", "/task-calls") == 1, "scoped task did not execute and pass its gate exactly once")
        log = json.loads(self.bashy("b", "contacts", "log", "--json"))
        require({(e["action"], e["decision"]) for e in log if e["agent"] == "b1" and e["contact"] == self.profile}
                == {(action, decision) for action in ("chat", "herald-send") for decision in ("allowed", "refused")},
                "scope decisions are missing from the audit log")

    def offline_chat(self):
        require(any(m["id"] == self.queued_id and m["status"] == "queued" for m in self.messages("b")),
                "queued message disappeared before A started")
        self.background("a", "model", "/usr/bin/env", "CONTACT_FIXTURE_MODE=model",
                        "/fixture/contact-fixture", "-test.run=^TestServeModel$")
        self.wait("A fake model", lambda: isinstance(self.model_calls(), list))
        self.background("a", "outpost", "/fixture/outpost", "start")
        self.background("a", "steward", "/fixture/bashy", "steward", "start", "--foreground",
                        "--agent", "a1", "--no-seat", "--mediator=false", "--sidecar=false", "--stop-timeout=3s")
        self.wait("A steward's card reply",
                  lambda: any(m["text"] == f"Name: {TEAM}" for m in self.messages("b")))
        self.exec("b", "/fixture/outpost", "chat", "send", "--request-id=" + self.queued_id,
                  self.owner("a")["email"], QUESTION)
        received = self.messages("a")
        require(sum(m["id"] == self.queued_id and m["text"] == QUESTION for m in received) == 1,
                "A did not retain exactly one copy of the offline chat")
        sent = self.messages("b")
        require(sum(m["id"] == self.queued_id and m["status"] == "delivered" for m in sent) == 1
                and sum(m["text"] == f"Name: {TEAM}" for m in sent) == 1,
                "offline chat was not acknowledged exactly once")
        calls = self.model_calls()
        require(len(calls) == 1 and calls[0]["external_message"] == QUESTION
                and all(FAMILY not in val and PUBLIC not in val and "555-0100" not in val
                        for val in calls[0]["allowed_responses"]),
                "steward evaluated the offline chat more than once or saw another audience")

    def steward_switch(self):
        before = self.view("b", "b")[2]
        history = self.messages("a")
        result = json.loads(self.bashy("a", "steward", "switch", "a2", "--timeout=8s", "--json", timeout=90))
        require(result.get("agent") == "a2" and result.get("previous") == "a1",
                "steward did not switch to a2")
        require(self.messages("a") == history and self.view("b", "b")[2] == before,
                "switch changed the contact card or DM history")

    def notices(self):
        return self.bashy("a", "inbox", "human", "list", "--topic", "sphere.chat", "--json")

    def outside_card(self):
        count = len(self.model_calls())
        self.bashy("b", "sphere", "chat", "send", "--to=owner", self.profile, OWNER_MESSAGE)
        self.wait("owner message notification", lambda: "New sphere message for you." in self.notices())
        self.bashy("b", "sphere", "chat", "send", self.profile, OUTSIDE)
        self.wait("out-of-card owner notification", lambda: "outside their card" in self.notices())
        calls = self.model_calls()
        require(len(calls) == count + 1 and calls[-1]["external_message"] == OUTSIDE,
                "owner-directed message started a steward turn")
        require(QUESTION in calls[-1]["external_conversation"] and f"Name: {TEAM}" in calls[-1]["external_conversation"],
                "successor lost the steward DM history")
        require([m["text"] for m in self.messages("b") if m["from"] == self.owner("a")["email"]]
                == [f"Name: {TEAM}"], "outside-card chat disclosed an additional answer")

    def ticket_refusals(self):
        token = self.owner("observer")["token"]
        path = "/api/v1/peer/chat-ticket"
        denied = self.request("b", path, token=token, body={"to": self.owner("a")["email"]})
        missing = self.request("b", path, token=token, body={"to": "missing"})
        require(denied[0] == missing[0] == 404 and denied[2] == missing[2], "non-member ticket leaked target existence")
        message = next(m for m in self.messages("b") if m["id"] == self.queued_id)
        (self.state["b"] / "probe-message.json").write_text(json.dumps(message))
        self.exec("b", "/fixture/contact-fixture", "-test.run=^TestTicketStreams$", fixture="probe", timeout=25)
        require(sum(m["id"] == self.queued_id for m in self.messages("a")) == 1,
                "a second ticket delivered a duplicate message")

    def cleanup(self):
        errors = []
        for name in reversed(self.containers):
            try:
                run(["podman", "rm", "--force", "--ignore", "--time", "0", name], timeout=30)
            except (RuntimeError, subprocess.TimeoutExpired) as exc:
                errors.append(str(exc))
        for name in reversed(self.created_networks):
            try:
                run(["podman", "network", "rm", "--force", name], timeout=30)
            except (RuntimeError, subprocess.TimeoutExpired) as exc:
                errors.append(str(exc))
        return errors


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--image", required=True)
    parser.add_argument("--evidence", required=True, type=Path)
    parser.add_argument("--seconds", type=int, default=270)
    parser.add_argument("--wait", type=int, default=100)
    options = parser.parse_args()
    if min(options.seconds, options.wait) <= 0:
        parser.error("timeouts must be positive")
    evidence = {"schema": "contact-card-sandbox-v1", "result": "fail", "steps": [
        {"name": name, "status": "blocked"} for name in STEPS
    ]}
    start = time.monotonic()
    with options.evidence.open("x", encoding="utf-8") as output:
        with tempfile.TemporaryDirectory(prefix="contact-card-") as temp:
            journey = Journey(options, Path(temp))
            checks = (
                journey.build, journey.setup, journey.privacy, journey.circles, journey.contacts, journey.scopes,
                journey.offline_chat, journey.steward_switch, journey.outside_card, journey.ticket_refusals,
            )
            try:
                for step, check in zip(evidence["steps"], checks, strict=True):
                    step["status"] = "fail"
                    stamp = time.monotonic()
                    try:
                        check()
                    finally:
                        step["seconds"] = round(time.monotonic() - stamp, 3)
                    step["status"] = "pass"
                    print(step["name"], "pass", flush=True)
                evidence["result"] = "pass"
            except (Exception, KeyboardInterrupt) as exc:
                step["error"] = str(exc) or type(exc).__name__
                print(step["name"], "fail", step["error"], flush=True)
                for side, directory in journey.state.items():
                    for log in sorted(directory.glob("*.log")):
                        with log.open("rb") as stream:
                            stream.seek(max(0, log.stat().st_size - 2500))
                            print(f"{side}/{log.name}", stream.read().decode(errors="replace"))
            finally:
                errors = journey.cleanup()
                if errors:
                    evidence["cleanup_errors"] = errors
                    evidence["result"] = "fail"
                evidence["seconds"] = round(time.monotonic() - start, 3)
                json.dump(evidence, output, indent=2)
                output.write("\n")
    return 0 if evidence["result"] == "pass" else 1


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, signal.default_int_handler)
    raise SystemExit(main())
