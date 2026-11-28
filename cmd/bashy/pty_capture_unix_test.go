//go:build unix

package main

// PTY capture helpers for the bashy front-door tests moved from
// bashsharp/cli (Sprint 746 U3); copied unchanged from
// bashsharp/cli/interactive_vsc_unix_test.go and
// jobcontrol_autoMonitor_vsc_unix_test.go.

import (
	"bytes"
	"os"
	"sync"
	"testing"
	"time"
)

type ptyCapture struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	notify chan struct{}
}

func startPTYCapture(ptmx *os.File) *ptyCapture {
	c := &ptyCapture{notify: make(chan struct{}, 1)}
	go func() {
		buf := make([]byte, 1024)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				c.mu.Lock()
				c.buf.Write(buf[:n])
				c.mu.Unlock()
				select {
				case c.notify <- struct{}{}:
				default:
				}
			}
			if err != nil {
				return
			}
		}
	}()
	return c
}

func (c *ptyCapture) waitFor(t *testing.T, want []byte, timeout time.Duration) []byte {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		c.mu.Lock()
		got := append([]byte(nil), c.buf.Bytes()...)
		c.mu.Unlock()
		if bytes.Contains(got, want) {
			return got
		}
		select {
		case <-c.notify:
		case <-timer.C:
			t.Fatalf("PTY output never contained %q; got %q", want, got)
		}
	}
}

func (c *ptyCapture) waitForCount(t *testing.T, want []byte, count int, timeout time.Duration) []byte {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		c.mu.Lock()
		got := append([]byte(nil), c.buf.Bytes()...)
		c.mu.Unlock()
		if bytes.Count(got, want) >= count {
			return got
		}
		select {
		case <-c.notify:
		case <-timer.C:
			t.Fatalf("PTY output contained %d copies of %q, want %d; got %q", bytes.Count(got, want), want, count, got)
		}
	}
}

func (c *ptyCapture) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.Len()
}

// waitForFrom is [ptyCapture.waitFor] restricted to the buffer captured
// after offset, so a marker left over from an earlier round trip cannot
// satisfy a wait meant for the next one.
func (c *ptyCapture) waitForFrom(t *testing.T, offset int, want []byte, timeout time.Duration) []byte {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		c.mu.Lock()
		full := c.buf.Bytes()
		var tail []byte
		if offset < len(full) {
			tail = append([]byte(nil), full[offset:]...)
		}
		c.mu.Unlock()
		if bytes.Contains(tail, want) {
			return tail
		}
		select {
		case <-c.notify:
		case <-timer.C:
			t.Fatalf("PTY output never contained %q after offset %d; got %q", want, offset, tail)
		}
	}
}
