package planning

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func fixture(t *testing.T, count int) (string, []string) {
	t.Helper()
	dir := t.TempDir()
	items := []map[string]any{}
	for i := 0; i < count; i++ {
		severity, title, id, source := "grey", "Grey item", "g", "intake"
		if i == 0 { severity, title, id, source = "amber", "Amber item", "a", "request" }
		if i == count-1 { severity, title, id, source = "red", "Red item", "r", "sprint" }
		items = append(items, map[string]any{"id":id,"title":title,"severity":severity,"source":source})
	}
	record := map[string]any{"result":map[string]any{"schema":"bashy-sprint-agenda-v1","needs":map[string]any{"count":count,"severity":"red","line":"Red item and more","items":items},"sprints":[]any{},"backlog":map[string]any{"count":5,"by_source":map[string]int{"person":3,"feedback":2},"by_age":map[string]int{"under_7d":5},"by_priority":map[string]int{"p1":5},"grooming":map[string]any{"duplicates":[]any{},"stale":map[string]any{"count":2,"ids":[]string{"x","y"}}}}}}
	data, err := json.Marshal(record)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir,"agenda.json"), data, 0600); err != nil { t.Fatal(err) }
	fake := filepath.Join(dir,"fake")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n[ \"$*\" = 'sprint agenda --json' ] || exit 2\ncat \"$PLAN_FIXTURE\"\n"), 0700); err != nil { t.Fatal(err) }
	script, err := filepath.Abs("planning.bsh")
	if err != nil { t.Fatal(err) }
	return script, append(os.Environ(), "PLAN_BASHY_BIN="+fake,"PLAN_FIXTURE="+filepath.Join(dir,"agenda.json"))
}

func run(t *testing.T, script string, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("bashy", append([]string{"--bashsharp",script},args...)...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil { t.Fatalf("%v: %v: %s", args, err, out) }
	return string(out)
}

func TestAgendaOrdersItemsAndGroupsBacklog(t *testing.T) {
	script, env := fixture(t,3)
	out := run(t,script,env,"agenda")
	for _, want := range []string{"Needs you: 3, RED: Red item", "bashy sprint show r", "by_source: feedback 2, person 3", "Stale: 2"} {
		if !strings.Contains(out,want) { t.Fatalf("missing %q: %s",want,out) }
	}
	if !(strings.Index(out,"Red item —") < strings.Index(out,"Amber item —") && strings.Index(out,"Amber item —") < strings.Index(out,"Grey item —")) { t.Fatalf("wrong order: %s",out) }
}

func TestAgendaLimitsItems(t *testing.T) {
	script, env := fixture(t,12)
	out := run(t,script,env,"agenda")
	if strings.Count(out," — bashy ") != 10 || !strings.Contains(out,"and 2 more") { t.Fatalf("limit: %s",out) }
}

func TestAgendaJSONPassesSchema(t *testing.T) {
	script, env := fixture(t,3)
	var row struct { Result struct { Schema string `json:"schema"` } `json:"result"` }
	if err := json.Unmarshal([]byte(run(t,script,env,"agenda","--json")),&row); err != nil || row.Result.Schema != "bashy-sprint-agenda-v1" { t.Fatalf("schema=%q err=%v",row.Result.Schema,err) }
}

func TestGuideUsesVerifiedCommandsAndRequiresPerson(t *testing.T) {
	script, env := fixture(t,3)
	out := run(t,script,env,"guide")
	allowed := map[string]bool{"planning agenda":true,"approve show":true,"approve allow":true,"approve deny":true,"sprint show":true,"sprint comment":true,"sprint end":true,"sprint supersede":true,"sprint new":true,"sprint add":true,"todo show":true,"todo edit":true,"todo done":true}
	for _, pair := range regexp.MustCompile(`bashy ([a-z]+ [a-z]+)`).FindAllStringSubmatch(out,-1) { if !allowed[pair[1]] { t.Fatalf("unverified command %s",pair[1]) } }
	for _, phrase := range []string{"Never dispatch a worker", "start a sprint", "answer an approval unless the person said so in this session for that item"} { if !strings.Contains(out,phrase) { t.Fatalf("missing rule %q",phrase) } }
}
