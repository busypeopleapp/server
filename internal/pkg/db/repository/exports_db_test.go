package repository_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

const exportsMigration = "20261208104634_add_workspaces_exports.sql"

func TestExports_archive_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, exportsMigration)
	s := seed{t, tx}
	q := repository.New(tx)
	ctx := t.Context()

	me, other := s.user(), s.user()
	ws, elsewhere := s.workspace(me, other), s.workspace(me)
	s.exec(`INSERT INTO users_names ("user", workspace, first_name) VALUES ($1, $2, 'Me'), ($1, $3, 'Elsewhere')`,
		me, ws, elsewhere)
	storage := types.NewIDV7Random()
	s.exec(`INSERT INTO storages (id, name, type) VALUES ($1, $2, 'local')`, storage, storage.String())
	file := func(w, uploader types.IDV7, status string) types.IDV7 {
		id := types.NewIDV7Random()
		s.exec(`INSERT INTO files (id, workspace, storage, uploader, name, mime_type, path, status, uploaded_at)
			VALUES ($1, $2, $3, $4, 'f.txt', 'text/plain', $5, $6, NOW())`, id, w, storage, uploader, id.String(), status)
		return id
	}

	// Chats: a channel with my message (an attachment), someone's message
	// I reacted to, my vote on their poll; a private chat with my
	// encrypted message.
	channel, private := types.NewIDV7Random(), types.NewIDV7Random()
	s.exec(`INSERT INTO chats (workspace, id, kind, visibility, name) VALUES ($1, $2, 'channel', 'public', 'general')`,
		ws, channel)
	s.exec(`INSERT INTO chats (workspace, id, kind, visibility, name, mls_epoch)
		VALUES ($1, $2, 'group', 'private', 'secret', 0)`, ws, private)
	s.exec(`INSERT INTO chats_members (workspace, chat, "user") VALUES ($1, $2, $3), ($1, $2, $4), ($1, $5, $3)`,
		ws, channel, me, other, private)
	message := func(c, author types.IDV7, seq int, kind string, body any, ciphertext []byte) types.IDV7 {
		id := types.NewIDV7Random()
		var epoch any
		if ciphertext != nil {
			epoch = 0
		}
		s.exec(
			`INSERT INTO chats_messages (workspace, id, chat, seq, author, kind, body, ciphertext, epoch, mls_generation)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)`,
			ws,
			id,
			c,
			seq,
			author,
			kind,
			body,
			ciphertext,
			epoch,
		)
		return id
	}
	mine := message(channel, me, 1, "text", "hello", nil)
	theirs := message(channel, other, 2, "text", "not mine", nil)
	poll := message(channel, other, 3, "poll", nil, nil)
	message(channel, me, 4, "system", "joined", nil)
	encrypted := message(private, me, 1, "encrypted", nil, []byte("ciphertext"))
	attached := file(ws, me, "ready")
	s.exec(`UPDATE files SET chat = $2, chat_message = $3 WHERE id = $1`, attached, channel, mine)
	s.exec(`INSERT INTO chats_messages_files (workspace, message, file, position) VALUES ($1, $2, $3, 0)`,
		ws, mine, attached)
	s.exec(
		`INSERT INTO chats_messages_reactions (workspace, message, "user", emoji) VALUES ($1, $2, $3, 'x'), ($1, $4, $5, 'y')`,
		ws,
		theirs,
		me,
		mine,
		other,
	)
	s.exec(
		`INSERT INTO chats_polls (workspace, message, chat, options) VALUES ($1, $2, $3, '{yes,no}')`,
		ws,
		poll,
		channel,
	)
	s.exec(`INSERT INTO chats_polls_votes (workspace, message, "user", option) VALUES ($1, $2, $3, 1), ($1, $2, $4, 0)`,
		ws, poll, me, other)

	// Pages: one I created, one I own, someone else's.
	page := func(name string, createdBy types.IDV7, owners ...types.IDV7) types.IDV7 {
		id := types.NewIDV7Random()
		s.exec(`INSERT INTO documents (id, name, workspace, profile, created_by) VALUES ($1, $2, $3, 'page', $4)`,
			id, name, ws, createdBy)
		for _, o := range owners {
			s.exec(`INSERT INTO documents_owners (document, "user") VALUES ($1, $2)`, id, o)
		}
		return id
	}
	created, owned := page("Created", me), page("Owned", other, me)
	page("Theirs", other, other)

	// Comments: mine on my page, with a body of two blocks; someone's.
	thread := types.NewIDV7Random()
	s.exec(`INSERT INTO documents_threads (id, workspace, document, quote) VALUES ($1, $2, $3, 'quoted')`,
		thread, ws, created)
	comment := func(author types.IDV7, texts ...string) types.IDV7 {
		id, body, version := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		s.exec(`INSERT INTO documents (id, name, workspace, profile) VALUES ($1, 'comment', $2, 'comment')`, body, ws)
		s.exec(
			`INSERT INTO documents_comments (id, thread, body, author) VALUES ($1, $2, $3, $4)`,
			id,
			thread,
			body,
			author,
		)
		s.exec(`INSERT INTO documents_versions (id, document, version, diff) VALUES ($1, $2, 1, '{}')`, version, body)
		for n, text := range texts {
			block := types.NewIDV7Random()
			s.exec(
				`INSERT INTO documents_blocks (id, block_type, content, text_content) VALUES ($1, 'paragraph', '{}', $2)`,
				block,
				text,
			)
			s.exec(
				`INSERT INTO documents_versions_blocks (document_version, block_id, block_order) VALUES ($1, $2, $3)`,
				version,
				block,
				n,
			)
		}
		return id
	}
	myComment := comment(me, "first", "second")
	comment(other, "not mine")

	// Tasks: assigned to me, created by me, someone else's.
	project := s.project(ws, "Release", false, me, other)
	task := func(n int, assignee, createdBy any) types.IDV7 {
		id := types.NewIDV7Random()
		s.exec(`INSERT INTO tasks (id, project, workspace, number, name, position, assignee, created_by)
			VALUES ($1, $2, $3, $4, 'T', $5, $6, $7)`, id, project, ws, n, n, assignee, createdBy)
		return id
	}
	assigned, mineTask := task(1, me, other), task(2, nil, me)
	task(3, other, other)

	// Calendars: my personal event, my event in a shared calendar,
	// someone's event I answered.
	personal, team := types.NewIDV7Random(), types.NewIDV7Random()
	s.exec(`INSERT INTO calendars (workspace, id, kind, visibility, owner, is_default)
		VALUES ($1, $2, 'personal', 'private', $3, TRUE)`, ws, personal, me)
	s.exec(`INSERT INTO calendars (workspace, id, kind, visibility, name) VALUES ($1, $2, 'shared', 'public', 'Team')`,
		ws, team)
	event := func(c types.IDV7, title string, createdBy types.IDV7) types.IDV7 {
		id := types.NewIDV7Random()
		s.exec(
			`INSERT INTO calendars_events (workspace, id, calendar, uid, starts_at, ends_at, time_zone, title, created_by)
			VALUES ($1, $2, $3, $4, NOW(), NOW(), 'UTC', $5, $6)`,
			ws,
			id,
			c,
			id.String(),
			title,
			createdBy,
		)
		return id
	}
	event(personal, "mine", me)
	event(team, "my team event", me)
	invited := event(team, "their event", other)
	s.exec(`INSERT INTO calendars_attendees (workspace, event, "user", answer) VALUES ($1, $2, $3, 'accepted')`,
		ws, invited, me)

	// Activity, notifications, groups, settings, files.
	s.exec(`INSERT INTO projects_activities ("user", project, subject, subject_id, action)
		VALUES ($1, $2, 'task', $3, 'create'), ($4, $2, 'task', $3, 'update')`, me, project, mineTask, other)
	s.exec(`INSERT INTO notifications (workspace, "user", kind) VALUES ($1, $2, 'mine'), ($1, $3, 'theirs')`,
		ws, me, other)
	s.group(ws, "Design", me)
	s.exec(`INSERT INTO notifications_email_prefs (workspace, "user", mode) VALUES ($1, $2, 'off')`, ws, me)
	uploaded := file(ws, me, "ready")
	file(ws, me, "pending")
	file(ws, other, "ready")
	file(elsewhere, me, "ready")

	w, u := ws, me
	decode := func(raw []byte) map[string]any {
		var out map[string]any
		require.NoError(t, json.Unmarshal(raw, &out))
		return out
	}

	profile, err := q.SelectExportProfile(ctx, &repository.SelectExportProfileParams{Workspace: w, UserID: u})
	require.NoError(t, err)
	p := decode(profile)
	assert.NotNil(t, p["membership"])
	names, _ := p["names"].([]any)
	require.Len(t, names, 1, "the other workspace's names are left out")
	assert.Equal(t, "Me", names[0].(map[string]any)["first_name"])

	groups, err := q.SelectExportGroups(ctx, &repository.SelectExportGroupsParams{Workspace: w, UserID: u})
	require.NoError(t, err)
	require.Len(t, groups, 1)
	projects, err := q.SelectExportProjects(ctx, &repository.SelectExportProjectsParams{Workspace: w, UserID: u})
	require.NoError(t, err)
	require.Len(t, projects, 1)
	chats, err := q.SelectExportChats(ctx, &repository.SelectExportChatsParams{Workspace: w, UserID: u})
	require.NoError(t, err)
	require.Len(t, chats, 2)

	messages, err := q.SelectExportMessages(ctx, &repository.SelectExportMessagesParams{
		Workspace: w, UserID: u, After: types.IDV7{}, MaxRows: 10,
	})
	require.NoError(t, err)
	require.Len(t, messages, 2, "mine, system ones left out")
	byID := map[types.IDV7]map[string]any{}
	for _, m := range messages {
		byID[m.ID] = decode(m.Item)
	}
	assert.Equal(t, "hello", byID[mine]["text"])
	assert.Len(t, byID[mine]["attachments"], 1)
	assert.Equal(t, true, byID[encrypted]["encrypted"])
	assert.Nil(t, byID[encrypted]["text"])
	page2, err := q.SelectExportMessages(ctx, &repository.SelectExportMessagesParams{
		Workspace: w, UserID: u, After: messages[0].ID, MaxRows: 10,
	})
	require.NoError(t, err)
	assert.Len(t, page2, 1, "the next page starts after the id")

	reactions, err := q.SelectExportReactions(ctx, &repository.SelectExportReactionsParams{Workspace: w, UserID: u})
	require.NoError(t, err)
	require.Len(t, reactions, 1)
	votes, err := q.SelectExportVotes(ctx, &repository.SelectExportVotesParams{Workspace: w, UserID: u})
	require.NoError(t, err)
	require.Len(t, votes, 1)
	assert.Equal(t, "no", decode(votes[0])["answer"])

	comments, err := q.SelectExportComments(ctx, &repository.SelectExportCommentsParams{
		Workspace: w, UserID: u, After: types.IDV7{}, MaxRows: 10,
	})
	require.NoError(t, err)
	require.Len(t, comments, 1)
	assert.Equal(t, myComment, comments[0].ID)
	c := decode(comments[0].Item)
	assert.Equal(t, "first\nsecond", c["text"])
	assert.Equal(t, "quoted", c["quote"])

	pages, err := q.SelectExportPages(ctx, &repository.SelectExportPagesParams{
		Workspace: w, UserID: u, After: types.IDV7{}, MaxRows: 10,
	})
	require.NoError(t, err)
	pageIDs := map[types.IDV7]*repository.SelectExportPagesRow{}
	for _, row := range pages {
		pageIDs[row.ID] = row
	}
	require.Len(t, pageIDs, 2)
	assert.True(t, pageIDs[created].Created)
	assert.True(t, pageIDs[owned].Owned)
	assert.False(t, pageIDs[owned].Created)

	tasks, err := q.SelectExportTasks(ctx, &repository.SelectExportTasksParams{
		Workspace: w, UserID: u, After: types.IDV7{}, MaxRows: 10,
	})
	require.NoError(t, err)
	taskIDs := []types.IDV7{}
	for _, row := range tasks {
		taskIDs = append(taskIDs, row.ID)
	}
	assert.ElementsMatch(t, []types.IDV7{assigned, mineTask}, taskIDs)

	events, err := q.SelectExportEvents(ctx, &repository.SelectExportEventsParams{
		Workspace: w, UserID: u, After: types.IDV7{}, MaxRows: 10,
	})
	require.NoError(t, err)
	assert.Len(t, events, 2)
	answers, err := q.SelectExportAttendance(ctx, &repository.SelectExportAttendanceParams{Workspace: w, UserID: u})
	require.NoError(t, err)
	require.Len(t, answers, 1)

	activity, err := q.SelectExportActivity(ctx, &repository.SelectExportActivityParams{
		Workspace: w, UserID: u, After: types.IDV7{}, MaxRows: 10,
	})
	require.NoError(t, err)
	assert.Len(t, activity, 1)
	notifications, err := q.SelectExportNotifications(ctx, &repository.SelectExportNotificationsParams{
		Workspace: w, UserID: u, After: types.IDV7{}, MaxRows: 10,
	})
	require.NoError(t, err)
	assert.Len(t, notifications, 1)

	settings, err := q.SelectExportSettings(ctx, &repository.SelectExportSettingsParams{Workspace: w, UserID: u})
	require.NoError(t, err)
	st := decode(settings)
	assert.Equal(t, "off", st["notifications_email"].(map[string]any)["mode"])
	assert.Len(t, st["chats"], 2)

	fileRows, err := q.SelectExportFiles(ctx, &repository.SelectExportFilesParams{
		Workspace: w, UserID: u, After: types.IDV7{}, MaxRows: 10,
	})
	require.NoError(t, err)
	fileIDs := []types.IDV7{}
	for _, row := range fileRows {
		fileIDs = append(fileIDs, row.ID)
	}
	assert.ElementsMatch(t, []types.IDV7{attached, uploaded}, fileIDs, "ready, mine, in the workspace")
}

