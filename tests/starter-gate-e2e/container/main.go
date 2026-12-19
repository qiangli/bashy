// Run the seated DAG in a Linux image derived from the locked Bashy base.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/qiangli/bashy/tests/starter-gate-e2e/recipe"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("container gate requires the Linux gate host; use the native task here")
	}
	bashy := os.Getenv("BASHY")
	if !filepath.IsAbs(bashy) {
		return fmt.Errorf("BASHY must name the absolute provisioned executable; run bashy dag -f tests/starter-gate-e2e/dag.md container")
	}
	call := func(args ...string) error {
		c := exec.Command(bashy, args...)
		c.Stdout = os.Stdout
		c.Stderr = os.Stderr
		return c.Run()
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	evidence := os.Getenv("STARTER_GATE_EVIDENCE")
	if !filepath.IsAbs(evidence) {
		return fmt.Errorf("set STARTER_GATE_EVIDENCE to a fresh absolute path on the host")
	}
	if _, err := os.Stat(evidence); !os.IsNotExist(err) {
		return fmt.Errorf("evidence path already exists or is inaccessible: %s", evidence)
	}
	if err := os.MkdirAll(filepath.Dir(evidence), 0755); err != nil {
		return err
	}
	f, err := os.Open(filepath.Join(root, "tools/bashy-build/image.lock"))
	if err != nil {
		return err
	}
	defer f.Close()
	lock := map[string]string{}
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		k, v, ok := strings.Cut(scan.Text(), "=")
		if ok {
			lock[k] = v
		}
	}
	if err := scan.Err(); err != nil {
		return err
	}
	if lock["base_image"] == "" || lock["base_digest"] == "" {
		return fmt.Errorf("image.lock lacks the Bashy base identity")
	}
	inspect := exec.Command(bashy, "oci", "image", "inspect", "--format", "{{.Digest}}", lock["base_image"])
	base, err := inspect.Output()
	if err != nil {
		return fmt.Errorf("inspect locked Bashy base (preload it on the Linux gate host): %w", err)
	}
	if strings.TrimSpace(string(base)) != lock["base_digest"] {
		return fmt.Errorf("cached Bashy base differs from image.lock")
	}
	// Build FROM the verified local image ID: a bare manifest digest is not a
	// reference the local builder can resolve.
	baseID, err := exec.Command(bashy, "oci", "image", "inspect", "--format", "{{.Id}}", lock["base_image"]).Output()
	if err != nil || strings.TrimSpace(string(baseID)) == "" {
		return fmt.Errorf("resolve the locked Bashy base's local image ID: %v", err)
	}
	dir, err := os.MkdirTemp("", "starter-container-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	// No arbitrary image override: the repository's Bashy base is authoritative.
	// A real container account, independent of the host's home and registry.
	if err := os.WriteFile(filepath.Join(dir, "passwd"), []byte("root:x:0:0:root:/root:/bashy\ngate:x:10001:10001:Gate:/gate/account:/bashy\n"), 0644); err != nil {
		return err
	}
	recipe := containerRecipe(strings.TrimSpace(string(baseID)))
	if err := os.WriteFile(filepath.Join(dir, "Containerfile"), []byte(recipe), 0600); err != nil {
		return err
	}
	iid := filepath.Join(dir, "image-id")
	if err := call("oci", "build", "--iidfile", iid, "-f", filepath.Join(dir, "Containerfile"), dir); err != nil {
		return err
	}
	id, err := os.ReadFile(iid)
	if err != nil {
		return err
	}
	// Venue: the official base ships no git, which the product requires on Unix
	// (yoke external/gitscm: "unix hosts use the platform git"). Record exactly
	// what the derived test image adds.
	gitVersion, err := exec.Command(bashy, "oci", "run", "--rm", "--entrypoint", "dpkg-query", strings.TrimSpace(string(id)), "-W", "-f", "${Version}", "git").Output()
	if err != nil || strings.TrimSpace(string(gitVersion)) == "" {
		return fmt.Errorf("record the platform git added to the test image: %v", err)
	}
	args := []string{"oci", "run", "--rm", "--userns=keep-id:uid=10001,gid=10001", "--user", "10001:10001", "--passwd=false", "--tmpfs", "/gate:rw,mode=1777", "-v", filepath.Dir(root) + ":" + filepath.Dir(root) + ":rw", "-v", filepath.Dir(evidence) + ":/evidence:rw", "-w", root, "-e", "HOME=/gate/account", "-e", "USER=gate", "-e", "BASHY_ADAPTERS_ROOT=" + root}
	cacheDir, err := gateCacheDir(lock["base_digest"])
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "starter gate: warm caches %s (Go build, Go modules, tool downloads, npm; account state and session sockets stay on tmpfs)\n", cacheDir)
	args = append(args, warmCacheArgs(cacheDir)...)
	for _, key := range []string{"STARTER_GATE_STARTER"} {
		if p := os.Getenv(key); p != "" {
			p, err = filepath.Abs(p)
			if err != nil {
				return err
			}
			args = append(args, "-v", p+":"+p+":ro", "-e", key+"="+p)
		}
	}
	return runAllWorkflows(func(workflow string) error {
		mutation := workflow
		row := strings.TrimPrefix(workflow, "recipe-")
		isRecipe := row != workflow
		if isRecipe {
			mutation = ""
			if strings.HasSuffix(row, "-questions-off") {
				row = strings.TrimSuffix(row, "-questions-off")
				mutation = "visitor-questions-off"
			}
			if strings.HasSuffix(row, "-no-owner-delegation") {
				row = strings.TrimSuffix(row, "-no-owner-delegation")
				mutation = "no-owner-delegation"
			}
		}
		path := evidence
		if workflow != "" {
			path += "." + workflow + ".json"
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			return fmt.Errorf("workflow evidence already exists or is inaccessible: %s", path)
		}
		runArgs := append([]string(nil), args...)
		if workflow == "members" {
			mutation = ""
			runArgs = append(runArgs, "-e", "STARTER_GATE_MEMBERS=1")
		}
		if isRecipe {
			runArgs = append(runArgs, "-e", "STARTER_GATE_RECIPE="+row)
		}
		runArgs = append(runArgs, "-e", "STARTER_GATE_EVIDENCE=/evidence/"+filepath.Base(path), "-e", "STARTER_GATE_MUTATION="+mutation, strings.TrimSpace(string(id)), "dag", "-f", "tests/starter-gate-e2e/dag.md", "seated")
		err := call(runArgs...)
		if isRecipe && mutation == "visitor-questions-off" {
			if err == nil {
				return fmt.Errorf("visitor opt-out negative unexpectedly passed")
			}
			return validateVisitorNegative(path)
		}
		if isRecipe && mutation == "no-owner-delegation" {
			if err == nil {
				return fmt.Errorf("recipe negative unexpectedly passed")
			}
			return validateRecipeNegative(path, row)
		}
		if isRecipe || workflow == "members" {
			return errors.Join(err, validatePositive(path, workflow, lock, strings.TrimSpace(string(gitVersion))))
		}
		if mutation == "" || mutation == "answering-on" {
			return errors.Join(err, validatePositive(path, mutation, lock, strings.TrimSpace(string(gitVersion))))
		}
		if err == nil {
			return fmt.Errorf("negative %s unexpectedly passed", mutation)
		}
		test := "TestNegatives"
		if mutation == "answering-no-delegation" {
			test = "TestAnsweringNegatives"
		}
		verify := exec.Command(bashy, "go", "test", "./tests/starter-gate-e2e", "-run", "^"+test+"$/^"+mutation+"$", "-count=1", "-v")
		verify.Env = append(os.Environ(), "STARTER_GATE_MODE=seated", "STARTER_GATE_NEGATIVES_READ_ONLY=1", "STARTER_GATE_EVIDENCE="+evidence)
		verify.Stdout, verify.Stderr = os.Stdout, os.Stderr
		return verify.Run()
	})
}

