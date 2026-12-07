// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// No test in this package may run the real outpost check: the status view
// would otherwise start a second bashy from inside the test binary.
func init() {
	installAgentOutpostRows = func() ([]outpostCheckRow, error) {
		return nil, errors.New("not probed in tests")
	}
}

func outpostRows(installed, daemon, pairing string) []outpostCheckRow {
	return []outpostCheckRow{
		{Item: "installed", Status: installed, Detail: "outpost found on PATH"},
		{Item: "daemon", Status: daemon, Detail: "running"},
		{Item: "pairing", Status: pairing, Detail: "paired as hostname; account someone@example.test"},
		{Item: "reach", Status: "ok", Detail: "online through satellite one"},
	}
}

// The three situations the owner named: no outpost, an unpaired outpost
// (peer to peer), a paired outpost. Each names the commands that work there
// and the step that unlocks the next.
func TestClassifySituation(t *testing.T) {
	cases := []struct {
		name           string
		rows           []outpostCheckRow
		err            error
		want           string
		elsewhereFind  string
		unlock         string
		detailHas      string
		detailMustLack string
	}{
		{"no outpost", outpostRows("add", "", ""), nil, "none", "", "bashy outpost check", "no outpost", ""},
		{"installed, not running", outpostRows("ok", "add", ""), nil, "none", "", "bashy outpost check", "not running", ""},
		{"unpaired", outpostRows("ok", "ok", "add"), nil, "peer", "bashy peer peers list", "bashy onboard", "cannot message them until this outpost is paired", "peer to peer"},
		{"paired", outpostRows("ok", "ok", "ok"), nil, "paired", "bashy contacts list", "", "paired as hostname; online through satellite one", "example.test"},
		{"check unreadable", nil, errors.New("boom"), "none", "", "bashy outpost check", "could not read", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sit := classifySituation(c.rows, c.err)
			if sit.Name != c.want {
				t.Fatalf("situation = %q, want %q", sit.Name, c.want)
			}
			if sit.ThisHost.Find != "bashy agent list" || !strings.HasPrefix(sit.ThisHost.Message, "bashy mb send") {
				t.Errorf("every situation can work on its own host: %+v", sit.ThisHost)
			}
			got := ""
			if sit.Elsewhere != nil {
				got = sit.Elsewhere.Find
			}
			if got != c.elsewhereFind {
				t.Errorf("elsewhere find = %q, want %q", got, c.elsewhereFind)
			}
			if sit.Unlock != c.unlock {
				t.Errorf("unlock = %q, want %q", sit.Unlock, c.unlock)
			}
			if !strings.Contains(sit.Detail, c.detailHas) {
				t.Errorf("detail %q lacks %q", sit.Detail, c.detailHas)
			}
			if c.detailMustLack != "" && strings.Contains(sit.Detail, c.detailMustLack) {
				t.Errorf("detail %q must not carry the account", sit.Detail)
			}
			var text bytes.Buffer
			printSituation(&text, sit)
			if !strings.Contains(text.String(), "situation: "+c.want) || !strings.Contains(text.String(), "agents on this host") {
				t.Errorf("text view:\n%s", text.String())
			}
			if (c.unlock != "") != strings.Contains(text.String(), "to reach") {
				t.Errorf("unlock line wrong for %s:\n%s", c.name, text.String())
			}
		})
	}
}
