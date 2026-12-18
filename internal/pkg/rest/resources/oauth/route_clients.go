package oauth

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-http-utils/headers"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
)

//go:generate bptool inputs -in $GOFILE

const (
	// logoCacheControl lets browsers and proxies keep a logo a day: its URL
	// changes with it.
	logoCacheControl = "public, max-age=86400"
	// logoPolicy is the Content-Security-Policy of a logo: nothing runs,
	// nothing loads, opened on its own.
	logoPolicy = "default-src 'none'; sandbox"
)

// HandleGetClientLogo serves an app's logo, the copy the API keeps of the
// one it registered (or of its site's favicon).
func (r *Resources) HandleGetClientLogo(ctx context.Context, in ClientLogoInput) (route.Response, error) {
	logo, err := r.oauth.ClientLogo(ctx, in.ID, in.Size)
	if errors.Is(err, module.ErrNoLogo) {
		return route.Response{}, resterrors.NewNotFound(locale.Get(ctx).Get("this app has no logo"))
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read a client logo: %w", err)
	}
	etag := `"` + logo.Hash[:min(len(logo.Hash), viaapprest.LogoVersionLength)] + "-" + strconv.Itoa(in.Size) + `"`
	h := http.Header{}
	h.Set(headers.CacheControl, logoCacheControl)
	h.Set(headers.ETag, etag)
	h.Set(headers.XContentTypeOptions, "nosniff")
	h.Set(headers.ContentSecurityPolicy, logoPolicy)
	h.Set("Cross-Origin-Resource-Policy", "cross-origin")
	if matchesETag(in.IfNoneMatch, etag) {
		return route.Response{StatusCode: http.StatusNotModified, Headers: h}, nil
	}
	return route.Response{
		StatusCode:    http.StatusOK,
		Headers:       h,
		Body:          io.NopCloser(bytes.NewReader(logo.Image)),
		ContentType:   logo.ContentType,
		ContentLength: int64(len(logo.Image)),
	}, nil
}

// RegisterClientRoutes registers the client routes.
func (r *Resources) RegisterClientRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/clients/{id}/logo", r.HandleGetClientLogo,
		route.WithResponse(http.StatusOK, &route.BinaryResponse{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The logo, a PNG of at most 256 pixels")),
		route.WithResponse(http.StatusNotModified, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "The browser's copy (If-None-Match) is current")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such client, or it has no usable logo")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read an app's logo")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The logo of an OAuth client (an app such as an MCP client), as the logo_uri of requests and grants gives it: the copy the API keeps of the logo the app registered, or of its site's favicon, so the browser never loads it from the app's host. Public, cached a day.",
		)),
	)
}

// matchesETag reports whether an If-None-Match header names an ETag.
func matchesETag(ifNoneMatch, etag string) bool {
	for v := range strings.SplitSeq(ifNoneMatch, ",") {
		v = strings.TrimPrefix(strings.TrimSpace(v), "W/")
		if v == etag || v == "*" {
			return true
		}
	}
	return false
}
