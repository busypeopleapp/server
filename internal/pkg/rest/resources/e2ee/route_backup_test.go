package e2ee_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/e2ee"
	"busypeople.tech/server/internal/pkg/rest/resources/e2ee"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_Backup(t *testing.T) {
	me, device, ws := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("chunks list with the withheld workspaces", func(t *testing.T) {
		r, m := getInstance(t)
		after := types.NewIDV7Random()
		m.EXPECT().BackupChunks(mock.Anything, me, &after, int32(200)).Return(module.BackupChunks{
			Chunks:   []module.BackupChunk{{ID: types.NewIDV7Random(), Chunk: []byte("k")}},
			Withheld: []types.IDV7{ws},
		}, nil).Once()
		resp, err := r.HandleGetBackupChunks(t.Context(), e2ee.GetBackupChunksInput{
			AuthenticatedUser: user(t, me), After: types.NewNullIDV7FromIDV7(&after),
		})
		require.NoError(t, err)
		out, ok := resp.Response.(e2ee.BackupChunksOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 1)
		assert.Equal(t, []types.IDV7{ws}, out.Withheld)
	})

	t.Run("a chunk is added by a device", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().AddBackupChunk(mock.Anything, me, module.ChunkParams{
			Device: device, Version: 2, Workspace: &ws, Chunk: []byte("k"),
		}).Return(module.BackupChunk{ID: types.NewIDV7Random(), Workspace: &ws, Chunk: []byte("k")}, nil).Once()
		resp, err := r.HandlePostBackupChunk(t.Context(), e2ee.PostBackupChunkInput{
			AuthenticatedUser: user(t, me), Device: device, Version: 2, Workspace: &ws, Chunk: []byte("k"),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("backup errors map to REST errors", func(t *testing.T) {
		cases := []struct {
			err error
			typ resterrors.ErrorType
		}{
			{module.ErrNoBackup, resterrors.NotFound},
			{module.ErrBackupChanged, resterrors.Conflict},
			{module.ErrBackupFull, resterrors.Conflict},
			{module.ErrInvalidChunk, resterrors.InvalidRequest},
			{module.ErrNotWorkspaceMember, resterrors.InvalidRequest},
			{module.ErrNoSuchDevice, resterrors.NotFound},
		}
		for _, c := range cases {
			r, m := getInstance(t)
			m.EXPECT().AddBackupChunk(mock.Anything, me, mock.Anything).Return(module.BackupChunk{}, c.err).Once()
			_, err := r.HandlePostBackupChunk(t.Context(), e2ee.PostBackupChunkInput{
				AuthenticatedUser: user(t, me), Device: device, Version: 1, Chunk: []byte("k"),
			})
			assert.Equal(t, c.typ, restType(t, err), c.err.Error())
		}
	})

	t.Run("a restore is announced", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Restored(mock.Anything, me, device).Return(nil).Once()
		_, err := r.HandlePostRestored(
			t.Context(),
			e2ee.PostRestoredInput{AuthenticatedUser: user(t, me), Device: device},
		)
		require.NoError(t, err)
	})
}

func Test_Resource_BackupPolicy(t *testing.T) {
	me := types.NewIDV7Random()
	r, m := getInstance(t)
	m.EXPECT().BackupPolicy(mock.Anything, me).Return(module.PasswordPolicy{MinEntropyBits: 80}, nil).Once()
	resp, err := r.HandleGetBackupPolicy(t.Context(), e2ee.UserInput{AuthenticatedUser: user(t, me)})
	require.NoError(t, err)
	assert.Equal(t, e2ee.PasswordPolicyOutput{MinEntropyBits: 80}, resp.Response)
}
