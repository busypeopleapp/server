package workspaces_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePost(t *testing.T) {
	t.Run("happy path with slug", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("Create", t.Context(), mock.MatchedBy(func(p wsPkg.CreateParams) bool {
			return p.Name == "My Workspace" &&
				p.Description == "A description" &&
				p.Slug == "my-workspace" &&
				!p.Plan.Valid &&
				p.Admin == nil
		})).Return(ws, nil).Once()

		resp, err := r.HandlePost(t.Context(), workspaces.PostInput{
			Name:        "My Workspace",
			Description: "A description",
			Slug:        "my-workspace",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)

		out, ok := resp.Response.(workspaces.WorkspaceOutput)
		require.True(t, ok)
		assert.Equal(t, ws.ID(), out.ID)
		assert.Equal(t, ws.Slug(), out.Slug)
	})

	t.Run("happy path without slug", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("Create", t.Context(), mock.MatchedBy(func(p wsPkg.CreateParams) bool {
			return p.Name == "My Workspace" && p.Slug == "" && p.Description == ""
		})).Return(ws, nil).Once()

		resp, err := r.HandlePost(t.Context(), workspaces.PostInput{
			Name: "My Workspace",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)

		out, ok := resp.Response.(workspaces.WorkspaceOutput)
		require.True(t, ok)
		assert.Equal(t, ws.ID(), out.ID)
	})

	t.Run("happy path with quota", func(t *testing.T) {
		r, m := getInstance(t)

		planID := types.NewIDV7Random()
		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("Create", t.Context(), mock.MatchedBy(func(p wsPkg.CreateParams) bool {
			return p.Name == "My Workspace" &&
				p.Plan.Valid && p.Plan.IDV7 == planID
		})).Return(ws, nil).Once()

		resp, err := r.HandlePost(t.Context(), workspaces.PostInput{
			Name: "My Workspace",
			Plan: types.NewNullIDV7FromIDV7(&planID),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("without a storage", func(t *testing.T) {
		r, m := getInstance(t)
		m.ws.On("Create", t.Context(), wsPkg.CreateParams{Name: "My Workspace", NoStorage: true}).
			Return(testhelpers.GetTestWorkspace(t), nil).Once()

		_, err := r.HandlePost(t.Context(), workspaces.PostInput{Name: "My Workspace", NoStorage: true})
		require.NoError(t, err)
	})

	t.Run("a storage and none are refused", func(t *testing.T) {
		r, _ := getInstance(t)
		storage := types.NewIDV7Random()

		_, err := r.HandlePost(t.Context(), workspaces.PostInput{
			Name: "My Workspace", Storage: types.NewNullIDV7FromIDV7(&storage), NoStorage: true,
		})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("invalid slug", func(t *testing.T) {
		r, m := getInstance(t)

		m.ws.On("Create", t.Context(), mock.MatchedBy(func(p wsPkg.CreateParams) bool {
			return p.Slug == "-bad-slug"
		})).Return(nil, wsPkg.ErrInvalidSlug).Once()

		_, err := r.HandlePost(t.Context(), workspaces.PostInput{
			Name: "My Workspace",
			Slug: "-bad-slug",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("used slug", func(t *testing.T) {
		r, m := getInstance(t)

		m.ws.On("Create", t.Context(), mock.MatchedBy(func(p wsPkg.CreateParams) bool {
			return p.Slug == "taken"
		})).Return(nil, wsPkg.ErrUsedSlug).Once()

		_, err := r.HandlePost(t.Context(), workspaces.PostInput{
			Name: "My Workspace",
			Slug: "taken",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
	})

	t.Run("forwards storage to Create", func(t *testing.T) {
		r, m := getInstance(t)

		storageID := types.NewIDV7Random()
		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("Create", t.Context(), mock.MatchedBy(func(p wsPkg.CreateParams) bool {
			return p.Name == "My Workspace" &&
				p.Storage.Valid && p.Storage.IDV7 == storageID
		})).Return(ws, nil).Once()

		resp, err := r.HandlePost(t.Context(), workspaces.PostInput{
			Name:    "My Workspace",
			Storage: types.NewNullIDV7FromIDV7(&storageID),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("invalid storage bubbles 422 with field error", func(t *testing.T) {
		r, m := getInstance(t)

		m.ws.On("Create", t.Context(), mock.Anything).
			Return(nil, wsPkg.ErrInvalidStorage).Once()

		_, err := r.HandlePost(t.Context(), workspaces.PostInput{
			Name: "My Workspace",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("unexpected error", func(t *testing.T) {
		r, m := getInstance(t)

		m.ws.On("Create", t.Context(), mock.MatchedBy(func(p wsPkg.CreateParams) bool {
			return p.Slug == "my-ws"
		})).Return(nil, assert.AnError).Once()

		_, err := r.HandlePost(t.Context(), workspaces.PostInput{
			Name: "My Workspace",
			Slug: "my-ws",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Server, restErr.Type)
	})
}
