package exports

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

const (
	// RateLimit is how often a member's data in a workspace can be
	// exported: one export in that time, failed ones left out.
	RateLimit = time.Hour
	// Lifetime is how long an archive stays to download once ready.
	Lifetime = 7 * 24 * time.Hour
	// MaxAttempts is how many times the job tries to build an archive
	// before giving up.
	MaxAttempts = 3
	// listMax is how many exports a requester's list shows at most.
	listMax = 100
)

var (
	// ErrNoSuchExport is returned for an export that does not exist, is
	// someone else's, or (to download) is not ready or expired.
	ErrNoSuchExport = errors.New("no such export")
	// ErrNotMember is returned when the user has no membership in the
	// workspace.
	ErrNotMember = errors.New("not a member of the workspace")
	// ErrRateLimited is returned when the member's data in the workspace
	// was exported less than [RateLimit] ago.
	ErrRateLimited = errors.New("an export was asked recently")
	// ErrUnavailable is returned when the storage of an archive cannot be
	// read: an operator-fixable condition.
	ErrUnavailable = errors.New("the archive's storage is unavailable")
)

// Status is where an export stands.
type Status string

const (
	// StatusPending is an export waiting for the job.
	StatusPending Status = "pending"
	// StatusReady is an export whose archive can be downloaded.
	StatusReady Status = "ready"
	// StatusFailed is an export the job gave up on.
	StatusFailed Status = "failed"
)

// Export is an archive of a member's data in a workspace.
type Export struct {
	// ID identifies the export.
	ID types.IDV7
	// Workspace is the workspace exported from; null once deleted.
	Workspace types.NullIDV7
	// WorkspaceName and WorkspaceSlug are the workspace's, when asked.
	WorkspaceName string
	WorkspaceSlug string
	// User is the member whose data it holds.
	User types.IDV7
	// RequestedBy is who asked for it, and alone can download it.
	RequestedBy types.IDV7
	// Status is where it stands.
	Status Status
	// Attempts is how many builds failed.
	Attempts int
	// RequestedAt is when it was asked for.
	RequestedAt time.Time
	// ReadyAt, ExpiresAt and SizeBytes are set once it is ready.
	ReadyAt   *time.Time
	ExpiresAt *time.Time
	SizeBytes *int64

	storage types.NullIDV7
	path    string
}

// FromDB builds an export from its row.
func FromDB(row *repository.WorkspacesExport) Export {
	return Export{
		ID:            row.ID,
		Workspace:     row.Workspace,
		WorkspaceName: row.WorkspaceName,
		WorkspaceSlug: row.WorkspaceSlug,
		User:          row.User,
		RequestedBy:   row.RequestedBy,
		Status:        Status(row.Status),
		Attempts:      int(row.Attempts),
		RequestedAt:   row.RequestedAt,
		ReadyAt:       db.ToTimePTR(row.ReadyAt),
		ExpiresAt:     db.ToTimePTR(row.ExpiresAt),
		SizeBytes:     db.ToInt8PTR(row.SizeBytes),
		storage:       row.Storage,
		path:          row.Path.String,
	}
}

// RequestParams names the member whose data to export, and who asks.
type RequestParams struct {
	// Workspace is the workspace to export from.
	Workspace types.IDV7
	// User is the member whose data is exported.
	User types.IDV7
	// RequestedBy is who asks: the member themself, or an instance admin
	// (whose request is written to the admin log). The archive is theirs.
	RequestedBy types.IDV7
}

