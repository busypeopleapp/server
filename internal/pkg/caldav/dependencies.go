package caldav

import (
	"context"

	"busypeople.tech/server/internal/pkg/calendars"
)

// Calendars signs CalDAV clients in and reads their collections.
type Calendars interface {
	DavSignIn(ctx context.Context, username, password string) (calendars.DavAccount, error)
	DavCollections(ctx context.Context, acc calendars.DavAccount) ([]calendars.DavCollection, error)
	DavSnapshot(ctx context.Context, acc calendars.DavAccount, name string) (calendars.DavSnapshot, error)
	DavChanges(
		ctx context.Context,
		acc calendars.DavAccount,
		s calendars.DavSnapshot,
		since string,
	) ([]calendars.DavObject, []string, error)
}
