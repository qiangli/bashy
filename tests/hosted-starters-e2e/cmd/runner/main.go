// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Command runner runs the hosted-starters scenario once on a claimed Linux
// gate lane (Sprint 824 S11): one disposable container from the locked base
// image, networking off, the candidate binaries and the bashy source mounted
// read-only. It records the image identity, binary hashes and the raw
// scenario log as evidence, and fails unless the scenario passed.
//
//	HSE_GATE=1 HSE_BIN=DIR go run ./cmd/runner -evidence FILE
//
// HSE_BIN holds linux builds of bashy, outpost, delegate (yoke ./delegate),
// scenario and codex (this module's cmd/scenario and cmd/codex), and the
// adapters listed by -h (shared with scenario setup in fixtures.Adapters).
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/qiangli/bashy/tests/hosted-starters-e2e/internal/fixtures"
)

func requirements() string {
	lines := []string{"HSE_BIN must hold executable Linux binaries:", "  bashy: module bashy, ./cmd/bashy", "  outpost: module outpost, ./cmd/outpost", "  delegate: module bashy/yoke, ./delegate", "  scenario, codex: module bashy/tests/hosted-starters-e2e, ./cmd/scenario and ./cmd/codex"}
	var adapters []string
	for name, module := range fixtures.Adapters {
		adapters = append(adapters, fmt.Sprintf("  adapter-%s: module bashy/%s, ./%s", name, module, name))
	}
	sort.Strings(adapters)
	return strings.Join(append(lines, adapters...), "\n")
}

const pass = "PASS hosted starters across vendors"

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "runner: "+format+"\n", args...)
	os.Exit(1)
}

func sum(path string) string {
	f, err := os.Open(path)
	if err != nil {
		fail("%v", err)
	}
	defer f.Close()
	h := sha256.New()
	_, _ = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil))
}

func main() {
	evidence := flag.String("evidence", "", "a new raw log file")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "HSE_GATE=1 HSE_BIN=DIR go run ./cmd/runner -evidence FILE\n"+requirements())
		flag.PrintDefaults()
	}
	flag.Parse()
	binInput := os.Getenv("HSE_BIN")
	if binInput == "" {
		fail("%s", requirements())
	}
	bin, err := filepath.Abs(binInput)
	if err != nil {
		fail("HSE_BIN: %v\n%s", err, requirements())
	}
	required := []string{"bashy", "outpost", "delegate", "scenario", "codex"}
	for name := range fixtures.Adapters {
		required = append(required, "adapter-"+name)
	}
	var missing []string
	for _, name := range required {
		st, err := os.Stat(filepath.Join(bin, name))
		if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 {
			missing = append(missing, name)
		}
	}
	if len(missing) != 0 {
		sort.Strings(missing)
		fail("missing/non-executable: %s\n%s", strings.Join(missing, ", "), requirements())
	}
	if runtime.GOOS != "linux" || os.Getenv("HSE_GATE") != "1" || *evidence == "" {
		fail("run on a claimed Linux gate lane: HSE_GATE=1 HSE_BIN=DIR go run ./cmd/runner -evidence FILE")
	}
	here, _ := os.Getwd()
	root := filepath.Clean(filepath.Join(here, "..", ".."))
	lock := map[string]string{}
	raw, err := os.ReadFile(filepath.Join(root, "tools/bashy-build/image.lock"))
	if err != nil {
		fail("read the image lock: %v (run from bashy/tests/hosted-starters-e2e)", err)
	}
	sc := bufio.NewScanner(strings.NewReader(string(raw)))
	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), "="); ok && !strings.HasPrefix(k, "#") {
			lock[k] = v
		}
	}
	if err := os.MkdirAll(filepath.Dir(*evidence), 0o755); err != nil {
		fail("%v", err)
	}
	log, err := os.OpenFile(*evidence, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		fail("evidence must be a new file: %v", err)
	}
	defer log.Close()
	record := func(format string, args ...any) {
		line := fmt.Sprintf(format, args...)
		fmt.Fprintln(log, line)
		fmt.Println(line)
	}
	image := lock["base_image"]
	out, err := exec.Command("bashy", "oci", "image", "inspect", "--format", "{{.Digest}} {{.Id}}", image).Output()
	info := strings.Fields(string(out))
	if err != nil || len(info) != 2 || info[0] != lock["base_digest"] {
		fail("the cached base image %s differs from image.lock (%v %q)", image, err, out)
	}
	record("image %s %s", image, strings.Join(info, " "))
	goroot, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		fail("go env GOROOT: %v", err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		fail("the gate lane needs a git executable; install git")
	}
	mounts := map[string]string{"/bashy-src": root, "/go": strings.TrimSpace(string(goroot)), "/tools/git": git,
		// The locked base is FROM scratch: it has no C library. Git comes
		// from the lane, so its loader and libraries do too.
		"/lib64": "/lib64", "/lib/x86_64-linux-gnu": "/lib/x86_64-linux-gnu"}
	for _, tool := range []string{"bashy", "outpost", "delegate", "scenario", "codex"} {
		p := filepath.Join(bin, tool)
		record("%s sha256=%s", tool, sum(p))
		mounts["/tools/"+tool] = p
	}
	// One binary, three invocation names, all included in the codex hash.
	mounts["/tools/claude"] = filepath.Join(bin, "codex")
	mounts["/tools/agy"] = filepath.Join(bin, "codex")
	// Adapters an owner's bashy has already built (the starters' CLIs call
	// the adapter-backed verbs); the scenario puts them in the adapter cache.
	for a := range fixtures.Adapters {
		p := filepath.Join(bin, "adapter-"+a)
		record("adapter %s sha256=%s", a, sum(p))
		mounts["/adapters/"+a] = p
	}
	nonce := make([]byte, 6)
	_, _ = rand.Read(nonce)
	name := "hosted-starters-" + hex.EncodeToString(nonce)
	argv := []string{"oci", "run", "--rm", "--name", name, "--pull=never", "--network=none", "--cap-drop=all",
		"--security-opt=no-new-privileges", "--cpus=12", "--entrypoint=/tools/scenario", "-w", "/tmp"}
	for dest, src := range mounts {
		argv = append(argv, "-v", src+":"+dest+":ro")
	}
	argv = append(argv, info[1])
	// The team and member-copy blocks (Sprint 840) add about a dozen
	// verifications; each runs the candidate's build-and-test check with a
	// fresh Go cache by design (~25 s at 4 CPUs), so the cap and CPUs grew.
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bashy", argv...)
	cmd.WaitDelay = time.Second
	cmd.Stdout, cmd.Stderr = log, log
	start := time.Now()
	runErr := cmd.Run()
	_ = exec.Command("bashy", "oci", "rm", "-f", "--ignore", name).Run()
	record("scenario took %s", time.Since(start).Round(time.Second))
	body, _ := os.ReadFile(*evidence)
	if runErr != nil || !strings.Contains(string(body), "\n"+pass+"\n") {
		fail("scenario failed (%v); see %s", runErr, *evidence)
	}
	fmt.Printf("%s; evidence %s\n", pass, *evidence)
}
