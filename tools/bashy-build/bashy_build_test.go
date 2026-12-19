package bashybuild_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func parseKeyValues(t *testing.T, text string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("malformed lock line: %q", line)
		}
		out[k] = v
	}
	return out
}

func TestImageLockAndContainerfileConsistency(t *testing.T) {
	lockBytes, err := os.ReadFile("image.lock")
	if err != nil {
		t.Fatalf("read image.lock: %v", err)
	}
	kv := parseKeyValues(t, string(lockBytes))

	if got := kv["go_version"]; got != "1.27.5" {
		t.Fatalf("image.lock go_version = %q, want 1.27.5", got)
	}
	hex64 := regexp.MustCompile(`^[0-9a-f]{64}$`)
	for _, k := range []string{"go_source_sha256", "go_sha256_amd64", "go_sha256_arm64", "zig_sha256_amd64", "bashy_sha256"} {
		if !hex64.MatchString(kv[k]) {
			t.Fatalf("image.lock %s = %q, want 64-char lowercase hex", k, kv[k])
		}
	}
	// Must not retain the retired go1.27.2 archive digests.
	if kv["go_sha256_amd64"] == "ecbadb99091a3f46e31f5f934b068b1864eafa7995211b39eaddf76996045fe5" {
		t.Fatal("image.lock go_sha256_amd64 still holds the go1.27.2 checksum")
	}
	if kv["go_sha256_arm64"] == "94f3e30b8e374bc285e7dadc11e0865726b9bc6e85b841ccceaabc0214c6b7c8" {
		t.Fatal("image.lock go_sha256_arm64 still holds the go1.27.2 checksum")
	}
	for _, k := range []string{"bashy_version", "previous_version", "built_with_digest", "base_image", "base_digest", "image", "image_digest"} {
		if kv[k] == "" {
			t.Fatalf("image.lock %s is empty", k)
		}
	}
	if !strings.HasPrefix(kv["image_digest"], "sha256:") || len(kv["image_digest"]) != len("sha256:")+64 {
		t.Fatalf("image.lock image_digest = %q, want sha256:<64hex>", kv["image_digest"])
	}
	shortDigest := strings.TrimPrefix(kv["image_digest"], "sha256:")[:12]
	if !strings.HasSuffix(kv["image"], "-"+shortDigest) {
		t.Fatalf("image.lock image %q does not end with digest suffix -%s", kv["image"], shortDigest)
	}
	if !strings.Contains(kv["image"], "-go"+kv["go_version"]+"-") {
		t.Fatalf("image.lock image %q does not carry -go%s-", kv["image"], kv["go_version"])
	}

	cfBytes, err := os.ReadFile("Containerfile")
	if err != nil {
		t.Fatalf("read Containerfile: %v", err)
	}
	cf := string(cfBytes)
	for _, want := range []string{
		"ARG GO_VERSION=" + kv["go_version"],
		"ARG GO_SHA256_AMD64=" + kv["go_sha256_amd64"],
		"ARG GO_SHA256_ARM64=" + kv["go_sha256_arm64"],
		"ARG ZIG_VERSION=" + kv["zig_version"],
		"ARG ZIG_SHA256_AMD64=" + kv["zig_sha256_amd64"],
		"BASHY_GO_VERSION=${GO_VERSION}",
		"BASHY_ADAPTER_CACHE=/var/cache/bashy-build/adapters",
		".binmgr-tree-complete",
	} {
		if !strings.Contains(cf, want) {
			t.Fatalf("Containerfile missing %q", want)
		}
	}
}

func TestRunShVerifiesDigestAndCreatesAdapterCache(t *testing.T) {
	tmp := t.TempDir()
	srcDir := filepath.Join(tmp, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	lockFile := filepath.Join(tmp, "image.lock")
	wantDigest := "sha256:" + strings.Repeat("a", 64)
	lockContent := fmt.Sprintf("image=localhost/bashy-build:v1.0.0-test-go1.27.4-aaaaaaaaaaaa\nimage_digest=%s\n", wantDigest)
	if err := os.WriteFile(lockFile, []byte(lockContent), 0o644); err != nil {
		t.Fatal(err)
	}

	ociLog := filepath.Join(tmp, "oci.log")
	stubOCI := filepath.Join(tmp, "fake-oci.sh")
	stubScript := `#!/bin/sh
set -eu
printf '%s\n' "$*" >> "$FAKE_OCI_LOG"
case "$1 ${2-}" in
  "image inspect")
    printf '%s\n' "$FAKE_OCI_DIGEST"
    ;;
  "volume exists")
    exit 0
    ;;
  "run --rm")
    exit "${FAKE_OCI_RUN_STATUS:-0}"
    ;;
esac
`
	if err := os.WriteFile(stubOCI, []byte(stubScript), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Mismatched digest must fail closed before running the container.
	badCmd := exec.Command("/bin/sh", "run.sh", srcDir, "--", "echo hi")
	badCmd.Env = append(os.Environ(),
		"BASHY_BUILD_LOCK="+lockFile,
		"BASHY_OCI="+stubOCI,
		"FAKE_OCI_LOG="+ociLog,
		"FAKE_OCI_DIGEST=sha256:"+strings.Repeat("b", 64),
	)
	if out, err := badCmd.CombinedOutput(); err == nil {
		t.Fatalf("expected digest mismatch failure, got success: %s", out)
	} else if !strings.Contains(string(out), "lock says") {
		t.Fatalf("unexpected mismatch error: %s", out)
	}

	// 2. Matching digest runs with --init, BASHY_BUILD_RUN=1, and adapter cache dir creation.
	_ = os.Remove(ociLog)
	okCmd := exec.Command("/bin/sh", "run.sh", srcDir, "--", "echo ok")
	okCmd.Env = append(os.Environ(),
		"BASHY_BUILD_LOCK="+lockFile,
		"BASHY_OCI="+stubOCI,
		"FAKE_OCI_LOG="+ociLog,
		"FAKE_OCI_DIGEST="+wantDigest,
	)
	if out, err := okCmd.CombinedOutput(); err != nil {
		t.Fatalf("run.sh failed: %v\n%s", err, out)
	}
	logged, err := os.ReadFile(ociLog)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--init", "BASHY_BUILD_RUN=1", "BASHY_ADAPTER_CACHE", "echo ok"} {
		if !strings.Contains(string(logged), want) {
			t.Fatalf("oci log missing %q:\n%s", want, logged)
		}
	}
	if strings.Contains(string(logged), "--network=none") {
		t.Fatalf("an unsealed run disabled the network:\n%s", logged)
	}

	// 3. The runner is the dag.md target: the same run through bashy dag,
	// sealed, from the checkout root. The container's exit status is not
	// bashy dag's (always 1 on failure); it is written to the status file,
	// and run.sh returns it.
	_ = os.Remove(ociLog)
	statusFile := filepath.Join(tmp, "status")
	dagCmd := exec.Command(bashyBin(t), "dag", "--quiet", "--no-journal", "image-run", "RUN_SRC="+srcDir, "RUN_CMD=exit 23")
	dagCmd.Dir = repoRoot(t)
	dagCmd.Env = append(os.Environ(),
		"BASHY_BUILD_LOCK="+lockFile,
		"BASHY_OCI="+stubOCI,
		"FAKE_OCI_LOG="+ociLog,
		"FAKE_OCI_DIGEST="+wantDigest,
		"FAKE_OCI_RUN_STATUS=23",
		"BASHY_BUILD_OFFLINE=1",
		"BASHY_BUILD_CPUS=3",
		"BASHY_BUILD_STATUS_FILE="+statusFile,
	)
	if out, err := dagCmd.CombinedOutput(); err == nil {
		t.Fatalf("bashy dag image-run hid the container's failure:\n%s", out)
	}
	if got, err := os.ReadFile(statusFile); err != nil || strings.TrimSpace(string(got)) != "23" {
		t.Fatalf("status file = %q, %v; want 23", got, err)
	}
	logged, err = os.ReadFile(ociLog)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"run --rm --init --pull=never",
		"/src:/work:U -w /work -e BASHY_BUILD_RUN=1",
		"--network=none -e BASHY_OFFLINE=1 -e GOTOOLCHAIN=local -e GOPROXY=off",
		"--cpus 3 -e GOFLAGS=-p=3",
		"--entrypoint /bin/sh localhost/bashy-build:v1.0.0-test-go1.27.4-aaaaaaaaaaaa -c",
		"&& exit 23",
	} {
		if !strings.Contains(string(logged), want) {
			t.Fatalf("oci log missing %q:\n%s", want, logged)
		}
	}
	shCmd := exec.Command("/bin/sh", "run.sh", srcDir, "--", "exit 23")
	shCmd.Env = append(os.Environ(),
		"BASHY_BUILD_LOCK="+lockFile,
		"BASHY_OCI="+stubOCI,
		"FAKE_OCI_LOG="+ociLog,
		"FAKE_OCI_DIGEST="+wantDigest,
		"FAKE_OCI_RUN_STATUS=23",
	)
	var exit *exec.ExitError
	if out, err := shCmd.CombinedOutput(); !errors.As(err, &exit) || exit.ExitCode() != 23 {
		t.Fatalf("run.sh returned %v, want the container's exit status 23:\n%s", err, out)
	}

	// 4. Usage: both operands are required.
	usageCmd := exec.Command(bashyBin(t), "dag", "--quiet", "--no-journal", "image-run", "RUN_SRC="+srcDir)
	usageCmd.Dir = repoRoot(t)
	usageCmd.Env = append(os.Environ(), "BASHY_BUILD_LOCK="+lockFile, "BASHY_OCI="+stubOCI, "FAKE_OCI_LOG="+ociLog, "RUN_CMD=")
	if out, err := usageCmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "usage: bashy dag image-run") {
		t.Fatalf("image-run without RUN_CMD: %v\n%s", err, out)
	}
}

