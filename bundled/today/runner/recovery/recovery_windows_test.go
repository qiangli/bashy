//go:build windows

package recovery

import (
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"testing"
)

func setTestOwner(t *testing.T, paths ...string) {
	t.Helper()
	current, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		out, err := exec.Command("icacls.exe", path, "/setowner", current.Username).CombinedOutput()
		if err != nil {
			t.Fatalf("set owner: %v: %s", err, out)
		}
	}
}

func TestWindowsHandleOwner(t *testing.T) {
	own := t.TempDir()
	if err := os.WriteFile(filepath.Join(own, "mine"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	setTestOwner(t, own, filepath.Join(own, "mine"))
	root, err := OpenRoot(own, true)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	f, err := Open(root, "mine", false, true)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	system := filepath.Join(os.Getenv("SystemRoot"), "System32")
	otherRoot, ownerErr := OpenRoot(system, true)
	if otherRoot != nil {
		otherRoot.Close()
	}
	if !errors.Is(ownerErr, ErrOtherOwner) {
		t.Fatalf("system-owned directory: got %v, want another owner", ownerErr)
	}
	systemRoot, err := OpenRoot(system, false)
	if err != nil {
		t.Fatal(err)
	}
	defer systemRoot.Close()
	f, err = Open(systemRoot, "cmd.exe", false, true)
	if f != nil {
		f.Close()
	}
	if !errors.Is(err, ErrOtherOwner) {
		t.Fatalf("system-owned file: got %v, want another owner", err)
	}
}

func TestWindowsRejectsJunctionParent(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "inside"), 0700); err != nil {
		t.Fatal(err)
	}
	junction := filepath.Join(dir, "junction")
	cmd := exec.Command("cmd.exe", "/c", "mklink", "/J", junction, filepath.Join(dir, "inside"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create junction: %v: %s", err, out)
	}
	setTestOwner(t, dir)
	root, err := OpenRoot(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := CheckParents(root, filepath.Join("junction", "file")); err == nil {
		t.Fatal("accepted junction parent")
	}
	dest, err := OpenDestination(dir, filepath.Join("junction", "child"))
	if dest != nil {
		dest.Close()
	}
	if err == nil {
		t.Fatal("created destination through junction")
	}
}

func TestWindowsUnreadableFileIsNotOpened(t *testing.T) {
	rootDir := t.TempDir()
	path := filepath.Join(rootDir, "denied")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	setTestOwner(t, rootDir, path)
	current, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	deny := current.Username + ":(R)"
	out, err := exec.Command("icacls.exe", path, "/deny", deny).CombinedOutput()
	if err != nil {
		t.Fatalf("deny access: %v: %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("icacls.exe", path, "/remove:d", current.Username).Run() })
	root, err := OpenRoot(rootDir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	f, err := Open(root, "denied", false, true)
	if f != nil {
		f.Close()
	}
	if err == nil {
		t.Fatal("opened file without read permission")
	}
}

func TestWindowsRejectsJunctionAboveRoot(t *testing.T) {
	base := t.TempDir()
	actual := filepath.Join(base, "actual")
	if err := os.MkdirAll(filepath.Join(actual, "child"), 0700); err != nil {
		t.Fatal(err)
	}
	junction := filepath.Join(base, "junction")
	out, err := exec.Command("cmd.exe", "/c", "mklink", "/J", junction, actual).CombinedOutput()
	if err != nil {
		t.Fatalf("create junction: %v: %s", err, out)
	}
	root, err := OpenRoot(filepath.Join(junction, "child"), false)
	if root != nil {
		root.Close()
	}
	if err == nil {
		t.Fatal("opened root through junction parent")
	}
}
