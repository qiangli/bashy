package mcpcard

import (
	"reflect"
	"testing"
)

func TestFromStream(t *testing.T) {
	const single = `{"single":[{"value":42}]}`
	want, err := FromJSON("one", []byte(single))
	if err != nil {
		t.Fatal(err)
	}
	if got := FromStream("one", []byte(single), []string{"cmd"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("single value changed: %+v", got)
	}
	got := FromStream("mixed", []byte("{\n \"a\": 1\n}\nplain\n{bad json}\n[2,3] {\"b\":true}"), []string{"one"})
	if len(got.Blocks) != 4 || got.Blocks[0].Title != "a" || got.Blocks[1].Title != "Section 2" ||
		got.Blocks[1].Blocks[0].Text != "plain\n{bad json}" || got.Blocks[2].Title != "Section 3" || got.Blocks[3].Title != "b" {
		t.Fatalf("mixed values: %+v", got)
	}
	for _, raw := range []string{"plain\nmore", "{bad", "123ms", ""} {
		v := FromStream("text", []byte(raw), nil)
		if len(v.Blocks) != 1 || v.Blocks[0].Type != BlockText || v.Blocks[0].Text != raw {
			t.Errorf("text %q became %+v", raw, v)
		}
	}
}

func TestFromStreamGraphAndFollowingCommands(t *testing.T) {
	const graph = `{"t":"header","schema_version":"bashy-graph-v1","source":"sprint:*"}
{"t":"node","type":"sprint-card","attrs":{"title":"Sample"}}
{"t":"edge","src":"a","dst":"b"}
`
	const rest = `{
  "apps": []
}
{
  "gpus": [{"name":"Sample GPU"}]
}`
	for _, cursor := range []string{"", "{\"t\":\"cursor\",\"cursor\":{}}\n"} {
		v := FromStream("Script", []byte(graph+cursor+rest), []string{"sprint board", "shape status", "resource system"})
		if len(v.Blocks) != 3 || v.Blocks[0].Title != "sprint board" || v.Blocks[0].Blocks[0].Title != "sprint-card" ||
			v.Blocks[1].Title != "shape status" || v.Blocks[1].Blocks[0].Title != "apps" ||
			v.Blocks[2].Title != "resource system" || v.Blocks[2].Blocks[0].Title != "gpus" {
			t.Fatalf("graph consumed neighboring data: %+v", v)
		}
	}
}
