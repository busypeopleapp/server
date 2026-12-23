package realtime_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// readMemberReady reads the realtime.ready frame, checks how many changes
// were replayed, and returns its cursor.
func readMemberReady(t *testing.T, conn *websocket.Conn, replayed int) types.IDV7 {
	t.Helper()
	f := readFrame(t, conn)
	require.Equal(t, realtime.FrameReady, f.Type)
	var data struct {
		LastEventID types.IDV7 `json:"last_event_id"`
		Replayed    int        `json:"replayed"`
	}
	require.NoError(t, json.Unmarshal(f.Data, &data))
	assert.Equal(t, replayed, data.Replayed)
	return data.LastEventID
}

func TestInstance_Serve_CatchUp(t *testing.T) {
	user, ws, last := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	change := func() realtime.Frame {
		return realtime.Frame{ID: new(types.NewIDV7Random()), Type: realtime.FrameProjectEvent, Workspace: &ws}
	}
	// connect opens a socket catching up from `last` with a reader.
	connect := func(t *testing.T, i *realtime.Instance, m *mocks, read realtime.ChangesReader) *websocket.Conn {
		t.Helper()
		expectSocket(t, m, user, ws, false)
		if read != nil {
			i.SetChangesReader(read)
		}
		return dialSocket(t, i, user, types.NewIDV7Random(), &last)
	}

	t.Run("without a last event id, only gives a cursor", func(t *testing.T) {
		i, m := getInstance(t)
		expectSocket(t, m, user, ws, false)
		conn := dialSocket(t, i, user, types.NewIDV7Random(), nil)
		assert.Greater(t, readMemberReady(t, conn, 0).String(), last.String())
	})

	t.Run("replays every change, then the live frames that came meanwhile", func(t *testing.T) {
		i, m := getInstance(t)
		live := []realtime.Frame{change(), change()}
		// More than a socket's buffer holds.
		missed := make([]realtime.Frame, realtime.SendBuffer*2)
		for n := range missed {
			missed[n] = change()
		}
		replayed := testhelpers.WatchMetric(t, "bp_realtime_sockets_catchups_total", "outcome", "replayed")
		conn := connect(t, i, m, func(
			_ context.Context, u types.IDV7, wss []types.IDV7, after types.IDV7,
		) ([]realtime.Frame, error) {
			assert.Equal(t, user, u)
			assert.Equal(t, []types.IDV7{ws}, wss)
			assert.Equal(t, last, after)
			for _, f := range live {
				i.SendToWorkspace(ws, f)
			}
			return missed, nil
		})
		for _, f := range missed {
			require.Equal(t, f.ID, readFrame(t, conn).ID)
		}
		readMemberReady(t, conn, len(missed))
		for _, f := range live {
			assert.Equal(t, f.ID, readFrame(t, conn).ID)
		}
		replayed(1)

		require.NoError(t, conn.WriteJSON(realtime.Frame{Type: realtime.FramePing}))
		assert.Equal(t, realtime.FramePong, readFrame(t, conn).Type)
	})

	for name, read := range map[string]realtime.ChangesReader{
		"missing changes": func(context.Context, types.IDV7, []types.IDV7, types.IDV7) ([]realtime.Frame, error) {
			return nil, fmt.Errorf("%w: too old", realtime.ErrChangesGap)
		},
		"no reader": nil,
	} {
		t.Run(name+" are a gap, then live frames", func(t *testing.T) {
			i, m := getInstance(t)
			gap := testhelpers.WatchMetric(t, "bp_realtime_sockets_catchups_total", "outcome", "gap")
			conn := connect(t, i, m, read)
			f := readFrame(t, conn)
			require.Equal(t, realtime.FrameGap, f.Type)
			assert.JSONEq(t, fmt.Sprintf(`{"last_event_id":%q}`, last), string(f.Data))
			readMemberReady(t, conn, 0)
			gap(1)
			live := change()
			i.SendToWorkspace(ws, live)
			assert.Equal(t, live.ID, readFrame(t, conn).ID)
		})
	}

	t.Run("a failed read closes the socket with 1011, without a cursor", func(t *testing.T) {
		i, m := getInstance(t)
		conn := connect(t, i, m, func(
			context.Context, types.IDV7, []types.IDV7, types.IDV7,
		) ([]realtime.Frame, error) {
			return nil, assert.AnError
		})
		assert.Equal(t, websocket.CloseInternalServerErr, readClose(t, conn))
	})

	t.Run("too many live frames meanwhile close the socket as too slow", func(t *testing.T) {
		i, m := getInstance(t)
		conn := connect(t, i, m, func(
			context.Context, types.IDV7, []types.IDV7, types.IDV7,
		) ([]realtime.Frame, error) {
			for range realtime.MaxHeldFrames + 1 {
				i.SendToWorkspace(ws, change())
			}
			return nil, nil
		})
		for {
			_, _, err := conn.ReadMessage()
			if err != nil {
				assert.True(t, websocket.IsCloseError(err, websocket.ClosePolicyViolation), err)
				return
			}
		}
	})
}
