package saas

import (
	"context"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ActiveUserWindow is how recently an account must have used a session to
// count as an active user.
const ActiveUserWindow = 30 * 24 * time.Hour

// Usage is what the managed workspaces use, and the instance's totals,
// in the calendar month (UTC) starting at Month.
type Usage struct {
	Month      time.Time
	Workspaces []WorkspaceUsage
	Instance   InstanceUsage
}

// WorkspaceUsage is what a managed workspace in use uses, counted as the
// quotas of its plan count it.
type WorkspaceUsage struct {
	ExternalID string
	Workspace  types.IDV7
	State      repository.WorkspaceState
	// Plan is the external id of its plan, nil without one.
	Plan         *string
	Seats        int64
	StorageBytes int64
	Messages     int64
	Projects     int64
	Documents    int64
	// CallTime is the time of its calls this month, those going on
	// included.
	CallTime time.Duration
}

// InstanceUsage are the totals of the instance, managed workspaces or
// not.
type InstanceUsage struct {
	// StorageBytes are the bytes its storages hold.
	StorageBytes int64
	Users        int64
	// ActiveUsers are the accounts that used a session in the last
	// [ActiveUserWindow].
	ActiveUsers int64
	// CallTime is the time of all calls this month.
	CallTime time.Duration
	// Workspaces counts the workspaces in use by state; Deleted those
	// waiting for the purge.
	Workspaces map[repository.WorkspaceState]int64
	Deleted    int64
}

// Usage reads what the managed workspaces use this month, and the
// instance's totals.
func (i *Instance) Usage(ctx context.Context) (Usage, error) {
	now := time.Now().UTC()
	since := monthStart(now)
	q := i.db.Read().GetRepository()

	rows, err := q.SelectSaaSWorkspacesUsage(ctx, &repository.SelectSaaSWorkspacesUsageParams{
		Now: now, Since: since,
	})
	if err != nil {
		i.logger.Warn("failed to read the usage of the managed workspaces", zap.Error(err))
		return Usage{}, db.Error(err)
	}
	totals, err := q.SelectSaaSInstanceUsage(ctx, &repository.SelectSaaSInstanceUsageParams{
		ActiveSince: now.Add(-ActiveUserWindow), Now: now, Since: since,
	})
	if err != nil {
		i.logger.Warn("failed to read the usage of the instance", zap.Error(err))
		return Usage{}, db.Error(err)
	}

	usage := Usage{
		Month:      since,
		Workspaces: make([]WorkspaceUsage, 0, len(rows)),
		Instance: InstanceUsage{
			StorageBytes: totals.StorageBytes,
			Users:        totals.Users,
			ActiveUsers:  totals.ActiveUsers,
			CallTime:     time.Duration(totals.CallSeconds) * time.Second,
			Workspaces: map[repository.WorkspaceState]int64{
				repository.WorkspaceStateActive:   totals.WorkspacesActive,
				repository.WorkspaceStateReadOnly: totals.WorkspacesReadOnly,
				repository.WorkspaceStateLocked:   totals.WorkspacesLocked,
			},
			Deleted: totals.WorkspacesDeleted,
		},
	}
	for _, r := range rows {
		usage.Workspaces = append(usage.Workspaces, WorkspaceUsage{
			ExternalID:   r.ExternalID,
			Workspace:    r.ID,
			State:        r.State,
			Plan:         db.ToStringPTR(r.PlanExternalID),
			Seats:        r.Seats,
			StorageBytes: r.StorageBytes,
			Messages:     r.Messages,
			Projects:     r.Projects,
			Documents:    r.Documents,
			CallTime:     time.Duration(r.CallSeconds) * time.Second,
		})
	}
	return usage, nil
}

// monthStart is the start of the calendar month of a time in UTC.
func monthStart(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
}
