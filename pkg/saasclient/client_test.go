package saasclient_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"busypeople.tech/server/pkg/saasclient"
)

const audience = "https://example.com"

// instance is a fake instance: it checks each token as the server does
// (signature, algorithm, audience, lifetime, a fresh id), then records the
// request and answers with status and body.
type instance struct {
	t      *testing.T
	public ed25519.PublicKey
	status int
	body   string

	mu      sync.Mutex
	ids     map[string]bool
	method  string
	path    string
	request map[string]any
}

func newInstance(t *testing.T, status int, body string) (*instance, *saasclient.Client) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	in := &instance{t: t, public: public, status: status, body: body, ids: map[string]bool{}}
	srv := httptest.NewServer(in)
	t.Cleanup(srv.Close)
	return in, saasclient.New(srv.URL+"/", audience+"/", private, srv.Client())
}

func (in *instance) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if err := in.verify(r.Header.Get(saasclient.HeaderName)); err != nil {
		in.t.Errorf("token: %v", err)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	in.method, in.path, in.request = r.Method, r.URL.EscapedPath(), nil
	if b, _ := io.ReadAll(r.Body); len(b) > 0 {
		if err := json.Unmarshal(b, &in.request); err != nil {
			in.t.Errorf("body: %v", err)
		}
		if r.Header.Get("Content-Type") != "application/json" {
			in.t.Errorf("Content-Type %q", r.Header.Get("Content-Type"))
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(in.status)
	_, _ = io.WriteString(w, in.body)
}

// verify checks a token as the instance does.
func (in *instance) verify(tok string) error {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return errors.New("not a JWT")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !ed25519.Verify(in.public, []byte(parts[0]+"."+parts[1]), sig) {
		return errors.New("bad signature")
	}
	var header struct {
		Alg string `json:"alg"`
	}
	var claims struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Iat int64  `json:"iat"`
		Jti string `json:"jti"`
	}
	h, _ := base64.RawURLEncoding.DecodeString(parts[0])
	c, _ := base64.RawURLEncoding.DecodeString(parts[1])
	if json.Unmarshal(h, &header) != nil || json.Unmarshal(c, &claims) != nil {
		return errors.New("unreadable header or claims")
	}
	switch {
	case header.Alg != "EdDSA":
		return errors.New("alg " + header.Alg)
	case claims.Aud != audience:
		return errors.New("aud " + claims.Aud)
	case claims.Exp <= time.Now().Unix() || claims.Exp > time.Now().Add(time.Minute).Unix():
		return errors.New("exp out of the minute ahead")
	case claims.Jti == "" || len(claims.Jti) > 255 || in.ids[claims.Jti]:
		return errors.New("jti missing, too long or reused")
	}
	in.ids[claims.Jti] = true
	return nil
}

func TestPutPlan(t *testing.T) {
	in, c := newInstance(
		t,
		http.StatusCreated,
		`{"external_id":"pro-2026","id":"0193","name":"Pro","users":null,"features":["calls"],"limits":{"groups":5}}`,
	)
	plan, created, err := c.PutPlan(context.Background(), "pro 2026", saasclient.Plan{
		Name:     "Pro",
		Storage:  new(int64(1 << 30)),
		Features: []string{"calls"},
		Limits:   map[string]int64{"groups": 5},
	})
	if err != nil || !created {
		t.Fatalf("created %v, err %v", created, err)
	}
	if in.method != http.MethodPut || in.path != "/saas/plans/pro%202026" {
		t.Errorf("%s %s", in.method, in.path)
	}
	if in.request["storage"] != float64(1<<30) || in.request["name"] != "Pro" {
		t.Errorf("request %v", in.request)
	}
	if _, ok := in.request["users"]; ok {
		t.Error("a quota left out must not be sent: it means unlimited")
	}
	if plan.ExternalID != "pro-2026" || plan.ID != "0193" || plan.Limits["groups"] != 5 {
		t.Errorf("plan %+v", plan)
	}
}

func TestPutPlanUpdated(t *testing.T) {
	_, c := newInstance(t, http.StatusOK, `{"external_id":"pro-2026","name":"Pro"}`)
	_, created, err := c.PutPlan(context.Background(), "pro-2026", saasclient.Plan{Name: "Pro"})
	if err != nil || created {
		t.Fatalf("created %v, err %v", created, err)
	}
}

func TestPutWorkspace(t *testing.T) {
	in, c := newInstance(t, http.StatusCreated, `{
		"external_id":"ws-1","id":"0194","name":"Acme","slug":"acme","url":"https://acme.example.com",
		"plan":"pro-2026","state":"active","deleted_at":null,
		"owner":{"id":"0195","email":"ann@acme.test","accepted":false,
			"invitation_link":"https://example.com/activate/x","invitation_expires_at":"2026-12-16T10:00:00Z"}}`)
	ws, created, err := c.PutWorkspace(context.Background(), "ws-1", saasclient.Workspace{
		Name:  "Acme",
		Slug:  "acme",
		Plan:  new("pro-2026"),
		State: saasclient.Active,
		Owner: saasclient.Owner{Email: "ann@acme.test", FirstName: "Ann", LastName: "Lee", Locale: "fr_FR"},
	})
	if err != nil || !created {
		t.Fatalf("created %v, err %v", created, err)
	}
	if in.path != "/saas/workspaces/ws-1" || in.request["state"] != "active" || in.request["plan"] != "pro-2026" {
		t.Errorf("%s %v", in.path, in.request)
	}
	owner, _ := in.request["owner"].(map[string]any)
	if owner["first_name"] != "Ann" || owner["locale"] != "fr_FR" {
		t.Errorf("owner %v", owner)
	}
	if ws.Owner == nil || ws.Owner.InvitationLink == nil || ws.Owner.InvitationExpiresAt == nil || ws.URL == "" {
		t.Errorf("workspace %+v", ws)
	}
}

func TestPutIntegration(t *testing.T) {
	const manifest = "https://bot.example.com/manifest.json"
	in, c := newInstance(t, http.StatusCreated,
		`{"id":"0196","name":"Bot","manifest_url":"`+manifest+`","state":"active"}`)
	got, added, err := c.PutIntegration(context.Background(), "ws/1", manifest)
	if err != nil || !added {
		t.Fatalf("added %v, err %v", added, err)
	}
	if in.method != http.MethodPut || in.path != "/saas/workspaces/ws%2F1/integrations" ||
		len(in.request) != 1 || in.request["manifest_url"] != manifest {
		t.Errorf("%s %s %v", in.method, in.path, in.request)
	}
	want := saasclient.ManagedIntegration{
		ID: "0196", Name: "Bot", ManifestURL: manifest, State: saasclient.IntegrationActive,
	}
	if got != want {
		t.Errorf("integration %+v", got)
	}

	_, c = newInstance(t, http.StatusOK, `{"id":"0196","state":"removed"}`)
	got, added, err = c.PutIntegration(context.Background(), "ws-1", manifest)
	if err != nil || added || got.State != saasclient.IntegrationRemoved {
		t.Errorf("%+v, added %v, err %v", got, added, err)
	}
}

func TestPutIntegrationErrors(t *testing.T) {
	all := []error{
		saasclient.ErrDisabled, saasclient.ErrNotFound, saasclient.ErrPlanQuota, saasclient.ErrIntegrationsOff,
		saasclient.ErrManifest, saasclient.ErrSetupFailed,
	}
	for _, tc := range []struct {
		status int
		kind   string
		want   error
	}{
		{http.StatusForbidden, "SaaSDisabled", saasclient.ErrDisabled},
		{http.StatusNotFound, "NotFound", saasclient.ErrNotFound},
		{http.StatusForbidden, "PlanQuota", saasclient.ErrPlanQuota},
		{http.StatusForbidden, "IntegrationsOff", saasclient.ErrIntegrationsOff},
		{http.StatusUnprocessableEntity, "ManifestUnreachable", saasclient.ErrManifest},
		{http.StatusUnprocessableEntity, "InvalidManifest", saasclient.ErrManifest},
		{http.StatusBadGateway, "IntegrationSetupFailed", saasclient.ErrSetupFailed},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			_, c := newInstance(t, tc.status, `{"type":"`+tc.kind+`","message":"no","details":["workspace"]}`)
			_, added, err := c.PutIntegration(context.Background(), "ws-1", "https://bot.example.com/manifest.json")
			if added {
				t.Error("added")
			}
			for _, e := range all {
				if errors.Is(err, e) != (e == tc.want) { //nolint:errorlint // the sentinel itself
					t.Errorf("%v matches %v: %v", err, e, errors.Is(err, e))
				}
			}
		})
	}
}

