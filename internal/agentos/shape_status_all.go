package agentos

import (
	"context"
	"errors"
	"fmt"

	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/src"
)

var shapeRegisteredApps = func() ([]fleet.App, []error) { return fleet.New().Apps() }

func executeShapeStatusAll(ctx context.Context, r shapeCLIRequest) (any, error) {
	if r.Remote != "" {
		return nil, errors.New("shape: status --all is local only; run bashy shape status APP --remote URL")
	}
	records, errs := shapeRegisteredApps()
	if len(errs) > 0 {
		return nil, fmt.Errorf("shape: cannot enumerate apps: %w; run bashy app list", errors.Join(errs...))
	}
	var apps []shape.App
	for _, record := range records {
		if !record.IsShaped() {
			continue
		}
		app, err := shapeAppLookup(record.Name)
		if err != nil {
			return nil, fmt.Errorf("shape: cannot resolve app %q: %w; run bashy shape status %s", record.Name, err, record.Name)
		}
		hostKind := app.Shaping != nil && app.Shaping.Kind != "" && app.Shaping.Kind != "web"
		profilePage := app.Shaping != nil && app.Shaping.ProfilePage != nil
		if !hostKind && !profilePage {
			if line := siteHostOwnerLine(); line != "" && shapeLocalOnHostLine(app.Name, r.User, line) {
				app.Owner = line
			}
		}
		apps = append(apps, app)
	}
	caller := shape.Caller{Principal: r.User, Actor: r.Actor, RepresentedUser: r.User}
	status, err := shape.StatusAllApps(ctx, shapeServiceOptions(src.Home()), caller, apps)
	if err != nil {
		return nil, err
	}
	return status, nil
}