// bashyBin is the bashy that runs the dag targets under test: the release
// drivers are dag.md targets, so the tests need the product on PATH (as the
// script drivers they replace did).
func bashyBin(t *testing.T) string {
	t.Helper()
	path, err := exec.LookPath("bashy")
	if err != nil {
		t.Fatalf("bashy is required on PATH to run the dag.md release targets: %v", err)
	}
	return path
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// dagTarget returns the text of one dag.md target, heading to next heading.
func dagTarget(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("../../dag.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(data), "\n### "+name+"\n")
	if !ok {
		t.Fatalf("dag.md has no target %s", name)
	}
	body, _, _ := strings.Cut(rest, "\n### ")
	return body
}

func makeFakeGoTarball(t *testing.T, version string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	script := []byte("#!/bin/sh\necho \"go version go" + version + " linux/amd64\"\n")
	hdr := &tar.Header{
		Name: "go/bin/go",
		Mode: 0o755,
		Size: int64(len(script)),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(script); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func TestBuildShRollStagesGoToolchainAcrossVersionBump(t *testing.T) {
	tmp := t.TempDir()
	preflight := filepath.Join(tmp, "preflight")
	if err := os.WriteFile(preflight, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	dlDir := filepath.Join(tmp, "dl")
	if err := os.MkdirAll(dlDir, 0o755); err != nil {
		t.Fatal(err)
	}
	tgz, sumHex := makeFakeGoTarball(t, "1.27.4")
	if err := os.WriteFile(filepath.Join(dlDir, "go1.27.4.src.tar.gz"), tgz, 0644); err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"amd64", "arm64"} {
		if err := os.WriteFile(filepath.Join(dlDir, "go1.27.4.linux-"+arch+".tar.gz"), tgz, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	zigDir := filepath.Join(dlDir, "0.16.0")
	if err := os.MkdirAll(zigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	zigTgz, zigSum := makeFakeGoTarball(t, "zig")
	if err := os.WriteFile(filepath.Join(zigDir, "zig-x86_64-linux-0.16.0.tar.xz"), zigTgz, 0o644); err != nil {
		t.Fatal(err)
	}

	sources := filepath.Join(tmp, "sources")
	for _, repo := range []string{"bashy", "coreutils", "sh", "readline"} {
		dir := filepath.Join(sources, repo)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/"+repo+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commitsTxt := "bashy_commit=1111111111111111111111111111111111111111\ncoreutils_commit=2222222222222222222222222222222222222222\n"
	if err := os.WriteFile(filepath.Join(sources, "commits.txt"), []byte(commitsTxt), 0o644); err != nil {
		t.Fatal(err)
	}

	prevDigest := "sha256:" + strings.Repeat("1", 64)
	baseDigest := "sha256:" + strings.Repeat("2", 64)
	newDigest := "sha256:333333333333" + strings.Repeat("4", 52)

	writeLock := func(path, amdSum, armSum string) {
		lock := fmt.Sprintf(
			"bashy_version=v1.0.0-rc.37\nprevious_version=v1.0.0-rc.37\ngo_version=1.27.4\ngo_source_sha256=%s\ngo_sha256_amd64=%s\ngo_sha256_arm64=%s\nzig_version=0.16.0\nzig_sha256_amd64=%s\nimage=localhost/bashy-build:v1.0.0-rc.37-go1.27.2-111111111111\nimage_digest=%s\n",
			sumHex, amdSum, armSum, zigSum, prevDigest,
		)
		if err := os.WriteFile(path, []byte(lock), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	binCache := filepath.Join(tmp, "bin-cache")
	stubBashy := filepath.Join(tmp, "fake-container-bashy.sh")
	stubBashyScript := `#!/bin/sh
set -eu
if [ "${1-}" = "-c" ]; then
  shift
  cmd=$1
  exec /bin/sh -c "$cmd"
fi
if [ "${1-}" = "dag" ] && [ "${2-}" = "build-bashy-scratch" ]; then
  # Verify make is shadowed, GOWORK=off, BASHY_GO_VERSION=1.27.4, and staged go1.27.4 is on PATH.
  if make >/dev/null 2>&1; then
    echo "make was not shadowed" >&2
    exit 1
  fi
  [ "${GOWORK-}" = "off" ] || { echo "GOWORK=${GOWORK-}, want off" >&2; exit 1; }
  [ "${BASHY_GO_VERSION-}" = "1.27.4" ] || { echo "BASHY_GO_VERSION=${BASHY_GO_VERSION-}, want 1.27.4" >&2; exit 1; }
  ver=$(go version)
  case "$ver" in
    *"go1.27.4"*) ;;
    *) echo "unexpected go on PATH: $ver" >&2; exit 1 ;;
  esac
  [ -f "$BASHY_BIN_CACHE/go/1.27.4/.binmgr-tree-complete" ] || { echo "missing .binmgr-tree-complete" >&2; exit 1; }
  mkdir -p bin/scratch
  printf '#!/bin/sh\necho built-bashy-%s-%s\n' "${VERSION-}" "${BUILD_ID-}" > bin/scratch/bashy-linux-image
  chmod +x bin/scratch/bashy-linux-image
  exit 0
fi
exit 1
`
	if err := os.WriteFile(stubBashy, []byte(stubBashyScript), 0o755); err != nil {
		t.Fatal(err)
	}

	ociLog := filepath.Join(tmp, "build-oci.log")
	stubOCI := filepath.Join(tmp, "fake-build-oci.sh")
	stubOCIScript := fmt.Sprintf(`#!/bin/sh
set -eu
printf 'OCI: %%s\n' "$*" >> %q
case "$1 ${2-}" in
  "image inspect")
    target=${5-}
    case "$target" in
      *rc.37*) printf '%%s\n' %q ;;
      *bashy-base:*) printf '%%s\n' %q ;;
      *) printf '%%s\n' %q ;;
    esac
    ;;
  "volume exists")
    exit 0
    ;;
  "build -t")
    exit 0
    ;;
  "tag "*)
    exit 0
    ;;
  "run --rm")
    # Distinguish smoke check (-c 'bashy --version ...') from run.sh (--init ... /usr/bin/dash).
    case "$*" in
      *--entrypoint*)
        # Extract the final shell command argument and execute it locally with /work -> sources.
        last=""
        for arg in "$@"; do last=$arg; done
        rewritten=$(printf '%%s' "$last" | sed "s|/bashy -c|%s -c|g; s|bashy dag|%s dag|g")
        GOMODCACHE=%q GOCACHE=%q GOTMPDIR=%q BASHY_BIN_CACHE=%q sh -c "cd %q && $rewritten"
        ;;
      *)
        exit 0
        ;;
    esac
    ;;
esac
`, ociLog, prevDigest, baseDigest, newDigest, stubBashy, stubBashy,
		filepath.Join(tmp, "gomod"), filepath.Join(tmp, "gobuild"), filepath.Join(tmp, "gotmp"), binCache, sources)
	if err := os.WriteFile(stubOCI, []byte(stubOCIScript), 0o755); err != nil {
		t.Fatal(err)
	}

	// The stand-in container runs the roll's in-image script with the host
	// shell; where the host has no sha256sum (macOS), bashy's own serves, as
	// it does in the image.
	rollEnv := os.Environ()
	if _, err := exec.LookPath("sha256sum"); err != nil {
		shim := filepath.Join(tmp, "shim")
		if err := os.MkdirAll(shim, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(shim, "sha256sum"), []byte("#!/bin/sh\nexec "+bashyBin(t)+" sha256sum \"$@\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		rollEnv = append(rollEnv, "PATH="+shim+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	rollCtx := filepath.Join(tmp, "roll-ctx")
	rollEnv = append(rollEnv, "BASHY_BUILD_CTX="+rollCtx)

	// 1. Tampered checksum in image.lock must fail closed during R1 toolchain staging.
	badLock := filepath.Join(tmp, "bad.lock")
	writeLock(badLock, strings.Repeat("f", 64), strings.Repeat("f", 64))
	badCmd := exec.Command("/bin/sh", "build.sh", "roll", "v1.0.0-rc.40", sources)
	badCmd.Env = append(rollEnv,
		"BASHY_BUILD_PREFLIGHT="+preflight,
		"BASHY_BUILD_LOCK="+badLock,
		"BASHY_OCI="+stubOCI,
		"BASHY_GO_DL_BASE=file://"+dlDir,
		"BASHY_ZIG_DL_BASE=file://"+dlDir,
		"BASHY_GO_ARCH=amd64",
	)
	if out, err := badCmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "sha256") {
		t.Fatalf("expected checksum mismatch to fail roll, got: %v\n%s", err, out)
	}

	// 2. Valid checksum stages go1.27.4, runs self-build with GOWORK=off, and prints new lock values.
	goodLock := filepath.Join(tmp, "good.lock")
	writeLock(goodLock, sumHex, sumHex)
	goodCmd := exec.Command("/bin/sh", "build.sh", "roll", "v1.0.0-rc.40", sources)
	goodCmd.Env = append(rollEnv,
		"BASHY_BUILD_PREFLIGHT="+preflight,
		"BASHY_BUILD_LOCK="+goodLock,
		"BASHY_OCI="+stubOCI,
		"BASHY_GO_DL_BASE=file://"+dlDir,
		"BASHY_ZIG_DL_BASE=file://"+dlDir,
		"BASHY_GO_ARCH=amd64",
	)
	var stderr bytes.Buffer
	goodCmd.Stderr = &stderr
	out, err := goodCmd.Output()
	if err != nil {
		t.Fatalf("build.sh roll failed: %v\n%s\n%s", err, out, stderr.String())
	}
	// stdout is the lock values and nothing else: every line is a comment
	// or key=value, so the output can be committed as it is.
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if !strings.HasPrefix(line, "#") && !strings.Contains(line, "=") {
			t.Fatalf("roll printed %q on stdout; only lock values belong there:\n%s", line, out)
		}
	}
	// The steps announce themselves in order.
	last := -1
	for _, step := range rollSteps {
		at := strings.Index(stderr.String(), "\n"+step+": ")
		if step == rollSteps[0] {
			at = strings.Index(stderr.String(), step+": ")
		}
		if at <= last {
			t.Fatalf("step %s did not run in order:\n%s", step, stderr.String())
		}
		last = at
	}
	if _, err := os.Stat(rollCtx); !os.IsNotExist(err) {
		t.Fatalf("a finished roll left its build context behind: %v", err)
	}
	kv := parseKeyValues(t, string(out))
	if kv["bashy_version"] != "v1.0.0-rc.40" {
		t.Fatalf("bashy_version = %q, want v1.0.0-rc.40", kv["bashy_version"])
	}
	if kv["previous_version"] != "v1.0.0-rc.37" {
		t.Fatalf("previous_version = %q, want v1.0.0-rc.37", kv["previous_version"])
	}
	if kv["image"] != "localhost/bashy-build:v1.0.0-rc.40-go1.27.4-333333333333" {
		t.Fatalf("image = %q, want localhost/bashy-build:v1.0.0-rc.40-go1.27.4-333333333333", kv["image"])
	}
	if kv["go_built_from_source"] != sumHex {
		t.Fatalf("missing Go source digest: %v", kv)
	}
	if kv["source_bashy_commit"] != "1111111111111111111111111111111111111111" {
		t.Fatalf("source_bashy_commit = %q", kv["source_bashy_commit"])
	}
	if want := "localhost/bashy-build:v1.0.0-rc.37-go1.27.2-111111111111@" + prevDigest; kv["built_with_digest"] != want {
		t.Fatalf("built_with_digest = %q, want %q", kv["built_with_digest"], want)
	}
	if kv["base_digest"] != baseDigest || kv["image_digest"] != newDigest {
		t.Fatalf("digests = %q, %q", kv["base_digest"], kv["image_digest"])
	}
	// The previous image compiled the payload the lock names, stamped with
	// the version and the short commit from commits.txt.
	payload := sha256.Sum256([]byte("#!/bin/sh\necho built-bashy-v1.0.0-rc.40-1111111\n"))
	if kv["bashy_sha256"] != hex.EncodeToString(payload[:]) {
		t.Fatalf("bashy_sha256 = %q is not the binary the previous image built", kv["bashy_sha256"])
	}
}

// rollSteps is the rolling chain in the order `bashy dag roll` runs it.
var rollSteps = []string{"roll-args", "roll-preflight", "roll-payload", "roll-rootfs", "roll-toolchains", "roll-images", "roll-smoke", "roll-lock", "roll"}

// A dry run prints the planned steps in order and starts nothing: no
// preflight, no engine, no build context.
func TestRollDryRunPrintsThePlannedSteps(t *testing.T) {
	tmp := t.TempDir()
	marker := filepath.Join(tmp, "ran")
	tool := filepath.Join(tmp, "tool")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\n: > \""+marker+"\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := filepath.Join(tmp, "ctx")
	for _, tc := range []struct {
		goal  string
		args  []string
		steps []string
	}{
		{"roll", []string{"VERSION=v1.0.0-test", "SOURCES=" + tmp}, rollSteps},
		{"roll-seed", []string{"VERSION=v1.0.0-test", "BINARY=" + tool}, append(slices.Clone(rollSteps[:len(rollSteps)-1]), "roll-seed")},
		{"dist", nil, []string{"dist"}},
		{"receipt", nil, []string{"receipt-frozen", "receipt-siblings", "receipt-license", "receipt-govulncheck", "receipt"}},
	} {
		t.Run(tc.goal, func(t *testing.T) {
			cmd := exec.Command(bashyBin(t), append([]string{"dag", "--dry-run", tc.goal}, tc.args...)...)
			cmd.Dir = repoRoot(t)
			cmd.Env = append(os.Environ(), "BASHY_OCI="+tool, "BASHY_BUILD_PREFLIGHT="+tool, "BASHY_BUILD_CTX="+ctx, "DIST_SOURCE_ROOT="+tmp)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("dry run failed: %v\n%s", err, out)
			}
			plan := string(out)
			last := -1
			for number, step := range tc.steps {
				// " 3. run        roll-payload   …" then "$ echo 'roll-payload: …"
				at := strings.Index(plan, fmt.Sprintf("%2d. run        %s ", number+1, step))
				if at <= last || !strings.Contains(plan[at:], "$ echo '"+step+": ") {
					t.Fatalf("plan does not list step %d %s with what it does:\n%s", number+1, step, plan)
				}
				last = at
			}
			if !strings.Contains(plan, fmt.Sprintf("%d target(s), running nothing", len(tc.steps))) {
				t.Fatalf("plan is not exactly the %d steps:\n%s", len(tc.steps), plan)
			}
			for _, path := range []string{marker, ctx} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("the dry run touched %s: %v", path, err)
				}
			}
		})
	}
}

// `bashy dag --list` shows every release target.
func TestDagListsReleaseTargets(t *testing.T) {
	cmd := exec.Command(bashyBin(t), "dag", "--list")
	cmd.Dir = repoRoot(t)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("bashy dag --list: %v", err)
	}
	listed := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		if fields := strings.Fields(line); len(fields) > 0 && !strings.HasPrefix(line, " ") {
			listed[fields[0]] = true
		}
	}
	for _, target := range append([]string{"image-run", "roll-seed", "dist", "dist-image", "dist-plan",
		"receipt-frozen", "receipt-siblings", "receipt-license", "receipt-govulncheck", "receipt"}, rollSteps...) {
		if !listed[target] {
			t.Errorf("bashy dag --list does not show %s", target)
		}
	}
}

// The rolling chain refuses a goal that does not match its operands, and a
// seed never runs the preflight or the in-image compile.
func TestRollSeedPackagesReleasedBinary(t *testing.T) {
	tmp := t.TempDir()
	binary := filepath.Join(tmp, "released-bashy")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	payload := []byte("pinned-archive")
	sum := sha256.Sum256(payload)
	archive := filepath.Join(tmp, "archive")
	if err := os.WriteFile(archive, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(tmp, "image.lock")
	lockBody := fmt.Sprintf("bashy_version=v1.0.0-old\ngo_version=1.27.4\ngo_source_sha256=%[1]x\ngo_sha256_amd64=%[1]x\ngo_sha256_arm64=%[1]x\nzig_version=0.16.0\nzig_sha256_amd64=%[1]x\nimage=localhost/bashy-build:old\nimage_digest=sha256:old\n", sum)
	if err := os.WriteFile(lock, []byte(lockBody), 0o644); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(tmp, "oci.log")
	engine := filepath.Join(tmp, "engine")
	if err := os.WriteFile(engine, []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \""+log+"\"\ncase \"$1 ${2-}\" in 'image inspect') echo sha256:feedfacecafe0000 ;; esac\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := filepath.Join(tmp, "ctx")
	env := append(os.Environ(), "BASHY_BUILD_LOCK="+lock, "BASHY_OCI="+engine, "BASHY_BUILD_CTX="+ctx, "BASHY_GO_ARCH=amd64",
		"BASHY_GO_SOURCE_TARBALL="+archive, "BASHY_IMAGE_GO_TARBALL="+archive, "BASHY_ZIG_TARBALL="+archive, "BASHY_OFFLINE=1", "BASHY_BUILD_OFFLINE=",
		"BASHY_BUILD_PREFLIGHT="+filepath.Join(tmp, "missing"), "BASHY_GO_TARBALL=", "BASHY_GO_DL_BASE=", "BASHY_ZIG_DL_BASE=")

	cmd := exec.Command("/bin/sh", "build.sh", "seed", "v1.0.0-seed", binary)
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("seed failed: %v\n%s\n%s", err, out, stderr.String())
	}
	kv := parseKeyValues(t, string(out))
	released := sha256.Sum256([]byte("#!/bin/sh\nexit 0\n"))
	want := map[string]string{
		"bashy_version":     "v1.0.0-seed",
		"bashy_sha256":      hex.EncodeToString(released[:]),
		"previous_version":  "",
		"built_with_digest": "released-binary:sha256:" + hex.EncodeToString(released[:]),
		"base_image":        "localhost/bashy-base:v1.0.0-seed",
		"image":             "localhost/bashy-build:v1.0.0-seed-go1.27.4-feedfacecafe",
		"image_digest":      "sha256:feedfacecafe0000",
	}
	for key, value := range want {
		if kv[key] != value {
			t.Errorf("%s = %q, want %q", key, kv[key], value)
		}
	}
	logged, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	// Sealed: both image builds and the smoke run have no network, and the
	// previous image is never started (the seed supplies the bootstrap SDK).
	for _, wantLine := range []string{
		"build --pull=never --network=none -t localhost/bashy-base:v1.0.0-seed --build-arg VERSION=v1.0.0-seed",
		"build --pull=never --network=none -t localhost/bashy-build:v1.0.0-seed-go1.27.4 -f ",
		"--build-arg BASE_IMAGE=localhost/bashy-base:v1.0.0-seed@sha256:feedfacecafe0000",
		"tag localhost/bashy-build:v1.0.0-seed-go1.27.4 localhost/bashy-build:v1.0.0-seed-go1.27.4-feedfacecafe",
		"run --rm --network=none localhost/bashy-build:v1.0.0-seed-go1.27.4@sha256:feedfacecafe0000 -c",
	} {
		if !strings.Contains(string(logged), wantLine) {
			t.Errorf("engine log missing %q:\n%s", wantLine, logged)
		}
	}
	if strings.Contains(string(logged), "--entrypoint") || strings.Contains(string(logged), "localhost/bashy-build:old") {
		t.Errorf("a seed started the previous image:\n%s", logged)
	}

	// A goal that does not match its operands fails, and says which to use.
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"roll", "VERSION=v1.0.0-seed", "BINARY=" + binary}, "roll needs SOURCES=DIR"},
		{[]string{"roll", "VERSION=v1.0.0-seed", "BINARY=" + binary, "SOURCES=" + tmp}, "usage: bashy dag roll VERSION="},
		{[]string{"roll", "SOURCES=" + tmp}, "usage: bashy dag roll VERSION="},
		{[]string{"roll-seed", "VERSION=v1.0.0-seed", "BINARY=" + filepath.Join(tmp, "absent")}, "no executable"},
	} {
		cmd := exec.Command(bashyBin(t), append([]string{"dag", "--quiet", "--no-journal"}, tc.args...)...)
		cmd.Dir = repoRoot(t)
		cmd.Env = append(env, "VERSION=", "SOURCES=", "BINARY=")
		if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), tc.want) {
			t.Errorf("bashy dag %v: %v, want %q in:\n%s", tc.args, err, tc.want, out)
		}
	}
}

func TestReleaseDriversBlockOnPreflightFailure(t *testing.T) {
	tmp := t.TempDir()
	preflight := filepath.Join(tmp, "fake-preflight")
	engine := filepath.Join(tmp, "fake-oci")
	engineLog := filepath.Join(tmp, "engine.log")
	for path, body := range map[string]string{
		preflight: "#!/bin/sh\nprintf 'preflight %s\\n' \"$*\" >&2\nexit 1\n",
		engine:    "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$FAKE_OCI_LOG\"\nexit 0\n",
	} {
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		mode string
		args []string
	}{
		{"roll", []string{"dag", "--quiet", "--no-journal", "roll", "VERSION=v1.0.0-test", "SOURCES=" + tmp}},
		{"dist", []string{"dag", "--quiet", "--no-journal", "dist"}},
		{"gate", []string{"dag", "--quiet", "--no-journal", "image-run", "RUN_SRC=" + tmp, "RUN_CMD=echo gate started"}},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			cmd := exec.Command(bashyBin(t), tc.args...)
			cmd.Dir = repoRoot(t)
			cmd.Env = append(os.Environ(),
				"BASHY_BUILD_CTX="+filepath.Join(tmp, "ctx"),
				"BASHY_BUILD_PREFLIGHT="+preflight,
				"BASHY_BUILD_PREFLIGHT_MODE="+tc.mode,
				"BASHY_OCI="+engine,
				"DIST_SOURCE_ROOT="+tmp,
				"DIST_STAGE=all",
				"FAKE_OCI_LOG="+engineLog,
			)
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "preflight -mode "+tc.mode+" ") {
				t.Fatalf("driver did not propagate the preflight failure: %v\n%s", err, out)
			}
			if _, err := os.Stat(engineLog); !os.IsNotExist(err) {
				t.Fatalf("full operation reached the engine after preflight failed: %v", err)
			}
		})
	}
}