func TestExports_queue_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, exportsMigration)
	s := seed{t, tx}
	q := repository.New(tx)
	ctx := t.Context()
	me, admin, stranger := s.user(), s.user(), s.user()
	ws := s.workspace(me)
	storage := types.NewIDV7Random()
	s.exec(`INSERT INTO storages (id, name, type) VALUES ($1, $2, 'local')`, storage, storage.String())

	check := func(user types.IDV7) *repository.SelectExportCheckRow {
		row, err := q.SelectExportCheck(ctx, &repository.SelectExportCheckParams{
			Workspace: ws, UserID: user, Since: time.Now().Add(-time.Hour),
		})
		require.NoError(t, err)
		return row
	}
	assert.False(t, check(stranger).Known)
	assert.Equal(t, &repository.SelectExportCheckRow{Known: true, Recent: 0}, check(me))

	e, err := q.InsertWorkspaceExport(ctx, &repository.InsertWorkspaceExportParams{
		Workspace: ws, WorkspaceName: "W", WorkspaceSlug: "w", UserID: me, RequestedBy: admin,
	})
	require.NoError(t, err)
	assert.Equal(t, repository.ExportStatusPending, e.Status)
	assert.Equal(t, int64(1), check(me).Recent)

	pending, err := q.SelectPendingWorkspaceExport(ctx, &repository.SelectPendingWorkspaceExportParams{
		Workspace: ws, UserID: me, RequestedBy: admin,
	})
	require.NoError(t, err)
	assert.Equal(t, e.ID, pending.ID)
	_, err = q.SelectPendingWorkspaceExport(ctx, &repository.SelectPendingWorkspaceExportParams{
		Workspace: ws, UserID: me, RequestedBy: me,
	})
	require.Error(t, err, "another requester's export is not theirs")

	for range 2 {
		failed, errFail := q.MarkWorkspaceExportAttemptFailed(ctx, &repository.MarkWorkspaceExportAttemptFailedParams{
			ID: e.ID, MaxAttempts: 3,
		})
		require.NoError(t, errFail)
		assert.Equal(t, repository.ExportStatusPending, failed.Status)
	}
	claim := func(path string) (*repository.ClaimWorkspaceExportRow, error) {
		return q.ClaimWorkspaceExport(ctx, &repository.ClaimWorkspaceExportParams{
			ID: e.ID, StorageID: storage, ObjectPath: path,
		})
	}
	claimed, err := claim("exports/old.zip")
	require.NoError(t, err)
	assert.False(t, claimed.Storage.Valid)
	assert.False(t, claimed.Path.Valid)
	claimed, err = claim("exports/x.zip")
	require.NoError(t, err)
	assert.Equal(t, storage, claimed.Storage.IDV7)
	assert.Equal(t, "exports/old.zip", claimed.Path.String, "where the previous attempt wrote")
	_, err = q.MarkWorkspaceExportReady(ctx, &repository.MarkWorkspaceExportReadyParams{
		ID: e.ID, StorageID: storage, ObjectPath: "exports/old.zip", SizeBytes: 41, ExpiresAt: time.Now(),
	})
	require.ErrorIs(t, err, pgx.ErrNoRows, "a later attempt claimed it")
	ready, err := q.MarkWorkspaceExportReady(ctx, &repository.MarkWorkspaceExportReadyParams{
		ID:         e.ID,
		StorageID:  storage,
		ObjectPath: "exports/x.zip",
		SizeBytes:  42,
		ExpiresAt:  time.Now().Add(-time.Minute),
	})
	require.NoError(t, err)
	assert.Equal(t, repository.ExportStatusReady, ready.Status)
	assert.Equal(t, int16(2), ready.Attempts)
	assert.Equal(t, "exports/x.zip", ready.Path.String)
	_, err = claim("exports/late.zip")
	require.ErrorIs(t, err, pgx.ErrNoRows, "not pending any more")

	list, err := q.SelectWorkspaceExportsByRequester(ctx, &repository.SelectWorkspaceExportsByRequesterParams{
		RequestedBy: admin, MaxRows: 10,
	})
	require.NoError(t, err)
	assert.Empty(t, list, "an expired archive is not listed")
	expired, err := q.SelectExpiredWorkspaceExports(ctx, &repository.SelectExpiredWorkspaceExportsParams{
		FailedBefore: time.Now().Add(-time.Hour), MaxRows: 1000,
	})
	require.NoError(t, err)
	found := false
	for _, row := range expired {
		found = found || row.ID == e.ID
	}
	assert.True(t, found)

	other, err := q.InsertWorkspaceExport(ctx, &repository.InsertWorkspaceExportParams{
		Workspace: ws, WorkspaceName: "W", WorkspaceSlug: "w", UserID: me, RequestedBy: me,
	})
	require.NoError(t, err)
	for range 3 {
		_, err = q.MarkWorkspaceExportAttemptFailed(ctx, &repository.MarkWorkspaceExportAttemptFailedParams{
			ID: other.ID, MaxAttempts: 3,
		})
		require.NoError(t, err)
	}
	got, err := q.SelectWorkspaceExport(ctx, other.ID)
	require.NoError(t, err)
	assert.Equal(t, repository.ExportStatusFailed, got.Status)
	assert.Equal(t, int64(1), check(me).Recent, "failed exports do not count")
	list, err = q.SelectWorkspaceExportsByRequester(ctx, &repository.SelectWorkspaceExportsByRequesterParams{
		RequestedBy: me, MaxRows: 10,
	})
	require.NoError(t, err)
	require.Len(t, list, 1)

	require.NoError(t, q.DeleteWorkspaceExport(ctx, e.ID))
	member, err := q.SelectExportActiveMember(
		ctx,
		&repository.SelectExportActiveMemberParams{Workspace: ws, UserID: me},
	)
	require.NoError(t, err)
	assert.True(t, member)
	s.exec(`DELETE FROM workspaces WHERE id = $1`, ws)
	got, err = q.SelectWorkspaceExport(ctx, other.ID)
	require.NoError(t, err)
	assert.False(t, got.Workspace.Valid, "the export outlives its workspace")
}
