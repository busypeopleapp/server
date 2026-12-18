package workspaces_test

import (
	"errors"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

var userColumns = []string{
	"id", "email", "password", "instance_admin",
	"created_at", "updated_at", "active", "locale", "time_zone", "kind",
}

// allowDomains makes the workspace allow only domains, in place of the
// default that allows all.
func allowDomains(m mocks, domains ...string) {
	for _, c := range m.wsSettings.ExpectedCalls {
		if c.Method == "EmailDomains" {
			c.Unset()
		}
	}
	m.wsSettings.On("EmailDomains", mock.Anything, mock.Anything).Return(domains, nil)
}

// expectUser makes the user read return one with email and kind.
func expectUser(m mocks, id types.IDV7, email string, kind repository.UserKind) {
	now := time.Now()
	m.read.ExpectQuery("-- name: SelectUserByID").WithArgs(id).WillReturnRows(
		pgxmock.NewRows(userColumns).AddRow(id, email, nil, false, now, now, true, nil, nil, kind),
	)
}

func Test_Instance_AddMember_EmailDomains(t *testing.T) {
	errStop := errors.New("stop after the domain check")
	add := func(i *workspaces.Instance, wsID, userID types.IDV7) error {
		names := workspaces.MemberNames{FirstName: new("Alice"), LastName: new("Anderson")}
		return i.AddMember(t.Context(), workspaces.AddMemberParams{Workspace: wsID, User: userID, Names: names})
	}

	t.Run("a person outside the domains is refused, nothing written", func(t *testing.T) {
		i, m := getInstance(t)
		wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
		allowDomains(m, "example.com")
		expectUser(m, userID, "jo@other.org", repository.UserKindPerson)

		require.ErrorIs(t, add(i, wsID, userID), workspaces.ErrEmailDomainNotAllowed)
	})

	t.Run("a person in the domains goes on", func(t *testing.T) {
		i, m := getInstance(t)
		wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
		allowDomains(m, "example.com")
		expectUser(m, userID, "jo@Example.com", repository.UserKindPerson)
		m.write.ExpectBegin().WillReturnError(errStop)

		require.ErrorIs(t, add(i, wsID, userID), errStop)
	})

	t.Run("bots are not checked", func(t *testing.T) {
		i, m := getInstance(t)
		wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
		allowDomains(m, "example.com")
		expectUser(m, userID, "bot@bots.invalid", repository.UserKindBot)
		m.write.ExpectBegin().WillReturnError(errStop)

		require.ErrorIs(t, add(i, wsID, userID), errStop)
	})

	t.Run("no domains reads no user", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin().WillReturnError(errStop)

		require.ErrorIs(t, add(i, types.NewIDV7Random(), types.NewIDV7Random()), errStop)
	})
}

func Test_Instance_ExcludedMembersCount(t *testing.T) {
	wsID := types.NewIDV7Random()

	t.Run("counts the emails outside the domains", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectActiveWorkspaceMemberEmails").WithArgs(wsID).WillReturnRows(
			pgxmock.NewRows([]string{"email"}).
				AddRow("a@example.com").AddRow("b@other.org").AddRow("c@eu.example.com"),
		)

		count, err := i.ExcludedMembersCount(t.Context(), wsID, []string{"example.com"})
		require.NoError(t, err)
		assert.Equal(t, int64(2), count)
	})

	t.Run("no domains excludes nobody, without a query", func(t *testing.T) {
		i, _ := getInstance(t)
		count, err := i.ExcludedMembersCount(t.Context(), wsID, nil)
		require.NoError(t, err)
		assert.Zero(t, count)
	})

	t.Run("a database error", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectActiveWorkspaceMemberEmails").WithArgs(wsID).
			WillReturnError(errors.New("boom"))

		_, err := i.ExcludedMembersCount(t.Context(), wsID, []string{"example.com"})
		require.ErrorIs(t, err, db.ErrDB)
	})
}
