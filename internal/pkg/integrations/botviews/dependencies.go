package botviews

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/pkg/types"
)

// Calendars is the subset of the calendars handler used by botviews: an
// event as an actor sees it, read in a transaction.
type Calendars interface {
	EventInTx(ctx context.Context, tx pgx.Tx, workspace, id types.IDV7, actor calendars.Actor) (calendars.Event, error)
}

// Documents is the subset of the documents handler used by botviews: a
// document a viewer may access, read in a transaction, and the folders of
// the integrations.
type Documents interface {
	SyncIntegrationFolder(ctx context.Context, f documents.IntegrationFolder, tx ...pgx.Tx) error
	AccessDocumentInTx(
		ctx context.Context,
		tx pgx.Tx,
		workspace types.IDV7,
		viewer documents.Viewer,
		id types.IDV7,
		minLevel documents.Level,
	) (documents.Document, documents.Level, error)
}
