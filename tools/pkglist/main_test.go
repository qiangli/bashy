package main

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"strings"
	"testing"
)

// buildHeader encodes entries the way rpm stores a header: intro, index, data.
func buildHeader(tags map[uint32]any) []byte {
	var index, data bytes.Buffer
	for _, tag := range []uint32{tagDirIndexes, tagBasenames, tagDirNames} {
		v, ok := tags[tag]
		if !ok {
			continue
		}
		var typ, count uint32
		offset := uint32(data.Len())
		switch v := v.(type) {
		case []uint32:
			for data.Len()%4 != 0 {
				data.WriteByte(0)
			}
			offset = uint32(data.Len())
			typ, count = typeInt32, uint32(len(v))
			for _, n := range v {
				binary.Write(&data, binary.BigEndian, n)
			}
		case []string:
			typ, count = typeStringArray, uint32(len(v))
			for _, s := range v {
				data.WriteString(s)
				data.WriteByte(0)
			}
		}
		binary.Write(&index, binary.BigEndian, [4]uint32{tag, typ, offset, count})
	}
	var out bytes.Buffer
	out.Write([]byte{0x8e, 0xad, 0xe8, 0x01, 0, 0, 0, 0})
	binary.Write(&out, binary.BigEndian, uint32(index.Len()/16))
	binary.Write(&out, binary.BigEndian, uint32(data.Len()))
	out.Write(index.Bytes())
	out.Write(data.Bytes())
	return out.Bytes()
}

func TestListReadsTheFileListFromTheHeader(t *testing.T) {
	var pkg bytes.Buffer
	lead := make([]byte, 96)
	copy(lead, []byte{0xed, 0xab, 0xee, 0xdb})
	pkg.Write(lead)
	sig := buildHeader(map[uint32]any{tagBasenames: []string{"x"}}) // 16+16+2 = 34 bytes: padded to 40
	pkg.Write(sig)
	for pkg.Len()%8 != 0 {
		pkg.WriteByte(0)
	}
	pkg.Write(buildHeader(map[uint32]any{
		tagDirNames:   []string{"/usr/bin/", "/usr/lib/bashy/bin/"},
		tagBasenames:  []string{"bashy", "bashy", "sh"},
		tagDirIndexes: []uint32{0, 1, 1},
	}))
	pkg.WriteString("payload is never read")
	got, err := List(&pkg)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/usr/bin/bashy", "/usr/lib/bashy/bin/bashy", "/usr/lib/bashy/bin/sh"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("List = %q, want %q", got, want)
	}
}

func TestListRefusesWhatIsNotAnRPM(t *testing.T) {
	if _, err := List(strings.NewReader(strings.Repeat("x", 200))); err == nil || !strings.Contains(err.Error(), "not an rpm") {
		t.Fatalf("err = %v, want a not-an-rpm refusal", err)
	}
}
