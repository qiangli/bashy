package mcpcard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestFromJSON(t *testing.T) {
	long := strings.Repeat("é", 121)
	cases := []struct {
		name string
		raw  string
		want []Block
	}{
		{
			name: "fields preserve key order and scalar values",
			raw:  `{"z":9007199254740993,"b":false,"nil":null,"a":"<literal>","":""}`,
			want: []Block{{Type: BlockFields, Fields: []Field{
				{"z", "9007199254740993"}, {"b", "false"}, {"nil", "null"}, {"a", "<literal>"}, {"", ""},
			}}},
		},
		{
			name: "table unions columns in first-seen order and summarizes containers",
			raw:  `[{"z":"one","b":[1,2]},{"a":{"x":1},"z":"two","b":null}]`,
			want: []Block{{
				Type: BlockTable, Columns: []string{"z", "b", "a"},
				Rows: [][]string{{"one", "[2 items]", ""}, {"two", "null", "{1 fields}"}},
			}},
		},
		{
			name: "scalar list",
			raw:  `["open",true,42,null,""]`,
			want: []Block{{Type: BlockList, Items: []string{"open", "true", "42", "null", ""}}},
		},
		{
			name: "nested object section between fields",
			raw:  `{"before":1,"nested":{"depth":2},"after":3}`,
			want: []Block{
				{Type: BlockFields, Fields: []Field{{"before", "1"}}},
				{Type: BlockSection, Title: "nested", Blocks: []Block{{Type: BlockFields, Fields: []Field{{"depth", "2"}}}}},
				{Type: BlockFields, Fields: []Field{{"after", "3"}}},
			},
		},
		{
			name: "long and multiline strings become text",
			raw:  `{"long":"` + long + `","log":"one\ntwo"}`,
			want: []Block{
				{Type: BlockSection, Title: "long", Blocks: []Block{{Type: BlockText, Text: long}}},
				{Type: BlockSection, Title: "log", Blocks: []Block{{Type: BlockText, Text: "one\ntwo"}}},
			},
		},
		{
			name: "root scalar becomes text",
			raw:  `1e1000`,
			want: []Block{{Type: BlockText, Text: "1e1000"}},
		},
		{
			name: "empty containers",
			raw:  `{"records":[],"settings":{}}`,
			want: []Block{
				{Type: BlockSection, Title: "records", Blocks: []Block{{Type: BlockList}}},
				{Type: BlockSection, Title: "settings", Blocks: []Block{{Type: BlockFields}}},
			},
		},
		{
			name: "mixed array retains nested content",
			raw:  `[true,{"a":1},[2]]`,
			want: []Block{
				{Type: BlockSection, Title: "1", Blocks: []Block{{Type: BlockText, Text: "true"}}},
				{Type: BlockSection, Title: "2", Blocks: []Block{{Type: BlockFields, Fields: []Field{{"a", "1"}}}}},
				{Type: BlockSection, Title: "3", Blocks: []Block{{Type: BlockList, Items: []string{"2"}}}},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mustView(t, "Report", []byte(tc.raw))
			want := View{Schema: "dhnt.view/v1", Title: "Report", Blocks: tc.want}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("view = %#v, want %#v", got, want)
			}
		})
	}
}

func TestViewEnvelope(t *testing.T) {
	for _, tc := range []struct {
		name, raw, title, want string
	}{
		{"kind and data", `{"schema_version":"tool-v1","kind":"report","data":{"ready":true},"meta":7}`, "", "report\nready: true\n"},
		{"explicit title", `{"schema_version":"tool-v1","kind":"report","data":null}`, "Override", "Override\nnull\n"},
		{"command and result", `{"schema_version":"loom-v2","command":"todo list","status":"ok","result":{"count":0}}`, "", "todo list\ncount: 0\n"},
		{"ordinary object", `{"kind":"report","data":null}`, "", "kind: report\ndata: null\n"},
		{"envelope without payload", `{"schema_version":"loom-v2","command":"report","status":"error","error":{"message":"unavailable"}}`, "", "schema_version: loom-v2\ncommand: report\nstatus: error\nerror:\n  message: unavailable\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := mustView(t, tc.title, []byte(tc.raw)).Text(); got != tc.want {
				t.Errorf("Text() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestViewInvalidJSON(t *testing.T) {
	for _, raw := range []string{"", "plain text", "{", "{} trailing", "true false", `{"t":"header","schema_version":"bashy-graph-v1"} {broken`} {
		t.Run(raw, func(t *testing.T) {
			_, err := FromJSON("", []byte(raw))
			if err == nil || !strings.Contains(err.Error(), "invalid JSON") ||
				!strings.Contains(err.Error(), "Run the tool with --json and check its output") {
				t.Errorf("FromJSON(%q) error = %v, want the cause and remedy", raw, err)
			}
		})
	}
}

func TestViewRoundTripAndText(t *testing.T) {
	view := mustView(t, "Report", []byte(`{"lines":[{"name":"é","code":"\u001b[31mred\nblue"},{"name":"Long","code":"done"}],"tags":["one","two"],"summary":"start\nfinish"}`))
	view.Blocks = append(view.Blocks,
		Block{Type: BlockDiff, Diff: "-old\n+new\n"},
		Block{Type: BlockActions, Actions: []ViewAction{{Label: "Review", Command: "bashy todo list"}}},
	)
	wire, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	var decoded View
	if err := json.Unmarshal(wire, &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded, view) {
		t.Fatalf("decoded view = %#v, want %#v", decoded, view)
	}
	want := "Report\nlines:\n  name  code\n  é     \\x1b[31mred\\nblue\n  Long  done\n" +
		"tags:\n  - one\n  - two\nsummary:\n  start\n  finish\nDiff:\n-old\n+new\nAction Review: bashy todo list\n"
	if got := decoded.Text(); got != want {
		t.Errorf("Text() = %q, want %q", got, want)
	}
}

func TestViewGoldens(t *testing.T) {
	for _, fixture := range []struct{ name, ext, title string }{
		{"sprint-board", ".json", ""},
		{"meet-list", ".jsonl", "meet list"},
		{"shape-status", ".json", "shape status notes"},
		{"todo-list", ".json", ""},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			base := filepath.Join("testdata", fixture.name)
			raw, err := os.ReadFile(base + fixture.ext)
			if err != nil {
				t.Fatal(err)
			}
			got := mustView(t, fixture.title, raw).Text()
			want, err := os.ReadFile(base + ".golden")
			if err != nil {
				t.Fatalf("%v\nRendered output:\n%s", err, got)
			}
			if got != string(want) {
				t.Errorf("Text() =\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

func mustView(t *testing.T, title string, raw []byte) View {
	t.Helper()
	view, err := FromJSON(title, raw)
	if err != nil {
		t.Fatal(err)
	}
	return view
}
