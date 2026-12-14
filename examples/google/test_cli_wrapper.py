#!/usr/bin/env python3
"""Hermetic offline unit tests for bashy/examples/google/google.bsh."""

import base64
import email.policy
import hashlib
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
import os
import shutil
import stat
import subprocess
import sys
import tempfile
import textwrap
import threading
import unittest
from urllib.parse import unquote


SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))
GOOGLE_BSH = os.path.join(SCRIPT_DIR, "google.bsh")
REGISTER_SH = os.path.join(SCRIPT_DIR, "register.sh")
REPO_ROOT = os.path.abspath(os.path.join(SCRIPT_DIR, "..", ".."))
BASHY_BIN = os.path.join(REPO_ROOT, "bin", "bashy")


FAKE_GWS_SCRIPT = textwrap.dedent(
    """\
    #!/usr/bin/env python3
    import json
    import os
    import sys

    log_path = os.environ.get("FAKE_GWS_LOG")
    if log_path:
        entry = {
            "argv": sys.argv[1:],
            "env": {
                "GWS_ACCOUNT": os.environ.get("GWS_ACCOUNT"),
                "GOOGLE_WORKSPACE_CLI_CREDENTIALS_FILE": os.environ.get("GOOGLE_WORKSPACE_CLI_CREDENTIALS_FILE"),
                "GOOGLE_WORKSPACE_CLI_CONFIG_DIR": os.environ.get("GOOGLE_WORKSPACE_CLI_CONFIG_DIR"),
                "GOOGLE_APPLICATION_CREDENTIALS": os.environ.get("GOOGLE_APPLICATION_CREDENTIALS"),
                "GOOGLE_WORKSPACE_CLI_TOKEN": os.environ.get("GOOGLE_WORKSPACE_CLI_TOKEN"),
            },
        }
        with open(log_path, "a", encoding="utf-8") as fh:
            fh.write(json.dumps(entry) + "\\n")

    args = sys.argv[1:]

    if args[:2] == ["auth", "login"]:
        if os.environ.get("FAKE_GWS_FAIL_LOGIN") == "1":
            sys.stderr.write("login failed\\n")
            sys.exit(1)
        print(json.dumps({"status": "logged_in"}))
        sys.exit(0)

    if args[:2] == ["auth", "setup"]:
        if os.environ.get("FAKE_GWS_FAIL_SETUP") == "1":
            sys.stderr.write("setup failed\\n")
            sys.exit(1)
        print(json.dumps({"status": "setup_complete"}))
        sys.exit(0)

    if args[:2] == ["auth", "export"]:
        print(json.dumps({
            "type": "authorized_user",
            "client_id": "fake-client-id.apps.googleusercontent.com",
            "client_secret": "fake-exported-secret",
            "refresh_token": "fake-exported-refresh-token",
        }))
        sys.exit(0)

    if args[:4] == ["gmail", "users", "messages", "get"]:
        print(json.dumps({
            "id": "msg_123",
            "threadId": "thr_456",
            "snippet": "Please review the Q4 architecture doc by Friday.",
            "payload": {
                "headers": [
                    {"name": "Subject", "value": "Q4 Architecture Review"},
                    {"name": "From", "value": "bob@example.com"},
                ]
            },
        }))
        sys.exit(0)

    if args[:4] == ["gmail", "users", "messages", "list"]:
        print(json.dumps({
            "messages": [{"id": "msg_123", "threadId": "thr_456"}],
            "resultSizeEstimate": 1,
        }))
        sys.exit(0)

    if args[:4] == ["gmail", "users", "messages", "send"]:
        if os.environ.get("FAKE_GWS_FAIL_GMAIL_SEND") == "1":
            sys.stderr.write("gmail send quota exceeded\\n")
            sys.exit(1)
        print(json.dumps({"id": "sent_999", "threadId": "thr_999", "labelIds": ["SENT"]}))
        sys.exit(0)

    if args[:4] == ["gmail", "users", "drafts", "create"]:
        print(json.dumps({"id": "draft_111", "message": {"id": "msg_draft_111"}}))
        sys.exit(0)

    if args[:3] == ["calendar", "events", "list"]:
        print(json.dumps({
            "items": [{"id": "evt_1", "summary": "Team Standup"}],
        }))
        sys.exit(0)

    if args[:3] == ["calendar", "events", "insert"]:
        print(json.dumps({"id": "evt_created", "status": "confirmed"}))
        sys.exit(0)

    if args[:3] == ["calendar", "events", "patch"]:
        print(json.dumps({"id": "evt_patched", "status": "confirmed"}))
        sys.exit(0)

    if args[:3] == ["calendar", "events", "delete"]:
        print(json.dumps({"deleted": True}))
        sys.exit(0)

    if args[:3] == ["calendar", "freebusy", "query"]:
        print(json.dumps({"calendars": {"primary": {"busy": []}}}))
        sys.exit(0)

    if args[:3] == ["tasks", "tasks", "list"]:
        print(json.dumps({
            "items": [{"id": "tsk_1", "title": "Ship Google wrapper", "status": "needsAction"}],
        }))
        sys.exit(0)

    if args[:3] == ["tasks", "tasks", "insert"]:
        print(json.dumps({"id": "tsk_created", "status": "needsAction"}))
        sys.exit(0)

    if args[:3] == ["tasks", "tasks", "patch"]:
        print(json.dumps({"id": "tsk_patched", "status": "completed"}))
        sys.exit(0)

    if args[:3] == ["drive", "files", "list"]:
        print(json.dumps({
            "files": [{"id": "drv_1", "name": "notes.md", "mimeType": "text/markdown"}],
        }))
        sys.exit(0)

    if args[:3] == ["drive", "files", "create"]:
        print(json.dumps({
            "id": "drv_uploaded_777",
            "name": "uploaded.pdf",
            "webViewLink": "https://drive.google.com/file/d/drv_uploaded_777/view",
        }))
        sys.exit(0)

    print(json.dumps({"ok": True, "echo_argv": args}))
    """
)


