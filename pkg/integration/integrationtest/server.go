// Package integrationtest fakes the BusyPeople server an integration
// talks to, so that integrations (and the SDK) are tested without one: the
// setup exchange, the token endpoint, the realtime tickets and WebSocket,
// webhooks signed the server's way, and a few REST routes (messages,
// comments, forms, tasks, members, direct chats, pages, calls). Package calltest
// adds the media server of the calls. It follows the server's answers, status codes
// and error types, but keeps everything in memory and checks only what an
// integration relies on.
package integrationtest

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// TokenLifetime is how long the fake's access tokens last, as the
	// server's.
	TokenLifetime = time.Hour
	// WorkspaceSlug is the slug of the fake's workspace.
	WorkspaceSlug = "acme"
)

// The language and time zone of the fake's members, and their fields.
const (
	defaultLocale        = "en_US"
	defaultTimeZone      = "UTC"
	keyEffectiveLocale   = "effective_locale"
	keyEffectiveTimeZone = "effective_time_zone"
)

// Installation is an installation of the fake server.
type Installation struct {
	ID            string
	ClientSecret  string
	SigningSecret string
	BotID         string
	Scopes        []string
	Events        []string
}

// Posted is something an integration wrote through the fake's REST API.
type Posted struct {
	// Installation wrote it, as its bot.
	Installation string
	// Kind is message, message_edit, form_answer, task_comment, page_comment, page_live (a live save)
	// or page_version (a normal one).
	Kind string
	// Path is the route called.
	Path string
	// Body is the JSON body sent.
	Body json.RawMessage
}

// Server is a fake BusyPeople server, over TLS: give integrations its
// [httptest.Server.Client] (integration.WithHTTPClient).
type Server struct {
	*httptest.Server

	// WorkspaceID is the id of the fake's workspace.
	WorkspaceID string

	mtx           sync.Mutex
	installations map[string]*installation
	codes         map[string]string
	settingsCodes map[string]settingsCode
	tokens        map[string]token
	tickets       map[string]string
	members       map[string]map[string]any
	tasks         map[string]map[string]any
	posted        []Posted
	tokenRequests int
	off           bool
	rateLimited   int
	folders       map[string]*fakeFolder
	pages         map[string]*fakePage
	directs       map[string]string
	topics        map[string]string
	messages      map[string]map[string]any
	calls         map[string]*fakeCall
	forms         map[string]*fakeForm
	media         CallMedia
	iceServers    []CallICEServer
}

// installation is an installation, with its events and sockets.
type installation struct {
	Installation

	events  []storedEvent
	sockets []*fakeSocket
	// webhookURL is where [Server.Deliver] posts.
	webhookURL string
}

// token is an access token issued.
type token struct {
	installation string
	expiresAt    time.Time
}

// storedEvent is an event kept for the sockets' catch-up.
type storedEvent struct {
	id      string
	payload json.RawMessage
}

