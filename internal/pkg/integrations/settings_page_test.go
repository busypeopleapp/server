package integrations_test

import (
	"context"
	"errors"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// settingsWorld is an integration with settings, whose codes are kept in
// memory.
type settingsWorld struct {
	i     *integrations.Instance
	m     *mocks
	store *testhelpers.MemoryStore
	r     row
	admin workspaces.WorkspaceMember
	back  string
}

func newSettingsWorld(t *testing.T) *settingsWorld {
	t.Helper()
	w := &settingsWorld{store: testhelpers.NewMemoryStore()}
	w.i, w.m = getInstanceWith(t, publicURL, w.store)
	manifest := testManifest()
	manifest.SettingsURL = "https://bot.example/settings?tenant=acme"
	w.r = newRow(types.NewIDV7Random(), manifest)
	w.back = "https://app.example/workspace/integrations/" + w.r.id.String()
	w.admin = workspaces.WorkspaceMember{
		UserID: types.NewIDV7Random(), Email: "alice@example.com", FirstName: "Alice", LastName: "Martin",
		Active: true, IsAdmin: true, Locale: "fr_FR", TimeZone: new("Europe/Paris"),
	}
	return w
}

// access is the integration's own access.
func (w *settingsWorld) access() integrations.Access {
	return integrations.Access{Integration: w.r.id, Workspace: w.r.workspace, Bot: w.r.bot}
}

// open opens the settings: the query the integration gets.
func (w *settingsWorld) open(t *testing.T) url.Values {
	t.Helper()
	w.m.read.ExpectQuery("-- name: SelectIntegration :one").WithArgs(w.r.id, w.r.workspace).WillReturnRows(w.r.rows())
	w.m.expectAvailable(w.r.workspace)
	w.m.workspaces.On("BuildLink", mock.Anything, types.NewNullIDV7FromIDV7(&w.r.workspace),
		"/workspace/integrations/"+w.r.id.String()).Return(w.back, nil).Once()
	redirect, err := w.i.SettingsRedirect(t.Context(), w.r.workspace, w.r.id, w.admin.UserID)
	require.NoError(t, err)
	u, err := url.Parse(redirect)
	require.NoError(t, err)
	assert.Equal(t, "https://bot.example/settings", u.Scheme+"://"+u.Host+u.Path)
	return u.Query()
}

// expectMember reads the admin, as they are now.
func (w *settingsWorld) expectMember(member workspaces.WorkspaceMember, err error) {
	w.m.write.ExpectBegin()
	w.m.workspaces.On("GetMember", mock.Anything, w.r.workspace, w.admin.UserID, mock.Anything).
		Return(member, err).Once()
	if err != nil {
		w.m.write.ExpectRollback()
		return
	}
	w.m.write.ExpectCommit()
}

// expectPreferences reads the language and time zone that apply to them.
func (w *settingsWorld) expectPreferences(t *testing.T) {
	t.Helper()
	paris, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	w.m.workspaceSettings.On("MemberLocale", mock.Anything, w.r.workspace, "fr_FR").
		Return(repository.LocaleFrFR, nil).Maybe()
	w.m.workHours.On("Location", mock.Anything, w.r.workspace, w.admin.TimeZone).Return(paris, nil).Maybe()
}

func Test_Instance_Settings(t *testing.T) {
	w := newSettingsWorld(t)
	q := w.open(t)
	assert.Equal(t, "acme", q.Get("tenant"), "the settings URL's own query stays")
	assert.Equal(t, w.r.id.String(), q.Get("installation"))
	assert.Equal(t, publicURL, q.Get("api_url"))
	assert.Equal(t, w.back, q.Get("return_url"))
	code := q.Get("code")
	require.NotEmpty(t, code)

	// Not with the token of another integration, nor of another workspace:
	// the code still works after.
	other := w.access()
	other.Integration = types.NewIDV7Random()
	_, err := w.i.ExchangeSettings(t.Context(), other, code)
	require.ErrorIs(t, err, integrations.ErrInvalidCode)
	other = w.access()
	other.Workspace = types.NewIDV7Random()
	_, err = w.i.ExchangeSettings(t.Context(), other, code)
	require.ErrorIs(t, err, integrations.ErrInvalidCode)

	// Nor as a setup code.
	_, err = w.i.Exchange(t.Context(), code)
	require.ErrorIs(t, err, integrations.ErrInvalidCode)

	// Only a member is read: the mocks refuse any write to the integration.
	w.expectPreferences(t)
	w.expectMember(w.admin, nil)
	got, err := w.i.ExchangeSettings(t.Context(), w.access(), code)
	require.NoError(t, err)
	assert.Equal(t, integrations.SettingsAdmin{
		User: w.admin.UserID, Name: "Alice Martin", Locale: repository.LocaleFrFR, TimeZone: "Europe/Paris",
		ReturnURL: w.back,
	}, got)

	_, err = w.i.ExchangeSettings(t.Context(), w.access(), code)
	require.ErrorIs(t, err, integrations.ErrInvalidCode, "used")
	_, err = w.i.ExchangeSettings(t.Context(), w.access(), "")
	require.ErrorIs(t, err, integrations.ErrInvalidCode)
	require.NoError(t, w.m.write.ExpectationsWereMet())
}

func Test_Instance_SettingsRedirect_refusals(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(r *row)
		want error
	}{
		"no settings_url": {func(r *row) { r.manifest.SettingsURL = "" }, integrations.ErrNoSettings},
		"not set up":      {func(r *row) { r.state = "setup_pending" }, integrations.ErrNotSetUp},
		"removed":         {func(r *row) { r.removedAt = time.Now() }, integrations.ErrNoSuchIntegration},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSettingsWorld(t)
			tc.edit(&w.r)
			w.m.read.ExpectQuery("-- name: SelectIntegration :one").WithArgs(w.r.id, w.r.workspace).
				WillReturnRows(w.r.rows())
			_, err := w.i.SettingsRedirect(t.Context(), w.r.workspace, w.r.id, w.admin.UserID)
			require.ErrorIs(t, err, tc.want)
		})
	}

	t.Run("integrations off", func(t *testing.T) {
		w := newSettingsWorld(t)
		w.m.read.ExpectQuery("-- name: SelectIntegration :one").WithArgs(w.r.id, w.r.workspace).
			WillReturnRows(w.r.rows())
		w.m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsEnabled).
			Return(false, nil).Once()
		_, err := w.i.SettingsRedirect(t.Context(), w.r.workspace, w.r.id, w.admin.UserID)
		require.ErrorIs(t, err, integrations.ErrUnavailable)
	})
}

