package exports_test

import (
	"archive/zip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/exports"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_BuildOnce(t *testing.T) {
	ws := testhelpers.GetTestWorkspace(t)
	member := types.NewIDV7Random()
	storageID := types.NewIDV7Random()
	expectLock := func(m mocks, id types.IDV7, attempts int16) {
		m.write.ExpectBegin()
		m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("workspaces.exports").
			WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
		m.write.ExpectQuery("-- name: SelectPendingWorkspaceExports ").WithArgs(int32(5)).
			WillReturnRows(exportRows(exportRow{
				id: id, workspace: ws.ID(), user: member, requestedBy: member, status: "pending", attempts: attempts,
			}))
	}

	t.Run("builds the archive into the storage, marks it ready and tells the member", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		root := t.TempDir()
		page, file, emoji := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		var path string

		expectLock(m, id, 0)
		m.workspaces.On("Get", mock.Anything, ws.ID()).Return(ws, nil).Once()
		m.storage.On("DefaultDriver", mock.Anything).Return(storageID, localDriver(t, root), nil).Once()
		m.users.On("Get", mock.Anything, member).Return(testhelpers.GetTestUser(t, member), nil).Once()
		m.users.On("Get", mock.Anything, member, mock.Anything).Return(testhelpers.GetTestUser(t, member), nil).Once()
		m.write.ExpectQuery("-- name: ClaimWorkspaceExport ").WithArgs(storageID, pgxmock.AnyArg(), id).
			WillReturnRows(claimRows(nil, nil))
		expectArchive(m, ws.ID(), member, page, file, emoji)
		m.documents.On("LatestContent", mock.Anything, page).Return(json.RawMessage(
			`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Plan text"},`+
				`{"type":"customEmoji","attrs":{"shortcode":"party"}},{"type":"customEmoji","attrs":{"shortcode":"gone"}}]}]}`,
		), nil).Once()
		emojiFile := files.FromDB(&repository.File{
			ID: emoji, Workspace: ws.ID(), MimeType: "image/png", Status: repository.FileStatusReady, Emoji: true,
		})
		m.files.On("Get", mock.Anything, emoji).Return(emojiFile, nil).Once()
		m.files.On("GetContent", mock.Anything, emojiFile).Return(io.NopCloser(strings.NewReader("EMO")), nil).Once()
		m.files.On("GetContent", mock.Anything, mock.Anything).
			Return(io.NopCloser(strings.NewReader("file bytes")), nil).Once()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: MarkWorkspaceExportReady ").
			WithArgs(storageID, pgxmock.AnyArg(), testhelpers.PgxMockAnyTime{}, id, captured{&path}).
			WillReturnRows(exportRows(exportRow{
				id: id, workspace: ws.ID(), user: member, requestedBy: member, status: "ready",
				storage: types.NewNullIDV7FromIDV7(&storageID), path: new("p"), size: new(int64(1)),
				readyAt: &testNow, expiresAt: &testNow,
			}))
		m.write.ExpectQuery("-- name: SelectExportActiveMember ").WithArgs(ws.ID(), member).
			WillReturnRows(pgxmock.NewRows([]string{"member"}).AddRow(true))
		m.notifications.On("Notify", mock.Anything, mock.Anything, mock.MatchedBy(func(p notifications.NotifyParams) bool {
			return p.Kind == exports.NotificationReady && len(p.Users) == 1 && p.Users[0] == member
		})).
			Return([]types.IDV7{member}, nil).
			Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.mailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
			return msg.Template == "workspace_export_ready" && msg.Recipient == member && msg.Workspace.Valid
		}), mock.Anything).Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()
		m.write.ExpectCommit()

		n, err := i.BuildOnce(t.Context())
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		require.NoError(t, m.read.ExpectationsWereMet())
		require.NoError(t, m.write.ExpectationsWereMet())

		assert.True(t, strings.HasPrefix(path, "exports/"+ws.ID().String()+"/"+id.String()+"-"), path)
		archive := readArchive(t, filepath.Join(root, path))
		for _, name := range []string{
			"index.html", "README.txt", "profile.json", "groups.json", "projects.json", "messages.json",
			"comments.json", "pages.json", "tasks.json", "calendar.json", "activity.json", "notifications.json",
			"settings.json", "emoji.json",
		} {
			assert.Contains(t, archive, name)
		}
		assert.Equal(t, "file bytes", archive["files/"+file.String()+"-report_v1.txt"], "a name made safe")
		assert.Contains(t, archive["pages/"+page.String()+"-Plan.html"], "Plan text")
		assert.Contains(t, archive["pages/"+page.String()+"-Plan.html"],
			`<img class="emoji" alt=":party:" title=":party:" src="data:image/png;base64,RU1P">:gone:`)
		var msgs map[string][]map[string]any
		require.NoError(t, json.Unmarshal([]byte(archive["messages.json"]), &msgs))
		assert.Len(t, msgs["messages"], 2)
		assert.Empty(t, msgs["votes"])
		var added map[string][]map[string]any
		require.NoError(t, json.Unmarshal([]byte(archive["emoji.json"]), &added))
		require.Len(t, added["emoji"], 1)
		assert.Equal(t, "party", added["emoji"][0]["shortcode"])
		assert.Contains(t, archive["README.txt"], "messages.json")
		assert.Contains(t, archive["index.html"], `href="files/"`)
	})

	t.Run("a failed build counts an attempt, the export stays pending", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()

		expectLock(m, id, 0)
		m.workspaces.On("Get", mock.Anything, ws.ID()).Return(ws, nil).Once()
		m.storage.On("DefaultDriver", mock.Anything).Return(types.IDV7{}, nil, storage.ErrNoDefaultStorage).Once()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: MarkWorkspaceExportAttemptFailed ").WithArgs(int32(3), id).
			WillReturnRows(exportRows(exportRow{
				id: id, workspace: ws.ID(), user: member, requestedBy: member, status: "pending", attempts: 1,
			}))
		m.write.ExpectCommit()
		m.write.ExpectCommit()

		n, err := i.BuildOnce(t.Context())
		require.NoError(t, err)
		assert.Zero(t, n)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("the last failed attempt fails the export and tells the requester", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()

		expectLock(m, id, 2)
		m.workspaces.On("Get", mock.Anything, ws.ID()).Return(ws, nil).Once()
		m.storage.On("DefaultDriver", mock.Anything).Return(types.IDV7{}, nil, storage.ErrNoDefaultStorage).Once()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: MarkWorkspaceExportAttemptFailed ").WithArgs(int32(3), id).
			WillReturnRows(exportRows(exportRow{
				id: id, workspace: ws.ID(), user: member, requestedBy: member, status: "failed", attempts: 3,
			}))
		m.write.ExpectQuery("-- name: SelectExportActiveMember ").WithArgs(ws.ID(), member).
			WillReturnRows(pgxmock.NewRows([]string{"member"}).AddRow(false))
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.users.On("Get", mock.Anything, member, mock.Anything).Return(testhelpers.GetTestUser(t, member), nil).Once()
		m.mailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
			return msg.Template == "workspace_export_failed" && !msg.Workspace.Valid
		}), mock.Anything).Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()
		m.write.ExpectCommit()

		n, err := i.BuildOnce(t.Context())
		require.NoError(t, err)
		assert.Zero(t, n)
		require.NoError(t, m.write.ExpectationsWereMet())
	})
}

