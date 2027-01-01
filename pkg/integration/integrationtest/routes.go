package integrationtest

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// ctxKey is the context key of the installation calling.
type ctxKey struct{}

// serveExchange trades a setup code for the credentials, once.
func (s *Server) serveExchange(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body)
	s.mtx.Lock()
	id, ok := s.codes[body.Code]
	delete(s.codes, body.Code)
	in := s.installations[id]
	off := s.off
	if ok && in != nil && !off {
		in.ClientSecret = randomToken()
		in.SigningSecret = randomToken()
	}
	s.mtx.Unlock()
	switch {
	case off:
		writeError(w, http.StatusForbidden, "IntegrationsOff", "workspace")
		return
	case !ok || in == nil:
		writeError(w, http.StatusBadRequest, "BadRequest")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"installation_id": in.ID,
		"client_secret":   in.ClientSecret,
		"signing_secret":  in.SigningSecret,
		"token_url":       s.URL + "/oauth/" + WorkspaceSlug + "/token",
		"api_url":         s.URL,
		"workspace_id":    s.WorkspaceID,
		"workspace_slug":  WorkspaceSlug,
		"bot_id":          in.BotID,
		"scopes":          in.Scopes,
		"events":          in.Events,
	})
}

// serveToken issues access tokens for client credentials (Basic, or the
// form), as the server's OAuth token endpoint.
func (s *Server) serveToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil || r.PostForm.Get("grant_type") != "client_credentials" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
		return
	}
	id, secret, basic := r.BasicAuth()
	if basic {
		id, _ = url.QueryUnescape(id)
		secret, _ = url.QueryUnescape(secret)
	} else {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	s.mtx.Lock()
	s.tokenRequests++
	in := s.installations[id]
	if in == nil || in.ClientSecret == "" || secret != in.ClientSecret {
		s.mtx.Unlock()
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"error": "invalid_client", "error_description": "unknown integration or wrong secret",
		})
		return
	}
	if s.off {
		s.mtx.Unlock()
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unauthorized_client"})
		return
	}
	t := randomToken()
	s.tokens[t] = token{installation: id, expiresAt: time.Now().Add(TokenLifetime)}
	s.mtx.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": t, "token_type": "Bearer", "expires_in": int64(TokenLifetime.Seconds()),
		"scope": strings.Join(in.Scopes, " "),
	})
}

// api authenticates an integration's call: its token, the switches, its
// rate limit, then the route's scope (* for any integration).
func (s *Server) api(scope string, next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		s.mtx.Lock()
		tok, known := s.tokens[bearer]
		in := s.installations[tok.installation]
		off, limited := s.off, s.rateLimited > 0
		if limited {
			s.rateLimited--
		}
		s.mtx.Unlock()
		switch {
		case !ok || !known || in == nil || time.Now().After(tok.expiresAt):
			writeError(w, http.StatusUnauthorized, "BadAuthentication")
		case off:
			writeError(w, http.StatusForbidden, "IntegrationsOff", "workspace")
		case limited:
			w.Header().Set("Retry-After", "1")
			writeError(w, http.StatusTooManyRequests, "RateLimit")
		case scope != "*" && !grants(in.Scopes, scope):
			writeError(w, http.StatusForbidden, "IntegrationScope", scope)
		default:
			next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, in.Installation)))
		}
	})
}

// serveTicket gives a realtime ticket.
func (s *Server) serveTicket(w http.ResponseWriter, r *http.Request) {
	in := caller(r)
	t := randomToken()
	s.mtx.Lock()
	s.tickets[t] = in.ID
	s.mtx.Unlock()
	writeJSON(w, http.StatusCreated, map[string]any{"ticket": t, "expires_at": time.Now().Add(30 * time.Second)})
}

