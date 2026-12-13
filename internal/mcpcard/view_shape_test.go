package mcpcard

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestViewShape(t *testing.T) {
	const data = `{"b":2,"a":1,"c":3,"first":{"rows":[{"b":20,"a":10,"c":30},{"b":200,"a":100,"c":300}],"drop":[9]},"second":[1],"third":[2]}`
	input, err := FromJSON("Original", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	runJSON := func(v View) string {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	original := runJSON(input)
	title := "Replacement"
	emptyTitle := ""
	one, zero := uint(1), uint(0)
	sections := []string{"second", "first", "rows", "second", "missing"}
	noSections := []string{}
	cases := []struct {
		name  string
		shape ViewShape
		check func(View) bool
	}{
		{"title", ViewShape{Title: &title}, func(v View) bool { return v.Title == title }},
		{"empty title", ViewShape{Title: &emptyTitle}, func(v View) bool { return v.Title == "" }},
		{"hide", ViewShape{Hide: []string{"b"}}, func(v View) bool {
			table := v.Blocks[1].Blocks[0].Blocks[0]
			return reflect.DeepEqual(v.Blocks[0].Fields, []Field{{Label: "a", Value: "1"}, {Label: "c", Value: "3"}}) &&
				reflect.DeepEqual(table.Columns, []string{"a", "c"}) &&
				reflect.DeepEqual(table.Rows, [][]string{{"10", "30"}, {"100", "300"}})
		}},
		{"order", ViewShape{Order: []string{"missing", "c", "a", "c"}}, func(v View) bool {
			table := v.Blocks[1].Blocks[0].Blocks[0]
			return reflect.DeepEqual(v.Blocks[0].Fields, []Field{{Label: "c", Value: "3"}, {Label: "a", Value: "1"}, {Label: "b", Value: "2"}}) &&
				reflect.DeepEqual(table.Columns, []string{"c", "a", "b"}) &&
				reflect.DeepEqual(table.Rows, [][]string{{"30", "10", "20"}, {"300", "100", "200"}})
		}},
		{"rename", ViewShape{Rename: map[string]string{"b": "B", "a": "b"}}, func(v View) bool {
			table := v.Blocks[1].Blocks[0].Blocks[0]
			return v.Blocks[0].Fields[0].Label == "B" && v.Blocks[0].Fields[1].Label == "b" &&
				reflect.DeepEqual(table.Columns, []string{"B", "b", "c"}) &&
				reflect.DeepEqual(table.Rows, input.Blocks[1].Blocks[0].Blocks[0].Rows)
		}},
		{"limit", ViewShape{Limit: &one}, func(v View) bool {
			return reflect.DeepEqual(v.Blocks[1].Blocks[0].Blocks[0].Rows, [][]string{{"20", "10", "30"}})
		}},
		{"zero limit", ViewShape{Limit: &zero}, func(v View) bool {
			return len(v.Blocks[1].Blocks[0].Blocks[0].Rows) == 0 && len(v.Blocks[0].Fields) == 3
		}},
		{"sections", ViewShape{Sections: &sections}, func(v View) bool {
			return len(v.Blocks) == 3 && len(v.Blocks[0].Fields) == 3 &&
				v.Blocks[1].Title == "second" && v.Blocks[2].Title == "first" &&
				len(v.Blocks[2].Blocks) == 1 && v.Blocks[2].Blocks[0].Title == "rows"
		}},
		{"empty sections", ViewShape{Sections: &noSections}, func(v View) bool {
			return len(v.Blocks) == 1 && v.Blocks[0].Type == BlockFields
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.shape.Apply(input)
			if !tc.check(got) {
				t.Fatalf("unexpected view: %s", runJSON(got))
			}
			if got.Schema != ViewSchema || runJSON(input) != original {
				t.Fatal("shape changed the schema or mutated its input")
			}
		})
	}
}
