package changes

import (
	"context"
	"encoding/binary"
	"fmt"
	"slices"
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

const (
	// PageSize is how many changes [Instance.List] gives at once.
	PageSize = 500
	// overlap is how far before a cursor the changes are read again: ids
	// are given before the commit, so a slow transaction may have stored,
	// since, a change with an id before the cursor. It also covers the
	// clocks of server instances being apart.
	overlap = time.Minute
)

// Page is a page of the changes since a cursor.
type Page struct {
	// Changes are the changes, in order, as their live frames.
	Changes []realtime.Frame
	// Next is where the next page starts; nil on the last one.
	Next *types.IDV7
	// LastEventID is the cursor to catch up from next time; nil before the
	// last page.
	LastEventID *types.IDV7
}

// Replay reads all the changes since a cursor for a user in these
// workspaces, up to [realtime.MaxReplayedChanges]: past it, or when the
// cursor is older than the retention, it answers [realtime.ErrChangesGap].
// Those of the minute before the cursor are given again. It is the
// sockets' [realtime.ChangesReader].
func (i *Instance) Replay(
	ctx context.Context,
	user types.IDV7,
	workspaces []types.IDV7,
	after types.IDV7,
) ([]realtime.Frame, error) {
	if err := i.checkCursor(ctx, after); err != nil {
		return nil, err
	}
	frames, err := i.read(ctx, user, workspaces, overlapped(after), realtime.MaxReplayedChanges+1)
	if err != nil {
		return nil, err
	}
	if len(frames) > realtime.MaxReplayedChanges {
		return nil, fmt.Errorf("%w: too many changes", realtime.ErrChangesGap)
	}
	return frames, nil
}

// List reads a page of the changes since a cursor for a user in these
// workspaces: the first one, from a minute before the cursor, or the one
// starting at `page` ([Page.Next] of the previous one). It answers
// [realtime.ErrChangesGap] when the cursor is older than the retention.
func (i *Instance) List(
	ctx context.Context,
	user types.IDV7,
	workspaces []types.IDV7,
	after types.IDV7,
	page *types.IDV7,
) (Page, error) {
	if err := i.checkCursor(ctx, after); err != nil {
		return Page{}, err
	}
	// Taken before the read: what is stored after it comes next time.
	cursor := types.NewIDV7Random()
	from := overlapped(after)
	if page != nil {
		from = *page
	}
	frames, err := i.read(ctx, user, workspaces, from, PageSize+1)
	if err != nil {
		return Page{}, err
	}
	if len(frames) > PageSize {
		frames = frames[:PageSize]
		return Page{Changes: frames, Next: frames[PageSize-1].ID}, nil
	}
	return Page{Changes: frames, LastEventID: &cursor}, nil
}

// checkCursor answers [realtime.ErrChangesGap] for a cursor whose changes
// may be deleted already, or one from the future: not given by this server.
func (i *Instance) checkCursor(ctx context.Context, cursor types.IDV7) error {
	days, err := i.settings.GetUint16(ctx, settingsCategory, settingsRetentionDays)
	if err != nil {
		return fmt.Errorf("failed to read the live changes retention: %w", err)
	}
	now, at := time.Now(), idTime(cursor)
	if at.Add(-overlap).Before(now.Add(-time.Duration(days)*24*time.Hour)) || at.After(now.Add(overlap)) {
		return fmt.Errorf("%w: cursor of %s", realtime.ErrChangesGap, at.UTC().Format(time.RFC3339))
	}
	return nil
}

// read reads from the primary: a replica may lack the last changes, which
// would be lost for a client whose cursor moves past them.
func (i *Instance) read(
	ctx context.Context,
	user types.IDV7,
	workspaces []types.IDV7,
	after types.IDV7,
	limit int32,
) ([]realtime.Frame, error) {
	if workspaces == nil {
		workspaces = []types.IDV7{} // nil is a NULL array
	}
	rows, err := i.db.Write().GetRepository().SelectRealtimeChangesAfter(ctx,
		&repository.SelectRealtimeChangesAfterParams{
			Audiences: append(slices.Clone(workspaces), user), Workspaces: workspaces, After: after, Max: limit,
		})
	if err != nil {
		return nil, fmt.Errorf("failed to read the live changes: %w", err)
	}
	frames := make([]realtime.Frame, 0, len(rows))
	for _, r := range rows {
		f := realtime.Frame{ID: &r.ID, Type: r.Frame, Data: r.Data}
		if r.Workspace.Valid {
			f.Workspace = &r.Workspace.IDV7
		}
		frames = append(frames, f)
	}
	return frames, nil
}

// idTime is when a UUIDv7 was made, from its first 48 bits.
func idTime(id types.IDV7) time.Time {
	ms := binary.BigEndian.Uint64(id.ID[:8]) >> 16
	return time.UnixMilli(int64(ms))
}

// overlapped is the lowest id of [overlap] before a cursor.
func overlapped(cursor types.IDV7) types.IDV7 {
	var out types.IDV7
	ms := max(idTime(cursor).Add(-overlap).UnixMilli(), 0)
	binary.BigEndian.PutUint64(out.ID[:8], uint64(ms)<<16)
	return out
}