// servePost records a message posted, and answers it: the one stored when it
// was posted already.
func (s *Server) servePost(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body := s.record(r, kind)
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		id, _ := m["id"].(string)
		if id == "" {
			writeError(w, http.StatusBadRequest, "InvalidRequest", "id is required")
			return
		}
		if problems := s.buttonProblems(m["actions"]); len(problems) > 0 {
			writeError(w, http.StatusUnprocessableEntity, "InvalidRequest", problems...)
			return
		}
		var in struct {
			Files []string `json:"files"`
		}
		_ = json.Unmarshal(body, &in)
		chat, bot := r.PathValue("id"), caller(r).BotID
		s.mtx.Lock()
		defer s.mtx.Unlock()
		if sent := s.messages[id]; sent != nil {
			if sent["chat"] != chat || sent["author"] != bot {
				writeError(w, http.StatusConflict, "Conflict", "another message has this identifier")
				return
			}
			writeJSON(w, http.StatusCreated, s.messageOutput(sent, false))
			return
		}
		if text, _ := m["body"].(string); text == "" && len(in.Files) == 0 {
			writeError(w, http.StatusUnprocessableEntity, "InvalidRequest", "body: message is empty")
			return
		}
		files, refused := s.checkFiles(in.Files, nil, id, chat, bot)
		if refused != nil {
			refused.write(w)
			return
		}
		m["chat"] = chat
		m["author"] = bot
		m["kind"] = "text"
		m["created_at"] = time.Now().UTC()
		s.setActions(m, m["actions"])
		setDimmed(m, m["dimmed"] == true)
		s.attach(m, files)
		s.messages[id] = m
		writeJSON(w, http.StatusCreated, s.messageOutput(m, false))
	}
}

// serveEditMessage records the edit of a message the bot posted, and
// answers the message.
func (s *Server) serveEditMessage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Body    string   `json:"body"`
		Actions []any    `json:"actions"`
		Files   []string `json:"files"`
		Dimmed  *bool    `json:"dimmed"`
	}
	_ = json.Unmarshal(s.record(r, "message_edit"), &in)
	if problems := s.buttonProblems(in.Actions); len(problems) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "InvalidRequest", problems...)
		return
	}
	id, bot := r.PathValue("message"), caller(r).BotID
	s.mtx.Lock()
	defer s.mtx.Unlock()
	m := s.messages[id]
	switch {
	case m == nil || m["chat"] != r.PathValue("id"):
		writeError(w, http.StatusNotFound, "NotFound")
		return
	case m["author"] != bot:
		writeError(w, http.StatusForbidden, "Forbidden")
		return
	case in.Body == "" && in.Actions == nil && in.Files == nil && in.Dimmed == nil:
		writeError(w, http.StatusBadRequest, "InvalidRequest", "body: message is empty")
		return
	}
	files, _ := m[keyFileIDs].([]string)
	if in.Files != nil {
		var refused *fileRefusal
		if files, refused = s.checkFiles(in.Files, files, id, r.PathValue("id"), bot); refused != nil {
			refused.write(w)
			return
		}
	}
	if text, _ := m["body"].(string); cmp.Or(in.Body, text) == "" && len(files) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "InvalidRequest", "body: message is empty")
		return
	}
	if in.Body != "" {
		m["body"] = in.Body
	}
	if in.Actions != nil {
		keepUsed(m, in.Actions)
		s.setActions(m, in.Actions)
	}
	if in.Dimmed != nil {
		setDimmed(m, *in.Dimmed)
	}
	s.attach(m, files)
	m["edited_at"] = time.Now().UTC()
	writeJSON(w, http.StatusOK, s.messageOutput(m, true))
}

// serveDirect opens the bot's direct chat with a member.
func (s *Server) serveDirect(w http.ResponseWriter, r *http.Request) {
	var in struct {
		User string `json:"user"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in)
	s.mtx.Lock()
	member := s.members[in.User]
	key := caller(r).ID + " " + in.User
	if member != nil && s.directs[key] == "" {
		s.directs[key] = NewID()
	}
	id := s.directs[key]
	s.mtx.Unlock()
	switch {
	case member == nil:
		writeError(w, http.StatusNotFound, "NotFound")
	case member["kind"] == "bot":
		writeError(w, http.StatusConflict, "Conflict")
	default:
		writeJSON(w, http.StatusOK, map[string]any{
			"id": id, "kind": "direct", "visibility": "closed", "state": "open", "created_at": time.Now().UTC(),
		})
	}
}

// serveTopic opens the topic of a task.
func (s *Server) serveTopic(w http.ResponseWriter, r *http.Request) {
	const scope = "tasks:read"
	if !grants(caller(r).Scopes, scope) {
		writeError(w, http.StatusForbidden, "IntegrationScope", scope)
		return
	}
	var in struct {
		Task string `json:"task"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in)
	s.mtx.Lock()
	defer s.mtx.Unlock()
	t := s.tasks[in.Task]
	if t == nil {
		writeError(w, http.StatusNotFound, "NotFound")
		return
	}
	if s.topics[in.Task] == "" {
		s.topics[in.Task] = NewID()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": s.topics[in.Task], "kind": "topic", "visibility": "closed", "state": "open",
		"name": fmt.Sprintf("#%v %v", t["number"], t["name"]), "created_at": time.Now().UTC(),
	})
}

