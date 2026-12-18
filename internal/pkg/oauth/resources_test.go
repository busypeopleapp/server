package oauth_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
)

func Test_RegisterResource(t *testing.T) {
	for name, spec := range map[string]oauth.ResourceSpec{
		"a name already registered": {Name: notes, Path: "/other", Scopes: []oauth.Scope{"other:read"}},
		"a path already registered": {Name: "other", Path: "/notes", Scopes: []oauth.Scope{"other:read"}},
		"a scope of another":        {Name: "other", Path: "/other", Scopes: []oauth.Scope{notesRead}},
		"no scope":                  {Name: "other", Path: "/other"},
		"an invalid name":           {Name: "Other", Path: "/other", Scopes: []oauth.Scope{"other:read"}},
		"an invalid path":           {Name: "other", Path: "other", Scopes: []oauth.Scope{"other:read"}},
		"the oauth path":            {Name: "other", Path: "/oauth/x", Scopes: []oauth.Scope{"other:read"}},
		"a well-known path":         {Name: "other", Path: "/.well-known", Scopes: []oauth.Scope{"other:read"}},
		"a need of no scope of its own": {
			Name: "other", Path: "/other", Scopes: []oauth.Scope{"other:read", "other:invite"},
			Needs: map[oauth.Scope]oauth.Scope{"other:invite": "other:write"},
		},
		"an invalid scope": {Name: "other", Path: "/other", Scopes: []oauth.Scope{"read"}},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			assert.ErrorIs(t, oauth.RegisterResource(spec), oauth.ErrInvalidRegistration)
		})
	}

	t.Run("lists the resources registered", func(t *testing.T) {
		r, err := oauth.Resource(notes)
		require.NoError(t, err)
		assert.Equal(t, "/notes", r.Path)
		assert.Equal(t, notesRead, r.BaseScope())
		assert.Contains(t, oauth.Resources(), r)
		assert.Subset(t, oauth.AllScopes(), []oauth.Scope{notesRead, notesWrite})
		_, err = oauth.Resource("nothing")
		assert.ErrorIs(t, err, oauth.ErrNoSuchResource)
	})
}

func Test_ResourceSpec_ParseScopes(t *testing.T) {
	r, err := oauth.Resource(notes)
	require.NoError(t, err)

	for name, tc := range map[string]struct {
		in   string
		want []oauth.Scope
		err  error
	}{
		"empty is every scope":           {in: "", want: []oauth.Scope{notesRead, notesWrite}},
		"writing brings reading":         {in: "notes:write", want: []oauth.Scope{notesRead, notesWrite}},
		"reading alone":                  {in: "notes:read", want: []oauth.Scope{notesRead}},
		"unknown scopes are left out":    {in: "openid notes:read profile", want: []oauth.Scope{notesRead}},
		"duplicates are dropped, sorted": {in: "notes:write notes:read notes:write", want: []oauth.Scope{notesRead, notesWrite}},
		"only unknown scopes":            {in: "openid profile", err: oauth.ErrInvalidScope},
	} {
		t.Run(name, func(t *testing.T) {
			got, perr := r.ParseScopes(tc.in)
			if tc.err != nil {
				assert.ErrorIs(t, perr, tc.err)
				return
			}
			require.NoError(t, perr)
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("a scope of another resource", func(t *testing.T) {
		require.NoError(t, oauth.RegisterResource(oauth.ResourceSpec{
			Name: "boards", Path: "/boards", Scopes: []oauth.Scope{"boards:read"},
		}))
		_, perr := r.ParseScopes("notes:read boards:read")
		assert.ErrorIs(t, perr, oauth.ErrInvalidScope)
	})
}

func Test_ResourceSpec_Needs(t *testing.T) {
	const read, write, invite = oauth.Scope("posts:read"), oauth.Scope("posts:write"), oauth.Scope("posts:invite")
	require.NoError(t, oauth.RegisterResource(oauth.ResourceSpec{
		Name: "posts", Path: "/posts", Scopes: []oauth.Scope{read, write, invite},
		Needs: map[oauth.Scope]oauth.Scope{invite: write},
	}))
	r, err := oauth.Resource("posts")
	require.NoError(t, err)
	assert.Equal(t, []oauth.Scope{read}, r.Normalize([]oauth.Scope{invite}), "left out without the one it needs")
	assert.Equal(t, []oauth.Scope{read, write, invite}, r.Normalize([]oauth.Scope{invite, write}))

	f := newFlow(t)
	f.expectClient()
	f.request = f.m.expectSet(t, "oauth:request:", oauth.RequestLifetime)
	params := f.authorizeParams()
	params.Resource, params.Scope = "posts", ""
	req, _, err := f.i.Authorize(t.Context(), params)
	require.NoError(t, err)
	assert.Equal(t, []oauth.Scope{read, write, invite}, req.Scopes)
	f.expectRequest(t)
	_, err = f.i.Answer(t.Context(), oauth.AnswerParams{
		ID: req.ID, Workspace: f.ws, User: f.user, Approve: true, Scopes: []oauth.Scope{read, invite},
	})
	assert.ErrorIs(t, err, oauth.ErrInvalidScope)
}

func Test_Instance_Availability(t *testing.T) {
	ws := types.NewIDV7Random()

	t.Run("available when the plan has the feature and the setting is on", func(t *testing.T) {
		i, m := getInstance(t)
		m.expectAvailable(ws, true)
		a, err := i.Availability(t.Context(), notes, ws)
		require.NoError(t, err)
		assert.True(t, a.Available)
	})

	t.Run("the setting off", func(t *testing.T) {
		i, m := getInstance(t)
		m.expectAvailable(ws, false)
		a, err := i.Availability(t.Context(), notes, ws)
		require.NoError(t, err)
		assert.Equal(t, oauth.Availability{Reason: oauth.ReasonDisabled}, a)
		m.expectAvailable(ws, false)
		assert.ErrorIs(t, i.RequireAvailable(t.Context(), notes, ws), oauth.ErrUnavailable)
	})

	t.Run("a plan without the feature", func(t *testing.T) {
		i, m := getInstance(t)
		m.plans.On("Entitlements", mock.Anything, ws).
			Return(plans.NewEntitlements(plans.NewPlan(&repository.Plan{ID: types.NewIDV7Random()}, nil, nil)), nil).
			Once()
		a, err := i.Availability(t.Context(), notes, ws)
		require.NoError(t, err)
		assert.Equal(t, oauth.Availability{Reason: oauth.ReasonPlan}, a)
	})

	t.Run("an unknown resource", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Availability(t.Context(), "nothing", ws)
		assert.ErrorIs(t, err, oauth.ErrNoSuchResource)
	})
}
