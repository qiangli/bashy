package agentos

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"os"
	"path/filepath"
	"time"

	"github.com/qiangli/coreutils/pkg/lockfile"
	"github.com/qiangli/yoke/pkg/agentpool"
	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/weave"
)

func mailSupervisorReport(ctx context.Context, owner, key, body string) error {
	return sendSupervisorNotice(owner, key, body, func(args ...string) ([]byte, error) {
		var out bytes.Buffer
		if runStewardCommand(ctx, &out, os.Environ(), args...) != 0 {
			return nil, fmt.Errorf("supervise: mail for %s pending; check the owner's Google connection", key)
		}
		return out.Bytes(), nil
	})
}

// A restart between Gmail accepting a message and the journal write can
// lose the receipt. Look in Sent for the item marker before sending again.
func sendSupervisorNotice(owner, key, body string, run func(...string) ([]byte, error)) error {
	addr, err := mail.ParseAddress(owner)
	if err != nil || addr.Address != owner {
		return errors.New("supervise: pair an owner email for notices")
	}
	marker := fmt.Sprintf("supervise%x", sha256.Sum256([]byte(key)))
	data, err := run("google", "gmail-list", "account="+owner, "q=in:sent to:"+owner+" subject:"+marker, "maxResults=1")
	if err != nil {
		return err
	}
	var result struct{ Messages []struct{ ID string } }
	if err = json.Unmarshal(data, &result); err != nil {
		return fmt.Errorf("supervise: check sent notices: %w", err)
	}
	if len(result.Messages) > 0 {
		return nil
	}
	data, err = run("google", "gmail-send", "account="+owner, "to="+owner, "subject=Supervisor report "+marker, "body="+body)
	if err != nil {
		return err
	}
	var receipt struct{ ID string }
	if json.Unmarshal(data, &receipt) != nil || receipt.ID == "" {
		return errors.New("supervise: missing Google mail receipt")
	}
	return nil
}

// The existing auto journal feeds Today and records mail receipts. Drain
// retries independently of pool capacity, including after a steward restart.
func supervisorReports(ctx context.Context, home string, p *agentpool.Pool, items []supervision, d superviseDeps) error {
	if err := os.MkdirAll(p.Dir, 0700); err != nil {
		return err
	}
	lock, err := lockfile.AcquireWithin(filepath.Join(p.Dir, "supervise.lock"), time.Second, lockfile.Holder{Intent: "supervisor notices"})
	if err != nil {
		return err
	}
	defer lock.Release()
	log, err := state.ReadAutoLog(home)
	if err != nil {
		return err
	}
	reports := map[string]state.AutoDecision{}
	sent := map[string]bool{}
	for _, row := range log {
		if row.Source != "supervise" {
			continue
		}
		switch row.Result {
		case "report":
			reports[row.Ref] = row
		case "mailed":
			sent[row.Ref] = true
		}
	}
	closed := map[string]bool{}
	for _, item := range items {
		if item.done {
			closed[item.Item] = true
		}
	}
	sessions, err := p.Sessions()
	if err != nil {
		return err
	}
	var failures []error
	for _, x := range sessions {
		if x.Lease == "" || x.Request == nil || x.Request.Role != "supervisor" || !closed[x.Request.Item] {
			continue
		}
		key := x.Request.Item
		if _, ok := reports[key]; !ok {
			body, err := weave.SupervisorReport(key, x.ID)
			if err != nil {
				return err
			}
			if body == "" {
				continue
			}
			row := state.AutoDecision{Event: "verdict", Source: "supervise", Result: "report", Ref: key, Agent: x.ID, Principal: d.owner, Detail: body}
			if err = state.LogAuto(home, row); err != nil {
				return err
			}
			reports[key] = row
		}
		if err := p.Release(ctx, x.Lease); err != nil {
			failures = append(failures, err)
		}
	}
	for key, row := range reports {
		if sent[key] || row.Principal != d.owner {
			continue
		}
		if err := d.mail(ctx, d.owner, key, row.Detail); err != nil {
			failures = append(failures, err)
			continue
		}
		if err := state.LogAuto(home, state.AutoDecision{Event: "verdict", Source: "supervise", Result: "mailed", Ref: key}); err != nil {
			return err
		}
	}
	return errors.Join(failures...)
}