func TestReleaseDriversRequirePreflightByDefault(t *testing.T) {
	dir := t.TempDir()
	engine := filepath.Join(dir, "engine")
	if err := os.WriteFile(engine, []byte("#!/bin/sh\nprintf 'runtime %s\\n' \"$*\" >&2\nexit 17\n"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"dist", []string{"dag", "--quiet", "--no-journal", "dist"}},
		{"roll", []string{"dag", "--quiet", "--no-journal", "roll", "VERSION=v1.0.0-test", "SOURCES=" + dir}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(bashyBin(t), tc.args...)
			cmd.Dir = repoRoot(t)
			cmd.Env = append(os.Environ(), "BASHY_BUILD_CTX="+filepath.Join(dir, "ctx"), "BASHY_OCI="+engine, "DIST_SOURCE_ROOT="+dir, "DIST_STAGE=all", "BASHY_BUILD_RUN=0",
				"BASHY_BUILD_PREFLIGHT_MODE=", "BASHY_BUILD_PREFLIGHT="+filepath.Join(dir, "missing"),
				"BASHY_GO_TARBALL=", "BASHY_IMAGE_GO_TARBALL=", "BASHY_GO_DL_BASE=")
			output, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(output), "missing preflight executable") || strings.Contains(string(output), "runtime ") {
				t.Fatalf("mandatory preflight did not fail closed: %v\n%s", err, output)
			}
		})
	}
}

