// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Focused tests for the Sprint 627 M2 oss rods (song-acestep, image-qwen,
// narrate-local, transcribe-whisperx; see examples/oss-rods/README.md).
//
// VENUE: no model/weight downloads and no live model runs on the operator's
// primary workstation. Every test drives the rod through the real
// service door with a fixture generator behind the rod's _PY hook (same
// pattern as MEDIA_VOICE_PY), so the request, disk-headroom preflight,
// unavailable path and bashy-svc-v1 envelope are all exercised without a
// model. Live renders stay a remaining check for a claimed test host.
package ossrods

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	buildOnce sync.Once
	buildBin  string
	buildErr  error
	buildDir  string
)

func TestMain(m *testing.M) {
	var err error
	buildDir, err = os.MkdirTemp("", "oss-rods-*")
	if err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(buildDir)
	os.Exit(code)
}

// moduleRoot is the bashy repository root (the directory holding cmd/bashy).
func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "cmd", "bashy")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("bashy repository root (cmd/bashy) not found above test file")
		}
		dir = parent
	}
}

func bashyBin(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fixture rods are POSIX paths")
	}
	if bin := os.Getenv("OSS_RODS_BASHY_BIN"); bin != "" {
		return bin
	}
	buildOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		bin := filepath.Join(buildDir, "bashy")
		cmd := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/bashy")
		cmd.Dir = moduleRoot(t)
		if workspace := filepath.Join(filepath.Dir(cmd.Dir), "go.work"); fileExists(workspace) {
			cmd.Env = append(os.Environ(), "GOWORK="+workspace)
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = &buildError{err, string(out)}
			return
		}
		buildBin = bin
	})
	if buildErr != nil {
		t.Fatalf("build ./cmd/bashy: %v", buildErr)
	}
	return buildBin
}

type buildError struct {
	err error
	out string
}

func (e *buildError) Error() string { return e.err.Error() + "\n" + e.out }

func fileExists(path string) bool { _, err := os.Stat(path); return err == nil }

// Fixture generators behind each rod's _PY hook. They parse the rod's real
// CLI and write real-typed fixture bytes: a silent WAV, a 1x1 PNG, an SRT.
// (Byte strings verified against python-generated fixtures with `file`.)
const fakeWavGen = `#!/bin/sh
set -eu
for key in HF_HUB_OFFLINE TRANSFORMERS_OFFLINE HF_DATASETS_OFFLINE MODELSCOPE_OFFLINE MS_OFFLINE UV_OFFLINE PIP_NO_INDEX; do eval "value=\${$key}"; [ "$value" = 1 ] || exit 91; done
out=""
while [ $# -gt 0 ]; do case $1 in --out) out=$2; shift 2 ;; *) shift ;; esac; done
printf '\122\111\106\106\244\076\000\000\127\101\126\105\146\155\164\040\020\000\000\000\001\000\001\000\100\037\000\000\200\076\000\000\002\000\020\000\144\141\164\141\200\076\000\000' >"$out"
head -c 16000 /dev/zero >>"$out"
`

const fakePngGen = `#!/bin/sh
set -eu
for key in HF_HUB_OFFLINE TRANSFORMERS_OFFLINE HF_DATASETS_OFFLINE MODELSCOPE_OFFLINE MS_OFFLINE UV_OFFLINE PIP_NO_INDEX; do eval "value=\${$key}"; [ "$value" = 1 ] || exit 91; done
outdir=""
while [ $# -gt 0 ]; do case $1 in --outdir) outdir=$2; shift 2 ;; *) shift ;; esac; done
png="$outdir/image-01.png"
printf '\211\120\116\107\015\012\032\012\000\000\000\015\111\110\104\122\000\000\000\001\000\000\000\001\010\006\000\000\000\037\025\304\211\000\000\000\013\111\104\101\124\170\234\143\140\200\002\000\000\011\000\001\373\122\270\251\000\000\000\000\111\105\116\104\256\102\140\202' >"$png"
echo "$png"
`

const fakeSRTGen = `#!/bin/sh
set -eu
for key in HF_HUB_OFFLINE TRANSFORMERS_OFFLINE HF_DATASETS_OFFLINE MODELSCOPE_OFFLINE MS_OFFLINE UV_OFFLINE PIP_NO_INDEX; do eval "value=\${$key}"; [ "$value" = 1 ] || exit 91; done
out=""
while [ $# -gt 0 ]; do case $1 in --out) out=$2; shift 2 ;; *) shift ;; esac; done
printf '1\n00:00:00,500 --> 00:00:02,000\nHello from the opening night\n' >"$out"
`

// fakeFFmpeg stands in for ffmpeg in tests: it copies -i INPUT to the last
// operand, which is exactly the trim shape the narrate rod uses.
const fakeFFmpeg = `#!/bin/sh
in=""; prev=""
for a in "$@"; do
  case $prev in -i) in=$a ;; esac
  prev=$a
done
out=$prev
if [ -n "$in" ] && [ -f "$in" ] && [ "$in" != "$out" ]; then cp "$in" "$out"; fi
exit 0
`

type rodDef struct {
	name      string
	provides  []string
	requires  string
	role      string
	request   map[string]any
	wantExt   string
	wantMedia string
	withInput string // "image" or "audio": staging a fixture input file
}

