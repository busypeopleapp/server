package chats

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/pkg/types"
)

// CallAccessTTL is how long room tokens and TURN credentials last: enough
// to join, not to keep using them for days.
const CallAccessTTL = roomtoken.TTL

// GuestCallAccessTTL is the same for the guests from outside the workspace,
// whose access is checked again for the next token.
const GuestCallAccessTTL = roomtoken.GuestTTL

// ICEServer is a STUN or TURN server for a call's WebRTC connections, in
// the shape of the WebRTC RTCIceServer dictionary.
type ICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// ErrNoMediaServer is returned when SFUs are registered and none can carry
// the call.
var ErrNoMediaServer = errors.New("no media server can carry the call")

// SFUAccess lets a device into a call on the SFU media server.
type SFUAccess struct {
	URL       string    `json:"url"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	// RefuseAudio tells the SFU takes the refuse_audio frame.
	RefuseAudio bool `json:"refuse_audio,omitempty"`
}

// CallAccess is what a device needs to take part in a call: the SFU and
// its token, absent while no SFU is registered, and the STUN/TURN servers,
// absent until configured.
type CallAccess struct {
	Call       Call        `json:"call"`
	SFU        *SFUAccess  `json:"sfu,omitempty"`
	ICEServers []ICEServer `json:"ice_servers,omitempty"`
}

// roomDevice is a device let into a call.
type roomDevice struct {
	user   types.IDV7
	device string
	// guestSince is when a guest was let in, zero for a member.
	guestSince time.Time
	// bot is the presence of a bot in the call, zero for a person.
	bot types.IDV7
}

// callAccess builds what a device needs to join a call: the SFU the call is
// placed on, if any, the STUN servers of the settings and TURN servers. A
// bot only goes to an SFU that knows bots: another would send it everyone's
// audio.
func (i *Instance) callAccess(
	ctx context.Context,
	call Call,
	node types.NullIDV7,
	d roomDevice,
) (CallAccess, error) {
	out := CallAccess{Call: call}
	expires := time.Now().Add(CallAccessTTL)
	if !d.guestSince.IsZero() {
		expires = d.guestSince.Add(GuestCallAccessTTL)
	}
	var err error
	if node.Valid {
		if out.SFU, err = i.sfuAccess(ctx, call, node.IDV7, d, expires); err != nil {
			return CallAccess{}, err
		}
	}
	if !d.bot.Zero() && (out.SFU == nil || !out.SFU.RefuseAudio) {
		return CallAccess{}, ErrNoMediaServer
	}
	iceURLs, err := i.settings.GetString(ctx, SettingsCategory, SettingsCallICEURLs)
	if err != nil {
		return CallAccess{}, fmt.Errorf("failed to read the STUN/TURN servers: %w", err)
	}
	stun, turn := iceServers(iceURLs)
	if len(stun) > 0 {
		out.ICEServers = append(out.ICEServers, ICEServer{URLs: stun})
	}
	relays, err := i.callNodes.TURNServers(ctx, d.user, expires, turn)
	if err != nil {
		return CallAccess{}, fmt.Errorf("failed to let a device use the TURN servers: %w", err)
	}
	if len(relays.URLs) > 0 {
		out.ICEServers = append(out.ICEServers, ICEServer{
			URLs: relays.URLs, Username: relays.Username, Credential: relays.Credential,
		})
	}
	return out, nil
}

// sfuAccess lets a device into the room of a call on its SFU, until `expires`.
func (i *Instance) sfuAccess(
	ctx context.Context,
	call Call,
	node types.IDV7,
	d roomDevice,
	expires time.Time,
) (*SFUAccess, error) {
	claims := roomtoken.Claims{
		User: d.user, Device: d.device, Guest: !d.guestSince.IsZero(), Bot: d.bot, ExpiresAt: expires.Unix(),
	}
	if claims.Guest {
		claims.IssuedAt = d.guestSince.UnixMilli()
	}
	if err := i.limitRoom(ctx, call, &claims); err != nil {
		return nil, err
	}
	access, err := i.callNodes.Access(ctx, node, claims)
	if errors.Is(err, callnodes.ErrNoMediaServer) {
		return nil, ErrNoMediaServer
	}
	if err != nil {
		return nil, fmt.Errorf("failed to let a device into a room: %w", err)
	}
	return &SFUAccess{URL: access.URL, Token: access.Token, ExpiresAt: expires, RefuseAudio: access.Bots}, nil
}

// limitRoom gives the claims of a room token their call, and the limits of
// its workspace.
func (i *Instance) limitRoom(ctx context.Context, call Call, claims *roomtoken.Claims) error {
	maxPeople, err := i.callSizeLimit(ctx, call.Workspace)
	if err != nil {
		return err
	}
	left, err := i.callTimeLeft(ctx, call.Workspace, time.Now())
	if err != nil {
		return err
	}
	claims.Workspace, claims.Chat, claims.Call, claims.Kind = call.Workspace, call.Chat, call.ID, string(call.Kind)
	claims.MaxPeople = maxPeople
	if end := left.callEnd(time.Now()); end != nil {
		claims.EndsAt = end.Unix()
	}
	return nil
}

// placeCall chooses the SFU of a call that has none: a new one, or one
// started before any SFU was registered.
func (i *Instance) placeCall(ctx context.Context, o *op, row *repository.ChatsCall) error {
	if row.Node.Valid {
		return nil
	}
	node, err := i.callNodes.Place(ctx, o.tx)
	if errors.Is(err, callnodes.ErrNoMediaServer) {
		return ErrNoMediaServer
	}
	if err != nil {
		return fmt.Errorf("failed to place a call: %w", err)
	}
	if node == nil {
		return nil
	}
	if err = o.q.SetChatCallNode(ctx, &repository.SetChatCallNodeParams{
		Node: *node, Workspace: row.Workspace, ID: row.ID,
	}); err != nil {
		i.logger.Warn("failed to save the SFU of a call", zap.Error(err))
		return db.Error(err)
	}
	row.Node = types.NewNullIDV7FromIDV7(node)
	return nil
}

// iceServers splits the configured addresses: those of the STUN servers,
// which need no credentials, and those of the TURN ones.
func iceServers(urls string) ([]string, []string) {
	var stun, turn []string
	for u := range strings.SplitSeq(urls, ",") {
		switch u = strings.TrimSpace(u); {
		case strings.HasPrefix(u, "stun:"), strings.HasPrefix(u, "stuns:"):
			stun = append(stun, u)
		case strings.HasPrefix(u, "turn:"), strings.HasPrefix(u, "turns:"):
			turn = append(turn, u)
		}
	}
	return stun, turn
}
