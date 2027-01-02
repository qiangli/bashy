// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Focused tests for the bashy-defaults Bash# command (Sprint 588 D2).
//
// The script drives `bashy src fetch|upgrade` and `bashy commands show|add`.
// Every test points BASHY_HOME at a temp dir and BASHY_DEFAULTS_BASHY_BIN at
// a fake that records its argv, simulates the source pin and keeps a
// one-file-per-command registry, so a real registry is never touched.
package bashydefaults

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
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
	buildDir, err = os.MkdirTemp("", "bashy-defaults-*")
	if err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(buildDir)
	os.Exit(code)
}

// moduleRoot is the bashy repository root (the directory holding cmd/bashy);
// this example is its own Go module, so the nearest go.mod is not it.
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
	if bin := os.Getenv("DEFAULTS_BASHY_BIN"); bin != "" {
		return bin
	}
	buildOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		bin := filepath.Join(buildDir, "bashy")
		if runtime.GOOS == "windows" {
			bin += ".exe"
		}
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

// fakeBashy: src fetch|upgrade lay out a pin with every default command and
// two kb pages; commands show NAME --json prints the stored exec path (exit 1
// when unregistered); commands add NAME ... records exec.2.
const fakeBashy = `#!/bin/sh
echo "$*" >> "$FAKE_LOG"
src="$BASHY_HOME/src/github.com/qiangli/bashy"
case "$1 $2" in
  "src path") printf "%s\n" "$src" ;;
  "src show") printf "command: self\nrepo: bashy\ncommit: 1234567890abcdef1234567890abcdef12345678\n" ;;
  "src upgrade") [ "$#" = 4 ] && [ "$4" = 1234567890abcdef1234567890abcdef12345678 ] || exit 1
    mkdir -p "$src/examples" ;;
  "src fetch")
    [ -z "${FAKE_FETCH_FAIL:-}" ] || exit 1
    mkdir -p "$src/bundled/outpost-profile" "$src/examples/share-docs" "$src/examples/share-route-satellite" "$src/examples/backup-pull" "$src/examples/workflow" "$src/examples/triage" "$src/examples/inventory" "$src/examples/vendor-recheck" "$src/examples/satellite-member" "$src/examples/onboard" "$src/examples/satellite-provision" "$src/examples/media" "$src/examples/film" "$src/examples/record" "$src/examples/cast" "$src/examples/chrome" "$src/examples/service-door" "$src/bundled/defaults" "$src/examples/oss-rods" "$src/examples/api-rods" "$src/examples/shape-feed" "$src/examples/ask-route" "$src/bundled/apps" "$src/bundled/toolbox" "$src/kb/defaults/pages"
    : > "$src/bundled/outpost-profile/outpost-profile.bsh"
    : > "$src/examples/inventory/inventory.bsh"
    mkdir -p "$src/bundled/outpost-check" "$src/examples/sprint-drive"
    : > "$src/bundled/outpost-check/outpost-check.bsh"
    : > "$src/examples/sprint-drive/sprint-drive.bsh"
    : > "$src/examples/vendor-recheck/vendor-recheck.bsh"
    : > "$src/examples/satellite-member/satellite-member.bsh"
    : > "$src/examples/onboard/onboard.bsh"
    : > "$src/examples/satellite-provision/satellite-provision.bsh"
    : > "$src/examples/media/media.bsh"
    mkdir -p "$src/examples/showcase"
    : > "$src/examples/showcase/showcase.bsh"
    : > "$src/examples/film/film.bsh"
    : > "$src/examples/film/lipsync.bsh"
    : > "$src/examples/record/record.bsh"
    : > "$src/examples/cast/cast.bsh"
    : > "$src/examples/chrome/chrome.bsh"
    : > "$src/examples/service-door/service-door.bsh"
    : > "$src/examples/service-door/song-suno.bsh"
    : > "$src/examples/service-door/image-chatgpt.bsh"
    : > "$src/examples/service-door/animate-kling.bsh"
    : > "$src/examples/service-door/search-provider.bsh"
    : > "$src/examples/service-door/search-claude.bsh"
    : > "$src/examples/service-door/search-codex.bsh"
    : > "$src/examples/service-door/search-agy.bsh"
    : > "$src/examples/service-door/search-muse.bsh"
    : > "$src/bundled/defaults/bashy-defaults.bsh"
    : > "$src/examples/oss-rods/song-acestep.bsh"
    : > "$src/examples/oss-rods/image-qwen.bsh"
    : > "$src/examples/oss-rods/image-klein.bsh"
    : > "$src/examples/oss-rods/narrate-local.bsh"
    : > "$src/examples/oss-rods/transcribe-whisperx.bsh"
    : > "$src/examples/oss-rods/translate-ollama.bsh"
    : > "$src/examples/oss-rods/animate-prerendered.bsh"
    : > "$src/examples/oss-rods/animate-echomimic.bsh"
    : > "$src/examples/api-rods/replicate-media.bsh"
    : > "$src/examples/api-rods/replicate.yaml"
    : > "$src/examples/shape-feed/shape-feed.bsh"
    : > "$src/examples/ask-route/ask-route.bsh"
    : > "$src/examples/share-docs/share-docs.bsh"
    : > "$src/examples/share-route-satellite/share-route-satellite.bsh"
    : > "$src/examples/workflow/workflow.bsh"
    : > "$src/examples/triage/triage.bsh"
    : > "$src/bundled/apps/apps.bsh"
    mkdir -p "$src/bundled/today" "$src/bundled/board/tasks"
    : > "$src/bundled/board/tasks/tasks.bsh"
    mkdir -p "$src/examples/artisan" "$src/examples/storefront" "$src/examples/professional" "$src/examples/household" "$src/examples/club"
    : > "$src/examples/club/club.bsh"
    mkdir -p "$src/examples/club-notify" "$src/bundled/shape-lint"
    : > "$src/examples/club-notify/club-notify.bsh"
    mkdir -p "$src/examples/posting"; : > "$src/examples/posting/posting.bsh"
    : > "$src/bundled/shape-lint/shape-lint.bsh"
    : > "$src/examples/household/household.bsh"
    : > "$src/examples/professional/professional.bsh"
    : > "$src/examples/artisan/artisan.bsh"
    : > "$src/examples/storefront/storefront.bsh"
    : > "$src/bundled/today/today.bsh"
    printf '<main>Today</main>' > "$src/bundled/today/card.html"
    : > "$src/bundled/toolbox/toolbox.bsh"
    : > "$src/bundled/apps/sources.yaml"
    : > "$src/bundled/apps/starters.yaml"
    : > "$src/examples/backup-pull/backup-pull.bsh"
    : > "$src/kb/defaults/pages/a.md"; : > "$src/kb/defaults/pages/b.md"
    ;;
  "commands show")
    [ -f "$FAKE_REG/$3" ] || exit 1
    printf '{"name":"%s","exec":["bashy","--bashsharp","%s"]}\n' "$3" "$(cat "$FAKE_REG/$3")"
    ;;
  "commands rm") rm -f "$FAKE_REG/$3" ;;
  "commands add")
    [ "$3" != "${FAKE_ADD_FAIL:-}" ] || exit 1
    name=$3; shift 3; prev=""
    for a in "$@"; do
      case "$a" in exec.2=*) printf '%s' "${a#exec.2=}" > "$FAKE_REG/$name" ;; exec.3=*) printf '%s' "${a#exec.3=}" > "$FAKE_REG/$name.role" ;; esac
    done
    ;;
  "app show") [ -f "$FAKE_REG/shaped-$3" ] || exit 1 ;;
  "--bashsharp $src/bundled/today/today.bsh") [ -z "${FAKE_BASE_FAIL:-}" ] || [ "$4" != --base ] || exit 1
    [ -z "${FAKE_TODAY_FAIL:-}" ] && [ "$3" = install ] && : > "$FAKE_REG/shaped-today" ;;
  "--bashsharp $src/bundled/board/tasks/tasks.bsh") [ "$3" = install ] && : > "$FAKE_REG/shaped-tasks" ;;
  "tool show") [ -f "$FAKE_REG/tool-replicate-media" ] || exit 1 ;;
  "tool add") [ -z "${FAKE_TOOL_FAIL:-}" ] || exit 1; : > "$FAKE_REG/tool-replicate-media" ;;
  *) echo "fake bashy: unexpected $*" >&2; exit 1 ;;
esac
`

