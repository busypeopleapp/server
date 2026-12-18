package guest_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	"busypeople.tech/server/internal/pkg/rest/resources/guest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	guestMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/guest"
)

func getGuests(t testing.TB) (*guest.Resources, *guestMocks.Guests) {
	t.Helper()
	m := guestMocks.NewGuests(t)
	return guest.New(guestMocks.NewCalendars(t), m, zap.NewNop()), m
}

func Test_Resource_Session(t *testing.T) {
	expires := time.Now().Add(time.Hour)

	t.Run("invitation, its address partly hidden", func(t *testing.T) {
		r, m := getGuests(t)
		w := testhelpers.GetTestWorkspace(t)
		link := guests.Link{
			Invitation: guests.Invitation{Email: "ann@example.com"}, Guest: types.NewIDV7Random(), Workspace: w,
		}
		m.EXPECT().OpenLink(mock.Anything, "secret").Return(link, nil).Once()
		m.EXPECT().Inviter(mock.Anything, link).Return("Bob").Once()
		resp, err := r.HandleGetInvitation(t.Context(), guest.LinkInput{Link: "secret"})
		require.NoError(t, err)
		assert.Equal(t, guest.InvitationOutput{
			Kind: "page", Workspace: w.Name(), Inviter: "Bob", Email: "a***@example.com", Guest: link.Guest,
			Code: guest.CodeOutput{Length: 6, Lifetime: 600},
		}, resp.Response)
	})

	t.Run("code", func(t *testing.T) {
		r, m := getGuests(t)
		m.EXPECT().SendCode(mock.Anything, "secret", mock.Anything).Return(nil).Once()
		resp, err := r.HandlePostCode(t.Context(), guest.LinkInput{Link: "secret"})
		require.NoError(t, err)
		assert.Equal(t, guest.CodeSentOutput{ResendIn: 60}, resp.Response)
	})

	t.Run("session, without a name then with one", func(t *testing.T) {
		r, m := getGuests(t)
		m.EXPECT().NewSession(mock.Anything, "secret", "012345", mock.MatchedBy(func(d guests.Device) bool {
			return d.UserAgent == "Mozilla/5.0" && d.IP.String() == "192.0.2.1"
		})).
			Return("token", guests.Session{ExpiresAt: expires}, nil).Once()
		resp, err := r.HandlePostSession(fromAddress(t), guest.PostSessionInput{
			Link: "secret", Code: "012345", UserAgent: "Mozilla/5.0",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		assert.Equal(t, guest.NewSessionOutput{ExpiresAt: expires, Token: "token"}, resp.Response)

		named := guests.Session{Name: "Ann", ExpiresAt: expires}
		m.EXPECT().SetName(mock.Anything, "secret", "token", "Ann").Return(named, nil).Once()
		resp, err = r.HandlePatchSession(t.Context(), guest.PatchSessionInput{
			Link: "secret", GuestSession: "token", Name: "Ann",
		})
		require.NoError(t, err)
		assert.Equal(t, guest.SessionOutput{Name: new("Ann"), ExpiresAt: expires}, resp.Response)

		m.EXPECT().Authenticate(mock.Anything, "secret", "token").Return(guests.Link{}, named, nil).Once()
		resp, err = r.HandleGetSession(t.Context(), guest.SessionInput{Link: "secret", GuestSession: "token"})
		require.NoError(t, err)
		assert.Equal(t, guest.SessionOutput{Name: new("Ann"), ExpiresAt: expires}, resp.Response)
	})

	t.Run("errors map to REST errors", func(t *testing.T) {
		for _, c := range []struct {
			err  error
			want resterrors.ErrorType
		}{
			{guests.ErrNoSuchLink, resterrors.GuestLinkInvalid},
			{guests.ErrLinkUnavailable, resterrors.GuestLinkUnavailable},
			{guests.ErrInvitationExpired, resterrors.GuestInvitationExpired},
			{guests.ErrInvitationRevoked, resterrors.GuestInvitationRevoked},
			{&guests.UnavailableError{By: guests.StoppedByPlan}, resterrors.GuestAccessDisabled},
			{guests.ErrNoMailing, resterrors.NoMailing},
			{guests.ErrCodeExpired, resterrors.GuestCodeExpired},
			{guests.ErrTooManyAttempts, resterrors.GuestCodeTooManyAttempts},
			{guests.ErrNoSuchSession, resterrors.GuestSessionInvalid},
			{guests.ErrInvalidName, resterrors.InvalidRequest},
			{&guests.InvalidCodeError{AttemptsLeft: 3}, resterrors.GuestCodeInvalid},
			{&guests.CodeTooSoonError{RetryIn: 1500 * time.Millisecond}, resterrors.RateLimit},
		} {
			r, m := getGuests(t)
			m.EXPECT().SendCode(mock.Anything, mock.Anything, mock.Anything).Return(c.err).Once()
			_, got := r.HandlePostCode(t.Context(), guest.LinkInput{})
			restErr, ok := errors.AsType[*resterrors.Error](got)
			require.True(t, ok, c.err.Error())
			assert.Equal(t, c.want, restErr.Type, c.err.Error())
			switch c.want {
			case resterrors.GuestCodeInvalid:
				assert.Equal(t, new(3), restErr.Data.AttemptsLeft)
			case resterrors.RateLimit:
				assert.Equal(t, new(2), restErr.Data.RetryIn)
			default:
			}
		}

		r, m := getGuests(t)
		m.EXPECT().SendCode(mock.Anything, mock.Anything, mock.Anything).Return(errors.New("boom")).Once()
		_, got := r.HandlePostCode(t.Context(), guest.LinkInput{})
		_, ok := errors.AsType[*resterrors.Error](got)
		assert.False(t, ok)
	})
}

// fromAddress is the context of a request from 192.0.2.1.
func fromAddress(t *testing.T) context.Context {
	t.Helper()
	var resolved *http.Request
	resolver := remoteaddr.New(nil, "", zap.NewNop())
	resolver.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { resolved = r })).
		ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil))
	require.NotNil(t, resolved)
	return resolved.Context()
}
