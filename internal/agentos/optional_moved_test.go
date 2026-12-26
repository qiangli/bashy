package agentos

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestOptionalHelpFindsAllMovedVerbs(t *testing.T) {
	mustInclude := []string{
		"karmadactl", "kcat", "mongosh", "mosquitto", "rabbitmqadmin",
		"valkey-cli", "twilio", "snow", "sf", "m365", "gam",
	}
	seen := map[string]bool{}
	for name, fe := range adaptedVerbs {
		if fe[0] != "optional" {
			continue
		}
		seen[name] = true
		var buf bytes.Buffer
		printOptionalCommandHelp(&buf, name, fe[1])
		out := buf.String()
		if !strings.Contains(out, "dhnt/optional") || !strings.Contains(out, "optional/"+fe[1]) {
			t.Errorf("help for %q missing dhnt/optional source info: %q", name, out)
		}
	}
	for _, name := range mustInclude {
		if !seen[name] {
			t.Errorf("adaptedVerbs missing expected optional verb %q", name)
		}
	}
}

func TestOptionalMissingPathExplainsWhereItMoved(t *testing.T) {
	emptyRoot := t.TempDir()
	t.Setenv(adaptersRootEnv, emptyRoot)
	// Point BASHY_SELF at nothing so only the missing-adapter path runs;
	// force a non-linked call path by checking resolveAdapterScript directly
	// and invoking runCommandAdapter with a synthetic unlinked optional entry.
	if p := resolveAdapterScript("optional", "kcat"); p != "" {
		t.Fatalf("resolveAdapterScript(optional, kcat) = %q in empty root, want empty", p)
	}
	origStderr := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	code := runCommandAdapter("optional", "kcat", "kcat", []string{"--help"})
	_ = w.Close()
	os.Stderr = origStderr
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	_ = r.Close()
	if code == 0 {
		t.Fatalf("runCommandAdapter(optional, kcat) exited 0 with empty root; want non-zero")
	}
	msg := buf.String()
	if !strings.Contains(msg, "kcat") || !strings.Contains(msg, adaptersRootEnv) {
		t.Fatalf("missing-adapter message = %q; want kcat and %s", msg, adaptersRootEnv)
	}
}
