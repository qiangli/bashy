package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/qiangli/yoke/external/kube"
	"github.com/qiangli/yoke/pkg/dagrun"
)

var scopeSegment = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$`)

func dksScopeNamespace(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("scope path is empty")
	}
	parts := strings.Split(path, "/")
	for _, part := range parts {
		if !scopeSegment.MatchString(part) {
			return "", fmt.Errorf("invalid scope path %q", path)
		}
	}
	ns := "scope-" + strings.Join(parts, "-")
	if len(ns) > 63 {
		return "", fmt.Errorf("scope namespace exceeds 63 characters")
	}
	return ns, nil
}

type dksKubeconfig struct {
	CurrentContext string `yaml:"current-context"`
	Contexts       []struct {
		Name    string `yaml:"name"`
		Context struct {
			Namespace string `yaml:"namespace"`
		} `yaml:"context"`
	} `yaml:"contexts"`
}

func (c *dksKubeconfig) currentNamespace() (string, bool) {
	if c == nil || c.CurrentContext == "" {
		return "", false
	}
	for _, ctx := range c.Contexts {
		if ctx.Name == c.CurrentContext {
			return ctx.Context.Namespace, true
		}
	}
	return "", false
}

// dksScopeConfig uses the same kubeconfig selection as bashy kubectl and helm.
// Namespace changes require one writable file; a multi-file KUBECONFIG would
// otherwise make the destination of the edit ambiguous.
func dksScopeConfig() (string, *dksKubeconfig, error) {
	res, err := kube.ResolveKubeconfig()
	if err != nil {
		return "", nil, err
	}
	path := res.KUBECONFIG
	if explicit := os.Getenv("KUBECONFIG"); explicit != "" {
		path = explicit
	}
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", nil, err
		}
		path = filepath.Join(home, ".kube", "config")
	}
	if strings.Contains(path, string(os.PathListSeparator)) {
		return "", nil, fmt.Errorf("multiple kubeconfig files are not supported for namespace selection")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", nil, err
	}
	var config dksKubeconfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return "", nil, err
	}
	if _, ok := config.currentNamespace(); !ok {
		return "", nil, fmt.Errorf("kubeconfig has no current context")
	}
	return path, &config, nil
}

// setDKSScopeNamespace updates only the current context's namespace in path
// using a yaml.Node AST so other contexts and unknown fields are preserved.
// Writes to a temporary file (mode 0600) in the same directory and renames.
func setDKSScopeNamespace(path, ns string) error {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	} else {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return fmt.Errorf("kubeconfig has no current context")
	}
	root := doc.Content[0]
	current := ""
	var contexts *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		switch root.Content[i].Value {
		case "current-context":
			current = root.Content[i+1].Value
		case "contexts":
			contexts = root.Content[i+1]
		}
	}
	if current == "" || contexts == nil || contexts.Kind != yaml.SequenceNode {
		return fmt.Errorf("kubeconfig has no current context")
	}
	var target *yaml.Node
	for _, entry := range contexts.Content {
		if entry.Kind != yaml.MappingNode {
			continue
		}
		var name string
		var ctxNode *yaml.Node
		for i := 0; i+1 < len(entry.Content); i += 2 {
			switch entry.Content[i].Value {
			case "name":
				name = entry.Content[i+1].Value
			case "context":
				ctxNode = entry.Content[i+1]
			}
		}
		if name == current {
			if ctxNode == nil || ctxNode.Kind != yaml.MappingNode {
				ctxNode = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
				entry.Content = append(entry.Content,
					&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "context"},
					ctxNode,
				)
			}
			target = ctxNode
			break
		}
	}
	if target == nil {
		return fmt.Errorf("kubeconfig has no current context")
	}
	updated := false
	for i := 0; i+1 < len(target.Content); i += 2 {
		if target.Content[i].Value == "namespace" {
			target.Content[i+1].Kind = yaml.ScalarNode
			target.Content[i+1].Tag = "!!str"
			target.Content[i+1].Value = ns
			updated = true
			break
		}
	}
	if !updated {
		target.Content = append(target.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "namespace"},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: ns},
		)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		_ = enc.Close()
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".kubeconfig-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

// dksKubectlRunner invokes bashy's own kubectl (never the system kubectl).
var (
	dksKubectlRunner         = execDKSScopeKubectl
	dksKubectlPrepare        = defaultPrepareDKSScopeKubectl
	dksKubectlPrepareTimeout = 3 * time.Minute
	dksClusterTimeout        = 15 * time.Second
)

func defaultPrepareDKSScopeKubectl(kubeconfig string) error {
	ctx, cancel := context.WithTimeout(context.Background(), dksKubectlPrepareTimeout)
	defer cancel()
	if _, err := dksKubectlRunner(ctx, kubeconfig, nil, "version", "--client"); err != nil {
		return fmt.Errorf("kubectl is not ready (run `bashy kubectl version --client` while online to fetch it): %w", err)
	}
	return nil
}

func runDKSScopeList(path, currentNS string) ([]dksNamespaceRow, error) {
	if err := dksKubectlPrepare(path); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), dksClusterTimeout)
	defer cancel()
	return dksScopeRows(ctx, kubectlDKSNamespaceClient{kubeconfig: path}, currentNS)
}

func execDKSScopeKubectl(ctx context.Context, kubeconfig string, stdin []byte, args ...string) ([]byte, error) {
	fullArgs := []string{"kubectl"}
	if kubeconfig != "" {
		fullArgs = append(fullArgs, "--kubeconfig", kubeconfig)
	}
	fullArgs = append(fullArgs, args...)
	cmd := exec.CommandContext(ctx, bashySelfPath(), fullArgs...)
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("kubectl %s: %w: %s", strings.Join(args, " "), err, msg)
		}
		return nil, fmt.Errorf("kubectl %s: %w", strings.Join(args, " "), err)
	}
	return stdout.Bytes(), nil
}

type dksNamespaceClient interface {
	List(context.Context) ([]string, error)
	Access(context.Context, string) (bool, error)
}

type kubectlDKSNamespaceClient struct{ kubeconfig string }

func (c kubectlDKSNamespaceClient) List(ctx context.Context) ([]string, error) {
	out, err := dksKubectlRunner(ctx, c.kubeconfig, nil, "get", "namespaces", "-o", "json")
	if err != nil {
		return nil, err
	}
	var list struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
		} `json:"items"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, fmt.Errorf("parse namespaces: %w", err)
	}
	names := make([]string, 0, len(list.Items))
	for _, item := range list.Items {
		names = append(names, item.Metadata.Name)
	}
	return names, nil
}

