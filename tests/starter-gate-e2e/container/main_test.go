package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflowsContinueAndSeparateOptIn(t *testing.T) {
	for _, failed := range []string{"main", "no-owner-delegation", "answering-no-delegation"} {
		t.Run(failed, func(t *testing.T) {
			var seen []string
			err := runWorkflows(func(m string) error {
				seen = append(seen, m)
				if m == failed || (m == "" && failed == "main") {
					return errors.New("unexpected outcome")
				}
				return nil
			})
			if len(seen) != 7 || seen[6] != "answering-no-delegation" {
				t.Fatalf("stopped early: %v", seen)
			}
			if err == nil || !strings.Contains(err.Error(), failed) {
				t.Fatalf("missing named failure: %v", err)
			}
		})
	}
}

func TestMainDoesNotRequireIsolatedAnsweringCase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "evidence.json")
	data := `{"result":"PASS","mode":"seated","platform":"linux/amd64","cases":[
	{"name":"vacant_steward_refused","status":"PASS"},
	{"name":"steward_live","status":"PASS"},
	{"name":"dispatch_zero_model","status":"PASS"},
	{"name":"harness_question","status":"PASS"},
	{"name":"approval_by_genie","status":"PASS"},
	{"name":"after_change","status":"PASS"},
	{"name":"harness_question_answering_on","status":"NOT_RUN"}]}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := validatePositive(path, "", nil, "fixture"); err != nil {
		t.Fatal(err)
	}
	if err := validatePositive(path, "answering-on", nil, "fixture"); err == nil {
		t.Fatal("answering-on passed without its required case")
	}
}
