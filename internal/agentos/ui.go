package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/qiangli/bashy/internal/mcpcard"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/lens/stream"
)

const uiUsage = `Render a bashy tool or script for a person.

Usage:
  bashy ui (-c SCRIPT | FILE | -) [--surface=terminal|web|mobile|desktop] [--json] [-o FILE]
  bashy ui TOOL [ARGS...] [--surface=terminal|web|mobile|desktop] [--json] [-o FILE]
  bashy ui save NAME -c SCRIPT
  bashy ui push TOOL [ARGS...] [--key KEY] [--dry-run] [--json]
  bashy ui push --default [--dry-run] [--json]
  bashy ui shape TOOL [ARGS...] (--set KEY=VALUE... | --show | --undo | --reset) [--json]

Use ./FILE or a .bsh or .sh file for a script, or - to read standard input.
Each JSON value becomes a section. Plain output appears as text.
Terminal is the default. --json emits the view document.
On web, mobile or desktop, scripts print a short receipt with the page location
and row counts. Use -o FILE to choose where to save the page.
Desktop uses bashy-tray if installed, or writes an HTML file and prints its path.
Arguments after --, including the separator, go to TOOL unchanged.
`

type uiRequest struct {
	script                *uiScript
	tool, surface, output string
	args                  []string
	json                  bool
}

func parseUI(args []string) (uiRequest, error) {
	req := uiRequest{surface: "terminal"}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, assigned := strings.Cut(arg, "=")
		switch name {
		case "--surface", "-o":
			if !assigned && i+1 < len(args) {
				i++
				value = args[i]
			}
			if value == "" {
				return req, fmt.Errorf("%s needs a value", name)
			}
			if name == "-o" {
				req.output = value
			} else {
				req.surface = value
			}
		default:
			switch arg {
			case "--json":
				req.json = true
			case "--":
				if req.tool == "" || req.script != nil {
					return req, errors.New("expected a tool before --")
				}
				req.args = append(req.args, args[i:]...)
				i = len(args)
			default:
				switch {
				case req.script != nil:
					return req, errors.New("unexpected script argument")
				case req.tool != "":
					req.args = append(req.args, arg)
				case arg == "-c":
					i++
					if i >= len(args) || strings.TrimSpace(args[i]) == "" {
						return req, errors.New("-c needs a script")
					}
					req.tool, req.script = "Script", &uiScript{code: args[i]}
				case arg == "" || arg != "-" && strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "+"):
					return req, errors.New("expected a bashy tool, -c SCRIPT, FILE or -")
				case arg == "-" || strings.ContainsAny(arg, "/\\") || strings.HasSuffix(arg, ".bsh") || strings.HasSuffix(arg, ".sh"):
					req.tool, req.script = "Script", &uiScript{file: arg}
				default:
					req.tool = arg
				}
			}
		}
	}
	if req.tool == "" {
		return req, errors.New("expected a bashy tool, -c SCRIPT, FILE or -")
	}
	switch req.surface {
	case "terminal", "web", "mobile", "desktop":
		return req, nil
	default:
		return req, fmt.Errorf("unknown surface %q", req.surface)
	}
}

func dispatchUI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprint(stdout, uiUsage)
		return 0
	}
	if len(args) > 0 {
		switch args[0] {
		case "save":
			return dispatchUISave(args[1:], stdout, stderr)
		case "push":
			return dispatchUIPush(ctx, args[1:], registeredLookup, uiToolRunner(ctx), stdout, stderr)
		case "shape":
			if isUIShapeCommand(args[1:]) {
				return dispatchUIShape(args[1:], registeredLookup, stdout, stderr)
			}
		}
	}
	return dispatchUIRender(ctx, args, registeredLookup, uiToolRunner(ctx), stdout, stderr)
}

