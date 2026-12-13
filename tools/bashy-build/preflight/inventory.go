package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/qiangli/bash/syntax"
)

// releaseTool is the Go module that builds and packages the local release.
const releaseTool = "tools/release"

type invocation struct {
	where string
	venue string
	argv  []string
}

type inventory struct {
	calls  []invocation
	errors []error
}

func (i *inventory) add(where, venue string, argv []string) {
	if len(argv) == 0 {
		return
	}
	i.calls = append(i.calls, invocation{where, venue, argv})
}

func readInventory(root, candidate string) inventory {
	var inv inventory
	read := func(dir, name string) string {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			inv.errors = append(inv.errors, err)
		}
		return string(data)
	}
	for _, name := range []string{"build.sh", "run.sh", "fixedpoint-offline.sh"} {
		file := "tools/bashy-build/" + name
		inv.shell(file, "host", read(root, file), 1)
	}
	inv.shell("scripts/dist.sh", "host", read(root, "scripts/dist.sh"), 1)
	for _, name := range []string{"build-bashy-artifact.sh", "go-product.sh", "go-tool.sh", "fetch-signed-runner.sh", "verify-linux-packages.sh", "verify-meet-spa-release.sh"} {
		file := "scripts/" + name
		inv.shell(file, "image", read(candidate, file), 1)
	}
	for _, name := range []string{"Containerfile", "Containerfile.base"} {
		file := "tools/bashy-build/" + name
		inv.containerfile(file, read(root, file))
	}
	// The dist driver and packager are Go (tools/release, run through
	// scripts/go-tool.sh); their tests and the host-side receipt are not
	// part of the image's dist run.
	files, err := filepath.Glob(filepath.Join(candidate, releaseTool, "dist*.go"))
	var drivers int
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		drivers++
		name := releaseTool + "/" + filepath.Base(file)
		inv.goSource(name, []byte(read(candidate, name)))
	}
	if err != nil || drivers == 0 {
		inv.errors = append(inv.errors, fmt.Errorf("no %s/dist*.go to inventory", releaseTool))
	}
	inv.shell("scripts/sign-darwin-release.sh", "darwin signing", read(candidate, "scripts/sign-darwin-release.sh"), 1)
	inv.dag("dag.md", read(candidate, "dag.md"))
	return inv
}

func (i *inventory) containerfile(name, body string) {
	lines := strings.Split(body, "\n")
	for line := 0; line < len(lines); line++ {
		run, ok := strings.CutPrefix(strings.TrimSpace(lines[line]), "RUN ")
		if !ok {
			continue
		}
		start := line + 1
		for strings.HasSuffix(run, "\\") && line+1 < len(lines) {
			line++
			run += "\n" + strings.TrimSpace(lines[line])
		}
		if strings.HasPrefix(run, "[") {
			var argv []string
			if err := json.Unmarshal([]byte(run), &argv); err != nil {
				i.errors = append(i.errors, fmt.Errorf("%s:%d: %w", name, start, err))
			} else {
				i.add(fmt.Sprintf("%s:%d", name, start), "image", argv)
			}
			continue
		}
		i.shell(name, "image", run, start)
	}
}

func (i *inventory) dag(name, body string) {
	var target string
	lines := strings.Split(body, "\n")
	for line := 0; line < len(lines); line++ {
		switch {
		case strings.HasPrefix(lines[line], "### "):
			target = strings.Fields(lines[line])[1]
		case strings.HasPrefix(lines[line], "```"):
			lang := strings.TrimPrefix(lines[line], "```")
			start := line + 1
			for line++; line < len(lines) && lines[line] != "```"; line++ {
			}
			switch target {
			case "build-bashy-scratch", "dist", "dist-plan", "test-bash-gate":
				switch lang {
				case "bash", "sh":
					i.shell(name+"#"+target, "image", strings.Join(lines[start:line], "\n"), start+1)
				case "bashsharp", "bsh":
					i.shell(name+"#"+target, "image", strings.Join(lines[start:line], "\n"), start+1, syntax.Variant(syntax.LangBashPP))
				}
			}
		}
	}
}

