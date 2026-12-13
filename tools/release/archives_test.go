package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// packagedFixture seals the standard fixture into dist/assets.
func packagedFixture(t *testing.T) (string, *distFixture) {
	t.Helper()
	f := newDistFixture(t)
	if _, _, err := Package(f.source, f.outpost, f.stage, filepath.Join(f.root, "dist"), "v1.0.0-rc.38-dev",
		fixturePlatforms, fixtureOtel, "nfpm", PackageOptions{Inspect: fixtureInspect, Run: fixtureNfpm("package fixture")}); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(f.root, "dist/assets"), f
}

func TestVerifyArchivesAcceptsPackagedCandidate(t *testing.T) {
	assets, fixture := packagedFixture(t)
	var binary bytes.Buffer
	if err := windowsQABinary(filepath.Join(assets, "bashy-windows-amd64.zip"), &binary); err != nil {
		t.Fatal(err)
	}
	expected, err := os.ReadFile(filepath.Join(fixture.stage, "windows", "amd64", "bashy.exe"))
	if err != nil || !bytes.Equal(expected, binary.Bytes()) {
		t.Fatalf("Windows QA executable differs from staged binary: %v", err)
	}
	if err := VerifyArchives(assets); err != nil {
		t.Fatal(err)
	}
}

// Exercise the publication verifier through the same interpreter as the DAG.
// Include its exact-set check, since a valid archive is only one release asset.
func TestPublishAssetSetWithBashy(t *testing.T) {
	bashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy executable unavailable")
	}
	assets, _ := packagedFixture(t)
	verify := func() ([]byte, error) {
		cmd := exec.Command(bashy, "scripts/verify-release-asset-set.sh", assets)
		cmd.Dir = "../.."
		cmd.Env = append(os.Environ(), "TAG=v1.0.0-rc.38-dev", "LC_ALL=C", "BASHY_EXE="+bashy)
		return cmd.CombinedOutput()
	}
	if out, err := verify(); err != nil || !bytes.Contains(out, []byte("PASS 34 files and 33 checksums")) {
		t.Fatalf("valid asset set: %v\n%s", err, out)
	}
	write(t, filepath.Join(assets, ".extra"), "unexpected")
	if out, err := verify(); err == nil || !bytes.Contains(out, []byte("release asset set differs")) {
		t.Fatalf("unexpected asset: %v\n%s", err, out)
	}
}

func writeFixtureTar(t *testing.T, path string, members map[string]string) {
	t.Helper()
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	for name, body := range members {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	out.Close()
}

func TestVerifyArchivesRejectsMissingNativePayload(t *testing.T) {
	assets, _ := packagedFixture(t)
	// A native (ELF) launcher that is not itself a Go binary needs its .real.
	writeFixtureTar(t, filepath.Join(assets, "bash-linux-arm64.tar.gz"), map[string]string{
		"README.md": "r", "LICENSE": "l", "bash": "\x7fELF launcher", "sh": "\x7fELF launcher",
	})
	err := VerifyArchives(assets)
	wantErr(t, err, "bash linux/arm64: native launcher is missing bash.real")
	// A native Go executable carries its own build info and needs no pair.
	writeFixtureTar(t, filepath.Join(assets, "bash-linux-arm64.tar.gz"), map[string]string{
		"README.md": "r", "LICENSE": "l", "./bash": "\x7fELF\xff Go buildinf:", "sh": "\x7fELF\xff Go buildinf:",
	})
	if err := VerifyArchives(assets); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyArchivesRejectsMissingOrDuplicateMembers(t *testing.T) {
	assets, _ := packagedFixture(t)
	writeFixtureTar(t, filepath.Join(assets, "bashy-darwin-arm64.tar.gz"), map[string]string{"bashy": "x", "bash": "x", "sh": "x"})
	wantErr(t, VerifyArchives(assets), "bashy darwin/arm64: missing or duplicate product member outpost")
	writeFixtureTar(t, filepath.Join(assets, "bashy-darwin-arm64.tar.gz"), map[string]string{"bashy": "x", "outpost": "x", "./outpost": "x", "bash": "x", "sh": "x"})
	wantErr(t, VerifyArchives(assets), "bashy darwin/arm64: missing or duplicate product member outpost")
}

func TestNotaryStatus(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "ok.json"), `{"id":"x","status":"Accepted"}`)
	write(t, filepath.Join(dir, "bad.json"), `{"status":"Invalid"}`)
	write(t, filepath.Join(dir, "none.json"), `{"id":"x"}`)
	if err := NotaryStatus(filepath.Join(dir, "ok.json")); err != nil {
		t.Fatal(err)
	}
	wantErr(t, NotaryStatus(filepath.Join(dir, "bad.json")), "notarization status: Invalid")
	if err := NotaryStatus(filepath.Join(dir, "none.json")); !IsKeyError(err) {
		t.Fatalf("err = %v, want KeyError", err)
	}
}

