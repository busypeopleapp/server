package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// DefaultUpcomingSprints is how many sprints after the current one
// list_sprints gives when not told.
const DefaultUpcomingSprints = 3

// ProjectInput designates a project.
type ProjectInput struct {
	Project string `json:"project" jsonschema:"the project's id"`
}

// ListLabelsInput designates a project, or a project group.
type ListLabelsInput struct {
	Project string `json:"project,omitempty" jsonschema:"the project's id; or group"`
	Group   string `json:"group,omitempty"   jsonschema:"for the labels of a project group: the group's id or slug, instead of project"`
}

// ListLabelsOutput are the label categories of a project.
type ListLabelsOutput struct {
	Categories []LabelCategory `json:"categories"`
}

// LabelCategory is a label category and its values: a task's label is
// written `category::value`.
type LabelCategory struct {
	Name        string       `json:"name"`
	Scope       string       `json:"scope"                 jsonschema:"project for a category of the project's own, group for one of its project group, shared by the group's projects and changed with the label tools' group"`
	Short       string       `json:"short,omitempty"       jsonschema:"a short name, shown where space is short"`
	Description string       `json:"description,omitempty"`
	Color       string       `json:"color,omitempty"       jsonschema:"its color, as #rrggbb"`
	Priority    int16        `json:"priority"              jsonschema:"from 0 (shown first) to 5 (shown last)"`
	Multiple    bool         `json:"multiple"              jsonschema:"whether a task may have several values of the category"`
	Values      []LabelValue `json:"values"`
}

// LabelValue is a value of a label category.
type LabelValue struct {
	Name        string `json:"name"`
	Label       string `json:"label"                 jsonschema:"the label as tools take it: category::value"`
	Short       string `json:"short,omitempty"`
	Description string `json:"description,omitempty"`
	Color       string `json:"color,omitempty"       jsonschema:"its color, as #rrggbb"`
}

// ListSprintsInput designates a project's sprints.
type ListSprintsInput struct {
	Project  string `json:"project"            jsonschema:"the project's id"`
	Upcoming *int   `json:"upcoming,omitempty" jsonschema:"how many sprints after the current one to list, 3 by default"`
	Limit    int    `json:"limit,omitempty"    jsonschema:"how many sprints to return, 20 by default, 100 at most"`
	Offset   int    `json:"offset,omitempty"   jsonschema:"how many sprints to skip, for the next page"`
}

// ListSprintsOutput are the sprints of a project.
type ListSprintsOutput struct {
	Enabled    bool     `json:"enabled"               jsonschema:"whether the project plans its tasks in sprints"`
	StartDay   string   `json:"start_day,omitempty"   jsonschema:"the day of the week sprints start on (kept while sprints are off)"`
	LengthDays int32    `json:"length_days,omitempty" jsonschema:"how many days a sprint lasts (kept while sprints are off)"`
	BeginDate  string   `json:"begin_date,omitempty"  jsonschema:"the first day of sprint 1, YYYY-MM-DD (kept while sprints are off)"`
	Current    int32    `json:"current,omitempty"     jsonschema:"the number of the current sprint"`
	Sprints    []Sprint `json:"sprints"`
	Total      int64    `json:"total"                 jsonschema:"how many sprints there are, all pages included"`
}

// Sprint is a sprint of a project.
type Sprint struct {
	Number    int32     `json:"number"`
	StartDate time.Time `json:"start_date"`
	EndDate   time.Time `json:"end_date"   jsonschema:"the last day of the sprint, included"`
	Current   bool      `json:"current"`
	Closed    bool      `json:"closed"     jsonschema:"a closed sprint takes no more tasks"`
	Tasks     int64     `json:"tasks"`
	DoneTasks int64     `json:"done_tasks" jsonschema:"tasks of the sprint completed or archived"`
}

// ListMilestonesOutput are the milestones of a project.
type ListMilestonesOutput struct {
	Enabled    bool        `json:"enabled"    jsonschema:"whether the project uses milestones"`
	Milestones []Milestone `json:"milestones"`
}

