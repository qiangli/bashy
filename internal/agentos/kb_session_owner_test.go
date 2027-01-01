package agentos

import "testing"

// The start text is for the owner alone. A name that only looks like the
// owner's, because its address or prefix was cut off, gets nothing.
func TestKBSessionOwnerComparesWholeNames(t *testing.T) {
	for _, k := range []string{EnvGatewayCap, EnvGatewayCaller, "BASHY_GATEWAY_CLIENT", "BASHY_APP_BOUNDARY", "BASHY_HOSTED"} {
		t.Setenv(k, "")
	}
	t.Setenv("USER", "kim")
	t.Setenv("LOGNAME", "kim")
	for id, want := range map[string]bool{
		"": true, "kim": true, "KIM": true, "dhnt:person/kim": true, "dhnt:person/kim@local": true,
		"dhnt:human/kim": true, "dhnt:agent/codex": true, "dhnt:agent/codex@kim": true,
		"kim@other.example": false, "dhnt:human/kim@other.example": false, "dhnt:person/kim@other.example": false,
		"x/kim": false, "dhnt:person/x/kim": false, "dhnt:human/x/kim": false, `x\\kim`: false,
		"dhnt:agent/codex@other.example": false, "dhnt:person/lee": false,
		"local": false, "local-owner": false, "dhnt:person/local": false, "dhnt:person/local-owner": false,
	} {
		t.Setenv("BASHY_PRINCIPAL", id)
		if got := isKBSessionOwner(); got != want {
			t.Errorf("%q: owner=%v, want %v", id, got, want)
		}
	}
	t.Setenv("BASHY_GATEWAY_CLIENT", "Duet")
	for _, id := range []string{"", "kim", "dhnt:agent/codex"} {
		t.Setenv("BASHY_PRINCIPAL", id)
		if isKBSessionOwner() {
			t.Errorf("BASHY_GATEWAY_CLIENT with %q: owner=true, want false", id)
		}
	}
}
