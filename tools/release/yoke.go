package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	gogit "github.com/go-git/go-git/v5"
)

// The first pack has no executable. Sign the source revision and every
// platform's payload digest together. Never infer the verifying key from
// the candidate or accept the candidate's own hashes as published pins.
func yokeRelease(args []string) error {
	build := args[0] == "yoke-pack"
	if build && len(args) != 5 || !build && len(args) != 4 {
		return errors.New("usage from bashy root: release yoke-pack YOKE OUT PUBLIC SEED | release yoke-check YOKE OUT PUBLIC")
	}
	repo, err := gogit.PlainOpenWithOptions(args[1], &gogit.PlainOpenOptions{EnableDotGitCommonDir: true})
	if err != nil {
		return err
	}
	head, err := repo.Head()
	if err != nil {
		return err
	}
	commit, err := repo.CommitObject(head.Hash())
	if err != nil {
		return err
	}
	read := func(name string) (string, error) {
		f, err := commit.File("pkg/fleet/" + name)
		if err != nil {
			return "", err
		}
		return f.Contents()
	}
	manifest, err := read("empty-pack.json")
	if err != nil {
		return err
	}
	if strings.TrimSpace(manifest) != `{"version":"v0.1.0","interface":1,"commands":[]}` {
		return errors.New("expected the v0.1.0 empty pack")
	}
	source, err := read("yoke_pack.go")
	if err != nil {
		return err
	}
	// Keep the module coordinate with the updater, including on older tags.
	match := regexp.MustCompile(`(?m)^\s*PackHashes\s*=\s*"([a-zA-Z0-9./_-]+)"`).FindStringSubmatch(source)
	if match == nil {
		return errors.New("missing PackHashes")
	}
	module := match[1]
	matrix, err := loadJSONObject("release/platforms.json")
	if err != nil {
		return err
	}
	targets := stringList(matrix, "platforms")
	if len(targets) != 5 {
		return errors.New("expected five pack targets")
	}
	pub, err := os.ReadFile(args[3])
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("expected a raw Ed25519 public key")
	}
	out := args[2]
	hashes := filepath.Join(out, "hashes")
	var key ed25519.PrivateKey
	if build {
		seed, err := os.ReadFile(args[4])
		if err != nil || len(seed) != ed25519.SeedSize {
			return errors.New("expected a raw Ed25519 seed")
		}
		key = ed25519.NewKeyFromSeed(seed)
		if !key.Public().(ed25519.PublicKey).Equal(ed25519.PublicKey(pub)) {
			return errors.New("wrong signing key")
		}
		if err = os.Mkdir(out, 0755); err != nil {
			return err
		}
		if err = os.Mkdir(hashes, 0755); err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(hashes, "go.mod"), []byte("module "+module+"\n"), 0644); err != nil {
			return err
		}
	} else {
		hashes, err = checkedYokeHashes(module)
		if err != nil {
			return err
		}
	}
	var sums strings.Builder
	fmt.Fprintln(&sums, "# yoke", commit.Hash)
	var digest string
	for _, target := range targets {
		platform := strings.ReplaceAll(target, "/", "-")
		dir := filepath.Join(out, "packs", platform)
		file := filepath.Join(dir, "manifest.json")
		hash := filepath.Join(hashes, platform, "manifest.json.sha256")
		if build {
			if err = os.MkdirAll(dir, 0755); err != nil {
				return err
			}
			if err = os.WriteFile(file, []byte(manifest), 0644); err != nil {
				return err
			}
			if err = os.Mkdir(filepath.Dir(hash), 0755); err != nil {
				return err
			}
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if len(data) > 1024 || string(data) != manifest {
			return fmt.Errorf("%s: oversized or changed empty pack", platform)
		}
		digest, err = Digest(file)
		if err != nil {
			return err
		}
		if build {
			if err = os.WriteFile(hash, []byte(digest+"\n"), 0644); err != nil {
				return err
			}
		}
		want, err := os.ReadFile(hash)
		if err != nil || strings.TrimSpace(string(want)) != digest {
			return fmt.Errorf("%s: missing or mismatched checksum", platform)
		}
		fmt.Fprintf(&sums, "%s  packs/%s/manifest.json\n", digest, platform)
	}
	path := filepath.Join(out, "SHA256SUMS")
	body := []byte(sums.String())
	if build {
		if err = os.WriteFile(path, body, 0644); err != nil {
			return err
		}
		if err = os.WriteFile(path+".sig", ed25519.Sign(key, body), 0644); err != nil {
			return err
		}
	}
	signed, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	sig, err := os.ReadFile(path + ".sig")
	if err != nil || !bytes.Equal(body, signed) || !ed25519.Verify(pub, signed, sig) {
		return errors.New("invalid yoke release signature or sums")
	}
	if !build {
		fmt.Println(digest)
	}
	return nil
}

func checkedYokeHashes(module string) (string, error) {
	dir, err := os.MkdirTemp("", "yoke-check-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	cmd := exec.Command("go", "mod", "download", "-json", module+"@v0.1.0")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("download checked hashes: %w: %s", err, out)
	}
	var info struct{ Path, Version, Sum, Dir string }
	if json.Unmarshal(out, &info) != nil || info.Path != module || info.Version != "v0.1.0" || info.Sum == "" || info.Dir == "" {
		return "", errors.New("unverified yoke checksums")
	}
	return info.Dir, nil
}
