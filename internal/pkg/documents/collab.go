package documents

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

// Co-editing follows the ProseMirror collab "central authority" model: the
// server orders the steps clients send and keeps them (PushSteps, Steps);
// clients rebase on what they missed. Clients send the full document now
// and then as a version (a snapshot), with the step version it holds.

const (
	// MaxStepsPerPush is how many steps a push holds at most.
	MaxStepsPerPush = 200
	// MaxStepSize is the largest step, in bytes of JSON.
	MaxStepSize = 32 << 10
	// MaxStepsRead is how many steps [Instance.Steps] returns at most.
	MaxStepsRead = 1000
	// keptSteps is how many steps before a snapshot are kept, for clients
	// slightly behind.
	keptSteps = 200
)

// FrameSteps is the frame telling a document's editors steps were added;
// they read them through REST.
const FrameSteps = "document.steps"

var (
	// ErrStaleSteps is returned when steps are not based on the latest step
	// version: the client reads the missing ones, rebases and sends again.
	ErrStaleSteps = errors.New("steps are not based on the latest version")
	// ErrCollabReset is returned when the document changed outside
	// co-editing (a plain save), or the steps a client asks for are gone:
	// it reloads the document.
	ErrCollabReset = errors.New("the document changed outside co-editing")
	// ErrInvalidSteps is returned for an empty push, too many or too large
	// steps.
	ErrInvalidSteps = errors.New("invalid steps")
	// ErrCommentSteps is returned when a member who only comments sends
	// steps other than adding a comment mark of a thread of the document,
	// or removing one of a thread they opened.
	ErrCommentSteps = errors.New("commenters only add or remove comment marks")
)

// stepsFrame is the data of a `document.steps` frame.
type stepsFrame struct {
	Document types.IDV7 `json:"document"`
	Version  int32      `json:"version"`
	ClientID string     `json:"client_id"`
}

// Collab is the co-editing state of a document.
type Collab struct {
	// Version is the step version reached.
	Version int32
	// BaseVersion is the oldest step kept: steps up to it are gone.
	BaseVersion int32
	// DocumentVersion is the document version to start from, holding the
	// content at SnapshotSteps: the latest snapshot, or the latest version.
	DocumentVersion int32
	SnapshotSteps   int32
}

// Step is a step of a document, as ordered by the server.
type Step struct {
	Version  int32
	Step     json.RawMessage
	ClientID string
	Author   types.NullIDV7
}

// PushStepsParams carries a push of steps.
type PushStepsParams struct {
	Workspace types.IDV7
	Document  types.IDV7
	// DocumentVersion is the document version the client started from.
	DocumentVersion int32
	// Version is the step version the steps follow.
	Version  int32
	ClientID string
	Steps    []json.RawMessage
	Actor    *types.IDV7
	// CommentOnly limits the steps to comment marks, for a member who
	// comments but does not edit: adding a mark of a thread of the
	// document, or removing a mark of a thread they opened.
	CommentOnly bool
}