func TestHostManifestBytes(t *testing.T) {
	// json.dump(..., indent=2, sort_keys=True) + "\n", as the heredoc wrote it.
	want := `{
  "asset": "bashy-host-linux-arm64",
  "cgo_enabled": true,
  "go_tags": [
    "bashy_engines",
    "embed_runner",
    "bashy_host"
  ],
  "goarch": "arm64",
  "goos": "linux",
  "profile": "BASHY_ENGINES=1",
  "schema": "bashy-host-asset-v1",
  "sha256": "` + strings.Repeat("c", 64) + `",
  "source_sha": "` + strings.Repeat("a", 40) + `"
}
`
	if got := HostManifest(strings.Repeat("a", 40), "arm64", strings.Repeat("c", 64)); got != want {
		t.Fatalf("host manifest:\n%s\nwant:\n%s", got, want)
	}
}

func TestDraftCheck(t *testing.T) {
	dir := t.TempDir()
	commit := strings.Repeat("a", 40)
	notes := filepath.Join(dir, "candidate-notes.md")
	write(t, filepath.Join(dir, "draft.json"), `{"databaseId":123,"isDraft":true,"isPrerelease":true,"targetCommitish":"`+commit+`","body":"notes é\n"}`)
	id, err := DraftCheck(filepath.Join(dir, "draft.json"), commit, notes)
	if err != nil || id != "123" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if b, _ := os.ReadFile(notes); string(b) != "notes é\n" {
		t.Fatalf("notes = %q", b)
	}
	for _, bad := range []string{
		`{"databaseId":1,"isDraft":false,"isPrerelease":true,"targetCommitish":"` + commit + `","body":""}`,
		`{"databaseId":1,"isDraft":true,"isPrerelease":false,"targetCommitish":"` + commit + `","body":""}`,
		`{"databaseId":1,"isDraft":true,"isPrerelease":true,"targetCommitish":"main","body":""}`,
	} {
		write(t, filepath.Join(dir, "draft.json"), bad)
		_, err := DraftCheck(filepath.Join(dir, "draft.json"), commit, notes)
		wantErr(t, err, "draft is not the exact reviewed candidate")
	}
}

// Golden encodings produced by CPython's json module.
func TestPythonJSONCompatibility(t *testing.T) {
	cases := []struct {
		in, indent, canonical string
	}{
		{`{"b":1,"a":[1.0,2.5e-05,1e16,0.1,-0.0,123456789012345678901234]}`,
			"{\n  \"b\": 1,\n  \"a\": [\n    1.0,\n    2.5e-05,\n    1e+16,\n    0.1,\n    -0.0,\n    123456789012345678901234\n  ]\n}",
			`{"a":[1.0,2.5e-05,1e+16,0.1,-0.0,123456789012345678901234],"b":1}`},
		{`{"s":"é—😀<>&\u007f\u0001\"\\/","e":{},"l":[],"n":null,"t":true}`,
			"{\n  \"s\": \"\\u00e9\\u2014\\ud83d\\ude00<>&\\u007f\\u0001\\\"\\\\/\",\n  \"e\": {},\n  \"l\": [],\n  \"n\": null,\n  \"t\": true\n}",
			`{"e":{},"l":[],"n":null,"s":"\u00e9\u2014\ud83d\ude00<>&\u007f\u0001\"\\/","t":true}`},
		{`{"x":1765500000.123456,"y":3.21,"z":1e-4,"w":0.001}`,
			"{\n  \"x\": 1765500000.123456,\n  \"y\": 3.21,\n  \"z\": 0.0001,\n  \"w\": 0.001\n}",
			`{"w":0.001,"x":1765500000.123456,"y":3.21,"z":0.0001}`},
	}
	for _, c := range cases {
		v, err := Loads([]byte(c.in))
		if err != nil {
			t.Fatal(err)
		}
		if got := Indent2(v); got != c.indent {
			t.Errorf("indent:\n%s\nwant:\n%s", got, c.indent)
		}
		if got, _ := Canonical(v); string(got) != c.canonical {
			t.Errorf("canonical:\n%s\nwant:\n%s", got, c.canonical)
		}
	}
	for f, want := range map[float64]string{1e22: "1e+22", 12345.0: "12345.0", 1.0 / 3: "0.3333333333333333", 1e-5: "1e-05", 2.5e-300: "2.5e-300", math.Inf(1): "inf"} {
		if got := pyFloat(f); got != want {
			t.Errorf("pyFloat(%v) = %s, want %s", f, got, want)
		}
	}
}

func TestTimestampAndISOFormat(t *testing.T) {
	for in, want := range map[string]string{
		"2026-11-11T00:00:00Z":             "2026-11-11T00:00:00+00:00",
		"2026-11-11T01:30:00.5+01:30":      "2026-11-11T00:00:00.500000+00:00",
		"2026-11-11T00:00:00.123456+00:00": "2026-11-11T00:00:00.123456+00:00",
		"2026-11-10 19:00:00-05:00":        "2026-11-11T00:00:00+00:00",
	} {
		ts, err := ParseTimestamp(in)
		if err != nil {
			t.Fatal(in, err)
		}
		if got := ISOFormat(ts); got != want {
			t.Errorf("%s -> %s, want %s", in, got, want)
		}
	}
	wantErr(t, func() error { _, err := ParseTimestamp("2026-11-11T00:00:00"); return err }(), "must have a timezone")
	if _, err := ParseTimestamp("yesterday"); err == nil {
		t.Fatal("accepted a non-ISO timestamp")
	}
}
