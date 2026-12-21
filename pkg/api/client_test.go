package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"busypeople.tech/server/pkg/api"
)

func TestNew_SendsTheSessionHeaders(t *testing.T) {
	var got http.Header
	srv := server(t, api.Version, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/workspaces/by_slug/acme" {
			t.Errorf("path = %s, want /workspaces/by_slug/acme", r.URL.Path)
		}
		got = r.Header.Clone()
		writeJSON(w, http.StatusOK, map[string]any{"slug": "acme", "name": "Acme"})
	})
	c := newClient(t, srv.URL,
		api.WithToken("tok"),
		api.WithClientName("desktop/1.2.3"),
		api.WithDeviceName("Julien’s MacBook Pro"),
		api.WithWorkspace("0b5d6a3e-0000-4000-8000-000000000001"),
		api.WithHeader("Accept-Language", "fr"),
	)

	res, err := c.WorkspacesBySlugSlugGetWithResponse(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if res.JSON200 == nil || res.JSON200.Slug != "acme" || res.JSON200.Name != "Acme" {
		t.Fatalf("workspace = %+v", res.JSON200)
	}
	for key, want := range map[string]string{
		"Authorization":          "Bearer tok",
		"X-BusyPeople-Client":    "desktop/1.2.3",
		"X-BusyPeople-Device":    "Julien%E2%80%99s%20MacBook%20Pro",
		"X-BusyPeople-Workspace": "0b5d6a3e-0000-4000-8000-000000000001",
		"Accept-Language":        "fr",
	} {
		if got.Get(key) != want {
			t.Errorf("%s = %q, want %q", key, got.Get(key), want)
		}
	}
}

func TestNew_TokenFunc(t *testing.T) {
	var auths []string
	srv := server(t, api.Version, func(w http.ResponseWriter, r *http.Request) {
		auths = append(auths, r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusNoContent)
	})
	token := "first"
	c := newClient(t, srv.URL, api.WithTokenFunc(func(context.Context) (string, error) { return token, nil }))

	if _, err := c.SessionsDeleteWithResponse(t.Context()); err != nil {
		t.Fatal(err)
	}
	token = "second"
	if _, err := c.SessionsDeleteWithResponse(t.Context()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(auths, ",") != "Bearer first,Bearer second" {
		t.Errorf("Authorization = %v", auths)
	}
}

func TestNew_TokenFuncError(t *testing.T) {
	srv := server(t, api.Version, func(http.ResponseWriter, *http.Request) {
		t.Error("the request is sent")
	})
	wantErr := errors.New("no token")
	c := newClient(t, srv.URL, api.WithTokenFunc(func(context.Context) (string, error) { return "", wantErr }))

	_, err := c.SessionsDeleteWithResponse(t.Context())
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want %v", err, wantErr)
	}
}