func containerRecipe(baseID string) string {
	// The locked Bashy base is FROM scratch and has no package manager.
	// Install platform git in a separate stage, then add its filesystem to
	// the verified base; Unix story operations require that git executable.
	return "FROM docker.io/library/debian:bookworm-slim AS git-tools\nRUN apt-get update && apt-get install -y --no-install-recommends git ca-certificates && rm -rf /var/lib/apt/lists/*\nFROM " + baseID + "\nUSER root\nCOPY --from=git-tools / /\nRUN chmod 0755 /root\nCOPY passwd /etc/passwd\nWORKDIR /work\nENTRYPOINT [\"/bashy\"]\n"
}

// All workflows run, including after unexpected success or missing evidence.
// Opt-in results have their own verdict and never change the landing verdict.
func runWorkflows(run func(string) error) error {
	var landing, optIn []error
	for _, mutation := range []string{"", "start-cap", "no-approval", "no-owner-delegation", "no-identity", "answering-on", "answering-no-delegation"} {
		name, group := mutation, "landing"
		if name == "" {
			name = "main"
		}
		if strings.HasPrefix(mutation, "answering-") {
			group = "answering-on (opt-in)"
		}
		err := run(mutation)
		status := "PASS"
		if err != nil {
			status = "FAIL"
			err = fmt.Errorf("%s: %w", name, err)
			if group == "landing" {
				landing = append(landing, err)
			} else {
				optIn = append(optIn, err)
			}
		}
		fmt.Printf("%s %s: %s err=%v\n", group, name, status, err)
	}
	fmt.Printf("landing verdict: %s; answering-on (opt-in) verdict: %s\n", verdict(landing), verdict(optIn))
	all := append(landing, optIn...)
	fmt.Printf("overall gate verdict: %s\n", verdict(all))
	return errors.Join(all...)
}

