package workspaces_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	cachestoreMock "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
)

// expectCacheDeleteMemberInfos stages the cache invalidation that
// post-commit mutation paths fire on the workspace_member_infos key.
func expectCacheDeleteMemberInfos(m mocks, user, workspace types.IDV7) {
	m.store.On(
		"Delete",
		mock.Anything,
		fmt.Sprintf("workspace_member_infos:%s:%s", user.String(), workspace.String()),
	).Return().Once()
}

// expectCacheMemberInfos sets up a cache.Once mock for GetMemberInfos.
// It invokes the callback so the pgxmock DB expectation is consumed.
func expectCacheMemberInfos(
	t testing.TB,
	store *cachestoreMock.Storer,
	user types.IDV7,
	workspace types.IDV7,
	returnErr error,
) {
	t.Helper()

	var row *repository.UsersWorkspace
	exp := store.On(
		"Once",
		mock.Anything,
		fmt.Sprintf("workspace_member_infos:%s:%s", user.String(), workspace.String()),
		&row,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	)

	if returnErr != nil {
		exp.Return(returnErr).Once()
		return
	}

	exp.Return(nil).Run(func(args mock.Arguments) {
		fn, ok := args.Get(4).(cachestore.OnceFn)
		require.True(t, ok)
		v, err := fn(context.Background())
		require.NoError(t, err)
		got, ok := v.(*repository.UsersWorkspace)
		require.True(t, ok)
		dest := args.Get(2).(**repository.UsersWorkspace)
		*dest = got
	}).Once()
}

func Test_Workspace_GetMemberInfos(t *testing.T) {
	ws, mk := getWorkspace(t)
	date := time.Date(1982, 4, 9, 15, 10, 10, 50, time.UTC)

	t.Run("happy path", func(t *testing.T) {
		userID := types.NewIDV7Random()

		mk.read.ExpectQuery("-- name: SelectUserWorkspaceInfos").
			WithArgs(userID, ws.ID()).
			WillReturnRows(
				mk.read.NewRows(
					[]string{
						"user",
						"workspace",
						"active",
						"added_on",
						"is_admin",
						"invited_at",
						"position",
						"picture",
						"picture_color",
					},
				).AddRow(
					userID, ws.ID(), true, date, false, pgtype.Timestamptz{}, pgtype.Text{}, nil, nil,
				),
			)
		expectCacheMemberInfos(t, mk.store, userID, ws.ID(), nil)

		infos, err := ws.GetMemberInfos(t.Context(), userID)
		require.NoError(t, err)
		require.NotNil(t, infos)
		assert.True(t, infos.Active)
		assert.False(t, infos.Admin)
		assert.Equal(t, date, infos.Since)
	})

	t.Run("not member", func(t *testing.T) {
		userID := types.NewIDV7Random()

		expectCacheMemberInfos(t, mk.store, userID, ws.ID(), db.ErrNoRows)

		infos, err := ws.GetMemberInfos(t.Context(), userID)
		require.NoError(t, err)
		require.Nil(t, infos)
	})

	t.Run("db error", func(t *testing.T) {
		userID := types.NewIDV7Random()

		expectCacheMemberInfos(t, mk.store, userID, ws.ID(), assert.AnError)

		infos, err := ws.GetMemberInfos(t.Context(), userID)
		require.ErrorIs(t, err, db.ErrDB)
		require.Nil(t, infos)
	})
}

