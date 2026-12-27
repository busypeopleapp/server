package integrations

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
	module "busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

const (
	// defaultLogoSize is the logo's largest side when the request names none.
	defaultLogoSize = 256
	// logoCacheControl lets browsers and proxies keep a logo a day: its URL
	// changes with it.
	logoCacheControl = "public, max-age=86400"
	// logoPolicy is the Content-Security-Policy of a logo: nothing runs,
	// nothing loads, opened on its own.
	logoPolicy = "default-src 'none'; sandbox"
)

// HandlePostExchange trades a setup code for an integration's credentials.
// The integration's server calls it, with the code the admin's browser
// brought to its setup page.
func (r *Resources) HandlePostExchange(ctx context.Context, in ExchangeInput) (route.Response, error) {
	c, err := r.integrations.Exchange(ctx, in.Code)
	if errors.Is(err, module.ErrInvalidCode) {
		return route.Response{}, resterrors.NewBadRequest(
			locale.Get(ctx).Get("the setup code is invalid, expired or already used"),
		)
	}
	if err != nil {
		return route.Response{}, integrationError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: CredentialsOutput{
		InstallationID: c.Integration,
		ClientSecret:   c.ClientSecret,
		SigningSecret:  c.SigningSecret,
		TokenURL:       c.TokenURL,
		APIURL:         r.publicURL,
		WorkspaceID:    c.Workspace,
		WorkspaceSlug:  c.WorkspaceSlug,
		BotID:          c.Bot,
		Scopes:         scopeStrings(c.Scopes),
		Events:         eventStrings(c.Events),
	}}, nil
}

// HandlePostSettingsExchange tells an integration who opened its settings.
// The integration's server calls it with its access token, and the code the
// admin's browser brought to its settings page.
func (r *Resources) HandlePostSettingsExchange(ctx context.Context, in SettingsExchangeInput) (route.Response, error) {
	access, ok := module.GetAccess(ctx)
	if !ok {
		return route.Response{}, resterrors.NewForbidden(locale.Get(ctx).Get("only an integration may call this route"))
	}
	a, err := r.integrations.ExchangeSettings(ctx, access, in.Code)
	if errors.Is(err, module.ErrInvalidCode) {
		return route.Response{}, resterrors.NewBadRequest(
			locale.Get(ctx).Get("the settings code is invalid, expired or already used"),
		)
	}
	if err != nil {
		return route.Response{}, integrationError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: SettingsAdminOutput{
		UserID:            a.User,
		Name:              a.Name,
		EffectiveLocale:   string(a.Locale),
		EffectiveTimeZone: a.TimeZone,
		ReturnURL:         a.ReturnURL,
	}}, nil
}

// HandleGetLogo serves an integration's logo, the copy the API keeps of
// the one its manifest names.
func (r *Resources) HandleGetLogo(ctx context.Context, in LogoInput) (route.Response, error) {
	size := in.Size
	if size == 0 {
		size = defaultLogoSize
	}
	logo, hash, err := r.integrations.Logo(ctx, in.ID, size)
	if errors.Is(err, module.ErrNoSuchIntegration) {
		return route.Response{}, resterrors.NewNotFound(locale.Get(ctx).Get("this integration has no logo"))
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read an integration logo: %w", err)
	}
	etag := `"` + hash + "-" + strconv.Itoa(size) + `"`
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
		Body:          io.NopCloser(bytes.NewReader(logo)),
		ContentType:   "image/png",
		ContentLength: int64(len(logo)),
	}, nil
}

// RegisterPublicRoutes registers the routes the integrations and the
// browsers call without a session.
func (r *Resources) RegisterPublicRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/exchange", r.HandlePostExchange,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &CredentialsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The integration's credentials, given once")),
		route.WithResponse(http.StatusBadRequest, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The code is invalid, expired (after 5 minutes) or already used")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Integrations are off (IntegrationsOff)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Exchange a setup code")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"An integration's server trades the single-use code its setup page received for its credentials: its client_id (installation_id) and client_secret for the client_credentials grant at token_url, the secret signing its webhooks, and its workspace, bot, scopes and events. The secrets are given once: a new exchange replaces them. The integration is then active.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/settings/exchange", r.HandlePostSettingsExchange,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &SettingsAdminOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The admin who opened the settings")),
		route.WithResponse(
			http.StatusBadRequest,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The code is invalid, expired (after 5 minutes), already used or of another integration, or its admin no longer is one",
			),
		),
		route.WithResponse(
			http.StatusForbidden,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Integrations are off (IntegrationsOff), or the caller is not an integration",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Exchange a settings code")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"An integration's server trades, with its access token, the single-use code its settings page received for the workspace admin who opened it. No scope is needed. The integration's secret, tokens and state do not change.",
		)),
		route.WithAnyIntegration(),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/logo", r.HandleGetLogo,
		route.WithResponse(http.StatusOK, &route.BinaryResponse{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The logo, a PNG of at most size pixels")),
		route.WithResponse(http.StatusNotModified, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "The browser's copy (If-None-Match) is current")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such integration, or it has no usable logo")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read an integration's logo")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The logo of an integration and of its bot, as their logo_url gives it: the copy the API keeps of the logo its manifest names, so the browser never loads it from the integration's host. Public, cached a day.",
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
