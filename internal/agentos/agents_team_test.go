package agentos

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/team"
)

func TestAgentRosterTeamVisibility(t *testing.T) {
	old := team.Member{Name: "Lark", State: "live", Session: "old", Activity: "waiting_owner", Task: "Plant flowers", Sprint: 4, Todo: "12", ReportsTo: "conductor:4", Joined: time.Unix(1, 0)}
	newer := team.Member{Name: "Lark", State: "live", Session: "new", Activity: "working", Joined: time.Unix(2, 0), OneShot: true, Starter: "Moss"}
	rows := withMemberActivity([]agentAssignment{{session: "new", Source: "room", Health: "healthy"}, {session: "old", Source: "room", Health: "healthy"}}, team.GroupWork([]team.Member{old, newer}))
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	b, err := json.Marshal(rows[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"member":"Lark"`, `"activity":"waiting_owner"`, `"sessions":["old","new"]`, `"reach":"old"`, `"todo":"12"`, `"sprint":4`, `"task":"Plant flowers"`, `"reports_to":"conductor:4"`} {
		if !strings.Contains(string(b), key) {
			t.Fatalf("missing %s in %s", key, b)
		}
	}
	// Only a background-only member needs the starter as contact.
	rows = withMemberActivity([]agentAssignment{{session: "new", Source: "room", Health: "healthy"}}, team.GroupWork([]team.Member{newer}))
	if len(rows) != 1 || rows[0].Reach != "Moss" {
		t.Fatalf("one-shot contact: %+v", rows)
	}
}
