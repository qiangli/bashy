// Test host for the shipped steward CLI. Never usable against a host registry.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/qiangli/yoke/pkg/steward"
)

type fixtureOwner struct{}

func (fixtureOwner) Name() string { return "starter-gate-fake-owner" }
func (fixtureOwner) VerifyCapability(_ context.Context, c steward.Capability) (steward.Attestation, error) {
	return steward.Attestation{Approved: c.Action == steward.ActionClaim && c.Actor == "fixture-owner", Grade: steward.GradeVerified, Channel: "fixture-owner", Why: "The isolated gate's fake owner approves this steward claim."}, nil
}

func main() {
	if strings.Contains(filepath.Base(os.Args[0]), "steward-idle") {
		for _, a := range os.Args[1:] {
			if a == "--version" {
				fmt.Println("fixture steward 1")
				return
			}
		}
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	// Verify the OS-derived account home and its enclosing mount before opening
	// any steward store. HOME and a caller-supplied "container" flag are no proof.
	if runtime.GOOS != "linux" {
		return fmt.Errorf("seat fixture requires the isolated Linux container")
	}
	u, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || u.HomeDir != "/gate/account" {
		return fmt.Errorf("seat fixture requires OS account home /gate/account: %v", err)
	}
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	root := filepath.Join(u.HomeDir, ".bashy", "steward", "registry")
	mount, fs := "", ""
	scan := bufio.NewScanner(bytes.NewReader(data))
	for scan.Scan() {
		left, right, ok := strings.Cut(scan.Text(), " - ")
		fields, typ := strings.Fields(left), strings.Fields(right)
		if ok && len(fields) > 4 && len(typ) > 0 {
			p := fields[4]
			if (root == p || strings.HasPrefix(root, strings.TrimSuffix(p, "/")+"/")) && len(p) > len(mount) {
				mount, fs = p, typ[0]
			}
		}
	}
	if err := scan.Err(); err != nil {
		return err
	}
	if mount != "/gate" || fs != "tmpfs" {
		return fmt.Errorf("refusing seat claim: registry must be under container /gate tmpfs, got mount %q type %q", mount, fs)
	}
	invoke := func(args ...string) ([]byte, error) {
		cmd := steward.NewStewardCmd(steward.WithRegistryRoot(root), steward.WithVerifier(fixtureOwner{}))
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(os.Stderr)
		cmd.SetIn(strings.NewReader(""))
		cmd.SetArgs(args)
		err := cmd.Execute()
		return out.Bytes(), err
	}
	raw, err := invoke("authorize", "--action", "claim", "--actor", "fixture-owner", "--reason", "isolated starter gate", "--json")
	if err != nil {
		return err
	}
	var grant struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &grant); err != nil || grant.ID == "" {
		return fmt.Errorf("claim authorization: %s: %v", raw, err)
	}
	raw, err = invoke("claim", "--grant", grant.ID, "--intent", "starter gate director", "--json")
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(raw)
	return err
}
