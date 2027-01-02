// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"github.com/qiangli/bashy/internal/agentos/adapterembed/layout"
	"github.com/qiangli/coreutils/pkg/schedule"
	"github.com/qiangli/coreutils/tool"
	"github.com/qiangli/yoke/pkg/artifact"
	"github.com/qiangli/yoke/pkg/commandcobra"
	"github.com/qiangli/yoke/pkg/shape/slot"
	"github.com/qiangli/yoke/pkg/src"
	"github.com/qiangli/yoke/pkg/telemetry"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

const (
	adapterExecEnv   = "BASHY_ADAPTER_EXEC"
	adapterInprocEnv = "BASHY_ADAPTER_INPROC"
	adapterSelfEnv   = "BASHY_ADAPTER_SELF"
	adaptersRootEnv  = "BASHY_ADAPTERS_ROOT"
	invokedAsEnv     = "BASHY_INVOKED_AS"
)

// adaptedVerbs maps front-door verb spellings (including aliases) to their
// folder and entry directory under the bashy repository.
var adaptedVerbs = map[string][2]string{
	"stats": {"yoke", "stats"},

	// optional/ — non-POSIX classic Unix/utility commands (Cluster 1).
	"atq":      {"optional", "atq"},
	"atrm":     {"optional", "atrm"},
	"cal":      {"optional", "cal"},
	"ncal":     {"optional", "cal"},
	"clip":     {"optional", "clip"},
	"duration": {"optional", "duration"},
	"gzip":     {"optional", "gzip"},
	"gunzip":   {"optional", "gzip"},
	"zcat":     {"optional", "gzip"},
	"hexdump":  {"optional", "hexdump"},
	"jq":       {"optional", "jq"},
	"ntp":      {"optional", "ntp"},
	"sntp":     {"optional", "ntp"},
	"tar":      {"optional", "tar"},
	"tree":     {"optional", "tree"},
	"tz":       {"optional", "tz"},
	"watch":    {"optional", "watch"},
	"which":    {"optional", "which"},
	"why":      {"optional", "why"},
	"wslpath":  {"optional", "winpath"},
	"cygpath":  {"optional", "winpath"},

	// optional/ — GNU-only coreutils extras (Cluster 2).
	"arch":      {"optional", "arch"},
	"b2sum":     {"optional", "b2sum"},
	"base32":    {"optional", "base32"},
	"base64":    {"optional", "base64"},
	"basenc":    {"optional", "basenc"},
	"chcon":     {"optional", "chcon"},
	"dir":       {"optional", "dir"},
	"dircolors": {"optional", "dircolors"},
	"factor":    {"optional", "factor"},
	"fmt":       {"optional", "fmt"},
	"groups":    {"optional", "groups"},
	"hostid":    {"optional", "hostid"},
	"hostname":  {"optional", "hostname"},
	"install":   {"optional", "install"},
	"link":      {"optional", "link"},
	"md5sum":    {"optional", "md5sum"},
	"mknod":     {"optional", "mknod"},
	"mktemp":    {"optional", "mktemp"},
	"nl":        {"optional", "nl"},
	"nproc":     {"optional", "nproc"},
	"numfmt":    {"optional", "numfmt"},
	"pinky":     {"optional", "pinky"},
	"printenv":  {"optional", "printenv"},
	"ptx":       {"optional", "ptx"},
	"readlink":  {"optional", "readlink"},
	"realpath":  {"optional", "realpath"},
	"seq":       {"optional", "seq"},
	"sha1sum":   {"optional", "sha1sum"},
	"sha224sum": {"optional", "sha224sum"},
	"sha256sum": {"optional", "sha256sum"},
	"sha384sum": {"optional", "sha384sum"},
	"sha512sum": {"optional", "sha512sum"},
	"shred":     {"optional", "shred"},
	"shuf":      {"optional", "shuf"},
	"stat":      {"optional", "stat"},
	"stdbuf":    {"optional", "stdbuf"},
	"sum":       {"optional", "sum"},
	"sync":      {"optional", "sync"},
	"tac":       {"optional", "tac"},
	"timeout":   {"optional", "timeout"},
	"truncate":  {"optional", "truncate"},
	"unlink":    {"optional", "unlink"},
	"uptime":    {"optional", "uptime"},
	"users":     {"optional", "users"},
	"vdir":      {"optional", "vdir"},
	"whoami":    {"optional", "whoami"},
	"yes":       {"optional", "yes"},

	// toolchain/ — self-provisioning third-party toolchains (Cluster 3).
	"go":      {"toolchain", "go"},
	"cmake":   {"toolchain", "cmake"},
	"clang":   {"toolchain", "clang"},
	"zig":     {"toolchain", "zig"},
	"node":    {"toolchain", "node"},
	"npm":     {"toolchain", "npm"},
	"npx":     {"toolchain", "npx"},
	"pnpm":    {"toolchain", "pnpm"},
	"yarn":    {"toolchain", "yarn"},
	"python":  {"toolchain", "python"},
	"pip":     {"toolchain", "pip"},
	"uv":      {"toolchain", "uv"},
	"mise":    {"toolchain", "mise"},
	"cargo":   {"toolchain", "cargo"},
	"rustc":   {"toolchain", "rustc"},
	"rustup":  {"toolchain", "rustup"},
	"rust":    {"toolchain", "rust"},
	"pwsh":    {"toolchain", "pwsh"},
	"git-scm": {"toolchain", "git-scm"},
	"curl":    {"toolchain", "curl"},

	// yoke/ — standalone Yoke applets & direct-constructor verbs (Cluster 4A).
	"ast":         {"yoke", "ast"},
	"browser":     {"yoke", "browser"},
	"dag":         {"yoke", "dag"},
	"db":          {"yoke", "db"},
	"fetch":       {"yoke", "fetch"},
	"foreman":     {"yoke", "foreman"},
	"graph":       {"yoke", "graph"},
	"lens":        {"yoke", "lens"},
	"lens-script": {"yoke", "lens"},
	"kb":          {"yoke", "kb"},
	"mb":          {"yoke", "mb"},
	"meet":        {"yoke", "meet"},
	"messages":    {"yoke", "mb"},
	"inbox":       {"yoke", "inbox"},
	"sprint":      {"yoke", "sprint"},
	"tokens":      {"yoke", "tokens"},
	"llm":         {"yoke", "llm"},
	"share":       {"yoke", "share"},
	"adapt":       {"yoke", "adapt"},
	"adapter":     {"yoke", "adapter"},
	"infra":       {"yoke", "infra"},
	"token":       {"yoke", "token"},
	"fleet":       {"yoke", "fleet"},
	"satellite":   {"yoke", "satellite"},
	"member":      {"yoke", "member"},
	"profile":     {"yoke", "profile"},
	"contacts":    {"yoke", "contacts"},
	"group":       {"yoke", "group"},
	"superadmin":  {"yoke", "superadmin"},
	"desktop":     {"yoke", "desktop"},
	"journey":     {"yoke", "journey"},
	"suite":       {"yoke", "suite"},
	"reproduce":   {"yoke", "reproduce"},
	"paired-host": {"yoke", "paired-host"},
	"offer":       {"yoke", "offer"},
	"files":       {"yoke", "files"},
	"resource":    {"yoke", "resource"},
	"resources":   {"yoke", "resource"},
	"handoff":     {"yoke", "handoff"},
	"resume":      {"yoke", "resume"},
	"todo":        {"yoke", "todo"},
	"issue":       {"yoke", "todo"},
	"pair":        {"yoke", "pair"},
	"judge":       {"yoke", "judge"},
	"gate":        {"yoke", "gate"},
	"coach":       {"yoke", "coach"},
	"delegate":    {"yoke", "delegate"},
	"supervise":   {"yoke", "supervise"},
	"capability":  {"yoke", "capability"},
	"chat":        {"yoke", "chat"},
	"invoke":      {"yoke", "chat"},
	"leaderboard": {"yoke", "leaderboard"},
	"sdlc":        {"yoke", "sdlc"},
	"web":         {"yoke", "web"},
	"weave":       {"yoke", "weave"},
	"sota":        {"yoke", "sota"},
	"account":     {"yoke", "account"},
	"secret":      {"yoke", "secret"},
	"secrets":     {"yoke", "secret"},
	"herald":      {"yoke", "herald"},
	"a2a":         {"yoke", "herald"},
	"acp":         {"yoke", "acp"},
	"ask":         {"yoke", "ask"},
	"mod":         {"yoke", "mod"},
	"schedule":    {"yoke", "schedule"},
	"outpost":     {"yoke", "outpost"},
	"peer":        {"yoke", "peer"},
	"sphere":      {"yoke", "peer"},
	"tessaro":     {"yoke", "tessaro"},
	"login":       {"yoke", "login"},
	"mirror":      {"yoke", "mirror"},

	// optional/ — binmgr-managed external CLIs (Cluster 5A).
	"loom":        {"optional", "loom"},
	"zot":         {"optional", "zot"},
	"seaweedfs":   {"optional", "seaweedfs"},
	"kopia":       {"optional", "kopia"},
	"act":         {"optional", "act"},
	"act-runner":  {"optional", "act-runner"},
	"gh":          {"optional", "gh"},
	"rclone":      {"optional", "rclone"},
	"kubectl":     {"optional", "kubectl"},
	"helm":        {"optional", "helm"},
	"govulncheck": {"yoke", "govulncheck"},
	"osv-scanner": {"optional", "osv-scanner"},
	"osvscanner":  {"optional", "osv-scanner"},
	"grype":       {"optional", "grype"},

	// optional/ — declarative registry CLIs (Cluster 5B).
	"aws":           {"optional", "aws"},
	"az":            {"optional", "az"},
	"gcloud":        {"optional", "gcloud"},
	"glab":          {"optional", "glab"},
	"gws":           {"optional", "gws"},
	"doctl":         {"optional", "doctl"},
	"gitea":         {"optional", "gitea"},
	"karmadactl":    {"optional", "karmadactl"},
	"rg":            {"optional", "rg"},
	"tofu":          {"optional", "tofu"},
	"m365":          {"optional", "m365"},
	"gam":           {"optional", "gam"},
	"psql":          {"optional", "psql"},
	"mongosh":       {"optional", "mongosh"},
	"valkey-cli":    {"optional", "valkey-cli"},
	"snow":          {"optional", "snow"},
	"mosquitto":     {"optional", "mosquitto"},
	"rabbitmqadmin": {"optional", "rabbitmqadmin"},
	"kcat":          {"optional", "kcat"},
	"sf":            {"optional", "sf"},
	"stripe":        {"optional", "stripe"},
	"twilio":        {"optional", "twilio"},
	"slack":         {"optional", "slack"},

	// yoke/ — lean external engine & observability shims (Cluster 5C, S990.3b).
	"podman":  {"yoke", "podman"},
	"oci":     {"yoke", "podman"},
	"sandbox": {"yoke", "podman"},
	"docker":  {"yoke", "podman"},
	"otel":    {"yoke", "otel"},
}