func Test_Workspace_IsMember(t *testing.T) {
	ws, mk := getWorkspace(t)
	date := time.Date(1982, 4, 9, 15, 10, 10, 50, time.UTC)

	t.Run("is member", func(t *testing.T) {
		userID := types.NewIDV7Random()

		mk.read.ExpectQuery("-- name: SelectUserWorkspaceInfos").
			WithArgs(userID, ws.ID()).
			WillReturnRows(
				mk.read.NewRows(
					[]string{
						"user",
						"workspace",
						"active",
						"added_on",
						"is_admin",
						"invited_at",
						"position",
						"picture",
						"picture_color",
					},
				).AddRow(
					userID, ws.ID(), true, date, false, pgtype.Timestamptz{}, pgtype.Text{}, nil, nil,
				),
			)
		expectCacheMemberInfos(t, mk.store, userID, ws.ID(), nil)

		isMember, err := ws.IsMember(t.Context(), userID)
		require.NoError(t, err)
		assert.True(t, isMember)
	})

	t.Run("member but not active", func(t *testing.T) {
		userID := types.NewIDV7Random()

		mk.read.ExpectQuery("-- name: SelectUserWorkspaceInfos").
			WithArgs(userID, ws.ID()).
			WillReturnRows(
				mk.read.NewRows(
					[]string{
						"user",
						"workspace",
						"active",
						"added_on",
						"is_admin",
						"invited_at",
						"position",
						"picture",
						"picture_color",
					},
				).AddRow(
					userID, ws.ID(), false, date, false, pgtype.Timestamptz{}, pgtype.Text{}, nil, nil,
				),
			)
		expectCacheMemberInfos(t, mk.store, userID, ws.ID(), nil)

		isMember, err := ws.IsMember(t.Context(), userID)
		require.NoError(t, err)
		assert.False(t, isMember)
	})

	t.Run("not member", func(t *testing.T) {
		userID := types.NewIDV7Random()

		expectCacheMemberInfos(t, mk.store, userID, ws.ID(), db.ErrNoRows)

		isMember, err := ws.IsMember(t.Context(), userID)
		require.NoError(t, err)
		assert.False(t, isMember)
	})

	t.Run("db error", func(t *testing.T) {
		userID := types.NewIDV7Random()

		expectCacheMemberInfos(t, mk.store, userID, ws.ID(), assert.AnError)

		isMember, err := ws.IsMember(t.Context(), userID)
		require.ErrorIs(t, err, db.ErrDB)
		require.False(t, isMember)
	})
}

func Test_Workspace_IsAdmin(t *testing.T) {
	ws, mk := getWorkspace(t)
	date := time.Date(1982, 4, 9, 15, 10, 10, 50, time.UTC)

	t.Run("is admin", func(t *testing.T) {
		userID := types.NewIDV7Random()

		mk.read.ExpectQuery("-- name: SelectUserWorkspaceInfos").
			WithArgs(userID, ws.ID()).
			WillReturnRows(
				mk.read.NewRows(
					[]string{
						"user",
						"workspace",
						"active",
						"added_on",
						"is_admin",
						"invited_at",
						"position",
						"picture",
						"picture_color",
					},
				).AddRow(
					userID, ws.ID(), true, date, true, pgtype.Timestamptz{}, pgtype.Text{}, nil, nil,
				),
			)
		expectCacheMemberInfos(t, mk.store, userID, ws.ID(), nil)

		isAdmin, err := ws.IsAdmin(t.Context(), userID)
		require.NoError(t, err)
		assert.True(t, isAdmin)
	})

	t.Run("member but not active", func(t *testing.T) {
		userID := types.NewIDV7Random()

		mk.read.ExpectQuery("-- name: SelectUserWorkspaceInfos").
			WithArgs(userID, ws.ID()).
			WillReturnRows(
				mk.read.NewRows(
					[]string{
						"user",
						"workspace",
						"active",
						"added_on",
						"is_admin",
						"invited_at",
						"position",
						"picture",
						"picture_color",
					},
				).AddRow(
					userID, ws.ID(), false, date, true, pgtype.Timestamptz{}, pgtype.Text{}, nil, nil,
				),
			)
		expectCacheMemberInfos(t, mk.store, userID, ws.ID(), nil)

		isAdmin, err := ws.IsAdmin(t.Context(), userID)
		require.NoError(t, err)
		assert.False(t, isAdmin)
	})

	t.Run("member active but not admin", func(t *testing.T) {
		userID := types.NewIDV7Random()

		mk.read.ExpectQuery("-- name: SelectUserWorkspaceInfos").
			WithArgs(userID, ws.ID()).
			WillReturnRows(
				mk.read.NewRows(
					[]string{
						"user",
						"workspace",
						"active",
						"added_on",
						"is_admin",
						"invited_at",
						"position",
						"picture",
						"picture_color",
					},
				).AddRow(
					userID, ws.ID(), true, date, false, pgtype.Timestamptz{}, pgtype.Text{}, nil, nil,
				),
			)
		expectCacheMemberInfos(t, mk.store, userID, ws.ID(), nil)

		isAdmin, err := ws.IsAdmin(t.Context(), userID)
		require.NoError(t, err)
		assert.False(t, isAdmin)
	})

	t.Run("not member", func(t *testing.T) {
		userID := types.NewIDV7Random()

		expectCacheMemberInfos(t, mk.store, userID, ws.ID(), db.ErrNoRows)

		isAdmin, err := ws.IsAdmin(t.Context(), userID)
		require.NoError(t, err)
		require.False(t, isAdmin)
	})

	t.Run("db error", func(t *testing.T) {
		userID := types.NewIDV7Random()

		expectCacheMemberInfos(t, mk.store, userID, ws.ID(), assert.AnError)

		isAdmin, err := ws.IsAdmin(t.Context(), userID)
		require.ErrorIs(t, err, db.ErrDB)
		require.False(t, isAdmin)
	})
}

