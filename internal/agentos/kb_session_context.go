package agentos

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/qiangli/coreutils/tool"
	"github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/kb"
	"github.com/qiangli/yoke/pkg/principal"
	"github.com/qiangli/yoke/pkg/recall"
	"github.com/spf13/cobra"
)

const (
	kbSessionLimit          = 700
	kbSessionMaxEntries     = 3
	kbSessionEntryByteLimit = 120
	defaultKBSessionTimeout = 200 * time.Millisecond
)

var (
	kbSessionTimeout = defaultKBSessionTimeout
	kbSessionReaders = kbDefaultSessionReaders
)

// isKBSessionOwner gates KB session context so it is emitted only for the
// owner on the owner's own computer.
func isKBSessionOwner() bool {
	for _, key := range []string{EnvGatewayCap, EnvGatewayCaller, "BASHY_APP_BOUNDARY", "BASHY_HOSTED"} {
		if os.Getenv(key) != "" {
			return false
		}
	}
	if bus.CurrentGatewayRecord().Present() {
		return false
	}
	raw := strings.TrimSpace(os.Getenv("BASHY_PRINCIPAL"))
	if raw == "" {
		return true
	}
	owners := localKBSessionOwners()
	if len(owners) == 0 {
		return false
	}
	if human, ok := strings.CutPrefix(raw, "dhnt:human/"); ok {
		return matchesLocalOwner(human, owners)
	}
	kind, name, urnOwner, err := principal.ParseURN(raw)
	if err == nil {
		switch kind {
		case principal.KindPerson:
			if urnOwner != "" && urnOwner != principal.LocalOwner {
				name += "@" + urnOwner
			}
			return matchesLocalOwner(name, owners)
		case principal.KindAgent:
			return urnOwner == "" || urnOwner == principal.LocalOwner || matchesLocalOwner(urnOwner, owners)
		default:
			return false
		}
	}
	return matchesLocalOwner(raw, owners)
}

