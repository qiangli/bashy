// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/room"
)

var (
	sprintDriveBuildOnce    sync.Once
	sprintDriveBuiltBin     string
	sprintDriveAdapterCache string
	sprintDriveBuildErr     error
)

func ensureSprintDriveTestBinary(t *testing.T) (string, string, string) {
	t.Helper()
	bashyRoot := pilotFindBashyRoot(t)
	sprintDriveBuildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "sprint-drive-bin-*")
		if err != nil {
			sprintDriveBuildErr = err
			return
		}
		sprintDriveAdapterCache = filepath.Join(dir, "adapter-cache")
		if err := os.MkdirAll(sprintDriveAdapterCache, 0o755); err != nil {
			sprintDriveBuildErr = err
			return
		}
		if prebuilt := strings.TrimSpace(os.Getenv("SPRINT_DRIVE_TEST_BASHY_BIN")); prebuilt != "" {
			sprintDriveBuiltBin = prebuilt
			return
		}
		bin := filepath.Join(dir, "bashy")
		if runtime.GOOS == "windows" {
			bin += ".exe"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/bashy")
		cmd.Dir = bashyRoot
		cmd.Env = append(os.Environ(), "GOWORK=off")
		if out, err := cmd.CombinedOutput(); err != nil {
			sprintDriveBuildErr = fmt.Errorf("go build ./cmd/bashy: %w\n%s", err, out)
			return
		}
		sprintDriveBuiltBin = bin
	})
	if sprintDriveBuildErr != nil {
		t.Fatal(sprintDriveBuildErr)
	}
	return bashyRoot, sprintDriveBuiltBin, sprintDriveAdapterCache
}

type sprintDriveSandbox struct {
	t               *testing.T
	root            string
	bashyRoot       string
	bashyBin        string
	adapterCache    string
	standinDir      string
	repoDir         string
	originDir       string
	umbrellaDir     string
	umbrellaOrigDir string
	baseEnv         []string
}

func newSprintDriveSandbox(t *testing.T) *sprintDriveSandbox {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell stand-in agent fixture")
	}
	if testing.Short() {
		t.Skip("skipping end-to-end sprint-drive binary sandbox in -short mode")
	}

	bashyRoot, bashyBin, adapterCache := ensureSprintDriveTestBinary(t)
	// Track exactly the physical repository that the child discovers from
	// its working directory. On macOS /tmp and /var are symlinks.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	home := filepath.Join(root, "home")
	bashyHome := filepath.Join(root, "bashy-home")
	xdgConfig := filepath.Join(root, "xdg-config")
	xdgData := filepath.Join(root, "xdg-data")
	xdgCache := filepath.Join(root, "xdg-cache")
	fleetDir := filepath.Join(root, "fleet")
	sprintDir := filepath.Join(root, "sprints")
	standinDir := filepath.Join(root, "standins")

	for _, d := range []string{
		home, bashyHome, xdgConfig, xdgData, xdgCache, fleetDir, sprintDir,
		standinDir,
		filepath.Join(standinDir, "rules"),
		filepath.Join(standinDir, "state"),
		filepath.Join(standinDir, "prompts"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Scrub inherited agent/session markers so every sandbox call runs hermetically.
	var cleaned []string
	dropPrefixes := []string{
		"BASHY_", "XDG_", "HOME=", "CLAUDE", "CODEX", "GEMINI", "ANTIGRAVITY", "OPENCODE", "WEAVE_",
	}
	for _, kv := range os.Environ() {
		skip := false
		for _, p := range dropPrefixes {
			if strings.HasPrefix(kv, p) {
				skip = true
				break
			}
		}
		if !skip {
			cleaned = append(cleaned, kv)
		}
	}
	binDir := filepath.Dir(bashyBin)
	pathVal := binDir + string(os.PathListSeparator) + standinDir + string(os.PathListSeparator) + os.Getenv("PATH")
	var finalEnv []string
	for _, kv := range cleaned {
		if strings.HasPrefix(kv, "PATH=") {
			continue
		}
		finalEnv = append(finalEnv, kv)
	}
	// SPRINT_DRIVE_DEBUG=1 traces the driver's review wait loop to
	// $TMPDIR/sprint-drive-*/review-debug.log (off by default).
	if os.Getenv("SPRINT_DRIVE_DEBUG") != "" {
		finalEnv = append(finalEnv, "SPRINT_DRIVE_DEBUG=1")
	}
	finalEnv = append(finalEnv,
		"PATH="+pathVal,
		"HOME="+home,
		"BASHY_HOME="+bashyHome,
		"XDG_CONFIG_HOME="+xdgConfig,
		"XDG_DATA_HOME="+xdgData,
		"XDG_CACHE_HOME="+xdgCache,
		"BASHY_FLEET_DIR="+fleetDir,
		"BASHY_FLEET_SEEDS=off",
		"BASHY_SPRINT_DIR="+sprintDir,
		"BASHY_ADAPTERS_ROOT="+bashyRoot,
		"BASHY_ADAPTER_CACHE="+adapterCache,
		"BASHY_HINTS=off",
		"OTEL_SDK_DISABLED=true",
		"GIT_AUTHOR_NAME=sandbox",
		"GIT_AUTHOR_EMAIL=sandbox@bashy.local",
		"GIT_COMMITTER_NAME=sandbox",
		"GIT_COMMITTER_EMAIL=sandbox@bashy.local",
		"GIT_PROTOCOL_FROM_USER=1",
	)

	sb := &sprintDriveSandbox{
		t:            t,
		root:         root,
		bashyRoot:    bashyRoot,
		bashyBin:     bashyBin,
		adapterCache: adapterCache,
		standinDir:   standinDir,
		baseEnv:      finalEnv,
	}
	sb.initRepos()
	sb.initStandinFleet()
	return sb
}

func (sb *sprintDriveSandbox) runGit(dir string, args ...string) string {
	sb.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "protocol.file.allow=always"}, args...)...)
	cmd.Dir = dir
	cmd.Env = sb.baseEnv
	out, err := cmd.CombinedOutput()
	if err != nil {
		sb.t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (sb *sprintDriveSandbox) runBashy(dir, agent string, args ...string) (string, string, int) {
	sb.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, sb.bashyBin, args...)
	if dir != "" {
		cmd.Dir = dir
	} else {
		cmd.Dir = sb.repoDir
	}
	env := append([]string{}, sb.baseEnv...)
	if agent != "" {
		env = append(env, "BASHY_AGENT="+agent)
	}
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		code = 1
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
	}
	return stdout.String(), stderr.String(), code
}

func (sb *sprintDriveSandbox) mustBashy(dir, agent string, args ...string) string {
	sb.t.Helper()
	out, errOut, code := sb.runBashy(dir, agent, args...)
	if code != 0 {
		sb.t.Fatalf("bashy %v (agent=%s) exited %d:\nstdout:\n%s\nstderr:\n%s", args, agent, code, out, errOut)
	}
	return out
}

