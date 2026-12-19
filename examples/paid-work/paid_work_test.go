package paidwork

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

var buildBashy = sync.OnceValues(func() (string, error) {
	bin := filepath.Join(buildDir, "bashy")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/bashy")
	cmd.Dir = filepath.Join("..", "..")
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("build bashy: %w\n%s", err, out)
	}
	return bin, nil
})

var buildDir string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "paid-work-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	buildDir = dir
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// Log exact argument boundaries, including arguments that contain spaces.
const fakeDoor = `#!/bin/sh
(
    IFS="$(printf '\t')"
    printf '%s\n' "$*"
) >> "$FAKE_LOG"
case "$1 $2" in
    "sprint budget")
        case "$3" in
            show) printf '%s\n' "$FAKE_BUDGET" ;;
            bid) case "$*" in *" --amount 900 "*) exit 1 ;; esac; printf '{}\n' ;;
            set|paid) printf '{}\n' ;;
            *) exit 40 ;;
        esac ;;
    "freelancer post") printf '{"status":"sent","result":{"id":101}}\n' ;;
    "directory publish") printf '{}\n' ;;
    "freelancer milestone"|"freelancer award"|"paypal payout")
        if [ "$FAKE_PENDING" = 1 ]; then
            printf '{"status":"pending"}\n'
            exit 6
        fi
        case "$1" in
            paypal) printf '{"status":"sent","result":{"batch_header":{"payout_batch_id":"BATCH"}}}\n' ;;
            freelancer) printf '{"status":"sent"}\n' ;;
        esac ;;
    "profile card"|"shape scope"|"member invite"|"contacts add"|"group open"|"group apply") printf '{}\n' ;;
    "group candidates") printf '{"hiring":true,"candidates":[{"email":"pat@example.test"}]}\n' ;;
    "chat send") printf 'to · sent · msg-1\n' ;;
    "meet open") printf 'opened board\nid room-42\n' ;;
    "meet invite") printf 'invited\n' ;;
    *) exit 41 ;;
esac
`

type rig struct {
	t         *testing.T
	bin, home string
	door, log string
	budget    string
	pending   string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake door script")
	}
	bin, err := buildBashy()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	r := &rig{t: t, bin: bin, home: home, door: filepath.Join(home, "door"), log: filepath.Join(home, "calls")}
	if err := os.WriteFile(r.door, []byte(fakeDoor), 0o700); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) run(args ...string) (string, int) {
	r.t.Helper()
	cmd := exec.Command(r.bin, append([]string{"--bashsharp", "paid-work.bsh"}, args...)...)
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + r.home,
		"BASHY_HOME=" + filepath.Join(r.home, ".bashy"),
		"BASHY_HINTS=off",
		"BASHPP_GO=" + filepath.Join(runtime.GOROOT(), "bin", "go"),
		"GOTOOLCHAIN=local",
		"GOPROXY=off",
		"GOWORK=off",
		"PAID_WORK_BASHY=" + r.door,
		"FAKE_LOG=" + r.log,
		"FAKE_BUDGET=" + r.budget,
		"FAKE_PENDING=" + r.pending,
	}
	// Use the caller's Go caches while the Bash# runner uses a fresh home.
	cache, err := exec.Command("go", "env", "GOCACHE").Output()
	if err != nil {
		r.t.Fatal(err)
	}
	cmd.Env = append(cmd.Env, "GOCACHE="+strings.TrimSpace(string(cache)))
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return string(out), exit.ExitCode()
	}
	if err != nil {
		r.t.Fatal(err)
	}
	return string(out), 0
}

func (r *rig) checkCalls(want ...string) {
	r.t.Helper()
	log, err := os.ReadFile(r.log)
	if err != nil {
		r.t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(log), "\n"), "\n")
	if !slices.Equal(got, want) {
		r.t.Fatalf("door calls:\n got %q\nwant %q", got, want)
	}
	if err := os.Remove(r.log); err != nil {
		r.t.Fatal(err)
	}
}