func rodDefs() []rodDef {
	return []rodDef{
		{
			name: "song-acestep", provides: []string{"song"},
			requires: "has=uv has=ffmpeg has=git",
			role:     "song",
			request:  map[string]any{"prompt": "a calm ballad", "duration_s": 30},
			wantExt:  ".wav", wantMedia: "audio/wav",
		},
		{
			name: "image-qwen", provides: []string{"image.generate", "image.edit"},
			requires: "has=uv",
			role:     "image.generate",
			request:  map[string]any{"prompt": "Nora on stage, blue light", "width": 512, "height": 512, "count": 1},
			wantExt:  ".png", wantMedia: "image/png",
		},
		{
			name: "image-qwen", provides: []string{"image.generate", "image.edit"},
			requires: "has=uv",
			role:     "image.edit",
			request:  map[string]any{"prompt": "same stage, warmer light"},
			wantExt:  ".png", wantMedia: "image/png",
			withInput: "image",
		},
		{
			name: "image-klein", provides: []string{"image.generate", "image.edit"},
			requires: "has=uv", role: "image.generate",
			request: map[string]any{"prompt": "Nora on stage, blue light", "width": 512, "height": 512},
			wantExt: ".png", wantMedia: "image/png",
		},
		{
			name: "image-klein", provides: []string{"image.generate", "image.edit"},
			requires: "has=uv", role: "image.edit",
			request: map[string]any{"prompt": "same stage, warmer light"},
			wantExt: ".png", wantMedia: "image/png", withInput: "image",
		},
		{
			name: "narrate-local", provides: []string{"narrate"},
			requires: "has=uv has=ffmpeg",
			role:     "narrate",
			request:  map[string]any{"text": "Hello from the opening night."},
			wantExt:  ".wav", wantMedia: "audio/wav",
		},
		{
			name: "transcribe-whisperx", provides: []string{"transcribe"},
			requires: "has=uv has=ffmpeg",
			role:     "transcribe",
			request:  map[string]any{"format": "srt"},
			wantExt:  ".srt", wantMedia: "application/x-subrip",
			withInput: "audio",
		},
	}
}

func writeWAV(t *testing.T, path string) {
	t.Helper()
	head := []byte("RIFF$\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00@\x1f\x00\x00\x80>\x00\x00\x02\x00\x10\x00data\x80>\x00\x00")
	data := append(head, make([]byte, 16000)...)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writePNG(t *testing.T, path string) {
	t.Helper()
	// 1x1 transparent PNG (same bytes as the fixture generator).
	png := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
		0x89, 0x00, 0x00, 0x00, 0x0b, 0x49, 0x44, 0x41,
		0x54, 0x78, 0x9c, 0x63, 0x60, 0x80, 0x02, 0x00,
		0x00, 0x09, 0x00, 0x01, 0xfb, 0x52, 0xb8, 0xa9,
		0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44,
		0xae, 0x42, 0x60, 0x82}
	if err := os.WriteFile(path, png, 0o644); err != nil {
		t.Fatal(err)
	}
}

