package documents_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_ResolveEmbeds(t *testing.T) {
	user := types.NewIDV7Random()

	t.Run("messages", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		plain, secret, locked, hidden, gone, removed := types.NewIDV7Random(), types.NewIDV7Random(),
			types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		chat := chats.ChatWithMember{ID: types.NewIDV7Random(), Kind: repository.ChatKindChannel,
			Visibility: repository.ChatVisibilityPublic, Name: "ops"}
		actor := chats.Actor{User: user}
		m.chats.On("Quote", mock.Anything, wsID, plain, actor).
			Return(chats.Message{ID: plain, Body: "Ship it", Author: &user}, chat, nil).Once()
		epoch := int64(4)
		m.chats.On("Quote", mock.Anything, wsID, secret, actor).
			Return(chats.Message{ID: secret, Ciphertext: []byte{1, 2}, Epoch: &epoch}, chat, nil).Once()
		privateChat := chats.ChatWithMember{ID: types.NewIDV7Random(), Kind: repository.ChatKindGroup,
			Visibility: repository.ChatVisibilityPrivate}
		m.chats.On("Quote", mock.Anything, wsID, locked, actor).
			Return(chats.Message{ID: locked, Body: "never"}, privateChat, nil).Once()
		m.chats.On("Quote", mock.Anything, wsID, hidden, actor).
			Return(chats.Message{}, chats.ChatWithMember{}, chats.ErrNotMember).Once()
		m.chats.On("Quote", mock.Anything, wsID, gone, actor).
			Return(chats.Message{}, chats.ChatWithMember{}, chats.ErrNoSuchMessage).Once()
		m.chats.On("Quote", mock.Anything, wsID, removed, actor).
			Return(chats.Message{ID: removed, DeletedAt: new(time.Now())}, chat, nil).Once()

		in := documents.ResolveInput{WorkspaceID: wsID, Workspace: ws, References: []documents.ReferenceInput{
			{Kind: "message", ID: plain}, {Kind: "message", ID: secret}, {Kind: "message", ID: hidden},
			{Kind: "message", ID: gone}, {Kind: "message", ID: removed}, {Kind: "message", ID: locked},
		}}
		in.Session.User = user
		resp, err := r.HandleResolve(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.ResolveOutput)
		require.True(t, ok)
		assert.Equal(t, "Ship it", out.Messages[plain.String()].Body)
		assert.Equal(t, "ops", out.Messages[plain.String()].Chat.Name)
		assert.Equal(t, documents.ResolvedMessage{Private: true}, out.Messages[secret.String()])
		assert.Equal(t, documents.ResolvedMessage{Private: true}, out.Messages[locked.String()])
		assert.Equal(t, documents.ResolvedMessage{Restricted: true}, out.Messages[hidden.String()])
		assert.True(t, out.Messages[gone.String()].Deleted)
		assert.True(t, out.Messages[removed.String()].Deleted)
	})

	t.Run("events and occurrences", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		meeting, busy, hidden, series := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
			types.NewIDV7Random()
		start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
		occurrence := start.AddDate(0, 0, 7)
		actor := calendars.Actor{User: user}
		m.calendars.On("Card", mock.Anything, wsID, meeting, (*time.Time)(nil), actor).Return(calendars.Card{
			Event: calendars.Event{Title: "Review", Location: "Room 2", CreatedBy: &user, TimeZone: "UTC"},
			Start: start, End: start.Add(time.Hour),
		}, nil).Once()
		m.calendars.On("Card", mock.Anything, wsID, busy, (*time.Time)(nil), actor).Return(calendars.Card{
			Event: calendars.Event{Masked: true}, BusyOnly: true, Start: start, End: start.Add(time.Hour),
		}, nil).Once()
		m.calendars.On("Card", mock.Anything, wsID, hidden, (*time.Time)(nil), actor).
			Return(calendars.Card{Hidden: true}, nil).Once()
		m.calendars.On("Card", mock.Anything, wsID, series, &occurrence, actor).Return(calendars.Card{
			Event:     calendars.Event{Title: "Standup", Recurrence: "FREQ=WEEKLY"},
			Start:     occurrence,
			End:       occurrence.Add(15 * time.Minute),
			Cancelled: true,
		}, nil).Once()

		in := documents.ResolveInput{WorkspaceID: wsID, Workspace: ws, References: []documents.ReferenceInput{
			{Kind: "event", ID: meeting}, {Kind: "event", ID: busy}, {Kind: "event", ID: hidden},
			{Kind: "event", ID: series, Occurrence: &occurrence}, {Kind: "event", ID: meeting},
		}}
		in.Session.User = user
		resp, err := r.HandleResolve(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.ResolveOutput)
		require.True(t, ok)
		assert.Equal(t, "Review", out.Events[meeting.String()].Title)
		assert.Equal(t, user, out.Events[meeting.String()].Organizer.IDV7)
		assert.True(t, out.Events[busy.String()].Busy)
		assert.Empty(t, out.Events[busy.String()].Title)
		assert.Equal(t, start, out.Events[busy.String()].Start)
		assert.Equal(t, documents.ResolvedEvent{Restricted: true}, out.Events[hidden.String()])
		key := documents.EventKey(series, &occurrence)
		assert.Equal(t, series.String()+"/2026-12-08T09:00:00Z", key)
		assert.True(t, out.Events[key].Cancelled)
		assert.True(t, out.Events[key].Recurring)
	})

	t.Run("files", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		doc, chatFile, gone, foreign := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
			types.NewIDV7Random()
		chat := types.NewIDV7Random()
		m.files.On("Get", mock.Anything, doc).Return(files.FromDB(&repository.File{
			ID: doc, Workspace: wsID, Name: "spec.pdf", MimeType: "application/pdf", SizeBytes: 2048,
			Status: repository.FileStatusReady,
		}), nil).Once()
		m.files.On("GetVariants", mock.Anything, doc).Return([]*files.Variant{}, nil).Once()
		m.files.On("Get", mock.Anything, chatFile).Return(files.FromDB(&repository.File{
			ID: chatFile, Workspace: wsID, Chat: types.NewNullIDV7FromIDV7(&chat), Status: repository.FileStatusReady,
		}), nil).Once()
		m.chats.On("CheckFileAccess", mock.Anything, chats.ChatFile{Workspace: wsID, Chat: chat},
			chats.Actor{User: user}).Return(chats.ErrNoSuchFile).Once()
		m.files.On("Get", mock.Anything, gone).Return(nil, files.ErrNoSuchFile).Once()
		m.files.On("Get", mock.Anything, foreign).
			Return(files.FromDB(&repository.File{ID: foreign, Workspace: types.NewIDV7Random()}), nil).Once()

		in := documents.ResolveInput{WorkspaceID: wsID, Workspace: ws, References: []documents.ReferenceInput{
			{
				Kind: "file",
				ID:   doc,
			},
			{Kind: "file", ID: chatFile},
			{Kind: "file", ID: gone},
			{Kind: "file", ID: foreign},
		}}
		in.Session.User = user
		resp, err := r.HandleResolve(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.ResolveOutput)
		require.True(t, ok)
		assert.Equal(t, "spec.pdf", out.Files[doc.String()].Name)
		assert.Equal(t, uint64(2048), out.Files[doc.String()].Size)
		assert.Equal(t, documents.ResolvedFile{Restricted: true}, out.Files[chatFile.String()])
		assert.True(t, out.Files[gone.String()].Deleted)
		assert.True(t, out.Files[foreign.String()].Deleted)
	})
}
