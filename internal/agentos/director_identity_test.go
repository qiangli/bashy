package agentos

import (
	"context"
	"github.com/qiangli/yoke/pkg/atlas"
	"reflect"
	"strings"
	"testing"
)

func TestDirectorMCPIdentityArgument(t *testing.T) {
	entry, ok := atlas.Lookup("director")
	if !ok {
		t.Fatal("director missing")
	}
	tool := mcpVerbCommand("director", entry)
	if !strings.Contains(tool.Usage, "--identity") {
		t.Fatalf("identity absent from MCP schema: %s", tool.Usage)
	}
	old := mcpVerbExec
	t.Cleanup(func() { mcpVerbExec = old })
	var got []string
	mcpVerbExec = func(_ context.Context, argv []string, _, _ string) (string, string, int) {
		got = argv
		return "", "", 0
	}
	args := []string{"--identity", "genie", "--json"}
	if _, _, code := tool.Run(t.Context(), args, "", ""); code != 0 {
		t.Fatalf("exit %d", code)
	}
	want := append([]string{bashySelfPath(), "director"}, args...)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("argv=%v want=%v", got, want)
	}
}