func Test_Instance_IsMember(t *testing.T) {
	date := time.Date(1982, 4, 9, 15, 10, 10, 50, time.UTC)
	// ExpectCacheGetWorkspace returns a workspace with this fixed ID.
	dbWS := testhelpers.GetTestDBWorkspace(t)

	t.Run("is active member", func(t *testing.T) {
		i, mk := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()

		testhelpers.ExpectCacheGetWorkspace(t, mk.store, mk.read, wsID)
		mk.read.ExpectQuery("-- name: SelectUserWorkspaceInfos").
			WithArgs(userID, dbWS.ID).
			WillReturnRows(mk.read.NewRows(
				[]string{
					"user",
					"workspace",
					"active",
					"added_on",
					"is_admin",
					"invited_at",
					"position",
					"picture",
					"picture_color",
				},
			).AddRow(userID, dbWS.ID, true, date, false, pgtype.Timestamptz{}, pgtype.Text{}, nil, nil))
		expectCacheMemberInfos(t, mk.store, userID, dbWS.ID, nil)

		isMember, err := i.IsMember(t.Context(), wsID, userID)
		require.NoError(t, err)
		assert.True(t, isMember)
	})

	t.Run("not a member", func(t *testing.T) {
		i, mk := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()

		testhelpers.ExpectCacheGetWorkspace(t, mk.store, mk.read, wsID)
		expectCacheMemberInfos(t, mk.store, userID, dbWS.ID, db.ErrNoRows)

		isMember, err := i.IsMember(t.Context(), wsID, userID)
		require.NoError(t, err)
		assert.False(t, isMember)
	})

	t.Run("workspace not found", func(t *testing.T) {
		i, mk := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()

		testhelpers.ExpectCacheGetWorkspace(t, mk.store, mk.read, wsID, true)

		isMember, err := i.IsMember(t.Context(), wsID, userID)
		require.ErrorIs(t, err, workspaces.ErrNoSuchWorkspace)
		assert.False(t, isMember)
	})

	t.Run("db error on member lookup", func(t *testing.T) {
		i, mk := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()

		testhelpers.ExpectCacheGetWorkspace(t, mk.store, mk.read, wsID)
		expectCacheMemberInfos(t, mk.store, userID, dbWS.ID, assert.AnError)

		isMember, err := i.IsMember(t.Context(), wsID, userID)
		require.ErrorIs(t, err, db.ErrDB)
		assert.False(t, isMember)
	})
}