func Test_Instance_ExchangeSettings_refusals(t *testing.T) {
	for name, edit := range map[string]func(m *workspaces.WorkspaceMember) error{
		"no longer an admin": func(m *workspaces.WorkspaceMember) error { m.IsAdmin = false; return nil },
		"removed":            func(m *workspaces.WorkspaceMember) error { m.Removed = true; return nil },
		"account disabled":   func(m *workspaces.WorkspaceMember) error { m.Active = false; return nil },
		"no longer known":    func(*workspaces.WorkspaceMember) error { return workspaces.ErrNotMember },
	} {
		t.Run(name, func(t *testing.T) {
			w := newSettingsWorld(t)
			code := w.open(t).Get("code")
			member := w.admin
			err := edit(&member)
			w.expectMember(member, err)
			_, err = w.i.ExchangeSettings(t.Context(), w.access(), code)
			require.ErrorIs(t, err, integrations.ErrInvalidCode)
		})
	}

	t.Run("expired", func(t *testing.T) {
		w := newSettingsWorld(t)
		code := w.open(t).Get("code")
		w.store.Elapse(integrations.SettingsCodeLifetime)
		_, err := w.i.ExchangeSettings(t.Context(), w.access(), code)
		require.ErrorIs(t, err, integrations.ErrInvalidCode)
	})

	t.Run("a setup code", func(t *testing.T) {
		w := newSettingsWorld(t)
		w.m.read.ExpectQuery("-- name: SelectIntegration :one").WithArgs(w.r.id, w.r.workspace).
			WillReturnRows(w.r.rows())
		w.m.workspaces.On("BuildLink", mock.Anything, mock.Anything, mock.Anything).Return(w.back, nil).Once()
		redirect, err := w.i.SetupRedirect(t.Context(), w.r.workspace, w.r.id)
		require.NoError(t, err)
		u, err := url.Parse(redirect)
		require.NoError(t, err)
		_, err = w.i.ExchangeSettings(t.Context(), w.access(), u.Query().Get("code"))
		require.ErrorIs(t, err, integrations.ErrInvalidCode)
	})

	t.Run("a failure does not use the code up", func(t *testing.T) {
		w := newSettingsWorld(t)
		code := w.open(t).Get("code")
		broken := errors.New("broken")
		w.expectMember(workspaces.WorkspaceMember{}, broken)
		_, err := w.i.ExchangeSettings(t.Context(), w.access(), code)
		require.ErrorIs(t, err, broken)
		w.expectPreferences(t)
		w.expectMember(w.admin, nil)
		_, err = w.i.ExchangeSettings(t.Context(), w.access(), code)
		require.NoError(t, err)
	})
}

// Two exchanges read the code and the admin before either uses the code up:
// one gets the admin.
func Test_Instance_ExchangeSettings_atOnce(t *testing.T) {
	w := newSettingsWorld(t)
	code := w.open(t).Get("code")
	w.expectPreferences(t)
	w.m.write.MatchExpectationsInOrder(false)
	var both sync.WaitGroup
	both.Add(2)
	for range 2 {
		w.m.write.ExpectBegin()
		w.m.write.ExpectCommit()
	}
	w.m.workspaces.EXPECT().GetMember(mock.Anything, w.r.workspace, w.admin.UserID, mock.Anything).
		RunAndReturn(func(context.Context, types.IDV7, types.IDV7, ...pgx.Tx) (workspaces.WorkspaceMember, error) {
			both.Done()
			both.Wait()
			return w.admin, nil
		}).Times(2)
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := w.i.ExchangeSettings(t.Context(), w.access(), code)
			errs <- err
		}()
	}
	first, second := <-errs, <-errs
	if first != nil {
		first, second = second, first
	}
	require.NoError(t, first)
	require.ErrorIs(t, second, integrations.ErrInvalidCode)
}
