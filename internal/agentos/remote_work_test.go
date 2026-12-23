package agentos

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/qiangli/yoke/pkg/broker"
	"github.com/qiangli/yoke/pkg/coopauth"
	"github.com/qiangli/yoke/pkg/offer"
)

// Stand in only for the local app registry. The offer, schema and story
// commands operate on their real stores under the fixture home.
func init() {
	if os.Getenv("BASHY_TEST_WORK_APPS") != "fixture" || len(os.Args) < 3 || os.Args[1] != "apps" {
		return
	}
	switch os.Args[2] {
	case "list":
		fmt.Println(`{"apps":[]}`)
	case "secret":
		fmt.Println("fake-work-app")
	case "share", "rm", "add":
	default:
		os.Exit(2)
	}
	os.Exit(0)
}

func workTestCLI(t *testing.T, args ...string) error {
	t.Helper()
	cmd := remoteCmd()
	cmd.SetArgs(append([]string{"work"}, args...))
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	return cmd.ExecuteContext(t.Context())
}

func workTestSet(t *testing.T) (string, remoteBinding) {
	t.Helper()
	b := remoteSprintFixture(t)
	bin := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(exe, filepath.Join(bin, "outpost")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("BASHY_TEST_WORK_APPS", "fixture")
	t.Setenv("BASHY_COMMANDS_DIR", t.TempDir())
	t.Setenv("BASHY_HOME", t.TempDir())
	if err = workTestCLI(t, "offer", "sprint", "1", "--group", "contractors", "--repo", b.Repo); err != nil {
		t.Fatal(err)
	}
	dir, err := broker.OffersDir()
	if err != nil {
		t.Fatal(err)
	}
	set, err := loadWork(filepath.Join(dir, "work-sprint"))
	if err != nil {
		t.Fatal(err)
	}
	return dir, set
}

func TestRemoteSprintOffer(t *testing.T) {
	dir, b := workTestSet(t)
	for _, a := range workActions["sprint"] {
		cmd := a.command("sprint")
		rec, err := broker.LoadOffer(dir, cmd.Name)
		if err != nil || rec.WorkSet != b.Generation || len(rec.Audience.Groups) != 1 || rec.Audience.Groups[0] != "contractors" {
			t.Fatal(cmd.Name, err)
		}
		def, err := offer.Offerable(registeredCatalog(), cmd.Name)
		if err != nil || def.Class != "tool" || def.Input["type"] != "object" {
			t.Fatal(cmd.Name, err)
		}
		if _, err = json.Marshal(def); err != nil {
			t.Fatal(err)
		}
	}
	if err := workTestCLI(t, "offer", "worker", "1", "--group", "contractors"); err == nil {
		t.Fatal("shared worker set")
	}
	if err := workTestCLI(t, "offer", "worker", "1", "--owner"); err != nil {
		t.Fatal(err)
	}
	for _, a := range workActions["worker"] {
		rec, err := broker.LoadOffer(dir, a.command("worker").Name)
		if err != nil || !rec.Audience.Owner {
			t.Fatal(a.action, err)
		}
	}
}

func TestRemoteSprintRevoke(t *testing.T) {
	dir, b := workTestSet(t)
	caller := coopauth.OfferCaller{User: "member@example.test", Relation: coopauth.RelMember}
	call := func() error {
		_, err := invokeWork(t.Context(), "work-sprint-see", b.Generation, caller, nil)
		return err
	}
	if err := call(); err != nil {
		t.Fatal(err)
	}
	if err := workTestCLI(t, "stop", "sprint", "1"); err != nil {
		t.Fatal(err)
	}
	for _, a := range workActions["sprint"] {
		name := a.command("sprint").Name
		if _, err := broker.LoadOffer(dir, name); !os.IsNotExist(err) {
			t.Fatal("offer remained", name, err)
		}
		if _, ok := registeredCatalog().Command(name); ok {
			t.Fatal("command remained", name)
		}
	}
	if call() == nil {
		t.Fatal("stale call admitted")
	}
	if err := workTestCLI(t, "offer", "sprint", "1", "--email", "member@example.test"); err != nil {
		t.Fatal(err)
	}
	if call() == nil {
		t.Fatal("old binding revived")
	}
}
