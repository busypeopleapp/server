package integrations_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// postedSetup is what the server posts to a setup_url.
type postedSetup struct {
	Code         string     `json:"code"`
	Installation types.IDV7 `json:"installation"`
	APIURL       string     `json:"api_url"`
	ReturnURL    string     `json:"return_url"`
}

// putWorld is a workspace a SaaS puts an integration in, its setting kept
// as the workspace settings do. The integration's row is what the last
// query left.
type putWorld struct {
	*mocks

	i   *integrations.Instance
	ws  types.IDV7
	row row
	// The workspace setting: whether it was ever set, and its value.
	set, on bool
	// instance and features are the two other switches.
	instance bool
	features plans.Entitlements
	// actors are who the admin log entries name.
	actors []*types.IDV7
}

func newPutWorld(t *testing.T) *putWorld {
	t.Helper()
	w := &putWorld{ws: types.NewIDV7Random(), instance: true, features: plans.NewEntitlements(nil)}
	w.i, w.mocks = getInstanceWith(t, publicURL, testhelpers.NewMemoryStore())
	w.row = newRow(w.ws, testManifest())
	w.pending()

	w.settings.EXPECT().GetBool(mock.Anything, integrations.SettingsCategory, integrations.SettingsEnabled).
		RunAndReturn(func(context.Context, settings.Key, settings.Key, ...bool) (bool, error) {
			return w.instance, nil
		}).Maybe()
	w.plans.EXPECT().Entitlements(mock.Anything, w.ws).
		RunAndReturn(func(context.Context, types.IDV7) (plans.Entitlements, error) { return w.features, nil }).Maybe()
	s := w.workspaceSettings.EXPECT()
	s.Bool(mock.Anything, w.ws, integrations.WorkspaceEnabled).
		RunAndReturn(func(context.Context, types.IDV7, workspacesettings.Key) (bool, error) { return w.on, nil }).
		Maybe()
	s.Customized(mock.Anything, w.ws, integrations.WorkspaceEnabled).
		RunAndReturn(func(context.Context, types.IDV7, workspacesettings.Key) (bool, error) { return w.set, nil }).
		Maybe()
	s.SetIfUnset(mock.Anything, mock.Anything, w.ws, integrations.WorkspaceEnabled, "true").
		RunAndReturn(func(context.Context, pgx.Tx, types.IDV7, workspacesettings.Key, string) (string, error) {
			if !w.set {
				w.set, w.on = true, true
			}
			if w.on {
				return "true", nil
			}
			return "false", nil
		}).Maybe()
	s.Forget(mock.Anything, w.ws).Return().Maybe()
	s.Int(mock.Anything, w.ws, integrations.WorkspaceMax).Return(int64(10), nil).Maybe()
	w.workspaces.EXPECT().BuildLink(mock.Anything, types.NewNullIDV7FromIDV7(&w.ws), mock.Anything).
		RunAndReturn(func(_ context.Context, _ types.NullIDV7, path string, _ ...pgx.Tx) (string, error) {
			return "https://app.example" + path, nil
		}).Maybe()
	w.workspaces.On("Get", mock.Anything, w.ws).Return(testhelpers.GetTestWorkspace(t), nil).Maybe()
	w.adminLogs.EXPECT().Create(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, p adminlogs.CreateParams, _ ...pgx.Tx) (*adminlogs.AdminLog, error) {
			w.actors = append(w.actors, p.Admin)
			return nil, nil
		}).Maybe()
	return w
}

// pending has the integration wait for its setup.
func (w *putWorld) pending() {
	w.row.state, w.row.secretHash = "setup_pending", nil
}

// active has the integration set up with a client secret.
func (w *putWorld) active(secret string) {
	w.row.state, w.row.secretHash = "active", hash(secret)
}

// expectFound answers the integration of the manifest URL; none when absent.
func (w *putWorld) expectFound(present bool) {
	rows := pgxmock.NewRows(integrationColumns)
	if present {
		rows = w.row.rows()
	}
	w.write.ExpectQuery("-- name: SelectIntegrationByManifestURL").WithArgs(w.ws, manifestURL).WillReturnRows(rows)
}

