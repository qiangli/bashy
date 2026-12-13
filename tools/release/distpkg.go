package main

// Package completed, verified product bytes; never build or publish them.
// (Port of the former scripts/dist_package.py; asset names, manifests,
// sidecars and checksums.txt are byte-for-byte what it wrote.)

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// PackageWorkers bounds the packaging pool (recorded as package_workers).
const PackageWorkers = 4

// Roles are the independent products every platform stage carries.
var Roles = []string{"bashy", "outpost", "bash", "sh"}

// MainPackages is the Go main package each role must be built from.
var MainPackages = map[string]string{
	"bashy":   "github.com/qiangli/bashy/cmd/bashy",
	"outpost": "github.com/qiangli/outpost/cmd/outpost",
	"bash":    "github.com/qiangli/bash/cmd/bash",
	"sh":      "github.com/qiangli/bash/cmd/sh",
}

// LinuxPackageFormats are the nFPM packagers run for every Linux arch.
var LinuxPackageFormats = []string{"deb", "rpm", "apk"}

// ExpectedAssetsBeforeChecksums is the sealed asset count without checksums.txt.
const ExpectedAssetsBeforeChecksums = 33

// OtelNotice is otel-blob-NOTICE.txt.
const OtelNotice = "bashy otel blob — the embedded observability stack orchestrator\n" +
	"(yoke/external/otel), built from source in this project.\n\n" +
	"It is fetched at runtime and exec'd as a separate process; it is not linked\n" +
	"into bashy. The storage/query components it supervises are NOT in this blob —\n" +
	"VictoriaLogs, VictoriaMetrics and VictoriaTraces (all Apache-2.0) are fetched\n" +
	"from their upstream releases on first use and run as subprocesses.\n"

// Digest is the hex SHA-256 of a file.
func Digest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Inspector returns `go version -m` text for an executable.
type Inspector func(path string) (string, error)

// BuildInfo runs `go version -m PATH`.
func BuildInfo(path string) (string, error) {
	return checkOutput(exec.Command("go", "version", "-m", path))
}

func isRegular(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}

