// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/qiangli/yoke/pkg/fleet"
)

// Usage returns bashy-only help appended to the GNU-compatible shell usage.
func Usage() string {
	return `
Bashy AgentOS extensions:
	FILE.bsh		interpret a Bash# script (also .sh, .bash, .bpp)
	FILE.go		compile and run with the Go fence toolchain
	--source=go FILE	compile and run Go source with any file extension
	--bashsharp FILE	interpret any file as Bash# (--bashpp alias)
	--bashpp --source=go FILE.go	interpret Go source for the corpus harness
	--bashpp, --bash++	enable Bash++ (--no-bashpp disables it)
	~~~python ... ~~~	declare Python functions for direct or qualified Bash++ calls
	~~~typescript ... ~~~	declare official-compiler TypeScript functions for Bash++ calls
	~~~rust ... ~~~	declare native-compiled Rust functions for Bash++ calls
	~~~c ... ~~~		declare Clang-compiled C functions for Bash++ calls
	~~~cpp ... ~~~	declare Clang-compiled C++ functions (cxx alias)
	--go-version VERSION	select Go checker language semantics (requires --source=go)
	--go-test-builtins	enable Go checker test builtins assert/trace (requires --source=go)
	--go-checker-branch-errors	leave label/goto/break errors to the Go type checker (requires --source=go)
	--go-check-after-syntax-errors	type-check the partial AST after Go syntax errors (requires --source=go)
	--dryrun, --dry-run	preview external commands and destructive file ops
	--reduce		reduce oversized command output with a recovery handle
	--no-elide, --full	keep complete command output
	BASHY_AGENTIC=1		emit agent-readable JSON-lines for supported features
	BASHY_OUTPUT_REDUCE=on	enable output reduction (also true, 1, yes)
	BASHY_OUTPUT_REDUCE=raw	never rewrite output: exact bytes for a program reading bashy

Bash# (dhnt-lang): lines written directly above a function or a command
	@guard(effects: "read,write")	the decorated code may do no more; the rest is refused, exit 126
	@require(test -s in)	check before running, exit 3 on failure
	@ensure(test -s out)	check after running, exit 3 on failure
	@claim("path:$PWD", wait: "5m")	hold through the command and its checks, exit 9 on timeout
	# One at a time: path:$PWD	hold for the whole Bash# script, exit 9 on timeout
	bashy --bashsharp FILE	run it; bashy help bashsharp shows an example

Bashy front-door help:
	bashy brief			show the Brief page (bashy today also works)
	bashy help dryrun		show dry-run examples and JSON manifest fields
	bashy help output		show Stage 1 output-reduction activation and recovery
	bashy inspect context --json		show exact bashy path and agent capabilities
	bashy commands			the featured surface: 35 highlighted commands first, then the rest
	bashy commands --agentic	show agent-oriented command discovery
	bashy commands --view origin	every name by who defined it (bash · GNU · Unix · external · bashy)
	bashy commands NAME		one command: class, origin, capabilities, gaps
	bashy commands --gnu		show GNU coreutils parity/gap inventory
	bashy inspect doctor			diagnose shell/runtime environment
	bashy install-agent <agent>	wire claude/opencode/codex/... to use bashy as their shell
	bashy serve [socket]		warm session: reuse one process for repeated -c calls
	bashy proxy socks --listen ADDR	SOCKS5 CONNECT proxy (optional --username/--password)
	bashy git --help		show embedded git subcommands
	bashy fetch --help		show built-in download/REST client
`
}

// helpTopic is one `bashy help TOPIC`. The topic list, the usage text and the
// unknown-topic message are all derived from this table, so a topic is added in
// one place. Command and tool listings are NOT here: they come from the
// registry and catalog records at call time (see printRegisteredSection).
type helpTopic struct {
	name    string
	aliases []string
	summary string
	print   func(io.Writer)
}