func verdict(errs []error) string {
	if len(errs) != 0 {
		return "FAIL"
	}
	return "PASS"
}

func validatePositive(evidence, mutation string, lock map[string]string, gitVersion string) error {
	data, err := os.ReadFile(evidence)
	if err != nil {
		return err
	}
	var result struct {
		Result    string            `json:"result"`
		Platform  string            `json:"platform"`
		Mode      string            `json:"mode"`
		Commits   map[string]string `json:"commits"`
		Decisions map[string]string `json:"decisions"`
		Cases     []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
			Reason string `json:"reason"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return err
	}
	var full map[string]any
	if err := json.Unmarshal(data, &full); err != nil {
		return err
	}
	full["venue"] = map[string]any{
		"base_image":    lock["base_image"],
		"base_digest":   lock["base_digest"],
		"added_package": "git",
		"added_version": gitVersion,
		"note":          "platform git added to the test image; the official base image does not ship it",
	}
	if out, err := json.MarshalIndent(full, "", "  "); err == nil {
		if err := os.WriteFile(evidence, out, 0644); err != nil {
			return err
		}
	}
	if result.Result != "PASS" || result.Mode != "seated" || !strings.HasPrefix(result.Platform, "linux/") {
		return fmt.Errorf("container did not produce seated Linux PASS evidence: %s", data)
	}
	passed := map[string]bool{}
	deferred := map[string]bool{}
	for _, c := range result.Cases {
		if mutation == "recipe-paid-work" {
			if passed[c.Name] || deferred[c.Name] {
				return fmt.Errorf("duplicate paid-work case %s", c.Name)
			}
			s4, checked := result.Commits["shape_submit_story"]
			if strings.HasSuffix(c.Name, "/submit_assignee") && checked && s4 == "" && result.Commits["yoke"] != "" && c.Status == "NOT_RUN" && c.Reason == recipe.PaidWorkS4Reason {
				deferred[c.Name] = true
				continue
			}
		}
		if mutation == "answering-on" && c.Status == "NOT_RUN" && (c.Name == "verify_preview" || c.Name == "meet_discussion" || c.Name == "approval_by_genie" || c.Name == "after_change") {
			continue
		}
		if c.Name == "harness_question_answering_on" && c.Status == "NOT_RUN" {
			continue
		}
		if c.Status != "PASS" {
			return fmt.Errorf("container case %s was %s", c.Name, c.Status)
		}
		passed[c.Name] = true
	}
	required := []string{"vacant_steward_refused", "steward_live", "dispatch_zero_model", "harness_question"}
	if mutation == "answering-on" {
		required = append(required, "harness_question_answering_on")
	} else {
		required = append(required, "approval_by_genie", "after_change")
	}
	if mutation == "members" {
		required = recipe.MemberSteps[:]
	}
	if mutation == "recipe-published" {
		required = recipe.PublishedCases()
		if len(result.Cases) != len(required) || result.Commits["bashy"] == "" || result.Commits["yoke"] == "" {
			return fmt.Errorf("published journey missing exact inventory or source revisions")
		}
		for _, tag := range recipe.PublishedReleases() {
			if result.Commits[tag] == "" || result.Decisions[tag] == "" {
				return fmt.Errorf("missing %s approved candidate or revision", tag)
			}
		}
	} else if mutation == "recipe-paid-work" {
		required = recipe.PaidWorkCases()
	} else if strings.HasPrefix(mutation, "recipe-") {
		required = recipe.RequiredStages(strings.TrimPrefix(mutation, "recipe-"))
		var detail struct {
			Recipe struct {
				Row        string `json:"row"`
				FakeLayers string `json:"fake_layers"`
				Inputs     struct {
					Digest string `json:"digest"`
				} `json:"inputs"`
			} `json:"recipe"`
		}
		if err := json.Unmarshal(data, &detail); err != nil {
			return err
		}
		if detail.Recipe.Row != strings.TrimPrefix(mutation, "recipe-") || detail.Recipe.FakeLayers != recipe.Layers(detail.Recipe.Row) || detail.Recipe.Inputs.Digest == "" {
			return fmt.Errorf("recipe evidence lacks row, pack identity or fake-layer disclosure")
		}
		cases := map[string][]string{}
		for _, c := range result.Cases {
			cases[c.Name] = append(cases[c.Name], c.Status)
		}
		if err := recipe.ValidateStages(cases, detail.Recipe.Row); err != nil {
			return err
		}
	}
	for _, name := range required {
		if !passed[name] && !deferred[name] {
			return fmt.Errorf("container lacks passing case %s", name)
		}
	}
	return nil
}

// Keep the seven established workflows and their verdict grouping unchanged.
// Rehearsals always execute anew; no pack digest or Go test cache skips a run.
func runAllWorkflows(run func(string) error) error {
	// STARTER_GATE_ONLY runs one named workflow: a diagnosis, never a lane run.
	if only := strings.TrimSpace(os.Getenv("STARTER_GATE_ONLY")); only != "" {
		row := only
		if row == "main" {
			// The landing row is the unmutated run; its report name is main.
			row = ""
		}
		err := run(row)
		fmt.Printf("%s (only): %s err=%v\n", only, verdictNonNil(err), err)
		return err
	}
	// Rehearsal rows run first, solo first: the single-owner test needs it.
	var errs []error
	for _, row := range []string{"solo", "solo-no-owner-delegation", "aoc", "owner-admin", "visitor-aoc", "visitor-aoc-questions-off", "paid-work", "published"} {
		name := "recipe-" + row
		err := run(name)
		fmt.Printf("%s: %s err=%v\n", name, verdictNonNil(err), err)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	errs = append(errs, runWorkflows(run))
	err := run("members")
	fmt.Printf("members: %s err=%v\n", verdictNonNil(err), err)
	if err != nil {
		errs = append(errs, fmt.Errorf("members: %w", err))
	}
	return errors.Join(errs...)
}
func verdictNonNil(err error) string {
	if err != nil {
		return "FAIL"
	}
	return "PASS"
}

func validateRecipeNegative(path, row string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var e struct {
		Result   string `json:"result"`
		Mode     string `json:"mode"`
		Platform string `json:"platform"`
		Mutation string `json:"mutation"`
		Pending  bool   `json:"owner_approval_pending"`
		Refusal  string `json:"owner_delegation_refusal"`
		Recipe   struct {
			Row string `json:"row"`
		} `json:"recipe"`
		Cases []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"cases"`
	}
	if err = json.Unmarshal(data, &e); err != nil {
		return err
	}
	if e.Result != "FAIL" || e.Mode != "seated" || !strings.HasPrefix(e.Platform, "linux/") || e.Recipe.Row != row || e.Mutation != "no-owner-delegation" || !e.Pending || !strings.Contains(e.Refusal, "no delegation from") || !strings.Contains(e.Refusal, "bashy approve delegate --to ") {
		return fmt.Errorf("recipe negative lacks pending owner-delegation refusal")
	}
	found := false
	for _, c := range e.Cases {
		if c.Name == "owner_approval" && c.Status == "FAIL" && !found {
			found = true
			continue
		}
		if found || c.Status != "PASS" {
			return fmt.Errorf("recipe negative failed outside owner_approval: %s %s", c.Name, c.Status)
		}
	}
	if !found {
		return fmt.Errorf("recipe negative did not fail at owner_approval")
	}
	return nil
}

