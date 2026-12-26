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
		if !strings.Contains(out, "dhnt/optional") || !strings.Contains(out, "bashy git clone https://github.com/dhnt/optional") {
			t.Errorf("help for %q missing dhnt/optional clone info: %q", name, out)
		}
	}
	for _, name := range mustInclude {
		if !seen[name] {
			t.Errorf("adaptedVerbs missing expected optional verb %q", name)
		}
	}
}

func TestLegacyOptionalScriptPathExplainsWhereItMoved(t *testing.T) {
	for _, p := range []string{"optional/kcat/kcat.bsh", "/no/such/dir/optional/jq/jq.bsh"} {
		name, ok := missingLegacyOptionalScript(p)
		if !ok || name == "" {
			t.Errorf("missingLegacyOptionalScript(%q) = (%q, %v), want matched", p, name, ok)
		}
	}
	if name, ok := missingLegacyOptionalScript("yoke/podman/podman.bsh"); ok {
		t.Errorf("missingLegacyOptionalScript(yoke/podman/podman.bsh) = (%q, true), want false", name)
	}
	if name, ok := missingLegacyOptionalScript("optional/not-a-tool/not-a-tool.bsh"); ok {
		t.Errorf("missingLegacyOptionalScript(unknown) = (%q, true), want false", name)
	}
}

func TestOptionalFallsBackToLinkedCopyWithAdaptersRoot(t *testing.T) {
	emptyRoot := t.TempDir()
	t.Setenv(adaptersRootEnv, emptyRoot)
	// yoke/ still strictly obeys BASHY_ADAPTERS_ROOT.
	origStderr := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	code := runCommandAdapter("yoke", "podman", "podman", []string{"--help"})
	_ = w.Close()
	os.Stderr = origStderr
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	_ = r.Close()
	if code == 0 {
		t.Fatalf("yoke/podman must stay strict under empty %s", adaptersRootEnv)
	}
	if !strings.Contains(buf.String(), adaptersRootEnv) {
		t.Fatalf("yoke/podman stderr = %q, want %s", buf.String(), adaptersRootEnv)
	}
	// optional/ falls back to linked copy when absent under BASHY_ADAPTERS_ROOT.
	if p := resolveAdapterScript("optional", "kcat"); p != "" {
		t.Fatalf("resolveAdapterScript(optional, kcat) = %q in empty root, want empty", p)
	}
}
