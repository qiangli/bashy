package agentos

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/qiangli/coreutils/pkg/lockfile"
	"github.com/qiangli/yoke/pkg/broker"
	"github.com/qiangli/yoke/pkg/coopauth"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/offer"
	"github.com/qiangli/yoke/pkg/todo"
	"github.com/qiangli/yoke/pkg/weave"
	"github.com/spf13/cobra"
)

type remoteBinding struct {
	Sprint                       int
	Repo, Kind, Generation, UUID string
	User, Relation, Name         string       `json:"-"`
	Check                        func() error `json:"-"`
}

var errWorkUnavailable = errors.New("work unavailable. Check bashy remote list")

type workAction struct{ action, fields, effect string }

var workActions = map[string][]workAction{
	"sprint": {{"see", "", "read"}, {"file", "title body?", "write"}, {"claim", "story", "write"}, {"submit", "story commit message?", "write"}, {"verdict", "story", "read"}},
	"worker": {{"start", "story agent", "exec"}, {"status", "worker", "read"}, {"output", "worker", "read"}, {"steer", "worker text", "write"}, {"stop", "worker", "write"}},
}

func (a workAction) command(kind string) fleet.Command {
	name := "work-" + kind + "-" + a.action
	schema := &fleet.CommandSchema{}
	for _, field := range strings.Fields(a.fields) {
		schema.Flags = append(schema.Flags, fleet.CommandFlag{Name: strings.TrimSuffix(field, "?"), Type: fleet.ArgTypeString, Required: !strings.HasSuffix(field, "?")})
	}
	return fleet.Command{Name: name, Synopsis: "Remote " + kind + " " + a.action, Exec: []string{"bashy", "remote", "work", "invoke", name}, Args: schema, Effects: []string{a.effect}}
}

func remoteWorkCmd() *cobra.Command {
	c := &cobra.Command{Use: "work", Short: "Share one sprint or its workers using typed offers", SilenceUsage: true}
	for _, verb := range []string{"offer", "stop", "approve", "withdraw"} {
		sub := &cobra.Command{Use: verb + " sprint|worker SPRINT", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
			kind := args[0]
			id, err := strconv.Atoi(args[1])
			if err != nil || id < 1 || len(workActions[kind]) == 0 {
				return errors.New("choose sprint or worker and its number. See bashy remote work --help")
			}
			dir, err := broker.OffersDir()
			if err != nil {
				return err
			}
			if err = os.MkdirAll(dir, 0700); err != nil {
				return err
			}
			lock, err := lockfile.Acquire(filepath.Join(dir, "work-"+kind+".lock"), lockfile.Holder{Intent: verb})
			if err != nil {
				return err
			}
			defer lock.Release()
			path := filepath.Join(dir, "work-"+kind)
			if verb == "offer" {
				repo, _ := cmd.Flags().GetString("repo")
				repo, err = filepath.Abs(repo)
				if err != nil {
					return err
				}
				email, _ := cmd.Flags().GetString("email")
				group, _ := cmd.Flags().GetString("group")
				owner, _ := cmd.Flags().GetBool("owner")
				var audience []string
				switch {
				case kind == "worker" && owner && email == "" && group == "":
					audience = []string{"--owner"}
				case kind == "sprint" && !owner && email != "" && group == "":
					audience = []string{"--email", email}
				case kind == "sprint" && !owner && group != "" && email == "":
					audience = []string{"--group", group}
				default:
					return errors.New("use --owner for workers or one --email or --group for a sprint. See bashy remote work offer --help")
				}
				uuid, _, ok := todo.SprintHandles(int64(id))
				if !ok || uuid == "" {
					return errWorkUnavailable
				}
				b := remoteBinding{Kind: kind, Sprint: id, UUID: uuid, Repo: repo, Generation: rand.Text()}
				if err := b.active(); err != nil {
					return err
				}
				if err := publishWork(cmd.Context(), dir, path, b, audience); err != nil {
					return err
				}
			} else {
				b, err := loadWork(path)
				if err != nil || b.Sprint != id || b.Kind != kind {
					return errWorkUnavailable
				}
				if verb == "stop" {
					if err := stopWork(cmd.Context(), dir, path, b); err != nil {
						return err
					}
				} else {
					if kind != "worker" || b.active() != nil {
						return errWorkUnavailable
					}
					if err := setWorkerApproval(b, verb == "approve"); err != nil {
						return err
					}
				}
			}
			var names []string
			for _, a := range workActions[kind] {
				names = append(names, a.command(kind).Name)
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"action": verb, "sprint": id, "commands": names})
		}}
		sub.Flags().Bool("json", false, "print JSON")
		if verb == "offer" {
			sub.Flags().String("repo", ".", "story repository")
			sub.Flags().String("email", "", "one account")
			sub.Flags().String("group", "", "one group")
			sub.Flags().Bool("owner", false, "only the verified owner account")
		}
		c.AddCommand(sub)
	}
	c.AddCommand(remoteWorkerLaunchCmd())
	c.AddCommand(&cobra.Command{Use: "invoke NAME", Hidden: true, Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		var input map[string]any
		if json.NewDecoder(io.LimitReader(cmd.InOrStdin(), 1<<20)).Decode(&input) != nil {
			return errWorkUnavailable
		}
		caller := coopauth.OfferCaller{User: os.Getenv("BASHY_OFFER_USER"), Relation: os.Getenv("BASHY_OFFER_RELATION")}
		reply, err := invokeWork(cmd.Context(), args[0], os.Getenv("BASHY_WORK_SET"), caller, input)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(reply)
	}})
	return c
}