func isAdaptedVerb(name string) bool {
	_, ok := adaptedVerbs[name]
	return ok
}

func lookupAdaptedVerb(name string) (folder, entry string, ok bool) {
	fe, ok := adaptedVerbs[name]
	if !ok {
		return "", "", false
	}
	return fe[0], fe[1], true
}

// customAgentCLIEntries lists the shipped baseline steerable agent CLIs that
// carry dedicated standalone adapters under bashy/yoke/<tool>/. Any other
// steerable tool dynamically added via $BASHY_TOOLS_PATH / ~/.config/bashy/tools
// routes through bashy/yoke/agent-cli/. Kept separate from adaptedVerbs so
// steerable tool shortcuts preserve their exact lowest-precedence dispatch slot
// after coreutils, registry, user-registered commands, and embedded skill docs.
var customAgentCLIEntries = map[string]bool{
	"claude":   true,
	"codex":    true,
	"copilot":  true,
	"grok":     true,
	"agy":      true,
	"aider":    true,
	"dsh":      true,
	"muse":     true,
	"opencode": true,
	"zcode":    true,
}

func customAgentCLIEntry(toolName string) string {
	if customAgentCLIEntries[toolName] {
		return toolName
	}
	return "agent-cli"
}

// The product build supplies this registry only for the scratch image.
// Keep os.Exit and global command state confined to a child, as with the
// normal standalone executables.
var scratchAdapters map[string]func()

