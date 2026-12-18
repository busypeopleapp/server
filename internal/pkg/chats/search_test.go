package chats_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// searchColumns are the columns of SearchChatMessages: a message, then its
// chat's name and kind.
var searchColumns = append(slices.Clone(messageColumns), "chat_name", "chat_kind")

func TestInstance_Search(t *testing.T) {
	ws, me, c := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a search without any word is refused", func(t *testing.T) {
		i, _ := getInstance(t)
		_, _, err := i.Search(t.Context(), ws, chats.Actor{User: me}, chats.SearchParams{Query: " ?! & | :* "})
		require.ErrorIs(t, err, chats.ErrInvalidQuery)
	})

	t.Run("words become required prefixes, tsquery syntax dropped", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SearchChatMessages").
			WithArgs(me, ws, "réu:* & plan:* & 3pm:*", pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), false, int32(0), int32(chats.DefaultSearchPage+1)).
			WillReturnRows(m.read.NewRows(searchColumns))
		list, more, err := i.Search(t.Context(), ws, chats.Actor{User: me},
			chats.SearchParams{Query: "Réu & PLAN | !3pm:*"})
		require.NoError(t, err)
		assert.Empty(t, list)
		assert.False(t, more)
	})

	t.Run("at most ten words", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SearchChatMessages").
			WithArgs(me, ws, strings.Repeat("w:* & ", 9)+"w:*", pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), false, int32(0), int32(chats.DefaultSearchPage+1)).
			WillReturnRows(m.read.NewRows(searchColumns))
		_, _, err := i.Search(
			t.Context(),
			ws,
			chats.Actor{User: me},
			chats.SearchParams{Query: strings.Repeat("w ", 12)},
		)
		require.NoError(t, err)
	})

	t.Run("one row more than the page tells more follow; dates bound the ids", func(t *testing.T) {
		i, m := getInstance(t)
		after := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		hit := func(seq int64, body string) []any {
			return append(testMessage{ws: ws, chat: c, seq: seq, author: &me, body: body}.values(),
				db.FromString("general"), repository.ChatKindChannel)
		}
		rows := m.read.NewRows(searchColumns).AddRow(hit(3, "a")...).AddRow(hit(2, "b")...)
		m.read.ExpectQuery("-- name: SearchChatMessages").
			WithArgs(me, ws, "a:*", types.NewNullIDV7FromIDV7(&c), types.NullIDV7{},
				pgxmock.AnyArg(), types.NullIDV7{}, true, int32(5), int32(2)).
			WillReturnRows(rows)
		expectReactions(m.read, ws)
		list, more, err := i.Search(t.Context(), ws, chats.Actor{User: me}, chats.SearchParams{
			Query: "a", Chat: &c, After: &after, ByRelevance: true, Offset: 5, Limit: 1,
		})
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, "general", list[0].ChatName)
		assert.Equal(t, repository.ChatKindChannel, list[0].ChatKind)
		assert.Equal(t, "a", list[0].Body)
		assert.True(t, more)
	})
}
