package workspaces_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/testhelpers"
)

// requireUnknownLocale checks that `err` is a refused `locale` field.
func requireUnknownLocale(t testing.TB, err error) {
	t.Helper()
	var restErr *resterrors.Error
	require.ErrorAs(t, err, &restErr)
	assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	assert.Contains(t, restErr.Fields, "locale")
}

// outputLocale is the default language in a workspace's answer.
func outputLocale(t testing.TB, resp route.Response) string {
	t.Helper()
	out, ok := resp.Response.(workspaces.WorkspaceOutput)
	require.True(t, ok)
	return out.Locale
}

func Test_Resource_HandlePost_locale(t *testing.T) {
	t.Run("creates the workspace with it and answers it", func(t *testing.T) {
		r, m := getInstance(t)
		m.locale = "fr_FR"
		m.ws.On("Create", t.Context(), wsPkg.CreateParams{Name: "Toto", Locale: repository.LocaleFrFR}).
			Return(testhelpers.GetTestWorkspace(t), nil).Once()
		resp, err := r.HandlePost(t.Context(), workspaces.PostInput{Name: "Toto", Locale: repository.LocaleFrFR})
		require.NoError(t, err)
		assert.Equal(t, "fr_FR", outputLocale(t, resp))
	})

	t.Run("without one, answers the default", func(t *testing.T) {
		r, m := getInstance(t)
		m.ws.On("Create", t.Context(), wsPkg.CreateParams{Name: "Toto"}).
			Return(testhelpers.GetTestWorkspace(t), nil).Once()
		resp, err := r.HandlePost(t.Context(), workspaces.PostInput{Name: "Toto"})
		require.NoError(t, err)
		assert.Equal(t, "en_US", outputLocale(t, resp))
	})

	t.Run("an unknown one is a field error", func(t *testing.T) {
		r, m := getInstance(t)
		m.ws.On("Create", t.Context(), mock.Anything).Return(nil, wsPkg.ErrInvalidLocale).Once()
		_, err := r.HandlePost(t.Context(), workspaces.PostInput{Name: "Toto", Locale: "xx_XX"})
		requireUnknownLocale(t, err)
	})

	t.Run("a workspace created is answered even when its language cannot be read", func(t *testing.T) {
		r, m := getInstance(t)
		m.localeErr = assert.AnError
		m.ws.On("Create", t.Context(), mock.Anything).Return(testhelpers.GetTestWorkspace(t), nil).Once()
		resp, err := r.HandlePost(t.Context(), workspaces.PostInput{Name: "Toto"})
		require.NoError(t, err)
		assert.Empty(t, outputLocale(t, resp))
	})
}

func Test_Resource_HandlePatchID_locale(t *testing.T) {
	t.Run("changes it and answers it", func(t *testing.T) {
		r, m := getInstance(t)
		m.locale = "fr_FR"
		ws := testhelpers.GetTestWorkspace(t)
		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).Return(ws, nil).Once()
		m.ws.On("Update", t.Context(), ws.ID(), wsPkg.UpdateParams{Locale: repository.LocaleFrFR}).
			Return(ws, nil).Once()
		resp, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{ID: ws.ID(), Locale: repository.LocaleFrFR})
		require.NoError(t, err)
		assert.Equal(t, "fr_FR", outputLocale(t, resp))
	})

	t.Run("an unknown one is a field error", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).Return(ws, nil).Once()
		m.ws.On("Update", t.Context(), ws.ID(), mock.Anything).Return(nil, wsPkg.ErrInvalidLocale).Once()
		_, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{ID: ws.ID(), Locale: "xx_XX"})
		requireUnknownLocale(t, err)
	})
}

func Test_Resource_locale_reads(t *testing.T) {
	r, m := getInstance(t)
	m.locale = "fr_FR"
	ws := testhelpers.GetTestWorkspace(t)

	m.ws.On("List", mock.Anything, wsPkg.ListParams{}, mock.Anything).
		Return([]wsPkg.Workspace{ws}, int64(1), nil).Once()
	resp, err := r.HandleGet(t.Context(), workspaces.GetInput{})
	require.NoError(t, err)
	out, ok := resp.Response.(workspaces.WorkspacesOutput)
	require.True(t, ok)
	require.Len(t, out.List, 1)
	assert.Equal(t, "fr_FR", out.List[0].Locale, "instance admins' list")

	m.ws.On("Get", mock.Anything, ws.ID(), mock.Anything).Return(ws, nil).Once()
	resp, err = r.HandleGetByID(t.Context(), workspaces.GetByIDInput{ID: ws.ID()})
	require.NoError(t, err)
	assert.Empty(t, outputLocale(t, resp), "anyone can read a workspace by its id")
}
