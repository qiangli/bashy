package main

// Release-package contract tests that require no nFPM installation.
// (Port of LinuxPackageContractTest in scripts/test-release-packages.py.)

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func readRepo(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot(t), name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestNfpmPackagesAllLinuxProductsInEachRequiredFormat(t *testing.T) {
	if !reflect.DeepEqual(LinuxPackageFormats, []string{"deb", "rpm", "apk"}) {
		t.Fatalf("Linux package formats = %v", LinuxPackageFormats)
	}
	packager := readRepo(t, "tools/release/distpkg.go")
	if !strings.Contains(packager, "for _, format := range LinuxPackageFormats") {
		t.Fatal("packager does not package every Linux format")
	}
	stage := t.TempDir()
	names := []string{"bashy", "bash", "sh", "outpost", "bash.real", "sh.real"}
	for _, name := range names {
		write(t, filepath.Join(stage, name), "")
	}
	root := repoRoot(t)
	config, err := NfpmConfig(stage, root, root, "1.0.0-rc.38-dev", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := config.Get("license"); v != "BSD-3-Clause AND MIT" {
		t.Fatalf("license = %v", v)
	}
	scripts, _ := config.Get("scripts")
	if post, _ := scripts.(Object).Get("postinstall"); !strings.HasSuffix(post.(string), "scripts/linux-package-postinstall.sh") {
		t.Fatalf("postinstall = %v", post)
	}
	all, _ := contentDsts(t, config)
	var private []string
	for _, dst := range all {
		if strings.HasPrefix(dst, "/usr/lib/bashy/bin/") {
			private = append(private, dst)
		}
	}
	var want []string
	for _, name := range names {
		want = append(want, "/usr/lib/bashy/bin/"+name)
	}
	if !reflect.DeepEqual(sortedCopy(private), sortedCopy(want)) {
		t.Fatalf("private payloads = %v, want %v", private, want)
	}
}

func TestPostinstallNeverStartsOrEnablesAService(t *testing.T) {
	script := readRepo(t, "scripts/linux-package-postinstall.sh")
	forbidden := regexp.MustCompile(`(?i)\b(systemctl|service|rc-service|start|enable)\b`)
	if forbidden.MatchString(script) {
		t.Fatalf("postinstall starts or enables a service:\n%s", script)
	}
}

func TestReleaseWorkflowListsAndChecksPackageContents(t *testing.T) {
	readRepo(t, ".github/workflows/release.yml")
	if !strings.Contains(readRepo(t, "tools/release/dist.go"), "scripts/verify-linux-packages.sh") {
		t.Fatal("dist does not check the Linux package contents")
	}
	verifier := readRepo(t, "scripts/verify-linux-packages.sh")
	for _, command := range []string{"./tools/pkglist", `"$pkglist" "$package"`, "tar -tzf"} {
		if !strings.Contains(verifier, command) {
			t.Fatalf("verifier lacks %q", command)
		}
	}
	for _, binary := range []string{"bashy", "bash", "sh", "outpost"} {
		if !strings.Contains(verifier, "usr/lib/bashy/bin/"+binary) {
			t.Fatalf("verifier lacks usr/lib/bashy/bin/%s", binary)
		}
	}
	if !strings.Contains(verifier, "forbidden='usr/bin/bash usr/bin/sh bin/bash bin/sh'") {
		t.Fatal("verifier does not forbid owning the distribution shells")
	}
}

func TestPackagesNeverOwnTheDistributionShells(t *testing.T) {
	packager := readRepo(t, "tools/release/distpkg.go")
	for _, want := range []string{`"/usr/lib/bashy/bin/" + filepath.Base(p)`, `for _, name := range []string{"bashy", "outpost"}`, `{"type", "symlink"}`} {
		if !strings.Contains(packager, want) {
			t.Fatalf("packager lacks %s", want)
		}
	}
	for _, bad := range []string{`"/usr/bin/bash"`, `"/usr/bin/sh"`} {
		if strings.Contains(packager, bad) {
			t.Fatalf("packager owns %s", bad)
		}
	}
	// And behaviourally: no /usr/bin entry other than the two front ends.
	stage := t.TempDir()
	for _, name := range []string{"bashy", "bash", "sh", "outpost", "bash.real", "sh.real"} {
		write(t, filepath.Join(stage, name), "")
	}
	config, err := NfpmConfig(stage, "/src", "/outpost", "1.0.0-dev", "arm64")
	if err != nil {
		t.Fatal(err)
	}
	all, _ := contentDsts(t, config)
	for _, dst := range all {
		if strings.HasPrefix(dst, "/usr/bin/") && dst != "/usr/bin/bashy" && dst != "/usr/bin/outpost" {
			t.Fatalf("package owns %s", dst)
		}
	}
}