func TestSessionsPost_CodeVerifier(t *testing.T) {
	srv := server(t, api.Version, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/sessions" {
			t.Errorf("%s %s, want POST /sessions", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["code"] != "the-code" || body["code_verifier"] != "the-verifier" {
			t.Errorf("body = %v", body)
		}
		if r.Header.Get("Authorization") != "" {
			t.Errorf("Authorization = %q, want none", r.Header.Get("Authorization"))
		}
		writeJSON(w, http.StatusCreated, map[string]any{"session": map[string]any{"token": "session-token"}})
	})
	c := newClient(t, srv.URL, api.WithClientName("desktop/1.2.3"))

	res, err := c.SessionsPostWithResponse(t.Context(), nil, api.SessionsPostJSONRequestBody{
		Code:         new("the-code"),
		CodeVerifier: new("the-verifier"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.JSON201 == nil || res.JSON201.Session == nil || res.JSON201.Session.Token != "session-token" {
		t.Fatalf("answer = %s", res.Body)
	}
}

func TestSessionsRefreshGet(t *testing.T) {
	srv := server(t, api.Version, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/sessions/refresh" {
			t.Errorf("%s %s, want GET /sessions/refresh", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer old" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		writeJSON(w, http.StatusOK, map[string]any{"session": map[string]any{"token": "new"}})
	})
	c := newClient(t, srv.URL, api.WithToken("old"))

	res, err := c.SessionsRefreshGetWithResponse(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.JSON200 == nil || res.JSON200.Session == nil || res.JSON200.Session.Token != "new" {
		t.Fatalf("answer = %s", res.Body)
	}
}

func TestAPIError(t *testing.T) {
	sentinels := []error{
		api.ErrUnauthorized, api.ErrForbidden, api.ErrNotFound, api.ErrConflict, api.ErrInvalid,
		api.ErrAppUpdateRequired,
	}
	tests := []struct {
		status int
		want   error
	}{
		{http.StatusUnauthorized, api.ErrUnauthorized},
		{http.StatusForbidden, api.ErrForbidden},
		{http.StatusNotFound, api.ErrNotFound},
		{http.StatusConflict, api.ErrConflict},
		{http.StatusUnprocessableEntity, api.ErrInvalid},
		{http.StatusUpgradeRequired, api.ErrAppUpdateRequired},
		{http.StatusInternalServerError, nil},
	}
	for _, tt := range tests {
		t.Run(strconv.Itoa(tt.status), func(t *testing.T) {
			srv := server(t, api.Version, func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, tt.status, map[string]any{
					"type":    "SomeType",
					"message": "some message",
					"fields":  map[string][]string{"slug": {"taken"}},
					"data":    map[string]any{"attempts_left": 2},
				})
			})
			c := newClient(t, srv.URL)

			res, err := c.WorkspacesBySlugSlugGetWithResponse(t.Context(), "acme")
			if res != nil {
				t.Errorf("answer = %+v, want none", res)
			}
			var apiErr *api.APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("err = %v, want an *APIError", err)
			}
			if apiErr.Status != tt.status || apiErr.Type != "SomeType" || apiErr.Message != "some message" ||
				apiErr.Fields["slug"][0] != "taken" || string(apiErr.Data) != `{"attempts_left":2}` {
				t.Errorf("error = %+v", apiErr)
			}
			for _, sentinel := range sentinels {
				want := tt.want != nil && errors.Is(tt.want, sentinel)
				if errors.Is(err, sentinel) != want {
					t.Errorf("errors.Is(%v) = %t", sentinel, errors.Is(err, sentinel))
				}
			}
		})
	}
}

func TestAPIError_AppUpdate(t *testing.T) {
	srv := server(t, api.Version, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusUpgradeRequired, map[string]any{
			"type":    "AppUpdateRequired",
			"message": "This app is too old for this instance: update it",
			"data":    map[string]any{"app_kind": "desktop", "min_version": "1.2.0"},
		})
	})
	c := newClient(t, srv.URL, api.WithClientName("desktop/1.1.0"))

	_, err := c.WorkspacesBySlugSlugGetWithResponse(t.Context(), "acme")
	if !errors.Is(err, api.ErrAppUpdateRequired) {
		t.Fatalf("err = %v, want ErrAppUpdateRequired", err)
	}
	var apiErr *api.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want an *APIError", err)
	}
	update, ok := apiErr.AppUpdate()
	if !ok || update != (api.AppUpdate{Kind: "desktop", MinVersion: "1.2.0"}) {
		t.Errorf("AppUpdate() = %+v, %t", update, ok)
	}
	if _, ok = (&api.APIError{Status: http.StatusNotFound}).AppUpdate(); ok {
		t.Error("a 404 tells an app update")
	}
}

func TestAPIError_NotJSON(t *testing.T) {
	srv := server(t, api.Version, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "bad gateway", http.StatusBadGateway)
	})
	c := newClient(t, srv.URL)

	_, err := c.WorkspacesBySlugSlugGetWithResponse(t.Context(), "acme")
	var apiErr *api.APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadGateway || apiErr.Type != "Bad Gateway" {
		t.Errorf("err = %v", err)
	}
}

