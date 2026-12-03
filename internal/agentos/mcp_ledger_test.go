package agentos

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/usageledger"
)

// offer_ledger is a typed tool in the default set, listed with its schema,
// and returns the ledger rows from the cloudbox stub.
func TestMCPOfferLedgerListedAndReturnsRows(t *testing.T) {
	doc := usageledger.Ledger{
		Schema: usageledger.LedgerSchema, By: "member",
		Rows: []usageledger.LedgerRow{
			{Tool: "transcribe", Unit: "call", Counterparty: "member:o@example.test", Calls: 3, Units: 3, CallerCalls: 3, CallerUnits: 3, Status: usageledger.StatusMatched},
		},
	}
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != usageledger.LedgerPath {
			http.Error(w, "bad path", 404)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+"tok" {
			http.Error(w, "no", 401)
			return
		}
		gotQuery = r.URL.RawQuery
		_ = json.NewEncoder(w).Encode(doc)
	}))
	defer srv.Close()
	t.Setenv("BASHY_CLOUDBOX_URL", srv.URL)
	t.Setenv("BASHY_FLEET_TOKEN", "tok")
	t.Setenv("BASHY_API_KEY", "")

	opts, err := mcpOptions("", "default")
	if err != nil {
		t.Fatal(err)
	}
	definitions, err := mcpToolDefinitions(opts)
	if err != nil {
		t.Fatal(err)
	}
	var found int
	for _, def := range definitions {
		if def.Name != "offer_ledger" {
			continue
		}
		found++
		raw, _ := json.Marshal(def.InputSchema)
		var schema struct {
			Properties map[string]any `json:"properties"`
			Required   []string       `json:"required"`
		}
		_ = json.Unmarshal(raw, &schema)
		for _, name := range []string{"host", "tool", "peer", "by", "since", "until", "side"} {
			if _, ok := schema.Properties[name]; !ok {
				t.Errorf("schema missing %q: %s", name, raw)
			}
		}
		if len(schema.Required) != 0 {
			t.Errorf("required = %v, want none", schema.Required)
		}
		if !strings.Contains(string(raw), `"tool"`) || !strings.Contains(string(raw), `"member"`) {
			t.Errorf("by enum missing from schema: %s", raw)
		}
		if _, argv := schema.Properties["args"]; argv {
			t.Errorf("offer_ledger is not typed: %s", raw)
		}
	}
	if found != 1 {
		t.Fatalf("offer_ledger listed %d times, want 1", found)
	}

	// The tool returns the rows through the CLI path.
	cmd := mcpTypedCalls["offer_ledger"]()
	stdout, stderr, exit := cmd.Run(t.Context(), []string{"--by", "member", "--tool", "transcribe"}, "", "")
	if exit != 0 {
		t.Fatalf("exit %d stderr %s", exit, stderr)
	}
	if !strings.Contains(gotQuery, "by=member") || !strings.Contains(gotQuery, "tool=transcribe") {
		t.Errorf("query = %q", gotQuery)
	}
	var got usageledger.Ledger
	if err := json.Unmarshal([]byte(stdout), &got); err != nil || len(got.Rows) != 1 || got.Rows[0].Tool != "transcribe" || got.Rows[0].Status != "matched" {
		t.Fatalf("rows %s err %v", stdout, err)
	}
}

func TestMCPOfferLedgerMissingToken(t *testing.T) {
	t.Setenv("BASHY_CLOUDBOX_URL", "http://127.0.0.1:1")
	t.Setenv("BASHY_FLEET_TOKEN", "")
	t.Setenv("BASHY_API_KEY", "")
	cmd := mcpTypedCalls["offer_ledger"]()
	_, stderr, exit := cmd.Run(t.Context(), nil, "", "")
	if exit == 0 || !strings.Contains(stderr, "BASHY_FLEET_TOKEN") {
		t.Fatalf("exit %d stderr %q", exit, stderr)
	}
}