// The two flags with which bashy starts itself to run one linked tool.
const (
	scratchAdapterFlag = "--bashy-scratch-adapter"
	optionalToolFlag   = "--bashy-optional-tool"
)

func RunScratchAdapter() {
	if len(os.Args) >= 3 && os.Args[1] == scratchAdapterFlag {
		if run := scratchAdapters[os.Args[2]]; run != nil {
			refuseUnderCap(append([]string{baseName(os.Args[2])}, os.Args[3:]...))
			os.Args = os.Args[2:]
			run()
			os.Exit(0)
		}
	}
}

// RunOptionalTool runs a linked optional tool in a child of the stock bashy
// binary so the front door never compiles a second copy (S990.2).
func RunOptionalTool() {
	if len(os.Args) >= 3 && os.Args[1] == optionalToolFlag {
		name := os.Args[2]
		refuseUnderCap(os.Args[2:])
		if t := tool.Lookup(name); t != nil {
			for _, k := range []string{"BASHY_SELF", adapterSelfEnv, adapterExecEnv, adapterInprocEnv, invokedAsEnv} {
				_ = os.Unsetenv(k)
			}
			dropOptionalChildReady()
			dir, err := os.Getwd()
			if err != nil {
				fmt.Fprintf(os.Stderr, "bashy: %s: %v\n", name, err)
				os.Exit(1)
			}
			rc := &tool.RunContext{
				Ctx:   context.Background(),
				Dir:   dir,
				Env:   os.Environ(),
				FS:    tool.NewLocalFS(),
				Stdio: tool.Stdio{In: os.Stdin, Out: os.Stdout, Err: os.Stderr},
			}
			os.Exit(t.Run(rc, os.Args[3:]))
		}
		if code, ok := runLinkedOptionalExt(name, os.Args[3:]); ok {
			os.Exit(code)
		}
	}
}