func isSymlink(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// buildFields returns the two-field lines of `go version -m` output whose
// first field is kind (Python: line.split() of length 2).
func buildFields(info, kind string) []string {
	var out []string
	for _, line := range strings.Split(info, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == kind {
			out = append(out, f[1])
		}
	}
	return out
}

// buildSettings reads the `build KEY=VALUE` lines of `go version -m`. A line
// is tab-separated when it has a tab (a value may then hold spaces, as
// -ldflags does), otherwise split once on whitespace; a quoted value loses
// its quotes.
func buildSettings(info string) map[string]string {
	settings := map[string]string{}
	for _, line := range splitLines(info) {
		var raw []string
		if strings.Contains(line, "\t") {
			raw = strings.Split(line, "\t")
		} else if head, rest, ok := cutSpace(strings.TrimSpace(line)); ok {
			raw = []string{head, rest}
		} else {
			raw = []string{line}
		}
		var fields []string
		for _, f := range raw {
			if f = strings.TrimSpace(f); f != "" {
				fields = append(fields, f)
			}
		}
		if len(fields) != 2 || fields[0] != "build" {
			continue
		}
		if key, value, ok := strings.Cut(fields[1], "="); ok {
			settings[key] = strings.Trim(value, `"`)
		}
	}
	return settings
}

// cutSpace is str.split(None, 1) on an already-trimmed line.
func cutSpace(line string) (head, rest string, ok bool) {
	i := strings.IndexFunc(line, unicode.IsSpace)
	if i < 0 {
		return line, "", false
	}
	return line[:i], strings.TrimLeftFunc(line[i:], unicode.IsSpace), true
}

// Members checks the role products in one platform stage and returns the
// sorted archive member names.
func Members(stage, goos string, inspect Inspector, expected map[string]string, arch string) ([]string, error) {
	suffix := ""
	if goos == "windows" {
		suffix = ".exe"
	}
	var result []string
	for _, role := range Roles {
		name := role + suffix
		file := filepath.Join(stage, name)
		if !isRegular(file) || isSymlink(file) {
			return nil, fmt.Errorf("missing regular product: %s", name)
		}
		payload := filepath.Join(stage, name+".real")
		executable := file
		if exists(payload) {
			if goos == "windows" || (role != "bash" && role != "sh") || isSymlink(payload) {
				return nil, fmt.Errorf("unexpected payload: %s", filepath.Base(payload))
			}
			executable = payload
			result = append(result, filepath.Base(payload))
		}
		info, err := inspect(executable)
		if err != nil {
			return nil, err
		}
		found := false
		for _, p := range buildFields(info, "path") {
			if p == MainPackages[role] {
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("wrong independent product role: %s", name)
		}
		if expected != nil {
			settings := buildSettings(info)
			if settings["GOOS"] != goos || settings["GOARCH"] != arch {
				return nil, fmt.Errorf("product source/platform differs: %s", name)
			}
			// Go's VCS stamp is required: bashy src fetch, adapter builds and
			// every other reader of the release commit take it from
			// vcs.revision. rc.52-dev shipped without it (no .git in the
			// build copies) and first-use adapter builds failed on Linux.
			revision, stamped := settings["vcs.revision"]
			if !stamped || revision != expected[role] || settings["vcs.modified"] != "false" {
				return nil, fmt.Errorf("product source/platform differs: %s", name)
			}
		}
		result = append(result, name)
	}
	sort.Strings(result)
	return result, nil
}

// Archiver writes an archive of name -> source file.
type Archiver func(destination string, files map[string]string) error

// recordWriter counts bytes so a tar stream can be padded to Python
// tarfile's 10240-byte record.
type recordWriter struct {
	w io.Writer
	n int64
}

func (r *recordWriter) Write(p []byte) (int, error) {
	n, err := r.w.Write(p)
	r.n += int64(n)
	return n, err
}

// Archive writes a .zip or .tar.gz holding files in name order.
func Archive(destination string, files map[string]string) error {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	out, err := os.Create(destination)
	if err != nil {
		return err
	}
	if strings.HasSuffix(destination, ".zip") {
		err = writeZip(out, names, files)
	} else {
		err = writeTarGz(out, destination, names, files)
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

func writeZip(out io.Writer, names []string, files map[string]string) error {
	zw := zip.NewWriter(out)
	for _, name := range names {
		src := files[name]
		fi, err := os.Stat(src)
		if err != nil {
			return err
		}
		hdr, err := zip.FileInfoHeader(fi)
		if err != nil {
			return err
		}
		hdr.Name = name
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		if err := copyInto(w, src); err != nil {
			return err
		}
	}
	return zw.Close()
}

// gzipName is the FNAME Python's GzipFile records: the basename minus .gz.
func gzipName(path string) string {
	return strings.TrimSuffix(filepath.Base(path), ".gz")
}

func writeTarGz(out io.Writer, destination string, names []string, files map[string]string) error {
	gz, err := gzip.NewWriterLevel(out, 6)
	if err != nil {
		return err
	}
	gz.Name = gzipName(destination)
	gz.ModTime = time.Now()
	rec := &recordWriter{w: gz}
	tw := tar.NewWriter(rec)
	for _, name := range names {
		src := files[name]
		fi, err := os.Lstat(src)
		if err != nil {
			return err
		}
		link := ""
		if fi.Mode()&os.ModeSymlink != 0 {
			if link, err = os.Readlink(src); err != nil {
				return err
			}
		}
		hdr, err := tar.FileInfoHeader(fi, link)
		if err != nil {
			return err
		}
		hdr.Name = name
		hdr.Format = tar.FormatPAX
		hdr.AccessTime, hdr.ChangeTime = time.Time{}, time.Time{}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeReg {
			if err := copyInto(tw, src); err != nil {
				return err
			}
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if pad := rec.n % 10240; pad != 0 {
		if _, err := gz.Write(make([]byte, 10240-pad)); err != nil {
			return err
		}
	}
	return gz.Close()
}

func copyInto(w io.Writer, src string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

// CopyFile2 is shutil.copy2: bytes, permission bits and times.
func CopyFile2(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return copyStat(dst, fi)
}

func copyStat(dst string, fi os.FileInfo) error {
	if err := os.Chmod(dst, fi.Mode()&(os.ModePerm|os.ModeSetuid|os.ModeSetgid|os.ModeSticky)); err != nil {
		return err
	}
	return os.Chtimes(dst, accessTime(fi), fi.ModTime())
}

// NfpmConfig is the nFPM configuration for one Linux stage.
func NfpmConfig(stage, root, outpostRoot, version, arch string) (Object, error) {
	entries, err := os.ReadDir(stage)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		n := e.Name()
		if contains(Roles, n) || n == "bash.real" || n == "sh.real" {
			files = append(files, filepath.Join(stage, n))
		}
	}
	sort.Strings(files)
	contents := []any{}
	for _, p := range files {
		contents = append(contents, Object{{"src", p}, {"dst", "/usr/lib/bashy/bin/" + filepath.Base(p)}})
	}
	for _, name := range []string{"bashy", "outpost"} {
		contents = append(contents, Object{{"src", "/usr/lib/bashy/bin/" + name}, {"dst", "/usr/bin/" + name}, {"type", "symlink"}})
	}
	for _, lic := range [][2]string{{"LICENSE", filepath.Join(root, "LICENSE")}, {"LICENSE.outpost", filepath.Join(outpostRoot, "LICENSE")}} {
		contents = append(contents, Object{{"src", lic[1]}, {"dst", "/usr/share/licenses/bashy/" + lic[0]}})
	}
	return Object{
		{"name", "bashy"}, {"arch", arch}, {"platform", "linux"}, {"version", version},
		{"vendor", "dhnt"}, {"homepage", "https://github.com/qiangli/bashy"}, {"maintainer", "Qiang Li"},
		{"description", "Bashy userland, independent shell entry points, and outpost host agent"},
		{"license", "BSD-3-Clause AND MIT"}, {"contents", contents},
		{"scripts", Object{{"postinstall", filepath.Join(root, "scripts/linux-package-postinstall.sh")}}},
		{"overrides", Object{{"apk", Object{{"depends", []any{"gcompat"}}}}}},
	}, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// PackageOptions carries the injectable seams of Package.
type PackageOptions struct {
	Inspect  Inspector                                 // default BuildInfo
	Run      func(name string, command []string) error // default: run the command, inheriting stdio
	Expected map[string]string                         // role -> source commit; nil skips the check
	Archive  Archiver                                  // default Archive
}

// Package seals the products under staging into dist/assets and returns the
// per-target layouts and the asset list.
func Package(root, outpostRoot, staging, dist, tag string, platforms, otelPlatforms []string, nfpm string, opt PackageOptions) (Object, []any, error) {
	if opt.Inspect == nil {
		opt.Inspect = BuildInfo
	}
	if opt.Archive == nil {
		opt.Archive = Archive
	}
	assets := filepath.Join(dist, "assets")
	if _, err := os.Lstat(assets); err == nil {
		return nil, nil, errors.New("refusing to replace an existing asset set")
	}
	if err := os.MkdirAll(assets, 0o777); err != nil {
		return nil, nil, err
	}
	metadata := filepath.Join(dist, "metadata")
	if err := os.Mkdir(metadata, 0o777); err != nil && !os.IsExist(err) {
		return nil, nil, err
	}
	base := strings.TrimSuffix(tag, "-dev")
	version := strings.TrimPrefix(base, "v")

	packageTarget := func(target string) ([]string, error) {
		goos, arch, _ := strings.Cut(target, "/")
		stage := filepath.Join(staging, goos, arch)
		names, err := Members(stage, goos, opt.Inspect, opt.Expected, arch)
		if err != nil {
			return nil, err
		}
		extension := "tar.gz"
		if goos == "windows" {
			extension = "zip"
		}
		full := map[string]string{
			"README.md": filepath.Join(root, "README.md"), "LICENSE": filepath.Join(root, "LICENSE"),
			"LICENSE.outpost": filepath.Join(outpostRoot, "LICENSE"),
		}
		shell := map[string]string{"README.md": full["README.md"], "LICENSE": full["LICENSE"]}
		for _, name := range names {
			full[name] = filepath.Join(stage, name)
			if contains([]string{"bash", "sh", "bash.real", "sh.real", "bash.exe", "sh.exe"}, name) {
				shell[name] = filepath.Join(stage, name)
			}
		}
		if err := opt.Archive(filepath.Join(assets, fmt.Sprintf("bashy-%s-%s.%s", goos, arch, extension)), full); err != nil {
			return nil, err
		}
		if err := opt.Archive(filepath.Join(assets, fmt.Sprintf("bash-%s-%s.%s", goos, arch, extension)), shell); err != nil {
			return nil, err
		}
		suffix := ""
		if goos == "windows" {
			suffix = ".exe"
		}
		raw := filepath.Join(assets, fmt.Sprintf("outpost-%s-%s-%s%s", base, goos, arch, suffix))
		if err := CopyFile2(filepath.Join(stage, "outpost"+suffix), raw); err != nil {
			return nil, err
		}
		sum, err := Digest(raw)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(raw+".sha256", []byte(sum+"  "+filepath.Base(raw)+"\n"), 0o666); err != nil {
			return nil, err
		}
		if goos == "linux" {
			if err := CopyFile2(filepath.Join(stage, "bashy-scratch"), filepath.Join(assets, "bashy-scratch-linux-"+arch)); err != nil {
				return nil, err
			}
			cfg, err := NfpmConfig(stage, root, outpostRoot, version+"-dev", arch)
			if err != nil {
				return nil, err
			}
			config := filepath.Join(metadata, "nfpm-linux-"+arch+".json")
			if err := os.WriteFile(config, []byte(Indent2(cfg)), 0o666); err != nil {
				return nil, err
			}
			for _, format := range LinuxPackageFormats {
				destination := filepath.Join(assets, fmt.Sprintf("bashy_%s-dev_linux_%s.%s", version, arch, format))
				command := []string{nfpm, "package", "--config", config, "--packager", format, "--target", destination}
				if opt.Run != nil {
					err = opt.Run("package-"+arch+"-"+format, command)
				} else {
					cmd := exec.Command(command[0], command[1:]...)
					cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
					err = cmd.Run()
				}
				if err != nil {
					return nil, err
				}
			}
		}
		if contains(otelPlatforms, target) {
			if err := gzipFile(filepath.Join(stage, "otel"+suffix), filepath.Join(assets, fmt.Sprintf("otel-%s-%s.gz", goos, arch))); err != nil {
				return nil, err
			}
		}
		return names, nil
	}

	// Each target owns distinct archive/config/package paths. Product files and
	// signing are complete before this pool starts; readers/checksums follow it.
	results := make([][]string, len(platforms))
	errs := make([]error, len(platforms))
	var wg sync.WaitGroup
	jobs := make(chan int)
	for w := 0; w < PackageWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				results[i], errs[i] = packageTarget(platforms[i])
			}
		}()
	}
	for i := range platforms {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	layouts := Object{}
	for i, target := range platforms {
		if errs[i] != nil {
			return nil, nil, errs[i]
		}
		layouts = layouts.With(target, results[i])
	}
	if err := os.WriteFile(filepath.Join(assets, "otel-blob-NOTICE.txt"), []byte(OtelNotice), 0o666); err != nil {
		return nil, nil, err
	}
	files, err := sortedEntries(assets)
	if err != nil {
		return nil, nil, err
	}
	if len(files) != ExpectedAssetsBeforeChecksums {
		return nil, nil, fmt.Errorf("expected %d assets before checksums, found %d", ExpectedAssetsBeforeChecksums, len(files))
	}
	var sums strings.Builder
	for _, name := range files {
		d, err := Digest(filepath.Join(assets, name))
		if err != nil {
			return nil, nil, err
		}
		sums.WriteString(d + "  " + name + "\n")
	}
	if err := os.WriteFile(filepath.Join(assets, "checksums.txt"), []byte(sums.String()), 0o666); err != nil {
		return nil, nil, err
	}
	files, err = sortedEntries(assets)
	if err != nil {
		return nil, nil, err
	}
	list := []any{}
	for _, name := range files {
		p := filepath.Join(assets, name)
		d, err := Digest(p)
		if err != nil {
			return nil, nil, err
		}
		fi, err := os.Stat(p)
		if err != nil {
			return nil, nil, err
		}
		list = append(list, Object{{"name", name}, {"sha256", d}, {"size", fi.Size()}})
	}
	return layouts, list, nil
}

func sortedEntries(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	sort.Strings(names)
	return names, nil
}

func gzipFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	gz, err := gzip.NewWriterLevel(out, 6)
	if err != nil {
		out.Close()
		return err
	}
	gz.Name = gzipName(dst)
	gz.ModTime = time.Now()
	if _, err := io.Copy(gz, in); err != nil {
		out.Close()
		return err
	}
	if err := gz.Close(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// checkOutput is subprocess.check_output(text=True): stderr is inherited and
// a non-zero exit is a CalledProcessError-shaped error.
func checkOutput(cmd *exec.Cmd) (string, error) {
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", calledProcessError(cmd.Args, err)
	}
	return string(out), nil
}

func calledProcessError(args []string, err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return fmt.Errorf("Command '%s' returned non-zero exit status %d.", pyReprList(args), exitStatus(exit))
	}
	return err
}
