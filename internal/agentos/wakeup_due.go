// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/qiangli/yoke/pkg/src"
)

const (
	wakeupEveryEnv     = "BASHY_WAKEUP_DAYS" // days between surveys; 0 turns the note off
	wakeupEveryDefault = 7
)

// wakeupNow is a seam for tests.
var wakeupNow = time.Now

func wakeupStatePath() string {
	return filepath.Join(src.Home(), "wakeup", "last.json")
}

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
	return wakeupToolDueNote(bashyPath, "")
}

// DetectAgent also accepts arbitrary AGENT names. A digest makes a bounded,
// portable filename without letting those names select paths.
func wakeupToolKey(tool string) string {
	if tool == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(tool)))
}

func wakeupToolDueNote(bashyPath, tool string) (note, command string) {
	days := wakeupDays()
	if days == 0 {
		return "", ""
	}
	command = bashyPath + " wakeup"
	var st struct {
		At time.Time `json:"at"`
	}
	path := wakeupStatePath()
	subject := "bashy"
	if tool != "" {
		path = filepath.Join(filepath.Dir(path), "tool-"+wakeupToolKey(tool)+".json")
		subject = fmt.Sprintf("the %q agent tool", tool)
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &st) != nil || st.At.IsZero() {
		return subject + " has not looked around this home yet: run `" + command + "` (read-only) to see which agent tools and toolchains are here and what is left to connect.", command
	}
	age := wakeupNow().Sub(st.At)
	if age < 0 || int(age/(24*time.Hour)) < days {
		return "", ""
	}
	return fmt.Sprintf("the last look around this home was %d days ago: run `%s` (read-only) to pick up tools installed or settings changed since then.",
		int(age.Hours()/24), command), command
}
