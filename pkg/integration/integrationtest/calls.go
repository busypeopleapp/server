package integrationtest

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"time"
)

const (
	// InvitationLifetime is how long a bot has to join a call, as the
	// server's.
	InvitationLifetime = time.Minute

	answerAccepted = "accepted"
)

// CallMedia is the media server of the fake's calls: package calltest has
// one. Without it, bots join calls whose media server does not exist.
type CallMedia interface {
	// Access gives a bot's access to a call: the media server's address, a
	// token and when it ends.
	Access(presence, device string) (url, token string, expiresAt time.Time)
	// Allow tells whether a bot gets the audio of someone.
	Allow(presence, user string, allowed bool)
	// Close closes a bot's connection with a code and a reason.
	Close(presence string, code int, reason string)
}

// CallJoin is how a bot joined a call.
type CallJoin struct {
	Device     string            `json:"device"`
	Reason     map[string]string `json:"reason"`
	PrivacyURL map[string]string `json:"privacy_url"`
}

// CallICEServer is a STUN or TURN server the bots are given.
type CallICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// fakeCall is a bot's presence in a call.
type fakeCall struct {
	installation string
	object       map[string]any
	participants []map[string]any
	expiresAt    time.Time
	// joins are those made, renewals included.
	joins []CallJoin
	over  bool
	// refused tells the bot refused the invitation, and reason why.
	refused bool
	reason  map[string]string
}

// SetCallMedia sets the media server of the calls.
func (s *Server) SetCallMedia(m CallMedia) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.media = m
}

// SetCallICEServers sets the STUN and TURN servers given to the bots that
// join the next calls: none by default.
func (s *Server) SetCallICEServers(servers ...CallICEServer) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.iceServers = servers
}

// InviteToCall makes a member invite an installation's bot to a call, and
// emits call.invited: it returns the bot's presence in the call, and the
// event's payload. fields replace those of the call, a channel's by
// default (kind, chat, task, event, project...).
func (s *Server) InviteToCall(installation, inviter string, fields map[string]any) (string, []byte) {
	now := time.Now().UTC()
	s.mtx.Lock()
	c := &fakeCall{installation: installation, expiresAt: now.Add(InvitationLifetime)}
	c.participants = []map[string]any{s.person(inviter)}
	c.object = map[string]any{
		"id": NewID(), "call": NewID(), "started_at": now, "state": "invited", "invited_at": now,
		"invited_by": map[string]any{"user": inviter, "name": c.participants[0]["name"]},
		"kind":       "channel", "chat": map[string]any{"id": NewID(), "name": "general"},
	}
	maps.Copy(c.object, fields)
	id, _ := c.object["id"].(string)
	s.calls[id] = c
	object := c.output()
	s.mtx.Unlock()
	return id, s.Emit(installation, "call.invited", &Actor{ID: inviter, Kind: "person"}, object)
}

// AnswerCall makes someone in a call answer whether the bot gets their
// audio, accepted or refused, and emits call.consent_changed: it returns
// the event's payload. Someone who is not a member is a guest.
func (s *Server) AnswerCall(presence, user, answer string) []byte {
	s.mtx.Lock()
	c := s.calls[presence]
	if c == nil {
		s.mtx.Unlock()
		return nil
	}
	i := slices.IndexFunc(c.participants, func(p map[string]any) bool { return p["user"] == user })
	if i < 0 {
		i = len(c.participants)
		c.participants = append(c.participants, s.person(user))
	}
	p := maps.Clone(c.participants[i])
	p["answer"] = answer
	c.participants[i] = p
	media, call, installation := s.media, c.object["call"], c.installation
	s.mtx.Unlock()
	if media != nil {
		media.Allow(presence, user, answer == answerAccepted)
	}
	return s.Emit(installation, "call.consent_changed", nil, map[string]any{
		"id": presence, "call": call, "user": user, "name": p["name"], "external": p["external"], "answer": answer,
	})
}

// EndCall ends a call, and emits call.ended: it returns the event's
// payload.
func (s *Server) EndCall(presence, reason string) []byte {
	return s.endPresence(presence, "call.ended", reason, 4410)
}

// RemoveFromCall removes a bot from a call, and emits call.bot_removed: it
// returns the event's payload.
func (s *Server) RemoveFromCall(presence, reason string) []byte {
	return s.endPresence(presence, "call.bot_removed", reason, 4403)
}

// ExpireInvitation makes the invitation of a bot to a call end now.
func (s *Server) ExpireInvitation(presence string) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if c := s.calls[presence]; c != nil {
		c.expiresAt = time.Now()
	}
}

// CallJoins are the joins of a bot to a call, its renewals included.
func (s *Server) CallJoins(presence string) []CallJoin {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if c := s.calls[presence]; c != nil {
		return slices.Clone(c.joins)
	}
	return nil
}

// CallRefused returns the reason that who invited a bot to a call is told, nil
// without one, and whether the bot refused the invitation.
func (s *Server) CallRefused(presence string) (map[string]string, bool) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if c := s.calls[presence]; c != nil {
		return maps.Clone(c.reason), c.refused
	}
	return nil, false
}

// InCall tells a bot joined a call, and is still in it.
func (s *Server) InCall(presence string) bool {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	c := s.calls[presence]
	return c != nil && !c.over && len(c.joins) > 0
}

