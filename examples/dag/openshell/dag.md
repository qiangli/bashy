---
name: openshell
description: Build the OpenShell binaries and sandbox images for the on-call elf.
type: dag
default: build
vars:
  OPENSHELL_CERT_DIR ?= target/openshell-certs
---

# [NVIDIA/OpenShell](https://github.com/NVIDIA/OpenShell/tree/2b9b535669d7348d109ca3193a8114eb30d53435)

Copy this file to the pinned checkout root. This builds OpenShell v0.1.12
on Linux for the on-call elf example. Install Rust with
`rustup toolchain install 1.95.0` and put `protoc` on PATH. Upstream pins
`protoc` 29.6 in `mise.toml`. The tasks below call Cargo directly.

## Tasks

### fetch
Download the dependencies from the committed lockfile.
Sources: Cargo.toml Cargo.lock rust-toolchain.toml
Effects: read, write, net
Timeout: 30m

```bash
cargo fetch --locked
```

### build
Build the five release binaries. The gateway finds the Podman driver
beside it in `target/release/`.
Requires: fetch
Sources: Cargo.toml Cargo.lock rust-toolchain.toml .cargo crates
Generates: target/release/openshell target/release/openshell-gateway target/release/openshell-driver-podman target/release/openshell-sandbox target/release/openshell-supervisor
Effects: read, write
Timeout: 1h

```bash
cargo build --release --frozen \
    -p openshell-cli -p openshell-gateway -p openshell-driver-podman \
    -p openshell-sandbox -p openshell-supervisor
```

### test
Run the `openshell-policy` library tests for fast coverage of policy parsing
and validation without starting a gateway or sandbox.
Requires: fetch
Effects: read, write
Timeout: 30m

```bash
cargo test --frozen -p openshell-policy --lib
```

### images
Build the static sandbox binary for the scratch image and stage it beside
the glibc supervisor binary. Build on Linux with a musl C toolchain and
install the Rust target with `rustup target add x86_64-unknown-linux-musl`
on x86-64 or `rustup target add aarch64-unknown-linux-musl` on ARM64.
The supervisor binary must use a glibc version compatible with the
supervisor base image. Podman may pull that base image.
Requires: build
Sources: Cargo.toml Cargo.lock rust-toolchain.toml .cargo crates deploy/docker/Dockerfile.sandbox deploy/docker/Dockerfile.supervisor target/release/openshell-supervisor
Effects: read, write, net, exec
Timeout: 1h

```bash
set -eu
case "$(uname -sm)" in
    'Linux x86_64') arch=amd64; musl_target=x86_64-unknown-linux-musl ;;
    'Linux aarch64') arch=arm64; musl_target=aarch64-unknown-linux-musl ;;
    *) printf '%s\n' 'Image builds require x86-64 or ARM64 Linux. Run `bashy dag images` there.' >&2; exit 1 ;;
esac
RUSTFLAGS="${RUSTFLAGS:+$RUSTFLAGS }-C target-feature=+crt-static" \
    cargo build --release --frozen --target "$musl_target" -p openshell-sandbox --bin openshell-sandbox
stage="deploy/docker/.build/prebuilt-binaries/$arch"
mkdir -p "$stage"
cp "target/$musl_target/release/openshell-sandbox" target/release/openshell-supervisor "$stage/"
"$BASHY" podman build --build-arg "TARGETARCH=$arch" -f deploy/docker/Dockerfile.sandbox -t openshell/sandbox:dev .
"$BASHY" podman build --build-arg "TARGETARCH=$arch" -f deploy/docker/Dockerfile.supervisor -t openshell/supervisor:dev .
```

### certs
Write certificates and the `jwt/signing.pem`, `jwt/public.pem`, and `jwt/kid`
files the gateway needs to launch a sandbox. Set `OPENSHELL_CERT_DIR` to
choose the output directory.
Requires: build
Sources: target/release/openshell-gateway
Effects: read, write
Timeout: 1m

```bash
umask 077
target/release/openshell-gateway generate-certs --output-dir "$OPENSHELL_CERT_DIR" \
    --server-san 127.0.0.1 --server-san localhost --server-san host.openshell.internal
```

### smoke
Check the Git revision for release 0.1.12. The source manifest uses `0.0.0`,
and the pinned starter can be cloned without a local tag.
Effects: read
Timeout: 1m

```bsh
~~~rs as rs
use std::process::Command;

pub fn revision() -> Result<String, String> {
    let out = Command::new("git").args(["rev-parse", "--verify", "HEAD"]).output()
        .map_err(|e| format!("Could not run Git ({e}). Put Git on PATH and run `bashy dag smoke`."))?;
    if !out.status.success() {
        return Err("Could not read Git HEAD. Run `bashy dag smoke` from the pinned checkout root.".into());
    }
    Ok(String::from_utf8_lossy(&out.stdout).trim().to_string())
}
~~~
got := rs.revision()
if [ "$got" != 2b9b535669d7348d109ca3193a8114eb30d53435 ]; then
    printf 'Git revision %s differs from the 0.1.12 pin. Run `sh starter.sh openshell openshell-v0.1.12` from the starter directory.\n' "$got" >&2
    exit 1
fi
printf '%s\n' 'OpenShell 0.1.12'
```

### run
Print the versions of the built CLI and gateway.
Requires: build
Sources: target/release/openshell target/release/openshell-gateway
Effects: read
Timeout: 1m

```bash
target/release/openshell --version && target/release/openshell-gateway --version
```
