package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	"github.com/go-git/go-git/v5/plumbing/transport/http"
)

const evidenceNotes = "refs/notes/bashy-local-gates"

func releaseRefs(args []string) error {
	repo, err := gogit.PlainOpenWithOptions(".", &gogit.PlainOpenOptions{DetectDotGit: true, EnableDotGitCommonDir: true})
	if err != nil {
		return err
	}
	switch {
	case len(args) == 3 && args[0] == "evidence-note":
		body, err := os.ReadFile(args[2])
		if err != nil {
			return err
		}
		rev, err := evidenceNote(repo, args[1], body)
		if err == nil {
			fmt.Println(rev)
		}
		return err
	case len(args) >= 3 && args[0] == "push-atomic":
		origin, err := repo.Remote("origin")
		if err != nil {
			return err
		}
		if len(origin.Config().URLs) != 1 {
			return fmt.Errorf("expected one origin URL")
		}
		endpoint, err := transport.NewEndpoint(origin.Config().URLs[0])
		if err != nil {
			return err
		}
		if endpoint.Protocol != "https" && endpoint.Protocol != "ssh" {
			return fmt.Errorf("release origin must use HTTPS or SSH")
		}
		return pushAtomic(repo, endpoint.Protocol, args[1:])
	}
	return fmt.Errorf("expected evidence-note COMMIT RECEIPT or push-atomic SHA:REF SHA:REF ...")
}

// go-git treats Atomic as best effort. Check the negotiated request on the
// same session before any ref update can reach the release repository.
type atomicTransport struct{ transport.Transport }
type atomicSession struct{ transport.ReceivePackSession }

func (t atomicTransport) NewReceivePackSession(e *transport.Endpoint, a transport.AuthMethod) (transport.ReceivePackSession, error) {
	s, err := t.Transport.NewReceivePackSession(e, a)
	if err != nil {
		return nil, err
	}
	return atomicSession{s}, nil
}
func (s atomicSession) ReceivePack(ctx context.Context, req *packp.ReferenceUpdateRequest) (*packp.ReportStatus, error) {
	if !req.Capabilities.Supports(capability.Atomic) {
		return nil, fmt.Errorf("remote lacks atomic push support")
	}
	for _, cmd := range req.Commands {
		if cmd.Name.IsTag() && !cmd.Old.IsZero() {
			return nil, fmt.Errorf("tag %s already exists", cmd.Name)
		}
	}
	return s.ReceivePackSession.ReceivePack(ctx, req)
}

func pushAtomic(repo *gogit.Repository, scheme string, specs []string) error {
	opts := &gogit.PushOptions{RemoteName: "origin", Atomic: true}
	for _, spec := range specs {
		sha, ref, ok := strings.Cut(spec, ":")
		if !ok || !plumbing.IsHash(sha) || !strings.HasPrefix(ref, "refs/") || plumbing.ReferenceName(ref).Validate() != nil {
			return fmt.Errorf("invalid release refspec %q", spec)
		}
		opts.RefSpecs = append(opts.RefSpecs, config.RefSpec(spec))
	}
	if scheme == "https" {
		token := os.Getenv("GITHUB_TOKEN")
		if token == "" {
			token = os.Getenv("GIT_TOKEN")
		}
		if token != "" {
			opts.Auth = &http.BasicAuth{Username: "oauth2", Password: token}
		}
	}
	// The standalone release CLI executes one command per process.
	old := client.Protocols[scheme]
	client.InstallProtocol(scheme, atomicTransport{old})
	defer client.InstallProtocol(scheme, old)
	err := repo.Push(opts)
	if errors.Is(err, gogit.NoErrAlreadyUpToDate) {
		return nil
	}
	return err
}

func evidenceNote(repo *gogit.Repository, sha string, body []byte) (plumbing.Hash, error) {
	var zero plumbing.Hash
	if !plumbing.IsHash(sha) {
		return zero, fmt.Errorf("invalid commit %q", sha)
	}
	if _, err := repo.CommitObject(plumbing.NewHash(sha)); err != nil {
		return zero, err
	}
	ref, err := repo.Reference(evidenceNotes, true)
	if err != nil && !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return zero, err
	}
	tree := new(object.Tree)
	var parents []plumbing.Hash
	if ref != nil {
		parent, err := repo.CommitObject(ref.Hash())
		if err != nil {
			return zero, err
		}
		tree, err = parent.Tree()
		if err != nil {
			return zero, err
		}
		// git notes can split the object name into fan-out directories.
		files := tree.Files()
		defer files.Close()
		err = files.ForEach(func(f *object.File) error {
			if strings.ReplaceAll(f.Name, "/", "") != sha {
				return nil
			}
			data, err := f.Contents()
			if err != nil {
				return err
			}
			if !bytes.Equal([]byte(data), body) {
				return fmt.Errorf("existing evidence for %s differs", sha)
			}
			return errMatchingNote
		})
		if errors.Is(err, errMatchingNote) {
			return ref.Hash(), nil
		}
		if err != nil {
			return zero, err
		}
		parents = []plumbing.Hash{ref.Hash()}
	}
	blob := &plumbing.MemoryObject{}
	blob.SetType(plumbing.BlobObject)
	if _, err = blob.Write(body); err != nil {
		return zero, err
	}
	hash, err := repo.Storer.SetEncodedObject(blob)
	if err != nil {
		return zero, err
	}
	tree.Entries = append(tree.Entries, object.TreeEntry{Name: sha, Mode: filemode.Regular, Hash: hash})
	sort.Sort(object.TreeEntrySorter(tree.Entries))
	obj := repo.Storer.NewEncodedObject()
	if err = tree.Encode(obj); err != nil {
		return zero, err
	}
	treeID, err := repo.Storer.SetEncodedObject(obj)
	if err != nil {
		return zero, err
	}
	cfg, err := repo.ConfigScoped(config.SystemScope)
	if err != nil {
		return zero, err
	}
	author := object.Signature{Name: cfg.User.Name, Email: cfg.User.Email, When: time.Now()}
	if author.Name == "" || author.Email == "" {
		return zero, fmt.Errorf("configure git user.name and user.email for evidence notes")
	}
	commit := object.Commit{Author: author, Committer: author, Message: "Record local release evidence\n", TreeHash: treeID, ParentHashes: parents}
	obj = repo.Storer.NewEncodedObject()
	if err = commit.Encode(obj); err != nil {
		return zero, err
	}
	id, err := repo.Storer.SetEncodedObject(obj)
	if err != nil {
		return zero, err
	}
	return id, repo.Storer.CheckAndSetReference(plumbing.NewHashReference(evidenceNotes, id), ref)
}

var errMatchingNote = errors.New("matching evidence note")

// headCommitTime reads the committer time of dir's HEAD from the object
// store. The build image runs the previous release's bashy as git, whose
// native engine refuses `show` on a merge commit; a candidate that is a
// merge (a merged pull request) must still pin its copies' mtimes.
func headCommitTime(dir string) (time.Time, error) {
	repo, err := gogit.PlainOpenWithOptions(dir, &gogit.PlainOpenOptions{DetectDotGit: true})
	if err != nil {
		return time.Time{}, fmt.Errorf("release: open %s: %w", dir, err)
	}
	head, err := repo.Head()
	if err != nil {
		return time.Time{}, fmt.Errorf("release: resolve HEAD in %s: %w", dir, err)
	}
	commit, err := repo.CommitObject(head.Hash())
	if err != nil {
		return time.Time{}, fmt.Errorf("release: read commit %s in %s: %w", head.Hash(), dir, err)
	}
	return commit.Committer.When, nil
}
