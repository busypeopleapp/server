package guest_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resources/guest"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	guestMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/guest"
)

// getServer serves the routes the module registers.
func getServer(t *testing.T) (*rest.Server, *guestMocks.Calendars, *guestMocks.Guests) {
	t.Helper()
	c, g := guestMocks.NewCalendars(t), guestMocks.NewGuests(t)
	s := rest.New(nil, nil, nil, nil, nil, nil, nil, nil, rest.Config{}, zap.NewNop())
	app := fx.New(
		fx.NopLogger,
		fx.Supply(s),
		guest.Module,
		fx.Decorate(func() *guest.Resources { return guest.New(c, g, zap.NewNop()) }),
	)
	require.NoError(t, app.Err())
	return s, c, g
}

// readAll sends a request to every GET route of the server, and gives the
// answers by path.
func readAll(t *testing.T, s *rest.Server, link string) map[string]*httptest.ResponseRecorder {
	t.Helper()
	out := make(map[string]*httptest.ResponseRecorder)
	for _, o := range s.Routes() {
		if o.Method != http.MethodGet {
			continue
		}
		path := strings.ReplaceAll(o.Path, "{id}", types.NewIDV7Random().String())
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		req.Header.Set("X-Busypeople-Guest-Link", link)
		req.Header.Set("X-Busypeople-Guest-Session", "token")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		out[o.Path] = rec
	}
	require.GreaterOrEqual(t, len(out), 8)
	return out
}

// Every link shares the same URLs: a cached answer would be given for
// another link.
func Test_Module_NoStore(t *testing.T) {
	t.Run("on success", func(t *testing.T) {
		s, c, g := getServer(t)
		now := time.Now()
		link := guests.Link{
			Invitation: guests.Invitation{Email: "ann@example.com"}, Guest: types.NewIDV7Random(),
			Workspace: testhelpers.GetTestWorkspace(t),
		}
		c.EXPECT().EventByLink(mock.Anything, "secret").Return(calendars.LinkedEvent{
			State: calendars.LinkActive, Title: "Review", Workspace: "Acme", Organizer: "Ann",
			Attendee: calendars.ExternalAttendee{
				Email: "john@example.com", Answer: repository.CalendarAnswerNeedsAction,
			},
			Event: &calendars.Event{Title: "Review", Start: now, End: now.Add(time.Hour), Revision: 3},
		}, nil).Once()
		g.EXPECT().OpenLink(mock.Anything, "secret").Return(link, nil).Once()
		g.EXPECT().Inviter(mock.Anything, link).Return("Bob").Once()
		g.EXPECT().Authenticate(mock.Anything, "secret", "token").
			Return(link, guests.Session{Name: "Ann", ExpiresAt: now}, nil).Once()
		g.EXPECT().Page(mock.Anything, "secret", "token").Return(guests.Page{
			Name: "Contract", Version: 3, SavedAt: now, Content: json.RawMessage(`{"type":"doc","content":[]}`),
		}, nil).Once()
		g.EXPECT().PageVersion(mock.Anything, "secret", "token").Return(int32(3), nil).Once()
		g.EXPECT().PageFile(mock.Anything, "secret", "token", mock.Anything).Return(
			files.FromDB(&repository.File{Name: "a", MimeType: "image/png", SizeBytes: 1}),
			io.NopCloser(strings.NewReader("x")), nil,
		).Once()
		g.EXPECT().Call(mock.Anything, "secret", "token").
			Return(guests.Call{State: guests.CallWaiting}, nil).Once()
		g.EXPECT().CallConsents(mock.Anything, "secret", "token", mock.Anything).
			Return([]chats.CallConsent{}, nil).Once()

		for path, rec := range readAll(t, s, "secret") {
			assert.Equal(t, http.StatusOK, rec.Code, path)
			assert.Equal(t, []string{"private, no-store"}, rec.Header().Values("Cache-Control"), path)
		}
	})

	t.Run("on error", func(t *testing.T) {
		s, c, g := getServer(t)
		over := guests.ErrCallEnded
		c.EXPECT().EventByLink(mock.Anything, "over").
			Return(calendars.LinkedEvent{}, calendars.ErrNoSuchLink).Once()
		g.EXPECT().OpenLink(mock.Anything, "over").Return(guests.Link{}, guests.ErrInvitationExpired).Once()
		g.EXPECT().Authenticate(mock.Anything, "over", "token").
			Return(guests.Link{}, guests.Session{}, guests.ErrInvitationRevoked).Once()
		g.EXPECT().Page(mock.Anything, "over", "token").Return(guests.Page{}, over).Once()
		g.EXPECT().PageVersion(mock.Anything, "over", "token").Return(0, over).Once()
		g.EXPECT().PageFile(mock.Anything, "over", "token", mock.Anything).Return(nil, nil, over).Once()
		g.EXPECT().Call(mock.Anything, "over", "token").Return(guests.Call{}, over).Once()
		g.EXPECT().CallConsents(mock.Anything, "over", "token", mock.Anything).Return(nil, over).Once()

		for path, rec := range readAll(t, s, "over") {
			want := http.StatusGone
			if path == "/guest/event" {
				want = http.StatusNotFound
			}
			assert.Equal(t, want, rec.Code, path)
			assert.Equal(t, []string{"no-store"}, rec.Header().Values("Cache-Control"), path)
		}
	})

	t.Run("without a link", func(t *testing.T) {
		s, _, _ := getServer(t)
		for path, rec := range readAll(t, s, "") {
			assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, path)
			assert.Equal(t, []string{"no-store"}, rec.Header().Values("Cache-Control"), path)
		}
	})
}