// expectCount answers how many integrations the workspace has.
func (w *putWorld) expectCount(conn pgxmock.PgxConnIface, n int64) {
	conn.ExpectQuery("-- name: CountIntegrations").WithArgs(w.ws).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(n))
}

// expectInsert expects the integration to be inserted, failing with err
// when not nil.
func (w *putWorld) expectInsert(t *testing.T, err error) {
	t.Helper()
	w.expectCount(w.read, 2)
	w.expectFetch(testManifest())
	w.write.ExpectBegin()
	w.expectFound(false)
	w.expectCount(w.write, 2)
	w.expectFound(false)
	w.users.On("Create", mock.Anything, mock.MatchedBy(func(p users.CreateParams) bool {
		return p.Bot && p.Active && p.Admin == nil
	}), mock.Anything).Return(testhelpers.GetTestUser(t, w.row.bot), nil).Once()
	w.write.ExpectQuery("-- name: SelectIntegrationHandles").WithArgs(w.ws, types.IDV7{}, "notes-bot").
		WillReturnRows(pgxmock.NewRows([]string{"handle"}))
	insert := w.write.ExpectQuery("-- name: InsertIntegration :one").
		WithArgs(w.ws, w.row.bot, manifestURL, "notes-bot", manifestArg{testManifest()}, testManifest().Digest(),
			types.NullIDV7{})
	if err != nil {
		insert.WillReturnError(err)
		w.write.ExpectRollback()
		return
	}
	insert.WillReturnRows(w.row.rows())
	w.workspaces.On("AddBot", mock.Anything, workspaces.AddBotParams{
		Workspace: w.ws, User: w.row.bot, Name: "Notes bot",
	}, mock.Anything).Return(nil).Once()
	w.expectChanged()
	w.write.ExpectCommit()
}

// expectEnable expects the transaction turning the setting on, for an
// integration added earlier.
func (w *putWorld) expectEnable() {
	w.write.ExpectBegin()
	w.write.ExpectCommit()
}

// expectSetup has the integration answer a setup: what it does, then its
// status, or an error.
func (w *putWorld) expectSetup(
	t *testing.T,
	reach integrations.WebhookReach,
	answer func(ctx context.Context, s postedSetup) (int, error),
) {
	t.Helper()
	w.sender.EXPECT().Send(mock.Anything, w.row.manifest.SetupURL, mock.Anything, mock.Anything, reach).
		RunAndReturn(func(
			ctx context.Context, _ string, h http.Header, body []byte, _ integrations.WebhookReach,
		) (int, error) {
			assert.Equal(t, "application/json", h.Get("Content-Type"))
			var s postedSetup
			require.NoError(t, json.Unmarshal(body, &s))
			require.NotEmpty(t, s.Code)
			assert.Equal(t, w.row.id, s.Installation)
			assert.Equal(t, publicURL, s.APIURL)
			assert.Equal(t, "https://app.example/workspace/integrations/"+w.row.id.String(), s.ReturnURL)
			return answer(ctx, s)
		}).Once()
}

// exchange exchanges a code, as the integration does before it answers.
func (w *putWorld) exchange(t *testing.T, code string) {
	t.Helper()
	w.write.ExpectBegin()
	w.write.ExpectQuery("-- name: SelectIntegrationForUpdate").WithArgs(w.row.id, w.ws).WillReturnRows(w.row.rows())
	w.write.ExpectExec("-- name: DeleteIntegrationTokens").WithArgs(w.row.id).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
	var kept []byte
	w.write.ExpectQuery("-- name: ActivateIntegration").WithArgs(secretArg{&kept}, w.row.id).
		WillReturnRows(w.row.rows())
	w.expectChanged()
	w.write.ExpectCommit()
	c, err := w.i.Exchange(t.Context(), code)
	require.NoError(t, err)
	assert.Equal(t, hash(c.ClientSecret), kept)
	w.active(c.ClientSecret)
}

