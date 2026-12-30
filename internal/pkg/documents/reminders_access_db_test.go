package documents_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/notifications"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// remindingBody is a body holding a date that asks for a reminder.
const remindingBody = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"ship "},` +
	`{"type":"dateMention","attrs":{"date":"2020-01-06","remind":true}}]}]}`

// reminderScene is a workspace with a page shared with a member, who is not
// an admin, and a task of a project they see, on a real database.
type reminderScene struct {
	*testing.T

	i                         *documents.Instance
	tx                        pgx.Tx
	ws, member, page, project types.IDV7
	task                      projectsPkg.Task
	// notified are the data of the notifications sent.
	notified []string
}

func newReminderScene(t *testing.T) *reminderScene {
	t.Helper()
	tx := testhelpers.RealDBTx(t, reminderDescriptionMigration)
	i, m := getInstanceWithDB(t, db.NewDB(tx, tx))
	s := &reminderScene{T: t, i: i, tx: tx, page: types.NewIDV7Random(), project: types.NewIDV7Random()}
	s.ws, s.member = seedReminderOwner(t, tx)
	s.task = projectsPkg.Task{ID: types.NewIDV7Random(), Project: s.project, Number: 1, Name: "Ship"}
	s.exec(`INSERT INTO documents (id, workspace, name, restricted) VALUES ($1, $2, 'Spec', TRUE)`, s.page, s.ws)
	s.exec(`INSERT INTO documents_acl (workspace, document, principal, principal_user, level)
		VALUES ($1, $2, 'user', $3, 'comment')`, s.ws, s.page, s.member)
	s.exec(`INSERT INTO projects (id, workspace, name, slug) VALUES ($1, $2, 'Apollo', $3)`,
		s.project, s.ws, s.project.String())
	s.exec(`INSERT INTO tasks (id, project, workspace, number, name, position) VALUES ($1, $2, $3, 1, 'Ship', 0)`,
		s.task.ID, s.project, s.ws)

	m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil).Maybe()
	m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil).Maybe()
	m.wsSettings.On("GetSetting", mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	m.wsSettings.On("String", mock.Anything, s.ws, workhours.WorkspaceTimeZone).Return("UTC", nil).Maybe()
	m.realtime.On("RoomMembers", mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	m.notifs.On("Notify", mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			p, ok := args.Get(2).(notifications.NotifyParams)
			require.True(t, ok)
			s.notified = append(s.notified, string(p.Data))
		}).Return(nil, nil).Maybe()
	w := wsMocks.NewWorkspace(t)
	w.On("Plan").Return(types.NullIDV7{}).Maybe()
	w.On("IsAdmin", mock.Anything, s.member, mock.Anything).Return(false, nil).Maybe()
	m.workspaces.On("Get", mock.Anything, mock.Anything, mock.Anything).Return(w, nil).Maybe()
	// The project's privacy is the database's, as its service reads it.
	p := projectsMocks.NewProject(t)
	p.On("ID").Return(s.project).Maybe()
	p.On("Workspace").Return(s.ws).Maybe()
	p.On("Private").Return(func() bool {
		var private bool
		require.NoError(t, tx.QueryRow(t.Context(), `SELECT private FROM projects WHERE id = $1`, s.project).
			Scan(&private))
		return private
	}).Maybe()
	m.projects.On("Get", mock.Anything, s.project).Return(p, nil).Maybe()
	m.projects.On("Get", mock.Anything, s.project, mock.Anything).Return(p, nil).Maybe()
	m.projects.On("GetTask", mock.Anything, s.task.ID).Return(s.task, nil).Maybe()
	m.projects.On("GetTask", mock.Anything, s.task.ID, mock.Anything).Return(s.task, nil).Maybe()
	m.projects.On("RecordActivity", mock.Anything, mock.Anything, mock.Anything).
		Return(projectsPkg.Activity{}, nil).Maybe()
	m.projects.On("PublishLive", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Maybe()
	// The activity of a description is not what is tested: it is of nothing.
	m.projects.On("GetTaskByDescriptionDocument", mock.Anything, mock.Anything, mock.Anything).
		Return(projectsPkg.Task{}, projectsPkg.ErrNoSuchTask).Maybe()
	m.projects.On("GetMilestoneByDescriptionDocument", mock.Anything, mock.Anything, mock.Anything).
		Return(projectsPkg.Milestone{}, projectsPkg.ErrNoSuchMilestone).Maybe()
	return s
}

func (s *reminderScene) exec(sql string, args ...any) {
	s.Helper()
	_, err := s.tx.Exec(s.Context(), sql, args...)
	require.NoError(s, err)
}

// pageComment, taskComment and description write a body with a reminder, and
// return its document.
func (s *reminderScene) pageComment() types.IDV7 {
	s.Helper()
	thread, err := s.i.CreateThread(s.Context(), documents.CreateThreadParams{
		Workspace: s.ws, Document: s.page, Body: blocksOf(s.T, remindingBody), Actor: &s.member,
	})
	require.NoError(s, err)
	return thread.Comments[0].Body
}

func (s *reminderScene) taskComment() types.IDV7 {
	s.Helper()
	thread, err := s.i.CreateTaskThread(s.Context(), documents.CreateTaskThreadParams{
		Workspace: s.ws, Task: s.task, Body: blocksOf(s.T, remindingBody), Actor: s.member,
	})
	require.NoError(s, err)
	return thread.Comments[0].Body
}

func (s *reminderScene) description(profile documents.Profile) types.IDV7 {
	s.Helper()
	d, err := s.i.CreateDescription(s.Context(), s.project, profile, &s.member)
	require.NoError(s, err)
	_, err = s.i.CreateVersion(s.Context(), documents.CreateVersionParams{
		Document: d.ID, Blocks: blocksOf(s.T, remindingBody), Actor: &s.member,
	})
	require.NoError(s, err)
	return d.ID
}

// reminder is the id of the reminder of a document.
func (s *reminderScene) reminder(document types.IDV7) types.IDV7 {
	s.Helper()
	var id types.IDV7
	require.NoError(s, s.tx.QueryRow(s.Context(), `SELECT id FROM documents_reminders WHERE document = $1`, document).
		Scan(&id))
	return id
}

// listed are the documents of the member's reminders, checked to be as many
// as the counts say.
func (s *reminderScene) listed() []types.IDV7 {
	s.Helper()
	viewer := documents.Viewer{User: s.member}
	params := documents.ListRemindersParams{
		Workspace: s.ws, Viewer: viewer, State: documents.ReminderOverdue, Limit: 20,
	}
	list, total, err := s.i.ListReminders(s.Context(), params)
	require.NoError(s, err)
	out := make([]types.IDV7, 0, len(list))
	for _, r := range list {
		out = append(out, r.Document.IDV7)
	}
	assert.Equal(s, int64(len(list)), total)
	count, err := s.i.CountReminders(s.Context(), params)
	require.NoError(s, err)
	assert.Equal(s, total, count)
	counts, err := s.i.Counts(s.Context(), s.ws, viewer, time.Now())
	require.NoError(s, err)
	assert.Equal(s, total, counts.RemindersOverdue)
	return out
}

// shown checks whether the member lists, reads and changes a reminder.
func (s *reminderScene) shown(document types.IDV7, want bool) {
	s.Helper()
	id := s.reminder(document)
	if want {
		assert.Contains(s, s.listed(), document)
	} else {
		assert.NotContains(s, s.listed(), document)
	}
	_, errGet := s.i.GetReminder(s.Context(), s.ws, documents.Viewer{User: s.member}, id)
	_, errOff := s.i.SetReminderDisabled(s.Context(), s.ws, s.member, id, false)
	_, errDone := s.i.SetReminderDone(s.Context(), s.ws, s.member, id, false)
	for what, err := range map[string]error{"get": errGet, "disabled": errOff, "done": errDone} {
		if want {
			assert.NotErrorIs(s, err, documents.ErrNoSuchReminder, what)
		} else {
			assert.ErrorIs(s, err, documents.ErrNoSuchReminder, what)
		}
	}
}

func Test_ReminderAccess_SQL(t *testing.T) {
	onPage := `UPDATE documents_acl SET principal_user = NULL, principal = 'workspace_admins' WHERE document = $1`
	trash := `UPDATE documents SET trashed_at = NOW() WHERE id = $1`
	private := `UPDATE projects SET private = TRUE WHERE id = $1`
	for name, tt := range map[string]struct {
		write func(s *reminderScene) types.IDV7
		// hide are the statements that take the reminder away, each with
		// what it is about: the page, the project or the body.
		hide map[string]func(s *reminderScene, body types.IDV7) types.IDV7
	}{
		"page comment": {
			(*reminderScene).pageComment,
			map[string]func(s *reminderScene, body types.IDV7) types.IDV7{
				onPage: func(s *reminderScene, _ types.IDV7) types.IDV7 { return s.page },
				trash:  func(s *reminderScene, _ types.IDV7) types.IDV7 { return s.page },
				`UPDATE documents_comments SET deleted_at = NOW() WHERE body = $1`: func(_ *reminderScene, body types.IDV7) types.IDV7 {
					return body
				},
			},
		},
		"task comment": {
			(*reminderScene).taskComment,
			map[string]func(s *reminderScene, body types.IDV7) types.IDV7{
				private: func(s *reminderScene, _ types.IDV7) types.IDV7 { return s.project },
			},
		},
		"task description": {
			func(s *reminderScene) types.IDV7 { return s.description(documents.ProfileTaskDescription) },
			map[string]func(s *reminderScene, body types.IDV7) types.IDV7{
				private: func(s *reminderScene, _ types.IDV7) types.IDV7 { return s.project },
			},
		},
		"milestone description": {
			func(s *reminderScene) types.IDV7 { return s.description(documents.ProfileMilestoneDescription) },
			map[string]func(s *reminderScene, body types.IDV7) types.IDV7{
				private: func(s *reminderScene, _ types.IDV7) types.IDV7 { return s.project },
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Run("listed, and sent with its block", func(t *testing.T) {
				s := newReminderScene(t)
				body := tt.write(s)
				s.shown(body, true)
				s.exec(`UPDATE documents_reminders SET sent_at = NULL, done = FALSE WHERE document = $1`, body)
				s.notified = nil
				_, err := s.i.SendReminders(t.Context(), time.Now())
				require.NoError(t, err)
				var block types.IDV7
				require.NoError(t, s.tx.QueryRow(t.Context(),
					`SELECT block FROM documents_reminders WHERE document = $1`, body).Scan(&block))
				require.Len(t, s.notified, 1)
				assert.JSONEq(t, `{"reminder":"`+s.reminder(body).String()+`","document":"`+body.String()+
					`","block":"`+block.String()+`","date":"2020-01-06"}`, s.notified[0])
				s.shown(body, true)
			})
			for sql, of := range tt.hide {
				t.Run("neither listed nor sent after "+sql, func(t *testing.T) {
					s := newReminderScene(t)
					body := tt.write(s)
					s.exec(sql, of(s, body))
					s.shown(body, false)
					s.notified = nil
					_, err := s.i.SendReminders(t.Context(), time.Now())
					require.NoError(t, err)
					assert.Empty(t, s.notified)
				})
			}
		})
	}

	t.Run("a private project's member keeps theirs", func(t *testing.T) {
		s := newReminderScene(t)
		s.exec(private, s.project)
		s.exec(`INSERT INTO users_workspaces ("user", workspace, active) VALUES ($1, $2, TRUE)`, s.member, s.ws)
		s.exec(`INSERT INTO users_projects ("user", project) VALUES ($1, $2)`, s.member, s.project)
		s.shown(s.taskComment(), true)
	})
}

func Test_CommentTargets_SQL(t *testing.T) {
	s := newReminderScene(t)
	onPage, onTask := s.pageComment(), s.taskComment()
	threads, err := s.i.Threads(t.Context(), s.page)
	require.NoError(t, err)
	require.Len(t, threads, 1)
	taskThreads, err := s.i.TaskThreads(t.Context(), s.task.ID)
	require.NoError(t, err)
	require.Len(t, taskThreads, 1)
	targets, err := s.i.CommentTargets(t.Context(), []types.IDV7{onPage, onTask, s.page})
	require.NoError(t, err)
	assert.Equal(t, map[types.IDV7]documents.CommentTarget{
		onPage: {Thread: threads[0].ID, Document: types.NewNullIDV7FromIDV7(&s.page)},
		onTask: {Thread: taskThreads[0].ID, Task: types.NewNullIDV7FromIDV7(&s.task.ID)},
	}, targets)
}