type fixture struct {
	t                           *testing.T
	bin, script, home, reg, log string
	fake                        string
	extraEnv                    []string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake bashy is a POSIX shell fixture")
	}
	root := t.TempDir()
	f := &fixture{
		t:      t,
		bin:    bashyBin(t),
		script: filepath.Join(moduleRoot(t), "bundled", "defaults", "bashy-defaults.bsh"),
		home:   filepath.Join(root, "bhome"),
		reg:    filepath.Join(root, "reg"),
		log:    filepath.Join(root, "calls.log"),
		fake:   filepath.Join(root, "fakebashy"),
	}
	for _, d := range []string{f.home, f.reg} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(f.fake, []byte(fakeBashy), 0o755); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) run(args ...string) (string, int) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.bin, append([]string{"--bashsharp", f.script}, args...)...)
	cmd.Env = append(os.Environ(),
		"BASHY_HOME="+f.home, "HOME="+filepath.Dir(f.home), "BASHY_HINTS=off",
		"BASHY_DEFAULTS_BASHY_BIN="+f.fake, "FAKE_LOG="+f.log, "FAKE_REG="+f.reg, "BASHY_COMMANDS_DIR="+filepath.Join(f.reg, "commands"))
	cmd.Env = append(cmd.Env, f.extraEnv...)
	cmd.Dir = filepath.Dir(f.home)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		f.t.Fatalf("run %v: %v", args, err)
	}
	return string(out), code
}

func (f *fixture) registered(name string) string {
	b, _ := os.ReadFile(filepath.Join(f.reg, name))
	return string(b)
}

// own registers name to a script of the user's that exists, and returns its
// path. A registration whose script is gone is repaired, not kept.
func (f *fixture) own(name, file string) string {
	f.t.Helper()
	p := filepath.Join(filepath.Dir(f.home), file)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.reg, name), []byte(p), 0o644); err != nil {
		f.t.Fatal(err)
	}
	return p
}

func (f *fixture) calls() string {
	b, _ := os.ReadFile(f.log)
	return string(b)
}

func (f *fixture) pin(rel string) string {
	return filepath.Join(f.home, "src", "github.com", "qiangli", "bashy", filepath.FromSlash(rel))
}

// askedNames lists the commands that only --only NAME sets up.
func askedNames(t *testing.T) (names []string) {
	t.Helper()
	data, err := os.ReadFile("bashy-defaults.bsh")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if name, _, ok := strings.Cut(line, "|"); ok && strings.HasPrefix(name, "+") {
			names = append(names, name[1:])
		}
	}
	if len(names) < 10 {
		t.Fatalf("only %d commands are marked with +", len(names))
	}
	return names
}

