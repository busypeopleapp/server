package documents_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/pkg/types"
)

// mentionChanges are the bot.mentioned changes told to the integrations.
func mentionChanges(m mocks) []integrationevents.Change {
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

// expectCommentBody expects the latest version of a comment's body read:
// one paragraph holding content.
func expectCommentBody(m mocks, body types.IDV7, version int32, content string) {
	verID := types.NewIDV7Random()
	m.write.ExpectQuery("-- name: SelectMaxDocumentVersion").WithArgs(body).
		WillReturnRows(m.write.NewRows([]string{"max_version"}).AddRow(version))
	m.write.ExpectQuery("-- name: SelectDocumentVersionByNumber").WithArgs(body, version).
		WillReturnRows(m.write.NewRows(versionRowColumns).
			AddRow(verID, body, version, []byte(`{}`), time.Now(), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}))
	m.write.ExpectQuery("-- name: SelectDocumentVersionBlocks").WithArgs(verID).
		WillReturnRows(m.write.NewRows(versionBlockJoinColumns).AddRow(types.NewIDV7Random(),
			repository.DocumentBlockTypeParagraph,
			[]byte(`{"type":"paragraph","content":[`+content+`]}`),
			pgtype.Text{}, types.NullIDV7{}, time.Now(), time.Now(), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{},
			int32(0)),
		)
}

// expectCommentBlock expects the references and the paragraph of a
// comment's version mentioning members and groups (no to-do links:
// pages only); returns the block's row id.
func expectCommentBlock(m mocks, docID, wsID types.IDV7, groups, members []types.IDV7) types.IDV7 {
	m.write.ExpectExec("-- name: DeleteDocumentReferences").WithArgs(docID).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
	if len(groups) > 0 {
		m.write.ExpectExec("-- name: InsertDocumentReferences").
			WithArgs(wsID, docID, repository.DocumentsReferenceKindGroup, groups).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
	}
	if len(members) > 0 {
		m.write.ExpectExec("-- name: InsertDocumentReferences").
			WithArgs(wsID, docID, repository.DocumentsReferenceKindMember, members).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
	}
	rowID := types.NewIDV7Random()
	m.write.ExpectQuery("-- name: InsertDocumentBlock").
		WithArgs(repository.DocumentBlockTypeParagraph, pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
			pgxmock.AnyArg(), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
		WillReturnRows(m.write.NewRows(blockRowColumns).AddRow(rowID, repository.DocumentBlockTypeParagraph,
			[]byte(`{}`), pgtype.Text{}, types.NullIDV7{}, time.Now(), time.Now(), types.NullIDV7{}, types.NullIDV7{},
			pgtype.Text{}),
		)
	return rowID
}

func Test_Instance_EditComment_mentions(t *testing.T) {
	ws, body, author := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	before, bot := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("an edit tells the integrations about the members it newly mentions", func(t *testing.T) {
		i, m := getInstance(t)
		c := documents.Comment{
			ID: types.NewIDV7Random(), Thread: types.NewIDV7Random(), Body: body,
			Author: types.NewNullIDV7FromIDV7(&author),
		}
		m.write.ExpectBegin()
		// The body before the edit.
		expectCommentBody(m, body, 1, mention("member", before))
		m.write.ExpectQuery("-- name: SelectDocumentByIDForUpdate").WithArgs(body).
			WillReturnRows(m.write.NewRows(documentRowColumns).AddRow(docRow{
				ID: body, Workspace: ws, Profile: repository.DocumentProfileComment,
			}.values()...))
		expectCommentBody(m, body, 1, mention("member", before))
		rowID := expectCommentBlock(m, body, ws, nil, []types.IDV7{before, bot, author})
		expectVersionRows(m, body, 2, &captureArg{}, rowID)
		m.write.ExpectQuery("-- name: SelectActiveMembersAmong").WithArgs(ws, []types.IDV7{bot, author}).
			WillReturnRows(userRows())
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
			mock.AnythingOfType("*messages.DocumentVersionCreated"), mock.Anything).
			Return(types.NewIDV7Random(), nil).Once()
		expectLive(m, documents.EventVersionCreated)
		m.write.ExpectExec("-- name: DeleteCommentPreviousVersions").WithArgs(body).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.write.ExpectExec("-- name: MarkCommentEdited").WithArgs(c.ID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectLive(m, documents.EventCommentsChanged)
		m.write.ExpectCommit()

		err := i.EditComment(t.Context(), ws, c, mentionBlocks(t,
			mention("member", before), `{"type":"text","text":" ask "}`, mention("member", bot),
			mention("member", author)), &author)
		require.NoError(t, err)

		changes := mentionChanges(m)
		require.Len(t, changes, 1)
		change := changes[0]
		assert.Equal(t, ws, change.Workspace)
		assert.Equal(t, &author, change.Actor)
		assert.Equal(t, []types.IDV7{bot}, change.Users, "those mentioned before, and the author, are left out")
		data, ok := change.Data.(integrationevents.Mention)
		require.True(t, ok)
		assert.Equal(t, integrationevents.MentionInPageComment, data.Where)
		assert.Equal(t, "<@"+before.String()+"> ask <@"+bot.String()+"><@"+author.String()+">", data.Text)
		assert.Equal(t, []types.IDV7{before, bot, author}, data.Mentions)
		assert.Equal(t, &c.Thread, data.Thread)
		assert.Equal(t, &c.ID, data.Comment)
	})

	t.Run("an edit mentioning only groups tells nothing", func(t *testing.T) {
		i, m := getInstance(t)
		group := types.NewIDV7Random()
		c := documents.Comment{ID: types.NewIDV7Random(), Thread: types.NewIDV7Random(), Body: body}
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectDocumentByIDForUpdate").WithArgs(body).
			WillReturnRows(m.write.NewRows(documentRowColumns).AddRow(docRow{
				ID: body, Workspace: ws, Profile: repository.DocumentProfileComment,
			}.values()...))
		expectCommentBody(m, body, 1, `{"type":"text","text":"x"}`)
		rowID := expectCommentBlock(m, body, ws, []types.IDV7{group}, nil)
		expectVersionRows(m, body, 2, &captureArg{}, rowID)
		m.wsSettings.On("Int", mock.Anything, ws, documents.WorkspaceGroupMentionMax).Return(int64(0), nil).Maybe()
		m.write.ExpectQuery("-- name: SelectActiveGroupMembers").WithArgs(ws, group).WillReturnRows(userRows())
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
			mock.AnythingOfType("*messages.DocumentVersionCreated"), mock.Anything).
			Return(types.NewIDV7Random(), nil).Once()
		expectLive(m, documents.EventVersionCreated)
		m.write.ExpectExec("-- name: DeleteCommentPreviousVersions").WithArgs(body).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.write.ExpectExec("-- name: MarkCommentEdited").WithArgs(c.ID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectLive(m, documents.EventCommentsChanged)
		m.write.ExpectCommit()

		require.NoError(t, i.EditComment(t.Context(), ws, c, mentionBlocks(t, mention("group", group)), nil))
		assert.Empty(t, mentionChanges(m))
	})
}