func (sb *sprintDriveSandbox) initRepos() {
	sb.t.Helper()
	sb.originDir = filepath.Join(sb.root, "origin.git")
	sb.repoDir = filepath.Join(sb.root, "repo")
	if err := os.MkdirAll(sb.originDir, 0o755); err != nil {
		sb.t.Fatal(err)
	}
	if err := os.MkdirAll(sb.repoDir, 0o755); err != nil {
		sb.t.Fatal(err)
	}
	sb.runGit(sb.originDir, "init", "--bare", "-b", "main")
	sb.runGit(sb.repoDir, "init", "-b", "main")
	sb.runGit(sb.repoDir, "config", "user.name", "sandbox")
	sb.runGit(sb.repoDir, "config", "user.email", "sandbox@bashy.local")
	sb.runGit(sb.repoDir, "remote", "add", "origin", sb.originDir)

	files := map[string]string{
		"go.mod": "module example.com/demo\n\ngo 1.24\n",
		"pkg/alpha/alpha.go": `package alpha

func Value() string { return "alpha-v0" }
`,
		"pkg/alpha/alpha_test.go": `package alpha

import "testing"

func TestValue(t *testing.T) {
	if got := Value(); got == "" {
		t.Fatal("empty alpha value")
	}
}
`,
		"pkg/beta/beta.go": `package beta

func Value() string { return "beta-v0" }
`,
		"pkg/beta/beta_test.go": `package beta

import "testing"

func TestValue(t *testing.T) {
	if got := Value(); got == "" {
		t.Fatal("empty beta value")
	}
}
`,
		"pkg/gamma/gamma.go": `package gamma

func Value() string { return "gamma-v0" }
`,
		"pkg/gamma/gamma_test.go": `package gamma

import "testing"

func TestValue(t *testing.T) {
	if got := Value(); got == "" {
		t.Fatal("empty gamma value")
	}
}
`,
	}
	for rel, body := range files {
		p := filepath.Join(sb.repoDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			sb.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			sb.t.Fatal(err)
		}
	}
	sb.runGit(sb.repoDir, "add", ".")
	sb.runGit(sb.repoDir, "commit", "-m", "initial commit")
	sb.runGit(sb.repoDir, "push", "-u", "origin", "main")

	// Set up an umbrella superproject pinning repo as a git submodule so mod/pin sync is tested offline.
	sb.umbrellaOrigDir = filepath.Join(sb.root, "umbrella-origin.git")
	sb.umbrellaDir = filepath.Join(sb.root, "umbrella")
	for _, d := range []string{sb.umbrellaOrigDir, sb.umbrellaDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			sb.t.Fatal(err)
		}
	}
	sb.runGit(sb.umbrellaOrigDir, "init", "--bare", "-b", "main")
	sb.runGit(sb.umbrellaDir, "init", "-b", "main")
	sb.runGit(sb.umbrellaDir, "config", "user.name", "sandbox")
	sb.runGit(sb.umbrellaDir, "config", "user.email", "sandbox@bashy.local")
	sb.runGit(sb.umbrellaDir, "config", "protocol.file.allow", "always")
	sb.runGit(sb.umbrellaDir, "remote", "add", "origin", sb.umbrellaOrigDir)
	sb.runGit(sb.umbrellaDir, "submodule", "add", sb.originDir, "repo")
	sb.runGit(filepath.Join(sb.umbrellaDir, "repo"), "config", "protocol.file.allow", "always")
	sb.runGit(sb.umbrellaDir, "commit", "-m", "initial umbrella with repo pin")
	sb.runGit(sb.umbrellaDir, "push", "-u", "origin", "main")
}