func TestReleaseDriversLogEmergencyPreflightBypass(t *testing.T) {
	dir := t.TempDir()
	engine := filepath.Join(dir, "engine")
	if err := os.WriteFile(engine, []byte("#!/bin/sh\nprintf 'runtime %s\\n' \"$*\" >&2\nexit 17\n"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, warning string
		args          []string
	}{
		{"dist", "preflight disabled for dist", []string{"dag", "--quiet", "--no-journal", "dist"}},
		{"roll", "preflight disabled for roll", []string{"dag", "--quiet", "--no-journal", "roll", "VERSION=v1.0.0-test", "SOURCES=" + dir}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(bashyBin(t), tc.args...)
			cmd.Dir = repoRoot(t)
			cmd.Env = append(os.Environ(), "BASHY_BUILD_CTX="+filepath.Join(dir, "ctx"), "BASHY_OCI="+engine, "DIST_SOURCE_ROOT="+dir, "DIST_STAGE=all", "BASHY_BUILD_RUN=0",
				"BASHY_BUILD_PREFLIGHT_MODE=", "BASHY_BUILD_PREFLIGHT=off",
				"BASHY_GO_TARBALL=", "BASHY_IMAGE_GO_TARBALL=", "BASHY_GO_DL_BASE=")
			output, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(output), "WARNING: "+tc.warning) ||
				!strings.Contains(string(output), "locked image") || strings.Contains(string(output), "missing preflight executable") {
				t.Fatalf("emergency bypass was not logged and honored: %v\n%s", err, output)
			}
		})
	}
}

