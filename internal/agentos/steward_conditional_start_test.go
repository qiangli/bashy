package agentos

import (
	"context"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/steward"
)

func TestStewardConditionalStartPrivateEpoch(t *testing.T) {
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	t.Setenv(steward.EpochEnv, "page-epoch")
	oldSelect, oldSpawn, oldPreflight := selectHostStewardAgent, spawnStewardChild, preflightStewardAgent
	t.Cleanup(func() {
		selectHostStewardAgent, spawnStewardChild, preflightStewardAgent = oldSelect, oldSpawn, oldPreflight
	})
	chosen := stewardCandidate{Name: "chosen", Binding: "tool:exact-model", Tool: "tool", Model: "exact-model", Band: 4}
	selectHostStewardAgent = func(string, string, int) (*stewardSelection, error) { return &stewardSelection{Chosen: chosen}, nil }
	preflight := false
	preflightStewardAgent = func(string, *stewardSession, stewardStartOptions) error { preflight = true; return nil }
	spawned := false
	spawnStewardChild = func(opt stewardStartOptions, _ string) (int, error) {
		spawned = true
		if opt.childEpoch != 42 {
			t.Fatalf("child epoch = %d", opt.childEpoch)
		}
		env := stewardSupervisorEnv(os.Environ(), opt.childEpoch)
		count := 0
		for _, v := range env {
			if strings.HasPrefix(v, steward.EpochEnv+"=") {
				count++
				if v != steward.EpochEnv+"=42" {
					t.Fatalf("child env: %s", v)
				}
			}
		}
		if count != 1 {
			t.Fatalf("epoch entries = %d", count)
		}
		return os.Getpid(), nil
	}
	opt := stewardStartOptions{conditionalAcquire: func(c stewardCandidate) (uint64, error) {
		if !preflight || !reflect.DeepEqual(c, chosen) {
			t.Fatalf("preflight=%v candidate=%+v", preflight, c)
		}
		if os.Getenv(steward.EpochEnv) != "page-epoch" {
			t.Fatal("page environment changed before acquisition")
		}
		return 42, nil
	}}
	if err := startStewardSession(context.Background(), io.Discard, io.Discard, opt); err != nil {
		t.Fatal(err)
	}
	sess, err := loadStewardSession()
	if err != nil || sess == nil || sess.Epoch != 42 || !sess.SeatHeld || sess.Binding != chosen.Binding || !spawned {
		t.Fatalf("session=%+v spawned=%v err=%v", sess, spawned, err)
	}
	if os.Getenv(steward.EpochEnv) != "page-epoch" {
		t.Fatal("page environment changed")
	}
}

func TestStewardConditionalStartRefusals(t *testing.T) {
	t.Run("running", func(t *testing.T) {
		hermeticStewardEnv(t)
		if err := saveStewardSession(&stewardSession{Agent: "same", SupervisorPID: os.Getpid()}); err != nil {
			t.Fatal(err)
		}
		called := false
		err := startStewardSession(context.Background(), io.Discard, io.Discard, stewardStartOptions{AgentName: "same", Force: true, conditionalAcquire: func(stewardCandidate) (uint64, error) { called = true; return 1, nil }})
		if err == nil || called {
			t.Fatalf("err=%v called=%v", err, called)
		}
	})
	t.Run("preflight", func(t *testing.T) {
		hermeticStewardEnv(t)
		stubStewardLaunch(t, "candidate")
		preflightStewardAgent = func(string, *stewardSession, stewardStartOptions) error { return errors.New("blocked") }
		called := false
		err := startStewardSession(context.Background(), io.Discard, io.Discard, stewardStartOptions{conditionalAcquire: func(stewardCandidate) (uint64, error) { called = true; return 1, nil }})
		if err == nil || called {
			t.Fatalf("err=%v called=%v", err, called)
		}
	})
	t.Run("acquisition error", func(t *testing.T) {
		hermeticStewardEnv(t)
		spawned := stubStewardLaunch(t, "candidate")
		err := startStewardSession(context.Background(), io.Discard, io.Discard, stewardStartOptions{conditionalAcquire: func(stewardCandidate) (uint64, error) { return 0, errors.New("denied") }})
		if err == nil || *spawned != 0 {
			t.Fatalf("err=%v spawned=%d", err, *spawned)
		}
	})
}
