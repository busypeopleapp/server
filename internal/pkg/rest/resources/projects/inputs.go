package projects

import (
	"encoding/json"
	"time"

	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/rest/statusesrest"
	"busypeople.tech/server/pkg/types"
)

// GetInput is the input for listing and searching projects in the session workspace.
//
// Any active member of the workspace may list projects.
type GetInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	Name     string `query:"name"     transform:"trimSpaces" description:"search projects by name"`
	Archived string `query:"archived"                        description:"Archived projects: hide (the default), show or only"                                            validate:"omitempty,oneof=hide show only"`
	Group    string `query:"group"                           description:"Only the projects of this project group (its identifier), or none for the projects in no group"`
}

// GetMyInput is the input for listing the projects the authenticated user is
// a member of within the session workspace.
type GetMyInput struct {
	workspace.AuthenticatedWorkspaceUser

	Group string `query:"group" description:"Only the projects of this project group (its identifier), or none for the projects in no group"`
}

// GetMyTasksInput lists the caller's open tasks across their projects.
type GetMyTasksInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	DueBefore *time.Time `query:"due_before" description:"Only the tasks due before this moment (RFC 3339); tasks without a due date are left out"`
	Sprint    string     `query:"sprint"     description:"current: only the tasks of their project's current sprint"                               validate:"omitempty,oneof=current"`
}

// SearchTasksInput searches the tasks of the session workspace.
type SearchTasksInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	Query string `query:"q"    description:"Words to look for: tasks whose title and description hold, together, words starting with each, case and accents ignored. A number (123 or #123) also finds that task" validate:"required,max=200" transform:"trimSpaces"`
	Open  bool   `query:"open" description:"true: only the open tasks (neither completed, closed nor archived, in a project not archived)"`
}

// GetByIDInput is the input for retrieving a project by its identifier.
//
// Any active member of the workspace may read a project; cross-workspace
// access is hidden behind a 404.
type GetByIDInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the project"`
}

// GetBySlugInput is the input for retrieving a project of the session
// workspace by its slug. Same visibility rules as `GetByIDInput`.
type GetBySlugInput struct {
	workspace.AuthenticatedWorkspaceUser

	Slug string `path:"slug" description:"Slug of the project"`
}

// PostInput is the input for creating a new project in the session workspace.
//
// Outside any group, only workspace admins may create projects; in a
// project group (`Group`), workspace admins and the group's admins. The
// handler checks it through the projects service.
//
// `Admins` and `Members` are optional lists of user IDs added to the
// project at creation. Each user must be an active member of the
// workspace; otherwise the request fails with `ErrInvalidUser` from the
// projects domain (mapped to a 422). A user listed in both is treated
// as admin.
//
// `Private` defaults to false (public project): every workspace user
// can read it, only members can write. Setting `Private = true`
// hides the project from non-members; only those who may create the
// project set it.
type PostInput struct {
	workspace.AuthenticatedWorkspaceUser

	Name              string      `json:"name"                         description:"New project name"                                                                                                                                                                                                   validate:"required,max=128"`
	Description       string      `json:"description,omitempty"        description:"Optional project description"                                                                                                                                                                                       validate:"max=1024"`
	LucideIcon        string      `json:"lucide_icon,omitempty"        description:"Optional lucide icon name to assign to the project"                                                                                                                                                                 validate:"max=128"`
	Private           bool        `json:"private,omitempty"            description:"Create the project as private (visible only to its members)"`
	Group             *types.IDV7 `json:"group,omitempty"              description:"Project group to create the project in: its members, admins and label categories are the project's too. Workspace admins and the group's admins may create a project in it; without a group, workspace admins only"`
	MilestonesEnabled bool        `json:"milestones_enabled,omitempty" description:"Turn milestones on for the project (default off)"`
	SprintsEnabled    bool        `json:"sprints_enabled,omitempty"    description:"Turn sprints on for the project (default off); requires the three sprint settings"`
	SprintStartDay    string      `json:"sprint_start_day,omitempty"   description:"Day of the week sprints start on"                                                                                                                                                                                   validate:"omitempty,oneof=monday tuesday wednesday thursday friday saturday sunday"`
	SprintLengthDays  *int32      `json:"sprint_length_days,omitempty" description:"Sprint length in days (1-365)"                                                                                                                                                                                      validate:"omitempty,min=1,max=365"`
	SprintBeginDate   string      `json:"sprint_begin_date,omitempty"  description:"First day of sprint 1 (YYYY-MM-DD), on the sprint start day"                                                                                                                                                        validate:"omitempty,datetime=2006-01-02"`
	// Admins / Members carry no validate tag: each element is required
	// to be a valid IDV7 by `types.IDV7.UnmarshalJSON`, which fails the
	// request before the validator runs. Adding `dive,required` would
	// only produce a noisy "validator is not handled" warning from the
	// OpenAPI generator (it doesn't emit `items.*` constraints) for no
	// runtime gain.
	Admins  []types.IDV7 `json:"admins,omitempty"  description:"User identifiers to add as project admins"`
	Members []types.IDV7 `json:"members,omitempty" description:"User identifiers to add as project members"`
}

