package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// ListProjectGroupsInput pages the project groups.
type ListProjectGroupsInput struct {
	Limit  int `json:"limit,omitempty"  jsonschema:"how many groups to return, 20 by default, 100 at most"`
	Offset int `json:"offset,omitempty" jsonschema:"how many groups to skip, for the next page"`
}

// ListProjectGroupsOutput is a page of project groups.
type ListProjectGroupsOutput struct {
	Groups []ProjectGroup `json:"groups"`
	Total  int64          `json:"total"  jsonschema:"how many groups the user sees, all pages included"`
}

// GetProjectGroupInput designates a project group and pages its projects.
type GetProjectGroupInput struct {
	Group    string `json:"group"              jsonschema:"the group's id or slug"`
	Archived bool   `json:"archived,omitempty" jsonschema:"list its archived projects too"`
	Limit    int    `json:"limit,omitempty"    jsonschema:"how many of its projects to return, 20 by default, 100 at most"`
	Offset   int    `json:"offset,omitempty"   jsonschema:"how many of its projects to skip, for the next page"`
}

// GetProjectGroupOutput is a project group with a page of its projects.
type GetProjectGroupOutput struct {
	ProjectGroup

	ProjectList   []Project `json:"project_list"   jsonschema:"the group's projects the user sees, by name"`
	ProjectsTotal int64     `json:"projects_total" jsonschema:"how many of its projects match, all pages included"`
}

// ProjectGroup is a group of projects of the workspace: its members and
// admins are members and admins of each of its projects, which share its
// label categories, and use its task statuses unless they have their own.
type ProjectGroup struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description,omitempty"`
	Private     bool   `json:"private"               jsonschema:"only its members (and workspace admins) see a private group"`
	Members     int64  `json:"members"               jsonschema:"its members, admins included"`
	Admins      int64  `json:"admins"`
	Projects    int64  `json:"projects"              jsonschema:"its projects the user sees"`
	MyRole      string `json:"my_role"               jsonschema:"the user's role in the group: admin, member or none"`
	CanManage   bool   `json:"can_manage"            jsonschema:"whether the user may change the group: its labels, and moves of projects in or out with move_project (an admin of it or of the workspace)"`
}

// ProjectGroupRef names the group of a project.
type ProjectGroupRef struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Visible bool   `json:"visible" jsonschema:"false for a private group the user is not a member of: only its id and name are given"`
}

// MoveProjectInput moves a project to a group, or out of its group.
type MoveProjectInput struct {
	Project string `json:"project"           jsonschema:"the project's id"`
	Group   string `json:"group"             jsonschema:"the id of the group to move the project to, or none to take it out of its group"`
	DryRun  bool   `json:"dry_run,omitempty" jsonschema:"only check and tell what the move would change: nothing moves"`
}

// MoveProjectOutput is what a move changes, or would change on a dry run.
type MoveProjectOutput struct {
	Project         Project            `json:"project"           jsonschema:"the project, moved (unchanged on a dry run)"`
	Moved           bool               `json:"moved"             jsonschema:"false on a dry run"`
	MembersGained   []MovedMember      `json:"members_gained"    jsonschema:"people who join the project, as admin or not"`
	MembersLost     []MovedMember      `json:"members_lost"      jsonschema:"people who leave the project"`
	AdminsGained    []MovedMember      `json:"admins_gained"     jsonschema:"members who stay and become admins"`
	AdminsLost      []MovedMember      `json:"admins_lost"       jsonschema:"members who stay and stop being admins"`
	SelfLosesAccess bool               `json:"self_loses_access" jsonschema:"the user leaves the project"`
	SelfLosesAdmin  bool               `json:"self_loses_admin"  jsonschema:"the user stays a member but stops being an admin"`
	Labels          []MovedLabel       `json:"labels"            jsonschema:"label categories of the group left that the project's tasks or boards use, and where they go"`
	Conflicts       []MoveConflict     `json:"conflicts"         jsonschema:"label conflicts stopping the move (empty when it can go); fix them, then move again"`
	Statuses        *MovedTaskStatuses `json:"statuses"          jsonschema:"what the move does to the project's task statuses; null when they stay"`
}

// MovedMember is a member whose rights a move changes.
type MovedMember struct {
	UserRef

	Admin bool `json:"admin" jsonschema:"joins as admin (gained), or was an admin (lost)"`
}

// MovedLabel is what a move does with a label category of the group left.
type MovedLabel struct {
	Category string `json:"category"`
	Action   string `json:"action"   jsonschema:"matched: its tasks and boards go to the target group's category of the same name; copied: the category is copied into the project with all its values"`
	Tasks    int64  `json:"tasks"    jsonschema:"the project's tasks using it, archived and completed included"`
	Boards   int64  `json:"boards"   jsonschema:"the project's boards filtering on it"`
}

