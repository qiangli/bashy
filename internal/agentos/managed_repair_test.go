//go:build !windows

package agentos

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/binmgr"
	"github.com/qiangli/yoke/pkg/chat"
	"github.com/qiangli/yoke/pkg/cligw"
	"github.com/qiangli/yoke/pkg/feedback"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/fleet/fleettest"
)

type releaseTransport struct{ server string }

func (r releaseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	local, err := http.NewRequestWithContext(req.Context(), http.MethodGet, r.server+req.URL.Path, nil)
	if err != nil {
		return nil, err
	}
	return http.DefaultTransport.RoundTrip(local)
}

func repairFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0700); err != nil {
		t.Fatal(err)
	}
}

// Run the actual fix command in the child launched by chat. A scripted
// delegate acts on the repair brief and probes only the managed binary.
func TestRepairChild(t *testing.T) {
	if os.Getenv("REPAIR_SERVER") == "" {
		return
	}
	args := os.Args
	for len(args) > 0 && args[0] != "--" {
		args = args[1:]
	}
	if len(args) < 3 {
		t.Fatal(args)
	}
	args = args[1:]
	switch args[0] {
	case "fix":
		cmd := fixCommand(func(_ context.Context, name string) error {
			if name != "helper" {
				return errors.New("not the helper")
			}
			return nil
		}, func(context.Context) []cligw.Agent { return []cligw.Agent{{Name: "helper"}} })
		cmd.SetArgs(args[1:])
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
	case "delegate":
		if len(args) != 4 || args[1] != "helper" || args[2] != "--no-yolo" || !strings.Contains(args[3], "tool upgrade") || !strings.Contains(args[3], "0.171.0") || !strings.Contains(args[3], "Exit status: 37") {
			t.Fatal(args)
		}
		http.DefaultClient.Transport = releaseTransport{os.Getenv("REPAIR_SERVER")}
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		probe := func(ctx context.Context, _ string, _ time.Duration) (string, string, bool) {
			tool, _ := fleet.New().Tool("codex")
			p, err := fleet.ManagedBinaryPath(tool)
			if err != nil {
				t.Fatal(err)
			}
			out, err := exec.CommandContext(ctx, p, "--version").Output()
			return "ok", string(out), err == nil && strings.TrimSpace(string(out)) == "0.177.4"
		}
		result, err := fleet.UpgradeManagedTool(ctx, "codex", "", false, fleet.WithLiveProbe(probe), fleet.WithUpgradeApproval(ask.RequestUpgrade), fleet.WithUpgradeFeedback(func(verb string, argv []string, code int, class, cause string) {
			feedback.Capture(nil, verb, argv, code, class, cause)
		}))
		if os.Getenv("REPAIR_OWNER") == "yes" {
			if err == nil || ctx.Err() == nil {
				t.Fatal("expected pending owner decision", err)
			}
		} else if err != nil || !result.Upgraded {
			t.Fatal(result, err)
		}
		repairFile(t, filepath.Join(os.Getenv("BASHY_HOME"), "delegated"), args[1])
	default:
		t.Fatal(args)
	}
}

