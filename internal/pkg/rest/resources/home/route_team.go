package home

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetTeam lists who the caller works with: their groups, their
// projects that are not archived, and the people of both.
func (r *Resources) HandleGetTeam(ctx context.Context, in TeamInput) (route.Response, error) {
	team, err := r.workspaces.Team(ctx, in.WorkspaceID, in.User.ID())
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the team: %w", err)
	}
	out := TeamOutput{
		Groups:   make([]TeamGroupOutput, 0, len(team.Groups)),
		Projects: make([]TeamProjectOutput, 0, len(team.Projects)),
		People:   slicesteroid.Map(team.People, workspaces.NewWorkspaceMemberOutput),
	}
	for _, g := range team.Groups {
		out.Groups = append(out.Groups, TeamGroupOutput{
			ID:           g.ID,
			Name:         g.Name,
			MembersCount: numbers.Unsigned[uint64](g.MembersCount),
			Members:      slicesteroid.Map(g.Members, workspaces.NewWorkspaceMemberOutput),
		})
	}
	for _, p := range team.Projects {
		out.Projects = append(out.Projects, TeamProjectOutput{
			ID:           p.ID,
			Slug:         p.Slug,
			Name:         p.Name,
			MembersCount: numbers.Unsigned[uint64](p.MembersCount),
			Members:      slicesteroid.Map(p.Members, workspaces.NewWorkspaceMemberOutput),
		})
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterTeamRoute registers GET /team.
func (r *Resources) RegisterTeamRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/team",
		r.HandleGetTeam,
		route.WithResponse(http.StatusOK, &TeamOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Who the caller works with")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Meet my team")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists who the caller works with in the session workspace: the groups they are in and their projects that are not archived, by name, each with up to 100 of its active members, and the distinct people of both (the caller left out), those sharing the most groups and projects first, at most 20.",
		)),
	)
}