func TestDeletes(t *testing.T) {
	in, c := newInstance(t, http.StatusNoContent, "")
	if err := c.DeleteWorkspace(context.Background(), "ws-1"); err != nil {
		t.Fatal(err)
	}
	if in.method != http.MethodDelete || in.path != "/saas/workspaces/ws-1" {
		t.Errorf("%s %s", in.method, in.path)
	}
	if err := c.DeletePlan(context.Background(), "pro-2026"); err != nil {
		t.Fatal(err)
	}
	if in.path != "/saas/plans/pro-2026" {
		t.Errorf("%s", in.path)
	}
}

func TestCheckPlan(t *testing.T) {
	in, c := newInstance(t, http.StatusOK, `{"excesses":[{"kind":"quota","key":"users","used":12,"allowed":10}],
		"settings":[{"key":"calendars.sync","feature":"calendars_sync","limit":null,"before":"true","after":"false",
			"customized":true}]}`)
	check, err := c.CheckPlan(context.Background(), "ws/1", "pro-2026")
	if err != nil {
		t.Fatal(err)
	}
	if in.method != http.MethodPost || in.path != "/saas/workspaces/ws%2F1/plan-check" ||
		in.request["plan"] != "pro-2026" {
		t.Errorf("%s %s %v", in.method, in.path, in.request)
	}
	want := saasclient.Excess{Kind: saasclient.ExcessQuota, Key: "users", Used: 12, Allowed: 10}
	if len(check.Excesses) != 1 || check.Excesses[0] != want {
		t.Errorf("excesses %+v", check.Excesses)
	}
	if len(check.Settings) != 1 || *check.Settings[0].Feature != "calendars_sync" || check.Settings[0].Limit != nil ||
		!check.Settings[0].Customized {
		t.Errorf("settings %+v", check.Settings)
	}
}