func Test_Instance_AddMember(t *testing.T) {
	const (
		firstName = "Alice"
		lastName  = "Anderson"
	)
	// usersNameColumns matches RETURNING * for users_names. UpsertUserNames
	// returns 7 columns in this order.
	usersNameColumns := []string{
		"user", "workspace", "title", "first_name", "middle_name", "last_name", "nickname",
	}
	names := func() workspaces.MemberNames {
		return workspaces.MemberNames{FirstName: new(firstName), LastName: new(lastName)}
	}

	// expectUpsertNamesAndCacheDelete stages the workspace-scoped names
	// upsert performed inside the AddMember transaction, plus the
	// matching cache invalidation that runs once the row is written.
	expectUpsertNamesAndCacheDelete := func(m mocks, wsID, userID types.IDV7) {
		t.Helper()
		wsNullID := types.NewNullIDV7FromIDV7(&wsID)
		m.write.ExpectQuery("-- name: UpsertUserNames").
			WithArgs(
				userID,
				wsNullID,
				pgtype.Text{}, // title
				pgtype.Text{Valid: true, String: firstName}, // first_name
				pgtype.Text{}, // middle_name
				pgtype.Text{Valid: true, String: lastName}, // last_name
				pgtype.Text{}, // nickname
				pgtype.Bool{}, pgtype.Bool{}, pgtype.Bool{}, pgtype.Bool{}, pgtype.Bool{},
			).
			WillReturnRows(pgxmock.NewRows(usersNameColumns).AddRow(
				userID, wsNullID,
				pgtype.Text{},
				pgtype.Text{Valid: true, String: firstName},
				pgtype.Text{},
				pgtype.Text{Valid: true, String: lastName},
				pgtype.Text{},
			))
		m.store.On("Delete", mock.Anything, fmt.Sprintf("user:user_names:%s:%s", userID.String(), wsID.String())).
			Return().Once()
	}
	membershipRow := func(m mocks, userID, wsID types.IDV7, admin bool) *pgxmock.Rows {
		return m.write.NewRows([]string{"user", "workspace", "active", "added_on", "is_admin", "invited_at", "position", "picture", "picture_color"}).
			AddRow(userID, wsID, true, time.Now(), admin, pgtype.Timestamptz{}, pgtype.Text{}, nil, nil)
	}

	t.Run("happy path admin", func(t *testing.T) {
		i, m := getInstance(t)
		// ExpectCacheGetWorkspace returns a workspace with a fixed ID; use
		// that ID so the downstream member-info cache key matches.
		wsID := testhelpers.GetTestDBWorkspace(t).ID
		userID := types.NewIDV7Random()
		actor := types.NewIDV7Random()

		m.write.ExpectBegin()
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.write, wsID)
		expectCacheMemberInfos(t, m.store, userID, wsID, db.ErrNoRows)
		m.write.ExpectQuery("-- name: AddUserWorkspace").
			WithArgs(userID, wsID, true, pgtype.Timestamptz{}).
			WillReturnRows(membershipRow(m, userID, wsID, true))
		expectUpsertNamesAndCacheDelete(m, wsID, userID)
		expectBrokerWorkspaceMember(t, m, wsID, userID, true)
		expectAdminLogWorkspaceMember(t, m, wsID, userID, true, &actor)
		m.write.ExpectCommit()
		expectCacheDeleteMemberInfos(m, userID, wsID)

		added := testhelpers.WatchMetric(t, "bp_workspaces_members_added_total")
		err := i.AddMember(t.Context(), workspaces.AddMemberParams{
			Workspace: wsID, User: userID, Names: names(), Admin: true, Actor: &actor,
		})
		require.NoError(t, err)
		added(1)
	})

	t.Run("invited member records the invitation time", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := testhelpers.GetTestDBWorkspace(t).ID
		userID := types.NewIDV7Random()

		m.write.ExpectBegin()
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.write, wsID)
		expectCacheMemberInfos(t, m.store, userID, wsID, db.ErrNoRows)
		m.write.ExpectQuery("-- name: AddUserWorkspace").
			WithArgs(userID, wsID, false, pgxmock.AnyArg()).
			WillReturnRows(membershipRow(m, userID, wsID, false))
		expectUpsertNamesAndCacheDelete(m, wsID, userID)
		expectBrokerWorkspaceMember(t, m, wsID, userID, true)
		expectAdminLogWorkspaceMember(t, m, wsID, userID, true, nil)
		m.write.ExpectCommit()
		expectCacheDeleteMemberInfos(m, userID, wsID)

		err := i.AddMember(t.Context(), workspaces.AddMemberParams{
			Workspace: wsID, User: userID, Names: names(), Invited: true,
		})
		require.NoError(t, err)
	})

	t.Run("active member is refused", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := testhelpers.GetTestDBWorkspace(t).ID
		userID := types.NewIDV7Random()
		date := time.Date(1982, 4, 9, 15, 10, 10, 50, time.UTC)

		m.write.ExpectBegin()
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.write, wsID)
		m.write.ExpectQuery("-- name: SelectUserWorkspaceInfos").
			WithArgs(userID, wsID).
			WillReturnRows(
				m.write.NewRows([]string{"user", "workspace", "active", "added_on", "is_admin", "invited_at", "position", "picture", "picture_color"}).
					AddRow(userID, wsID, true, date, false, pgtype.Timestamptz{}, pgtype.Text{}, nil, nil),
			)
		expectCacheMemberInfos(t, m.store, userID, wsID, nil)
		m.write.ExpectRollback()

		err := i.AddMember(t.Context(), workspaces.AddMemberParams{Workspace: wsID, User: userID, Names: names()})
		require.ErrorIs(t, err, workspaces.ErrAlreadyMember)
	})

	t.Run("concurrent add is refused", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := testhelpers.GetTestDBWorkspace(t).ID
		userID := types.NewIDV7Random()

		// IsMember reads "not a member", but a concurrent add made them
		// one: the upsert's WHERE leaves the active row, returning none.
		m.write.ExpectBegin()
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.write, wsID)
		expectCacheMemberInfos(t, m.store, userID, wsID, db.ErrNoRows)
		m.write.ExpectQuery("-- name: AddUserWorkspace").
			WithArgs(userID, wsID, false, pgtype.Timestamptz{}).
			WillReturnError(pgx.ErrNoRows)
		m.write.ExpectRollback()

		err := i.AddMember(t.Context(), workspaces.AddMemberParams{Workspace: wsID, User: userID, Names: names()})
		require.ErrorIs(t, err, workspaces.ErrAlreadyMember)
	})

	t.Run("db error", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := testhelpers.GetTestDBWorkspace(t).ID
		userID := types.NewIDV7Random()

		m.write.ExpectBegin()
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.write, wsID)
		expectCacheMemberInfos(t, m.store, userID, wsID, db.ErrNoRows)
		m.write.ExpectQuery("-- name: AddUserWorkspace").
			WithArgs(userID, wsID, true, pgtype.Timestamptz{}).
			WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		err := i.AddMember(t.Context(), workspaces.AddMemberParams{
			Workspace: wsID, User: userID, Names: names(), Admin: true,
		})
		require.ErrorIs(t, err, db.ErrDB)
	})

	t.Run("quota exceeded", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		planID := types.NewIDV7Random()
		limit := int32(2)

		m.write.ExpectBegin()
		// Workspace fetch returns a workspace assigned to a quota.
		expectCacheGetWorkspaceWithPlan(t, m, wsID, planID)
		expectCacheMemberInfos(t, m.store, userID, wsID, db.ErrNoRows)

		m.plans.On("Get", mock.Anything, planID, mock.Anything).
			Return(plans.PlanFromDB(&repository.Plan{Users: db.FromInt4(limit)}), nil).Once()

		// Workspace already at limit (2 active members). Query routes via
		// the write tx (passed down by AddMember), so it's mocked there.
		m.write.ExpectQuery("-- name: CountActiveWorkspaceMembers").
			WithArgs(wsID).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(2)))

		m.write.ExpectRollback()

		err := i.AddMember(t.Context(), workspaces.AddMemberParams{Workspace: wsID, User: userID, Names: names()})
		require.ErrorIs(t, err, workspaces.ErrQuota)
	})

	t.Run("invalid names are rejected before any DB work", func(t *testing.T) {
		long := strings.Repeat("a", workspaces.MaxMemberNameLength+1)
		for name, tc := range map[string]struct {
			names workspaces.MemberNames
			field string
			max   int
		}{
			"missing first name": {
				names: workspaces.MemberNames{LastName: new(lastName)},
				field: "first_name",
			},
			"blank last name": {
				names: workspaces.MemberNames{FirstName: new(firstName), LastName: new("   ")},
				field: "last_name",
			},
			"long first name": {
				names: workspaces.MemberNames{FirstName: new(long), LastName: new(lastName)},
				field: "first_name",
				max:   workspaces.MaxMemberNameLength,
			},
			"long title": {
				names: workspaces.MemberNames{
					Title: new("Monsignor"), FirstName: new(firstName), LastName: new(lastName),
				},
				field: "title",
				max:   workspaces.MaxMemberTitleLength,
			},
		} {
			t.Run(name, func(t *testing.T) {
				i, _ := getInstance(t)
				err := i.AddMember(t.Context(), workspaces.AddMemberParams{
					Workspace: types.NewIDV7Random(), User: types.NewIDV7Random(), Names: tc.names,
				})
				require.ErrorIs(t, err, workspaces.ErrInvalidMemberName)
				var nameErr *workspaces.MemberNameError
				require.ErrorAs(t, err, &nameErr)
				assert.Equal(t, tc.field, nameErr.Field)
				assert.Equal(t, tc.max, nameErr.Max)
			})
		}
	})
}

