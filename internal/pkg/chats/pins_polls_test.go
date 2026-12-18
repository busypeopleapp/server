package chats_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

var pollColumns = []string{
	"workspace", "message", "chat", "options", "multiple", "anonymous", "closes_at", "closed_at", "closed_by",
	"open_options",
}

func TestInstance_PinMessage(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}
	expectMessage := func(m *mocks, id types.IDV7, deleted bool) {
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 2, author: &other, body: "x",
				deleted: deleted}.rows(m.write))
	}

	t.Run("a deleted message is not pinned", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectMessage(m, id, true)
		m.write.ExpectRollback()
		require.ErrorIs(t, i.PinMessage(t.Context(), ws, c.id, id, chats.Actor{User: me}), chats.ErrMessageDeleted)
	})

	t.Run("a pin is a change of the chat, with a system message", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectMessage(m, id, false)
		m.write.ExpectExec("-- name: InsertChatPin").WithArgs(ws, c.id, id, types.NewNullIDV7FromIDV7(&me)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectQuery("-- name: CountChatPins").WithArgs(ws, c.id).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(3)))
		expectMessageEvent(m, c, 7, chats.EventMessagePinned, true)
		expectSystemMessage(m, c, 8, chats.SystemMessagePinned)
		m.write.ExpectCommit()
		expectFlush(m, 2)
		require.NoError(t, i.PinMessage(t.Context(), ws, c.id, id, chats.Actor{User: me}))
	})

	t.Run("pinning again does nothing", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectMessage(m, id, false)
		m.write.ExpectExec("-- name: InsertChatPin").WithArgs(ws, c.id, id, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("INSERT", 0))
		m.write.ExpectRollback()
		require.NoError(t, i.PinMessage(t.Context(), ws, c.id, id, chats.Actor{User: me}))
	})

	t.Run("a 101st pin is refused", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectMessage(m, id, false)
		m.write.ExpectExec("-- name: InsertChatPin").WithArgs(ws, c.id, id, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectQuery("-- name: CountChatPins").WithArgs(ws, c.id).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(chats.MaxPins + 1)))
		m.write.ExpectRollback()
		require.ErrorIs(t, i.PinMessage(t.Context(), ws, c.id, id, chats.Actor{User: me}), chats.ErrTooManyPins)
	})
}

func TestInstance_SendPoll(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}

	t.Run("invalid polls are refused", func(t *testing.T) {
		past := time.Now().Add(-time.Hour)
		for name, p := range map[string]chats.SendParams{
			"one option":       {Poll: &chats.PollParams{Options: []string{"a"}}},
			"duplicate":        {Poll: &chats.PollParams{Options: []string{"a", " a "}}},
			"empty option":     {Poll: &chats.PollParams{Options: []string{"a", " "}}},
			"closed already":   {Poll: &chats.PollParams{Options: []string{"a", "b"}, ClosesAt: &past}},
			"with attachments": {Poll: &chats.PollParams{Options: []string{"a", "b"}}, Files: []types.IDV7{me}},
		} {
			i, m := getInstance(t)
			if len(p.Files) > 0 {
				expectMaxFiles(m, ws, 10)
			}
			p.ID, p.Body, p.Actor = types.NewIDV7Random(), "Lunch?", chats.Actor{User: me}
			_, err := i.Send(t.Context(), ws, c.id, p)
			require.ErrorIs(t, err, chats.ErrInvalidPoll, name)
		}
	})

	t.Run("a poll is a poll message with its options", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).WillReturnError(errNoRows)
		expectNoQuota(t, m, ws)
		m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(ws, c.id).
			WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(int64(4)))
		m.write.ExpectQuery("-- name: InsertChatMessage :one").
			WithArgs(ws, id, c.id, int64(4), types.NewNullIDV7FromIDV7(&me), repository.ChatMessageKindPoll,
				db.FromString("Lunch?"),
				[]types.IDV7{}, false, false, []byte(nil), types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 4, author: &me, body: "Lunch?",
				kind: repository.ChatMessageKindPoll}.rows(m.write))
		m.write.ExpectExec("-- name: TouchChatLastMessage").WithArgs(ws, c.id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: UpdateChatMemberRead").WithArgs(int64(4), ws, c.id, me).
			WillReturnRows(m.write.NewRows([]string{"last_read_seq"}).AddRow(int64(4)))
		m.write.ExpectExec("-- name: InsertChatPoll").
			WithArgs(ws, id, c.id, []string{"Pizza", "Sushi"}, true, false, true, pgtype.Timestamptz{}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectMessageEvent(m, c, 4, chats.EventMessageCreated, false)
		m.write.ExpectCommit()
		expectFlush(m, 1)

		sent := testhelpers.WatchMetric(
			t,
			"bp_chats_messages_sent_total",
			labelKind,
			"poll",
			"chat_kind",
			string(c.kind),
		)
		msg, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID:    id,
			Body:  "Lunch?",
			Poll:  &chats.PollParams{Options: []string{" Pizza", "Sushi "}, Multiple: true, OpenOptions: true},
			Actor: chats.Actor{User: me},
		})
		require.NoError(t, err)
		sent(1)
		require.NotNil(t, msg.Poll)
		assert.Len(t, msg.Poll.Options, 2)
		assert.Equal(t, "Pizza", msg.Poll.Options[0].Text)
		assert.True(t, msg.Poll.OpenOptions)
	})
}

