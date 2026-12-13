package mcpcard

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

// FromJSON builds a view from a JSON value, a bashy envelope, or a graph
// stream. It preserves the order in which object keys first appear.
func FromJSON(title string, raw []byte) (View, error) {
	input := json.NewDecoder(bytes.NewReader(raw))
	var message json.RawMessage
	if err := input.Decode(&message); err != nil {
		return View{}, invalidViewJSON(err)
	}
	value := decodeViewValue(message)
	view := View{Schema: ViewSchema, Title: title}
	if header, ok := value.(object); ok && header.get("t") == "header" && header.get("schema_version") == "bashy-graph-v1" {
		view.Blocks = blocksFor(value)
		for index := 1; ; index++ {
			err := input.Decode(&message)
			if err == io.EOF {
				return view, nil
			}
			if err != nil {
				return View{}, invalidViewJSON(err)
			}
			record, ok := decodeViewValue(message).(object)
			if !ok {
				return View{}, invalidViewJSON(fmt.Errorf("graph record %d is not an object", index))
			}
			view.Blocks = append(view.Blocks, section("Record "+strconv.Itoa(index), record))
		}
	}

	switch err := input.Decode(&message); err {
	case io.EOF:
	case nil:
		return View{}, invalidViewJSON(fmt.Errorf("unexpected second JSON value"))
	default:
		return View{}, invalidViewJSON(err)
	}
	if root, ok := value.(object); ok {
		if payload, name, wrapped := envelopeData(root); wrapped {
			value = payload
			if title == "" {
				view.Title = name
			}
		}
	}
	view.Blocks = blocksFor(value)
	return view, nil
}

func invalidViewJSON(err error) error {
	return fmt.Errorf("view: invalid JSON output (%w). Run the tool with --json and check its output", err)
}

func envelopeData(root object) (any, string, bool) {
	version, _ := root.get("schema_version").(string)
	if version != "" {
		if kind, _ := root.get("kind").(string); kind != "" {
			for _, entry := range root {
				if entry.key == "data" {
					return entry.value, kind, true
				}
			}
		}
	}
	if version == "loom-v2" {
		command, _ := root.get("command").(string)
		if command != "" {
			for _, entry := range root {
				if entry.key == "result" {
					return entry.value, command, true
				}
			}
		}
	}
	return nil, "", false
}

type member struct {
	key   string
	value any
}

type object []member

func (o object) get(key string) any {
	for _, entry := range o {
		if entry.key == key {
			return entry.value
		}
	}
	return nil
}

func decodeViewValue(raw json.RawMessage) any {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	return readValue(decoder)
}

// The outer decoder has already validated the complete JSON value.
func readValue(decoder *json.Decoder) any {
	token, _ := decoder.Token()
	switch token {
	case json.Delim('{'):
		var entries object
		for decoder.More() {
			key, _ := decoder.Token()
			entries = append(entries, member{key.(string), readValue(decoder)})
		}
		_, _ = decoder.Token()
		return entries
	case json.Delim('['):
		var items []any
		for decoder.More() {
			items = append(items, readValue(decoder))
		}
		_, _ = decoder.Token()
		return items
	default:
		return token
	}
}

func blocksFor(value any) []Block {
	switch value := value.(type) {
	case object:
		return objectBlocks(value)
	case []any:
		return arrayBlocks(value)
	default:
		return []Block{{Type: BlockText, Text: scalar(value)}}
	}
}

func section(title string, value any) Block {
	return Block{Type: BlockSection, Title: title, Blocks: blocksFor(value)}
}

func objectBlocks(entries object) []Block {
	var blocks []Block
	var fields []Field
	flushFields := func() {
		if len(fields) > 0 {
			blocks = append(blocks, Block{Type: BlockFields, Fields: fields})
			fields = nil
		}
	}
	for _, entry := range entries {
		switch value := entry.value.(type) {
		case object, []any:
			flushFields()
			blocks = append(blocks, section(entry.key, value))
		case string:
			const maxFieldRunes = 120
			if strings.ContainsRune(value, '\n') || utf8.RuneCountInString(value) > maxFieldRunes {
				flushFields()
				blocks = append(blocks, section(entry.key, value))
			} else {
				fields = append(fields, Field{Label: entry.key, Value: value})
			}
		default:
			fields = append(fields, Field{Label: entry.key, Value: scalar(value)})
		}
	}
	flushFields()
	if len(blocks) == 0 {
		blocks = append(blocks, Block{Type: BlockFields})
	}
	return blocks
}

func arrayBlocks(items []any) []Block {
	allObjects := len(items) > 0
	allScalars := true
	for _, item := range items {
		switch item.(type) {
		case object:
			allScalars = false
		case []any:
			allScalars, allObjects = false, false
		default:
			allObjects = false
		}
	}
	switch {
	case allObjects:
		return []Block{tableFor(items)}
	case allScalars:
		list := Block{Type: BlockList}
		for _, item := range items {
			list.Items = append(list.Items, scalar(item))
		}
		return []Block{list}
	default:
		blocks := make([]Block, 0, len(items))
		for i, item := range items {
			blocks = append(blocks, section(strconv.Itoa(i+1), item))
		}
		return blocks
	}
}

func tableFor(items []any) Block {
	table := Block{Type: BlockTable}
	columnIndex := make(map[string]int)
	for _, item := range items {
		for _, entry := range item.(object) {
			if _, exists := columnIndex[entry.key]; !exists {
				columnIndex[entry.key] = len(table.Columns)
				table.Columns = append(table.Columns, entry.key)
			}
		}
	}
	for _, item := range items {
		row := make([]string, len(table.Columns))
		for _, entry := range item.(object) {
			row[columnIndex[entry.key]] = cellText(entry.value)
		}
		table.Rows = append(table.Rows, row)
	}
	return table
}

func cellText(value any) string {
	switch value := value.(type) {
	case object:
		return fmt.Sprintf("{%d fields}", len(value))
	case []any:
		return fmt.Sprintf("[%d items]", len(value))
	default:
		return scalar(value)
	}
}

func scalar(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case nil:
		return "null"
	default:
		return fmt.Sprint(value)
	}
}