// expectCacheGetWorkspaceWithPlan wires a workspace lookup whose row carries
// a non-null plan assignment (the default `ExpectCacheGetWorkspace` returns
// an empty NullIDV7). The lookup is registered on the write mock because
// toggleMember always passes its own write tx down to Get.
func expectCacheGetWorkspaceWithPlan(
	t testing.TB,
	m mocks,
	wsID types.IDV7,
	planID types.IDV7,
) {
	t.Helper()

	m.write.ExpectQuery("-- name: SelectWorkspaceByID").
		WithArgs(wsID).
		WillReturnRows(pgxmock.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage", "quota"}).
			AddRow(wsID, "Test", "test", nil, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false, types.NullIDV7{Valid: true, IDV7: planID}),
		).
		Times(1)

	m.store.On(
		"Once",
		mock.Anything,
		fmt.Sprintf("workspace:id:%s", wsID.String()),
		mock.Anything,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(nil).Run(func(args mock.Arguments) {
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

func Test_Instance_RemoveMember(t *testing.T) {
	t.Run("happy path with actor", func(t *testing.T) {
		// The removal is soft: the membership row turns inactive, and
		// the workspace names are kept for a later re-add.
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		actor := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: DeactivateUserWorkspace").
			WithArgs(userID, wsID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectExec("-- name: RevokeGuestInvitationsOf").WithArgs(wsID, userID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 2))
		expectBrokerWorkspaceMember(t, m, wsID, userID, false)
		expectAdminLogWorkspaceMember(t, m, wsID, userID, false, &actor)
		m.write.ExpectCommit()
		expectCacheDeleteMemberInfos(m, userID, wsID)

		removed := testhelpers.WatchMetric(t, "bp_workspaces_members_removed_total")
		err := i.RemoveMember(t.Context(), wsID, userID, &actor)
		require.NoError(t, err)
		removed(1)
	})

	t.Run("not an active member is a no-op", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: DeactivateUserWorkspace").
			WithArgs(userID, wsID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))
		m.write.ExpectCommit()

		removed := testhelpers.WatchMetric(t, "bp_workspaces_members_removed_total")
		err := i.RemoveMember(t.Context(), wsID, userID, nil)
		require.NoError(t, err)
		removed(0)
	})

	t.Run("db error", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: DeactivateUserWorkspace").
			WithArgs(userID, wsID).
			WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		err := i.RemoveMember(t.Context(), wsID, userID, nil)
		require.ErrorIs(t, err, db.ErrDB)
	})
}

func Test_Instance_SetAdmin(t *testing.T) {
	t.Run("workspace-scoped grant updates row and busts member-infos cache", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		actor := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: UpdateUserWorkspaceAdmin").
			WithArgs(userID, wsID, true).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectBrokerWorkspaceAdmin(t, m, wsID, userID, true, true)
		expectAdminLogWorkspaceAdmin(t, m, wsID, userID, true, true, &actor)
		m.write.ExpectCommit()
		expectCacheDeleteMemberInfos(m, userID, wsID)

		err := i.SetAdmin(t.Context(), types.NewNullIDV7FromIDV7(&wsID), userID, &actor)
		require.NoError(t, err)
	})

	t.Run("instance-level grant skips DB update and cache delete", func(t *testing.T) {
		i, m := getInstance(t)
		userID := types.NewIDV7Random()
		actor := types.NewIDV7Random()

		m.write.ExpectBegin()
		// No UpdateUserWorkspaceAdmin and no cache.Delete: a zero
		// NullIDV7 signals an instance-level grant whose authority
		// lives elsewhere (the `users.instance_admin` flag), so
		// `users_workspaces` and its cache are untouched.
		expectBrokerWorkspaceAdmin(t, m, types.IDV7{}, userID, false, true)
		expectAdminLogWorkspaceAdmin(t, m, types.IDV7{}, userID, false, true, &actor)
		m.write.ExpectCommit()

		err := i.SetAdmin(t.Context(), types.NullIDV7{}, userID, &actor)
		require.NoError(t, err)
	})
}