type fixture struct {
	t          *testing.T
	bin, door  string
	root       string
	rodsDir    string
	stubbin    string
	env        []string
	registered map[string]bool
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	stubbin := filepath.Join(root, "stubbin")
	if err := os.MkdirAll(stubbin, 0o755); err != nil {
		t.Fatal(err)
	}
	stubs := map[string]string{
		"uv": "#!/bin/sh\nexit 0\n", "git": "#!/bin/sh\nexit 0\n",
		"ffmpeg": fakeFFmpeg,
		// timeout drops its duration and execs the rest, so the door's
		// install-hint probe (`timeout 30 ROD --doctor`) works hermetically.
		"timeout": "#!/bin/sh\nshift\nexec \"$@\"\n",
	}
	for name, body := range stubs {
		if err := os.WriteFile(filepath.Join(stubbin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f := &fixture{
		t:          t,
		bin:        bashyBin(t),
		door:       filepath.Join(moduleRoot(t), "examples", "service-door", "service-door.bsh"),
		root:       root,
		stubbin:    stubbin,
		registered: map[string]bool{},
	}
	f.rodsDir = filepath.Join(moduleRoot(t), "examples", "oss-rods")
	for _, d := range []string{"ring", "home", "cache"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fakes := map[string]string{
		"SONG_ACESTEP_PY": fakeWavGen, "IMAGE_QWEN_PY": fakePngGen,
		"IMAGE_KLEIN_PY":   fakePngGen,
		"NARRATE_LOCAL_PY": fakeWavGen, "TRANSCRIBE_WHISPERX_PY": fakeSRTGen,
	}
	f.env = append(os.Environ(),
		"BASHY_COMMANDS_DIR="+filepath.Join(root, "ring"),
		"BASHY_HOME="+filepath.Join(root, "home"),
		"BASHY_HINTS=off", "BASHY_TELEMETRY_QUIET=1",
		"BASHY_SVC_BASHY_BIN="+f.bin,
		"BASHY_OSS_CACHE="+filepath.Join(root, "cache"),
		// Hermetic disk preflight: 100 GiB free regardless of the host volume.
		// The refusal test sets a smaller value later in its env, which wins.
		"OSS_AVAIL_KB_OVERRIDE=104857600",
		"TMPDIR="+root, "TMP="+root, "TEMP="+root,
		"PATH="+stubbin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for hook, script := range fakes {
		p := filepath.Join(root, strings.ToLower(hook)+".sh")
		if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		f.env = append(f.env, hook+"="+p)
	}
	return f
}

// addRod registers rods/<name>.bsh with the record fields from
// DEFAULT_COMMANDS (provides may repeat; requires is one space-time expr).
func (f *fixture) addRod(name string, provides []string, route, requires string) {
	f.t.Helper()
	if f.registered[name] {
		return
	}
	f.registered[name] = true
	args := []string{"commands", "add", name,
		"--set", "exec.0=" + f.bin, "--set", "exec.1=--bashsharp",
		"--set", "exec.2=" + filepath.Join(f.rodsDir, name+".bsh")}
	for i, p := range provides {
		args = append(args, "--set", "provides."+string(rune('0'+i))+"="+p)
	}
	args = append(args, "--set", "route="+route)
	if requires != "" {
		args = append(args, "--set", "requires="+requires)
	}
	for i, e := range []string{"read", "write", "exec", "net"} {
		args = append(args, "--set", "effects."+string(rune('0'+i))+"="+e)
	}
	cmd := exec.Command(f.bin, args...)
	cmd.Env = f.env
	if out, err := cmd.CombinedOutput(); err != nil {
		f.t.Fatalf("commands add %s: %v\n%s", name, err, out)
	}
}

type envelope struct {
	Schema      string              `json:"schema_version"`
	Role        string              `json:"role"`
	Provider    string              `json:"provider"`
	Route       string              `json:"route"`
	Outcome     string              `json:"outcome"`
	Text        string              `json:"text"`
	CostClass   string              `json:"cost_class"`
	RawOutputs  []map[string]string `json:"outputs"`
	Unavailable []map[string]string `json:"unavailable"`
}

func (f *fixture) runDoor(extra []string, args ...string) (envelope, string, int) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.bin, append([]string{"--bashsharp", f.door}, args...)...)
	// extra entries override same-named base entries (last wins).
	merged := map[string]string{}
	order := []string{}
	set := func(e string) {
		k, v, _ := strings.Cut(e, "=")
		if _, ok := merged[k]; !ok {
			order = append(order, k)
		}
		merged[k] = v
	}
	for _, e := range f.env {
		set(e)
	}
	for _, e := range extra {
		set(e)
	}
	for _, k := range order {
		cmd.Env = append(cmd.Env, k+"="+merged[k])
	}
	cmd.Dir = f.root
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		f.t.Fatalf("door %v: %v", args, err)
	}
	var env envelope
	if jerr := json.Unmarshal(out, &env); jerr != nil {
		f.t.Fatalf("door %v: stdout is not one envelope: %v\n%s\nstderr: %s", args, jerr, out, stderr.String())
	}
	if env.Schema != "bashy-svc-v1" {
		f.t.Fatalf("schema_version = %q", env.Schema)
	}
	return env, stderr.String(), code
}

func (f *fixture) requestFile(d rodDef) string {
	f.t.Helper()
	body := map[string]any{"schema_version": "bashy-svc-request-v1"}
	for k, v := range d.request {
		body[k] = v
	}
	switch d.withInput {
	case "image":
		p := filepath.Join(f.root, "init.png")
		writePNG(f.t, p)
		body["image"] = p
	case "audio":
		p := filepath.Join(f.root, "take.wav")
		writeWAV(f.t, p)
		body["audio"] = p
	}
	raw, err := json.Marshal(body)
	if err != nil {
		f.t.Fatal(err)
	}
	p := filepath.Join(f.root, "req.json")
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		f.t.Fatal(err)
	}
	return p
}

// Every rod renders one typed artifact through the door on route oss with
// a fixture generator standing in for the model.
func TestOssRodEnvelopes(t *testing.T) {
	for _, d := range rodDefs() {
		d := d
		t.Run(d.role, func(t *testing.T) {
			f := newFixture(t)
			f.addRod(d.name, d.provides, "oss", d.requires)
			req := f.requestFile(d)
			out := filepath.Join(f.root, "out")
			args := []string{d.role, "--route", "oss", "--out", out, "--json", req}
			if d.role == "image.edit" {
				args = []string{"image.generate", "--role", "image.edit", "--route", "oss", "--out", out, "--json", req}
			}
			env, stderr, code := f.runDoor(nil, args...)
			if code != 0 || env.Outcome != "success" {
				t.Fatalf("exit %d outcome %q\n%s", code, env.Outcome, stderr)
			}
			if env.Provider != d.name || env.Route != "oss" || env.CostClass != "oss" {
				t.Errorf("envelope = %+v", env)
			}
			if env.Role != d.role {
				t.Errorf("role = %q, want %q", env.Role, d.role)
			}
			if len(env.RawOutputs) != 1 {
				t.Fatalf("outputs = %v", env.RawOutputs)
			}
			o := env.RawOutputs[0]
			if !filepath.IsAbs(o["path"]) || !strings.HasSuffix(o["path"], d.wantExt) {
				t.Errorf("output path = %v", o)
			}
			if o["media_type"] != d.wantMedia {
				t.Errorf("media_type = %q, want %q", o["media_type"], d.wantMedia)
			}
			if b, err := os.ReadFile(o["path"]); err != nil || len(b) == 0 {
				t.Errorf("artifact missing or empty: %v %v", o["path"], err)
			}
		})
	}
}

// A missing staged model must stop before any fetch command can run. The
// fixture also checks every generator receives the offline environment above.
func TestOssRodsNeverFetchMissingWeights(t *testing.T) {
	for _, d := range rodDefs() {
		d := d
		t.Run(d.name+"/"+d.role, func(t *testing.T) {
			f := newFixture(t)
			marker := filepath.Join(f.root, "network-fetch")
			for _, name := range []string{"uv", "git", "curl", "wget", "hf", "modelscope"} {
				body := "#!/bin/sh\nprintf '%s\\n' fetch >>'" + marker + "'\nexit 99\n"
				if err := os.WriteFile(filepath.Join(f.stubbin, name), []byte(body), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			req := f.requestFile(d)
			cmd := exec.Command(f.bin, "--bashsharp", filepath.Join(f.rodsDir, d.name+".bsh"))
			cmd.Env = append(append([]string{}, f.env...),
				"SONG_ACESTEP_PY=", "IMAGE_QWEN_PY=", "IMAGE_KLEIN_PY=",
				"NARRATE_LOCAL_PY=", "TRANSCRIBE_WHISPERX_PY=",
				"BASHY_SVC_REQUEST="+req, "BASHY_SVC_ROLE="+d.role, "OSS_AVAIL_KB_OVERRIDE=104857600")
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "staged weight missing") {
				t.Fatalf("missing staged model did not fail closed: %v\n%s", err, out)
			}
			if fileExists(marker) {
				t.Fatal("rod called a network fetch command")
			}
		})
	}
}

func TestSongOfflineServerUsesStagedCheckpoint(t *testing.T) {
	f := newFixture(t)
	root := filepath.Join(f.root, "cache", "bashy", "oss", "song-acestep")
	stage := filepath.Join(root, "models", "Ace-Step1.5")
	for _, part := range []string{"Qwen3-Embedding-0.6B/model.safetensors", "acestep-v15-turbo/model.safetensors", "vae/diffusion_pytorch_model.safetensors"} {
		path := filepath.Join(stage, part)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("staged fixture"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	co := filepath.Join(root, "acestep-1.5")
	api := filepath.Join(co, ".venv", "bin", "acestep-api")
	if err := os.MkdirAll(filepath.Dir(api), 0o755); err != nil {
		t.Fatal(err)
	}
	ready := filepath.Join(co, ".ready-ca1e85fe9430179831e6bc6be790c332190a3866")
	if err := os.WriteFile(ready, []byte("ready"), 0o644); err != nil {
		t.Fatal(err)
	}
	proof := filepath.Join(f.root, "server-env")
	body := "#!/bin/sh\nprintf '%s\\n' \"$ACESTEP_INIT_LLM $ACESTEP_CHECKPOINTS_DIR $HF_HUB_OFFLINE $TRANSFORMERS_OFFLINE $MODELSCOPE_OFFLINE $MS_OFFLINE\" >'" + proof + "'\n"
	if err := os.WriteFile(api, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(extra ...string) (string, error) {
		cmd := exec.Command(f.bin, "--bashsharp", filepath.Join(f.rodsDir, "song-acestep.bsh"), "--serve")
		cmd.Env = append(append([]string{}, f.env...), extra...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := run(); err != nil {
		t.Fatalf("offline server failed: %v\n%s", err, out)
	}
	link := filepath.Join(co, "checkpoints")
	if info, err := os.Stat(link); err != nil || !info.IsDir() {
		t.Fatalf("staged link missing: %v", err)
	}
	if target, err := os.Readlink(link); err != nil || target != stage {
		t.Fatalf("checkpoints = %q, %v", target, err)
	}
	raw, err := os.ReadFile(proof)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.TrimSpace(string(raw)), "false "+stage+" 1 1 1 1"; got != want {
		t.Fatalf("server env = %q, want %q", got, want)
	}
	if out, err := run("SONG_ACESTEP_LM=1.7B"); err == nil || !strings.Contains(out, "staged weight missing") {
		t.Fatalf("unstaged LM started: %v\n%s", err, out)
	}
}

// A rod whose requires fails is unavailable: exit 126 with the rod's own
// install line from its --doctor answer, and the rod never runs.
func TestOssUnavailableInstallHint(t *testing.T) {
	f := newFixture(t)
	// uv and ffmpeg are the song rod's own doctor deps. Removing the stubs
	// and hiding the host PATH makes --doctor report them missing with
	// per-OS install lines; git stays satisfied via /usr/bin/git.
	for _, stub := range []string{"uv", "ffmpeg"} {
		if err := os.Remove(filepath.Join(f.stubbin, stub)); err != nil {
			t.Fatal(err)
		}
	}
	// Build an isolated PATH with symlinks to only the needed tools (no /bin or
	// /usr/bin) so host /usr/bin/ffmpeg cannot leak in even where /bin links to /usr/bin.
	gitOnly := t.TempDir()
	for _, tool := range []string{"git", "sh"} {
		if p, err := exec.LookPath(tool); err == nil {
			if err := os.Symlink(p, filepath.Join(gitOnly, tool)); err != nil {
				t.Fatal(err)
			}
		}
	}
	hermetic := "PATH=" + f.stubbin + string(os.PathListSeparator) + gitOnly
	f.addRod("song-acestep", []string{"song"}, "oss", "has=uv has=ffmpeg has=git")
	req := f.requestFile(rodDef{request: map[string]any{"prompt": "x"}})
	env, stderr, code := f.runDoor([]string{hermetic}, "song", "--route", "oss", "--json", req)
	if code != 126 || env.Outcome != "unavailable" {
		t.Fatalf("exit %d outcome %q", code, env.Outcome)
	}
	if len(env.Unavailable) != 1 || env.Unavailable[0]["provider"] != "song-acestep" {
		t.Fatalf("unavailable = %v", env.Unavailable)
	}
	u := env.Unavailable[0]
	if !strings.Contains(u["reason"], "absent") {
		t.Errorf("reason = %q", u["reason"])
	}
	if !strings.Contains(u["install"], "uv") {
		t.Errorf("install line is not the rod's own remedy: %v", u)
	}
	if !strings.Contains(stderr, "install: "+u["install"]) {
		t.Errorf("stderr lacks the install line:\n%s", stderr)
	}
	if env.Route != "" && env.Route != "oss" {
		t.Errorf("route = %q on an unavailable envelope", env.Route)
	}
}

// The disk-headroom preflight fails closed before any provisioning when
// the cache cannot hold the weights.
func TestOssPreflightRefuses(t *testing.T) {
	f := newFixture(t)
	f.addRod("narrate-local", []string{"narrate"}, "oss", "has=uv has=ffmpeg")
	req := f.requestFile(rodDef{request: map[string]any{"text": "hi"}})
	env, stderr, code := f.runDoor([]string{"OSS_AVAIL_KB_OVERRIDE=100"},
		"narrate", "--route", "oss", "--json", req)
	if code == 0 || env.Outcome == "success" {
		t.Fatalf("preflight passed with 100 KiB free: exit %d %+v", code, env)
	}
	if !strings.Contains(stderr, "GiB free") || !strings.Contains(stderr, "BASHY_OSS_CACHE") {
		t.Errorf("preflight error names no remedy:\n%s", stderr)
	}
}

// --doctor answers without side effects: available with deps present,
// missing with the per-OS install line when they are absent.
func TestOssDoctor(t *testing.T) {
	f := newFixture(t)
	rod := filepath.Join(f.rodsDir, "transcribe-whisperx.bsh")
	run := func(env []string) (map[string]any, int) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, f.bin, "--bashsharp", rod, "--doctor", "--json")
		cmd.Env = append(append([]string{}, f.env...), env...)
		out, err := cmd.Output()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatalf("doctor: %v", err)
		}
		var doc map[string]any
		if jerr := json.Unmarshal(out, &doc); jerr != nil {
			t.Fatalf("doctor is not JSON: %v\n%s", jerr, out)
		}
		return doc, code
	}
	doc, code := run(nil)
	if code != 0 || doc["schema_version"] != "bashy-svc-doctor-v1" || doc["available"] != true {
		t.Fatalf("doctor with deps: exit %d %v", code, doc)
	}
	// Use an isolated dir with no system folder on PATH so host /usr/bin/ffmpeg
	// cannot satisfy the missing-deps check (even where /bin symlinks to /usr/bin).
	emptyBin := t.TempDir()
	doc, code = run([]string{"PATH=" + emptyBin})
	if code != 0 || doc["available"] != false {
		t.Fatalf("doctor without deps: exit %d %v", code, doc)
	}
	missing, _ := doc["missing"].([]any)
	if len(missing) == 0 {
		t.Fatalf("doctor without deps lists nothing missing: %v", doc)
	}
	first, _ := missing[0].(map[string]any)
	if first["need"] == nil || first["install"] == nil || first["install"] == "" {
		t.Errorf("missing entry has no install line: %v", missing)
	}
}

// A request from another schema_version major is refused, not rendered.
func TestOssSchemaMajorRefused(t *testing.T) {
	f := newFixture(t)
	f.addRod("song-acestep", []string{"song"}, "oss", "has=uv has=ffmpeg has=git")
	p := filepath.Join(f.root, "req.json")
	raw, _ := json.Marshal(map[string]any{"schema_version": "bashy-svc-request-v9", "prompt": "x"})
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	env, _, _ := f.runDoor(nil, "song", "--route", "oss", "--json", p)
	if env.Outcome == "success" {
		t.Fatalf("v9 request rendered: %+v", env)
	}
}

// ollamaStub answers /api/tags with models and /api/chat by prefixing each
// numbered line with "ZH:"; drop removes that many lines from the reply.
// Any other path (a pull) is recorded and refused.
func ollamaStub(t *testing.T, models []string, drop int) (*httptest.Server, *[]string) {
	t.Helper()
	var other []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			var list []map[string]string
			for _, m := range models {
				list = append(list, map[string]string{"name": m, "model": m})
			}
			json.NewEncoder(w).Encode(map[string]any{"models": list})
		case "/api/chat":
			var req struct {
				Model    string           `json:"model"`
				Think    *bool            `json:"think"`
				Options  map[string]any   `json:"options"`
				Messages []map[string]any `json:"messages"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Think == nil || *req.Think || req.Options["temperature"] != float64(0) || len(req.Messages) != 2 {
				http.Error(w, "bad chat request", 400)
				return
			}
			lines := strings.Split(strings.TrimSpace(req.Messages[1]["content"].(string)), "\n")
			for i, l := range lines {
				n, text, _ := strings.Cut(l, ". ")
				lines[i] = n + ". ZH:" + text
			}
			lines = lines[:len(lines)-drop]
			json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": "<think>\n</think>\n" + strings.Join(lines, "\n")}})
		default:
			mu.Lock()
			other = append(other, r.URL.Path)
			mu.Unlock()
			http.Error(w, "not served", 404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &other
}

func (f *fixture) cuesRequest(target string) string {
	f.t.Helper()
	srt := filepath.Join(f.root, "en.srt")
	body := "1\n00:00:01,000 --> 00:00:02,500\nHello there\n\n2\n00:00:03,000 --> 00:00:04,250\nSecond <i>line</i>\nwraps\n\n3\n00:00:05,000 --> 00:00:06,000\nThird\n"
	if err := os.WriteFile(srt, []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"schema_version": "bashy-svc-request-v1", "cues": srt, "source_language": "en", "target_language": target})
	p := filepath.Join(f.root, "translate.json")
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		f.t.Fatal(err)
	}
	return p
}

// The translate rod (Sprint 634): one chat request for the whole cue list,
// translation.srt on the input's timestamps; a short reply fails loudly and
// an unstaged model is refused without a pull.
func TestTranslateOllamaRod(t *testing.T) {
	f := newFixture(t)
	f.addRod("translate-ollama", []string{"translate"}, "oss", "has=curl has=jq")
	req := f.cuesRequest("zh")

	srv, other := ollamaStub(t, []string{"qwen3:8b"}, 0)
	env, stderr, code := f.runDoor([]string{"TRANSLATE_OLLAMA_URL=" + srv.URL}, "translate", "--route", "oss", "--out", filepath.Join(f.root, "out"), "--json", req)
	if code != 0 || env.Outcome != "success" || env.Provider != "translate-ollama" || env.CostClass != "oss" || len(env.RawOutputs) != 1 {
		t.Fatalf("exit %d envelope %+v\n%s", code, env, stderr)
	}
	got, _ := os.ReadFile(env.RawOutputs[0]["path"])
	want := "1\n00:00:01,000 --> 00:00:02,500\nZH:Hello there\n\n2\n00:00:03,000 --> 00:00:04,250\nZH:Second line wraps\n\n3\n00:00:05,000 --> 00:00:06,000\nZH:Third\n\n"
	if string(got) != want || env.RawOutputs[0]["media_type"] != "application/x-subrip" {
		t.Fatalf("translation.srt:\n%q\nwant\n%q", got, want)
	}

	short, _ := ollamaStub(t, []string{"qwen3:8b"}, 1)
	env, stderr, code = f.runDoor([]string{"TRANSLATE_OLLAMA_URL=" + short.URL}, "translate", "--route", "oss", "--out", filepath.Join(f.root, "out2"), "--json", req)
	if code != 1 || env.Outcome != "error" || !strings.Contains(stderr, "returned 2 numbered line(s) for 3 cue(s)") {
		t.Fatalf("short reply: exit %d %+v\n%s", code, env, stderr)
	}
	if fileExists(filepath.Join(f.root, "out2", "translation.srt")) {
		t.Fatal("short reply wrote a translation")
	}

	unstaged, pulls := ollamaStub(t, []string{"llama3:8b"}, 0)
	env, stderr, code = f.runDoor([]string{"TRANSLATE_OLLAMA_URL=" + unstaged.URL}, "translate", "--route", "oss", "--out", filepath.Join(f.root, "out3"), "--json", req)
	if code != 1 || env.Outcome != "error" || !strings.Contains(stderr, "ollama pull qwen3:8b") || len(*pulls) != 0 || len(*other) != 0 {
		t.Fatalf("unstaged model: exit %d %+v pulls %v\n%s", code, env, *pulls, stderr)
	}
}

// --doctor is read-only and checks a registered ollama command (never a
// bare PATH name) that lists the pinned tag.
func TestTranslateOllamaDoctor(t *testing.T) {
	f := newFixture(t)
	rod := filepath.Join(f.rodsDir, "translate-ollama.bsh")
	list := filepath.Join(f.root, "ollama-list")
	marker := filepath.Join(f.root, "ollama-args")
	fake := "#!/bin/sh\necho \"$*\" >>'" + marker + "'\ncat '" + list + "'\n"
	if err := os.WriteFile(filepath.Join(f.root, "fake-ollama"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	// A bare `ollama` on PATH must not satisfy the doctor.
	if err := os.WriteFile(filepath.Join(f.stubbin, "ollama"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	doctor := func(extra ...string) map[string]any {
		cmd := exec.Command(f.bin, "--bashsharp", rod, "--doctor", "--json")
		cmd.Env = append(append([]string{}, f.env...), extra...)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("doctor: %v\n%s", err, out)
		}
		var doc map[string]any
		if err := json.Unmarshal(out, &doc); err != nil {
			t.Fatalf("doctor is not JSON: %v\n%s", err, out)
		}
		return doc
	}
	missingNeed := func(doc map[string]any) string {
		m, _ := doc["missing"].([]any)
		if len(m) == 0 {
			return ""
		}
		e, _ := m[len(m)-1].(map[string]any)
		return e["need"].(string) + " | " + e["install"].(string)
	}
	os.WriteFile(list, []byte("NAME            ID              SIZE      MODIFIED\nqwen3:8b        500a1f067a9f    5.2 GB    1 hour ago\n"), 0o644)
	if doc := doctor("TRANSLATE_OLLAMA_COMMAND=ollama-fixture"); doc["available"] != false || !strings.Contains(missingNeed(doc), "registered command ollama-fixture") {
		t.Fatalf("unregistered ollama: %v", doc)
	}
	reg := exec.Command(f.bin, "commands", "add", "ollama-fixture", "--set", "exec.0="+filepath.Join(f.root, "fake-ollama"), "--set", "effects.0=read", "--set", "effects.1=exec")
	reg.Env = f.env
	if out, err := reg.CombinedOutput(); err != nil {
		t.Fatalf("register: %v\n%s", err, out)
	}
	if doc := doctor("TRANSLATE_OLLAMA_COMMAND=ollama-fixture"); doc["available"] != true {
		t.Fatalf("registered ollama with the model: %v", doc)
	}
	os.WriteFile(list, []byte("NAME            ID              SIZE      MODIFIED\nqwen3:4b        aaaa            2.5 GB    1 hour ago\n"), 0o644)
	if doc := doctor("TRANSLATE_OLLAMA_COMMAND=ollama-fixture"); doc["available"] != false || !strings.Contains(missingNeed(doc), "ollama-fixture pull qwen3:8b") {
		t.Fatalf("model not staged: %v", doc)
	}
	args, _ := os.ReadFile(marker)
	if strings.TrimSpace(strings.ReplaceAll(string(args), "\n", " ")) != "list list" {
		t.Fatalf("doctor ran more than `ollama list`: %q", args)
	}
}

func TestTextOllamaSharedClient(t *testing.T) {
	f := newFixture(t)
	f.addRod("translate-ollama", []string{"translate", "text"}, "oss", "has=curl has=jq")
	var temperature float64 = 0.7
	var reply = `{"lyrics":["Local morning","Local sky"]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"qwen3:8b"}]}`))
		case "/api/chat":
			var req struct {
				Model    string              `json:"model"`
				Think    *bool               `json:"think"`
				Format   map[string]any      `json:"format"`
				Options  map[string]any      `json:"options"`
				Messages []map[string]string `json:"messages"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			if req.Model != "qwen3:8b" || req.Think == nil || *req.Think || req.Options["temperature"] != temperature || req.Format["type"] != "object" {
				t.Errorf("bad drafting request: %+v", req)
			}
			if len(req.Messages) != 2 || !strings.Contains(req.Messages[1]["content"], "Morning") {
				t.Errorf("missing brief: %+v", req)
			}
			json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": reply}})
		default:
			t.Errorf("unexpected endpoint: %s", r.URL.Path)
			http.Error(w, "forbidden", 400)
		}
	}))
	defer srv.Close()
	for i, body := range []string{
		`{"schema_version":"bashy-svc-request-v1","brief":"Morning","kind":"lyrics","count":2,"language":"en"}`,
		`{"schema_version":"bashy-svc-request-v1","brief":"Morning","kind":"shots","temperature":0.4,"storyboard":{"shots":[{"character":"lead"}]}}`,
		`{"schema_version":"bashy-svc-request-v1","brief":"Morning","kind":"prompts","temperature":0.4}`,
	} {
		if i > 0 {
			temperature = 0.4
			reply = `{"shots":[{"index":0,"prompt":"Soft daylight"}]}`
		}
		p := filepath.Join(f.root, "text-request.json")
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		env, stderr, code := f.runDoor([]string{"TRANSLATE_OLLAMA_URL=" + srv.URL}, "text", "--route", "oss", "--out", filepath.Join(f.root, "text-out"), "--json", p)
		if code != 0 || env.Outcome != "success" || env.Provider != "translate-ollama" || env.CostClass != "oss" || len(env.RawOutputs) != 1 {
			t.Fatalf("text: %+v %d %s", env, code, stderr)
		}
		b, err := os.ReadFile(filepath.Join(f.root, "text-out", "text.json"))
		if err != nil || strings.TrimSpace(string(b)) != reply {
			t.Fatalf("reply: %s %v", b, err)
		}
	}
}