// NewServer starts a fake server; [Server.Close] stops it.
func NewServer() *Server {
	s := &Server{
		WorkspaceID:   NewID(),
		installations: map[string]*installation{},
		codes:         map[string]string{},
		settingsCodes: map[string]settingsCode{},
		tokens:        map[string]token{},
		tickets:       map[string]string{},
		members:       map[string]map[string]any{},
		tasks:         map[string]map[string]any{},
		folders:       map[string]*fakeFolder{},
		pages:         map[string]*fakePage{},
		directs:       map[string]string{},
		topics:        map[string]string{},
		messages:      map[string]map[string]any{},
		calls:         map[string]*fakeCall{},
		forms:         map[string]*fakeForm{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /integrations/exchange", s.serveExchange)
	mux.Handle("POST /integrations/settings/exchange", s.api("*", s.serveSettingsExchange))
	mux.HandleFunc("POST /oauth/{slug}/token", s.serveToken)
	mux.HandleFunc("GET /realtime", s.serveSocket)
	mux.Handle("POST /realtime/tickets", s.api("*", s.serveTicket))
	mux.Handle("POST /chats/{id}/messages", s.api("chats:write", s.servePost("message")))
	mux.Handle("PATCH /chats/{id}/messages/{message}", s.api("chats:write", s.serveEditMessage))
	mux.Handle("PUT /forms/{id}", s.api("chats:write", s.serveAnswer))
	mux.Handle("POST /projects/{id}/tasks/{task}/threads", s.api("tasks:write", s.serveThread("task_comment")))
	mux.Handle("POST /projects/{id}/tasks/{task}/threads/{thread}/comments",
		s.api("tasks:write", s.serveComment("task_comment")))
	mux.Handle("POST /documents/{id}/threads", s.api("pages:write", s.serveThread("page_comment")))
	mux.Handle("POST /documents/{id}/threads/{thread}/comments", s.api("pages:write", s.serveComment("page_comment")))
	mux.Handle("GET /projects/{id}/tasks/{task}", s.api("tasks:read", s.serveTask))
	mux.Handle("GET /workspaces/members/{user}", s.api("*", s.serveMember))
	mux.Handle("GET /workspaces/members", s.api("*", s.serveMembers))
	mux.Handle("GET /workspaces/members_batch", s.api("*", s.serveMembersBatch))
	mux.Handle("POST /chats/direct", s.api("chats:write", s.serveDirect))
	mux.Handle("POST /chats/topics", s.api("chats:write", s.serveTopic))
	s.routePages(mux)
	s.routeCalls(mux)
	s.Server = httptest.NewTLSServer(mux)
	return s
}

// NewID makes a random UUIDv7-shaped id.
func NewID() string {
	var u [16]byte
	ms := uint64(time.Now().UnixMilli())
	for i := range 6 {
		u[i] = byte(ms >> (40 - 8*i))
	}
	_, _ = rand.Read(u[6:])
	u[6] = u[6]&0x0f | 0x70
	u[8] = u[8]&0x3f | 0x80
	h := hex.EncodeToString(u[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// AddInstallation adds an integration to the workspace, waiting for its
// setup, with its bot as a member: [Server.SetupRedirect] then sends the
// admin to its setup page.
func (s *Server) AddInstallation(name string, scopes, events []string) Installation {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	in := &installation{ID: NewID(), BotID: NewID(), Scopes: slices.Clone(scopes), Events: slices.Clone(events)}
	s.installations[in.ID] = in
	if slices.Contains(scopes, "pages:write") {
		s.addFolder(&fakeFolder{name: name, integration: in.ID, owner: in.ID})
	}
	s.members[in.BotID] = map[string]any{
		"user_id": in.BotID, "kind": "bot", "first_name": name, "removed": false,
		keyEffectiveLocale: defaultLocale, keyEffectiveTimeZone: defaultTimeZone,
		"bot": map[string]any{"integration": in.ID, "handle": strings.ToLower(name), "removed": false},
	}
	return in.Installation
}

// SetupRedirect is where the server sends the admin's browser: the
// manifest's setup_url with a single-use code, the installation, the
// API's URL and the return URL.
func (s *Server) SetupRedirect(setupURL, installation string) string {
	code := randomToken()
	s.mtx.Lock()
	s.codes[code] = installation
	s.mtx.Unlock()
	return s.redirect(setupURL, installation, code)
}

// SetupRequest is the request that sets an installation up without an admin's
// browser, as the server sends it for a workspace a SaaS manages: a POST to
// the manifest's setup_url of what [Server.SetupRedirect] has in its query,
// as a JSON object. Send it with a client, or give it to the bot's ServeHTTP
// with setupURL a path. The bot answers 204 once it saved its credentials. It
// panics when setupURL is not a URL.
func (s *Server) SetupRequest(setupURL, installation string) *http.Request {
	redirect, err := url.Parse(s.SetupRedirect("/", installation))
	if err != nil {
		panic(err)
	}
	fields := map[string]string{}
	for name := range redirect.Query() {
		fields[name] = redirect.Query().Get(name)
	}
	body, _ := json.Marshal(fields) //nolint:errchkjson // plain strings
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, setupURL, bytes.NewReader(body))
	if err != nil {
		panic(err)
	}
	req.Header.Set("Content-Type", "application/json")
	return req
}

// Credentials is the installation as the server knows it, after its
// setup: its secrets included.
func (s *Server) Credentials(installation string) Installation {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if in := s.installations[installation]; in != nil {
		return in.Installation
	}
	return Installation{}
}

// AddMember adds a person to the workspace, who reads English and whose time
// zone is UTC, neither set by them; it returns their id. See
// [Server.SetMemberLocale] and [Server.SetMemberTimeZone].
func (s *Server) AddMember(firstName, lastName string) string {
	id := NewID()
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.members[id] = map[string]any{
		"user_id": id, "kind": "person", "first_name": firstName, "last_name": lastName, "removed": false,
		keyEffectiveLocale: defaultLocale, keyEffectiveTimeZone: defaultTimeZone,
	}
	return id
}

// SetMemberLocale sets the language to write to a member in, such as
// fr_FR (their EffectiveLocale). Empty, it is left out of the answers, as
// by an older server.
func (s *Server) SetMemberLocale(user, locale string) {
	s.setMember(user, map[string]any{keyEffectiveLocale: locale})
}

// SetMemberTimeZone sets the time zone of a member's profile, an IANA name
// (their TimeZone and EffectiveTimeZone). Empty, both are left out of the
// answers, as by an older server for a member who never set one.
func (s *Server) SetMemberTimeZone(user, zone string) {
	s.setMember(user, map[string]any{"time_zone": zone, keyEffectiveTimeZone: zone})
}

// AddTask adds a task to a project; it returns the task.
func (s *Server) AddTask(project, name string) map[string]any {
	id := NewID()
	s.mtx.Lock()
	defer s.mtx.Unlock()
	t := map[string]any{
		"id": id, "number": len(s.tasks) + 1, "project": project, "name": name,
		"created_at": time.Now().UTC(), "updated_at": time.Now().UTC(), "labels": []any{},
	}
	s.tasks[id] = t
	return t
}

// DirectChat is the direct chat an installation's bot opened with a
// member; empty when it did not.
func (s *Server) DirectChat(installation, user string) string {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return s.directs[installation+" "+user]
}

// Topic is the topic of a task; empty when no bot opened it.
func (s *Server) Topic(task string) string {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return s.topics[task]
}

// Posted is what the integrations wrote, in order.
func (s *Server) Posted() []Posted {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return slices.Clone(s.posted)
}

// TokenRequests is how many tokens the integrations asked for.
func (s *Server) TokenRequests() int {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return s.tokenRequests
}

// SetOff turns integrations off (tokens, API and sockets refused, as
// with a switch off) or on again; off closes the sockets with 4403.
func (s *Server) SetOff(off bool) {
	s.mtx.Lock()
	s.off = off
	var socks []*fakeSocket
	if off {
		for _, in := range s.installations {
			socks = append(socks, in.sockets...)
			in.sockets = nil
		}
	}
	s.mtx.Unlock()
	for _, sock := range socks {
		sock.close(4403, "integrations are off")
	}
}

// RateLimit makes the next n API calls answer 429, Retry-After 1 s.
func (s *Server) RateLimit(n int) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.rateLimited = n
}

// ExpireTokens drops every access token: the next calls answer 401.
func (s *Server) ExpireTokens() {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	clear(s.tokens)
}

// RotateSecret drops an installation's secret and tokens and closes its
// sockets with 4401: it must run its setup again, through the redirect
// returned.
func (s *Server) RotateSecret(installation, setupURL string) string {
	s.mtx.Lock()
	in := s.installations[installation]
	var socks []*fakeSocket
	if in != nil {
		in.ClientSecret = ""
		for t, tok := range s.tokens {
			if tok.installation == installation {
				delete(s.tokens, t)
			}
		}
		socks, in.sockets = in.sockets, nil
	}
	s.mtx.Unlock()
	for _, sock := range socks {
		sock.close(4401, "integration removed or its secret changed")
	}
	return s.SetupRedirect(setupURL, installation)
}

// SetWebhook sets where [Server.Deliver] posts an installation's events.
func (s *Server) SetWebhook(installation, webhookURL string) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if in := s.installations[installation]; in != nil {
		in.webhookURL = webhookURL
	}
}

// randomToken is a random secret.
func randomToken() string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// setMember changes fields of a member, on a copy: an answer may be reading
// the member. An empty field is removed.
func (s *Server) setMember(user string, fields map[string]any) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if s.members[user] == nil {
		return
	}
	m := maps.Clone(s.members[user])
	for k, v := range fields {
		if v == "" {
			delete(m, k)
			continue
		}
		m[k] = v
	}
	s.members[user] = m
}
