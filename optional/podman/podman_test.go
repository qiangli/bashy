package main

import (
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/qiangli/bashy/custom/adapter"
)

var hex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

func TestPodmanPinsAndDeps(t *testing.T) {
	for _, plat := range []string{"linux/amd64", "linux/arm64", "darwin/arm64", "darwin/amd64", "windows/amd64", "windows/arm64"} {
		a, ok := podmanAssets[plat]
		if !ok {
			t.Fatalf("missing podman pin for %s", plat)
		}
		if !hex64.MatchString(a.sha256) || a.entrypoint == "" {
			t.Errorf("%s: bad pin %+v", plat, a)
		}
	}
	if !podmanStartsMachine([]string{"machine", "start"}) || podmanStartsMachine([]string{"ps"}) {
		t.Fatal("podmanStartsMachine mismatch")
	}
	if got := podmanLinuxPath("/bin"); !strings.Contains(got, "/usr/sbin") {
		t.Fatalf("podmanLinuxPath = %q, want /usr/sbin", got)
	}
	adapter.AssertStandaloneDeps(t, "podman", "github.com/qiangli/yoke/external/podman/winhelper")
	if runtime.GOOS != "windows" {
		dir := t.TempDir()
		fake := filepath.Join(dir, "podman")
		if err := os.WriteFile(fake, []byte("#!/bin/sh\nexit 7\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir)
		// On Linux a host podman runs only when asked for (Sprint 227: the
		// pinned engine is the default); elsewhere a host podman goes first.
		if runtime.GOOS == "linux" {
			t.Setenv("BASHY_PODMAN_SYSTEM", "1")
		}
		if code := run([]string{"--version"}); code != 7 {
			t.Fatalf("run(fake podman) = %d, want 7", code)
		}
	}
}

// On Linux bashy runs the engine it pins, even when the host has a podman on
// PATH; only BASHY_PODMAN_SYSTEM selects the host's (Sprint 227 MVP).
func TestPodmanSourcePinnedOnLinux(t *testing.T) {
	for _, tc := range []struct{ goos, system, want string }{
		{"linux", "", sourcePinned},
		{"linux", "0", sourcePinned},
		{"linux", "1", sourceSystem},
		{"linux", " Yes ", sourceSystem},
		{"darwin", "", sourceAny},
		{"windows", "", sourceAny},
		{"windows", "true", sourceSystem},
	} {
		if got := podmanSource(tc.goos, tc.system); got != tc.want {
			t.Errorf("podmanSource(%q, %q) = %q, want %q", tc.goos, tc.system, got, tc.want)
		}
	}
	msg := pinnedPodmanMessage()
	for _, want := range []string{podmanUpstreamVersion, "BASHY_PODMAN_SYSTEM=1 bashy podman"} {
		if !strings.Contains(msg, want) {
			t.Errorf("pinned-engine error %q does not name %q", msg, want)
		}
	}
}

// Story 5e9269548e4a: on a host whose distro podman left a CNI bridge on
// 10.88.0.0/16, the pinned engine's default network took the same range and
// replies to its containers were routed out of cni-podman0.
func TestPodmanDefaultSubnetAvoidsHostRoutes(t *testing.T) {
	proc := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"eth0\t00000000\t01D01BAC\t0003\t0\t0\t0\t00000000\t0\t0\t0\n" +
		"cni-podman0\t0000580A\t00000000\t0001\t0\t0\t0\t0000FFFF\t0\t0\t0\n" +
		"eth0\t00D01BAC\t00000000\t0001\t0\t0\t0\t00F0FFFF\t0\t0\t0\n"
	f := filepath.Join(t.TempDir(), "route")
	if err := os.WriteFile(f, []byte(proc), 0o644); err != nil {
		t.Fatal(err)
	}
	routes := readHostRoutes(f)
	if len(routes) != 3 || routes[1].iface != "cni-podman0" || routes[1].prefix.String() != "10.88.0.0/16" || routes[2].prefix.String() != "172.27.208.0/20" {
		t.Fatalf("readHostRoutes = %+v", routes)
	}
	if got := podmanDefaultSubnet(routes); got != "10.87.0.0/16" {
		t.Fatalf("with cni-podman0 on 10.88/16: %q, want 10.87.0.0/16", got)
	}
	r := func(iface, p string) hostRoute { return hostRoute{iface, netip.MustParsePrefix(p)} }
	for _, tc := range []struct {
		name   string
		routes []hostRoute
		want   string
	}{
		{"free host", []hostRoute{r("eth0", "0.0.0.0/0"), r("eth0", "192.168.1.0/24")}, "10.88.0.0/16"},
		{"own bridge on default", []hostRoute{r("podman0", "10.88.0.0/16")}, "10.88.0.0/16"},
		{"own bridge keeps moved range", []hostRoute{r("podman0", "10.87.0.0/16")}, "10.87.0.0/16"},
		{"overlap by a /24", []hostRoute{r("br-x", "10.88.5.0/24")}, "10.87.0.0/16"},
		{"covering /8 loses to podman0", []hostRoute{r("vpn0", "10.0.0.0/8")}, "10.88.0.0/16"},
		{"all taken: podman decides", func() (rs []hostRoute) {
			for _, c := range podmanSubnetCandidates {
				rs = append(rs, r("br-y", c))
			}
			return
		}(), "10.88.0.0/16"},
	} {
		if got := podmanDefaultSubnet(tc.routes); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	if conf := podmanConfOverrideLinux("/c", "10.88.0.0/16"); strings.Contains(conf, "default_subnet") {
		t.Fatalf("podman's own default must not be written:\n%s", conf)
	}
	if conf := podmanConfOverrideLinux("/c", "10.87.0.0/16"); !strings.HasSuffix(conf, "[network]\nnetwork_backend = \"netavark\"\nfirewall_driver = \"nftables\"\ndefault_subnet = \"10.87.0.0/16\"\n") {
		t.Fatalf("moved subnet not in [network]:\n%s", conf)
	}
}

// A host's containers.conf may set firewall_driver = "iptables" for its distro
// podman; the pinned netavark has no iptables driver, so bashy's override must
// always pin the driver it supports (rc.52 regression, story c6089350).
func TestPodmanConfOverrideLinuxPinsNftablesFirewall(t *testing.T) {
	for _, subnet := range []string{"10.88.0.0/16", "10.87.0.0/16"} {
		conf := podmanConfOverrideLinux("/c", subnet)
		i := strings.Index(conf, "[network]\n")
		if i < 0 || !strings.Contains(conf[i:], "\nfirewall_driver = \"nftables\"\n") {
			t.Fatalf("firewall_driver not pinned to nftables in [network]:\n%s", conf)
		}
		if strings.Contains(conf, "iptables") {
			t.Fatalf("override must never select iptables:\n%s", conf)
		}
	}
}
