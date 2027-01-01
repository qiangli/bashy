package agentos

import "testing"

func TestSlashScriptPath(t *testing.T) {
	for _, c := range []struct {
		in   string
		sep  rune
		want string
	}{
		{`C:\home\src\bashy\examples\guide\register.sh`, '\\', "C:/home/src/bashy/examples/guide/register.sh"},
		{`\\server\share\register.sh`, '\\', "//server/share/register.sh"},
		// Elsewhere a backslash is part of a file name and stays.
		{`/home/a\b/register.sh`, '/', `/home/a\b/register.sh`},
	} {
		if got := slashScriptPath(c.in, c.sep); got != c.want {
			t.Errorf("slashScriptPath(%q, %q) = %q, want %q", c.in, c.sep, got, c.want)
		}
	}
}
