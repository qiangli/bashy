package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestLocalAddressPath(t *testing.T) {
	for _, tc := range []struct {
		name, goos, input, want string
	}{
		{"bashy path", "windows", "/c/x", "c:/x"},
		{"bashy drive root", "windows", "/D/", "D:/"},
		{"bashy file URI", "windows", "file:///c/x", "c:/x"},
		{"native file URI", "windows", "file:///C:/x", "C:/x"},
		{"escaped file URI", "windows", "file:///c/x%20y", "c:/x y"},
		{"unix path", "linux", "/c/x", "/c/x"},
		{"unix file URI", "linux", "file:///c/x", "/c/x"},
		{"multi-letter prefix", "windows", "/cc/x", "/cc/x"},
		{"non-letter prefix", "windows", "/1/x", "/1/x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := &url.URL{Path: tc.input}
			if strings.HasPrefix(tc.input, "file:") {
				var err error
				u, err = url.Parse(tc.input)
				if err != nil {
					t.Fatal(err)
				}
			}
			got, err := localAddressPath(u, tc.goos)
			if err != nil || got != tc.want {
				t.Fatalf("localAddressPath(%q, %q) = %q, %v; want %q", tc.input, tc.goos, got, err, tc.want)
			}
		})
	}
}

func TestNativeLocalLauncherPath(t *testing.T) {
	const launcher = "/c/Windows/toolbox/bin/toolbox"
	if got := nativeLocalPath(launcher, "windows"); got != "c:/Windows/toolbox/bin/toolbox" {
		t.Errorf("Windows launcher path = %q", got)
	}
	if got := nativeLocalPath(launcher, "linux"); got != launcher {
		t.Errorf("Unix launcher path = %q", got)
	}
}
