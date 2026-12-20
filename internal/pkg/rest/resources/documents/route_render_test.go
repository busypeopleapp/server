package documents_test

import (
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/renders"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_Render(t *testing.T) {
	user := types.NewIDV7Random()

	input := func(t *testing.T, kind, source string) documents.RenderInput {
		t.Helper()
		ws := testhelpers.GetTestWorkspace(t)
		in := documents.RenderInput{Kind: kind, Source: source, Theme: "dark", Width: 600, Transparent: true}
		in.WorkspaceID, in.Workspace = ws.ID(), ws
		in.Session.User = user
		return in
	}

	t.Run("content is drawn as a PNG image", func(t *testing.T) {
		r, m := getInstance(t)
		m.renders.On("Render", mock.Anything, renders.Request{
			Kind: renders.KindMath, Source: "x^2",
			Options: renders.Options{Theme: renders.ThemeDark, Width: 600, Transparent: true},
		}).Return([]byte("\x89PNG"), nil).Once()

		res, err := r.HandleRender(t.Context(), input(t, "math", "x^2"))
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, res.StatusCode)
		assert.Equal(t, "image/png", res.ContentType)
		assert.NotEmpty(t, res.Headers.Get("ETag"))
		body, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		assert.Equal(t, "\x89PNG", string(body))
	})

	t.Run("errors are mapped", func(t *testing.T) {
		for err, typ := range map[error]resterrors.ErrorType{
			renders.ErrUnavailable:    resterrors.NoRenderer,
			renders.ErrRender:         resterrors.InvalidRequest,
			renders.ErrInvalidRequest: resterrors.InvalidRequest,
			renders.ErrUnknownKind:    resterrors.InvalidRequest,
		} {
			r, m := getInstance(t)
			m.renders.On("Render", mock.Anything, mock.Anything).Return(nil, err).Once()
			_, gotErr := r.HandleRender(t.Context(), input(t, "mermaid", "graph TD"))
			requireRestError(t, gotErr, typ)
		}
	})

	t.Run("every kind is listed, with whether it is drawn", func(t *testing.T) {
		r, m := getInstance(t)
		m.renders.On("Available", mock.Anything).Return([]renders.Kind{renders.KindMermaid}).Once()

		res, err := r.HandleGetRenderKinds(t.Context(), documents.RenderKindsInput{})
		require.NoError(t, err)
		out, ok := res.Response.(documents.RenderKindsOutput)
		require.True(t, ok)
		assert.Equal(t, []documents.RenderKindOutput{
			{Kind: "mermaid", Available: true}, {Kind: "math"}, {Kind: "math_inline"},
		}, out.Kinds)
	})
}