// Request starts an export of a member's data in a workspace, built by the
// job within minutes. While the same requester's export of that data is
// pending, it returns that one instead, with created false.
//
// Returns [workspaces.ErrNoSuchWorkspace], [ErrNotMember] for a user
// without a membership (active or not), or [ErrRateLimited] when that data
// was exported less than [RateLimit] ago.
func (i *Instance) Request(ctx context.Context, params RequestParams) (Export, bool, error) {
	w, err := i.workspaces.Get(ctx, params.Workspace)
	if err != nil {
		return Export{}, false, err
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return Export{}, false, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(tx[0])

	check, err := q.SelectExportCheck(ctx, &repository.SelectExportCheckParams{
		Workspace: params.Workspace, UserID: params.User, Since: time.Now().Add(-RateLimit),
	})
	if err != nil {
		i.logger.Warn("failed to check an export", zap.Error(err))
		return Export{}, false, db.Error(err)
	}
	if !check.Known {
		return Export{}, false, ErrNotMember
	}
	pending, err := q.SelectPendingWorkspaceExport(ctx, &repository.SelectPendingWorkspaceExportParams{
		Workspace: params.Workspace, UserID: params.User, RequestedBy: params.RequestedBy,
	})
	switch {
	case err == nil:
		return FromDB(pending), false, nil
	case !db.IsErrNotFound(err):
		i.logger.Warn("failed to read a pending export", zap.Error(err))
		return Export{}, false, db.Error(err)
	}
	if check.Recent > 0 {
		return Export{}, false, ErrRateLimited
	}

	row, err := q.InsertWorkspaceExport(ctx, &repository.InsertWorkspaceExportParams{
		Workspace:     params.Workspace,
		WorkspaceName: w.Name(),
		WorkspaceSlug: w.Slug(),
		UserID:        params.User,
		RequestedBy:   params.RequestedBy,
	})
	if err != nil {
		i.logger.Warn("failed to record an export", zap.Error(err))
		return Export{}, false, db.Error(err)
	}
	if params.RequestedBy != params.User {
		if err = i.logRequest(ctx, tx[0], params); err != nil {
			return Export{}, false, err
		}
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Export{}, false, err
	}
	ExportsRequestedTotal.Inc()
	return FromDB(row), true, nil
}

// List returns a requester's exports not expired yet, latest first (100
// at most).
func (i *Instance) List(ctx context.Context, requester types.IDV7) ([]Export, error) {
	rows, err := i.db.Read().GetRepository().SelectWorkspaceExportsByRequester(ctx,
		&repository.SelectWorkspaceExportsByRequesterParams{RequestedBy: requester, MaxRows: listMax})
	if err != nil {
		i.logger.Warn("failed to list exports", zap.Error(err))
		return nil, db.Error(err)
	}
	out := make([]Export, 0, len(rows))
	for _, row := range rows {
		out = append(out, FromDB(row))
	}
	return out, nil
}

// Get returns one of a requester's exports. Returns [ErrNoSuchExport] for
// one that does not exist, is someone else's or expired.
func (i *Instance) Get(ctx context.Context, id, requester types.IDV7) (Export, error) {
	row, err := i.db.Read().GetRepository().SelectWorkspaceExport(ctx, id)
	if err != nil {
		if db.IsErrNotFound(err) {
			return Export{}, ErrNoSuchExport
		}
		i.logger.Warn("failed to get an export", zap.Error(err))
		return Export{}, db.Error(err)
	}
	e := FromDB(row)
	if e.RequestedBy != requester || e.expired(time.Now()) {
		return Export{}, ErrNoSuchExport
	}
	return e, nil
}

// Open opens the archive of one of a requester's exports to download it;
// the caller closes it. Returns [ErrNoSuchExport] for one that does not
// exist, is someone else's, is not ready or expired, and [ErrUnavailable]
// when its storage cannot be read.
func (i *Instance) Open(ctx context.Context, id, requester types.IDV7) (Export, io.ReadCloser, error) {
	e, err := i.Get(ctx, id, requester)
	if err != nil {
		return Export{}, nil, err
	}
	if e.Status != StatusReady || !e.storage.Valid {
		return Export{}, nil, ErrNoSuchExport
	}
	drv, err := i.storage.Driver(e.storage.IDV7)
	if err != nil {
		i.logger.Warn("export storage is unavailable", zap.String("export", e.ID.String()), zap.Error(err))
		return Export{}, nil, ErrUnavailable
	}
	r, err := drv.Get(ctx, e.path)
	if err != nil {
		i.logger.Warn("failed to open an archive", zap.String("export", e.ID.String()), zap.Error(err))
		return Export{}, nil, ErrUnavailable
	}
	return e, r, nil
}

// FileName is the name an archive downloads as:
// `busypeople-<workspace slug>-<date it was built>.zip`.
func (e Export) FileName() string {
	at := e.RequestedAt
	if e.ReadyAt != nil {
		at = *e.ReadyAt
	}
	return fmt.Sprintf("busypeople-%s-%s.zip", e.WorkspaceSlug, at.UTC().Format(time.DateOnly))
}

// expired tells a ready export's archive expired at now.
func (e Export) expired(now time.Time) bool {
	return e.Status == StatusReady && e.ExpiresAt != nil && !e.ExpiresAt.After(now)
}

// logRequest writes an instance admin's export request to the admin log:
// the member's id only.
func (i *Instance) logRequest(ctx context.Context, tx pgx.Tx, params RequestParams) error {
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       &params.RequestedBy,
		Action:      repository.AdminLogActionRead,
		SubjectType: repository.AdminLogSubjectTypeWorkspaceMembers,
		SubjectID:   params.Workspace.String(),
		Metadata:    map[string]string{"user": params.User.String(), "data": "exported"},
	}, tx); err != nil {
		return fmt.Errorf("failed to create admin log entry: %w", err)
	}
	return nil
}