func Test_Instance_CleanupOnce(t *testing.T) {
	i, m := getInstance(t)
	ws, user, storageID := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	expired, failed, unavailable := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	otherStorage := types.NewIDV7Random()
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "exports"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(root, "exports", "old.zip"), []byte("x"), 0o600))

	m.write.ExpectBegin()
	m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("workspaces.exports.cleanup").
		WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
	m.write.ExpectQuery("-- name: SelectExpiredWorkspaceExports ").WithArgs(testhelpers.PgxMockAnyTime{}, int32(100)).
		WillReturnRows(exportRows(
			exportRow{id: expired, workspace: ws, user: user, requestedBy: user, status: "ready",
				storage: types.NewNullIDV7FromIDV7(&storageID), path: new("exports/old.zip"),
				readyAt: &testNow, expiresAt: &testNow},
			exportRow{id: failed, workspace: ws, user: user, requestedBy: user, status: "failed"},
			exportRow{id: unavailable, workspace: ws, user: user, requestedBy: user, status: "ready",
				storage: types.NewNullIDV7FromIDV7(&otherStorage), path: new("exports/gone.zip"),
				readyAt: &testNow, expiresAt: &testNow},
		))
	m.storage.On("Driver", storageID).Return(localDriver(t, root), nil).Once()
	m.write.ExpectExec("-- name: DeleteWorkspaceExport ").
		WithArgs(expired).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	m.write.ExpectExec("-- name: DeleteWorkspaceExport ").
		WithArgs(failed).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	m.storage.On("Driver", otherStorage).Return(nil, storage.ErrStorageUnavailable).Once()
	m.write.ExpectCommit()

	n, err := i.CleanupOnce(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 2, n, "an archive whose storage is unavailable waits")
	assert.NoFileExists(t, filepath.Join(root, "exports", "old.zip"))
	require.NoError(t, m.write.ExpectationsWereMet())
}

