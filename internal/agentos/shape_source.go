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
		if r.Rework != "" {
			return reworkShapeSource(ctx, r, home, selector, dir, matches)
		}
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
		pr, err := src.UndoLastMergedPR(home, selector, actor)
		if err == nil && isShapeCheckout(home, dir, "yoke") {
			err = yokeStore.UndoMessageShape(pr.MergedSHA)
		}
		return pr, err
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
			return approveShapeSource(ctx, home, dir, pr, r.User)
		default:
			return pr, nil
		}
	default:
		return nil, fmt.Errorf("shape: %s is unavailable for managed source checkouts", r.Verb)
	}
}

func resolveShapeSourceDelegate(home, agent string) (string, shape.Delegator, error) {
	delegate := shapeServiceOptions(home).Delegate
	agent = strings.TrimSpace(agent)
	if agent != "" || delegate == nil {
		if agent == "" {
			agent = preferredShapingAgent()
		}
		if agent == "" {
			return "", nil, fmt.Errorf("%w: shape: no shaping agent configured. Set --agent TOOL:MODEL or configure the worker in the fleet roles roster", errShapePending)
		}
		delegate = newShapingDelegate(agent)
	}
	return agent, delegate, nil
}

func publishShapeSourceTopic(ctx context.Context, dir, work, base, request, user, agent, branch string, force bool) (*gogit.Repository, plumbing.ReferenceName, string, error) {
	candidate, err := gogit.PlainOpen(work)
	if err != nil {
		return nil, "", "", err
	}
	rev, err := shape.CommitCandidate(candidate, shape.Candidate{BaseRev: base, Request: request, Principal: user, Agent: agent})
	if err != nil {
		return nil, "", "", err
	}
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		return nil, "", "", err
	}
	ref := plumbing.NewBranchReferenceName(branch)
	if err := candidate.Storer.SetReference(plumbing.NewHashReference(ref, plumbing.NewHash(rev))); err != nil {
		return nil, "", "", err
	}
	spec := ref.String() + ":" + ref.String()
	if force {
		spec = "+" + spec
	}
	remote := gogit.NewRemote(repo.Storer, &config.RemoteConfig{Name: "shape-source", URLs: []string{work}})
	if err := remote.FetchContext(ctx, &gogit.FetchOptions{RefSpecs: []config.RefSpec{config.RefSpec(spec)}, Tags: gogit.NoTags}); err != nil {
		return nil, "", "", fmt.Errorf("shape: publish source topic: %w", err)
	}
	return repo, ref, rev, nil
}

