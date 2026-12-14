package agentos

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/qiangli/bashy/internal/mcpcard"
	"github.com/qiangli/coreutils/pkg/lockfile"
	"github.com/qiangli/yoke/pkg/fleet"
)

const uiShapeKeys = "title, hide, order, rename, limit, sections"
const uiShapeUsage = `Usage: bashy ui shape TOOL [ARGS...] (--set KEY=VALUE... | --show | --undo | --reset) [--json]

Supported keys: ` + uiShapeKeys + `.
Repeat --set for multiple keys. Use comma-separated values for hide, order,
and sections, and comma-separated OLD=NEW pairs for rename.
Limit is a non-negative row count per table. Use sections= to drop all sections.
Put shape options before -- when passing literal tool arguments.
`

// Keep the shape and its single undo together so changing either is atomic.
type uiShapeState struct {
	Shape *mcpcard.ViewShape `json:"shape"`
	Undo  *uiShapeUndo       `json:"undo,omitempty"`
}

type uiShapeUndo struct {
	Shape *mcpcard.ViewShape `json:"shape"`
}

func uiShapePath(req uiRequest) string {
	key := uiCallKey(req)
	// Long tool arguments can exceed the filesystem's filename limit.
	if len(key) > 200 {
		key = fmt.Sprintf("%s.%x", key[:100], sha256.Sum256([]byte(key)))
	}
	return filepath.Join(effectiveBashyHome(os.Getenv("BASHY_HOME")), "apps", "views", key+".json")
}

func uiShapeCommand(req uiRequest, op string) string {
	cmd := "bashy ui shape " + shellQuote(req.tool) + " " + op
	for _, arg := range req.args {
		cmd += " " + shellQuote(arg)
	}
	return cmd
}

func readUIShape(req uiRequest) (uiShapeState, error) {
	var state uiShapeState
	path := uiShapePath(req)
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err == nil {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		err = dec.Decode(&state)
		if err == nil && (!json.Valid(raw) || state.Shape == nil) {
			err = errors.New("expected one JSON record containing a shape")
		}
	}
	if err != nil {
		return uiShapeState{}, fmt.Errorf("read view shape %q: %w. Supported keys: %s. Run %s to clear it",
			path, err, uiShapeKeys, uiShapeCommand(req, "--reset"))
	}
	return state, nil
}

func lookupShapedView(req uiRequest) (*mcpcard.ViewShape, error) {
	state, err := readUIShape(req)
	if err == nil && state.Shape == nil {
		if view, ok := defaultUIView(req); ok {
			return view.shape, nil
		}
	}
	return state.Shape, err
}

// The shape tool itself can still be rendered, including "ui shape status".
func isUIShapeCommand(args []string) bool {
	for _, arg := range args {
		name, _, _ := strings.Cut(arg, "=")
		switch name {
		case "--":
			return false
		case "--set", "--show", "--undo", "--reset":
			return true
		}
	}
	return len(args) == 1 && (args[0] == "--help" || args[0] == "-h")
}

func dispatchUIShape(args []string, lookup func(string) (fleet.Command, bool), stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprint(stdout, uiShapeUsage)
		return 0
	}
	req, op, settings, err := parseUIShape(args)
	if err != nil {
		fmt.Fprintf(stderr, "bashy ui shape: %v. Run bashy ui shape --help\n", err)
		return 2
	}
	var ownUI bool
	if lookup != nil {
		rec, ok := lookup(req.tool)
		ownUI = ok && rec.UI != ""
	}
	if req.tool == "today" || ownUI {
		fmt.Fprintf(stderr, "bashy ui shape: %s has its own UI. Run bashy shape wish %s to shape that app\n", req.tool, shellQuote(req.tool))
		return 2
	}
	shape, err := changeUIShape(req, op, settings)
	if err != nil {
		fmt.Fprintln(stderr, "bashy ui shape:", err)
		return 1
	}
	if shape == nil && !req.json {
		_, err = fmt.Fprintln(stdout, "No view shape.")
	} else {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		err = encoder.Encode(shape)
	}
	if err != nil {
		fmt.Fprintf(stderr, "bashy ui shape: write output: %v. Retry %s with writable output\n", err, uiShapeCommand(req, "--show"))
		return 1
	}
	return 0
}