func TestInstance_Vote(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}
	expectPoll := func(m *mocks, id types.IDV7, multiple, anonymous bool, closed bool) {
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 2, author: &other, body: "?",
				kind: repository.ChatMessageKindPoll}.rows(m.write))
		closedAt := pgtype.Timestamptz{}
		if closed {
			closedAt = db.FromTime(time.Now())
		}
		m.write.ExpectQuery("-- name: SelectChatPoll :one").WithArgs(ws, id).
			WillReturnRows(m.write.NewRows(pollColumns).AddRow(ws, id, c.id, []string{"a", "b", "c"}, multiple, anonymous,
				pgtype.Timestamptz{}, closedAt, types.NullIDV7{}, false))
	}

	t.Run("a closed poll takes no vote", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectPoll(m, id, false, false, true)
		m.write.ExpectRollback()
		require.ErrorIs(t, i.Vote(t.Context(), ws, c.id, id, []int{0}, chats.Actor{User: me}), chats.ErrPollClosed)
	})

	t.Run("a single-choice poll takes one option, in range", func(t *testing.T) {
		for _, options := range [][]int{{0, 1}, {3}, {-1}} {
			i, m := getInstance(t)
			id := types.NewIDV7Random()
			expectPoll(m, id, false, false, false)
			m.write.ExpectRollback()
			require.ErrorIs(t, i.Vote(t.Context(), ws, c.id, id, options, chats.Actor{User: me}), chats.ErrInvalidVote)
		}
	})

	t.Run("a vote replaces the previous one; anonymous events hide the voter", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectPoll(m, id, true, true, false)
		m.write.ExpectExec("-- name: DeleteChatPollVotes").WithArgs(ws, id, me).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.write.ExpectExec("-- name: InsertChatPollVotes").WithArgs(ws, id, me, []int16{0, 2}).
			WillReturnResult(pgxmock.NewResult("INSERT", 2))
		m.write.ExpectQuery("-- name: SelectChatPollsVotes").WithArgs(ws, []types.IDV7{id}).
			WillReturnRows(m.write.NewRows([]string{"message", "option", "users"}).
				AddRow(id, int16(0), []types.IDV7{me, other}).
				AddRow(id, int16(2), []types.IDV7{me}))
		expectMessageEvent(m, c, 9, chats.EventPollVoted, true)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		require.NoError(t, i.Vote(t.Context(), ws, c.id, id, []int{0, 2}, chats.Actor{User: me}))
	})

	t.Run("a message that is not a poll takes no vote", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 2, author: &other, body: "x"}.rows(m.write))
		m.write.ExpectRollback()
		require.ErrorIs(t, i.Vote(t.Context(), ws, c.id, id, []int{0}, chats.Actor{User: me}), chats.ErrNotPoll)
	})
}

func TestInstance_ClosePoll(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}

	t.Run("only its author or managers close it", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 2, author: &other, body: "?",
				kind: repository.ChatMessageKindPoll}.rows(m.write))
		m.write.ExpectRollback()
		require.ErrorIs(t, i.ClosePoll(t.Context(), ws, c.id, id, chats.Actor{User: me}), chats.ErrForbidden)
	})

	t.Run("its author closes it, telling the members", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 2, author: &me, body: "?",
				kind: repository.ChatMessageKindPoll}.rows(m.write))
		m.write.ExpectQuery("-- name: CloseChatPoll").WithArgs(types.NewNullIDV7FromIDV7(&me), ws, id).
			WillReturnRows(m.write.NewRows(pollColumns).AddRow(ws, id, c.id, []string{"a", "b"}, false, false,
				pgtype.Timestamptz{}, db.FromTime(time.Now()), types.NewNullIDV7FromIDV7(&me), false))
		m.write.ExpectQuery("-- name: SelectChatPollsVotes").WithArgs(ws, []types.IDV7{id}).
			WillReturnRows(m.write.NewRows([]string{"message", "option", "users"}))
		expectMessageEvent(m, c, 5, chats.EventPollClosed, true)
		expectSystemMessage(m, c, 6, chats.SystemPollClosed)
		m.write.ExpectCommit()
		expectFlush(m, 2)
		require.NoError(t, i.ClosePoll(t.Context(), ws, c.id, id, chats.Actor{User: me}))
	})
}