// PatchIDInput is the input for updating a project.
//
// Authorization is checked in the handler: only project admins or workspace
// admins (even if not project members) may update.
//
// `LucideIcon` is a pointer so callers can omit it (no change) vs send an
// explicit empty string (clear / reset to empty). `Private` follows the
// same nil-vs-set convention — nil leaves the visibility unchanged, a
// pointer to a bool replaces it. The handler's project/workspace-admin
// gate is what enforces "only admins can set private".
type PatchIDInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID                types.IDV7 `path:"id" description:"Identifier of the project to update"`
	Name              string     `          description:"New project name"                                                                        json:"name,omitempty"               validate:"max=128"`
	Slug              *string    `          description:"New project slug: lowercase letters, digits and single hyphens, unique in the workspace" json:"slug,omitempty"               validate:"omitempty,max=128"`
	Description       *string    `          description:"New project description"                                                                 json:"description,omitempty"        validate:"omitempty,max=1024"`
	LucideIcon        *string    `          description:"New lucide icon name"                                                                    json:"lucide_icon,omitempty"        validate:"omitempty,max=128"`
	Private           *bool      `          description:"Toggle the private flag"                                                                 json:"private,omitempty"`
	MilestonesEnabled *bool      `          description:"Turn milestones on or off; off hides them without deleting anything"                     json:"milestones_enabled,omitempty"`
	SprintsEnabled    *bool      `          description:"Turn sprints on or off; off hides them without deleting anything"                        json:"sprints_enabled,omitempty"`
	SprintStartDay    *string    `          description:"New day of the week sprints start on"                                                    json:"sprint_start_day,omitempty"   validate:"omitempty,oneof=monday tuesday wednesday thursday friday saturday sunday"`
	SprintLengthDays  *int32     `          description:"New sprint length in days (1-365); moves the dates of every sprint"                      json:"sprint_length_days,omitempty" validate:"omitempty,min=1,max=365"`
	SprintBeginDate   *string    `          description:"New first day of sprint 1 (YYYY-MM-DD); moves the dates of every sprint"                 json:"sprint_begin_date,omitempty"  validate:"omitempty,datetime=2006-01-02"`
}

// ArchiveInput is the input for archiving or unarchiving a project.
type ArchiveInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the project"`
}

// FavoriteInput adds a project to the caller's favorites, or removes it.
type FavoriteInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the project"`
}

// MoveInput moves a project to another project group, or out of any.
type MoveInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7  `path:"id" description:"Identifier of the project"`
	Group  *types.IDV7 `          description:"Identifier of the project group to move the project to; null (or left out) takes it out of its group" json:"group"`
	DryRun bool        `          description:"Check the move and return what it would change, without moving the project"                                        query:"dry_run"`
}

// SwitchStatusesInput switches whether a project uses its group's task
// statuses.
type SwitchStatusesInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID      types.IDV7 `path:"id" description:"Identifier of the project"`
	Inherit *bool      `          description:"true to use the group's statuses (the project's go, its tasks in one back to todo); false to keep a copy of the group's as the project's own" json:"inherit" validate:"required"`
	DryRun  bool       `          description:"Check the switch and return what it would change, without switching"                                                                                                             query:"dry_run"`
}

// DeleteIDInput is the input for deleting a project.
//
// Only workspace admins (or instance admins) may delete projects.
type DeleteIDInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	ID types.IDV7 `path:"id" description:"Identifier of the project to delete"`
}

// MemberInput is the input for adding/removing a project member or
// granting/revoking the admin flag on a member.
//
// Authorization is checked in the handler: only project admins or workspace
// admins may manage members.
type MemberInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id"      description:"Identifier of the project"`
	UserID types.IDV7 `path:"user_id" description:"Identifier of the user"`
}

// GetActivitiesInput is the input for listing the recent activities of
// a project.
//
// Authorization mirrors `GetMembersInput`: any active member of the
// workspace owning the project may read the feed; the project itself
// doesn't have to admit the caller as a member.
//
// `Subject` is one of the `project_activity_subject` enum values
// (task / sub_task / milestone) — empty means "no filter". `SubjectID`
// restricts to a single entity; without `Subject`, it takes all of its
// subjects (a task moved under a parent has `task` and `sub_task`
// activities). `Since` is an optional
// activity id (UUIDv7); when present, only activities strictly newer
// than that id are returned. `SinceDate` is an optional RFC3339
// timestamp; when present, only activities created at or after it are
// returned. Both since filters apply when set. Pagination via `Range`.
type GetActivitiesInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	ID        types.IDV7     `path:"id" description:"Identifier of the project"`
	Subject   string         `          description:"Restrict to one subject"                                                                                                             query:"subject"    transform:"trimSpaces"`
	SubjectID types.NullIDV7 `          description:"Restrict to one entity; without subject, all its activities (a task moved under or out of a parent has both task and sub_task ones)" query:"subject_id"`
	Since     types.NullIDV7 `          description:"Only return activities newer than this activity id"                                                                                  query:"since"`
	SinceDate *time.Time     `          description:"Only return activities created at or after this RFC3339 timestamp"                                                                   query:"since_date"`
}

// GetActivitiesCountInput is the input for counting the activities of a
// project. It takes the same filters and authorization as
// `GetActivitiesInput`, without pagination.
type GetActivitiesCountInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID        types.IDV7     `path:"id" description:"Identifier of the project"`
	Subject   string         `          description:"Restrict to one subject"                                                                                                             query:"subject"    transform:"trimSpaces"`
	SubjectID types.NullIDV7 `          description:"Restrict to one entity; without subject, all its activities (a task moved under or out of a parent has both task and sub_task ones)" query:"subject_id"`
	Since     types.NullIDV7 `          description:"Only count activities newer than this activity id"                                                                                   query:"since"`
	SinceDate *time.Time     `          description:"Only count activities created at or after this RFC3339 timestamp"                                                                    query:"since_date"`
}

// ============================================================================
//                              Task statuses
// ============================================================================

// PostTaskStatusInput creates a new task status in a project. Only
// project admins (or workspace admins) may manage statuses.
//
// `FromTodo` flags whether tasks with no status (the implicit "todo"
// state) may transition into this one. `AfterStatuses` lists the
// status ids that may transition INTO this one. At least one of
// (`FromTodo == true`, non-empty `AfterStatuses`) must hold —
// otherwise the status is unreachable and the create is rejected.
//
// `VisualEditorX` / `VisualEditorY` are the optional 2D canvas
// coordinates used by the visual flow editor; omitted leaves the
// columns NULL so the editor can pick a default placement.
type PostTaskStatusInput struct {
	workspace.AuthenticatedWorkspaceUser
	statusesrest.StatusBody

	ID types.IDV7 `path:"id" description:"Identifier of the project"`
}

