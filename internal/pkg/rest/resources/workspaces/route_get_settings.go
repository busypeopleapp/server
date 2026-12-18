package workspaces

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetSettings lists the settings of the session workspace, with their
// effective values and bounds. Workspace admins also get the contact of the
// instance administrators, when the instance gives one, and how many
// members the allowed email domains exclude.
func (r *Resources) HandleGetSettings(ctx context.Context, in GetSettingsInput) (route.Response, error) {
	list, err := r.wsSettings.List(ctx, in.WorkspaceID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list workspace settings: %w", err)
	}
	out := getWorkspaceSettingsOutput(list, locale.Get(ctx))
	admin, err := r.ws.IsAdmin(ctx, in.WorkspaceID, in.Session.User)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to check admin rights: %w", err)
	}
	if admin {
		if out.InstanceContact, err = r.instanceContact(ctx); err != nil {
			return route.Response{}, err
		}
		if err = r.setExcludedMembers(ctx, in.WorkspaceID, &out); err != nil {
			return route.Response{}, err
		}
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterGetSettingsRoute registers GET /settings.
func (r *Resources) RegisterGetSettingsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/settings",
		r.HandleGetSettings,
		route.WithResponse(
			http.StatusOK,
			&WorkspaceSettingsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Workspace settings"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List workspace settings")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Returns every setting of the session workspace with its effective value, default and bounds. Workspace admins also get instance_contact, how to reach the instance administrators, when the instance gives one, and excluded_members on auth.allowed_email_domains.",
			),
		),
	)
}

// instanceContact is the contact of the instance administrators, for
// workspace admins only: other members get none, so that they do not all
// reach out.
func (r *Resources) instanceContact(ctx context.Context) (string, error) {
	contact, err := r.instance.GetString(ctx, settings.CommonCategory, settings.CommonAdminContact)
	if err != nil {
		return "", fmt.Errorf("failed to read the instance admin contact: %w", err)
	}
	return strings.TrimSpace(contact), nil
}

// setExcludedMembers sets, on the allowed email domains setting of out, how
// many active members have an email outside its domains.
func (r *Resources) setExcludedMembers(ctx context.Context, workspace types.IDV7, out *WorkspaceSettingsOutput) error {
	for i := range out.List {
		if out.List[i].Key != string(workspacesettings.AllowedEmailDomains) {
			continue
		}
		count, err := r.ws.ExcludedMembersCount(ctx, workspace, workspacesettings.SplitDomains(out.List[i].Value))
		if err != nil {
			return fmt.Errorf("failed to count the members outside the allowed email domains: %w", err)
		}
		out.List[i].ExcludedMembers = &count
	}
	return nil
}