// MoveConflict is a reason the project cannot move to the target group.
type MoveConflict struct {
	Code  string   `json:"code"  jsonschema:"category_name_used: a project category whose name the target group uses; short_name_used: a category whose short name it uses; value_missing: a used value the target group's category lacks; single_value: a task has several values of a category the target group's takes one of"`
	Names []string `json:"names" jsonschema:"the categories it is about, or category::value for value_missing"`
}

// MovedTaskStatuses is what a move does to the project's task statuses.
type MovedTaskStatuses struct {
	Kind        string   `json:"kind"                   jsonschema:"copied: the project keeps a copy of its group's statuses as its own, no task changes status; replaced: its statuses go and it uses the target group's"`
	Removed     []string `json:"removed,omitempty"      jsonschema:"replaced only: the statuses the project loses, by name"`
	TasksReset  int64    `json:"tasks_reset,omitempty"  jsonschema:"replaced only: the tasks going back to todo (done and archived ones keep their state)"`
	BoardsReset []string `json:"boards_reset,omitempty" jsonschema:"replaced only: the boards whose columns named statuses, which then show every status, by name"`
}

// groupNone is how move_project names no group.
const groupNone = "none"

// registerGroupTools adds the tools on project groups.
func (h *Handler) registerGroupTools(full, read *sdk.Server) {
	addTool(h, full, read, toolSpec{
		name:  "list_project_groups",
		title: "List project groups",
		description: "Lists the project groups of the workspace the user can see, by name, with their counts " +
			"and the user's role. A group's members and admins are members and admins of each of its projects.",
	}, h.listProjectGroups)
	addTool(h, full, read, toolSpec{
		name:  "get_project_group",
		title: "Get a project group",
		description: "Gets a project group by id or slug, with its projects the user can see. Its label " +
			"categories are listed by list_labels with group.",
	}, h.getProjectGroup)
	addTool(h, full, read, toolSpec{
		name:  "move_project",
		title: "Move a project",
		description: "Moves a project to another project group, or out of its group (group: none). The " +
			"project's own members stay; its group's leave and the target group's join. Its labels follow it " +
			"(matched to the target group's categories or copied), and its task statuses change: joining a " +
			"group, it uses the group's (its tasks in a status go back to todo); leaving for none, it keeps a " +
			"copy. Admins of the project who are also admins of its current and target groups, or workspace " +
			"admins. Try it with dry_run first and tell the user what changes.",
		write:       true,
		destructive: true,
	}, h.moveProject)
}

func (h *Handler) listProjectGroups(
	ctx context.Context,
	c *Caller,
	in ListProjectGroupsInput,
) (ListProjectGroupsOutput, *oauth.Target, error) {
	limit, offset := page(in.Limit, in.Offset)
	list, total, err := h.projects.ListGroups(ctx, c.Workspace.ID(), h.projectActor(c), limit, offset)
	if err != nil {
		return ListProjectGroupsOutput{}, nil, groupError(err)
	}
	out := ListProjectGroupsOutput{Groups: make([]ProjectGroup, 0, len(list)), Total: total}
	for _, g := range list {
		out.Groups = append(out.Groups, projectGroupOut(g))
	}
	return out, nil, nil
}

func (h *Handler) getProjectGroup(
	ctx context.Context,
	c *Caller,
	in GetProjectGroupInput,
) (GetProjectGroupOutput, *oauth.Target, error) {
	g, err := h.visibleGroup(ctx, c, in.Group)
	if err != nil {
		return GetProjectGroupOutput{}, nil, err
	}
	params := projects.ListParams{
		Workspace:              c.Workspace.ID(),
		Caller:                 c.User.ID(),
		CallerIsWorkspaceAdmin: c.Admin,
		Group:                  new(g.ID),
		Archived:               projects.ArchivedHide,
	}
	if in.Archived {
		params.Archived = projects.ArchivedShow
	}
	params.Limit, params.Offset = page(in.Limit, in.Offset)
	list, total, err := h.projects.List(ctx, params)
	if err != nil {
		return GetProjectGroupOutput{}, nil, fmt.Errorf("failed to list the projects of a group: %w", err)
	}
	out := GetProjectGroupOutput{ProjectGroup: projectGroupOut(g), ProjectsTotal: total}
	out.ProjectList, err = h.projectsOut(ctx, c, list)
	if err != nil {
		return GetProjectGroupOutput{}, nil, err
	}
	return out, groupTarget(g), nil
}