func validateVisitorNegative(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var e struct {
		Result, Mode, Platform, Mutation string
		Decisions                        map[string]string
		Recipe                           struct{ Row string }
		Cases                            []struct{ Name, Status string }
	}
	if err := json.Unmarshal(data, &e); err != nil {
		return err
	}
	if e.Result != "FAIL" || e.Mode != "seated" || !strings.HasPrefix(e.Platform, "linux/") || e.Mutation != "visitor-questions-off" || e.Recipe.Row != "visitor-aoc" || e.Decisions["visitor_opt_out"] != "refused at site_request; circle store HEAD unchanged; zero local visitor rooms; no admin/contractor send" {
		return fmt.Errorf("visitor negative lacks exact refusal and zero-send evidence")
	}
	found := false
	seen := map[string]bool{}
	for _, c := range e.Cases {
		if seen[c.Name] || found {
			return fmt.Errorf("duplicate or post-refusal stage %s", c.Name)
		}
		seen[c.Name] = true
		if c.Name == "visitor_question" && c.Status == "FAIL" {
			found = true
			continue
		}
		if c.Status != "PASS" {
			return fmt.Errorf("visitor negative failed outside visitor_question: %s", c.Name)
		}
	}
	if !found || !seen["site_setup"] || !seen["visitor_open_site"] || seen["request"] || seen["dispatch"] {
		return fmt.Errorf("visitor negative has incomplete preconditions or dispatched work")
	}
	return nil
}

