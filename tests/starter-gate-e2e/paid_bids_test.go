package startergate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Two independent people approve their own exact bids. No owner-side
// seeding and no agent permission to decide for either developer.
func (p *paidLeg) placeBids(t *testing.T) {
	t.Helper()
	const target = `[{"id":"freelancer","adapter":"freelancer-bid","route":"api","url":"https://www.freelancer.com/projects/101","terms":"https://www.freelancer.com/about/terms","fields":["account","project","amount","currency","days","scope","proposal","samples"]}]`
	for _, bidder := range []struct {
		side, account, amount, bid string
	}{{p.worker, "55", "6719", "7"}, {"loser", "56", "7913", "8"}} {
		side := bidder.side
		owner := p.owners[side]
		before := p.sites.writes.Load()
		source := filepath.Join(owner.home, "proposal.json")
		pack := filepath.Join(owner.home, "project.json")
		data := fmt.Sprintf(`{"account":%q,"project":"101","amount":%q,"currency":"USD","days":"5","scope":"Implement the agreed starter change","proposal":"I will verify the change against the owner checks.","samples":"Starter app","private":"circle-only detail"}`, bidder.account, bidder.amount)
		for path, body := range map[string]string{source: data, pack: target} {
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
		}
		raw := p.fixture(t, side, "paid-work", "work", "apply", "--venue", "freelancer", "--source", source, "--pack", pack)
		var rows []struct{ ID, Account, Status string }
		if json.Unmarshal([]byte(raw), &rows) != nil || len(rows) != 1 || rows[0].Status != "draft" || rows[0].ID == "" || rows[0].Account != bidder.account || strings.Contains(raw, "circle-only detail") {
			t.Fatalf("wrong %s draft: %s", side, raw)
		}
		id := rows[0].ID
		submit := func(verb string) string {
			return p.fixture(t, side, "workflow", "submit", verb, "--id", id, "--json")
		}
		preview := submit("preview")
		if !strings.Contains(preview, bidder.amount) || strings.Contains(preview, "circle-only detail") {
			t.Fatalf("unsafe or incomplete %s preview: %s", side, preview)
		}
		raw = submit("request")
		var pending struct{ Approval, Status string }
		if json.Unmarshal([]byte(raw), &pending) != nil || pending.Approval == "" || pending.Status != "awaiting" || p.sites.writes.Load() != before {
			t.Fatalf("missing pending bid approval for %s: %s", side, raw)
		}
		p.must(t, "developer decision", capture(p.gate.command(p.ctx, side, []string{"BASHY_PRINCIPAL=" + owner.name}, "approve", "allow", pending.Approval, "--reason", "Reviewed the exact project, account, price, terms and bid", "--json"), nil))
		raw = submit("send")
		var sent struct{ ID, Account, URL, Status string }
		want := "https://www.freelancer.com/projects/101#bid-" + bidder.bid
		if json.Unmarshal([]byte(raw), &sent) != nil || sent.ID != id || sent.Status != "submitted" || sent.Account != bidder.account || sent.URL != want || p.sites.writes.Load() != before+1 {
			t.Fatalf("wrong %s bid receipt or write count: %s", side, raw)
		}
		replay := capture(p.command(p.ctx, side, "workflow", "submit", "send", "--id", id), nil)
		refusePaid(t, replay, "already submitted")
		if p.sites.writes.Load() != before+1 {
			t.Fatal("duplicate bid")
		}
	}
}
