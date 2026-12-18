package identities_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resources/identities"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestResources_HandleGet(t *testing.T) {
	r, s := getInstance(t)
	var in identities.GetInput
	in.User = testhelpers.GetTestUser(t)
	id := types.NewIDV7Random()
	s.On("Identities", mock.Anything, in.User).Return([]signin.LinkedIdentity{{
		ID: id, Provider: signin.ProviderGitHub, Email: "foo@bar.com", Created: time.Now(), Removable: true,
	}}, nil).Once()

	resp, err := r.HandleGet(t.Context(), in)
	require.NoError(t, err)
	out, ok := resp.Response.(identities.ListOutput)
	require.True(t, ok)
	require.Len(t, out.List, 1)
	assert.Equal(t, id, out.List[0].ID)
	assert.Equal(t, "GitHub", out.List[0].Name)
	assert.Nil(t, out.List[0].Connection)
	assert.True(t, out.List[0].Removable)
}

func TestResources_HandleGet_Connection(t *testing.T) {
	r, s := getInstance(t)
	var in identities.GetInput
	in.User = testhelpers.GetTestUser(t)
	conn := &signin.ConnectionRef{ID: types.NewIDV7Random(), Workspace: types.NewIDV7Random(), Name: "Acme SSO"}
	s.On("Identities", mock.Anything, in.User).Return([]signin.LinkedIdentity{{
		ID: types.NewIDV7Random(), Provider: "oidc", Email: "foo@bar.com", Created: time.Now(), Connection: conn,
	}}, nil).Once()

	resp, err := r.HandleGet(t.Context(), in)
	require.NoError(t, err)
	out, ok := resp.Response.(identities.ListOutput)
	require.True(t, ok)
	require.Len(t, out.List, 1)
	assert.Equal(t, "oidc", out.List[0].Provider)
	assert.Equal(t, "Acme SSO", out.List[0].Name)
	require.NotNil(t, out.List[0].Connection)
	assert.Equal(t, conn.ID, out.List[0].Connection.ID)
	assert.Equal(t, conn.Workspace, out.List[0].Connection.Workspace)
}

func TestResources_HandleGet_EmptyFields(t *testing.T) {
	r, s := getInstance(t)
	var in identities.GetInput
	in.User = testhelpers.GetTestUser(t)
	conn := &signin.ConnectionRef{ID: types.NewIDV7Random(), Workspace: types.NewIDV7Random()}
	s.On("Identities", mock.Anything, in.User).Return([]signin.LinkedIdentity{{
		ID: types.NewIDV7Random(), Provider: "ldap:" + conn.ID.String(), Created: time.Now(), Connection: conn,
	}}, nil).Once()

	resp, err := r.HandleGet(t.Context(), in)
	require.NoError(t, err)
	require.NoError(t, rest.Validator.Struct(resp.Response), "an identity without email nor connection name is valid")
}

func TestResources_HandleDelete(t *testing.T) {
	for name, tc := range map[string]struct {
		err    error
		status int
		typ    resterrors.ErrorType
	}{
		"unlinks the identity":            {status: http.StatusNoContent},
		"an identity of someone else":     {err: signin.ErrNoSuchIdentity, typ: resterrors.NotFound},
		"the last way to sign in is kept": {err: signin.ErrLastMethod, typ: resterrors.LastSignInMethod},
	} {
		t.Run(name, func(t *testing.T) {
			r, s := getInstance(t)
			var in identities.DeleteInput
			in.User = testhelpers.GetTestUser(t)
			in.ID = types.NewIDV7Random()
			s.On("Unlink", mock.Anything, in.User, in.ID).Return(tc.err).Once()

			resp, err := r.HandleDelete(t.Context(), in)
			if tc.err == nil {
				require.NoError(t, err)
				assert.Equal(t, tc.status, resp.StatusCode)
				return
			}
			restErr, ok := errors.AsType[*resterrors.Error](err)
			require.True(t, ok)
			assert.Equal(t, tc.typ, restErr.Type)
		})
	}
}