// Collab returns the co-editing state of a document: none yet starts from
// its latest version.
func (i *Instance) Collab(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (Collab, error) {
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	row, err := q.SelectCollab(ctx, id)
	if err != nil && !db.IsErrNotFound(err) {
		i.logger.Warn("failed to read co-editing state", zap.Error(err))
		return Collab{}, db.Error(err)
	}
	latest, errMax := q.SelectMaxDocumentVersion(ctx, id)
	if errMax != nil {
		i.logger.Warn("failed to read the latest document version", zap.Error(errMax))
		return Collab{}, db.Error(errMax)
	}
	if err != nil || !row.SnapshotVersion.Valid {
		state := Collab{DocumentVersion: latest}
		if err == nil {
			state.Version, state.BaseVersion, state.SnapshotSteps = row.Version, row.BaseVersion, row.Version
		}
		return state, nil
	}
	return Collab{
		Version: row.Version, BaseVersion: row.BaseVersion,
		DocumentVersion: row.SnapshotVersion.Int32, SnapshotSteps: row.SnapshotSteps,
	}, nil
}

// PushSteps appends steps to a document that is not trashed nor in an
// archived project, when they follow its latest step version
// ([ErrStaleSteps] otherwise) from the document version co-editing started
// from ([ErrCollabReset] otherwise, after a plain save). Returns the new
// step version, and tells the document's editors.
func (i *Instance) PushSteps(ctx context.Context, params PushStepsParams) (int32, error) {
	steps, errCheck := i.checkPushedSteps(ctx, params)
	if errCheck != nil {
		return 0, errCheck
	}
	var version int32
	reset := false
	err := i.write(ctx, nil, func(q repository.TXQuerier, _ pgx.Tx) error {
		row, err := i.lockCollab(ctx, q, params.Document)
		if err != nil {
			return err
		}
		latest, err := q.SelectMaxDocumentVersion(ctx, params.Document)
		if err != nil {
			i.logger.Warn("failed to read the latest document version", zap.Error(err))
			return db.Error(err)
		}
		if reset, err = i.checkCollabBase(ctx, q, row, params.DocumentVersion, latest); err != nil || reset {
			return err
		}
		if params.Version != row.Version {
			return ErrStaleSteps
		}
		if err = q.InsertSteps(ctx, &repository.InsertStepsParams{
			Document: params.Document, First: row.Version + 1, ClientID: params.ClientID,
			Author: types.NewNullIDV7FromIDV7(params.Actor), Steps: steps,
		}); err != nil {
			i.logger.Warn("failed to store steps", zap.Error(err))
			return db.Error(err)
		}
		version = row.Version + int32(len(steps))
		return i.updateCollab(ctx, q, row, func(r *repository.DocumentsCollab) { r.Version = version })
	})
	if err != nil {
		return 0, err
	}
	if reset {
		// Committed: the steps are reset for everyone.
		return 0, ErrCollabReset
	}
	i.tellEditors(ctx, params.Workspace, params.Document, FrameSteps, stepsFrame{
		Document: params.Document, Version: version, ClientID: params.ClientID,
	})
	return version, nil
}

// checkPushedSteps checks a push: 1 to [MaxStepsPerPush] steps of valid
// JSON, [MaxStepSize] bytes each, and only comment marks for a commenter.
func (i *Instance) checkPushedSteps(ctx context.Context, params PushStepsParams) ([][]byte, error) {
	if len(params.Steps) == 0 || len(params.Steps) > MaxStepsPerPush || params.ClientID == "" {
		return nil, ErrInvalidSteps
	}
	steps := make([][]byte, len(params.Steps))
	for idx, s := range params.Steps {
		if len(s) > MaxStepSize || !json.Valid(s) {
			return nil, ErrInvalidSteps
		}
		steps[idx] = s
	}
	if params.CommentOnly {
		if err := i.checkCommentSteps(ctx, params); err != nil {
			return nil, err
		}
	}
	return steps, nil
}

// commentStep is what a commenter's step may be: adding or removing a
// comment mark (prosemirror-transform's AddMarkStep, RemoveMarkStep).
type commentStep struct {
	StepType string `json:"stepType"`
	Mark     struct {
		Type  string `json:"type"`
		Attrs struct {
			Thread string `json:"thread"`
		} `json:"attrs"`
	} `json:"mark"`
}

// checkCommentSteps checks a commenter's steps only add comment marks of
// threads of the document, or remove those of threads they opened.
func (i *Instance) checkCommentSteps(ctx context.Context, params PushStepsParams) error {
	threads, err := i.db.Read().GetRepository().SelectThreads(ctx, params.Document)
	if err != nil {
		i.logger.Warn("failed to list threads", zap.Error(err))
		return db.Error(err)
	}
	opener := make(map[string]types.NullIDV7, len(threads))
	for _, t := range threads {
		opener[t.ID.String()] = t.CreatedBy
	}
	for _, raw := range params.Steps {
		var s commentStep
		if json.Unmarshal(raw, &s) != nil || s.Mark.Type != markComment {
			return ErrCommentSteps
		}
		by, known := opener[s.Mark.Attrs.Thread]
		switch {
		case !known:
			return ErrCommentSteps
		case s.StepType == "addMark":
		case s.StepType == "removeMark" && params.Actor != nil && by.Valid && by.IDV7 == *params.Actor:
		default:
			return ErrCommentSteps
		}
	}
	return nil
}

// Steps returns the steps of a document after a step version, at most
// [MaxStepsRead]; [ErrCollabReset] when some are gone (the client reloads).
func (i *Instance) Steps(ctx context.Context, id types.IDV7, since int32) ([]Step, error) {
	state, err := i.Collab(ctx, id)
	if err != nil {
		return nil, err
	}
	if since < state.BaseVersion || since > state.Version {
		return nil, ErrCollabReset
	}
	rows, err := i.db.Read().GetRepository().SelectSteps(ctx, &repository.SelectStepsParams{
		Document: id, Since: since, Limit: MaxStepsRead,
	})
	if err != nil {
		i.logger.Warn("failed to read steps", zap.Error(err))
		return nil, db.Error(err)
	}
	out := make([]Step, len(rows))
	for idx, r := range rows {
		out[idx] = Step{Version: r.Version, Step: r.Step, ClientID: r.ClientID, Author: r.Author}
	}
	return out, nil
}

// snapshotCollab records a version as the snapshot of the co-editing
// state at a step version: it is based on the previous snapshot
// ([ErrCollabReset] otherwise) and holds steps up to at most the latest.
// Steps well before it are dropped.
func (i *Instance) snapshotCollab(
	ctx context.Context,
	q repository.TXQuerier,
	doc types.IDV7,
	previous, number, steps int32,
) error {
	row, err := i.lockCollab(ctx, q, doc)
	if err != nil {
		return err
	}
	// The new version is stored already: the latest before it is previous.
	reset, err := i.checkCollabBase(ctx, q, row, previous, previous)
	if err != nil {
		return err
	}
	if reset {
		return ErrCollabReset
	}
	if steps > row.Version || steps < row.SnapshotSteps {
		return ErrStaleSteps
	}
	base := max(row.BaseVersion, steps-keptSteps)
	if base > row.BaseVersion {
		if err = q.DeleteStepsUpTo(ctx, &repository.DeleteStepsUpToParams{Document: doc, UpTo: base}); err != nil {
			i.logger.Warn("failed to drop old steps", zap.Error(err))
			return db.Error(err)
		}
	}
	return i.updateCollab(ctx, q, row, func(r *repository.DocumentsCollab) {
		r.BaseVersion, r.SnapshotVersion, r.SnapshotSteps = base, db.FromInt4(number), steps
	})
}

// resetCollab starts co-editing again from a version saved outside it (a
// plain save): the steps before it are dropped, and every editor, whose
// step version is now behind the oldest kept, reloads the document.
func (i *Instance) resetCollab(ctx context.Context, q repository.TXQuerier, doc types.IDV7, number int32) error {
	version, err := q.ResetCollab(ctx, &repository.ResetCollabParams{Document: doc, SnapshotVersion: number})
	if db.IsErrNotFound(err) {
		// A first version, never co-edited.
		return nil
	}
	if err != nil {
		i.logger.Warn("failed to reset co-editing state", zap.Error(err))
		return db.Error(err)
	}
	if err = q.DeleteStepsUpTo(ctx, &repository.DeleteStepsUpToParams{Document: doc, UpTo: version}); err != nil {
		i.logger.Warn("failed to drop reset steps", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// checkCollabBase checks co-editing starts from a document version: the
// latest snapshot, or the latest version (latest) before any ([ErrCollabReset]
// otherwise). Plain saves reset the state themselves (resetCollab); one
// still behind the latest version is reset here, and it tells so: the
// caller commits it, and clients reload.
func (i *Instance) checkCollabBase(
	ctx context.Context,
	q repository.TXQuerier,
	row *repository.DocumentsCollab,
	documentVersion, latest int32,
) (bool, error) {
	var err error
	switch {
	case !row.SnapshotVersion.Valid && documentVersion == latest:
		// The first steps start from the latest version.
		return false, i.updateCollab(ctx, q, row, func(r *repository.DocumentsCollab) {
			r.SnapshotVersion, r.SnapshotSteps = db.FromInt4(latest), r.Version
		})
	case !row.SnapshotVersion.Valid, row.SnapshotVersion.Int32 == latest:
		if documentVersion != latest {
			return false, ErrCollabReset
		}
		return false, nil
	}
	// A plain save since the snapshot: its steps are dropped.
	if err = i.updateCollab(ctx, q, row, func(r *repository.DocumentsCollab) {
		r.Version++
		r.BaseVersion, r.SnapshotVersion, r.SnapshotSteps = r.Version, db.FromInt4(latest), r.Version
	}); err != nil {
		return false, err
	}
	if err = q.DeleteStepsUpTo(ctx, &repository.DeleteStepsUpToParams{
		Document: row.Document, UpTo: row.Version,
	}); err != nil {
		i.logger.Warn("failed to drop reset steps", zap.Error(err))
		return false, db.Error(err)
	}
	return true, nil
}

// lockCollab locks the co-editing state of a document, creating it.
func (i *Instance) lockCollab(
	ctx context.Context,
	q repository.TXQuerier,
	doc types.IDV7,
) (*repository.DocumentsCollab, error) {
	row, err := q.LockCollab(ctx, doc)
	if err != nil {
		i.logger.Warn("failed to lock co-editing state", zap.Error(err))
		return nil, db.Error(err)
	}
	return row, nil
}

// updateCollab changes and stores the co-editing state of a document.
func (i *Instance) updateCollab(
	ctx context.Context,
	q repository.TXQuerier,
	row *repository.DocumentsCollab,
	change func(r *repository.DocumentsCollab),
) error {
	change(row)
	if err := q.UpdateCollab(ctx, &repository.UpdateCollabParams{
		Document: row.Document, Version: row.Version, BaseVersion: row.BaseVersion,
		SnapshotVersion: row.SnapshotVersion, SnapshotSteps: row.SnapshotSteps,
	}); err != nil {
		i.logger.Warn("failed to store co-editing state", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// tellEditors relays a frame to the members who have a document open; a
// failure is only logged: clients catch up through REST.
func (i *Instance) tellEditors(ctx context.Context, workspace, doc types.IDV7, frameType string, data any) {
	editors, err := i.realtime.RoomMembers(ctx, editorsRoom(doc))
	if err != nil || len(editors) == 0 {
		if err != nil {
			i.logger.Warn("failed to read a document's editors", zap.Error(err))
		}
		return
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return
	}
	if err = i.realtime.Relay(ctx, workspace, editors, realtime.Frame{
		Type: frameType, Workspace: &workspace, Data: payload,
	}); err != nil {
		i.logger.Warn("failed to relay to a document's editors", zap.Error(err))
	}
}

// editorsRoom names the realtime room of a document's editors.
func editorsRoom(doc types.IDV7) string { return "document:" + doc.String() }