var helpTopics = []helpTopic{
	{"dryrun", []string{"dry-run", "--dryrun", "--dry-run"}, "preview commands and destructive file operations without effects", printDryRunHelp},
	{"confirm", []string{"--confirm", "what-if", "--what-if", "whatif"}, "@confirm: effect-derived --what-if / --confirm on a Bash# function", printConfirmHelp},
	{"bashsharp", []string{"bash#", "dhnt-lang", "--bashsharp"}, "limits and checks written above a function or a command: @guard, @ensure", printBashSharpHelp},
	{"output", []string{"reduce", "reduction"}, "opt in to bounded, recoverable command output", printOutputReductionHelp},
	{"commands", nil, "discover bashy command surfaces (bashy commands --json is the discovery entry)", printCommandsHelp},
}

func findHelpTopic(name string) (helpTopic, bool) {
	for _, t := range helpTopics {
		if t.name == name || containsString(t.aliases, name) {
			return t, true
		}
	}
	return helpTopic{}, false
}

// The CLI presents brief while the registry and MCP keep the today key.
func helpCommandName(name string) string {
	if name == "today" {
		return "brief"
	}
	return name
}

func dispatchHelp(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printGeneralHelp(os.Stdout)
		return 0
	}
	if t, ok := findHelpTopic(args[0]); ok {
		t.print(os.Stdout)
		return 0
	}
	// `bashy help NAME` for a command registered in the active rings.
	if rec, ok := registeredLookup(args[0]); ok {
		printRegisteredCommandHelp(os.Stdout, rec)
		return 0
	}
	// `bashy help NAME` for an optional tool (sources live in dhnt/optional;
	// stock bashy links and runs them directly by name).
	if folder, entry, ok := lookupAdaptedVerb(args[0]); ok && folder == "optional" {
		printOptionalCommandHelp(os.Stdout, args[0], entry)
		return 0
	}
	names := make([]string, 0, len(helpTopics))
	for _, t := range helpTopics {
		names = append(names, t.name)
	}
	fmt.Fprintf(os.Stderr, "bashy help: unknown topic %q\n", args[0])
	fmt.Fprintf(os.Stderr, "known topics: %s\n", strings.Join(names, ", "))
	return 2
}

func printGeneralHelp(w io.Writer) {
	fmt.Fprint(w, "usage: bashy help [topic|command]\n\nTopics:\n")
	for _, t := range helpTopics {
		fmt.Fprintf(w, "  %-9s %s\n", t.name, t.summary)
	}
	fmt.Fprint(w, `
Discovery entry: bashy commands --json  (every command, from config and registry records)

Common agent entry points:
  bashy brief
  bashy --dry-run -c 'rm -rf build'
  bashy inspect context --json
  BASHY_AGENTIC=1 bashy --dry-run script.sh
  bashy commands --json
  bashy commands NAME
  bashy inspect doctor
`)
	printRegisteredSection(w)
}

// printRegisteredSection lists what the active rings register right now:
// commands (the ring behind `commands add`) and fleet tools. Both are read
// from the records at call time, never from a compiled table.
func printRegisteredSection(w io.Writer) {
	idx := registeredIndexFor(true)
	if !certProfile() && len(idx.names) > 0 {
		fmt.Fprintln(w, "\nRegistered commands (active rings):")
		for _, n := range idx.names {
			rec := idx.byName[n]
			n = helpCommandName(n)
			if rec.Synopsis != "" {
				fmt.Fprintf(w, "  %-20s %s\n", n, rec.Synopsis)
			} else {
				fmt.Fprintf(w, "  %s\n", n)
			}
		}
	}
	if tools, _ := registeredCatalog().Tools(false); len(tools) > 0 {
		var names []string
		for _, t := range tools {
			if !t.Hidden {
				names = append(names, t.Name)
			}
		}
		if len(names) > 0 {
			fmt.Fprintf(w, "\nRegistered tools (active rings): %s\n", strings.Join(names, " "))
		}
	}
	builtins, core, verbs := commandsCatalog()
	fmt.Fprintf(w, "\nCatalog: %d builtins, %d coreutils, %d verbs — bashy commands --json lists them all.\n", len(builtins), len(core), len(verbs))
}