// GetTaskStatusesInput lists the statuses of a project. Any active
// member of the workspace owning the project may read.
type GetTaskStatusesInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the project"`
}

// PatchTaskStatusInput updates a task status. Project / workspace
// admins only — same gate as Post / Delete.
//
// All body fields are optional; supplied fields replace the
// corresponding column. For `AfterStatuses`, sending an empty array
// clears the list — the merged state is re-validated for
// reachability and for cross-project / self-references.
type PatchTaskStatusInput struct {
	workspace.AuthenticatedWorkspaceUser
	statusesrest.StatusPatchBody

	ID       types.IDV7 `path:"id"        description:"Identifier of the project"`
	StatusID types.IDV7 `path:"status_id" description:"Identifier of the status to update"`
}

// DeleteTaskStatusInput drops a task status. Tasks that referenced it
// have their `status` set to NULL via FK.
type DeleteTaskStatusInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID       types.IDV7 `path:"id"        description:"Identifier of the project"`
	StatusID types.IDV7 `path:"status_id" description:"Identifier of the status to delete"`
}

// ============================================================================
//                                  Tasks
// ============================================================================

// PostTaskInput creates a new task in a project. Any active project
// member can create tasks (workspace admins also have escalation).
//
// The server creates the task's description document with it; the
// optional `description` content becomes its first version.
type PostTaskInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID                  types.IDV7      `path:"id" description:"Identifier of the project"`
	ParentTask          types.NullIDV7  `          description:"Optional parent task id (creates a sub-task; one nesting level only)"                                                                                                   json:"parent_task,omitzero"`
	Name                string          `          description:"Task name"                                                                                                                                                              json:"name"                           validate:"required,max=256"`
	Description         json.RawMessage `          description:"Initial description: a ProseMirror doc JSON, saved as the first version of the description document the server creates with it (edit it later through /documents/{id})" json:"description,omitempty"          validate:"excluded_with=DescriptionMarkdown"`
	DescriptionMarkdown string          `          description:"Instead of description: the initial description in Markdown, 1 MiB at most"                                                                                             json:"description_markdown,omitempty" validate:"max=1048576"`
	Assignee            types.NullIDV7  `          description:"Optional assignee user id"                                                                                                                                              json:"assignee,omitzero"`
	Status              types.NullIDV7  `          description:"Optional status id (must belong to the same project); one that completes tasks completes the new task"                                                                  json:"status,omitzero"`
	DueDate             *time.Time      `          description:"Optional due date"                                                                                                                                                      json:"due_date,omitempty"`
	Milestone           types.NullIDV7  `          description:"Optional milestone of the project (top-level tasks only; milestones must be enabled)"                                                                                   json:"milestone,omitzero"`
	Sprint              *int32          `          description:"Optional sprint number to plan the task in (top-level tasks only; not a closed sprint; sprints must be enabled)"                                                        json:"sprint,omitempty"`
	Labels              []string        `          description:"Optional labels: category::value, or value ids, of the project's label categories (up to 50)"                                                                           json:"labels,omitempty"               validate:"max=50"`
}

