// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/qiangli/bash/interp"
	"github.com/qiangli/yoke/pkg/policy/coord"
)

// claimWait is how long @claim waits for its turn when it does not say.
const claimWait = 5 * time.Minute

// heldClaims are the claims that the code around a call holds. A background job
// may still run when the call that took the claim has ended: the last one inside
// gives it back, and who comes later takes it anew.
type heldClaims struct {
	req     coord.Request
	next    *heldClaims
	mu      sync.Mutex
	users   int
	release func()
}

func (h *heldClaims) enter() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.users == 0 {
		return false
	}
	h.users++
	return true
}

func (h *heldClaims) leave() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.users--; h.users == 0 {
		h.release()
	}
}

type heldClaimsKey struct{}

// claimDecorator holds a claim while the rest of the chain runs, as
// `bashy claim NAME --wait D -- COMMAND` does for a command: one ledger, one
// queue, and a kernel lock that ends with this process. When its turn does not
// come in time the body does not run, and the call ends with status 9.
func claimDecorator(stderr io.Writer) nativeDecoratorFunc {
	return func(ctx context.Context, c *nativeDecoratorCall, args []interp.DecoratorArg) error {
		if c.Advised != "" {
			return errors.New("claim is source-only and never applied by advice")
		}
		c.Stop = true
		name, wait := "", claimWait
		for i, a := range args {
			switch {
			case a.Name == "" && i == 0 || a.Name == "name" && name == "":
				name = strings.TrimSpace(a.Value)
			case a.Name == "wait":
				d, err := time.ParseDuration(strings.TrimSpace(a.Value))
				if err != nil || d < 0 {
					return fmt.Errorf("claim wait must be a duration such as %q, got %q", "5m", a.Value)
				}
				wait = d
			default:
				return fmt.Errorf("claim takes a name and wait, e.g. claim(%q, wait: %q)", "path:$PWD", "5m")
			}
		}
		if name == "" {
			return fmt.Errorf("claim takes the name of what is claimed, e.g. claim(%q)", "path:$PWD")
		}
		ref := coord.ParseRef(name)
		ref.Name = strings.TrimSpace(ref.Name)
		directory := ""
		if ref.Kind == "path" && !filepath.IsAbs(ref.Name) {
			var err error
			directory, err = claimShellDirectory(ctx, c)
			if err != nil {
				return err
			}
		}
		req := (coord.Request{
			Ref: ref, Directory: directory, Holder: coord.Self(), Intent: "script " + c.Site, Story: strings.TrimSpace(os.Getenv("WEAVE_STORY")), Mode: coord.ModeAttached, Wait: wait,
		}).Prepare()
		around, _ := ctx.Value(heldClaimsKey{}).(*heldClaims)
		for h := around; h != nil; h = h.next {
			if h.req.SameTarget(req) && h.enter() { // it is ours already
				defer h.leave()
				c.Next(ctx)
				return nil
			}
		}
		if code, refused := agentIdentityGate([]string{"claim", "path:."}, stderr); refused {
			c.Status = code
			return nil
		}
		if done, ours := req.HeldAround(); ours { // by a bashy claim that started this script
			held := &heldClaims{req: req, next: around, users: 1, release: done}
			defer held.leave()
			c.Next(context.WithValue(ctx, heldClaimsKey{}, held))
			return nil
		}
		g, lock, err := coord.AcquireAttachedRef(ctx, req)
		if err != nil {
			var conflict *coord.Conflict
			if errors.As(err, &conflict) {
				fmt.Fprint(stderr, conflict.Error())
			}
			fmt.Fprintf(stderr, "%s: not run: no claim on %s within %s: exit %d\n", c.Name, name, wait, coord.ExitConflict)
			if conflict == nil {
				fmt.Fprintf(stderr, "bashy: claim: %v\n", err)
			}
			c.Status = coord.ExitConflict
			return nil
		}
		held := &heldClaims{req: req, next: around, users: 1, release: func() {
			if err := coord.ReleaseAttached(coord.DefaultDir(), g.Claim, lock); err != nil {
				fmt.Fprintf(stderr, "bashy: claim %s: %v\n", name, err)
			}
		}}
		defer held.leave()
		c.Next(context.WithValue(ctx, heldClaimsKey{}, held))
		return nil
	}
}

// Run pwd in the decorated call's shell frame. The process directory may
// differ after cd, especially in a subshell or a function.
func claimShellDirectory(ctx context.Context, c *nativeDecoratorCall) (string, error) {
	f, err := os.CreateTemp("", "bashy-claim-pwd-")
	if err != nil {
		return "", err
	}
	name := f.Name()
	_ = f.Close()
	defer os.Remove(name)
	quoted := "'" + strings.ReplaceAll(name, "'", "'\\''") + "'"
	if c.Run(ctx, "builtin pwd -P > "+quoted, nil) != 0 {
		return "", fmt.Errorf("claim: cannot read the shell's current folder")
	}
	data, err := os.ReadFile(name)
	if err != nil {
		return "", err
	}
	directory := strings.TrimSuffix(string(data), "\n")
	if directory == "" {
		return "", fmt.Errorf("claim: shell has no current folder")
	}
	return directory, nil
}
