package agentos

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"github.com/qiangli/yoke/pkg/browser/visits"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/shape/verify"
	"github.com/qiangli/yoke/pkg/src"
	srchome "github.com/qiangli/yoke/pkg/src/home"
)

func genieVisits(home string) ([]string, error) { return visits.URLs(home) }

func genieRetire(ctx context.Context, home, p string, now time.Time) error {
	apps, _ := fleet.New(fleet.WithoutCloudOverlay()).Apps()
	var errs []error
	for _, app := range apps {
		if !state.AutoEnabled(home) {
			break
		}
		if !app.IsShaped() {
			continue
		}
		s, e := state.OpenAt(home, app.Name, p)
		if e != nil {
			return e
		}
		st, e := s.Read()
		if e != nil {
			errs = append(errs, e)
			continue
		}
		if !st.Genie.Due(now) || st.ActiveRevision != st.Genie.Revision {
			continue
		}
		_, e = src.UndoSealed(ctx, home, app.Name, p, src.RestoreSealedOptions{System: true, Retire: true, GenieRevision: st.ActiveRevision})
		if e != nil && !errors.Is(e, src.ErrStaleBase) {
			errs = append(errs, e)
		}
	}
	return errors.Join(errs...)
}

var readingName = regexp.MustCompile("^reading-[0-9a-f]{16}$")

// A read-only reading tracker. Only the count crosses into the source
// tree. No URLs, titles, queries or executable input come from the log.
func genieNewApp(ctx context.Context, home, p, name string, w shape.Wish) error {
	if !readingName.MatchString(name) || name != w.Source.Ref || home != src.Home() || !state.AutoEnabled(home) {
		return nil
	}
	cat := fleet.New(fleet.WithoutCloudOverlay())
	if _, ok := cat.App(name); ok {
		return nil
	}
	dest := srchome.LocalCheckout(home, name)
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		return nil
	}
	if _, e := os.Lstat(filepath.Join(home, "src", name)); !os.IsNotExist(e) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return err
	}
	work, err := os.MkdirTemp(filepath.Dir(dest), ".genie-reading-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	var count int
	if _, err = fmt.Sscanf(w.Evidence, "you read or searched for the same subject %d times", &count); err != nil || count < 3 {
		return errors.New("insufficient reading evidence; check bashy shape auto log")
	}
	dir := filepath.Join(work, name)
	rev, err := fleet.SeedShapedSource(dir, "Local reading tracker", func(root string) error {
		files := map[string]string{
			"shaped.json":         "{}\n",
			"contract.bsh":        "@effects(\"read\")\n",
			"checks/smoke.bsh":    "set -eu\ntest -s public/index.html\ntest -s reading.bsh\n",
			"public/reading.json": fmt.Sprintf(`{"reads":%d}`, count),
			"reading.bsh":         fmt.Sprintf("# Usage: reading --json\nprintf '%%s\\n' '{\"reads\":%d}'\n", count),
			"public/index.html": fmt.Sprintf(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Reading tracker</title>
 <style>body{font:18px system-ui;background:#faf7ef;color:#263e36;margin:10vh auto;max-width:32rem;padding:1rem}strong{font:5rem Georgia;display:block}p{line-height:1.6}</style>
 <main><h1>Reading tracker</h1><strong>%d</strong><p>Reads or searches on this subject when this tracker was created.</p></main></html>`, count),
		}
		for rel, body := range files {
			path := filepath.Join(root, rel)
			if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
				return e
			}
			if e := os.WriteFile(path, []byte(body), 0600); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	drop := func(e error) error {
		return state.LogAuto(home, state.AutoDecision{Source: "genie", Principal: p, App: name, Event: "trigger", Ref: name, Result: "dropped", Detail: e.Error()})
	}
	if err = shape.GenieGate(ctx, dir, nil, adapterembed.FS); err != nil {
		return drop(err)
	}
	report, err := verify.Run(ctx, verify.Options{Home: home, RepoDir: dir, BaseSHA: rev, CandidateSHA: rev, Principal: p})
	if err != nil {
		return drop(err)
	}
	if !report.Passed() {
		return drop(errors.New(report.Record.Reason))
	}
	s, err := state.OpenAt(home, name, p)
	if err != nil {
		return err
	}
	if _, err = os.Lstat(s.StatePath()); !os.IsNotExist(err) || !state.AutoEnabled(home) {
		return nil
	}
	if _, ok := cat.App(name); ok {
		return nil
	}
	st := state.State{ActiveRevision: rev}
	if err = st.StartGenie(rev, name, w.Request, true); err != nil {
		return err
	}
	// Install the verified Git tree intact. Importing a plain directory
	// would assign it a new commit and invalidate the sealed evidence.
	if err = os.Rename(dir, dest); err != nil {
		return err
	}
	if err = s.Write(st); err != nil {
		_ = os.Rename(dest, dir)
		return err
	}
	if err = cat.SaveApp(fleet.App{Name: name, Type: fleet.AppTypeShaped, Label: "Reading tracker", Source: dest, Auth: "system"}); err != nil {
		_ = os.Rename(dest, dir)
		_ = os.Remove(s.StatePath())
		return err
	}
	return state.LogAuto(home, state.AutoDecision{Source: "genie", Principal: p, App: name, Event: "trigger", Ref: name, Result: "activated", Rev: rev})
}