func TestPaidWorkPaysByVenue(t *testing.T) {
	const (
		show    = "sprint\tbudget\tshow\t926\t--json"
		release = "freelancer\tmilestone\trelease\t31\t--amount\t300.00\t--payee\tPat Lee"
		payout  = "paypal\tpayout\t--to\tpat@example.test\t--amount\t300.00\t--ref\tstory abcdef123456"
		paid    = "sprint\tbudget\tpaid\t926\tabcdef123456\t--venue\t"
	)
	for _, tt := range []struct {
		name, venue string
		flags       []string
		calls       []string
		pending     bool
		storyStatus string
		cents       int
		code        int
		message     string
	}{
		{"freelancer", "freelancer", []string{"--milestone", "31"}, []string{show, paid + "freelancer\t--dry-run", release, paid + "freelancer\t--ref\t31\t--json"}, false, "done", 30000, 0, ""},
		{"directory", "directory", []string{"--email", "pat@example.test"}, []string{show, paid + "paypal\t--dry-run", payout, paid + "paypal\t--ref\tBATCH\t--json"}, false, "done", 30000, 0, ""},
		{"other venue", "invoice", []string{"--ref", "receipt-1"}, []string{show, paid + "invoice\t--dry-run", paid + "invoice\t--ref\treceipt-1\t--json"}, false, "done", 30000, 0, ""},
		{"pending freelancer", "freelancer", []string{"--milestone", "31"}, []string{show, paid + "freelancer\t--dry-run", release}, true, "done", 30000, 6, `"status":"pending"`},
		{"pending directory", "directory", []string{"--email", "pat@example.test"}, []string{show, paid + "paypal\t--dry-run", payout}, true, "done", 30000, 6, `"status":"pending"`},
		{"not done", "freelancer", []string{"--milestone", "31"}, []string{show}, false, "doing", 30000, 2, "bashy paid-work job approve"},
		{"no price", "freelancer", []string{"--milestone", "31"}, []string{show}, false, "done", 0, 2, "has no price"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t)
			r.budget = fmt.Sprintf(`{"schema":"bashy-sprint-budget-v1","bid":{"venue":%q},"stories":[{"story":"abcdef123456","assignee":"Pat Lee","status":%q,"price_cents":%d}]}`, tt.venue, tt.storyStatus, tt.cents)
			if tt.pending {
				r.pending = "1"
			}
			out, code := r.run(append([]string{"job", "pay", "926", "abcdef123456"}, tt.flags...)...)
			if code != tt.code || !strings.Contains(out, tt.message) {
				t.Fatalf("pay exited %d (want %d), output %q (want %q)", code, tt.code, out, tt.message)
			}
			r.checkCalls(tt.calls...)
		})
	}
}

func TestPaidWorkJobComposesVerbs(t *testing.T) {
	r := newRig(t)
	if out, code := r.run("job", "create", "926", "--min", "400", "--max", "800", "--app", "bikes",
		"--team", "work-team", "--summary", "Shape price imports", "--circle", "bike-contractors"); code != 0 {
		t.Fatalf("create exited %d: %s", code, out)
	}
	r.checkCalls(
		"sprint\tbudget\tset\t926\t--min\t400\t--max\t800\t--contract",
		"profile\tcard\tset\t--group\twork-team\tbio=Shape price imports",
	)
	if out, code := r.run("job", "post", "926", "--venue", "directory"); code != 0 {
		t.Fatalf("directory post exited %d: %s", code, out)
	}
	r.checkCalls("directory\tpublish\t--public\t--app\tbikes\t--json", "group\topen\twork-team")

	// A candidate applies on the owner's team page, by the teamspace link.
	if out, code := r.run("work", "apply", "https://niwota.info/teamspace/p-owner/work-team", "-m", "I can shape it", "--meet", "https://meet.example.test/x"); code != 0 {
		t.Fatalf("apply exited %d: %s", code, out)
	}
	r.checkCalls("group\tapply\thttps://niwota.info/teamspace/p-owner/work-team\t-m\tI can shape it\t--meet\thttps://meet.example.test/x")
	if out, code := r.run("work", "apply", "p-owner/work-team"); code != 2 || !strings.Contains(out, "Give -m") {
		t.Fatalf("apply without -m must name the flag: %d %s", code, out)
	}
	// The owner reads the candidates who applied, to pick whom to follow up.
	if out, code := r.run("job", "screen", "926"); code != 0 {
		t.Fatalf("screen exited %d: %s", code, out)
	}
	r.checkCalls("group\tcandidates\twork-team\t--json")
	const record = "sprint\tbudget\tbid\t926\t--by\tPat Lee\t--amount\t600\t--venue\tdirectory\t--ref\t7"
	for _, email := range []string{"other@example.test", "pat@example.test"} {
		out, code := r.run("job", "award", "926", "--bidder", "Pat Lee", "--email", email, "--amount", "600", "--bid", "7")
		if email != "pat@example.test" {
			if code == 0 {
				t.Fatalf("non-applicant accepted: %s", out)
			}
			r.checkCalls(record+"\t--dry-run", "group\tcandidates\twork-team\t--json")
			continue
		}
		if code != 0 {
			t.Fatalf("directory award exited %d: %s", code, out)
		}
		r.checkCalls(record+"\t--dry-run", "group\tcandidates\twork-team\t--json", record,
			"member\tinvite\tpat@example.test\t--circle\tbike-contractors")
	}
}