func TestFixedPointPreflightRemainsCallerSelected(t *testing.T) {
	dir := t.TempDir()
	bashy := filepath.Join(dir, "bashy")
	if err := os.WriteFile(bashy, []byte("#!/bin/sh\nprintf 'runtime %s\\n' \"$*\" >&2\nexit 17\n"), 0755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", "fixedpoint-offline.sh", "--container", "--source", "../..")
	cmd.Env = append(os.Environ(), "BASHY="+bashy, "BASHY_BUILD_PREFLIGHT_MODE=",
		"BASHY_BUILD_PREFLIGHT="+filepath.Join(dir, "missing"))
	output, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 17 ||
		!strings.Contains(string(output), "runtime ") || !strings.Contains(string(output), "run.sh") {
		t.Fatalf("fixed-point lane unexpectedly enabled preflight: %v\n%s", err, output)
	}
}

// The release glue is Go (tools/release), so the image carries no Python:
// nothing pins, fetches, unpacks or probes one (Sprint 850, ID.3).
func TestBuildImageCarriesNoPython(t *testing.T) {
	sources := map[string]string{}
	for _, name := range []string{"image.lock", "Containerfile", "Containerfile.base", "build.sh", "run.sh"} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		sources[name] = string(data)
	}
	for _, target := range releaseTargets {
		sources["dag.md#"+target] = dagTarget(t, target)
	}
	for name, text := range sources {
		for number, line := range strings.Split(text, "\n") {
			if strings.Contains(strings.ToLower(line), "python") {
				t.Errorf("%s:%d still names Python: %s", name, number+1, strings.TrimSpace(line))
			}
		}
	}
	if !strings.Contains(dagTarget(t, "dist-image"), `scripts/go-tool.sh release dist `) {
		t.Fatal("dag.md dist-image does not run the Go dist driver")
	}
}

// releaseTargets are the dag.md targets of the self-build path.
var releaseTargets = append([]string{"image-run", "roll-seed", "dist", "dist-image", "dist-plan",
	"receipt-frozen", "receipt-siblings", "receipt-license", "receipt-govulncheck", "receipt"}, rollSteps...)

// The self-build path is dag.md targets in Bash#, run by bashy dag: no
// script chain. The two remaining scripts only forward to their target, and
// the scripts the targets replaced are gone.
func TestSelfBuildPathIsBashSharpDagTargets(t *testing.T) {
	for _, target := range releaseTargets {
		text := dagTarget(t, target)
		if !strings.Contains(text, "\n```bsh\n") {
			t.Errorf("dag.md target %s is not a Bash# (```bsh) body", target)
		}
		for _, script := range []string{"run.sh", "build.sh", "dist.sh", "local-release-gate.sh"} {
			_, body, _ := strings.Cut(text, "\n```bsh\n")
			if strings.Contains(body, "/"+script) {
				t.Errorf("dag.md target %s still calls %s", target, script)
			}
		}
	}
	for _, removed := range []string{"../../scripts/dist.sh", "../../scripts/local-release-gate.sh"} {
		if _, err := os.Stat(removed); !os.IsNotExist(err) {
			t.Errorf("%s is replaced by a dag.md target and must not come back: %v", removed, err)
		}
	}
	for name, target := range map[string]string{"run.sh": "image-run", "build.sh": "roll"} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		var code int
		for _, line := range strings.Split(string(data), "\n") {
			if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
				code++
			}
		}
		if code > 14 || !strings.Contains(string(data), "dag --quiet --no-journal -f") || !strings.Contains(string(data), target) {
			t.Errorf("%s is not a thin caller of bashy dag %s (%d lines of code)", name, target, code)
		}
	}
}