func TestInstance_PollResults(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
		visibility: repository.ChatVisibilityPublic, name: "general"}
	i, m := getInstance(t)
	id := types.NewIDV7Random()
	expectGet(m, c, me, repository.ChatMemberRoleMember, 2)
	m.read.ExpectQuery("-- name: SelectChatTimelineBefore").WithArgs(anyArgs(4)...).
		WillReturnRows(m.read.NewRows(messageColumns).
			AddRow(testMessage{ws: ws, id: id, chat: c.id, seq: 3, author: &other, body: "?",
				kind: repository.ChatMessageKindPoll}.values()...))
	expectReactions(m.read, ws)
	m.read.ExpectQuery("-- name: SelectChatPolls").WithArgs(ws, []types.IDV7{id}).
		WillReturnRows(m.read.NewRows(pollColumns).AddRow(ws, id, c.id, []string{"a", "b"}, false, true,
			pgtype.Timestamptz{}, pgtype.Timestamptz{}, types.NullIDV7{}, false))
	m.read.ExpectQuery("-- name: SelectChatPollsVotes").WithArgs(ws, []types.IDV7{id}).
		WillReturnRows(m.read.NewRows([]string{"message", "option", "users"}).
			AddRow(id, int16(1), []types.IDV7{other, me}))

	list, err := i.Messages(t.Context(), ws, c.id, chats.Actor{User: me}, chats.MessagesParams{})
	require.NoError(t, err)
	require.Len(t, list, 1)
	poll := list[0].Poll
	require.NotNil(t, poll)
	assert.Equal(t, 2, poll.Options[1].Votes)
	assert.Nil(t, poll.Options[1].Voters, "anonymous")
	assert.Equal(t, []int{1}, poll.MyVotes)
	assert.False(t, poll.Closed)
}

func TestInstance_AddPollOption(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}
	pollRow := func(conn pgxmock.PgxConnIface, id types.IDV7, options []string, open, closed bool) *pgxmock.Rows {
		closedAt := pgtype.Timestamptz{}
		if closed {
			closedAt = db.FromTime(time.Now())
		}
		return conn.NewRows(pollColumns).AddRow(ws, id, c.id, options, false, false,
			pgtype.Timestamptz{}, closedAt, types.NullIDV7{}, open)
	}
	expectPoll := func(m *mocks, id types.IDV7, options []string, open, closed bool) {
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 2, author: &other, body: "?",
				kind: repository.ChatMessageKindPoll}.rows(m.write))
		m.write.ExpectQuery("-- name: SelectChatPoll :one").WithArgs(ws, id).
			WillReturnRows(pollRow(m.write, id, options, open, closed))
	}

	t.Run("an answerer adds an option at the end", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectPoll(m, id, []string{"a", "b"}, true, false)
		m.write.ExpectQuery("-- name: AddChatPollOption").WithArgs("c", ws, id, int32(chats.MaxPollOptions)).
			WillReturnRows(pollRow(m.write, id, []string{"a", "b", "c"}, true, false))
		m.write.ExpectQuery("-- name: SelectChatPollsVotes").WithArgs(ws, []types.IDV7{id}).
			WillReturnRows(m.write.NewRows([]string{"message", "option", "users"}))
		expectMessageEvent(m, c, 9, chats.EventPollOptionAdded, true)
		m.write.ExpectCommit()
		expectFlush(m, 1)

		added, err := i.AddPollOption(t.Context(), ws, c.id, id, " c ", chats.Actor{User: me})
		require.NoError(t, err)
		assert.Equal(t, chats.AddedPollOption{Index: 2, Text: "c"}, added)
	})

	t.Run("only when the author opened the options", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectPoll(m, id, []string{"a", "b"}, false, false)
		m.write.ExpectRollback()
		_, err := i.AddPollOption(t.Context(), ws, c.id, id, "c", chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrFixedOptions)
	})

	t.Run("not on a closed poll", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectPoll(m, id, []string{"a", "b"}, true, true)
		m.write.ExpectRollback()
		_, err := i.AddPollOption(t.Context(), ws, c.id, id, "c", chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrPollClosed)
	})

	t.Run("empty, too long, already there, or a full poll", func(t *testing.T) {
		full := make([]string, chats.MaxPollOptions)
		for j := range full {
			full[j] = string(rune('a' + j))
		}
		for name, tc := range map[string]struct {
			options []string
			text    string
		}{
			"empty":         {[]string{"a", "b"}, "  "},
			"too long":      {[]string{"a", "b"}, strings.Repeat("x", chats.MaxPollOptionLength+1)},
			"already there": {[]string{"a", "b"}, " b"},
			"full":          {full, "new"},
		} {
			i, m := getInstance(t)
			id := types.NewIDV7Random()
			expectPoll(m, id, tc.options, true, false)
			m.write.ExpectRollback()
			_, err := i.AddPollOption(t.Context(), ws, c.id, id, tc.text, chats.Actor{User: me})
			require.ErrorIs(t, err, chats.ErrInvalidPollOption, name)
		}
	})

	t.Run("a concurrent addition that got there first", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectPoll(m, id, []string{"a", "b"}, true, false)
		m.write.ExpectQuery("-- name: AddChatPollOption").WithArgs("c", ws, id, int32(chats.MaxPollOptions)).
			WillReturnError(errNoRows)
		m.write.ExpectRollback()
		_, err := i.AddPollOption(t.Context(), ws, c.id, id, "c", chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrInvalidPollOption)
	})
}
