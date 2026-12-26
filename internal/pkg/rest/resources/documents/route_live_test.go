package documents_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_HandlePutLive(t *testing.T) {
	ws, bot, id := testhelpers.GetTestWorkspace(t), types.NewIDV7Random(), types.NewIDV7Random()
	asMember(ws, bot)
	ctx := integrations.WithAccess(t.Context(), integrations.Access{})
	in := documents.PutLiveInput{DocumentID: id, Markdown: "Hello", BaseVersion: new(int32(3))}
	in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, bot
	params := docsModule.SaveLiveParams{Workspace: ws.ID(), Document: id, Version: 3, Markdown: "Hello", Writer: bot}
	refused := func(t *testing.T, err error, want resterrors.ErrorType) {
		t.Helper()
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, want, restErr.Type)
	}

	t.Run("people do not write live", func(t *testing.T) {
		r, _ := getInstance(t)
		_, err := r.HandlePutLive(t.Context(), in)
		refused(t, err, resterrors.Forbidden)
	})

	t.Run("reading the page is not enough", func(t *testing.T) {
		r, m := getInstance(t)
		expectPage(m, ws.ID(), id)
		expectDocumentLevel(m, ws.ID(), id, docsModule.LevelView)
		_, err := r.HandlePutLive(ctx, in)
		refused(t, err, resterrors.Forbidden)
	})

	t.Run("the version saved comes back with the mark", func(t *testing.T) {
		r, m := getInstance(t)
		expectPage(m, ws.ID(), id)
		expectDocumentLevel(m, ws.ID(), id, docsModule.LevelEdit)
		expires := time.Now().Add(time.Minute)
		m.documents.On("SaveLive", mock.Anything, params).Return(
			docsModule.Version{Document: id, Version: 3},
			docsModule.LiveWriting{Document: id, Version: 3, Writer: bot, ExpiresAt: expires}, nil).Once()
		resp, err := r.HandlePutLive(ctx, in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.LiveVersionOutput)
		require.True(t, ok)
		assert.EqualValues(t, 3, out.Version)
		assert.Equal(t, documents.LiveOutput{Version: 3, Writer: bot, ExpiresAt: expires}, out.Live)
	})

	for name, tc := range map[string]struct {
		err  error
		want resterrors.ErrorType
	}{
		"someone saved it since": {err: docsModule.ErrVersionConflict, want: resterrors.PageChanged},
		"members edit it":        {err: docsModule.ErrLiveEditing, want: resterrors.PageLiveEdited},
	} {
		t.Run(name, func(t *testing.T) {
			r, m := getInstance(t)
			expectPage(m, ws.ID(), id)
			expectDocumentLevel(m, ws.ID(), id, docsModule.LevelEdit)
			m.documents.On("SaveLive", mock.Anything, params).
				Return(docsModule.Version{}, docsModule.LiveWriting{}, tc.err).Once()
			_, err := r.HandlePutLive(ctx, in)
			refused(t, err, tc.want)
		})
	}
}
