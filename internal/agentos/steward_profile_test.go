package agentos

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/handoff"
	"github.com/qiangli/yoke/pkg/role"
)

func TestStewardGuidanceByProfile(t *testing.T) {
	for _, key := range []string{"BASHY_HANDOFF_DIR", "BASHY_AGENT_MEMORY_DIR", "BASHY_STEWARD_DIR"} {
		t.Setenv(key, "")
	}
	type profile struct{ user, home, host, provider string }
	a := profile{"one", t.TempDir(), "north", "local:small"}
	b := profile{"two", t.TempDir(), "south", "remote:large"}
	use := func(p profile) {
		t.Helper()
		t.Setenv("HOME", p.home)
		t.Setenv("USERPROFILE", p.home)
		t.Setenv("BASHY_HOME", filepath.Join(p.home, ".bashy"))
		t.Setenv("USER", p.user)
		t.Setenv("LOGNAME", p.user)
		t.Setenv("HOSTNAME", p.host)
	}
	launch := func(p profile, name string, held bool) (string, stewardHandoffState) {
		t.Helper()
		use(p)
		sess := &stewardSession{Agent: name, Binding: p.provider, SeatHeld: held, Topic: "steward." + p.host}
		brief, state := stewardBootstrapBrief(sess, stewardStartOptions{StaleAfter: time.Hour})
		if held && (!strings.Contains(brief, role.DeliveryBrief) || !strings.Contains(brief, "bashy steward skill")) {
			t.Fatal("missing role guidance", p)
		}
		return brief, state
	}
	use(a)
	now := time.Now().UTC()
	note := &handoff.Record{SchemaVersion: handoff.SchemaVersion, ID: handoff.NewID(now, "local"), CreatedAt: now, Role: "role:steward", Continuity: "profile-one-only", NextAction: "check the queue"}
	if _, err := handoff.Save(handoff.DefaultDir(), note); err != nil {
		t.Fatal(err)
	}
	brief, state := launch(a, "same-alias", true)
	if !state.Found || !strings.Contains(brief, note.Continuity) {
		t.Fatal("missing local handoff")
	}
	brief, state = launch(b, "same-alias", true)
	if state.Found || strings.Contains(brief, note.Continuity) || strings.Contains(brief, note.ID) {
		t.Fatal("another user inherited the handoff")
	}
	if _, err := os.Stat(filepath.Join(b.home, ".bashy", "team", "roles.json")); !os.IsNotExist(err) {
		t.Fatal("reading guidance created a team", err)
	}
	a.provider = b.provider
	brief, state = launch(a, "successor", true)
	if state.ID != note.ID || !strings.Contains(brief, note.Continuity) {
		t.Fatal("lost local handoff on provider change")
	}
	brief, state = launch(a, "scratch", false)
	if state.Found || strings.Contains(brief, note.Continuity) || strings.Contains(brief, role.DeliveryBrief) || !strings.Contains(brief, "--no-seat") {
		t.Fatal("unseated session received steward instructions or memory")
	}
}

func TestStewardScratchSkipsRoleHandoff(t *testing.T) {
	hermeticStewardEnv(t)
	scratch := &stewardSession{Agent: "scratch"}
	fake := &fakeStewardChatSession{live: true}
	now := time.Now().UTC()
	rec := &handoff.Record{ID: handoff.NewID(now, "existing"), SchemaVersion: handoff.SchemaVersion, Role: "role:steward", CreatedAt: now, Continuity: "held elsewhere"}
	if _, err := handoff.Save(handoff.DefaultDir(), rec); err != nil {
		t.Fatal(err)
	}
	out := stewardCollectNote(io.Discard, fake, scratch, stewardStartOptions{StopTimeout: time.Second}, "stop requested")
	if out.NoteWritten || len(fake.said) != 0 || !strings.Contains(out.NoteDetail, "--no-seat") {
		t.Fatalf("scratch session wrote or adopted role handoff: %+v", out)
	}
}
