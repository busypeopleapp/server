package calendars_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/calendars"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_Invitations(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 1, 0)

	t.Run("answers, comma-separated", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Invitations(mock.Anything, ws, from, to, []repository.CalendarAnswer{
			repository.CalendarAnswerAccepted, repository.CalendarAnswerTentative,
		}, module.Actor{User: me}).Return([]module.Occurrence{{
			Event: types.NewIDV7Random(), Start: from, End: from.Add(time.Hour), Invitation: true,
			Answer: repository.CalendarAnswerAccepted, Status: repository.CalendarEventStatusConfirmed,
		}}, nil).Once()
		resp, err := r.HandleGetInvitations(t.Context(), calendars.GetInvitationsInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), From: &from, To: &to, Answer: "accepted, tentative,",
		})
		require.NoError(t, err)
		out, ok := resp.Response.(calendars.OccurrencesOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, "accepted", out.List[0].Answer)
	})

	t.Run("an unknown answer is a field error", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Invitations(mock.Anything, ws, from, to, mock.Anything, mock.Anything).
			Return(nil, module.ErrInvalidAnswer).Once()
		_, err := r.HandleGetInvitations(t.Context(), calendars.GetInvitationsInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), From: &from, To: &to, Answer: "maybe",
		})
		assert.Equal(t, resterrors.InvalidRequest, restType(t, err))
	})
}
