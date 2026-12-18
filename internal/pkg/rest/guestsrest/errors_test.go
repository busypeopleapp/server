package guestsrest_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/rest/guestsrest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

func TestError(t *testing.T) {
	for _, c := range []struct {
		err    error
		typ    resterrors.ErrorType
		fields int
	}{
		{guests.ErrNoMailing, resterrors.NoMailing, 0},
		{&guests.UnavailableError{By: guests.StoppedByPlan}, resterrors.GuestAccessDisabled, 0},
		{&guests.LimitError{Limit: 1}, resterrors.GuestLimitMember, 0},
		{&guests.LimitError{Workspace: true, Limit: 1}, resterrors.GuestLimitWorkspace, 0},
		{guests.ErrInvalidInvites, resterrors.InvalidRequest, 1},
		{&guests.AddressesError{Addresses: []string{"a", "b"}}, resterrors.InvalidRequest, 2},
		{&guests.MembersError{Addresses: []string{"a@e.co", "b@e.co"}}, resterrors.InvalidRequest, 2},
	} {
		got := guestsrest.Error(t.Context(), c.err, "emails")
		require.NotNil(t, got, c.err.Error())
		assert.Equal(t, c.typ, got.Type, c.err.Error())
		assert.Len(t, got.Fields["emails"], c.fields, c.err.Error())
	}
	assert.Nil(t, guestsrest.Error(t.Context(), errors.New("boom"), "emails"))
}