func TestPaidWorkFreelancerAward(t *testing.T) {
	r := newRig(t)
	r.budget = `{"min_cents":40000,"max_cents":80050,"contract":true,"currency":"USD"}`
	if out, code := r.run("job", "create", "926", "--min", "400", "--max", "800.50", "--app", "bikes", "--team", "crew", "--summary", "Fix imports"); code != 0 {
		t.Fatalf("create: %d %s", code, out)
	}
	r.checkCalls("sprint\tbudget\tset\t926\t--min\t400\t--max\t800.50\t--contract", "profile\tcard\tset\t--group\tcrew\tbio=Fix imports")
	post := []string{"job", "post", "926", "--venue", "freelancer", "--title", "Bikes"}
	if _, code := r.run(post...); code == 0 {
		t.Fatal("missing workflow check allowed post")
	}
	if out, code := r.run(append(post, "--workflow-compatible")...); code != 0 {
		t.Fatalf("post: %d %s", code, out)
	}
	r.checkCalls("sprint\tbudget\tshow\t926\t--json", "freelancer\tpost\t--title\tBikes\t--description\tFix imports\t--min\t400.00\t--max\t800.50\t--workflow-compatible")
	award := []string{"job", "award", "926", "--bidder", "Pat Lee", "--bid", "7", "--bidder-id", "55", "--workflow-compatible", "--amount"}
	if _, code := r.run(append(award, "600", "--email", "pat@example.test")...); code == 0 {
		t.Fatal("offsite invitation allowed")
	}
	if _, code := r.run(append(award, "900")...); code == 0 {
		t.Fatal("over-budget award allowed")
	}
	const record = "sprint\tbudget\tbid\t926\t--by\tPat Lee\t--amount\t600\t--venue\tfreelancer\t--ref\t7"
	r.checkCalls(strings.Replace(record, "600", "900", 1) + "\t--dry-run")
	if out, code := r.run(append(award, "600")...); code != 0 {
		t.Fatalf("award: %d %s", code, out)
	}
	r.checkCalls(record+"\t--dry-run", "freelancer\taward\t7\t--project\t101\t--bidder-id\t55\t--bidder\tPat Lee\t--amount\t600\t--workflow-compatible", record)
}

func TestPaidWorkSelfOnly(t *testing.T) {
	r := newRig(t)
	r.budget = `{"contract":false,"owner":"pat"}`
	if out, code := r.run("job", "create", "926", "--min", "400", "--max", "800", "--app", "bikes", "--team", "crew", "--summary", "Fix imports", "--self-work"); code != 0 {
		t.Fatalf("create: %d %s", code, out)
	}
	r.checkCalls("sprint\tbudget\tset\t926\t--min\t400\t--max\t800", "profile\tcard\tset\t--group\tcrew\tbio=Fix imports", "shape\tscope\tset\tshape\t--app\tbikes\t--circle\twork-apps")
	if _, code := r.run("job", "post", "926", "--venue", "freelancer", "--title", "Bikes", "--workflow-compatible"); code == 0 {
		t.Fatal("self-work cannot post to a contracting venue")
	}
	if out, code := r.run("job", "post", "926", "--venue", "directory"); code != 0 {
		t.Fatalf("post: %d %s", code, out)
	}
	r.checkCalls("directory\tpublish\t--public\t--app\tbikes\t--json", "group\topen\tcrew")
	if _, code := r.run("job", "award", "926", "--email", "pat@example.test", "--bidder", "someone-else", "--amount", "600"); code == 0 {
		t.Fatal("self-work awarded to a different agent")
	}
	r.checkCalls("sprint\tbudget\tbid\t926\t--by\tsomeone-else\t--amount\t600\t--venue\tdirectory\t--dry-run", "sprint\tbudget\tshow\t926\t--json")
}
