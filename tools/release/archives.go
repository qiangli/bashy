package main

// verify-archives: check the product payload of every release archive in
// place, without extracting files onto the runner (the former Python heredoc
// in scripts/verify-release-asset-set.sh; same members, same messages).

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

type archiveMember struct {
	name     string
	typeflag byte
	link     string
	data     []byte
}

func readTarMembers(file string) ([]archiveMember, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	br := bufio.NewReader(f)
	var r io.Reader = br
	magic, _ := br.Peek(3)
	switch {
	case bytes.HasPrefix(magic, []byte{0x1f, 0x8b}):
		gz, err := gzip.NewReader(br)
		if err != nil {
			return nil, err
		}
		r = gz
	case bytes.HasPrefix(magic, []byte("BZh")):
		r = bzip2.NewReader(br)
	}
	tr := tar.NewReader(r)
	var out []archiveMember
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		m := archiveMember{name: hdr.Name, typeflag: hdr.Typeflag, link: hdr.Linkname}
		if hdr.Typeflag == tar.TypeDir {
			m.name = strings.TrimRight(m.name, "/")
		}
		if hdr.Typeflag == tar.TypeReg {
			if m.data, err = io.ReadAll(tr); err != nil {
				return nil, err
			}
		}
		out = append(out, m)
	}
}

// tarData is {name: extractfile(m).read()} over regular files and symlinks;
// a symlink reads its target member, as tarfile does.
func tarData(members []archiveMember) (map[string][]byte, error) {
	byName := map[string]archiveMember{}
	for _, m := range members {
		byName[path.Clean(m.name)] = m
	}
	var read func(m archiveMember, depth int) ([]byte, error)
	read = func(m archiveMember, depth int) ([]byte, error) {
		if m.typeflag != tar.TypeSymlink {
			return m.data, nil
		}
		if depth > 40 {
			return nil, fmt.Errorf("linkname %s not found", pyRepr(m.link))
		}
		target, ok := byName[path.Clean(path.Join(path.Dir(m.name), m.link))]
		if !ok {
			return nil, fmt.Errorf("linkname %s not found", pyRepr(m.link))
		}
		return read(target, depth+1)
	}
	data := map[string][]byte{}
	for _, m := range members {
		if m.typeflag == tar.TypeReg || m.typeflag == tar.TypeSymlink {
			b, err := read(m, 0)
			if err != nil {
				return nil, err
			}
			data[strings.TrimPrefix(m.name, "./")] = b
		}
	}
	return data, nil
}

// Stream just the executable the native Windows archive smoke invokes.
func windowsQABinary(archive string, out io.Writer) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	var exe *zip.File
	for _, f := range z.File {
		if strings.TrimPrefix(f.Name, "./") != "bashy.exe" {
			continue
		}
		if exe != nil || !f.Mode().IsRegular() {
			return fmt.Errorf("%s: invalid or duplicate bashy.exe", archive)
		}
		exe = f
	}
	if exe == nil {
		return fmt.Errorf("%s: missing bashy.exe", archive)
	}
	r, err := exe.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	_, err = io.Copy(out, r)
	return err
}

func readZipMembers(file string) ([]string, map[string][]byte, error) {
	zr, err := zip.OpenReader(file)
	if err != nil {
		return nil, nil, err
	}
	defer zr.Close()
	var names []string
	data := map[string][]byte{}
	for _, f := range zr.File {
		names = append(names, f.Name)
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, nil, err
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, nil, err
		}
		data[strings.TrimPrefix(f.Name, "./")] = b
	}
	return names, data, nil
}

var nativeMagic = [][]byte{{0x7f, 'E', 'L', 'F'}, {0xcf, 0xfa, 0xed, 0xfe}, {0xfe, 0xed, 0xfa, 0xcf}}

