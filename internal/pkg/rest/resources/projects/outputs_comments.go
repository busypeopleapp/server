package projects

import (
	"time"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	docsResource "busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/pkg/types"
)

// TaskThreadOutput is a comment thread of a task.
type TaskThreadOutput struct {
	ID           types.IDV7                   `json:"id"                      description:"Identifier"`
	Task         types.IDV7                   `json:"task"                    description:"The task (or sub-task) it is on"`
	CreatedBy    types.NullIDV7               `json:"created_by"              description:"Who opened it"`
	CreatedAt    time.Time                    `json:"created_at"              description:"When it was opened"`
	StatusChange *StatusChangeOutput          `json:"status_change,omitempty" description:"The status change it was opened on; absent without one"`
	Comments     []docsResource.CommentOutput `json:"comments"                description:"Comments, oldest first: the first one, then the replies" validate:"required"`
}

// StatusChangeOutput is the status change a task thread was opened on,
// as it was then.
type StatusChangeOutput struct {
	Activity types.NullIDV7 `json:"activity,omitzero" description:"The change's activity; absent once the activities retention removed it"`
	Kind     string         `json:"kind"              description:"status, complete, close, reopen, archive or unarchive"                                                     validate:"required,oneof=status complete close reopen archive unarchive"`
	Status   types.NullIDV7 `json:"status"            description:"The task's status right after the change; null: todo"`
	Name     *string        `json:"name"              description:"The name of that status when the change was made, kept when it is later renamed or deleted; null for todo"`
}

// TaskThreadsOutput is the comment threads of a task.
type TaskThreadsOutput struct {
	List []TaskThreadOutput `json:"list" description:"Threads, oldest first" validate:"required"`
}

// statusChangeOutput renders a thread's status change; nil without one.
func statusChangeOutput(c *docsModule.StatusChange) *StatusChangeOutput {
	if c == nil {
		return nil
	}
	return &StatusChangeOutput{Activity: c.Activity, Kind: string(c.Kind), Status: c.Status, Name: c.Name}
}