func printRegisteredCommandHelp(w io.Writer, rec fleet.Command) {
	fmt.Fprintf(w, "bashy %s — registered command (%s ring)\n", helpCommandName(rec.Name), rec.Ring.String())
	if rec.Synopsis != "" {
		fmt.Fprintf(w, "  %s\n", rec.Synopsis)
	}
	if rec.Long != "" {
		fmt.Fprintf(w, "\n%s\n", strings.TrimRight(rec.Long, "\n"))
	}
	fmt.Fprintf(w, "\nMore: bashy commands %s  ·  discovery entry: bashy commands --json\n", rec.Name)
}

func printOptionalCommandHelp(w io.Writer, name, entry string) {
	syn := synopsisOf(name)
	fmt.Fprintf(w, "bashy %s — optional tool (source: https://github.com/dhnt/optional, optional/%s)\n", name, entry)
	if syn != "" {
		fmt.Fprintf(w, "  %s\n", syn)
	}
	fmt.Fprintf(w, "\nRun: bashy %s --help\nSource: bashy git clone https://github.com/dhnt/optional\nMore: bashy commands %s\n", name, name)
}

func printOutputReductionHelp(w io.Writer) {
	fmt.Fprint(w, `usage:
  bashy --reduce -c 'command'
  BASHY_OUTPUT_REDUCE=on bashy -c 'command'
  BASHY_OUTPUT_REDUCE=profile:<name> bashy -c 'command'
  bashy out HANDLE
  bashy full -- command [args...]

Stage 1 activation:
  Reduction is explicit opt-in only. BASHY_AGENTIC by itself does not enable it.
  Accepted environment opt-ins are on, true, 1, yes, or the non-empty scoped
  form profile:<name>. A reduced marker includes the exact "bashy out HANDLE"
  recovery command; recovered bytes are complete and redacted before storage.

Rollback precedence:
  --no-elide, --full, BASHY_OUTPUT_REDUCE=off, and "bashy full -- ..." keep
  complete output. The off value wins even when --reduce is also present.
  POSIX certification runs declared with VSC_PROFILE=cert are always unreduced.

Who reads the output:
  Output a model reads is canonicalized ($HOME) and has secret values and
  credential-shaped text masked: an in-process capture, or a pipe when an
  agent drives the shell (BASHY_AGENTIC or a harness marker). Output a
  program reads is never rewritten: a plain pipe or file with no agent, and
  anything a nested bashy writes for its parent. A terminal is left alone.
  BASHY_OUTPUT_REDUCE=off keeps complete output but still masks what a model
  reads. BASHY_OUTPUT_REDUCE=raw turns every transform off, so a program
  started by an agent gets exact bytes:
    BASHY_OUTPUT_REDUCE=raw bashy git ls-files -z
`)
}

func printCommandsHelp(w io.Writer) {
	defer printRegisteredSection(w)
	fmt.Fprint(w, `usage:
  bashy commands --json          the discovery entry: every command as records
  bashy commands
  bashy commands -v
  bashy commands grep --features
  bashy commands --agentic
  bashy commands --gnu
  bashy commands --json --gnu

Intent:
  bashy commands is the command-surface map for humans and agents. Use it when
  you need to know what bashy can run internally before falling through to PATH.
  The shell and builtin layer is GNU Bash 5.3 compatible and POSIX conformant;
  --gnu reports only the separate native coreutils gap.

Modes:
  default        list shell builtins, bashy in-process coreutils, and front-door verbs
  -v             include one-line synopses for coreutils and bashy verbs
  COMMAND --features machine-readable one-command resolver/capability/gap report
  --agentic      compact agent guide for dry-run, run envelopes, doctor, git, fetch, dag
  --gnu          GNU coreutils parity inventory and gap scoreboard
  --json --gnu   machine-readable release metric for tracking coreutils gap closure

GNU parity fields:
  missing                 GNU command names not implemented in bashy native coreutils
  covered_by_bash_builtins GNU names already covered by Bash 5.3-compatible builtins
                           and not counted as coreutils gaps, e.g. kill/printf/test
  not_100_conformant      bashy native coreutils names without a recorded GNU
                           coreutils conformance certificate
  non_gnu_extras          useful bashy tool outside GNU coreutils, e.g. grep/sed/tree/ast

Notes:
  --gnu is intentionally conservative. A command listed as not_100_conformant
  may work well for common cases, but bashy's coreutils layer has not yet
  recorded a full GNU option/behavior conformance score for it. Bash builtins
  are treated as covered by the GNU Bash 5.3 compatibility and POSIX conformance
  suites. The goal is for each release to reduce missing and not_100_conformant
  coreutils counts.
`)
}