// VerifyArchives checks every bashy/bash archive under root.
func VerifyArchives(root string) error {
	for _, osName := range []string{"linux", "darwin", "windows"} {
		for _, arch := range []string{"amd64", "arm64"} {
			if osName == "darwin" && arch == "amd64" {
				continue
			}
			suffix, extension := "", "tar.gz"
			if osName == "windows" {
				suffix, extension = ".exe", "zip"
			}
			families := []struct {
				name    string
				members []string
			}{{"bashy", []string{"bashy", "outpost", "bash", "sh"}}, {"bash", []string{"bash", "sh"}}}
			for _, family := range families {
				file := filepath.Join(root, fmt.Sprintf("%s-%s-%s.%s", family.name, osName, arch, extension))
				var names []string
				var data map[string][]byte
				if osName == "windows" {
					var err error
					if names, data, err = readZipMembers(file); err != nil {
						return err
					}
				} else {
					members, err := readTarMembers(file)
					if err != nil {
						return err
					}
					for _, m := range members {
						names = append(names, m.name)
					}
					if data, err = tarData(members); err != nil {
						return err
					}
				}
				count := func(want string) int {
					n := 0
					for _, name := range names {
						if strings.TrimPrefix(name, "./") == want {
							n++
						}
					}
					return n
				}
				for _, name := range family.members {
					if count(name+suffix) != 1 {
						return fmt.Errorf("%s %s/%s: missing or duplicate product member %s", family.name, osName, arch, name+suffix)
					}
				}
				// The canonical native C launcher loads a sibling .real payload.
				// Cross-target canonical builds remain plain Go executables; do
				// not invent a uniform native-pair layout for those artifacts.
				for _, name := range []string{"bash", "sh"} {
					body, ok := data[name+suffix]
					if !ok {
						return keyError{name + suffix}
					}
					native := false
					for _, magic := range nativeMagic {
						if bytes.HasPrefix(body, magic) {
							native = true
						}
					}
					if native && !bytes.Contains(body, []byte("\xff Go buildinf:")) && count(name+".real") != 1 {
						return fmt.Errorf("%s %s/%s: native launcher is missing %s.real", family.name, osName, arch, name)
					}
				}
			}
		}
	}
	return nil
}

func mainVerifyArchives(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: release verify-archives DISTDIR")
		return 2
	}
	if err := VerifyArchives(args[0]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// ---- small release-script snippets ----

// NotaryStatus requires an Accepted notarytool result
// (scripts/sign-darwin-release.sh).
func NotaryStatus(file string) error {
	obj, err := loadJSONObject(file)
	if err != nil {
		return err
	}
	status, err := obj.Need("status")
	if err != nil {
		return err
	}
	if !pyEqual(status, "Accepted") {
		return fmt.Errorf("notarization status: %s", pyStr(status))
	}
	return nil
}

func mainNotaryStatus(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: release notary-status NOTARY_RESULT.json")
		return 2
	}
	if err := NotaryStatus(args[0]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// HostManifest is the engine-enabled host asset manifest
// (scripts/build-host-release.sh), json.dumps(sort_keys=True, indent=2) + "\n".
func HostManifest(source, arch, digest string) string {
	return MustDumps(Object{
		{"schema", "bashy-host-asset-v1"}, {"source_sha", source},
		{"profile", "BASHY_ENGINES=1"}, {"cgo_enabled", true},
		{"goos", "linux"}, {"goarch", arch},
		{"go_tags", []any{"bashy_engines", "embed_runner", "bashy_host"}},
		{"asset", "bashy-host-linux-" + arch}, {"sha256", digest},
	}, DumpOptions{Indent: 2, SortKeys: true}) + "\n"
}

func mainHostManifest(args []string) int {
	if len(args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: release host-manifest PATH SOURCE_SHA ARCH SHA256")
		return 2
	}
	if err := os.WriteFile(args[0], []byte(HostManifest(args[1], args[2], args[3])), 0o666); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// DraftCheck verifies `gh release view --json
// databaseId,isDraft,isPrerelease,targetCommitish,body` names the exact
// reviewed draft pre-release, writes its body to notes and returns its id.
func DraftCheck(draftFile, commit, notes string) (string, error) {
	draft, err := loadJSONObject(draftFile)
	if err != nil {
		return "", err
	}
	isDraft, err := draft.Need("isDraft")
	if err != nil {
		return "", err
	}
	if !truthy(isDraft) {
		return "", errors.New("draft is not the exact reviewed candidate")
	}
	pre, err := draft.Need("isPrerelease")
	if err != nil {
		return "", err
	}
	if !truthy(pre) {
		return "", errors.New("draft is not the exact reviewed candidate")
	}
	target, err := draft.Need("targetCommitish")
	if err != nil {
		return "", err
	}
	if !pyEqual(target, commit) {
		return "", errors.New("draft is not the exact reviewed candidate")
	}
	body, err := needString(draft, "body")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(notes, []byte(body), 0o666); err != nil {
		return "", err
	}
	id, err := draft.Need("databaseId")
	if err != nil {
		return "", err
	}
	return pyStr(id), nil
}

func mainDraftCheck(args []string) int {
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: release draft-check DRAFT.json COMMIT")
		return 2
	}
	id, err := DraftCheck(args[0], args[1], "candidate-notes.md")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	out, ok := os.LookupEnv("GITHUB_OUTPUT")
	if !ok {
		fmt.Fprintln(os.Stderr, keyError{"GITHUB_OUTPUT"})
		return 1
	}
	f, err := os.OpenFile(out, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if _, err := f.WriteString("id=" + id + "\n"); err != nil {
		f.Close()
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := f.Close(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
