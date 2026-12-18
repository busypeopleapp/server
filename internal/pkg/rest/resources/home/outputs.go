package home

import (
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/pkg/types"
)

// SummaryOutput is what needs the caller today, counted.
type SummaryOutput struct {
	Invitations         uint64 `json:"invitations"          description:"Events and series the caller is invited to and has not answered, not cancelled, from 180 days back to 366 days ahead, each once; 0 when calendars are off"`
	ReviewsDue          uint64 `json:"reviews_due"          description:"Pages the caller reviews, and can open, whose review date has come (their local date)"`
	TasksOverdue        uint64 `json:"tasks_overdue"        description:"The caller's open tasks due on a day before today, in their time zone (else the workspace's)"`
	TasksDueToday       uint64 `json:"tasks_due_today"      description:"The caller's open tasks due today, in their time zone (else the workspace's)"`
	Mentions            uint64 `json:"mentions"             description:"Unread mentions across chats, as GET /chats/sync counts them (up to 100 a chat), muted chats left out; 0 when chats are off"`
	RemindersDue        uint64 `json:"reminders_due"        description:"The caller's overdue reminders, as GET /documents/reminders/count?state=overdue"`
	NotificationsUnread uint64 `json:"notifications_unread" description:"The caller's unread notifications, as GET /notifications/unread_count"`
}

// PulseSprintOutput is the current sprint of a project.
type PulseSprintOutput struct {
	Number         uint32 `json:"number"           validate:"required"`
	StartDate      string `json:"start_date"       validate:"required" description:"First day, YYYY-MM-DD"`
	EndDate        string `json:"end_date"         validate:"required" description:"Last day, YYYY-MM-DD"`
	DoneTasksCount uint64 `json:"done_tasks_count"                     description:"Its tasks completed or archived"`
	TasksCount     uint64 `json:"tasks_count"                          description:"Its tasks"`
}

// PulseProjectOutput is a project of the caller.
type PulseProjectOutput struct {
	ID               types.IDV7         `json:"id"                 validate:"required"`
	Name             string             `json:"name"               validate:"required"`
	Slug             string             `json:"slug"               validate:"required"`
	Sprint           *PulseSprintOutput `json:"sprint"                                 description:"Its current sprint; null while sprints are off"`
	OpenedTasksCount uint64             `json:"opened_tasks_count"                     description:"Tasks neither completed nor archived, sub-tasks included"`
}

// PulseOutput are the figures of the workspace for the caller.
type PulseOutput struct {
	OpenTasks      uint64               `json:"open_tasks"       description:"Tasks neither completed nor archived in the caller's projects not archived"`
	DoneThisWeek   uint64               `json:"done_this_week"   description:"Tasks completed this week in the caller's projects not archived; the week starts on Monday in the caller's time zone (else the workspace's)"`
	ReviewsWaiting uint64               `json:"reviews_waiting"  description:"Pages in review that the caller can open"`
	EventsThisWeek uint64               `json:"events_this_week" description:"The caller's calendar occurrences this week, as GET /calendars/stats counts them; 0 when calendars are off"`
	Projects       []PulseProjectOutput `json:"projects"         description:"The caller's projects not archived, most recently active first, 10 at most"                                                                  validate:"required"`
}

// TeamGroupOutput is a group the caller is in.
type TeamGroupOutput struct {
	ID           types.IDV7                         `json:"id"            validate:"required"`
	Name         string                             `json:"name"          validate:"required"`
	MembersCount uint64                             `json:"members_count"                     description:"Its active members"`
	Members      []workspaces.WorkspaceMemberOutput `json:"members"       validate:"required" description:"Its active members, by name, at most 100 (members_count gives the total), as GET /workspaces/members_batch gives them"`
}

// TeamProjectOutput is a project of the caller.
type TeamProjectOutput struct {
	ID           types.IDV7                         `json:"id"            validate:"required"`
	Slug         string                             `json:"slug"          validate:"required"`
	Name         string                             `json:"name"          validate:"required"`
	MembersCount uint64                             `json:"members_count"                     description:"Its active members"`
	Members      []workspaces.WorkspaceMemberOutput `json:"members"       validate:"required" description:"Its active members, by name, at most 100 (members_count gives the total), as GET /workspaces/members_batch gives them"`
}

// TeamOutput is who the caller works with.
type TeamOutput struct {
	Groups   []TeamGroupOutput                  `json:"groups"   validate:"required" description:"The groups the caller is in, by name"`
	Projects []TeamProjectOutput                `json:"projects" validate:"required" description:"The caller's projects that are not archived, by name"`
	People   []workspaces.WorkspaceMemberOutput `json:"people"   validate:"required" description:"The distinct members of these groups and projects, the caller left out, those sharing the most of them first, then by name; at most 20"`
}