// A computer that has such a command keeps it, and an update keeps it current;
// one that does not have it does not get it. A script of the person's own under
// that name is left alone. status says how to set one up.
func TestApplyKeepsAskedCommandsThatAreThere(t *testing.T) {
	f := newFixture(t)
	if out, code := f.run("apply", "--only", "tavily,song-replicate"); code != 0 {
		t.Fatalf("apply --only: exit %d\n%s", code, out)
	}
	own := f.own("brave", "my-brave.sh")
	if err := os.WriteFile(f.log, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, code := f.run("apply", "--upgrade"); code != 0 {
		t.Fatalf("apply --upgrade: exit %d\n%s", code, out)
	}
	for _, name := range askedNames(t) {
		added := strings.Contains(f.calls(), "commands add "+name+" ")
		if want := name == "tavily" || name == "song-replicate"; added != want {
			t.Errorf("update registered %s: %v, want %v", name, added, want)
		}
	}
	if got := f.registered("brave"); got != own {
		t.Errorf("brave = %q, want the person's own %q", got, own)
	}
	if !fileExists(filepath.Join(f.reg, "tool-replicate-media")) {
		t.Error("the update lost the tool record of song-replicate")
	}
	out, _ := f.run("status")
	if !strings.Contains(out, "apply --only serper") || strings.Contains(out, "apply --only tavily") {
		t.Errorf("status does not say how to set up serper:\n%s", out)
	}
}

// apply on a fresh install fetches the pin, registers every default command
// from it and reports the kb defaults; a second apply is a no-op fetch-wise.
func TestApplyFetchesRegistersAndReports(t *testing.T) {
	f := newFixture(t)
	out, code := f.run("apply", "--verbose")
	if code != 0 {
		t.Fatalf("apply: exit %d\n%s", code, out)
	}
	// A new computer does not get these; by name each is set up.
	asked := askedNames(t)
	for _, name := range append([]string{"replicate-media"}, asked...) {
		if f.registered(name) != "" || strings.Contains(out, name+": ") || fileExists(filepath.Join(f.reg, "tool-"+name)) {
			t.Errorf("a new setup has %s, which must only be set up when asked for", name)
		}
	}
	more, code := f.run("apply", "--verbose", "--only", strings.Join(asked, ","))
	if code != 0 {
		t.Fatalf("apply --only: exit %d\n%s", code, more)
	}
	out += more
	for _, want := range []string{"fetched the bashy source pin", "outpost-profile: registered", "outpost-check: registered", "sprint-drive: registered", "inventory: registered", "vendor-recheck: registered", "satellite-member: registered", "onboard: registered", "satellite-provision: registered", "media: registered", "film: registered", "showcase: registered", "record: registered", "cast: registered", "chrome: registered", "chrome-open: registered", "plan: registered", "image: registered", "narrate: registered", "song: registered", "animate: registered", "tavily: registered", "brave: registered", "serper: registered", "search-claude: registered", "search-codex: registered", "search-agy: registered", "search-muse: registered", "shape-feed: registered", "ask-route: registered", "share-docs: registered", "share-route-satellite: registered", "backup-pull: registered", "workflow: registered", "triage: registered", "apps: registered", "today: registered", "artisan: registered", "storefront: registered", "professional: registered", "household: registered", "club: registered", "club-notify: registered", "posting: registered", "shape-lint: registered", "toolbox: registered", "bashy-defaults: registered", "kb defaults: 2 page(s)", "song-acestep: registered", "image-klein: registered", "narrate-local: registered", "transcribe-whisperx: registered", "translate-ollama: registered", "animate-prerendered: registered", "animate-echomimic: registered", "film-lipsync: registered", "translate: registered", "song-replicate: registered", "image-replicate: registered", "animate-replicate: registered", "replicate-media: registered"} {
		if !strings.Contains(out, want) {
			t.Errorf("apply output missing %q:\n%s", want, out)
		}
	}
	if got, want := f.registered("outpost-profile"), f.pin("bundled/outpost-profile/outpost-profile.bsh"); got != want {
		t.Errorf("outpost-profile exec = %q, want %q", got, want)
	}
	for name, rel := range map[string]string{
		"apps":          "bundled/apps/apps.bsh",
		"sprint-drive":  "examples/sprint-drive/sprint-drive.bsh",
		"today":         "bundled/today/today.bsh",
		"tasks":         "bundled/board/tasks/tasks.bsh",
		"artisan":       "examples/artisan/artisan.bsh",
		"storefront":    "examples/storefront/storefront.bsh",
		"professional":  "examples/professional/professional.bsh",
		"household":     "examples/household/household.bsh",
		"club":          "examples/club/club.bsh",
		"club-notify":   "examples/club-notify/club-notify.bsh",
		"posting":       "examples/posting/posting.bsh",
		"shape-lint":    "bundled/shape-lint/shape-lint.bsh",
		"toolbox":       "bundled/toolbox/toolbox.bsh",
		"media":         "examples/media/media.bsh",
		"film":          "examples/film/film.bsh",
		"showcase":      "examples/showcase/showcase.bsh",
		"film-lipsync":  "examples/film/lipsync.bsh",
		"record":        "examples/record/record.bsh",
		"cast":          "examples/cast/cast.bsh",
		"chrome":        "examples/chrome/chrome.bsh",
		"chrome-open":   "examples/chrome/chrome.bsh",
		"plan":          "examples/service-door/service-door.bsh",
		"image":         "examples/service-door/service-door.bsh",
		"song":          "examples/service-door/service-door.bsh",
		"animate":       "examples/service-door/service-door.bsh",
		"brave":         "examples/service-door/search-provider.bsh",
		"search-claude": "examples/service-door/search-claude.bsh",
	} {
		if got, want := f.registered(name), f.pin(rel); got != want {
			t.Errorf("%s exec = %q, want %q", name, got, want)
		}
	}
	if !slices.ContainsFunc(strings.Split(f.calls(), "\n"), func(call string) bool {
		return strings.HasPrefix(call, "commands add today ") &&
			strings.Contains(call, "show me my brief") && strings.Contains(call, "show me today") &&
			strings.HasSuffix(call, "--set ui=card.html")
	}) {
		t.Error("Today registration missing a Brief prompt or its view")
	}
	card, err := os.ReadFile(filepath.Join(f.reg, "commands", "card.html"))
	if err != nil || string(card) != "<main>Today</main>" {
		t.Fatalf("installed Today view = %q, err = %v", card, err)
	}
	for _, name := range []string{"today", "tasks"} {
		if _, err := os.Stat(filepath.Join(f.reg, "shaped-"+name)); err != nil {
			t.Errorf("default shaped app %s: %v", name, err)
		}
	}
	// Service verbs pass their open role as the door's first fixed argument.
	for name, role := range map[string]string{"chrome-open": "open", "plan": "plan", "image": "image.generate", "narrate": "narrate", "song": "song", "animate": "animate", "translate": "translate"} {
		if got := f.registered(name + ".role"); got != role {
			t.Errorf("%s role = %q, want %q", name, got, role)
		}
	}
	// Verify example requirements and OSS provider registrations.
	for _, want := range []string{
		"commands add song-acestep --set exec.0=bashy --set exec.1=--bashsharp --set exec.2=" + f.pin("examples/oss-rods/song-acestep.bsh") + " --set provides.0=song --set route=oss --set requires=has=uv has=ffmpeg has=git",
		"commands add image-klein --set exec.0=bashy --set exec.1=--bashsharp --set exec.2=" + f.pin("examples/oss-rods/image-klein.bsh") + " --set provides.0=image.generate --set provides.1=image.edit --set route=oss --set requires=has=uv",
		"commands add showcase --set exec.0=bashy --set exec.1=--bashsharp --set exec.2=" + f.pin("examples/showcase/showcase.bsh") + " --set requires=has=uv has=ffmpeg",
		"commands add narrate-local --set exec.0=bashy --set exec.1=--bashsharp --set exec.2=" + f.pin("examples/oss-rods/narrate-local.bsh") + " --set provides.0=narrate --set route=oss --set requires=has=uv has=ffmpeg",
		"commands add transcribe-whisperx --set exec.0=bashy --set exec.1=--bashsharp --set exec.2=" + f.pin("examples/oss-rods/transcribe-whisperx.bsh") + " --set provides.0=transcribe --set route=oss --set requires=has=uv has=ffmpeg",
		"commands add translate-ollama --set exec.0=bashy --set exec.1=--bashsharp --set exec.2=" + f.pin("examples/oss-rods/translate-ollama.bsh") + " --set provides.0=translate --set provides.1=text --set route=oss --set requires=has=curl",
		// Sprint 635: offered only to a request that carries a takes directory.
		"commands add animate-prerendered --set exec.0=bashy --set exec.1=--bashsharp --set exec.2=" + f.pin("examples/oss-rods/animate-prerendered.bsh") + " --set provides.0=animate --set route=oss --set requires=has=ffmpeg --set accepts.0.path=/takes_dir --set accepts.0.pattern=. --set effects.0=read --set effects.1=write --set effects.2=exec",
		// Sprint 635: offered only to a request that asks for EchoMimicV3.
		"commands add animate-echomimic --set exec.0=bashy --set exec.1=--bashsharp --set exec.2=" + f.pin("examples/oss-rods/animate-echomimic.bsh") + " --set provides.0=animate --set route=oss --set requires=has=uv --set accepts.0.path=/model --set accepts.0.pattern=^echomimic --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net",
	} {
		if !strings.Contains(f.calls(), want) {
			t.Errorf("registration missing %q:\n%s", want, f.calls())
		}
	}
	if strings.Contains(f.calls(), "commands add image-qwen ") {
		t.Fatal("optional Qwen rod must not make the default oss image route ambiguous")
	}
	if !strings.Contains(f.calls(), "--set effects.2=exec") {
		t.Errorf("effects not forwarded:\n%s", f.calls())
	}
	if !strings.Contains(f.calls(), "commands add brave ") || !strings.Contains(f.calls(), "--set provides.0=search --set route=api") {
		t.Errorf("search API providers not registered with role and route:\n%s", f.calls())
	}
	if !strings.Contains(f.calls(), "commands add vendor-recheck --set exec.0=bashy --set exec.1=--bashsharp --set exec.2="+f.pin("examples/vendor-recheck/vendor-recheck.bsh")+" --set effects.0=read --set effects.1=exec --set effects.2=net") {
		t.Errorf("vendor-recheck not registered as the read-only network report command:\n%s", f.calls())
	}
	if !strings.Contains(f.calls(), "commands add song-suno ") || !strings.Contains(f.calls(), "--set provides.0=song --set route=browser") || !strings.Contains(f.calls(), "--set effects.4=spend") {
		t.Errorf("song-suno not registered with role, route, and spend effect:\n%s", f.calls())
	}
	// Browser rods declare their jq/curl/ffprobe dependencies (M4 acceptance:
	// a missing dep reports unavailable with an install hint).
	for _, want := range []string{
		"commands add song-suno --set exec.0=bashy --set exec.1=--bashsharp --set exec.2=" + f.pin("examples/service-door/song-suno.bsh") + " --set provides.0=song --set route=browser --set requires=has=bashy has=jq has=curl has=ffprobe",
		"commands add image-chatgpt --set exec.0=bashy --set exec.1=--bashsharp --set exec.2=" + f.pin("examples/service-door/image-chatgpt.bsh") + " --set provides.0=image.generate --set provides.1=image.edit --set route=browser --set requires=has=bashy has=jq has=curl has=ffprobe",
		"commands add animate-kling --set exec.0=bashy --set exec.1=--bashsharp --set exec.2=" + f.pin("examples/service-door/animate-kling.bsh") + " --set provides.0=animate --set route=browser --set requires=has=bashy has=jq has=curl has=ffprobe",
	} {
		if !strings.Contains(f.calls(), want) {
			t.Errorf("registration missing %q:\n%s", want, f.calls())
		}
	}
	if !strings.Contains(f.calls(), "commands add image-chatgpt ") || !strings.Contains(f.calls(), "--set provides.0=image.generate --set provides.1=image.edit --set route=browser") || !strings.Contains(f.calls(), "--set effects.4=spend") {
		t.Errorf("image-chatgpt not registered with roles, route, and spend effect:\n%s", f.calls())
	}
	if !strings.Contains(f.calls(), "commands add animate-kling ") || !strings.Contains(f.calls(), "--set provides.0=animate --set route=browser") || !strings.Contains(f.calls(), "--set effects.4=spend") {
		t.Errorf("animate-kling not registered with role, route, and spend effect:\n%s", f.calls())
	}
	if !strings.Contains(f.calls(), "commands add search-claude ") || !strings.Contains(f.calls(), "--set provides.0=search --set route=vendor --set requires=claude>=2.1.284") {
		t.Errorf("Claude search provider not registered with role, route, and CLI requirement:\n%s", f.calls())
	}
	if !strings.Contains(f.calls(), "commands add satellite-provision --set exec.0=bashy --set exec.1=--bashsharp --set exec.2="+f.pin("examples/satellite-provision/satellite-provision.bsh")+" --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net") {
		t.Errorf("satellite-provision not registered with read,write,exec,net:\n%s", f.calls())
	}
	if !strings.Contains(f.calls(), "commands add share-route-satellite --set exec.0=bashy --set exec.1=--bashsharp --set exec.2="+f.pin("examples/share-route-satellite/share-route-satellite.bsh")+" --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net") {
		t.Errorf("share-route-satellite not registered with read,write,exec,net:\n%s", f.calls())
	}
	if !strings.Contains(f.calls(), "commands add workflow --set exec.0=bashy --set exec.1=--bashsharp --set exec.2="+f.pin("examples/workflow/workflow.bsh")+" --set effects.0=read --set effects.1=write") {
		t.Errorf("workflow not registered with read,write:\n%s", f.calls())
	}
	if !strings.Contains(f.calls(), "commands add backup-pull --set exec.0=bashy --set exec.1=--bashsharp --set exec.2="+f.pin("examples/backup-pull/backup-pull.bsh")+" --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net") {
		t.Errorf("backup-pull not registered with read,write,exec,net:\n%s", f.calls())
	}
	if !strings.Contains(f.calls(), "commands add media --set exec.0=bashy --set exec.1=--bashsharp --set exec.2="+f.pin("examples/media/media.bsh")+" --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net") {
		t.Errorf("media not registered with read,write,exec,net:\n%s", f.calls())
	}
	if !strings.Contains(f.calls(), "commands add record --set exec.0=bashy --set exec.1=--bashsharp --set exec.2="+f.pin("examples/record/record.bsh")+" --set effects.0=read --set effects.1=write --set effects.2=exec") {
		t.Errorf("record not registered with read,write,exec:\n%s", f.calls())
	}
	if !strings.Contains(f.calls(), "commands add cast --set exec.0=bashy --set exec.1=--bashsharp --set exec.2="+f.pin("examples/cast/cast.bsh")+" --set effects.0=read --set effects.1=write --set effects.2=exec") {
		t.Errorf("cast not registered with read,write,exec:\n%s", f.calls())
	}
	before := strings.Count(f.calls(), "src fetch")
	if out, code := f.run("apply"); code != 0 {
		t.Fatalf("second apply: exit %d\n%s", code, out)
	}
	if after := strings.Count(f.calls(), "src fetch"); after != before {
		t.Errorf("second apply fetched again (%d -> %d)", before, after)
	}
	for _, rel := range []string{"bundled/today/today.bsh", "bundled/board/tasks/tasks.bsh"} {
		if got := strings.Count(f.calls(), "--bashsharp "+f.pin(rel)+" install\n"); got != 1 {
			t.Errorf("%s installed %d times, want 1", rel, got)
		}
	}
	if _, code := f.run("merge", "--upgrade"); code != 0 || !strings.Contains(f.calls(), "src upgrade bashy 1234567890abcdef1234567890abcdef12345678\n") {
		t.Errorf("--upgrade did not run src upgrade:\n%s", f.calls())
	}
}

// Every skipped command is named, with its reason, and the summary line
// lists exactly the names the per-command lines skipped.
func TestApplyNamesEverySkippedCommand(t *testing.T) {
	f := newFixture(t)
	out, code := f.run("apply", "--verbose")
	if code != 0 {
		t.Fatalf("apply: exit %d\n%s", code, out)
	}
	// The fake pin omits these scripts, so apply must skip and name them.
	for _, name := range []string{"fix-hub-storage", "fix-recipient-membership", "tray", "show-app", "research", "team-triage"} {
		if !strings.Contains(out, name+": not in this release's source (") || !strings.Contains(out, "/"+name) && !strings.Contains(out, name+": not in this release's source (examples/") {
			t.Errorf("apply did not name skipped %s with its reason:\n%s", name, out)
		}
	}
	var summary, list string
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, " registered, ") && strings.Contains(line, " skipped (") {
			summary = line
		}
		if strings.HasPrefix(line, "bashy-defaults: skipped commands: ") {
			list = strings.TrimPrefix(line, "bashy-defaults: skipped commands: ")
		}
	}
	if summary == "" || list == "" {
		t.Fatalf("apply missing summary or skipped list:\n%s", out)
	}
	fields := strings.Fields(summary)
	if len(fields) < 4 {
		t.Fatalf("parse skipped count from %q", summary)
	}
	wantSkipped, err := strconv.Atoi(fields[3])
	if err != nil {
		t.Fatalf("parse skipped count from %q: %v", summary, err)
	}
	names := strings.Split(list, ", ")
	if len(names) != wantSkipped {
		t.Errorf("skipped list has %d names, summary says %d: %q vs %q", len(names), wantSkipped, list, summary)
	}
	for _, name := range names {
		if !strings.Contains(out, name+": ") {
			t.Errorf("skipped command %q has no per-command reason line:\n%s", name, out)
		}
	}
}

