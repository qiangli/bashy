// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/bus"
)

// A secret value that reaches the host board has left its holder. The board
// masks it before it is stored; this tells the sender, and raises the matter
// up the sender's chain of command, because the remedy (find how the sender
// came to hold the value, rotate it, narrow the sender's access) is the
// supervisor's to take, not the sender's.
func init() {
	bus.LeakReporter = func(r bus.LeakReport) { reportLeakToChain(os.Stderr, r) }
}

// leakRaiseNeed is ask.RaiseNeed, a seam for tests.
var leakRaiseNeed = ask.RaiseNeed

func reportLeakToChain(w io.Writer, r bus.LeakReport) {
	names := strings.Join(r.Names, ", ")
	to := r.To
	// The board is the host's own surface; any other surface left the host.
	where, when := "on the host board", "before it was stored"
	if r.Surface != "" && r.Surface != "board" && r.Surface != "mb" {
		where, when = "in a "+r.Surface+" message to another host", "before it was sent"
	}
	if to == "" {
		to = "everyone on this host"
		if where != "on the host board" {
			to = "its recipients"
		}
	}
	fmt.Fprintf(w, "bashy: your message carried the secret value of %s. It was masked before it was stored, and the value must now be treated as exposed. Your supervisor has been told and decides what happens next; do not send it again.\n", names)
	spec := ask.NeedSpec{
		Kind:    "action",
		Urgency: "urgent",
		Title: fmt.Sprintf("Secret leak %s: %s sent the value of %s to %s. It was masked %s; treat it as exposed. "+
			"Find how the sender came to hold it, rotate it, then correct or restrict the sender (bashy chat steer, bashy contacts scope deny).", where, r.From, names, to, when),
		// One open alert per sender and secret: a repeat returns the open one.
		Key: "leak:" + r.From + ":" + names,
	}
	if r.PostID != "" {
		spec.Refs = []string{"mb:" + r.PostID}
	}
	if _, err := leakRaiseNeed(spec); err != nil {
		fmt.Fprintf(w, "bashy: the alert to your chain of command could not be raised (%v). Tell your supervisor yourself: bashy approve request --kind action --urgency urgent --title \"secret %s was sent to the host board by %s; rotate it\"\n", err, names, r.From)
	}
}