func Test_Instance_UnsetAdmin(t *testing.T) {
	t.Run("workspace-scoped revoke updates row and busts member-infos cache", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		actor := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: UpdateUserWorkspaceAdmin").
			WithArgs(userID, wsID, false).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectBrokerWorkspaceAdmin(t, m, wsID, userID, true, false)
		expectAdminLogWorkspaceAdmin(t, m, wsID, userID, true, false, &actor)
		m.write.ExpectCommit()
		expectCacheDeleteMemberInfos(m, userID, wsID)

		err := i.UnsetAdmin(t.Context(), types.NewNullIDV7FromIDV7(&wsID), userID, &actor)
		require.NoError(t, err)
	})

	t.Run("db error rolls back and skips the cache delete", func(t *testing.T) {
		// If the SQL UPDATE itself fails the transaction is rolled back
		// — and importantly we must NOT bust the cache, since the
		// authoritative state is unchanged.
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: UpdateUserWorkspaceAdmin").
			WithArgs(userID, wsID, false).
			WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		err := i.UnsetAdmin(t.Context(), types.NewNullIDV7FromIDV7(&wsID), userID, nil)
		require.Error(t, err)
	})
}

func expectBrokerWorkspaceAdmin(
	t testing.TB,
	m mocks,
	wsID, userID types.IDV7,
	workspaceValid, granted bool,
) {
	t.Helper()
	matchWS := func(w types.NullIDV7) bool {
		if !workspaceValid {
			return !w.Valid
		}
		return w.Valid && w.IDV7 == wsID
	}
	if granted {
		m.broker.On("Publish",
			t.Context(),
			broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.WorkspaceGrantAdmin) bool {
				return matchWS(msg.WorkspaceID) && msg.UserID == userID
			}),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		return
	}
	m.broker.On("Publish",
		t.Context(),
		broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.WorkspaceRevokeAdmin) bool {
			return matchWS(msg.WorkspaceID) && msg.UserID == userID
		}),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

