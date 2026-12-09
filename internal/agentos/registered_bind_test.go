package agentos

import (
	"slices"
	"strings"
	"testing"

	"github.com/qiangli/bash/interp"
)

func viewerLikeSchema() *interp.CommandSchema {
	return &interp.CommandSchema{
		Flags: []interp.CommandFlag{
			{Name: "json", Type: "bool"},
			{Name: "title", Type: "string"},
			{Name: "file", Shorthand: "f", Type: "string"},
			{Name: "sprint", Type: "int"},
			{Name: "asset", Type: "string"},
		},
		Positionals: []interp.CommandParameter{{Name: "verb"}, {Name: "id"}},
	}
}

func TestBindRegisteredFrontDoorHelpPassesThrough(t *testing.T) {
	for _, help := range []string{"--help", "-h", "--help=mcp"} {
		args := []string{"add", help}
		got, err := bindRegisteredFrontDoor("viewer", viewerLikeSchema(), args)
		if err != nil {
			t.Fatalf("%s: %v", help, err)
		}
		if want := []string{"viewer", "add", help}; !slices.Equal(got, want) {
			t.Fatalf("%s: got %q, want unbound %q", help, got, want)
		}
	}
	// After "--" it is data, not a help request.
	if _, err := bindRegisteredFrontDoor("viewer", viewerLikeSchema(), []string{"add", "--", "--help"}); err != nil {
		t.Fatalf("operand after --: %v", err)
	}
}

func TestBindRegisteredFrontDoorDeclaredHelpFlagBinds(t *testing.T) {
	schema := &interp.CommandSchema{Flags: []interp.CommandFlag{{Name: "help", Type: "bool"}}}
	got, err := bindRegisteredFrontDoor("x", schema, []string{"--help"})
	if err != nil || !slices.Equal(got, []string{"x", "--help=true"}) {
		t.Fatalf("declared help flag: got %q, %v", got, err)
	}
}

func TestBindRegisteredFrontDoorRepeatedFlagKeepsOrder(t *testing.T) {
	args := []string{"add", "book", "--asset", "a.svg", "-f", "page.md", "--asset=b.svg", "--asset", "c.csv", "--json"}
	got, err := bindRegisteredFrontDoor("viewer", viewerLikeSchema(), args)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"viewer", "--json=true", "--file=page.md", "--asset=a.svg", "--asset=b.svg", "--asset=c.csv", "add", "book"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestBindRegisteredFrontDoorRepeatedFlagValuesAreTypeChecked(t *testing.T) {
	_, err := bindRegisteredFrontDoor("viewer", viewerLikeSchema(), []string{"add", "--sprint", "3", "--sprint", "x"})
	if err == nil || !strings.Contains(err.Error(), "expects int") {
		t.Fatalf("want an int error for the repeated value, got %v", err)
	}
}

func TestBindRegisteredFrontDoorStillRefusesUnknownFlags(t *testing.T) {
	_, err := bindRegisteredFrontDoor("viewer", viewerLikeSchema(), []string{"add", "--nope"})
	if err == nil || !strings.Contains(err.Error(), "unknown flag --nope") {
		t.Fatalf("want unknown flag error, got %v", err)
	}
}

func TestBindRegisteredFrontDoorSingleUseUnchanged(t *testing.T) {
	args := []string{"add", "book", "--title", "T", "-f", "p.md"}
	got, err := bindRegisteredFrontDoor("viewer", viewerLikeSchema(), args)
	if err != nil {
		t.Fatal(err)
	}
	want, err := interp.BindCommandSchema("viewer", viewerLikeSchema(), append([]string{"viewer"}, args...))
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %q, engine binder %q (%v)", got, want, err)
	}
}
