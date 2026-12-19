package agentos

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	ygit "github.com/qiangli/yoke/git"
	"github.com/qiangli/yoke/pkg/gate"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/shape/evidence"
	"github.com/qiangli/yoke/pkg/shape/selfbin"
	"github.com/qiangli/yoke/pkg/shape/verify"
	"github.com/qiangli/yoke/pkg/src"
)

const shapeSrcPrefix = "src/"
const shapeSrcBranchPrefix = "shape/"

// shapeSourceNotice receives the one-line notices of a source wish.
var shapeSourceNotice io.Writer = os.Stderr

func executeShapeSource(ctx context.Context, r shapeCLIRequest, selector string) (any, error) {
	if r.Caller != nil && r.Caller.Tier != siteTierOwner {
		return nil, fmt.Errorf("shape: managed source checkouts require the host owner tier. Ask the host owner to run %s", r.Verb)
	}
	if r.Remote != "" {
		return nil, errors.New("shape: use the host CLI or the typed gateway tools for a managed source checkout")
	}
	home := src.Home()
	dir, err := src.ResolveCheckout(home, selector)
	if err != nil {
		return nil, err
	}
	matches := func(pr src.PR) bool {
		checkout, err := src.ResolveCheckout(home, pr.Repo)
		return err == nil && checkout == dir
	}
	switch r.Verb {
	case "wish":
		return wishShapeSource(ctx, r, home, selector, dir)
	case "status", "undo":
		prs, err := src.ListPRs(home, "")
		if err != nil {
			return nil, err
		}
		open := []src.PR{}
		for _, pr := range prs {
			if pr.State == src.PRStateOpen && strings.HasPrefix(pr.Head, shapeSrcBranchPrefix) && matches(pr) {
				open = append(open, pr)
			}
		}
		if r.Verb == "status" {
			return open, nil
		}
		if len(open) > 0 {
			// Close the local PR through src, retaining its review history.
			return src.ClosePR(home, open[len(open)-1].ID)
		}
		actor := strings.TrimSpace(r.Actor)
		if r.Caller != nil && strings.TrimSpace(r.Caller.Actor) != "" {
			actor = strings.TrimSpace(r.Caller.Actor)
		}
		if actor == "" {
			actor = strings.TrimSpace(r.User)
		}
		return src.UndoLastMergedPR(home, selector, actor)
	case "show", "preview", "diff", "verify", "approve":
		id, err := strconv.Atoi(r.ID)
		if err != nil || id < 1 || strconv.Itoa(id) != r.ID {
			return nil, fmt.Errorf("shape: %q is not a local source PR ID", r.ID)
		}
		pr, err := src.GetPR(home, r.ID)
		if err != nil {
			return nil, err
		}
		if !matches(pr) {
			return nil, fmt.Errorf("shape: PR %s belongs to src/%s. Use its checkout selector", pr.ID, pr.Repo)
		}
		switch r.Verb {
		case "diff":
			return src.ExportPatch(home, pr.ID)
		case "verify":
			if pr.TestResult == "fail" {
				return pr, fmt.Errorf("shape: PR %s failed its recorded repository gate. Inspect the test output with shape show", pr.ID)
			}
			proof, err := src.VerifyPRForPrincipal(ctx, home, pr.ID, r.User, nil)
			if err == nil && proof.Verdict != evidence.VerdictPass {
				err = fmt.Errorf("shape: PR %s verification failed: %s", pr.ID, proof.Reason)
			}
			return proof, err
		case "approve":
			return src.MergePRForPrincipal(home, pr.ID, r.User)
		default:
			return pr, nil
		}
	default:
		return nil, fmt.Errorf("shape: %s is unavailable for managed source checkouts", r.Verb)
	}
}