// serveMember answers a member.
func (s *Server) serveMember(w http.ResponseWriter, r *http.Request) {
	s.mtx.Lock()
	m := s.members[r.PathValue("user")]
	s.mtx.Unlock()
	if m == nil {
		writeError(w, http.StatusNotFound, "NotFound")
		return
	}
	writeJSON(w, http.StatusOK, m)
}

// serveMembers lists the members, filtered by kind.
func (s *Server) serveMembers(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	s.mtx.Lock()
	list := make([]map[string]any, 0, len(s.members))
	for _, m := range s.members {
		if kind == "" || m["kind"] == kind {
			list = append(list, m)
		}
	}
	s.mtx.Unlock()
	slices.SortFunc(list, func(a, b map[string]any) int {
		return strings.Compare(fmt.Sprint(a["user_id"]), fmt.Sprint(b["user_id"]))
	})
	writeJSON(w, http.StatusOK, map[string]any{"list": list})
}

// serveMembersBatch answers members by id.
func (s *Server) serveMembersBatch(w http.ResponseWriter, r *http.Request) {
	s.mtx.Lock()
	list := []map[string]any{}
	for _, id := range r.URL.Query()["user_id"] {
		if m := s.members[id]; m != nil {
			list = append(list, m)
		}
	}
	s.mtx.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"list": list})
}

// record records a write; it answers its body.
func (s *Server) record(r *http.Request, kind string) json.RawMessage {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.posted = append(s.posted, Posted{Installation: caller(r).ID, Kind: kind, Path: r.URL.Path, Body: body})
	return body
}

// caller is the installation calling.
func caller(r *http.Request) Installation {
	in, _ := r.Context().Value(ctxKey{}).(Installation)
	return in
}

// grants tells whether scopes hold scope: a write scope includes its read
// scope.
func grants(scopes []string, scope string) bool {
	if slices.Contains(scopes, scope) {
		return true
	}
	area, ok := strings.CutSuffix(scope, ":read")
	return ok && slices.Contains(scopes, area+":write")
}

// setActions puts the actions of a message where the server answers them:
// in its payload.
func (s *Server) setActions(m map[string]any, actions any) {
	delete(m, "actions")
	list, _ := actions.([]any)
	for _, one := range list {
		s.cleanIcon(one)
	}
	setPayload(m, "actions", list, len(list) > 0)
}

// setDimmed puts whether a message is dimmed where the server answers it: in
// its payload, when it is.
func setDimmed(m map[string]any, dimmed bool) {
	delete(m, "dimmed")
	setPayload(m, "dimmed", true, dimmed)
}

// setPayload puts a value in the payload of a message, or takes it out: there
// is none with nothing in it.
func setPayload(m map[string]any, key string, value any, set bool) {
	before, _ := m["payload"].(map[string]any)
	payload := maps.Clone(before)
	if payload == nil {
		payload = map[string]any{}
	}
	delete(payload, key)
	if set {
		payload[key] = value
	}
	delete(m, "payload")
	if len(payload) > 0 {
		m["payload"] = payload
	}
}

// writeError answers a REST error.
func writeError(w http.ResponseWriter, status int, typ string, details ...string) {
	body := map[string]any{"type": typ, "message": typ}
	if len(details) > 0 {
		body["details"] = details
	}
	writeJSON(w, status, body)
}

// writeDataError answers a REST error with values.
func writeDataError(w http.ResponseWriter, status int, typ string, data map[string]any, details ...string) {
	body := map[string]any{"type": typ, "message": typ, "data": data}
	if len(details) > 0 {
		body["details"] = details
	}
	writeJSON(w, status, body)
}

// writeJSON answers JSON.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
