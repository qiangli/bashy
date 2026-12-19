package main

// The networked preload writes a fresh per-candidate directory outside the
// checkouts. The sealed build and receipt independently re-hash its contents.
import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"
)

const closureRoot = "/work/dist-closure"
const vulnVersion = "v1.9.0"

type closureEntry struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Path    string `json:"path"`
}

type closureManifest struct {
	Created time.Time      `json:"created"`
	Inputs  []closureEntry `json:"inputs"`
}

func preloadDist() error {
	if os.Getenv("BASHY_OFFLINE") == "1" {
		return errors.New("cannot preload offline")
	}
	if err := os.Mkdir(closureRoot, 0755); err != nil {
		return err
	}
	env := currentEnviron().with("GOBIN", closureRoot, "GOWORK", "off", "GOTOOLCHAIN", "local", "CGO_ENABLED", "0",
		"YOKE_DIR", "/work/yoke", "SIGNED_RUNNER_CACHE", closureRoot+"/signed-runner", "SIGNED_RUNNER_CACHE_ONLY", "1")
	for _, k := range []string{"COSIGN_BIN", "ALLOW_UNPINNED_COSIGN", "RUNNER_BASE_URL"} {
		delete(env, k)
	}
	run := func(args ...string) error {
		c := command(args, "", env)
		c.Stdout = os.Stdout
		c.Stderr = os.Stderr
		if err := c.Run(); err != nil {
			return fmt.Errorf("%v: %w", args, err)
		}
		return nil
	}
	for _, tool := range []string{"github.com/goreleaser/nfpm/v2/cmd/nfpm@" + NfpmVersion, "golang.org/x/vuln/cmd/govulncheck@" + vulnVersion} {
		if err := run("go", "install", tool); err != nil {
			return err
		}
	}
	platforms, err := loadJSONObject("release/platforms.json")
	if err != nil {
		return err
	}
	for _, platform := range stringList(platforms, "platforms") {
		if err := run(bashyExe(), "scripts/fetch-signed-runner.sh", platform); err != nil {
			return err
		}
	}
	for _, resource := range []string{"vulndb.zip", "index/db.json"} {
		if err := run(bashyExe(), "fetch", "-f", "--timeout", "5m", "-o", closureRoot+"/"+filepath.Base(resource), "https://vuln.go.dev/"+resource); err != nil {
			return err
		}
	}
	return sealClosure(closureRoot, time.Now().UTC())
}

func dbTime(data []byte) (time.Time, error) {
	var db struct{ Modified time.Time }
	if err := json.Unmarshal(data, &db); err != nil {
		return time.Time{}, err
	}
	if db.Modified.IsZero() {
		return time.Time{}, errors.New("missing database modification time")
	}
	return db.Modified, nil
}

func closureInputs(root string) ([]closureEntry, error) {
	index, err := os.ReadFile(filepath.Join(root, "db.json"))
	if err != nil {
		return nil, err
	}
	modified, err := dbTime(index)
	if err != nil {
		return nil, err
	}
	date := modified.Format(time.RFC3339Nano)
	entries := []closureEntry{{"nfpm", NfpmVersion, "", "nfpm"}, {"govulncheck", vulnVersion, "", "govulncheck"}, {"vulndb", date, "", "vulndb.zip"}, {"vulndb-index", date, "", "db.json"}}
	runners, err := os.ReadDir(filepath.Join(root, "signed-runner"))
	if err != nil {
		return nil, err
	}
	verifier, assets := false, 0
	for _, file := range runners {
		name := file.Name()
		version, _, ok := strings.Cut(name, "-runner-")
		if strings.HasPrefix(name, "cosign-") {
			verifier = true
			// The verifier is selected and hash-verified by fetch-signed-runner.
			version = "sha256"
		} else if !ok || version == "" {
			return nil, fmt.Errorf("unknown runner input %s", name)
		} else {
			assets++
		}
		entries = append(entries, closureEntry{name, version, "", "signed-runner/" + name})
	}
	if !verifier || assets == 0 {
		return nil, errors.New("missing signed runner or verifier")
	}
	for i, e := range entries {
		path := filepath.Join(root, e.Path)
		info, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return nil, fmt.Errorf("invalid closure file: %s", e.Path)
		}
		sum, err := Digest(path)
		if err != nil {
			return nil, err
		}
		entries[i].SHA256 = sum
		if e.Version == "sha256" {
			entries[i].Version = "sha256:" + sum
		}
	}
	return entries, nil
}

