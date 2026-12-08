package agentos

// Sprint: #290; Story: #933; Story-ID: 6a0507862385
//
// bashy genie — the job front door to genie, the local-model SWE agent (ycode's
// examples/genie). Rod-thin: this file finds or builds the genie bundle
// and hands jobs to it. Human terminal and web use enter through bashy ycode.
// Everything else — the host-aware model pick, the
// run's own model server on a free port, the one-time model pull, the ycode
// run — is the bundle's own `solve` recipe (dag.md), editable like any fish.
//
//	bashy genie [-m MODEL] [MESSAGE...]   one turn; bare terminal use hands off to ycode
//	bashy genie web | resume | session ...
//	bashy genie solve TASK...  bench-style: solve TASK in the current git repository
//	bashy genie build [--from DIR]
//	bashy genie doctor [--json]
//	bashy genie pull           (no released bundle yet: says how to build)

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/qiangli/yoke/pkg/broker/door"
)

const genieUsage = `usage: bashy genie [-m MODEL] [--effort LEVEL] [--yolo] [--pull] "MESSAGE"   one turn in this directory; the answer on stdout
       bashy genie --contained [-m BINDING|BAND] [--dir DIR] "TASK"   scoped model door and file sandbox
       ... | bashy genie [-m MODEL]       the same, the message read from stdin
       bashy genie [-m MODEL]             hand off terminal use to bashy ycode
       bashy genie web [-m MODEL]         hand off the browser chat page to bashy ycode web
       bashy genie resume                 continue the latest session interactively
       bashy genie session [list|show|export|search|rename|fork] ...
       bashy genie solve [-m MODEL] "TASK"  bench-style run: clean git tree, patch + run record
       bashy genie smoke [-m MODEL]       host smoke: a question and a fixture solve, one JSON line per step
       bashy genie build [--from DIR]     package genie from a checkout (ycode/examples/genie), else from the builtin source
       bashy genie doctor [--json]        bundle, bashy, ycode, host facts and the model pick

--yolo runs the authored YOLO profile (agent-yolo.yaml: net in the effects ceiling, no
approval prompts) and is the default for unattended sessions — a weave worker or
BASHY_UNATTENDED_AGENT=1; --yolo=false opts out. An attended session keeps the default
profile.
-h/--help on any entry prints this and touches nothing.
The model is picked for this host unless -m (or GENIE_MODEL_ID) names one.
A picked model the host does not have is downloaded only when the disk has room
for it (its weights plus 5 GB), and, in a session with no terminal on stdin,
only with --pull; without it the turn stops and says so — name a model already
on the host with -m (bashy ollama list) or run again with --pull.
-m may name an API model from the model registry (bashy model add NAME
--set kind=api,base_url=URL,model=ID,api_key_ref=SECRET): genie then runs on
that provider's OpenAI-compatible endpoint and starts no local model server —
the way to run genie on a host too small for a local model.
Environment: GENIE_BAR (bundle path), GENIE_SOURCE (source directory),
GENIE_MODEL_ID (model override), GENIE_EFFORT (reasoning effort sent with every
model request: none|minimal|low|medium|high|xhigh; --effort LEVEL sets it, and a
fleet agent binding's declared effort arrives the same way), YCODE_BIN (another ycode; default: the
built-in bashy ycode); the bundle's dag.md documents the rest.
`

func dispatchGenie(args []string) int {
	return dispatchGenieWithHandoff(args, true)
}

