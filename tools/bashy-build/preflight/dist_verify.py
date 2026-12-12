"""Run Go's cache verification with the same mutable-yoke boundary as dist."""

import base64
import hashlib
import os
from pathlib import Path
import stat
import subprocess
import sys

RUNNER_FILES = {
    "external/ollama/runner_embed/ycode-runner.gz",
    "external/ollama/runner_embed/ycode-runner.sigstore.json",
}


def normalized_yoke_hash(module, version, directory):
    # Go's h1 directory hash, excluding the two files isolated_modcache
    # removes before dist stages its signed runner into the private copy.
    hashes = []
    for parent, dirs, files in os.walk(directory):
        for name in dirs + files:
            path = Path(parent) / name
            relative = path.relative_to(directory).as_posix()
            if relative in RUNNER_FILES:
                continue
            mode = path.lstat().st_mode
            if stat.S_ISDIR(mode):
                continue
            if not stat.S_ISREG(mode):
                raise ValueError(f"unexpected module cache entry: {path}")
            with path.open("rb") as stream:
                digest = hashlib.file_digest(stream, "sha256").hexdigest()
            hashes.append((relative, digest))
    listing = "".join(f"{digest}  {module}@{version}/{name}\n" for name, digest in sorted(hashes))
    return "h1:" + base64.b64encode(hashlib.sha256(listing.encode()).digest()).decode()


def main(go, bashy_source):
    # Resolve the exact module selected by Dist.prepare, even when verifying
    # another main module whose graph selects a different yoke version.
    result = subprocess.run([go, "mod", "verify"], text=True, stdout=subprocess.PIPE,
                            stderr=subprocess.STDOUT)
    if result.returncode == 0:
        print(result.stdout, end="")
        return 0
    module = "github.com/qiangli/yoke"
    pin = subprocess.run([go, "-C", bashy_source, "list", "-mod=readonly", "-m",
                          "-f", "{{.Version}}\n{{.Dir}}", module], text=True,
                         stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
    if pin.returncode == 0 and len(pin.stdout.splitlines()) == 2:
        version, location = pin.stdout.splitlines()
        changed = f"{module} {version}: dir has been modified ({location})"
        messages = result.stdout.splitlines()
        if changed in messages:
            directory = Path(location)
            cache = Path(os.environ["GOMODCACHE"])
            # Only exempt the module under the shared cache, and only when
            # removing the staged files yields the content pinned by Go.
            if directory == cache / f"{module}@{version}":
                hashes = cache / "cache/download" / module / "@v"
                expected = (hashes / f"{version}.ziphash").read_text().strip()
                if normalized_yoke_hash(module, version, directory) == expected:
                    remaining = [line for line in messages if line != changed]
                    if not remaining:
                        print("all modules verified (excluding generated yoke runner files)")
                        return 0
                    print("\n".join(remaining))
                    return result.returncode
    print(result.stdout, end="")
    return result.returncode


if __name__ == "__main__":
    sys.exit(main(*sys.argv[1:]))
