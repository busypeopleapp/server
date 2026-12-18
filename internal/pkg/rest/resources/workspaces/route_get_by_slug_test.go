package workspaces_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/signin"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleGetBySlug(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("GetBySlug", t.Context(), "test-slug", mock.Anything).
			Return(ws, nil).Once()
		m.signin.On("PasswordAllowed", mock.Anything, ws.ID()).Return(true, nil).Once()
		m.signin.On("WorkspaceProviders", mock.Anything, ws.ID()).Return([]string{"google", "github"}, nil).Once()
		connID := types.NewIDV7Random()
		m.signin.On("WorkspaceConnections", mock.Anything, ws.ID()).Return([]signin.ConnectionStatus{{
			ID: connID, Kind: "oidc", Name: "Acme SSO", StartURL: "https://api.example.com/auth/sso/x/start",
		}}, nil).Once()
		m.signin.On("StartURL", "google", ws.ID()).Return("https://api/auth/google/start").Once()
		m.signin.On("StartURL", "github", ws.ID()).Return("https://api/auth/github/start").Once()

		resp, err := r.HandleGetBySlug(t.Context(), workspaces.GetBySlugInput{
			Slug: "test-slug",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(workspaces.WorkspaceBySlugOutput)
		require.True(t, ok)
		assert.Equal(t, ws.ID(), out.ID)
		assert.Equal(t, workspaces.SignInOutput{
			Password: true,
			Providers: []workspaces.SignInProviderOutput{
				{ID: "google", Name: "Google", StartURL: "https://api/auth/google/start"},
				{ID: "github", Name: "GitHub", StartURL: "https://api/auth/github/start"},
			},
			Connections: []workspaces.SignInConnectionOutput{
				{
					ID:       connID.String(),
					Kind:     "oidc",
					Name:     "Acme SSO",
					StartURL: "https://api.example.com/auth/sso/x/start",
				},
			},
		}, out.SignIn)
	})

	t.Run("without password, with no provider", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("GetBySlug", t.Context(), "test-slug", mock.Anything).Return(ws, nil).Once()
		m.signin.On("PasswordAllowed", mock.Anything, ws.ID()).Return(false, nil).Once()
		m.signin.On("WorkspaceProviders", mock.Anything, ws.ID()).Return([]string{}, nil).Once()
		m.signin.On("WorkspaceConnections", mock.Anything, ws.ID()).Return([]signin.ConnectionStatus{}, nil).Once()

		resp, err := r.HandleGetBySlug(t.Context(), workspaces.GetBySlugInput{Slug: "test-slug"})
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.WorkspaceBySlugOutput)
		require.True(t, ok)
		assert.False(t, out.SignIn.Password)
		assert.Empty(t, out.SignIn.Providers)
	})

	t.Run("not found", func(t *testing.T) {
		r, m := getInstance(t)

		m.ws.On("GetBySlug", t.Context(), "unknown-slug", mock.Anything).
			Return(nil, wsPkg.ErrNoSuchWorkspace).Once()

		_, err := r.HandleGetBySlug(t.Context(), workspaces.GetBySlugInput{
			Slug: "unknown-slug",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("unexpected error", func(t *testing.T) {
		r, m := getInstance(t)

		expectedErr := errors.New("database failure")

		m.ws.On("GetBySlug", t.Context(), "some-slug", mock.Anything).
			Return(nil, expectedErr).Once()

		_, err := r.HandleGetBySlug(t.Context(), workspaces.GetBySlugInput{
			Slug: "some-slug",
		})
		require.ErrorIs(t, err, expectedErr)
	})
}
