package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// prepareRunner installs only a verified copy. Never remove another runner's files.
func prepareRunner(root, source, digest string, install bool) error {
	dir := filepath.Join(root, "runner")
	dest := filepath.Join(dir, "bashy")
	if len(digest) != 64 {
		return fmt.Errorf("require the trusted bashy SHA-256")
	}
	if install {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	d, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !d.IsDir() {
		return fmt.Errorf("invalid runner directory")
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.Name() != "bashy" || !f.Type().IsRegular() {
			return fmt.Errorf("unexpected runner entry %q", f.Name())
		}
	}
	if !install {
		source = dest
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	hash := sha256.New()
	var out io.Writer = hash
	var tmp *os.File
	if install {
		tmp, err = os.CreateTemp(root, ".verified-*")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		defer tmp.Close()
		out = io.MultiWriter(hash, tmp)
	}
	if _, err = io.Copy(out, in); err != nil {
		return err
	}
	if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), digest) {
		return fmt.Errorf("runner digest mismatch")
	}
	if !install {
		st, err := in.Stat()
		if err != nil {
			return err
		}
		if st.Mode()&0111 == 0 {
			return fmt.Errorf("runner is not executable")
		}
		return nil
	}
	if err = tmp.Chmod(0755); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dest)
}

func checkHealth(p *Poller, w io.Writer) error {
	entries, err := p.Ledger()
	if err != nil {
		return err
	}
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Verdict == Running {
			continue
		}
		if e.Finished == nil {
			return fmt.Errorf("missing ledger completion time for %s", e.SHA)
		}
		age := p.Now().Sub(*e.Finished)
		fmt.Fprintf(w, "merge-gate %s %s step=%s log=%s finished=%s\n", e.SHA, e.Verdict, e.FailingStep, e.Log, e.Finished.UTC().Format(time.RFC3339))
		if age < 0 || age > 24*time.Hour {
			return fmt.Errorf("ledger completion outside last 24 hours")
		}
		if e.Verdict != Pass {
			return fmt.Errorf("latest completed gate is %s", e.Verdict)
		}
		return nil
	}
	return fmt.Errorf("no completed gate in ledger")
}