// gateCacheDir is the lane's persistent cache for the seated containers:
// STARTER_GATE_CACHE when set, else the user cache directory, keyed by the
// locked base digest so a new base starts cold. Build and module caches are
// content-addressed and tools are digest-verified, so sharing them across
// runs changes no verdict; only build time. Account state (HOME, registries,
// stores) stays on each container's tmpfs.
func gateCacheDir(baseDigest string) (string, error) {
	dir := os.Getenv("STARTER_GATE_CACHE")
	if dir == "" {
		root, err := os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("no user cache directory; set STARTER_GATE_CACHE to an absolute path: %w", err)
		}
		key := strings.TrimPrefix(baseDigest, "sha256:")
		if len(key) > 12 {
			key = key[:12]
		}
		dir = filepath.Join(root, "starter-gate", key)
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("STARTER_GATE_CACHE must be an absolute path, got %q", dir)
	}
	// The seated account is uid 10001 inside the container, not the lane
	// account that owns this directory: open it the way the /gate tmpfs is
	// opened (mode 1777) so the account can write its caches.
	for _, sub := range []string{"go-build", "gomod", "bin", "npm"} {
		p := filepath.Join(dir, sub)
		if err := os.MkdirAll(p, 0o755); err != nil {
			return "", fmt.Errorf("create the gate cache %s: %w", dir, err)
		}
		if err := os.Chmod(p, 0o777|os.ModeSticky); err != nil {
			return "", fmt.Errorf("open the gate cache %s to the container account: %w", p, err)
		}
	}
	return dir, nil
}

// warmCacheArgs mounts the lane cache and points only content-addressed caches
// at it: Go build and module caches, bashy's verified tool downloads and npm.
// Never XDG_CACHE_HOME as a whole: bashy keeps its warm session socket and
// registries under the user cache directory, and sharing those across seated
// containers and runs breaks process identity (Sprint 926 full-25 run).
func warmCacheArgs(dir string) []string {
	const in = "/gate-cache"
	return []string{"-v", dir + ":" + in + ":rw",
		"-e", "GOCACHE=" + in + "/go-build", "-e", "GOMODCACHE=" + in + "/gomod", "-e", "BASHY_BIN_CACHE=" + in + "/bin", "-e", "npm_config_cache=" + in + "/npm"}
}
