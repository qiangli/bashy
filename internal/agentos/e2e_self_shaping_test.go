package agentos

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	ygit "github.com/qiangli/yoke/git"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/sdlc"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/shape/evidence"
	"github.com/qiangli/yoke/pkg/src"
)

// Sprint 849 G4 (story 06ef1a85c86b): bashy shapes itself, end to end, with
// sandbox fakes only. Model-free (fixture agent), no network (a fake forge
// over local bare repositories), no container (a fake `bashy oci` launcher
// runs the PR lane's gate on the host), fake accounts only.
//
// Route: src fetch from the upstream -> shape wish on src/bashy (Duet/Dots
// through the gateway's shape_* tools; the TUI through the CLI) -> verify,
// show, diff -> approve (local merge) -> shape push --to fork (the agent PR)
// -> the sdlc PR lane (a red gate blocks the merge; a green one merges onto
// the upstream's main) -> src upgrade to the merged release (the local diff
// disappears) -> undo of a second proposal leaves the upstream untouched.

const selfShapeTarget = "qiangli/bashy"

// selfShapeForge is a fake GitHub over local bare repositories: the target
// (upstream) and one contributor fork. It answers the calls the fork
// promotion and the PR lane make, and moves real git refs.
type selfShapeForge struct {
	t        *testing.T
	mu       sync.Mutex
	upstream string // bare target repository
	fork     string // bare fork repository
	prs      []*selfShapePR
	comments map[int][]string
}

type selfShapePR struct {
	Number int
	Head   string // fork branch
	SHA    string
	State  string
	Merged bool
}

func (f *selfShapeForge) open() *gogit.Repository {
	r, err := gogit.PlainOpen(f.upstream)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f *selfShapeForge) mainSHA() string {
	ref, err := f.open().Reference(plumbing.NewBranchReferenceName("main"), true)
	if err != nil {
		f.t.Fatal(err)
	}
	return ref.Hash().String()
}

// refs snapshots every ref of a bare repository.
func selfShapeRefs(t *testing.T, dir string) map[string]string {
	t.Helper()
	r, err := gogit.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	iter, err := r.References()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	_ = iter.ForEach(func(ref *plumbing.Reference) error {
		out[ref.Name().String()] = ref.Hash().String() + ref.Target().String()
		return nil
	})
	return out
}

