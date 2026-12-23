// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func saveProfile(dir, name string, tools []string, create bool) error {
	if err := validateProfile(name, tools); err != nil {
		return err
	}

	data, err := json.Marshal(tools)
	if err != nil {
		return err
	}

	path := filepath.Join(dir, name+".json")

	if create {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	} else {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("profile path is not a regular file")
		}

	}
	tmp, err := os.CreateTemp(dir, ".profile-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() {
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if create {
		return os.Link(tmpPath, path)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	tmpPath = ""
	return nil
}

func manageProfile(args []string, out io.Writer) error {
	dir, err := profilesDir()
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	if len(args) == 1 && args[0] == "list" {
		entries, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		names := []string{}
		for _, entry := range entries {
			name, ok := strings.CutSuffix(entry.Name(), ".json")
			if ok && profileName.MatchString(name) && entry.Type().IsRegular() {
				names = append(names, name)
			}
		}
		return enc.Encode(names)
	}
	if len(args) >= 2 && profileName.MatchString(args[1]) {
		name := args[1]
		switch args[0] {
		case "add", "set":
			return saveProfile(dir, name, args[2:], args[0] == "add")
		case "check-child":
			if len(args) == 3 {
				parent, err := loadNamedProfile(name)
				if err != nil {
					return err
				}
				child, err := loadNamedProfile(args[2])
				if err != nil {
					return err
				}
				allowed, err := narrowProfile(parent, child)
				if err != nil {
					return err
				}
				return enc.Encode(allowed)
			}
		case "show":
			if len(args) == 2 {
				tools, err := loadNamedProfile(name)
				if err != nil {
					return err
				}
				return enc.Encode(tools)
			}
		case "rm":
			if len(args) == 2 {
				path := filepath.Join(dir, name+".json")
				info, err := os.Lstat(path)
				if err != nil {
					return err
				}
				if !info.Mode().IsRegular() {
					return errors.New("invalid profile file")
				}
				return os.Remove(path)
			}
		}
	}
	return errors.New("usage: bashy mcp profile list | show NAME | add NAME [COMMAND...] | set NAME [COMMAND...] | rm NAME | check-child PARENT CHILD")
}
