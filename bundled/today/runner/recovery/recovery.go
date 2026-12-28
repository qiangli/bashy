// Package recovery validates handles used for the Today data copy.
package recovery

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var ErrOtherOwner = errors.New("file belongs to another user")

// OpenRoot verifies the directory represented by the opened root, including
// its owner when requested. Root operations cannot escape that directory.
func OpenRoot(path string, owner bool) (*os.Root, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("not a regular directory: %s", path)
	}
	r, err := openDirectoryRoot(path)
	if err != nil {
		return nil, err
	}
	f, err := Open(r, ".", true, owner)
	if err != nil {
		r.Close()
		return nil, err
	}
	got, err := f.Stat()
	f.Close()
	if err != nil || !os.SameFile(before, got) {
		r.Close()
		return nil, fmt.Errorf("directory changed while opening: %s", path)
	}
	return r, nil
}

// Open checks the opened handle and confirms it is the entry inspected under
// the root. The returned handle is the one the caller reads.
func Open(root *os.Root, name string, directory, owner bool) (*os.File, error) {
	before, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if before.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("link is not accepted: %s", name)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	got, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	after, err := root.Lstat(name)
	if err != nil || after.Mode()&os.ModeSymlink != 0 || !os.SameFile(before, got) || !os.SameFile(after, got) {
		f.Close()
		return nil, fmt.Errorf("entry changed while opening: %s", name)
	}
	if directory && !got.IsDir() || !directory && !got.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("unexpected file type: %s", name)
	}
	if err := verifyHandle(f, owner); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// CheckParents refuses links in each existing target directory component.
func CheckParents(root *os.Root, rel string) error {
	if !filepath.IsLocal(rel) {
		return fmt.Errorf("invalid relative path: %s", rel)
	}
	parent := filepath.Dir(rel)
	if parent == "." {
		return nil
	}
	part := ""
	for _, name := range strings.Split(parent, string(filepath.Separator)) {
		part = filepath.Join(part, name)
		f, err := Open(root, part, true, false)
		if err != nil {
			return err
		}
		f.Close()
	}
	return nil
}

func OpenDestination(base, relative string) (*os.Root, error) {
	if !filepath.IsLocal(relative) {
		return nil, fmt.Errorf("invalid destination: %s", relative)
	}
	root, err := OpenRoot(base, false)
	if err != nil {
		return nil, err
	}
	for _, name := range strings.Split(relative, string(filepath.Separator)) {
		if _, err := root.Lstat(name); errors.Is(err, os.ErrNotExist) {
			if err := root.Mkdir(name, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				root.Close()
				return nil, err
			}
		} else if err != nil {
			root.Close()
			return nil, err
		}
		f, err := Open(root, name, true, false)
		if err != nil {
			root.Close()
			return nil, err
		}
		before, err := f.Stat()
		f.Close()
		if err != nil {
			root.Close()
			return nil, err
		}
		next, err := root.OpenRoot(name)
		if err != nil {
			root.Close()
			return nil, err
		}
		check, err := next.Open(".")
		if err != nil {
			next.Close()
			root.Close()
			return nil, err
		}
		after, err := check.Stat()
		check.Close()
		if err != nil || !os.SameFile(before, after) {
			next.Close()
			root.Close()
			return nil, fmt.Errorf("directory changed while opening: %s", name)
		}
		root.Close()
		root = next
	}
	return root, nil
}