func (f *selfShapeForge) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") == "" {
		http.Error(w, "no token", http.StatusUnauthorized)
		return
	}
	write := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	if p := r.URL.Query().Get("page"); p != "" && p != "1" {
		write([]any{})
		return
	}
	base := "/repos/" + selfShapeTarget
	switch {
	case r.Method == http.MethodGet && r.URL.Path == base:
		write(map[string]any{"full_name": selfShapeTarget, "default_branch": "main", "clone_url": f.upstream})
	case r.Method == http.MethodGet && r.URL.Path == "/repos/contributor/bashy":
		write(map[string]any{"full_name": "contributor/bashy", "fork": true, "clone_url": f.fork,
			"parent": map[string]any{"full_name": selfShapeTarget}})
	case r.Method == http.MethodGet && r.URL.Path == base+"/pulls":
		out := []map[string]any{}
		for _, pr := range f.prs {
			if head := r.URL.Query().Get("head"); head != "" {
				if "contributor:"+pr.Head == head {
					out = append(out, map[string]any{"html_url": f.url(pr.Number),
						"head": map[string]any{"repo": map[string]any{"full_name": "contributor/bashy"}}})
				}
				continue
			}
			if pr.State == "open" {
				out = append(out, f.pr(pr))
			}
		}
		write(out)
	case r.Method == http.MethodPost && r.URL.Path == base+"/pulls":
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		branch := strings.TrimPrefix(in["head"], "contributor:")
		pr := &selfShapePR{Number: len(f.prs) + 1, Head: branch, State: "open"}
		// GitHub keeps every PR head in the target as refs/pull/N/head.
		remote := gogit.NewRemote(f.open().Storer, &config.RemoteConfig{Name: "fork", URLs: []string{f.fork}})
		spec := config.RefSpec(fmt.Sprintf("refs/heads/%s:refs/pull/%d/head", branch, pr.Number))
		if err := remote.Fetch(&gogit.FetchOptions{RemoteName: "fork", RefSpecs: []config.RefSpec{spec}}); err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		ref, err := f.open().Reference(plumbing.ReferenceName(fmt.Sprintf("refs/pull/%d/head", pr.Number)), true)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		pr.SHA = ref.Hash().String()
		f.prs = append(f.prs, pr)
		w.WriteHeader(http.StatusCreated)
		write(map[string]any{"html_url": f.url(pr.Number), "number": pr.Number})
	case strings.HasPrefix(r.URL.Path, base+"/pulls/"):
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, base+"/pulls/"), "/")
		n, _ := strconv.Atoi(parts[0])
		if n < 1 || n > len(f.prs) {
			http.NotFound(w, r)
			return
		}
		pr := f.prs[n-1]
		switch {
		case r.Method == http.MethodGet && len(parts) == 1:
			write(f.pr(pr))
		case r.Method == http.MethodGet && parts[1] == "commits":
			c, err := f.open().CommitObject(plumbing.NewHash(pr.SHA))
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			write([]map[string]any{{"sha": pr.SHA, "commit": map[string]string{"message": c.Message}}})
		case r.Method == http.MethodGet && parts[1] == "files":
			write(f.files(pr))
		case r.Method == http.MethodPut && parts[1] == "merge":
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in["sha"] != pr.SHA || pr.State != "open" {
				w.WriteHeader(http.StatusConflict)
				write(map[string]string{"message": "Head branch was modified"})
				return
			}
			// The fork promotion built the PR on the target's head, so the
			// fake merges by fast-forward.
			c, _ := f.open().CommitObject(plumbing.NewHash(pr.SHA))
			if c == nil || len(c.ParentHashes) != 1 || c.ParentHashes[0].String() != f.mainSHA() {
				w.WriteHeader(http.StatusMethodNotAllowed)
				write(map[string]string{"message": "not mergeable"})
				return
			}
			ref := plumbing.NewHashReference(plumbing.NewBranchReferenceName("main"), plumbing.NewHash(pr.SHA))
			if err := f.open().Storer.SetReference(ref); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			pr.State, pr.Merged = "closed", true
			write(map[string]any{"sha": pr.SHA, "merged": true, "message": "merged"})
		default:
			http.NotFound(w, r)
		}
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, base+"/issues/") && strings.HasSuffix(r.URL.Path, "/comments"):
		n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, base+"/issues/"), "/comments"))
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.comments[n] = append(f.comments[n], in["body"])
		w.WriteHeader(http.StatusCreated)
		write(map[string]int{"id": len(f.comments[n])})
	default:
		f.t.Errorf("fake forge: unexpected %s %s", r.Method, r.URL)
		http.NotFound(w, r)
	}
}

func (f *selfShapeForge) url(n int) string {
	return fmt.Sprintf("https://github.example.invalid/%s/pull/%d", selfShapeTarget, n)
}

func (f *selfShapeForge) pr(pr *selfShapePR) map[string]any {
	return map[string]any{"number": pr.Number, "state": pr.State, "title": "Update bashy", "html_url": f.url(pr.Number),
		"user": map[string]string{"login": "contributor"}, "head": map[string]string{"sha": pr.SHA, "ref": pr.Head},
		"base": map[string]any{"ref": "main", "repo": map[string]string{"clone_url": f.upstream}}}
}

func (f *selfShapeForge) files(pr *selfShapePR) []map[string]string {
	repo := f.open()
	head, err := repo.CommitObject(plumbing.NewHash(pr.SHA))
	if err != nil {
		f.t.Fatal(err)
	}
	parent, err := head.Parent(0)
	if err != nil {
		f.t.Fatal(err)
	}
	changes, err := object.DiffTree(mustTree(f.t, parent), mustTree(f.t, head))
	if err != nil {
		f.t.Fatal(err)
	}
	out := []map[string]string{}
	for _, c := range changes {
		name, status := c.To.Name, "modified"
		switch {
		case c.From.Name == "":
			status = "added"
		case c.To.Name == "":
			name, status = c.From.Name, "removed"
		}
		out = append(out, map[string]string{"filename": name, "status": status})
	}
	return out
}

