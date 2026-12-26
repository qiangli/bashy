package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type fakeDKSNamespaceClient struct {
	items   []string
	allowed map[string]bool
	seen    []string
	err     error
}

func (f *fakeDKSNamespaceClient) List(context.Context) ([]string, error) {
	return f.items, nil
}
func (f *fakeDKSNamespaceClient) Access(_ context.Context, name string) (bool, error) {
	f.seen = append(f.seen, name)
	if f.err != nil {
		return false, f.err
	}
	return f.allowed[name], nil
}

const testKubeconfigYAML = `apiVersion: v1
kind: Config
current-context: satellite
contexts:
- name: satellite
  context:
    cluster: satellite
    user: member
    namespace: default
- name: other
  context:
    cluster: other
    user: member
    namespace: unchanged
clusters:
- name: satellite
  cluster:
    server: https://example.invalid
users:
- name: member
  user:
    token: fake
`

func TestDKSScopeNamespace(t *testing.T) {
	for _, tc := range []struct{ path, want string }{
		{"grade-10-9/a", "scope-grade-10-9-a"},
		{"a", "scope-a"},
		{"", ""}, {"a//b", ""}, {"A/b", ""}, {"a/../b", ""},
	} {
		got, err := dksScopeNamespace(tc.path)
		if tc.want == "" && err == nil || tc.want != "" && (err != nil || got != tc.want) {
			t.Errorf("%q = %q, %v; want %q", tc.path, got, err, tc.want)
		}
	}
}

func TestDKSScopeConfigRejectsMultipleKubeconfigs(t *testing.T) {
	t.Setenv("KUBECONFIG", "a"+string(os.PathListSeparator)+"b")
	_, _, err := dksScopeConfig()
	if err == nil || !strings.Contains(err.Error(), "multiple kubeconfig") {
		t.Fatalf("err = %v; want multiple kubeconfig error", err)
	}
}

func TestDKSScopeUseWritesCurrentContext(t *testing.T) {
	t.Setenv("BASHY_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(testKubeconfigYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", path)

	var gotKubeconfig string
	var gotArgs []string
	orig := dksKubectlRunner
	dksKubectlRunner = func(_ context.Context, kc string, _ []byte, args ...string) ([]byte, error) {
		gotKubeconfig = kc
		gotArgs = append([]string(nil), args...)
		return nil, nil
	}
	t.Cleanup(func() { dksKubectlRunner = orig })

	handled, code := handleDKSScope([]string{"use", "@scope:grade-10-9/a"})
	if !handled || code != 0 {
		t.Fatalf("handled=%v code=%d", handled, code)
	}
	if gotKubeconfig != path {
		t.Errorf("kubeconfig = %q; want %q", gotKubeconfig, path)
	}
	wantArgs := []string{"config", "set-context", "--current", "--namespace=scope-grade-10-9-a"}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Errorf("args = %v; want %v", gotArgs, wantArgs)
	}
	if handled, _ := handleDKSScope([]string{"use", "workspace"}); handled {
		t.Error("workspace selection was intercepted")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestDKSScopeRowsFiltersAccess(t *testing.T) {
	f := &fakeDKSNamespaceClient{
		items:   []string{"default", "scope-grade-10-9-a", "scope-secret", "scope-other"},
		allowed: map[string]bool{"scope-grade-10-9-a": true, "scope-other": true},
	}
	rows, err := dksScopeRows(context.Background(), f, "scope-grade-10-9-a")
	if err != nil {
		t.Fatal(err)
	}
	want := []dksNamespaceRow{{Namespace: "scope-grade-10-9-a", Current: true}, {Namespace: "scope-other"}}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("rows = %#v; want %#v", rows, want)
	}
	if !reflect.DeepEqual(f.seen, []string{"scope-grade-10-9-a", "scope-secret", "scope-other"}) {
		t.Errorf("access checks = %v", f.seen)
	}
}

func TestDKSScopeRowsAccessError(t *testing.T) {
	f := &fakeDKSNamespaceClient{
		items: []string{"scope-grade-10-9-a"},
		err:   errors.New("access review failed"),
	}
	if _, err := dksScopeRows(context.Background(), f, ""); err == nil || !strings.Contains(err.Error(), "access review failed") {
		t.Fatalf("err = %v; want access review failed", err)
	}
}

func TestDKSScopeKubectlClientListAndAccess(t *testing.T) {
	orig := dksKubectlRunner
	t.Cleanup(func() { dksKubectlRunner = orig })

	var lastArgs []string
	var lastStdin []byte
	var evalErr string
	dksKubectlRunner = func(_ context.Context, _ string, stdin []byte, args ...string) ([]byte, error) {
		lastArgs = append([]string(nil), args...)
		lastStdin = append([]byte(nil), stdin...)
		if len(args) >= 2 && args[0] == "get" && args[1] == "namespaces" {
			return []byte(`{"items":[{"metadata":{"name":"default"}},{"metadata":{"name":"scope-a"}}]}`), nil
		}
		if evalErr != "" {
			return []byte(`{"status":{"allowed":false,"evaluationError":"` + evalErr + `"}}`), nil
		}
		return []byte(`{"status":{"allowed":true}}`), nil
	}

	client := kubectlDKSNamespaceClient{kubeconfig: "/tmp/kc"}
	names, err := client.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if !reflect.DeepEqual(names, []string{"default", "scope-a"}) {
		t.Errorf("List = %v", names)
	}
	if !reflect.DeepEqual(lastArgs, []string{"get", "namespaces", "-o", "json"}) {
		t.Errorf("List args = %v", lastArgs)
	}

	allowed, err := client.Access(context.Background(), "scope-a")
	if err != nil || !allowed {
		t.Fatalf("Access = %v, %v; want true, nil", allowed, err)
	}
	var req map[string]any
	if err := json.Unmarshal(lastStdin, &req); err != nil {
		t.Fatalf("invalid review stdin JSON: %v", err)
	}
	if req["kind"] != "SelfSubjectAccessReview" {
		t.Errorf("review kind = %v", req["kind"])
	}

	evalErr = "rbac denied"
	if _, err := client.Access(context.Background(), "scope-a"); err == nil || !strings.Contains(err.Error(), "rbac denied") {
		t.Fatalf("evaluationError = %v; want rbac denied", err)
	}
}
