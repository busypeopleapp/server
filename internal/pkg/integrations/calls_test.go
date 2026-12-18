package integrations_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/pkg/types"
)

func TestOutcomeOf(t *testing.T) {
	assert.Equal(t, integrations.OutcomeOK, integrations.OutcomeOf(http.StatusOK, false))
	assert.Equal(t, integrations.OutcomeOK, integrations.OutcomeOf(http.StatusNoContent, false))
	assert.Equal(t, integrations.OutcomeDenied, integrations.OutcomeOf(http.StatusForbidden, true))
	assert.Equal(t, integrations.OutcomeRateLimited, integrations.OutcomeOf(http.StatusTooManyRequests, false))
	assert.Equal(t, integrations.OutcomeClientError, integrations.OutcomeOf(http.StatusNotFound, false))
	assert.Equal(t, integrations.OutcomeServerError, integrations.OutcomeOf(http.StatusBadGateway, false))
}

func TestCountCall(t *testing.T) {
	a := integrations.Access{Integration: types.NewIDV7Random(), Workspace: types.NewIDV7Random()}
	key := mock.MatchedBy(func(k string) bool {
		return len(k) > len("integration_calls:") && k[:len("integration_calls:"+a.Integration.String())] ==
			"integration_calls:"+a.Integration.String()
	})

	t.Run("within, at and past the limit; the limit read once", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaceSettings.On("Int", mock.Anything, a.Workspace, integrations.WorkspaceCallsPerMinute).
			Return(int64(2), nil).Once()
		for _, n := range []int64{1, 2, 3, 4} {
			m.cache.On("Incr", mock.Anything, key, 2*time.Minute).Return(n).Once()
		}

		r, err := i.CountCall(t.Context(), a)
		require.NoError(t, err)
		assert.True(t, r.Allowed)
		assert.Equal(t, int64(2), r.Limit)
		assert.Equal(t, int64(1), r.Remaining)
		assert.True(t, r.Reset.After(time.Now()))
		assert.False(t, r.FirstRefused)

		r, err = i.CountCall(t.Context(), a)
		require.NoError(t, err)
		assert.True(t, r.Allowed)
		assert.Equal(t, int64(0), r.Remaining)

		r, err = i.CountCall(t.Context(), a)
		require.NoError(t, err)
		assert.False(t, r.Allowed)
		assert.True(t, r.FirstRefused)

		r, err = i.CountCall(t.Context(), a)
		require.NoError(t, err)
		assert.False(t, r.Allowed)
		assert.False(t, r.FirstRefused)
		assert.Equal(t, int64(0), r.Remaining)
	})

	t.Run("not counted without the cache store", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaceSettings.On("Int", mock.Anything, a.Workspace, integrations.WorkspaceCallsPerMinute).
			Return(int64(5), nil).Once()
		m.cache.On("Incr", mock.Anything, key, 2*time.Minute).Return(int64(0)).Once()

		r, err := i.CountCall(t.Context(), a)
		require.NoError(t, err)
		assert.True(t, r.Allowed)
		assert.Equal(t, int64(5), r.Remaining)
	})

	t.Run("the limit can't be read", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaceSettings.On("Int", mock.Anything, a.Workspace, integrations.WorkspaceCallsPerMinute).
			Return(int64(0), assert.AnError).Once()

		_, err := i.CountCall(t.Context(), a)
		require.ErrorIs(t, err, assert.AnError)
	})
}

func TestRecordCall(t *testing.T) {
	a := integrations.Access{Integration: types.NewIDV7Random(), Workspace: types.NewIDV7Random()}

	t.Run("written by the writer, the refusals past the first left out", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectExec("-- name: InsertIntegrationCalls").
			WithArgs(
				[]types.IDV7{a.Integration, a.Integration}, []types.IDV7{a.Workspace, a.Workspace},
				[]string{http.MethodGet, http.MethodPost}, []string{"/projects/{id}", "/chats/{id}/messages"},
				[]string{"tasks:read", ""}, []int32{200, 403}, []string{"ok", "denied"},
				[]string{"projects", ""}, []string{"p1", ""}, []int32{12, 0}, pgxmock.AnyArg(),
			).
			WillReturnResult(pgxmock.NewResult("INSERT", 2))

		i.RecordCall(integrations.CallParams{
			Access: a, Method: http.MethodGet, Route: "/projects/{id}", Scope: "tasks:read",
			Status: http.StatusOK, Outcome: integrations.OutcomeOK,
			Target: &integrations.Target{Type: "projects", ID: "p1"}, Duration: 12 * time.Millisecond,
		})
		i.RecordCall(integrations.CallParams{
			Access: a, Method: http.MethodPost, Route: "/chats/{id}/messages",
			Status: http.StatusForbidden, Outcome: integrations.OutcomeDenied,
		})
		i.RecordCall(integrations.CallParams{
			Access: a, Method: http.MethodGet, Route: "/projects", Status: http.StatusTooManyRequests,
			Outcome: integrations.OutcomeRateLimited, NoHistory: true,
		})

		m.notifications.On("RegisterDescriber", mock.Anything, mock.Anything).Maybe()
		m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()
		m.broker.On("UnregisterHandler", mock.Anything, mock.Anything, mock.Anything).Return().Once()
		require.NoError(t, i.Start())
		i.Stop(t.Context())
		require.NoError(t, m.write.ExpectationsWereMet())
	})
}

