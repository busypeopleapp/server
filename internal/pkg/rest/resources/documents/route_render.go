package documents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"slices"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/renders"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// renderRateLimit is how many drawings a member asks for in a minute: each
// may start a headless Chromium.
const renderRateLimit = 120

// HandleGetRenderKinds lists the kinds of content this instance draws.
func (r *Resources) HandleGetRenderKinds(ctx context.Context, _ RenderKindsInput) (route.Response, error) {
	available := r.renders.Available(ctx)
	out := RenderKindsOutput{Kinds: make([]RenderKindOutput, 0, len(renders.KindValues()))}
	for _, k := range renders.KindValues() {
		out.Kinds = append(out.Kinds, RenderKindOutput{Kind: string(k), Available: slices.Contains(available, k)})
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandleRender draws content as a PNG image.
func (r *Resources) HandleRender(ctx context.Context, in RenderInput) (route.Response, error) {
	image, err := r.renders.Render(ctx, renders.Request{
		Kind:   renders.Kind(in.Kind),
		Source: in.Source,
		Options: renders.Options{
			Theme: renders.Theme(in.Theme), Width: in.Width, Transparent: in.Transparent,
		},
	})
	if err != nil {
		return route.Response{}, renderError(ctx, err)
	}
	sum := sha256.Sum256(image)
	headers := http.Header{}
	headers.Set("Cache-Control", "private, max-age=86400")
	headers.Set("ETag", `"`+hex.EncodeToString(sum[:16])+`"`)
	headers.Set("X-Content-Type-Options", "nosniff")
	return route.Response{
		StatusCode: http.StatusOK, Headers: headers, Body: io.NopCloser(bytes.NewReader(image)),
		ContentType: "image/png", ContentLength: int64(len(image)),
	}, nil
}

// RegisterRenderRoutes registers the render routes.
func (r *Resources) RegisterRenderRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/render", r.HandleGetRenderKinds,
		route.WithAllowedInReadOnly(),
		route.WithResponse(http.StatusOK, &RenderKindsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Every kind, and whether this instance draws it")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List the kinds of content drawn as images")),
		route.WithScope("pages:read"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/render", r.HandleRender,
		route.WithAllowedInReadOnly(),
		route.WithDecodeBody(),
		route.WithRatelimitAuthenticated(renderRateLimit),
		route.WithResponse(http.StatusNotImplemented, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "This instance does not draw this kind (NoRenderer)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Draw content as an image")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Draw what a client cannot show itself, such as a terminal, as a PNG image at twice its display size: a Mermaid diagram, or a LaTeX formula as a block or in a line. Images are cached by what draws them. A source that cannot be drawn answers 422; a kind this instance does not draw (no mermaid-cli, no Gotenberg service) 501 NoRenderer: GET /documents/render lists them.",
		)),
		route.WithScope("pages:read"),
	)
}

// renderError maps the errors of a drawing.
func renderError(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, renders.ErrUnavailable):
		return resterrors.NewNoRenderer()
	case errors.Is(err, renders.ErrRender), errors.Is(err, renders.ErrInvalidRequest):
		restErr := resterrors.NewInvalidRequest()
		restErr.FieldError("source", loc.Get("this content cannot be drawn"))
		return restErr
	case errors.Is(err, renders.ErrUnknownKind):
		restErr := resterrors.NewInvalidRequest()
		restErr.FieldError("kind", loc.Get("unknown kind"))
		return restErr
	}
	return err
}
