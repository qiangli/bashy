package agentos

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/todo"
)

// S885.1 (2): another owner's personal todo list, which `todo --user` cannot
// address, made the supervise duty fail at board load on every run.
func TestSupervisionBoardToleratesUnreachablePersonalList(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "BASHY_HOME"} {
		t.Setenv(key, home)
	}
	for _, key := range []string{"BASHY_SPRINT_DIR", "BASHY_COORD_DIR", "BASHY_ROOM_DIR", "BASHY_TODO_DIR", ask.DirEnv} {
		t.Setenv(key, filepath.Join(home, key))
	}
	t.Chdir(t.TempDir())
	store, err := todo.UserStore(todo.DefaultOwner)
	if err != nil {
		t.Fatal(err)
	}
	it, err := todo.Add(store, "steward work", "", "p1", nil, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(os.Getenv("BASHY_TODO_DIR"), "someone-else"), 0o700); err != nil {
		t.Fatal(err)
	}
	var warn bytes.Buffer
	items, err := supervisionBoard(t.Context(), &warn)
	if err != nil {
		t.Fatalf("supervisionBoard failed on a partial read: %v", err)
	}
	found := false
	for _, item := range items {
		found = found || item.Item == "todo:"+it.ID
	}
	if !found {
		t.Fatalf("readable store's todo %s missing from %+v", it.ID, items)
	}
	if !strings.Contains(warn.String(), "user someone-else") {
		t.Fatalf("partial read not reported: %q", warn.String())
	}
}