func TestNew_VersionCheck(t *testing.T) {
	var major, minor, patch int
	if _, err := fmt.Sscanf(api.Version, "v%d.%d.%d", &major, &minor, &patch); err != nil {
		t.Fatalf("api.Version %q: %s", api.Version, err)
	}
	tests := []struct {
		server string
		ok     bool
	}{
		{api.Version, true},
		{fmt.Sprintf("v%d.%d.%d", major, minor, patch+1), true},
		{fmt.Sprintf("v%d.%d.0-rc.1+abc", major, minor+1), true},
		{fmt.Sprintf("v%d.0.0", major+1), false},
		{"0.0.0", true},
		{"not a version", false},
	}
	if minor > 0 {
		tests = append(tests, struct {
			server string
			ok     bool
		}{fmt.Sprintf("v%d.%d.9", major, minor-1), false})
	}
	if major > 0 {
		tests = append(tests, struct {
			server string
			ok     bool
		}{fmt.Sprintf("v%d.%d.%d", major-1, minor+1, patch), false})
	}
	for _, tt := range tests {
		t.Run(tt.server, func(t *testing.T) {
			srv := server(t, tt.server, nil)

			_, err := api.New(t.Context(), api.WithURL(srv.URL), api.WithToken("tok"))
			if tt.ok {
				if err != nil {
					t.Errorf("err = %v", err)
				}
				return
			}
			var versionErr *api.VersionError
			if !errors.Is(err, api.ErrIncompatibleVersion) || !errors.As(err, &versionErr) ||
				versionErr.Server != tt.server || versionErr.Client != api.Version {
				t.Errorf("err = %v, want a *VersionError", err)
			}
		})
	}
}

func TestNew_WithoutVersionCheck(t *testing.T) {
	srv := server(t, "v999.0.0", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	c, err := api.New(t.Context(), api.WithURL(srv.URL), api.WithoutVersionCheck())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.SessionsDeleteWithResponse(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestNew_URL(t *testing.T) {
	for _, u := range []string{"", "api.example.com", "ftp://api.example.com", "https://"} {
		if _, err := api.New(t.Context(), api.WithURL(u), api.WithoutVersionCheck()); err == nil {
			t.Errorf("New(WithURL(%q)) succeeded", u)
		}
	}
}

func TestWithLogger(t *testing.T) {
	srv := server(t, api.Version, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	c := newClient(t, srv.URL, api.WithToken("secret-token"), api.WithLogger(logger))

	if _, err := c.SessionsDeleteWithResponse(t.Context()); err != nil {
		t.Fatal(err)
	}
	logs := buf.String()
	for _, want := range []string{"method=DELETE", "path=/sessions", "status=204", "path=/monitoring/version"} {
		if !strings.Contains(logs, want) {
			t.Errorf("logs miss %q:\n%s", want, logs)
		}
	}
	if strings.Contains(logs, "secret-token") {
		t.Errorf("logs hold the token:\n%s", logs)
	}
}

// server is an API whose GET /monitoring/version answers version, which
// it checks is asked without the session's token, and whose other routes
// are handled by next.
func server(t *testing.T, version string, next http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/monitoring/version" {
			if r.Header.Get("Authorization") != "" {
				t.Errorf("the version is asked with Authorization %q", r.Header.Get("Authorization"))
			}
			writeJSON(w, http.StatusOK, map[string]any{"version": version})
			return
		}
		if next == nil {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			return
		}
		next(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// newClient is a client of the API at u, checked against its version.
func newClient(t *testing.T, u string, opts ...api.Option) *api.ClientWithResponses {
	t.Helper()
	c, err := api.New(t.Context(), append([]api.Option{api.WithURL(u)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// writeJSON answers v as JSON with status.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
