package mcpcard

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// FromStream renders successive JSON values and ordinary output in order.
// Recover at the next line after malformed JSON, keeping adjacent text together.
func FromStream(title string, raw []byte, commands []string) View {
	view := View{Schema: ViewSchema, Title: title}
	var plain []byte
	flush := func() {
		if len(plain) != 0 {
			view.Blocks = append(view.Blocks, Block{Type: BlockSection, Blocks: []Block{{Type: BlockText, Text: string(bytes.TrimSuffix(plain, []byte("\n")))}}})
			plain = nil
		}
	}
	for len(raw) > 0 {
		input := json.NewDecoder(bytes.NewReader(raw))
		var value json.RawMessage
		if err := input.Decode(&value); err == nil {
			end := input.InputOffset()
			var obj object
			if value[0] == '{' {
				obj, _ = decodeViewValue(value).(object)
				if obj.get("t") == "header" && obj.get("schema_version") == "bashy-graph-v1" {
					end = graphStreamEnd(input)
					value = raw[:end]
				}
			}
			rest := raw[end:]
			if len(rest) == 0 || bytes.IndexByte([]byte(" \t\n\r{["), rest[0]) >= 0 {
				flush()
				part, _ := FromJSON("", value)
				if part.Title == "" && len(obj) > 0 {
					part.Title = obj[0].key
				}
				view.Blocks = append(view.Blocks, Block{Type: BlockSection, Title: part.Title, Blocks: part.Blocks})
				raw = bytes.TrimLeft(rest, " \t\r\n")
				continue
			}
		}
		line, rest, found := bytes.Cut(raw, []byte("\n"))
		plain = append(plain, line...)
		if found {
			plain = append(plain, '\n')
		}
		raw = rest
	}
	flush()
	switch len(view.Blocks) {
	case 0:
		view.Blocks = []Block{{Type: BlockText}}
	case 1:
		view.Blocks = view.Blocks[0].Blocks
	default:
		for i := range view.Blocks {
			b := &view.Blocks[i]
			if len(commands) == len(view.Blocks) && commands[i] != "" {
				b.Title = commands[i]
			}
			if b.Title == "" {
				b.Title = fmt.Sprintf("Section %d", i+1)
			}
		}
	}
	return view
}

// FromJSON reads graph records to EOF. Bound its input to this graph so
// subsequent commands' JSON is not silently treated as graph metadata.
func graphStreamEnd(input *json.Decoder) int64 {
	end := input.InputOffset()
	for {
		var record struct {
			Type string `json:"t"`
		}
		if input.Decode(&record) != nil {
			return end
		}
		switch record.Type {
		case "node", "edge":
			end = input.InputOffset()
		case "cursor":
			return input.InputOffset()
		default:
			return end
		}
	}
}