func dispatchUIRender(ctx context.Context, args []string, lookup func(string) (fleet.Command, bool), run func([]string) (string, error), stdout, stderr io.Writer) int {
	req, err := parseUI(args)
	if err != nil {
		fmt.Fprintf(stderr, "bashy ui: %v. Run bashy ui --help\n", err)
		return 2
	}
	req = resolveSavedUI(req, lookup)
	if req.script != nil && req.surface != "terminal" && !req.json {
		var view mcpcard.View
		view, err = uiScriptView(req, run)
		if err == nil {
			err = writeUIPage(ctx, req, view.HTML(), &view, stdout)
		}
	} else {
		var page string
		page, err = renderUI(req, lookup, run)
		if err == nil {
			err = writeUI(ctx, req, appendUIViewLink(req, page), stdout)
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, "bashy ui:", err)
		return 2
	}
	return 0
}

func uiToolRunner(ctx context.Context) func([]string) (string, error) {
	return func(argv []string) (string, error) {
		cmd := exec.CommandContext(ctx, bashySelfPath(), argv...)
		cmd.Stdin = os.Stdin
		out, err := cmd.Output()
		if exit, ok := err.(*exec.ExitError); ok {
			// Some tools report their failure as a JSON envelope on stdout.
			detail := strings.TrimSpace(string(exit.Stderr))
			if detail == "" {
				detail = strings.TrimSpace(string(out))
			}
			if detail != "" {
				err = fmt.Errorf("%w: %s", err, detail)
			}
		}
		return string(out), err
	}
}

func renderUI(req uiRequest, lookup func(string) (fleet.Command, bool), run func([]string) (string, error)) (string, error) {
	var rec fleet.Command
	if req.script == nil && lookup != nil {
		rec, _ = lookup(req.tool)
		req.script = savedUIScript(rec)
	}
	if req.script != nil {
		view, err := uiScriptView(req, run)
		if err != nil {
			return "", err
		}
		return renderUIView(req, view)
	}
	var shape *mcpcard.ViewShape
	if req.tool != "today" && rec.UI == "" {
		var err error
		shape, err = lookupShapedView(req)
		if err != nil {
			return "", err
		}
	}

	title := strings.Join(append([]string{req.tool}, req.args...), " ")
	invoke := func(args []string, flag string) (string, error) {
		end := slices.Index(args, "--")
		if end < 0 {
			end = len(args)
		}
		if flag != "" && !slices.Contains(args[:end], flag) {
			args = slices.Insert(slices.Clone(args), end, flag)
		}
		out, err := run(append([]string{req.tool}, args...))
		if err != nil {
			return "", fmt.Errorf("%s failed (%w). Run bashy %s --help to check the arguments and output options", title, err, shellQuote(req.tool))
		}
		return out, nil
	}
	if !req.json {
		if req.tool == "today" {
			flag := ""
			if req.surface != "terminal" {
				flag = "--html"
			}
			return invoke(req.args, flag)
		}
		if req.surface != "terminal" {
			if rec.UI != "" {
				page, err := rec.ReadUI()
				if err != nil {
					return "", fmt.Errorf("read UI for %s: %w. Run bashy commands show %s to check its UI file", req.tool, err, shellQuote(req.tool))
				}
				return page, nil
			}
		}
	}

	raw, err := invoke(req.args, "--json")
	if err != nil {
		return "", err
	}
	if req.tool == "sprint" && len(req.args) > 0 && req.args[0] == "board" && slices.Contains(req.args, "--brief") {
		// Render native sprint summaries through the same graph projection
		// used by the CLI, so both wire formats produce the same view.
		graph, err := projectSprintBoard([]byte(raw))
		if err == nil {
			var projected bytes.Buffer
			err = stream.Encode(&projected, graph, "sprint", "")
			raw = projected.String()
		}
		if err != nil && !errors.Is(err, errNotProjectable) {
			return "", fmt.Errorf("project sprint board: %w. Run bashy sprint board --json --brief to check its output", err)
		}
	}
	view, err := mcpcard.FromJSON(title, []byte(raw))
	if err != nil {
		return "", fmt.Errorf("%s: %w. Run bashy %s --help to check that it supports --json", title, err, shellQuote(req.tool))
	}
	if shape != nil {
		view = shape.Apply(view)
	}
	appendUIDoneLink(req, &view)
	return renderUIView(req, view)
}

