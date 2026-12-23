package users_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/users"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

func Test_Resource_HandlePatchNames(t *testing.T) {
	t.Run("changes the names in the instance", func(t *testing.T) {
		r, m := getInstance(t)
		userID := types.NewIDV7Random()
		usr := usersMocks.NewUser(t)
		names := usersPkg.Names{
			Title: new(
				"Dr",
			),
			FirstName:  new("Ada"),
			MiddleName: new("King"),
			LastName:   new("Lovelace"),
			NickName:   new(""),
		}
		m.users.On("Get", mock.Anything, userID, mock.Anything).Return(usr, nil).Once()
		usr.On("SetNames", mock.Anything, types.NullIDV7{}, names, mock.Anything).Return(names, nil).Once()

		resp, err := r.HandlePatchNames(t.Context(), users.PatchNamesInput{
			ID: userID, Title: names.Title, FirstName: names.FirstName,
			MiddleName: names.MiddleName, LastName: names.LastName, NickName: names.NickName,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, users.UserNamesOutput{
			Title: "Dr", FirstName: "Ada", MiddleName: "King", LastName: "Lovelace",
		}, resp.Response)
	})

	t.Run("user not found", func(t *testing.T) {
		r, m := getInstance(t)
		userID := types.NewIDV7Random()
		m.users.On("Get", mock.Anything, userID, mock.Anything).Return(nil, usersPkg.ErrNoSuchUser).Once()

		_, err := r.HandlePatchNames(t.Context(), users.PatchNamesInput{ID: userID, FirstName: new("Ada")})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})
}