func (b remoteBinding) active() error {
	dir, err := weave.SprintStoreDir()
	if err != nil {
		return errWorkUnavailable
	}
	q, err := loadSprintWaitQueue(dir)
	if err != nil {
		return errWorkUnavailable
	}
	s := findSprintWaitStory(q, int64(b.Sprint))
	uuid, _, ok := todo.SprintHandles(int64(b.Sprint))
	if s == nil || s.Column != "doing" || !ok || uuid != b.UUID {
		return errWorkUnavailable
	}
	return nil
}

func loadWork(path string) (remoteBinding, error) {
	var b remoteBinding
	data, err := os.ReadFile(path)
	if err != nil {
		return b, err
	}
	err = json.Unmarshal(data, &b)
	return b, err
}

func workOffer(ctx context.Context, gen string, args ...string) error {
	cmd := offer.NewWorkOfferCmd(gen)
	cmd.SetArgs(args)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	return cmd.ExecuteContext(ctx)
}

func publishWork(ctx context.Context, dir, path string, b remoteBinding, audience []string) (err error) {
	cat := registeredCatalog()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		return errors.New("work set already exists. See bashy remote work stop --help")
	}
	var installed []string
	defer func() {
		if err == nil {
			return
		}
		for _, name := range installed {
			if rec, e := broker.LoadOffer(dir, name); e == nil && rec.WorkSet == b.Generation {
				err = errors.Join(err, workOffer(context.WithoutCancel(ctx), "", "stop", name))
			}
			err = errors.Join(err, cat.RemoveCommand(name))
		}
	}()
	for _, a := range workActions[b.Kind] {
		cmd := a.command(b.Kind)
		if _, ok := cat.Command(cmd.Name); ok {
			return fmt.Errorf("name already in use. Check bashy commands %s", cmd.Name)
		}
		if err = cat.SaveCommand(cmd); err != nil {
			return err
		}
		installed = append(installed, cmd.Name)
		if err = workOffer(ctx, b.Generation, append([]string{cmd.Name}, audience...)...); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	if err = os.WriteFile(path+".tmp", raw, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func stopWork(ctx context.Context, dir, path string, b remoteBinding) error {
	// Revoke the whole set before the first network operation.
	if err := os.Remove(path); err != nil {
		return err
	}
	cat := registeredCatalog()
	var errs []error
	if b.Kind == "worker" {
		errs = append(errs, setWorkerApproval(b, false))
	}
	for _, a := range workActions[b.Kind] {
		cmd := a.command(b.Kind)
		if rec, e := broker.LoadOffer(dir, cmd.Name); e == nil && rec.WorkSet == b.Generation {
			errs = append(errs, workOffer(ctx, "", "stop", cmd.Name))
		}
		if existing, ok := cat.Command(cmd.Name); ok && slices.Equal(existing.Exec, cmd.Exec) {
			errs = append(errs, cat.RemoveCommand(cmd.Name))
		}
	}
	return errors.Join(errs...)
}

func invokeWork(ctx context.Context, name, generation string, caller coopauth.OfferCaller, input map[string]any) (any, error) {
	dir, err := broker.OffersDir()
	if err != nil || generation == "" || caller.User == "" {
		return nil, errWorkUnavailable
	}
	for kind, actions := range workActions {
		for _, a := range actions {
			if a.command(kind).Name != name {
				continue
			}
			path := filepath.Join(dir, "work-"+kind)
			b, err := loadWork(path)
			if err != nil || b.Kind != kind || b.Generation != generation {
				return nil, errWorkUnavailable
			}
			b.Name, b.User, b.Relation = name, caller.User, caller.Relation
			b.Check = func() error {
				current, err := loadWork(path)
				if err != nil || current.Generation != generation {
					return errWorkUnavailable
				}
				rec, err := broker.LoadOffer(dir, name)
				if err != nil || rec.WorkSet != generation || rec.Audience.Owner != (kind == "worker") {
					return errWorkUnavailable
				}
				return b.active()
			}
			if kind == "worker" {
				return runRemoteWorker(ctx, b, a.action, input)
			}
			return runRemoteSprint(ctx, b, a.action, input)
		}
	}
	return nil, errWorkUnavailable
}
