package chats

import (
	"context"
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // the TURN REST scheme mandates HMAC-SHA1
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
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
}

// CallAccess is what a device needs to take part in a call: the SFU and
// its token, absent while no SFU is registered, and the STUN/TURN servers,
// absent until configured.
type CallAccess struct {
	Call       Call        `json:"call"`
	SFU        *SFUAccess  `json:"sfu,omitempty"`
	ICEServers []ICEServer `json:"ice_servers,omitempty"`
}

// TURNCredentials derives short-lived TURN credentials (the TURN REST
// scheme coturn and pion/turn support): the username is the expiry Unix
// time and the user, the credential the base64 HMAC-SHA1 of the username.
func TURNCredentials(secret string, user types.IDV7, expires time.Time) (string, string) {
	username := strconv.FormatInt(expires.Unix(), 10) + ":" + user.String()
	mac := hmac.New(sha1.New, []byte(secret))
	mac.Write([]byte(username))
	return username, base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// callAccess builds what a device needs to join a call: the SFU the call is
// placed on, if any, and the STUN and TURN servers of the settings.
// `guestSince` is when a guest was let in, zero for a member.
func (i *Instance) callAccess(
	ctx context.Context,
	call Call,
	node types.NullIDV7,
	user types.IDV7,
	device string,
	guestSince time.Time,
) (CallAccess, error) {
	out := CallAccess{Call: call}
	guest := !guestSince.IsZero()
	expires := time.Now().Add(CallAccessTTL)
	if guest {
		expires = guestSince.Add(GuestCallAccessTTL)
	}
	if node.Valid {
		claims := roomtoken.Claims{User: user, Device: device, Guest: guest, ExpiresAt: expires.Unix()}
		if guest {
			claims.IssuedAt = guestSince.UnixMilli()
		}
		if err := i.limitRoom(ctx, call, &claims); err != nil {
			return CallAccess{}, err
		}
		access, err := i.callNodes.Access(ctx, node.IDV7, claims)
		if errors.Is(err, callnodes.ErrNoMediaServer) {
			return CallAccess{}, ErrNoMediaServer
		}
		if err != nil {
			return CallAccess{}, fmt.Errorf("failed to let a device into a room: %w", err)
		}
		out.SFU = &SFUAccess{URL: access.URL, Token: access.Token, ExpiresAt: expires}
	}
	iceURLs, err := i.settings.GetString(ctx, SettingsCategory, SettingsCallICEURLs)
	if err != nil {
		return CallAccess{}, fmt.Errorf("failed to read the STUN/TURN servers: %w", err)
	}
	turnSecret, err := i.settings.GetString(ctx, SettingsCategory, SettingsCallTURNSecret)
	if err != nil {
		return CallAccess{}, fmt.Errorf("failed to read the TURN secret: %w", err)
	}
	out.ICEServers = iceServers(iceURLs, turnSecret, user, expires)
	return out, nil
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

// iceServers splits the configured STUN/TURN addresses: STUN servers need
// no credentials, TURN ones get short-lived ones when a secret is set.
func iceServers(urls, turnSecret string, user types.IDV7, expires time.Time) []ICEServer {
	var stun, turn []string
	for u := range strings.SplitSeq(urls, ",") {
		switch u = strings.TrimSpace(u); {
		case strings.HasPrefix(u, "stun:"), strings.HasPrefix(u, "stuns:"):
			stun = append(stun, u)
		case strings.HasPrefix(u, "turn:"), strings.HasPrefix(u, "turns:"):
			turn = append(turn, u)
		}
	}
	var out []ICEServer
	if len(stun) > 0 {
		out = append(out, ICEServer{URLs: stun})
	}
	if len(turn) > 0 && turnSecret != "" {
		username, credential := TURNCredentials(turnSecret, user, expires)
		out = append(out, ICEServer{URLs: turn, Username: username, Credential: credential})
	}
	return out
}
