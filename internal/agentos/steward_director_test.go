package agentos

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/atlas"
)

func TestStewardScheduleRunsDirectorPassAndReportsRefusal(t *testing.T) {
	old := runDirectorInboxPass
	t.Cleanup(func() { runDirectorInboxPass = old })
	var gotReader string
	runDirectorInboxPass = func(_ context.Context, reader string) (string, error) {
		gotReader = reader
		return "director ignored chat-circle from outsider@contact: director: [sender-not-circle-member] outsider is not a member; run `bashy contacts sync`\n", nil
	}
	var out bytes.Buffer
	pollDirectorInbox(t.Context(), &out, "seat-holder")
	if gotReader != "seat-holder" {
		t.Fatalf("director reader = %q", gotReader)
	}
	for _, want := range []string{"ignored chat-circle", "sender-not-circle-member", "bashy contacts sync"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("director report %q lacks %q", out.String(), want)
		}
	}
}

func TestDirectorIsSameNamedCLIAndMCPSchema(t *testing.T) {
	entry, ok := atlas.Lookup("director")
	if !ok {
		t.Fatal("director has no atlas entry for MCP projection")
	}
	old := mcpVerbExec
	t.Cleanup(func() { mcpVerbExec = old })
	var got []string
	mcpVerbExec = func(_ context.Context, argv []string, _, _ string) (string, string, int) {
		got = append([]string(nil), argv...)
		return "", "", 0
	}
	tool := mcpVerbCommand("director", entry)
	if _, _, code := tool.Run(t.Context(), []string{"--harness", "codex", "--model", "director-small"}, "", ""); code != 0 {
		t.Fatalf("director MCP code = %d", code)
	}
	want := []string{bashySelfPath(), "director", "--harness", "codex", "--model", "director-small"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("director MCP argv = %#v, want %#v", got, want)
	}
}

func TestDirectorScheduleReportsAdapterFailure(t *testing.T) {
	old := runDirectorInboxPass
	t.Cleanup(func() { runDirectorInboxPass = old })
	runDirectorInboxPass = func(context.Context, string) (string, error) {
		return "director: [config-invalid] broken; run `bashy director --harness NAME --model MODEL`\n", errors.New("exit status 1")
	}
	var out bytes.Buffer
	pollDirectorInbox(t.Context(), &out, "seat-holder")
	if !strings.Contains(out.String(), "director inbox pass failed: exit status 1") {
		t.Fatalf("adapter failure report = %q", out.String())
	}
}
