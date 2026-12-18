package projects

import (
	"strings"
	"time"

	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	workspacesResource "busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// ProjectOutput is the REST response representation of a project.
//
// `members_count` is the total number of users in the project (admins
// are counted as members), `admins_count` is the subset that are
// admins, `opened_tasks_count` is the number of tasks (top-level +
// sub-tasks) that are neither archived nor completed. All three are
// point-in-time snapshots — they may be stale within the project
// cache TTL after a member, admin, or task lifecycle change.
//
// `private` advertises the project visibility: when true, only its
// members (and workspace admins) can read it. Always emitted so a
// client never has to guess between "false" and "absent".
type ProjectOutput struct {
	ID                types.IDV7             `json:"id"`
	Name              string                 `json:"name"`
	Slug              string                 `json:"slug"                         description:"URL-friendly identifier, unique among the workspace's projects"`
	Description       string                 `json:"description,omitempty"        description:"Project description; empty when none is set"`
	Workspace         types.IDV7             `json:"workspace"`
	LucideIcon        string                 `json:"lucide_icon,omitempty"        description:"Lucide icon name; empty when none is assigned"`
	Private           bool                   `json:"private"                      description:"True when the project is private (visible only to its members)"`
	MilestonesEnabled bool                   `json:"milestones_enabled"           description:"Whether the project uses milestones; when off, milestones are hidden but kept"`
	SprintsEnabled    bool                   `json:"sprints_enabled"              description:"Whether the project uses sprints; when off, sprints are hidden but kept"`
	SprintStartDay    string                 `json:"sprint_start_day,omitempty"   description:"Day of the week sprints start on (monday ... sunday)"`
	SprintLengthDays  uint32                 `json:"sprint_length_days,omitempty" description:"Sprint length in days"`
	SprintBeginDate   string                 `json:"sprint_begin_date,omitempty"  description:"First day of sprint 1 (YYYY-MM-DD)"`
	CurrentSprint     uint32                 `json:"current_sprint"               description:"Number of the current sprint"`
	MembersCount      uint64                 `json:"members_count"                description:"Total members in the project (admins included)"`
	AdminsCount       uint64                 `json:"admins_count"                 description:"Number of admins in the project"`
	OpenedTasksCount  uint64                 `json:"opened_tasks_count"           description:"Tasks that are neither archived nor completed"`
	CreatedAt         time.Time              `json:"created_at"`
	UpdatedAt         time.Time              `json:"updated_at"`
	ArchivedAt        *time.Time             `json:"archived_at"                  description:"When the project was archived, null when it is not; an archived project is read-only"`
	ProjectGroup      *ProjectGroupRefOutput `json:"project_group"                description:"The project group the project is in, null when it is in none"`
	StatusesFromGroup bool                   `json:"statuses_from_group"          description:"Whether the project uses its group's task statuses (changed in the group) instead of its own; always false in no group"`
	// CanRemoveFromGroup is given by GET /projects/{id} and by_slug only.
	CanRemoveFromGroup *bool `json:"can_remove_from_group,omitempty" description:"Given by GET /projects/{id} and /projects/by_slug/{slug} only: whether the caller may take the project out of its group (an admin of the group or of the workspace); false when it is in none"`
	// CanSwitchStatuses is given by GET /projects/{id} and by_slug only.
	CanSwitchStatuses *bool `json:"can_switch_statuses,omitempty" description:"Given by GET /projects/{id} and /projects/by_slug/{slug} only: whether the caller may switch between the group's task statuses and the project's own (PUT /projects/{id}/statuses-inheritance): an admin of the project and of its group, or of the workspace; false when it is in none"`
}

// ProjectGroupRefOutput names the group of a project as the caller sees it.
type ProjectGroupRefOutput struct {
	ID         types.IDV7 `json:"id"`
	Name       string     `json:"name"`
	Slug       *string    `json:"slug"        description:"Slug of the group, null when it is not visible"`
	LucideIcon *string    `json:"lucide_icon" description:"Lucide icon name of the group, empty when it has none, null when it is not visible"`
	Visible    bool       `json:"visible"     description:"False for a private group the caller is neither a member of nor a workspace admin: only its name is given"`
}

// ProjectGroupNameOutput names a project group.
type ProjectGroupNameOutput struct {
	ID   types.IDV7 `json:"id"`
	Name string     `json:"name"`
}

// MembershipViaOutput says where a member's membership, or admin right,
// comes from: the project's own members, its group, or both.
type MembershipViaOutput struct {
	Project bool                    `json:"project" description:"The project's own members give it"`
	Group   *ProjectGroupNameOutput `json:"group"   description:"The project group that gives it, null when none does"`
}

// ProjectsOutput represents a paginated list of projects in REST responses.
//
//nolint:revive // Name convention for resources
type ProjectsOutput struct {
	List []ProjectOutput `json:"list" description:"List of projects" validate:"required"`
}

// MyProjectOutput is a project in the caller's own list.
type MyProjectOutput struct {
	ProjectOutput

	Favorite bool      `json:"favorite"  description:"Whether the project is one of the caller's favorites"`
	ActiveAt time.Time `json:"active_at" description:"When the project was last active: its latest activity (tasks, milestones, members...), else its last change"`
}

// MyProjectsOutput is the list of the caller's projects.
type MyProjectsOutput struct {
	List []MyProjectOutput `json:"list" description:"The caller's projects: their favorites first, then the most recently active" validate:"required"`
}

// ProjectMemberOutput is a single result from the project member
// search. Name fields are read from the workspace-specific
// `users_names` row only — instance-level names are NOT consulted, so
// empty strings indicate the user has no workspace-scoped value (UIs
// should fall back to `Email`). `IsAdmin` reports the PROJECT admin
// flag — the same user may be a workspace admin without being a
// project admin (or vice-versa).
type ProjectMemberOutput struct {
	UserID    types.IDV7                              `json:"user_id"`
	Email     string                                  `json:"email"`
	IsAdmin   bool                                    `json:"is_admin"             description:"User is project administrator"`
	Since     time.Time                               `json:"since"                description:"Date the user joined the project"`
	Title     string                                  `json:"title,omitempty"`
	FirstName string                                  `json:"first_name,omitempty"`
	LastName  string                                  `json:"last_name,omitempty"`
	Nickname  string                                  `json:"nickname,omitempty"`
	Position  *string                                 `json:"position"             description:"The member's position in the workspace, null without one"`
	Picture   *workspacesResource.MemberPictureOutput `json:"picture"              description:"The member's profile picture in the workspace, null without one or when the workspace does not use them"`
	MemberVia MembershipViaOutput                     `json:"member_via"           description:"Where the membership comes from: removing the member is refused while only the group gives it"`
	AdminVia  MembershipViaOutput                     `json:"admin_via"            description:"Where the admin right comes from (both false and null for a member who is not admin): revoking it is refused while only the group gives it"`
}

// ProjectMembersOutput is a paginated list of project members.
type ProjectMembersOutput struct {
	List []ProjectMemberOutput `json:"list" description:"List of project members" validate:"required"`
}

// ProjectActivityOutput is a single project-activity row in REST
// responses. `Subject` and `Action` are the raw enum strings from
// `projects_activity_subject` / `projects_activity_action`. `User` is
// the actor; `SubjectID` identifies the affected entity. `Details`
// is the optional free-form discriminator paired with the (Subject,
// SubjectID) tuple — e.g. `"status"`, `"due_date"`, `"description"`
// — telling the client what kind of update happened. Omitted from
// the JSON response when the action is self-describing.
type ProjectActivityOutput struct {
	ID        types.IDV7               `json:"id"`
	User      types.NullIDV7           `json:"user"              description:"The member who acted; null once they were erased from the workspace (a former member)"`
	Subject   string                   `json:"subject"           description:"task | sub_task | milestone | sprint | label | member | admin | document | project_group (a move between groups, a group's deletion, or a switch of the inheritance of its statuses: details is then a JSON object)"`
	SubjectID types.IDV7               `json:"subject_id"`
	Action    string                   `json:"action"            description:"create | update | archive | comment | complete | close | delete"`
	Details   *string                  `json:"details,omitempty" description:"Optional discriminator: for update, the kind of change (status | due_date | description | ...); reopened for a complete or close activity that reopened, unarchived for an archive activity that unarchived"`
	ViaApp    *viaapprest.ViaAppOutput `json:"via_app"           description:"The AI app the change was made with, through MCP, acting as the user; null when the user made it in BusyPeople"`
	Parent    *ActivityParentOutput    `json:"parent,omitempty"  description:"For a move (details parent): the task the subject was moved under; absent when it was made a task of its own"`
	Thread    types.NullIDV7           `json:"thread,omitzero"   description:"The comment thread of the activity: the one a comment activity opened, or the one opened on a status change, completion or archiving; absent without one, and once the thread is gone"`
	CreatedAt time.Time                `json:"created_at"`

	PreviousMilestone *ActivityMilestoneOutput `json:"previous_milestone,omitempty" description:"For a move under a parent (update detailed milestone, subject sub_task): the milestone the task left; absent otherwise"`
	PreviousSprint    *int32                   `json:"previous_sprint,omitempty"    description:"For a move under a parent (update detailed sprint, subject sub_task): the number of the sprint the task left; absent otherwise"`
	StatusFrom        *ActivityStatusOutput    `json:"status_from"                  description:"For a status change (update detailed status): the status the task left; null for todo, on other activities and on status changes recorded before statuses were kept"`
	StatusTo          *ActivityStatusOutput    `json:"status_to"                    description:"For a status change (update detailed status): the status the task reached; null for todo, on other activities and on status changes recorded before statuses were kept"`
}

// ActivityStatusOutput is a task status an activity names.
type ActivityStatusOutput struct {
	ID   types.IDV7 `json:"id"`
	Name *string    `json:"name,omitempty" description:"Name of the status when the activity was recorded, kept once it is renamed or deleted"`
}

// ActivityMilestoneOutput is a milestone an activity names.
type ActivityMilestoneOutput struct {
	ID   types.IDV7 `json:"id"`
	Name *string    `json:"name,omitempty" description:"Name of the milestone when the activity was recorded, kept once it is renamed or deleted"`
}

// ActivityParentOutput is the parent task of a move activity. Number and
// name are absent once that task is deleted.
type ActivityParentOutput struct {
	ID     types.IDV7 `json:"id"`
	Number *int64     `json:"number,omitempty" description:"Number of the parent task; absent once it is deleted"`
	Name   *string    `json:"name,omitempty"   description:"Name of the parent task; absent once it is deleted"`
}

// ProjectActivitiesOutput is a paginated list of project activities.
type ProjectActivitiesOutput struct {
	List []ProjectActivityOutput `json:"list" description:"List of project activities, newest first" validate:"required"`
}

// ProjectActivitiesCountOutput is the number of project activities
// matching the filters.
type ProjectActivitiesCountOutput struct {
	Count uint64 `json:"count" description:"Number of matching activities" example:"42"`
}

// TaskOutput is a single task row in REST responses. Flattens
// nullable IDV7 columns via `omitzero` and nullable timestamps via
// `omitempty` so absent values are simply not rendered.
//
// `SubTasksCount` and `SubTasksDoneCount` are rendered only when greater
// than zero — sub-tasks themselves can't have children (single-level
// nesting). `Parent` names a sub-task's parent in the answers about one
// task and in the member's task list, not in a project's task lists.
//
// Breaking: until the done count came, `SubTasksCount` counted archived
// sub-tasks too.
type TaskOutput struct {
	ID                  types.IDV7               `json:"id"`
	Number              uint64                   `json:"number"                         description:"Task number, unique in the workspace; shown to people as #123"`
	Project             types.IDV7               `json:"project"`
	ParentTask          types.NullIDV7           `json:"parent_task,omitzero"`
	Name                string                   `json:"name"`
	DescriptionDocument types.NullIDV7           `json:"description_document,omitzero"  description:"Identifier of the internal document holding the task's description"`
	Assignee            types.NullIDV7           `json:"assignee,omitzero"`
	Status              types.NullIDV7           `json:"status,omitzero"`
	Milestone           types.NullIDV7           `json:"milestone,omitzero"             description:"Milestone the task belongs to; omitted when none, or when the project has milestones disabled"`
	Sprint              *uint32                  `json:"sprint,omitempty"               description:"Sprint number the task is planned in; omitted when none, or when the project has sprints disabled"`
	DueDate             *time.Time               `json:"due_date,omitempty"`
	CompletedAt         *time.Time               `json:"completed_at,omitempty"         description:"When the task was done: completed, or closed when closed is true"`
	Closed              bool                     `json:"closed,omitempty"               description:"The task is closed: done without being completed"`
	ArchivedAt          *time.Time               `json:"archived_at,omitempty"`
	CreatedBy           types.NullIDV7           `json:"created_by,omitzero"`
	CreatedAt           time.Time                `json:"created_at"`
	UpdatedAt           time.Time                `json:"updated_at"`
	Position            uint32                   `json:"position"                       description:"0-based manual order inside the task's status column (top-level task) or among its siblings (sub-task)"`
	SubTasksCount       uint64                   `json:"sub_tasks_count,omitempty"      description:"Number of sub-tasks of this task, archived ones left out; omitted when zero"`
	SubTasksDoneCount   uint64                   `json:"sub_tasks_done_count,omitempty" description:"Number of completed sub-tasks of this task, archived ones left out; omitted when zero"`
	CommentsCount       uint64                   `json:"comments_count"                 description:"Number of the task's comments that are not deleted, replies included (a sub-task's comments are its own)"`
	Activity            types.NullIDV7           `json:"activity,omitzero"              description:"The activity the change recorded: given by a PATCH that changed the status, PUT completed, PUT archived and a PUT position that changed the status or reopened, to open a comment thread on it; omitted otherwise"`
	Parent              *TaskParentOutput        `json:"parent,omitempty"               description:"The parent of a sub-task, read after the change: given by the routes about one task (get, create, update, completed, archived, position) and by my tasks; omitted for a top-level task and in project task lists"`
	TodoPages           []TodoPageOutput         `json:"todo_pages,omitempty"           description:"The pages the reader can see with a to-do linked to this task, in their current version: given by GET of one task (by id or number) only; omitted when none"`
	Labels              []labelsrest.LabelOutput `json:"labels"                         description:"The task's labels, by category priority then value position"                                                                                                                                                       validate:"required"`
	CreatedViaApp       *viaapprest.ViaAppOutput `json:"created_via_app"                description:"The AI app the task was created with, through MCP; null when a member created it in BusyPeople"`
	UpdatedViaApp       *viaapprest.ViaAppOutput `json:"updated_via_app"                description:"The AI app of the task's last change, through MCP; null when a member made it in BusyPeople"`
}

// TodoPageOutput is a page with a to-do linked to a task.
type TodoPageOutput struct {
	ID   types.IDV7 `json:"id"`
	Name string     `json:"name" description:"Name of the page" validate:"required"`
}

// TaskParentOutput names the parent of a sub-task, with its progress.
type TaskParentOutput struct {
	ID                types.IDV7 `json:"id"                   validate:"required"`
	Number            uint64     `json:"number"               validate:"required" description:"Task number of the parent, unique in the workspace; shown to people as #123"`
	Name              string     `json:"name"                 validate:"required"`
	SubTasksCount     uint64     `json:"sub_tasks_count"                          description:"Number of sub-tasks of the parent, archived ones left out"`
	SubTasksDoneCount uint64     `json:"sub_tasks_done_count"                     description:"Number of completed sub-tasks of the parent, archived ones left out"`
}

// ProjectRefOutput names the project of a task listed across projects.
type ProjectRefOutput struct {
	ID   types.IDV7 `json:"id"   validate:"required"`
	Name string     `json:"name" validate:"required"`
	Slug string     `json:"slug" validate:"required" description:"URL-friendly identifier of the project"`
}

// MyTaskOutput is a task listed across projects, with its project.
type MyTaskOutput struct {
	TaskOutput

	Project ProjectRefOutput `json:"project" description:"The task's project, to link and label it: its id, name and slug (in place of the project id of other task lists)" validate:"required"`
}

// FoundTaskOutput is a task a search found, with its project.
type FoundTaskOutput struct {
	MyTaskOutput

	Excerpt string `json:"excerpt,omitempty" description:"The best matching text of the description, on one line, the words found between U+0002 and U+0003; left out when the description holds none of them"`
}

// FoundTasksOutput is a page of the tasks a search found.
type FoundTasksOutput struct {
	List []FoundTaskOutput `json:"list" description:"The tasks found, best first" validate:"required"`
}

// MyTasksOutput is a paginated list of the caller's tasks.
type MyTasksOutput struct {
	List []MyTaskOutput `json:"list" description:"The caller's open tasks" validate:"required"`
}

// TasksOutput is a paginated list of tasks.
type TasksOutput struct {
	List []TaskOutput `json:"list" description:"List of tasks" validate:"required"`
}

// ListedTasksOutput is a page of a project's tasks.
type ListedTasksOutput struct {
	List []ListedTaskOutput `json:"list" description:"List of tasks" validate:"required"`
}

// ListedTaskOutput is a task of a project's task list. Matches and
// SubTasks are only given with sub_tasks=nested.
type ListedTaskOutput struct {
	TaskOutput

	Matches  *bool        `json:"matches,omitempty"   description:"With sub_tasks=nested only: false when the task is listed only because some of its sub-tasks match the filters"`
	SubTasks []TaskOutput `json:"sub_tasks,omitempty" description:"With sub_tasks=nested only: the task's sub-tasks matching the filters, in their manual order; omitted when none"`
}

// BoardOutput is a custom kanban board of a project.
type BoardOutput struct {
	ID               types.IDV7     `json:"id"`
	Project          types.IDV7     `json:"project"`
	Owner            types.NullIDV7 `json:"owner,omitzero"    description:"User who created the board; omitted once they left the project (the board is then managed by admins)"`
	Name             string         `json:"name"`
	Slug             string         `json:"slug"              description:"URL-friendly identifier, unique among the project's boards"`
	Shared           bool           `json:"shared"            description:"Whether every project member sees the board in their list"`
	Statuses         []types.IDV7   `json:"statuses"          description:"Active status columns, in display order; empty for every status. The todo column, when shown, comes first"`
	Assignees        []types.IDV7   `json:"assignees"         description:"Only tasks assigned to one of these users are shown; empty for no filter"`
	IncludeArchived  bool           `json:"include_archived"`
	IncludeCompleted bool           `json:"include_completed"`
	IncludeTodo      bool           `json:"include_todo"      description:"Whether the todo column (tasks with no status) is shown, first"`
	Milestones       []types.IDV7   `json:"milestones"        description:"Only tasks of one of these milestones are shown; empty for no filter. Empty while the project has milestones disabled"`
	Sprints          []uint32       `json:"sprints"           description:"Only tasks of these sprints are shown; empty for no filter. Empty while the project has sprints disabled"`
	CurrentSprint    bool           `json:"current_sprint"    description:"Only tasks of the current sprint are shown; false while the project has sprints disabled"`
	Labels           string         `json:"labels"            description:"Only tasks matching this label filter are shown, with the current names; empty for no filter"`
	CreatedAt        time.Time      `json:"created_at"`
	UpdatedAt        time.Time      `json:"updated_at"`
}

// BoardsOutput is a paginated list of boards.
type BoardsOutput struct {
	List []BoardOutput `json:"list" description:"List of boards" validate:"required"`
}

// NewProjectOutput returns the REST output of a project; `groups` gives
// its group as the caller sees it ([projects.Instance.GroupRefs]).
func NewProjectOutput(p projects.Project, groups map[types.IDV7]projects.GroupRef) ProjectOutput {
	out := ProjectOutput{
		ID:                p.ID(),
		Name:              p.Name(),
		Slug:              p.Slug(),
		MilestonesEnabled: p.MilestonesEnabled(),
		Description:       p.Description(),
		Workspace:         p.Workspace(),
		LucideIcon:        p.LucideIcon(),
		ArchivedAt:        p.ArchivedAt(),
		Private:           p.Private(),
		MembersCount:      numbers.Unsigned[uint64](p.MemberCount()),
		AdminsCount:       numbers.Unsigned[uint64](p.AdminCount()),
		OpenedTasksCount:  numbers.Unsigned[uint64](p.OpenedTasksCount()),
		StatusesFromGroup: p.StatusesFromGroup(),
		CreatedAt:         p.CreatedAt(),
		UpdatedAt:         p.UpdatedAt(),
	}
	setSprintOutput(&out, p.Sprints())
	if id := p.Group(); id != nil {
		if g, ok := groups[*id]; ok {
			out.ProjectGroup = &ProjectGroupRefOutput{ID: g.ID, Name: g.Name, Visible: g.Visible}
			if g.Visible {
				out.ProjectGroup.Slug, out.ProjectGroup.LucideIcon = new(g.Slug), new(g.LucideIcon)
			}
		}
	}
	return out
}

// NewProjectMemberOutput returns the REST output of a project member;
// `group` is the project's group, nil when it is in none.
func NewProjectMemberOutput(m projects.ProjectMember, group *projects.GroupRef) ProjectMemberOutput {
	via := func(own, inherited bool) MembershipViaOutput {
		out := MembershipViaOutput{Project: own}
		if inherited && group != nil {
			out.Group = &ProjectGroupNameOutput{ID: group.ID, Name: group.Name}
		}
		return out
	}
	return ProjectMemberOutput{
		MemberVia: via(m.Direct, m.GroupMember),
		AdminVia:  via(m.DirectAdmin, m.GroupAdmin),
		UserID:    m.UserID,
		Email:     m.Email,
		IsAdmin:   m.IsAdmin,
		Since:     m.Since,
		Title:     m.Title,
		FirstName: m.FirstName,
		LastName:  m.LastName,
		Nickname:  m.Nickname,
		Position:  m.Position,
		Picture:   workspacesResource.NewMemberPictureOutput(m.Picture),
	}
}

// MoveOutput is the result of a move, or of its dry run.
type MoveOutput struct {
	Project         ProjectOutput         `json:"project"           description:"The project, moved (unchanged on a dry run)"                                                                                                                                        validate:"required"`
	MembersGained   []MovedMemberOutput   `json:"members_gained"    description:"People who join the project, as admin or not"                                                                                                                                       validate:"required"`
	MembersLost     []MovedMemberOutput   `json:"members_lost"      description:"People who leave the project, admin or not"                                                                                                                                         validate:"required"`
	AdminsGained    []MovedMemberOutput   `json:"admins_gained"     description:"Members who stay and become admins"                                                                                                                                                 validate:"required"`
	AdminsLost      []MovedMemberOutput   `json:"admins_lost"       description:"Members who stay and stop being admins"                                                                                                                                             validate:"required"`
	SelfLosesAccess bool                  `json:"self_loses_access" description:"The caller stops being a member of the project"`
	SelfLosesAdmin  bool                  `json:"self_loses_admin"  description:"The caller stops being an admin of the project"`
	Categories      []MovedCategoryOutput `json:"categories"        description:"Label categories of the group left that the project's tasks or boards use, matched to the target group's or copied into the project"                                                validate:"required"`
	Conflicts       []MoveConflictOutput  `json:"conflicts"         description:"Label conflicts stopping the move (empty when it can go); a move with any answers 409 ProjectMoveConflicts"                                                                         validate:"required"`
	Statuses        *StatusesChangeOutput `json:"statuses"          description:"What the move does to the project's task statuses: copied when it leaves its group for none while using the group's; replaced when it joins a group; null when they are left alone"`
}

// StatusesChangeOutput is what a move, or a switch of the inheritance of
// a project's statuses, does to them.
type StatusesChangeOutput struct {
	Kind        string           `json:"kind"         description:"copied: the project keeps a copy of its group's statuses and their logic as its own, no task changes status; replaced: its statuses go and it uses its group's" validate:"required,oneof=copied replaced"`
	Removed     []string         `json:"removed"      description:"replaced only: the names of the statuses the project loses, in their order"                                                                                     validate:"required"`
	TasksReset  int64            `json:"tasks_reset"  description:"replaced only: the tasks going back to todo (those in a status, neither done nor archived: done and archived ones keep their state)"`
	BoardsReset []BoardRefOutput `json:"boards_reset" description:"replaced only: the boards whose columns named statuses, which then show every status"                                                                           validate:"required"`
}

// BoardRefOutput names a board.
type BoardRefOutput struct {
	ID   types.IDV7 `json:"id"`
	Name string     `json:"name"`
}

// SwitchStatusesOutput is the result of a switch of the inheritance of a
// project's statuses, or of its dry run.
type SwitchStatusesOutput struct {
	Project  ProjectOutput         `json:"project"  description:"The project, switched (unchanged on a dry run)"                                                                                  validate:"required"`
	Statuses *StatusesChangeOutput `json:"statuses" description:"What the switch does to the project's statuses: copied when switched off, replaced when switched on; null when already as asked"`
}

// NewStatusesChangeOutput is the output of what a move or a switch does
// to a project's statuses; nil when it leaves them alone.
func NewStatusesChangeOutput(c *projects.StatusesChange) *StatusesChangeOutput {
	if c == nil {
		return nil
	}
	return &StatusesChangeOutput{
		Kind:       c.Kind,
		Removed:    append([]string{}, c.Removed...),
		TasksReset: c.TasksReset,
		BoardsReset: slicesteroid.Map(c.BoardsReset, func(b projects.BoardRef) BoardRefOutput {
			return BoardRefOutput{ID: b.ID, Name: b.Name}
		}),
	}
}

// MovedCategoryOutput is a label category of the group a project leaves
// that its tasks or boards use, and where they go.
type MovedCategoryOutput struct {
	ID     types.IDV7  `json:"id"     description:"Identifier of the category, in the group left"`
	Name   string      `json:"name"`
	Action string      `json:"action" description:"matched: tasks and boards go to the target group's category of the same name; copied: the category is copied into the project, with all its values" validate:"required,oneof=matched copied"`
	Target *types.IDV7 `json:"target" description:"The target group's category, when matched; null when copied"`
	Tasks  int64       `json:"tasks"  description:"The project's tasks using it, archived and completed included"`
	Boards int64       `json:"boards" description:"The project's boards filtering on it"`
}

// MoveConflictOutput is a reason a project cannot move to the target
// group, with the names it is about.
type MoveConflictOutput struct {
	Code  string   `json:"code"  description:"category_name_used: a project category whose name the target group uses; short_name_used: a project category, or one to copy, whose short name it uses; value_missing: a used value the target group's category lacks; single_value: a task has several values of a category the target group's takes one of" validate:"required,oneof=category_name_used short_name_used value_missing single_value"`
	Names []string `json:"names" description:"The categories it is about, or category::value for value_missing"                                                                                                                                                                                                                                             validate:"required"`
}

// MovedMemberOutput is a member whose rights a move changes.
type MovedMemberOutput struct {
	UserID    types.IDV7                              `json:"user_id"`
	Email     string                                  `json:"email"`
	IsAdmin   bool                                    `json:"is_admin"             description:"Joins as admin (gained), or was an admin (lost); true for admins gained"`
	Title     string                                  `json:"title,omitempty"`
	FirstName string                                  `json:"first_name,omitempty"`
	LastName  string                                  `json:"last_name,omitempty"`
	Nickname  string                                  `json:"nickname,omitempty"`
	Position  *string                                 `json:"position"             description:"The member's position in the workspace, null without one"`
	Picture   *workspacesResource.MemberPictureOutput `json:"picture"              description:"The member's profile picture in the workspace, null without one or when the workspace does not use them"`
}

// NewMoveOutput builds the output of a move from its preview.
func NewMoveOutput(project ProjectOutput, preview *projects.MovePreview) MoveOutput {
	members := func(list []projects.ProjectMember) []MovedMemberOutput {
		return slicesteroid.Map(list, func(m projects.ProjectMember) MovedMemberOutput {
			return MovedMemberOutput{
				UserID:    m.UserID,
				Email:     m.Email,
				IsAdmin:   m.IsAdmin,
				Title:     m.Title,
				FirstName: m.FirstName,
				LastName:  m.LastName,
				Nickname:  m.Nickname,
				Position:  m.Position,
				Picture:   workspacesResource.NewMemberPictureOutput(m.Picture),
			}
		})
	}
	return MoveOutput{
		Project:         project,
		MembersGained:   members(preview.MembersGained),
		MembersLost:     members(preview.MembersLost),
		AdminsGained:    members(preview.AdminsGained),
		AdminsLost:      members(preview.AdminsLost),
		SelfLosesAccess: preview.SelfLosesAccess,
		SelfLosesAdmin:  preview.SelfLosesAdmin,
		Categories: slicesteroid.Map(preview.Categories, func(c labels.CategoryMove) MovedCategoryOutput {
			out := MovedCategoryOutput{
				ID: c.Category.ID, Name: c.Category.Name, Action: "copied", Tasks: c.Tasks, Boards: c.Boards,
			}
			if c.Target != nil {
				out.Action, out.Target = "matched", new(c.Target.ID)
			}
			return out
		}),
		Conflicts: slicesteroid.Map(preview.Conflicts, func(c labels.Conflict) MoveConflictOutput {
			return MoveConflictOutput{Code: c.Code, Names: c.Names}
		}),
		Statuses: NewStatusesChangeOutput(preview.Statuses),
	}
}

func getProjectActivityOutput(a projects.Activity) ProjectActivityOutput {
	out := ProjectActivityOutput{
		ID:        a.ID,
		User:      a.User,
		Subject:   string(a.Subject),
		SubjectID: a.SubjectID,
		Details:   a.Details,
		Action:    string(a.Action),
		Parent:    activityParentOutput(a.Parent),
		Thread:    a.Thread,
		CreatedAt: a.CreatedAt,

		PreviousSprint: a.PreviousSprint,
	}
	if a.PreviousMilestone != nil {
		out.PreviousMilestone = &ActivityMilestoneOutput{ID: a.PreviousMilestone.ID, Name: a.PreviousMilestone.Name}
	}
	out.StatusFrom, out.StatusTo = activityStatusOutput(a.StatusFrom), activityStatusOutput(a.StatusTo)
	return out
}

func activityStatusOutput(s *projects.ActivityStatus) *ActivityStatusOutput {
	if s == nil {
		return nil
	}
	return &ActivityStatusOutput{ID: s.ID, Name: s.Name}
}

func activityParentOutput(p *projects.ActivityParent) *ActivityParentOutput {
	if p == nil {
		return nil
	}
	return &ActivityParentOutput{ID: p.ID, Number: p.Number, Name: p.Name}
}

// ============================================================================
//                                Documents
// ============================================================================

// getTaskOutput renders a task of project `p`, hiding its milestone or
// sprint while the project has milestones or sprints disabled.
func getTaskOutput(t projects.Task, p projects.Project, categories []labels.Category) TaskOutput {
	return taskOutput(t, p.MilestonesEnabled(), p.Sprints().Enabled, categories)
}

// taskOutput renders a task, hiding its milestone or sprint while its
// project has them disabled.
func taskOutput(t projects.Task, milestones, sprints bool, categories []labels.Category) TaskOutput {
	if !milestones {
		t.Milestone = types.NullIDV7{}
	}
	if !sprints {
		t.Sprint = nil
	}
	return TaskOutput{
		ID:                  t.ID,
		Number:              numbers.Unsigned[uint64](t.Number),
		Project:             t.Project,
		ParentTask:          t.ParentTask,
		Name:                t.Name,
		DescriptionDocument: t.DescriptionDocument,
		Assignee:            t.Assignee,
		Status:              t.Status,
		Milestone:           t.Milestone,
		Sprint:              numbers.UnsignedPTR[uint32](t.Sprint),
		DueDate:             t.DueDate,
		CompletedAt:         t.CompletedAt,
		Closed:              t.Closed,
		ArchivedAt:          t.ArchivedAt,
		CreatedBy:           t.CreatedBy,
		CreatedAt:           t.CreatedAt,
		UpdatedAt:           t.UpdatedAt,
		Position:            numbers.Unsigned[uint32](t.Position),
		SubTasksCount:       numbers.Unsigned[uint64](t.SubTasksCount),
		SubTasksDoneCount:   numbers.Unsigned[uint64](t.SubTasksDoneCount),
		CommentsCount:       numbers.Unsigned[uint64](t.CommentsCount),
		Activity:            t.Activity,
		Labels:              labelsrest.Labels(t.Labels, categories),
	}
}

// taskParentOutput renders the parent of a sub-task; nil for none.
func taskParentOutput(p *projects.TaskParent) *TaskParentOutput {
	if p == nil {
		return nil
	}
	return &TaskParentOutput{
		ID:                p.ID,
		Number:            numbers.Unsigned[uint64](p.Number),
		Name:              p.Name,
		SubTasksCount:     numbers.Unsigned[uint64](p.SubTasksCount),
		SubTasksDoneCount: numbers.Unsigned[uint64](p.SubTasksDoneCount),
	}
}

// getBoardOutput renders a board of project `p`, hiding its milestone
// and sprint filters while the project has them disabled.
func getBoardOutput(b projects.Board, p projects.Project, categories []labels.Category) BoardOutput {
	if !p.MilestonesEnabled() || b.Milestones == nil {
		b.Milestones = []types.IDV7{}
	}
	if !p.Sprints().Enabled || b.Sprints == nil {
		b.Sprints = []int32{}
	}
	if !p.Sprints().Enabled {
		b.CurrentSprint = false
	}
	return BoardOutput{
		ID:               b.ID,
		Project:          b.Project,
		Owner:            b.Owner,
		Name:             b.Name,
		Slug:             b.Slug,
		Shared:           b.Shared,
		Statuses:         orEmpty(b.Statuses),
		Assignees:        orEmpty(b.Assignees),
		IncludeArchived:  b.IncludeArchived,
		IncludeCompleted: b.IncludeCompleted,
		IncludeTodo:      b.IncludeTodo,
		Milestones:       b.Milestones,
		Sprints:          slicesteroid.Map(b.Sprints, numbers.Unsigned[uint32, int32]),
		CurrentSprint:    b.CurrentSprint,
		Labels:           labelsrest.FilterText(b.Labels, categories),
		CreatedAt:        b.CreatedAt,
		UpdatedAt:        b.UpdatedAt,
	}
}

// MilestoneOutput is a milestone of a project.
type MilestoneOutput struct {
	ID                  types.IDV7     `json:"id"`
	Project             types.IDV7     `json:"project"`
	Name                string         `json:"name"`
	DueDate             *time.Time     `json:"due_date,omitempty"`
	DescriptionDocument types.NullIDV7 `json:"description_document,omitzero" description:"Identifier of the internal document holding the milestone's description"`
	CompletedAt         *time.Time     `json:"completed_at,omitempty"        description:"When the milestone was completed; omitted while open"`
	TasksCount          uint64         `json:"tasks_count"                   description:"Number of tasks linked to the milestone, in any state (completed and archived included)"`
	CreatedAt           time.Time      `json:"created_at"`
	UpdatedAt           time.Time      `json:"updated_at"`
}

// MilestonesOutput is the list of a project's milestones.
type MilestonesOutput struct {
	List []MilestoneOutput `json:"list" description:"Milestones of the project: open first, then by due date, then by name" validate:"required"`
}

func getMilestoneOutput(m projects.Milestone) MilestoneOutput {
	return MilestoneOutput{
		ID:                  m.ID,
		Project:             m.Project,
		Name:                m.Name,
		DueDate:             m.DueDate,
		DescriptionDocument: m.DescriptionDocument,
		CompletedAt:         m.CompletedAt,
		TasksCount:          numbers.Unsigned[uint64](m.TasksCount),
		CreatedAt:           m.CreatedAt,
		UpdatedAt:           m.UpdatedAt,
	}
}

// SprintOutput is a sprint of a project. Dates are days (YYYY-MM-DD);
// `end_date` is the last day of the sprint.
type SprintOutput struct {
	Number         uint32 `json:"number"           description:"Sprint number, from 1"`
	StartDate      string `json:"start_date"       description:"First day of the sprint (YYYY-MM-DD)"`
	EndDate        string `json:"end_date"         description:"Last day of the sprint (YYYY-MM-DD)"`
	Closed         bool   `json:"closed"           description:"Whether the sprint was closed"`
	Current        bool   `json:"current"          description:"Whether this is the current sprint"`
	TasksCount     uint64 `json:"tasks_count"      description:"Number of tasks planned in the sprint"`
	DoneTasksCount uint64 `json:"done_tasks_count" description:"Number of tasks of the sprint that are completed or archived"`
}

// SprintsOutput is a paginated list of sprints.
type SprintsOutput struct {
	List []SprintOutput `json:"list" description:"Sprints of the project, oldest first" validate:"required"`
}

// sprintDateLayout is the layout of sprint dates in REST payloads.
const sprintDateLayout = "2006-01-02"

func getSprintOutput(s projects.Sprint) SprintOutput {
	return SprintOutput{
		Number:         numbers.Unsigned[uint32](s.Number),
		StartDate:      s.StartDate.Format(sprintDateLayout),
		EndDate:        s.EndDate.Format(sprintDateLayout),
		Closed:         s.Closed,
		Current:        s.Current,
		TasksCount:     numbers.Unsigned[uint64](s.TasksCount),
		DoneTasksCount: numbers.Unsigned[uint64](s.DoneTasksCount),
	}
}

// setSprintOutput fills the sprint settings of a project output.
func setSprintOutput(out *ProjectOutput, s projects.SprintSettings) {
	out.SprintsEnabled = s.Enabled
	out.CurrentSprint = numbers.Unsigned[uint32](s.Current)
	if s.StartDay != nil {
		out.SprintStartDay = strings.ToLower(s.StartDay.String())
	}
	if s.LengthDays != nil {
		out.SprintLengthDays = numbers.Unsigned[uint32](*s.LengthDays)
	}
	if s.BeginDate != nil {
		out.SprintBeginDate = s.BeginDate.Format(sprintDateLayout)
	}
}

// orEmpty is a list, empty rather than nil: list fields are arrays in
// the specs, never null.
func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}
