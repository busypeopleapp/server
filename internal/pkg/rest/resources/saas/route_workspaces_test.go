package saas_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/saas"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	saasPkg "busypeople.tech/server/internal/pkg/saas"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	wsMock "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// acmeInput is the workspace "acme" as the SaaS sends it.
func acmeInput() saas.PutWorkspaceInput {
	return saas.PutWorkspaceInput{
		ExternalID: "acme",
		Name:       "Acme",
		Slug:       "acme",
		Plan:       new("pro"),
		State:      "read_only",
		Owner:      saas.OwnerInput{Email: " Owner@Acme.test", FirstName: " Ada ", LastName: "Lovelace"},
	}
}

// acmeManaged is the managed workspace "acme" with its owner invited.
func acmeManaged(t *testing.T) (saasPkg.Managed, types.IDV7) {
	t.Helper()
	id, owner := types.NewIDV7Random(), types.NewIDV7Random()
	ws := wsMock.NewWorkspace(t)
	ws.On("ID").Return(id).Maybe()
	ws.On("Name").Return("Acme").Maybe()
	ws.On("Slug").Return("acme").Maybe()
	ws.On("URL", mock.Anything).Return("https://acme.example.test", nil).Maybe()
	ws.On("State").Return(repository.WorkspaceStateReadOnly).Maybe()
	ws.On("DeletedAt").Return((*time.Time)(nil)).Maybe()
	ws.On("ExternalID").Return(new("acme")).Maybe()
	expires := time.Now().Add(time.Hour)
	return saasPkg.Managed{
		Workspace: ws,
		Plan:      new("pro"),
		Owner: &saasPkg.Owner{
			User:                owner,
			Email:               "owner@acme.test",
			InvitationLink:      "https://acme.example.test/activate/tok",
			InvitationExpiresAt: &expires,
		},
	}, id
}

func Test_Resources_HandlePutWorkspace(t *testing.T) {
	spec := saasPkg.WorkspaceSpec{
		Name:  "Acme",
		Slug:  "acme",
		Plan:  new("pro"),
		State: repository.WorkspaceStateReadOnly,
		Owner: saasPkg.OwnerSpec{Email: "owner@acme.test", FirstName: "Ada", LastName: "Lovelace"},
	}

	t.Run("created is 201, with the owner's invitation link", func(t *testing.T) {
		r, m := getInstance(t)
		managed, id := acmeManaged(t)
		m.saas.On("PutWorkspace", mock.Anything, "acme", spec).Return(managed, true, nil).Once()

		resp, err := r.HandlePutWorkspace(t.Context(), acmeInput())
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(saas.WorkspaceOutput)
		require.True(t, ok)
		assert.Equal(t, "acme", out.ExternalID)
		assert.Equal(t, id, out.ID)
		assert.Equal(t, "https://acme.example.test", out.URL)
		assert.Equal(t, "read_only", out.State)
		assert.Equal(t, new("pro"), out.Plan)
		require.NotNil(t, out.Owner)
		assert.False(t, out.Owner.Accepted)
		assert.Equal(t, new("https://acme.example.test/activate/tok"), out.Owner.InvitationLink)
	})

	t.Run("updated is 200", func(t *testing.T) {
		r, m := getInstance(t)
		managed, _ := acmeManaged(t)
		m.saas.On("PutWorkspace", mock.Anything, "acme", spec).Return(managed, false, nil).Once()

		resp, err := r.HandlePutWorkspace(t.Context(), acmeInput())
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("an unknown locale is 422 before anything", func(t *testing.T) {
		r, _ := getInstance(t)
		in := acmeInput()
		in.Owner.Locale = new(repository.Locale("xx_XX"))

		_, err := r.HandlePutWorkspace(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	for name, tc := range map[string]struct {
		err  error
		want resterrors.ErrorType
	}{
		"a slug taken is 409":               {workspaces.ErrUsedSlug, resterrors.Conflict},
		"a restore too late is 409":         {workspaces.ErrRestoreTooLate, resterrors.Conflict},
		"a concurrent creation is 409":      {workspaces.ErrUsedExternalID, resterrors.Conflict},
		"an invalid slug is 422":            {workspaces.ErrInvalidSlug, resterrors.InvalidRequest},
		"an unknown plan is 422":            {saasPkg.ErrUnknownPlan, resterrors.InvalidRequest},
		"invalid owner names are 422":       {&workspaces.MemberNameError{Field: "first_name"}, resterrors.InvalidRequest},
		"a plan without room for the owner": {workspaces.ErrQuota, resterrors.PlanQuota},
		"an owner outside the domains":      {workspaces.ErrEmailDomainNotAllowed, resterrors.InvalidRequest},
	} {
		t.Run(name, func(t *testing.T) {
			r, m := getInstance(t)
			m.saas.On("PutWorkspace", mock.Anything, "acme", spec).Return(saasPkg.Managed{}, false, tc.err).Once()

			_, err := r.HandlePutWorkspace(t.Context(), acmeInput())
			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr)
			assert.Equal(t, tc.want, restErr.Type)
		})
	}
}

func Test_Resources_HandleGetWorkspace(t *testing.T) {
	t.Run("returns it", func(t *testing.T) {
		r, m := getInstance(t)
		managed, id := acmeManaged(t)
		m.saas.On("GetWorkspace", mock.Anything, "acme").Return(managed, nil).Once()

		resp, err := r.HandleGetWorkspace(t.Context(), saas.WorkspaceInput{ExternalID: "acme"})
		require.NoError(t, err)
		out, ok := resp.Response.(saas.WorkspaceOutput)
		require.True(t, ok)
		assert.Equal(t, id, out.ID)
	})

	t.Run("an unknown one is 404", func(t *testing.T) {
		r, m := getInstance(t)
		m.saas.On("GetWorkspace", mock.Anything, "acme").Return(saasPkg.Managed{}, workspaces.ErrNoSuchWorkspace).Once()

		_, err := r.HandleGetWorkspace(t.Context(), saas.WorkspaceInput{ExternalID: "acme"})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})
}

func Test_Resources_HandleDeleteWorkspace(t *testing.T) {
	r, m := getInstance(t)
	m.saas.On("DeleteWorkspace", mock.Anything, "acme").Return(nil).Once()

	_, err := r.HandleDeleteWorkspace(t.Context(), saas.WorkspaceInput{ExternalID: "acme"})
	require.NoError(t, err)
}
