package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/qiangli/yoke/pkg/decision"
	"github.com/qiangli/yoke/pkg/policy/advice"
	"github.com/qiangli/yoke/pkg/policy/audit"
)

func localDecisionRows(t *testing.T) []decision.Record {
	t.Helper()
	path, err := decision.Path()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var rows []decision.Record
	dec := json.NewDecoder(f)
	for {
		var row decision.Record
		err := dec.Decode(&row)
		if errors.Is(err, io.EOF) {
			return rows
		}
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
}

func TestGuardDecisionRecordCap(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		name := "audit-off"
		if enabled {
			name = "audit-on"
		}
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("BASHY_HOME", home)
			t.Setenv("BASHY_AUDIT", "")
			var w *audit.Writer
			path := filepath.Join(home, "audit.jsonl")
			if enabled {
				t.Setenv("BASHY_AUDIT", path)
			}
			w = newAuditWriter()
			if (w != nil) != enabled {
				t.Fatal("unexpected audit mode")
			}
			called := 0
			h := auditHandler(w, audit.Actor{Session: "fake-run"}, "")(func(context.Context, []string) error { called++; return nil })
			ctx := context.Background()
			if err := h(ctx, []string{"cat"}); err != nil {
				t.Fatal(err)
			}
			cap, err := advice.ParseCap("read")
			if err != nil {
				t.Fatal(err)
			}
			ctx = advice.WithCap(ctx, cap)
			if err = h(ctx, []string{"cat", "fixture"}); err != nil {
				t.Fatal(err)
			}
			if err = h(ctx, []string{"curl", "--token", "fixture-secret"}); err == nil {
				t.Fatal("over-cap command ran")
			}
			rows := localDecisionRows(t)
			if called != 2 || len(rows) != 4 || rows[0].Choice != "allow" || rows[1].Outcome == nil || rows[1].Outcome.Status != "ok" || rows[1].Ref != rows[0].ID || rows[2].Choice != "deny" || rows[3].Outcome == nil || rows[3].Outcome.Exit == nil || *rows[3].Outcome.Exit != 126 || rows[3].Ref != rows[2].ID || rows[2].Subject.Argv[2] == "fixture-secret" || rows[1].Scope.Session != "fake-run" {
				t.Fatalf("calls %d rows %+v", called, rows)
			}
			for _, row := range rows {
				if row.Kind != decision.Guard || row.Labelled || row.Decider.Version == "" || row.Links.TraceID == "" || (row.Links.AuditHash != "") != enabled {
					t.Fatalf("guard row %+v", row)
				}
			}
			if enabled {
				f, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				dec := json.NewDecoder(f)
				for i := 0; i < 3; i++ {
					var rec audit.Record
					if err = dec.Decode(&rec); err != nil {
						t.Fatal(err)
					}
					if i > 0 && rec.Hash != rows[(i-1)*2].Links.AuditHash {
						t.Fatal("audit hash mismatch")
					}
				}
			}
		})
	}
}

func TestGuardDecisionRecordOverride(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_AUDIT", filepath.Join(home, "audit.jsonl"))
	t.Setenv("BASHY_ROOM_DIR", t.TempDir())
	stubAsk(t, false, errConfirmUnattended)
	work := confirmWork(t)
	tok := confirmToken([]string{"rm", "-rf", work + "/victim"})
	runConfirm(t, work, work, nil)
	req := decideConfirm(t, tok, "allow")
	runConfirm(t, work, "--confirm="+tok+":yes "+work, nil)
	if exists(t, filepath.Join(work, "victim")) {
		t.Fatal("approved operation did not run")
	}
	rows := localDecisionRows(t)
	if len(rows) != 3 {
		t.Fatalf("expected approval, override, outcome: %+v", rows)
	}
	approval, override, result := rows[0], rows[1], rows[2]
	if approval.Kind != "approval" || override.Choice != "override" || override.Authority != "approval:"+req.ID || override.Links.ApprovalID != req.ID || override.Ref != approval.ID || result.Ref != override.ID || result.Links.AuditHash == "" || result.Outcome == nil || result.Outcome.Status != "ok" {
		t.Fatalf("unlinked override: %+v", rows)
	}
}
