package exports

import (
	"time"

	module "busypeople.tech/server/internal/pkg/exports"
	"busypeople.tech/server/pkg/types"
)

// ExportOutput is an export of a member's data.
type ExportOutput struct {
	ID            types.IDV7     `json:"id"                   description:"Identifier of the export"`
	Workspace     types.NullIDV7 `json:"workspace"            description:"Workspace exported from; null once deleted"`
	WorkspaceName string         `json:"workspace_name"       description:"The workspace's name when asked"`
	User          types.IDV7     `json:"user"                 description:"The member whose data it holds"`
	Status        string         `json:"status"               description:"pending (being built), ready (to download) or failed (ask again)"`
	RequestedAt   time.Time      `json:"requested_at"         description:"When it was asked for"`
	ReadyAt       *time.Time     `json:"ready_at,omitempty"   description:"When the archive was built"`
	ExpiresAt     *time.Time     `json:"expires_at,omitempty" description:"When the archive is deleted"`
	SizeBytes     *int64         `json:"size_bytes,omitempty" description:"Size of the archive"`
}

// ListOutput is the caller's exports.
type ListOutput struct {
	List []ExportOutput `json:"list" description:"The caller's exports not expired yet, latest first"`
}

// getExportOutput builds an export's output.
func getExportOutput(e module.Export) ExportOutput {
	return ExportOutput{
		ID: e.ID, Workspace: e.Workspace, WorkspaceName: e.WorkspaceName, User: e.User,
		Status: string(e.Status), RequestedAt: e.RequestedAt, ReadyAt: e.ReadyAt, ExpiresAt: e.ExpiresAt,
		SizeBytes: e.SizeBytes,
	}
}