// GetTasksInput lists tasks of a project, paginated, with optional
// parent / assignee / status / due-date / archived filters and a sort
// order.
//
// `WithDue` is the tri-state due-date presence filter (mirrors
// `WithStatus`). `DueAfter` / `DueBefore` bound the due date inclusively;
// both imply the task has a due date and compose into a window.
//
// `Order` defaults to `created` (id DESC ⇒ newest first). `OrderDesc`
// flips the natural direction of the chosen order — see
// [module.ListTasksParams] for the per-order defaults.
type GetTasksInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	ID                types.IDV7     `path:"id" description:"Identifier of the project"`
	ParentTask        types.NullIDV7 `          description:"Restrict to sub-tasks of this parent task"                                                                                                                                                                                                                                                                                                                                                                                         query:"parent_task"`
	TopLevelOnly      bool           `          description:"If true and parent_task is unset, restrict to top-level tasks"                                                                                                                                                                                                                                                                                                                                                                     query:"top_level_only"`
	Name              string         `          description:"Partial case-insensitive match on task name; a task number (123 or #123) also matches that task"                                                                                                                                                                                                                                                                                                                                   query:"name"                transform:"trimSpaces"`
	Assignee          []types.IDV7   `          description:"Restrict to tasks assigned to one of these users (repeat the param)"                                                                                                                                                                                                                                                                                                                                                               query:"assignee"`
	Assigned          *bool          `          description:"Tri-state: omitted = no filter; true = only assigned tasks; false = only unassigned tasks, or, with assignee, unassigned ones and those of these users."                                                                                                                                                                                                                                                                           query:"assigned"`
	Status            []types.IDV7   `          description:"Restrict to tasks with one of these statuses (repeat the param)"                                                                                                                                                                                                                                                                                                                                                                   query:"status"`
	WithStatus        *bool          `          description:"Tri-state: omitted = no filter; true = only tasks with a status; false = only tasks without a status, or, with status, those without one and those with one of these."                                                                                                                                                                                                                                                             query:"with_status"`
	Milestone         []types.IDV7   `          description:"Restrict to tasks of one of these milestones (repeat the param). Ignored while milestones are disabled."                                                                                                                                                                                                                                                                                                                           query:"milestone"`
	WithMilestone     *bool          `          description:"Tri-state: omitted = no filter; true = only tasks with a milestone; false = only tasks without one, or, with milestone, those without one and those with one of these. Ignored while milestones are disabled."                                                                                                                                                                                                                     query:"with_milestone"`
	Sprint            []string       `          description:"Restrict to tasks of these sprints: numbers or current (repeat the param). Ignored while sprints are disabled."                                                                                                                                                                                                                                                                                                                    query:"sprint"`
	WithSprint        *bool          `          description:"Tri-state: omitted = no filter; true = only planned tasks; false = only unplanned ones, or, with sprint, unplanned ones and those of these sprints. Ignored while sprints are disabled."                                                                                                                                                                                                                                           query:"with_sprint"`
	Labels            string         `          description:"Label filter, e.g. priority::high and not area::[api, web] (see the labels package)"                                                                                                                                                                                                                                                                                                                                               query:"labels"                                     validate:"max=1000"`
	HasLabel          []string       `          description:"Only tasks with a value of this label category (repeat the param, up to 50)"                                                                                                                                                                                                                                                                                                                                                       query:"has_label"                                  validate:"max=50"`
	HasLabelValue     []string       `          description:"Only tasks with this label, category::value (repeat the param, up to 50)"                                                                                                                                                                                                                                                                                                                                                          query:"has_label_value"                            validate:"max=50"`
	WithDue           *bool          `          description:"Tri-state: omitted = no filter; true = only tasks with a due date; false = only tasks without a due date."                                                                                                                                                                                                                                                                                                                         query:"with_due"`
	DueAfter          *time.Time     `          description:"Only tasks whose due date is on or after this RFC3339 timestamp (implies a due date is set)."                                                                                                                                                                                                                                                                                                                                      query:"due_after"`
	DueBefore         *time.Time     `          description:"Only tasks whose due date is on or before this RFC3339 timestamp (implies a due date is set)."                                                                                                                                                                                                                                                                                                                                     query:"due_before"`
	Archived          bool           `          description:"If true, also include archived tasks. Default: archived tasks are hidden."                                                                                                                                                                                                                                                                                                                                                         query:"archived"`
	ArchivedOnly      bool           `          description:"If true, only archived tasks (overrides archived). Composes via AND with the other filters; completed tasks stay hidden unless completed=true."                                                                                                                                                                                                                                                                                    query:"archived_only"`
	WithSubTasks      *bool          `          description:"Tri-state: omitted = no filter; true = only tasks with sub-tasks; false = only tasks without. Sub-tasks count as sub_tasks_count counts them: not archived, done ones included. With sub_tasks=nested, filters the top-level tasks only; ignored with parent_task."                                                                                                                                                                query:"with_sub_tasks"`
	Completed         bool           `          description:"If true, also include completed tasks. Default: completed tasks are hidden."                                                                                                                                                                                                                                                                                                                                                       query:"completed"`
	CompletedOnly     bool           `          description:"If true, only completed tasks (overrides completed). Composes via AND with the other filters; archived tasks stay hidden unless archived=true."                                                                                                                                                                                                                                                                                    query:"completed_only"`
	ExcludeClosed     bool           `          description:"If true, hide closed tasks, whatever completed and completed_only say. A closed task is done without being completed: completed and completed_only include it otherwise. Boards never show closed tasks."                                                                                                                                                                                                                          query:"exclude_closed"`
	Order             string         `          description:"Sort order: created (default), name, assignee, due_date, done_at, position (manual order; filter on one status or one parent)"                                                                                                                                                                                                                                                                                                     query:"order"                                      validate:"omitempty,oneof=created name assignee due_date done_at position" default:"created"`
	OrderDesc         bool           `          description:"Reverse the natural direction of order (created/done_at: ASC instead of DESC; name/assignee/due_date: DESC)"                                                                                                                                                                                                                                                                                                                       query:"order_desc"`
	SubTasks          string         `          description:"nested: list top-level tasks (top_level_only implied), each with its sub-tasks matching the filters (sub_tasks) and whether it matches itself (matches). A task is listed when it or one of its sub-tasks matches; one listed only for its sub-tasks still passes archived. Sub-tasks match milestone, sprint, with_milestone and with_sprint by their parent's, the other filters by their own values. Refused with parent_task." query:"sub_tasks"                                  validate:"omitempty,oneof=nested"`
	SubTasksCompleted bool           `          description:"With sub_tasks=nested, also list the completed sub-tasks under each parent, whatever completed says: completed then filters the top-level tasks only. A completed sub-task still doesn't list its parent; the other filters still apply to sub-tasks."                                                                                                                                                                             query:"sub_tasks_completed"`
}

// GetTaskInput retrieves one task by id within a project.
type GetTaskInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id"      description:"Identifier of the project"`
	TaskID types.IDV7 `path:"task_id" description:"Identifier of the task"`
}

// GetTaskByNumberInput retrieves a task of the session workspace by its
// number (the "#123" shown to people). Same visibility rules as
// `GetTaskInput`, checked on the task's project.
type GetTaskByNumberInput struct {
	workspace.AuthenticatedWorkspaceUser

	Number int64 `path:"number" description:"Task number, unique in the workspace (without the #)" validate:"min=1"`
}

