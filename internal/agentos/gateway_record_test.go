package agentos

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/bus"
)

func TestGatewayRecordCaller(t *testing.T) {
	mcpFixtureConfig(t)
	for _, tier := range []string{siteTierOwner, siteTierMember, ""} {
		r := &http.Request{Header: make(http.Header)}
		(gatewayShapeCaller{tier: tier, user: "user@example.test", circle: "test", client: "Duet"}).stamp(r)
		c := (&siteMCP{outpost: true, stamp: mcpGatewayApp}).caller(r.Header)
		if tier == siteTierMember && (c.Principal != "user@example.test" || c.Circle != "test" || c.Tier != tier) {
			t.Fatal(c)
		}
		got := gatewayRunRecordFor(r.Header)
		var want bus.GatewayRecord
		if tier == siteTierOwner {
			want = bus.GatewayRecord{Owner: c.Principal, Client: "Duet"}
		}
		if got != want {
			t.Fatalf("%s: %+v want %+v", tier, got, want)
		}
		r.Header.Set("Remote-User", "different@example.test")
		if got := gatewayRunRecordFor(r.Header); got.Owner != "" {
			t.Fatal(got)
		}
	}
}

func TestGatewayRecordLabel(t *testing.T) {
	mcpFixtureConfig(t)
	r := &http.Request{Header: make(http.Header)}
	(gatewayShapeCaller{tier: siteTierOwner, user: "owner@example.test"}).stamp(r)
	for raw, want := range map[string]string{"Duet": "Duet", " dots ": "dots", "client-1.a_b": "client-1.a_b", "bad\nname": "", "<markup>": "", "-flag": "", strings.Repeat("x", 41): ""} {
		r.Header.Set(mcpGatewayClientHeader, raw)
		if got := gatewayRunRecordFor(r.Header); got.Owner != "owner@example.test" || got.Client != want {
			t.Fatalf("%q: %+v", raw, got)
		}
	}
}

func TestGatewayRecordCannotComeFromCallerFlag(t *testing.T) {
	t.Setenv(EnvGatewayCaller, "owner@example.test")
	t.Setenv("BASHY_GATEWAY_CLIENT", "Duet")
	t.Setenv(gatewayRecordMarker, "3")
	if err := readGatewayRecord(); err != nil {
		t.Fatal(err)
	}
	ctx := WithGatewayCaller(context.Background(), "owner@example.test")
	if _, ok := ctx.Value(gatewayRecordKey{}).(bus.GatewayRecord); ok {
		t.Fatal("caller flag supplied a record")
	}
	if bus.DirectMCPParent() || bus.CurrentGatewayRecord().Owner != "" {
		t.Fatal("local command became an owner")
	}
}

func TestGatewayRecordOnlyOnSignedRunTool(t *testing.T) {
	ctx, connect := gatewayTypedServer(t)
	old := mcpVerbExec
	t.Cleanup(func() { mcpVerbExec = old })
	mcpVerbExec = func(ctx context.Context, argv []string, stdin, dir string) (string, string, int) {
		record, _ := ctx.Value(gatewayRecordKey{}).(bus.GatewayRecord)
		return record.String(), "", 0
	}
	for _, tier := range []string{siteTierMember, siteTierOwner} {
		caller := gatewayShapeCaller{tier: tier, user: "user@example.test", client: "Duet", task: "task-" + tier, key: "key-" + tier}
		res := mcpSessionCall(t, ctx, connect(caller), "run_tool", map[string]any{"name": "sprint", "args": []string{"board"}})
		if tier == siteTierMember {
			if !res.IsError {
				t.Fatal("member admitted")
			}
		} else if got := mcpVerbDecode(t, res); got.Stdout != "user@example.test via Duet" {
			t.Fatalf("owner: %+v", got)
		}
	}
}
