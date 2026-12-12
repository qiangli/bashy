package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars"
	"github.com/qiangli/bash/syntax"
)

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
	files, err := filepath.Glob(filepath.Join(candidate, "scripts", "dist*.py"))
	if err != nil || len(files) == 0 {
		inv.errors = append(inv.errors, fmt.Errorf("no scripts/dist*.py to inventory"))
	}
	for _, file := range files {
		name := "scripts/" + filepath.Base(file)
		inv.python(name, []byte(read(candidate, name)))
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
		if name == "scripts/dist.sh" && argv[0] == "python3" {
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

func (i *inventory) python(name string, src []byte) {
	lang := grammars.PythonLanguage()
	parser := gotreesitter.NewParser(lang)
	tree, err := parser.Parse(src)
	if err != nil {
		i.errors = append(i.errors, fmt.Errorf("%s: %w", name, err))
		return
	}
	defer tree.Release()
	root := tree.RootNode()
	if root.HasError() {
		i.errors = append(i.errors, fmt.Errorf("%s: Python syntax error", name))
		return
	}
	walk := func(node *gotreesitter.Node, visit func(*gotreesitter.Node)) {
		var descend func(*gotreesitter.Node)
		descend = func(n *gotreesitter.Node) {
			visit(n)
			for index := 0; index < n.NamedChildCount(); index++ {
				descend(n.NamedChild(index))
			}
		}
		descend(node)
	}
	content := func(n *gotreesitter.Node) string {
		return string(src[n.StartByte():n.EndByte()])
	}
	vectors := map[string]*gotreesitter.Node{}
	walk(root, func(n *gotreesitter.Node) {
		if n.Type(lang) != "assignment" {
			return
		}
		left, right := n.ChildByFieldName("left", lang), n.ChildByFieldName("right", lang)
		if left != nil && right != nil && right.Type(lang) == "list" {
			vectors[content(left)] = right
		}
		if left != nil && right != nil && content(left) == "GIT_SHIM" && right.Type(lang) == "string" {
			// This literal is formatted with str.format before being written.
			script := strings.TrimSuffix(strings.TrimPrefix(content(right), "\"\"\""), "\"\"\"")
			script = strings.NewReplacer("{{", "{", "}}", "}", "{exe}", "bashy").Replace(script)
			i.shell(name, "image", script, int(right.StartPoint().Row)+1)
		}
	})
	var vector func(*gotreesitter.Node, int) []string
	vector = func(n *gotreesitter.Node, depth int) []string {
		if n == nil || depth > 8 {
			return nil
		}
		if n.Type(lang) != "list" {
			return vector(vectors[content(n)], depth+1)
		}
		var argv []string
		for index := 0; index < n.NamedChildCount(); index++ {
			elem := n.NamedChild(index)
			raw := content(elem)
			switch {
			case elem.Type(lang) == "list_splat":
				argv = append(argv, vector(vectors[strings.TrimPrefix(raw, "*")], depth+1)...)
			case raw == "BASHY_EXE":
				argv = append(argv, "bashy")
			case raw == "str(nfpm)":
				argv = append(argv, "nfpm")
			case elem.Type(lang) == "string":
				argv = append(argv, strings.Trim(raw, "\"'"))
			default:
				argv = append(argv, "$value")
			}
		}
		return argv
	}
	walk(root, func(n *gotreesitter.Node) {
		if n.Type(lang) != "call" {
			return
		}
		fn, args := n.ChildByFieldName("function", lang), n.ChildByFieldName("arguments", lang)
		if fn == nil || args == nil {
			return
		}
		index := 0
		switch content(fn) {
		case "subprocess.run", "subprocess.Popen", "subprocess.call", "subprocess.check_call", "subprocess.check_output",
			"subprocess.getoutput", "subprocess.getstatusoutput", "os.system", "os.popen":
		case "self.run", "dist.run", "run":
			index = 1 // stage label precedes argv
		default:
			return
		}
		if index >= args.NamedChildCount() {
			return
		}
		arg := args.NamedChild(index)
		if arg.Type(lang) == "keyword_argument" {
			arg = arg.ChildByFieldName("value", lang)
			if arg == nil {
				return
			}
		}
		if arg.Type(lang) == "string" && !strings.HasPrefix(content(arg), "f") {
			i.shell(name, "image", strings.Trim(content(arg), "\"'"), int(arg.StartPoint().Row)+1)
			return
		}
		where := fmt.Sprintf("%s:%d", name, int(arg.StartPoint().Row)+1)
		argv := vector(arg, 0)
		if len(argv) == 0 {
			// Popen in Dist.run receives the lists gathered at its callers.
			if content(fn) != "subprocess.Popen" || content(arg) != "command" {
				i.errors = append(i.errors, fmt.Errorf("%s: cannot resolve subprocess argv %s", where, content(arg)))
			}
		} else {
			i.add(where, "image", argv)
		}
	})
}

var option = regexp.MustCompile(`^--?[a-zA-Z0-9][a-zA-Z0-9_-]*`)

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
