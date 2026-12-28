package recovery

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenChecksEntryAndParents(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "inside"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "inside", "file"), []byte("safe"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("inside", filepath.Join(dir, "alias")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	root, err := OpenRoot(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	f, err := Open(root, filepath.Join("inside", "file"), false, false)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := Open(root, "alias", true, false); err == nil {
		t.Error("opened a link as a directory")
	}
	if err := CheckParents(root, filepath.Join("alias", "file")); err == nil {
		t.Error("accepted a linked parent")
	}
}

func TestOpenDestinationRejectsLinkedParents(t *testing.T) {
	base := t.TempDir()
	if err := os.Mkdir(filepath.Join(base, "actual"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("actual", filepath.Join(base, "alias")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	root, err := OpenDestination(base, filepath.Join("alias", "today"))
	if root != nil {
		root.Close()
	}
	if err == nil {
		t.Fatal("accepted linked target parent")
	}
}

func TestOpenedFileRemainsBoundToOriginal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "item")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	f, err := Open(root, "item", false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := os.Rename(path, filepath.Join(dir, "moved")); err != nil {
		t.Skipf("open file cannot be renamed: %v", err)
	}
	if err := os.WriteFile(path, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(f)
	if err != nil || string(data) != "original" {
		t.Fatalf("opened data = %q, %v", data, err)
	}
}