func (i *inventory) shell(name, venue, body string, firstLine int, options ...syntax.ParserOption) {
	f, err := syntax.NewParser(options...).Parse(strings.NewReader(body), name)
	if err != nil {
		i.errors = append(i.errors, fmt.Errorf("%s:%d: %w", name, firstLine, err))
		return
	}
	functions := map[string]bool{}
	optionLists := map[string][]string{}
	syntax.Walk(f, func(node syntax.Node) bool {
		if fn, ok := node.(*syntax.FuncDecl); ok {
			functions[fn.Name.Value] = true
		}
		if assignment, ok := node.(*syntax.Assign); ok && assignment.Name != nil && assignment.Value != nil {
			value := shellWord(assignment.Value.Parts)
			if strings.HasSuffix(assignment.Name.Value, "_flags") && strings.HasPrefix(value, "--") {
				optionLists["$"+assignment.Name.Value] = strings.Fields(value)
			}
			if assignment.Name.Value == "cmd_str" && name == "tools/bashy-build/fixedpoint-offline.sh" {
				if suffix, ok := strings.CutPrefix(value, "$cmd_str "); ok {
					value = "bashy self fixed-point " + suffix
				}
				if strings.HasPrefix(value, "bashy self fixed-point ") {
					i.shell(name, "image", value, firstLine+int(assignment.Pos().Line())-1)
				}
			}
		}
		return true
	})
	i.shellCalls(f, name, venue, firstLine, functions, optionLists)
}