func dispatchGenieWithHandoff(args []string, handoff bool) int {
	// Help first, before any flag can be misread as a message and before the
	// bundle, the door or a model download: E1 F8 was `prompt --help` running
	// a turn.
	if handoff && len(args) > 0 {
		switch args[0] {
		case "--contained":
			return dispatchContainedGenie(args[1:])
		case "--session-launcher":
			return launchContainedGenie(args[1:])
		}
	}
	if genieHelpRequested(args) {
		fmt.Fprint(os.Stdout, genieUsage)
		return 0
	}
	if handoff {
		os.Unsetenv("GENIE_YCODE_SESSION")
	}
	args, yolo, yoloSet, err := genieYoloFlag(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bashy genie:", err)
		return 2
	}
	args, pull, _, err := boolFlagScan(args, "--pull", genieCommandWord)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bashy genie:", err)
		return 2
	}
	if !yoloSet && unattendedAgentContext() {
		yolo = true
	}
	if yolo {
		// The recipe reads the profile from the environment; restore it so an
		// in-process caller never inherits this call's choice.
		previous, had := os.LookupEnv("GENIE_HARNESS_CONFIG")
		defer func() {
			if had {
				os.Setenv("GENIE_HARNESS_CONFIG", previous)
			} else {
				os.Unsetenv("GENIE_HARNESS_CONFIG")
			}
		}()
		os.Setenv("GENIE_HARNESS_CONFIG", "agent-yolo.yaml")
	}
	args, err = genieApplyEffort(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bashy genie:", err)
		return 2
	}
	prefixLiteral := len(args) > 0 && args[0] == "--" ||
		len(args) > 2 && (args[0] == "-m" || args[0] == "--model") && args[2] == "--" ||
		len(args) > 1 && strings.HasPrefix(args[0], "--model=") && args[1] == "--"
	literalMessage := false
	for _, arg := range args {
		if arg == "--" {
			literalMessage = true
			break
		}
	}
	model, args, err := genieModelFlag(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bashy genie:", err)
		return 2
	}
	target, mode := "chat", ""
	if len(args) > 0 && !prefixLiteral {
		switch args[0] {
		case "-h", "--help", "help":
			fmt.Fprint(os.Stdout, genieUsage)
			return 0
		case "build":
			return genieBuild(args[1:], os.Stderr)
		case "doctor":
			return genieDoctor(args[1:], os.Stdout, os.Stderr)
		case "pull":
			fmt.Fprintln(os.Stderr, "bashy genie pull: genie is builtin — `bashy genie` builds its bundle from the source in this bashy on first use; there is nothing to fetch")
			return 2
		case "solve":
			target, args = "solve", args[1:]
		case "smoke":
			target, args = "smoke", args[1:]
		case "web", "resume", "session", "repl", "prompt", "acp":
			mode, args = args[0], args[1:]
		}
	}
	if literalMessage && len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if literalMessage {
		// The first parse already removed --; a second parse would mistake
		// literal message text such as -filter for an option.
	} else if args, err = genieApplyEffort(args); err != nil {
		fmt.Fprintln(os.Stderr, "bashy genie:", err)
		return 2
	} else if again, rest, err := genieModelFlag(args); err != nil {
		fmt.Fprintln(os.Stderr, "bashy genie:", err)
		return 2
	} else if again != "" {
		model, args = again, rest // -m after the subcommand
	}
	if (mode == "web" || mode == "acp" || mode == "repl") && len(args) > 0 {
		fmt.Fprintf(os.Stderr, "bashy genie %s takes no message\n", mode)
		return 2
	}
	if mode == "web" && handoff {
		fmt.Fprintln(os.Stderr, "bashy genie web: use `bashy ycode web`")
		return runSelf(append(yoloArgs(yolo, "ycode"), append(modelArgs(model), "web")...), os.Stdin, os.Stdout, os.Stderr)
	}
	if handoff && target == "chat" && mode == "" && len(args) == 0 && isTerminal(os.Stdin) {
		fmt.Fprintln(os.Stderr, "bashy genie: opening `bashy ycode`")
		return runSelf(append(yoloArgs(yolo, "ycode"), modelArgs(model)...), os.Stdin, os.Stdout, os.Stderr)
	}
	if msg := genieLocalModelRefusal("bashy genie", model); msg != "" {
		fmt.Fprint(os.Stderr, msg)
		return 2
	}
	bundle, err := genieBundle()
	if err != nil {
		fmt.Fprintln(os.Stderr, "bashy genie:", err)
		return 2
	}
	if model != "" {
		external, ok, err := resolveGenieExternal(model)
		if err != nil {
			fmt.Fprintln(os.Stderr, "bashy genie:", err)
			return 2
		}
		if ok {
			if err := external.prepare(context.Background()); err != nil {
				fmt.Fprintln(os.Stderr, "bashy genie:", err)
				return 2
			}
			external.apply()
		} else {
			os.Setenv("GENIE_MODEL_ID", model)
		}
	}
	// Every invocation owns its mode. An ambient GENIE_MODE from another
	// session must never turn an explicit terminal choice into web hosting.
	if mode == "" {
		mode = "chat"
	}
	os.Setenv("GENIE_MODE", mode)
	// GENIE_MODEL_ID is set by now for every explicit choice (-m local tag,
	// -m registered API model, the environment); anything else is the
	// recipe's auto-pick.
	genieExportPullPolicy(strings.TrimSpace(os.Getenv("GENIE_MODEL_ID")) != "", pull)
	genieApplyApproval()
	return runSelf(append([]string{"run", "--target", target, bundle}, args...), os.Stdin, os.Stdout, os.Stderr)
}

// yoloArgs is lead plus --yolo when the authored YOLO profile is selected, for
// handing a genie invocation's choice on to bashy ycode.
func yoloArgs(yolo bool, lead ...string) []string {
	if yolo {
		return append(lead, "--yolo")
	}
	return lead
}

func modelArgs(model string) []string {
	if model == "" {
		return nil
	}
	return []string{"-m", model}
}

