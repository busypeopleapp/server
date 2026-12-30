package documents_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/notifications"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// datedTodo is a to-do list holding one item linked to a task, with a
// date mention.
func datedTodo(task types.IDV7, date string) string {
	return `{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":false,"task":"` + task.String() +
		`"},"content":[{"type":"paragraph","content":[{"type":"text","text":"ship "},` +
		`{"type":"dateMention","attrs":{"date":"` + date + `"}}]}]}]}`
}

func Test_Instance_TodoDueDates(t *testing.T) {
	docID, wsID, task, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()

	t.Run("a save sets the task's due date and reminds the author", func(t *testing.T) {
		i, m := getInstance(t)
		expectFileBlockPrelude(t, m, docID, wsID)
		expectTask(t, m, task, wsID, false, true)
		due := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
		m.projects.On("UpdateTask", mock.Anything, task, mock.MatchedBy(func(p projectsPkg.UpdateTaskParams) bool {
			return p.DueDate.Set && p.DueDate.Value.Equal(due) && *p.Actor == actor
		}), mock.Anything).Return(projectsPkg.Task{}, nil).Once()
		m.write.ExpectExec("-- name: DeleteStaleTodoTaskLinks").WithArgs(docID, []types.IDV7{task}).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectExec("-- name: InsertTodoTaskLinks").
			WithArgs(docID, types.NewNullIDV7FromIDV7(&actor), []types.IDV7{task}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectExec("-- name: DeleteDocumentReferences").WithArgs(docID).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectExec("-- name: InsertDocumentReferences").
			WithArgs(wsID, docID, repository.DocumentsReferenceKindTask, []types.IDV7{task}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		rowID := types.NewIDV7Random()
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeTaskList, pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				types.NewNullIDV7FromIDV7(&actor), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).AddRow(rowID, repository.DocumentBlockTypeTaskList,
				[]byte(
					`{}`,
				), pgtype.Text{}, types.NullIDV7{}, time.Now(), time.Now(), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}),
			)
		expectVersionRows(m, docID, 1, &captureArg{}, rowID)
		// The task has no assignee: the author is reminded.
		m.projects.On("GetTask", mock.Anything, task, mock.Anything).Return(projectsPkg.Task{ID: task}, nil).Once()
		// The page has no reminder yet; the to-do's points to the to-do list's
		// block, given an id by the save, and is not done.
		m.write.ExpectQuery("-- name: SelectReminderKeys").WithArgs(types.NewNullIDV7FromIDV7(&docID)).
			WillReturnRows(pgxmock.NewRows([]string{"mention_key"}))
		m.write.ExpectExec("-- name: InsertReminder").
			WithArgs(wsID, types.NewNullIDV7FromIDV7(&docID), actor, "2026-12-24|||"+task.String(), db.FromDate(due), pgtype.Time{},
				pgtype.Text{}, validBlock{}, repository.DocumentReminderSourceTodo, types.NewNullIDV7FromIDV7(&task)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectLiveReminders(m, actor)
		expectNotLive(m)
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
			mock.AnythingOfType("*messages.DocumentVersionCreated"), mock.Anything).
			Return(types.NewIDV7Random(), nil).Once()
		expectLive(m, documents.EventVersionCreated)
		// A page linked to no project records no activity.
		m.write.ExpectQuery("-- name: SelectDocumentProjects").WithArgs(docID).
			WillReturnRows(pgxmock.NewRows([]string{"project"}))
		m.write.ExpectCommit()

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Actor:    &actor,
			Blocks:   blocksOf(t, `{"type":"doc","content":[`+datedTodo(task, "2026-12-24")+`]}`),
		})
		require.NoError(t, err)
	})

	t.Run("a reader sees the task's due date", func(t *testing.T) {
		i, m := getInstance(t)
		project := types.NewIDV7Random()
		m.projects.On("GetTask", mock.Anything, task).Return(projectsPkg.Task{
			ID: task, Project: project, DueDate: new(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)),
		}, nil).Once()
		p := projectMock(t, wsID)
		m.projects.On("Get", mock.Anything, project).Return(p, nil).Once()

		blocks, err := i.WithTaskStates(t.Context(), wsID, []documents.Block{
			{Content: []byte(datedTodo(task, "2026-12-24"))},
		})
		require.NoError(t, err)
		assert.Contains(t, string(blocks[0].Content), `"date":"2026-12-31"`)
	})
}