func (c kubectlDKSNamespaceClient) Access(ctx context.Context, ns string) (bool, error) {
	req := struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
		Spec       struct {
			ResourceAttributes struct {
				Namespace string `json:"namespace"`
				Verb      string `json:"verb"`
				Group     string `json:"group"`
				Resource  string `json:"resource"`
			} `json:"resourceAttributes"`
		} `json:"spec"`
	}{
		APIVersion: "authorization.k8s.io/v1",
		Kind:       "SelfSubjectAccessReview",
	}
	req.Spec.ResourceAttributes.Namespace = ns
	req.Spec.ResourceAttributes.Verb = "get"
	req.Spec.ResourceAttributes.Group = ""
	req.Spec.ResourceAttributes.Resource = "pods"

	payload, err := json.Marshal(req)
	if err != nil {
		return false, err
	}
	out, err := dksKubectlRunner(ctx, c.kubeconfig, payload, "create", "--raw", "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews", "-f", "-")
	if err != nil {
		return false, err
	}
	var review struct {
		Status struct {
			Allowed         bool   `json:"allowed"`
			EvaluationError string `json:"evaluationError"`
		} `json:"status"`
	}
	if err := json.Unmarshal(out, &review); err != nil {
		return false, fmt.Errorf("parse access review for %s: %w", ns, err)
	}
	if review.Status.EvaluationError != "" {
		return false, fmt.Errorf("access review for %s: %s", ns, review.Status.EvaluationError)
	}
	return review.Status.Allowed, nil
}

