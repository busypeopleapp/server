package chats_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_SearchGrantable(t *testing.T) {
	ws, user, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("chats with their members count", func(t *testing.T) {
		i, m := getInstance(t)
		chat := testChat{ws: ws, id: id, kind: repository.ChatKindChannel,
			visibility: repository.ChatVisibilityPublic, name: "apps"}
		m.read.ExpectQuery("-- name: SearchGrantableChats").WithArgs(ws, user, db.FromString("ap"), int32(10)).
			WillReturnRows(chat.countRows(m.read, 7))

		list, err := i.SearchGrantable(t.Context(), ws, user, "ap", 10)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, "apps", list[0].Name)
		assert.Equal(t, int64(7), list[0].MembersCount)
	})

	t.Run("no name searches them all", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SearchGrantableChats").WithArgs(ws, user, db.NullString(""), int32(10)).
			WillReturnRows(m.read.NewRows(chatCountColumns))

		list, err := i.SearchGrantable(t.Context(), ws, user, "", 10)
		require.NoError(t, err)
		assert.Empty(t, list)
	})
}