func wishShapeSource(ctx context.Context, r shapeCLIRequest, home, selector, dir string) (any, error) {
	if r.From != "" || strings.TrimSpace(r.Request) == "" {
		return nil, errors.New("shape: a source wish requires a change request")
	}
	agent, delegate, err := resolveShapeSourceDelegate(home, r.Agent)
	if err != nil {
		return nil, err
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
	// Publish only a topic ref. The delegate and the PR test both work in
	// clones, so even a failed proposal leaves the live checkout untouched.
	branch := shapeSrcBranchPrefix + rand.Text()
	repo, ref, _, err := publishShapeSourceTopic(ctx, dir, work, base, r.Request, r.User, result.Agent, branch, false)
	if err != nil {
		return nil, err
	}
	pr, err := src.OpenPRBy(home, selector, branch, "Shape "+selector+": "+shapeSourceTitle(r.Request), test, result.Agent)
	if err != nil {
		return nil, errors.Join(err, repo.Storer.RemoveReference(ref))
	}
	return pr, nil
}

func reworkShapeSource(ctx context.Context, r shapeCLIRequest, home, selector, dir string, matches func(src.PR) bool) (any, error) {
	if r.From != "" || strings.TrimSpace(r.Request) == "" {
		return nil, fmt.Errorf("shape: --rework requires a review note; run bashy shape wish src/%s --rework %s NOTE", selector, r.Rework)
	}
	id, err := strconv.Atoi(r.Rework)
	if err != nil || id < 1 || strconv.Itoa(id) != r.Rework {
		return nil, fmt.Errorf("shape: %q is not a local source PR ID; list open proposals with bashy shape status src/%s", r.Rework, selector)
	}
	pr, err := src.GetPR(home, r.Rework)
	if err != nil {
		return nil, err
	}
	if !matches(pr) {
		return nil, fmt.Errorf("shape: PR %s belongs to src/%s. Use its checkout selector", pr.ID, pr.Repo)
	}
	if pr.State != src.PRStateOpen {
		return nil, fmt.Errorf("shape: PR %s is %s, not open; open a new proposal with bashy shape wish src/%s REQUEST or inspect open proposals with bashy shape status src/%s", pr.ID, pr.State, selector, selector)
	}
	author := strings.TrimSpace(pr.Author)
	if reqAgent := strings.TrimSpace(r.Agent); reqAgent != "" && author != "" && reqAgent != author {
		return nil, fmt.Errorf("shape: PR %s was authored by %s; omit --agent to send rework back to its author", pr.ID, author)
	}
	if author == "" {
		author = r.Agent
	}
	agent, delegate, err := resolveShapeSourceDelegate(home, author)
	if err != nil {
		return nil, err
	}
	work, err := verify.IsolatedClone(dir, pr.HeadSHA)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	test := pr.TestCmd
	if story := strings.TrimSpace(r.Test); story != "" || test == "" {
		base, err := ygit.ResolveCommit(dir, "local")
		if err != nil {
			return nil, err
		}
		baseWork, err := verify.IsolatedClone(dir, base)
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(baseWork)
		if test, err = shapeSourceGate(baseWork); errors.Is(err, gate.ErrNoGate) {
			return nil, fmt.Errorf("shape: %s has no test gate. Define .bashy/gate on its local branch", r.App)
		} else if err != nil {
			return nil, err
		}
		if story != "" {
			test += " && (\n" + story + "\n)"
		}
	}
	result, err := delegate.Delegate(ctx, shape.DelegateRequest{Agent: agent, Dir: work,
		Task: "Rework this open source proposal (" + pr.Title + ") in the current checkout to address the review note below. Keep prior work intact except what the note asks to change.\n\n" + r.Request})
	if err != nil {
		return nil, err
	}
	commitAgent := strings.TrimSpace(result.Agent)
	if commitAgent == "" {
		commitAgent = agent
	}
	repo, ref, rev, err := publishShapeSourceTopic(ctx, dir, work, pr.HeadSHA, r.Request, r.User, commitAgent, pr.Head, true)
	if err != nil {
		return nil, err
	}
	updated, err := src.UpdatePRHead(home, pr.ID, rev, test)
	if err != nil {
		_ = repo.Storer.SetReference(plumbing.NewHashReference(ref, plumbing.NewHash(pr.HeadSHA)))
		return nil, err
	}
	return updated, nil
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

func isShapeCheckout(home, dir, repo string) bool {
	if filepath.Base(dir) != repo {
		return false
	}
	canonical, err := src.ResolveCheckout(home, repo)
	return err == nil && dir == canonical
}

func shapeFoundation(repo, path string) bool {
	if src.PathClass(repo, path) != src.ClassSkill {
		return true
	}
	for _, root := range []string{"pkg/fleet/", "pkg/shape/", "pkg/policy/", "pkg/principal/", "pkg/secrets/", "pkg/room/", "pkg/identity/"} {
		if strings.HasPrefix(path, root) {
			return true
		}
	}
	return false
}

// A source approval still goes through all the normal merge checks. Build
// from the resulting immutable commit, never the working directory.
func approveShapeSource(ctx context.Context, home, dir string, pr src.PR, user string) (src.PR, error) {
	repo := filepath.Base(dir)
	// Only src/yoke holds the message pack. Any other checkout, src/bashy
	// included, merges as it always has.
	if repo != "yoke" || !isShapeCheckout(home, dir, repo) {
		return src.MergePRForPrincipal(home, pr.ID, user)
	}
	paths, err := src.ProposalFiles(dir, pr)
	if err != nil {
		return pr, err
	}
	message, other := false, false
	for _, path := range paths {
		switch {
		case shapeFoundation(repo, path):
			return pr, fmt.Errorf("shape: %s needs a new bashy", path)
		case strings.HasPrefix(path, "pkg/mbcmd/") || strings.HasPrefix(path, "pkg/inboxcmd/"):
			message = true
		default:
			other = true
		}
	}
	if message && other {
		return pr, errors.New("shape: changes outside the message commands need a new bashy")
	}
	merged, err := src.MergePRForPrincipal(home, pr.ID, user)
	if err != nil || !message {
		return merged, err
	}
	if err := buildMessageShape(ctx, dir, merged.MergedSHA); err != nil {
		return merged, fmt.Errorf("shape: source merged, pack unchanged: %w; run bashy shape undo src/yoke to revert the source", err)
	}
	return merged, nil
}

func buildMessageShape(ctx context.Context, dir, revision string) error {
	work, err := verify.IsolatedClone(dir, revision)
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	output, err := os.MkdirTemp("", "message-pack-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(output)
	binary := filepath.Join(output, "yoke")
	cmd := exec.CommandContext(ctx, "go", "build", "-mod=readonly", "-buildvcs=false", "-o", binary, "./cmd/yoke-pack")
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=", "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build yoke pack: %w: %s", err, out)
	}
	return yokeStore.InstallMessageShape(revision, binary)
}
