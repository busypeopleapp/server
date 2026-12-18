package chats_test

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_OutsideWorkHours(t *testing.T) {
	ws, me, chat := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	refused := func(t *testing.T, feature workhours.Feature) *chats.Instance {
		t.Helper()
		i, m := getInstance(t)
		m.workHours.ExpectedCalls = nil
		m.workHours.On("Check", mock.Anything, ws, me, feature).Return(workhours.ErrOutsideWorkHours).Once()
		return i
	}

	t.Run("no message is sent", func(t *testing.T) {
		_, err := refused(t, workhours.Chat).Send(t.Context(), ws, chat, chats.SendParams{
			ID: types.NewIDV7Random(), Body: "late", Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, workhours.ErrOutsideWorkHours)
	})

	t.Run("no reaction", func(t *testing.T) {
		err := refused(t, workhours.Chat).AddReaction(t.Context(), ws, chat, types.NewIDV7Random(), "👍",
			chats.Actor{User: me})
		require.ErrorIs(t, err, workhours.ErrOutsideWorkHours)
	})

	t.Run("no call is started", func(t *testing.T) {
		_, err := refused(t, workhours.Calls).StartCall(t.Context(), ws, chat, repository.ChatCallKindAudio, "web",
			chats.Actor{User: me})
		require.ErrorIs(t, err, workhours.ErrOutsideWorkHours)
	})
}
