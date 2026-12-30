package documents_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_Reminders(t *testing.T) {
	user, id, doc, block := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	due := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	reminder := docsModule.Reminder{
		ID:           id,
		Document:     types.NewNullIDV7FromIDV7(&doc),
		DocumentName: "Spec",
		Block:        types.NewNullIDV7FromIDV7(&block),
		Date:         time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
		Source:       docsModule.ReminderMention,
		DueAt:        due,
	}

	t.Run("the caller's reminders are listed by state", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		m.documents.On("ListReminders", mock.Anything, mock.MatchedBy(func(p docsModule.ListRemindersParams) bool {
			return p.Workspace == wsID && p.Viewer.User == user && p.State == docsModule.ReminderUpcoming
		})).Return([]docsModule.Reminder{reminder}, int64(1), nil).Once()

		in := documents.RemindersInput{State: "upcoming"}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		resp, err := r.HandleGetReminders(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.RemindersOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		got := out.List[0]
		assert.Equal(t, "2026-12-24", got.Date)
		assert.Nil(t, got.Time)
		assert.Equal(t, "mention", got.Source)
		assert.Equal(t, block, got.Block.IDV7)
		assert.False(t, got.Sent)
		assert.False(t, got.Disabled)
	})

	t.Run("overdue to-dos are counted, and come with their done state", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		overdue := func(p docsModule.ListRemindersParams) bool {
			return p.Workspace == wsID && p.Viewer.User == user && p.State == docsModule.ReminderOverdue
		}
		m.documents.On("CountReminders", mock.Anything, mock.MatchedBy(overdue)).Return(int64(3), nil).Once()
		todo := reminder
		todo.Source = docsModule.ReminderTodo
		m.documents.On("ListReminders", mock.Anything, mock.MatchedBy(overdue)).
			Return([]docsModule.Reminder{todo}, int64(3), nil).Once()

		count := documents.CountRemindersInput{State: "overdue"}
		count.WorkspaceID, count.Workspace, count.Session.User = wsID, ws, user
		resp, err := r.HandleCountReminders(t.Context(), count)
		require.NoError(t, err)
		assert.Equal(t, documents.RemindersCountOutput{Count: 3}, resp.Response)

		in := documents.RemindersInput{State: "overdue"}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		resp, err = r.HandleGetReminders(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.RemindersOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.False(t, out.List[0].Done)
		assert.Equal(t, "todo", out.List[0].Source)
	})

	t.Run("a reminder is turned off", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		r, m := getInstance(t)
		off := reminder
		off.DisabledAt = new(time.Now())
		m.documents.On("SetReminderDisabled", mock.Anything, wsID, user, id, true).Return(off, nil).Once()

		in := documents.PatchReminderInput{ReminderID: id, Disabled: new(true)}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		resp, err := r.HandlePatchReminder(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.ReminderOutput)
		require.True(t, ok)
		assert.True(t, out.Disabled)
	})

	t.Run("another member's reminder is a 404, a sent one a 409", func(t *testing.T) {
		for want, err := range map[resterrors.ErrorType]error{
			resterrors.NotFound: docsModule.ErrNoSuchReminder, resterrors.Conflict: docsModule.ErrReminderSent,
		} {
			ws := testhelpers.GetTestWorkspace(t)
			wsID := ws.ID()
			r, m := getInstance(t)
			m.documents.On("SetReminderDisabled", mock.Anything, wsID, user, id, true).
				Return(docsModule.Reminder{}, err).Once()

			in := documents.PatchReminderInput{ReminderID: id, Disabled: new(true)}
			in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
			_, errPatch := r.HandlePatchReminder(t.Context(), in)
			requireRestError(t, errPatch, want)
		}
	})

	t.Run("a reminder is set from a chat the caller reads", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		chat := types.NewIDV7Random()
		actor := chats.Actor{User: user}
		m.chats.On("RequireReader", mock.Anything, wsID, chat, actor).
			Return(chats.ChatWithMember{ID: chat, Visibility: repository.ChatVisibilityPublic}, nil).
			Once()
		set := reminder
		set.Document, set.Chat, set.Note, set.Source = types.NullIDV7{}, types.NewNullIDV7FromIDV7(&chat), "Call Bob",
			docsModule.ReminderChat
		m.documents.On("CreateReminder", mock.Anything, mock.MatchedBy(func(p docsModule.CreateReminderParams) bool {
			return p.Chat.IDV7 == chat && p.User == user && !p.Private && p.Note == "Call Bob" && p.Time == "14:30" &&
				p.Date.Equal(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC))
		})).
			Return(set, nil).
			Once()

		in := documents.PostReminderInput{
			Chat: types.NewNullIDV7FromIDV7(&chat),
			Note: "Call Bob",
			Date: "2026-12-24",
			Time: "14:30",
		}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		resp, err := r.HandlePostReminder(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.ReminderOutput)
		require.True(t, ok)
		assert.Equal(t, "chat", out.Source)
		assert.Nil(t, out.DocumentName)
		assert.Equal(t, "Call Bob", *out.Note)
	})

	t.Run("a private chat passes it on as private, a foreign message is a 404", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		chat, other, message := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		actor := chats.Actor{User: user}
		m.chats.On("Quote", mock.Anything, wsID, message, actor).Return(chats.Message{ID: message},
			chats.ChatWithMember{ID: other, Visibility: repository.ChatVisibilityPrivate}, nil).Once()

		in := documents.PostReminderInput{
			Chat:    types.NewNullIDV7FromIDV7(&chat),
			Message: types.NewNullIDV7FromIDV7(&message),
			Date:    "2026-12-24",
		}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		_, err := r.HandlePostReminder(t.Context(), in)
		requireRestError(t, err, resterrors.NotFound)

		m.chats.On("Quote", mock.Anything, wsID, message, actor).Return(chats.Message{ID: message},
			chats.ChatWithMember{ID: chat, Visibility: repository.ChatVisibilityPrivate}, nil).Once()
		m.documents.On("CreateReminder", mock.Anything, mock.MatchedBy(func(p docsModule.CreateReminderParams) bool {
			return p.Private && p.Message.IDV7 == message
		})).
			Return(docsModule.Reminder{}, docsModule.ErrPrivateNote).
			Once()
		in.Note = "secret"
		_, err = r.HandlePostReminder(t.Context(), in)
		requireRestError(t, err, resterrors.InvalidRequest)
	})

	t.Run("a chat the caller does not read is a 404", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		chat := types.NewIDV7Random()
		m.chats.On("RequireReader", mock.Anything, wsID, chat, chats.Actor{User: user}).
			Return(chats.ChatWithMember{}, chats.ErrNotMember).Once()

		in := documents.PostReminderInput{Chat: types.NewNullIDV7FromIDV7(&chat), Date: "2026-12-24"}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		_, err := r.HandlePostReminder(t.Context(), in)
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("someone else is reminded, and the setter lists and cancels it", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		chat, paul := types.NewIDV7Random(), types.NewIDV7Random()
		m.chats.On("RequireReader", mock.Anything, wsID, chat, chats.Actor{User: user}).
			Return(chats.ChatWithMember{ID: chat, Visibility: repository.ChatVisibilityPublic}, nil).Once()
		set := reminder
		set.User, set.CreatedBy, set.Source = paul, types.NewNullIDV7FromIDV7(&user), docsModule.ReminderChat
		m.documents.On("CreateReminder", mock.Anything, mock.MatchedBy(func(p docsModule.CreateReminderParams) bool {
			return p.User == paul && p.CreatedBy == user && p.Chat.IDV7 == chat
		})).
			Return(set, nil).
			Once()

		in := documents.PostReminderInput{
			For:  types.NewNullIDV7FromIDV7(&paul),
			Chat: types.NewNullIDV7FromIDV7(&chat),
			Note: "blah",
			Date: "2026-12-24",
		}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		resp, err := r.HandlePostReminder(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.ReminderOutput)
		require.True(t, ok)
		assert.Equal(t, paul, out.User)
		assert.Equal(t, user, out.CreatedBy.IDV7)

		m.documents.On("ListRemindersSetForOthers", mock.Anything, wsID, user, int32(20), int32(0)).
			Return([]docsModule.Reminder{set}, int64(1), nil).Once()
		list := documents.RemindersSetForOthersInput{}
		list.WorkspaceID, list.Workspace, list.Session.User = wsID, ws, user
		list.PaginationInput = testhelpers.GetTestPaginationInput(t, 0, 20)
		resp, err = r.HandleGetRemindersSetForOthers(t.Context(), list)
		require.NoError(t, err)
		listed, ok := resp.Response.(documents.RemindersOutput)
		require.True(t, ok)
		require.Len(t, listed.List, 1)

		m.documents.On("CancelReminder", mock.Anything, wsID, user, id).Return(nil).Once()
		m.documents.On("CancelReminder", mock.Anything, wsID, user, paul).Return(docsModule.ErrNoSuchReminder).Once()
		cancel := documents.ReminderInput{ReminderID: id}
		cancel.WorkspaceID, cancel.Workspace, cancel.Session.User = wsID, ws, user
		_, err = r.HandleDeleteReminder(t.Context(), cancel)
		require.NoError(t, err)
		cancel.ReminderID = paul
		_, err = r.HandleDeleteReminder(t.Context(), cancel)
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("a member who cannot be reminded is a 400 on for", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		chat, paul := types.NewIDV7Random(), types.NewIDV7Random()
		m.chats.On("RequireReader", mock.Anything, wsID, chat, chats.Actor{User: user}).
			Return(chats.ChatWithMember{ID: chat, Visibility: repository.ChatVisibilityPublic}, nil).Once()
		m.documents.On("CreateReminder", mock.Anything, mock.Anything).
			Return(docsModule.Reminder{}, docsModule.ErrNoSuchRecipient).Once()
		in := documents.PostReminderInput{
			For:  types.NewNullIDV7FromIDV7(&paul),
			Chat: types.NewNullIDV7FromIDV7(&chat),
			Date: "2026-12-24",
		}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		_, err := r.HandlePostReminder(t.Context(), in)
		requireRestError(t, err, resterrors.InvalidRequest)
	})

	t.Run("a reminder is marked done; a to-do's is a 409, nothing to set a 400", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		r, m := getInstance(t)
		done := reminder
		done.Done, done.DoneAt = true, new(time.Now())
		m.documents.On("SetReminderDone", mock.Anything, wsID, user, id, true).Return(done, nil).Once()
		in := documents.PatchReminderInput{ReminderID: id, Done: new(true)}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		resp, err := r.HandlePatchReminder(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.ReminderOutput)
		require.True(t, ok)
		assert.True(t, out.Done)
		assert.NotNil(t, out.DoneAt)

		m.documents.On("SetReminderDone", mock.Anything, wsID, user, id, true).
			Return(docsModule.Reminder{}, docsModule.ErrTodoReminder).Once()
		_, err = r.HandlePatchReminder(t.Context(), in)
		requireRestError(t, err, resterrors.Conflict)

		in.Done = nil
		_, err = r.HandlePatchReminder(t.Context(), in)
		requireRestError(t, err, resterrors.InvalidRequest)
	})
}

