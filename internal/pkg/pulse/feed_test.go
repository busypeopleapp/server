package pulse_test

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/pulse"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	cachestoreMocks "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	pulseMocks "busypeople.tech/server/testhelpers/mocks/internals/pulse"
)

func Test_Instance_Feed(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	since := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)

	t.Run("a page of a viewer's feed is cached 30 seconds, by viewer and page", func(t *testing.T) {
		store := cachestoreMocks.NewStorer(t)
		key := "pulse:feed:" + ws.String() + ":" + me.String() + ":true:" + strconv.FormatInt(since.UnixMicro(), 10) +
			":20:40"
		store.On("Once", mock.Anything, key, mock.Anything, 30*time.Second, mock.Anything).
			Return(nil).Run(func(args mock.Arguments) {
			// Cached: the documents and the database are not read.
			data, err := json.Marshal(map[string]any{
				"events": []map[string]any{{"ID": me.String(), "Type": "member.joined"}}, "total": 41,
			})
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(data, args.Get(2)))
		}).Once()
		dbDriver, _, _ := testhelpers.GetTestDB(t)
		i := pulse.New(pulseMocks.NewDocuments(t), pulseMocks.NewWorkspaceSettings(t), dbDriver, store, zap.NewNop())

		events, total, err := i.Feed(t.Context(), pulse.FeedParams{
			Workspace: ws, Viewer: documents.Viewer{User: me, Admin: true}, Since: &since, Limit: 20, Offset: 40,
		})
		require.NoError(t, err)
		assert.Equal(t, int64(41), total)
		require.Len(t, events, 1)
		assert.Equal(t, pulse.MemberJoined, events[0].Type)
	})
}