func (i *inventory) shellCalls(f *syntax.File, name, venue string, firstLine int, functions map[string]bool, optionLists map[string][]string) {
	syntax.Walk(f, func(node syntax.Node) bool {
		call, ok := node.(*syntax.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		where := fmt.Sprintf("%s:%d", name, firstLine+int(call.Pos().Line())-1)
		var argv []string
		for _, arg := range call.Args {
			word := shellWord(arg.Parts)
			if options, ok := optionLists[word]; ok {
				argv = append(argv, options...)
			} else {
				argv = append(argv, word)
			}
		}
		if argv[0] == "exec" && len(argv) > 1 {
			i.add(where, venue, argv[:1])
			argv = argv[1:]
		}
		if argv[0] == "gocmd" {
			argv[0] = "go"
		}
		if functions[argv[0]] {
			if (argv[0] == "run_script" || argv[0] == "run" || argv[0] == "check") && len(argv) > 1 && strings.HasSuffix(argv[1], ".sh") {
				i.add(where, venue, argv[1:])
			}
			return true
		}
		if name == "tools/bashy-build/run.sh" && argv[0] == "set" && len(argv) > 3 && argv[1] == "--" {
			// run.sh builds the engine argv in positional parameters.
			args := argv[2:]
			if args[0] == "$@" {
				args = args[1:]
			}
			if strings.HasPrefix(args[0], "-") {
				i.add(where, "host", append([]string{"$oci", "run"}, args...))
			}
			for _, arg := range args {
				if strings.HasPrefix(arg, "mkdir -p ") {
					i.shell(name, "image", arg, firstLine+int(call.Pos().Line())-1)
				}
			}
		}
		if name == "tools/bashy-build/fixedpoint-offline.sh" && len(argv) > 3 && argv[0] == "set" && argv[1] == "--" {
			if argv[2] == "self" {
				i.add(where, "host", append([]string{"bashy"}, argv[2:]...))
			} else if argv[2] == "$@" {
				i.add(where, "host", append([]string{"bashy", "self", "fixed-point"}, argv[3:]...))
			}
		}
		callVenue := venue
		if name == "scripts/dist.sh" && slices.ContainsFunc(argv, func(arg string) bool { return strings.HasSuffix(arg, "/go-tool.sh") }) {
			// The locked image runs the Go dist driver; the host branch only
			// re-enters this script through run.sh.
			callVenue = "image"
		}
		i.add(where, callVenue, argv)
		// A shell program passed to bashy or the OCI runner is source, too.
		for j, arg := range argv {
			if j+1 == len(argv) {
				break
			}
			if strings.HasSuffix(arg, "/run.sh") && j+3 < len(argv) && argv[j+2] == "--" {
				i.shell(name, "image", argv[j+3], firstLine+int(call.Pos().Line())-1)
				break
			}
			if (arg == "-c" && (argv[0] == "bashy" || argv[0] == "$oci")) && !strings.HasPrefix(argv[j+1], "$") {
				i.shell(name, "image", argv[j+1], firstLine+int(call.Pos().Line())-1)
			}
		}
		return true
	})
}

// Keep substitutions as placeholders. The AST visits command substitutions
// separately, while quoted -flags (including a dynamic value) survive here.
func shellWord(parts []syntax.WordPart) string {
	var s strings.Builder
	for _, part := range parts {
		switch p := part.(type) {
		case *syntax.Lit:
			s.WriteString(p.Value)
		case *syntax.SglQuoted:
			s.WriteString(p.Value)
		case *syntax.DblQuoted:
			s.WriteString(strings.NewReplacer("\\$", "$", "\\\"", "\"", "\\\\", "\\").Replace(shellWord(p.Parts)))
		case *syntax.ParamExp:
			if p.Exp != nil && p.Exp.Word != nil && shellWord(p.Exp.Word.Parts) == "bashy" {
				s.WriteString("bashy")
			} else {
				s.WriteByte('$')
				s.WriteString(p.Param.Value)
			}
		default:
			s.WriteString("$value")
		}
	}
	return s.String()
}

// goSource inventories the commands a Go release driver starts: the argv
// passed to a stage runner (d.Run, opt.Run), to output, and to exec.Command,
// plus the shell text of the git shim it installs.
func (i *inventory) goSource(name string, src []byte) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	if err != nil {
		i.errors = append(i.errors, fmt.Errorf("%s: %w", name, err))
		return
	}
	line := func(n ast.Node) int { return fset.Position(n.Pos()).Line }
	literal := func(e ast.Expr) (string, bool) {
		lit, ok := e.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return "", false
		}
		value, err := strconv.Unquote(lit.Value)
		return value, err == nil
	}
	calls := func(e ast.Expr, fn string) bool {
		call, ok := e.(*ast.CallExpr)
		if !ok {
			return false
		}
		id, ok := call.Fun.(*ast.Ident)
		return ok && id.Name == fn
	}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gen.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok || len(value.Names) != 1 || len(value.Values) != 1 || value.Names[0].Name != "gitShim" {
				continue
			}
			if script, ok := literal(value.Values[0]); ok {
				// InstallGitShim replaces {exe} with the resolved bashy.
				i.shell(name, "image", strings.ReplaceAll(script, "{exe}", "bashy"), line(value.Values[0]))
			}
		}
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		// Per function: the argument vectors it assigns, and the names that
		// only forward a caller's argv (parameters, here and in closures).
		vectors := map[string]ast.Expr{}
		forwarded := map[string]bool{}
		params := func(list *ast.FieldList) {
			if list == nil {
				return
			}
			for _, field := range list.List {
				for _, id := range field.Names {
					forwarded[id.Name] = true
				}
			}
		}
		params(fn.Type.Params)
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.FuncLit:
				params(node.Type.Params)
			case *ast.AssignStmt:
				if len(node.Lhs) == len(node.Rhs) {
					for index, left := range node.Lhs {
						if id, ok := left.(*ast.Ident); ok {
							vectors[id.Name] = node.Rhs[index]
						}
					}
				}
			}
			return true
		})
		var word func(ast.Expr) string
		var vector func(ast.Expr, int) []string
		word = func(e ast.Expr) string {
			if value, ok := literal(e); ok {
				return value
			}
			if calls(e, "bashyExe") {
				return "bashy"
			}
			if id, ok := e.(*ast.Ident); ok && id.Name == "nfpm" {
				return "nfpm"
			}
			return "$value"
		}
		vector = func(e ast.Expr, depth int) []string {
			if e == nil || depth > 8 {
				return nil
			}
			switch node := e.(type) {
			case *ast.Ident:
				return vector(vectors[node.Name], depth+1)
			case *ast.CompositeLit:
				var argv []string
				for _, elem := range node.Elts {
					argv = append(argv, word(elem))
				}
				return argv
			case *ast.CallExpr:
				switch {
				case calls(node, "gitCommand"):
					return []string{"bashy", "git"}
				case calls(node, "append") && len(node.Args) > 0:
					argv := vector(node.Args[0], depth+1)
					rest := node.Args[1:]
					if node.Ellipsis.IsValid() && len(rest) > 0 {
						// append(base, more...) splices another vector.
						argv = append(argv, vector(rest[len(rest)-1], depth+1)...)
						rest = rest[:len(rest)-1]
					}
					for _, elem := range rest {
						argv = append(argv, word(elem))
					}
					return argv
				}
			}
			return nil
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			index, direct := 0, false
			switch target := call.Fun.(type) {
			case *ast.Ident:
				if target.Name != "output" && target.Name != "command" {
					return true
				}
			case *ast.SelectorExpr:
				pkg, _ := target.X.(*ast.Ident)
				switch {
				case target.Sel.Name == "Run":
					index = 1 // stage label precedes argv
				case pkg != nil && pkg.Name == "exec" && (target.Sel.Name == "Command" || target.Sel.Name == "CommandContext"):
					direct = true
					if target.Sel.Name == "CommandContext" {
						index = 1
					}
				default:
					return true
				}
			default:
				return true
			}
			if index >= len(call.Args) {
				return true // cmd.Run() and friends start nothing new
			}
			arg := call.Args[index]
			where := fmt.Sprintf("%s:%d", name, line(arg))
			var argv []string
			if direct {
				if indexed, ok := arg.(*ast.IndexExpr); ok {
					// exec.Command(argv[0], argv[1:]...)
					arg = indexed.X
					argv = vector(arg, 0)
				} else {
					for _, elem := range call.Args[index:] {
						argv = append(argv, word(elem))
					}
				}
			} else {
				argv = vector(arg, 0)
			}
			if len(argv) == 0 {
				// A wrapper's own parameter is the list gathered at its callers.
				if id, ok := arg.(*ast.Ident); !ok || !forwarded[id.Name] || vectors[id.Name] != nil {
					i.errors = append(i.errors, fmt.Errorf("%s: cannot resolve command argv", where))
				}
				return true
			}
			i.add(where, "image", argv)
			return true
		})
	}
}