// expectArchive expects the queries of an archive: a page, a file, two
// messages, an item in each other list.
func expectArchive(m mocks, ws, user, page, file, emoji types.IDV7) {
	item := func(v string) *pgxmock.Rows { return pgxmock.NewRows([]string{"item"}).AddRow([]byte(v)) }
	paged := func(ids ...types.IDV7) *pgxmock.Rows {
		rows := pgxmock.NewRows([]string{"id", "item"})
		for _, id := range ids {
			rows.AddRow(id, []byte(`{"id":"`+id.String()+`"}`))
		}
		return rows
	}
	zero := types.IDV7{}
	m.read.ExpectQuery("-- name: SelectExportProfile ").
		WithArgs(ws, user).
		WillReturnRows(item(`{"account":{"email":"a@b.c"}}`))
	m.read.ExpectQuery("-- name: SelectExportGroups ").WithArgs(ws, user).WillReturnRows(item(`{"name":"Design"}`))
	m.read.ExpectQuery("-- name: SelectExportProjects ").WithArgs(ws, user).WillReturnRows(item(`{"name":"Release"}`))
	m.read.ExpectQuery("-- name: SelectExportChats ").WithArgs(ws, user).WillReturnRows(item(`{"name":"general"}`))
	m.read.ExpectQuery("-- name: SelectExportMessages ").WithArgs(ws, user, zero, int32(500)).
		WillReturnRows(paged(types.NewIDV7Random(), types.NewIDV7Random()))
	m.read.ExpectQuery("-- name: SelectExportReactions ").WithArgs(ws, user).WillReturnRows(item(`{"emoji":"x"}`))
	m.read.ExpectQuery("-- name: SelectExportVotes ").
		WithArgs(ws, user).
		WillReturnRows(pgxmock.NewRows([]string{"item"}))
	m.read.ExpectQuery("-- name: SelectExportComments ").WithArgs(ws, user, zero, int32(500)).WillReturnRows(paged())
	m.read.ExpectQuery("-- name: SelectExportPages ").WithArgs(user, ws, zero, int32(500)).
		WillReturnRows(pgxmock.NewRows([]string{"id", "name", "created_at", "updated_at", "trashed_at", "created", "owned"}).
			AddRow(page, "Plan", testNow, testNow, nil, true, false))
	m.read.ExpectQuery("-- name: SelectWorkspaceEmojis ").WithArgs(ws).
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "workspace", "shortcode", "file", "created_by", "created_at", "deleted_at", "deleted_by",
		}).AddRow(types.NewIDV7Random(), ws, "party", types.NewNullIDV7FromIDV7(&emoji), types.NullIDV7{}, testNow,
			pgtype.Timestamptz{}, types.NullIDV7{}))
	m.read.ExpectQuery("-- name: SelectExportTasks ").
		WithArgs(user, ws, zero, int32(500)).
		WillReturnRows(paged(types.NewIDV7Random()))
	m.read.ExpectQuery("-- name: SelectExportEvents ").WithArgs(user, ws, zero, int32(500)).WillReturnRows(paged())
	m.read.ExpectQuery("-- name: SelectExportAttendance ").
		WithArgs(ws, user).
		WillReturnRows(pgxmock.NewRows([]string{"item"}))
	m.read.ExpectQuery("-- name: SelectExportActivity ").WithArgs(ws, user, zero, int32(500)).WillReturnRows(paged())
	m.read.ExpectQuery("-- name: SelectExportNotifications ").
		WithArgs(ws, user, zero, int32(500)).
		WillReturnRows(paged())
	m.read.ExpectQuery("-- name: SelectExportSettings ").WithArgs(ws, user).WillReturnRows(item(`{"chats":[]}`))
	m.read.ExpectQuery("-- name: SelectExportEmoji ").
		WithArgs(ws, user).
		WillReturnRows(item(`{"shortcode":"party","file":null,"added_at":"2026-12-01T00:00:00Z","deleted_at":null}`))
	m.read.ExpectQuery("-- name: SelectExportFiles ").WithArgs(ws, user, zero, int32(500)).
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "workspace", "storage", "uploader", "status", "name", "mime_type", "declared_bytes", "size_bytes",
			"path", "content_hash", "created_at", "uploaded_at", "width", "height", "chat", "chat_message",
			"background", "profile_picture", "emoji", "removed_at",
		}).AddRow(file, ws, types.NewIDV7Random(), types.NewNullIDV7FromIDV7(&user), repository.FileStatusReady,
			"report/v1.txt", "text/plain", int64(10), int64(10), "p", []byte(nil), testNow, testNow, nil, nil,
			types.NullIDV7{}, types.NullIDV7{}, false, false, false, nil))
}

// readArchive returns the files of a ZIP archive, by path.
func readArchive(t *testing.T, path string) map[string]string {
	t.Helper()
	r, err := zip.OpenReader(path)
	require.NoError(t, err)
	defer func() { _ = r.Close() }()
	out := map[string]string{}
	for _, f := range r.File {
		rc, errOpen := f.Open()
		require.NoError(t, errOpen)
		data, errRead := io.ReadAll(rc)
		require.NoError(t, errRead)
		_ = rc.Close()
		out[f.Name] = string(data)
	}
	return out
}
