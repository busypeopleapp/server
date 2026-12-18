package signin_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resources/signin"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	signinPkg "busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/testhelpers"
)

func TestResources_HandlePostLink(t *testing.T) {
	t.Run("linking needs a recent sign-in", func(t *testing.T) {
		r, _ := getInstance(t)
		in := linkInput(t, signinPkg.IntentLink)
		in.Session.AuthenticatedAt = time.Now().Add(-time.Hour)

		_, err := r.HandlePostLink(t.Context(), in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.RecentAuthRequired, restErr.Type)
	})

	t.Run("returns the address starting the sign-in", func(t *testing.T) {
		r, s := getInstance(t)
		in := linkInput(t, signinPkg.IntentLink)
		s.On("Ticket", mock.Anything, in.User.ID(), in.WorkspaceID, signinPkg.ProviderGoogle, signinPkg.IntentLink, "/me").
			Return("https://api.example.com/auth/google/start?ticket=t", nil).
			Once()

		resp, err := r.HandlePostLink(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(
			t,
			signin.LinkOutput{StartURL: "https://api.example.com/auth/google/start?ticket=t"},
			resp.Response,
		)
	})

	t.Run("confirming it is the user needs no recent sign-in", func(t *testing.T) {
		r, s := getInstance(t)
		in := linkInput(t, signinPkg.IntentReauth)
		in.Session.AuthenticatedAt = time.Now().Add(-time.Hour)
		s.On("Ticket", mock.Anything, in.User.ID(), in.WorkspaceID, signinPkg.ProviderGoogle, signinPkg.IntentReauth, "/me").
			Return("https://api.example.com/auth/google/start?ticket=t", nil).
			Once()

		_, err := r.HandlePostLink(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("a provider the workspace does not offer is forbidden", func(t *testing.T) {
		r, s := getInstance(t)
		in := linkInput(t, signinPkg.IntentLink)
		s.On("Ticket", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return("", signinPkg.ErrNotAllowed).Once()

		_, err := r.HandlePostLink(t.Context(), in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.Forbidden, restErr.Type)
	})
}

func TestResources_HandleGetProviders(t *testing.T) {
	r, s := getInstance(t)
	s.On("Statuses", mock.Anything).Return([]signinPkg.ProviderStatus{{
		Provider: signinPkg.ProviderGoogle, Enabled: true, Configured: true,
		CallbackURL: "https://api.example.com/auth/google/callback",
	}}, nil).Once()

	resp, err := r.HandleGetProviders(t.Context(), signin.GetProvidersInput{})
	require.NoError(t, err)
	out, ok := resp.Response.(signin.ProvidersOutput)
	require.True(t, ok)
	require.Len(t, out.List, 1)
	assert.Equal(t, "Google", out.List[0].Name)
	assert.True(t, out.List[0].Enabled)
}

// linkInput asks for a Google sign-in with intent, from a session signed in
// just now in a workspace.
func linkInput(t *testing.T, intent string) signin.PostLinkInput {
	t.Helper()
	ws := testhelpers.GetTestWorkspace(t)
	in := signin.PostLinkInput{
		Provider: signinPkg.ProviderGoogle, Intent: intent, Return: "/me",
		WorkspaceID:       ws.ID(),
		OptionalWorkspace: workspace.OptionalWorkspace{WorkspaceID: ws.ID(), Workspace: ws},
		User:              testhelpers.GetTestUser(t),
		Session:           *testhelpers.GetTestSession(t),
	}
	in.Session.AuthenticatedAt = time.Now()
	return in
}
