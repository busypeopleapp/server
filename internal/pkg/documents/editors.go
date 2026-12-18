package documents

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

// Client frames of co-editing: a client opening a document joins its
// editors (`document.join`), sends its cursor and selection
// (`document.awareness`, which also keeps it among the editors) and leaves
// (`document.leave`). The editors get `document.editors` when someone joins
// or leaves, and the others' `document.awareness`.
const (
	FrameJoin      = "document.join"
	FrameAwareness = "document.awareness"
	FrameLeave     = "document.leave"
	FrameEditors   = "document.editors"
)

// viewCacheTTL is how long a member's view access to a document is trusted
// for awareness frames.
const viewCacheTTL = 30 * time.Second

// editorFrame is the data of a co-editing client frame.
type editorFrame struct {
	Document types.IDV7      `json:"document"`
	ClientID string          `json:"client_id"`
	State    json.RawMessage `json:"state,omitempty"`
}

// awarenessFrame is the data of a `document.awareness` frame to editors.
type awarenessFrame struct {
	Document types.IDV7      `json:"document"`
	User     types.IDV7      `json:"user"`
	ClientID string          `json:"client_id"`
	State    json.RawMessage `json:"state,omitempty"`
}

// editorsFrame is the data of a `document.editors` frame.
type editorsFrame struct {
	Document types.IDV7   `json:"document"`
	Editors  []types.IDV7 `json:"editors"`
}

// viewCache remembers who views which document, for a while.
type viewCache struct {
	mu      sync.Mutex
	entries map[[2]types.IDV7]time.Time
}

// Editors returns the members who have a document open.
func (i *Instance) Editors(ctx context.Context, id types.IDV7) ([]types.IDV7, error) {
	return i.realtime.RoomMembers(ctx, editorsRoom(id))
}

// registerEditorFrames handles the co-editing client frames.
func (i *Instance) registerEditorFrames() {
	i.realtime.HandleClientFrames(FrameJoin, i.handleEditorFrame)
	i.realtime.HandleClientFrames(FrameAwareness, i.handleEditorFrame)
	i.realtime.HandleClientFrames(FrameLeave, i.handleEditorFrame)
}

// unregisterEditorFrames stops handling the co-editing client frames.
func (i *Instance) unregisterEditorFrames() {
	i.realtime.RemoveClientFrames(FrameJoin)
	i.realtime.RemoveClientFrames(FrameAwareness)
	i.realtime.RemoveClientFrames(FrameLeave)
}

// handleEditorFrame handles a co-editing client frame of a member who views
// the document; others are ignored.
func (i *Instance) handleEditorFrame(ctx context.Context, user, workspace types.IDV7, frame realtime.Frame) {
	var data editorFrame
	if err := json.Unmarshal(frame.Data, &data); err != nil || data.ClientID == "" {
		return
	}
	if !i.views(ctx, workspace, user, data.Document) {
		return
	}
	room := editorsRoom(data.Document)
	switch frame.Type {
	case FrameLeave:
		if err := i.realtime.LeaveRoom(ctx, room, user); err != nil {
			i.logger.Warn("failed to leave a document's editors", zap.Error(err))
			return
		}
	default:
		if err := i.realtime.JoinRoom(ctx, room, user); err != nil {
			i.logger.Warn("failed to join a document's editors", zap.Error(err))
			return
		}
	}
	switch frame.Type {
	case FrameAwareness:
		i.tellEditors(ctx, workspace, data.Document, FrameAwareness, awarenessFrame{
			Document: data.Document, User: user, ClientID: data.ClientID, State: data.State,
		})
	default:
		editors, err := i.Editors(ctx, data.Document)
		if err != nil {
			i.logger.Warn("failed to read a document's editors", zap.Error(err))
			return
		}
		i.tellEditors(
			ctx,
			workspace,
			data.Document,
			FrameEditors,
			editorsFrame{Document: data.Document, Editors: editors},
		)
	}
}

// views tells whether a member views a document of a workspace, trusted
// for [viewCacheTTL].
func (i *Instance) views(ctx context.Context, workspace, user, id types.IDV7) bool {
	key := [2]types.IDV7{user, id}
	i.viewers.mu.Lock()
	until, ok := i.viewers.entries[key]
	i.viewers.mu.Unlock()
	if ok && time.Now().Before(until) {
		return true
	}
	d, err := i.Get(ctx, id)
	if err != nil || d.Workspace != workspace || d.TrashedAt != nil {
		return false
	}
	admin, err := i.isWorkspaceAdmin(ctx, workspace, user)
	if err != nil {
		return false
	}
	levels, err := i.DocumentLevels(ctx, workspace, Viewer{User: user, Admin: admin}, []Document{d})
	if err != nil || levels[id] < LevelView {
		return false
	}
	i.viewers.mu.Lock()
	if i.viewers.entries == nil {
		i.viewers.entries = map[[2]types.IDV7]time.Time{}
	}
	for k, t := range i.viewers.entries {
		if time.Now().After(t) {
			delete(i.viewers.entries, k)
		}
	}
	i.viewers.entries[key] = time.Now().Add(viewCacheTTL)
	i.viewers.mu.Unlock()
	return true
}