func expectAdminLogWorkspaceAdmin(
	t testing.TB,
	m mocks,
	wsID, userID types.IDV7,
	workspaceValid, granted bool,
	actor *types.IDV7,
) {
	t.Helper()
	expectedAction := repository.AdminLogActionCreate
	if !granted {
		expectedAction = repository.AdminLogActionDelete
	}
	expectedSubjectID := ""
	if workspaceValid {
		expectedSubjectID = wsID.String()
	}
	m.adminLogs.On("Create",
		t.Context(),
		mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			if p.Action != expectedAction ||
				p.SubjectType != repository.AdminLogSubjectTypeWorkspaceAdmin ||
				p.SubjectID != expectedSubjectID ||
				p.Metadata["user"] != userID.ID.String() {
				return false
			}
			if actor == nil {
				return p.Admin == nil
			}
			return p.Admin != nil && *p.Admin == *actor
		}),
		mock.Anything,
	).Return(nil, nil).Once()
}

func expectBrokerWorkspaceMember(
	t testing.TB,
	m mocks,
	wsID, userID types.IDV7,
	added bool,
) {
	t.Helper()
	if added {
		m.broker.On("Publish",
			t.Context(),
			broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.WorkspaceAddedMember) bool {
				return msg.WorkspaceID == wsID && msg.UserID == userID
			}),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		return
	}
	m.broker.On("Publish",
		t.Context(),
		broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.WorkspaceRemovedMember) bool {
			return msg.WorkspaceID == wsID && msg.UserID == userID
		}),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