// dispatchYcode selects the builtin genie for a bare invocation. An explicit
// YAML path (flag, environment, or local agent.yaml) always keeps ycode's
// authored configuration. Every execution entry uses genie's recipe, which
// prepares the caller workspace and model endpoint before reentering ycode
// with a generated config.
func dispatchYcode(args []string) int {
	args, yolo, yoloSet, err := yoloFlagScan(args, ycodeCommandWord)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bashy ycode:", err)
		return 2
	}
	args, pull, _, err := boolFlagScan(args, "--pull", ycodeCommandWord)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bashy ycode:", err)
		return 2
	}
	if YcodeMain == nil {
		fmt.Fprintln(os.Stderr, "bashy ycode: not in this build")
		return 2
	}
	if ycodeHelpRequested(args) {
		// ycode's own help for the entry asked about, straight from its
		// compiled document: no genie recipe, no builtin config written
		// under the home, no model (E1 F8). bashy's flags come off first;
		// ycode knows --session.
		fmt.Fprint(os.Stdout, ycodeHelpPreamble())
		fmt.Fprintln(os.Stdout)
		return YcodeMain(ycodeStripBashyFlags(args))
	}
	args, err = genieApplyEffort(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bashy ycode:", err)
		return 2
	}
	// The bare open is the interactive TUI: without a terminal it exits at
	// once, so refuse with the shortcut's guidance here — before config
	// discovery, the bundle build, or the steer delegation below — instead
	// of depending on which of those this layout can reach. A message, an
	// entry word, --session, --pull, or any other flag stays on the raw
	// path, so piped-prompt use keeps working; the steered session's own
	// child must stay raw and never refuse.
	if !pull && os.Getenv(ycodeSteerChildEnv) == "" {
		if _, bare := ycodeBareOpenArgs(args); bare {
			if terr := checkToolShortcutTTY("ycode", os.Stdin); terr != nil {
				fmt.Fprintln(os.Stderr, terr)
				return 1
			}
		}
	}
	if YcodeHasExplicitConfig == nil {
		fmt.Fprintln(os.Stderr, "bashy ycode: config discovery is not wired in this build")
		return 2
	}
	explicit := YcodeHasExplicitConfig(args)
	if !yoloSet && !explicit && unattendedAgentContext() {
		yolo = true
	}
	// A steered session's child takes its yolo default from the delegation:
	// the fixed steer template (`bashy ycode -m {model}`) has no argv slot
	// for --yolo, and ycode reads yolo as the harness profile below, so an
	// env channel is the only way the shortcut's yolo default reaches the
	// TUI. BASHY_YCODE_STEER_YOLO=0 is the explicit opt-out; anything else
	// (including unset) keeps the default on.
	if os.Getenv(ycodeSteerChildEnv) != "" && !explicit && !yoloSet {
		yolo = os.Getenv(ycodeSteerYoloEnv) != "0"
	}
	if yolo && explicit {
		fmt.Fprintln(os.Stderr, "bashy ycode: --yolo cannot be combined with --file, YCODE_CONFIG, or a local agent.yaml; select your custom YOLO file with --file")
		return 2
	}
	// The interactive open joins as a steerable chat session named ycode
	// (Sprint 676): the same `bashy <tool>` machinery as every other tool —
	// session id ycode, yolo default, capped inbox, non-TTY refusal — instead
	// of the raw engine, which no `bashy chat steer` could reach. Anything the
	// steer template cannot carry (a message, an entry word, --session,
	// --pull, an explicit config) stays on the raw path below.
	if !explicit && !pull && os.Getenv(ycodeSteerChildEnv) == "" {
		if _, ok := lookupSteerTool("ycode"); ok {
			if model, bare := ycodeBareOpenArgs(args); bare {
				if msg := genieLocalModelRefusal("bashy ycode", model); msg != "" {
					fmt.Fprint(os.Stderr, msg)
					return 2
				}
				return dispatchYcodeSteerable(model, yolo, yoloSet)
			}
		}
	}
	if !explicit {
		previous, hadPrevious := os.LookupEnv("GENIE_HARNESS_CONFIG")
		defer func() {
			if hadPrevious {
				os.Setenv("GENIE_HARNESS_CONFIG", previous)
			} else {
				os.Unsetenv("GENIE_HARNESS_CONFIG")
			}
		}()
		profile := "agent.yaml"
		if yolo {
			profile = "agent-yolo.yaml"
		}
		if err := os.Setenv("GENIE_HARNESS_CONFIG", profile); err != nil {
			fmt.Fprintln(os.Stderr, "bashy ycode:", err)
			return 2
		}
		entryArgs, sessionID := ycodeSessionPrefix(args)
		if recipeArgs, selected, err := ycodeGenieRecipeArgs(entryArgs); selected {
			if err != nil {
				fmt.Fprintln(os.Stderr, "bashy ycode:", err)
				return 2
			}
			os.Setenv("GENIE_YCODE_SESSION", sessionID)
			if pull {
				recipeArgs = append([]string{"--pull"}, recipeArgs...)
			}
			return dispatchGenieWithHandoff(recipeArgs, false)
		}
		config, err := builtinGenieConfig()
		if err != nil {
			fmt.Fprintln(os.Stderr, "bashy ycode:", err)
			return 2
		}
		config = filepath.Join(filepath.Dir(config), profile)
		if err := os.Setenv("YCODE_CONFIG", config); err != nil {
			fmt.Fprintln(os.Stderr, "bashy ycode:", err)
			return 2
		}
	}
	return YcodeMain(args)
}

// genieLocalModelRefusal explains, up front, why a genie run cannot start on
// this binary: the lean build has no embedded ollama engine, so the recipe's
// local model (its host auto-pick, or a local tag) can never be served — it
// used to start a model pull and then fail inside the recipe with only the
// engine's message. A hosted model (an API model or a door grant, or
// GENIE_EXTERNAL_MODEL) needs no engine and is never refused. Empty means go.
func genieLocalModelRefusal(verb, model string) string {
	if genieOllamaBuild() != "lean" || strings.TrimSpace(os.Getenv("GENIE_EXTERNAL_MODEL")) != "" {
		return ""
	}
	if model == "" {
		model = strings.TrimSpace(os.Getenv("GENIE_MODEL_ID"))
	}
	what := "a local model (none was chosen, so genie would pick one for this host)"
	if model != "" {
		if _, hosted, _ := resolveGenieExternal(model); hosted {
			return "" // a resolution error is reported by the run itself
		}
		what = "the local model " + model
	}
	// One build (owner, 2026-12-07): the message names the route that works
	// on it and no other kind of build.
	return fmt.Sprintf("%s: bashy has no local model engine, so it cannot run %s.\n"+
		"  use a hosted model: %s -m MODEL   (API models: bashy model list; a door grant also works)\n", verb, what, verb)
}

// genieOllamaBuild is probeOllamaEngine's build kind, a variable for tests.
var genieOllamaBuild = func() string { return probeOllamaEngine().Build }

