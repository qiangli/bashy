// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/fleet"
)

const appsFixtureAddress = "https://calendar.example/"

// appsDoorFixture replaces machine reads and site attach. Approval uses the
// real command and persists to the same ask store as ApplyRemote.
func appsDoorFixture(args []string) int {
	switch args[0] {
	case "approve":
		cmd := ask.NewApproveCmd()
		cmd.SetArgs(args[1:])
		if err := cmd.Execute(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	case "site":
		if len(args) < 4 || args[1] != "attach" || args[2] != appsFixtureAddress {
			return 2
		}
		identity := os.Getenv("BASHY_TEST_APPS_SITE_IDENTITY")
		if !slices.Contains(args, "--dry-run") {
			f, err := os.OpenFile(os.Getenv("BASHY_TEST_APPS_DOORS"), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			_, err = fmt.Fprintln(f, identity)
			closeErr := f.Close()
			if err != nil || closeErr != nil {
				fmt.Fprintln(os.Stderr, err, closeErr)
				return 1
			}
		}
		fmt.Printf(`{"skill":{"name":"fixture-calendar","identity":%q},"kb":"fixture-calendar"}`+"\n", identity)
	case "inventory":
		fmt.Println(`{"rows":[]}`)
	case "commands":
		fmt.Println(`{"items":[]}`)
	case "secret":
		// No saved secrets.
	default:
		return 2
	}
	return 0
}

func useAppsDoorFixture(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "attachments")
	t.Setenv("APPS_BASHY_BIN", exe)
	t.Setenv("BASHY_TEST_APPS_DOORS", log)
	return log
}

func TestAppsAddGatewayRemoteApproval(t *testing.T) {
	isolateEmbeddedGoAdapter(t)
	attachments := useAppsDoorFixture(t)
	t.Setenv("BASHY_ASK_DIR", t.TempDir())
	t.Setenv("BASHY_ASK_NO_SOCKET", "1")
	t.Setenv("BASHY_ROOM_DIR", t.TempDir())
	t.Setenv("BASHY_PRINCIPAL", "fixture")
	for _, key := range fleet.MarkerEnvs() {
		t.Setenv(key, "")
	}

	catalog := filepath.Join(os.Getenv("BASHY_HOME"), "apps", "catalog")
	if err := os.MkdirAll(catalog, 0700); err != nil {
		t.Fatal(err)
	}
	today := time.Now().UTC()
	verified := today.Format(time.DateOnly)
	record := fmt.Sprintf(`{"schema":"bashy-app-records-v1","records":[{
		"name":"Fixture Calendar","url":%[1]q,"publisher":"calendar.example",
		"verified":%[2]q,"expires":%[3]q,"evidence":[
			{"field":"publisher","value":"calendar.example","source":%[1]q,"date":%[2]q},
			{"field":"site_description","value":{"address":%[1]q},"source":%[1]q,"date":%[2]q},
			{"field":"terms","value":{"route":"site","allows":true},"source":%[1]q,"date":%[2]q}
		]}]}`, appsFixtureAddress, verified, today.AddDate(0, 0, 30).Format(time.DateOnly))
	if err := os.WriteFile(filepath.Join(catalog, "fixture.json"), []byte(record), 0600); err != nil {
		t.Fatal(err)
	}

	add := func(wantStatus string, wantExit int) (approvalID, digest string) {
		t.Helper()
		stdout, stderr, exit := captureCommandAdapterRun(t, "examples", "apps", "apps",
			[]string{"add", "--json", "--", "Fixture Calendar"})
		var result struct {
			Status        string
			Approval      string
			ApprovalID    string `json:"approval_id"`
			Digest        string
			ApprovalToken string            `json:"approval_token"`
			Approve       map[string]string `json:"approve"`
			Review        map[string]string `json:"review"`
		}
		if err := json.Unmarshal([]byte(stdout), &result); err != nil || exit != wantExit || result.Status != wantStatus {
			t.Fatalf("apps add: want %s/%d, got exit %d, stdout=%q, stderr=%q", wantStatus, wantExit, exit, stdout, stderr)
		}
		if wantStatus == "gated" && (result.ApprovalID == "" || result.ApprovalID != result.Approval || len(result.Digest) != 64 || len(result.ApprovalToken) != 8 ||
			result.Approve["approval_id"] != result.ApprovalID || result.Approve["digest"] != result.ApprovalToken ||
			result.Review["phase"] != "add" || result.Review["summary"] == "") {
			t.Fatalf("gated response: %s", stdout)
		}
		return result.Approve["approval_id"], result.Approve["digest"]
	}
	t.Setenv("BASHY_TEST_APPS_SITE_IDENTITY", "original")
	id, digest := add("gated", 0)
	t.Setenv("BASHY_TEST_APPS_SITE_IDENTITY", "changed")
	changedID, changedDigest := add("gated", 0)
	if changedID == id || changedDigest == digest {
		t.Fatal("changed tool reused the original approval")
	}
	policy := ask.RemotePolicy{Approvers: []string{"fixture"}}
	reply := ask.RemoteDirective{ID: "changed-directive", Approval: changedID, Host: "fixture-host",
		Token: digest, Verdict: ask.VerdictAllow, By: "person:fixture@remote"}
	if receipt, err := ask.ApplyRemote(reply, policy); err == nil || receipt.Applied() {
		t.Fatalf("stale digest accepted: %+v %v", receipt, err)
	}
	add("gated", 0)

	t.Setenv("BASHY_TEST_APPS_SITE_IDENTITY", "original")
	reply.ID, reply.Approval = "original-directive", id
	if receipt, err := ask.ApplyRemote(reply, policy); err != nil || !receipt.Applied() {
		t.Fatalf("remote approval: %+v %v", receipt, err)
	}
	add("connected", 0)
	add("already_connected", 0)
	t.Setenv("BASHY_TEST_APPS_SITE_IDENTITY", "changed")
	add("error", 1)

	log, err := os.ReadFile(attachments)
	if err != nil || strings.TrimSpace(string(log)) != "original" {
		t.Fatalf("expected one registration of the original tool, got %q: %v", log, err)
	}
}
