// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"testing"

	"github.com/qiangli/bashy/internal/agentos/adapterembed/layout"
)

func TestResolveBundledPath(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"examples/today/today.bsh", "bundled/today/today.bsh"},
		{"examples/desk/kit/outpost.bsh", "bundled/desk/kit/outpost.bsh"},
		{"examples/defaults/bashy-defaults.bsh", "bundled/defaults/bashy-defaults.bsh"},
		{"examples/wakeup/wakeup.bsh", "bundled/wakeup/wakeup.bsh"},
		{"examples/outpost-check/outpost-check.bsh", "bundled/outpost-check/outpost-check.bsh"},
		{"examples/board/register.sh", "bundled/board/register.sh"},
		{"./examples/apps/apps.bsh", "bundled/apps/apps.bsh"},
		{"bundled/today/today.bsh", "bundled/today/today.bsh"},
		{"examples/club/club.bsh", "examples/club/club.bsh"},
		{"examples/storefront/register.sh", "examples/storefront/register.sh"},
	}
	for _, tc := range cases {
		if got := layout.ResolveBundledPath(tc.in); got != tc.want {
			t.Errorf("ResolveBundledPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
