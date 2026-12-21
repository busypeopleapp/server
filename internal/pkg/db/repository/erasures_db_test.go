package repository_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

const erasuresMigration = "20261208094714_add_workspaces_erasures.sql"

func TestErasures_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, erasuresMigration, "20261216103505_create_projects_favorites.sql",
		"20261221154206_add_created_by_to_documents_versions.sql")
	s := seed{t, tx}
	q := repository.New(tx)
	ctx := t.Context()

	me, other := s.user(), s.user()
	ws, kept := s.workspace(me, other), s.workspace(me, other)
	s.exec(
		`INSERT INTO users_names ("user", workspace, first_name) VALUES ($1, $2, 'Me'), ($1, $3, 'Me')`,
		me,
		ws,
		kept,
	)
	storage := types.NewIDV7Random()
	s.exec(`INSERT INTO storages (id, name, type) VALUES ($1, $2, 'local')`, storage, storage.String())
	file := func(w types.IDV7, uploader types.IDV7, chat, message any) types.IDV7 {
		id := types.NewIDV7Random()
		s.exec(
			`INSERT INTO files (id, workspace, storage, uploader, name, mime_type, path, chat, chat_message, status, uploaded_at)
			VALUES ($1, $2, $3, $4, 'f', 'text/plain', $7, $5, $6, 'ready', NOW())`,
			id,
			w,
			storage,
			uploader,
			chat,
			message,
			id.String(),
		)
		return id
	}

	// Chats: my message with a reply, an earlier version, a reaction, a
	// file and a pin; my poll; someone's message I reacted to and that
	// mentions me; the change log.
	chat, keptChat := types.NewIDV7Random(), types.NewIDV7Random()
	for _, c := range [][2]types.IDV7{{ws, chat}, {kept, keptChat}} {
		s.exec(
			`INSERT INTO chats (workspace, id, kind, visibility, name, created_by) VALUES ($1, $2, 'channel', 'public', 'general', $3)`,
			c[0],
			c[1],
			me,
		)
		s.exec(
			`INSERT INTO chats_members (workspace, chat, "user") VALUES ($1, $2, $3), ($1, $2, $4)`,
			c[0],
			c[1],
			me,
			other,
		)
	}
	message := func(w, c, author types.IDV7, seq int, kind string, root any, mentions []types.IDV7) types.IDV7 {
		id := types.NewIDV7Random()
		if mentions == nil {
			mentions = []types.IDV7{}
		}
		s.exec(`INSERT INTO chats_messages (workspace, id, chat, seq, author, kind, body, thread_root, mentions)
			VALUES ($1, $2, $3, $4, $5, $6, 'secret', $7, $8)`, w, id, c, seq, author, kind, root, mentions)
		return id
	}
	mine := message(ws, chat, me, 1, "text", nil, nil)
	reply := message(ws, chat, other, 2, "text", mine, []types.IDV7{me, other})
	theirs := message(ws, chat, other, 3, "text", nil, nil)
	poll := message(ws, chat, me, 4, "poll", nil, nil)
	keptMessage := message(kept, keptChat, me, 1, "text", nil, nil)
	s.exec(
		`INSERT INTO chats_messages_edits (workspace, message, version, body) VALUES ($1, $2, 1, 'older secret')`,
		ws,
		mine,
	)
	s.exec(`INSERT INTO chats_messages_reactions (workspace, message, "user", emoji)
		VALUES ($1, $2, $3, 'x'), ($1, $4, $5, 'y')`, ws, mine, other, theirs, me)
	attached := file(ws, me, chat, mine)
	s.exec(
		`INSERT INTO chats_messages_files (workspace, message, file, position) VALUES ($1, $2, $3, 0)`,
		ws,
		mine,
		attached,
	)
	s.exec(
		`INSERT INTO chats_pins (workspace, chat, message, pinned_by) VALUES ($1, $2, $3, $4)`,
		ws,
		chat,
		mine,
		other,
	)
	s.exec(`INSERT INTO chats_polls (workspace, message, chat, options) VALUES ($1, $2, $3, '{a,b}')`, ws, poll, chat)
	s.exec(`INSERT INTO chats_polls_votes (workspace, message, "user", option) VALUES ($1, $2, $3, 0)`, ws, poll, other)
	s.exec(`INSERT INTO chats_events (workspace, chat, seq, "type", "data", recipients) VALUES
		($1, $2, 1, 'message.created', jsonb_build_object('author', $3::TEXT, 'body', 'secret'), NULL),
		($1, $2, 2, 'message.created', jsonb_build_object('author', $4::TEXT), ARRAY[$3, $4]::UUID[])`,
		ws, chat, me, other)

	// Pages: one only I can open, one shared with someone, one open to
	// all with a block I wrote and a file I put in it.
	page := func(restricted bool, owners ...types.IDV7) types.IDV7 {
		id := types.NewIDV7Random()
		s.exec(`INSERT INTO documents (id, name, workspace, profile, restricted, created_by)
			VALUES ($1, 'p', $2, 'page', $3, $4)`, id, ws, restricted, me)
		for _, o := range owners {
			s.exec(`INSERT INTO documents_owners (document, "user") VALUES ($1, $2)`, id, o)
		}
		return id
	}
	private, shared, open := page(true, me), page(true, me, other), page(false)
	s.exec(`INSERT INTO documents_favorites (document, "user") VALUES ($1, $2)`, open, me)
	inPage := file(ws, me, nil, nil)
	version, block := types.NewIDV7Random(), types.NewIDV7Random()
	s.exec(
		`INSERT INTO documents_versions (id, document, version, diff, created_by) VALUES ($1, $2, 1, '{}', $3)`,
		version,
		open,
		me,
	)
	s.exec(
		`INSERT INTO documents_blocks (id, block_type, content, created_by) VALUES ($1, 'paragraph', '{}', $2)`,
		block,
		me,
	)
	s.exec(
		`INSERT INTO documents_versions_blocks (document_version, block_id, block_order) VALUES ($1, $2, 0)`,
		version,
		block,
	)
	s.exec(`INSERT INTO documents_blocks_files (block, file) VALUES ($1, $2)`, block, inPage)

	// Comments: mine and someone's on the open page, mine alone on a task;
	// my comment's body holds a file.
	project := s.project(ws, "Release", false, me, other)
	s.exec(`INSERT INTO projects_favorites (project, "user") VALUES ($1, $2), ($1, $3)`, project, me, other)
	task := types.NewIDV7Random()
	s.exec(`INSERT INTO tasks (id, project, workspace, number, name, position, assignee, created_by)
		VALUES ($1, $2, $3, 1, 'Ship it', 0, $4, $4)`, task, project, ws, me)
	thread := func(document, task any) types.IDV7 {
		id := types.NewIDV7Random()
		s.exec(`INSERT INTO documents_threads (id, workspace, document, task, created_by) VALUES ($1, $2, $3, $4, $5)`,
			id, ws, document, task, me)
		return id
	}
	comment := func(th, author types.IDV7) (types.IDV7, types.IDV7) {
		id, body := types.NewIDV7Random(), types.NewIDV7Random()
		s.exec(`INSERT INTO documents (id, name, workspace, profile) VALUES ($1, 'comment', $2, 'comment')`, body, ws)
		s.exec(
			`INSERT INTO documents_comments (id, thread, body, author) VALUES ($1, $2, $3, $4)`,
			id,
			th,
			body,
			author,
		)
		return id, body
	}
	pageThread, taskThread := thread(open, nil), thread(nil, task)
	myComment, myBody := comment(pageThread, me)
	theirComment, _ := comment(pageThread, other)
	comment(taskThread, me)
	s.exec(`INSERT INTO documents_comments_reactions (comment, "user", emoji) VALUES ($1, $2, 'x'), ($3, $4, 'y')`,
		myComment, other, theirComment, me)
	bodyVersion, bodyBlock := types.NewIDV7Random(), types.NewIDV7Random()
	inComment := file(ws, me, nil, nil)
	s.exec(`INSERT INTO documents_versions (id, document, version, diff) VALUES ($1, $2, 1, '{}')`, bodyVersion, myBody)
	s.exec(`INSERT INTO documents_blocks (id, block_type, content) VALUES ($1, 'paragraph', '{}')`, bodyBlock)
	s.exec(`INSERT INTO documents_versions_blocks (document_version, block_id, block_order) VALUES ($1, $2, 0)`,
		bodyVersion, bodyBlock)
	s.exec(`INSERT INTO documents_blocks_files (block, file) VALUES ($1, $2)`, bodyBlock, inComment)

	// Calendars, boards, activity, notifications.
	personal, team := types.NewIDV7Random(), types.NewIDV7Random()
	s.exec(`INSERT INTO calendars (workspace, id, kind, visibility, owner, is_default)
		VALUES ($1, $2, 'personal', 'private', $3, TRUE)`, ws, personal, me)
	s.exec(
		`INSERT INTO calendars (workspace, id, kind, visibility, name) VALUES ($1, $2, 'shared', 'public', 'Team')`,
		ws,
		team,
	)
	s.exec(`INSERT INTO calendars_events (workspace, calendar, uid, starts_at, ends_at, time_zone, title, created_by)
		VALUES ($1, $2, 'a', NOW(), NOW(), 'UTC', 'mine', $4), ($1, $3, 'b', NOW(), NOW(), 'UTC', 'team', $4)`,
		ws, personal, team, me)
	s.exec(`INSERT INTO projects_boards (project, owner, name, slug, shared, assignees)
		VALUES ($1, $2, 'mine', 'mine', FALSE, '{}'), ($1, $2, 'ours', 'ours', TRUE, ARRAY[$2, $3]::UUID[])`,
		project, me, other)
	s.exec(`INSERT INTO projects_activities ("user", project, subject, subject_id, action)
		VALUES ($1, $2, 'task', $3, 'create')`, me, project, task)
	s.exec(`INSERT INTO notifications (workspace, "user", kind, actor) VALUES ($1, $2, 'k', NULL), ($1, $3, 'k', $2)`,
		ws, me, other)

	files, err := q.SelectErasureFiles(ctx, &repository.SelectErasureFilesParams{Workspace: ws, UserID: me})
	require.NoError(t, err)
	assert.ElementsMatch(t, []types.IDV7{attached, inComment}, files)
	for _, f := range files {
		s.exec(`DELETE FROM files WHERE id = $1`, f)
	}

	changed := eraseAll(t, q, ws, me)
	assert.Positive(t, changed)

	count := func(sql string, args ...any) int64 {
		t.Helper()
		var n int64
		require.NoError(t, tx.QueryRow(ctx, sql, args...).Scan(&n), sql)
		return n
	}
	// Chats.
	var body *string
	var author *types.IDV7
	require.NoError(
		t,
		tx.QueryRow(ctx, `SELECT body, author FROM chats_messages WHERE workspace = $1 AND id = $2 AND deleted_at IS NOT NULL`,
			ws, mine).
			Scan(&body, &author),
	)
	assert.Nil(t, body)
	assert.Nil(t, author)
	assert.Zero(t, count(`SELECT COUNT(1) FROM chats_messages WHERE workspace = $1 AND author = $2`, ws, me))
	assert.Zero(t, count(`SELECT COUNT(1) FROM chats_messages_edits WHERE workspace = $1`, ws))
	assert.Zero(t, count(`SELECT COUNT(1) FROM chats_messages_reactions WHERE workspace = $1`, ws))
	assert.Zero(t, count(`SELECT COUNT(1) FROM chats_pins WHERE workspace = $1`, ws))
	assert.Zero(t, count(`SELECT COUNT(1) FROM chats_polls WHERE workspace = $1`, ws))
	assert.Zero(t, count(`SELECT COUNT(1) FROM chats_members WHERE workspace = $1 AND "user" = $2`, ws, me))
	assert.Equal(t, int64(1), count(`SELECT COUNT(1) FROM chats_messages WHERE workspace = $1 AND id = $2
		AND mentions = ARRAY[$3]::UUID[] AND body = 'secret'`, ws, reply, other))
	assert.Equal(t, int64(1), count(`SELECT COUNT(1) FROM chats_events WHERE workspace = $1`, ws))
	assert.Zero(t, count(`SELECT COUNT(1) FROM chats_events WHERE workspace = $1 AND $2 = ANY(recipients)`, ws, me))
	assert.Equal(t, int64(1), count(`SELECT COUNT(1) FROM chats WHERE workspace = $1 AND created_by IS NULL`, ws))
	// Pages and comments.
	assert.Zero(t, count(`SELECT COUNT(1) FROM documents WHERE id = $1`, private))
	assert.Equal(t, int64(1), count(`SELECT COUNT(1) FROM documents_owners WHERE document = $1`, shared))
	assert.Zero(t, count(`SELECT COUNT(1) FROM documents WHERE workspace = $1 AND created_by = $2`, ws, me))
	assert.Zero(t, count(`SELECT COUNT(1) FROM documents_favorites WHERE "user" = $1`, me))
	assert.Equal(
		t,
		int64(1),
		count(`SELECT COUNT(1) FROM documents_blocks WHERE id = $1 AND created_by IS NULL`, block),
	)
	assert.Equal(
		t,
		int64(1),
		count(`SELECT COUNT(1) FROM documents_versions WHERE id = $1 AND created_by IS NULL`, version),
	)
	assert.Equal(t, int64(1), count(`SELECT COUNT(1) FROM files WHERE id = $1 AND uploader IS NULL`, inPage))
	assert.Zero(t, count(`SELECT COUNT(1) FROM documents_threads WHERE id = $1`, taskThread))
	assert.Equal(t, int64(1), count(`SELECT COUNT(1) FROM documents_comments WHERE id = $1
		AND author IS NULL AND deleted_at IS NOT NULL`, myComment))
	assert.Zero(t, count(`SELECT COUNT(1) FROM documents_versions WHERE document = $1`, myBody))
	assert.Equal(t, int64(1), count(`SELECT COUNT(1) FROM documents_comments WHERE id = $1 AND deleted_at IS NULL`,
		theirComment))
	assert.Zero(t, count(`SELECT COUNT(1) FROM documents_comments_reactions`+
		` WHERE comment = ANY(ARRAY[$1, $2]::UUID[])`, myComment, theirComment))
	assert.Equal(t, int64(1), count(`SELECT COUNT(1) FROM documents_threads WHERE id = $1 AND created_by IS NULL`,
		pageThread))
	// Calendars, projects, membership.
	assert.Zero(t, count(`SELECT COUNT(1) FROM calendars WHERE workspace = $1 AND id = $2`, ws, personal))
	assert.Equal(
		t,
		int64(1),
		count(`SELECT COUNT(1) FROM calendars_events WHERE workspace = $1 AND created_by IS NULL`, ws),
	)
	assert.Equal(t, int64(1), count(`SELECT COUNT(1) FROM projects_boards WHERE project = $1`, project))
	assert.Equal(t, int64(1), count(`SELECT COUNT(1) FROM projects_boards WHERE project = $1
		AND owner IS NULL AND assignees = ARRAY[$2]::UUID[]`, project, other))
	assert.Equal(
		t,
		int64(1),
		count(`SELECT COUNT(1) FROM tasks WHERE id = $1 AND assignee IS NULL AND created_by IS NULL`, task),
	)
	assert.Equal(
		t,
		int64(1),
		count(`SELECT COUNT(1) FROM projects_activities WHERE project = $1 AND "user" IS NULL`, project),
	)
	assert.Zero(t, count(`SELECT COUNT(1) FROM users_projects WHERE project = $1 AND "user" = $2`, project, me))
	assert.Zero(t, count(`SELECT COUNT(1) FROM projects_favorites WHERE "user" = $1`, me))
	assert.Equal(t, int64(1), count(`SELECT COUNT(1) FROM projects_favorites WHERE "user" = $1`, other))
	assert.Zero(t, count(`SELECT COUNT(1) FROM notifications WHERE workspace = $1`, ws))
	assert.Zero(t, count(`SELECT COUNT(1) FROM users_workspaces WHERE workspace = $1 AND "user" = $2`, ws, me))
	assert.Zero(t, count(`SELECT COUNT(1) FROM users_names WHERE workspace = $1 AND "user" = $2`, ws, me))

	// The other workspace keeps everything.
	assert.Equal(t, int64(1), count(`SELECT COUNT(1) FROM chats_messages WHERE workspace = $1 AND id = $2
		AND author = $3 AND body = 'secret'`, kept, keptMessage, me))
	assert.Equal(
		t,
		int64(1),
		count(`SELECT COUNT(1) FROM users_workspaces WHERE workspace = $1 AND "user" = $2`, kept, me),
	)
	assert.Equal(t, int64(1), count(`SELECT COUNT(1) FROM users_names WHERE workspace = $1 AND "user" = $2`, kept, me))
	assert.Equal(t, int64(1), count(`SELECT COUNT(1) FROM chats WHERE workspace = $1 AND created_by = $2`, kept, me))

	// A second run finds nothing left.
	assert.Zero(t, eraseAll(t, q, ws, me))
}

