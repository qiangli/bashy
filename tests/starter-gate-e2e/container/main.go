// Run the native DAG in a Linux image derived from the locked Bashy base.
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
	if bashy == "" {
		bashy = "bashy"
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
	inspect := exec.Command(bashy, "oci", "image", "inspect", "--format", "{{.Id}}", lock["base_image"])
	base, err := inspect.Output()
	if err != nil {
		return fmt.Errorf("inspect locked Bashy base (preload it on the Linux gate host): %w", err)
	}
	if strings.TrimSpace(string(base)) != lock["base_digest"] {
		return fmt.Errorf("cached Bashy base differs from image.lock")
	}
	dir, err := os.MkdirTemp("", "starter-container-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	// No arbitrary image override: the repository's Bashy base is authoritative.
	recipe := "FROM " + lock["base_digest"] + "\nWORKDIR /work\nENTRYPOINT [\"/bashy\"]\n"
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
	args := []string{"oci", "run", "--rm", "--userns=keep-id:uid=10001,gid=10001", "--user", "10001:10001", "-v", filepath.Dir(root) + ":" + filepath.Dir(root) + ":rw", "-v", filepath.Dir(evidence) + ":/evidence:rw", "-w", root, "-e", "STARTER_GATE_EVIDENCE=/evidence/" + filepath.Base(evidence)}
	for _, key := range []string{"STARTER_GATE_STARTER"} {
		if p := os.Getenv(key); p != "" {
			p, err = filepath.Abs(p)
			if err != nil {
				return err
			}
			args = append(args, "-v", p+":"+p+":ro", "-e", key+"="+p)
		}
	}
	args = append(args, strings.TrimSpace(string(id)), "dag", "-f", "tests/starter-gate-e2e/dag.md", "native")
	if err := call(args...); err != nil {
		return err
	}
	data, err := os.ReadFile(evidence)
	if err != nil {
		return err
	}
	var result struct {
		Result   string `json:"result"`
		Platform string `json:"platform"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return err
	}
	if result.Result != "PASS" || !strings.HasPrefix(result.Platform, "linux/") {
		return fmt.Errorf("container did not produce Linux PASS evidence: %s", data)
	}
	return nil
}