func wishShapeSource(ctx context.Context, r shapeCLIRequest, home, selector, dir string) (any, error) {
	if r.From != "" || strings.TrimSpace(r.Request) == "" {
		return nil, errors.New("shape: a source wish requires a change request")
	}
	delegate := shapeServiceOptions(home).Delegate
	agent := strings.TrimSpace(r.Agent)
	if agent != "" || delegate == nil {
		if agent == "" {
			agent = preferredShapingAgent()
		}
		if agent == "" {
			return nil, fmt.Errorf("%w: shape: no shaping agent configured. Set --agent TOOL:MODEL or configure the worker in the fleet roles roster", errShapePending)
		}
		delegate = newShapingDelegate(agent)
	}
	if err := src.EnsureLocal(home, selector); err != nil {
		return nil, err
	}
	base, err := ygit.ResolveCommit(dir, "local")
	if err != nil {
		return nil, err
	}
	// A wish is built on the local branch, which follows the installed
	// release and can be far behind the repository's head. Say which commit
	// it is, so a stale base is seen before an agent is spent on it.
	fmt.Fprintf(shapeSourceNotice, "shape: building on %s at %s. To build on a newer commit first run bashy src upgrade %s COMMIT\n", selector, shapeSourceBaseLine(dir, base), selector)
	work, err := verify.IsolatedClone(dir, base)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	test, err := shapeSourceGate(work)
	if errors.Is(err, gate.ErrNoGate) {
		return nil, fmt.Errorf("shape: %s has no test gate. Define .bashy/gate on its local branch", r.App)
	}
	if err != nil {
		return nil, err
	}
	// The repository's own gate is light and general. The story's tests,
	// supplied by whoever reviewed it, run after it and are recorded with it.
	if story := strings.TrimSpace(r.Test); story != "" {
		test += " && (\n" + story + "\n)"
	}

	result, err := delegate.Delegate(ctx, shape.DelegateRequest{Agent: agent, Dir: work,
		Task: "Implement this source change in the current checkout. Keep the change focused and leave it here for review.\n\n" + r.Request})
	if err != nil {
		return nil, err
	}
	candidate, err := gogit.PlainOpen(work)
	if err != nil {
		return nil, err
	}
	rev, err := shape.CommitCandidate(candidate, shape.Candidate{BaseRev: base, Request: r.Request, Principal: r.User, Agent: result.Agent})
	if err != nil {
		return nil, err
	}

	// Publish only a topic ref. The delegate and the PR test both work in
	// clones, so even a failed proposal leaves the live checkout untouched.
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		return nil, err
	}
	branch := shapeSrcBranchPrefix + rand.Text()
	ref := plumbing.NewBranchReferenceName(branch)
	if err := candidate.Storer.SetReference(plumbing.NewHashReference(ref, plumbing.NewHash(rev))); err != nil {
		return nil, err
	}
	remote := gogit.NewRemote(repo.Storer, &config.RemoteConfig{Name: "shape-source", URLs: []string{work}})
	if err := remote.FetchContext(ctx, &gogit.FetchOptions{RefSpecs: []config.RefSpec{config.RefSpec(ref.String() + ":" + ref.String())}, Tags: gogit.NoTags}); err != nil {
		return nil, fmt.Errorf("shape: publish source topic: %w", err)
	}
	pr, err := src.OpenPRBy(home, selector, branch, "Shape "+selector+": "+shapeSourceTitle(r.Request), test, result.Agent)
	if err != nil {
		return nil, errors.Join(err, repo.Storer.RemoveReference(ref))
	}
	return pr, nil
}

// shapeSourceTitle is the request's first line, cut to a title's length. The
// whole request stays on the candidate commit.
func shapeSourceTitle(request string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(request), "\n")
	line = shape.OneLine(line)
	if r := []rune(line); len(r) > 100 {
		line = strings.TrimSpace(string(r[:99])) + "…"
	}
	return line
}

// shapeSourceBaseLine names a base commit by short hash and commit date.
func shapeSourceBaseLine(dir, base string) string {
	short := base
	if len(short) > 12 {
		short = short[:12]
	}
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		return short
	}
	c, err := repo.CommitObject(plumbing.NewHash(base))
	if err != nil {
		return short
	}
	return short + " (committed " + c.Committer.When.UTC().Format("2006-01-02") + ")"
}

// Read the gate from the accepted base before the agent edits the clone.
func shapeSourceGate(base string) (string, error) {
	def, err := gate.Resolve(base, "")
	if errors.Is(err, gate.ErrNoGate) {
		// Repositories such as Yoke expose their test gate in the Makefile.
		if info, statErr := os.Stat(filepath.Join(base, "Makefile")); statErr == nil && info.Mode().IsRegular() {
			def, err = gate.Resolve(base, "make test")
		}
	}
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		return "(" + strings.Join(def.Commands, ") && (") + ")", nil
	}
	// src pr --test starts with a scrubbed PATH. Include the directories of
	// the installed tools used by the Bashy and Go source gates.
	paths := []string{}
	for _, tool := range []string{selfbin.Resolve(""), "go"} {
		if exe, err := exec.LookPath(tool); err == nil && filepath.IsAbs(exe) {
			paths = append(paths, filepath.Dir(exe))
		}
	}
	test := "(\n" + strings.Join(def.Commands, "\n) && (\n") + "\n)"
	if len(paths) > 0 {
		test = "export PATH=" + shellQuote(strings.Join(paths, ":")) + ":$PATH\n" + test
	}
	return test, nil
}
