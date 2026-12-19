package documents_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

var collabColumns = []string{"document", "version", "base_version", "snapshot_version", "snapshot_steps", "updated_at"}

// collabRow is a co-editing state row.
func collabRow(doc types.IDV7, version, base int32, snapshot pgtype.Int4, steps int32) *pgxmock.Rows {
	return collabRowAt(doc, version, base, snapshot, steps, time.Now())
}

// collabRowAt is a co-editing state row last changed at updated.
func collabRowAt(
	doc types.IDV7,
	version, base int32,
	snapshot pgtype.Int4,
	steps int32,
	updated time.Time,
) *pgxmock.Rows {
	return pgxmock.NewRows(collabColumns).AddRow(doc, version, base, snapshot, steps, updated)
}

// expectLatest stages a document's latest version.
func expectLatest(m mocks, doc types.IDV7, latest int32) {
	m.write.ExpectQuery("-- name: SelectMaxDocumentVersion").WithArgs(doc).
		WillReturnRows(m.write.NewRows([]string{"max_version"}).AddRow(latest))
}

func Test_Instance_PushSteps(t *testing.T) {
	ws, doc, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	steps := []json.RawMessage{json.RawMessage(`{"stepType":"replace"}`), json.RawMessage(`{"stepType":"addMark"}`)}

	t.Run("steps following the latest are stored, numbered, and told to the editors", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: LockCollab").WithArgs(doc).WillReturnRows(collabRow(doc, 4, 0, db.FromInt4(3), 0))
		expectLatest(m, doc, 3)
		m.write.ExpectExec("-- name: InsertSteps").
			WithArgs(doc, int32(5), "tab-1", types.NewNullIDV7FromIDV7(&actor), pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("INSERT", 2))
		m.write.ExpectExec("-- name: UpdateCollab").WithArgs(doc, int32(6), int32(0), db.FromInt4(3), int32(0)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectCommit()
		editor := types.NewIDV7Random()
		m.realtime.On("RoomMembers", mock.Anything, "document:"+doc.String()).Return([]types.IDV7{editor}, nil).Once()
		m.realtime.On("Relay", mock.Anything, ws, []types.IDV7{editor}, mock.MatchedBy(func(f realtime.Frame) bool {
			return f.Type == documents.FrameSteps
		})).Return(nil).Once()

		version, err := i.PushSteps(t.Context(), documents.PushStepsParams{
			Workspace:       ws,
			Document:        doc,
			DocumentVersion: 3,
			Version:         4,
			ClientID:        "tab-1",
			Steps:           steps,
			Actor:           &actor,
		})
		require.NoError(t, err)
		assert.Equal(t, int32(6), version)
	})

	t.Run("steps on an older version are stale", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: LockCollab").WithArgs(doc).WillReturnRows(collabRow(doc, 6, 0, db.FromInt4(3), 0))
		expectLatest(m, doc, 3)
		m.write.ExpectRollback()

		_, err := i.PushSteps(t.Context(), documents.PushStepsParams{
			Workspace: ws, Document: doc, DocumentVersion: 3, Version: 4, ClientID: "tab-1", Steps: steps,
		})
		require.ErrorIs(t, err, documents.ErrStaleSteps)
	})

	t.Run("a plain save since the snapshot resets co-editing, committed", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: LockCollab").WithArgs(doc).WillReturnRows(collabRow(doc, 6, 0, db.FromInt4(3), 2))
		expectLatest(m, doc, 4)
		m.write.ExpectExec("-- name: UpdateCollab").WithArgs(doc, int32(7), int32(7), db.FromInt4(4), int32(7)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectExec("-- name: DeleteStepsUpTo").WithArgs(doc, int32(7)).
			WillReturnResult(pgxmock.NewResult("DELETE", 6))
		m.write.ExpectCommit()

		_, err := i.PushSteps(t.Context(), documents.PushStepsParams{
			Workspace: ws, Document: doc, DocumentVersion: 3, Version: 6, ClientID: "tab-1", Steps: steps,
		})
		require.ErrorIs(t, err, documents.ErrCollabReset)
	})

	t.Run("steps made before a plain save that reset co-editing are refused, the editor reloads", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: LockCollab").WithArgs(doc).WillReturnRows(collabRow(doc, 7, 7, db.FromInt4(4), 7))
		expectLatest(m, doc, 4)
		m.write.ExpectRollback()

		_, err := i.PushSteps(t.Context(), documents.PushStepsParams{
			Workspace: ws, Document: doc, DocumentVersion: 3, Version: 6, ClientID: "tab-1", Steps: steps,
		})
		require.ErrorIs(t, err, documents.ErrCollabReset)
	})

	t.Run("too large a step is refused", func(t *testing.T) {
		i, _ := getInstance(t)
		big := json.RawMessage(`"` + string(make([]byte, documents.MaxStepSize)) + `"`)
		_, err := i.PushSteps(t.Context(), documents.PushStepsParams{
			Workspace: ws, Document: doc, ClientID: "tab-1", Steps: []json.RawMessage{big},
		})
		require.ErrorIs(t, err, documents.ErrInvalidSteps)
	})
}