// PatchTaskInput updates a task. Project member / workspace admin gate.
//
// `Assignee`, `Status` and `DueDate` follow JSON merge-patch semantics:
// an omitted key leaves the field unchanged, `null` clears it and a
// value sets it. Clearing the status puts the task back to the implicit
// "todo" state.
//
// The task's description is edited through its document
// (`description_document`, `/documents/{id}`).
type PatchTaskInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID        types.IDV7              `path:"id"      description:"Identifier of the project"`
	TaskID    types.IDV7              `path:"task_id" description:"Identifier of the task to update"`
	Name      *string                 `               description:"New task name"                                                                                                                              json:"name,omitempty"     validate:"omitempty,max=256"`
	Assignee  types.Patch[types.IDV7] `               description:"New assignee; null unassigns the task"                                                                                                      json:"assignee,omitzero"`
	Status    types.Patch[types.IDV7] `               description:"New status; null puts the task back to todo. A status that completes tasks completes it; leaving one for a status that does not reopens it" json:"status,omitzero"`
	Milestone types.Patch[types.IDV7] `               description:"New milestone (top-level tasks only); null removes it"                                                                                      json:"milestone,omitzero"`
	Sprint    types.Patch[int32]      `               description:"New sprint number (top-level tasks only; not a closed sprint); null unplans the task"                                                       json:"sprint,omitzero"`
	Labels    *[]string               `               description:"New labels (category::value, or value ids; up to 50), replacing the current ones; an empty list removes them"                               json:"labels,omitempty"   validate:"omitempty,max=50"`
	DueDate   types.Patch[time.Time]  `               description:"New due date; null removes it"                                                                                                              json:"due_date,omitzero"`
}

// PatchTasksBatchInput applies one partial-update payload to a set of
// tasks scoped to a single project. Same auth gate as the single-row
// PATCH (`HandlePatchTask`): project member OR workspace admin.
//
// The four mutable fields mirror the columns the single PATCH (plus
// the dedicated PUT routes) can touch:
//
//   - `assignee`  — merge-patch IDV7: omitted = no change, `null` =
//     unassign every task, value = assign (matches the single PATCH).
//   - `due_date`  — merge-patch time: omitted = no change, `null` =
//     remove the due date, value = set it.
//   - `completed` — tri-state `*bool`: omitted = no change, `true` =
//     stamp `completed_at = NOW()`, `false` = clear it.
//   - `archived`  — tri-state `*bool`: same shape as `completed`.
//
// At least one mutable field must be set or the handler returns 422.
// `task_ids` is required, 1–50; any id that doesn't belong to the
// path-scoped project rolls back the whole batch and surfaces in the
// 404 response.
type PatchTasksBatchInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID        types.IDV7              `path:"id" description:"Identifier of the project"`
	TaskIDs   []types.IDV7            `          description:"Task ids to update (1–50); every id must belong to the project"                                        json:"task_ids"            validate:"min=1,max=50"`
	Assignee  types.Patch[types.IDV7] `          description:"New assignee for every task in the batch; null unassigns them"                                         json:"assignee,omitzero"`
	DueDate   types.Patch[time.Time]  `          description:"New due date for every task in the batch; null removes it"                                             json:"due_date,omitzero"`
	Milestone types.Patch[types.IDV7] `          description:"New milestone for every task in the batch (top-level tasks only); null removes it"                     json:"milestone,omitzero"`
	Sprint    types.Patch[int32]      `          description:"New sprint for every task in the batch (top-level tasks only; not a closed sprint); null unplans them" json:"sprint,omitzero"`
	Completed *bool                   `          description:"Tri-state: omitted = no change; true = mark every task completed; false = reopen them"                 json:"completed,omitempty"`
	Archived  *bool                   `          description:"Tri-state: omitted = no change; true = archive every task; false = un-archive them"                    json:"archived,omitempty"`
}

// DeleteTaskInput drops a task (and its sub-tasks via FK cascade).
// Project / workspace admins only.
type DeleteTaskInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id"      description:"Identifier of the project"`
	TaskID types.IDV7 `path:"task_id" description:"Identifier of the task to delete"`
}

// PutTaskCompletedInput toggles completion. Body carries `completed`, and
// `with_sub_tasks` to complete a task's open sub-tasks with it.
type PutTaskCompletedInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID           types.IDV7 `path:"id"      description:"Identifier of the project"`
	TaskID       types.IDV7 `path:"task_id" description:"Identifier of the task"`
	Completed    bool       `               description:"true to mark complete, false to reopen"                                                                                                                                 json:"completed"`
	WithSubTasks bool       `               description:"With completed true, also complete the task's open sub-tasks, in the same transaction, each with its own activity and event; ignored when reopening and for a sub-task" json:"with_sub_tasks,omitempty"`
}

// PutTaskClosedInput closes or reopens a task. Body carries `closed`, and
// `with_sub_tasks` to close a task's open sub-tasks with it.
type PutTaskClosedInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID           types.IDV7 `path:"id"      description:"Identifier of the project"`
	TaskID       types.IDV7 `path:"task_id" description:"Identifier of the task"`
	Closed       bool       `               description:"true to close, false to reopen a closed task"                                                                                                                     json:"closed"`
	WithSubTasks bool       `               description:"With closed true, also close the task's open sub-tasks, in the same transaction, each with its own activity and event; ignored when reopening and for a sub-task" json:"with_sub_tasks,omitempty"`
}

// PutTaskPositionInput moves a task in the manual order, optionally
// into another status column. Project member / workspace admin gate.
//
// `Status` follows JSON merge-patch semantics: omitted keeps the current
// status, `null` moves the task to the todo column, a value moves it to
// that status. `After` is the task to place it behind, which must be in
// the target group (same status column for a top-level task, same
// parent for a sub-task); omitted or `null` puts it first. `Reopen`
// also clears the task's completion in the same transaction, e.g. when
// a card is dragged out of a Completed column.
type PutTaskPositionInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7              `path:"id"      description:"Identifier of the project"`
	TaskID     types.IDV7              `path:"task_id" description:"Identifier of the task to move"`
	ParentTask types.Patch[types.IDV7] `               description:"Task to move it under, a top-level task of the project; null makes it a task of its own; omit to keep its parent"                                                               json:"parent_task,omitzero"`
	Status     types.Patch[types.IDV7] `               description:"Target status; null moves the task to the todo column; omit to keep its status. A status that completes tasks completes it; leaving one for a status that does not reopens it"  json:"status,omitzero"`
	After      types.NullIDV7          `               description:"Task to place it behind in the target group; omit or null to put it first"                                                                                                      json:"after,omitzero"`
	Reopen     bool                    `               description:"Also reopen the task if it is completed (same transaction, same events as PUT .../completed with false); a target status that completes tasks wins: the task ends up completed" json:"reopen,omitempty"`
}