// prerenderedTakes writes a takes dir: clip 03.mp4 (synthetic, real ffmpeg)
// and takes.json mapping shot 03 to it with its sha256 and provenance, and
// registers ffmpeg plus animate-prerendered (accepts /takes_dir) in the ring.
func (f *fixture) prerenderedTakes() string {
	f.t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil || strings.HasPrefix(ffmpeg, f.stubbin) {
		f.t.Skip("animate-prerendered decodes the take with a real ffmpeg")
	}
	takes := filepath.Join(f.root, "takes")
	if err := os.MkdirAll(takes, 0o755); err != nil {
		f.t.Fatal(err)
	}
	clip := filepath.Join(takes, "03.mp4")
	if out, err := exec.Command(ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc=size=160x90:rate=10:duration=1",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", clip).CombinedOutput(); err != nil {
		f.t.Fatalf("ffmpeg fixture clip: %v\n%s", err, out)
	}
	b, _ := os.ReadFile(clip)
	sum := sha256.Sum256(b)
	manifest := map[string]any{"schema_version": "bashy-film-takes-v1", "takes": map[string]any{
		"03": map[string]any{"file": "03.mp4", "provider": "aws-ec2", "model": "InfiniteTalk", "revision": "abc123",
			"instance_type": "g5.xlarge", "elapsed_s": 300, "cost_usd": 0.5, "sha256": hex.EncodeToString(sum[:])},
	}}
	raw, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(takes, "takes.json"), raw, 0o644); err != nil {
		f.t.Fatal(err)
	}
	for _, args := range [][]string{
		{"commands", "add", "ffmpeg", "--set", "exec.0=" + ffmpeg, "--set", "effects.0=read", "--set", "effects.1=write", "--set", "effects.2=exec"},
		{"commands", "add", "animate-prerendered", "--set", "exec.0=" + f.bin, "--set", "exec.1=--bashsharp", "--set", "exec.2=" + filepath.Join(f.rodsDir, "animate-prerendered.bsh"),
			"--set", "provides.0=animate", "--set", "route=oss", "--set", "requires=has=ffmpeg",
			"--set", "accepts.0.path=/takes_dir", "--set", "accepts.0.pattern=.",
			"--set", "effects.0=read", "--set", "effects.1=write", "--set", "effects.2=exec"},
	} {
		cmd := exec.Command(f.bin, args...)
		cmd.Env = f.env
		if out, err := cmd.CombinedOutput(); err != nil {
			f.t.Fatalf("bashy %v: %v\n%s", args, err, out)
		}
	}
	return takes
}