// runCommandAdapter routes a front-door command through its folder-organized
// Bash# adapter (<folder>/<entry>/<entry>.bsh), passing argv, stdio, env, and
// exit status through unchanged. If an active shaped CLI slot exists for the
// command, it executes that slot directly (honouring bashy shape).
func runCommandAdapter(folder, entry, invokedAs string, args []string) (code int) {
	if invokedAs == "" {
		invokedAs = entry
	}
	verb := ""
	if len(args) > 0 {
		verb = args[0]
	}
	ctx, finish := telemetry.BeginInvocation(context.Background(), invokedAs, verb)
	defer func() { finish(code) }()
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	stageParent := carrier.Get("traceparent")
	delegate, guardErr := nextDelegation(invokedAs)
	activeSlot := false
	if !certProfile() {
		for _, slotName := range uniqueStrings(invokedAs, entry) {
			if active, ok, err := shapeSlotSelect(slotName); err == nil && ok && active.Path != "" {
				activeSlot = true
				env, envErr := slot.EntryEnvironment(active.Path, appendAdapterEnv(os.Environ(), invokedAs, false))
				if envErr == nil {
					if stageParent != "" {
						env = append(env, "BASHY_STAGE_TRACEPARENT="+stageParent)
					}
					if guardErr != nil {
						fmt.Fprintln(os.Stderr, guardErr)
						return 126
					}
					return shapeSlotLaunch(active.Path, append([]string{invokedAs}, args...), delegate.env(env))
				}
			}
		}
	}

	if !activeSlot && (folder == "pack" || folder == "yoke" && yokeReason[entry] == "leaves later") {
		if guardErr != nil {
			fmt.Fprintln(os.Stderr, guardErr)
			return 126
		}
		if status, handled := runPack(entry, invokedAs, args, delegate, stageParent, folder == "pack"); handled {
			return status
		}
	}

	if !activeSlot && folder == "yoke" && entry == "kb" && len(args) > 0 && args[0] == "session-context" {
		if guardErr != nil {
			fmt.Fprintln(os.Stderr, guardErr)
			return 126
		}
		return runKBSessionContextCLI(args[1:], os.Stdout, os.Stderr)
	}

	if !activeSlot && folder == "yoke" && starterAdapter(entry, args) && coldStarterAdapter(entry) {
		return runStarterAdapter(entry, args)
	}

	if guardErr != nil {
		fmt.Fprintln(os.Stderr, guardErr)
		return 126
	}
	// The scheduler is already linked for schemas and inspection. A fresh
	// install must not compile it again; explicit sources, shapes and packs win.
	if !activeSlot && folder == "yoke" && entry == "schedule" && os.Getenv(adaptersRootEnv) == "" {
		leave := delegate.enter()
		defer leave()
		return commandcobra.RunCobraArgs(schedule.NewScheduleCmd(), args, "", nil)
	}
	key := folder + "/" + entry
	if scratchAdapters[key] != nil && os.Getenv(adaptersRootEnv) == "" {
		self := bashySelfPath()
		cmd := exec.Command(self, append([]string{scratchAdapterFlag, key}, args...)...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		env := appendAdapterEnv(os.Environ(), invokedAs, false)
		env = append(stripEnvKey(env, "BASHY_EXE"), "BASHY_EXE="+self, adapterSelfEnv+"="+self)
		if stageParent != "" {
			env = append(env, "BASHY_STAGE_TRACEPARENT="+stageParent)
		}
		cmd.Env = delegate.env(env)
		if err := cmd.Run(); err != nil {
			return childErrorStatus(err)
		}
		return 0
	}
	// When BASHY_ADAPTERS_ROOT is set, an optional/NAME script there still
	// wins; if it is absent, fall back to the linked copy. toolchain keeps
	// the strict BASHY_ADAPTERS_ROOT rule: only use the linked copy when
	// BASHY_ADAPTERS_ROOT is unset.
	useLinkedOptional := folder == "optional" && (tool.Lookup(invokedAs) != nil || hasLinkedOptionalExt(invokedAs)) && (os.Getenv(adaptersRootEnv) == "" || resolveAdapterScript(folder, entry) == "")
	useLinkedToolchain := folder == "toolchain" && hasLinkedToolchainExt(invokedAs) && os.Getenv(adaptersRootEnv) == ""
	if useLinkedOptional || useLinkedToolchain {
		self := bashySelfPath()
		cmd := exec.Command(self, append([]string{optionalToolFlag, invokedAs}, args...)...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		env := appendAdapterEnv(os.Environ(), invokedAs, false)
		env = append(stripEnvKey(env, "BASHY_EXE"), "BASHY_EXE="+self, adapterSelfEnv+"="+self)
		if stageParent != "" {
			env = append(env, "BASHY_STAGE_TRACEPARENT="+stageParent)
		}
		cmd.Env = delegate.env(env)
		markStarted, gotTerm, stop := startOptionalChildSignalForward(cmd)
		defer stop()
		if err := cmd.Start(); err != nil {
			return childErrorStatus(err)
		}
		markStarted()
		if err := cmd.Wait(); err != nil {
			code := childErrorStatus(err)
			if gotTerm() && code == 0 {
				return sigtermExitCode()
			}
			return code
		}
		if gotTerm() {
			return sigtermExitCode()
		}
		return 0
	}
	scriptPath := resolveAdapterScript(folder, entry)
	if scriptPath == "" {
		if root := strings.TrimSpace(os.Getenv(adaptersRootEnv)); root != "" {
			// An explicit adapter root is authoritative: nothing else is
			// searched, not even the adapters built into this binary.
			if folder == "optional" {
				fmt.Fprintf(os.Stderr, "bashy %s: optional/%s/%s.bsh not found under %s=%s (source: https://github.com/dhnt/optional). Clone it with: bashy git clone https://github.com/dhnt/optional — or unset %s to use the copy built into bashy.\n",
					invokedAs, entry, entry, adaptersRootEnv, root, adaptersRootEnv)
				return 127
			}
			fmt.Fprintf(os.Stderr, "bashy %s: adapter %s/%s/%s.bsh not found under %s=%s, the only place searched while %s is set. Add the adapter there, or unset %s to use the one built into bashy, then run the command again.\n",
				invokedAs, folder, entry, entry, adaptersRootEnv, root, adaptersRootEnv, adaptersRootEnv)
			return 127
		}
		if folder == "optional" {
			fmt.Fprintf(os.Stderr, "bashy %s: optional/%s/%s.bsh is not present locally (source: https://github.com/dhnt/optional). Clone it with: bashy git clone https://github.com/dhnt/optional\n",
				invokedAs, entry, entry)
			return 127
		}
		fmt.Fprintf(os.Stderr, "bashy %s: adapter %s/%s/%s.bsh not found\n", invokedAs, folder, entry, entry)
		return 127
	}
	buildDir := filepath.Dir(scriptPath)
	buildsGo := embeddedAdapterBuildsGo(path.Join(folder, entry, path.Base(entry)+".bsh"))

	self := bashySelfPath()
	cmdArgs := make([]string, 0, 2+len(args))
	cmdArgs = append(cmdArgs, "--bashsharp", scriptPath)
	cmdArgs = append(cmdArgs, args...)

	cmd := exec.Command(self, cmdArgs...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Env = append(appendAdapterEnv(os.Environ(), invokedAs, true), "BASHY_SCRIPT_PATH="+scriptPath)
	cmd.Env = delegate.env(cmd.Env)
	cacheBin := adapterCachedBinary(cmd.Env, folder, entry)
	wait := os.Getenv(adapterNoWaitEnv) == ""
	cmd.Env = stripEnvKey(cmd.Env, adapterNoWaitEnv) // for this call, not for what the helper calls
	if adapterBuiltHere(scriptPath, folder, entry) {
		err := ensureAdapterBuilt(self, cmd.Env, buildDir, cacheBin, wait)
		if refused, ok := errors.AsType[adapterCompileError](err); ok {
			return reportAdapterBuildFailure(os.Stderr, invokedAs, folder, entry, buildDir, string(refused), 1)
		} else if errors.Is(err, errAdapterPreparing) || errors.Is(err, errAdapterTimeout) {
			fmt.Fprintf(os.Stderr, "bashy %s: %v\n", invokedAs, err)
			return adapterNotReady
		} else if err != nil { // the wrapper builds, or uses the program it has
			fmt.Fprintf(os.Stderr, "bashy %s: not built ahead: %v\n", invokedAs, err)
		}
	}
	cmd.Stderr = os.Stderr
	var build *adapterBuildStderr
	if buildsGo && !isExecutableFile(cacheBin) {
		// The child writes this per-invocation delimiter before launching the
		// cached payload. The build and payload may arrive in one pipe read.
		token := rand.Text()
		build = &adapterBuildStderr{marker: adapterExecMarker(token), out: os.Stderr}
		cmd.Stderr = build
		cmd.Env = append(cmd.Env, adapterBuildTokenEnv+"="+token)
	}
	// The sprint adapter is built with -buildvcs=false. Check containment
	// against the installed parent, just as the in-process board does.
	if folder == "yoke" && entry == "sprint" && verb == "ready" {
		cmd.Env = append(stripEnvKey(cmd.Env, "BASHY_SRC_COMMIT"), "BASHY_SRC_COMMIT="+srcPinReleaseCommit())
	}
	if folder == "examples" && entry == "self-heal" && (len(args) == 0 || args[0] == "check" || args[0] == "--json") {
		cmd.Env = append(stripEnvKey(cmd.Env, stewardCheckEnv), stewardCheckEnv+"=1")
	}
	if stageParent != "" {
		cmd.Env = append(cmd.Env, "BASHY_STAGE_TRACEPARENT="+stageParent)
	}

	if err := cmd.Run(); err != nil {
		if build != nil && !build.live {
			return reportAdapterBuildFailure(os.Stderr, invokedAs, folder, entry, buildDir, build.buf.String(), childErrorStatus(err))
		}
		if exitErr, ok := err.(*exec.ExitError); ok {
			return childExitStatus(exitErr)
		}
		fmt.Fprintf(os.Stderr, "bashy %s: %v\n", invokedAs, err)
		return 126
	}
	// An override may finish without launching a cached binary.
	if build != nil && !build.live {
		_, _ = build.buf.WriteTo(os.Stderr)
	}
	return 0
}

const adapterBuildTokenEnv = "BASHY_ADAPTER_BUILD_TOKEN"

func adapterExecMarker(token string) []byte {
	return []byte("\x00bashy-adapter-exec:" + token + "\x00")
}

func adapterExecBoundary(token string) func(interp.ExecHandlerFunc) interp.ExecHandlerFunc {
	return func(next interp.ExecHandlerFunc) interp.ExecHandlerFunc {
		return func(ctx context.Context, args []string) error {
			if interp.HandlerCtx(ctx).ExecReplace {
				// Use the dispatch pipe even if the wrapper redirected payload stderr.
				if _, err := os.Stderr.Write(adapterExecMarker(token)); err != nil {
					return err
				}
			}
			return next(ctx, args)
		}
	}
}

// os/exec copies one stderr pipe into this writer and joins it before Run returns.
type adapterBuildStderr struct {
	marker []byte
	out    io.Writer
	buf    bytes.Buffer
	live   bool
}

func (w *adapterBuildStderr) Write(p []byte) (int, error) {
	if w.live {
		return w.out.Write(p)
	}
	start := max(0, w.buf.Len()-len(w.marker)+1)
	w.buf.Write(p)
	if i := bytes.Index(w.buf.Bytes()[start:], w.marker); i >= 0 {
		w.live = true
		_, err := w.out.Write(w.buf.Bytes()[start+i+len(w.marker):])
		w.buf = bytes.Buffer{}
		return len(p), err
	}
	return len(p), nil
}

func childErrorStatus(err error) int {
	if exitErr, ok := err.(*exec.ExitError); ok {
		return childExitStatus(exitErr)
	}
	return 126
}

func reportAdapterBuildFailure(w io.Writer, invokedAs, folder, entry, buildDir, stderr string, status int) int {
	if !adapterHasGoModule(buildDir) {
		fmt.Fprintf(w, "bashy %s: adapter %s/%s cannot be built: no cached binary or Go source beside the embedded wrapper; the source pin and build-tree candidates were unavailable. Run bashy src fetch bashy, then bashy %s again.\n", invokedAs, folder, entry, invokedAs)
		fmt.Fprintf(w, "underlying error: %s\n", strings.TrimSpace(stderr))
		return 127
	}
	fmt.Fprintf(w, "bashy %s: adapter %s/%s build in %s failed: %s", invokedAs, folder, entry, buildDir, stderr)
	if !strings.HasSuffix(stderr, "\n") {
		fmt.Fprintln(w)
	}
	if adapterStderrNamesMissingGoToolchain(stderr) {
		fmt.Fprintf(w, "Go toolchain unavailable; run bashy go version with network access to provision it, then bashy %s again.\n", invokedAs)
	}
	return status
}

// adapterStderrNamesMissingGoToolchain reports whether a failed adapter
// build's output names a missing Go toolchain, however the stack phrased
// it: the provisioner's own gotoolchain errors, a sealed host's toolchain
// that is not in its local store, or a shell that could not find go at all.
func adapterStderrNamesMissingGoToolchain(stderr string) bool {
	lower := strings.ToLower(stderr)
	if strings.Contains(lower, "toolchain") || strings.Contains(lower, "gotoolchain:") {
		return true
	}
	for _, phrase := range []string{
		"go: command not found",
		"go: no such file or directory",
		"cannot find go:",
		"go toolchain not found",
		"exec: \"go\": executable file not found",
	} {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

func adapterHasGoModule(buildDir string) bool {
	return isRegularFile(filepath.Join(buildDir, "go.mod")) || isRegularFile(filepath.Join(filepath.Dir(buildDir), "go.mod"))
}

func adapterCachedBinary(env []string, folder, entry string) string {
	get := func(key string) string {
		for i := len(env) - 1; i >= 0; i-- {
			if v, ok := strings.CutPrefix(env[i], key+"="); ok {
				return v
			}
		}
		return ""
	}
	root := get(adapterCacheEnvKey)
	if root == "" {
		root = get("XDG_CACHE_HOME")
		if root == "" {
			root = filepath.Join(get("HOME"), ".cache")
		}
		root = filepath.Join(root, "bashy", "adapters")
	}
	name := entry
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(root, folder, name)
}

func isExecutableFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular() && (runtime.GOOS == "windows" || fi.Mode()&0o111 != 0)
}

func uniqueStrings(a, b string) []string {
	if a == "" {
		return []string{b}
	}
	if b == "" || a == b {
		return []string{a}
	}
	return []string{a, b}
}

func appendAdapterEnv(base []string, invokedAs string, markAdapterExec bool) []string {
	self := bashySelfPath()
	out := make([]string, 0, len(base)+3)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case adapterBuildTokenEnv, adapterExecEnv, adapterInprocEnv, adapterSelfEnv, invokedAsEnv, "BASHY_SELF":
			continue
		}
		out = append(out, kv)
	}
	if markAdapterExec {
		out = append(out, adapterExecEnv+"=1")
		if self != "" {
			out = append(out, "BASHY_SELF="+self)
		}
	}
	if export := hostAdapterCacheExport(out); export != "" {
		out = append(stripEnvKey(out, adapterCacheEnvKey), export)
	}
	out = append(out, invokedAsEnv+"="+invokedAs)
	return withTodayStewardDir(out, invokedAs)
}

// The standard-library Today runner cannot resolve the machine/account
// scope itself. Give it the same directory as the board, without opening
// a store or running a steward command.
func withTodayStewardDir(env []string, name string) []string {
	if name == "today" {
		for _, kv := range env {
			if strings.HasPrefix(kv, "BASHY_STEWARD_DIR=") {
				return env
			}
		}
		if dir, err := stewardStateDir(); err == nil {
			return append(env, "BASHY_STEWARD_DIR="+dir)
		}
	}
	return env
}

func stripEnvKey(env []string, key string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, prefix) {
			out = append(out, kv)
		}
	}
	return out
}