// ycodeSteerChildEnv marks the `bashy ycode` child a steerable chat session
// already owns: it runs the raw engine instead of delegating back into the
// chat path. Without it the launch would recurse — the outer open delegates
// to chat, chat spawns `bashy ycode -m {model}`, and the inner open would
// delegate again. The marker is set only around the delegated call, so only
// the session's own child sees it.
const ycodeSteerChildEnv = "BASHY_YCODE_STEER_CHILD"

// ycodeSteerYoloEnv carries the delegation's yolo decision to the steered
// child (see dispatchYcodeSteerable): "0" keeps the vendor's approval
// prompts, anything else keeps permission bypass on.
const ycodeSteerYoloEnv = "BASHY_YCODE_STEER_YOLO"

// ycodeHelpPreamble is bashy's own header over ycode's compiled help: what
// bare `bashy ycode` opens (a steerable session, id ycode) and the exact
// steer/attach commands that reach it.
func ycodeHelpPreamble() string {
	return "bashy ycode [-m MODEL] [--effort LEVEL] [--yolo] [--pull] [--session ID] [COMMAND ...]  the builtin genie on a model picked for this host (bashy genie --help); ycode's own help follows.\n" +
		"A bare `bashy ycode` opens the TUI as a steerable session (id ycode) under the `bashy <tool>` conventions (yolo on, capped inbox); steer it: bashy chat steer ycode \"...\"   (watch: bashy chat attach ycode)\n"
}

// ycodeBareOpenArgs reports whether args open the bare interactive TUI: no
// entry word, no message, no --session and no other flag — only -m/--model
// with its value, the one launch knob the steerable chat template
// (`bashy ycode -m {model}`) can carry. --yolo/--pull/--effort were already
// scanned off upstream. Anything else stays on the raw YcodeMain path, as
// does a -m missing its value (the raw path owns that error).
func ycodeBareOpenArgs(args []string) (string, bool) {
	model := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-m" || a == "--model":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" || strings.HasPrefix(args[i+1], "-") {
				return "", false
			}
			model = args[i+1]
			i++
		case strings.HasPrefix(a, "--model="):
			if strings.TrimSpace(strings.TrimPrefix(a, "--model=")) == "" {
				return "", false
			}
			model = strings.TrimPrefix(a, "--model=")
		default:
			return "", false
		}
	}
	return model, true
}

// dispatchYcodeSteerable opens the bare TUI through the `bashy <tool>`
// shortcut: the session id is ycode, so `bashy chat steer ycode "..."`
// reaches it from another terminal, with the capped host-inbox relay on.
func dispatchYcodeSteerable(model string, yolo, yoloSet bool) int {
	shortcutArgs := []string{}
	if strings.TrimSpace(model) != "" {
		shortcutArgs = append(shortcutArgs, "--model", model)
	}
	// The shortcut defaults yolo on (operator decision); an explicit
	// --yolo=false is the only opt-out. --yolo passes through explicitly so
	// the intent stays visible in process listings, like every other tool.
	// The same decision rides to the steered child on ycodeSteerYoloEnv: the
	// chat layer cannot carry it in argv (the fixed steer template has no
	// --yolo slot), and the child reads yolo as its harness profile.
	steerYolo := "1"
	if yoloSet && !yolo {
		shortcutArgs = append(shortcutArgs, "--no-yolo")
		steerYolo = "0"
	} else {
		shortcutArgs = append(shortcutArgs, "--yolo")
	}
	previous, had := os.LookupEnv(ycodeSteerChildEnv)
	previousYolo, hadYolo := os.LookupEnv(ycodeSteerYoloEnv)
	_ = os.Setenv(ycodeSteerChildEnv, "1")
	_ = os.Setenv(ycodeSteerYoloEnv, steerYolo)
	defer func() {
		if had {
			_ = os.Setenv(ycodeSteerChildEnv, previous)
		} else {
			_ = os.Unsetenv(ycodeSteerChildEnv)
		}
		if hadYolo {
			_ = os.Setenv(ycodeSteerYoloEnv, previousYolo)
		} else {
			_ = os.Unsetenv(ycodeSteerYoloEnv)
		}
	}()
	return dispatchToolShortcut("ycode", shortcutArgs, os.Stdin, os.Stdout, os.Stderr)
}

// ycodeCommandWord is a word that names a bashy ycode entry (ycode's own
// utilities and the execution entries), as opposed to prompt text.
func ycodeCommandWord(arg string) bool {
	return isYcodeUtility(arg) || arg == "web" || arg == "repl" || arg == "resume" || arg == "prompt" || arg == "acp" || arg == "session"
}

// genieCommandWord is a word that names a bashy genie subcommand.
func genieCommandWord(arg string) bool {
	switch arg {
	case "web", "repl", "resume", "prompt", "acp", "session", "solve", "smoke", "build", "doctor", "pull":
		return true
	}
	return false
}

// ycodeYoloFlag selects an authored profile; it never changes a compiled
// policy. Stop at a prompt operand or --, and preserve values of other flags.
func ycodeYoloFlag(args []string) ([]string, bool, error) {
	rest, yolo, _, err := yoloFlagScan(args, ycodeCommandWord)
	return rest, yolo, err
}

// genieYoloFlag is ycodeYoloFlag for bashy genie's subcommands; set reports
// whether --yolo[=bool] was given at all (an explicit =false opts out of the
// unattended default).
func genieYoloFlag(args []string) (rest []string, yolo, set bool, err error) {
	return yoloFlagScan(args, func(arg string) bool {
		switch arg {
		case "web", "repl", "resume", "prompt", "acp", "session", "solve", "smoke":
			return true
		}
		return false
	})
}