func TestCheckSlug(t *testing.T) {
	in, c := newInstance(t, http.StatusOK, `{"slug":"acme","status":"taken"}`)
	status, err := c.CheckSlug(context.Background(), "acme")
	if err != nil || status != saasclient.SlugTaken || in.method != http.MethodGet || in.path != "/saas/slugs/acme" {
		t.Errorf("%q, %v after %s %s", status, err, in.method, in.path)
	}
	if _, err = c.CheckSlug(context.Background(), "a/b?c"); err != nil || in.path != "/saas/slugs/a%2Fb%3Fc" {
		t.Errorf("%v after %s", err, in.path)
	}

	in.path = ""
	for _, slug := range []string{"", ".", ".."} {
		if status, err = c.CheckSlug(context.Background(), slug); err != nil || status != saasclient.SlugInvalid {
			t.Errorf("%q: %q, %v", slug, status, err)
		}
	}
	if in.path != "" {
		t.Errorf("called %s", in.path)
	}
}

func TestUsage(t *testing.T) {
	_, c := newInstance(t, http.StatusOK, `{"month":"2026-12-01T00:00:00Z",
		"workspaces":[{"external_id":"ws-1","id":"0194","state":"active","plan":"pro-2026","seats":7,"storage_bytes":1024,
			"messages":3,"projects":1,"documents":2,"call_seconds":60}],
		"instance":{"storage_bytes":2048,"users":9,"active_users":8,"call_seconds":60,
			"workspaces":{"active":1,"read_only":0,"locked":0,"deleted":2}}}`)
	u, err := c.Usage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(u.Workspaces) != 1 || u.Workspaces[0].Seats != 7 || u.Instance.Workspaces.Deleted != 2 ||
		u.Month.Month() != time.December {
		t.Errorf("usage %+v", u)
	}
}

func TestErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		is     error
	}{
		{http.StatusForbidden, `{"type":"SaaSDisabled","message":"Disabled"}`, saasclient.ErrDisabled},
		{http.StatusNotFound, `{"type":"NotFound","message":"Not found"}`, saasclient.ErrNotFound},
		{http.StatusConflict, `{"type":"Conflict","message":"The slug is taken"}`, saasclient.ErrConflict},
		{http.StatusForbidden, `{"type":"PlanQuota","message":"No room"}`, saasclient.ErrPlanQuota},
		{http.StatusUnprocessableEntity, `{"type":"InvalidRequest","fields":{"slug":["invalid"]}}`, saasclient.ErrInvalid},
		{http.StatusUnauthorized, `not json`, saasclient.ErrUnauthorized},
	} {
		_, c := newInstance(t, tc.status, tc.body)
		_, err := c.GetWorkspace(context.Background(), "ws-1")
		if !errors.Is(err, tc.is) {
			t.Errorf("%d: %v is not %v", tc.status, err, tc.is)
		}
		var apiErr *saasclient.APIError
		if !errors.As(err, &apiErr) || apiErr.Status != tc.status || apiErr.Type == "" {
			t.Errorf("%d: %#v", tc.status, err)
		}
	}
	_, c := newInstance(t, http.StatusForbidden, `{"type":"SaaSManaged"}`)
	if _, err := c.GetWorkspace(context.Background(), "ws-1"); errors.Is(err, saasclient.ErrPlanQuota) {
		t.Error("only a PlanQuota 403 is ErrPlanQuota")
	} else if errors.Is(err, saasclient.ErrDisabled) {
		t.Error("only a SaaSDisabled 403 is ErrDisabled")
	}
}

func TestTokensAreSingleUse(t *testing.T) {
	_, c := newInstance(t, http.StatusOK, `{"month":"2026-12-01T00:00:00Z","workspaces":[]}`)
	for range 3 { // the fake instance refuses an id it saw
		if _, err := c.Usage(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}