func sealClosure(root string, now time.Time) error {
	entries, err := closureInputs(root)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(closureManifest{now, entries}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, "manifest.json"), data, 0644)
}

func verifyClosure(root string) (closureManifest, error) {
	var m closureManifest
	data, err := os.ReadFile(filepath.Join(root, "manifest.json"))
	if err != nil {
		return m, err
	}
	if err = json.Unmarshal(data, &m); err != nil {
		return m, err
	}
	entries, err := closureInputs(root)
	if err != nil {
		return m, err
	}
	if !reflect.DeepEqual(entries, m.Inputs) {
		return m, errors.New("dist closure digest or input mismatch")
	}
	return m, nil
}

// Materialize only regular files from the verified archive into a fresh
// directory. govulncheck reads its indexed file:// database there.
func extractDatabase(root, dest string) error {
	archive, err := zip.OpenReader(filepath.Join(root, "vulndb.zip"))
	if err != nil {
		return err
	}
	defer archive.Close()
	if err = os.Mkdir(dest, 0755); err != nil {
		return err
	}
	valid := regexp.MustCompile(`^(index/(db|modules|vulns)|ID/GO-[0-9]+-[0-9]+)\.json$`)
	for _, f := range archive.File {
		if !valid.MatchString(f.Name) || !f.Mode().IsRegular() {
			return fmt.Errorf("unexpected vulnerability database member %q", f.Name)
		}
		path := filepath.Join(dest, f.Name)
		if err = os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		if err = extractMember(f, path); err != nil {
			return err
		}
	}
	for _, name := range []string{"index/db.json", "index/modules.json", "index/vulns.json"} {
		if _, err = os.Stat(filepath.Join(dest, name)); err != nil {
			return err
		}
	}
	return nil
}

// The archive and its independent freshness observation must describe the
// same snapshot. If upstream changed mid-preload, request a new preload.
func prepareDatabase(root, dest string) error {
	if err := extractDatabase(root, dest); err != nil {
		return err
	}
	stamp := func(path string) (time.Time, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return time.Time{}, err
		}
		return dbTime(data)
	}
	upstream, err := stamp(filepath.Join(root, "db.json"))
	if err != nil {
		return err
	}
	local, err := stamp(filepath.Join(dest, "index/db.json"))
	if err != nil {
		return err
	}
	if !upstream.Equal(local) {
		return errors.New("vulnerability archive and upstream index disagree; refresh preload")
	}
	return nil
}

func extractMember(f *zip.File, path string) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, r)
	return errors.Join(err, out.Close())
}

func distClosure(args []string) error {
	if len(args) != 1 || os.Getenv("BASHY_BUILD_RUN") != "1" {
		return errors.New("use closure preload|verify|receipt in build image")
	}
	if args[0] == "preload" {
		return preloadDist()
	}
	if os.Getenv("BASHY_OFFLINE") != "1" || os.Getenv("GOPROXY") != "off" {
		return errors.New("dist closure verification requires a sealed image")
	}
	if _, err := verifyClosure(closureRoot); err != nil {
		return err
	}
	switch args[0] {
	case "verify":
		return nil
	case "receipt":
		return prepareDatabase(closureRoot, "/work/vulndb")
	default:
		return errors.New("expected preload, verify or receipt")
	}
}

func snapshotObservation(root string, now time.Time) *time.Time {
	m, err := verifyClosure(root)
	if err != nil || now.Before(m.Created) || now.Sub(m.Created) > 24*time.Hour {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(root, "db.json"))
	if err != nil {
		return nil
	}
	modified, err := dbTime(data)
	if err != nil {
		return nil
	}
	return &modified
}