func TestErasures_queue_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, erasuresMigration, "20261221154206_add_created_by_to_documents_versions.sql")
	s := seed{t, tx}
	q := repository.New(tx)
	ctx := t.Context()
	me, admin := s.user(), s.user()
	ws := s.workspace(me)

	params := &repository.InsertWorkspaceErasureParams{
		Workspace: ws, UserID: me, RequestedBy: types.NewNullIDV7FromIDV7(&admin),
	}
	require.NoError(t, q.InsertWorkspaceErasure(ctx, params))
	require.NoError(t, q.InsertWorkspaceErasure(ctx, params), "a second request is a no-op")
	rows, err := q.SelectWorkspaceErasures(ctx, 1000)
	require.NoError(t, err)
	var found *repository.WorkspacesErasure
	for _, r := range rows {
		if r.Workspace == ws {
			found = r
		}
	}
	require.NotNil(t, found)
	assert.Equal(t, me, found.User)
	assert.Equal(t, admin, found.RequestedBy.IDV7)

	require.NoError(
		t,
		q.DeleteWorkspaceErasure(ctx, &repository.DeleteWorkspaceErasureParams{Workspace: ws, UserID: me}),
	)
	var n int64
	require.NoError(t, tx.QueryRow(ctx, `SELECT COUNT(1) FROM workspaces_erasures WHERE workspace = $1`, ws).Scan(&n))
	assert.Zero(t, n)
}

