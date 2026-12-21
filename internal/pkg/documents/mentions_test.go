package documents_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/types"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// mention is a mention node of a member or a group.
func mention(kind string, id types.IDV7) string {
	return `{"type":"mention","attrs":{"kind":"` + kind + `","id":"` + id.String() + `"}}`
}

// mentionBlocks is a page of one paragraph holding mentions.
func mentionBlocks(t *testing.T, mentions ...string) []documents.NewBlock {
	t.Helper()
	return blocksOf(t, `{"type":"doc","content":[{"type":"paragraph","content":[`+
		strings.Join(mentions, ",")+`]}]}`)
}

// expectMentionedBlock expects the references and the paragraph of a
// version mentioning members and groups; returns the block's row id.
func expectMentionedBlock(m mocks, docID, wsID types.IDV7, groups, members []types.IDV7) types.IDV7 {
	m.write.ExpectExec("-- name: DeleteStaleTodoTaskLinks").WithArgs(docID, []types.IDV7(nil)).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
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
			[]byte(
				`{}`,
			), pgtype.Text{}, types.NullIDV7{}, time.Now(), time.Now(), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}),
		)
	return rowID
}

// userRows are rows of users.
func userRows(users ...types.IDV7) *pgxmock.Rows {
	rows := pgxmock.NewRows([]string{"user"})
	for _, u := range users {
		rows.AddRow(u)
	}
	return rows
}

func Test_Instance_CreateVersion_Mentions(t *testing.T) {
	docID, wsID, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	admin, outsider, teammate, group := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	errStop := errors.New("stop")

	t.Run("notifies the mentioned members who see the page, groups expanded, but the actor", func(t *testing.T) {
		i, m := getInstance(t)
		expectFileBlockPrelude(t, m, docID, wsID)
		rowID := expectMentionedBlock(m, docID, wsID,
			[]types.IDV7{group}, []types.IDV7{admin, outsider, actor})
		expectVersionRows(m, docID, 1, &captureArg{}, rowID)
		m.wsSettings.On("Int", mock.Anything, wsID, documents.WorkspaceGroupMentionMax).Return(int64(2), nil).Once()
		m.write.ExpectQuery("-- name: SelectActiveMembersAmong").
			WithArgs(wsID, []types.IDV7{admin, outsider, actor}).
			WillReturnRows(userRows(admin, outsider, actor))
		m.write.ExpectQuery("-- name: SelectActiveGroupMembers").WithArgs(wsID, group).
			WillReturnRows(userRows(admin, teammate))
		w := wsMocks.NewWorkspace(t)
		m.workspaces.On("Get", mock.Anything, wsID, mock.Anything).Return(w, nil)
		w.On("IsAdmin", mock.Anything, admin, mock.Anything).Return(true, nil).Once()
		w.On("IsAdmin", mock.Anything, teammate, mock.Anything).Return(true, nil).Once()
		// The outsider has no access to the page: not notified.
		w.On("IsAdmin", mock.Anything, outsider, mock.Anything).Return(false, nil).Once()
		expectLoad(m.write, wsID, outsider, viewerState{})
		m.write.ExpectQuery("-- name: SelectOwnedDocuments").WithArgs(outsider, []types.IDV7{docID}).
			WillReturnRows(pgxmock.NewRows([]string{"document"}))
		m.write.ExpectQuery("-- name: SelectDocumentsAccessEntries").WithArgs([]types.IDV7{docID}).
			WillReturnRows(pgxmock.NewRows(aclColumns))
		m.notifs.On("Notify", mock.Anything, mock.Anything, mock.MatchedBy(func(p notifications.NotifyParams) bool {
			var data map[string]any
			_ = json.Unmarshal(p.Data, &data)
			return assert.Equal(t, []types.IDV7{admin, teammate}, p.Users) &&
				assert.Equal(t, documents.NotificationMention, p.Kind) &&
				assert.Equal(t, "document.mention:"+docID.String()+":1", p.Key) &&
				assert.Equal(t, rowID.String(), data["block"]) &&
				assert.Equal(t, &actor, p.Actor)
		})).Return(nil, errStop).Once()
		m.write.ExpectRollback()

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Actor:    &actor,
			Blocks: mentionBlocks(t, mention("member", admin), mention("member", outsider),
				mention("member", actor), mention("group", group)),
		})
		require.ErrorIs(t, err, errStop)
	})

	t.Run("mentions already made, and groups too large, notify no one", func(t *testing.T) {
		i, m := getInstance(t)
		prevVerID := types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectDocumentByIDForUpdate").WithArgs(docID).
			WillReturnRows(m.write.NewRows(documentRowColumns).
				AddRow(docRow{ID: docID, Workspace: wsID, Name: "Spec"}.values()...))
		m.write.ExpectQuery("-- name: SelectMaxDocumentVersion").WithArgs(docID).
			WillReturnRows(m.write.NewRows([]string{"max_version"}).AddRow(int32(1)))
		m.write.ExpectQuery("-- name: SelectDocumentVersionByNumber").WithArgs(docID, int32(1)).
			WillReturnRows(m.write.NewRows(versionRowColumns).
				AddRow(prevVerID, docID, int32(1), []byte(`{}`), time.Now(), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}),
			)
		m.write.ExpectQuery("-- name: SelectDocumentVersionBlocks").WithArgs(prevVerID).
			WillReturnRows(m.write.NewRows(versionBlockJoinColumns).AddRow(types.NewIDV7Random(),
				repository.DocumentBlockTypeParagraph,
				[]byte(`{"type":"paragraph","content":[`+mention("member", admin)+`]}`),
				pgtype.Text{}, types.NullIDV7{}, time.Now(), time.Now(), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, int32(0)),
			)
		rowID := expectMentionedBlock(m, docID, wsID, []types.IDV7{group}, []types.IDV7{admin})
		expectVersionRows(m, docID, 2, &captureArg{}, rowID)
		m.wsSettings.On("Int", mock.Anything, wsID, documents.WorkspaceGroupMentionMax).Return(int64(1), nil).Once()
		m.write.ExpectQuery("-- name: SelectActiveGroupMembers").WithArgs(wsID, group).
			WillReturnRows(userRows(admin, teammate))
		expectVersionDone(m)

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks:   mentionBlocks(t, mention("member", admin), mention("group", group)),
		})
		require.NoError(t, err)
	})
}

func Test_Instance_DescribeMention(t *testing.T) {
	docID := types.NewIDV7Random()
	i, m := getInstance(t)
	m.read.ExpectQuery("-- name: SelectDocumentByID").WithArgs(docID).
		WillReturnRows(m.read.NewRows(documentRowColumns).AddRow(docRow{ID: docID, Name: "Specs"}.values()...))
	data, err := json.Marshal(map[string]any{"document": docID, "version": 1, "block": types.NewIDV7Random()})
	require.NoError(t, err)

	line, ok := i.DescribeMention(t.Context(), nil, notifications.Notification{Data: data}, "Ada",
		i18n.DefaultLocale)
	require.True(t, ok)
	assert.Equal(t, "Ada mentioned you in Specs", line.Text)
	assert.Equal(t, "Specs", line.Subject)
	assert.Equal(t, mailing.ItemMention, line.Kind)
	assert.Equal(t, "Documents", line.Place)

	_, ok = i.DescribeMention(t.Context(), nil, notifications.Notification{Data: []byte(`{`)}, "Ada",
		i18n.DefaultLocale)
	assert.False(t, ok)
}
