package chats_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/pkg/types"
)

// mentionChanges are the bot.mentioned changes told to the integrations.
func mentionChanges(m *mocks) []integrationevents.Change {
	var out []integrationevents.Change
	for _, call := range m.integrations.Calls {
		if call.Method != "Publish" {
			continue
		}
		if c, ok := call.Arguments.Get(2).(integrationevents.Change); ok && c.Type == integrationevents.BotMentioned {
			out = append(out, c)
		}
	}
	return out
}

func TestInstance_Send_mentions(t *testing.T) {
	ws, me, bot := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	channel := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
		visibility: repository.ChatVisibilityPublic, name: "general"}

	// send posts body in c, its mentions kept (members), special telling
	// @here and @channel.
	send := func(t *testing.T, i *chats.Instance, m *mocks, c testChat, body string, kept []types.IDV7, special bool) {
		t.Helper()
		id := types.NewIDV7Random()
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).WillReturnError(errNoRows)
		expectNoQuota(t, m, ws)
		if len(kept) > 0 {
			rows := m.write.NewRows([]string{"user"})
			for _, u := range kept {
				rows.AddRow(u)
			}
			m.write.ExpectQuery("-- name: SelectChatMembersAmong").WithArgs(ws, c.id, kept).WillReturnRows(rows)
		}
		mentions := kept
		if mentions == nil {
			mentions = []types.IDV7{}
		}
		m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(ws, c.id).
			WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(int64(9)))
		m.write.ExpectQuery("-- name: InsertChatMessage :one").
			WithArgs(ws, id, c.id, int64(9), types.NewNullIDV7FromIDV7(&me), repository.ChatMessageKindText,
				pgxmock.AnyArg(), mentions, special, special, pgxmock.AnyArg(), types.NullIDV7{}, types.NullIDV7{},
				types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(testMessage{
				ws: ws, id: id, chat: c.id, seq: 9, author: &me, body: body, mentions: kept,
			}.rows(m.write))
		m.write.ExpectExec("-- name: TouchChatLastMessage").WithArgs(ws, c.id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: UpdateChatMemberRead").WithArgs(int64(9), ws, c.id, me).
			WillReturnRows(m.write.NewRows([]string{"last_read_seq"}).AddRow(int64(9)))
		expectMessageEvent(m, c, 9, chats.EventMessageCreated, false)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{ID: id, Body: body, Actor: chats.Actor{User: me}})
		require.NoError(t, err)
	}

	t.Run("a member mentioned tells the integrations", func(t *testing.T) {
		i, m := getInstance(t)
		body := "<@" + bot.String() + "> link this, <@" + me.String() + ">"
		send(t, i, m, channel, body, []types.IDV7{bot, me}, false)

		changes := mentionChanges(m)
		require.Len(t, changes, 1)
		change := changes[0]
		assert.Equal(t, ws, change.Workspace)
		assert.Equal(t, &me, change.Actor)
		assert.Equal(t, &channel.id, change.Scope)
		assert.Equal(t, []types.IDV7{bot}, change.Users, "the author is left out")
		data, ok := change.Data.(integrationevents.Mention)
		require.True(t, ok)
		assert.Equal(t, integrationevents.MentionInMessage, data.Where)
		assert.Equal(t, body, data.Text)
		assert.Equal(t, []types.IDV7{bot, me}, data.Mentions)
		assert.Equal(t, &change.Object, data.ThreadRoot, "a message out of a thread is its own thread")
		assert.Equal(t, &me, data.Author)
	})

	t.Run("@here and @channel mention no one", func(t *testing.T) {
		i, m := getInstance(t)
		send(t, i, m, channel, "@here @channel link this", nil, true)
		assert.Empty(t, mentionChanges(m))
	})

	t.Run("in a direct chat with a bot, every message asks it", func(t *testing.T) {
		i, m := getInstance(t)
		direct := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindDirect,
			visibility: repository.ChatVisibilityClosed, directKey: directKeyOf(me, bot)}
		m.callBots.EXPECT().BotIntegration(mock.Anything, ws, bot, mock.Anything).
			Return(integrations.Integration{}, nil).Once()
		send(t, i, m, direct, "what is due today?", nil, false)

		changes := mentionChanges(m)
		require.Len(t, changes, 1)
		assert.Equal(t, []types.IDV7{bot}, changes[0].Users)
		data, ok := changes[0].Data.(integrationevents.Mention)
		require.True(t, ok)
		assert.Empty(t, data.Mentions, "the bot is asked, not mentioned")
	})
}

func TestInstance_EditMessage_mentions(t *testing.T) {
	ws, me, before, bot := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}

	t.Run("an edit tells the integrations about the members it newly mentions", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		old := "<@" + before.String() + ">"
		body := old + " <@" + bot.String() + ">"
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessageForUpdate").WithArgs(ws, id).
			WillReturnRows(testMessage{
				ws: ws, id: id, chat: c.id, seq: 3, author: &me, body: old, mentions: []types.IDV7{before},
			}.rows(m.write))
		expectAttachments(m.write, ws)
		m.write.ExpectExec("-- name: InsertChatMessageEdit").
			WithArgs(ws, id, pgxmock.AnyArg(), []types.IDV7{before}, []byte(nil), []byte("[]"),
				types.NewNullIDV7FromIDV7(&me)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectQuery("-- name: SelectChatMembersAmong").WithArgs(ws, c.id, []types.IDV7{before, bot}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(before).AddRow(bot))
		m.write.ExpectQuery("-- name: UpdateChatMessageBody").
			WithArgs(body, []types.IDV7{before, bot}, false, false, []byte(nil), ws, id).
			WillReturnRows(testMessage{
				ws: ws, id: id, chat: c.id, seq: 3, author: &me, body: body, mentions: []types.IDV7{before, bot},
			}.rows(m.write))
		expectAttachments(m.write, ws)
		expectMessageEvent(m, c, 11, chats.EventMessageUpdated, true)
		m.write.ExpectCommit()
		expectFlush(m, 1)

		_, err := i.EditMessage(t.Context(), ws, c.id, id, chats.EditParams{Body: &body}, chats.Actor{User: me})
		require.NoError(t, err)
		changes := mentionChanges(m)
		require.Len(t, changes, 1)
		assert.Equal(t, []types.IDV7{bot}, changes[0].Users, "those mentioned before were asked already")
		assert.Equal(t, id, changes[0].Object)
	})
}
