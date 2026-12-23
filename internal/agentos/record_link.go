package agentos

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/lexicon"
	"github.com/qiangli/yoke/pkg/principal"
	"github.com/qiangli/yoke/pkg/ref"
	"github.com/qiangli/yoke/pkg/sharedfiles"
)

// Use the public handle, never an OS login, host or email in a link.
func recordLinkOwner() (string, error) {
	email := fleet.PairedOwnerEmail()
	if email == "" {
		return principal.LocalOwner, nil
	}
	people, _ := fleet.New().People()
	for _, p := range people {
		if strings.EqualFold(p.Email, email) && p.Handle != "" {
			return p.Handle, nil
		}
	}
	return "", fmt.Errorf("paired owner has no local handle; check bashy person list")
}

func recordLink(args []string, w io.Writer) error {
	if len(args) != 2 {
		return fmt.Errorf("use bashy refer KIND:ID or bashy open bashy:KIND/ID")
	}
	raw := args[1]
	if args[0] == "refer" {
		l, err := ref.ParseLocator(raw)
		if err != nil {
			return fmt.Errorf("%w; try bashy refer todo:ID", err)
		}
		if l.ScopeKind == "" {
			l.ScopeKind = "owner"
			l.ScopeValue, err = recordLinkOwner()
			if err != nil {
				return err
			}
		}
		link, err := l.URI()
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(w, link)
		return err
	}
	if !strings.HasPrefix(raw, "bashy:") {
		return fmt.Errorf("expected a link; use bashy open bashy:todo/ID")
	}
	if strings.HasPrefix(raw, "bashy://") {
		if target, err := sharedfiles.ParseTarget(raw); err == nil {
			if strings.IndexFunc(target.Path, unicode.IsControl) >= 0 {
				return fmt.Errorf("invalid share path; use bashy open bashy://HOST/files-NAME/PATH")
			}
			return json.NewEncoder(w).Encode(target)
		}
	}
	l, err := ref.ParseLocator(raw)
	if err != nil {
		return err
	}
	if l.ScopeKind == "owner" {
		owner, err := recordLinkOwner()
		if err != nil {
			return err
		}
		if l.ScopeValue != owner {
			return fmt.Errorf("opening another owner's records is unavailable; for a local record use bashy open bashy:KIND/ID")
		}
	}
	wireRefResolvers()
	n, err := lexicon.RefResolvers.Resolve(l.Scheme + ":" + l.Target)
	if err != nil {
		return fmt.Errorf("%w; check the ID with bashy define KIND:ID", err)
	}
	return json.NewEncoder(w).Encode(n)
}