func yoloFlagScan(args []string, isCommand func(string) bool) ([]string, bool, bool, error) {
	return boolFlagScan(args, "--yolo", isCommand)
}

// boolFlagScan takes one boolean flag (NAME or NAME=bool) out of the option
// words of a ycode/genie invocation: anywhere before --, before the message
// text, and on either side of the one command word. set reports whether it
// was given at all; the values of other flags are preserved.
func boolFlagScan(args []string, name string, isCommand func(string) bool) ([]string, bool, bool, error) {
	var rest []string
	value, set, commandSeen := false, false, false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return append(rest, args[i:]...), value, set, nil
		}
		if arg == name || strings.HasPrefix(arg, name+"=") {
			enabled := true
			if strings.HasPrefix(arg, name+"=") {
				var err error
				enabled, err = strconv.ParseBool(strings.TrimPrefix(arg, name+"="))
				if err != nil {
					return nil, false, false, fmt.Errorf("%s requires a boolean value", name)
				}
			}
			value, set = enabled, true
			continue
		}
		if !strings.HasPrefix(arg, "-") {
			if commandSeen || !isCommand(arg) {
				return append(rest, args[i:]...), value, set, nil
			}
			commandSeen = true
		}
		rest = append(rest, arg)
		switch arg {
		case "-m", "--model", "--effort", "--session", "-f", "--file", "--config", "-c", "--command", "--query", "--output":
			if i+1 < len(args) {
				i++
				rest = append(rest, args[i])
			}
		}
	}
	return rest, value, set, nil
}

// genieValueFlag reports whether a bashy genie/ycode option word takes the
// next word as its value.
func genieValueFlag(arg string) bool {
	switch arg {
	case "-m", "--model", "--effort", "--session", "-f", "--file", "--config", "-c", "--command", "--query", "--output":
		return true
	}
	return false
}

// genieHelpRequested reports whether a bashy genie invocation asks for help:
// -h or --help among the option words — before --, before the message text,
// on either side of the subcommand word, and anywhere in a session view's
// own words. `help` as the first word is the same request.
func genieHelpRequested(args []string) bool {
	command := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			return false
		case arg == "-h" || arg == "--help":
			return true
		case genieValueFlag(arg):
			i++
		case strings.HasPrefix(arg, "-"):
		case arg == "help" && i == 0:
			return true
		case command == "" && genieCommandWord(arg):
			command = arg
		case command == "session":
			// session's own verbs and operands; its --help is still ours.
		default:
			return false // the message has started
		}
	}
	return false
}

// ycodeHelpRequested reports whether a bashy ycode invocation asks for help:
// -h or --help anywhere before --. ycode's own parser reads a flag wherever
// it stands, so the same words would have been help there too.
func ycodeHelpRequested(args []string) bool {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			return false
		case arg == "-h" || arg == "--help":
			return true
		case genieValueFlag(arg):
			i++
		}
	}
	return false
}

// ycodeStripBashyFlags removes the option words bashy adds over ycode's own
// surface (-m/--model and --effort with their values; --yolo and --pull are
// already taken off by their scans) so ycode's parser never sees them.
func ycodeStripBashyFlags(args []string) []string {
	var rest []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			return append(rest, args[i:]...)
		case arg == "-m" || arg == "--model" || arg == "--effort":
			i++
		case strings.HasPrefix(arg, "--model=") || strings.HasPrefix(arg, "--effort="):
		default:
			rest = append(rest, arg)
		}
	}
	return rest
}

// unattendedAgentEnv marks a session no human answers: a managed sprint
// manager (launchSprintOwnerForeman sets it) or any other launcher that opts in.
const unattendedAgentEnv = "BASHY_UNATTENDED_AGENT"

// unattendedAgentContext reports whether this genie/ycode runs without a human
// at its approval prompts: a weave worker (its issue and agent are in the
// environment) or a session launched with BASHY_UNATTENDED_AGENT set. Such a
// session must run the authored YOLO profile; the default profile's
// incomplete-preflight remedy wraps commands, weave worker launches included,
// in @contain(net: "deny") and leaves the workers offline.
func unattendedAgentContext() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(unattendedAgentEnv))) {
	case "", "0", "false", "off", "no":
	default:
		return true
	}
	return strings.TrimSpace(os.Getenv("WEAVE_ISSUE")) != "" && strings.TrimSpace(os.Getenv("WEAVE_AGENT")) != ""
}

func ycodeSessionPrefix(args []string) ([]string, string) {
	if len(args) > 1 && args[0] == "--session" {
		return args[2:], args[1]
	}
	if len(args) > 0 && strings.HasPrefix(args[0], "--session=") {
		return args[1:], strings.TrimPrefix(args[0], "--session=")
	}
	return args, ""
}