// adapterCandidateRoots is candidateBashyRoots; tests replace it to exercise
// embedded fallback resolution without compile-time runtime.Caller or on-disk
// source checkout discovery.
var adapterCandidateRoots = candidateBashyRoots

// adapterSourceFetch materializes the release-pinned Bashy source tree for a
// Go-backed adapter when a binary-only install has no source beside it. Tests
// replace it so embedded-fallback coverage never reaches the network.
var adapterSourceFetch = func(home string) error {
	if strings.TrimSpace(home) == "" {
		home = src.Home()
	}
	if artifact.IsSealed("") {
		dest, err := src.CheckoutDestination(home, "bashy")
		if err != nil {
			return err
		}
		seed := filepath.Join(src.SeedDir(home), "bashy")
		seedGit := filepath.Join(src.SeedDir(home), "bashy.git")
		if !isDirPath(dest) && !isDirPath(seed) && !isDirPath(seedGit) {
			return fmt.Errorf("%w: bashy release source is not cached locally at %s", artifact.ErrSealedNetworkDenied, dest)
		}
	}
	_, err := src.Fetch(home, "bashy")
	if err != nil && artifact.IsSealed("") && !strings.Contains(err.Error(), artifact.ErrSealedNetworkDenied.Error()) {
		return fmt.Errorf("%w: %v", artifact.ErrSealedNetworkDenied, err)
	}
	return err
}