class GoogleWrapperTest(unittest.TestCase):
    def setUp(self):
        os.chmod(GOOGLE_BSH, 0o755)
        os.chmod(REGISTER_SH, 0o755)
        self.tempdir = tempfile.TemporaryDirectory()
        self.root = self.tempdir.name
        self.config_root = os.path.join(self.root, "config")
        self.python_env = os.path.join(self.root, "venv")
        os.makedirs(os.path.join(self.python_env, "bin"))
        os.symlink(sys.executable, os.path.join(self.python_env, "bin", "python"))
        self.log_file = os.path.join(self.root, "gws_calls.jsonl")
        self.fake_gws = os.path.join(self.root, "fake-gws")
        with open(self.fake_gws, "w", encoding="utf-8") as fh:
            fh.write(FAKE_GWS_SCRIPT)
        os.chmod(self.fake_gws, 0o755)
        self.gcloud_log = os.path.join(self.root, "gcloud_calls.txt")
        self.fake_gcloud = os.path.join(self.root, "fake-gcloud")
        with open(self.fake_gcloud, "w", encoding="utf-8") as fh:
            fh.write("#!/bin/sh\necho \"$*\" >> " + self.gcloud_log + "\n")
        os.chmod(self.fake_gcloud, 0o755)

        self.cred_file = os.path.join(self.root, "authorized_user.json")
        with open(self.cred_file, "w", encoding="utf-8") as fh:
            json.dump(
                {
                    "type": "authorized_user",
                    "client_id": "test-client.apps.googleusercontent.com",
                    "client_secret": "test-secret",
                    "refresh_token": "test-refresh",
                },
                fh,
            )
        os.chmod(self.cred_file, 0o600)

    def tearDown(self):
        self.tempdir.cleanup()

    def run_wrapper(self, args, env_overrides=None, stdin_text=None):
        env = dict(os.environ)
        for k in (
            "GWS_ACCOUNT",
            "GWS_CREDENTIALS_FILE",
            "GWS_SERVICE_ACCOUNT_KEY_FILE",
            "GOOGLE_APPLICATION_CREDENTIALS",
            "GOOGLE_WORKSPACE_CLI_TOKEN",
            "BASHY_API_KEY",
            "BASHY_HOSTED",
            "BASHY_HOSTED_GOOGLE_NAMES",
        ):
            env.pop(k, None)
        env["GWS_CONFIG_ROOT"] = self.config_root
        env["GWS_BIN"] = self.fake_gws
        env["FAKE_GWS_LOG"] = self.log_file
        env["GWS_GCLOUD_BIN"] = self.fake_gcloud
        env.update(
            HOME=self.root,
            VIRTUAL_ENV=self.python_env,
            BASHY_SELF=BASHY_BIN,
            BASHY_CLOUDBOX_URL="http://127.0.0.1:1",
            BASHY_SECRETS_TOKEN="test-vault-token",
            HTTP_PROXY="http://127.0.0.1:1",
            HTTPS_PROXY="http://127.0.0.1:1",
            NO_PROXY="",
        )
        if os.path.exists(BASHY_BIN):
            env["PATH"] = os.path.dirname(BASHY_BIN) + os.pathsep + env.get("PATH", "")
        if env_overrides:
            for k, v in env_overrides.items():
                if v is None:
                    env.pop(k, None)
                else:
                    env[k] = v
        cmd = [BASHY_BIN, "--bashsharp", GOOGLE_BSH] + list(args)
        return subprocess.run(cmd, env=env, input=stdin_text, capture_output=True, text=True)

    def read_calls(self):
        if not os.path.exists(self.log_file):
            return []
        with open(self.log_file, "r", encoding="utf-8") as fh:
            return [json.loads(line) for line in fh if line.strip()]

    def auth_env(self, account="alice@example.com"):
        return {
            "GWS_ACCOUNT": account,
            "GWS_CREDENTIALS_FILE": self.cred_file,
        }

    # --- 1. Discovery & Contract ---
    def test_help_and_skill_work_without_credentials(self):
        for flag in ("--help", "--skill", "help"):
            res = self.run_wrapper([flag], env_overrides={"GWS_BIN": "/nonexistent/gws"})
            self.assertEqual(res.returncode, 0, res.stderr)
            self.assertIn("name: google", res.stdout)
            self.assertIn("Bring-Your-Own-Project (BYOP)", res.stdout)
        self.assertEqual(len(self.read_calls()), 0)

    def test_contract_emits_structured_metadata(self):
        res = self.run_wrapper(["--contract"], env_overrides={"GWS_BIN": "/nonexistent/gws"})
        self.assertEqual(res.returncode, 0, res.stderr)
        data = json.loads(res.stdout)
        self.assertEqual(data["schema"], "bashy-command-contract-v1")
        self.assertEqual(data["name"], "google")
        self.assertEqual(data["auth"]["ambient_fallback"], False)
        self.assertIn("mail-to-task", data["verbs"]["workflows"])
        self.assertIn("auth-guide", data["verbs"]["onboarding"])

    def test_register_script_installs_custom_command_and_skill(self):
        cmds_dir = os.path.join(self.root, "commands")
        skills_dir = os.path.join(self.root, "skills")
        os.makedirs(cmds_dir, exist_ok=True)
        os.makedirs(skills_dir, exist_ok=True)
        env = dict(os.environ)
        env["BASHY_COMMANDS_DIR"] = cmds_dir
        env["BASHY_SKILLS_DIR"] = skills_dir
        env["BASHY_BIN"] = BASHY_BIN
        env["PATH"] = os.path.dirname(BASHY_BIN) + os.pathsep + env.get("PATH", "")

        reg = subprocess.run([REGISTER_SH], env=env, capture_output=True, text=True)
        self.assertEqual(reg.returncode, 0, reg.stderr)

        # Invoke registered custom command through `bashy google auth-guide`
        inv = subprocess.run(
            [BASHY_BIN, "google", "auth-guide", "account=alice@example.com"],
            env=env,
            capture_output=True,
            text=True,
        )
        self.assertEqual(inv.returncode, 0, inv.stderr)
        guide = json.loads(inv.stdout)
        self.assertEqual(guide["mode"], "byop-onboarding-guide")

    # --- 2. Self-Service BYOP Onboarding ---
    def test_auth_status_uses_default_local_root(self):
        account = "local-test@example.test"
        directory = os.path.join(self.root, ".config", "bashy", "google", account)
        os.makedirs(directory)
        credential = os.path.join(directory, "credentials.json")
        shutil.copyfile(self.cred_file, credential)
        os.chmod(credential, 0o600)
        class TokenHandler(BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def do_POST(self):
                self.rfile.read(int(self.headers.get("Content-Length", "0")))
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.end_headers()
                self.wfile.write(b'{"access_token":"fake-access","scope":"https://www.googleapis.com/auth/drive.file"}')

        server = HTTPServer(("127.0.0.1", 0), TokenHandler)
        worker = threading.Thread(target=server.serve_forever, daemon=True)
        worker.start()
        self.addCleanup(server.server_close)
        self.addCleanup(worker.join)
        self.addCleanup(server.shutdown)
        status = self.run_wrapper(["auth-status", f"account={account}"], {
            "GWS_CONFIG_ROOT": None,
            "GWS_OAUTH_TOKEN_URL": f"http://127.0.0.1:{server.server_port}/token",
            "HTTP_PROXY": None,
            "HTTPS_PROXY": None,
            "NO_PROXY": "127.0.0.1,localhost",
        })
        self.assertEqual(status.returncode, 0, (status.stdout, status.stderr))
        info = json.loads(status.stdout)
        self.assertTrue(info["ready"])
        self.assertEqual(info["source"], "per_account_store")
        self.assertEqual(info["credentials_file"].replace("$HOME", self.root, 1), credential)
        self.assertEqual(info["permissions"], "0o600")

    def test_hosted_auth_status_uses_the_call_vault_listing(self):
        account = "hosted-test@example.test"
        env = {
            "BASHY_HOSTED": "1",
            "BASHY_HOSTED_GOOGLE_NAMES": f"google/{account}/credentials",
        }
        status = self.run_wrapper(["auth-status", "--vault", f"account={account}"], env)
        self.assertEqual(status.returncode, 0, (status.stdout, status.stderr))
        self.assertEqual(json.loads(status.stdout)["accounts"], [account])

    def test_auth_export_round_trips_through_vault(self):
        # Prebuild the real secrets adapter so its lazy bootstrap cannot use
        # the network once vault testing is under the deny proxy.
        adapter_cache = os.path.join(self.root, "adapters")
        adapter = os.path.join(adapter_cache, "yoke", "secret")
        os.makedirs(os.path.dirname(adapter))
        build = subprocess.run(
            ["go", "build", "-o", adapter, "./secret"],
            cwd=os.path.join(REPO_ROOT, "yoke"),
            env=dict(os.environ, GOWORK="off", GOPROXY="off", CGO_ENABLED="0"),
            capture_output=True,
            text=True,
        )
        self.assertEqual(build.returncode, 0, build.stderr)
        vault = {}
        requests = []
        blocked_egress = []
        prefix = "/api/v1/secrets"

        class VaultHandler(BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def send_json(self, doc):
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.end_headers()
                self.wfile.write(json.dumps(doc).encode())

            def do_POST(self):
                if not self.path.startswith("/"):
                    blocked_egress.append(self.path)
                if self.headers.get("Authorization") != "Bearer test-vault-token" or self.path != prefix:
                    self.send_error(403)
                    return
                record, = json.loads(self.rfile.read(int(self.headers["Content-Length"])))["secrets"]
                vault[record["name"]] = record["value"]
                self.send_json({"status": "ok"})

            def do_CONNECT(self):
                blocked_egress.append(self.path)
                self.send_error(403)

            def do_GET(self):
                requests.append(self.path)
                if not self.path.startswith("/"):
                    blocked_egress.append(self.path)
                    self.send_error(403)
                    return
                if self.headers.get("Authorization") != "Bearer test-vault-token":
                    self.send_error(403)
                    return
                if self.path == prefix:
                    self.send_json({"secrets": [{"name": name, "value": value} for name, value in vault.items()]})
                    return
                name = unquote(self.path.removeprefix(prefix + "/"))
                if name not in vault:
                    self.send_error(404)
                    return
                self.send_json({"name": name, "value": vault[name]})

        server = HTTPServer(("127.0.0.1", 0), VaultHandler)
        worker = threading.Thread(target=server.serve_forever, daemon=True)
        worker.start()
        self.addCleanup(server.server_close)
        self.addCleanup(worker.join)
        self.addCleanup(server.shutdown)
        self.addCleanup(self.assertEqual, blocked_egress, [])
        loopback = f"http://127.0.0.1:{server.server_port}"
        env = {
            "HOME": self.root,
            "VIRTUAL_ENV": self.python_env,
            "BASHY_CLOUDBOX_URL": loopback,
            "BASHY_SECRETS_TOKEN": "test-vault-token",
            "BASHY_ADAPTER_CACHE": adapter_cache,
            "BASHY_HOME": os.path.join(self.root, "bashy"),
            "XDG_CACHE_HOME": os.path.join(self.root, "cache"),
            "XDG_CONFIG_HOME": os.path.join(self.root, "xdg"),
            "GWS_CONFIG_ROOT": None,
            "HTTP_PROXY": loopback,
            "HTTPS_PROXY": loopback,
            "NO_PROXY": "",
        }
        account = "vault-test@example.test"
        path = f"google/{account}/credentials"
        missing = self.run_wrapper(["auth-status", "--vault", f"account={account}"], env)
        self.assertEqual(missing.returncode, 1, (missing.stdout, missing.stderr, requests))
        self.assertEqual(missing.stderr, "")
        self.assertEqual(json.loads(missing.stdout)["message"], f"Set vault secret {path}.")

        export_env = dict(env, GWS_CREDENTIALS_FILE=self.cred_file, GWS_ACCOUNT=account)
        refused = self.run_wrapper(["auth-export", "--to-vault", "refresh_token=synthetic"], export_env)
        self.assertEqual(refused.returncode, 2)
        self.assertEqual(json.loads(refused.stderr)["error"]["code"], "SECRET_VIA_ARGV")
        self.assertEqual(vault, {})

        exported = self.run_wrapper(["auth-export", "--to-vault"], export_env)
        self.assertEqual(exported.returncode, 0, exported.stderr)
        self.assertEqual(json.loads(exported.stdout)["vault_path"], path)
        self.assertNotIn("test-refresh", exported.stdout + exported.stderr)

        status = self.run_wrapper(["auth-status", "--vault"], dict(env, GWS_CONFIG_ROOT=self.config_root))
        self.assertEqual(status.returncode, 0, status.stderr)
        self.assertEqual(json.loads(status.stdout)["accounts"], [account])
        with open(self.cred_file, "rb") as source:
            expected = hashlib.sha256(source.read()).hexdigest()
        consumed = subprocess.run(
            [BASHY_BIN, "secret", "exec", "--stdin", path, "--", sys.executable, "-c",
             "import hashlib, sys; print(hashlib.sha256(sys.stdin.buffer.read()).hexdigest())"],
            env=dict(os.environ, **{k: v for k, v in env.items() if v is not None}),
            capture_output=True,
            text=True,
        )
        self.assertEqual(consumed.returncode, 0, (consumed.stderr, requests))
        self.assertEqual(consumed.stdout.strip(), expected)

    def test_auth_guide_emits_console_links_and_byop_rationale(self):
        res = self.run_wrapper(["auth-guide", "account=alice@example.com", "project=alice-gws-proj"])
        self.assertEqual(res.returncode, 0, res.stderr)
        guide = json.loads(res.stdout)
        self.assertEqual(guide["mode"], "byop-onboarding-guide")
        self.assertEqual(guide["account"], "alice@example.com")
        self.assertEqual(guide["project"], "alice-gws-proj")
        self.assertIn("gmail.googleapis.com", guide["required_apis"])
        self.assertIn("alice-gws-proj", guide["console_links"]["2_enable_apis"])
        self.assertEqual(len(self.read_calls()), 0)

    def test_auth_import_client_secret_and_per_account_resolution(self):
        client_secret_path = os.path.join(self.root, "client_secret.json")
        with open(client_secret_path, "w", encoding="utf-8") as fh:
            json.dump(
                {
                    "installed": {
                        "client_id": "123.apps.googleusercontent.com",
                        "client_secret": "top-secret-client",
                    }
                },
                fh,
            )

        res = self.run_wrapper(["auth-import", client_secret_path, "account=alice@example.com"])
        self.assertEqual(res.returncode, 0, res.stderr)
        out = json.loads(res.stdout)
        self.assertTrue(out["ok"])
        self.assertEqual(out["account"], "alice@example.com")
        self.assertNotIn("top-secret-client", res.stdout)

        creds_path = out["credentials_file"].replace("$HOME", self.root, 1)
        self.assertTrue(os.path.isfile(creds_path))
        mode_bits = stat.S_IMODE(os.stat(creds_path).st_mode)
        self.assertEqual(mode_bits, 0o600)

        # Verify auth-status now reports ready using per-account store (without GWS_CREDENTIALS_FILE set)
        status_res = self.run_wrapper(["auth-status", "account=alice@example.com"])
        self.assertEqual(status_res.returncode, 0, status_res.stderr)
        status_data = json.loads(status_res.stdout)
        self.assertTrue(status_data["ready"])
        self.assertEqual(status_data["source"], "per_account_store")
        self.assertTrue(status_data["mode_ok"])

        # Verify a service call succeeds using the per-account store with only GWS_ACCOUNT set
        list_res = self.run_wrapper(["gmail-list"], env_overrides={"GWS_ACCOUNT": "alice@example.com"})
        self.assertEqual(list_res.returncode, 0, list_res.stderr)

    def test_auth_import_enables_apis_in_client_project(self):
        client_secret_path = os.path.join(self.root, "client_secret.json")
        with open(client_secret_path, "w", encoding="utf-8") as fh:
            json.dump({"installed": {"client_id": "1.apps.googleusercontent.com",
                                     "client_secret": "s", "project_id": "my-proj"}}, fh)
        res = self.run_wrapper(["auth-import", client_secret_path, "account=alice@example.com"])
        self.assertEqual(res.returncode, 0, res.stderr)
        out = json.loads(res.stdout)
        self.assertEqual(out["apis"]["status"], "enabled")
        with open(self.gcloud_log, encoding="utf-8") as fh:
            line = fh.read().strip()
        self.assertEqual(line, "services enable drive.googleapis.com gmail.googleapis.com "
                               "calendar-json.googleapis.com tasks.googleapis.com --project my-proj")

        # No gcloud: never fatal, says what to run.
        res = self.run_wrapper(["auth-enable-apis", "account=alice@example.com"],
                               env_overrides={"GWS_GCLOUD_BIN": "none"})
        self.assertNotEqual(res.returncode, 0)
        out = json.loads(res.stdout)
        self.assertEqual(out["apis"]["status"], "skipped")
        self.assertIn("--project my-proj", out["apis"]["command"])

    def test_auth_import_rejects_invalid_json_structure(self):
        bad_path = os.path.join(self.root, "bad.json")
        with open(bad_path, "w", encoding="utf-8") as fh:
            json.dump({"unexpected": "object"}, fh)

        res = self.run_wrapper(["auth-import", bad_path, "account=alice@example.com"])
        self.assertEqual(res.returncode, 2)
        err = json.loads(res.stderr)
        self.assertEqual(err["error"]["code"], "INVALID_CREDENTIAL_JSON")

    # --- 3. Credential & Secret Hygiene Guards ---
    def test_missing_account_refused(self):
        res = self.run_wrapper(["gmail-list"], env_overrides={"GWS_CREDENTIALS_FILE": self.cred_file})
        self.assertEqual(res.returncode, 2)
        err = json.loads(res.stderr)
        self.assertEqual(err["error"]["code"], "MISSING_ACCOUNT")
        self.assertEqual(len(self.read_calls()), 0)

    def test_missing_credentials_refused_with_no_ambient_fallback(self):
        res = self.run_wrapper(
            ["gmail-list"],
            env_overrides={
                "GWS_ACCOUNT": "unconfigured@example.com",
                "GOOGLE_APPLICATION_CREDENTIALS": self.cred_file,
            },
        )
        self.assertEqual(res.returncode, 2)
        err = json.loads(res.stderr)
        self.assertEqual(err["error"]["code"], "MISSING_CREDENTIALS")
        self.assertEqual(len(self.read_calls()), 0)

    def test_ambiguous_credentials_refused(self):
        res = self.run_wrapper(
            ["gmail-list"],
            env_overrides={
                "GWS_ACCOUNT": "alice@example.com",
                "GWS_CREDENTIALS_FILE": self.cred_file,
                "GWS_SERVICE_ACCOUNT_KEY_FILE": self.cred_file,
            },
        )
        self.assertEqual(res.returncode, 2)
        err = json.loads(res.stderr)
        self.assertEqual(err["error"]["code"], "AMBIGUOUS_CREDENTIALS")
        self.assertEqual(len(self.read_calls()), 0)

    def test_secret_in_argv_refused_while_pagetoken_allowed(self):
        for bad_arg in (
            "access_token=ya29.secret",
            "client_secret=mysecret",
            "password=hunter2",
            'meta:={"refresh_token":"1//secret"}',
            "--api-key=secret",
        ):
            res = self.run_wrapper(["gmail-list", bad_arg], env_overrides=self.auth_env())
            self.assertEqual(res.returncode, 2, f"Expected refusal for {bad_arg}")
            err = json.loads(res.stderr)
            self.assertEqual(err["error"]["code"], "SECRET_VIA_ARGV")
        self.assertEqual(len(self.read_calls()), 0)

        # Standard pagination token key pageToken must NOT be refused as a secret
        ok_res = self.run_wrapper(["gmail-list", "pageToken=next_page_123"], env_overrides=self.auth_env())
        self.assertEqual(ok_res.returncode, 0, ok_res.stderr)
        calls = self.read_calls()
        self.assertEqual(len(calls), 1)
        params = json.loads(calls[0]["argv"][calls[0]["argv"].index("--params") + 1])
        self.assertEqual(params["pageToken"], "next_page_123")

    def test_ambient_credentials_scrubbed_on_gws_invocation(self):
        env = self.auth_env()
        env["GOOGLE_APPLICATION_CREDENTIALS"] = "/tmp/ambient-adc.json"
        env["GOOGLE_WORKSPACE_CLI_TOKEN"] = "ambient-token"
        res = self.run_wrapper(["gmail-list"], env_overrides=env)
        self.assertEqual(res.returncode, 0, res.stderr)
        call = self.read_calls()[0]
        self.assertIsNone(call["env"]["GOOGLE_APPLICATION_CREDENTIALS"])
        self.assertIsNone(call["env"]["GOOGLE_WORKSPACE_CLI_TOKEN"])
        self.assertEqual(call["env"]["GOOGLE_WORKSPACE_CLI_CREDENTIALS_FILE"], self.cred_file)

    # --- 4. Single-Service Verbs (Gmail, Calendar, Tasks, Drive) ---
    def test_gmail_send_encodes_rfc2822_message(self):
        res = self.run_wrapper(
            ["gmail-send", "to=bob@example.com", "subject=Hello Bob", "body=Test body text"],
            env_overrides=self.auth_env(),
        )
        self.assertEqual(res.returncode, 0, res.stderr)
        call = self.read_calls()[0]
        self.assertEqual(call["argv"][:4], ["gmail", "users", "messages", "send"])
        body_json = json.loads(call["argv"][call["argv"].index("--json") + 1])
        padded = body_json["raw"] + "=" * (-len(body_json["raw"]) % 4)
        decoded = base64.urlsafe_b64decode(padded).decode("utf-8")
        self.assertIn("To: bob@example.com", decoded)
        self.assertIn("Subject: Hello Bob", decoded)
        self.assertIn("Test body text", decoded)

    def test_agent_mail_round_trip(self):
        # A two-seat Gmail spool. Only messages.send puts mail into the
        # recipient's inbox. Preserve the wrapper's actual RFC 2822 bytes.
        with open(self.fake_gws, "w", encoding="utf-8") as fh:
            fh.write(textwrap.dedent("""\
                #!/usr/bin/env python3
                import base64, email, json, os, sys
                from pathlib import Path
                args = sys.argv[1:]
                assert args[:2] == ["gmail", "users"]
                params = json.loads(args[args.index("--params") + 1])
                assert params["userId"] == "me"
                spool = Path(__file__).parent
                inbox = spool / os.environ["GWS_ACCOUNT"]
                if args[2:4] == ["drafts", "create"]:
                    assert "raw" in json.loads(args[args.index("--json") + 1])["message"]
                    print(json.dumps({"id": "draft"}))
                elif args[2:4] == ["messages", "send"]:
                    raw = json.loads(args[args.index("--json") + 1])["raw"]
                    msg = email.message_from_bytes(base64.urlsafe_b64decode(raw + "==="))
                    recipient = spool / msg["To"]
                    recipient.mkdir(exist_ok=True)
                    mid = str(len(list(recipient.iterdir())))
                    (recipient / mid).write_text(raw)
                    print(json.dumps({"id": mid}))
                elif args[2:4] == ["messages", "list"]:
                    print(json.dumps({"messages": [{"id": p.name} for p in sorted(inbox.glob("*"))]}))
                else:
                    assert args[2:4] == ["messages", "get"] and params["format"] == "raw"
                    print(json.dumps({"raw": (inbox / params["id"]).read_text()}))
                """))

        def gmail(account, *args):
            result = self.run_wrapper(args, self.auth_env(account))
            self.assertEqual(result.returncode, 0, result.stderr)
            return json.loads(result.stdout)

        def local(*args, assistant=False):
            env = dict(PATH=os.environ["PATH"], HOME=self.root, BASHY_HINTS="off",
                       BASHY_HOME=os.path.join(self.root, "state"), BASHY_ADVISOR="off",
                       BASHY_PRINCIPAL="dhnt:human/fixture-owner")
            if assistant:
                env["BASHY_AGENT"] = "reader-genie"
            return subprocess.check_output([BASHY_BIN, *args], env=env, cwd=self.root, text=True)

        writer, reader = "writer@example.invalid", "reader@example.invalid"
        gateway = "https://ai.dhnt.io"
        request = json.loads(local("approve", "request", "--json", "--", "shape", "approve", "starter", "c1"))
        messages = {"Invite": gateway, "Introduction": "Meet the editor.\n" + gateway,
                    "Notice": request["id"] + "\n" + gateway}
        for subject, body in messages.items():
            fields = ["to=" + reader, "subject=" + subject, "body=" + body]
            self.assertEqual(gmail(writer, "gmail-draft", *fields)["id"], "draft")
            self.assertEqual(len(gmail(reader, "gmail-list")["messages"]), list(messages).index(subject))
            # Simulated owner's go for these exact fields.
            gmail(writer, "gmail-send", *fields)

        def receive(account):
            received = {}
            for item in gmail(account, "gmail-list")["messages"]:
                raw = gmail(account, "gmail-get", item["id"], "format=raw")["raw"]
                message = email.message_from_bytes(base64.urlsafe_b64decode(raw + "==="), policy=email.policy.default)
                received[message["Subject"]] = message.get_content().strip().replace("\r\n", "\n")
            return received

        received = receive(reader)
        self.assertEqual(received, messages)
        guide = local("connect", "--gateway", "chatgpt", "--guide", "--no-open", assistant=True)
        with open(guide.strip(), encoding="utf-8") as sheet:
            self.assertIn(received["Invite"] + "/mcp", sheet.read())

        # Mail is a notification only. Resolve the ID in the reader's local
        # queue and take the token from there, never from the email.
        rid = received["Notice"].splitlines()[0]
        gmail(reader, "gmail-send", "to=" + writer, "subject=Re: Notice", "body=approve " + rid)
        self.assertEqual(receive(writer)["Re: Notice"], "approve " + rid)
        pending = json.loads(local("approve", "show", rid, "--json", assistant=True))
        self.assertEqual(pending["state"], "pending")
        self.assertEqual(pending["argv"], ["shape", "approve", "starter", "c1"])
        local("approve", "delegate", "--to", "reader-genie", "--kind", "approval")
        local("approve", "allow", rid, "--token", pending["token"], "--json", assistant=True)
        decided = json.loads(local("approve", "show", rid, "--json"))
        self.assertEqual(decided["state"], "allow")
        self.assertEqual(decided["decision"]["by"], "reader-genie")
        self.assertEqual(decided["decision"]["via"], "delegate")

    def test_calendar_create_shapes_times_and_attendees(self):
        res = self.run_wrapper(
            [
                "calendar-create",
                "summary=Architecture Sync",
                "start=2026-11-10T10:00:00-08:00",
                "end=2026-11-10T10:30:00-08:00",
                'attendees:=["bob@example.com","carol@example.com"]',
            ],
            env_overrides=self.auth_env(),
        )
        self.assertEqual(res.returncode, 0, res.stderr)
        call = self.read_calls()[0]
        self.assertEqual(call["argv"][:3], ["calendar", "events", "insert"])
        body_json = json.loads(call["argv"][call["argv"].index("--json") + 1])
        self.assertEqual(body_json["summary"], "Architecture Sync")
        self.assertEqual(body_json["start"], {"dateTime": "2026-11-10T10:00:00-08:00"})
        self.assertEqual(
            body_json["attendees"],
            [{"email": "bob@example.com"}, {"email": "carol@example.com"}],
        )

    def test_tasks_create_and_complete(self):
        res1 = self.run_wrapper(
            ["tasks-create", "title=Write unit tests", "due=2026-11-12T00:00:00Z"],
            env_overrides=self.auth_env(),
        )
        self.assertEqual(res1.returncode, 0, res1.stderr)
        res2 = self.run_wrapper(["tasks-complete", "tsk_123"], env_overrides=self.auth_env())
        self.assertEqual(res2.returncode, 0, res2.stderr)

        calls = self.read_calls()
        self.assertEqual(len(calls), 2)
        self.assertEqual(calls[0]["argv"][:3], ["tasks", "tasks", "insert"])
        self.assertEqual(calls[1]["argv"][:3], ["tasks", "tasks", "patch"])
        patch_body = json.loads(calls[1]["argv"][calls[1]["argv"].index("--json") + 1])
        self.assertEqual(patch_body, {"status": "completed"})

    def test_youtube_upload_dry_run_plans_without_network(self):
        video = os.path.join(self.root, "demo.mp4")
        with open(video, "wb") as fh:
            fh.write(b"\x00\x00\x00\x18ftypmp42")
        res = self.run_wrapper(
            ["youtube-upload", video, "title=Hello World demo", "privacy=unlisted", "tags=shaping,bashy", "--dry-run"],
            env_overrides=self.auth_env(),
        )
        self.assertEqual(res.returncode, 0, res.stderr)
        plan = json.loads(res.stdout)
        self.assertTrue(plan["dry_run"])
        self.assertEqual(plan["metadata"]["status"]["privacyStatus"], "unlisted")
        self.assertEqual(plan["metadata"]["snippet"]["tags"], ["shaping", "bashy"])
        self.assertIn("youtube.upload", plan["needs"]["grant_scope"])
        self.assertIn("slot=youtube", plan["needs"]["grant_scope"])
        self.assertNotIn("drive.file", plan["needs"]["grant_scope"])
        self.assertIn(plan["account"], plan["needs"]["grant_scope"])
        self.assertEqual(len(self.read_calls()), 0)

        bad = self.run_wrapper(["youtube-upload", video, "privacy=everyone", "--dry-run"], env_overrides=self.auth_env())
        self.assertEqual(bad.returncode, 2)
        self.assertEqual(json.loads(next(l for l in bad.stderr.splitlines() if '"error"' in l))["error"]["code"], "USAGE")
        missing = self.run_wrapper(["youtube-upload", os.path.join(self.root, "nope.mp4"), "--dry-run"], env_overrides=self.auth_env())
        self.assertEqual(json.loads(next(l for l in missing.stderr.splitlines() if '"error"' in l))["error"]["code"], "NOT_FOUND")

    def test_youtube_slot_refresh_status_and_upload_are_hermetic(self):
        """The slot is probed, expired grants refuse cleanly, and uploads expose channelId."""
        calls = []

        class YouTubeHandler(BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def send_json(self, status, doc, headers=None):
                self.send_response(status)
                self.send_header("Content-Type", "application/json")
                for key, value in (headers or {}).items():
                    self.send_header(key, value)
                self.end_headers()
                self.wfile.write(json.dumps(doc).encode())

            def do_POST(self):
                body = self.rfile.read(int(self.headers.get("Content-Length", "0")))
                calls.append(("POST", self.path, body))
                if self.path == "/token":
                    if b"refresh_token=expired" in body:
                        self.send_json(400, {"error": "invalid_grant"})
                    else:
                        self.send_json(200, {"access_token": "fake-access", "scope": "https://www.googleapis.com/auth/youtube.upload"})
                    return
                if self.path == "/upload":
                    self.send_json(200, {}, {"Location": f"http://127.0.0.1:{self.server.server_port}/session"})
                    return
                self.send_error(404)

            def do_PUT(self):
                calls.append(("PUT", self.path, self.rfile.read(int(self.headers.get("Content-Length", "0")))))
                if self.path == "/session":
                    self.send_json(200, {"id": "video_123", "channelId": "channel_456"})
                    return
                self.send_error(404)

        server = HTTPServer(("127.0.0.1", 0), YouTubeHandler)
        worker = threading.Thread(target=server.serve_forever, daemon=True)
        worker.start()
        self.addCleanup(server.server_close)
        self.addCleanup(worker.join)
        self.addCleanup(server.shutdown)
        endpoint = f"http://127.0.0.1:{server.server_port}"
        account = "alice@example.com"
        slot_dir = os.path.join(self.config_root, account, "slots", "youtube")
        os.makedirs(slot_dir)
        slot_credential = os.path.join(slot_dir, "credentials.json")
        shutil.copyfile(self.cred_file, slot_credential)
        os.chmod(slot_credential, 0o600)
        env = {
            "GWS_ACCOUNT": account,
            "GWS_CREDENTIALS_FILE": self.cred_file,
            "GWS_OAUTH_TOKEN_URL": endpoint + "/token",
            "GWS_OAUTH_TOKENINFO_URL": endpoint + "/tokeninfo",
            "GWS_YOUTUBE_UPLOAD_URL": endpoint + "/upload",
            "HTTP_PROXY": None,
            "HTTPS_PROXY": None,
            "NO_PROXY": "127.0.0.1,localhost",
        }

        status = self.run_wrapper(["auth-status", f"account={account}", "slot=youtube"], env)
        self.assertEqual(status.returncode, 0, (status.stdout, status.stderr))
        status_doc = json.loads(status.stdout)
        self.assertEqual(status_doc["slot"], "youtube")
        self.assertEqual(status_doc["granted_scopes"], ["https://www.googleapis.com/auth/youtube.upload"])
        self.assertNotIn("fake-access", status.stdout + status.stderr)

        video = os.path.join(self.root, "demo.mp4")
        with open(video, "wb") as fh:
            fh.write(b"fake video")
        uploaded = self.run_wrapper(["youtube-upload", video, "title=Demo", f"account={account}"], env)
        self.assertEqual(uploaded.returncode, 0, uploaded.stderr)
        self.assertEqual(json.loads(uploaded.stdout)["channelId"], "channel_456")
        self.assertEqual([call[:2] for call in calls], [("POST", "/token"), ("POST", "/token"), ("POST", "/upload"), ("PUT", "/session")])

        with open(slot_credential, "r+", encoding="utf-8") as fh:
            credential = json.load(fh)
            credential["refresh_token"] = "expired"
            fh.seek(0)
            json.dump(credential, fh)
            fh.truncate()
        refused = self.run_wrapper(["youtube-upload", video, "title=Demo", f"account={account}"], env)
        self.assertEqual(refused.returncode, 2)
        refusal = json.loads(refused.stderr)["error"]
        self.assertEqual(refusal["code"], "YOUTUBE_REFUSED")
        self.assertEqual(refusal["reason"], "reauth_required")
        self.assertEqual(refusal["fix"]["grant_scope"], "bashy google auth-login account=alice@example.com slot=youtube scopes=https://www.googleapis.com/auth/youtube.upload")

    def test_drive_upload_validates_bounds_and_media_type(self):
        # 1. Unsupported extension/media type refused before spawning gws
        exe_path = os.path.join(self.root, "payload.bin")
        with open(exe_path, "wb") as fh:
            fh.write(b"binary data")
        res_bad_mime = self.run_wrapper(["drive-upload", exe_path], env_overrides=self.auth_env())
        self.assertEqual(res_bad_mime.returncode, 2)
        self.assertEqual(json.loads(res_bad_mime.stderr)["error"]["code"], "UNSUPPORTED_MEDIA_TYPE")

        # 2. Empty file refused
        empty_pdf = os.path.join(self.root, "empty.pdf")
        open(empty_pdf, "wb").close()
        res_empty = self.run_wrapper(["drive-upload", empty_pdf], env_overrides=self.auth_env())
        self.assertEqual(res_empty.returncode, 2)
        self.assertEqual(json.loads(res_empty.stderr)["error"]["code"], "UPLOAD_EMPTY_FILE")
        self.assertEqual(len(self.read_calls()), 0)

        # 3. File over 25 MiB refused with UPLOAD_TOO_LARGE
        oversized_pdf = os.path.join(self.root, "huge.pdf")
        with open(oversized_pdf, "wb") as fh:
            fh.seek(25 * 1024 * 1024)
            fh.write(b"x")
        res_huge = self.run_wrapper(["drive-upload", oversized_pdf], env_overrides=self.auth_env())
        self.assertEqual(res_huge.returncode, 2)
        self.assertEqual(json.loads(res_huge.stderr)["error"]["code"], "UPLOAD_TOO_LARGE")
        self.assertEqual(len(self.read_calls()), 0)

        # 4. Valid PDF upload succeeds
        valid_pdf = os.path.join(self.root, "report.pdf")
        with open(valid_pdf, "wb") as fh:
            fh.write(b"%PDF-1.4 sample content")
        res_ok = self.run_wrapper(
            ["drive-upload", valid_pdf, "name=Q4-Report.pdf", "parent=folder_abc"],
            env_overrides=self.auth_env(),
        )
        self.assertEqual(res_ok.returncode, 0, res_ok.stderr)
        call = self.read_calls()[0]
        self.assertEqual(call["argv"][:4], ["drive", "files", "create", "--upload"])
        meta = json.loads(call["argv"][call["argv"].index("--json") + 1])
        self.assertEqual(meta["name"], "Q4-Report.pdf")
        self.assertEqual(meta["parents"], ["folder_abc"])
        self.assertEqual(meta["mimeType"], "application/pdf")

    def test_dry_run_previews_without_calling_gws(self):
        for args in (
            ["auth-setup", "account=alice@example.com", "project=my-proj", "--dry-run"],
            ["gmail-send", "to=bob@example.com", "subject=Hi", "body=Test", "--dry-run"],
            [
                "calendar-create",
                "summary=Sync",
                "start=2026-11-10T10:00:00Z",
                "end=2026-11-10T10:30:00Z",
                "--dry-run",
            ],
            ["tasks-create", "title=Todo item", "--dry-run"],
            ["drive-mkdir", "Reports", "parent=folder_1", "--dry-run"],
        ):
            res = self.run_wrapper(args, env_overrides=self.auth_env())
            self.assertEqual(res.returncode, 0, res.stderr)
            out = json.loads(res.stdout)
            self.assertTrue(out["dry_run"])
        self.assertEqual(len(self.read_calls()), 0)

    # --- 5. Composed Multi-Service Workflows ---
    def test_mail_to_task_links_gmail_message_into_task(self):
        res = self.run_wrapper(
            ["mail-to-task", "msg_123", "due=2026-11-15T00:00:00Z", "notes=High priority"],
            env_overrides=self.auth_env(),
        )
        self.assertEqual(res.returncode, 0, res.stderr)
        out = json.loads(res.stdout)
        self.assertTrue(out["ok"])
        self.assertEqual(out["workflow"], "mail-to-task")
        self.assertEqual(out["source_message"]["subject"], "Q4 Architecture Review")
        self.assertEqual(out["task"]["id"], "tsk_created")

        calls = self.read_calls()
        self.assertEqual(len(calls), 2)
        self.assertEqual(calls[0]["argv"][:4], ["gmail", "users", "messages", "get"])
        self.assertEqual(calls[1]["argv"][:3], ["tasks", "tasks", "insert"])
        task_body = json.loads(calls[1]["argv"][calls[1]["argv"].index("--json") + 1])
        self.assertEqual(task_body["title"], "[Email] Q4 Architecture Review")
        self.assertIn("gmail_message_id: msg_123", task_body["notes"])

    def test_deletes_require_confirm(self):
        env = self.auth_env()
        for argv in (["calendar-delete", "evt_1"], ["tasks-delete", "tsk_1"],
                     ["raw", "drive", "files", "delete", "fileId=drv_1"]):
            res = self.run_wrapper(argv, env_overrides=env)
            self.assertNotEqual(res.returncode, 0, argv)
            self.assertEqual(json.loads(res.stderr)["error"]["code"], "CONFIRM_REQUIRED", argv)
        self.assertEqual(self.read_calls(), [])
        res = self.run_wrapper(["calendar-delete", "evt_1", "confirm=yes"], env_overrides=env)
        self.assertEqual(res.returncode, 0, res.stderr)
        res = self.run_wrapper(["tasks-delete", "tsk_1", "--dry-run"], env_overrides=env)
        self.assertEqual(res.returncode, 0, res.stderr)
        calls = self.read_calls()
        self.assertEqual(len(calls), 1)
        self.assertNotIn("confirm", calls[0]["argv"][-1])

    def test_drive_share_mail_reports_partial_mutation_without_retry(self):
        doc_path = os.path.join(self.root, "brief.md")
        with open(doc_path, "w", encoding="utf-8") as fh:
            fh.write("# Sprint Brief\n")

        env = self.auth_env()
        env["FAKE_GWS_FAIL_GMAIL_SEND"] = "1"
        res = self.run_wrapper(
            ["drive-share-mail", doc_path, "to=bob@example.com", "subject=Brief"],
            env_overrides=env,
        )
        self.assertNotEqual(res.returncode, 0)
        err = json.loads(res.stderr)["error"]
        self.assertEqual(err["code"], "PARTIAL_WORKFLOW_FAILURE")
        self.assertEqual(err["completed_step"], "drive-upload")
        self.assertEqual(err["failed_step"], "gmail-send")
        self.assertFalse(err["retry_safe"])
        self.assertEqual(err["partial_result"]["drive_file"]["id"], "drv_uploaded_777")

        # Ensure upload was only called ONCE (never retried)
        calls = self.read_calls()
        upload_calls = [c for c in calls if c["argv"][:3] == ["drive", "files", "create"] and "--upload" in c["argv"]]
        self.assertEqual(len(upload_calls), 1)

    def test_agenda_combines_calendar_tasks_and_gmail(self):
        res = self.run_wrapper(["agenda", "maxResults:=5"], env_overrides=self.auth_env())
        self.assertEqual(res.returncode, 0, res.stderr)
        out = json.loads(res.stdout)
        self.assertTrue(out["ok"])
        self.assertEqual(out["workflow"], "agenda")
        self.assertEqual(len(out["calendar_events"]), 1)
        self.assertEqual(len(out["tasks"]), 1)
        self.assertEqual(len(out["messages"]), 1)


if __name__ == "__main__":
    unittest.main()
