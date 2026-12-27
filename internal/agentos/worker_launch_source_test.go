package agentos

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

func TestWorkerLaunchAdaptersUseSharedPolicy(t *testing.T) {
	for _, tc := range []struct {
		file, function, shared string
	}{
		{"toolshortcut.go", "dispatchToolShortcut", "RunVendor"},
		{"../../custom/internal/toolshortcut/toolshortcut.go", "DispatchToolShortcut", "RunVendor"},
		{"sprint_owner.go", "launchSprintOwnerForeman", "ManagedSprintOwnerEnv"},
		{"../../yoke/sprint/sprint_owner.go", "launchSprintOwnerForeman", "ManagedSprintOwnerEnv"},
	} {
		f, err := parser.ParseFile(token.NewFileSet(), tc.file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != tc.function {
				continue
			}
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				if call, ok := node.(*ast.CallExpr); ok {
					switch target := call.Fun.(type) {
					case *ast.Ident:
						found = found || target.Name == tc.shared
					case *ast.SelectorExpr:
						found = found || target.Sel.Name == tc.shared
					}
				}
				return true
			})
		}
		if !found {
			t.Errorf("%s: %s must call %s", tc.file, tc.function, tc.shared)
		}
	}
}