func printConfirmHelp(w io.Writer) {
	fmt.Fprint(w, `usage (Bash#, --bashsharp):
  @confirm()
  function NAME() { ...; }

  NAME --what-if [ARG...]                      describe governed operations; run none
  NAME [ARG...]                                confirm each high-impact operation
  NAME --confirm=TOKEN:yes,TOKEN:no [ARG...]   resume with answers per operation

Both flags are generated from the Command Atlas effects each dispatched
command declares (bashy commands --view effects; registered commands carry
their own record) — the function implements neither, and only the FIRST
argument is inspected, so its own flags are never stolen. Pure and read
commands are never governed.

--what-if prints one line per governed operation on stderr —
  what-if: NAME: would run ARGV (effects: E[,E...][; confirm TOKEN])
— and runs none of them. High-impact operations carry their token.

Without a flag, a high-impact operation (declared destroy, spend, cred or
priv, or not classified at all) is put to the HUMAN through bashy ask over
the terminal or an attended askpass. yes runs it; anything else refuses it
with status 126 and the body continues. Other side effects (write, net,
exec, remote, persist) run without a prompt, as PowerShell auto-confirms
Medium impact.

When nobody can be asked — BASHY_AGENTIC is set, a harness owns input
(BASHY_ASK_HANDLER), or there is no terminal and no attended askpass — the
call yields: exit 6, one line naming the operation, its token and the resume
form. Nothing with a side effect runs after the yield point. The harness
pauses, asks its human, and replays the call with the answer pre-supplied.
Contract: rfcs/0001-agentic-yield.md. With BASHY_AGENTIC=1 the line is a
JSON envelope (error.code "input_required").

Example:
  @confirm()
  function clean() { rm -rf "$1"; echo "cleaned $1"; }
  clean --what-if build              # what-if: clean: would run rm -rf build (effects: destroy,write; confirm 1f2e3d4c)
  BASHY_AGENTIC=1 bashy -c 'clean build'   # exit 6, resume form on stderr
  clean --confirm=1f2e3d4c:yes build       # runs
`)
}

func printDryRunHelp(w io.Writer) {
	fmt.Fprint(w, `usage:
  bashy --dryrun script.sh
  bashy --dry-run script.sh
  bashy --dryrun -c 'commands'
  bashy --dry-run -c 'commands'

Runtime toggle:
  set -o dryrun
  rm -rf build
  set +o dryrun

Human mode:
  Prints external commands without running them and reports destructive rm or
  truncating redirections. Builtins, assignments, cd, and expansions still run.

Agent JSON-lines mode:
  BASHY_AGENTIC=1 bashy --dry-run script.sh

Manifest entries:
  {"kind":"command","command":"go","available":true,"resolved":"...","args":["go","test"]}
  {"kind":"command","command":"docker","available":false,"args":["docker","build","."]}
  {"kind":"destroy","op":"rm","recursive":true,"paths":["build"],"files":12,"bytes":4096}
  {"kind":"truncate","path":"config.yaml","bytes":4096}

Notes:
  --dryrun and --dry-run are aliases.
  With --posix, dry-run is parse-only: it validates and executes nothing.
  Use "bashy check --mode posix SCRIPT" to reject non-POSIX shell grammar.
  Dry-run is linear-path accurate: skipped external commands return success.
`)
}