// When the pin cannot be fetched, apply registers from the copy embedded
// in the binary and says so, never claiming the source pin.
func TestApplyFromEmbeddedCopyNamesEmbeddedSource(t *testing.T) {
	f := newFixture(t)
	embedded := filepath.Join(filepath.Dir(f.home), "embedded")
	script := filepath.Join(embedded, "bundled", "defaults", "bashy-defaults.bsh")
	for _, rel := range []string{"bundled/defaults", "examples/club", "bundled/outpost-profile", "bundled/today", "kb/defaults/pages"} {
		if err := os.MkdirAll(filepath.Join(embedded, filepath.FromSlash(rel)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	real, err := os.ReadFile(f.script)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, real, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"examples/club/club.bsh", "bundled/outpost-profile/outpost-profile.bsh", "bundled/today/today.bsh"} {
		if err := os.WriteFile(filepath.Join(embedded, filepath.FromSlash(rel)), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f.script = script
	f.extraEnv = []string{"FAKE_FETCH_FAIL=1", "BASHY_SCRIPT_PATH=" + script}
	out, code := f.run("apply", "--verbose")
	if code != 0 {
		t.Fatalf("embedded apply: exit %d\n%s", code, out)
	}
	for _, want := range []string{
		"using the defaults embedded in this bashy binary",
		"outpost-profile: registered from the copy embedded in this bashy binary",
		"club: registered from the copy embedded in this bashy binary",
		"media: not in the copy embedded in this bashy binary (examples/media/media.bsh), skipped",
		"skipped commands: ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("embedded apply output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "registered from the source pin") {
		t.Errorf("embedded apply claimed the source pin:\n%s", out)
	}
	if got, want := f.registered("outpost-profile"), filepath.Join(embedded, "bundled", "outpost-profile", "outpost-profile.bsh"); got != want {
		t.Errorf("outpost-profile exec = %q, want %q", got, want)
	}
}

// A command the user registered themselves under the same name is kept;
// --force replaces it.
func TestApplyKeepsOwnRegistrationUnlessForced(t *testing.T) {
	f := newFixture(t)
	mine := f.own("outpost-profile", "my-outpost-profile.bsh")
	out, code := f.run("apply")
	if code != 0 || !strings.Contains(out, "kept your own registration (") || !strings.Contains(out, "my-outpost-profile.bsh)") {
		t.Fatalf("apply did not keep the user's command: exit %d\n%s", code, out)
	}
	if got := f.registered("outpost-profile"); got != mine {
		t.Fatalf("user registration overwritten: %q", got)
	}
	if out, code := f.run("apply", "--force"); code != 0 {
		t.Fatalf("apply --force: exit %d\n%s", code, out)
	}
	if got, want := f.registered("outpost-profile"), f.pin("bundled/outpost-profile/outpost-profile.bsh"); got != want {
		t.Fatalf("--force did not replace: %q, want %q", got, want)
	}
}

// A default that moved from examples/ to bundled/ is not the user's choice,
// although its old script is still there. An update must follow the move, or
// the host stays on the old copy for good.
func TestMergeFollowsADefaultThatMoved(t *testing.T) {
	f := newFixture(t)
	f.script = filepath.Join(moduleRoot(t), "bundled", "defaults", "bashy-defaults.bsh")
	if _, code := f.run("apply"); code != 0 {
		t.Fatal("apply failed")
	}
	old, moved := f.pin("examples/outpost-profile/outpost-profile.bsh"), f.pin("bundled/outpost-profile/outpost-profile.bsh")
	if err := os.MkdirAll(filepath.Dir(moved), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(moved, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.reg, "outpost-profile"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	mine := f.own("onboard", "my-onboard.bsh")
	if out, _ := f.run("status"); !strings.Contains(out, "moved (") {
		t.Errorf("status does not name the moved default:\n%s", out)
	}
	out, code := f.run("merge")
	if code != 0 || f.registered("outpost-profile") != moved {
		t.Fatalf("exit %d, registered %q, want %q\n%s", code, f.registered("outpost-profile"), moved, out)
	}
	if f.registered("onboard") != mine {
		t.Error("the user's own registration was replaced")
	}
	if out, _ := f.run("status"); strings.Contains(out, "moved (") || !strings.Contains(out, "outpost-profile  default") {
		t.Errorf("status after merge:\n%s", out)
	}
}

// A registration whose script no longer exists is repaired by merge without
// --force; one that points at a script that exists is still kept.
func TestMergeRepairsRegistrationWhoseScriptIsGone(t *testing.T) {
	f := newFixture(t)
	if _, code := f.run("apply"); code != 0 {
		t.Fatal("apply failed")
	}
	gone := "/gone/tmp.abc/src/bashy/examples/onboard/onboard.bsh"
	if err := os.WriteFile(filepath.Join(f.reg, "onboard"), []byte(gone), 0o644); err != nil {
		t.Fatal(err)
	}
	mine := f.own("outpost-profile", "mine.bsh")
	out, code := f.run("merge")
	if code != 0 {
		t.Fatalf("merge: exit %d\n%s", code, out)
	}
	if !strings.Contains(out, "onboard: its script is gone ("+gone+"); repairing from the source pin") {
		t.Errorf("merge did not say what it repaired:\n%s", out)
	}
	if got, want := f.registered("onboard"), f.pin("examples/onboard/onboard.bsh"); got != want {
		t.Errorf("onboard = %q, want the pin path %q", got, want)
	}
	if got := f.registered("outpost-profile"); got != mine {
		t.Errorf("a registration whose script exists was replaced: %q", got)
	}
}

// status reports the pin, each command's state and the kb page count.
func TestStatus(t *testing.T) {
	f := newFixture(t)
	if out, _ := f.run("status"); !strings.Contains(out, "source pin: missing") || !strings.Contains(out, "outpost-profile  missing") {
		t.Fatalf("status before apply:\n%s", out)
	}
	if _, code := f.run("apply"); code != 0 {
		t.Fatal("apply failed")
	}
	f.own("outpost-profile", "elsewhere.bsh")
	if err := os.WriteFile(filepath.Join(f.reg, "onboard"), []byte("/gone/tmp.abc/src/bashy/examples/onboard/onboard.bsh"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _ := f.run("status")
	// Paths under the home directory print as $HOME/..., so match the tail.
	for _, want := range []string{"bhome/src/github.com/qiangli/bashy\n", "outpost-profile  own (", "elsewhere.bsh)",
		"onboard          broken (/gone/tmp.abc/src/bashy/examples/onboard/onboard.bsh is gone; repair: bashy-defaults merge)", "bashy-defaults   default", "kb defaults: 2 page(s)"} {
		if !strings.Contains(out, want) {
			t.Errorf("status missing %q:\n%s", want, out)
		}
	}
}

// The one file carries the whole skill.
func TestSkillFence(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(moduleRoot(t), "bundled", "defaults", "bashy-defaults.bsh"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(b)
	for _, want := range []string{"~~~skill as guide", "name: bashy-defaults", "bashy src fetch bashy", "apply", "status", "merge", "--force", "--upgrade", "kb/defaults", "bashy kb update", "bashy kb forget"} {
		if !strings.Contains(body, want) {
			t.Errorf("skill fence missing %q", want)
		}
	}
}

// merge registers missing defaults, keeps the user's own command, and lists
// only host pages that shadow a CHANGED default page, changing nothing.
func TestMergeReportsShadowedPages(t *testing.T) {
	f := newFixture(t)
	if _, code := f.run("apply"); code != 0 {
		t.Fatal("apply failed")
	}
	// The fake pin's default pages a.md and b.md are empty files.
	hostKB := filepath.Join(filepath.Dir(f.home), "hostkb")
	pages := filepath.Join(hostKB, "pages")
	if err := os.MkdirAll(pages, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pages, "a.md"), []byte("my own notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pages, "b.md"), nil, 0o644); err != nil { // identical: not reported
		t.Fatal(err)
	}
	mine := f.own("outpost-profile", "mine.bsh")
	f.extraEnv = []string{"BASHY_KB_DIR=" + hostKB}
	out, code := f.run("merge")
	if code != 0 {
		t.Fatalf("merge: exit %d\n%s", code, out)
	}
	for _, want := range []string{"shadowed: a", "yours:   ", "a.md", "default: ", "1 shadowed page(s)", "kept your own registration (", "mine.bsh)"} {
		if !strings.Contains(out, want) {
			t.Errorf("merge output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "shadowed: b") {
		t.Errorf("identical page reported as shadowed:\n%s", out)
	}
	if b, _ := os.ReadFile(filepath.Join(pages, "a.md")); string(b) != "my own notes" {
		t.Error("merge changed a page")
	}
	if got := f.registered("outpost-profile"); got != mine {
		t.Errorf("merge overwrote the user's command: %q", got)
	}
}

// A real Windows child opens the tool manifest with the native filesystem API.
// Exercise both registration paths with Bashy's drive-mapped source directory.
func TestApplyReplicateMediaWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires the native Windows tool command")
	}
	bin := bashyBin(t)
	root := t.TempDir()
	home := filepath.Join(root, "bashy home")
	volume := filepath.VolumeName(home)
	if len(volume) != 2 || volume[1] != ':' {
		t.Fatalf("expected a drive-letter temporary directory, got %q", home)
	}
	shellHome := "/" + strings.ToLower(volume[:1]) + filepath.ToSlash(home[len(volume):])
	pin := filepath.Join(home, "src", "github.com", "qiangli", "bashy")
	for _, rel := range []string{"examples/api-rods/replicate.yaml", "kb/defaults/pages/probe.md"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(pin, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	manifest, err := os.ReadFile(filepath.Join("..", "api-rods", "replicate.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pin, "examples", "api-rods", "replicate.yaml"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pin, "kb", "defaults", "pages", "probe.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Env = append(os.Environ(),
			"BASH_ENV=", "BASHY_HOME="+shellHome, "BASHY_HINTS=off",
			"BASHY_DEFAULTS_BASHY_BIN="+bin,
			"BASHY_TOOLS_DIR="+filepath.Join(root, "tools"), "BASHY_TOOLS_PATH=",
			"BASHY_COMMANDS_DIR="+filepath.Join(root, "commands"), "BASHY_COMMANDS_PATH=")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	for _, step := range []struct {
		args []string
		want string
	}{
		{[]string{"apply", "--only", "replicate-media", "--verbose"}, "replicate-media: registered"},
		{[]string{"apply", "--only", "replicate-media"}, "replicate-media: kept your own tool registration"},
		{[]string{"apply", "--only", "replicate-media", "--force"}, "replicate-media: replaced"},
	} {
		out := run(append([]string{"--bashsharp", "bashy-defaults.bsh"}, step.args...)...)
		if !strings.Contains(out, step.want) || !strings.Contains(out, "kb defaults: 1 page(s)") {
			t.Fatalf("%v: missing %q or KB report\n%s", step.args, step.want, out)
		}
		if out := run("tool", "show", "replicate-media", "--json"); !strings.Contains(out, "replicate-media") {
			t.Fatalf("tool show returned no replicate-media entry\n%s", out)
		}
	}
}

func fileExists(path string) bool { _, err := os.Stat(path); return err == nil }

// TestApplyUsesRunningBashyNotPath is the rc.43 regression: `bashy self install`
// ran this script with no BASHY_DEFAULTS_BASHY_BIN, so it registered commands
// through the first `bashy` on PATH: none on a fresh machine ("bashy: command
// not found", defaults not applied) or an older copy on a host that has one.
// Without the variable the script must use the bashy that runs it.
func TestApplyUsesRunningBashyNotPath(t *testing.T) {
	bin := bashyBin(t)
	src := moduleRoot(t)
	sysPath := "/usr/bin:/bin"
	if runtime.GOOS == "windows" {
		sysPath = os.Getenv("SystemRoot") + `\System32;` + os.Getenv("SystemRoot")
	}
	for _, tc := range []struct{ name, pathBashy string }{
		{name: "no bashy on PATH"},
		// A bashy on PATH that fails every call stands for an older copy:
		// the script must not register through it.
		{name: "older bashy on PATH", pathBashy: "#!/bin/sh\necho 'path bashy used' >&2\nexit 9\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			home := filepath.Join(root, "home")
			pin := filepath.Join(home, "src", "github.com", "qiangli", "bashy")
			// The examples live in their own repository; a source without them
			// still has the folder.
			if err := os.MkdirAll(filepath.Join(pin, "examples"), 0o755); err != nil {
				t.Fatal(err)
			}
			for _, rel := range []string{"bundled", filepath.Join("kb", "defaults")} {
				if err := os.CopyFS(filepath.Join(pin, rel), os.DirFS(filepath.Join(src, rel))); err != nil {
					t.Fatal(err)
				}
			}
			path := sysPath
			pathCopy := ""
			if tc.pathBashy != "" {
				fake := filepath.Join(root, "pathbin")
				if err := os.MkdirAll(fake, 0o755); err != nil {
					t.Fatal(err)
				}
				if runtime.GOOS == "windows" {
					// A shell fake cannot stand in for bashy.exe; a real copy
					// at another path shows which bashy exec.0 records.
					pathCopy = filepath.Join(fake, "bashy.exe")
					b, err := os.ReadFile(bin)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(pathCopy, b, 0o755); err != nil {
						t.Fatal(err)
					}
				} else if err := os.WriteFile(filepath.Join(fake, "bashy"), []byte(tc.pathBashy), 0o755); err != nil {
					t.Fatal(err)
				}
				path = fake + string(os.PathListSeparator) + sysPath
			} else if found, err := exec.LookPath("bashy"); err == nil && strings.HasPrefix(found, "/") && !strings.Contains(found, root) {
				// The venue itself must not supply a bashy, or this shape is masked.
				for _, dir := range filepath.SplitList(sysPath) {
					if filepath.Dir(found) == dir {
						t.Fatalf("venue has bashy at %s on the test PATH; the no-bashy shape would be masked", found)
					}
				}
			}
			var env []string
			for _, kv := range os.Environ() {
				if k, _, _ := strings.Cut(kv, "="); strings.EqualFold(k, "PATH") || k == "BASHY_DEFAULTS_BASHY_BIN" {
					continue
				}
				env = append(env, kv)
			}
			env = append(env, "PATH="+path, "BASH_ENV=", "BASHY_HOME="+home, "BASHY_HINTS=off",
				"BASHY_TOOLS_DIR="+filepath.Join(root, "tools"), "BASHY_TOOLS_PATH=",
				"BASHY_COMMANDS_DIR="+filepath.Join(root, "commands"), "BASHY_COMMANDS_PATH=")
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, bin, "--bashsharp", "bashy-defaults.bsh", "apply", "--verbose")
			cmd.Env = env
			out, err := cmd.CombinedOutput()
			if err != nil || strings.Contains(string(out), "cannot register") || strings.Contains(string(out), "path bashy used") {
				t.Fatalf("apply without BASHY_DEFAULTS_BASHY_BIN: %v\n%s", err, out)
			}
			for _, want := range []string{"outpost-profile: registered from the source pin"} {
				if !strings.Contains(string(out), want) {
					t.Fatalf("missing %q\n%s", want, out)
				}
			}
			// The recorded exec.0: Unix keeps the bare name; Windows records
			// the installed bashy, never empty and never the PATH copy.
			show := exec.Command(bin, "commands", "show", "outpost-profile", "--json")
			show.Env = env
			js, err := show.Output()
			if err != nil {
				t.Fatalf("commands show outpost-profile: %v\n%s", err, js)
			}
			var rec struct {
				Exec []string `json:"exec"`
			}
			if err := json.Unmarshal(js, &rec); err != nil || len(rec.Exec) == 0 {
				t.Fatalf("commands show outpost-profile: no exec (%v)\n%s", err, js)
			}
			exec0 := rec.Exec[0]
			if runtime.GOOS != "windows" {
				if exec0 != "bashy" {
					t.Fatalf("exec.0 = %q, want the bare name bashy", exec0)
				}
				return
			}
			same := func(a, b string) bool {
				return strings.EqualFold(filepath.Clean(filepath.FromSlash(a)), filepath.Clean(b))
			}
			if exec0 == "" || !same(exec0, bin) || (pathCopy != "" && same(exec0, pathCopy)) {
				t.Fatalf("exec.0 = %q, want the installed bashy %s (PATH copy %q)", exec0, bin, pathCopy)
			}
		})
	}
}

// The default-command loops read DEFAULT_COMMANDS from a here-string. On
// Windows a pipe-fed while-read loop whose body starts a process hangs once
// the piped text outgrows the 4 KiB pipe buffer (the list crossed 4 KiB in
// rc.43, and the installer's defaults step timed out). This runs the real
// apply with the list padded well past 4 KiB, every padded entry spawning
// `bashy commands show` and `commands add`, and requires it to finish.
func TestApplyLargeListDoesNotHang(t *testing.T) {
	bin := bashyBin(t)
	src := moduleRoot(t)
	root := t.TempDir()
	home := filepath.Join(root, "home")
	pin := filepath.Join(home, "src", "github.com", "qiangli", "bashy")
	if err := os.MkdirAll(filepath.Join(pin, "examples"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"bundled", filepath.Join("kb", "defaults")} {
		if err := os.CopyFS(filepath.Join(pin, rel), os.DirFS(filepath.Join(src, rel))); err != nil {
			t.Fatal(err)
		}
	}
	// A long file name keeps each padded line long, so few spawns cross 4 KiB.
	long := "pad-" + strings.Repeat("x", 96) + ".bsh"
	if err := os.WriteFile(filepath.Join(pin, "bundled", "defaults", long), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(src, "bundled", "defaults", "bashy-defaults.bsh"))
	if err != nil {
		t.Fatal(err)
	}
	const open = "\nDEFAULT_COMMANDS=\""
	if strings.Count(string(b), open) != 1 {
		t.Fatal("DEFAULT_COMMANDS assignment not found once")
	}
	var pad strings.Builder
	const n = 60
	for i := 0; i < n; i++ {
		pad.WriteString("pad" + string(rune('a'+i/26)) + string(rune('a'+i%26)) + "|bundled/defaults/" + long + "|read\n")
	}
	start := strings.Index(string(b), open) + len(open)
	end := start + strings.Index(string(b)[start:], "\"\n")
	if size := pad.Len() + end - start; size <= 8<<10 {
		t.Fatalf("padded list is %d bytes; want more than 8 KiB", size)
	}
	script := filepath.Join(root, "bashy-defaults.bsh")
	if err := os.WriteFile(script, []byte(string(b[:start])+pad.String()+string(b[start:])), 0o644); err != nil {
		t.Fatal(err)
	}
	var env []string
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); k == "BASHY_DEFAULTS_BASHY_BIN" {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "BASH_ENV=", "BASHY_HOME="+home, "BASHY_HINTS=off", "BASHY_DEFAULTS_BASHY_BIN="+bin,
		"BASHY_TOOLS_DIR="+filepath.Join(root, "tools"), "BASHY_TOOLS_PATH=",
		"BASHY_COMMANDS_DIR="+filepath.Join(root, "commands"), "BASHY_COMMANDS_PATH=")
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--bashsharp", script, "apply", "--verbose")
	cmd.Env = env
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("apply with a %d-entry padded list did not finish in 4 minutes (pipe-fed loop hang?)\n%s", n, out)
	}
	if err != nil || strings.Contains(string(out), "cannot register") {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	if got := strings.Count(string(out), "registered from the source pin"); got < n {
		t.Fatalf("registered %d commands, want at least the %d padded ones\n%s", got, n, out)
	}
}

// No loop in the script may be fed by a pipe (see TestApplyLargeListDoesNotHang);
// this holds on hosts whose larger pipe buffers would hide the hang.
func TestNoPipeFedLoops(t *testing.T) {
	for _, p := range []string{
		filepath.Join(moduleRoot(t), "bundled", "defaults", "bashy-defaults.bsh"),
		filepath.Join(moduleRoot(t), "internal", "agentos", "adapterembed", "bundled", "defaults", "bashy-defaults.bsh"),
	} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if strings.Contains(line, "| while ") {
				t.Errorf("%s:%d: pipe-fed loop: %s", p, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// defaultsHome is a fresh BASHY_HOME whose source pin holds this tree's
// apps, toolbox, today and tasks examples, so apply needs no fetch. run
// drives the real binary in it and fails the test on a non-zero exit.
func defaultsHome(t *testing.T) (root, home string, run func(args ...string) string) {
	t.Helper()
	bin := bashyBin(t)
	root = moduleRoot(t)
	home = filepath.Join(t.TempDir(), "bhome")
	for example, files := range map[string][]string{
		"apps":    {"apps.bsh", "sources.yaml", "starters.yaml", "go.mod", "go.sum"},
		"toolbox": {"toolbox.bsh", "bin/toolbox", "go.mod", "go.sum"},
		// The Today install template (stageApp in runner/engine.bsh) plus its runner.
		"today":       {"today.bsh", "runner/engine.bsh", "runner/go.mod", "shaped.json", "site.json", "app.mod", "contract.bsh", "checks/go.bsh", "cmd/server/main.go", "cmd/server/index.html", "cmd/server/view.json"},
		"board/tasks": {"tasks.bsh", "site.json", "app.mod", "main.go", "index.html"},
	} {
		pin := filepath.Join(home, "src", "github.com", "qiangli", "bashy", "bundled", example)
		if err := os.MkdirAll(pin, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, name := range files {
			b, err := os.ReadFile(filepath.Join(root, "bundled", example, name))
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(pin, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	rawGoEnv, err := exec.Command("go", "env", "-json", "GOROOT", "GOMODCACHE", "GOCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	var goEnv struct{ GOROOT, GOMODCACHE, GOCACHE string }
	if err := json.Unmarshal(rawGoEnv, &goEnv); err != nil {
		t.Fatal(err)
	}
	env := []string{
		"HOME=" + filepath.Dir(home), "BASHY_HOME=" + home, "BASHY_HINTS=off", "BASHY_OFFLINE=1",
		"PATH=" + strings.Join([]string{filepath.Dir(bin), filepath.Join(goEnv.GOROOT, "bin"), "/usr/bin", "/bin"}, string(os.PathListSeparator)),
		"BASHPP_GO=" + filepath.Join(goEnv.GOROOT, "bin", "go"),
		"GOMODCACHE=" + goEnv.GOMODCACHE, "GOCACHE=" + goEnv.GOCACHE,
		"GOPROXY=off", "GOTOOLCHAIN=local", "GOWORK=off",
		"BASHY_DEFAULTS_BASHY_BIN=" + bin,
		"BASHY_COMMANDS_DIR=" + filepath.Join(home, "commands"),
		"BASHY_FLEET_DIR=" + filepath.Join(home, "fleet"),
		"BASHY_TOOLS_DIR=" + filepath.Join(home, "fleet", "tools"),
		"BASHY_TOOLS_PATH=", "BASHY_FLEET_SEEDS=off",
	}
	run = func(args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	return root, home, run
}

// mcpFixture is a remote MCP server with one tool; it returns its address.
func mcpFixture(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var call struct {
			ID     json.RawMessage
			Method string
		}
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&call) != nil {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if call.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		result := `{"tools":[{"name":"echo","description":"Echo","inputSchema":{"type":"object"}}]}`
		if call.Method == "initialize" {
			result = `{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"fixture","version":"1"}}`
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, call.ID, result)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/mcp"
}

// Sprint 781 B10: with the hidden `apps` alias retired, defaults register
// bundled/apps as `apps` on a fresh BASHY_HOME, and the registered command
// answers discover --dry-run and --help (naming `bashy app` for bashy's own
// web apps). Uses the real binary as its own defaults bashy, with the pin
// pre-seeded from this tree so no fetch happens.
func TestAppsThroughRegisteredCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("registered-command fixture is POSIX here")
	}
	root, home, run := defaultsHome(t)
	apply := run("--bashsharp", filepath.Join(root, "bundled", "defaults", "bashy-defaults.bsh"), "apply", "--verbose")
	if !strings.Contains(apply, "apps: registered") || !strings.Contains(apply, "toolbox: registered") {
		t.Fatalf("apply did not register apps and toolbox:\n%s", apply)
	}
	for _, name := range []string{"today", "tasks"} {
		if strings.Contains(apply, name+": app setup failed") {
			t.Fatalf("apply could not set up %s:\n%s", name, apply)
		}
		var app struct{ Type, Source string }
		out := run("app", "show", name, "--json")
		if err := json.Unmarshal([]byte(out), &app); err != nil {
			t.Fatalf("invalid %s registration: %v\n%s", name, err, out)
		}
		if want := filepath.Join(home, "src", "local", name); app.Type != "shaped" || app.Source != want {
			t.Fatalf("defaults registered %s as %+v, want shaped at %s", name, app, want)
		}
	}
	if out := run("today", "seen"); !strings.Contains(out, "T") {
		t.Fatalf("registered today did not print the seen mark:\n%s", out)
	}
	if out := run("toolbox", "list", "--json"); !strings.Contains(out, `"tools"`) {
		t.Fatalf("toolbox list on a fresh home:\n%s", out)
	}
	// The defaults' record does not name toolbox's folder; add needs it.
	if out := run("toolbox", "add", mcpFixture(t), "--name", "fixture-tool", "--kind", "mcp", "--public-endpoint", "--allow-private", "--json"); !strings.Contains(out, `"registered":true`) {
		t.Fatalf("toolbox add on a fresh home:\n%s", out)
	}
	if out := run("apps", "discover", "--dry-run"); !strings.Contains(out, "apps and tools") {
		t.Fatalf("apps discover --dry-run through the registered command:\n%s", out)
	}
	if out := run("apps", "--help"); !strings.Contains(out, "bashy's own web apps are `bashy app`") {
		t.Fatalf("apps --help must point at bashy app in one line:\n%s", out)
	}
}

// A Today registered by an earlier release has no contract.bsh or checks/
// in its base, and app add never rewrites a registered checkout, so every
// bashy shape verify today failed with "the base contract declares no
// effect cap". apply moves that base to the shipped starter and leaves a
// principal's revision where it was.
func TestApplyRefreshesAnOldTodayBase(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("registered-command fixture is POSIX here")
	}
	root, home, run := defaultsHome(t)
	old := t.TempDir()
	for from, to := range map[string]string{
		"shaped.json": "shaped.json", "site.json": "site.json", "app.mod": "go.mod",
		"cmd/server/main.go": "cmd/server/main.go", "cmd/server/index.html": "cmd/server/index.html", "cmd/server/view.json": "cmd/server/view.json",
	} {
		b, err := os.ReadFile(filepath.Join(root, "bundled", "today", from))
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(old, to)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("app", "add", "today", "--type", "shaped", "--source", old, "--label", "Today")
	checkout := filepath.Join(home, "src", "local", "today")
	if fileExists(filepath.Join(checkout, "contract.bsh")) {
		t.Fatal("the old-shape fixture already carries a contract")
	}

	// One principal's shaped revision on the old base, when a host git can
	// write it: a commit on a line of its own.
	var revision string
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", checkout, "-c", "user.name=alice", "-c", "user.email=alice@example.invalid"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	_, gitErr := exec.LookPath("git")
	if gitErr == nil {
		revision = git("commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "alice: my morning")
		git("update-ref", "refs/heads/alice-line", revision)
	}

	apply := run("--bashsharp", filepath.Join(root, "bundled", "defaults", "bashy-defaults.bsh"), "apply")
	if strings.Contains(apply, "today: cannot refresh its base") {
		t.Fatalf("apply could not refresh the Today base:\n%s", apply)
	}
	for _, name := range []string{"contract.bsh", "checks/go.bsh"} {
		want, err := os.ReadFile(filepath.Join(root, "bundled", "today", name))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(checkout, name))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("refreshed base %s differs from the shipped file: %v\napply:\n%s", name, err, apply)
		}
	}
	if gitErr == nil {
		if got := git("rev-parse", "pristine"); got != git("rev-parse", "HEAD") {
			t.Fatalf("pristine %s is not the refreshed base", got)
		}
		if got := git("show", "pristine:contract.bsh"); !strings.Contains(got, "@effects(") {
			t.Fatalf("the base contract declares no effect cap:\n%s", got)
		}
		if got := git("rev-parse", "alice-line"); got != revision {
			t.Fatalf("the principal's line moved from %s to %s", revision, got)
		}
		if out, err := exec.Command("git", "-C", checkout, "cat-file", "-e", revision+":contract.bsh").CombinedOutput(); err == nil {
			t.Fatalf("the principal's revision was rewritten onto the new base: %s", out)
		}
	}
	// A second apply finds the base current and records nothing.
	before := ""
	if gitErr == nil {
		before = git("rev-parse", "pristine")
	}
	if again := run("--bashsharp", filepath.Join(root, "bundled", "defaults", "bashy-defaults.bsh"), "apply"); strings.Contains(again, "cannot refresh its base") {
		t.Fatalf("second apply:\n%s", again)
	}
	if gitErr == nil && git("rev-parse", "pristine") != before {
		t.Fatal("a second apply moved the base again")
	}
}

// A person reads the installer's output: the commands that went well are one
// line with their number. --verbose lists them.
func TestApplyReportsRegisteredCommandsAsOneCount(t *testing.T) {
	f := newFixture(t)
	out, code := f.run("apply")
	if code != 0 {
		t.Fatalf("apply: exit %d\n%s", code, out)
	}
	if strings.Contains(out, ": registered") {
		t.Errorf("apply lists every command:\n%s", out)
	}
	if n := strings.Count(out, " registered, "); n != 1 {
		t.Errorf("%d count lines, want 1:\n%s", n, out)
	}
	// The fake source has no such script: one line names all that were left out.
	if strings.Contains(out, "tray: not in this") || strings.Count(out, "skipped commands: ") != 1 || !strings.Contains(out, "tray") {
		t.Errorf("skipped commands are not one line:\n%s", out)
	}
	if f.registered("outpost-profile") == "" {
		t.Error("outpost-profile was not registered")
	}
}

// A setup with a failed part says so in its last line, by name, and leaves the
// file that makes the next install apply again. A complete apply removes it.
func TestApplyMarksAPartialSetup(t *testing.T) {
	for _, tc := range []struct{ env, want string }{
		{"FAKE_TODAY_FAIL=1", "not complete, 1 failed: today (app setup)."},
		{"FAKE_BASE_FAIL=1", "not complete, 1 failed: today (base refresh)."},
		{"FAKE_ADD_FAIL=media", "not complete, 1 failed: media (registration)."},
		{"FAKE_TOOL_FAIL=1", "not complete, 1 failed: replicate-media (registration)."},
	} {
		f := newFixture(t)
		mark := filepath.Join(f.home, "defaults-incomplete")
		marked := func() string { b, _ := os.ReadFile(mark); return strings.TrimSpace(string(b)) }
		if out, code := f.run("apply"); code != 0 || marked() != "" {
			t.Fatalf("%s: a complete setup is marked as incomplete (exit %d):\n%s", tc.env, code, out)
		}
		if tc.env != "FAKE_BASE_FAIL=1" {
			os.Remove(filepath.Join(f.reg, "shaped-today"))
		}
		f.run("apply", "--only", "song-replicate")
		os.Remove(filepath.Join(f.reg, "tool-replicate-media"))
		f.extraEnv = []string{tc.env}
		out, code := f.run("apply")
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if last := lines[len(lines)-1]; code != 0 || !strings.Contains(last, tc.want) || !strings.Contains(last, "bashy bashy-defaults apply") {
			t.Errorf("%s: exit %d, last line %q, want %q", tc.env, code, last, tc.want)
		}
		if got := marked(); got == "" || !strings.Contains(tc.want, "failed: "+got+".") {
			t.Errorf("%s: the marker of a partial setup says %q", tc.env, got)
		}
		f.extraEnv = nil
		if out, _ := f.run("apply"); strings.Contains(out, "not complete") || marked() != "" {
			t.Errorf("%s: the repaired setup is still marked:\n%s", tc.env, out)
		}
	}
	// A mark that cannot be removed: apply says so.
	f := newFixture(t)
	if err := os.MkdirAll(filepath.Join(f.home, "defaults-incomplete", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, code := f.run("apply"); code != 0 || !strings.Contains(out, "cannot remove ") {
		t.Errorf("a mark that cannot be removed: exit %d\n%s", code, out)
	}
}

// `apply --only` sets up just the named parts: an edited card.html and every
// other registration stay, and what else failed before stays noted.
func TestApplyOnlyRepairsOnePart(t *testing.T) {
	f := newFixture(t)
	if out, code := f.run("apply"); code != 0 {
		t.Fatalf("apply: %d\n%s", code, out)
	}
	card := filepath.Join(f.reg, "commands", "card.html")
	mark := filepath.Join(f.home, "defaults-incomplete")
	for file, text := range map[string]string{card: "my card", mark: "today (app setup), film (registration)\n"} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	os.Remove(filepath.Join(f.reg, "shaped-today"))
	os.Remove(filepath.Join(f.reg, "media"))
	os.Remove(f.log)
	if out, code := f.run("apply", "--only", "today"); code != 0 {
		t.Fatalf("apply --only today: %d\n%s", code, out)
	}
	if b, _ := os.ReadFile(card); string(b) != "my card" {
		t.Errorf("card.html was overwritten: %q", b)
	}
	if _, err := os.Stat(filepath.Join(f.reg, "shaped-today")); err != nil {
		t.Error("the Today app was not set up")
	}
	if got := f.calls(); strings.Contains(got, "commands add") || strings.Contains(got, "tasks") || strings.Contains(got, "tool ") {
		t.Errorf("more than the missing part was touched:\n%s", got)
	}
	if b, _ := os.ReadFile(mark); strings.TrimSpace(string(b)) != "film (registration)" {
		t.Errorf("the marker says %q", b)
	}
	// The app is there, but its setup failed after that: the retry runs the whole
	// setup again (with the schedule), and a failure stays noted.
	if err := os.WriteFile(mark, []byte("today (app setup), film (registration)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"apply", "--only", "today"}, {"apply"}} {
		os.Remove(f.log)
		f.extraEnv = []string{"FAKE_TODAY_FAIL=1"}
		f.run(args...)
		f.extraEnv = nil
		if b, _ := os.ReadFile(mark); !strings.Contains(string(b), "today (app setup)") {
			t.Errorf("%v: a retry that fails cleared the failure: %q", args, b)
		}
		if got := f.calls(); !strings.Contains(got, "today.bsh install\n") {
			t.Errorf("%v: the setup of Today was not repeated:\n%s", args, got)
		}
	}
	if err := os.WriteFile(mark, []byte("film (registration)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A command the person pointed at a script of their own stays theirs.
	mine := f.own("today", "mine.bsh")
	if out, _ := f.run("apply", "--only", "today"); f.registered("today") != mine || !strings.Contains(out, "kept your own registration") {
		t.Errorf("--only replaced the person's own registration by %q:\n%s", f.registered("today"), out)
	}
	if _, code := f.run("apply", "--only", "film,media"); code != 0 || f.registered("media") == "" {
		t.Error("media was not registered again")
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the marker of a repaired setup is still there")
	}
}

// The Today runner is Go code: on Windows it needs its folder as C:/..., not
// in the shell's own /c/... form.
func TestTodayHandsTheRunnerANativeFolder(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(moduleRoot(t), "bundled", "today", "today.bsh"))
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(string(src), "native_dir() {")
	if start < 0 {
		t.Fatal("today.bsh has no native_dir")
	}
	body := string(src)[start:]
	body = body[:strings.Index(body, "\n}\n")+3]
	// The system decides, not the OS variable: /c/project is a real folder on Unix.
	for _, tc := range []struct{ os, in, want string }{
		{"MINGW64_NT-10.0", "/c/Users/a b/today", "c:/Users/a b/today"},
		{"Windows_NT", "C:/Users/a/today", "C:/Users/a/today"},
		{"Linux", "/c/Users/a/today", "/c/Users/a/today"},
		{"Darwin", "/c/Users/a/today", "/c/Users/a/today"},
	} {
		cmd := exec.Command(bashyBin(t), "--bashsharp", "-c", `uname() { echo "$FAKE_UNAME"; }
`+body+`native_dir "$1"`, "x", tc.in)
		cmd.Env = append(os.Environ(), "OS=Windows_NT", "FAKE_UNAME="+tc.os, "BASHY_HINTS=off")
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != tc.want {
			t.Errorf("on %q native_dir %q = %q (%v), want %q", tc.os, tc.in, out, err, tc.want)
		}
	}
	if !strings.Contains(string(src), `here=$(native_dir "$here")`) {
		t.Error("today.bsh does not use native_dir for its folder")
	}
}
