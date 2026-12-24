#!/usr/bin/env python3
"""Run the group shaping scenario once on a claimed Linux gate lane."""
import argparse
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tarfile
import tempfile
import threading
import uuid

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
PASS = "PASS scoped group shaping"
BYPASS = "--dangerously-bypass-approvals-and-sandbox"


def signed_in(codex):
    """Refuse anything but a subscription sign-in: this run must not spend credits."""
    proc = subprocess.run([codex, "login", "status"], text=True, stdout=subprocess.PIPE,
                          stderr=subprocess.STDOUT, timeout=45)
    if proc.returncode or "ChatGPT" not in proc.stdout:
        raise RuntimeError(f"{codex} has no subscription sign-in on this host; a person signs in with: "
                           "codex login --device-auth. Then run this again, or unset GROUP_SHAPING_REAL_AGENT")


def serve_relay(relay, codex, stop, record):
    """Make each wish's edit with the real codex, in a copy that is its whole sandbox."""
    done = set()
    while not stop.wait(.5):
        for job in sorted(relay.glob("*.in")):
            if job.stem in done:
                continue
            done.add(job.stem)
            rc, out = 1, relay / (job.stem + ".out")
            log = relay / (job.stem + ".log")
            try:
                with tempfile.TemporaryDirectory(prefix="group-shaping-") as tmp:
                    with tarfile.open(job) as tar:
                        tar.extractall(tmp, filter="data")
                    args = (relay / (job.stem + ".args")).read_bytes().decode().split("\0")[:-1]
                    if args.count(BYPASS) != 1:
                        raise RuntimeError(f"the codex recipe no longer passes {BYPASS} once; update serve_relay")
                    at = args.index(BYPASS)
                    args[at:at + 1] = ["--sandbox", "workspace-write"]
                    record(f"real agent: {job.stem}: codex {' '.join(args[:-1])}")
                    with log.open("w") as stream:
                        rc = subprocess.run([codex] + args, cwd=tmp, stdin=subprocess.DEVNULL,
                                            stdout=stream, stderr=subprocess.STDOUT, timeout=400).returncode
                    with tarfile.open(out, "w") as tar:
                        for path in sorted(Path(tmp).iterdir()):
                            if path.name != ".git":
                                tar.add(path, path.name)
            except Exception as error:
                rc = rc or 1
                with log.open("a") as stream:
                    print(f"relay: {error}", file=stream)
            record(f"real agent: {job.stem}: exit {rc}\n{log.read_text()}")
            part = relay / (job.stem + ".rc.part")
            part.write_text(str(rc))
            part.rename(relay / (job.stem + ".rc"))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--evidence", type=Path, required=True, help="new raw log file")
    args = parser.parse_args()
    if sys.platform != "linux" or os.environ.get("GROUP_SHAPING_GATE") != "1":
        parser.error("run on a claimed Linux gate lane with GROUP_SHAPING_GATE=1")
    real = os.environ.get("GROUP_SHAPING_REAL_AGENT") == "1"
    codex = os.environ.get("GROUP_SHAPING_CODEX") or shutil.which("codex")
    if real:
        if not codex:
            parser.error("no codex on PATH; install it, or set GROUP_SHAPING_CODEX to the binary")
        signed_in(codex)
    lock = dict(line.split("=", 1) for line in
                (ROOT / "tools/bashy-build/image.lock").read_text().splitlines()
                if line and not line.startswith("#"))
    oci = ["bashy", "oci"]
    name = "group-shaping-" + uuid.uuid4().hex
    args.evidence.parent.mkdir(parents=True, exist_ok=True)
    with args.evidence.open("x") as log:
        def record(message):
            print(message, file=log, flush=True)
            print(message, flush=True)

        for path in (Path(__file__), HERE / "sandbox.py", HERE / "codex", ROOT / "dag.md"):
            record(f"{path.name} sha256={hashlib.sha256(path.read_bytes()).hexdigest()}")
        image = lock["base_image"]
        info = subprocess.check_output(oci + ["image", "inspect", "--format",
                                              "{{.Digest}} {{.Id}}", image], text=True, timeout=45).split()
        record(f"image {image} {' '.join(info)}")
        if len(info) != 2 or info[0] != lock["base_digest"]:
            raise RuntimeError("cached base image differs from image.lock")
        binary_dir = Path(os.environ["GROUP_SHAPING_BIN"]).resolve()
        git = shutil.which("git")
        if not git:
            raise RuntimeError("the gate lane needs a git executable; install git")
        mounts = {"/fixture": HERE, "/website": ROOT / "examples/shaping/website",
                  "/python": Path(os.environ["GROUP_SHAPING_PYTHON"]),
                  "/go": Path(subprocess.check_output(["go", "env", "GOROOT"], text=True).strip()),
                  "/tools/git": Path(git),
                  # The locked base is FROM scratch: it has no C library. Python
                  # and Git come from the lane, so their loader and libraries do too.
                  "/lib64": Path("/lib64"), "/lib/x86_64-linux-gnu": Path("/lib/x86_64-linux-gnu")}
        for tool in ("bashy", "outpost", "delegate"):
            binary = binary_dir / tool
            with binary.open("rb") as stream:
                digest = hashlib.file_digest(stream, "sha256").hexdigest()
            record(f"{tool} sha256={digest}")
            mounts["/tools/" + tool] = binary
        argv = oci + ["run", "--rm", "--name", name, "--pull=never", "--network=none",
                      "--cap-drop=all", "--security-opt=no-new-privileges", "--cpus=4",
                      "--entrypoint=/python/bin/python3", "-w", "/tmp"]
        for dest, source in mounts.items():
            argv.extend(["-v", f"{source.resolve(strict=True)}:{dest}:ro"])
        record(f"agent {'real codex' if real else 'stub'}")
        stop, server = threading.Event(), None
        relay = Path(tempfile.mkdtemp(prefix="group-shaping-relay-"))
        if real:
            relay.chmod(0o777)  # the image's user writes here
            argv.extend(["-v", f"{relay}:/relay"])
            server = threading.Thread(target=serve_relay, args=(relay, codex, stop, record))
            server.start()
        try:
            proc = subprocess.run(argv + [info[1], "-u", "/fixture/sandbox.py"],
                                  stdout=log, stderr=subprocess.STDOUT, timeout=1200 if real else 600)
            if proc.returncode or PASS not in args.evidence.read_text().splitlines():
                raise RuntimeError(f"scenario failed (exit {proc.returncode}), see {args.evidence}")
        finally:
            stop.set()
            if server:
                server.join()
            shutil.rmtree(relay, ignore_errors=True)
            subprocess.run(oci + ["rm", "-f", "--ignore", name], stdout=log,
                           stderr=subprocess.STDOUT, timeout=45, check=True)
        print(f"{PASS}; evidence {args.evidence}")


if __name__ == "__main__":
    main()