// PutTaskArchivedInput toggles archived state. Body carries `archived`.
type PutTaskArchivedInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID       types.IDV7 `path:"id"      description:"Identifier of the project"`
	TaskID   types.IDV7 `path:"task_id" description:"Identifier of the task"`
	Archived bool       `               description:"true to archive, false to unarchive" json:"archived"`
}

// ============================================================================
//                                Documents
// ============================================================================

// GetMembersInput is the input for searching members of a project.
//
// All filters are optional and combined with AND. Any active member
// of the workspace owning the project may run the search; the
// project itself does not have to admit the caller as a member —
// that mirrors the workspace-scoped routes (`/workspaces/members`,
// `/projects`) and matches the existing visibility model where
// workspace members can see all projects in the workspace.
type GetMembersInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	ID      types.IDV7   `path:"id" description:"Identifier of the project"`
	Text    string       `          description:"Words, split on spaces, each found inside the first name, last name, email or nickname, anywhere in the field, ignoring case and accents (jerome finds Jérôme); at least 3 characters. Members where a word starts a field, or a word within it, come first, then by name, instead of admins first" query:"text"    transform:"trimSpaces"           validate:"omitempty,min=3"`
	Email   string       `          description:"Exact email match"                                                                                                                                                                                                                                                                                  query:"email"   transform:"lowercase,trimSpaces"`
	UserIDs []types.IDV7 `          description:"Restrict to these users (repeat the param)"                                                                                                                                                                                                                                                         query:"user_id"                                  validate:"max=50"`
	Admin   bool         `          description:"If true, only return project admins"                                                                                                                                                                                                                                                                query:"admin"`
	Source  string       `          description:"project for the project's own members only, group for the members of its project group only; both when left out"                                                                                                                                                                                    query:"source"                                   validate:"omitempty,oneof=project group"`
}

// ============================================================================
//                                   Boards
// ============================================================================

// GetBoardsInput lists the boards of a project visible to the caller:
// their own plus the shared ones. Any workspace member, unless the project
// is private.
type GetBoardsInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	ID types.IDV7 `path:"id" description:"Identifier of the project"`
}

// PostBoardInput creates a board owned by the caller. Project member /
// workspace admin gate; only project / workspace admins may create it
// already shared.
//
// `Statuses` are the active status columns in display order (empty for
// every status); `Assignees` restricts the board to tasks assigned to
// one of these project members (empty for no filter). `IncludeTodo`
// shows the todo column (tasks with no status) and defaults to true.
type PostBoardInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID               types.IDV7   `path:"id" description:"Identifier of the project"`
	Name             string       `          description:"Board name"                                                                                   json:"name"                        validate:"required,max=128"`
	Shared           bool         `          description:"Share the board with every project member (project or workspace admins only)"                 json:"shared,omitempty"`
	Statuses         []types.IDV7 `          description:"Active status columns, in display order; empty for every status"                              json:"statuses,omitempty"`
	Assignees        []types.IDV7 `          description:"Only show tasks assigned to one of these project members; empty for no filter"                json:"assignees,omitempty"`
	Milestones       []types.IDV7 `          description:"Only show tasks of one of these milestones; empty for no filter (milestones must be enabled)" json:"milestones,omitempty"`
	Sprints          []int32      `          description:"Only show tasks of these sprints (numbers); empty for no filter (sprints must be enabled)"    json:"sprints,omitempty"`
	CurrentSprint    bool         `          description:"Only show tasks of the current sprint, following it as sprints get closed"                    json:"current_sprint,omitempty"`
	Labels           string       `          description:"Only show tasks matching this label filter (category::value...); empty for no filter"         json:"labels,omitempty"            validate:"max=1000"`
	IncludeArchived  bool         `          description:"Include archived tasks"                                                                       json:"include_archived,omitempty"`
	IncludeCompleted bool         `          description:"Include completed tasks"                                                                      json:"include_completed,omitempty"`
	IncludeTodo      *bool        `          description:"Show the todo column (tasks with no status); defaults to true"                                json:"include_todo,omitempty"`
}

// GetBoardInput reads one board. Anyone who can see the project reads its
// shared boards and their own; project members and workspace admins read
// any board of the project, shared or not.
type GetBoardInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID      types.IDV7 `path:"id"       description:"Identifier of the project"`
	BoardID types.IDV7 `path:"board_id" description:"Identifier of the board"`
}

