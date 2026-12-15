package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/qiangli/coreutils/pkg/lockfile"
	"github.com/qiangli/yoke/pkg/agentpool"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/src"
	"github.com/qiangli/yoke/pkg/todo"
)

// The marker lives beside the executable. Neither settings nor a writable
// ledger can supply an executable path. Publish it last, after approval.
type pendingBashy struct {
	From, To, Installed, Candidate, Root string
}

var approveBashy = ask.PollUpgrade
var probeBashy = func(ctx context.Context, exe, tag string) error {
	run := func(args ...string) (string, error) {
		c := exec.CommandContext(ctx, exe, args...)
		c.Env = append(os.Environ(), updateCheckChildEnv+"=1", "BASHY_UPKEEP=off", "BASH_ENV=", "ENV=")
		out, err := c.Output()
		return string(out), err
	}
	return checkBashyProbe(tag, run)
}

func checkBashyProbe(tag string, run func(...string) (string, error)) error {
	banner, err := run("--version")
	if err != nil {
		return err
	}
	if !matchingProductBanner(banner, tag) {
		return fmt.Errorf("expected bashy %s; inspect bashy upkeep log", tag)
	}
	out, err := run("--noprofile", "--norc", "-c", "printf '%s' $((6*7))")
	if err != nil {
		return err
	}
	if out != "42" {
		return errors.New("shell probe failed; inspect bashy upkeep log")
	}
	return nil
}

func bashyAvailable() error {
	p := agentpool.Pool{Dir: filepath.Join(src.Home(), "fleet", "pool")}
	sessions, err := p.Sessions()
	if err != nil {
		return err
	}
	for _, s := range sessions {
		if s.Lease != "" && s.Agent.Tool == "bashy" {
			return errors.New("bashy is leased; retry after the session with bashy upkeep run")
		}
	}
	return nil
}

func bashyUpkeepTarget() upkeepTarget {
	return upkeepTarget{
		name: "bashy", priority: "p0",
		current: updateCurrentVersion, skip: updateCheckSkipReason,
		latest: func(ctx context.Context) (string, error) {
			tag, err := updateLatestTag(ctx)
			if err != nil {
				return "", err
			}
			st := loadUpdateState()
			st.Latest, st.CheckedAt, st.Error = tag, time.Now().UTC(), ""
			return tag, saveUpdateState(st)
		},
		stage: stageBashy,
		apply: func(exe string) error {
			if err := installExecutable(exe, exe+".previous"); err != nil {
				return err
			}
			return installExecutable(exe+".next", exe)
		},
		verify:   probeBashy,
		rollback: func(exe string) error { return installExecutable(exe+".previous", exe) },
	}
}

// Different homes can share an installation. Lock the executable as well
// as the home ledger while publishing or consuming a staged release.
func claimBashy(exe string) (*lockfile.Lock, error) {
	return lockfile.TryAcquire(exe+".upkeep.lock", lockfile.Holder{Intent: "bashy upgrade"})
}

var errUpkeepWait = errors.New("upkeep pending")

func stageBashy(ctx context.Context, r *upkeepRun) error {
	exe, err := updateExecutable()
	if err != nil {
		return err
	}
	if filepath.Base(exe) != releaseBinaryName() {
		return errors.New("use the installed bashy for bashy upkeep run")
	}
	if err := bashyAvailable(); err != nil {
		return fmt.Errorf("%w: %v", errUpkeepWait, err)
	}
	if r.Mode.Value == "apply" {
		claim, err := claimBashy(exe)
		if err != nil {
			return err
		}
		defer claim.Release()
	}
	if _, err := os.Stat(exe + ".next.json"); err == nil {
		return fmt.Errorf("%w: staged for next start", errUpkeepWait)
	} else if !os.IsNotExist(err) {
		return err
	}
	members, err := updateFetchMembers(ctx, r.Latest)
	if err != nil {
		return err
	}
	incoming := members[releaseBinaryName()]
	if err := refuseSelfDowngrade(exe, incoming, false); err != nil {
		return err
	}
	sum, err := fileSHA256(incoming)
	if err != nil {
		return err
	}
	if err := r.check(ctx); err != nil {
		return err
	}
	st := loadUpdateState()
	st.Latest, st.Fetched, st.CheckedAt, st.Error = r.Latest, r.Latest, time.Now().UTC(), ""
	if err := saveUpdateState(st); err != nil {
		return err
	}
	if r.Mode.Value == "fetch" {
		return nil
	}
	old, err := fileSHA256(exe)
	if err != nil {
		return err
	}
	if err := approveBashy(ctx, "bashy", r.Current, r.Latest, sum, "bashy self update --version "+r.Current, &r.budget().Approval); err != nil {
		return fmt.Errorf("%w: %v", errUpkeepWait, err)
	}
	if err := r.record("decide", "approved"); err != nil {
		return err
	}
	if err := r.check(ctx); err != nil {
		return err
	}
	if err := installExecutable(incoming, exe+".next"); err != nil {
		return err
	}
	data, err := json.Marshal(pendingBashy{From: r.Current, To: r.Latest, Installed: old, Candidate: sum, Root: r.Root})
	if err != nil {
		return err
	}
	return writeFileAtomic(exe+".next.json", data)
}

