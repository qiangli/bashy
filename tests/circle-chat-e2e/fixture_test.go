package circlechat

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/social"
)

func TestFixtureProfilesAndOwnerHomes(t *testing.T) {
	for _, smoke := range []bool{false, true} {
		name := "two-owners-and-outsider"
		if smoke {
			name = "two-owners-three-outposts"
		}
		t.Run(name, func(t *testing.T) {
			fake, owners := seedControl(t, smoke)
			g := &gate{t: t, owners: owners, scratch: t.TempDir(), bin: t.TempDir(), mode: "native"}
			for _, side := range []string{"a", "b", "c"} {
				g.setupOwner(t, side, "", fake.URL())
				o := owners[side]
				req, err := http.NewRequestWithContext(t.Context(), "GET", fake.URL()+"/api/v1/profile", nil)
				if err != nil {
					t.Fatalf("fixture profiles: expected a self-profile request: %v", err)
				}
				req.Header.Set("Authorization", "Bearer "+o.Token)
				res, err := fake.Master.Client().Do(req)
				if err != nil {
					t.Fatalf("fixture profiles: expected owner %s to reach the fake: %v", side, err)
				}
				var profile social.Profile
				err = json.NewDecoder(res.Body).Decode(&profile)
				res.Body.Close()
				if res.StatusCode != 200 || err != nil || profile.ID != o.ID ||
					len(profile.Cards[circle].Links) != 0 {
					t.Fatalf("fixture profiles: expected owner %s's profile %s with no storage link, got HTTP %d and %+v (%v)", side, o.ID, res.StatusCode, profile, err)
				}
				cmd := g.command(t.Context(), side, false, nil, "inbox", "--peek")
				env := strings.Join(cmd.Environ(), "\n")
				if !strings.Contains(env, override) || !strings.Contains(env, "HOME="+o.home+"\n") ||
					!strings.Contains(env, "BASHY_FLEET_TOKEN="+o.Token+"\n") {
					t.Fatalf("fixture homes: expected %s's home, fake token and storage override", side)
				}
			}
			if owners["a"].ID == owners["b"].ID || owners["c"].home == owners["b"].home ||
				(owners["c"].ID == owners["b"].ID) != smoke {
				t.Fatal("fixture homes: expected A and B to be separate owners and C to share B's profile only in smoke")
			}
		})
	}
}

func TestRoomIDFromOpenOutput(t *testing.T) {
	out := "meet: resolved session\n  id           circle-gate-board-123\n  room         1\n"
	match := roomIDLine.FindStringSubmatch(out)
	if len(match) != 2 || match[1] != "circle-gate-board-123" {
		t.Fatalf("shared meet setup: expected the full room ID, got %q", match)
	}
}