// routeCalls serves the calls' routes.
func (s *Server) routeCalls(mux *http.ServeMux) {
	mux.Handle("GET /calls/bots", s.api("calls:read", s.serveCalls))
	mux.Handle("GET /calls/bots/{id}", s.api("calls:read", s.serveCall))
	mux.Handle("POST /calls/bots/{id}/join", s.api("calls:read", s.serveJoin))
	mux.Handle("POST /calls/bots/{id}/leave", s.api("calls:read", s.serveLeave))
	mux.Handle("POST /calls/bots/{id}/refuse", s.api("calls:read", s.serveRefuse))
}

// serveCalls lists the calls a bot is invited to or in.
func (s *Server) serveCalls(w http.ResponseWriter, r *http.Request) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	list := []any{}
	for _, c := range s.calls {
		if c.installation == caller(r).ID && !c.over && (len(c.joins) > 0 || time.Now().Before(c.expiresAt)) {
			list = append(list, c.output())
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"list": list})
}

// serveCall answers a call.
func (s *Server) serveCall(w http.ResponseWriter, r *http.Request) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if c := s.presence(w, r); c != nil {
		writeJSON(w, http.StatusOK, c.output())
	}
}

// serveJoin lets a bot in a call, or renews its access.
func (s *Server) serveJoin(w http.ResponseWriter, r *http.Request) {
	var in CallJoin
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in)
	s.mtx.Lock()
	defer s.mtx.Unlock()
	c := s.presence(w, r)
	if c == nil {
		return
	}
	first := len(c.joins) == 0
	switch {
	case first && !time.Now().Before(c.expiresAt):
		writeError(w, http.StatusGone, "BotInvitationExpired")
		return
	case in.Device == "" || len(in.Device) > 64,
		first && (in.Reason["en_US"] == "" || in.PrivacyURL["en_US"] == ""):
		writeError(w, http.StatusUnprocessableEntity, "InvalidRequest")
		return
	case !first && (in.Reason != nil && !maps.Equal(in.Reason, c.joins[0].Reason) ||
		in.PrivacyURL != nil && !maps.Equal(in.PrivacyURL, c.joins[0].PrivacyURL)):
		writeError(w, http.StatusConflict, "Conflict")
		return
	}
	if first {
		c.object["joined_at"] = time.Now().UTC()
	}
	c.object["state"] = "listening"
	c.joins = append(c.joins, in)
	token, expiresAt := randomToken(), time.Now().Add(time.Hour)
	url := "wss://sfu.example.com/"
	if s.media != nil {
		url, token, expiresAt = s.media.Access(r.PathValue("id"), in.Device)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"call": c.output(), "sfu": map[string]any{"url": url, "token": token, "expires_at": expiresAt.UTC()},
		"ice_servers": s.iceServers,
	})
}

// serveLeave takes a bot out of a call.
func (s *Server) serveLeave(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mtx.Lock()
	c := s.calls[id]
	if c == nil || c.installation != caller(r).ID {
		s.mtx.Unlock()
		writeError(w, http.StatusNotFound, "NotFound")
		return
	}
	c.over = true
	media := s.media
	s.mtx.Unlock()
	if media != nil {
		media.Close(id, 4403, "left")
	}
	w.WriteHeader(http.StatusNoContent)
}

// serveRefuse refuses an invitation, or takes a bot that joined out of the
// call.
func (s *Server) serveRefuse(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason map[string]string `json:"reason"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in) != nil ||
		len(in.Reason) > 0 && in.Reason["en_US"] == "" {
		writeError(w, http.StatusUnprocessableEntity, "InvalidRequest")
		return
	}
	s.mtx.Lock()
	c := s.calls[r.PathValue("id")]
	if c != nil && c.installation == caller(r).ID && !c.over && len(c.joins) == 0 {
		c.refused, c.reason = true, in.Reason
	}
	s.mtx.Unlock()
	s.serveLeave(w, r)
}

// presence is the bot's presence a request names, else its error; the lock
// is held.
func (s *Server) presence(w http.ResponseWriter, r *http.Request) *fakeCall {
	c := s.calls[r.PathValue("id")]
	switch {
	case c == nil || c.installation != caller(r).ID:
		writeError(w, http.StatusNotFound, "NotFound")
		return nil
	case c.over:
		writeError(w, http.StatusGone, "Gone")
		return nil
	}
	return c
}

// endPresence ends a bot's presence, and tells its integration.
func (s *Server) endPresence(presence, event, reason string, code int) []byte {
	s.mtx.Lock()
	c := s.calls[presence]
	if c == nil {
		s.mtx.Unlock()
		return nil
	}
	c.over = true
	object := map[string]any{"id": presence, "call": c.object["call"], "reason": reason}
	if started, ok := c.object["started_at"].(time.Time); ok && event == "call.ended" {
		object["duration_s"] = int(time.Since(started).Seconds())
	}
	media, installation := s.media, c.installation
	s.mtx.Unlock()
	if media != nil {
		media.Close(presence, code, reason)
	}
	return s.Emit(installation, event, nil, object)
}

// person is someone in a call: a guest when not a member; the lock is held.
func (s *Server) person(user string) map[string]any {
	name, external := "Guest", true
	if m := s.members[user]; m != nil {
		first, _ := m["first_name"].(string)
		last, _ := m["last_name"].(string)
		name, external = first+" "+last, false
	}
	return map[string]any{"user": user, "name": name, "external": external, "present": true, "answer": nil}
}

// output is the call, as the routes answer it.
func (c *fakeCall) output() map[string]any {
	out := maps.Clone(c.object)
	out["participants"] = slices.Clone(c.participants)
	if len(c.joins) == 0 {
		out["expires_at"] = c.expiresAt
	}
	return out
}
