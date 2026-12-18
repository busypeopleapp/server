package guests_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	module "busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resources/guests"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	guestsMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/guests"
)

func getInstance(t testing.TB) (*guests.Resources, *guestsMocks.Guests) {
	t.Helper()
	m := guestsMocks.NewGuests(t)
	return guests.New(m, zap.NewNop()), m
}

func adminIn(ws types.IDV7) workspace.AuthenticatedWorkspaceAdmin {
	var in workspace.AuthenticatedWorkspaceAdmin
	in.WorkspaceID = ws
	return in
}

func Test_Resource_List(t *testing.T) {
	ws := types.NewIDV7Random()
	v := module.Invitation{
		ID: types.NewIDV7Random(), Email: "ann@example.com", Document: types.NewIDV7Random(), DocumentName: "Contract",
		CanApprove: true, ExpiresAt: time.Now().Add(time.Hour),
	}
	r, m := getInstance(t)
	m.EXPECT().Invitations(mock.Anything, mock.MatchedBy(func(p module.InvitationsParams) bool {
		return p.Workspace == ws && p.State == module.StatePending && p.Limit == 10 && p.Offset == 20
	})).Return([]module.Invitation{v}, 21, nil).Once()
	in := guests.ListInput{AuthenticatedWorkspaceAdmin: adminIn(ws), RangeValue: "items=20-29", State: "pending"}
	require.Nil(t, in.UnmarshalHeaders(t.Context()))
	resp, err := r.HandleList(t.Context(), in)
	require.NoError(t, err)
	out, ok := resp.Response.(guests.ListOutput)
	require.True(t, ok)
	require.Len(t, out.List, 1)
	assert.Equal(t, "page", out.List[0].Kind)
	assert.Equal(t, "pending", out.List[0].State)
	assert.Equal(t, &guests.DocumentOutput{ID: v.Document, Name: "Contract"}, out.List[0].Document)

	event := types.NewIDV7Random()
	m.EXPECT().Invitations(mock.Anything, mock.Anything).Return([]module.Invitation{
		{Event: &event, EventTitle: "Review", ExpiresAt: time.Now().Add(time.Hour)},
		{Event: &event, ExpiresAt: module.NoEnd},
	}, 2, nil).Once()
	resp, err = r.HandleList(t.Context(), guests.ListInput{AuthenticatedWorkspaceAdmin: adminIn(ws)})
	require.NoError(t, err)
	out, _ = resp.Response.(guests.ListOutput)
	require.Len(t, out.List, 2)
	assert.Equal(t, "call", out.List[0].Kind)
	assert.Equal(t, &guests.EventOutput{ID: event, Title: new("Review")}, out.List[0].Event)
	assert.NotNil(t, out.List[0].ExpiresAt)
	assert.Nil(t, out.List[0].Document)
	assert.Nil(t, out.List[1].Event.Title)
	assert.Nil(t, out.List[1].ExpiresAt)

	m.EXPECT().Invitations(mock.Anything, mock.Anything).Return(nil, 0, errors.New("boom")).Once()
	_, err = r.HandleList(t.Context(), guests.ListInput{AuthenticatedWorkspaceAdmin: adminIn(ws)})
	require.Error(t, err)
}

func Test_Resource_Delete(t *testing.T) {
	ws, id := types.NewIDV7Random(), types.NewIDV7Random()
	in := guests.InvitationInput{AuthenticatedWorkspaceAdmin: adminIn(ws), ID: id}
	r, m := getInstance(t)
	m.EXPECT().RevokeInvitation(mock.Anything, ws, id).Return(nil).Once()
	resp, err := r.HandleDelete(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, http.StatusNoContent, resp.StatusCode)

	m.EXPECT().RevokeInvitation(mock.Anything, ws, id).Return(module.ErrNoSuchInvitation).Once()
	_, err = r.HandleDelete(t.Context(), in)
	restErr, ok := errors.AsType[*resterrors.Error](err)
	require.True(t, ok)
	assert.Equal(t, resterrors.NotFound, restErr.Type)
}