// Milestone is a milestone of a project.
type Milestone struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	DueDate     *time.Time `json:"due_date,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	Tasks       int64      `json:"tasks"`
	Description string     `json:"description,omitempty"  jsonschema:"the milestone's description, in Markdown; given by get_milestone only"`
}

// MilestoneInput designates a milestone of a project.
type MilestoneInput struct {
	Project   string `json:"project"   jsonschema:"the project's id"`
	Milestone string `json:"milestone" jsonschema:"the milestone's name or id (see list_milestones)"`
}

// CreateMilestoneInput is a new milestone.
type CreateMilestoneInput struct {
	Project     string `json:"project"               jsonschema:"the project's id"`
	Name        string `json:"name"                  jsonschema:"the milestone's name, unique in the project, 128 characters at most"`
	DueDate     string `json:"due_date,omitempty"    jsonschema:"when the milestone is due (RFC 3339 or YYYY-MM-DD)"`
	Description string `json:"description,omitempty" jsonschema:"the milestone's description, in rich Markdown (headings, checklists and their {task=...} links, tables, Mermaid diagrams, callouts...: see the server instructions)"`
}

// UpdateMilestoneInput changes a milestone: only the fields given.
type UpdateMilestoneInput struct {
	Project     string  `json:"project"               jsonschema:"the project's id"`
	Milestone   string  `json:"milestone"             jsonschema:"the milestone's name or id (see list_milestones)"`
	Name        *string `json:"name,omitempty"        jsonschema:"the new name, unique in the project"`
	DueDate     *string `json:"due_date,omitempty"    jsonschema:"the new due date (RFC 3339 or YYYY-MM-DD), or an empty string to clear it"`
	Description *string `json:"description,omitempty" jsonschema:"the new description, in rich Markdown (see the server instructions): it replaces the whole description"`
	Completed   *bool   `json:"completed,omitempty"   jsonschema:"complete the milestone, or reopen it"`
}

// DeleteMilestoneOutput tells a milestone was deleted.
type DeleteMilestoneOutput struct {
	Deleted bool   `json:"deleted"`
	Name    string `json:"name"    jsonschema:"the name of the deleted milestone"`
	Tasks   int64  `json:"tasks"   jsonschema:"how many tasks it had, which now have no milestone"`
}

// ListProjectMembersInput finds members of a project.
type ListProjectMembersInput struct {
	Project string `json:"project"          jsonschema:"the project's id"`
	Query   string `json:"query,omitempty"  jsonschema:"words of the name, nickname or email"`
	Limit   int    `json:"limit,omitempty"  jsonschema:"how many members to return, 20 by default, 100 at most"`
	Offset  int    `json:"offset,omitempty" jsonschema:"how many members to skip, for the next page"`
}

// ListProjectMembersOutput is a page of project members.
type ListProjectMembersOutput struct {
	Members []ProjectMember `json:"members"`
	Total   int64           `json:"total"   jsonschema:"how many members match, all pages included"`
}

// ProjectMember is a member of a project.
type ProjectMember struct {
	UserRef

	Admin     bool     `json:"admin"               jsonschema:"whether they administer the project"`
	Position  string   `json:"position,omitempty"  jsonschema:"their job or role in the workspace"`
	MemberVia []string `json:"member_via"          jsonschema:"where their membership comes from: project (the project's own members), group (its project group's members), or both; one only the group gives leaves the project by leaving the group"`
	AdminVia  []string `json:"admin_via,omitempty" jsonschema:"for an admin, where the right comes from: project, group, or both; one only the group gives changes in the group"`
}

// GetTaskHistoryInput designates a task's history.
type GetTaskHistoryInput struct {
	Task   string `json:"task"             jsonschema:"the task's id, or its number like #123"`
	Limit  int    `json:"limit,omitempty"  jsonschema:"how many entries to return, 20 by default, 100 at most"`
	Offset int    `json:"offset,omitempty" jsonschema:"how many entries to skip, for the next page"`
}

// GetTaskHistoryOutput is a page of a task's history, newest first.
type GetTaskHistoryOutput struct {
	Entries []HistoryEntry `json:"entries"`
	Total   int64          `json:"total"   jsonschema:"how many entries there are, all pages included"`
}

// HistoryEntry is something done to a task.
type HistoryEntry struct {
	User   *UserRef  `json:"user"              jsonschema:"who did it; null for a former member, erased from the workspace"`
	Action string    `json:"action"            jsonschema:"create, update, comment, complete, archive or delete"`
	Field  string    `json:"field,omitempty"   jsonschema:"for an update, what changed: name, description, status, assignee, due_date, milestone, sprint, labels, position, parent...; reopened for a complete that reopened the task, unarchived for an archive that restored it"`
	Parent string    `json:"parent,omitempty"  jsonschema:"for a parent change, the task it was moved under, as #123 and its name (its id once deleted); absent when it was made a task of its own"`
	Left   string    `json:"left,omitempty"    jsonschema:"for the milestone or sprint update a move under a parent records, what the task left: the milestone's name (its id when unknown), or sprint and its number"`
	From   string    `json:"from,omitempty"    jsonschema:"for a status change, the status the task left: its name (its id when unknown), or todo"`
	To     string    `json:"to,omitempty"      jsonschema:"for a status change, the status the task reached: its name (its id when unknown), or todo"`
	At     time.Time `json:"at"`
	ViaApp string    `json:"via_app,omitempty" jsonschema:"the AI app it was done with, through MCP, acting as the user; absent when done in BusyPeople"`
}

// MoveTaskInput moves a task on the board.
type MoveTaskInput struct {
	Task    string  `json:"task"              jsonschema:"the task's id, or its number like #123"`
	Parent  *string `json:"parent,omitempty"  jsonschema:"the task to make it a sub-task of (id or #123), a top-level task of the project, or none to make it a task of its own; its parent is kept when not given"`
	Status  *string `json:"status,omitempty"  jsonschema:"the status (column) to move it to, by name or id, or todo; its status is kept when not given"`
	After   string  `json:"after,omitempty"   jsonschema:"the task to put it right after (id or #123), in the target column, or among the target parent's sub-tasks for a sub-task; on top when not given"`
	Reopen  bool    `json:"reopen,omitempty"  jsonschema:"also mark a completed task not completed; a status that completes tasks wins over it"`
	Comment *string `json:"comment,omitempty" jsonschema:"a comment to add to the task, in rich Markdown (paragraphs, lists, quotes, code blocks, mentions, links and text marks; no headings or tables): it opens a thread on the task, tied to the change of status the move makes, if any; saved with the move or not at all"`
}

// registerPlanningTools adds the tools on what plans a project's tasks
// (labels, sprints, milestones, members), their history, and moves.
func (h *Handler) registerPlanningTools(full, read *sdk.Server) {
	addTool(h, full, read, toolSpec{
		name:  "list_labels",
		title: "List labels",
		description: "Lists the label categories of a project and their values, its group's included (scope " +
			"group): what tasks are labeled with, as category::value, and what list_tasks filters on. With " +
			"group instead of project, those of a project group. create_label, update_label and delete_label " +
			"change them.",
	}, h.listLabels)
	addTool(h, full, read, toolSpec{
		name:  "list_sprints",
		title: "List sprints",
		description: "Lists the sprints of a project, from the first to a few after the current one, with their " +
			"dates and task counts. Tells too whether the project uses sprints, and their settings. close_sprint " +
			"closes the current one, and only it moves on: the current sprint may have ended. " +
			"update_sprint_settings turns sprints on or off and changes their settings.",
	}, h.listSprints)
	addTool(h, full, read, toolSpec{
		name:  "list_milestones",
		title: "List milestones",
		description: "Lists the milestones of a project. Tells too whether the project uses milestones. " +
			"get_milestone gives one with its description; create_milestone, update_milestone and " +
			"delete_milestone change them.",
	}, h.listMilestones)
	addTool(h, full, read, toolSpec{
		name:  "get_milestone",
		title: "Get a milestone",
		description: "Gets a milestone of a project by name or id: its due date, completion, task count and " +
			"description in Markdown.",
	}, h.getMilestone)
	addTool(h, full, read, toolSpec{
		name:  "create_milestone",
		title: "Create a milestone",
		description: "Creates a milestone in a project that uses milestones, with an optional due date and rich " +
			"Markdown description. Project and workspace admins only. Tasks join it through create_task or " +
			"update_task.",
		write: true,
	}, h.createMilestone)
	addTool(h, full, read, toolSpec{
		name:  "update_milestone",
		title: "Update a milestone",
		description: "Changes a milestone: name, due date, description (replaced as a whole), or completes or " +
			"reopens it. Only the fields given change. Project and workspace admins only.",
		write:       true,
		destructive: true,
	}, h.updateMilestone)
	addTool(h, full, read, toolSpec{
		name:  "delete_milestone",
		title: "Delete a milestone",
		description: "Deletes a milestone of a project, by name or id, and its description: its tasks stay, " +
			"without milestone, and boards stop filtering on it. It cannot be undone: to keep a reached " +
			"milestone, complete it with update_milestone instead. Project and workspace admins only.",
		write:       true,
		destructive: true,
	}, h.deleteMilestone)
	addTool(h, full, read, toolSpec{
		name:  "list_project_members",
		title: "List project members",
		description: "Lists the members of a project, who tasks can be assigned to, maybe found by name, " +
			"nickname or email, with where their membership and admin right come from: the project, its " +
			"group, or both.",
	}, h.listProjectMembers)
	addTool(h, full, read, toolSpec{
		name:  "get_task_history",
		title: "Get a task's history",
		description: "Gets what was done to a task, newest first: who created, changed (and which field), " +
			"commented, completed or archived it, and when; for a move under another task or out of one, " +
			"the new parent (none when it became a task of its own); a task moved under a parent also " +
			"logs the milestone and sprint it left.",
	}, h.getTaskHistory)
	addTool(h, full, read, toolSpec{
		name:  "move_task",
		title: "Move a task",
		description: "Moves a task on the project's board: to another status (column), and to a place in it, " +
			"right after another task or on top. A sub-task moves among its siblings. With parent, it makes the " +
			"task a sub-task of another task, or (none) a task of its own: a task with sub-tasks cannot become " +
			"one, and a task made a sub-task leaves its milestone and sprint. A status that completes (see " +
			"list_task_statuses) completes the task, and leaving it for one that does not reopens it.",
		write: true,
	}, h.moveTask)
	h.registerLabelTools(full, read)
	h.registerSprintTools(full, read)
}

func (h *Handler) listLabels(
	ctx context.Context,
	c *Caller,
	in ListLabelsInput,
) (ListLabelsOutput, *oauth.Target, error) {
	pl, err := h.readableLabels(ctx, c, in.Project, in.Group)
	if err != nil {
		return ListLabelsOutput{}, nil, err
	}
	categories, err := h.labels.Categories(ctx, pl.scope())
	if err != nil {
		return ListLabelsOutput{}, nil, fmt.Errorf("failed to list label categories: %w", err)
	}
	out := ListLabelsOutput{Categories: make([]LabelCategory, 0, len(categories))}
	for _, cat := range categories {
		out.Categories = append(out.Categories, labelCategoryOut(cat))
	}
	return out, pl.target(), nil
}

// readableLabels finds whose labels list_labels reads: a project the
// caller sees, or a project group whose labels they may read (its
// members, workspace admins, and whoever sees one of its projects).
func (h *Handler) readableLabels(ctx context.Context, c *Caller, project, group string) (labelPlace, error) {
	project, group = strings.TrimSpace(project), strings.TrimSpace(group)
	switch {
	case (project == "") == (group == ""):
		return labelPlace{}, Invalid("give project, or group for the labels of a project group: one of them")
	case group != "":
		id, err := h.groupID(ctx, c, group)
		if err != nil {
			return labelPlace{}, err
		}
		if _, err = h.projects.GroupLabelsReadable(ctx, c.Workspace.ID(), id, h.projectActor(c)); err != nil {
			return labelPlace{}, groupError(err)
		}
		// Read as a workspace admin would, for its name: whoever sees one of
		// its projects reads its labels, even when the group is private.
		g, err := h.projects.GetGroup(ctx, id, projects.Actor{User: c.User.ID(), Workspace: projects.Admin(true)})
		if err != nil {
			return labelPlace{}, groupError(err)
		}
		return labelPlace{group: &g}, nil
	default:
		p, err := h.visibleProject(ctx, c, project)
		if err != nil {
			return labelPlace{}, err
		}
		return labelPlace{project: p}, nil
	}
}

func (h *Handler) listSprints(
	ctx context.Context,
	c *Caller,
	in ListSprintsInput,
) (ListSprintsOutput, *oauth.Target, error) {
	p, err := h.visibleProject(ctx, c, in.Project)
	if err != nil {
		return ListSprintsOutput{}, nil, err
	}
	settings := p.Sprints()
	configured := sprintSettingsOut(settings)
	if !settings.Enabled {
		return ListSprintsOutput{
			Sprints:    []Sprint{},
			StartDay:   configured.StartDay,
			LengthDays: configured.LengthDays,
			BeginDate:  configured.BeginDate,
		}, projectTarget(p), nil
	}
	params := projects.ListSprintsParams{Upcoming: DefaultUpcomingSprints}
	if in.Upcoming != nil {
		params.Upcoming = int32(min(max(*in.Upcoming, 0), MaxLimit))
	}
	params.Limit, params.Offset = page(in.Limit, in.Offset)
	list, total, err := h.projects.ListSprints(ctx, p.ID(), params)
	if err != nil {
		return ListSprintsOutput{}, nil, projectError(err)
	}
	out := ListSprintsOutput{
		Enabled:    true,
		StartDay:   configured.StartDay,
		LengthDays: configured.LengthDays,
		BeginDate:  configured.BeginDate,
		Current:    settings.Current,
		Sprints:    make([]Sprint, 0, len(list)),
		Total:      total,
	}
	for _, s := range list {
		out.Sprints = append(out.Sprints, sprintOut(s))
	}
	return out, projectTarget(p), nil
}

func (h *Handler) listMilestones(
	ctx context.Context,
	c *Caller,
	in ProjectInput,
) (ListMilestonesOutput, *oauth.Target, error) {
	p, err := h.visibleProject(ctx, c, in.Project)
	if err != nil {
		return ListMilestonesOutput{}, nil, err
	}
	if !p.MilestonesEnabled() {
		return ListMilestonesOutput{Milestones: []Milestone{}}, projectTarget(p), nil
	}
	list, err := h.projects.ListMilestones(ctx, p.ID())
	if err != nil {
		return ListMilestonesOutput{}, nil, projectError(err)
	}
	out := ListMilestonesOutput{Enabled: true, Milestones: make([]Milestone, 0, len(list))}
	for _, m := range list {
		out.Milestones = append(out.Milestones, milestoneOut(m))
	}
	return out, projectTarget(p), nil
}

func (h *Handler) getMilestone(ctx context.Context, c *Caller, in MilestoneInput) (Milestone, *oauth.Target, error) {
	p, err := h.visibleProject(ctx, c, in.Project)
	if err != nil {
		return Milestone{}, nil, err
	}
	m, err := h.newTaskRefs(p).milestoneOf(ctx, "milestone", in.Milestone)
	if err != nil {
		return Milestone{}, nil, err
	}
	out := milestoneOut(m)
	if m.DescriptionDocument.Valid {
		if out.Description, err = h.contentMarkdown(ctx, c, m.DescriptionDocument.IDV7); err != nil {
			return Milestone{}, nil, err
		}
	}
	return out, projectTarget(p), nil
}

func (h *Handler) createMilestone(
	ctx context.Context,
	c *Caller,
	in CreateMilestoneInput,
) (Milestone, *oauth.Target, error) {
	p, err := h.adminProject(ctx, c, in.Project)
	if err != nil {
		return Milestone{}, nil, err
	}
	if !p.MilestonesEnabled() {
		return Milestone{}, nil, projectError(projects.ErrMilestonesDisabled)
	}
	params := projects.CreateMilestoneParams{Project: p.ID(), Name: strings.TrimSpace(in.Name), Actor: new(c.User.ID())}
	if params.DueDate, err = parseOptionalTime("due_date", in.DueDate); err != nil {
		return Milestone{}, nil, err
	}
	ownTx, tx, err := db.EnsureTx(ctx, h.db, nil)
	if err != nil {
		return Milestone{}, nil, fmt.Errorf("failed to begin a transaction: %w", err)
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, h.logger)
	// Like in BusyPeople, a milestone always has its description document.
	doc, err := h.createDescription(ctx, c, p.ID(), documents.ProfileMilestoneDescription, in.Description, tx[0])
	if err != nil {
		return Milestone{}, nil, err
	}
	params.DescriptionDocument = &doc
	m, err := h.projects.CreateMilestone(ctx, params, tx...)
	if err != nil {
		return Milestone{}, nil, projectError(err)
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Milestone{}, nil, fmt.Errorf("failed to commit the milestone: %w", err)
	}
	return milestoneOut(m), projectTarget(p), nil
}

func (h *Handler) updateMilestone(
	ctx context.Context,
	c *Caller,
	in UpdateMilestoneInput,
) (Milestone, *oauth.Target, error) {
	if in.Name == nil && in.DueDate == nil && in.Description == nil && in.Completed == nil {
		return Milestone{}, nil, Invalid("nothing to change: give name, due_date, description or completed")
	}
	p, err := h.adminProject(ctx, c, in.Project)
	if err != nil {
		return Milestone{}, nil, err
	}
	m, err := h.newTaskRefs(p).milestoneOf(ctx, "milestone", in.Milestone)
	if err != nil {
		return Milestone{}, nil, err
	}
	params, err := updateMilestoneParams(c, in)
	if err != nil {
		return Milestone{}, nil, err
	}
	if m, err = h.saveMilestone(ctx, c, p.ID(), m, in, params); err != nil {
		return Milestone{}, nil, err
	}
	return milestoneOut(m), projectTarget(p), nil
}

func (h *Handler) deleteMilestone(
	ctx context.Context,
	c *Caller,
	in MilestoneInput,
) (DeleteMilestoneOutput, *oauth.Target, error) {
	p, err := h.adminProject(ctx, c, in.Project)
	if err != nil {
		return DeleteMilestoneOutput{}, nil, err
	}
	m, err := h.newTaskRefs(p).milestoneOf(ctx, "milestone", in.Milestone)
	if err != nil {
		return DeleteMilestoneOutput{}, nil, err
	}
	if err = h.projects.DeleteMilestone(ctx, m.ID, new(c.User.ID())); err != nil {
		return DeleteMilestoneOutput{}, nil, projectError(err)
	}
	return DeleteMilestoneOutput{Deleted: true, Name: m.Name, Tasks: m.TasksCount}, projectTarget(p), nil
}

func (h *Handler) listProjectMembers(
	ctx context.Context,
	c *Caller,
	in ListProjectMembersInput,
) (ListProjectMembersOutput, *oauth.Target, error) {
	p, err := h.visibleProject(ctx, c, in.Project)
	if err != nil {
		return ListProjectMembersOutput{}, nil, err
	}
	params := projects.SearchMembersParams{Project: p.ID(), Workspace: c.Workspace.ID()}
	params.Limit, params.Offset = page(in.Limit, in.Offset)
	if q := strings.TrimSpace(in.Query); q != "" {
		params.Text = &q
	}
	members, total, err := h.projects.SearchMembers(ctx, params)
	if err != nil {
		return ListProjectMembersOutput{}, nil, projectError(err)
	}
	nicknames := h.useNicknames(ctx, c.Workspace.ID())
	out := ListProjectMembersOutput{Members: make([]ProjectMember, 0, len(members)), Total: total}
	for _, m := range members {
		pm := ProjectMember{
			UserRef:   memberRef(m, nicknames),
			Admin:     m.IsAdmin,
			MemberVia: membershipVia(m.Direct, m.GroupMember),
			AdminVia:  membershipVia(m.DirectAdmin, m.GroupAdmin),
		}
		if len(pm.AdminVia) == 0 {
			pm.AdminVia = nil
		}
		if m.Position != nil {
			pm.Position = *m.Position
		}
		out.Members = append(out.Members, pm)
	}
	return out, projectTarget(p), nil
}

func (h *Handler) getTaskHistory(
	ctx context.Context,
	c *Caller,
	in GetTaskHistoryInput,
) (GetTaskHistoryOutput, *oauth.Target, error) {
	p, t, err := h.visibleTask(ctx, c, in.Task)
	if err != nil {
		return GetTaskHistoryOutput{}, nil, err
	}
	// By id alone: a task moved under a parent, or out of one, has
	// activities of both subjects.
	params := projects.ListActivitiesParams{Project: p.ID(), SubjectID: new(t.ID)}
	params.Limit, params.Offset = page(in.Limit, in.Offset)
	list, total, err := h.projects.ListActivities(ctx, params)
	if err != nil {
		return GetTaskHistoryOutput{}, nil, projectError(err)
	}
	people := h.newPeople(ctx, c)
	out := GetTaskHistoryOutput{Entries: make([]HistoryEntry, 0, len(list)), Total: total}
	for _, a := range list {
		e := HistoryEntry{
			User: people.refNull(ctx, a.User), Action: string(a.Action), At: a.CreatedAt, ViaApp: appName(a.ViaApp),
		}
		if a.Details != nil {
			e.Field = *a.Details
		}
		e.Parent = historyParent(a.Parent)
		e.Left = historyLeft(a)
		if a.StatusFrom != nil || a.StatusTo != nil {
			e.From, e.To = historyStatus(a.StatusFrom), historyStatus(a.StatusTo)
		}
		out.Entries = append(out.Entries, e)
	}
	return out, taskTarget(t), nil
}

func (h *Handler) moveTask(ctx context.Context, c *Caller, in MoveTaskInput) (Task, *oauth.Target, error) {
	p, t, err := h.visibleTask(ctx, c, in.Task)
	if err != nil {
		return Task{}, nil, err
	}
	if err = projects.RequireMemberToChange(ctx, p, h.projectActor(c)); err != nil {
		return Task{}, nil, projectError(err)
	}
	refs := h.newTaskRefs(p)
	params := projects.MoveTaskParams{Task: t.ID, Reopen: in.Reopen, Actor: new(c.User.ID())}
	if params.Parent, err = h.moveParent(ctx, c, in.Parent); err != nil {
		return Task{}, nil, err
	}
	if in.Status != nil {
		id, serr := refs.status(ctx, "status", *in.Status)
		if serr != nil {
			return Task{}, nil, serr
		}
		params.Status = types.Patch[types.IDV7]{Set: true, Value: id}
	}
	if params.After, err = h.optionalTaskID(ctx, c, "after", in.After); err != nil {
		return Task{}, nil, err
	}
	if params.After != nil && *params.After == t.ID {
		return Task{}, nil, Invalid("after cannot be the task itself")
	}
	if t, err = h.saveMove(ctx, c, params, in.Comment); err != nil {
		return Task{}, nil, err
	}
	out, err := h.fullTaskOut(ctx, c, p, t, refs)
	if err != nil {
		return Task{}, nil, err
	}
	return out, taskTarget(t), nil
}

// saveMove moves a task and opens the thread of move_task's comment, in
// one transaction.
func (h *Handler) saveMove(
	ctx context.Context,
	c *Caller,
	params projects.MoveTaskParams,
	comment *string,
) (projects.Task, error) {
	ownTx, tx, err := db.EnsureTx(ctx, h.db, nil)
	if err != nil {
		return projects.Task{}, fmt.Errorf("failed to begin a transaction: %w", err)
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, h.logger)
	t, err := h.projects.MoveTask(ctx, params, tx...)
	if err != nil {
		return projects.Task{}, projectError(err)
	}
	if err = h.commentChange(ctx, c, t, comment, tx[0]); err != nil {
		return projects.Task{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return projects.Task{}, fmt.Errorf("failed to commit the move: %w", err)
	}
	return t, nil
}

// saveMilestone applies update_milestone's changes in one transaction:
// the description, the fields, then the completion.
func (h *Handler) saveMilestone(
	ctx context.Context,
	c *Caller,
	project types.IDV7,
	m projects.Milestone,
	in UpdateMilestoneInput,
	params projects.UpdateMilestoneParams,
) (projects.Milestone, error) {
	ownTx, tx, err := db.EnsureTx(ctx, h.db, nil)
	if err != nil {
		return projects.Milestone{}, fmt.Errorf("failed to begin a transaction: %w", err)
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, h.logger)
	if in.Description != nil {
		doc, derr := h.replaceDescription(
			ctx, c, project, documents.ProfileMilestoneDescription, m.DescriptionDocument, *in.Description, tx[0],
		)
		if derr != nil {
			return projects.Milestone{}, derr
		}
		if doc.Valid {
			params.DescriptionDocument = &doc.IDV7
		}
	}
	if params.Name != nil || params.DueDate.Set || params.DescriptionDocument != nil {
		if m, err = h.projects.UpdateMilestone(ctx, m.ID, params, tx...); err != nil {
			return projects.Milestone{}, projectError(err)
		}
	}
	if in.Completed != nil {
		if m, err = h.projects.SetMilestoneCompleted(ctx, m.ID, *in.Completed, params.Actor, tx...); err != nil {
			return projects.Milestone{}, projectError(err)
		}
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return projects.Milestone{}, fmt.Errorf("failed to commit the milestone: %w", err)
	}
	return m, nil
}

// updateMilestoneParams reads update_milestone's name and due date.
func updateMilestoneParams(c *Caller, in UpdateMilestoneInput) (projects.UpdateMilestoneParams, error) {
	params := projects.UpdateMilestoneParams{Actor: new(c.User.ID())}
	if in.Name != nil {
		params.Name = new(strings.TrimSpace(*in.Name))
	}
	if in.DueDate != nil {
		due, err := parseOptionalTime("due_date", *in.DueDate)
		if err != nil {
			return params, err
		}
		params.DueDate = types.Patch[time.Time]{Set: true, Value: due}
	}
	return params, nil
}

// milestoneOut writes a milestone, without its description.
func milestoneOut(m projects.Milestone) Milestone {
	return Milestone{
		ID: m.ID.String(), Name: m.Name, DueDate: m.DueDate, CompletedAt: m.CompletedAt, Tasks: m.TasksCount,
	}
}

// sprintOut writes a sprint.
func sprintOut(s projects.Sprint) Sprint {
	return Sprint{
		Number:    s.Number,
		StartDate: s.StartDate,
		EndDate:   s.EndDate,
		Current:   s.Current,
		Closed:    s.Closed,
		Tasks:     s.TasksCount,
		DoneTasks: s.DoneTasksCount,
	}
}

// moveParent reads move_task's parent: unset when not given, none for no
// parent, otherwise the task it names.
func (h *Handler) moveParent(ctx context.Context, c *Caller, raw *string) (types.Patch[types.IDV7], error) {
	if raw == nil {
		return types.Patch[types.IDV7]{}, nil
	}
	if v := strings.TrimSpace(*raw); v == "" || strings.EqualFold(v, "none") {
		return types.Patch[types.IDV7]{Set: true}, nil
	}
	id, err := h.taskID(ctx, c, "parent", *raw)
	if err != nil {
		return types.Patch[types.IDV7]{}, err
	}
	return types.Patch[types.IDV7]{Set: true, Value: &id}, nil
}

// historyLeft writes the milestone or the sprint a task moved under a
// parent left: the milestone's name (its id when unknown), or "sprint 12";
// nothing for other activities.
func historyLeft(a projects.Activity) string {
	switch {
	case a.PreviousMilestone != nil && a.PreviousMilestone.Name != nil:
		return *a.PreviousMilestone.Name
	case a.PreviousMilestone != nil:
		return a.PreviousMilestone.ID.String()
	case a.PreviousSprint != nil:
		return fmt.Sprintf("sprint %d", *a.PreviousSprint)
	default:
		return ""
	}
}

// historyStatus writes a status of a status change in a task's history:
// its name, its id when unknown, todo for none.
func historyStatus(s *projects.ActivityStatus) string {
	switch {
	case s == nil:
		return "todo"
	case s.Name == nil:
		return s.ID.String()
	default:
		return *s.Name
	}
}

// historyParent writes the parent of a move in a task's history: #123
// and its name, its id once deleted, nothing for no parent.
func historyParent(p *projects.ActivityParent) string {
	switch {
	case p == nil:
		return ""
	case p.Number == nil || p.Name == nil:
		return p.ID.String()
	default:
		return fmt.Sprintf("#%d %s", *p.Number, *p.Name)
	}
}

// membershipVia lists where a membership, or an admin right, comes from:
// the project's own members, its group, or both.
func membershipVia(own, group bool) []string {
	via := make([]string, 0, 2)
	if own {
		via = append(via, "project")
	}
	if group {
		via = append(via, "group")
	}
	return via
}
