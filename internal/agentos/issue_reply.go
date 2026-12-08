package agentos

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/issue"
	"github.com/qiangli/yoke/pkg/src"
	"github.com/qiangli/yoke/pkg/todo"
	"github.com/spf13/cobra"
)

type siteRequestStatusInput struct {
	Ref string `json:"ref" jsonschema:"request_ref returned by site_request"`
}
type siteRequestStatusOutput struct {
	Status string `json:"status"`
	Reply  string `json:"reply,omitempty"`
}

func (s *siteMCP) siteRequestStatus(_ context.Context, req *mcpsdk.CallToolRequest, in siteRequestStatusInput) (*mcpsdk.CallToolResult, siteRequestStatusOutput, error) {
	var out siteRequestStatusOutput
	caller := s.caller(requestHeader(req))
	if err := s.allowRead(caller, "site_request_status"); err != nil {
		return nil, out, err
	}
	unknown := errors.New("refused: request reference not found")
	if !validSiteRequestRef(in.Ref) {
		return nil, out, unknown
	}
	data, err := os.ReadFile(siteIssuePath(in.Ref, "request.json"))
	var record siteIssueRecord
	if err != nil || json.Unmarshal(data, &record) != nil || record.App != s.app ||
		record.Visitor != siteRequestVisitor(caller) || !validSiteRequestRef(record.ReplyRef) {
		return nil, out, unknown
	}
	reply, err := os.ReadFile(siteIssuePath(record.ReplyRef, "reply.txt"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, siteRequestStatusOutput{Status: "filed"}, nil
	}
	if err != nil {
		return nil, out, errors.New("request status is temporarily unavailable")
	}
	return nil, siteRequestStatusOutput{Status: "done", Reply: string(reply)}, nil
}

// replyToIssueReporter runs after the closed item is saved. A repeat of a site
// report has its own receipt and reads the original report's resolution.
func replyToIssueReporter(store *issue.Store, item *issue.Issue) error {
	if item.Status != todo.StatusDone || !strings.HasPrefix(item.Origin, "feedback:") {
		return nil
	}
	tier, ref := feedbackMetadata(item)
	resolution := strings.TrimSpace(item.Resolution)
	if resolution == "" {
		resolution = "Your request has been resolved."
	}
	if item.Origin == "feedback:site" && validSiteRequestRef(ref) {
		if err := writeFileAtomic(siteIssuePath(ref, "reply.txt"), []byte(resolution)); err != nil {
			return err
		}
	}
	if (tier == siteTierMember || tier == siteTierOwner) && item.Reporter != "" {
		key := fmt.Sprintf("feedback-reply:%x:%s", sha256.Sum256([]byte(store.Dir())), item.ID)
		_, err := bus.PostMessageOnce(context.Background(), key, bus.Post{
			From: "feedback", To: item.Reporter, Topic: "feedback",
			Body: fmt.Sprintf("todo:%s — %s", item.ID, resolution),
		})
		return err
	}
	return nil
}

func newTodoCommand() *cobra.Command {
	cmd := todo.NewTodoCmd()
	var owner string
	resolve := &cobra.Command{
		Use:   "resolve <id|prefix> <resolution>",
		Short: "Close a feedback todo and deliver its resolution",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			resolution := strings.TrimSpace(args[1])
			if resolution == "" {
				return errors.New("todo resolve: provide a resolution")
			}
			if err := bus.ValidateCoordinationBody(resolution); err != nil {
				return err
			}
			appName, _ := cmd.Flags().GetString("app")
			baseDir, _ := cmd.Flags().GetString("base-dir")
			if appName != "" {
				if owner != "" || baseDir != "" {
					return errors.New("todo resolve: --app selects the app's issue list; drop --store-owner and --base-dir")
				}
				baseDir = todo.AppRoot(src.Home(), appName)
			}
			repo, _ := cmd.Flags().GetBool("repo")
			user, _ := cmd.Flags().GetBool("user")
			var store *issue.Store
			var err error
			if owner == "" {
				store, _, err = todo.ResolveStore(todo.DefaultOwner, repo, user, baseDir)
			} else {
				if repo || user || baseDir != "" {
					return errors.New("todo resolve: --store-owner selects a personal store")
				}
				store, err = todo.UserStoreAt(src.Home(), owner)
			}
			if err != nil {
				return err
			}
			item, err := todo.ResolveRef(store, args[0])
			if err != nil {
				return err
			}
			if !strings.HasPrefix(item.Origin, "feedback:") {
				return errors.New("todo resolve: expected a feedback todo")
			}
			if item.Status == todo.StatusDone {
				return replyToIssueReporter(store, item)
			}
			_, err = todo.SetStatusWith(store, item.ID, todo.StatusDone, func(item *issue.Issue) {
				item.Resolution = resolution
			})
			return err
		},
	}
	resolve.Flags().StringVar(&owner, "store-owner", "", "app owner's personal todo store")
	cmd.AddCommand(resolve)
	return cmd
}