func parseUIShape(args []string) (uiRequest, string, []string, error) {
	if len(args) == 0 {
		return uiRequest{}, "", nil, errors.New("expected a bashy tool name")
	}
	req, err := parseUI(args[:1])
	if err != nil {
		return req, "", nil, err
	}
	if req.script != nil {
		return req, "", nil, errors.New("expected a named tool")
	}
	var op string
	var settings []string
	for i := 1; i < len(args); i++ {
		arg := args[i]
		name, value, assigned := strings.Cut(arg, "=")
		switch {
		case arg == "--":
			req.args = append(req.args, args[i:]...)
			i = len(args)
		case arg == "--json":
			req.json = true
		case name == "--set" || arg == "--show" || arg == "--undo" || arg == "--reset":
			if op != "" && (op != name || name != "--set") {
				return req, "", nil, errors.New("choose exactly one of --set, --show, --undo, or --reset")
			}
			op = name
			if name == "--set" {
				if !assigned && i+1 < len(args) {
					i++
					value = args[i]
				}
				if err := setUIShape(new(mcpcard.ViewShape), value); err != nil {
					return req, "", nil, err
				}
				settings = append(settings, value)
			}
		default:
			req.args = append(req.args, arg)
		}
	}
	if op == "" {
		return req, "", nil, errors.New("expected --set, --show, --undo, or --reset")
	}
	return req, op, settings, nil
}

func setUIShape(shape *mcpcard.ViewShape, setting string) error {
	key, value, assigned := strings.Cut(setting, "=")
	if !assigned {
		return errors.New("--set needs KEY=VALUE")
	}
	list := func() []string {
		items := []string{}
		for _, item := range strings.Split(value, ",") {
			if item = strings.TrimSpace(item); item != "" {
				items = append(items, item)
			}
		}
		return items
	}
	switch key {
	case "title":
		shape.Title = &value
	case "hide":
		shape.Hide = list()
	case "order":
		shape.Order = list()
	case "rename":
		names := make(map[string]string)
		for _, pair := range list() {
			old, name, ok := strings.Cut(pair, "=")
			if !ok || strings.TrimSpace(old) == "" {
				return errors.New("rename needs comma-separated OLD=NEW pairs")
			}
			names[strings.TrimSpace(old)] = strings.TrimSpace(name)
		}
		shape.Rename = names
	case "limit":
		limit, err := strconv.ParseUint(value, 10, strconv.IntSize)
		if err != nil {
			return fmt.Errorf("limit needs a non-negative integer, got %q", value)
		}
		rows := uint(limit)
		shape.Limit = &rows
	case "sections":
		items := list()
		shape.Sections = &items
	default:
		return fmt.Errorf("unknown view shape key %q. Supported keys: %s", key, uiShapeKeys)
	}
	return nil
}

func changeUIShape(req uiRequest, op string, settings []string) (*mcpcard.ViewShape, error) {
	if op == "--show" {
		return lookupShapedView(req)
	}
	path := uiShapePath(req)
	fail := func(err error) (*mcpcard.ViewShape, error) {
		return nil, fmt.Errorf("update view shape %q: %w. Check BASHY_HOME permissions and run %s",
			path, err, uiShapeCommand(req, "--show"))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fail(err)
	}
	lock, err := lockfile.AcquireWithin(path+".lock", time.Second, lockfile.Holder{Name: "ui shape"})
	if err != nil {
		return fail(err)
	}
	defer lock.Release()

	var next uiShapeState
	if op != "--reset" {
		current, err := readUIShape(req)
		if err != nil {
			return nil, err
		}
		if op == "--undo" {
			if current.Undo == nil {
				return nil, fmt.Errorf("nothing to undo. Run %s to show the current shape", uiShapeCommand(req, "--show"))
			}
			next.Shape = current.Undo.Shape
		} else {
			updated := mcpcard.ViewShape{}
			if current.Shape != nil {
				updated = *current.Shape
			}
			for _, setting := range settings {
				if err := setUIShape(&updated, setting); err != nil {
					return nil, fmt.Errorf("%w. Run bashy ui shape --help", err)
				}
			}
			next = uiShapeState{Shape: &updated, Undo: &uiShapeUndo{Shape: current.Shape}}
		}
	}

	if next.Shape == nil {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fail(err)
		}
	} else {
		raw, err := json.MarshalIndent(next, "", "  ")
		if err != nil {
			return fail(err)
		}
		if err := writeFileAtomic(path, append(raw, '\n')); err != nil {
			return fail(err)
		}
	}
	if next.Shape == nil {
		if view, ok := defaultUIView(req); ok {
			return view.shape, nil
		}
	}
	return next.Shape, nil
}