// eraseAll runs the erasure queries in the order the erasures package runs
// them, and returns how many rows they changed.
func eraseAll(t *testing.T, q *repository.Queries, ws, user types.IDV7) int64 {
	t.Helper()
	ctx := context.Background()
	var total int64
	add := func(n int64, err error) {
		t.Helper()
		require.NoError(t, err)
		total += n
	}
	add(q.EraseChatEvents(ctx, &repository.EraseChatEventsParams{Workspace: ws, UserID: user}))
	add(q.EraseChatMessagesContents(ctx, &repository.EraseChatMessagesContentsParams{Workspace: ws, UserID: user}))
	add(q.EraseChatMessages(ctx, &repository.EraseChatMessagesParams{Workspace: ws, UserID: user}))
	add(q.EraseChatMessagesMentions(ctx, &repository.EraseChatMessagesMentionsParams{Workspace: ws, UserID: user}))
	add(q.EraseChatParticipation(ctx, &repository.EraseChatParticipationParams{Workspace: ws, UserID: user}))
	add(q.AnonymizeChats(ctx, &repository.AnonymizeChatsParams{Workspace: ws, UserID: user}))
	add(q.ErasePrivatePages(ctx, &repository.ErasePrivatePagesParams{Workspace: ws, UserID: user}))
	add(q.EraseTaskThreads(ctx, &repository.EraseTaskThreadsParams{Workspace: ws, UserID: user}))
	add(q.EraseCommentsBodies(ctx, &repository.EraseCommentsBodiesParams{Workspace: ws, UserID: user}))
	add(q.EraseComments(ctx, &repository.EraseCommentsParams{Workspace: ws, UserID: user}))
	add(q.EraseDocumentsPersonal(ctx, &repository.EraseDocumentsPersonalParams{Workspace: ws, UserID: user}))
	add(q.AnonymizeDocuments(ctx, &repository.AnonymizeDocumentsParams{Workspace: ws, UserID: user}))
	add(q.AnonymizeDocumentsBlocks(ctx, &repository.AnonymizeDocumentsBlocksParams{Workspace: ws, UserID: user}))
	add(q.AnonymizeDocumentsVersions(ctx, &repository.AnonymizeDocumentsVersionsParams{Workspace: ws, UserID: user}))
	add(q.EraseCalendars(ctx, &repository.EraseCalendarsParams{Workspace: ws, UserID: user}))
	add(q.EraseProjects(ctx, &repository.EraseProjectsParams{Workspace: ws, UserID: user}))
	add(q.EraseFilesUploader(ctx, &repository.EraseFilesUploaderParams{Workspace: ws, UserID: user}))
	add(q.EraseMembership(ctx, &repository.EraseMembershipParams{Workspace: ws, UserID: user}))
	return total
}
