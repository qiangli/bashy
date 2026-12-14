package agentos

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/qiangli/bashy/internal/mcpcard"
)

const uiReceiptLimit = 512 // UTF-8 bytes, including the final newline

func uiReceipt(location string, view mcpcard.View) string {
	var out strings.Builder
	out.WriteString(receiptLine(location, 384))
	out.WriteByte('\n')
	add := func(title string, rows int) bool {
		unit := "rows"
		if rows == 1 {
			unit = "row"
		}
		line := fmt.Sprintf("%s (%d %s)\n", receiptLine(title, 96), rows, unit)
		if out.Len()+len(line)+len("…\n") > uiReceiptLimit {
			out.WriteString("…\n")
			return false
		}
		out.WriteString(line)
		return true
	}
	sections := false
	for _, b := range view.Blocks {
		if b.Type == mcpcard.BlockSection {
			sections = true
			if !add(b.Title, uiRowCount(b.Blocks)) {
				break
			}
		}
	}
	if !sections {
		add(view.Title, uiRowCount(view.Blocks))
	}
	return out.String()
}

// A title can come from an untrusted JSON key. Keep it on one line and
// truncate on rune boundaries without copying the full key into the receipt.
func receiptLine(s string, limit int) string {
	if len(s) > limit {
		end := limit - len("…")
		for !utf8.RuneStart(s[end]) && end > 0 {
			end--
		}
		s = s[:end] + "…"
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, s)
}

func uiRowCount(blocks []mcpcard.Block) int {
	n := 0
	for _, b := range blocks {
		switch b.Type {
		case mcpcard.BlockTable:
			n += len(b.Rows)
		case mcpcard.BlockFields:
			n += len(b.Fields)
		case mcpcard.BlockList:
			n += len(b.Items)
		case mcpcard.BlockSection:
			n += uiRowCount(b.Blocks)
		case mcpcard.BlockText:
			if b.Text != "" {
				n += 1 + strings.Count(strings.TrimSuffix(b.Text, "\n"), "\n")
			}
		}
	}
	return n
}
