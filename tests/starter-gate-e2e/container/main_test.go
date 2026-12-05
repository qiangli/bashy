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

func TestRecipeWorkflowsContinueAfterNamedFailure(t *testing.T) {
	var seen []string
	err := runAllWorkflows(func(name string) error {
		seen = append(seen, name)
		if name == "recipe-solo" {
			return errors.New("request: self dispatch unsupported")
		}
		return nil
	})
	want := []string{"", "start-cap", "no-approval", "no-owner-delegation", "no-identity", "answering-on", "answering-no-delegation", "recipe-aoc", "recipe-solo", "recipe-owner-admin", "recipe-solo-no-owner-delegation"}
	if strings.Join(seen, ",") != strings.Join(want, ",") || err == nil || !strings.Contains(err.Error(), "recipe-solo") {
		t.Fatalf("workflows=%v err=%v", seen, err)
	}
}

func TestRecipeCannotPassOnLegacyEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "evidence.json")
	data := `{"result":"PASS","mode":"seated","platform":"linux/amd64","cases":[]}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := validatePositive(path, "recipe-aoc", nil, "fixture"); err == nil {
		t.Fatal("missing recipe stages accepted")
	}
	if err := validateRecipeNegative(path, "solo"); err == nil {
		t.Fatal("positive evidence accepted as negative")
	}
}

func TestRecipeNegativeRejectsAnEarlierFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "negative.json")
	data := `{"result":"FAIL","mode":"seated","platform":"linux/amd64","mutation":"no-owner-delegation","recipe":{"row":"solo"},"owner_approval_pending":true,"owner_delegation_refusal":"no delegation from owner; bashy approve delegate --to owner-genie --kind approval","cases":[{"name":"request","status":"FAIL"}]}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateRecipeNegative(path, "solo"); err == nil {
		t.Fatal("earlier product failure accepted as delegation negative")
	}
}
