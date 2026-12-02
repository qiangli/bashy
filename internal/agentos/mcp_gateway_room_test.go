package agentos

import (
	"encoding/base64"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/qiangli/yoke/pkg/coopauth"
)

func TestMCPGatewayRoomIdentityBindsExchangeToMember(t *testing.T) {
	const member = "member@example.test"
	const key = "gateway-key"
	h := http.Header{}
	h.Set(coopauth.HdrRemoteUser, member)
	h.Set(mcpGatewayKeyHeader, key)
	task := uuid.NewSHA1(uuid.NameSpaceURL, []byte("cloudbox:mcp:task:"+member+":"+key))
	h.Set(mcpGatewayTaskHeader, task.String())
	if _, _, ok := gatewayRoomIdentity(h); ok {
		t.Fatal("accepted a request without an exchanged OAuth client")
	}
	h.Set(mcpGatewayOAuthClientHeader, base64.RawURLEncoding.EncodeToString([]byte(`{"id":"vendor-id","name":"dots"}`)))
	who, client, ok := gatewayRoomIdentity(h)
	if !ok || who != member || client.ID != "vendor-id" || client.Name != "dots" {
		t.Fatalf("room identity = %q, %+v, %v", who, client, ok)
	}
	h.Set(coopauth.HdrRemoteUser, "other@example.test")
	if _, _, ok := gatewayRoomIdentity(h); ok {
		t.Fatal("accepted a task issued for a different member")
	}
}