func renderUIView(req uiRequest, view mcpcard.View) (string, error) {
	switch {
	case req.json:
		wire, err := json.MarshalIndent(view, "", "  ")
		if err != nil {
			return "", fmt.Errorf("encode the view: %w. Run bashy ui %s for text output", err, shellQuote(req.tool))
		}
		return string(wire) + "\n", nil
	case req.surface == "terminal":
		return view.Text(), nil
	default:
		return view.HTML(), nil
	}
}

func writeUI(ctx context.Context, req uiRequest, page string, stdout io.Writer) error {
	return writeUIPage(ctx, req, page, nil, stdout)
}

func writeUIPage(ctx context.Context, req uiRequest, page string, receipt *mcpcard.View, stdout io.Writer) error {
	path := req.output
	desktop := req.surface == "desktop" && !req.json
	tray := ""
	if desktop {
		tray, _ = exec.LookPath("bashy-tray")
	}
	if path != "" {
		if err := os.WriteFile(path, []byte(page), 0o600); err != nil {
			return fmt.Errorf("write %q: %w. Run bashy ui %s -o FILE with a writable path", path, err, shellQuote(req.tool))
		}
	}
	if desktop && tray != "" {
		if err := openUIWindow(ctx, tray, req, page); err != nil || receipt == nil {
			return err
		}
		if path == "" {
			path = "Desktop window opened"
		}
	} else if (desktop || receipt != nil) && path == "" {
		file, err := os.CreateTemp("", "bashy-ui-*.html")
		if err != nil {
			return fmt.Errorf("create temporary page: %w. Run bashy ui %s --surface=desktop -o FILE with a writable path", err, shellQuote(req.tool))
		}
		path = file.Name()
		_, err = file.WriteString(page)
		if err := errors.Join(err, file.Close()); err != nil {
			_ = os.Remove(path)
			return fmt.Errorf("save temporary page: %w. Run bashy ui %s --surface=desktop -o FILE with a writable path", err, shellQuote(req.tool))
		}
	}
	var err error
	switch {
	case receipt != nil:
		_, err = io.WriteString(stdout, uiReceipt(path, *receipt))
	case desktop:
		_, err = fmt.Fprintln(stdout, path)
	case path == "":
		_, err = io.WriteString(stdout, page)
	}
	if err != nil {
		return fmt.Errorf("write output: %w. Run bashy ui %s -o FILE with a writable path", err, shellQuote(req.tool))
	}
	return nil
}

// The existing tray window accepts HTTP URLs. Serve just this page on a
// loopback port for the lifetime of the window.
func openUIWindow(ctx context.Context, tray string, req uiRequest, page string) error {
	listener, err := net.ListenTCP("tcp6", &net.TCPAddr{IP: net.IPv6loopback})
	if err != nil {
		return fmt.Errorf("listen for the desktop window: %w. Run bashy ui %s --surface=web -o FILE to save the page", err, shellQuote(req.tool))
	}
	address := listener.Addr().String()
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Host != address || r.URL.Path != "/" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, page)
		}),
	}
	// Close the listener explicitly even if the child exits before Serve starts.
	defer listener.Close()
	defer server.Close()
	go server.Serve(listener)

	cmd := exec.CommandContext(ctx, tray, "window", "http://"+address+"/", strings.Join(append([]string{req.tool}, req.args...), " "))
	// The tray keeps the window open while its control pipe stays open.
	control, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("connect to bashy-tray: %w. Run bashy ui %s --surface=web -o FILE to save the page", err, shellQuote(req.tool))
	}
	defer control.Close()
	if _, err := cmd.Output(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok && len(exit.Stderr) > 0 {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		return fmt.Errorf("open bashy-tray window: %w. Run bashy ui %s --surface=web -o FILE to save the page", err, shellQuote(req.tool))
	}
	return nil
}
