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
	view := View{Schema: ViewSchema, Title: title, Blocks: []Block{}}
	if header, ok := value.(object); ok && header.get("t") == "header" && header.get("schema_version") == "bashy-graph-v1" {
		var types []string
		groups := make(map[string][]any)
		for index := 1; ; index++ {
			err := input.Decode(&message)
			if err == io.EOF {
				for _, kind := range types {
					view.Blocks = append(view.Blocks, Block{Type: BlockSection, Title: kind, Blocks: arrayBlocks(groups[kind])})
				}
				return view, nil
			}
			if err != nil {
				return View{}, invalidViewJSON(err)
			}
			record, ok := decodeViewValue(message).(object)
			if !ok {
				return View{}, invalidViewJSON(fmt.Errorf("graph record %d is not an object", index))
			}
			kind, _ := record.get("type").(string)
			attrs, _ := record.get("attrs").(object)
			if record.get("t") != "node" || kind == "" || len(attrs) == 0 {
				continue
			}
			for i, attr := range attrs {
				if items, ok := attr.value.([]any); ok && !hasContainers(items) {
					var values []string
					for _, item := range items {
						values = append(values, scalar(item))
					}
					attrs[i].value = strings.Join(values, ", ")
				}
			}
			if _, exists := groups[kind]; !exists {
				types = append(types, kind)
			}
			groups[kind] = append(groups[kind], attrs)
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
	if entries.get("schema") == "bashy-gauges-v1" {
		if gauges, ok := entries.get("gauges").([]any); ok {
			return arrayBlocks(gauges)
		}
	}
	if block, ok := gaugeBlock(entries); ok {
		return []Block{block}
	}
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
			if value == "" {
				continue
			}
			if strings.ContainsRune(value, '\n') || utf8.RuneCountInString(value) > maxFieldRunes {
				flushFields()
				blocks = append(blocks, section(entry.key, value))
			} else {
				fields = append(fields, Field{Label: entry.key, Value: value})
			}
		case nil:
			continue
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

// Keep the record for graphical surfaces. Only use the gauge projection
// when the tool supplies a reading, including an explicitly unknown value.
func gaugeBlock(record object) (Block, bool) {
	for _, key := range []string{"cue", "id", "label", "level", "detail", "command"} {
		if s, _ := record.get(key).(string); s == "" {
			return Block{}, false
		}
	}
	g := make(map[string]any, len(record))
	for _, entry := range record {
		g[entry.key] = entry.value
	}
	value, ok := g["value"]
	if !ok {
		return Block{}, false
	}
	reading := "—"
	if value != nil {
		unit, _ := g["unit"].(string)
		if unit != "" && unit != "%" {
			unit = " " + unit
		}
		reading = scalar(value) + unit
		if unit == "%" {
			if n, err := strconv.ParseFloat(scalar(value), 64); err == nil {
				reading = strings.TrimSuffix(strconv.FormatFloat(n, 'f', 1, 64), ".0") + unit
			}
		}
	}
	text := fmt.Sprintf("%s: %s [%s]", g["label"], reading, g["level"])
	if note, _ := g["text"].(string); note != "" {
		text += " " + note
	}
	return Block{Type: BlockGauge, Gauge: g, Text: inline(text + " · " + scalar(g["command"]))}, true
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
		var gauges []Block
		for _, item := range items {
			block, ok := gaugeBlock(item.(object))
			if !ok {
				break
			}
			gauges = append(gauges, block)
		}
		if len(gauges) == len(items) {
			return gauges
		}
		if blocks := recordSections(items); blocks != nil {
			return blocks
		}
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

func hasContainers(items []any) bool {
	for _, item := range items {
		switch item.(type) {
		case object, []any:
			return true
		}
	}
	return false
}

func records(items []any) bool {
	for _, item := range items {
		if _, ok := item.(object); !ok {
			return false
		}
	}
	return true
}

func recordSections(items []any) []Block {
	recordLists := make(map[string]bool)
	for _, item := range items {
		for _, entry := range item.(object) {
			if list, ok := entry.value.([]any); ok && len(list) > 0 && records(list) {
				recordLists[entry.key] = true
			}
		}
	}
	if len(recordLists) == 0 {
		return nil
	}
	sections := make([]Block, 0, len(items))
	for i, item := range items {
		record := item.(object)
		title := strconv.Itoa(i + 1)
		for _, entry := range record {
			if value, ok := entry.value.(string); ok && value != "" {
				title = scalar(value)
				break
			}
		}
	titleField:
		for _, key := range []string{"title", "name", "id"} {
			switch value := record.get(key).(type) {
			case string, bool, json.Number:
				if text := scalar(value); text != "" {
					title = text
					break titleField
				}
			}
		}
		var fields []Field
		var children []Block
		for _, entry := range record {
			switch value := entry.value.(type) {
			case []any:
				if recordLists[entry.key] && records(value) {
					children = append(children, Block{Type: BlockSection, Title: entry.key, Blocks: []Block{tableFor(value)}})
				} else {
					children = append(children, section(entry.key, value))
				}
			case object:
				children = append(children, section(entry.key, value))
			case nil:
			default:
				if text := scalar(value); text != "" {
					fields = append(fields, Field{Label: entry.key, Value: text})
				}
			}
		}
		if len(fields) > 0 {
			children = append([]Block{{Type: BlockFields, Fields: fields}}, children...)
		}
		sections = append(sections, Block{Type: BlockSection, Title: title, Blocks: children})
	}
	return sections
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
	// Compact the columns and rows together, retaining first-seen order.
	kept := 0
	for i, column := range table.Columns {
		empty := true
		for _, row := range table.Rows {
			if row[i] != "" {
				empty = false
				break
			}
		}
		if !empty {
			table.Columns[kept] = column
			for _, row := range table.Rows {
				row[kept] = row[i]
			}
			kept++
		}
	}
	table.Columns = table.Columns[:kept]
	for i, row := range table.Rows {
		table.Rows[i] = row[:kept]
	}
	return table
}

func cellText(value any) string {
	switch value := value.(type) {
	case nil:
		return ""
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
