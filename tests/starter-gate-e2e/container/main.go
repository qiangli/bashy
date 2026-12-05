// Run the seated DAG in a Linux image derived from the locked Bashy base.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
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
	recipe := "FROM " + strings.TrimSpace(string(baseID)) + "\nUSER root\nRUN apt-get update && apt-get install -y --no-install-recommends git ca-certificates && rm -rf /var/lib/apt/lists/*\nCOPY passwd /etc/passwd\nWORKDIR /work\nENTRYPOINT [\"/bashy\"]\n"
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
	for _, key := range []string{"STARTER_GATE_STARTER"} {
		if p := os.Getenv(key); p != "" {
			p, err = filepath.Abs(p)
			if err != nil {
				return err
			}
			args = append(args, "-v", p+":"+p+":ro", "-e", key+"="+p)
		}
	}
	for _, mutation := range []string{"", "start-cap", "no-approval", "no-delegation", "no-identity"} {
		path := evidence
		if mutation != "" {
			path += "." + mutation + ".json"
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			return fmt.Errorf("workflow evidence already exists or is inaccessible: %s", path)
		}
		runArgs := append([]string(nil), args...)
		runArgs = append(runArgs, "-e", "STARTER_GATE_EVIDENCE=/evidence/"+filepath.Base(path), "-e", "STARTER_GATE_MUTATION="+mutation, strings.TrimSpace(string(id)), "dag", "-f", "tests/starter-gate-e2e/dag.md", "seated")
		err := call(runArgs...)
		if mutation == "" && err != nil {
			return fmt.Errorf("seated workflow failed: %w", err)
		}
		if mutation != "" && err == nil {
			return fmt.Errorf("negative %s unexpectedly passed", mutation)
		}
	}
	// Opt-in coverage: the product ships with director answering off. The
	// answering-on path runs in its own container (its own account scope) and is
	// reported separately; it does not decide the landing verdict.
	optPath := evidence + ".answering-on.json"
	if _, err := os.Stat(optPath); !os.IsNotExist(err) {
		return fmt.Errorf("workflow evidence already exists or is inaccessible: %s", optPath)
	}
	optArgs := append([]string(nil), args...)
	optArgs = append(optArgs, "-e", "STARTER_GATE_EVIDENCE=/evidence/"+filepath.Base(optPath), "-e", "STARTER_GATE_MUTATION=answering-on", strings.TrimSpace(string(id)), "dag", "-f", "tests/starter-gate-e2e/dag.md", "seated")
	optErr := call(optArgs...)
	fmt.Printf("answering-on (opt-in, own container): err=%v evidence=%s\n", optErr, optPath)
	data, err := os.ReadFile(evidence)
	if err != nil {
		return err
	}
	var result struct {
		Result   string `json:"result"`
		Platform string `json:"platform"`
		Mode     string `json:"mode"`
		Cases    []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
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
		"added_version": strings.TrimSpace(string(gitVersion)),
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
	for _, c := range result.Cases {
		if c.Name == "harness_question_answering_on" && c.Status == "NOT_RUN" {
			continue
		}
		if c.Status != "PASS" {
			return fmt.Errorf("container case %s was %s", c.Name, c.Status)
		}
		passed[c.Name] = true
	}
	for _, name := range []string{"vacant_steward_refused", "steward_live", "dispatch_zero_model", "harness_question", "harness_question_answering_on", "approval_by_genie", "after_change"} {
		if !passed[name] {
			return fmt.Errorf("container lacks passing case %s", name)
		}
	}
	// Reuse the gate's exact negative assertions, against the four files from
	// separate containers. This mode never launches a workflow on the host.
	verify := exec.Command(bashy, "go", "test", "./tests/starter-gate-e2e", "-run", "^TestNegatives$", "-count=1", "-v")
	verify.Env = append(os.Environ(), "STARTER_GATE_MODE=seated", "STARTER_GATE_NEGATIVES_READ_ONLY=1", "STARTER_GATE_EVIDENCE="+evidence)
	verify.Stdout, verify.Stderr = os.Stdout, os.Stderr
	return verify.Run()
}