func isDirPath(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

const embeddedOutpostHelper = "bundled/desk/kit/outpost.bsh"

// resolveAdapterScript locates <folder>/<entry>/<base>.bsh across explicit
// overrides, the managed release checkout, the executable tree,
// the working directory, GOWORK, compile-time source location (tests), and
// finally the embedded adapter scripts materialized into a content-addressed
// cache file.
func resolveAdapterScript(folder, entry string) string {
	folder = strings.Trim(filepath.ToSlash(folder), "/")
	entry = strings.Trim(filepath.ToSlash(entry), "/")
	if folder == "" || entry == "" || strings.Contains(folder, "..") || strings.Contains(entry, "..") {
		return ""
	}
	base := path.Base(entry)
	if base == "" || base == "." || base == ".." {
		return ""
	}
	relSlash := path.Join(folder, entry, base+".bsh")
	if folder == "examples" && entry == "defaults" {
		relSlash = defaultsScriptRel
	}
	relSlash = layout.ResolveBundledPath(relSlash)
	rel := filepath.FromSlash(relSlash)

	if override := strings.TrimSpace(os.Getenv(adaptersRootEnv)); override != "" {
		p := filepath.Join(override, rel)
		if isRegularFile(p) {
			return adapterScriptPath(p)
		}
		// Legacy BASHY_ADAPTERS_ROOT layouts may still hold the 14 adapters
		// under optional/<entry>/<base>.bsh instead of yoke/<entry>/<base>.bsh.
		if rest, ok := strings.CutPrefix(relSlash, "yoke/"); ok {
			name, _, _ := strings.Cut(rest, "/")
			if layout.MovedOptionalToYoke[name] {
				legacy := filepath.Join(override, filepath.FromSlash("optional/"+rest))
				if isRegularFile(legacy) {
					return adapterScriptPath(legacy)
				}
			}
		}
		return ""
	}
	// The defaults front door must execute the bundle shipped in this binary.
	// Developer checkout candidates can be stale or absent on release hosts.
	if relSlash == defaultsScriptRel {
		return materializeEmbeddedAdapter(relSlash)
	}

	if !certProfile() {
		if home := strings.TrimSpace(src.Home()); home != "" {
			// A checkout left at the previous release by an upgrade is moved
			// to this one before it is read; a refusal is printed there.
			_ = refreshSrcPinForAdapters(home)
			if p := installedAdapterScript(home, rel); p != "" {
				return p
			}
		}
	}

	for _, root := range adapterCandidateRoots() {
		if p := filepath.Join(root, rel); isRegularFile(p) {
			return adapterScriptPath(p)
		}
	}

	// Standalone Go adapters compile the package beside their wrapper.
	// Unlike Go-fence scripts with embedded module metadata, a binary-only
	// install must first materialize the release-pinned source tree. This uses
	// yoke's pure-Go fetcher and therefore does not depend on a host git or Go
	// installation; the wrapper's run_go path provisions Go afterward.
	if !certProfile() && (embeddedAdapterBuildsGo(relSlash) || strings.HasPrefix(relSlash, "examples/")) {
		home := strings.TrimSpace(src.Home())
		if home != "" {
			if err := adapterSourceFetch(home); err == nil {
				if p := installedAdapterScript(home, rel); p != "" {
					return p
				}
			} else if strings.HasPrefix(relSlash, "examples/") {
				if isOfflineFetchError(err) {
					fmt.Fprintf(os.Stderr, "bashy: %s is in dhnt/examples and not available offline: %v\n  fix: run 'bashy src fetch bashy' while online, then retry\n", relSlash, err)
				} else {
					fmt.Fprintf(os.Stderr, "bashy: %s is in dhnt/examples and could not be fetched: %v\n  fix: run 'bashy src fetch bashy' and retry\n", relSlash, err)
				}
			} else if refreshSrcPinForAdapters(home) == nil &&
				(hasAdapterSource(home) || strings.TrimSpace(os.Getenv("BASHY_ADAPTER_DEBUG")) != "") {
				// A checkout that is present and still refused is the cause
				// of the wrapper's later "go.mod file not found": say so. (A
				// refresh refusal was already printed; a plain download
				// failure with no checkout stays under the debug switch, as
				// a cached adapter binary runs without the source.)
				fmt.Fprintf(os.Stderr, "bashy: cannot use this release's source for %s: %v\n", relSlash, err)
			}
		}
	}

	return materializeEmbeddedAdapter(relSlash)
}

func isOfflineFetchError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, tok := range []string{
		"offline",
		"no such host",
		"connection refused",
		"network is unreachable",
		"temporary failure in name resolution",
		"i/o timeout",
		"dial tcp",
	} {
		if strings.Contains(msg, tok) {
			return true
		}
	}
	return false
}