func (h *Handler) moveProject(
	ctx context.Context,
	c *Caller,
	in MoveProjectInput,
) (MoveProjectOutput, *oauth.Target, error) {
	p, err := h.visibleProject(ctx, c, in.Project)
	if err != nil {
		return MoveProjectOutput{}, nil, err
	}
	var target *types.IDV7
	switch raw := strings.TrimSpace(in.Group); {
	case raw == "":
		return MoveProjectOutput{}, nil, Invalid("group is a group's id, or none to take the project out of its group")
	case strings.EqualFold(raw, groupNone):
	default:
		id, perr := parseID("group", raw)
		if perr != nil {
			return MoveProjectOutput{}, nil, perr
		}
		target = &id
	}
	preview, err := h.projects.MoveToGroup(ctx, p.ID(), projects.MoveParams{
		Group: target, Actor: h.projectActor(c), DryRun: in.DryRun,
	})
	if err != nil {
		return MoveProjectOutput{}, nil, groupError(err)
	}
	if !in.DryRun {
		if p, err = h.visibleProject(ctx, c, in.Project); err != nil {
			return MoveProjectOutput{}, nil, err
		}
	}
	out := h.moveOut(ctx, c, preview)
	out.Moved = !in.DryRun
	if out.Project, err = h.projectWithGroup(ctx, c, p); err != nil {
		return MoveProjectOutput{}, nil, err
	}
	return out, projectTarget(p), nil
}

// visibleGroup finds a project group of the workspace the caller sees, by
// id or slug.
func (h *Handler) visibleGroup(ctx context.Context, c *Caller, raw string) (projects.ProjectGroup, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return projects.ProjectGroup{}, Invalid("group is the group's id or slug")
	}
	var (
		g   projects.ProjectGroup
		err error
	)
	if id, idErr := types.NewIDV7(raw); idErr == nil {
		g, err = h.projects.GetGroup(ctx, id, h.projectActor(c))
		if err == nil && g.Workspace != c.Workspace.ID() {
			err = projects.ErrNoSuchGroup
		}
	} else {
		g, err = h.projects.GetGroupBySlug(ctx, c.Workspace.ID(), raw, h.projectActor(c))
	}
	if err != nil {
		return projects.ProjectGroup{}, groupError(err)
	}
	return g, nil
}

// groupID reads a project group's id, or finds it by slug among the
// groups the caller sees.
func (h *Handler) groupID(ctx context.Context, c *Caller, raw string) (types.IDV7, error) {
	raw = strings.TrimSpace(raw)
	if id, err := types.NewIDV7(raw); err == nil {
		return id, nil
	}
	g, err := h.visibleGroup(ctx, c, raw)
	if err != nil {
		return types.IDV7{}, err
	}
	return g.ID, nil
}

// managedGroup finds a project group the caller may change: an admin of
// it or of the workspace.
func (h *Handler) managedGroup(ctx context.Context, c *Caller, raw string) (projects.ProjectGroup, error) {
	g, err := h.visibleGroup(ctx, c, raw)
	if err != nil {
		return projects.ProjectGroup{}, err
	}
	if !g.CanManage {
		return projects.ProjectGroup{}, groupError(projects.ErrNotGroupAdmin)
	}
	return g, nil
}

// moveOut writes what a move changes, without the project.
func (h *Handler) moveOut(ctx context.Context, c *Caller, preview *projects.MovePreview) MoveProjectOutput {
	nicknames := h.useNicknames(ctx, c.Workspace.ID())
	members := func(list []projects.ProjectMember) []MovedMember {
		out := make([]MovedMember, 0, len(list))
		for _, m := range list {
			out = append(out, MovedMember{UserRef: memberRef(m, nicknames), Admin: m.IsAdmin})
		}
		return out
	}
	out := MoveProjectOutput{
		MembersGained:   members(preview.MembersGained),
		MembersLost:     members(preview.MembersLost),
		AdminsGained:    members(preview.AdminsGained),
		AdminsLost:      members(preview.AdminsLost),
		SelfLosesAccess: preview.SelfLosesAccess,
		SelfLosesAdmin:  preview.SelfLosesAdmin,
		Labels:          make([]MovedLabel, 0, len(preview.Categories)),
		Conflicts:       moveConflictsOut(preview.Conflicts),
		Statuses:        movedStatusesOut(preview.Statuses),
	}
	for _, cat := range preview.Categories {
		action := "copied"
		if cat.Target != nil {
			action = "matched"
		}
		out.Labels = append(out.Labels, MovedLabel{
			Category: cat.Category.Name, Action: action, Tasks: cat.Tasks, Boards: cat.Boards,
		})
	}
	return out
}

