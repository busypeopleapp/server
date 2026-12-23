package testhelpers

import (
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	cachestoreMock "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	wsMock "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

var workspaceColumns = []string{
	"id",
	"name",
	"slug",
	"description",
	"storage",
	"deleted_at",
	"state",
	"external_id",
	"owner",
	"no_storage",
	"quota",
}

// GetTestWorkspace returns a test workspace for use in tests.
func GetTestWorkspace(t testing.TB, idAndSlug ...string) *wsMock.Workspace {
	t.Helper()

	var wsid types.IDV7
	var slug string
	var err error

	if len(idAndSlug) > 1 {
		wsid, err = types.NewIDV7(idAndSlug[0])
		slug = idAndSlug[1]
	} else {
		wsid, err = types.NewIDV7("e076cc31-16e1-745c-b346-f6fd503c7bb7")
		slug = "test-slug"
	}

	require.NoError(t, err)

	ws := wsMock.NewWorkspace(t)
	ws.On("ID").Return(wsid).Maybe()
	ws.On("NullID").Return(types.NewNullIDV7FromIDV7(&wsid)).Maybe()
	ws.On("Name").Return("Test Workspace").Maybe()
	ws.On("Slug").Return(slug).Maybe()
	ws.On("Description").Return("Test workspace description").Maybe()
	ws.On("Plan").Return(types.NullIDV7{}).Maybe()
	ws.On("Storage").Return(types.NullIDV7{}).Maybe()
	ws.On("DeletedAt").Return((*time.Time)(nil)).Maybe()
	ws.On("State").Return(repository.WorkspaceStateActive).Maybe()
	ws.On("ExternalID").Return((*string)(nil)).Maybe()
	ws.On("Owner").Return(types.NullIDV7{}).Maybe()
	ws.On("URL", mock.Anything).Return("test-slug.example.com", nil).Maybe()
	return ws
}

// GetTestDBWorkspace returns a db test workspace for use in tests.
func GetTestDBWorkspace(t testing.TB, idAndSlug ...string) *repository.Workspace {
	t.Helper()

	var wsid types.IDV7
	var slug string
	var err error

	if len(idAndSlug) > 1 {
		wsid, err = types.NewIDV7(idAndSlug[0])
		slug = idAndSlug[1]
	} else {
		wsid, err = types.NewIDV7("e076cc31-16e1-745c-b346-f6fd503c7bb7")
		slug = "test-slug"
	}

	require.NoError(t, err)

	require.NoError(t, err)
	return &repository.Workspace{
		ID:          wsid,
		Name:        "Test Workspace",
		Slug:        slug,
		Description: db.FromString("Test workspace description"),
		State:       repository.WorkspaceStateActive,
	}
}

// ExpectCacheGetWorkspace sets up the cache.Once expectation for workspace lookup by ID.
// Also sets up the DB read mock for SelectWorkspaceByID.
// If notFound is true, returns an error from cache.Once.
func ExpectCacheGetWorkspace(
	t testing.TB,
	store *cachestoreMock.Storer,
	readMock pgxmock.PgxConnIface,
	id types.IDV7,
	notFound ...bool,
) {
	t.Helper()

	exp := store.On(
		"Once",
		mock.Anything,
		fmt.Sprintf("workspace:id:%s", id.String()),
		mock.Anything,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	)

	if len(notFound) > 0 && notFound[0] {
		exp.Return(db.ErrNoRows).Once()
		return
	}

	wsDB := GetTestDBWorkspace(t)
	readMock.ExpectQuery("-- name: SelectWorkspaceByID").
		WithArgs(id).
		WillReturnRows(pgxmock.NewRows(workspaceColumns).
			AddRow(wsDB.ID, wsDB.Name, wsDB.Slug, wsDB.Description, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false, types.NullIDV7{}),
		).Times(1)

	exp.Return(nil).Run(func(args mock.Arguments) {
		fn, ok := args.Get(4).(cachestore.OnceFn)
		require.True(t, ok)
		v, err := fn(t.Context())
		require.NoError(t, err)
		got, ok := v.(*repository.SelectWorkspaceByIDRow)
		require.True(t, ok)
		dest, _ := args.Get(2).(**repository.SelectWorkspaceByIDRow)
		*dest = got
	}).Once()
}

// ExpectCacheGetWorkspaceBySlug sets up the cache.Once expectation for workspace lookup by slug.
// Also sets up the DB read mock for SelectWorkspaceBySlug.
// If notFound is true, returns an error from cache.Once.
func ExpectCacheGetWorkspaceBySlug(
	t testing.TB,
	store *cachestoreMock.Storer,
	readMock pgxmock.PgxConnIface,
	slug string,
	notFound ...bool,
) {
	t.Helper()

	exp := store.On(
		"Once",
		mock.Anything,
		fmt.Sprintf("workspace:slug:%s", slug),
		mock.Anything,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	)

	if len(notFound) > 0 && notFound[0] {
		exp.Return(db.ErrNoRows).Once()
		return
	}

	wsDB := GetTestDBWorkspace(t)
	readMock.ExpectQuery("-- name: SelectWorkspaceBySlug").
		WithArgs(slug).
		WillReturnRows(pgxmock.NewRows(workspaceColumns).
			AddRow(wsDB.ID, wsDB.Name, wsDB.Slug, wsDB.Description, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false, types.NullIDV7{}),
		).Times(1)

	exp.Return(nil).Run(func(args mock.Arguments) {
		fn, ok := args.Get(4).(cachestore.OnceFn)
		require.True(t, ok)
		v, err := fn(t.Context())
		require.NoError(t, err)
		got, ok := v.(*repository.SelectWorkspaceBySlugRow)
		require.True(t, ok)
		dest, _ := args.Get(2).(**repository.SelectWorkspaceBySlugRow)
		*dest = got
	}).Once()
}