func expectAdminLogWorkspaceMember(
	t testing.TB,
	m mocks,
	wsID, userID types.IDV7,
	added bool,
	actor *types.IDV7,
) {
	t.Helper()
	expectedAction := repository.AdminLogActionCreate
	if !added {
		expectedAction = repository.AdminLogActionDelete
	}
	m.adminLogs.On("Create",
		t.Context(),
		mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			if p.Action != expectedAction ||
				p.SubjectType != repository.AdminLogSubjectTypeWorkspaceMembers ||
				p.SubjectID != wsID.String() ||
				p.Metadata["user"] != userID.ID.String() {
				return false
			}
			if actor == nil {
				return p.Admin == nil
			}
			return p.Admin != nil && *p.Admin == *actor
		}),
		mock.Anything,
	).Return(nil, nil).Once()
}

func Test_Instance_IsAdmin(t *testing.T) {
	date := time.Date(1982, 4, 9, 15, 10, 10, 50, time.UTC)
	dbWS := testhelpers.GetTestDBWorkspace(t)

	t.Run("is active admin", func(t *testing.T) {
		i, mk := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()

		testhelpers.ExpectCacheGetWorkspace(t, mk.store, mk.read, wsID)
		mk.read.ExpectQuery("-- name: SelectUserWorkspaceInfos").
			WithArgs(userID, dbWS.ID).
			WillReturnRows(mk.read.NewRows(
				[]string{
					"user",
					"workspace",
					"active",
					"added_on",
					"is_admin",
					"invited_at",
					"position",
					"picture",
					"picture_color",
				},
			).AddRow(userID, dbWS.ID, true, date, true, pgtype.Timestamptz{}, pgtype.Text{}, nil, nil))
		expectCacheMemberInfos(t, mk.store, userID, dbWS.ID, nil)

		isAdmin, err := i.IsAdmin(t.Context(), wsID, userID)
		require.NoError(t, err)
		assert.True(t, isAdmin)
	})

	t.Run("member but not admin", func(t *testing.T) {
		i, mk := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()

		testhelpers.ExpectCacheGetWorkspace(t, mk.store, mk.read, wsID)
		mk.read.ExpectQuery("-- name: SelectUserWorkspaceInfos").
			WithArgs(userID, dbWS.ID).
			WillReturnRows(mk.read.NewRows(
				[]string{
					"user",
					"workspace",
					"active",
					"added_on",
					"is_admin",
					"invited_at",
					"position",
					"picture",
					"picture_color",
				},
			).AddRow(userID, dbWS.ID, true, date, false, pgtype.Timestamptz{}, pgtype.Text{}, nil, nil))
		expectCacheMemberInfos(t, mk.store, userID, dbWS.ID, nil)

		isAdmin, err := i.IsAdmin(t.Context(), wsID, userID)
		require.NoError(t, err)
		assert.False(t, isAdmin)
	})

	t.Run("not a member", func(t *testing.T) {
		i, mk := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()

		testhelpers.ExpectCacheGetWorkspace(t, mk.store, mk.read, wsID)
		expectCacheMemberInfos(t, mk.store, userID, dbWS.ID, db.ErrNoRows)

		isAdmin, err := i.IsAdmin(t.Context(), wsID, userID)
		require.NoError(t, err)
		assert.False(t, isAdmin)
	})

	t.Run("workspace not found", func(t *testing.T) {
		i, mk := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()

		testhelpers.ExpectCacheGetWorkspace(t, mk.store, mk.read, wsID, true)

		isAdmin, err := i.IsAdmin(t.Context(), wsID, userID)
		require.ErrorIs(t, err, workspaces.ErrNoSuchWorkspace)
		assert.False(t, isAdmin)
	})
}
