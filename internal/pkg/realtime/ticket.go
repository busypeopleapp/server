package realtime

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"busypeople.tech/server/pkg/types"
)

// TicketTTL is how long a ticket can be used to open a socket.
const TicketTTL = 30 * time.Second

// integrationTicketPrefix starts what an integration's ticket stands for,
// in Redis; a member's ticket holds `<user>:<session>`.
const integrationTicketPrefix = "integration:"

// nativeTicketSuffix ends a member's ticket created for a non-browser
// client's session.
const nativeTicketSuffix = ":native"

// ErrInvalidTicket is returned for an unknown, expired or already used
// ticket.
var ErrInvalidTicket = errors.New("invalid realtime ticket")

// Ticket is what a consumed ticket opens a socket for: a member's session,
// or an integration (Integration set, Session zero).
type Ticket struct {
	// User is the member, or the integration's bot.
	User    types.IDV7
	Session types.IDV7
	// Native is true for a session of a client that does not run in a
	// browser (see auth.ClientKind.Native): its socket skips the Origin
	// check.
	Native bool
	// Integration is the integration the ticket was created for; nil for
	// a member's ticket.
	Integration *IntegrationTicket
}

// IntegrationTicket is the integration a ticket opens a socket for, as
// its access token gave it.
type IntegrationTicket struct {
	Integration types.IDV7
	Workspace   types.IDV7
	Bot         types.IDV7
	// Generation is the generation of the integration's secret: a new
	// secret closes the sockets opened with the previous one.
	Generation int32
}

// CreateTicket creates a single-use ticket that opens a socket for the
// user's session within [TicketTTL]. Browsers cannot set headers on
// WebSocket requests, so the socket URL carries this ticket instead of the
// bearer token. native tells the session is a non-browser client's.
//
// A ticket is stored as `<user>:<session>`, followed by `:native` for a
// native client's: a browser's keeps the format of the servers before the
// flag, so that, while a deploy rolls, every server reads it, and one
// without the flag is a browser's.
func (i *Instance) CreateTicket(ctx context.Context, user, session types.IDV7, native bool) (string, time.Time, error) {
	value := user.String() + ":" + session.String()
	if native {
		value += nativeTicketSuffix
	}
	return i.storeTicket(ctx, value)
}

// CreateIntegrationTicket creates a single-use ticket that opens an
// integration's socket within [TicketTTL]: the socket gets the
// integration's events only (see [Instance.ServeIntegration]).
func (i *Instance) CreateIntegrationTicket(ctx context.Context, t IntegrationTicket) (string, time.Time, error) {
	return i.storeTicket(ctx, integrationTicketPrefix+strings.Join([]string{
		t.Integration.String(), t.Workspace.String(), t.Bot.String(), strconv.Itoa(int(t.Generation)),
	}, ":"))
}

// ConsumeTicket validates a ticket and removes it, returning what it opens
// a socket for.
func (i *Instance) ConsumeTicket(ctx context.Context, token string) (Ticket, error) {
	if i.disabled {
		return Ticket{}, ErrDisabled
	}
	if token == "" {
		return Ticket{}, ErrInvalidTicket
	}
	val, err := i.redis.GetDel(ctx, i.key("ticket", token)).Result()
	if errors.Is(err, redis.Nil) {
		return Ticket{}, ErrInvalidTicket
	}
	if err != nil {
		return Ticket{}, fmt.Errorf("failed to read ticket: %w", err)
	}
	if rest, ok := strings.CutPrefix(val, integrationTicketPrefix); ok {
		return parseIntegrationTicket(rest)
	}
	val, native := strings.CutSuffix(val, nativeTicketSuffix)
	userStr, sessionStr, ok := strings.Cut(val, ":")
	if !ok {
		return Ticket{}, ErrInvalidTicket
	}
	user, errUser := types.NewIDV7(userStr)
	session, errSession := types.NewIDV7(sessionStr)
	if errUser != nil || errSession != nil {
		return Ticket{}, ErrInvalidTicket
	}
	return Ticket{User: user, Session: session, Native: native}, nil
}

// storeTicket stores what a new ticket stands for, for [TicketTTL].
func (i *Instance) storeTicket(ctx context.Context, value string) (string, time.Time, error) {
	if i.disabled {
		return "", time.Time{}, ErrDisabled
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", time.Time{}, fmt.Errorf("failed to generate ticket: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	if err := i.redis.Set(ctx, i.key("ticket", token), value, TicketTTL).Err(); err != nil {
		return "", time.Time{}, fmt.Errorf("failed to store ticket: %w", err)
	}
	return token, time.Now().Add(TicketTTL), nil
}

// parseIntegrationTicket reads `<integration>:<workspace>:<bot>:<generation>`.
func parseIntegrationTicket(val string) (Ticket, error) {
	parts := strings.Split(val, ":")
	if len(parts) != 4 {
		return Ticket{}, ErrInvalidTicket
	}
	ids := make([]types.IDV7, 3)
	for n := range ids {
		id, err := types.NewIDV7(parts[n])
		if err != nil {
			return Ticket{}, ErrInvalidTicket
		}
		ids[n] = id
	}
	generation, err := strconv.ParseInt(parts[3], 10, 32)
	if err != nil {
		return Ticket{}, ErrInvalidTicket
	}
	return Ticket{User: ids[2], Integration: &IntegrationTicket{
		Integration: ids[0], Workspace: ids[1], Bot: ids[2], Generation: int32(generation),
	}}, nil
}
