package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/qiangli/bashy/internal/mcpcard"
)

func TestUIReceiptSizeAndPage(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)
	for _, surface := range []string{"web", "mobile", "desktop"} {
		for _, n := range []int{2, 4096} {
			rows := make([]map[string]int, n)
			for i := range rows {
				rows[i] = map[string]int{"privateValue": i}
			}
			raw, err := json.Marshal(rows)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			run := func([]string) (string, error) {
				calls++
				return string(raw) + "\nprivate note", nil
			}
			args := []string{"--surface=" + surface, "-c", "sprint board --json; shape status --all --json"}
			if n == 2 {
				args = append(args, "-o", filepath.Join(dir, "page.html"))
			}
			var out, stderr bytes.Buffer
			code := dispatchUIRender(context.Background(), args, nil, run, &out, &stderr)
			if code != 0 || calls != 1 || out.Len() > 512 || strings.Contains(out.String(), "private") {
				t.Fatalf("%s %d: exit %d, calls %d, receipt %.512q, error %s", surface, n, code, calls, out.String(), &stderr)
			}
			path, summary, _ := strings.Cut(out.String(), "\n")
			want := fmt.Sprintf("sprint board (%d rows)\nshape status (1 row)\n", n)
			if summary != want {
				t.Fatalf("receipt %q, want %q", summary, want)
			}
			page, err := os.ReadFile(path)
			if err != nil || !bytes.Contains(page, []byte("private note")) || bytes.Count(page, []byte("<tr>")) < n {
				t.Fatalf("%s %d: page %q missing data (%d bytes), %v", surface, n, path, len(page), err)
			}
		}
	}
}

func TestUIReceiptBoundsTitles(t *testing.T) {
	label := strings.Repeat("日\n本", 300)
	v := mcpcard.View{Blocks: make([]mcpcard.Block, 300)}
	for i := range v.Blocks {
		v.Blocks[i] = mcpcard.Block{Type: mcpcard.BlockSection, Title: label}
	}
	got := uiReceipt(strings.Repeat("界", 500), v)
	if len(got) > 512 || !utf8.ValidString(got) || !strings.HasSuffix(got, "…\n") || strings.Count(got, "\n") != 3 {
		t.Fatalf("receipt (%d bytes) = %q", len(got), got)
	}
}
