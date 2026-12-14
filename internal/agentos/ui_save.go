package agentos

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/qiangli/bash/syntax"
	"github.com/qiangli/bashy/internal/mcpcard"
	"github.com/qiangli/coreutils/pkg/lockfile"
	"github.com/qiangli/yoke/pkg/fleet"
)

// Keep the script in the command record alone. Separate the generated
// error handling from the user's program so only their steps get titles.
const uiSavedHeader = "# bashy ui save\n"
const uiSavedBody = "# bashy ui script\n"

func dispatchUISave(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprint(stdout, uiUsage)
		return 0
	}
	if len(args) != 3 || args[1] != "-c" || strings.TrimSpace(args[2]) == "" {
		fmt.Fprintln(stderr, "bashy ui save: expected a name and script. Run bashy ui save NAME -c 'SCRIPT'")
		return 2
	}
	if err := saveUIScript(args[0], args[2]); err != nil {
		fmt.Fprintln(stderr, "bashy ui save:", err)
		return 1
	}
	fmt.Fprintf(stdout, "Saved. Run bashy ui %s\n", shellQuote(args[0]))
	return 0
}

func saveUIScript(name, code string) error {
	if name == "push" || name == "save" || name == "shape" {
		return fmt.Errorf("%q is a ui subcommand. Run bashy ui --help and choose another name", name)
	}
	if !uiExplicitKey.MatchString(name) || strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid name %q. Run bashy ui save NAME -c 'SCRIPT' with letters, digits, underscores or internal hyphens", name)
	}
	if holder, taken := reservedCommandName(name); taken {
		return fmt.Errorf("%q already resolves to %s. Run bashy define %s and choose another name", name, holder, shellQuote(name))
	}
	if _, err := syntax.NewParser(syntax.Variant(syntax.LangBashPP)).Parse(strings.NewReader(code), name); err != nil {
		return fmt.Errorf("parse script: %w. Run bashy -n -c 'SCRIPT' to check its syntax", err)
	}
	cat := registeredCatalog()
	dir := cat.NounDir("commands")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create command directory: %w. Check permissions and retry bashy ui save", err)
	}
	lock, err := lockfile.AcquireWithin(filepath.Join(dir, ".ui-save.lock"), time.Second, lockfile.Holder{Name: "ui save"})
	if err != nil {
		return fmt.Errorf("lock command directory: %w. Retry bashy ui save", err)
	}
	defer lock.Release()
	if rec, taken := cat.Command(name); taken {
		return fmt.Errorf("%q is taken. Run bashy commands show %s and choose another name", name, shellQuote(rec.Name))
	}
	rec := fleet.Command{Name: name, Synopsis: "Saved script view for bashy ui " + name,
		Script: uiSavedHeader + uiScriptPrelude + uiSavedBody + code, Effects: bashyOwnedVerbAtlas["ui"].Effects}
	if err := cat.SaveCommand(rec); err != nil {
		return fmt.Errorf("register %q: %w. Run bashy commands add --help to check command requirements", name, err)
	}
	return nil
}

func savedUIScript(rec fleet.Command) *uiScript {
	if rec.UI == "" && strings.HasPrefix(rec.Script, uiSavedHeader) {
		if _, code, ok := strings.Cut(rec.Script, uiSavedBody); ok {
			return &uiScript{code: code, saved: true}
		}
	}
	return nil
}

func resolveSavedUI(req uiRequest, lookup func(string) (fleet.Command, bool)) uiRequest {
	if req.script == nil && lookup != nil {
		if rec, ok := lookup(req.tool); ok {
			req.script = savedUIScript(rec)
		}
	}
	return req
}

func uiScriptView(req uiRequest, run func([]string) (string, error)) (mcpcard.View, error) {
	if !req.script.saved {
		return runUIScript(req.tool, *req.script, os.Stdin, run)
	}
	shape, err := lookupShapedView(req)
	if err != nil {
		return mcpcard.View{}, err
	}
	// Invoke the registered command by name through normal dispatch, including
	// the command's gates. A saved script already selects its output format.
	raw, err := run(append([]string{req.tool}, req.args...))
	if err != nil {
		return mcpcard.View{}, fmt.Errorf("%s failed: %w. Run bashy commands show %s to check the script", req.tool, err, shellQuote(req.tool))
	}
	view := mcpcard.FromStream(req.tool, []byte(raw), uiStepNames(req.script.code))
	if shape != nil {
		view = shape.Apply(view)
	}
	return view, nil
}
