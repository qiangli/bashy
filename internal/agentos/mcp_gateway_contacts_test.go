package agentos

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/contacts"
	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
	"github.com/qiangli/yoke/pkg/social"
	"github.com/qiangli/yoke/pkg/weave"
)

func TestMCPGatewayContactTools(t *testing.T) {
	ctx, connect := gatewayTypedServer(t)
	box := cloudboxfake.New(t)
	owner := "owner@" + "example.com" // matches the signed test fixture
	address := func(name string) string { return name + "@" + "example.invalid" }
	token := box.AddOwner(owner)
	t.Setenv("BASHY_CLOUDBOX_URL", box.URL())
	t.Setenv("BASHY_FLEET_TOKEN", token)
	t.Setenv("BASHY_API_KEY", "")
	fleetDir := t.TempDir()
	t.Setenv("BASHY_FLEET_DIR", fleetDir)
	box.SeedProfile(owner, social.Profile{ID: "p-self", Visibility: social.VisibilityPrivate, Cards: map[string]social.Card{
		"public": {DisplayName: "Public Preview"},
		"circle": {DisplayName: "Circle Only"},
	}})
	box.SeedProfile(address("hidden"), social.Profile{ID: "p-hidden", Visibility: social.VisibilityPrivate})
	box.SeedProfile(address("contact"), social.Profile{ID: "p-contact", Visibility: social.VisibilityPublic, Cards: map[string]social.Card{
		"public": {DisplayName: "Example Contact", Emails: []string{address("published")}, Agents: []social.AgentEntry{
			{Name: "@steward", A2ACardURL: "https://" + "example.invalid/agent-card"},
		}},
	}})
	cmd := contacts.NewContactsCmd()
	cmd.SetOut(io.Discard)
	cmd.SetArgs([]string{"add", "p-contact"})
	if err := cmd.ExecuteContext(ctx); err != nil {
		t.Fatal(err)
	}

	listed, err := connect(gatewayShapeCaller{user: owner}).ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{gatewayProfileShow: true, gatewayContactsList: true, weave.GatewayContactsReachTool: false}
	for _, tool := range listed.Tools {
		if read, ok := want[tool.Name]; ok {
			if (tool.Annotations != nil && tool.Annotations.ReadOnlyHint) != read {
				t.Errorf("%s read-only annotation is wrong", tool.Name)
			}
			delete(want, tool.Name)
		}
	}
	if len(want) > 0 {
		t.Fatalf("tools missing from discovery: %v", want)
	}

	call := func(user, key, tool string, args map[string]any, isError bool) *mcpsdk.CallToolResult {
		t.Helper()
		task := uuid.NewSHA1(uuid.NameSpaceURL, []byte("cloudbox:mcp:task:"+user+":"+key)).String()
		res, err := connect(gatewayShapeCaller{user: user, task: task, key: key}).CallTool(ctx,
			&mcpsdk.CallToolParams{Name: tool, Arguments: args})
		if err != nil || res == nil || res.IsError != isError {
			t.Fatalf("%s(%v) result = %+v, %v", tool, args, res, err)
		}
		return res
	}
	jsonResult := func(result *mcpsdk.CallToolResult) string {
		t.Helper()
		raw, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	requireCard := func(res *mcpsdk.CallToolResult, id, displayName string) {
		t.Helper()
		body, _ := json.Marshal(res.StructuredContent)
		var view social.View
		if err := json.Unmarshal(body, &view); err != nil || view.ID != id || view.Card.DisplayName != displayName {
			t.Fatalf("profile = %s, %v", body, err)
		}
	}
	preview := call(owner, "preview", gatewayProfileShow, map[string]any{}, false)
	requireCard(preview, "p-self", "Public Preview")
	if raw := jsonResult(preview); strings.Contains(raw, "Circle Only") || strings.Contains(raw, owner) {
		t.Fatal("preview disclosed owner details")
	}
	byEmail := call(owner, "by-email", gatewayProfileShow, map[string]any{"who": address("contact")}, false)
	requireCard(byEmail, "p-contact", "Example Contact")
	byID := call(owner, "by-id", gatewayProfileShow, map[string]any{"who": "p-contact"}, false)
	if jsonResult(byID) != jsonResult(byEmail) || strings.Contains(jsonResult(byEmail), address("contact")) {
		t.Fatal("profile ID and email lookups differ or expose account identity")
	}
	hidden := call(owner, "hidden", gatewayProfileShow, map[string]any{"who": "p-hidden"}, true)
	unknown := call(owner, "unknown", gatewayProfileShow, map[string]any{"who": "p-unknown"}, true)
	if jsonResult(hidden) != jsonResult(unknown) || !strings.Contains(jsonResult(hidden), "profile not visible") {
		t.Fatal("hidden and unknown profiles have different error behavior")
	}

	// Once the fake is stopped, the cached reads still work.
	box.Master.Close()
	result := call(owner, "list", gatewayContactsList, map[string]any{}, false)
	raw := jsonResult(result)
	if !strings.Contains(raw, "Example Contact") || strings.Contains(raw, address("contact")) ||
		strings.Contains(raw, token) || strings.Contains(raw, "contacts.json") {
		t.Fatal("contact list missing cached card or exposing private data")
	}
	reach := call(owner, "reach", weave.GatewayContactsReachTool, map[string]any{"name": "example contact"}, false)
	if raw := jsonResult(reach); !strings.Contains(raw, "@steward") || strings.Contains(raw, address("published")) {
		t.Fatal("reach did not prefer the A2A agent")
	}
	refused := call(address("member"), "list", gatewayContactsList, map[string]any{}, true)
	if strings.Contains(jsonResult(refused), "Example Contact") {
		t.Fatal("another caller replayed the owner's result")
	}
	refused = call(address("member"), "show", "contacts_show", map[string]any{"name": "contact"}, true)
	if !strings.Contains(jsonResult(refused), "contact book access refused") {
		t.Fatal("schema-backed social tool skipped the outpost owner check")
	}
	if _, err := weave.GatewayTaskOnHost("show"); !os.IsNotExist(err) {
		t.Fatalf("refused call claimed the task: %v", err)
	}
	typedGated := call(owner, "remove", "profile_card_remove", map[string]any{}, true)
	if !strings.Contains(jsonResult(typedGated), `"state":"gated"`) {
		t.Fatal("schema-backed outpost write skipped the effect gate")
	}
	if _, err := weave.GatewayTaskOnHost("remove"); !os.IsNotExist(err) {
		t.Fatalf("gated card removal claimed the task: %v", err)
	}
	gated := call(owner, "herald", weave.GatewayContactsReachTool, map[string]any{"name": "p-contact", "herald": true}, true)
	if !strings.Contains(jsonResult(gated), `"state":"gated"`) {
		t.Fatalf("expected approval handoff, got %s", jsonResult(gated))
	}
	if _, err := weave.GatewayTaskOnHost("herald"); !os.IsNotExist(err) {
		t.Fatalf("gated call claimed the task: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fleetDir, "models")); !os.IsNotExist(err) {
		t.Fatalf("sync call wrote the Herald book: %v", err)
	}
}