func Test_Instance_TodoReminderDone(t *testing.T) {
	docID, wsID, list, alice := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	todo := func(checked bool) string {
		state := "false"
		if checked {
			state = "true"
		}
		return `{"type":"taskList","attrs":{"busypeople.id":"` + list.String() + `"},"content":[{"type":"taskItem",` +
			`"attrs":{"checked":` + state + `},"content":[{"type":"paragraph","content":[{"type":"text","text":"ship "},` +
			`{"type":"dateMention","attrs":{"date":"2026-12-24"}}]}]}]}`
	}

	t.Run("checking a to-do keeps its reminder, done, and tells its member", func(t *testing.T) {
		i, m := getInstance(t)
		expectPrevVersion(m, docID, wsID, prevBlock{
			id: list, blockType: repository.DocumentBlockTypeTaskList, content: todo(false),
		})
		expectReferences(m, docID)
		newRow := types.NewIDV7Random()
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeTaskList, pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).AddRow(newRow, repository.DocumentBlockTypeTaskList,
				[]byte(
					`{}`,
				), pgtype.Text{}, types.NullIDV7{}, time.Now(), time.Now(), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}),
			)
		expectVersionRows(m, docID, 2, &captureArg{}, newRow)
		expectLineage(m)
		doc := types.NewNullIDV7FromIDV7(&docID)
		m.write.ExpectQuery("-- name: SelectReminderKeys").WithArgs(doc).
			WillReturnRows(pgxmock.NewRows([]string{"mention_key"}).AddRow("2026-12-24||"))
		m.write.ExpectQuery("-- name: DeleteStaleReminders").WithArgs(doc, []string{"2026-12-24||"}).
			WillReturnRows(pgxmock.NewRows([]string{"user"}))
		// An edited block gets a new id: the reminder follows it.
		m.write.ExpectExec("-- name: UpdateReminderBlocks").WithArgs(doc, pgxmock.AnyArg(), []string{"2026-12-24||"}).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))
		m.wsSettings.On("String", mock.Anything, wsID, workhours.WorkspaceTimeZone).Return("UTC", nil).Once()
		m.write.ExpectQuery("-- name: UpdateReminderDone").WithArgs(doc, []bool{true}, []string{"2026-12-24||"}, "UTC").
			WillReturnRows(pgxmock.NewRows([]string{"user"}).AddRow(alice))
		expectLiveReminders(m, alice)
		expectVersionDone(m)

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID, Blocks: []documents.NewBlock{
				{
					ID: types.NewNullIDV7FromIDV7(
						&list,
					),
					BlockType: repository.DocumentBlockTypeTaskList,
					Content:   []byte(todo(true)),
				},
			},
		})
		require.NoError(t, err)
	})
}

func Test_Instance_SendReminders(t *testing.T) {
	wsID, docID, paris, nyc := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	now := time.Date(2026, 12, 24, 8, 30, 0, 0, time.UTC) // 9:30 in Paris, 3:30 in New York.
	today := db.FromDate(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC))
	sentID, laterID, chatID, chat := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	// Recorded before blocks were.
	oldID, block := types.NewIDV7Random(), types.NewIDV7Random()
	doc := types.NewNullIDV7FromIDV7(&docID)
	page, fromChat := repository.DocumentReminderSourceMention, repository.DocumentReminderSourceChat

	i, m := getInstance(t)
	m.write.ExpectBegin()
	m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("documents.reminders").
		WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
	m.write.ExpectQuery("-- name: SelectDueReminders").
		WithArgs(int32(500), db.FromDate(time.Date(2026, 12, 25, 8, 30, 0, 0, time.UTC))).
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "workspace", "document", "user", "remind_date", "remind_time", "zone", "user_zone",
			"source", "chat", "message", "note", "created_by", "description", "block",
		}).
			AddRow(sentID, wsID, doc, paris, today, pgtype.Time{}, pgtype.Text{}, db.FromString("Europe/Paris"),
				page, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{},
				types.NewNullIDV7FromIDV7(&block)).
			AddRow(oldID, wsID, doc, paris, today, pgtype.Time{}, pgtype.Text{}, db.FromString("Europe/Paris"),
				page, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{},
				types.NullIDV7{}).
			AddRow(laterID, wsID, doc, nyc, today, pgtype.Time{}, pgtype.Text{}, pgtype.Text{},
				page, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{},
				types.NullIDV7{}).
			AddRow(chatID, wsID, types.NullIDV7{}, paris, today, pgtype.Time{}, pgtype.Text{},
				db.FromString("Europe/Paris"), fromChat, types.NewNullIDV7FromIDV7(&chat), types.NullIDV7{},
				db.FromString("Call Bob"), types.NewNullIDV7FromIDV7(&nyc), db.FromString("About\nthe launch"),
				types.NullIDV7{}))
	m.broker.On("Publish", mock.Anything, broker.ChannelDocuments, mock.MatchedBy(func(msg *messages.DocumentEvent) bool {
		return msg.EventType == documents.EventRemindersChanged &&
			assert.ObjectsAreEqual([]types.IDV7{paris}, msg.Users)
	}), mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil).
		Times(3)
	w := wsMocks.NewWorkspace(t)
	m.workspaces.On("Get", mock.Anything, wsID, mock.Anything).Return(w, nil).Twice()
	w.On("IsAdmin", mock.Anything, paris, mock.Anything).Return(true, nil).Twice()
	// The notification names the block, when the reminder has one.
	for _, r := range []struct {
		id    types.IDV7
		block string
	}{{sentID, `,"block":"` + block.String() + `"`}, {oldID, ""}} {
		m.write.ExpectExec("-- name: MarkReminderSent").WithArgs(r.id).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(docID).
			WillReturnRows(m.write.NewRows(documentRowColumns).AddRow(docRow{ID: docID, Workspace: wsID}.values()...))
		m.notifs.On("Notify", mock.Anything, mock.Anything, mock.MatchedBy(func(p notifications.NotifyParams) bool {
			return assert.ObjectsAreEqual([]types.IDV7{paris}, p.Users) && p.Kind == documents.NotificationReminder &&
				string(p.Data) == `{"reminder":"`+r.id.String()+`","document":"`+docID.String()+`"`+r.block+
					`,"date":"2026-12-24"}`
		})).Return(nil, nil).Once()
	}
	// The member without a time zone takes the workspace's: not 9:00 yet.
	m.wsSettings.On("String", mock.Anything, wsID, workhours.WorkspaceTimeZone).Return("America/New_York", nil).Once()
	// A reminder set from a chat the member still reads.
	m.write.ExpectExec("-- name: MarkReminderSent").WithArgs(chatID).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	m.write.ExpectQuery("-- name: SelectReminderChatReadable").WithArgs(chat, paris).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(true))
	m.notifs.On("Notify", mock.Anything, mock.Anything, mock.MatchedBy(func(p notifications.NotifyParams) bool {
		// Set by another member: the notification names them.
		return p.Kind == documents.NotificationChatReminder && *p.Actor == nyc && string(p.Data) ==
			`{"reminder":"`+chatID.String()+`","chat":"`+chat.String()+
				`","note":"Call Bob","excerpt":"About\nthe launch","date":"2026-12-24","created_by":"`+nyc.String()+`"}`
	})).Return(nil, nil).Once()
	m.write.ExpectCommit()

	n, err := i.SendReminders(t.Context(), now)
	require.NoError(t, err)
	assert.Equal(t, 3, n)
}