// projectsOut writes projects, with their groups as the caller sees them.
func (h *Handler) projectsOut(ctx context.Context, c *Caller, list []projects.Project) ([]Project, error) {
	ids := make([]types.IDV7, 0, len(list))
	for _, p := range list {
		if g := p.Group(); g != nil {
			ids = append(ids, *g)
		}
	}
	var refs map[types.IDV7]projects.GroupRef
	if len(ids) > 0 {
		var err error
		if refs, err = h.projects.GroupRefs(ctx, ids, h.projectActor(c)); err != nil {
			return nil, fmt.Errorf("failed to read the groups of projects: %w", err)
		}
	}
	out := make([]Project, 0, len(list))
	for _, p := range list {
		out = append(out, projectOut(p, refs))
	}
	return out, nil
}

// projectWithGroup writes a project, with its group as the caller sees it.
func (h *Handler) projectWithGroup(ctx context.Context, c *Caller, p projects.Project) (Project, error) {
	list, err := h.projectsOut(ctx, c, []projects.Project{p})
	if err != nil {
		return Project{}, err
	}
	return list[0], nil
}

// memberRef names a project member.
func memberRef(m projects.ProjectMember, nicknames bool) UserRef {
	names := users.Names{FirstName: &m.FirstName, LastName: &m.LastName, NickName: &m.Nickname}
	return UserRef{ID: m.UserID.String(), Name: names.DisplayName(m.Email, nicknames), Email: m.Email}
}

func projectGroupOut(g projects.ProjectGroup) ProjectGroup {
	return ProjectGroup{
		ID:          g.ID.String(),
		Name:        g.Name,
		Slug:        g.Slug,
		Description: g.Description,
		Private:     g.Private,
		Members:     g.MembersCount,
		Admins:      g.AdminsCount,
		Projects:    g.ProjectsCount,
		MyRole:      string(g.MyRole),
		CanManage:   g.CanManage,
	}
}

func moveConflictsOut(list []labels.Conflict) []MoveConflict {
	out := make([]MoveConflict, 0, len(list))
	for _, c := range list {
		out = append(out, MoveConflict{Code: c.Code, Names: c.Names})
	}
	return out
}

func movedStatusesOut(c *projects.StatusesChange) *MovedTaskStatuses {
	if c == nil {
		return nil
	}
	out := &MovedTaskStatuses{Kind: c.Kind, Removed: c.Removed, TasksReset: c.TasksReset}
	for _, b := range c.BoardsReset {
		out.BoardsReset = append(out.BoardsReset, b.Name)
	}
	return out
}

// groupTarget is a project group, for the call history.
func groupTarget(g projects.ProjectGroup) *oauth.Target {
	return &oauth.Target{Type: "project_group", ID: g.ID.String(), Label: g.Name}
}

// groupError tells the app why a project group call failed, or keeps an
// unexpected error to log.
func groupError(err error) error {
	var conflicts *projects.MoveConflictsError
	switch {
	case errors.As(err, &conflicts):
		names := make([]string, 0, len(conflicts.Conflicts))
		for _, c := range conflicts.Conflicts {
			names = append(names, c.Code+": "+strings.Join(c.Names, ", "))
		}
		return Invalid("the project's labels conflict with the target group's (%s): rename or merge them, "+
			"then move again; dry_run lists them", strings.Join(names, "; "))
	case errors.Is(err, projects.ErrNoSuchGroup):
		return Invalid("no such project group, or the user cannot see it: see list_project_groups")
	case errors.Is(err, projects.ErrNotGroupAdmin):
		return Denied("only admins of the project group (or of the workspace) can do this")
	default:
		return projectError(err)
	}
}

// inheritedError tells the app a change was refused because the project's
// group gives what it is about, naming the group.
func inheritedError(err error) error {
	inherited, _ := errors.AsType[*projects.InheritedError](err)
	group := fmt.Sprintf("%q (%s)", inherited.Group.Name, inherited.Group.ID)
	switch {
	case errors.Is(err, labels.ErrCategoryManagedByGroup):
		return Invalid("this label category belongs to the project group %s: change it there, "+
			"with the label tools' group instead of project", group)
	case errors.Is(err, projects.ErrTaskStatusManagedByGroup):
		return Invalid("the project uses the task statuses of its project group %s: they change in the group", group)
	case errors.Is(err, projects.ErrProjectMemberInherited):
		return Invalid("this person is a member of the project through its project group %s: "+
			"they leave the group instead", group)
	case errors.Is(err, projects.ErrProjectAdminInherited):
		return Invalid("this person is an admin of the project through its project group %s: "+
			"their admin right changes in the group", group)
	default:
		return Invalid("the project group %s manages this: change it in the group", group)
	}
}
