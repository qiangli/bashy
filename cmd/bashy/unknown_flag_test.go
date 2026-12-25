package main

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/feedback"
)

// A wish triggered from the real bashy binary reaches pkg/feedback, keeps the
// repeat count, and never records option values or operands.
func TestRealBashyWishReachesFeedback(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "bashy-home")
	env := []string{
		"BASHY_HOME=" + home,
		"BASHY_FEEDBACK=",
		"BASHY_TODO_DIR=" + filepath.Join(dir, "todo"),
	}

	_, stderr, code := runBashyEntry(t, dir, env, "claim", "--note", "s3cret-value", "--intent=edge-secret")
	if code == 0 || !strings.Contains(stderr, "no flag of this command is close to --note") {
		t.Fatalf("first run: exit=%d stderr=%s", code, stderr)
	}
	_, stderr, code = runBashyEntry(t, dir, env, "claim", "--note", "again-secret")
	if code == 0 || !strings.Contains(stderr, "--note was asked of this command 2 times on this host") {
		t.Fatalf("second run: exit=%d stderr=%s", code, stderr)
	}
	_, stderr, code = runBashyEntry(t, dir, env, "-c", "cal --bogus-flag=cal-secret")
	if code != 2 || !strings.Contains(stderr, "--bogus-flag is recorded as a missing flag") {
		t.Fatalf("shell tool run: exit=%d stderr=%s", code, stderr)
	}

	stdout, stderr, code := runBashyEntry(t, dir, env, "feedback", "ls", "--json")
	if code != 0 {
		t.Fatalf("feedback ls: exit=%d stderr=%s", code, stderr)
	}
	for _, secret := range []string{"s3cret-value", "edge-secret", "again-secret", "cal-secret"} {
		if strings.Contains(stdout, secret) {
			t.Fatalf("feedback recorded secret %q:\n%s", secret, stdout)
		}
	}
	var defects []feedback.Record
	if err := json.Unmarshal([]byte(stdout), &defects); err != nil || len(defects) != 2 {
		t.Fatalf("defects = %+v, err=%v\nraw=%s", defects, err, stdout)
	}
	byVerb := map[string]feedback.Record{}
	for _, d := range defects {
		byVerb[d.Verb] = d
	}
	if d := byVerb["bashy claim"]; d.Class != "flag-wish" || d.Count != 2 || d.Code != 2 || !reflect.DeepEqual(d.Flags, []string{"--note"}) {
		t.Fatalf("bashy claim defect = %+v", d)
	}
	if d := byVerb["bashy cal"]; d.Class != "flag-wish" || d.Count != 1 || d.Code != 2 || !reflect.DeepEqual(d.Flags, []string{"--bogus-flag"}) {
		t.Fatalf("bashy cal defect = %+v", d)
	}
}
