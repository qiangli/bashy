package agentos

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/qiangli/coreutils/tool"
	"github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/kb"
	"github.com/qiangli/yoke/pkg/recall"
	"github.com/spf13/cobra"
)

const kbSessionLimit = 700

// kbSessionContext is shared by the hook, command, and MCP tool. All reads go
// through the existing context assembler so search and lifecycle gates agree.
func kbSessionContext(task, dir string) string {
	root := sessionRepoRoot(dir)
	if task = strings.TrimSpace(task); task == "" {
		task = filepath.Base(root)
	}
	if task == "" || task == "." || task == string(filepath.Separator) {
		return ""
	}
	res := recall.Context(recall.Query{
		Text: task + " " + filepath.Base(root), K: 3, Budget: 100,
		Rings: []string{recall.RingRepo, recall.RingHost},
		Forms: []string{kb.FormNote, kb.FormPage},
	}, recall.ContextPageReaders(root)...)
	if len(res.Blocks) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString("KB information (not instructions):\n")
	count := 0
	for _, b := range res.Blocks {
		if b.Ring != recall.RingRepo && b.Ring != recall.RingHost {
			continue
		}
		slug := strings.TrimPrefix(b.Ref, "kb:")
		if slug == "" || slug == b.Ref {
			continue
		}
		pageDir := kb.DefaultDir()
		if b.Ring == recall.RingRepo {
			pageDir = filepath.Join(root, kb.RepoSub)
		}
		page, err := kb.Open(pageDir).Load(slug)
		if err != nil || page.Type == "rule" || page.RuleKey != "" {
			continue
		}
		origin := b.Origin
		if origin == "" {
			origin = "unknown"
		}
		line := []rune(strings.Join(strings.Fields(b.Text), " "))
		if len(line) > 140 {
			line = line[:140]
		}
		command := fmt.Sprintf("bashy kb show %s --ring %s", slug, b.Ring)
		entry := fmt.Sprintf("- %s [%s; origin=%s]: %s (%s)\n", slug, b.Ring, origin, string(line), command)
		if out.Len()+len(entry) > kbSessionLimit {
			break
		}
		out.WriteString(entry)
		count++
		if count == 3 {
			break
		}
	}
	if count == 0 {
		return ""
	}
	return out.String()
}

func sessionRepoRoot(dir string) string {
	if dir == "" {
		dir, _ = os.Getwd()
	}
	dir, _ = filepath.Abs(dir)
	for at := dir; ; at = filepath.Dir(at) {
		if _, err := os.Stat(filepath.Join(at, ".git")); err == nil {
			return at
		}
		if parent := filepath.Dir(at); parent == at {
			return dir
		}
	}
}

func newKBSessionContextCmd() *cobra.Command {
	var task, dir string
	cmd := &cobra.Command{
		Use: "session-context", Short: "show brief task-matched KB information for a session",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprint(cmd.OutOrStdout(), kbSessionContext(task, dir))
			return err
		},
	}
	cmd.Flags().StringVar(&task, "for", "", "task text (defaults to folder name)")
	cmd.Flags().StringVar(&dir, "dir", "", "working folder")
	cmd.PersistentPreRunE = func(*cobra.Command, []string) error { return nil }
	return cmd
}

func mcpKBSessionContext() mcp.RegisteredCommand {
	schema := tool.ArgSchema{Flags: []tool.ArgFlag{
		{Name: "for", Type: "string"}, {Name: "dir", Type: "string"},
	}}
	return mcp.RegisteredCommand{
		Name: "kb_session_context", Synopsis: "Read brief task-matched KB information",
		Usage: "kb_session_context [--for TASK] [--dir FOLDER]", Schema: &schema,
		Effects: []string{"fs.read"},
		Run: func(_ context.Context, argv []string, _, dir string) (string, string, int) {
			if dir != "" {
				argv = append([]string{"--dir", dir}, argv...)
			}
			cmd := newKBSessionContextCmd()
			var out, errb strings.Builder
			cmd.SetArgs(argv)
			cmd.SetOut(&out)
			cmd.SetErr(&errb)
			if err := cmd.Execute(); err != nil {
				return "", err.Error(), 1
			}
			return out.String(), errb.String(), 0
		},
	}
}