// ycodeGenieRecipeArgs recognizes builtin execution entries and both model
// flag orders around web. The recipe reenters with -f, so it cannot recurse.
func ycodeGenieRecipeArgs(args []string) ([]string, bool, error) {
	if len(args) == 0 {
		return nil, true, nil
	}
	if args[0] == "--" {
		return append([]string{"--"}, args[1:]...), true, nil
	}
	if args[0] == "web" {
		model, rest, err := genieModelFlag(args[1:])
		if err != nil {
			return nil, true, err
		}
		if len(rest) == 0 {
			return append(modelArgs(model), "web"), true, nil
		}
		return nil, false, nil
	}
	switch args[0] {
	case "repl", "resume", "prompt", "acp", "session":
		return args, true, nil
	}
	if args[0] != "-m" && args[0] != "--model" && !strings.HasPrefix(args[0], "--model=") {
		if !strings.HasPrefix(args[0], "-") && !isYcodeUtility(args[0]) {
			return append([]string{"--"}, args...), true, nil
		}
		return nil, false, nil
	}
	model, rest, err := genieModelFlag(args)
	if err != nil {
		return nil, true, err
	}
	if len(rest) == 0 {
		return modelArgs(model), true, nil
	}
	if len(args) > len(rest) && args[len(args)-len(rest)-1] == "--" {
		return append(append(modelArgs(model), "--"), rest...), true, nil
	}
	switch rest[0] {
	case "web":
		if len(rest) == 1 {
			return append(modelArgs(model), "web"), true, nil
		}
	case "repl", "resume", "prompt", "acp", "session":
		return append(modelArgs(model), rest...), true, nil
	}
	return nil, false, nil
}

func isYcodeUtility(name string) bool {
	switch name {
	case "new", "status", "version", "doctor", "validate", "schema", "config", "model", "tools", "memory", "skill", "features", "docs", "shell", "serve", "completion", "help":
		return true
	}
	return false
}

func builtinGenieConfig() (string, error) {
	home, err := genieHome()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		return "", err
	}
	digest, err := builtinGenieDigest()
	if err != nil {
		return "", err
	}
	source, err := materializeBuiltinGenie(home, digest)
	if err != nil {
		return "", err
	}
	return filepath.Join(source, "agent.yaml"), nil
}

// genieModelFlag takes -m/--model MODEL (or --model=MODEL) from before the
// message; everything from the first other word on is the message.
func genieModelFlag(args []string) (string, []string, error) {
	model := ""
	var rest []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			return model, append(rest, args[i+1:]...), nil
		case arg == "-m" || arg == "--model":
			if i+1 >= len(args) || args[i+1] == "" {
				return "", nil, fmt.Errorf("%s needs a model name", arg)
			}
			model = args[i+1]
			i++
		case strings.HasPrefix(arg, "--model="):
			model = strings.TrimPrefix(arg, "--model=")
		default:
			if len(rest) == 0 && strings.HasPrefix(arg, "-") && arg != "-h" && arg != "--help" {
				return "", nil, fmt.Errorf("unknown flag %s (quote a message that starts with '-', or put -- before it)", arg)
			}
			rest = append(rest, arg)
			if !strings.HasPrefix(arg, "-") {
				// the subcommand or message has started: later words are its own
				return model, append(rest, args[i+1:]...), nil
			}
		}
	}
	return model, rest, nil
}

// genieEfforts are the reasoning-effort levels genie's model requests accept
// (GENIE_EFFORT in the genie bundle).
var genieEfforts = []string{"none", "minimal", "low", "medium", "high", "xhigh"}

func genieValidEffort(effort string) (string, error) {
	effort = strings.ToLower(strings.TrimSpace(effort))
	for _, level := range genieEfforts {
		if effort == level {
			return effort, nil
		}
	}
	return "", fmt.Errorf("effort %q is not one of %s", effort, strings.Join(genieEfforts, ", "))
}

// genieEffortFlag takes --effort LEVEL (or --effort=LEVEL) from the option
// words before the message, leaving every other word in place. Like
// genieModelFlag it stops at the first word that is not an option and at --.
func genieEffortFlag(args []string) (string, []string, error) {
	effort := ""
	var rest []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--" || !strings.HasPrefix(arg, "-"):
			return effort, append(rest, args[i:]...), nil
		case arg == "--effort" || strings.HasPrefix(arg, "--effort="):
			value := strings.TrimPrefix(arg, "--effort=")
			if arg == "--effort" {
				if i+1 >= len(args) {
					return "", nil, fmt.Errorf("--effort needs a level (%s)", strings.Join(genieEfforts, ", "))
				}
				i++
				value = args[i]
			}
			level, err := genieValidEffort(value)
			if err != nil {
				return "", nil, fmt.Errorf("--effort: %w", err)
			}
			effort = level
		case (arg == "-m" || arg == "--model") && i+1 < len(args):
			rest = append(rest, arg, args[i+1])
			i++
		default:
			rest = append(rest, arg)
		}
	}
	return effort, rest, nil
}

// genieApplyEffort exports the run's reasoning effort as GENIE_EFFORT, which
// the genie bundle puts on every model request. --effort wins; otherwise the
// environment's own value stands, which is how a fleet agent binding's
// declared effort reaches genie. A bad value is refused here rather than
// forwarded to a provider that would reject every request.
func genieApplyEffort(args []string) ([]string, error) {
	effort, rest, err := genieEffortFlag(args)
	if err != nil {
		return nil, err
	}
	if effort == "" {
		env := strings.TrimSpace(os.Getenv("GENIE_EFFORT"))
		if env == "" {
			os.Unsetenv("GENIE_EFFORT")
			return rest, nil
		}
		if effort, err = genieValidEffort(env); err != nil {
			return nil, fmt.Errorf("GENIE_EFFORT: %w", err)
		}
	}
	os.Setenv("GENIE_EFFORT", effort)
	return rest, nil
}

// genieHome is where the installed bundle lives: $BASHY_HOME/genie, else
// ~/.bashy/genie — the same root bashy's bundle cache uses (bar.go).
func genieHome() (string, error) {
	home := strings.TrimSpace(os.Getenv("BASHY_HOME"))
	if home == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		home = filepath.Join(user, ".bashy")
	}
	return filepath.Join(home, "genie"), nil
}