func (c invocation) command() (name string, routes []string, args []string) {
	name, args = c.argv[0], c.argv[1:]
	switch name {
	case "$BASHY_EXE", "$BASHY", "$runner_bin", "$bashy_bin", "$artifact", "/bashy":
		name = "bashy"
	case "$oci":
		name = "oci"
	case "$pkglist":
		name = "pkglist"
	case "$cosign":
		name = "cosign"
	case "$bin":
		name = "go-tool-output"
	case "$cmd_str", "$user_cmd", "$@":
		name = "shell-argv"
	case "$preflight":
		name = "bashy-build-preflight"
	}
	if name == "bashy" && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	name = path.Base(name)
	if name == "git" || name == "oci" || name == "release" || name == "self" || name == "go" || name == "zig" || name == "nfpm" || name == "cosign" || name == "meet" {
		for j := 0; j < len(args); j++ {
			arg := args[j]
			if arg == "-C" {
				j++
				continue
			}
			if strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "$") || strings.Contains(arg, " ") {
				continue
			}
			routes = append(routes, arg)
			if (name != "oci" || (arg != "image" && arg != "volume")) && (name != "self" || arg != "oci") && (name != "go" || arg != "mod") {
				break
			}
		}
	}
	if name == "go" && len(routes) > 0 && routes[0] == "run" {
		for j, arg := range args {
			if strings.HasSuffix(arg, ".go") || strings.HasPrefix(arg, "./") || strings.HasPrefix(arg, "$root/") {
				args = args[:j]
				break
			}
		}
	}
	if name == "oci" && len(routes) > 0 && routes[0] == "run" {
		for j, arg := range args {
			if arg == "$ref" || strings.HasSuffix(arg, "@$image_digest") {
				args = args[:j]
				break
			}
		}
	}
	return name, routes, args
}
