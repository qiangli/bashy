package agentos

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestClaimShellDirectoryWithoutShellCommand(t *testing.T) {
	lastKnown := filepath.Join(t.TempDir(), "gone")
	if err := os.Mkdir(lastKnown, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(lastKnown); err != nil {
		t.Fatal(err)
	}
	call := &nativeDecoratorCall{
		Directory: func() string { return lastKnown },
		Run:       func(context.Context, string, map[string]string) int { panic("shell command executed") },
	}
	got, err := claimShellDirectory(call)
	if err != nil || got != lastKnown {
		t.Fatalf("directory = %q, %v; want last known %q", got, err, lastKnown)
	}
}
