package workspaces

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/pulse"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/numbers"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetActivity lists what changed in the session workspace that the
// caller may see, newest first.
func (r *Resources) HandleGetActivity(ctx context.Context, in GetActivityInput) (route.Response, error) {
	user := in.User.ID()
	admin, err := in.Workspace.IsAdmin(ctx, user)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to check workspace admin: %w", err)
	}
	events, total, err := r.pulse.Feed(ctx, pulse.FeedParams{
		Workspace: in.WorkspaceID, Viewer: documents.Viewer{User: user, Admin: admin}, Since: in.Since,
		Limit: in.Limit(), Offset: in.Offset(),
	})
	if err != nil {
		return route.Response{}, err
	}
	out := ActivitiesOutput{List: make([]ActivityOutput, 0, len(events))}
	for _, e := range events {
		item := ActivityOutput{
			ID: e.ID, Type: string(e.Type), Actor: e.Actor, At: e.At,
			Target: ActivityTargetOutput{
				Kind: string(e.Target.Kind), ID: e.Target.ID, Name: e.Target.Name,
				Number: numbers.Unsigned[uint64](e.Target.Number),
			},
		}
		if e.Guest != nil {
			item.Guest = &ActivityGuestOutput{ID: e.Guest.ID, Name: e.Guest.Name}
		}
		if e.Project != nil {
			item.Project = &ActivityProjectOutput{ID: e.Project.ID, Name: e.Project.Name, Slug: e.Project.Slug}
		}
		out.List = append(out.List, item)
	}
	resp, restErr := route.MakePaginatedResponse(ctx, out, int64(len(out.List)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetActivityRoute registers GET /activity.
func (r *Resources) RegisterGetActivityRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/activity",
		r.HandleGetActivity,
		route.WithPagination(),
		route.WithResponse(http.StatusOK, &ActivitiesOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "What changed, newest first")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List what changed in the workspace")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the latest events of the session workspace that the caller may see, newest first, 100 a page at most, after since when given: tasks created, completed and reopened, sprints started and closed and milestones completed, in the projects the caller is a member of; pages created and published (approved) they can open, not trashed; members who joined. Each names its actor, its project (null outside projects) and its target.",
		)),
	)
}
