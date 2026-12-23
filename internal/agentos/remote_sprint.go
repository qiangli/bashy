package agentos

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/qiangli/yoke/pkg/coopauth"
	"github.com/qiangli/yoke/pkg/issue"
	"github.com/qiangli/yoke/pkg/todo"
	"github.com/qiangli/yoke/pkg/weave"
)

// A stable, opaque assignee keeps the signed account address out of the
// portable story. The caller receives both its own account and the alias.
func remoteSprintActor(user string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(user))))
	return fmt.Sprintf("remote-%x", sum[:16])
}

// Only share story data. The card thread, local paths, lease and other
// repositories on this machine are outside the offer.
type remoteSprintStory struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	Status      string `json:"status"`
	Reporter    string `json:"reporter,omitempty"`
	Assignee    string `json:"assignee,omitempty"`
	SubmittedBy string `json:"submitted_by,omitempty"`
}

func remoteStoryData(it *issue.Issue) remoteSprintStory {
	return remoteSprintStory{ID: it.ID, Title: it.Title, Body: it.Body, Status: it.Status, Reporter: it.Reporter, Assignee: it.Assignee, SubmittedBy: it.SubmittedBy}
}

var remoteCommit = regexp.MustCompile("^[a-fA-F0-9]{7,64}$")
var errRemoteSprintStory = errors.New("story unavailable for this account. Check bashy remote list")

func runRemoteSprint(ctx context.Context, b remoteBinding, action string, args map[string]any) (any, error) {
	if b.Sprint <= 0 || b.Repo == "" || strings.TrimSpace(b.User) == "" || (b.Relation != coopauth.RelMember && b.Relation != coopauth.RelOwner) || b.Check == nil {
		return nil, errRemoteSprintStory
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := b.Check(); err != nil {
		return nil, err
	}
	commands := workActions["sprint"]
	i := slices.IndexFunc(commands, func(a workAction) bool { return a.action == action })
	if i < 0 {
		return nil, errRemoteSprintStory
	}
	input := map[string]string{}
	for _, field := range commands[i].command("sprint").Args.Flags {
		v, found := args[field.Name]
		if !found && !field.Required {
			continue
		}
		value, ok := v.(string)
		if !ok {
			return nil, errRemoteSprintStory
		}
		input[field.Name] = value
	}
	if len(input) != len(args) {
		return nil, errRemoteSprintStory
	}
	id := int64(b.Sprint)
	uuid, title, ok := todo.SprintHandles(id)
	if !ok || uuid == "" || uuid != b.UUID {
		return nil, errRemoteSprintStory
	}
	store := todo.RepoStore(b.Repo)
	actor := remoteSprintActor(b.User)
	reply := map[string]any{"sprint": id, "title": title, "user": b.User, "relation": b.Relation, "actor": actor}
	inScope := func(it *issue.Issue) bool {
		if it.SprintID != "" {
			return strings.EqualFold(it.SprintID, uuid)
		}
		return it.Sprint == id
	}
	if action == "see" {
		items, err := store.List()
		if err != nil {
			return nil, errRemoteSprintStory
		}
		stories := []remoteSprintStory{}
		for _, it := range items {
			if inScope(it) {
				stories = append(stories, remoteStoryData(it))
			}
		}
		reply["stories"] = stories
		return reply, nil
	}
	if action == "file" {
		if strings.TrimSpace(input["title"]) == "" || strings.ContainsAny(input["title"], "\r\n") {
			return nil, errors.New("supply a one-line --title. Check bashy remote call --help")
		}
		if err := todo.PrepareSprint(store, id); err != nil {
			return nil, errRemoteSprintStory
		}
		it, err := todo.AddWith(store, input["title"], input["body"], "", nil, "", "", func(it *issue.Issue) {
			it.Kind, it.Reporter = "story", actor
			it.Sprint, it.SprintID, it.SprintTitle = id, uuid, title
		})
		if err != nil {
			return nil, errRemoteSprintStory
		}
		reply["story"] = remoteStoryData(it)
		return reply, nil
	}
	story := input["story"]
	read := func() (*issue.Issue, error) {
		it, err := store.Resolve(story)
		if err != nil || it.ID != story || !inScope(it) {
			return nil, errRemoteSprintStory
		}
		return it, nil
	}
	it, err := read()
	if err != nil {
		return nil, err
	}
	switch action {
	case "claim":
		if err := weave.ClaimOfferedStory(id, b.Repo, story, actor); err != nil {
			return nil, errRemoteSprintStory
		}
	case "submit":
		commit := input["commit"]
		if it.Assignee != actor || todo.IsClosed(it.Status) || !remoteCommit.MatchString(commit) {
			return nil, errRemoteSprintStory
		}
		evidence := "commit " + commit
		if input["message"] != "" {
			evidence += ". Caller note " + strconv.Quote(input["message"])
		}
		cmd := weave.NewSprintCmd()
		cmd.SetArgs([]string{"submit", strconv.Itoa(b.Sprint), story, "--repo", b.Repo, "--as", actor, "--commit", commit, "--message", evidence, "--announce=false"})
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		if err := cmd.ExecuteContext(ctx); err != nil {
			return nil, errRemoteSprintStory
		}
		reply["commit"] = commit
	case "verdict":
		reply["verdict"] = it.Status
		reply["story"] = remoteStoryData(it)
		return reply, nil
	}
	it, err = read()
	if err != nil {
		return nil, err
	}
	reply["story"] = remoteStoryData(it)
	return reply, nil
}
