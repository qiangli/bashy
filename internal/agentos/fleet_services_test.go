// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/fleet"
)

func mustFleetServicesDir(t *testing.T) string {
	t.Helper()
	servicesDir := filepath.Join("testdata", "fleet", "services")
	if fi, err := os.Stat(servicesDir); err != nil || !fi.IsDir() {
		t.Fatalf("testdata/fleet/services dir not found at %s: %v", servicesDir, err)
	}
	return servicesDir
}

// TestFleetServicesYAMLHeadersAndSecretsGuard asserts:
// - Every services/*.yaml header comment has `# status:`, `# add:`, `# source:` lines.
// - Both record the verified monitor and paired mesh gate.
// - No host paths or secret tokens are leaked.
func TestFleetServicesYAMLHeadersAndSecretsGuard(t *testing.T) {
	servicesDir := mustFleetServicesDir(t)
	files, err := filepath.Glob(filepath.Join(servicesDir, "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no service files found under %s: %v", servicesDir, err)
	}
	if len(files) != 1 {
		t.Errorf("expected 1 service fixture file, found %d", len(files))
	}

	reUsers := regexp.MustCompile(`/Users/`)
	reLocal := regexp.MustCompile(`\b[a-zA-Z0-9_\-\.]+\.local\b`)
	reSKToken := regexp.MustCompile(`\bsk-[a-zA-Z0-9_-]{10,}`)

	for _, f := range files {
		base := filepath.Base(f)
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("%s: read file: %v", base, err)
		}
		content := string(data)
		if !strings.Contains(content, "# status:") {
			t.Errorf("%s: missing `# status:` line in header comment", base)
		}
		if !strings.Contains(content, "# add:") {
			t.Errorf("%s: missing `# add:` line in header comment", base)
		}
		if !strings.Contains(content, "# source:") {
			t.Errorf("%s: missing `# source:` line in header comment", base)
		}
		if !strings.Contains(content, "# status:  verified") {
			t.Errorf("%s: status must record the verified live gate", base)
		}
		if match := reUsers.FindString(content); match != "" {
			t.Errorf("%s: contains real path pattern %q", base, match)
		}
		if match := reLocal.FindString(content); match != "" {
			t.Errorf("%s: contains .local hostname %q", base, match)
		}
		if match := reSKToken.FindString(content); match != "" {
			t.Errorf("%s: contains API key token pattern %q", base, match)
		}
	}
}

// TestFleetServicesParseAndValidate verifies that both third-party service recipes
// parse cleanly via fleet.ParseService and pass fleet.Service.Validate().
func TestFleetServicesParseAndValidate(t *testing.T) {
	servicesDir := mustFleetServicesDir(t)
	files, err := filepath.Glob(filepath.Join(servicesDir, "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no service files found: %v", err)
	}

	for _, f := range files {
		base := filepath.Base(f)
		name := strings.TrimSuffix(base, ".yaml")
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("%s: read: %v", base, err)
		}
		svc, err := fleet.ParseService(name, data, nil)
		if err != nil {
			t.Fatalf("%s: ParseService failed: %v", base, err)
		}
		if err := svc.Validate(); err != nil {
			t.Errorf("%s: Validate failed: %v", base, err)
		}
		if svc.Name != name {
			t.Errorf("%s: Name = %q, want %q", base, svc.Name, name)
		}
		if svc.Kind != fleet.KindService {
			t.Errorf("%s: Kind = %q, want %q", base, svc.Kind, fleet.KindService)
		}
		if svc.ProviderName() != fleet.ServiceProviderProcess {
			t.Errorf("%s: Provider = %q, want %q", base, svc.ProviderName(), fleet.ServiceProviderProcess)
		}
	}
}

// TestFleetServicesOfflineRegistryLifecycle exercises service add, show, enable,
// disable and rm in an isolated store without needing a live supervisor.
func TestFleetServicesOfflineRegistryLifecycle(t *testing.T) {
	servicesDir := mustFleetServicesDir(t)
	files, err := filepath.Glob(filepath.Join(servicesDir, "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no service files: %v", err)
	}

	for _, f := range files {
		base := filepath.Base(f)
		name := strings.TrimSuffix(base, ".yaml")
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("BASHY_HOME", home)
			t.Setenv("BASHY_SERVICES_DIR", filepath.Join(home, "services"))
			t.Setenv("BASHY_SERVICES_PATH", "")

			// 1. Add unit
			addOut := svcRun(t, "add", "-f", f)
			if !strings.Contains(addOut, name) {
				t.Errorf("add output %q did not mention %q", addOut, name)
			}

			// 2. Show --json round-trip
			showJSON := svcRun(t, "show", "--json", name)
			var showObj map[string]any
			if err := json.Unmarshal([]byte(showJSON), &showObj); err != nil {
				t.Fatalf("show --json invalid: %v\n%s", err, showJSON)
			}
			if showObj["name"] != name {
				t.Errorf("show name = %v, want %q", showObj["name"], name)
			}

			// 3. Enable unit (desired state)
			svcRun(t, "enable", name)
			cat := fleet.New()
			s, ok := cat.Service(name)
			if !ok {
				t.Fatalf("service %s not found in catalog after enable", name)
			}
			if !s.Enabled {
				t.Errorf("service %s Enabled = false after enable", name)
			}

			// 4. Disable unit
			svcRun(t, "disable", name)
			cat = fleet.New()
			s, ok = cat.Service(name)
			if !ok || s.Enabled {
				t.Errorf("service %s Enabled = %v after disable, want false", name, s.Enabled)
			}

			// 5. Remove unit
			svcRun(t, "rm", name)
			cat = fleet.New()
			if _, ok := cat.Service(name); ok {
				t.Errorf("service %s still in catalog after rm", name)
			}
		})
	}
}