// expectUndo expects a failed setup to be undone: the credentials dropped
// when reset.
func (w *putWorld) expectUndo(reset bool) {
	w.write.ExpectBegin()
	w.write.ExpectQuery("-- name: SelectIntegrationForUpdate").WithArgs(w.row.id, w.ws).WillReturnRows(w.row.rows())
	if reset {
		w.write.ExpectExec("-- name: DeleteIntegrationTokens").WithArgs(w.row.id).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		w.pending()
		w.write.ExpectQuery("-- name: ResetIntegrationSecret").WithArgs(w.row.id).WillReturnRows(w.row.rows())
		w.expectChanged()
	}
	w.write.ExpectCommit()
}

// confirm is an integration that exchanges the code, then answers 204.
func (w *putWorld) confirm(t *testing.T) func(context.Context, postedSetup) (int, error) {
	t.Helper()
	return func(_ context.Context, s postedSetup) (int, error) {
		w.exchange(t, s.Code)
		w.expectFound(true)
		return http.StatusNoContent, nil
	}
}

// retry puts the integration again, which sets it up.
func (w *putWorld) retry(t *testing.T) {
	t.Helper()
	w.expectFound(true)
	w.expectEnable()
	w.expectSetup(t, integrations.ReachPublic, w.confirm(t))
	in, added, err := w.i.Put(t.Context(), w.ws, manifestURL)
	require.NoError(t, err)
	assert.False(t, added)
	assert.True(t, in.SetUp)
	w.met(t)
}

// met checks that every query expected ran.
func (w *putWorld) met(t *testing.T) {
	t.Helper()
	require.NoError(t, w.write.ExpectationsWereMet())
	require.NoError(t, w.read.ExpectationsWereMet())
}

func Test_Instance_Put(t *testing.T) {
	t.Run("not there: added, then set up, without an admin", func(t *testing.T) {
		w := newPutWorld(t)
		w.expectFound(false)
		w.expectInsert(t, nil)
		w.expectSetup(t, integrations.ReachPublic, w.confirm(t))

		in, added, err := w.i.Put(t.Context(), w.ws, manifestURL)
		require.NoError(t, err)
		assert.True(t, added)
		assert.True(t, in.SetUp)
		assert.Equal(t, w.row.id, in.ID)
		assert.True(t, w.set && w.on, "nobody had set it: integrations are turned on")
		assert.Len(t, w.actors, 2, "added, set up")
		for _, a := range w.actors {
			assert.Nil(t, a)
		}
		w.workspaceSettings.AssertCalled(t, "Forget", mock.Anything, w.ws)
		w.met(t)
	})

	t.Run("waiting for its setup: set up", func(t *testing.T) {
		newPutWorld(t).retry(t)
	})

	t.Run("active: nothing changes, even with integrations off", func(t *testing.T) {
		w := newPutWorld(t)
		w.active("secret")
		w.instance = false
		w.expectFound(true)
		in, added, err := w.i.Put(t.Context(), w.ws, manifestURL)
		require.NoError(t, err)
		assert.False(t, added)
		assert.True(t, in.SetUp)
		assert.False(t, w.set)
		w.met(t)
	})

	t.Run("removed by an admin: never brought back", func(t *testing.T) {
		w := newPutWorld(t)
		w.row.removedAt = time.Now()
		w.expectFound(true)
		in, added, err := w.i.Put(t.Context(), w.ws, manifestURL)
		require.NoError(t, err)
		assert.False(t, added)
		assert.NotNil(t, in.RemovedAt)
		assert.False(t, w.set)
		w.met(t)
	})

	t.Run("two at once: added once", func(t *testing.T) {
		w := newPutWorld(t)
		w.expectFound(false)
		w.expectInsert(t, &pgconn.PgError{Code: "23505"})
		w.retry(t)
	})

	t.Run("a local integration, when they are allowed", func(t *testing.T) {
		w := newPutWorld(t)
		calls := w.settings.ExpectedCalls
		w.settings.ExpectedCalls = nil
		w.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsAllowLocal).
			Return(true, nil)
		w.settings.ExpectedCalls = append(w.settings.ExpectedCalls, calls...)
		w.row.manifest.SetupURL = "http://localhost:8080/setup"
		w.expectFound(true)
		w.expectEnable()
		w.expectSetup(t, integrations.ReachLocal, w.confirm(t))
		_, _, err := w.i.Put(t.Context(), w.ws, manifestURL)
		require.NoError(t, err)
	})
}