// PatchBoardInput partially updates a board: omitted fields are left
// unchanged, an empty list clears it.
//
// `Shared` may only be changed by project / workspace admins. `Slug` may
// be changed by the board's owner or by an admin. The other fields may
// be changed by the board's owner, or by an admin when the board has no
// owner any more.
type PatchBoardInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID               types.IDV7    `path:"id"       description:"Identifier of the project"`
	BoardID          types.IDV7    `path:"board_id" description:"Identifier of the board"`
	Name             *string       `                description:"New board name"                                                                                                            json:"name,omitempty"              validate:"omitempty,max=128"`
	Slug             *string       `                description:"New slug: lowercase letters, digits and single hyphens, unique in the project (board owner or project / workspace admins)" json:"slug,omitempty"              validate:"omitempty,max=128"`
	Shared           *bool         `                description:"Share or unshare the board (project or workspace admins only)"                                                             json:"shared,omitempty"`
	Statuses         *[]types.IDV7 `                description:"New active status columns, in display order; empty for every status"                                                       json:"statuses,omitempty"`
	Assignees        *[]types.IDV7 `                description:"New assignee filter; empty for no filter"                                                                                  json:"assignees,omitempty"`
	Milestones       *[]types.IDV7 `                description:"New milestone filter; empty for no filter"                                                                                 json:"milestones,omitempty"`
	Sprints          *[]int32      `                description:"New sprint filter; empty for no filter"                                                                                    json:"sprints,omitempty"`
	CurrentSprint    *bool         `                description:"Show only tasks of the current sprint"                                                                                     json:"current_sprint,omitempty"`
	Labels           *string       `                description:"New label filter (category::value...); empty for no filter"                                                                json:"labels,omitempty"            validate:"omitempty,max=1000"`
	IncludeArchived  *bool         `                description:"Include archived tasks"                                                                                                    json:"include_archived,omitempty"`
	IncludeCompleted *bool         `                description:"Include completed tasks"                                                                                                   json:"include_completed,omitempty"`
	IncludeTodo      *bool         `                description:"Show the todo column (tasks with no status)"                                                                               json:"include_todo,omitempty"`
}

// GetBoardBySlugInput reads one board of the project by its slug. Same
// rules as `GetBoardInput`.
type GetBoardBySlugInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID   types.IDV7 `path:"id"   description:"Identifier of the project"`
	Slug string     `path:"slug" description:"Slug of the board"`
}

// DeleteBoardInput deletes a board: its owner, or a project / workspace
// admin when the board has no owner any more.
type DeleteBoardInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID      types.IDV7 `path:"id"       description:"Identifier of the project"`
	BoardID types.IDV7 `path:"board_id" description:"Identifier of the board"`
}

// ============================================================================
//                                 Milestones
// ============================================================================

// GetMilestonesInput lists the milestones of a project. Any workspace
// member, unless the project is private; empty while milestones are
// disabled.
type GetMilestonesInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the project"`
}

// PostMilestoneInput creates a milestone. Project / workspace admins
// only; the project must have milestones enabled.
type PostMilestoneInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID                  types.IDV7      `path:"id" description:"Identifier of the project"`
	Name                string          `          description:"Milestone name, unique in the project"                                                                                                                                  json:"name"                           validate:"required,max=128"`
	DueDate             *time.Time      `          description:"Optional due date"                                                                                                                                                      json:"due_date,omitempty"`
	Description         json.RawMessage `          description:"Initial description: a ProseMirror doc JSON, saved as the first version of the description document the server creates with it (edit it later through /documents/{id})" json:"description,omitempty"          validate:"excluded_with=DescriptionMarkdown"`
	DescriptionMarkdown string          `          description:"Instead of description: the initial description in Markdown, 1 MiB at most"                                                                                             json:"description_markdown,omitempty" validate:"max=1048576"`
}

// GetMilestoneInput reads one milestone. Any workspace member, unless the
// project is private; not found while milestones are disabled.
type GetMilestoneInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID          types.IDV7 `path:"id"           description:"Identifier of the project"`
	MilestoneID types.IDV7 `path:"milestone_id" description:"Identifier of the milestone"`
}

// PatchMilestoneInput partially updates a milestone. Project / workspace
// admins only. `DueDate` follows merge-patch semantics: omitted keeps
// it, `null` removes it. The description is edited through its document.
type PatchMilestoneInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID          types.IDV7             `path:"id"           description:"Identifier of the project"`
	MilestoneID types.IDV7             `path:"milestone_id" description:"Identifier of the milestone"`
	Name        *string                `                    description:"New milestone name, unique in the project" json:"name,omitempty"    validate:"omitempty,max=128"`
	DueDate     types.Patch[time.Time] `                    description:"New due date; null removes it"             json:"due_date,omitzero"`
}

// PutMilestoneCompletedInput marks a milestone completed or reopens it.
// Project / workspace admins only.
type PutMilestoneCompletedInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID          types.IDV7 `path:"id"           description:"Identifier of the project"`
	MilestoneID types.IDV7 `path:"milestone_id" description:"Identifier of the milestone"`
	Completed   bool       `                    description:"true to mark completed, false to reopen" json:"completed"`
}

// DeleteMilestoneInput deletes a milestone; its tasks lose it. Project /
// workspace admins only.
type DeleteMilestoneInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID          types.IDV7 `path:"id"           description:"Identifier of the project"`
	MilestoneID types.IDV7 `path:"milestone_id" description:"Identifier of the milestone"`
}

// ============================================================================
//                                   Labels
// ============================================================================

// GetLabelsInput lists the label categories of a project with their
// values. Same visibility as the project's tasks.
type GetLabelsInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id" description:"Identifier of the project"`
	Counts bool       `          description:"Add, for facets, how many tasks that are not archived have each value and leave each category unset" query:"counts"`
}

// PostLabelCategoryInput creates a label category. Project / workspace
// admins only.
type PostLabelCategoryInput struct {
	workspace.AuthenticatedWorkspaceUser
	labelsrest.CategoryBody

	ID types.IDV7 `path:"id" description:"Identifier of the project"`
}

// PatchLabelCategoryInput partially updates a label category. Project /
// workspace admins only.
type PatchLabelCategoryInput struct {
	workspace.AuthenticatedWorkspaceUser
	labelsrest.CategoryPatchBody

	ID         types.IDV7 `path:"id"          description:"Identifier of the project"`
	CategoryID types.IDV7 `path:"category_id" description:"Identifier of the label category"`
}

// DeleteLabelCategoryInput deletes a label category: its tasks lose its
// values and boards filtering on it lose it. Project / workspace admins
// only.
type DeleteLabelCategoryInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7 `path:"id"          description:"Identifier of the project"`
	CategoryID types.IDV7 `path:"category_id" description:"Identifier of the label category"`
}