func Test_Instance_Steps(t *testing.T) {
	doc := types.NewIDV7Random()

	t.Run("steps already dropped reset the reader", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectCollab").WithArgs(doc).
			WillReturnRows(collabRow(doc, 900, 500, db.FromInt4(7), 700))
		m.read.ExpectQuery("-- name: SelectMaxDocumentVersion").WithArgs(doc).
			WillReturnRows(m.read.NewRows([]string{"max_version"}).AddRow(int32(7)))

		_, err := i.Steps(t.Context(), doc, 400)
		require.ErrorIs(t, err, documents.ErrCollabReset)
	})

	t.Run("a document never co-edited starts from its latest version", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectCollab").WithArgs(doc).WillReturnRows(pgxmock.NewRows(collabColumns))
		m.read.ExpectQuery("-- name: SelectMaxDocumentVersion").WithArgs(doc).
			WillReturnRows(m.read.NewRows([]string{"max_version"}).AddRow(int32(2)))

		state, err := i.Collab(t.Context(), doc)
		require.NoError(t, err)
		assert.Equal(t, documents.Collab{DocumentVersion: 2}, state)
	})
}

func Test_Instance_PushCommentSteps(t *testing.T) {
	ws, doc, actor, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	mine, theirs := types.NewIDV7Random(), types.NewIDV7Random()
	mark := func(stepType, markType string, thread types.IDV7) json.RawMessage {
		return json.RawMessage(`{"stepType":"` + stepType + `","from":3,"to":9,"mark":{"type":"` + markType +
			`","attrs":{"thread":"` + thread.String() + `"}}}`)
	}
	expectThreads := func(m mocks) {
		m.read.ExpectQuery("-- name: SelectThreads").WithArgs(doc).WillReturnRows(pgxmock.NewRows(threadColumns).
			AddRow(mine, ws, types.NewNullIDV7FromIDV7(&doc), types.NullIDV7{}, db.FromString("a"), types.NewNullIDV7FromIDV7(&actor),
				time.Now(),
				pgtype.Timestamptz{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Timestamptz{}).
			AddRow(theirs, ws, types.NewNullIDV7FromIDV7(&doc), types.NullIDV7{}, db.FromString("b"), types.NewNullIDV7FromIDV7(&other),
				time.Now(),
				pgtype.Timestamptz{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Timestamptz{}),
		)
	}
	push := func(i *documents.Instance, steps ...json.RawMessage) (int32, error) {
		return i.PushSteps(t.Context(), documents.PushStepsParams{
			Workspace: ws, Document: doc, DocumentVersion: 3, Version: 4, ClientID: "tab-1", Steps: steps,
			Actor: &actor, CommentOnly: true,
		})
	}

	t.Run("a commenter anchors any thread and unanchors their own", func(t *testing.T) {
		i, m := getInstance(t)
		expectThreads(m)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: LockCollab").WithArgs(doc).WillReturnRows(collabRow(doc, 4, 0, db.FromInt4(3), 0))
		expectLatest(m, doc, 3)
		m.write.ExpectExec("-- name: InsertSteps").
			WithArgs(doc, int32(5), "tab-1", types.NewNullIDV7FromIDV7(&actor), pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("INSERT", 2))
		m.write.ExpectExec("-- name: UpdateCollab").WithArgs(doc, int32(6), int32(0), db.FromInt4(3), int32(0)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectCommit()
		m.realtime.On("RoomMembers", mock.Anything, "document:"+doc.String()).Return([]types.IDV7(nil), nil).Once()

		version, err := push(i, mark("addMark", "comment", theirs), mark("removeMark", "comment", mine))
		require.NoError(t, err)
		assert.Equal(t, int32(6), version)
	})

	for name, step := range map[string]json.RawMessage{
		"an edit":                   json.RawMessage(`{"stepType":"replace","from":3,"to":4}`),
		"another mark":              mark("addMark", "bold", mine),
		"a mark of another page's":  mark("addMark", "comment", types.NewIDV7Random()),
		"removing another's thread": mark("removeMark", "comment", theirs),
		"a node mark of their own":  mark("addNodeMark", "comment", mine),
	} {
		t.Run("a commenter cannot send "+name, func(t *testing.T) {
			i, m := getInstance(t)
			expectThreads(m)
			_, err := push(i, mark("addMark", "comment", mine), step)
			require.ErrorIs(t, err, documents.ErrCommentSteps)
		})
	}
}
