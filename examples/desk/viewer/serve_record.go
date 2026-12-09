package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	kit "github.com/qiangli/bashy/examples/desk/kit"
)

// A viewer started by hand (`viewer serve`, not the console's app launcher)
// has no console runtime record, so the CLI could not find it (todo
// 63ee9295). serve writes this record instead; the CLI falls back to it when
// the console has none, and trusts it only when /healthz answers.
type serveRecord struct {
	Addr string `json:"addr"`
	Data string `json:"data"`
	PID  int    `json:"pid"`
}

func serveRecordPath() string {
	return filepath.Join(kit.DefaultDataDir(tool), "serve.json")
}

func writeServeRecord(addr, data string) {
	abs, err := filepath.Abs(data)
	if err != nil {
		return
	}
	raw, _ := json.Marshal(serveRecord{Addr: addr, Data: abs, PID: os.Getpid()})
	path := serveRecordPath()
	if os.MkdirAll(filepath.Dir(path), 0700) == nil {
		_ = os.WriteFile(path, raw, 0600)
	}
}

// removeServeRecord deletes the record only while it still names this
// process, so a newer server's record survives an older one's exit.
func removeServeRecord() {
	if r, err := readServeRecord(); err == nil && r.PID == os.Getpid() {
		_ = os.Remove(serveRecordPath())
	}
}

func readServeRecord() (serveRecord, error) {
	var r serveRecord
	raw, err := os.ReadFile(serveRecordPath())
	if err != nil {
		return r, err
	}
	err = json.Unmarshal(raw, &r)
	return r, err
}

// discoverServed returns a live hand-started viewer from its record.
func discoverServed() (serveRecord, error) {
	r, err := readServeRecord()
	if err != nil {
		return r, fmt.Errorf("no hand-started viewer recorded")
	}
	if err := kit.CheckLoopback(r.Addr); err != nil || !filepath.IsAbs(r.Data) {
		return r, fmt.Errorf("invalid viewer record %s", serveRecordPath())
	}
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	resp, err := client.Get("http://" + r.Addr + "/healthz")
	if err != nil {
		return r, fmt.Errorf("recorded viewer at %s is not answering", r.Addr)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return r, fmt.Errorf("recorded viewer at %s answered %d", r.Addr, resp.StatusCode)
	}
	return r, nil
}
