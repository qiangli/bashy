package bashy

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

const (
	ycodeModule = "github.com/qiangli/ycode"
	genieModule = ycodeModule + "/examples/genie"
)

func TestSiblingPinsAgree(t *testing.T) {
	bashyMod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}

	bashy, err := modfile.Parse("bashy/go.mod", bashyMod, nil)
	if err != nil {
		t.Fatal(err)
	}
	bashyPins := requiredVersions(bashy)

	// Only the pinned module's cached metadata is admissible. Fail on a
	// cache miss instead of fetching a module, toolchain, or checksum.
	cmd := exec.Command("go", "list", "-m", "-mod=readonly", "-json", ycodeModule)
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GONOPROXY=none",
		"GOSUMDB=off", "GOVCS=*:off", "GOTOOLCHAIN=local")
	out, err := cmd.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			t.Fatalf("resolve cached ycode go.mod: %v\n%s", err, exit.Stderr)
		}
		t.Fatalf("resolve cached ycode go.mod: %v", err)
	}
	var pinned struct {
		GoMod   string
		Version string
		Replace *struct{}
	}
	if err := json.Unmarshal(out, &pinned); err != nil {
		t.Fatal(err)
	}
	if pinned.GoMod == "" || pinned.Replace != nil {
		t.Fatal("ycode must resolve to an unreplaced module in the cache")
	}
	if want := bashyPins[ycodeModule]; pinned.Version != want {
		t.Fatalf("resolved ycode %q differs from the required pin %q", pinned.Version, want)
	}
	ycodeMod, err := os.ReadFile(pinned.GoMod)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkSiblingPins(bashy, bashyPins, ycodeMod); err != nil {
		t.Fatal(err)
	}
}

func checkSiblingPins(bashy *modfile.File, bashyPins map[string]string, ycodeMod []byte) error {
	ycode, err := modfile.Parse("ycode/go.mod", ycodeMod, nil)
	if err != nil {
		return err
	}

	genieVersion := ""
	for _, replace := range bashy.Replace {
		if replace.Old == (module.Version{Path: genieModule, Version: "v0.0.0"}) && replace.New.Path == genieModule {
			genieVersion = replace.New.Version
			break
		}
	}
	ycodeTimestamp, ycodeErr := module.PseudoVersionTime(bashyPins[ycodeModule])
	genieTimestamp, genieErr := module.PseudoVersionTime(genieVersion)
	ycodeRev, _ := module.PseudoVersionRev(bashyPins[ycodeModule])
	genieRev, _ := module.PseudoVersionRev(genieVersion)
	if ycodeErr != nil || genieErr != nil || !ycodeTimestamp.Equal(genieTimestamp) || ycodeRev != genieRev {
		return fmt.Errorf("genie replacement %q must match ycode %q by timestamp and revision", genieVersion, bashyPins[ycodeModule])
	}

	ycodePins := requiredVersions(ycode)
	for _, path := range []string{
		"github.com/qiangli/bash",
		"github.com/bashsharp/bashsharp",
		"github.com/qiangli/coreutils",
		"github.com/qiangli/yoke",
		"github.com/qiangli/yoke/pkg/core",
	} {
		bashyVersion, ycodeVersion := bashyPins[path], ycodePins[path]
		if bashyVersion == "" || ycodeVersion == "" {
			return fmt.Errorf("%s must be required by bashy and ycode (bashy %q, ycode %q)", path, bashyVersion, ycodeVersion)
		}
		if semver.Compare(ycodeVersion, bashyVersion) < 0 {
			return fmt.Errorf("ycode requires %s %s, older than bashy %s", path, ycodeVersion, bashyVersion)
		}
	}
	return nil
}

func requiredVersions(file *modfile.File) map[string]string {
	versions := make(map[string]string, len(file.Require))
	for _, require := range file.Require {
		versions[require.Mod.Path] = require.Mod.Version
	}
	return versions
}

func TestSiblingPinsRejectStaleYcode(t *testing.T) {
	const shared = `require (
	github.com/qiangli/bash v0.0.0-20261129100000-123456789abc
	github.com/bashsharp/bashsharp v0.0.0-20261129100000-123456789abc
	github.com/qiangli/coreutils v0.0.0-20261129100000-123456789abc
	github.com/qiangli/yoke v0.0.0-20261129100000-123456789abc
	github.com/qiangli/yoke/pkg/core v0.0.0-20261129100000-123456789abc
)
`
	bashy, err := modfile.Parse("bashy/go.mod", []byte("module github.com/qiangli/bashy\n"+shared+`
require github.com/qiangli/ycode v0.3.1-dev.0.20261129113000-abcdef123456
replace github.com/qiangli/ycode/examples/genie v0.0.0 => github.com/qiangli/ycode/examples/genie v0.0.0-20261129113000-abcdef123456
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	bashyPins := requiredVersions(bashy)
	ycode := "module github.com/qiangli/ycode\n" + shared
	if err := checkSiblingPins(bashy, bashyPins, []byte(ycode)); err != nil {
		t.Fatalf("matching sibling pins: %v", err)
	}

	const path = "github.com/bashsharp/bashsharp"
	stale := strings.Replace(ycode, path+" v0.0.0-20261129100000-123456789abc",
		path+" v0.0.0-20261128100000-0123456789ab", 1)
	if err := checkSiblingPins(bashy, bashyPins, []byte(stale)); err == nil ||
		!strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "older than bashy") {
		t.Fatalf("expected stale Bash# pin to be rejected, got %v", err)
	}
}

// The release evidence reads the root module graph with exactly this command
// (tools/release CollectReceipt). Go ignores the replace directives of a
// dependency, so a local module that only ./yoke replaces must be replaced in
// the root go.mod too. An ordinary build does not notice when it is missing.
func TestRootModuleGraphResolves(t *testing.T) {
	cmd := exec.Command("go", "list", "-mod=readonly", "-m", "-json", "all")
	cmd.Env = append(os.Environ(), "GOWORK=off")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if _, err := cmd.Output(); err != nil {
		t.Fatalf("root module graph does not resolve, so the release evidence cannot be built: %v\n%sAdd the missing replace for the named local module to the root go.mod.", err, stderr.String())
	}
}
