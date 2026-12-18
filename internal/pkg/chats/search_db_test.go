package chats_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// seedSearchedChat creates a chat of a workspace with one member, who
// wrote `body` in it.
func seedSearchedChat(t *testing.T, tx pgx.Tx, ws, user types.IDV7, kind repository.ChatKind,
	state repository.ChatState, body string,
) types.IDV7 {
	t.Helper()
	ctx := context.Background()
	id := types.NewIDV7Random()
	var subject, subjectID any
	if kind == repository.ChatKindTopic {
		subject, subjectID = "task", types.NewIDV7Random()
	}
	_, err := tx.Exec(ctx, `INSERT INTO chats (workspace, id, kind, visibility, state, name, subject_type, subject_id)
		VALUES ($1, $2, $3, 'closed', $4, $5, $6, $7)`, ws, id, kind, state, body, subject, subjectID)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `INSERT INTO chats_members (workspace, chat, "user") VALUES ($1, $2, $3)`, ws, id, user)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `INSERT INTO chats_messages (workspace, id, chat, seq, author, kind, body)
		VALUES ($1, uuidv7(), $2, 1, $3, 'text', $4)`, ws, id, user, body)
	require.NoError(t, err)
	return id
}

func Test_SearchChatMessages_Archived_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	ctx := context.Background()
	ws, user := types.NewIDV7Random(), types.NewIDV7Random()
	_, err := tx.Exec(ctx, `INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Search', $2)`, ws, ws.String())
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
		user, user.String()+"@search.test")
	require.NoError(t, err)

	seedSearchedChat(t, tx, ws, user, repository.ChatKindTopic, repository.ChatStateOpen, "budget open topic")
	seedSearchedChat(t, tx, ws, user, repository.ChatKindTopic, repository.ChatStateClosed, "budget closed topic")
	seedSearchedChat(
		t,
		tx,
		ws,
		user,
		repository.ChatKindChannel,
		repository.ChatStateArchived,
		"budget archived channel",
	)
	// The latest: it would come first, and take a place on the page.
	deleted := seedSearchedChat(t, tx, ws, user, repository.ChatKindTopic, repository.ChatStateArchived,
		"budget deleted task")

	search := func(t *testing.T, as types.IDV7, chat *types.IDV7, rows int32) []string {
		t.Helper()
		found, errSearch := repository.New(tx).SearchChatMessages(ctx, &repository.SearchChatMessagesParams{
			UserID: as, Workspace: ws, Query: "budget:*", Chat: types.NewNullIDV7FromIDV7(chat), MaxRows: rows,
		})
		require.NoError(t, errSearch)
		bodies := make([]string, 0, len(found))
		for _, f := range found {
			bodies = append(bodies, f.ChatsMessage.Body.String)
		}
		return bodies
	}

	t.Run("archived topics are left out, archived channels and closed topics found", func(t *testing.T) {
		assert.ElementsMatch(t, []string{"budget archived channel", "budget closed topic", "budget open topic"},
			search(t, user, nil, 10))
	})

	t.Run("they take no place on a page", func(t *testing.T) {
		assert.ElementsMatch(t, []string{"budget archived channel", "budget closed topic", "budget open topic"},
			search(t, user, nil, 3))
	})

	t.Run("naming an archived topic searches it, for its members only", func(t *testing.T) {
		assert.Equal(t, []string{"budget deleted task"}, search(t, user, &deleted, 10))
		assert.Empty(t, search(t, types.NewIDV7Random(), &deleted, 10))
	})
}
