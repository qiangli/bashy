package agentos

import (
	"bytes"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/contacts/book"
	"github.com/qiangli/yoke/pkg/social"
)

func TestChatRecipientRefusals(t *testing.T) {
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("BASHY_ROOM_DIR", t.TempDir())
	t.Setenv("BASHY_MB_DIR", t.TempDir())
	t.Setenv("BASHY_MEET_DIR", t.TempDir())
	t.Setenv("BASHY_PRINCIPAL", "fixture-sender")
	t.Setenv("BASHY_CLOUDBOX_URL", "https://contacts.example.invalid")
	t.Setenv("BASHY_FLEET_TOKEN", "fixture")
	cache, _, _, err := book.Connection("", "")
	if err != nil {
		t.Fatal(err)
	}
	const email = "recipient@example.invalid"
	if _, err := cache.Update(func(b *book.Book) error {
		b.Cards["public-profile"] = social.View{
			ID: "public-profile", Card: social.Card{DisplayName: "Public Fixture", Emails: []string{email}},
		}
		b.FormerMembers = map[string]book.FormerMember{"past-profile": {Email: email}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ target, reason, action string }{
		{"missing-profile", bus.ReasonUnresolved, "bashy contacts add -- missing-profile"},
		{"public-profile", bus.ReasonNotInCircle, "bashy member invite -- " + email},
		{"past-profile", bus.ReasonMembershipEnded, "bashy member invite -- " + email},
	} {
		t.Run(tc.target, func(t *testing.T) {
			var out, stderr bytes.Buffer
			code := runChatCmd([]string{"send", "@" + tc.target, "do not send"}, &out, &stderr)
			if !strings.Contains(stderr.String(), "["+tc.reason+"]") || !strings.Contains(stderr.String(), tc.action) {
				t.Fatalf("stderr = %q, want %q and %q", &stderr, tc.reason, tc.action)
			}
			posts, err := bus.Posts()
			if code != 1 || out.Len() != 0 || err != nil || len(posts) != 0 {
				t.Fatalf("exit=%d stdout=%q posts=%v err=%v", code, &out, posts, err)
			}
		})
	}
}

func TestChatSendUsesCanonicalLocalRecipient(t *testing.T) {
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("BASHY_ROOM_DIR", t.TempDir())
	t.Setenv("BASHY_MB_DIR", t.TempDir())
	t.Setenv("BASHY_PRINCIPAL", "fixture-sender")
	oldNames, oldResolve := bus.FleetNames, bus.FleetResolveName
	bus.FleetNames = func() []string { return []string{"fixture-agent"} }
	bus.FleetResolveName = func(name string) string {
		if name == "Fixture Nick" {
			return "fixture-agent"
		}
		return name
	}
	t.Cleanup(func() { bus.FleetNames, bus.FleetResolveName = oldNames, oldResolve })

	var out, stderr bytes.Buffer
	code := runChatCmd([]string{"recipient", "@Fixture Nick"}, &out, &stderr)
	if code != 0 || out.String() != "agent\tfixture-agent\n" {
		t.Fatalf("recipient exit=%d stdout=%q stderr=%q", code, &out, &stderr)
	}

	out.Reset()
	const body = "hello from chat"
	code = runChatCmd([]string{"send", "@Fixture Nick", body}, &out, &stderr)
	posts, err := bus.Posts()
	if code != 0 || err != nil || len(posts) != 1 || posts[0].To != "fixture-agent" || posts[0].Body != body {
		t.Fatalf("send exit=%d stderr=%q posts=%+v err=%v", code, &stderr, posts, err)
	}
}