// PostLabelValueInput adds a value last in a label category. Project /
// workspace admins only.
type PostLabelValueInput struct {
	workspace.AuthenticatedWorkspaceUser
	labelsrest.ValueBody

	ID         types.IDV7 `path:"id"          description:"Identifier of the project"`
	CategoryID types.IDV7 `path:"category_id" description:"Identifier of the label category"`
}

// PatchLabelValueInput partially updates or moves a label value. Project
// / workspace admins only.
type PatchLabelValueInput struct {
	workspace.AuthenticatedWorkspaceUser
	labelsrest.ValuePatchBody

	ID         types.IDV7 `path:"id"          description:"Identifier of the project"`
	CategoryID types.IDV7 `path:"category_id" description:"Identifier of the label category"`
	ValueID    types.IDV7 `path:"value_id"    description:"Identifier of the value"`
}

// DeleteLabelValueInput deletes a label value: its tasks lose it and
// boards filtering on it lose it. Project / workspace admins only.
type DeleteLabelValueInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7 `path:"id"          description:"Identifier of the project"`
	CategoryID types.IDV7 `path:"category_id" description:"Identifier of the label category"`
	ValueID    types.IDV7 `path:"value_id"    description:"Identifier of the value"`
}

// ============================================================================
//                                   Sprints
// ============================================================================

// GetSprintsInput lists the sprints of a project: every sprint up to the
// current one, plus `Upcoming` future ones, oldest first. Any workspace
// member, unless the project is private; empty while sprints are
// disabled.
type GetSprintsInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	ID       types.IDV7 `path:"id" description:"Identifier of the project"`
	Upcoming int32      `          description:"Number of sprints after the current one to include (0-52)" query:"upcoming" default:"3" validate:"min=0,max=52"`
}

// GetSprintInput reads one sprint: a number or "current". Any workspace
// member, unless the project is private; not found while sprints are
// disabled.
type GetSprintInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id"     description:"Identifier of the project"`
	Sprint string     `path:"sprint" description:"Sprint number, or current"`
}

// PostCloseSprintInput closes the current sprint. Project / workspace
// admins only.
type PostCloseSprintInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the project"`
}

// TaskThreadsInput lists the comment threads of a task.
type TaskThreadsInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID       types.IDV7 `path:"id"      description:"Identifier of the project"`
	TaskID   types.IDV7 `path:"task_id" description:"Identifier of the task"`
	Markdown bool       `               description:"Also return the content in Markdown, as markdown writes take it back" query:"markdown"`
}

// PostTaskThreadInput opens a comment thread on a task.
type PostTaskThreadInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID       types.IDV7      `path:"id"      description:"Identifier of the project"`
	TaskID   types.IDV7      `path:"task_id" description:"Identifier of the task"`
	Activity *types.IDV7     `               description:"The status change the thread is opened on: the activity id a PATCH changing the status, PUT completed, PUT archived or PUT position returned" json:"activity,omitempty"`
	Content  json.RawMessage `               description:"First comment, a ProseMirror doc of the comment profile"                                                                                      json:"content,omitempty"  validate:"required_without=Markdown,excluded_with=Markdown"`
	Markdown string          `               description:"Instead of content: the first comment in Markdown (no headings or tables), 1 MiB at most"                                                     json:"markdown,omitempty" validate:"required_without=Content,max=1048576"`
}

// PostTaskCommentInput replies in a comment thread of a task.
type PostTaskCommentInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID       types.IDV7      `path:"id"        description:"Identifier of the project"`
	TaskID   types.IDV7      `path:"task_id"   description:"Identifier of the task"`
	ThreadID types.IDV7      `path:"thread_id" description:"Identifier of the thread"`
	Content  json.RawMessage `                 description:"Comment, a ProseMirror doc of the comment profile"                                  json:"content,omitempty"  validate:"required_without=Markdown,excluded_with=Markdown"`
	Markdown string          `                 description:"Instead of content: the comment in Markdown (no headings or tables), 1 MiB at most" json:"markdown,omitempty" validate:"required_without=Content,max=1048576"`
}

// PatchTaskCommentInput edits a comment of a task.
type PatchTaskCommentInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID        types.IDV7      `path:"id"         description:"Identifier of the project"`
	TaskID    types.IDV7      `path:"task_id"    description:"Identifier of the task"`
	CommentID types.IDV7      `path:"comment_id" description:"Identifier of the comment"`
	Content   json.RawMessage `                  description:"New body, a ProseMirror doc of the comment profile"                                  json:"content,omitempty"  validate:"required_without=Markdown,excluded_with=Markdown"`
	Markdown  string          `                  description:"Instead of content: the new body in Markdown (no headings or tables), 1 MiB at most" json:"markdown,omitempty" validate:"required_without=Content,max=1048576"`
}

// TaskCommentInput targets a comment of a task.
type TaskCommentInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID        types.IDV7 `path:"id"         description:"Identifier of the project"`
	TaskID    types.IDV7 `path:"task_id"    description:"Identifier of the task"`
	CommentID types.IDV7 `path:"comment_id" description:"Identifier of the comment"`
}

// TaskCommentReactionInput targets a member's reaction to a comment of a
// task.
type TaskCommentReactionInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID        types.IDV7 `path:"id"         description:"Identifier of the project"`
	TaskID    types.IDV7 `path:"task_id"    description:"Identifier of the task"`
	CommentID types.IDV7 `path:"comment_id" description:"Identifier of the comment"`
	Emoji     string     `path:"emoji"      description:"One Unicode emoji, or :shortcode: of a custom emoji of the workspace, URL-encoded"`
}
