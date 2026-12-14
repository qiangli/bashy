package mcpcard

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ViewSchema identifies the data-only view document.
const ViewSchema = "dhnt.view/v1"

// View is a document that can be drawn by different renderers.
type View struct {
	Schema string  `json:"schema"`
	Title  string  `json:"title,omitempty"`
	Blocks []Block `json:"blocks"`
}

// BlockType identifies the payload a block carries.
type BlockType string

const (
	BlockFields  BlockType = "fields"
	BlockTable   BlockType = "table"
	BlockList    BlockType = "list"
	BlockText    BlockType = "text"
	BlockGauge   BlockType = "gauge"
	BlockDiff    BlockType = "diff"
	BlockActions BlockType = "actions"
	BlockSection BlockType = "section"
)

// Block carries the payload selected by Type. Sections contain child blocks.
type Block struct {
	Type    BlockType      `json:"type"`
	Fields  []Field        `json:"fields,omitempty"`
	Columns []string       `json:"columns,omitempty"`
	Rows    [][]string     `json:"rows,omitempty"`
	Items   []string       `json:"items,omitempty"`
	Text    string         `json:"text,omitempty"`
	Gauge   map[string]any `json:"gauge,omitempty"` // Original reading; Text is its plain fallback.
	Diff    string         `json:"diff,omitempty"`
	Actions []ViewAction   `json:"actions,omitempty"`
	Title   string         `json:"title,omitempty"`
	Blocks  []Block        `json:"blocks,omitempty"`
}

// ViewAction describes a CLI invocation for a renderer to offer.
type ViewAction struct {
	Label   string `json:"label"`
	Command string `json:"command"`
}

// Text renders all block payloads as plain text.
func (v View) Text() string {
	var out strings.Builder
	if v.Title != "" {
		fmt.Fprintln(&out, inline(v.Title))
	}
	writeBlocks(&out, v.Blocks, "")
	return out.String()
}

func writeBlocks(out *strings.Builder, blocks []Block, indent string) {
	for _, block := range blocks {
		switch block.Type {
		case BlockFields:
			for _, field := range block.Fields {
				fmt.Fprintf(out, "%s%s:", indent, inline(field.Label))
				if field.Value != "" {
					fmt.Fprintf(out, " %s", inline(field.Value))
				}
				out.WriteByte('\n')
			}
			if len(block.Fields) == 0 {
				fmt.Fprintln(out, indent+"{}")
			}
		case BlockTable:
			writeTable(out, block, indent)
		case BlockList:
			for _, item := range block.Items {
				fmt.Fprint(out, indent+"-")
				if item != "" {
					fmt.Fprintf(out, " %s", inline(item))
				}
				out.WriteByte('\n')
			}
			if len(block.Items) == 0 {
				fmt.Fprintln(out, indent+"[]")
			}
		case BlockText, BlockGauge:
			writeLines(out, block.Text, indent)
		case BlockDiff:
			fmt.Fprintln(out, indent+"Diff:")
			writeLines(out, block.Diff, indent)
		case BlockActions:
			for _, action := range block.Actions {
				fmt.Fprintf(out, "%sAction %s: %s\n", indent, inline(action.Label), inline(action.Command))
			}
		case BlockSection:
			fmt.Fprintln(out, indent+inline(block.Title)+":")
			writeBlocks(out, block.Blocks, indent+"  ")
		}
	}
}

func writeTable(out *strings.Builder, block Block, indent string) {
	if len(block.Columns) == 0 {
		for range block.Rows {
			fmt.Fprintln(out, indent+"{}")
		}
		return
	}

	rows := make([][]string, 0, len(block.Rows)+1)
	rows = append(rows, block.Columns)
	rows = append(rows, block.Rows...)
	widths := make([]int, len(block.Columns))
	for _, row := range rows {
		for i, cell := range row {
			if i < len(widths) {
				widths[i] = max(widths[i], utf8.RuneCountInString(inline(cell)))
			}
		}
	}
	for _, row := range rows {
		out.WriteString(indent)
		end := len(row)
		for end > 0 && row[end-1] == "" {
			end--
		}
		for i, cell := range row[:end] {
			if i > 0 {
				out.WriteString("  ")
			}
			if i+1 < end && i < len(widths) {
				fmt.Fprintf(out, "%-*s", widths[i], inline(cell))
			} else {
				out.WriteString(inline(cell))
			}
		}
		out.WriteByte('\n')
	}
}

func writeLines(out *strings.Builder, value, indent string) {
	lines := strings.Split(value, "\n")
	for i, line := range lines {
		if i == len(lines)-1 && line == "" && i > 0 {
			break
		}
		fmt.Fprintln(out, indent+inline(line))
	}
}

// inline escapes control characters so payload data cannot change the layout
// or emit terminal control sequences.
func inline(value string) string {
	if strings.IndexFunc(value, unicode.IsControl) < 0 {
		return value
	}
	var out strings.Builder
	for _, r := range value {
		if unicode.IsControl(r) {
			quoted := strconv.QuoteRune(r)
			out.WriteString(quoted[1 : len(quoted)-1])
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}