// genieBundle resolves the bundle to run: $GENIE_BAR, else the installed one,
// built from the builtin source when missing or stale.
func genieBundle() (string, error) { return resolveGenieBundle(true) }

// resolveGenieBundle is genieBundle; with build false it only looks (doctor
// never fixes).
func resolveGenieBundle(build bool) (string, error) {
	if path := strings.TrimSpace(os.Getenv("GENIE_BAR")); path != "" {
		if _, err := os.Stat(path); err != nil {
			return "", fmt.Errorf("GENIE_BAR: %w", err)
		}
		return path, nil
	}
	home, err := genieHome()
	if err != nil {
		return "", err
	}
	path := filepath.Join(home, "genie.bar")
	if _, err := os.Stat(path); err == nil && builtinGenieCurrent(home) {
		return path, nil
	}
	if !build {
		return "", errors.New("no current genie bundle: `bashy genie` builds it from the builtin source on first use (or `bashy genie build`)")
	}
	// No bundle yet, or a builtin one older than this bashy: build genie
	// from the source linked into this binary.
	fmt.Fprintln(os.Stderr, "bashy genie: building the builtin genie bundle")
	if err := buildBuiltinGenie(home, os.Stderr); err != nil {
		return "", fmt.Errorf("building the builtin genie: %w", err)
	}
	return path, nil
}

// genieSource finds the genie source directory: --from, $GENIE_SOURCE, or the
// nearest ancestor of the working directory holding examples/genie or
// ycode/examples/genie.
func genieSource(from string) (string, error) {
	if from == "" {
		from = strings.TrimSpace(os.Getenv("GENIE_SOURCE"))
	}
	if from != "" {
		if !isGenieSource(from) {
			return "", fmt.Errorf("%s is not a genie source directory (no dag.md with a solve target)", from)
		}
		return filepath.Abs(from)
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		for _, rel := range []string{".", "examples/genie", "ycode/examples/genie"} {
			candidate := filepath.Join(dir, rel)
			if isGenieSource(candidate) {
				return candidate, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("no genie source found above the working directory; pass --from DIR or set GENIE_SOURCE")
		}
		dir = parent
	}
}

func isGenieSource(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "dag.md"))
	text := strings.ReplaceAll(string(data), "\r\n", "\n") // a CRLF checkout (Windows)
	return err == nil && strings.Contains(text, "\n### solve\n") && strings.Contains(text, "genie")
}

func genieBuild(args []string, stderr io.Writer) int {
	from := ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--from" && i+1 < len(args):
			from = args[i+1]
			i++
		case strings.HasPrefix(args[i], "--from="):
			from = strings.TrimPrefix(args[i], "--from=")
		default:
			fmt.Fprintf(stderr, "bashy genie build: unknown argument %q\n", args[i])
			return 2
		}
	}
	source, err := genieSource(from)
	if err != nil {
		if from != "" || strings.TrimSpace(os.Getenv("GENIE_SOURCE")) != "" {
			fmt.Fprintln(stderr, "bashy genie build:", err)
			return 2
		}
		// No checkout around: the builtin source.
		home, herr := genieHome()
		if herr == nil {
			herr = buildBuiltinGenie(home, stderr)
		}
		if herr != nil {
			fmt.Fprintln(stderr, "bashy genie build:", herr)
			return 1
		}
		return 0
	}
	if err := packageGenie(source, genieProvenance{Source: "dir", Path: source}, stderr); err != nil {
		fmt.Fprintln(stderr, "bashy genie build:", err)
		return 1
	}
	return 0
}

// packageGenie runs the source's package target and installs the bundle it
// makes, recording where it came from.
func packageGenie(source string, provenance genieProvenance, stderr io.Writer) error {
	cmd := exec.Command(bashySelfPath(), "dag", "-f", "dag.md", "package")
	cmd.Dir = source
	cmd.Stdout, cmd.Stderr = stderr, stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("packaging failed: %w", err)
	}
	home, err := genieHome()
	if err == nil {
		err = os.MkdirAll(home, 0o755)
	}
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(source, "dist", "genie.bar"))
	if err != nil {
		return err
	}
	target := filepath.Join(home, "genie.bar")
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		return err
	}
	if err := writeGenieProvenance(home, provenance); err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	from := source
	if provenance.Source == "builtin" {
		from = "the builtin source (" + provenance.Digest[:12] + ")"
	}
	fmt.Fprintf(stderr, "bashy genie: installed %s (sha256 %s) from %s\n", target, hex.EncodeToString(sum[:]), from)
	return nil
}

type genieDoctorReport struct {
	SchemaVersion string          `json:"schema_version"`
	Bundle        string          `json:"bundle,omitempty"`
	BundleSHA256  string          `json:"bundle_sha256,omitempty"`
	BundleError   string          `json:"bundle_error,omitempty"`
	BundleSource  string          `json:"bundle_source,omitempty"`
	Bashy         string          `json:"bashy"`
	Ycode         string          `json:"ycode,omitempty"`
	YcodeVersion  string          `json:"ycode_version,omitempty"`
	YcodeError    string          `json:"ycode_error,omitempty"`
	ModelChoice   json.RawMessage `json:"model_choice,omitempty"`
	ModelError    string          `json:"model_error,omitempty"`
	Door          string          `json:"door"`
	DoorStatus    door.Status     `json:"door_status"`
}

