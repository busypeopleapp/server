package workspaces

import (
	"context"

	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

const (
	// MaxTeamMembers caps the members listed for each group or project of
	// a [Team].
	MaxTeamMembers = 100
	// MaxTeamPeople caps the people of a [Team].
	MaxTeamPeople = 20
)

// Team is who a member works with: their groups, their projects that
// are not archived, and the people of both.
type Team struct {
	Groups   []TeamGroup
	Projects []TeamProject
	// People are the distinct members of the groups and projects but the
	// member, those sharing the most of them first, then by name; at most
	// [MaxTeamPeople].
	People []WorkspaceMember
}

// TeamGroup is a group of a [Team].
type TeamGroup struct {
	ID           types.IDV7
	Name         string
	MembersCount int64
	// Members are the active members, at most [MaxTeamMembers], by name.
	Members []WorkspaceMember
}

// TeamProject is a project of a [Team].
type TeamProject struct {
	ID           types.IDV7
	Slug         string
	Name         string
	MembersCount int64
	// Members are the active members, at most [MaxTeamMembers], by name.
	Members []WorkspaceMember
}

// Team returns the team of a member of a workspace: the groups they are
// in and their projects that are not archived, by name, each with its
// active members, and the people of both.
func (i *Instance) Team(ctx context.Context, workspace, user types.IDV7) (Team, error) {
	q := i.db.Read().GetRepository()
	var (
		groups   []*repository.SelectTeamGroupsRow
		projects []*repository.SelectTeamProjectsRow
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		var err error
		groups, err = q.SelectTeamGroups(gctx, &repository.SelectTeamGroupsParams{UserID: user, Workspace: workspace})
		return err
	})
	g.Go(func() error {
		var err error
		projects, err = q.SelectTeamProjects(gctx, &repository.SelectTeamProjectsParams{
			UserID: user, Workspace: workspace,
		})
		return err
	})
	if err := g.Wait(); err != nil {
		i.logger.Warn("failed to list the team's groups and projects", zap.Error(err))
		return Team{}, db.Error(err)
	}

	groupIDs := make([]types.IDV7, 0, len(groups))
	for _, r := range groups {
		groupIDs = append(groupIDs, r.ID)
	}
	projectIDs := make([]types.IDV7, 0, len(projects))
	for _, r := range projects {
		projectIDs = append(projectIDs, r.ID)
	}
	members, people, err := i.teamMembers(ctx, workspace, user, groupIDs, projectIDs)
	if err != nil {
		return Team{}, err
	}
	return i.buildTeam(ctx, workspace, groups, projects, members, people)
}

// teamMembers lists the members of each group and project, by team, and
// the people of the team.
func (i *Instance) teamMembers(
	ctx context.Context,
	workspace, user types.IDV7,
	groups, projects []types.IDV7,
) ([]*repository.SelectTeamMembersRow, []types.IDV7, error) {
	if len(groups) == 0 && len(projects) == 0 {
		return nil, nil, nil
	}
	q := i.db.Read().GetRepository()
	var (
		members []*repository.SelectTeamMembersRow
		people  []types.IDV7
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		var err error
		members, err = q.SelectTeamMembers(gctx, &repository.SelectTeamMembersParams{
			MaxMembers: MaxTeamMembers,
			Groups:     groups,
			Projects:   projects,
			Workspace:  workspace,
		})
		return err
	})
	g.Go(func() error {
		var err error
		people, err = q.SelectTeamPeople(gctx, &repository.SelectTeamPeopleParams{
			Workspace: workspace,
			MaxPeople: MaxTeamPeople,
			Groups:    groups,
			Projects:  projects,
			UserID:    user,
		})
		return err
	})
	if err := g.Wait(); err != nil {
		i.logger.Warn("failed to list the team's members", zap.Error(err))
		return nil, nil, db.Error(err)
	}
	return members, people, nil
}

// buildTeam reads the members of the team at once and assembles it.
func (i *Instance) buildTeam(
	ctx context.Context,
	workspace types.IDV7,
	groups []*repository.SelectTeamGroupsRow,
	projects []*repository.SelectTeamProjectsRow,
	members []*repository.SelectTeamMembersRow,
	people []types.IDV7,
) (Team, error) {
	seen := make(map[types.IDV7]struct{}, len(people))
	ids := make([]types.IDV7, 0, len(people))
	for _, id := range people {
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for _, m := range members {
		if _, ok := seen[m.User]; !ok {
			seen[m.User] = struct{}{}
			ids = append(ids, m.User)
		}
	}
	read, err := i.GetMembers(ctx, workspace, ids)
	if err != nil {
		return Team{}, err
	}
	byID := make(map[types.IDV7]WorkspaceMember, len(read))
	for _, m := range read {
		byID[m.UserID] = m
	}
	byTeam := make(map[types.IDV7][]WorkspaceMember)
	for _, m := range members {
		if member, ok := byID[m.User]; ok {
			byTeam[m.Team] = append(byTeam[m.Team], member)
		}
	}

	team := Team{
		Groups:   make([]TeamGroup, 0, len(groups)),
		Projects: make([]TeamProject, 0, len(projects)),
		People:   make([]WorkspaceMember, 0, len(people)),
	}
	for _, g := range groups {
		team.Groups = append(team.Groups, TeamGroup{
			ID: g.ID, Name: g.Name, MembersCount: g.MembersCount, Members: orEmpty(byTeam[g.ID]),
		})
	}
	for _, p := range projects {
		team.Projects = append(team.Projects, TeamProject{
			ID: p.ID, Slug: p.Slug, Name: p.Name, MembersCount: p.MembersCount, Members: orEmpty(byTeam[p.ID]),
		})
	}
	for _, id := range people {
		if member, ok := byID[id]; ok {
			team.People = append(team.People, member)
		}
	}
	return team, nil
}

// orEmpty is the members, an empty list rather than nil.
func orEmpty(members []WorkspaceMember) []WorkspaceMember {
	if members == nil {
		return []WorkspaceMember{}
	}
	return members
}