// projectMock is a project of a workspace.
func projectMock(t *testing.T, ws types.IDV7) *projectsMocks.Project {
	t.Helper()
	p := projectsMocks.NewProject(t)
	p.On("Workspace").Return(ws).Maybe()
	return p
}

// validBlock matches a set block id.
type validBlock struct{}

func (validBlock) Match(v any) bool {
	id, ok := v.(types.NullIDV7)
	return ok && id.Valid
}

func Test_Instance_SendNoteReminders(t *testing.T) {
	wsID, julien, paul, gone := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	today := db.FromDate(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC))
	sentID, goneID := types.NewIDV7Random(), types.NewIDV7Random()
	note := repository.DocumentReminderSourceNote
	utc := db.FromString("UTC")

	i, m := getInstance(t)
	m.write.ExpectBegin()
	m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("documents.reminders").
		WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
	m.write.ExpectQuery("-- name: SelectDueReminders").
		WithArgs(int32(500), db.FromDate(time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC))).
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "workspace", "document", "user", "remind_date", "remind_time", "zone", "user_zone",
			"source", "chat", "message", "note", "created_by", "description", "block",
		}).
			AddRow(sentID, wsID, types.NullIDV7{}, paul, today, pgtype.Time{}, pgtype.Text{}, utc,
				note, types.NullIDV7{}, types.NullIDV7{}, db.FromString("Send the slides"),
				types.NewNullIDV7FromIDV7(&julien), db.FromString(strings.Repeat("word ", 60)), types.NullIDV7{}).
			AddRow(goneID, wsID, types.NullIDV7{}, gone, today, pgtype.Time{}, pgtype.Text{}, utc,
				note, types.NullIDV7{}, types.NullIDV7{}, db.FromString("Nobody reads me"),
				types.NewNullIDV7FromIDV7(&gone), pgtype.Text{}, types.NullIDV7{}))
	for _, r := range []struct {
		id, user types.IDV7
		active   bool
	}{{sentID, paul, true}, {goneID, gone, false}} {
		m.write.ExpectExec("-- name: MarkReminderSent").WithArgs(r.id).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		rows := pgxmock.NewRows([]string{"user"})
		if r.active {
			rows.AddRow(r.user)
		}
		m.write.ExpectQuery("-- name: SelectActiveMembersAmong").WithArgs(wsID, []types.IDV7{r.user}).
			WillReturnRows(rows)
	}
	m.broker.On("Publish", mock.Anything, broker.ChannelDocuments, mock.MatchedBy(func(msg *messages.DocumentEvent) bool {
		return msg.EventType == documents.EventRemindersChanged
	}), mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil).
		Twice()
	// Set by another member: the notification names them; no chat link.
	m.notifs.On("Notify", mock.Anything, mock.Anything, mock.MatchedBy(func(p notifications.NotifyParams) bool {
		return p.Kind == documents.NotificationNoteReminder && assert.Equal(t, []types.IDV7{paul}, p.Users) &&
			*p.Actor == julien && p.Key == "reminder:"+sentID.String() &&
			assert.JSONEq(t, `{"reminder":"`+sentID.String()+`","note":"Send the slides","excerpt":"`+
				strings.TrimSpace(strings.Repeat("word ", 40))+`…","created_by":"`+julien.String()+`"}`, string(p.Data))
	})).Return(nil, nil).Once()
	m.write.ExpectCommit()

	n, err := i.SendReminders(t.Context(), now)
	require.NoError(t, err)
	assert.Equal(t, 1, n, "a member removed since is not reminded")
}