func TestFailedManagedSessionRepair(t *testing.T) {
	for _, owner := range []string{"no", "yes"} {
		t.Run("owner-"+owner, func(t *testing.T) {
			home := chatTestHome(t)
			root := fleettest.Ring(t)
			for k, v := range map[string]string{"HOME": home, "BASHY_HOME": home, "BASHY_ROOM_DIR": home + "/room", ask.DirEnv: home + "/ask", "BASHY_STEWARD_DIR": home + "/steward", "BASHY_BIN_CACHE": home + "/bin", "BASHY_AGENT": "fixer", "BASHY_PRINCIPAL": "person", "BASHY_FIX": "on", "BASHY_FEEDBACK": "on", "BASHY_CHAT_INBOX": "off", "BASHY_FORCE_AGENT_SHELL": "0", "BASHY_TOOL_BINARY_CODEX": "", "BASHY_OFFLINE": "0", "BASHY_SPRINT": "", "WEAVE_STORY": "", "WEAVE_AGENT": "", "BASHY_INSTANCE": "", "REPAIR_OWNER": owner, "GITHUB_TOKEN": "", "GH_TOKEN": ""} {
				t.Setenv(k, v)
			}
			repairFile(t, home+"/team/roles.json", `{"roles":{"release:host":{"label":"release:host","reports_to":"steward","holder":"release-agent","scope":"host","decides":{"kinds":["upgrade"]}}}}`)
			if owner == "yes" {
				repairFile(t, home+"/approve-rules.yaml", "rules:\n  - id: ask-me\n    match: {kind: upgrade}\n    allow: owner\n")
			}
			overlay := filepath.Join(root, "tools", "codex.yaml")
			repairFile(t, overlay, "name: codex\noverlay: true\ncli:\n  managed:\n    version: 0.171.0\n")
			tool, ok := fleet.New().Tool("codex")
			if !ok || tool.CLI.Managed.Version != "0.171.0" {
				t.Fatal("missing old pin")
			}
			old, err := fleet.ManagedBinaryPath(tool)
			if err != nil {
				t.Fatal(err)
			}
			repairFile(t, old, "#!/bin/sh\necho 'model is not supported'\nexit 37\n")
			repairFile(t, home+"/bin/codex/0.171.0/.binmgr-tree-complete", "ok")
			var archive bytes.Buffer
			gz := gzip.NewWriter(&archive)
			tw := tar.NewWriter(gz)
			script := "#!/bin/sh\necho 0.177.4\n"
			if err := tw.WriteHeader(&tar.Header{Name: "bin/codex", Mode: 0755, Size: int64(len(script))}); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write([]byte(script)); err != nil {
				t.Fatal(err)
			}
			if err := tw.Close(); err != nil {
				t.Fatal(err)
			}
			if err := gz.Close(); err != nil {
				t.Fatal(err)
			}
			asset := filepath.Base(tool.CLI.Managed.Assets[binmgr.Platform()].URL)
			digest := fmt.Sprintf("%x", sha256.Sum256(archive.Bytes()))
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch filepath.Base(r.URL.Path) {
				case "latest":
					fmt.Fprintf(w, `{"tag_name":"rust-v0.177.4","assets":[{"name":%q,"browser_download_url":"https://github.com/openai/codex/releases/download/rust-v0.177.4/%s"}]}`, asset, asset)
				case "codex-package_SHA256SUMS":
					fmt.Fprintf(w, "%s  %s\n", digest, asset)
				case asset:
					w.Write(archive.Bytes())
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			t.Setenv("REPAIR_SERVER", server.URL)
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("REPAIR_EXE", exe)
			t.Setenv("BASHY_SELF", home+"/bashy")
			repairFile(t, home+"/bashy", `#!/bin/sh
case "$1" in
resources|otel) echo '{}';;
*) exec "$REPAIR_EXE" -test.run '^TestRepairChild$' -- "$@";;
esac
`)
			cmd := chat.NewChatCmd()
			cmd.SetArgs([]string{"-i", "--agent", "codex", "--cwd", home})
			var status bytes.Buffer
			cmd.SetErr(&status)
			cmd.SetOut(&status)
			if err := cmd.Execute(); chat.ExitCode(err) != 37 {
				t.Fatalf("exit %v: %s", err, &status)
			}
			if _, err := os.Stat(home + "/delegated"); err != nil {
				t.Fatalf("missing handoff: %s", &status)
			}
			needs, err := ask.ListApprovals()
			if err != nil || len(needs) != 1 {
				t.Fatal(needs, err)
			}
			d, answered := ask.LoadDecision(needs[0].ID)
			body, err := os.ReadFile(overlay)
			if err != nil {
				t.Fatal(err)
			}
			if owner == "yes" {
				if answered || needs[0].Approval.Need.CurrentLink != "owner" || !bytes.Contains(body, []byte("0.171.0")) {
					t.Fatal("owner gate bypassed", d, string(body))
				}
			} else if !answered || !d.Allowed() || d.By != "release-agent" || d.RuleID != "default-upgrade-verified-checksum" || !bytes.Contains(body, []byte(digest)) {
				t.Fatal("missing approval or digest", d, string(body))
			}
			if _, err := os.Stat(old); err != nil {
				t.Fatal(err)
			}
			records, err := filepath.Glob(home + "/feedback/outbox/*.json")
			want := 2
			if owner == "yes" {
				want = 1
			}
			if err != nil || len(records) != want {
				t.Fatal("feedback", records, err)
			}
		})
	}
}