func Test_Instance_Put_refused(t *testing.T) {
	for name, tc := range map[string]struct {
		off  func(w *putWorld)
		want integrations.StoppedBy
	}{
		"off on the instance": {func(w *putWorld) { w.instance = false }, integrations.StoppedByInstance},
		"off in the plan": {func(w *putWorld) {
			w.features = plans.NewEntitlements(&plans.Plan{})
		}, integrations.StoppedByPlan},
		"off by an admin": {func(w *putWorld) { w.set = true }, integrations.StoppedByWorkspace},
	} {
		for state, present := range map[string]bool{"not there": false, "waiting for its setup": true} {
			t.Run(name+", "+state, func(t *testing.T) {
				w := newPutWorld(t)
				tc.off(w)
				w.expectFound(present)
				_, _, err := w.i.Put(t.Context(), w.ws, manifestURL)
				var off *integrations.UnavailableError
				require.ErrorAs(t, err, &off)
				assert.Equal(t, tc.want, off.By)
				assert.False(t, w.on)
				w.met(t)
			})
		}
	}

	t.Run("an admin turned them off, the cache does not tell yet", func(t *testing.T) {
		w := newPutWorld(t)
		w.workspaceSettings.ExpectedCalls = nil
		w.workspaceSettings.On("Bool", mock.Anything, w.ws, integrations.WorkspaceEnabled).Return(false, nil)
		w.workspaceSettings.On("Customized", mock.Anything, w.ws, integrations.WorkspaceEnabled).Return(false, nil)
		w.workspaceSettings.On("SetIfUnset", mock.Anything, mock.Anything, w.ws, integrations.WorkspaceEnabled, "true").
			Return("false", nil)
		w.expectFound(true)
		w.write.ExpectBegin()
		w.write.ExpectRollback()
		_, _, err := w.i.Put(t.Context(), w.ws, manifestURL)
		require.ErrorIs(t, err, integrations.ErrUnavailable)
		w.met(t)
	})

	for name, tc := range map[string]struct {
		count    int64
		manifest []byte
		fetchErr error
		want     error
	}{
		"as many as it may":       {count: 10, want: integrations.ErrLimit},
		"an unreachable manifest": {fetchErr: errors.New("timeout"), want: integrations.ErrUnreachable},
		"an invalid manifest":     {manifest: []byte(`{"name": "x"}`), want: integrations.ErrInvalidManifest},
	} {
		t.Run(name, func(t *testing.T) {
			w := newPutWorld(t)
			w.expectFound(false)
			w.expectCount(w.read, tc.count)
			if tc.count == 0 {
				w.fetcher.On("Fetch", mock.Anything, manifestURL, false).Return(tc.manifest, tc.fetchErr).Once()
			}
			_, _, err := w.i.Put(t.Context(), w.ws, manifestURL)
			require.ErrorIs(t, err, tc.want)
			assert.False(t, w.set, "integrations are not turned on for nothing")
			w.met(t)
		})
	}
}