type dksNamespaceRow struct {
	Namespace string `json:"namespace"`
	Current   bool   `json:"current"`
}

func dksScopeRows(ctx context.Context, client dksNamespaceClient, current string) ([]dksNamespaceRow, error) {
	names, err := client.List(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]dksNamespaceRow, 0)
	for _, name := range names {
		if !strings.HasPrefix(name, "scope-") {
			continue
		}
		allowed, err := client.Access(ctx, name)
		if err != nil {
			return nil, err
		}
		if allowed {
			rows = append(rows, dksNamespaceRow{Namespace: name, Current: name == current})
		}
	}
	return rows, nil
}

func dksScopeStore() (*dagrun.Store, error) {
	home := strings.TrimSpace(os.Getenv("BASHY_HOME"))
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		home = filepath.Join(home, ".bashy")
	}
	return dagrun.OpenStore(filepath.Join(home, "dks", "context"))
}

// handleDKSScope extends the existing use verb and adds its namespace list.
// Other use forms keep going to the existing workspace handler.
func handleDKSScope(args []string) (bool, int) {
	if len(args) == 0 {
		return false, 0
	}
	if args[0] == "use" {
		if len(args) == 1 {
			store, err := dksScopeStore()
			if err == nil {
				_, selected, currentErr := store.Current()
				if currentErr == nil && selected {
					return false, 0
				}
			}
			_, cfg, err := dksScopeConfig()
			if err == nil {
				ns, _ := cfg.currentNamespace()
				if strings.HasPrefix(ns, "scope-") {
					fmt.Printf("dks: scope namespace %s\n", ns)
					return true, 0
				}
			}
			return false, 0
		}
		if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
			fmt.Println("usage: bashy dks use @scope:<path> | <name>[@k8s:<context>] | @ws:<id> | --none\n@scope:<path> selects the matching scope namespace in the current kubeconfig context.")
			return true, 0
		}
		if len(args) == 2 && strings.HasPrefix(args[1], "@scope:") {
			ns, err := dksScopeNamespace(strings.TrimPrefix(args[1], "@scope:"))
			if err == nil {
				path, _, loadErr := dksScopeConfig()
				if loadErr != nil {
					err = loadErr
				} else {
					err = setDKSScopeNamespace(path, ns)
				}
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "bashy dks use: %v\n", err)
				return true, 1
			}
			store, err := dksScopeStore()
			if err != nil {
				fmt.Fprintf(os.Stderr, "bashy dks use: %v\n", err)
				return true, 1
			}
			if err := store.Clear(); err != nil {
				fmt.Fprintf(os.Stderr, "bashy dks use: %v\n", err)
				return true, 1
			}
			fmt.Printf("dks: using %s\n", ns)
			return true, 0
		}
		return false, 0
	}
	if args[0] != "list" {
		return false, 0
	}
	if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
		fmt.Println("usage: bashy dks list [--json]\nList scope namespaces reachable by the issued kubeconfig account.")
		return true, 0
	}
	if len(args) > 2 || len(args) == 2 && args[1] != "--json" {
		fmt.Fprintln(os.Stderr, "usage: bashy dks list [--json]")
		return true, 2
	}
	path, cfg, err := dksScopeConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "bashy dks list: %v\n", err)
		return true, 1
	}
	currentNS, _ := cfg.currentNamespace()
	rows, err := runDKSScopeList(path, currentNS)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bashy dks list: %v\n", err)
		return true, 1
	}
	if len(args) == 2 {
		_ = json.NewEncoder(os.Stdout).Encode(rows)
	} else {
		for _, row := range rows {
			marker := " "
			if row.Current {
				marker = "*"
			}
			fmt.Printf("%s %s\n", marker, row.Namespace)
		}
	}
	return true, 0
}