func mustTree(t *testing.T, c *object.Commit) *object.Tree {
	t.Helper()
	tree, err := c.Tree()
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// selfShapeUpstream makes the bare upstream (the seed a src fetch clones)
// with one commit carrying bashy's shipped shaping checks and a fixture gate.
func selfShapeUpstream(t *testing.T, bare string) string {
	t.Helper()
	work := t.TempDir()
	repo, err := gogit.PlainInit(work, false)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"README.md":                 "bashy, standing in\n",
		".bashy/gate":               "grep -q 'Hello, Shaping!' public/index.html\necho fixture-gate-ran\n",
		"go.mod":                    "module example.com/bashy\n\ngo 1.23.0\n",
		"cmd/bashy/main.go":         "package main\nfunc main() {}\n",
		"internal/agentos/agent.go": "package agentos\n",
	}
	for _, name := range []string{"contract.bsh", "checks/build.bsh"} {
		body, err := os.ReadFile(filepath.Join("..", "..", name))
		if err != nil {
			t.Fatal(err)
		}
		files[name] = string(body)
	}
	writeSrcFiles(t, work, files)
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if err := wt.AddGlob("."); err != nil {
		t.Fatal(err)
	}
	sig := &object.Signature{Name: "Upstream", Email: "upstream@example.invalid", When: time.Now()}
	sha, err := wt.Commit("seed", &gogit.CommitOptions{Author: sig, Committer: sig})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Storer.SetReference(plumbing.NewHashReference("refs/heads/main", sha)); err != nil {
		t.Fatal(err)
	}
	if _, err := gogit.PlainInit(bare, true); err != nil {
		t.Fatal(err)
	}
	remote := gogit.NewRemote(repo.Storer, &config.RemoteConfig{Name: "upstream", URLs: []string{bare}})
	if err := remote.Push(&gogit.PushOptions{RemoteName: "upstream", RefSpecs: []config.RefSpec{"refs/heads/main:refs/heads/main"}}); err != nil {
		t.Fatal(err)
	}
	b, _ := gogit.PlainOpen(bare)
	if err := b.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, "refs/heads/main")); err != nil {
		t.Fatal(err)
	}
	return sha.String()
}

