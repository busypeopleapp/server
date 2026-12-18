package workspaces_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandlePutAdminMember(t *testing.T) {
	const (
		firstName = "Alice"
		lastName  = "Anderson"
	)
	names := wsPkg.MemberNames{FirstName: new(firstName), LastName: new(lastName)}
	params := func(wsID, userID types.IDV7) any {
		return mock.MatchedBy(func(p wsPkg.AddMemberParams) bool {
			return p.Workspace == wsID && p.User == userID && !p.Admin &&
				*p.Names.FirstName == firstName && *p.Names.LastName == lastName
		})
	}
	input := func(wsID, userID types.IDV7) workspaces.AdminMemberInput {
		return workspaces.AdminMemberInput{
			WorkspaceID: wsID,
			UserID:      userID,
			FirstName:   firstName,
			LastName:    lastName,
		}
	}

	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("AddMember", mock.Anything, params(wsID, userID)).Return(nil).Once()

		_, err := r.HandlePutAdminMember(t.Context(), input(wsID, userID))
		require.NoError(t, err)
	})

	t.Run("an active member gets their names updated", func(t *testing.T) {
		r, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("AddMember", mock.Anything, params(wsID, userID)).Return(wsPkg.ErrAlreadyMember).Once()
		m.ws.On("UpdateMember", mock.Anything, wsID, userID, wsPkg.MemberUpdate{Names: names}).Return(nil).Once()

		_, err := r.HandlePutAdminMember(t.Context(), input(wsID, userID))
		require.NoError(t, err)
	})

	t.Run("quota", func(t *testing.T) {
		r, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("AddMember", mock.Anything, params(wsID, userID)).Return(wsPkg.ErrQuota).Once()

		_, err := r.HandlePutAdminMember(t.Context(), input(wsID, userID))
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		require.Equal(t, resterrors.PlanQuota, restErr.Type)
	})

	t.Run("an email outside the allowed domains", func(t *testing.T) {
		r, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("AddMember", mock.Anything, params(wsID, userID)).Return(wsPkg.ErrEmailDomainNotAllowed).Once()

		_, err := r.HandlePutAdminMember(t.Context(), input(wsID, userID))
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		require.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("error", func(t *testing.T) {
		r, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("AddMember", mock.Anything, params(wsID, userID)).Return(errors.New("db error")).Once()

		_, err := r.HandlePutAdminMember(t.Context(), input(wsID, userID))
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to add member")
	})
}