func TestCalls(t *testing.T) {
	ws := types.NewIDV7Random()
	r := newRow(ws, testManifest())

	t.Run("a page of calls, newest first", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectIntegration :one").WithArgs(r.id, ws).WillReturnRows(r.rows())
		id1, id2 := types.NewIDV7Random(), types.NewIDV7Random()
		now := time.Now()
		m.read.ExpectQuery("-- name: SelectIntegrationCalls").WithArgs(r.id, int32(0), int32(20)).
			WillReturnRows(pgxmock.NewRows([]string{
				"id", "integration", "workspace", "method", "route", "scope", "status", "outcome", "target_type",
				"target_id", "duration_ms", "created_at", "full_count",
			}).
				AddRow(id1, r.id, ws, "GET", "/projects/{id}", db.FromString("tasks:read"), int32(200), "ok",
					db.FromString("projects"), db.FromString("p1"), int32(12), now, int64(2)).
				AddRow(id2, r.id, ws, "POST", "/chats/{id}/messages", db.NullString(""), int32(403), "denied",
					db.NullString(""), db.NullString(""), int32(0), now.Add(-time.Second), int64(2)))

		calls, total, err := i.Calls(t.Context(), ws, r.id, 20, 0)
		require.NoError(t, err)
		assert.Equal(t, int64(2), total)
		require.Len(t, calls, 2)
		assert.Equal(t, id1, calls[0].ID)
		assert.Equal(t, "tasks:read", calls[0].Scope)
		assert.Equal(t, &integrations.Target{Type: "projects", ID: "p1"}, calls[0].Target)
		assert.Equal(t, 12*time.Millisecond, calls[0].Duration)
		assert.Empty(t, calls[1].Scope)
		assert.Nil(t, calls[1].Target)
		assert.Equal(t, integrations.OutcomeDenied, calls[1].Outcome)
	})

	t.Run("an integration not in the workspace", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectIntegration :one").WithArgs(r.id, ws).
			WillReturnRows(pgxmock.NewRows(integrationColumns))

		_, _, err := i.Calls(t.Context(), ws, r.id, 20, 0)
		require.ErrorIs(t, err, integrations.ErrNoSuchIntegration)
	})
}

func TestWork_DeletesOldCalls(t *testing.T) {
	i, m := getInstance(t)
	m.write.ExpectBegin()
	m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("integrations.worker").
		WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
	m.read.ExpectQuery("-- name: SelectIntegrationsDue").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"id", "workspace"}))
	m.write.ExpectExec("-- name: DeleteExpiredIntegrationTokens").WillReturnResult(pgxmock.NewResult("DELETE", 0))
	m.settings.On("GetUint16", mock.Anything, integrations.SettingsCategory, integrations.SettingsCallsRetentionDays).
		Return(uint16(30), nil).Once()
	m.write.ExpectExec("-- name: DeleteIntegrationCallsBefore").WithArgs(daysAgo(30)).
		WillReturnResult(pgxmock.NewResult("DELETE", 3))
	m.write.ExpectCommit()

	i.Work(t.Context())
	require.NoError(t, m.write.ExpectationsWereMet())
	require.NoError(t, m.read.ExpectationsWereMet())
}

// daysAgo matches a time about that many days ago.
type daysAgo int

// Match implements pgxmock.Argument.
func (d daysAgo) Match(v any) bool {
	tm, ok := v.(time.Time)
	if !ok {
		return false
	}
	age := time.Since(tm)
	want := time.Duration(d) * 24 * time.Hour
	return age >= want && age < want+time.Minute
}
