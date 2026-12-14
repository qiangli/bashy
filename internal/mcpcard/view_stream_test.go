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
