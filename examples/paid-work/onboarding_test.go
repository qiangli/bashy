package paidwork

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The existing paid-work recipe makes all decisions. The stand-in only
// supplies identity, membership and Git host responses and records calls.
const onboardingDoor = `#!/bin/sh
set -eu
printf '%s\n' "$*" >> "$FAKE_LOG"
case "$*" in
    "profile show --json")
        case "$FAKE_PENDING" in
            missing-owner) exit 1 ;;
            worker*) echo '{"profile":{"id":"dev-id"}}' ;;
            other-account) echo '{"profile":{"id":"loser-id"}}' ;;
            *) echo '{"profile":{"id":"customer-id"}}' ;;
        esac ;;
    "profile show pat@example.test --json")
        [ "$FAKE_PENDING" != missing-worker ] || exit 1
        echo '{"profile":{"id":"dev-id"}}' ;;
    "member ls --circle crew --json")
        case "$FAKE_PENDING" in
            wrong-circle) echo '{"members":[{"email":"pat@example.test","circle":"friends","status":"active"}]}' ;;
            stale) echo '{"stale":true,"members":[{"email":"pat@example.test","circle":"crew","status":"active"}]}' ;;
            *) echo '{"members":[{"email":"pat@example.test","circle":"crew","status":"active"}]}' ;;
        esac ;;
    "sprint budget onboard 926 --by pat --customer customer-id --account dev-id --app bikes --circle crew --deadline 2035-01-01T00:00:00Z --checks verification --repository team/bikes --github pat-dev")
        touch "$HOME/onboarded" ;;
    "gh api --method PUT repos/team/bikes/collaborators/pat-dev -f permission=push")
        test -f "$HOME/onboarded" && touch "$HOME/access" ;;
    "shape scope set shape --app bikes --circle crew")
        test -f "$HOME/access" && touch "$HOME/scope" ;;
    "sprint budget show 926 --json")
        if [ -f "$HOME/scope" ]; then
            echo '{"contract":true,"onboarding":{"by":"pat","account":"dev-id","app":"bikes","customer":"customer-id","repository":"team/bikes","github":"pat-dev"}}'
        else
            echo '{"contract":true}'
        fi ;;
    "gh api user --jq .login")
        if [ "$FAKE_PENDING" = worker-other-github ]; then echo other; else echo pat-dev; fi ;;
    "shape remote show --app bikes --json")
        echo '{"remotes":{"upstream":"https://github.com/team/bikes.git"}}' ;;
    "shape submit bikes approved-rev --story story123 --json")
        echo '{"id":"proposal-1","branch":"shape-submit/proposal-1","proposal_revision":"abc123"}' ;;
    "shape push proposal-1 --to upstream --app bikes --json")
        touch "$HOME/pushed" ;;
    "gh pr list --repo team/bikes --head shape-submit/proposal-1 --state all --json headRefOid --jq .[].headRefOid")
        test -f "$HOME/pushed"
        if [ -f "$HOME/pr" ]; then cat "$HOME/pr"; fi ;;
    "gh pr create --repo team/bikes --head shape-submit/proposal-1 --title Story story123 --body Shape proposal abc123")
        echo abc123 > "$HOME/pr"
        [ "$FAKE_PENDING" != worker-lost-response ] || exit 1 ;;
    "sprint submit 926 story123 --as pat -m verified (proposal abc123)")
        test "$(cat "$HOME/pr")" = abc123 ;;
    *) echo "unexpected call: $*" >&2; exit 42 ;;
esac
`

func TestPaidWorkOnboarding(t *testing.T) {
	r := newRig(t)
	run := func(mode string, ok bool, args ...string) {
		t.Helper()
		r.pending = mode
		out, code := r.run(args...)
		if (code == 0) != ok {
			t.Fatalf("%s %v exited %d: %s", mode, args, code, out)
		}
	}
	calls := func() string {
		t.Helper()
		raw, err := os.ReadFile(r.log)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	r.budget = `{"contract":true,"currency":"USD","min_cents":40000,"max_cents":80000}`
	run("", true, "job", "create", "926", "--min", "400", "--max", "800", "--app", "bikes", "--team", "team", "--circle", "crew", "--summary", "Fix imports")
	run("", true, "job", "post", "926", "--venue", "freelancer", "--title", "Bikes", "--workflow-compatible")
	run("", true, "job", "award", "926", "--bidder", "pat", "--bidder-id", "55", "--bid", "7", "--amount", "600", "--workflow-compatible")
	if err := os.WriteFile(r.door, []byte(onboardingDoor), 0700); err != nil {
		t.Fatal(err)
	}

	onboard := []string{"job", "onboard", "926", "--email", "pat@example.test", "--account", "dev-id", "--deadline", "2035-01-01T00:00:00Z", "--checks", "verification", "--repository", "team/bikes", "--github", "pat-dev"}
	submit := []string{"work", "submit", "926", "story123", "--as", "pat", "--app", "bikes", "--rev", "approved-rev", "-m", "verified"}
	run("worker", false, submit...)
	run("", false, onboard...) // consent absent
	onboard = append(onboard, "--consent")
	for _, mode := range []string{"missing-owner", "missing-worker", "wrong-circle", "stale"} {
		run(mode, false, onboard...)
	}
	before := calls()
	for _, forbidden := range []string{"sprint budget onboard", "gh api --method PUT", "shape scope", "shape submit"} {
		if strings.Contains(before, forbidden) {
			t.Fatalf("early access: %s", before)
		}
	}
	run("", true, onboard...)
	run("other-account", false, submit...)
	run("worker-other-github", false, submit...)
	if strings.Contains(calls(), "shape submit") {
		t.Fatalf("a changed account submitted: %s", calls())
	}

	// The host creates a PR but loses the reply. A retry observes the
	// original branch. A different head must never count as delivery.
	run("worker-lost-response", false, submit...)
	pr := filepath.Join(r.home, "pr")
	if _, err := os.Stat(pr); err != nil {
		t.Fatalf("missing pull request: %v\n%s", err, calls())
	}
	if err := os.WriteFile(pr, []byte("different-head\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("worker", false, submit...)
	if strings.Contains(calls(), "sprint submit") {
		t.Fatalf("wrong head accepted: %s", calls())
	}
	if err := os.WriteFile(pr, []byte("abc123\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("worker", true, submit...)
	log := calls()
	for _, once := range []string{"freelancer\taward\t7", "sprint budget onboard 926", "gh api --method PUT", "gh pr create", "sprint submit 926 story123 --as pat -m verified (proposal abc123)"} {
		if strings.Count(log, once) != 1 {
			t.Fatalf("want one %q in:\n%s", once, log)
		}
	}
}
