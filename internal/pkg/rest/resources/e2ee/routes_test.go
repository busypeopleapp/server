package e2ee_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	module "busypeople.tech/server/internal/pkg/e2ee"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/resources/e2ee"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	e2eeMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/e2ee"
)

func getInstance(t *testing.T) (*e2ee.Resources, *e2eeMocks.E2EE) {
	t.Helper()
	m := e2eeMocks.NewE2EE(t)
	return e2ee.New(m, zap.NewNop()), m
}

func user(t *testing.T, id types.IDV7) auth.AuthenticatedUser {
	t.Helper()
	//nolint:modernize // embedded struct literal
	return auth.AuthenticatedUser{
		MaybeAuthenticatedUser: auth.MaybeAuthenticatedUser{User: testhelpers.GetTestUser(t, id)},
	}
}

func restType(t *testing.T, err error) resterrors.ErrorType {
	t.Helper()
	restErr, ok := errors.AsType[*resterrors.Error](err)
	require.True(t, ok, "not a REST error: %v", err)
	return restErr.Type
}

func Test_Resource_Identity(t *testing.T) {
	me := types.NewIDV7Random()

	t.Run("a device not signed by the identity is a field error", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().
			AddDevice(mock.Anything, me, mock.Anything).
			Return(module.Device{}, module.ErrInvalidSignature).
			Once()
		_, err := r.HandlePostDevice(t.Context(), e2ee.PostDeviceInput{AuthenticatedUser: user(t, me), Name: "laptop"})
		assert.Equal(t, resterrors.InvalidRequest, restType(t, err))
	})

	t.Run("identities are read in one call", func(t *testing.T) {
		r, m := getInstance(t)
		peer, other := types.NewIDV7Random(), types.NewIDV7Random()
		m.EXPECT().Identities(mock.Anything, me, []types.IDV7{peer, other}).Return([]module.Identity{{
			User: peer, SigningKey: make([]byte, 32), Version: 1, ChangedAt: time.Now(),
			Devices: []module.Device{{ID: types.NewIDV7Random(), User: peer, Name: "phone"}},
		}}, nil).Once()
		resp, err := r.HandleGetIdentities(t.Context(), e2ee.GetIdentitiesInput{
			AuthenticatedUser: user(t, me), UserIDs: []types.IDV7{peer, other},
		})
		require.NoError(t, err)
		out, ok := resp.Response.(e2ee.IdentitiesOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, peer, out.List[0].User)
		assert.Len(t, out.List[0].Devices, 1)
	})

	t.Run("an identity carries its devices", func(t *testing.T) {
		r, m := getInstance(t)
		peer := types.NewIDV7Random()
		m.EXPECT().Identity(mock.Anything, me, peer).Return(module.Identity{
			User: peer, SigningKey: make([]byte, 32), Version: 2, ChangedAt: time.Now(),
			Devices: []module.Device{{ID: types.NewIDV7Random(), User: peer, Name: "phone"}},
		}, nil).Once()
		resp, err := r.HandleGetUserIdentity(t.Context(), e2ee.PeerInput{AuthenticatedUser: user(t, me), UserID: peer})
		require.NoError(t, err)
		out, ok := resp.Response.(e2ee.IdentityOutput)
		require.True(t, ok)
		assert.Len(t, out.Devices, 1)
		assert.Equal(t, uint32(2), out.Version)
	})

	t.Run("a stale verification conflicts", func(t *testing.T) {
		r, m := getInstance(t)
		peer := types.NewIDV7Random()
		m.EXPECT().Verify(mock.Anything, me, peer, int32(1)).Return(module.ErrStaleIdentity).Once()
		_, err := r.HandlePutVerification(t.Context(), e2ee.PutVerificationInput{
			AuthenticatedUser: user(t, me), UserID: peer, Version: 1,
		})
		assert.Equal(t, resterrors.Conflict, restType(t, err))
	})
}
