package changes_test

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/realtime/changes"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

// idAt is an id made at a time.
func idAt(at time.Time) types.IDV7 {
	id := types.NewIDV7Random()
	low := binary.BigEndian.Uint16(id.ID[6:8])
	binary.BigEndian.PutUint64(id.ID[:8], uint64(at.UnixMilli())<<16|uint64(low))
	return id
}

func TestInstance_Replay(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()
	retention := func(m mocks) {
		m.settings.EXPECT().GetUint16(mock.Anything, settings.Key("realtime"), settings.Key("changes.retention_days")).
			Return(uint16(3), nil).Once()
	}
	expectRead := func(m mocks, after any, limit int32, found int) []types.IDV7 {
		rows := pgxmock.NewRows([]string{"id", "workspace", "frame", "data"})
		ids := make([]types.IDV7, found)
		for n := range ids {
			ids[n] = types.NewIDV7Random()
			rows.AddRow(ids[n], types.NewNullIDV7FromIDV7(&ws), realtime.FrameProjectEvent, []byte(`{"a":1}`))
		}
		m.write.ExpectQuery("-- name: SelectRealtimeChangesAfter").
			WithArgs([]types.IDV7{ws, user}, []types.IDV7{ws}, after, limit).WillReturnRows(rows)
		return ids
	}
	// A minute before a cursor made at a whole millisecond.
	minuteBefore := func(at time.Time) types.IDV7 {
		var id types.IDV7
		binary.BigEndian.PutUint64(
			id.ID[:8],
			uint64(at.Add(-time.Minute).UnixMilli())<<16,
		)
		return id
	}

	t.Run("reads from a minute before the cursor", func(t *testing.T) {
		i, m := getInstance(t)
		retention(m)
		at := time.Now().Add(-time.Hour)
		ids := expectRead(m, minuteBefore(at), realtime.MaxReplayedChanges+1, 1)
		frames, err := i.Replay(t.Context(), user, []types.IDV7{ws}, idAt(at))
		require.NoError(t, err)
		assert.Equal(t, []realtime.Frame{
			{ID: &ids[0], Type: realtime.FrameProjectEvent, Workspace: &ws, Data: []byte(`{"a":1}`)},
		}, frames)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("too many changes are a gap", func(t *testing.T) {
		i, m := getInstance(t)
		retention(m)
		expectRead(m, pgxmock.AnyArg(), realtime.MaxReplayedChanges+1, realtime.MaxReplayedChanges+1)
		_, err := i.Replay(t.Context(), user, []types.IDV7{ws}, types.NewIDV7Random())
		require.ErrorIs(t, err, realtime.ErrChangesGap)
	})

	for name, at := range map[string]time.Time{
		"past the retention": time.Now().Add(-3 * 24 * time.Hour),
		"from the future":    time.Now().Add(time.Hour),
	} {
		t.Run("a cursor "+name+" is a gap", func(t *testing.T) {
			i, m := getInstance(t)
			retention(m)
			_, err := i.Replay(t.Context(), user, []types.IDV7{ws}, idAt(at))
			require.ErrorIs(t, err, realtime.ErrChangesGap)
			retention(m)
			_, err = i.List(t.Context(), user, []types.IDV7{ws}, idAt(at), nil)
			require.ErrorIs(t, err, realtime.ErrChangesGap)
		})
	}

	t.Run("pages start where the previous one ended, the last one gives a cursor", func(t *testing.T) {
		i, m := getInstance(t)
		at := time.Now().Add(-time.Hour)
		after := idAt(at)
		retention(m)
		ids := expectRead(m, minuteBefore(at), changes.PageSize+1, changes.PageSize+1)
		page, err := i.List(t.Context(), user, []types.IDV7{ws}, after, nil)
		require.NoError(t, err)
		require.Len(t, page.Changes, changes.PageSize)
		assert.Equal(t, &ids[changes.PageSize-1], page.Next)
		assert.Nil(t, page.LastEventID)

		retention(m)
		expectRead(m, *page.Next, changes.PageSize+1, 1)
		page, err = i.List(t.Context(), user, []types.IDV7{ws}, after, page.Next)
		require.NoError(t, err)
		assert.Len(t, page.Changes, 1)
		assert.Nil(t, page.Next)
		require.NotNil(t, page.LastEventID)
		assert.Greater(t, page.LastEventID.String(), after.String())
		require.NoError(t, m.write.ExpectationsWereMet())
	})
}
