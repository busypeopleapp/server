package workspaces_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/customemoji"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandleGetEmoji(t *testing.T) {
	wsID, userID, file := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	e := customemoji.Emoji{
		ID: types.NewIDV7Random(), Shortcode: "party", File: file,
		CreatedBy: types.NewNullIDV7FromIDV7(&userID), CreatedAt: testEmojiDate,
	}
	gone := customemoji.Emoji{ID: types.NewIDV7Random(), Shortcode: "wave", File: file, CreatedAt: testEmojiDate}
	m.emoji.On("List", mock.Anything, wsID).Return([]customemoji.Emoji{e, gone}, nil).Once()

	resp, err := r.HandleGetEmoji(t.Context(), workspaces.GetEmojiInput{
		AuthenticatedWorkspaceUser: pictureUser(t, wsID, userID),
	})

	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, &workspaces.EmojiListOutput{List: []*workspaces.EmojiOutput{
		{ID: e.ID, Shortcode: "party", File: file, CreatedBy: &userID, CreatedAt: testEmojiDate},
		{ID: gone.ID, Shortcode: "wave", File: file, CreatedAt: testEmojiDate},
	}}, resp.Response)
}

func Test_Resource_HandlePutEmoji(t *testing.T) {
	wsID, userID, file := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	input := func(t *testing.T) workspaces.PutEmojiInput {
		return workspaces.PutEmojiInput{AuthenticatedWorkspaceUser: pictureUser(t, wsID, userID), Shortcode: "party"}
	}
	request := func(_ *testing.T) *http.Request {
		return httptest.NewRequest(http.MethodPut, "/workspaces/emoji/party", strings.NewReader("image"))
	}

	t.Run("adds it from the body", func(t *testing.T) {
		r, m := getInstance(t)
		e := customemoji.Emoji{
			ID: types.NewIDV7Random(), Shortcode: "party", File: file,
			CreatedBy: types.NewNullIDV7FromIDV7(&userID), CreatedAt: testEmojiDate,
		}
		m.emoji.On("Add", mock.Anything, wsID, userID, "party", mock.Anything).Return(e, nil).Once()

		resp, err := r.HandlePutEmoji(route.WithRequest(t.Context(), request(t)), input(t))

		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		assert.Equal(t, &workspaces.EmojiOutput{
			ID: e.ID, Shortcode: "party", File: file, CreatedBy: &userID, CreatedAt: testEmojiDate,
		}, resp.Response)
	})

	cases := []struct {
		name  string
		err   error
		typ   resterrors.ErrorType
		field string
	}{
		{"a refused image names the emoji field", &files.PictureError{Problem: files.PictureTooHeavy},
			resterrors.InvalidRequest, "emoji"},
		{"an invalid shortcode names the shortcode field", customemoji.ErrInvalidShortcode,
			resterrors.InvalidRequest, "shortcode"},
		{"a standard shortcode names the shortcode field", customemoji.ErrStandardShortcode,
			resterrors.InvalidRequest, "shortcode"},
		{"a shortcode taken is a conflict", customemoji.ErrShortcodeTaken, resterrors.Conflict, ""},
		{"a member while only admins add emoji is forbidden", customemoji.ErrNotAllowed, resterrors.Forbidden, ""},
		{"a full storage is the plan quota", files.ErrQuota, resterrors.PlanQuota, ""},
		{"no storage", files.ErrNoStorage, resterrors.NoStorage, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, m := getInstance(t)
			m.emoji.On("Add", mock.Anything, wsID, userID, "party", mock.Anything).
				Return(customemoji.Emoji{}, tc.err).Once()

			_, err := r.HandlePutEmoji(route.WithRequest(t.Context(), request(t)), input(t))

			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr)
			assert.Equal(t, tc.typ, restErr.Type)
			if tc.field != "" {
				assert.NotEmpty(t, restErr.Fields[tc.field])
			}
		})
	}

	t.Run("refuses a request without body", func(t *testing.T) {
		r, _ := getInstance(t)

		_, err := r.HandlePutEmoji(t.Context(), input(t))

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})
}

func Test_Resource_HandleDeleteEmoji(t *testing.T) {
	wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
	input := func(t *testing.T) workspaces.DeleteEmojiInput {
		return workspaces.DeleteEmojiInput{AuthenticatedWorkspaceUser: pictureUser(t, wsID, userID), Shortcode: "party"}
	}

	t.Run("deletes it", func(t *testing.T) {
		r, m := getInstance(t)
		m.emoji.On("Delete", mock.Anything, wsID, userID, "party").Return(nil).Once()

		_, err := r.HandleDeleteEmoji(t.Context(), input(t))

		require.NoError(t, err)
	})

	cases := []struct {
		name string
		err  error
		typ  resterrors.ErrorType
	}{
		{"no such emoji is not found", customemoji.ErrNoSuchEmoji, resterrors.NotFound},
		{"someone else's is forbidden to a member", customemoji.ErrNotAllowed, resterrors.Forbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, m := getInstance(t)
			m.emoji.On("Delete", mock.Anything, wsID, userID, "party").Return(tc.err).Once()

			_, err := r.HandleDeleteEmoji(t.Context(), input(t))

			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr)
			assert.Equal(t, tc.typ, restErr.Type)
		})
	}
}

// testEmojiDate is when the test emoji were added.
var testEmojiDate = time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)

// The routes' options (schemas, timeouts) are checked as they register: a
// wrong one panics at startup.
func Test_Resource_RegisterEmojiRoutes(t *testing.T) {
	r, _ := getInstance(t)
	s := rest.New(nil, nil, nil, nil, nil, nil, nil, nil, rest.Config{}, zap.NewNop())

	require.NotPanics(t, func() { r.RegisterEmojiRoutes(s) })
}
