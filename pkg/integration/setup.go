package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
)

// The query parameters the admin's browser brings to the setup and settings
// pages, and the fields of a setup the server posts.
const (
	// ParamCode is the single-use code, valid 5 minutes.
	ParamCode = "code"
	// ParamInstallation is the installation's id.
	ParamInstallation = "installation"
	// ParamAPIURL is the REST API's URL, where the code is exchanged.
	ParamAPIURL = "api_url"
	// ParamReturnURL is where to send the admin back: the integration's
	// page in the web app.
	ParamReturnURL = "return_url"
)

// Errors of the setup.
var (
	// ErrInvalidSetup is a setup request or exchange answer that does not
	// hold together: a missing parameter, an API URL refused, an answer
	// for another installation or API.
	ErrInvalidSetup = errors.New("invalid setup")
	// ErrOtherServer is an exchange answering an installation id the
	// store already holds for another API URL: refused, so that a forged
	// setup cannot replace the credentials of a real installation.
	ErrOtherServer = errors.New("the installation is known from another server")
)

// Exchange trades a setup code for the installation's credentials, at
// the API apiURL: POST /integrations/exchange. The server answers them
// once; a new exchange (the secret rotated) replaces them. An invalid,
// expired or used code is an [*APIError] (400); integrations off one
// matching [ErrUnavailable].
func Exchange(ctx context.Context, client *http.Client, apiURL, code string) (Installation, error) {
	apiURL = strings.TrimSuffix(apiURL, "/")
	body, err := json.Marshal(map[string]string{"code": code})
	if err != nil {
		return Installation{}, fmt.Errorf("failed to encode the setup code: %w", err)
	}
	// G704: the caller checks the API URL ([WithAPIURLCheck] for a Bot).
	endpoint := apiURL + "/integrations/exchange"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body)) //nolint:gosec // G704

	if err != nil {
		return Installation{}, fmt.Errorf("failed to build the exchange: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if client == nil {
		client = &http.Client{Timeout: defaultHTTPTimeout}
	}
	resp, err := client.Do(req) //nolint:gosec // G704: the API URL is the caller's, checked by it
	if err != nil {
		return Installation{}, fmt.Errorf("failed to exchange the setup code: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Installation{}, readAPIError(resp)
	}
	var in Installation
	if err = json.NewDecoder(io.LimitReader(resp.Body, maxErrorAnswer)).Decode(&in); err != nil {
		return Installation{}, fmt.Errorf("failed to decode the credentials: %w", err)
	}
	in.APIURL = strings.TrimSuffix(in.APIURL, "/")
	if in.ID == "" || in.ClientSecret == "" || in.SigningSecret == "" || in.BotID == "" {
		return Installation{}, fmt.Errorf("%w: incomplete credentials", ErrInvalidSetup)
	}
	// The secrets only ever go to the API that gave them.
	if in.APIURL != apiURL || !strings.HasPrefix(in.TokenURL, apiURL+"/") {
		return Installation{}, fmt.Errorf("%w: credentials for another API (%s)", ErrInvalidSetup, in.APIURL)
	}
	return in, nil
}

// serveSetup serves the setup page: the admin's browser brings the code
// (GET), exchanged server to server for the credentials, saved in the store;
// then the browser goes back to the workspace. The server may bring the code
// itself (POST), see [Bot.servePostedSetup].
func (b *Bot) serveSetup(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		b.servePostedSetup(w, r)
		return
	default:
		w.Header().Set("Allow", http.MethodGet+", "+http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	status, err := b.setup(r.Context(), q)
	if err != nil {
		writePage(w, status, setupTitle, "The setup of "+b.manifest.Name+" failed: "+setupMessage(err))
		return
	}
	if back, ok := returnURL(q.Get(ParamReturnURL)); ok {
		// Only after an exchange the API URL check let through succeeded.
		http.Redirect(w, r, back, http.StatusFound) //nolint:gosec // G710: see above
		return
	}
	writePage(w, http.StatusOK, setupTitle, b.manifest.Name+" is set up: you may close this page.")
}

// servePostedSetup runs a setup without a browser: the server posts, as a
// JSON object, what an admin's browser brings in the query. It answers 204
// once the credentials are saved, else the status of the failure with a
// short message, and never redirects.
func (b *Bot) servePostedSetup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var body struct {
		Code         string `json:"code"`
		Installation string `json:"installation"`
		APIURL       string `json:"api_url"`
		ReturnURL    string `json:"return_url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSetupBody)).Decode(&body); err != nil {
		status := http.StatusBadRequest
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			status = http.StatusRequestEntityTooLarge
		}
		http.Error(w, "the setup request is invalid.", status)
		return
	}
	if status, err := b.setup(r.Context(), url.Values{
		ParamCode:         {body.Code},
		ParamInstallation: {body.Installation},
		ParamAPIURL:       {body.APIURL},
		ParamReturnURL:    {body.ReturnURL},
	}); err != nil {
		http.Error(w, setupMessage(err), status)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setup runs a setup and logs how it went; on failure, the status to
// answer.
func (b *Bot) setup(ctx context.Context, q url.Values) (int, error) {
	in, status, err := b.install(ctx, q)
	if err != nil {
		b.opts.logger.WarnContext(ctx, "integration setup failed",
			slog.String("installation", q.Get(ParamInstallation)), slog.Any("error", err))
		return status, err
	}
	b.opts.logger.InfoContext(ctx, "integration set up",
		slog.String("installation", in.ID), slog.String("workspace", in.WorkspaceSlug))
	return status, nil
}

// install exchanges a code and saves the credentials; on failure, the
// status to answer.
func (b *Bot) install(ctx context.Context, q url.Values) (Installation, int, error) {
	code, installation, apiURL := q.Get(ParamCode), q.Get(ParamInstallation), q.Get(ParamAPIURL)
	if code == "" || apiURL == "" {
		return Installation{}, http.StatusBadRequest, fmt.Errorf("%w: no code or API URL", ErrInvalidSetup)
	}
	if err := b.opts.checkAPIURL(apiURL); err != nil {
		return Installation{}, http.StatusBadRequest, fmt.Errorf("%w: %w", ErrInvalidSetup, err)
	}
	in, err := Exchange(ctx, b.opts.http, apiURL, code)
	if err != nil {
		return Installation{}, http.StatusBadGateway, err
	}
	if installation != "" && installation != in.ID {
		return Installation{}, http.StatusBadGateway,
			fmt.Errorf("%w: credentials for another installation", ErrInvalidSetup)
	}
	in.WebURL = webURL(q.Get(ParamReturnURL))
	known, err := b.store.Get(ctx, in.ID)
	switch {
	case err == nil && known.APIURL != in.APIURL:
		return Installation{}, http.StatusConflict, ErrOtherServer
	case err != nil && !errors.Is(err, ErrNoInstallation):
		return Installation{}, http.StatusInternalServerError, err
	}
	if err = b.store.Save(ctx, in); err != nil {
		return Installation{}, http.StatusInternalServerError, fmt.Errorf("failed to save the installation: %w", err)
	}
	if b.opts.onInstall != nil {
		if err = b.opts.onInstall(ctx, in); err != nil {
			return Installation{}, http.StatusInternalServerError, err
		}
	}
	b.installed(in)
	return in, http.StatusOK, nil
}

// returnURL is the return URL when it is an absolute http(s) URL.
func returnURL(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != schemeHTTPS && u.Scheme != schemeHTTP) || u.Host == "" || u.User != nil {
		return "", false
	}
	return u.String(), true
}

// webURL is the web app of a return URL: its origin.
func webURL(raw string) string {
	back, ok := returnURL(raw)
	if !ok {
		return ""
	}
	u, err := url.Parse(back)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// setupMessage tells the admin why the setup failed.
func setupMessage(err error) string {
	switch {
	case errors.Is(err, ErrUnavailable):
		return "integrations are off for this workspace."
	case errors.Is(err, ErrOtherServer):
		return "this installation is already known from another server."
	case errors.Is(err, ErrInvalidSetup):
		return "the setup request is invalid."
	}
	if apiErr, ok := errors.AsType[*APIError](err); ok && apiErr.Status == http.StatusBadRequest {
		return "the setup link expired or was already used: start the setup again from the workspace."
	}
	return "try again from the workspace."
}

const (
	// setupTitle is the title of the setup page.
	setupTitle = "Setup"
	// maxSetupBody is what is read of a setup the server posts.
	maxSetupBody = 16 << 10
)

// writePage answers a page of the integration with a message.
func writePage(w http.ResponseWriter, status int, title, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, "<!DOCTYPE html><meta charset=\"utf-8\"><title>"+html.EscapeString(title)+"</title><p>"+
		html.EscapeString(message)+"</p>")
}
