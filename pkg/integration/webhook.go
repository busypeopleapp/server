package integration

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The headers of a webhook, in their canonical form (the server's
// documentation writes them X-BusyPeople-...: header names are
// case-insensitive).
const (
	// HeaderEvent is the event type, such as task.updated.
	HeaderEvent = "X-Busypeople-Event"
	// HeaderEventID is the event id: the same on each attempt.
	HeaderEventID = "X-Busypeople-Event-Id"
	// HeaderInstallation is the installation's id.
	HeaderInstallation = "X-Busypeople-Installation"
	// HeaderTimestamp is when the webhook was signed, in Unix seconds.
	HeaderTimestamp = "X-Busypeople-Timestamp"
	// HeaderSignature is v1= and the hex HMAC-SHA256 of
	// "<timestamp>.<body>", keyed with the installation's signing secret.
	HeaderSignature = "X-Busypeople-Signature"
)

const (
	// SignatureTolerance is how far a webhook's timestamp may be from
	// now: an older one is refused, so a captured webhook cannot be
	// replayed.
	SignatureTolerance = 5 * time.Minute
	// MaxWebhookBody is the largest webhook body read.
	MaxWebhookBody = 4 << 20
	// signatureVersion prefixes the signatures.
	signatureVersion = "v1="
)

// Errors of [VerifySignature].
var (
	// ErrBadSignature is a webhook whose signature does not match.
	ErrBadSignature = errors.New("the webhook's signature does not match")
	// ErrStaleTimestamp is a webhook signed more than
	// [SignatureTolerance] away from now, or without a valid timestamp.
	ErrStaleTimestamp = errors.New("the webhook's timestamp is missing or too far from now")
)

// Sign signs a webhook's body at a time, as the server does: v1= and the
// hex HMAC-SHA256 of "<timestamp>.<body>", keyed with the signing secret.
func Sign(signingSecret string, timestamp int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(signingSecret))
	mac.Write([]byte(strconv.FormatInt(timestamp, 10)))
	mac.Write([]byte("."))
	mac.Write(body)
	return signatureVersion + hex.EncodeToString(mac.Sum(nil))
}

// VerifySignature checks a webhook: its timestamp header (Unix seconds)
// within [SignatureTolerance] of now, and its signature header (one or
// more signatures separated by commas, one matching is enough), compared
// in constant time.
func VerifySignature(signingSecret, timestamp, signature string, body []byte, now time.Time) error {
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return ErrStaleTimestamp
	}
	if d := now.Sub(time.Unix(ts, 0)); d > SignatureTolerance || d < -SignatureTolerance {
		return ErrStaleTimestamp
	}
	want := []byte(Sign(signingSecret, ts, body))
	for s := range strings.SplitSeq(signature, ",") {
		if hmac.Equal([]byte(strings.TrimSpace(s)), want) {
			return nil
		}
	}
	return ErrBadSignature
}

// serveEvents serves the webhook: checks the signature with the
// installation's signing secret, handles the event (unless already
// handled), then answers. The handlers do not stop when the server stops
// waiting: one finishing late is not handled again on the next attempt.
func (b *Bot) serveEvents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxWebhookBody))
	if err != nil {
		http.Error(w, "unreadable body", http.StatusRequestEntityTooLarge)
		return
	}
	id := r.Header.Get(HeaderInstallation)
	in, err := b.store.Get(ctx, id)
	if err != nil || id == "" {
		b.opts.logger.WarnContext(ctx, "webhook for an unknown installation", slog.String("installation", id))
		http.Error(w, "unknown installation", http.StatusUnauthorized)
		return
	}
	if err = VerifySignature(in.SigningSecret, r.Header.Get(HeaderTimestamp), r.Header.Get(HeaderSignature),
		body, time.Now()); err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	e, err := decodeEvent(body)
	if err != nil || e.Integration != id {
		http.Error(w, "not an event of this installation", http.StatusBadRequest)
		return
	}
	if b.opts.deduper.Seen(ctx, e.Integration, e.ID) {
		w.WriteHeader(http.StatusOK)
		return
	}
	select {
	case b.webhookSlots <- struct{}{}:
	case <-ctx.Done():
		return
	}
	defer func() { <-b.webhookSlots }()
	hctx := context.WithoutCancel(ctx)
	if b.handle(hctx, e) {
		http.Error(w, "handle again later", http.StatusServiceUnavailable)
		return
	}
	b.opts.deduper.Handled(hctx, e.Integration, e.ID)
	w.WriteHeader(http.StatusOK)
}