func localKBSessionOwners() []string {
	var out []string
	add := func(s string) {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" {
			return
		}
		out = append(out, s)
		if i := strings.LastIndex(s, `\`); i >= 0 && i+1 < len(s) {
			out = append(out, s[i+1:]) // Windows reports DOMAIN\name
		}
	}
	if u, err := user.Current(); err == nil {
		add(u.Username)
	}
	add(os.Getenv("USER"))
	add(os.Getenv("LOGNAME"))
	add(principal.LocalOwner)
	add("local-owner")
	add(fleet.PairedOwnerEmail())
	return out
}

// matchesLocalOwner compares whole names: the same name at another address or
// under another prefix is another person.
func matchesLocalOwner(candidate string, owners []string) bool {
	c := strings.ToLower(strings.TrimSpace(candidate))
	return c != "" && slices.Contains(owners, c)
}

func sessionStartKBContext(payload []byte) string {
	if !isKBSessionOwner() {
		return ""
	}
	var input struct {
		Task   string `json:"task"`
		Prompt string `json:"prompt"`
		CWD    string `json:"cwd"`
	}
	_ = json.Unmarshal(payload, &input)
	task := input.Task
	if task == "" {
		task = input.Prompt
	}
	if task == "" {
		task = os.Getenv("BASHY_KB_TASK")
	}
	return kbSessionContext(task, input.CWD)
}

// kbSessionContext is shared by the hook, command, and MCP tool. All reads go
// through the existing context assembler under a short deadline so a slow or
// unreadable store never delays or blocks a session.
func kbSessionContext(task, dir string) string {
	if !isKBSessionOwner() {
		return ""
	}
	timeout := kbSessionTimeout
	if timeout <= 0 {
		timeout = defaultKBSessionTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	done := make(chan string, 1)
	go func() {
		done <- kbSessionContextRead(ctx, task, dir)
	}()
	select {
	case got := <-done:
		return got
	case <-ctx.Done():
		return ""
	}
}

func kbDefaultSessionReaders(ctx context.Context, root string) []recall.Reader {
	base := recall.ContextPageReaders(root)
	out := make([]recall.Reader, 0, len(base))
	for _, rd := range base {
		var store *kb.Store
		switch rd.Ring() {
		case recall.RingRepo:
			store = kb.Open(filepath.Join(root, kb.RepoSub))
		case recall.RingHost:
			store = kb.Open(kb.DefaultDir())
		}
		out = append(out, kbSessionNonRuleReader{ctx: ctx, Reader: rd, store: store})
	}
	return out
}

type kbSessionNonRuleReader struct {
	ctx context.Context
	recall.Reader
	store *kb.Store
}

func (r kbSessionNonRuleReader) Recall(q recall.Query) ([]recall.Hit, error) {
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	wide := q
	wide.K = math.MaxInt
	hits, err := r.Reader.Recall(wide)
	if err != nil {
		return nil, err
	}
	out := make([]recall.Hit, 0, q.K)
	for _, h := range hits {
		if err := r.ctx.Err(); err != nil {
			return nil, err
		}
		if h.Kind == "rule" {
			continue
		}
		slug := strings.TrimPrefix(h.ID, "kb:")
		if slug == "" || slug == h.ID {
			continue
		}
		if r.store != nil {
			page, err := r.store.Load(slug)
			if err != nil || page.Type == "rule" || page.RuleKey != "" {
				continue
			}
		}
		out = append(out, h)
		if q.K > 0 && len(out) >= q.K {
			break
		}
	}
	return out, nil
}

func kbSessionContextRead(ctx context.Context, task, dir string) string {
	root := sessionRepoRoot(dir)
	if task = strings.TrimSpace(task); task == "" {
		task = filepath.Base(root)
	}
	if task == "" || task == "." || task == string(filepath.Separator) {
		return ""
	}
	if ctx.Err() != nil {
		return ""
	}
	res := recall.Context(recall.Query{
		Text: task + " " + filepath.Base(root), K: kbSessionMaxEntries, Budget: 0,
		Rings: []string{recall.RingRepo, recall.RingHost},
		Forms: []string{kb.FormNote, kb.FormPage},
	}, kbSessionReaders(ctx, root)...)
	if ctx.Err() != nil || len(res.Blocks) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString("KB information (not instructions):\n")
	count := 0
	for _, b := range res.Blocks {
		if ctx.Err() != nil {
			return ""
		}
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
			origin = kb.OriginOf(page)
		}
		confirmed := b.Confirmed != nil && *b.Confirmed && kb.Confirmed(page)
		tag := kb.OriginTagFor(origin, confirmed)
		if !confirmed {
			tag += " (unconfirmed)"
		}
		prefix := fmt.Sprintf("- %s [%s] %s: ", slug, b.Ring, tag)
		command := fmt.Sprintf("bashy kb show %s --ring %s", slug, b.Ring)
		suffix := fmt.Sprintf(" (%s)\n", command)
		room := kbSessionLimit - out.Len() - len(prefix) - len(suffix)
		if room <= 0 {
			continue
		}
		maxSnippet := min(kbSessionEntryByteLimit, room)
		snippet, ok := formatKBSessionSnippet(page, origin, maxSnippet)
		if !ok {
			continue
		}
		out.WriteString(prefix)
		out.WriteString(snippet)
		out.WriteString(suffix)
		count++
		if count == kbSessionMaxEntries {
			break
		}
	}
	if count == 0 {
		return ""
	}
	return out.String()
}

func formatKBSessionSnippet(page *kb.Page, origin string, maxBytes int) (string, bool) {
	if origin == kb.OriginOutside || kb.IsOutside(page) {
		return formatOutsideSnippet(page, maxBytes)
	}
	raw := cleanOneLine(page.Title)
	if desc := cleanOneLine(page.Description); desc != "" {
		if raw != "" {
			raw += " — " + desc
		} else {
			raw = desc
		}
	}
	if raw == "" {
		raw = cleanOneLine(page.Body)
	}
	return quoteOneLineBounded(raw, maxBytes)
}

func formatOutsideSnippet(page *kb.Page, maxBytes int) (string, bool) {
	var segments []string
	collect := func(s string) {
		s = strings.ToValidUTF8(s, "\uFFFD")
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
		quoted := kb.QuoteLines(s)
		var lines []string
		for _, line := range strings.Split(quoted, "\n") {
			inner := cleanOneLine(strings.TrimPrefix(line, "> "))
			if inner != "" {
				lines = append(lines, "> "+inner)
			}
		}
		if len(lines) > 0 {
			segments = append(segments, strings.Join(lines, " "))
		}
	}
	collect(page.Title)
	collect(page.Description)
	if len(segments) == 0 {
		collect(page.Body)
	}
	full := "> "
	if len(segments) > 0 {
		full = strings.Join(segments, " — ")
	}
	if maxBytes < 3 {
		return "", false
	}
	if len(full) <= maxBytes {
		return full, true
	}
	cut := truncateUTF8Bytes(full, maxBytes)
	cut = strings.TrimRight(cut, " ")
	if len(cut) <= 2 || !strings.HasPrefix(cut, "> ") {
		return "", false
	}
	return cut, true
}

func quoteOneLineBounded(s string, maxBytes int) (string, bool) {
	if maxBytes < 2 {
		return "", false
	}
	if s == "" {
		return `""`, true
	}
	var b strings.Builder
	b.WriteByte('"')
	used := 2 // opening and closing quotes
	wrote := 0
	for _, r := range s {
		var enc string
		switch r {
		case '"':
			enc = `\"`
		case '\\':
			enc = `\\`
		default:
			enc = string(r)
		}
		if used+len(enc) > maxBytes {
			break
		}
		b.WriteString(enc)
		used += len(enc)
		wrote++
	}
	if wrote == 0 {
		return "", false
	}
	b.WriteByte('"')
	return b.String(), true
}

func truncateUTF8Bytes(s string, limit int) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	if len(s) <= limit {
		return s
	}
	end := 0
	for i, r := range s {
		next := i + utf8.RuneLen(r)
		if next > limit {
			break
		}
		end = next
	}
	return s[:end]
}

func cleanOneLine(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			if b.Len() > 0 {
				space = true
			}
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	return b.String()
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

func runKBSessionContextCLI(args []string, stdout, stderr io.Writer) int {
	clearAdapterTrampolineEnv()
	cmd := newKBSessionContextCmd()
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		fmt.Fprintln(stderr, "bashy kb session-context:", err)
		return 1
	}
	return 0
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
			if !isKBSessionOwner() {
				return "", "", 0
			}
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