// selfShapeLauncher is a fake `bashy oci`: it runs the gate's command on the
// host in the directory the real run would mount at /work.
func selfShapeLauncher(t *testing.T, image string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-bashy")
	script := `#!/bin/sh
# fake "bashy oci run ... --entrypoint sh IMAGE -c CMD": run CMD in the mounted directory
dir=
entrypoint=
while [ $# -gt 0 ]; do
	case "$1" in
	--entrypoint) entrypoint=$2; shift 2 ;;
	-v) dir=${2%:/work}; shift 2 ;;
	-e|-w|--memory|--pids-limit) shift 2 ;;
	` + image + `) shift; break ;;
	*) shift ;;
	esac
done
[ -n "$dir" ] && [ "$entrypoint" = sh ] && [ "$1" = -c ] || exit 125
cd "$dir" || exit 125
exec "$entrypoint" "$@"
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSelfShapingE2E(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses POSIX shell gates and a POSIX fake launcher")
	}
	ctx, connect := gatewayTypedServer(t)
	home := src.Home()
	t.Setenv("BASHY_GATE", "")
	t.Setenv("BASHY_PRINCIPAL", "") // src targets: the host owner (CLI-resolved user) is the principal on every leg (742a032c)
	// Use the test toolchain for the fixture module through the same
	// interpreter entry points the shipped check uses.
	runner := filepath.Join(t.TempDir(), "bashy")
	script := `#!/bin/sh
if [ "$1" = go ]; then
	shift
	exec ` + shellQuote(filepath.Join(runtime.GOROOT(), "bin", "go")) + ` "$@"
fi
exec /bin/sh -c 'BASH=$0; . "$1"' "$0" "$1"
`
	if err := os.WriteFile(runner, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_SHAPE_RUNNER", runner)
	t.Setenv("GOPROXY", "off")
	t.Setenv("GH_TOKEN", "fixture-token")
	t.Setenv("GITHUB_TOKEN", "")
	oldActor := shapeAuthoredActor
	shapeAuthoredActor = func(string) (string, error) { return "fixture-owner", nil }
	t.Cleanup(func() { shapeAuthoredActor = oldActor })
	stubShapingAgent(t)

	// The upstream and the contributor's fork are local bare repositories;
	// the forge fronts both.
	upstream := filepath.Join(home, "seed", "bashy.git")
	release := selfShapeUpstream(t, upstream)
	forkDir := filepath.Join(t.TempDir(), "contributor", "bashy.git")
	if _, err := gogit.PlainInit(forkDir, true); err != nil {
		t.Fatal(err)
	}
	forge := &selfShapeForge{t: t, upstream: upstream, fork: forkDir, comments: map[int][]string{}}
	srv := httptest.NewServer(http.HandlerFunc(forge.serve))
	t.Cleanup(srv.Close)
	t.Setenv("GITHUB_API_URL", srv.URL)

	// (1) src fetch lands bashy's source in the bashy-managed layout from
	// the upstream; a second fetch is a no-op.
	t.Setenv("BASHY_SRC_COMMIT", release)
	if _, err := src.Fetch(home, "bashy"); err != nil {
		t.Fatalf("src fetch: %v", err)
	}
	dir := filepath.Join(home, "src", "github.com", "qiangli", "bashy")
	if pristine, err := ygit.ResolveCommit(dir, "pristine"); err != nil || pristine != release {
		t.Fatalf("fetched pristine = %s, %v (want %s)", pristine, err, release)
	}
	if _, err := src.Fetch(home, "bashy"); err != nil {
		t.Fatalf("second src fetch: %v", err)
	}
	for k, v := range map[string]string{"user.name": "Fixture Owner", "user.email": "owner@example.invalid"} {
		if _, err := ygit.ConfigSet(dir, k, v, false, false); err != nil {
			t.Fatal(err)
		}
	}
	const target = "src/bashy"

	call := func(tier, tool string, args map[string]any) *mcpsdk.CallToolResult {
		t.Helper()
		key := tier + "-" + tool + "-" + fmt.Sprint(time.Now().UnixNano())
		res, err := connect(gatewayShapeCaller{tier: tier, user: tier + "@example.com", client: "Duet", task: key, key: key}).
			CallTool(ctx, &mcpsdk.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	cli := func(dst any, args ...string) error {
		t.Helper()
		var out bytes.Buffer
		cmd := bashyShapeCmd()
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(append(args, "--json"))
		if err := cmd.ExecuteContext(ctx); err != nil {
			return fmt.Errorf("%w (%s)", err, &out)
		}
		if dst != nil {
			if err := json.Unmarshal(out.Bytes(), dst); err != nil {
				t.Fatalf("shape %v: %v (%s)", args, err, &out)
			}
		}
		return nil
	}
	mustCLI := func(dst any, args ...string) {
		t.Helper()
		if err := cli(dst, args...); err != nil {
			t.Fatalf("shape %v: %v", args, err)
		}
	}

	// Negative: only the host owner may shape the host's own source.
	wish := map[string]any{"app": target, "request": "Change the greeting to Hello, Shaping!"}
	for _, tier := range []string{"member", "account"} {
		res := call(tier, "shape_wish", wish)
		if msg := res.Content[0].(*mcpsdk.TextContent).Text; !res.IsError || !strings.Contains(msg, "Ask the host owner") {
			t.Fatalf("%s shape_wish = %s", tier, msg)
		}
	}

	// (2) The wish from Duet/Dots: a proposal (local PR) whose own gate
	// passed in an isolated clone; preview, diff and verify read it.
	var proposal, preview src.PR
	decodeSourceResult(t, call("owner", "shape_wish", wish), &proposal)
	if proposal.TestResult != "pass" || !strings.Contains(proposal.TestOutput, "fixture-gate-ran") {
		t.Fatalf("proposal = %+v", proposal)
	}
	if live, err := ygit.ResolveCommit(dir, "local"); err != nil || live != release {
		t.Fatalf("live checkout changed before approval: %s, %v", live, err)
	}
	idArgs := map[string]any{"app": target, "id": proposal.ID}
	decodeSourceResult(t, call("owner", "shape_preview", idArgs), &preview)
	var diff string
	decodeSourceResult(t, call("owner", "shape_diff", idArgs), &diff)
	if preview.HeadSHA != proposal.HeadSHA || !strings.Contains(diff, "+Hello, Shaping!") {
		t.Fatalf("preview = %+v, diff = %q", preview, diff)
	}
	var proof evidence.Record
	verified := call("owner", "shape_verify", idArgs)
	if verified.IsError {
		record, err := evidence.Read(home, proposal.HeadSHA)
		t.Logf("verification evidence: %+v, %v", record, err)
	}
	decodeSourceResult(t, verified, &proof)
	if proof.Verdict != evidence.VerdictPass {
		t.Fatalf("verify = %+v", proof)
	}
	var cliProof evidence.Record
	mustCLI(&cliProof, "verify", target, proposal.ID)
	if !slices.ContainsFunc(cliProof.Checks, func(check evidence.CheckResult) bool {
		return check.Name == "checks/build.bsh" && check.Status == evidence.StatusPass
	}) {
		t.Fatalf("shipped build check did not pass: %+v", cliProof)
	}
	// Approval from the chat is consent-gated: the gateway records it and
	// the approval conductor runs the exact CLI line.
	if gated := mcpGatedDecode(t, call("owner", "shape_approve", idArgs)); gated.State != yokemcp.GatedState {
		t.Fatalf("shape_approve = %+v", gated)
	}

	// Negative: a dirty checkout refuses the merge, naming the fix.
	scratch := filepath.Join(dir, "scratch.txt")
	if err := os.WriteFile(scratch, []byte("uncommitted\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	approve, _ := atlas.LookupTypedTool("shape_approve")
	if err := cli(nil, approve.Argv(target, proposal.ID)[1:4]...); err == nil ||
		!strings.Contains(err.Error(), "not clean") || !strings.Contains(err.Error(), "commit or discard") {
		t.Fatalf("approve on a dirty checkout = %v", err)
	}
	if err := os.Remove(scratch); err != nil {
		t.Fatal(err)
	}
	var merged src.PR
	mustCLI(&merged, approve.Argv(target, proposal.ID)[1:4]...)
	if merged.State != src.PRStateMerged {
		t.Fatalf("approve = %+v", merged)
	}

	// (3) The agent PR: the reviewed local change goes to the upstream from
	// the contributor's fork, signed off, built on the upstream's head.
	if err := src.SetTier(home, "bashy", "fork", forkDir); err != nil {
		t.Fatal(err)
	}
	before := forge.mainSHA()
	var pushed struct {
		Pushed []struct {
			ID, Branch, PR string
		}
	}
	mustCLI(&pushed, "push", "--to", "fork", proposal.ID, "--app", "bashy")
	if len(pushed.Pushed) != 1 || pushed.Pushed[0].PR != forge.url(1) || len(forge.prs) != 1 {
		t.Fatalf("push = %+v, forge PRs = %+v", pushed, forge.prs)
	}
	head, err := forge.open().CommitObject(plumbing.NewHash(forge.prs[0].SHA))
	if err != nil || !strings.Contains(head.Message, "Signed-off-by: Fixture Owner <owner@example.invalid>") ||
		len(head.ParentHashes) != 1 || head.ParentHashes[0].String() != before {
		t.Fatalf("proposed commit = %v, %v", head, err)
	}
	if forge.mainSHA() != before {
		t.Fatal("opening the PR moved the upstream's main")
	}

	// (4) The PR lane: a red gate refuses and blocks the merge, with the
	// evidence comment; a green gate merges onto the upstream's main.
	const image = "fixture.invalid/sandbox:test"
	lane := func(gate string) sdlc.Config {
		cfg := sdlc.DefaultConfig()
		cfg.Intake = sdlc.IntakeConfig{Provider: "github", Repository: selfShapeTarget, Kind: sdlc.IntakeKindPullRequest}
		cfg.PullRequests = sdlc.PRConfig{Base: "main", DefaultClass: "product",
			Classes: []sdlc.PRClass{{Name: "product", Paths: []string{"**"}, Gates: []sdlc.PRGate{{Name: "greeting", Run: gate}}}},
			Sandbox: sdlc.PRSandbox{Bin: selfShapeLauncher(t, image), Image: image}}
		return cfg
	}
	runs := t.TempDir()
	red, err := sdlc.TickPullRequests(ctx, lane("grep -q 'Goodbye' public/index.html"), sdlc.PRTickOptions{Number: 1, RunsDir: runs, Token: "fixture-token"})
	if err != nil || red == nil || red.Status != sdlc.PRRefused || red.Merged {
		t.Fatalf("red lane = %+v, %v", red, err)
	}
	if forge.mainSHA() != before || forge.prs[0].State != "open" || len(forge.comments[1]) != 1 {
		t.Fatalf("a red lane changed the upstream: main %s, PR %+v, comments %d", forge.mainSHA(), forge.prs[0], len(forge.comments[1]))
	}
	green, err := sdlc.TickPullRequests(ctx, lane("grep -q 'Hello, Shaping!' public/index.html"), sdlc.PRTickOptions{Number: 1, RunsDir: runs, Token: "fixture-token"})
	if err != nil || green == nil || green.Status != sdlc.PRMerged || !green.Merged || green.MergeSHA != forge.prs[0].SHA {
		t.Fatalf("green lane = %+v, %v", green, err)
	}
	if forge.mainSHA() != forge.prs[0].SHA || !forge.prs[0].Merged {
		t.Fatalf("merge did not land on the upstream's main: %s", forge.mainSHA())
	}

	// (5) The merge ships in the next release: the checkout upgrades to it,
	// pristine is the merge and the local diff is gone.
	if conflicts, err := src.Upgrade(home, "bashy", forge.mainSHA()); err != nil {
		t.Fatalf("src upgrade = %v, %v", conflicts, err)
	}
	pristine, err := ygit.ResolveCommit(dir, "pristine")
	if err != nil || pristine != forge.mainSHA() {
		t.Fatalf("pristine after upgrade = %s, %v", pristine, err)
	}
	if st, err := src.State(home, "bashy"); err != nil || st.State != "pristine" || st.Local != st.Base {
		t.Fatalf("state after upgrade = %+v, %v (the local diff should be upstream now)", st, err)
	}

	// (6) Undo of a fresh proposal (TUI path) closes it and leaves the
	// upstream, its PRs and the fork untouched.
	upRefs, forkRefs, prCount := selfShapeRefs(t, upstream), selfShapeRefs(t, forkDir), len(forge.prs)
	newShapingDelegate = func(agent string) shape.Delegator { return stubShapingDelegate{agent: agent, includeTask: true} }
	var second src.PR
	mustCLI(&second, "wish", target, "Add a second greeting line")
	if second.TestResult != "pass" || second.State != src.PRStateOpen {
		t.Fatalf("second proposal = %+v", second)
	}
	var closed src.PR
	undo, _ := atlas.LookupTypedTool("shape_undo")
	mustCLI(&closed, undo.Argv(target, "")[1:3]...)
	if closed.ID != second.ID || closed.State != src.PRStateClosed {
		t.Fatalf("undo = %+v", closed)
	}
	var open []src.PR
	mustCLI(&open, "status", target)
	if len(open) != 0 {
		t.Fatalf("undo left an open proposal: %+v", open)
	}
	if err := cli(nil, "push", "--to", "fork", second.ID, "--app", "bashy"); err == nil {
		t.Fatal("an abandoned proposal was pushed")
	}
	if got := selfShapeRefs(t, upstream); !maps.Equal(got, upRefs) {
		t.Fatalf("undo changed the upstream refs: %v -> %v", upRefs, got)
	}
	if got := selfShapeRefs(t, forkDir); !maps.Equal(got, forkRefs) || len(forge.prs) != prCount {
		t.Fatalf("undo reached the fork or the forge: %v -> %v, PRs %d -> %d", forkRefs, got, prCount, len(forge.prs))
	}
}
