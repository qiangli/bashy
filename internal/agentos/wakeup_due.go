// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/qiangli/yoke/pkg/src"
)

// The wakeup skill-script (examples/wakeup) surveys the home and connects
// bashy to the agent tools and toolchains found there. A home changes: a
// tool is installed, the computer is paired. Nothing schedules the survey;
// the first-hop record says when it is due, and the agent reading it runs
// it. That keeps the trigger where every agent already looks, with no
// daemon and no timer to install.
const (
	wakeupEveryEnv     = "BASHY_WAKEUP_DAYS" // days between surveys; 0 turns the note off
	wakeupEveryDefault = 7
)

// wakeupNow is a seam for tests.
var wakeupNow = time.Now

func wakeupStatePath() string {
	return filepath.Join(src.Home(), "wakeup", "last.json")
}

// wakeupDueNote returns the note and the command for the first-hop record,
// or two empty strings when the survey is recent enough or the note is off.
func wakeupDays() int {
	days := wakeupEveryDefault
	if v := os.Getenv(wakeupEveryEnv); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return 0
		}
		days = n
	}
	return days
}

func wakeupDueNote(bashyPath string) (note, command string) {
	days := wakeupDays()
	if days == 0 {
		return "", ""
	}
	command = bashyPath + " wakeup"
	var st struct {
		At time.Time `json:"at"`
	}
	data, err := os.ReadFile(wakeupStatePath())
	if err != nil || json.Unmarshal(data, &st) != nil || st.At.IsZero() {
		return "bashy has not looked around this home yet: run `" + command + "` (read-only) to see which agent tools and toolchains are here and what is left to connect.", command
	}
	age := wakeupNow().Sub(st.At)
	if age < time.Duration(days)*24*time.Hour {
		return "", ""
	}
	return fmt.Sprintf("the last look around this home was %d days ago: run `%s` (read-only) to pick up tools installed or settings changed since then.",
		int(age.Hours()/24), command), command
}