func activateBashy(ctx context.Context) error {
	if os.Getenv(updateCheckChildEnv) != "" || os.Getenv(stewardCheckEnv) == "1" {
		return nil
	}
	exe, err := updateExecutable()
	if err != nil || filepath.Base(exe) != releaseBinaryName() {
		return nil
	}
	marker := exe + ".next.json"
	if _, err := os.Stat(marker); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	t := bashyUpkeepTarget()
	if t.skip() != "" {
		return nil
	}
	lock, err := lockfile.TryAcquire(upkeepPath("run.lock"), lockfile.Holder{Intent: "activate bashy"})
	if errors.Is(err, lockfile.ErrHeld) {
		return nil
	}
	if err != nil {
		return err
	}
	defer lock.Release()
	claim, err := claimBashy(exe)
	if errors.Is(err, lockfile.ErrHeld) {
		return nil
	}
	if err != nil {
		return err
	}
	defer claim.Release()
	data, err := os.ReadFile(marker)
	if err != nil {
		return err
	}
	var p pendingBashy
	if err = json.Unmarshal(data, &p); err != nil {
		return err
	}
	c, err := readUpkeepConfig()
	if err != nil {
		return err
	}
	s, err := c.resolve(t, upkeepOptions{})
	if err != nil {
		return err
	}
	last, err := upkeepHistory(nil)
	if err != nil {
		return err
	}
	r := last[t.name]
	b := r.Budgets[p.To]
	if b == nil || b.Root == "" || b.Root != p.Root || b.Quarantined {
		return nil
	}
	r.Root, r.Latest, r.Current, r.upkeepSettings = p.Root, p.To, t.current(), s
	if s.Mode.Value != "apply" || !inUpkeepChannel(p.From, p.To, s.Channel.Value) {
		return r.record("skip", "activation disabled")
	}
	if err := bashyAvailable(); err != nil {
		return r.record("skip", err.Error())
	}
	ctx, cancel := context.WithTimeout(ctx, s.duration("wall"))
	defer cancel()
	if err := r.check(ctx); err != nil {
		return r.stop(err.Error())
	}
	old, err := fileSHA256(exe)
	if err != nil {
		return err
	}
	// A later start can finish verification after an interrupted swap.
	if old != p.Candidate {
		info, err := os.Stat(marker)
		if err != nil {
			return err
		}
		if time.Since(info.ModTime()) >= 7*24*time.Hour || old != p.Installed || r.Current != p.From {
			b.Staged = false
			b.Approval = ""
			return errors.Join(os.Remove(marker), os.Remove(exe+".next"), r.record("skip", "stage expired or installation changed"))
		}
		sum, err := fileSHA256(exe + ".next")
		if err != nil || sum != p.Candidate {
			b.Staged = false
			cause := errors.New("staged checksum mismatch; run bashy upkeep run to restage")
			return errors.Join(cause, os.Remove(marker), os.Remove(exe+".next"), r.failure(ctx, "apply", cause))
		}
		if err := r.record("apply", "swap"); err != nil {
			return err
		}
		if err := r.check(ctx); err != nil {
			return r.stop(err.Error())
		}
		if err := t.apply(exe); err != nil {
			b.Staged = false
			return errors.Join(err, os.Remove(marker), r.failure(ctx, "apply", err))
		}
	}
	err = r.check(ctx)
	if err == nil {
		probe, cancel := context.WithTimeout(ctx, time.Minute)
		err = t.verify(probe, exe, p.To)
		cancel()
	}
	if err != nil {
		// Recovery is mandatory even when the deadline or the ledger failed.
		rollback := t.rollback(exe)
		result := "restored"
		if rollback != nil {
			result = rollback.Error()
		} else {
			b.Staged = false
			b.Quarantined = !errors.Is(err, errNeedsChange)
		}
		logErr := r.record("verify", err.Error())
		logErr = errors.Join(logErr, r.record("rollback", result))
		if rollback == nil {
			logErr = errors.Join(logErr, os.Remove(marker), os.Remove(exe+".next"))
		}
		return errors.Join(err, rollback, logErr, r.failure(context.WithoutCancel(ctx), "settle", err))
	}
	r.Current = p.To
	if err := r.record("verify", "passed"); err != nil {
		return err
	}
	st, err := todo.UserStoreAt(src.Home(), "steward")
	if err != nil {
		return err
	}
	if _, err := todo.SetStatus(st, r.Root, "done"); err != nil {
		return err
	}
	b.Staged = false
	if err := r.record("settle", "applied"); err != nil {
		return err
	}
	return errors.Join(os.Remove(marker), os.Remove(exe+".next"))
}
