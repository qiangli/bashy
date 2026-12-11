package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestWaitExpiredNeverProbes(t *testing.T) {
	ctx, cancel := context.WithDeadline(context.Background(), time.Time{})
	defer cancel()
	err := waitFor(ctx, time.Second, "console port", func(context.Context) error {
		t.Fatal("expired wait probed readiness")
		return nil
	})
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "console port") {
		t.Fatalf("missing deadline or target: %v", err)
	}
}

func TestWaitLateSuccessFails(t *testing.T) {
	err := waitFor(context.Background(), time.Millisecond, "console port", func(ctx context.Context) error {
		<-ctx.Done()
		return nil
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("late probe passed: %v", err)
	}
}

func TestWaitRetainsProbeFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := waitFor(ctx, time.Second, "mount registration", func(context.Context) error {
		cancel()
		panic("unknown app")
	})
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "mount registration") || !strings.Contains(err.Error(), "unknown app") {
		t.Fatalf("lost wait cause: %v", err)
	}
}

func TestWaitRetriesUntilReady(t *testing.T) {
	calls := 0
	err := waitFor(context.Background(), time.Second, "console port", func(context.Context) error {
		calls++
		if calls == 1 {
			return errors.New("connection refused")
		}
		return nil
	})
	if err != nil || calls != 2 {
		t.Fatalf("calls=%d error=%v", calls, err)
	}
}