func Test_Resource_RemindersAlone(t *testing.T) {
	user, paul, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	alone := docsModule.Reminder{
		ID: id, User: user, CreatedBy: types.NewNullIDV7FromIDV7(&user), Note: "Send the slides",
		Date: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC), Source: docsModule.ReminderNote,
		DueAt: time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC),
	}
	post := func(t *testing.T, in documents.PostReminderInput, set func(m *mocks)) (documents.ReminderOutput, error) {
		t.Helper()
		ws := testhelpers.GetTestWorkspace(t)
		asMember(ws, user)
		r, m := getInstance(t)
		if set != nil {
			set(m)
		}
		in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, user
		resp, err := r.HandlePostReminder(t.Context(), in)
		if err != nil {
			return documents.ReminderOutput{}, err
		}
		out, ok := resp.Response.(documents.ReminderOutput)
		require.True(t, ok)
		return out, nil
	}

	t.Run("for oneself, without a chat: no chat, message, page or block", func(t *testing.T) {
		out, err := post(t, documents.PostReminderInput{Note: "Send the slides", Date: "2026-12-24"}, func(m *mocks) {
			m.documents.On("CreateReminder", mock.Anything, mock.MatchedBy(func(p docsModule.CreateReminderParams) bool {
				return !p.Chat.Valid && p.User == user && p.CreatedBy == user && p.Note == "Send the slides"
			})).
				Return(alone, nil).
				Once()
		})
		require.NoError(t, err)
		assert.Equal(t, "note", out.Source)
		assert.False(t, out.Chat.Valid)
		assert.False(t, out.Message.Valid)
		assert.False(t, out.Document.Valid)
		assert.False(t, out.Block.Valid)
		assert.Equal(t, "Send the slides", *out.Note)
	})

	t.Run("for another member, without a chat", func(t *testing.T) {
		set := alone
		set.User = paul
		_, err := post(t, documents.PostReminderInput{
			For: types.NewNullIDV7FromIDV7(&paul), Note: "Send the slides", Date: "2026-12-24",
		}, func(m *mocks) {
			m.documents.On("CreateReminder", mock.Anything, mock.MatchedBy(func(p docsModule.CreateReminderParams) bool {
				return !p.Chat.Valid && p.User == paul && p.CreatedBy == user
			})).
				Return(set, nil).
				Once()
		})
		require.NoError(t, err)
	})

	t.Run("a missing note, or a removed member, is a 422", func(t *testing.T) {
		for _, refused := range []error{docsModule.ErrNoteRequired, docsModule.ErrNoSuchRecipient} {
			_, err := post(t, documents.PostReminderInput{For: types.NewNullIDV7FromIDV7(&paul), Date: "2026-12-24"},
				func(m *mocks) {
					m.documents.On("CreateReminder", mock.Anything, mock.Anything).
						Return(docsModule.Reminder{}, refused).Once()
				})
			requireRestError(t, err, resterrors.InvalidRequest)
		}
	})

	t.Run("a message without its chat is a 422", func(t *testing.T) {
		message := types.NewIDV7Random()
		_, err := post(t, documents.PostReminderInput{
			Message: types.NewNullIDV7FromIDV7(&message), Note: "x", Date: "2026-12-24",
		}, nil)
		requireRestError(t, err, resterrors.InvalidRequest)
	})
}