// bareGit matches git run as a command by name, which resolves through PATH.
var bareGit = regexp.MustCompile(`(?m)(^|[;&|(!]|\b(then|else|do|if|while))[ \t]*git[ \t]`)

// The locked build image has no git on PATH, so a self-build target reads a
// checkout through bashy's own git ("$BASHY" git …), never a bare `git`.
func TestSelfBuildTargetsCallGitThroughBashy(t *testing.T) {
	for _, body := range []string{"dirty=$(git status)", "git status", "if ! git diff --quiet; then", "a && git b"} {
		if !bareGit.MatchString(body) {
			t.Errorf("bareGit misses %q", body)
		}
	}
	for _, body := range []string{`dirty=$("$BASHY" git status)`, "echo 'cannot read the git status'", `"$BASHY_EXE" git -C d x`} {
		if bareGit.MatchString(body) {
			t.Errorf("bareGit matches %q", body)
		}
	}
	for _, target := range releaseTargets {
		_, body, _ := strings.Cut(dagTarget(t, target), "\n```bsh\n")
		if found := bareGit.FindString(body); found != "" {
			t.Errorf("dag.md target %s runs a bare git (%q): the build image has none, use \"$BASHY\" git", target, found)
		}
	}
}

// fakeCheckout is a directory holding stand-ins for the scripts a target
// calls, and the repo's dag.md; each script appends its name, arguments and
// the named environment to a log.
func fakeCheckout(t *testing.T, log string, env []string, scripts ...string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The checkout's own task file, as a target that re-enters bashy dag finds it.
	if err := os.Symlink(filepath.Join(repoRoot(t), "dag.md"), filepath.Join(dir, "dag.md")); err != nil {
		t.Fatal(err)
	}
	for _, name := range scripts {
		body := "printf '%s' \"" + name + " $*\" >> \"" + log + "\"\n"
		for _, key := range env {
			body += "printf ' %s' \"" + key + "=${" + key + "-}\" >> \"" + log + "\"\n"
		}
		body += "echo >> \"" + log + "\"\n"
		if err := os.WriteFile(filepath.Join(dir, "scripts", name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func dagIn(t *testing.T, dir string, env []string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(bashyBin(t), append([]string{"dag", "--quiet", "--no-journal", "-f", filepath.Join(repoRoot(t), "dag.md")}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// dist-image is the in-image half of dist: it hands DIST_SOURCE_ROOT's
// inputs to the Go release driver, one side of the signing handoff per
// DIST_STAGE, and refuses to run anywhere but the build-image runner.
func TestDistImageRunsTheGoDriver(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	checkout := fakeCheckout(t, log, nil, "go-tool.sh")
	root := t.TempDir()
	clear := []string{"DIST_SOURCE_ROOT=" + root, "DIST_STAGE=", "DIST_ARGS=", "BASHY_BUILD_RUN=1"}

	if out, err := dagIn(t, checkout, clear, "dist-image"); err == nil || !strings.Contains(out, "dist-inputs.json missing") {
		t.Fatalf("missing inputs: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(root, "dist-inputs.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := dagIn(t, checkout, append(clear, "BASHY_BUILD_RUN="), "dist-image"); err == nil || !strings.Contains(out, "inside the locked image") {
		t.Fatalf("dist-image ran outside the image runner: %v\n%s", err, out)
	}
	if out, err := dagIn(t, checkout, append(clear, "DIST_STAGE=sign"), "dist-image"); err == nil || !strings.Contains(out, "DIST_STAGE must be all, build, or package") {
		t.Fatalf("bad stage: %v\n%s", err, out)
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatalf("a refused dist-image reached the driver: %v", err)
	}
	here, err := filepath.EvalSymlinks(checkout)
	if err != nil {
		t.Fatal(err)
	}
	common := "go-tool.sh release dist --repo " + here + " --inputs " + root + "/dist-inputs.json"
	for _, tc := range []struct {
		env  []string
		goal string
		want string
	}{
		{nil, "dist-image", common},
		{[]string{"DIST_STAGE=build"}, "dist-image", common + " --build-only"},
		{[]string{"DIST_STAGE=package", "DIST_ARGS=--jobs 1 --budget-seconds 600"}, "dist-image", common + " --package-only --jobs 1 --budget-seconds 600"},
		// Inside the image, `dist` is the same thing.
		{[]string{"DIST_STAGE=build"}, "dist", common + " --build-only"},
		{nil, "dist-plan", "go-tool.sh release dist --plan --inputs " + root + "/dist-inputs.json"},
	} {
		_ = os.Remove(log)
		if out, err := dagIn(t, checkout, append(slices.Clone(clear), tc.env...), tc.goal); err != nil {
			t.Fatalf("%s %v: %v\n%s", tc.goal, tc.env, err, out)
		}
		got, _ := os.ReadFile(log)
		if strings.TrimSpace(string(got)) != tc.want {
			t.Errorf("%s %v ran\n  %s\nwant\n  %s", tc.goal, tc.env, got, tc.want)
		}
	}

	// On the host, a staged run is refused before anything starts.
	for _, env := range [][]string{{"DIST_STAGE=build"}, {"DIST_ARGS=--build-only"}} {
		out, err := dagIn(t, checkout, append(append(slices.Clone(clear), "BASHY_BUILD_RUN="), env...), "dist")
		if err == nil || !strings.Contains(out, "inside the locked image") {
			t.Errorf("host dist with %v: %v\n%s", env, err, out)
		}
	}
}

// receipt collects the local security receipt on a frozen tree inside the
// image runner: siblings, the blocking license gate, govulncheck, then the
// Go collector, each reporting under the receipt directory.
//
// The build image carries no git: the tree's status is read through bashy's
// native git. So every run here has a PATH holding bashy and nothing else,
// which is what the image gives the target — with a host git on PATH this
// passed on a dev box and failed in the image (2026-12-12 gate-host trial).
func TestReceiptRunsTheGateStepsOnAFrozenTree(t *testing.T) {
	bin := t.TempDir()
	bashy := filepath.Join(bin, "bashy")
	if err := os.Symlink(bashyBin(t), bashy); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "log")
	checkout := fakeCheckout(t, log, []string{"GOWORK", "LICENSE_GATE_REPORT_ONLY", "LICENSE_GATE_OUT", "GOVULNCHECK_OUT"},
		"resolve-pinned-siblings.sh", "verify-license-gate.sh", "govulncheck-release.sh", "go-tool.sh")
	out := filepath.Join(t.TempDir(), "gate")
	env := []string{"BASHY_BUILD_RUN=1", "BASHY_BUILD_IMAGE=localhost/bashy-build:test", "LOCAL_RELEASE_GATE_OUT=" + out,
		"LOCAL_DIST_MANIFEST=" + filepath.Join(out, "absent.json"), "PATH=" + bin}

	// Not a git checkout: the tree cannot be shown to be frozen.
	if text, err := dagIn(t, checkout, env, "receipt"); err == nil || !strings.Contains(text, "cannot read the git status") {
		t.Fatalf("receipt outside a git checkout: %v\n%s", err, text)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(bashy, append([]string{"git", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = checkout
		cmd.Env = append(os.Environ(), "PATH="+bin)
		if text, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, text)
		}
	}
	run("init", "-q")
	if text, err := dagIn(t, checkout, env, "receipt"); err == nil || !strings.Contains(text, "freeze and commit the source") {
		t.Fatalf("receipt on an uncommitted tree: %v\n%s", err, text)
	}
	run("add", "-A")
	run("commit", "-q", "-m", "frozen")
	// A frozen tree passes the first step without a host git, and inside the
	// Effects the target declares: bashy dag reports an excess on stderr.
	if text, err := dagIn(t, checkout, env, "receipt-frozen"); err != nil || strings.Contains(text, "effect cap") || strings.Contains(text, "not found") {
		t.Fatalf("receipt-frozen on a frozen tree, PATH holding only bashy: %v\n%s", err, text)
	}
	if text, err := dagIn(t, checkout, append(slices.Clone(env), "BASHY_BUILD_IMAGE="), "receipt"); err == nil || !strings.Contains(text, "requires the official build-image runner") {
		t.Fatalf("receipt outside the image runner: %v\n%s", err, text)
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatalf("a refused receipt ran a gate step: %v", err)
	}

	collect := "go-tool.sh release evidence collect " + out + "/evidence.json --reports " + out + " --scope . --scope ../outpost --scope ../yoke"
	steps := func(collect string) string {
		return strings.Join([]string{
			"resolve-pinned-siblings.sh  GOWORK=off LICENSE_GATE_REPORT_ONLY= LICENSE_GATE_OUT= GOVULNCHECK_OUT=",
			"verify-license-gate.sh  GOWORK=off LICENSE_GATE_REPORT_ONLY=0 LICENSE_GATE_OUT=" + out + "/license GOVULNCHECK_OUT=",
			"govulncheck-release.sh . ../outpost ../yoke GOWORK=off LICENSE_GATE_REPORT_ONLY= LICENSE_GATE_OUT= GOVULNCHECK_OUT=" + out + "/govulncheck",
			collect + " GOWORK=off LICENSE_GATE_REPORT_ONLY= LICENSE_GATE_OUT= GOVULNCHECK_OUT=",
		}, "\n")
	}
	clear := append(slices.Clone(env), "GOWORK=", "LICENSE_GATE_REPORT_ONLY=", "LICENSE_GATE_OUT=", "GOVULNCHECK_OUT=")
	if text, err := dagIn(t, checkout, clear, "receipt"); err != nil {
		t.Fatalf("receipt: %v\n%s", err, text)
	}
	got, _ := os.ReadFile(log)
	if strings.TrimSpace(string(got)) != steps(collect) {
		t.Fatalf("receipt ran\n%s\nwant\n%s", got, steps(collect))
	}

	// With a dist manifest the image Go tool also inventories the inputs.
	// Keep host git and the host Go toolchain off PATH.
	stub := `#!/bin/sh
set -eu
[ "$1 $2 $3 $4 $5 $6" = "run ./tools/bashy-build/inputs -release -out $LOCAL_RELEASE_GATE_OUT/independence.json -baseline" ]
[ "$GOWORK" = off ]
echo '{}' > "$5"
`
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(stub), 0755); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(out, "release-assets.json")
	if err := os.WriteFile(manifest, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(log)
	if text, err := dagIn(t, checkout, append(clear, "LOCAL_DIST_MANIFEST="+manifest), "receipt"); err != nil {
		t.Fatalf("receipt with a dist manifest: %v\n%s", err, text)
	}
	if _, err := os.Stat(filepath.Join(out, "independence.json")); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(log)
	if want := steps(collect + " --dist-manifest " + manifest); strings.TrimSpace(string(got)) != want {
		t.Fatalf("receipt ran\n%s\nwant\n%s", got, want)
	}
}

// gateCheckout is a source root as the merge gate prepares it — a committed
// candidate checkout `bashy` beside dist-inputs.json — with a stand-in airgap
// smoke, and an engine that plays the image: its `run` leaves the artifacts
// the named stage builds. Everything they are called with goes to the log.
func gateCheckout(t *testing.T, smoke string) (checkout, engine, log string) {
	t.Helper()
	root := t.TempDir()
	log = filepath.Join(root, "log")
	checkout = filepath.Join(root, "src", "bashy")
	lock, err := os.ReadFile("image.lock")
	if err != nil {
		t.Fatal(err)
	}
	digest := parseKeyValues(t, string(lock))["image_digest"]
	engine = filepath.Join(root, "engine")
	files := map[string]string{
		filepath.Join(checkout, "tools/bashy-build/image.lock"): string(lock),
		filepath.Join(checkout, "scripts/airgap-container-smoke.sh"): `echo "smoke AIRGAP_IMAGE=$AIRGAP_IMAGE BASHY_OCI=$BASHY_OCI" >> "` + log + `"
` + smoke + "\n",
		filepath.Join(root, "src", "dist-inputs.json"): "{}\n",
		engine: `#!/bin/sh
echo "engine $*" >> "` + log + `"
case "$1" in
  --version) echo "podman version 5.6.2"; exit 0 ;;
  image) echo "` + digest + `"; exit 0 ;;
  run) ;;
  *) exit 0 ;;
esac
for arg in "$@"; do
  case "$arg" in *:/work:U) out=${arg%:/work:U}/gate-out ;; esac
done
case "$*" in
  *GATE_STAGE=preflight-build*)
    printf '#!/bin/sh\necho "preflight $*" >> "` + log + `"\nexit ${FAKE_PREFLIGHT_STATUS:-0}\n' > "$out/bashy-build-preflight"
    chmod +x "$out/bashy-build-preflight" ;;
  *GATE_STAGE=check*)
    echo binary > "$out/bashy-linux-amd64"
    chmod +x "$out/bashy-linux-amd64" ;;
esac
exit 0
`,
	}
	for path, body := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(repoRoot(t), "dag.md"), filepath.Join(checkout, "dag.md")); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-q", "-m", "candidate"}} {
		cmd := exec.Command(bashyBin(t), append([]string{"git", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = checkout
		if text, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, text)
		}
	}
	return checkout, engine, log
}

func gateEnv(engine string, extra ...string) []string {
	return append([]string{"BASHY_OCI=" + engine, "BASHY_BUILD_RUN=", "BASHY_BUILD_PREFLIGHT=", "BASHY_BUILD_PREFLIGHT_MODE=",
		"BASHY_BUILD_OFFLINE=", "BASHY_OFFLINE=", "GATE_SOURCE_ROOT=", "DIST_SOURCE_ROOT=", "GATE_WARM=", "GATE_ARCH=", "GATE_IMAGE_ARGS="}, extra...)
}

// The contained gate warms the cache with network, builds the candidate's
// preflight sealed, runs it in mode dist before the sealed build, and only
// then wraps the built binary and runs the airgap smoke on it. Each step is
// announced, in order, so a ledger can name the one that failed.
func TestContainedGateRunsItsStepsInOrder(t *testing.T) {
	checkout, engine, log := gateCheckout(t, "echo 'airgap: PASS'")
	text, err := dagIn(t, checkout, gateEnv(engine), "contained-gate")
	if err != nil {
		t.Fatalf("contained-gate: %v\n%s", err, text)
	}
	position := -1
	for _, step := range []string{"warm", "preflight-build", "preflight", "image", "airgap"} {
		at := strings.Index(text, "contained-gate: step "+step+"\n")
		if at <= position {
			t.Fatalf("step %s is missing or out of order:\n%s", step, text)
		}
		position = at
	}
	if !strings.Contains(text, "contained-gate: PASS ") {
		t.Fatalf("no verdict line:\n%s", text)
	}
	raw, _ := os.ReadFile(log)
	var runs, others []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "engine run ") {
			runs = append(runs, line)
		} else if line != "" {
			others = append(others, line)
		}
	}
	root := filepath.Dir(checkout)
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	if len(runs) != 3 {
		t.Fatalf("%d image runs, want warm, preflight-build and check:\n%s", len(runs), raw)
	}
	for index, want := range []struct {
		stage  string
		sealed bool
	}{{"warm", false}, {"preflight-build", true}, {"check", true}} {
		run := runs[index]
		if !strings.Contains(run, "contained-gate-image GATE_STAGE="+want.stage+" GATE_ARCH=amd64") ||
			!strings.Contains(run, "-v "+root+":/work:U") || !strings.Contains(run, "cd /work/bashy && ") {
			t.Errorf("image run %d is not stage %s on the source root: %s", index, want.stage, run)
		}
		if sealed := strings.Contains(run, "--network=none") && strings.Contains(run, "GOPROXY=off"); sealed != want.sealed {
			t.Errorf("stage %s sealed = %v, want %v: %s", want.stage, sealed, want.sealed, run)
		}
		if dist := strings.Contains(run, "BASHY_BUILD_PREFLIGHT_MODE=dist"); dist != (want.stage == "check") {
			t.Errorf("stage %s runs under the dist preflight = %v: %s", want.stage, dist, run)
		}
	}
	rest := strings.Join(others, "\n")
	preflight := strings.Index(rest, "preflight -mode dist ")
	smoke := strings.Index(rest, "smoke AIRGAP_IMAGE=localhost/bashy:gate-")
	if preflight < 0 || smoke < preflight || !strings.Contains(rest, "-source "+root) {
		t.Fatalf("the dist preflight on the source root must come before the smoke:\n%s", raw)
	}
	// The preflight ran before the sealed check, not after it.
	if strings.Index(string(raw), "preflight -mode dist ") > strings.Index(string(raw), "GATE_STAGE=check") {
		t.Fatalf("the sealed check started before the preflight:\n%s", raw)
	}
	// The smoke probes the image built from the candidate, through the gate's engine.
	if !strings.Contains(rest, "-linux-amd64 BASHY_OCI="+engine) {
		t.Fatalf("the smoke did not get the gate's image and engine:\n%s", rest)
	}
}

// A failed preflight stops the gate before the sealed build and the smoke.
func TestContainedGateStopsAtAFailedPreflight(t *testing.T) {
	checkout, engine, log := gateCheckout(t, "echo 'airgap: PASS'")
	text, err := dagIn(t, checkout, gateEnv(engine, "FAKE_PREFLIGHT_STATUS=1"), "contained-gate")
	if err == nil || !strings.Contains(text, "contained-gate: step preflight\n") || strings.Contains(text, "contained-gate: step image") {
		t.Fatalf("gate after a failed preflight: %v\n%s", err, text)
	}
	raw, _ := os.ReadFile(log)
	if strings.Contains(string(raw), "GATE_STAGE=check") || strings.Contains(string(raw), "smoke ") {
		t.Fatalf("the gate went on after the preflight failed:\n%s", raw)
	}
}

// The developer smoke SKIPs without an engine; in the gate an unproven image
// is a failure. A smoke that fails is a failure too.
func TestContainedGateNeedsTheAirgapRowsToPass(t *testing.T) {
	for name, tc := range map[string]struct{ smoke, want string }{
		"skip": {"echo 'airgap: SKIP engine is not usable here'", "did not run its rows"},
		"fail": {"echo 'airgap: FAIL see rows above' >&2; exit 1", "the airgap smoke failed (status 1)"},
	} {
		t.Run(name, func(t *testing.T) {
			checkout, engine, _ := gateCheckout(t, tc.smoke)
			text, err := dagIn(t, checkout, gateEnv(engine, "GATE_WARM=0"), "contained-gate")
			if err == nil || !strings.Contains(text, tc.want) || strings.Contains(text, "contained-gate: PASS") {
				t.Fatalf("gate with a smoke that did not pass: %v\n%s", err, text)
			}
			if strings.Contains(text, "contained-gate: step warm") {
				t.Fatalf("GATE_WARM=0 did not skip the warm-up:\n%s", text)
			}
		})
	}
}

// Without a prepared source root the gate says what is missing and how to
// get one; the in-image half refuses to run on a host.
func TestContainedGateRefusalsNameTheFix(t *testing.T) {
	checkout, engine, log := gateCheckout(t, "echo 'airgap: PASS'")
	if err := os.Remove(filepath.Join(filepath.Dir(checkout), "dist-inputs.json")); err != nil {
		t.Fatal(err)
	}
	text, err := dagIn(t, checkout, gateEnv(engine), "contained-gate")
	if err == nil || !strings.Contains(text, "no dist-inputs.json in ") || !strings.Contains(text, "bashy dag merge-gate MERGE_GATE_ARGS='run -sha COMMIT'") {
		t.Fatalf("gate without a source root: %v\n%s", err, text)
	}
	text, err = dagIn(t, checkout, gateEnv(engine), "contained-gate-image", "GATE_STAGE=check")
	if err == nil || !strings.Contains(text, "on the gate host run: bashy dag contained-gate") {
		t.Fatalf("in-image half on a host: %v\n%s", err, text)
	}
	text, err = dagIn(t, checkout, gateEnv(engine, "BASHY_BUILD_RUN=1"), "contained-gate")
	if err == nil || !strings.Contains(text, "this is the gate-host side") {
		t.Fatalf("host half inside the image: %v\n%s", err, text)
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatalf("a refused gate reached the engine: %v", err)
	}
}

// The fake make.bash uses only the requested bootstrap and produces a tiny
// tool tree. A second-stage compiler change must prevent the image handoff.
func TestBootstrapGoFixedPoint(t *testing.T) {
	tmp := t.TempDir()
	seed := filepath.Join(tmp, "seed")
	if err := os.MkdirAll(filepath.Join(seed, "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seed, "bin", "go"), []byte("#!/bin/sh\necho go version go1.27.5 linux/amd64\n"), 0755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(tmp, "go.src.tar.gz")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	body := `set -eu
[[ "$CGO_ENABLED:$GOTOOLCHAIN:$GOPROXY" == "0:local:off" ]]
[[ ! -e $GOCACHE ]]
mkdir -p "$GOCACHE" ../bin ../pkg/tool/linux_amd64
for name in bin/go bin/gofmt pkg/tool/linux_amd64/compile pkg/tool/linux_amd64/link; do
  cp "$GOROOT_BOOTSTRAP/bin/go" "../$name"
done
if [[ $GOROOT_BOOTSTRAP == */first/go && $DRIFT == yes ]]; then
  echo '#' >> ../pkg/tool/linux_amd64/compile
fi
`
	if err = tw.WriteHeader(&tar.Header{Name: "go/src/make.bash", Mode: 0644, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	if _, err = tw.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	for _, close := range []func() error{tw.Close, gz.Close, f.Close} {
		if err := close(); err != nil {
			t.Fatal(err)
		}
	}
	shell := bashyBin(t)
	for _, drift := range []string{"no", "yes"} {
		target := filepath.Join(tmp, drift)
		cmd := exec.Command(shell, "bootstrap-go.sh", seed, src, target, "1.27.5", shell)
		cmd.Env = append(os.Environ(), "DRIFT="+drift)
		out, err := cmd.CombinedOutput()
		if drift == "yes" {
			if err == nil || !strings.Contains(string(out), "Go bootstrap fixed point failed") {
				t.Fatalf("compiler drift: %v %s", err, out)
			}
		} else if err != nil {
			t.Fatalf("bootstrap: %v %s", err, out)
		} else {
			data, err := os.ReadFile(filepath.Join(target, "second/go/GO-FIXED-POINT.sha256"))
			if err != nil || !bytes.Contains(data, []byte("pkg/tool/linux_amd64/compile")) {
				t.Fatalf("manifest: %v %s", err, data)
			}
		}
	}
}