func installedAdapterScript(home, rel string) string {
	dir, err := src.ResolveCheckout(home, "bashy")
	if err == nil {
		if p := filepath.Join(dir, rel); isRegularFile(p) {
			return adapterScriptPath(p)
		}
	}
	return ""
}

func hasAdapterSource(home string) bool {
	_, err := src.ResolveCheckout(home, "bashy")
	return err == nil
}

// embeddedAdapterBuildsGo reports whether the embedded wrapper for
// relSlash compiles Go beside itself; tests replace it (as they do
// adapterCandidateRoots and adapterSourceFetch) because no shipped
// yoke/sprint wrapper exercises that branch any more.
var embeddedAdapterBuildsGo = func(relSlash string) bool {
	relSlash = layout.ResolveBundledPath(relSlash)
	data, err := fs.ReadFile(adapterembed.FS, relSlash)
	return err == nil &&
		bytes.Contains(data, []byte(`gomod="$here/go.mod"`)) &&
		!bytes.Contains(data, []byte("# bashy-inproc-fallback"))
}

func adapterScriptPath(p string) string {
	return adapterScriptPathForOS(p, runtime.GOOS)
}

func adapterScriptPathForOS(p, goos string) string {
	if goos == "windows" {
		return strings.ReplaceAll(p, `\`, "/")
	}
	return p
}

func materializeEmbeddedAdapter(relSlash string) string {
	relSlash = layout.ResolveBundledPath(relSlash)
	if relSlash == defaultsScriptRel {
		p, err := materializeEmbeddedDefaults()
		if err != nil {
			fmt.Fprintf(os.Stderr, "bashy-defaults: %v\n", err)
		}
		return p
	}
	data, err := fs.ReadFile(adapterembed.FS, relSlash)
	if err != nil {
		return ""
	}
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))

	var companion []byte
	if (strings.HasPrefix(relSlash, "bundled/") || strings.HasPrefix(relSlash, "examples/")) && relSlash != embeddedOutpostHelper && bytes.Contains(data, []byte("outpost.bsh")) {
		if raw, err := fs.ReadFile(adapterembed.FS, embeddedOutpostHelper); err == nil {
			companion = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
		}
	}

	h := sha256.New()
	h.Write(data)
	if len(companion) > 0 {
		h.Write([]byte{0})
		h.Write(companion)
	}
	type adapterFile struct {
		name string
		data []byte
		perm os.FileMode
	}
	var companionFiles []adapterFile
	for _, file := range layout.Companions(relSlash, data) {
		raw, err := fs.ReadFile(adapterembed.FS, path.Join(path.Dir(relSlash), file.Embedded))
		if err != nil {
			if file.Optional && errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return ""
		}
		perm := os.FileMode(0o644)
		if file.Executable {
			perm = 0o755
		}
		companionFiles = append(companionFiles, adapterFile{file.Runtime, raw, perm})
		fmt.Fprintf(h, "\x00%s\x00%d\x00", file.Runtime, len(raw))
		h.Write(raw)
	}
	sum := h.Sum(nil)
	digest := hex.EncodeToString(sum[:16])

	relSlash = layout.ResolveBundledPath(relSlash)
	rel := filepath.FromSlash(relSlash)
	companionRel := filepath.FromSlash(embeddedOutpostHelper)
cache:
	for _, cacheRoot := range embeddedAdapterCacheRoots() {
		baseDir := filepath.Join(cacheRoot, digest)
		for _, file := range companionFiles {
			target := filepath.Join(baseDir, filepath.Dir(rel), filepath.FromSlash(file.name))
			if _, err := writeEmbeddedCacheFile(target, file.data, file.perm); err != nil {
				continue cache
			}
		}
		if len(companion) > 0 {
			if _, err := writeEmbeddedCacheFile(filepath.Join(baseDir, companionRel), companion, 0o644); err != nil {
				continue
			}
			if strings.HasPrefix(relSlash, "examples/") {
				legacyCompanion := filepath.Join(baseDir, filepath.FromSlash("examples/desk/kit/outpost.bsh"))
				if _, err := writeEmbeddedCacheFile(legacyCompanion, companion, 0o644); err != nil {
					continue
				}
			}
		}
		if target, err := writeEmbeddedCacheFile(filepath.Join(baseDir, rel), data, 0o755); err == nil {
			return adapterScriptPath(target)
		}
	}
	return ""
}

func writeEmbeddedCacheFile(target string, data []byte, perm os.FileMode) (string, error) {
	if existing, err := os.ReadFile(target); err == nil && bytes.Equal(existing, data) {
		_ = os.Chmod(target, perm)
		return target, nil
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(target)+".tmp.*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return "", err
	}
	_ = tmp.Chmod(perm)
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return "", err
	}
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
		if existing, readErr := os.ReadFile(target); readErr == nil && bytes.Equal(existing, data) {
			return target, nil
		}
		return "", err
	}
	return target, nil
}

func embeddedAdapterCacheRoots() []string {
	var roots []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		for _, r := range roots {
			if r == p {
				return
			}
		}
		roots = append(roots, p)
	}
	if c := strings.TrimSpace(os.Getenv("BASHY_ADAPTER_CACHE")); c != "" {
		add(filepath.Join(c, ".embedded"))
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME")); xdg != "" {
		add(filepath.Join(xdg, "bashy", "embedded-adapters"))
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		add(filepath.Join(home, ".cache", "bashy", "embedded-adapters"))
	}
	add(filepath.Join(os.TempDir(), "bashy-embedded-adapters"))
	return roots
}

func candidateBashyRoots() []string {
	var seeds []string
	if exe, err := os.Executable(); err == nil && exe != "" {
		seeds = append(seeds, filepath.Dir(exe))
		if realExe, err := filepath.EvalSymlinks(exe); err == nil && realExe != "" && realExe != exe {
			seeds = append(seeds, filepath.Dir(realExe))
		}
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		seeds = append(seeds, wd, filepath.Join(wd, "bashy"))
	}
	if pwd := strings.TrimSpace(os.Getenv("PWD")); pwd != "" {
		seeds = append(seeds, pwd, filepath.Join(pwd, "bashy"))
	}
	if gowork := strings.TrimSpace(os.Getenv("GOWORK")); gowork != "" && gowork != "off" {
		seeds = append(seeds, filepath.Join(filepath.Dir(gowork), "bashy"))
	}
	if _, callerFile, _, ok := runtime.Caller(0); ok && filepath.IsAbs(callerFile) {
		seeds = append(seeds, filepath.Dir(callerFile))
	}

	seen := map[string]bool{}
	var roots []string
	for _, s := range seeds {
		if root, ok := findBashySourceRoot(s); ok && !seen[root] {
			seen[root] = true
			roots = append(roots, root)
		}
	}
	return roots
}

func isRegularFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}

func clearAdapterTrampolineEnv() {
	for _, k := range []string{adapterInprocEnv, adapterExecEnv, adapterSelfEnv, invokedAsEnv, "BASHY_SELF"} {
		_ = os.Unsetenv(k)
	}
}

func shouldRunOfflineOrInproc(args []string) bool {
	if os.Getenv(adapterInprocEnv) == "1" || os.Getenv("BASHY_OFFLINE") == "1" || artifact.IsSealed("") {
		return true
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if val, ok := strings.CutPrefix(a, "--artifact-root="); ok && strings.TrimSpace(val) != "" {
			if artifact.IsSealed(strings.TrimSpace(val)) {
				return true
			}
		} else if a == "--artifact-root" && i+1 < len(args) {
			if artifact.IsSealed(strings.TrimSpace(args[i+1])) {
				return true
			}
		}
	}
	return false
}
