package today

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/webconsole"
)

type todayWishAgent struct{}

func (todayWishAgent) Delegate(_ context.Context, req shape.DelegateRequest) (shape.DelegateResult, error) {
	return shape.DelegateResult{Agent: "fixture"}, os.WriteFile(
		filepath.Join(req.Dir, "cmd", "server", "view.json"), []byte(`{"heading":"My morning"}`), 0600)
}

func TestTodayWishKeepsTeamCopy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("BASHY_HOME", home)
	caller := shape.Caller{Principal: "alice", Actor: "alice", RepresentedUser: "alice"}
	opts := shape.Options{Home: home, Delegate: todayWishAgent{}}
	add := func(name string) shape.Service {
		t.Helper()
		plain := t.TempDir()
		for _, file := range []string{"shaped.json", "site.json", "app.mod", "cmd/server/main.go", "cmd/server/index.html", "cmd/server/view.json"} {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(plain, file)
			if file == "app.mod" {
				dest = filepath.Join(plain, "go.mod")
			}
			if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dest, data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		root := filepath.Join(home, "registry")
		for _, cmd := range fleet.NewAppCmds(fleet.WithRoot(root), fleet.WithAppValidate(webconsole.ValidateRegisteredApp)) {
			if cmd.Name() != "add" {
				continue
			}
			cmd.SetOut(io.Discard)
			cmd.SetArgs([]string{name, "--type", "shaped", "--source", plain})
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			app, ok := fleet.New(fleet.WithRoot(root)).App(name)
			if !ok {
				t.Fatal("missing app registration")
			}
			return shape.Service{App: shape.App{Name: name, SourceDir: app.Source}, Options: opts}
		}
		t.Fatal("missing app add command")
		return shape.Service{}
	}
	personal, team := add("today"), add("crew")
	before, err := team.Status(t.Context(), caller)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := webconsole.LocalShapeWish(t.Context(), personal.App, caller, opts,
		shape.Wish{Request: "Give my Today the heading My morning"})
	if err != nil {
		t.Fatal(err)
	}
	diff, err := personal.Diff(t.Context(), caller, candidate.ID)
	if err != nil || candidate.Status != shape.Ready || !strings.Contains(diff, "My morning") {
		t.Fatalf("personal candidate = %s, diff = %q, error = %v", candidate.Status, diff, err)
	}
	after, err := team.Status(t.Context(), caller)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("team revision changed: before=%+v after=%+v error=%v", before, after, err)
	}
	data, err := os.ReadFile(filepath.Join(team.App.SourceDir, "cmd", "server", "view.json"))
	if err != nil || strings.TrimSpace(string(data)) != "{}" {
		t.Fatalf("team view changed: %s, %v", data, err)
	}
}