func (f *fixture) prerenderedRequest(shot any, takes string) string {
	f.t.Helper()
	raw, _ := json.Marshal(map[string]any{"schema_version": "bashy-svc-request-v1", "shot": shot, "takes_dir": takes,
		"image": filepath.Join(f.root, "still.png"), "audio": filepath.Join(f.root, "take.wav")})
	p := filepath.Join(f.root, "prerendered.json")
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		f.t.Fatal(err)
	}
	return p
}

// Sprint 635: the prerendered-take rod returns the mapped clip with its
// provenance, fails a missing take or a sha256 mismatch, and is offered by
// the selector only to a request that carries takes_dir.
func TestAnimatePrerenderedRod(t *testing.T) {
	f := newFixture(t)
	takes := f.prerenderedTakes()
	out := filepath.Join(f.root, "out")

	// shot 3 (a number) finds key 03.
	env, stderr, code := f.runDoor(nil, "animate", "--route", "oss", "--json", "--out", out, f.prerenderedRequest(3, takes))
	if code != 0 || env.Outcome != "success" || env.Provider != "animate-prerendered" || env.CostClass != "oss" || len(env.RawOutputs) != 1 ||
		env.RawOutputs[0]["media_type"] != "video/mp4" || env.Text != "prerendered take 03: InfiniteTalk@abc123 on g5.xlarge via aws-ec2 (USD 0.50), 300 s, sha256 verified" {
		t.Fatalf("prerendered take: exit %d %+v\n%s", code, env, stderr)
	}
	got, _ := os.ReadFile(env.RawOutputs[0]["path"])
	want, _ := os.ReadFile(filepath.Join(takes, "03.mp4"))
	if len(got) == 0 || string(got) != string(want) {
		t.Fatalf("output %s is not the take", env.RawOutputs[0]["path"])
	}

	// No take for shot 04: an error, never a fallback clip.
	env, stderr, code = f.runDoor(nil, "animate", "--route", "oss", "--json", "--out", filepath.Join(f.root, "out4"), f.prerenderedRequest("04", takes))
	if code == 0 || env.Outcome != "error" || len(env.RawOutputs) != 0 || !strings.Contains(env.Text+stderr, "no take for shot 04") {
		t.Fatalf("missing take: exit %d %+v\n%s", code, env, stderr)
	}

	// A clip whose sha256 differs from takes.json is refused.
	if err := os.WriteFile(filepath.Join(takes, "03.mp4"), append(want, 0), 0o644); err != nil {
		t.Fatal(err)
	}
	env, stderr, code = f.runDoor(nil, "animate", "--route", "oss", "--json", "--out", filepath.Join(f.root, "out5"), f.prerenderedRequest("03", takes))
	if code == 0 || env.Outcome != "error" || !strings.Contains(env.Text+stderr, "sha256 mismatch for shot 03") {
		t.Fatalf("sha mismatch: exit %d %+v\n%s", code, env, stderr)
	}

	// A request without takes_dir never selects the rod.
	p := filepath.Join(f.root, "plain.json")
	os.WriteFile(p, []byte(`{"schema_version":"bashy-svc-request-v1","image":"x.png","audio":"x.wav"}`), 0o644)
	env, _, code = f.runDoor(nil, "animate", "--route", "oss", "--json", p)
	if code != 126 || env.Outcome != "unavailable" {
		t.Fatalf("request without takes_dir: exit %d %+v", code, env)
	}
}

