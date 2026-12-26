package botviews_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/integrations/botviews"
	"busypeople.tech/server/pkg/types"
	botviewsMocks "busypeople.tech/server/testhelpers/mocks/internals/integrations/botviews"
)

func getInstance(t *testing.T) (*botviews.Instance, *botviewsMocks.Documents, *botviewsMocks.Calendars) {
	t.Helper()
	docs, cals := botviewsMocks.NewDocuments(t), botviewsMocks.NewCalendars(t)
	return botviews.New(docs, cals), docs, cals
}

func Test_Instance_SyncFolder(t *testing.T) {
	i, docs, _ := getInstance(t)
	var tx pgx.Tx
	ws, integration, bot := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	docs.On("SyncIntegrationFolder", t.Context(), documents.IntegrationFolder{
		Workspace: ws, Integration: integration, Bot: bot, Name: "Notes", Create: true,
	}, tx).Return(nil).Once()
	require.NoError(t, i.SyncFolder(t.Context(), tx, integrations.PagesFolder{
		Workspace: ws, Integration: integration, Bot: bot, Name: "Notes", Writes: true,
	}))
}

func Test_Instance_PageForBot(t *testing.T) {
	ws, bot, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	var tx pgx.Tx

	t.Run("a page the bot may view", func(t *testing.T) {
		i, docs, _ := getInstance(t)
		now := time.Now()
		folder := types.NewIDV7Random()
		docs.On("AccessDocumentInTx", t.Context(), tx, ws, documents.Viewer{User: bot}, id, documents.LevelView).
			Return(documents.Document{
				ID: id, Name: "Notes", Folder: types.NewNullIDV7FromIDV7(&folder), CreatedAt: now, UpdatedAt: now,
			}, documents.LevelView, nil).Once()
		page, sees, err := i.PageForBot(t.Context(), tx, ws, bot, id)
		require.NoError(t, err)
		assert.True(t, sees)
		assert.Equal(t, id, page.ID)
		assert.Equal(t, "Notes", page.Name)
		assert.Equal(t, types.NewNullIDV7FromIDV7(&folder), page.Folder)
	})

	for name, cause := range map[string]error{
		"hidden":      documents.ErrNoSuchDocument,
		"forbidden":   documents.ErrForbidden,
		"pages off":   documents.ErrDisabled,
		"wrapped too": errors.Join(errors.New("context"), documents.ErrForbidden),
	} {
		t.Run(name, func(t *testing.T) {
			i, docs, _ := getInstance(t)
			docs.On("AccessDocumentInTx", t.Context(), tx, ws, documents.Viewer{User: bot}, id, documents.LevelView).
				Return(documents.Document{}, documents.LevelNone, cause).Once()
			_, sees, err := i.PageForBot(t.Context(), tx, ws, bot, id)
			require.NoError(t, err)
			assert.False(t, sees)
		})
	}

	t.Run("a failure", func(t *testing.T) {
		i, docs, _ := getInstance(t)
		docs.On("AccessDocumentInTx", t.Context(), tx, ws, documents.Viewer{User: bot}, id, documents.LevelView).
			Return(documents.Document{}, documents.LevelNone, errors.New("boom")).Once()
		_, _, err := i.PageForBot(t.Context(), tx, ws, bot, id)
		require.Error(t, err)
	})
}

func Test_Instance_EventForBot(t *testing.T) {
	ws, bot, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	var tx pgx.Tx

	t.Run("an event the bot sees", func(t *testing.T) {
		i, _, cals := getInstance(t)
		start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
		cal, other := types.NewIDV7Random(), types.NewIDV7Random()
		cals.On("EventInTx", t.Context(), tx, ws, id, calendars.Actor{User: bot}).Return(calendars.Event{
			ID: id, Calendar: cal, Title: "Review", Start: start, End: start.Add(time.Hour), TimeZone: "UTC",
			Attendees: []calendars.Attendee{{User: bot}, {User: other}},
		}, nil).Once()
		e, sees, err := i.EventForBot(t.Context(), tx, ws, bot, id)
		require.NoError(t, err)
		assert.True(t, sees)
		assert.Equal(t, "Review", e.Title)
		assert.Equal(t, cal, e.Calendar)
		assert.Equal(t, []types.IDV7{bot, other}, e.Attendees)
	})

	t.Run("a private event, masked", func(t *testing.T) {
		i, _, cals := getInstance(t)
		cals.On("EventInTx", t.Context(), tx, ws, id, calendars.Actor{User: bot}).
			Return(calendars.Event{ID: id, Masked: true}, nil).Once()
		_, sees, err := i.EventForBot(t.Context(), tx, ws, bot, id)
		require.NoError(t, err)
		assert.False(t, sees)
	})

	for name, cause := range map[string]error{
		"no such event":    calendars.ErrNoSuchEvent,
		"no such calendar": calendars.ErrNoSuchCalendar,
		"calendars off":    calendars.ErrDisabled,
	} {
		t.Run(name, func(t *testing.T) {
			i, _, cals := getInstance(t)
			cals.On("EventInTx", t.Context(), tx, ws, id, calendars.Actor{User: bot}).
				Return(calendars.Event{}, cause).Once()
			_, sees, err := i.EventForBot(t.Context(), tx, ws, bot, id)
			require.NoError(t, err)
			assert.False(t, sees)
		})
	}
}