func Test_Resource_ReminderText(t *testing.T) {
	user, id := types.NewIDV7Random(), types.NewIDV7Random()
	day := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	stored := docsModule.Reminder{
		ID: id, User: user, CreatedBy: types.NewNullIDV7FromIDV7(&user), Note: "Call Bob",
		Description: "About\nthe launch", Date: day, Source: docsModule.ReminderNote,
	}

	t.Run("a description is set; a client without one gives none", func(t *testing.T) {
		for _, description := range []*string{nil, new(""), new("About\nthe launch")} {
			ws := testhelpers.GetTestWorkspace(t)
			r, m := getInstance(t)
			m.documents.On("CreateReminder", mock.Anything, docsModule.CreateReminderParams{
				Workspace: ws.ID(), User: user, CreatedBy: user, Note: "Call Bob", Description: description, Date: day,
			}).Return(stored, nil).Once()
			in := documents.PostReminderInput{Note: "Call Bob", Description: description, Date: "2026-12-24"}
			in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, user
			resp, err := r.HandlePostReminder(t.Context(), in)
			require.NoError(t, err)
			out, ok := resp.Response.(documents.ReminderOutput)
			require.True(t, ok)
			assert.Equal(t, "About\nthe launch", *out.Description)
		}
	})

	t.Run("one is read", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		asMember(ws, user)
		r, m := getInstance(t)
		m.documents.On("GetReminder", mock.Anything, ws.ID(), mock.MatchedBy(func(v docsModule.Viewer) bool {
			return v.User == user
		}), id).Return(stored, nil).Once()
		in := documents.ReminderInput{ReminderID: id}
		in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, user
		resp, err := r.HandleGetReminder(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.ReminderOutput)
		require.True(t, ok)
		assert.Equal(t, id, out.ID)
	})

	t.Run("one is changed, then marked done", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		r, m := getInstance(t)
		m.documents.On("UpdateReminder", mock.Anything, docsModule.UpdateReminderParams{
			Workspace: ws.ID(), User: user, ID: id, Note: new("Call Ann"), Date: &day, Time: new(""),
		}).Return(stored, nil).Once()
		done := stored
		done.Done = true
		m.documents.On("SetReminderDone", mock.Anything, ws.ID(), user, id, true).Return(done, nil).Once()
		in := documents.PatchReminderInput{
			ReminderID: id, Note: new("Call Ann"), Date: new("2026-12-24"), Time: new(""), Done: new(true),
		}
		in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, user
		resp, err := r.HandlePatchReminder(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.ReminderOutput)
		require.True(t, ok)
		assert.True(t, out.Done)
	})

	for refused, want := range map[error]resterrors.ErrorType{
		docsModule.ErrNoteTooLong:         resterrors.InvalidRequest,
		docsModule.ErrDescriptionTooLong:  resterrors.InvalidRequest,
		docsModule.ErrNoteRequired:        resterrors.InvalidRequest,
		docsModule.ErrReminderNotEditable: resterrors.Conflict,
		docsModule.ErrReminderSent:        resterrors.Conflict,
	} {
		t.Run(refused.Error(), func(t *testing.T) {
			ws := testhelpers.GetTestWorkspace(t)
			r, m := getInstance(t)
			m.documents.On("UpdateReminder", mock.Anything, mock.Anything).Return(docsModule.Reminder{}, refused).Once()
			in := documents.PatchReminderInput{ReminderID: id, Note: new("a")}
			in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, user
			_, err := r.HandlePatchReminder(t.Context(), in)
			requireRestError(t, err, want)
		})
	}
}
