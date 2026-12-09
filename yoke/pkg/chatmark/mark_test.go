package chatmark

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestSendAttribution(t *testing.T) {
	for _, tc := range []struct {
		name       string
		args, want []string
		refuse     bool
	}{
		{"person", []string{"Mom", "I will be late"}, []string{"Mom", "I will be late"}, false},
		{"agent", []string{"--on-behalf-of", "Alex", "Mom", "I will", "be late"}, []string{"Mom", "[Agent on behalf of Alex] I will be late"}, false},
		{"empty body", []string{"--on-behalf-of", "Alex", "Mom", " "}, []string{"Mom", " "}, false},
		{"empty label", []string{"--on-behalf-of", " ", "Mom", "Hi"}, nil, true},
		{"multiline", []string{"--on-behalf-of", "Alex\nOwner", "Mom", "Hi"}, nil, true},
		{"brackets", []string{"--on-behalf-of", "Alex]", "Mom", "Hi"}, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := &cobra.Command{Use: "chat", SilenceUsage: true, SilenceErrors: true}
			var got []string
			root.AddCommand(&cobra.Command{Use: "send NAME TEXT", Args: cobra.MinimumNArgs(2), RunE: func(_ *cobra.Command, args []string) error { got = append([]string(nil), args...); return nil }})
			AddSendFlag(root)
			var log bytes.Buffer
			root.SetErr(&log)
			root.SetArgs(append([]string{"send"}, tc.args...))
			err := root.Execute()
			if tc.refuse {
				if err == nil || !strings.Contains(err.Error(), "run bashy chat send") || !strings.Contains(log.String(), "would refuse") || got != nil {
					t.Fatalf("refusal: %v, log=%s, sent=%v", err, &log, got)
				}
			} else if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("send=%v err=%v want=%v", got, err, tc.want)
			}
		})
	}
}

func TestTellAttributionFromStdinPreservesSender(t *testing.T) {
	root := &cobra.Command{Use: "meet"}
	var got []string
	var sender string
	tell := &cobra.Command{Use: "tell ROOM TEXT", Args: cobra.MinimumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		got = args
		sender, _ = cmd.Flags().GetString("as")
		return nil
	}}
	tell.Flags().String("as", "", "sender")
	root.AddCommand(tell)
	AddFlag(root, "tell")
	root.SetIn(strings.NewReader("Saturday is free\n"))
	root.SetArgs([]string{"tell", "family", "--as", "agent-alex", "--on-behalf-of", "Alex"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if sender != "agent-alex" || !reflect.DeepEqual(got, []string{"family", "[Agent on behalf of Alex] Saturday is free\n"}) {
		t.Fatalf("sender=%s args=%q", sender, got)
	}
}