// genieDoorStatus reports the host's model door (genie is its client) from the
// same door.Probe `bashy llm status` uses: one code path, one down message.
func genieDoorStatus(ctx context.Context) (string, door.Status) {
	st, err := door.Probe(ctx)
	if err != nil {
		return "unknown: " + err.Error(), st
	}
	if !st.Up {
		return "down: " + st.Error + " (start it with `bashy llm up`, or `bashy llm up --service`)", st
	}
	var backends []string
	for _, b := range st.Backends {
		backends = append(backends, fmt.Sprintf("%s present=%t healthy=%t", b.Name, b.Present, b.Healthy))
	}
	line := fmt.Sprintf("up at %s (pid %d", st.Listen, st.PID)
	if st.Version != "" {
		line += ", version " + st.Version
	}
	line += fmt.Sprintf("); backends: %s; %d local models, %d agent entries", strings.Join(backends, ", "), st.LocalModels, st.AgentEntries)
	if st.Error != "" {
		line += "; warning: " + st.Error
	}
	return line, st
}

func genieDoctor(args []string, stdout, stderr io.Writer) int {
	asJSON := len(args) == 1 && args[0] == "--json"
	if len(args) > 1 || (len(args) == 1 && !asJSON) {
		fmt.Fprintln(stderr, "usage: bashy genie doctor [--json]")
		return 2
	}
	report := genieDoctorReport{SchemaVersion: "bashy-genie-doctor-v1", Bashy: bashySelfPath()}
	if bundle, err := resolveGenieBundle(false); err != nil {
		report.BundleError = err.Error()
	} else {
		report.Bundle = bundle
		if data, err := os.ReadFile(bundle); err == nil {
			sum := sha256.Sum256(data)
			report.BundleSHA256 = hex.EncodeToString(sum[:])
		}
		if home, err := genieHome(); err == nil && strings.TrimSpace(os.Getenv("GENIE_BAR")) == "" {
			switch p, ok := readGenieProvenance(home); {
			case !ok:
				report.BundleSource = "unrecorded (stale: the next run rebuilds it from the builtin source)"
			case p.Source == "builtin":
				report.BundleSource = "builtin " + p.Digest[:12]
			default:
				report.BundleSource = p.Path
			}
		}
		// The pick is the bundle's own recipe; doctor shows its answer for
		// this host (facts included) without starting a model server.
		var out strings.Builder
		cmd := exec.Command(bashySelfPath(), "run", "--target", "pick-model", bundle)
		cmd.Stdout, cmd.Stderr = io.Discard, &out
		if err := cmd.Run(); err != nil {
			report.ModelError = strings.TrimSpace(lastLine(out.String()))
		} else if root, err := materializeBar(bundle); err != nil {
			report.ModelError = err.Error()
		} else if choice, err := os.ReadFile(filepath.Join(root, "dist", "model-choice.json")); err != nil {
			report.ModelError = "pick-model wrote no model-choice.json: " + err.Error()
		} else {
			report.ModelChoice = json.RawMessage(choice)
		}
	}
	// genie's engine is bashy's own `bashy ycode` unless YCODE_BIN names
	// another ycode (the bundle's adapter makes the same choice).
	engine := []string{bashySelfPath(), "ycode"}
	report.Ycode = "bashy ycode (built in)"
	if bin := strings.TrimSpace(os.Getenv("YCODE_BIN")); bin != "" {
		engine = []string{bin}
		report.Ycode = bin + " (YCODE_BIN)"
	}
	if YcodeMain == nil && len(engine) == 2 {
		report.YcodeError = "this bashy build does not link the ycode engine; set YCODE_BIN"
	} else if out, err := exec.Command(engine[0], append(engine[1:], "version")...).Output(); err == nil {
		report.YcodeVersion = strings.TrimSpace(lastLine(string(out)))
	} else {
		report.YcodeError = "ycode version: " + err.Error()
	}
	report.Door, report.DoorStatus = genieDoorStatus(context.Background())
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(report)
	} else {
		fmt.Fprintf(stdout, "bundle:  %s%s\n", or(report.Bundle, report.BundleError), suffix(" sha256 ", report.BundleSHA256))
		if report.BundleSource != "" {
			fmt.Fprintf(stdout, "source:  %s\n", report.BundleSource)
		}
		fmt.Fprintf(stdout, "bashy:   %s\n", report.Bashy)
		fmt.Fprintf(stdout, "ycode:   %s%s\n", or(report.Ycode, report.YcodeError), suffix(" ", report.YcodeVersion))
		fmt.Fprintf(stdout, "door:    %s\n", report.Door)
		if report.ModelChoice != nil {
			var choice struct {
				Model  string `json:"model"`
				Tier   string `json:"tier"`
				Reason string `json:"reason"`
				Memory struct {
					Kind     string  `json:"kind"`
					UsableGB float64 `json:"usable_gb"`
				} `json:"memory"`
			}
			_ = json.Unmarshal(report.ModelChoice, &choice)
			fmt.Fprintf(stdout, "model:   %s (tier %s, %.1f GB usable %s): %s\n", choice.Model, choice.Tier, choice.Memory.UsableGB, choice.Memory.Kind, choice.Reason)
		} else if report.ModelError != "" {
			fmt.Fprintf(stdout, "model:   %s\n", report.ModelError)
		}
	}
	if report.BundleError != "" || report.YcodeError != "" || report.ModelError != "" {
		return 1
	}
	return 0
}

func lastLine(s string) string {
	s = strings.TrimRight(s, "\n")
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}
	return s
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func suffix(prefix, s string) string {
	if s == "" {
		return ""
	}
	return prefix + s
}
