package agentos

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/qiangli/bash/syntax"
	"github.com/qiangli/bashy/internal/mcpcard"
)

type uiScript struct {
	code, file string
	saved      bool
}

// Report the failing command without echoing its arguments or data.
const uiScriptPrelude = `set -e
trap 'printf "step %s failed. Run bashy %s --help to check the arguments\n" "${BASH_COMMAND%% *}" "${BASH_COMMAND%% *}" >&2' ERR
`

// Keep the whole program in one normal bashy invocation. Splitting at
// semicolons would lose variables, pipelines, functions and shell quoting.
func runUIScript(title string, script uiScript, stdin io.Reader, run func([]string) (string, error)) (mcpcard.View, error) {
	if script.file != "" {
		var data []byte
		var err error
		if script.file == "-" {
			data, err = io.ReadAll(stdin)
		} else {
			data, err = os.ReadFile(script.file)
		}
		if err != nil {
			return mcpcard.View{}, fmt.Errorf("read script %q: %w. Run bashy ui - with the script on standard input", script.file, err)
		}
		script.code = string(data)
	}
	raw, err := run([]string{"-c", uiScriptPrelude + script.code})
	if err != nil {
		return mcpcard.View{}, fmt.Errorf("%s failed: %w. Run bashy ui --help to check the script invocation", title, err)
	}
	return mcpcard.FromStream(title, []byte(raw), uiStepNames(script.code)), nil
}

// Labels are hints only for simple top-level calls. Never put arbitrary
// arguments (including credentials and literal output) in a view title.
func uiStepNames(code string) []string {
	prog, err := syntax.NewParser(syntax.Variant(syntax.LangBashPP)).Parse(strings.NewReader(code), "ui")
	if err != nil {
		return nil
	}
	var names []string
	for _, stmt := range prog.Stmts {
		call, ok := stmt.Cmd.(*syntax.CallExpr)
		if !ok || stmt.Background {
			return nil
		}
		args := call.Args
		if len(args) > 1 && wordLiteral(args[0]) == "bashy" {
			args = args[1:]
		}
		if len(args) > 0 {
			name := wordLiteral(args[0])
			if len(args) > 1 {
				switch name + " " + wordLiteral(args[1]) {
				case "sprint board", "shape status", "resource system":
					name += " " + wordLiteral(args[1])
				}
			}
			names = append(names, name)
		}
	}
	return names
}