func (sb *sprintDriveSandbox) initStandinFleet() {
	sb.t.Helper()
	// Write shared environment file read by stand-in binaries even after ScrubAgentEnv.
	envFile := filepath.Join(sb.standinDir, "env.sh")
	envScript := fmt.Sprintf(`export HOME=%q
export BASHY_HOME=%q
export XDG_CONFIG_HOME=%q
export XDG_DATA_HOME=%q
export XDG_CACHE_HOME=%q
export BASHY_FLEET_DIR=%q
export BASHY_FLEET_SEEDS=off
export BASHY_SPRINT_DIR=%q
export BASHY_ADAPTERS_ROOT=%q
export BASHY_ADAPTER_CACHE=%q
export BASHY_HINTS=off
export OTEL_SDK_DISABLED=true
export STANDIN_DIR=%q
export BASHY_BIN=%q
export REPO_DIR=%q
`,
		filepath.Join(sb.root, "home"),
		filepath.Join(sb.root, "bashy-home"),
		filepath.Join(sb.root, "xdg-config"),
		filepath.Join(sb.root, "xdg-data"),
		filepath.Join(sb.root, "xdg-cache"),
		filepath.Join(sb.root, "fleet"),
		filepath.Join(sb.root, "sprints"),
		sb.bashyRoot,
		sb.adapterCache,
		sb.standinDir,
		sb.bashyBin,
		sb.repoDir,
	)
	if err := os.WriteFile(envFile, []byte(envScript), 0o600); err != nil {
		sb.t.Fatal(err)
	}

	vendors := []struct {
		tool     string
		provider string
		model    string
		agent    string
	}{
		{tool: "vendor-a", provider: "anthropic", model: "model-a1", agent: "worker-a"},
		{tool: "vendor-b", provider: "openai", model: "model-b1", agent: "worker-b"},
		{tool: "vendor-c", provider: "gemini", model: "model-c1", agent: "worker-c"},
	}

	for _, v := range vendors {
		cliPath := filepath.Join(sb.standinDir, v.tool+"-cli")
		cliBody := fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"
. "$HERE/env.sh"
TOOL=%q
AGENT=%q

PROMPT="${@: -1}"

# 1. Readiness probe from bashy weave fleet --probe
case "$PROMPT" in
  *"PROBE_OK"*)
    printf 'PROBE_OK\n'
    exit 0
    ;;
esac

# 2. Review-run invocation from bashy sprint review: this process IS the launched
# review run (child of the weave start wrapper that joined the run's weave card
# and stamped the run instance env), so record your OWN verdict with sprint
# review-result --story — the allowed path, verified honestly through the live
# review session. Never invent another reviewer's verdict, and never pass
# --reviewer (a manager-supplied verdict is refused).
if [[ "$PROMPT" == *"sprint review-result"* && "$PROMPT" == *"--story"* ]]; then
  STORY_ID=""
  if [[ "$PROMPT" =~ [Ss]tory[[:space:]]+([0-9a-f]{12}) ]]; then
    STORY_ID="${BASH_REMATCH[1]}"
  fi
  SPRINT_NUM=""
  if [[ "$PROMPT" =~ sprint[[:space:]]+show[[:space:]]+([0-9]+) ]]; then
    SPRINT_NUM="${BASH_REMATCH[1]}"
  fi
  printf '%%s|%%s\n' "$TOOL" "$STORY_ID" >> "$STANDIN_DIR/reviews.log"

  # S905.4: signal that the review run started, then hold this reviewer's own
  # record while the test lands a foreign verdict mid-wait. Escape after
  # ~60s so a lost release cannot hang the suite.
  if [ -n "$STORY_ID" ]; then
    printf 'started\n' > "$STANDIN_DIR/state/review-started-$STORY_ID"
  fi
  if [ -n "$STORY_ID" ] && [ -f "$STANDIN_DIR/rules/hold-review-$STORY_ID" ]; then
    for _w in $(seq 1 120); do
      [ -f "$STANDIN_DIR/state/go-$STORY_ID" ] && break
      sleep 0.5
    done
  fi

  VERDICT="approve"
  if [ -n "$STORY_ID" ] && [ -f "$STANDIN_DIR/rules/reject-once-$STORY_ID" ]; then
    CNT_FILE="$STANDIN_DIR/state/rejected-$STORY_ID"
    CNT=0
    [ -f "$CNT_FILE" ] && CNT=$(cat "$CNT_FILE")
    if [ "$CNT" -lt 1 ]; then
      printf '%%s\n' "$((CNT + 1))" > "$CNT_FILE"
      VERDICT="request-changes"
    fi
  fi

  if [ "$VERDICT" = "approve" ] && [ -n "$STORY_ID" ] && [ -f "$STANDIN_DIR/rules/reject-twice-$STORY_ID" ]; then
    CNT_FILE="$STANDIN_DIR/state/rejected2-$STORY_ID"
    CNT=0
    [ -f "$CNT_FILE" ] && CNT=$(cat "$CNT_FILE")
    if [ "$CNT" -lt 2 ]; then
      printf '%%s\n' "$((CNT + 1))" > "$CNT_FILE"
      VERDICT="request-changes"
    fi
  fi

  if [ -z "$SPRINT_NUM" ] || [ -z "$STORY_ID" ]; then
    printf 'reviewer stand-in: could not parse sprint/story from review prompt\n' >&2
    exit 1
  fi
  if ! "$BASHY_BIN" sprint review-result "$SPRINT_NUM" --story "$STORY_ID" --verdict "$VERDICT" >"$STANDIN_DIR/state/review-out-${STORY_ID}.log" 2>"$STANDIN_DIR/state/review-err-${STORY_ID}.log"; then
    cat "$STANDIN_DIR/state/review-err-${STORY_ID}.log" >&2
    exit 1
  fi
  printf 'reviewed %%s as %%s\n' "$STORY_ID" "$VERDICT"
  exit 0
fi

# 3. Worker execution inside isolated weave workspace
STAMP="$(date +%%s)-$RANDOM"
printf '%%s\n' "$PROMPT" > "$STANDIN_DIR/prompts/${TOOL}-${STAMP}.txt"

SPRINT_NUM=""
STORY_ID=""
if [ -n "${WEAVE_STORY:-}" ] && [[ "${WEAVE_STORY}" == */* ]]; then
  SPRINT_NUM="${WEAVE_STORY%%%%/*}"
  STORY_ID="${WEAVE_STORY#*/}"
fi
if [ -z "$STORY_ID" ] && [[ "$PROMPT" =~ story[[:space:]]+([0-9a-f]{12}) ]]; then
  STORY_ID="${BASH_REMATCH[1]}"
fi
if [ -z "$SPRINT_NUM" ] && [[ "$PROMPT" =~ [Ss]print[[:space:]]+#?([0-9]+) ]]; then
  SPRINT_NUM="${BASH_REMATCH[1]}"
fi

printf '%%s|%%s|%%s\n' "$TOOL" "$AGENT" "$STORY_ID" >> "$STANDIN_DIR/runs.log"

# Stall injection: first worker assigned to this story stalls without claiming or changing any file.
if [ -n "$STORY_ID" ] && [ -f "$STANDIN_DIR/rules/stall-first-$STORY_ID" ]; then
  STALL_MARK="$STANDIN_DIR/state/stalled-$STORY_ID"
  if [ ! -f "$STALL_MARK" ]; then
    printf '%%s\n' "$AGENT" > "$STALL_MARK"
    sleep 15
    exit 0
  fi
fi

# Claim the story via bashy sprint claim.
if [ -n "$SPRINT_NUM" ] && [ -n "$STORY_ID" ]; then
  BASHY_AGENT="$AGENT" "$BASHY_BIN" sprint claim "$SPRINT_NUM" "$STORY_ID" --owner "$AGENT" --repo "$REPO_DIR" >/dev/null 2>&1 || true
fi

# Determine target package from prompt.
TARGET_PKG="alpha"
case "$PROMPT" in
  *"TARGET_PKG=beta"*|*"pkg/beta"*) TARGET_PKG="beta" ;;
  *"TARGET_PKG=gamma"*|*"pkg/gamma"*) TARGET_PKG="gamma" ;;
  *"TARGET_PKG=alpha"*|*"pkg/alpha"*) TARGET_PKG="alpha" ;;
esac

ROUND_FILE="$STANDIN_DIR/state/work-${AGENT}-${STORY_ID:-none}"
ROUND=0
[ -f "$ROUND_FILE" ] && ROUND=$(cat "$ROUND_FILE")
ROUND=$((ROUND + 1))
printf '%%s\n' "$ROUND" > "$ROUND_FILE"

TOKEN="${TARGET_PKG}-${AGENT}-r${ROUND}"
if [[ "$PROMPT" == *"Changes requested:"* ]]; then
  TOKEN="${TOKEN}-rework-ok"
fi

mkdir -p "pkg/${TARGET_PKG}"
cat > "pkg/${TARGET_PKG}/${TARGET_PKG}.go" <<GOEOF
package ${TARGET_PKG}

func Value() string { return "${TOKEN}" }
GOEOF

STORY_SEQ=""
if [ -n "$STORY_ID" ]; then
  STORY_SEQ=$("$BASHY_BIN" todo show "$STORY_ID" --base-dir "$REPO_DIR" --json 2>/dev/null | "$BASHY_BIN" jq -r 'select(.t? == "node") | .attrs.seq // empty' 2>/dev/null | head -n 1 || true)
fi
if [ -z "$STORY_SEQ" ] && [[ "$PROMPT" =~ Story:[[:space:]]*#([0-9]+) ]]; then
  STORY_SEQ="${BASH_REMATCH[1]}"
fi
[ -n "$STORY_SEQ" ] || STORY_SEQ="1"

git config user.name "$AGENT"
git config user.email "${AGENT}@bashy.local"
git add "pkg/${TARGET_PKG}/${TARGET_PKG}.go"
git commit -m "$(printf 'feat(%%s): deliver %%s\n\nSprint: #%%s\nStory: #%%s\nStory-ID: %%s\nAgent: %%s\n' "$TARGET_PKG" "$TOKEN" "${SPRINT_NUM:-1}" "$STORY_SEQ" "${STORY_ID:-story}" "$AGENT")" >/dev/null

if [ -n "$SPRINT_NUM" ] && [ -n "$STORY_ID" ]; then
  HEAD_SHA="$(git rev-parse HEAD)"
  BASHY_AGENT="$AGENT" "$BASHY_BIN" sprint submit "$SPRINT_NUM" "$STORY_ID" --as "$AGENT" --repo "$REPO_DIR" -m "commit $HEAD_SHA" >/dev/null 2>&1 || true
fi
exit 0
`, v.tool, v.agent)
		if err := os.WriteFile(cliPath, []byte(cliBody), 0o755); err != nil {
			sb.t.Fatal(err)
		}

		toolYAML := filepath.Join(sb.standinDir, v.tool+".yaml")
		yamlContent := fmt.Sprintf(`name: %s
kind: cli
display: Stand-in %s
cli:
  binary: %s
  launch:
    exec: %s --model {model} {prompt}
    prompt_position: last
`, v.tool, v.tool, cliPath, cliPath)
		if err := os.WriteFile(toolYAML, []byte(yamlContent), 0o644); err != nil {
			sb.t.Fatal(err)
		}

		sb.mustBashy(sb.repoDir, "", "tool", "add", "--force", toolYAML)
		sb.mustBashy(sb.repoDir, "", "model", "add", v.model, "--provider", v.provider, "--kind", "subscription", "--band", "3", "--upstream", v.model, "--force")
		sb.mustBashy(sb.repoDir, "", "agent", "add", v.agent, "--tool", v.tool, "--model", v.model, "--force")
	}

	mgrCLI := filepath.Join(sb.standinDir, "vendor-mgr-cli")
	if err := os.WriteFile(mgrCLI, []byte("#!/usr/bin/env bash\nprintf 'PROBE_OK\\n'\n"), 0o755); err != nil {
		sb.t.Fatal(err)
	}
	mgrYAML := filepath.Join(sb.standinDir, "vendor-mgr.yaml")
	if err := os.WriteFile(mgrYAML, []byte(fmt.Sprintf("name: vendor-mgr\nkind: cli\ndisplay: Stand-in Manager\ncli:\n  binary: %s\n  launch:\n    exec: %s --model {model} {prompt}\n    prompt_position: last\n", mgrCLI, mgrCLI)), 0o644); err != nil {
		sb.t.Fatal(err)
	}
	sb.mustBashy(sb.repoDir, "", "tool", "add", "--force", mgrYAML)
	sb.mustBashy(sb.repoDir, "", "model", "add", "model-mgr", "--provider", "openai-compat", "--kind", "subscription", "--band", "4", "--upstream", "model-mgr", "--force")
	sb.mustBashy(sb.repoDir, "", "agent", "add", "conductor-1", "--tool", "vendor-mgr", "--model", "model-mgr", "--force")
	sb.mustBashy(sb.repoDir, "conductor-1", "weave", "fleet", "--fleet", "worker-a,worker-b,worker-c", "--probe")
}

func (sb *sprintDriveSandbox) createSprint(title, goal, acceptance string) int {
	sb.t.Helper()
	out := sb.mustBashy(sb.repoDir, "conductor-1", "sprint", "add", title, "--json")
	var env struct {
		Result struct {
			Sprint int `json:"sprint"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil || env.Result.Sprint <= 0 {
		sb.t.Fatalf("parse sprint add json: err=%v\n%s", err, out)
	}
	id := fmt.Sprintf("%d", env.Result.Sprint)
	sb.mustBashy(sb.repoDir, "conductor-1", "sprint", "edit", id,
		"--primary-goal", goal,
		"--spec", "docs/plan-flow-settings.md",
		"--acceptance", acceptance,
	)
	sb.mustBashy(sb.repoDir, "conductor-1", "sprint", "track", id, "--repo", sb.repoDir)
	return env.Result.Sprint
}

func (sb *sprintDriveSandbox) addSprintStory(sprintID int, title, priority, note string) string {
	sb.t.Helper()
	out := sb.mustBashy(sb.repoDir, "conductor-1", "todo", "add", title,
		"--sprint", fmt.Sprintf("%d", sprintID),
		"--priority", priority,
		"--note", note,
		"--base-dir", sb.repoDir,
		"--json",
	)
	var added struct {
		ID string `json:"id"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(out)), &added) == nil && added.ID != "" {
		sb.mustBashy(sb.repoDir, "conductor-1", "sprint", "goal", "add",
			fmt.Sprintf("%d", sprintID),
			"--id", "g-"+added.ID[:8],
			"--text", title,
			"--story", added.ID,
		)
		return added.ID
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		var rec struct {
			T     string `json:"t"`
			Attrs struct {
				ID string `json:"id"`
			} `json:"attrs"`
		}
		if json.Unmarshal([]byte(line), &rec) == nil && rec.T == "node" && rec.Attrs.ID != "" {
			sb.mustBashy(sb.repoDir, "conductor-1", "sprint", "goal", "add",
				fmt.Sprintf("%d", sprintID),
				"--id", "g-"+rec.Attrs.ID[:8],
				"--text", title,
				"--story", rec.Attrs.ID,
			)
			return rec.Attrs.ID
		}
	}
	sb.t.Fatalf("could not extract story id from todo add output:\n%s", out)
	return ""
}

func TestSprintDriveHelpAndSchema(t *testing.T) {
	sprintWatchIsolate(t)
	var out, errOut bytes.Buffer
	if code := runSprintDispatch([]string{"--help"}, &out, &errOut); code != 0 {
		t.Fatalf("sprint --help exited %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "drive") {
		t.Fatalf("sprint --help missing drive subcommand:\n%s", out.String())
	}

	out.Reset()
	errOut.Reset()
	if code := runSprintDispatch([]string{"drive", "--help"}, &out, &errOut); code != 0 {
		t.Fatalf("sprint drive --help exited %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "drive [sprint|status|queue]") {
		t.Fatalf("unexpected sprint drive --help:\n%s", out.String())
	}

	schemas := cobraSchemas("sprint")
	if _, ok := schemas["sprint drive"]; !ok {
		t.Fatalf("cobraSchemas(sprint) missing 'sprint drive': %v", schemas)
	}
}

func TestSprintDriveThreeStoriesStallReworkResumeAndMetrics(t *testing.T) {
	sb := newSprintDriveSandbox(t)

	sprintID := sb.createSprint(
		"S905 Three-Story Autonomous Driver",
		"Take a 3-story sprint from backlog to done with stall recovery, cross-vendor review, rework, pin sync, and resume",
		"All three packages pass tests and sprint acceptance runs once at close",
	)
	s1 := sb.addSprintStory(sprintID, "S1 Deliver alpha package update", "p0", "Update pkg/alpha (TARGET_PKG=alpha) and keep alpha tests green.")
	s2 := sb.addSprintStory(sprintID, "S2 Deliver beta package update", "p1", "Update pkg/beta (TARGET_PKG=beta) and keep beta tests green.")
	s3 := sb.addSprintStory(sprintID, "S3 Deliver gamma package and sync consumer pin", "p2",
		fmt.Sprintf("Update pkg/gamma (TARGET_PKG=gamma) and sync consumer.\nPin-Consumer: %s", sb.umbrellaDir))

	// Inject stall on Story 1's first worker and a review rejection on Story 2's first submission.
	if err := os.WriteFile(filepath.Join(sb.standinDir, "rules", "stall-first-"+s1), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sb.standinDir, "rules", "reject-once-"+s2), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	acceptMarker := filepath.Join(sb.root, "acceptance-runs.log")
	acceptCmd := fmt.Sprintf("echo ran >> %q && go test -count=1 ./...", acceptMarker)

	// Custom brief template for Run 2 to exercise the shaping hook as well as the default template in Run 1.
	customTpl := filepath.Join(sb.root, "custom-brief.tpl")
	if err := os.WriteFile(customTpl, []byte("CUSTOM_BRIEF sprint={{SPRINT_ID}} story={{STORY_ID}}\nGoal: {{GOAL}}\nAcceptance: {{ACCEPTANCE}}\nExists: {{EXISTS}}\nDoNotTouch: {{DO_NOT_TOUCH}}\nDecisions: {{DECISIONS}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Phase 1: Drive from backlog, replace stalled worker on Story 1, merge Story 1, and stop (--max-stories 1) to simulate interruption.
	out1 := sb.mustBashy(sb.repoDir, "conductor-1",
		"sprint", "drive", fmt.Sprintf("%d", sprintID),
		"--owner", "conductor-1",
		"--repo", sb.repoDir,
		"--check-after", "150ms",
		"--ladder-step", "100ms",
		"--work-timeout", "20s",
		"--review-timeout", "15s",
		"--acceptance-cmd", acceptCmd,
		"--max-stories", "1",
	)
	if !strings.Contains(out1, "stories closed per hour:") || !strings.Contains(out1, "oldest unreviewed submission:") {
		t.Fatalf("phase 1 output missing flow metrics:\n%s", out1)
	}

	// Phase 2: Resume the interrupted sprint (with custom brief template); Story 1 must NOT be repeated, Story 2 reworks once, Story 3 bumps umbrella pin, sprint closes done!
	out2 := sb.mustBashy(sb.repoDir, "conductor-1",
		"sprint", "drive", fmt.Sprintf("%d", sprintID),
		"--owner", "conductor-1",
		"--repo", sb.repoDir,
		"--brief-template", customTpl,
		"--check-after", "150ms",
		"--ladder-step", "100ms",
		"--work-timeout", "20s",
		"--review-timeout", "15s",
		"--acceptance-cmd", acceptCmd,
	)
	if !strings.Contains(out2, "stories closed per hour:") || !strings.Contains(out2, "oldest unreviewed submission:") {
		t.Fatalf("phase 2 output missing flow metrics:\n%s", out2)
	}

	// 1. Verify sprint card reached 'done' and recorded stall ladder, rejection, merges, and accepts.
	showOut := sb.mustBashy(sb.repoDir, "conductor-1", "sprint", "show", fmt.Sprintf("%d", sprintID), "--json")
	var cardEnv struct {
		Result struct {
			Sprint struct {
				Column string `json:"column"`
				Thread []struct {
					Kind string `json:"kind"`
					Body string `json:"body"`
				} `json:"thread"`
			} `json:"sprint"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(showOut), &cardEnv); err != nil {
		t.Fatalf("parse sprint show: %v", err)
	}
	if cardEnv.Result.Sprint.Column != "done" {
		t.Fatalf("sprint column = %q, want done\n%s", cardEnv.Result.Sprint.Column, showOut)
	}

	var sawNudge, sawStepIn, sawReplace, sawReject bool
	mergeCount := 0
	storyAuthorAgent := map[string]string{}
	for _, c := range cardEnv.Result.Sprint.Thread {
		if strings.Contains(c.Body, "stall-ladder nudge") && strings.Contains(c.Body, s1[:8]) {
			sawNudge = true
		}
		if strings.Contains(c.Body, "stall-ladder step-in") && strings.Contains(c.Body, s1[:8]) {
			sawStepIn = true
		}
		if strings.Contains(c.Body, "stall-ladder replace") && strings.Contains(c.Body, s1[:8]) {
			sawReplace = true
		}
		if strings.Contains(c.Body, " rejected story "+s2[:8]) {
			sawReject = true
		}
		if c.Kind == "assign" {
			var ae struct {
				Story string `json:"story"`
				Agent string `json:"agent"`
			}
			if json.Unmarshal([]byte(c.Body), &ae) == nil && ae.Story != "" && ae.Agent != "" {
				storyAuthorAgent[ae.Story] = ae.Agent
			}
		}
		if c.Kind == "merge" {
			mergeCount++
		}
	}
	if !sawNudge || !sawStepIn || !sawReplace {
		t.Fatalf("missing stall ladder events on story %s: nudge=%v stepIn=%v replace=%v", s1, sawNudge, sawStepIn, sawReplace)
	}
	if !sawReject {
		t.Fatalf("missing rejection event on story %s", s2)
	}
	if mergeCount != 3 {
		t.Fatalf("recorded merge events = %d, want 3 (no repeated merge after resume)", mergeCount)
	}

	// 2. Verify each story's implementation commit landed on origin/main exactly once.
	originLog := sb.runGit(sb.originDir, "log", "--grep=Story-ID:", "--format=%B---END---", "main")
	for _, sid := range []string{s1, s2, s3} {
		// Count non-chore feature commits carrying Story-ID: <sid>
		featHits := 0
		for _, block := range strings.Split(originLog, "---END---") {
			if strings.Contains(block, "Story-ID: "+sid) && strings.Contains(block, "feat(") {
				featHits++
			}
		}
		if sid == s2 {
			// Story 2 had 1 initial commit + 1 rework commit on the same branch, merged once.
			if featHits != 2 {
				t.Fatalf("story 2 feature commits on origin/main = %d, want 2 (initial + 1 rework)", featHits)
			}
		} else if featHits != 1 {
			t.Fatalf("story %s feature commits on origin/main = %d, want 1", sid, featHits)
		}
	}
	betaBytes, err := os.ReadFile(filepath.Join(sb.repoDir, "pkg", "beta", "beta.go"))
	if err != nil || !strings.Contains(string(betaBytes), "rework-ok") {
		t.Fatalf("pkg/beta/beta.go missing rework marker: %q (err=%v)", betaBytes, err)
	}

	// 3. Verify cross-vendor review: every review used a vendor tool different from the story's latest author vendor.
	agentToTool := map[string]string{
		"worker-a": "vendor-a",
		"worker-b": "vendor-b",
		"worker-c": "vendor-c",
	}
	revBytes, err := os.ReadFile(filepath.Join(sb.standinDir, "reviews.log"))
	if err != nil {
		t.Fatalf("missing reviews.log: %v", err)
	}
	revLines := strings.Split(strings.TrimSpace(string(revBytes)), "\n")
	if len(revLines) < 4 {
		t.Fatalf("expected >= 4 reviews (S1, S2 revise, S2 approve, S3), got %d:\n%s", len(revLines), revBytes)
	}
	for _, line := range revLines {
		parts := strings.Split(line, "|")
		if len(parts) != 2 {
			continue
		}
		revTool, sid := parts[0], parts[1]
		authorTool := agentToTool[storyAuthorAgent[sid]]
		if authorTool != "" && revTool == authorTool {
			t.Fatalf("self-vendor review detected on story %s: author=%s reviewer=%s", sid, authorTool, revTool)
		}
	}

	// 4. Verify templated briefs (both default template in Phase 1 and --brief-template in Phase 2).
	promptEntries, err := os.ReadDir(filepath.Join(sb.standinDir, "prompts"))
	if err != nil || len(promptEntries) == 0 {
		t.Fatalf("no worker prompts captured: %v", err)
	}
	var sawDefaultBrief, sawCustomBrief bool
	for _, ent := range promptEntries {
		b, err := os.ReadFile(filepath.Join(sb.standinDir, "prompts", ent.Name()))
		if err != nil {
			t.Fatal(err)
		}
		txt := string(b)
		if strings.Contains(txt, "- Goal:") && strings.Contains(txt, "- What exists:") &&
			strings.Contains(txt, "- What not to touch:") && strings.Contains(txt, "- Decisions for foreseeable outcomes:") {
			sawDefaultBrief = true
		}
		if strings.Contains(txt, "CUSTOM_BRIEF sprint=") && strings.Contains(txt, "Decisions:") {
			sawCustomBrief = true
		}
	}
	if !sawDefaultBrief || !sawCustomBrief {
		t.Fatalf("templated brief check failed: sawDefault=%v sawCustom=%v", sawDefaultBrief, sawCustomBrief)
	}

	// 5. Verify consumer umbrella pin was bumped and pushed to umbrella-origin.git.
	repoHead := sb.runGit(sb.repoDir, "rev-parse", "HEAD")
	umbrellaSubSHA := sb.runGit(filepath.Join(sb.umbrellaDir, "repo"), "rev-parse", "HEAD")
	if umbrellaSubSHA != repoHead {
		t.Fatalf("umbrella submodule pin = %s, want repo HEAD %s", umbrellaSubSHA, repoHead)
	}
	umbrellaOriginHead := sb.runGit(sb.umbrellaOrigDir, "rev-parse", "main")
	umbrellaLocalHead := sb.runGit(sb.umbrellaDir, "rev-parse", "HEAD")
	if umbrellaOriginHead != umbrellaLocalHead {
		t.Fatalf("umbrella pin bump not pushed: origin=%s local=%s", umbrellaOriginHead, umbrellaLocalHead)
	}

	// 6. Verify sprint automated acceptance ran exactly once at close.
	accBytes, err := os.ReadFile(acceptMarker)
	if err != nil {
		t.Fatalf("sprint acceptance marker not written: %v", err)
	}
	if n := len(strings.Split(strings.TrimSpace(string(accBytes)), "\n")); n != 1 {
		t.Fatalf("sprint acceptance ran %d times, want 1", n)
	}
}

func TestSprintDriveSecondRejectionReplacesWorker(t *testing.T) {
	sb := newSprintDriveSandbox(t)

	sprintID := sb.createSprint(
		"S905 Second Rejection Worker Handoff",
		"Send back once on first changes-requested, then replace with a different worker on second changes-requested",
		"Story merges cleanly after replacement worker passes review",
	)
	s1 := sb.addSprintStory(sprintID, "Deliver alpha with two review rounds", "p0", "Update pkg/alpha (TARGET_PKG=alpha).")
	if err := os.WriteFile(filepath.Join(sb.standinDir, "rules", "reject-twice-"+s1), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	out := sb.mustBashy(sb.repoDir, "conductor-1",
		"sprint", "drive", fmt.Sprintf("%d", sprintID),
		"--owner", "conductor-1",
		"--repo", sb.repoDir,
		"--check-after", "100ms",
		"--ladder-step", "80ms",
		"--work-timeout", "20s",
		"--review-timeout", "15s",
		"--acceptance-cmd", "true",
	)
	if !strings.Contains(out, "stories closed per hour:") {
		t.Fatalf("missing flow metrics:\n%s", out)
	}

	runsBytes, err := os.ReadFile(filepath.Join(sb.standinDir, "runs.log"))
	if err != nil {
		t.Fatal(err)
	}
	var workers []string
	for _, line := range strings.Split(strings.TrimSpace(string(runsBytes)), "\n") {
		parts := strings.Split(line, "|")
		if len(parts) == 3 && parts[2] == s1 {
			workers = append(workers, parts[1])
		}
	}
	// Expected sequence: Worker1 (initial), Worker1 (rework #1), Worker2 (replacement after rejection #2).
	if len(workers) != 3 {
		t.Fatalf("worker invocations = %v (len %d), want 3 (initial, same-worker rework, different-worker replacement)", workers, len(workers))
	}
	if workers[0] != workers[1] {
		t.Fatalf("first rejection did not resume same worker: %v", workers)
	}
	if workers[2] == workers[0] {
		t.Fatalf("second rejection did not replace with a different worker: %v", workers)
	}
}

func TestSprintDrivePrepareGateAndUnpreparable(t *testing.T) {
	sb := newSprintDriveSandbox(t)

	// 1. A story that starts unprepared (todo) is prepared by the driver:
	// start, claim and assign all refuse unprepared stories, so reaching
	// done proves the prepare verb ran, with no --unprepared override.
	prepSprint := sb.createSprint(
		"S905 Prepare Gate",
		"Driver prepares its stories before dispatch",
		"Story merges cleanly",
	)
	prepStory := sb.addSprintStory(prepSprint, "Deliver alpha via prepare gate", "p0", "Update pkg/alpha (TARGET_PKG=alpha).")
	beforeShow := sb.mustBashy(sb.repoDir, "conductor-1", "todo", "show", prepStory, "--base-dir", sb.repoDir)
	if strings.Contains(beforeShow, "prepared") {
		t.Fatalf("story starts with a preparer record, want unprepared:\n%s", beforeShow)
	}

	sb.mustBashy(sb.repoDir, "conductor-1",
		"sprint", "drive", fmt.Sprintf("%d", prepSprint),
		"--owner", "conductor-1",
		"--repo", sb.repoDir,
		"--check-after", "100ms",
		"--ladder-step", "80ms",
		"--work-timeout", "20s",
		"--review-timeout", "15s",
		"--acceptance-cmd", "true",
	)
	showDone := sb.mustBashy(sb.repoDir, "conductor-1", "sprint", "show", fmt.Sprintf("%d", prepSprint), "--json")
	if !strings.Contains(showDone, `"column":"done"`) && !strings.Contains(showDone, `"column": "done"`) {
		t.Fatalf("prepared sprint did not reach done:\n%s", showDone)
	}
	if strings.Contains(showDone, "unprepared override") {
		t.Fatalf("driver passed --unprepared instead of preparing:\n%s", showDone)
	}
	after := sb.mustBashy(sb.repoDir, "conductor-1", "todo", "show", prepStory, "--base-dir", sb.repoDir, "--json")
	for _, line := range strings.Split(strings.TrimSpace(after), "\n") {
		var rec struct {
			T     string `json:"t"`
			Attrs struct {
				Status string `json:"status"`
			} `json:"attrs"`
		}
		if json.Unmarshal([]byte(line), &rec) == nil && rec.T == "node" {
			if rec.Attrs.Status != "done" {
				t.Fatalf("prepared story status = %q, want done", rec.Attrs.Status)
			}
		}
	}
	// The graph node projection does not carry the Sprint 908 prepare
	// record; the text card does ("prepared <ts> by <who>"). The driver
	// prepares as its owner, so the record names conductor-1.
	afterShow := sb.mustBashy(sb.repoDir, "conductor-1", "todo", "show", prepStory, "--base-dir", sb.repoDir)
	if !strings.Contains(afterShow, "prepared") || !strings.Contains(afterShow, "by conductor-1") {
		t.Fatalf("prepared story carries no preparer record:\n%s", afterShow)
	}

	// 2. A story past preparation with no active run to resume cannot be
	// prepared: the driver reports upward (not-ready, naming the refusal)
	// and skips it undispatched — never with --unprepared.
	stuckSprint := sb.createSprint(
		"S905 Unpreparable Story",
		"Driver reports a story it cannot prepare",
		"Never reached",
	)
	stuckStory := sb.addSprintStory(stuckSprint, "Story held by someone else", "p0", "Update pkg/alpha (TARGET_PKG=alpha).")
	// Claim requires a ready story on an active sprint: prepare, start, then claim.
	sb.mustBashy(sb.repoDir, "conductor-1", "todo", "--base-dir", sb.repoDir, "prepare", stuckStory[:8])
	sb.mustBashy(sb.repoDir, "conductor-1", "sprint", "start", fmt.Sprintf("%d", stuckSprint), "--owner", "conductor-1")
	sb.mustBashy(sb.repoDir, "worker-a", "sprint", "claim", fmt.Sprintf("%d", stuckSprint), stuckStory, "--owner", "worker-a", "--repo", sb.repoDir)

	_, errOut, code := sb.runBashy(sb.repoDir, "conductor-1",
		"sprint", "drive", fmt.Sprintf("%d", stuckSprint),
		"--owner", "conductor-1",
		"--repo", sb.repoDir,
		"--check-after", "100ms",
		"--ladder-step", "80ms",
		"--work-timeout", "20s",
		"--review-timeout", "15s",
		"--acceptance-cmd", "true",
	)
	if code == 0 {
		t.Fatalf("drive over an unpreparable story succeeded, want a not-ready report")
	}
	combined := errOut
	if !strings.Contains(combined, "not-ready") {
		t.Fatalf("missing not-ready report for unpreparable story (code=%d):\n%s", code, combined)
	}
	stuckShow := sb.mustBashy(sb.repoDir, "conductor-1", "sprint", "show", fmt.Sprintf("%d", stuckSprint), "--json")
	if !strings.Contains(stuckShow, "STOP [not-ready]") {
		t.Fatalf("card missing STOP [not-ready] comment:\n%s", stuckShow)
	}
	if strings.Contains(stuckShow, "unprepared override") {
		t.Fatalf("driver passed --unprepared instead of reporting:\n%s", stuckShow)
	}
	var stuckCard struct {
		Result struct {
			Sprint struct {
				Thread []struct {
					Kind string `json:"kind"`
					Body string `json:"body"`
				} `json:"thread"`
			} `json:"sprint"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(stuckShow), &stuckCard); err != nil {
		t.Fatal(err)
	}
	for _, c := range stuckCard.Result.Sprint.Thread {
		if c.Kind == "assign" && strings.Contains(c.Body, stuckStory) {
			t.Fatalf("driver dispatched the unpreparable story: %s", c.Body)
		}
	}
}

func TestSprintDriveIgnoresForeignVerdict(t *testing.T) {
	sb := newSprintDriveSandbox(t)
	// The test joins a live reviewer seat in the sandbox room so it can
	// record a foreign verdict through the same verified path the
	// stand-in reviewers use (a reviewer's own record, never --reviewer).
	// BASHY_ROOM_DIR outranks BASHY_HOME, so an ambient override (e.g. on
	// a shared lane) would divert the join away from the room the sandbox
	// children see: clear it in this process and in the sandbox env.
	t.Setenv("BASHY_HOME", filepath.Join(sb.root, "bashy-home"))
	t.Setenv("BASHY_ROOM_DIR", "")
	t.Setenv("BASHY_FLEET_DIR", filepath.Join(sb.root, "fleet"))
	sb.baseEnv = append(sb.baseEnv, "BASHY_ROOM_DIR=")

	sprintID := sb.createSprint(
		"S905 Foreign Verdict",
		"Only the dispatched reviewer's own fresh verdict decides",
		"A foreign verdict mid-wait is ignored; the story merges",
	)
	story := sb.addSprintStory(sprintID, "Deliver alpha despite a foreign verdict", "p0", "Update pkg/alpha (TARGET_PKG=alpha).")
	if err := os.WriteFile(filepath.Join(sb.standinDir, "rules", "hold-review-"+story), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sb.mustBashy(sb.repoDir, "conductor-1", "todo", "--base-dir", sb.repoDir, "prepare", story[:8])
	sb.mustBashy(sb.repoDir, "conductor-1", "sprint", "start", fmt.Sprintf("%d", sprintID), "--owner", "conductor-1")

	// Run the drive alongside: it dispatches a reviewer whose own record
	// the stand-in holds until the foreign verdict below is in.
	type driveResult struct {
		out, errOut string
		code        int
	}
	driveDone := make(chan driveResult, 1)
	go func() {
		out, errOut, code := sb.runBashy(sb.repoDir, "conductor-1",
			"sprint", "drive", fmt.Sprintf("%d", sprintID),
			"--owner", "conductor-1",
			"--repo", sb.repoDir,
			"--check-after", "100ms",
			"--ladder-step", "80ms",
			"--work-timeout", "20s",
			"--review-timeout", "30s",
			"--acceptance-cmd", "true",
		)
		driveDone <- driveResult{out, errOut, code}
	}()

	// Wait for the dispatched review run to start (the driver's
	// pre-wait snapshot lands just after), give it a beat so the foreign
	// verdict is fresh rather than historical, record request-changes as
	// worker-b — never the dispatched reviewer — and release the hold.
	started := filepath.Join(sb.standinDir, "state", "review-started-"+story)
	deadline := time.Now().Add(90 * time.Second)
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("review run never started")
		}
		time.Sleep(200 * time.Millisecond)
	}
	time.Sleep(3 * time.Second)
	foreignID := room.AgentClaimID("worker-b")
	if err := room.Join(room.Card{ID: foreignID, Nick: "worker-b", Tool: "vendor-b", Model: "model-b1", PID: os.Getpid(), Mode: "interactive", Caps: []string{room.CapInboxDelivery}}); err != nil {
		t.Fatal(err)
	}
	// Fail fast here (not on the CLI's refusal) if the seat is not visible
	// in the sandbox room the children read.
	seenForeign := false
	if cards, err := room.PeekMembers(); err == nil {
		for _, c := range cards {
			if c.ID == foreignID && c.Nick == "worker-b" {
				seenForeign = true
			}
		}
	}
	if !seenForeign {
		t.Fatalf("joined seat %s not visible in sandbox room %s", foreignID, room.Dir())
	}
	sb.mustBashy(sb.repoDir, "worker-b", "sprint", "review-result", fmt.Sprintf("%d", sprintID), "--story", story, "--verdict", "request-changes")
	room.Leave(foreignID)
	if err := os.WriteFile(filepath.Join(sb.standinDir, "state", "go-"+story), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res := <-driveDone
	if res.code != 0 {
		t.Fatalf("drive exited %d:\nstdout:\n%s\nstderr:\n%s", res.code, res.out, res.errOut)
	}

	// The story merged on the dispatched reviewer's approve: exactly one
	// worker invocation (no rework over the foreign verdict).
	runsBytes, err := os.ReadFile(filepath.Join(sb.standinDir, "runs.log"))
	if err != nil {
		t.Fatal(err)
	}
	invocations := 0
	for _, line := range strings.Split(strings.TrimSpace(string(runsBytes)), "\n") {
		parts := strings.Split(line, "|")
		if len(parts) == 3 && parts[2] == story {
			invocations++
		}
	}
	if invocations != 1 {
		t.Fatalf("worker invocations = %d, want 1 (foreign verdict must not cause rework)", invocations)
	}
	// reviews.log records only stand-in runs (the dispatched reviewer);
	// the foreign verdict went through the CLI directly, so it is visible
	// on the card thread instead. Exactly one stand-in review ran, and the
	// card carries worker-b's request-changes alongside the merge: the
	// foreign verdict was present mid-wait and ignored.
	revBytes, err := os.ReadFile(filepath.Join(sb.standinDir, "reviews.log"))
	if err != nil {
		t.Fatal(err)
	}
	revLines := strings.Split(strings.TrimSpace(string(revBytes)), "\n")
	if len(revLines) != 1 {
		t.Fatalf("expected exactly 1 stand-in review (the dispatched reviewer), got %d:\n%s", len(revLines), revBytes)
	}
	showDone := sb.mustBashy(sb.repoDir, "conductor-1", "sprint", "show", fmt.Sprintf("%d", sprintID), "--json")
	if !strings.Contains(showDone, `"column":"done"`) && !strings.Contains(showDone, `"column": "done"`) {
		t.Fatalf("story did not merge on the dispatched reviewer's verdict:\n%s", showDone)
	}
	if !strings.Contains(showDone, "request-changes") {
		t.Fatalf("foreign worker-b verdict missing from the card:\n%s", showDone)
	}
}

func TestSprintDriveFlowSettingsAndStallStatus(t *testing.T) {
	sb := newSprintDriveSandbox(t)

	// 1. F2: Sprint exceeding --max-sprint-stories refuses with actionable fix command.
	bigSprint := sb.createSprint("Oversized Sprint", "Test F2 cap", "Refuse >2 stories")
	sA := sb.addSprintStory(bigSprint, "Story A", "p0", "TARGET_PKG=alpha")
	sB := sb.addSprintStory(bigSprint, "Story B", "p1", "TARGET_PKG=beta")
	sExtra := sb.addSprintStory(bigSprint, "Story C", "p2", "TARGET_PKG=gamma")
	// Sprint 908: start, claim and assign take only ready stories.
	for _, sid := range []string{sA, sB, sExtra} {
		sb.mustBashy(sb.repoDir, "conductor-1", "todo", "--base-dir", sb.repoDir, "prepare", sid[:8])
	}

	_, errOut, code := sb.runBashy(sb.repoDir, "conductor-1",
		"sprint", "drive", fmt.Sprintf("%d", bigSprint),
		"--owner", "conductor-1",
		"--repo", sb.repoDir,
		"--max-sprint-stories", "2",
	)
	if code == 0 || !strings.Contains(errOut, "bashy todo edit <story-id> --sprint 0") {
		t.Fatalf("expected F2 refusal with fix command, got code=%d stderr=%s", code, errOut)
	}
	sb.mustBashy(sb.repoDir, "conductor-1", "todo", "edit", sExtra, "--sprint", "0", "--base-dir", sb.repoDir)

	// 2. F3: --no-local-tests without --test-host or --test-runner refuses with actionable fix command.
	_, errOut, code = sb.runBashy(sb.repoDir, "conductor-1",
		"sprint", "drive", fmt.Sprintf("%d", bigSprint),
		"--owner", "conductor-1",
		"--repo", sb.repoDir,
		"--no-local-tests",
	)
	if code == 0 || !strings.Contains(errOut, "--test-host") {
		t.Fatalf("expected F3 refusal naming --test-host, got code=%d stderr=%s", code, errOut)
	}

	// 3. F6: sprint drive status reports oldest unreviewed submission and STALLED when 0 stories close past threshold.
	sb.mustBashy(sb.repoDir, "conductor-1", "sprint", "start", fmt.Sprintf("%d", bigSprint), "--owner", "conductor-1")
	openStoriesOut := sb.mustBashy(sb.repoDir, "conductor-1", "sprint", "next", fmt.Sprintf("%d", bigSprint), "--json")
	var nextEnv struct {
		Result struct {
			Story struct {
				Ref struct {
					ID string `json:"id"`
				} `json:"ref"`
			} `json:"story"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(openStoriesOut), &nextEnv); err != nil {
		t.Fatal(err)
	}
	subStory := nextEnv.Result.Story.Ref.ID
	sb.mustBashy(sb.repoDir, "worker-a", "sprint", "claim", fmt.Sprintf("%d", bigSprint), subStory, "--owner", "worker-a", "--repo", sb.repoDir)
	sb.mustBashy(sb.repoDir, "worker-a", "sprint", "submit", fmt.Sprintf("%d", bigSprint), subStory, "--as", "worker-a", "--repo", sb.repoDir, "-m", "pending review")
	time.Sleep(1100 * time.Millisecond)

	statusOut := sb.mustBashy(sb.repoDir, "conductor-1",
		"sprint", "drive", "status", fmt.Sprintf("%d", bigSprint),
		"--stall-after", "1s",
	)
	if !strings.Contains(statusOut, "stories closed per hour: 0") ||
		!strings.Contains(statusOut, "oldest unreviewed submission:") ||
		!strings.Contains(statusOut, subStory[:8]) ||
		!strings.Contains(statusOut, "flow status: STALLED") {
		t.Fatalf("unexpected stalled status output:\n%s", statusOut)
	}
}

func TestSprintDriveQueueModeWithRemoteRunnerAndLane(t *testing.T) {
	sb := newSprintDriveSandbox(t)

	runnerLog := filepath.Join(sb.root, "remote-runner.log")
	runnerScript := filepath.Join(sb.standinDir, "gate-runner.sh")
	runnerBody := fmt.Sprintf("#!/usr/bin/env bash\nset -euo pipefail\necho \"$1\" >> %q\nbash -c \"$1\"\n", runnerLog)
	if err := os.WriteFile(runnerScript, []byte(runnerBody), 0o755); err != nil {
		t.Fatal(err)
	}
	sb.mustBashy(sb.repoDir, "conductor-1", "resource", "add", "gate.lane1", "--kind", "resource")

	q1 := sb.createSprint("Queue Sprint 1", "Deliver alpha via queue", "Tests pass on routed runner")
	sQ1 := sb.addSprintStory(q1, "Queue story alpha", "p0", "Update pkg/alpha (TARGET_PKG=alpha).")
	q2 := sb.createSprint("Queue Sprint 2", "Deliver beta via queue", "Tests pass on routed runner")
	sb.addSprintStory(q2, "Queue story beta", "p0", "Update pkg/beta (TARGET_PKG=beta).")
	sb.runGit(sb.repoDir, "add", "docs/todo", "docs/sprint")
	sb.runGit(sb.repoDir, "commit", "-m", fmt.Sprintf("chore(sprint): seed backlog queue stories\n\nSprint: #%d\nStory: #1\nStory-ID: %s\nAgent: conductor-1", q1, sQ1))
	sb.runGit(sb.repoDir, "push", "origin", "main")

	queueOut := sb.mustBashy(sb.repoDir, "conductor-1",
		"sprint", "drive", "queue",
		"--owner", "conductor-1",
		"--repo", sb.repoDir,
		"--lanes", "1",
		"--no-local-tests",
		"--test-runner", runnerScript,
		"--lane", "resource:gate.lane1",
		"--check-after", "100ms",
		"--ladder-step", "80ms",
		"--acceptance-cmd", "go test -count=1 ./...",
	)
	if !strings.Contains(queueOut, "stories closed per hour:") || !strings.Contains(queueOut, "oldest unreviewed submission:") {
		t.Fatalf("queue output missing flow metrics:\n%s", queueOut)
	}

	for _, id := range []int{q1, q2} {
		sjson := sb.mustBashy(sb.repoDir, "conductor-1", "sprint", "show", fmt.Sprintf("%d", id), "--json")
		if !strings.Contains(sjson, `"column":"done"`) && !strings.Contains(sjson, `"column": "done"`) {
			t.Fatalf("queue sprint %d did not reach done:\n%s", id, sjson)
		}
	}
	// Both generated records must reach the remote, including the final
	// queued sprint (which has no subsequent clean-merge check).
	records, err := filepath.Glob(filepath.Join(sb.repoDir, "docs", "sprint", "*.md"))
	if err != nil || len(records) != 2 {
		t.Fatalf("sprint records: %v, %v", records, err)
	}
	for _, record := range records {
		remote := sb.runGit(sb.originDir, "show", "main:docs/sprint/"+filepath.Base(record))
		if !strings.Contains(remote, "\ncolumn: done\n") {
			t.Fatalf("missing done state on remote for %s: %s", record, remote)
		}
	}
	rBytes, err := os.ReadFile(runnerLog)
	if err != nil || !strings.Contains(string(rBytes), "go test -count=1 ./pkg/alpha") || !strings.Contains(string(rBytes), "go test -count=1 ./pkg/beta") {
		t.Fatalf("routed test runner did not run touched-package tests: err=%v log=%q", err, rBytes)
	}
}
