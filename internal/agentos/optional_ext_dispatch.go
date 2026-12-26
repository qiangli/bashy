package agentos

import (
	"fmt"
	"os"
	"runtime"

	"github.com/qiangli/bash/pathconv"
	"github.com/qiangli/yoke/external/registry"
	"github.com/spf13/cobra"
)

// optionalDirectCobra lists the optional/ external-CLI wrappers that are
// already linked into bashy via cobra_schema.go. govulncheck is deliberately
// excluded because it is built via `go install` and still needs a Go toolchain.
var optionalDirectCobra = map[string]bool{
	"act":         true,
	"act-runner":  true,
	"gh":          true,
	"helm":        true,
	"kopia":       true,
	"kubectl":     true,
	"loom":        true,
	"rclone":      true,
	"seaweedfs":   true,
	"zot":         true,
	"grype":       true,
	"osv-scanner": true,
	"osvscanner":  true,
}

// optionalExtAliases maps optional/ directory or verb aliases to the name
// registered in optionalDirectCobra or yoke/external/registry.
var optionalExtAliases = map[string]string{
	"osvscanner": "osv-scanner",
}

func optionalExtName(name string) string {
	if mapped, ok := optionalExtAliases[name]; ok {
		return mapped
	}
	return name
}

// hasLinkedOptionalExt reports whether name is a linked external-CLI command
// handled by RunOptionalTool (either a direct constructor in cobra_schema.go
// or a yoke/external/registry entry).
func hasLinkedOptionalExt(name string) bool {
	if optionalDirectCobra[name] {
		return true
	}
	if _, ok := registry.Lookup(optionalExtName(name)); ok {
		return true
	}
	return false
}

// optionalLinkedCobra returns the existing Cobra constructor for name without
// duplicating any asset matcher or registry entry.
func optionalLinkedCobra(name string) (*cobra.Command, bool) {
	if optionalDirectCobra[name] {
		if cmd := cobraVerb(name); cmd != nil {
			return cmd, true
		}
	}
	if entry, ok := registry.Lookup(optionalExtName(name)); ok {
		return entry.NewCmd(), true
	}
	return nil, false
}

func adaptOptionalKubeEnv() {
	for _, key := range []string{
		"KUBECONFIG",
		"OUTPOST_KUBECONFIG_PATH",
		"DKS_PEER_KUBECONFIG",
		"DKS_FEDERATION_KUBECONFIG",
	} {
		if val := os.Getenv(key); val != "" {
			_ = os.Setenv(key, pathconv.NativePathList(val))
		}
	}
}

// runLinkedOptionalExt runs a linked external-CLI Cobra command in the
// --bashy-optional-tool child process, preserving Windows kube env/args for
// kubectl and helm and exact child exit status for scanners and all tools.
func runLinkedOptionalExt(name string, args []string) (int, bool) {
	cmd, ok := optionalLinkedCobra(name)
	if !ok {
		return 0, false
	}
	for _, k := range []string{"BASHY_SELF", adapterSelfEnv, adapterExecEnv, adapterInprocEnv, invokedAsEnv} {
		_ = os.Unsetenv(k)
	}
	if runtime.GOOS == "windows" && (name == "kubectl" || name == "helm") {
		adaptOptionalKubeEnv()
		args = pathconv.NativeArgs(args)
	}
	cmd.CompletionOptions.DisableDefaultCmd = true
	cmd.SetArgs(args)
	cmd.SetIn(os.Stdin)
	cmd.SetOut(os.Stdout)
	cmd.SetErr(os.Stderr)
	if err := cmd.Execute(); err != nil {
		code := childErrorStatus(err)
		if code == 0 {
			code = 1
		}
		if err.Error() != "" && cmd.SilenceErrors {
			fmt.Fprintln(os.Stderr, err)
		}
		return code, true
	}
	return 0, true
}
