package exports_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	module "busypeople.tech/server/internal/pkg/exports"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/resources/exports"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandleCreate(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	input := func() exports.CreateInput {
		return exports.CreateInput{WorkspaceID: ws, AuthenticatedUser: authUser(me)}
	}
	params := module.RequestParams{Workspace: ws, User: me, RequestedBy: me}

	t.Run("201 when started, 200 with the pending one", func(t *testing.T) {
		for created, status := range map[bool]int{true: http.StatusCreated, false: http.StatusOK} {
			r, m := getInstance(t)
			id := types.NewIDV7Random()
			m.On("Request", mock.Anything, params).
				Return(module.Export{ID: id, User: me, Status: module.StatusPending}, created, nil).Once()

			resp, err := r.HandleCreate(t.Context(), input())
			require.NoError(t, err)
			assert.Equal(t, status, resp.StatusCode)
			out, ok := resp.Response.(exports.ExportOutput)
			require.True(t, ok)
			assert.Equal(t, id, out.ID)
			assert.Equal(t, "pending", out.Status)
		}
	})

	t.Run("errors", func(t *testing.T) {
		for err, want := range map[error]resterrors.ErrorType{
			module.ErrRateLimited:         resterrors.RateLimit,
			module.ErrNotMember:           resterrors.NotFound,
			workspaces.ErrNoSuchWorkspace: resterrors.NotFound,
		} {
			r, m := getInstance(t)
			m.On("Request", mock.Anything, params).Return(module.Export{}, false, err).Once()

			_, got := r.HandleCreate(t.Context(), input())
			var restErr *resterrors.Error
			require.ErrorAs(t, got, &restErr)
			assert.Equal(t, want, restErr.Type)
		}
	})
}

func Test_Resource_HandleAdminCreate(t *testing.T) {
	r, m := getInstance(t)
	ws, member, admin := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	in := exports.AdminCreateInput{WorkspaceID: ws, UserID: member}
	in.AuthenticatedInstanceAdmin.Session = repository.Session{User: admin}
	m.On("Request", mock.Anything, module.RequestParams{Workspace: ws, User: member, RequestedBy: admin}).
		Return(module.Export{ID: types.NewIDV7Random()}, true, nil).Once()

	resp, err := r.HandleAdminCreate(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, http.StatusCreated, resp.StatusCode)
}

func Test_Resource_HandleList(t *testing.T) {
	r, m := getInstance(t)
	me := types.NewIDV7Random()
	in := exports.ListInput{AuthenticatedUser: authUser(me)}
	m.On("List", mock.Anything, me).
		Return([]module.Export{{ID: types.NewIDV7Random(), Status: module.StatusReady}}, nil).
		Once()

	resp, err := r.HandleList(t.Context(), in)
	require.NoError(t, err)
	out, ok := resp.Response.(exports.ListOutput)
	require.True(t, ok)
	require.Len(t, out.List, 1)
	assert.Equal(t, "ready", out.List[0].Status)
}

func Test_Resource_HandleContent(t *testing.T) {
	me, id := types.NewIDV7Random(), types.NewIDV7Random()
	in := exports.ContentInput{AuthenticatedUser: authUser(me), ExportID: id}

	t.Run("streams the archive as a download", func(t *testing.T) {
		r, m := getInstance(t)
		ready := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
		m.On("Open", mock.Anything, id, me).Return(module.Export{
			ID: id, WorkspaceSlug: "acme", Status: module.StatusReady, ReadyAt: &ready, SizeBytes: new(int64(3)),
		}, io.NopCloser(strings.NewReader("zip")), nil).Once()

		resp, err := r.HandleContent(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, "application/zip", resp.ContentType)
		assert.Equal(t, int64(3), resp.ContentLength)
		assert.Equal(t, "attachment; filename*=UTF-8''busypeople-acme-2026-12-08.zip",
			resp.Headers.Get("Content-Disposition"))
	})

	t.Run("errors", func(t *testing.T) {
		for err, want := range map[error]resterrors.ErrorType{
			module.ErrNoSuchExport: resterrors.NotFound,
			module.ErrUnavailable:  resterrors.NoStorage,
		} {
			r, m := getInstance(t)
			m.On("Open", mock.Anything, id, me).Return(module.Export{}, nil, err).Once()

			_, got := r.HandleContent(t.Context(), in)
			var restErr *resterrors.Error
			require.ErrorAs(t, got, &restErr)
			assert.Equal(t, want, restErr.Type)
		}
	})
}

// authUser is the signed-in user.
func authUser(id types.IDV7) auth.AuthenticatedUser {
	return auth.AuthenticatedUser{Session: repository.Session{User: id}}
}
