package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/pkg/types"
)

// Catch-up limits of a member's socket.
const (
	// MaxReplayedChanges is how many changes a socket catches up on: past
	// it, the client reloads what it shows (FrameGap).
	MaxReplayedChanges = 2000
	// MaxHeldFrames is how many live frames wait for a socket's catch-up to
	// end, before it is closed as too slow.
	MaxHeldFrames = 2000
	// catchUpReadTimeout caps the read of the changes to replay.
	catchUpReadTimeout = 15 * time.Second
)

// ErrChangesGap tells the changes since a cursor can't all be given: it is
// older than the retention, not a cursor of this server, or too many came
// since.
var ErrChangesGap = errors.New("the changes since this cursor are not all available")

// ChangesReader reads the changes stored since a cursor (the id of a
// change, or of a FrameReady) for a user, in these workspaces, in order, as
// the frames they were sent as. It answers [ErrChangesGap] (wrapped) when
// some may be missing.
type ChangesReader func(ctx context.Context, user types.IDV7, workspaces []types.IDV7, after types.IDV7) ([]Frame, error)

// gapData is the data of a FrameGap frame.
type gapData struct {
	LastEventID types.IDV7 `json:"last_event_id"`
}

// readyData is the data of a FrameReady frame.
type readyData struct {
	// LastEventID is the cursor to catch up from next time.
	LastEventID types.IDV7 `json:"last_event_id"`
	// Replayed is how many changes the catch-up sent.
	Replayed int `json:"replayed"`
}

// SetChangesReader sets what reads the changes a member's socket catches up
// on (realtime/changes sets it); without one, every catch-up is a gap.
func (i *Instance) SetChangesReader(f ChangesReader) {
	i.changesReaderMtx.Lock()
	defer i.changesReaderMtx.Unlock()
	i.changesReader = f
}

// catchUp sends a socket the changes stored since `after`, or a FrameGap
// when some may be missing, then a FrameReady whose cursor is `next`, then
// the live frames held meanwhile, so an older change never follows a newer
// one. The socket is already registered: a change committed since is either
// read here or held.
func (i *Instance) catchUp(c *client, after, next types.IDV7) {
	i.changesReaderMtx.RLock()
	read := i.changesReader
	i.changesReaderMtx.RUnlock()

	var frames []Frame
	err := ErrChangesGap
	if read != nil {
		ctx, cancel := context.WithTimeout(i.runningCtx, catchUpReadTimeout)
		frames, err = read(ctx, c.user, c.workspaces, after)
		cancel()
	}
	switch {
	case errors.Is(err, ErrChangesGap):
		SocketsCatchupsTotal.Inc("gap")
		frames = nil
		if !i.queue(c, dataFrame(FrameGap, gapData{LastEventID: after})) {
			return
		}
	case err != nil:
		// Closed without a FrameReady, the client tries again from the same
		// cursor.
		i.logger.Warn("failed to catch a socket up", zap.String("user", c.user.String()), zap.Error(err))
		c.close(closeInternalError, reasonCatchUpFailed)
		return
	default:
		SocketsCatchupsTotal.Inc("replayed")
	}
	for _, f := range frames {
		if !i.queue(c, f) {
			return
		}
	}
	if i.queue(c, dataFrame(FrameReady, readyData{LastEventID: next, Replayed: len(frames)})) {
		c.release()
	}
}

// queue queues a frame, waiting for room: false when the socket closed.
func (i *Instance) queue(c *client, f Frame) bool {
	payload, err := json.Marshal(f)
	if err != nil {
		i.logger.Warn("failed to encode frame", zap.Error(err))
		return true
	}
	if !c.enqueueWait(payload) {
		return false
	}
	FramesSentTotal.Inc(f.Type)
	return true
}

func dataFrame(frameType string, data any) Frame {
	b, _ := json.Marshal(data)
	return Frame{Type: frameType, Data: b}
}
