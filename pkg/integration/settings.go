package integration

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
)

// Settings is a workspace admin opening the integration's settings page
// ([WithSettings]).
type Settings struct {
	// Installation is the installation whose settings they open: the
	// integration in their workspace.
	Installation Installation
	// Admin is who opened the page, as the server tells it.
	Admin SettingsAdmin
	// ReturnURL leads back to the integration's page in BusyPeople. It comes
	// from the server, not from the page's query, which anyone may write.
	ReturnURL string
}

// SettingsAdmin is the workspace admin who opened the settings page.
type SettingsAdmin struct {
	// UserID is their id, as [Member.UserID].
	UserID string `json:"user_id"`
	// Name is how to call them.
	Name string `json:"name"`
	// EffectiveLocale is the language to show them the page in, such as
	// fr_FR, as [Member.EffectiveLocale].
	EffectiveLocale string `json:"effective_locale"`
	// EffectiveTimeZone is the time zone to give them times in, as
	// [Member.EffectiveTimeZone].
	EffectiveTimeZone string `json:"effective_time_zone"`
}

// ExchangeSettings trades the single-use code of a settings page for the
// admin who opened it: POST /integrations/settings/exchange. It changes
// nothing of the installation. [ErrInvalidSettingsCode] when the code cannot
// be exchanged. No scope is needed. A [Bot] does it itself ([WithSettings]).
func (c *Client) ExchangeSettings(ctx context.Context, code string) (Settings, error) {
	var out struct {
		SettingsAdmin

		ReturnURL string `json:"return_url"`
	}
	err := c.Do(ctx, http.MethodPost, "/integrations/settings/exchange", map[string]string{"code": code}, &out)
	if apiErr, ok := errors.AsType[*APIError](err); ok && apiErr.Status == http.StatusBadRequest {
		return Settings{}, fmt.Errorf("%w: %w", ErrInvalidSettingsCode, err)
	}
	if err != nil {
		return Settings{}, err
	}
	back, ok := returnURL(out.ReturnURL)
	if out.UserID == "" || !ok {
		return Settings{}, errSettingsAnswer
	}
	return Settings{Installation: c.in, Admin: out.SettingsAdmin, ReturnURL: back}, nil
}

// Errors of the settings page's requests.
var (
	// errSettingsAnswer is an answer of the exchange without what it must
	// give.
	errSettingsAnswer = errors.New("unexpected answer of the settings exchange")
	// errSettingsRequest is a request without what BusyPeople adds to the
	// settings_url, or naming another API than the installation's.
	errSettingsRequest = errors.New("invalid settings request")
)

// settingsTitle is the title of the settings page's messages.
const settingsTitle = "Settings"

// serveSettings serves the settings page: the admin's browser brings the
// code, exchanged server to server for who they are; then the integration's
// function answers.
func (b *Bot) serveSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// The page's URL holds a code: not kept, nor told to other sites.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if b.opts.onSettings == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	s, status, err := b.settings(ctx, q)
	if err != nil {
		b.opts.logger.WarnContext(ctx, "opening the integration's settings failed",
			slog.String("installation", q.Get(ParamInstallation)), slog.Any("error", err))
		writePage(
			w,
			status,
			settingsTitle,
			"The settings of "+b.manifest.Name+" cannot be opened: "+settingsMessage(err),
		)
		return
	}
	b.opts.onSettings(w, r, s)
}

// settings finds the installation a settings request names and exchanges its
// code; on failure, the status to answer.
func (b *Bot) settings(ctx context.Context, q url.Values) (Settings, int, error) {
	code, installation, apiURL := q.Get(ParamCode), q.Get(ParamInstallation), q.Get(ParamAPIURL)
	if code == "" || installation == "" || apiURL == "" {
		return Settings{}, http.StatusBadRequest, fmt.Errorf("%w: a parameter is missing", errSettingsRequest)
	}
	in, err := b.store.Get(ctx, installation)
	if errors.Is(err, ErrNoInstallation) {
		return Settings{}, http.StatusNotFound, err
	}
	if err != nil {
		return Settings{}, http.StatusInternalServerError, fmt.Errorf("failed to read the installation: %w", err)
	}
	if strings.TrimSuffix(apiURL, "/") != in.APIURL {
		return Settings{}, http.StatusBadRequest, fmt.Errorf("%w: another API", errSettingsRequest)
	}
	// The access token goes to the stored API URL, never to the query's.
	c, err := b.Client(ctx, installation)
	if err != nil {
		return Settings{}, http.StatusInternalServerError, err
	}
	s, err := c.ExchangeSettings(ctx, code)
	if errors.Is(err, ErrInvalidSettingsCode) {
		return Settings{}, http.StatusBadRequest, err
	}
	if err != nil {
		return Settings{}, http.StatusBadGateway, err
	}
	s.Installation = in
	return s, http.StatusOK, nil
}

// settingsMessage tells the admin why the settings cannot be opened.
func settingsMessage(err error) string {
	switch {
	case errors.Is(err, ErrInvalidSettingsCode):
		return "the link expired or was already used. Open the settings again from BusyPeople."
	case errors.Is(err, errSettingsRequest):
		return "the link is invalid. Open the settings from BusyPeople."
	case errors.Is(err, ErrNoInstallation), errors.Is(err, ErrInvalidClient):
		return "the integration must run its setup again, from BusyPeople."
	case errors.Is(err, ErrUnavailable):
		return "integrations are off for this workspace."
	}
	return "open them again from BusyPeople."
}