func Test_Instance_Put_setupFailed(t *testing.T) {
	// put runs a setup that fails, and answers the code it had.
	put := func(t *testing.T, w *putWorld, status int, sendErr error, before func(s postedSetup)) string {
		t.Helper()
		var code string
		w.expectFound(true)
		w.expectEnable()
		w.expectSetup(t, integrations.ReachPublic, func(_ context.Context, s postedSetup) (int, error) {
			code = s.Code
			before(s)
			return status, sendErr
		})
		_, added, err := w.i.Put(t.Context(), w.ws, manifestURL)
		var failed *integrations.SetupError
		require.ErrorAs(t, err, &failed)
		require.ErrorIs(t, err, integrations.ErrSetupFailed)
		assert.Equal(t, status, failed.Status)
		assert.False(t, added)
		w.met(t)
		return code
	}

	for name, tc := range map[string]struct {
		status int
		err    error
	}{
		"no answer":       {0, errors.New("timeout")},
		"an error":        {http.StatusInternalServerError, nil},
		"another success": {http.StatusOK, nil},
		"a redirect":      {http.StatusFound, nil},
	} {
		t.Run(name+" before the exchange", func(t *testing.T) {
			w := newPutWorld(t)
			code := put(t, w, tc.status, tc.err, func(postedSetup) { w.expectUndo(false) })
			_, err := w.i.Exchange(t.Context(), code)
			require.ErrorIs(t, err, integrations.ErrInvalidCode, "too late")
			w.retry(t)
		})

		t.Run(name+" after the exchange", func(t *testing.T) {
			w := newPutWorld(t)
			put(t, w, tc.status, tc.err, func(s postedSetup) {
				w.exchange(t, s.Code)
				w.expectUndo(true)
			})
			for _, a := range w.actors {
				assert.Nil(t, a)
			}
			w.retry(t)
		})
	}

	t.Run("confirmed without an exchange", func(t *testing.T) {
		w := newPutWorld(t)
		put(t, w, http.StatusNoContent, nil, func(postedSetup) {
			w.expectFound(true)
			w.expectUndo(false)
		})
		w.retry(t)
	})

	t.Run("the setup an admin finished meanwhile stays", func(t *testing.T) {
		w := newPutWorld(t)
		put(t, w, http.StatusBadGateway, nil, func(s postedSetup) {
			w.active("the admin's")
			// The code no longer replaces it.
			w.write.ExpectBegin()
			w.write.ExpectQuery("-- name: SelectIntegrationForUpdate").WithArgs(w.row.id, w.ws).
				WillReturnRows(w.row.rows())
			w.write.ExpectRollback()
			_, err := w.i.Exchange(t.Context(), s.Code)
			require.ErrorIs(t, err, integrations.ErrInvalidCode)
			w.expectUndo(false)
		})
	})

	t.Run("a setup an admin finished after the exchange stays", func(t *testing.T) {
		w := newPutWorld(t)
		put(t, w, http.StatusInternalServerError, nil, func(s postedSetup) {
			w.exchange(t, s.Code)
			w.active("the admin's")
			w.expectUndo(false)
		})
	})

	t.Run("removed meanwhile", func(t *testing.T) {
		w := newPutWorld(t)
		put(t, w, http.StatusInternalServerError, nil, func(postedSetup) {
			w.row.removedAt = time.Now()
			w.write.ExpectBegin()
			w.write.ExpectQuery("-- name: SelectIntegrationForUpdate").WithArgs(w.row.id, w.ws).
				WillReturnRows(w.row.rows())
			w.write.ExpectRollback()
		})
	})

	t.Run("an exchange under way when the server gives up gives nothing", func(t *testing.T) {
		w := newPutWorld(t)
		reached, resume, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
		const get = "Get"
		var others []*mock.Call
		for _, c := range w.workspaces.ExpectedCalls {
			if c.Method != get {
				others = append(others, c)
			}
		}
		w.workspaces.ExpectedCalls = others
		w.workspaces.On(get, mock.Anything, w.ws).Run(func(mock.Arguments) {
			close(reached)
			<-resume
		}).Return(testhelpers.GetTestWorkspace(t), nil).Once()
		put(t, w, 0, errors.New("timeout"), func(s postedSetup) {
			go func() {
				_, err := w.i.Exchange(context.WithoutCancel(t.Context()), s.Code)
				done <- err
			}()
			<-reached
			w.expectUndo(false)
		})
		w.write.ExpectBegin()
		w.write.ExpectQuery("-- name: SelectIntegrationForUpdate").WithArgs(w.row.id, w.ws).
			WillReturnRows(w.row.rows())
		w.write.ExpectRollback()
		close(resume)
		require.ErrorIs(t, <-done, integrations.ErrInvalidCode)
		w.met(t)
	})

	t.Run("undone when the caller gave up", func(t *testing.T) {
		w := newPutWorld(t)
		ctx, cancel := context.WithCancel(t.Context())
		w.expectFound(true)
		w.expectEnable()
		w.expectSetup(t, integrations.ReachPublic, func(ctx context.Context, s postedSetup) (int, error) {
			w.exchange(t, s.Code)
			cancel()
			w.expectUndo(true)
			return 0, ctx.Err()
		})
		_, _, err := w.i.Put(ctx, w.ws, manifestURL)
		require.ErrorIs(t, err, integrations.ErrSetupFailed)
		w.met(t)
	})
}
