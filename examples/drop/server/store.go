package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// tempPrefix marks an upload still being written; it is never listed,
// served or accepted as a name.
const tempPrefix = ".drop-"

// fileInfo is one entry of the drop directory as the list API returns it.
type fileInfo struct {
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

// cleanName reduces an uploaded file name to a plain base name, or refuses
// it. A browser may send a full path ("C:\x\a.txt", "../a"); only the last
// element survives, so nothing is ever written outside the drop directory.
func cleanName(raw string) (string, error) {
	n := path.Base(strings.ReplaceAll(raw, `\`, "/"))
	n = strings.TrimSpace(n)
	if err := checkName(n); err != nil {
		return "", err
	}
	return n, nil
}

// checkName accepts only a name that is already a plain base name.
func checkName(n string) error {
	switch {
	case n == "" || n == "." || n == ".." || n == "/":
		return errors.New("empty or reserved file name")
	case strings.ContainsAny(n, "/\\\x00"):
		return errors.New("file name must not contain a path separator")
	case strings.HasPrefix(n, tempPrefix):
		return fmt.Errorf("names starting with %q are reserved", tempPrefix)
	case len(n) > 255:
		return errors.New("file name longer than 255 bytes")
	}
	return nil
}

// list returns the regular files of dir, newest first.
func list(dir string) ([]fileInfo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := []fileInfo{}
	for _, e := range entries {
		if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), tempPrefix) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, fileInfo{Name: e.Name(), Size: info.Size(), Modified: info.ModTime().UTC()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Modified.After(out[j].Modified) })
	return out, nil
}

// save streams r into dir under name. The bytes go to a temporary file
// first; only a complete upload is given its name, and an existing file is
// never replaced: a clash becomes "name (1).ext", "name (2).ext" and so on.
func save(dir, name string, r io.Reader) (string, error) {
	tmp, err := os.CreateTemp(dir, tempPrefix+"*.part")
	if err != nil {
		return "", err
	}
	_, err = io.Copy(tmp, r)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	defer os.Remove(tmp.Name())
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 0; i < 1000; i++ {
		cand := name
		if i > 0 {
			cand = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		dest := filepath.Join(dir, cand)
		// A hard link fails when dest exists, so two uploads of the same
		// name never race onto one file.
		err := os.Link(tmp.Name(), dest)
		if err == nil {
			return cand, nil
		}
		if errors.Is(err, os.ErrExist) {
			continue
		}
		// The file system has no hard links: claim the name exclusively,
		// then move the bytes over it.
		f, cerr := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(cerr, os.ErrExist) {
			continue
		}
		if cerr != nil {
			return "", cerr
		}
		f.Close()
		if err := os.Rename(tmp.Name(), dest); err != nil {
			os.Remove(dest)
			return "", err
		}
		return cand, nil
	}
	return "", fmt.Errorf("too many files named %q; rename the file and send it again", name)
}

// open returns a regular file of dir by its exact base name. Symlinks are
// refused so a link inside the directory cannot serve a file outside it.
func open(dir, name string) (*os.File, os.FileInfo, error) {
	if err := checkName(name); err != nil {
		return nil, nil, os.ErrNotExist
	}
	p := filepath.Join(dir, name)
	info, err := os.Lstat(p)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, os.ErrNotExist
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, nil, err
	}
	return f, info, nil
}
