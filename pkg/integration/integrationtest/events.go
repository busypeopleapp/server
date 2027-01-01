package integrationtest

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// errNoWebhook is an installation without a webhook to deliver to.
var errNoWebhook = errors.New("no such installation, or no webhook set")

// Actor is who made a change.
type Actor struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

// Emit stores an event of an installation, as the server does on a
// change, and sends it to its open sockets; it returns the event's
// payload (the webhook's body), to [Server.Deliver] it. object is what
// changed, encoded as JSON.
func (s *Server) Emit(installation, eventType string, actor *Actor, object any, changes ...string) []byte {
	obj, _ := json.Marshal(object)
	payload, _ := json.Marshal(map[string]any{
		"id":          NewID(),
		"type":        eventType,
		"time":        time.Now().UTC(),
		"integration": installation,
		"workspace":   s.WorkspaceID,
		"actor":       actor,
		"object":      json.RawMessage(obj),
		"changes":     changes,
	})
	var e struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(payload, &e)
	s.mtx.Lock()
	in := s.installations[installation]
	var socks []*fakeSocket
	if in != nil {
		in.events = append(in.events, storedEvent{id: e.ID, payload: payload})
		socks = in.sockets
	}
	s.mtx.Unlock()
	for _, sock := range socks {
		sock.send(frameOf("integration.event", s.WorkspaceID, payload))
	}
	return payload
}

// EmitMessageMention emits bot.mentioned for a message mentioning the
// installation's bot in a chat, as the server builds it; it returns the
// payload.
func (s *Server) EmitMessageMention(installation, author, chat, text string) []byte {
	bot := s.Credentials(installation).BotID
	msg := map[string]any{
		"id": NewID(), "chat": chat, "author": author, "kind": "text", "body": text,
		"mentions": []string{bot}, "created_at": time.Now().UTC(),
	}
	return s.Emit(installation, "bot.mentioned", &Actor{ID: author, Kind: "person"}, map[string]any{
		"where": "message", "text": text, "mentions": []string{bot}, "author": author,
		"chat": chat, "thread_root": msg["id"], "message": msg,
	})
}

// EmitMessageAction emits message.action, for a person using the callback
// key of a message the installation's bot posted; it returns the payload,
// nil without such a message.
func (s *Server) EmitMessageAction(installation, person, message, key string) []byte {
	s.mtx.Lock()
	m := s.messages[message]
	if m != nil {
		m = s.messageOutput(m, false)
	}
	s.mtx.Unlock()
	if m == nil {
		return nil
	}
	return s.Emit(installation, "message.action", &Actor{ID: person, Kind: "person"}, map[string]any{
		"key": key, "chat": m["chat"], "message": m,
	})
}

// EmitTaskCommentMention emits bot.mentioned for a comment on a task
// mentioning the installation's bot; it returns the payload.
func (s *Server) EmitTaskCommentMention(installation, author string, task map[string]any, text string) []byte {
	bot := s.Credentials(installation).BotID
	return s.Emit(installation, "bot.mentioned", &Actor{ID: author, Kind: "person"}, map[string]any{
		"where": "task_comment", "text": text, "mentions": []string{bot}, "author": author,
		"project": task["project"], "task": task, "thread": NewID(), "comment": NewID(),
	})
}

// Deliver posts an event's payload to the installation's webhook
// ([Server.SetWebhook]), signed now with its signing secret, as the
// server does; it returns the status answered.
func (s *Server) Deliver(ctx context.Context, installation string, payload []byte) (int, error) {
	return s.DeliverAt(ctx, installation, payload, time.Now())
}

// DeliverAt posts an event's payload signed at a time: an old one tests
// the integration refuses replays.
func (s *Server) DeliverAt(ctx context.Context, installation string, payload []byte, at time.Time) (int, error) {
	s.mtx.Lock()
	in := s.installations[installation]
	var hook, secret string
	if in != nil {
		hook, secret = in.webhookURL, in.SigningSecret
	}
	s.mtx.Unlock()
	if hook == "" {
		return 0, errNoWebhook
	}
	var e struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	}
	_ = json.Unmarshal(payload, &e)
	ts := at.Unix()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hook, bytes.NewReader(payload))
	if err != nil {
		return 0, fmt.Errorf("failed to build the webhook: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "BusyPeople-Webhooks/1")
	req.Header.Set("X-Busypeople-Event", e.Type)
	req.Header.Set("X-Busypeople-Event-Id", e.ID)
	req.Header.Set("X-Busypeople-Installation", installation)
	req.Header.Set("X-Busypeople-Timestamp", strconv.FormatInt(ts, 10))
	req.Header.Set("X-Busypeople-Signature", SignWebhook(secret, ts, payload))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("failed to post the webhook: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	return resp.StatusCode, nil
}

// SignWebhook signs a webhook as the server does
// (integrations.SignWebhook): v1= and the hex HMAC-SHA256 of
// "<timestamp>.<body>", keyed with the signing secret.
func SignWebhook(secret string, timestamp int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(timestamp, 10)))
	mac.Write([]byte("."))
	mac.Write(body)
	return "v1=" + hex.EncodeToString(mac.Sum(nil))
}