// --doctor --json is read-only: registered ffmpeg and a readable takes dir.
func TestAnimatePrerenderedDoctor(t *testing.T) {
	f := newFixture(t)
	takes := f.prerenderedTakes()
	rod := filepath.Join(f.rodsDir, "animate-prerendered.bsh")
	doctor := func(env []string, args ...string) map[string]any {
		cmd := exec.Command(f.bin, append([]string{"--bashsharp", rod, "--doctor", "--json"}, args...)...)
		cmd.Env = append(append([]string{}, f.env...), env...)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("doctor: %v\n%s", err, out)
		}
		var doc map[string]any
		if err := json.Unmarshal(out, &doc); err != nil || doc["schema_version"] != "bashy-svc-doctor-v1" {
			t.Fatalf("doctor is not a doctor document: %v\n%s", err, out)
		}
		return doc
	}
	before, _ := os.ReadDir(takes)
	if doc := doctor(nil, "--takes", takes); doc["available"] != true {
		t.Fatalf("doctor with ffmpeg and takes: %v", doc)
	}
	doc := doctor(nil, "--takes", filepath.Join(f.root, "missing"))
	if doc["available"] != false || !strings.Contains(fmtJSON(doc["missing"]), "takes dir readable") {
		t.Fatalf("doctor with a missing takes dir: %v", doc)
	}
	// An empty ring (no registered ffmpeg) and an isolated PATH with no system
	// folders so host /usr/bin/ffmpeg cannot leak in (even where /bin -> /usr/bin).
	empty := filepath.Join(f.root, "empty-ring")
	os.MkdirAll(empty, 0o755)
	emptyBin := t.TempDir()
	doc = doctor([]string{"BASHY_COMMANDS_DIR=" + empty, "PATH=" + emptyBin})
	if doc["available"] != false || !strings.Contains(fmtJSON(doc["missing"]), "registered command ffmpeg") {
		t.Fatalf("doctor without ffmpeg: %v", doc)
	}
	after, _ := os.ReadDir(takes)
	if len(before) != len(after) {
		t.Fatalf("doctor changed the takes dir: %v -> %v", before, after)
	}
}

func fmtJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
