package chats

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // the TURN REST scheme mandates HMAC-SHA1
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/pkg/types"
)

// ErrInvalidRoomToken is returned for a room token that is malformed,
// wrongly signed or expired.
var ErrInvalidRoomToken = errors.New("invalid room token")

// CallAccessTTL is how long room tokens and TURN credentials last: enough
// to join, not to keep using them for days.
const CallAccessTTL = time.Hour

// GuestCallAccessTTL is the same for the guests from outside the workspace,
// whose access is checked again for the next token.
const GuestCallAccessTTL = 10 * time.Minute

// RoomClaims are what a room token grants: a device of a user joins a
// call. The SFU checks them with [VerifyRoomToken].
type RoomClaims struct {
	Workspace types.IDV7 `json:"ws"`
	// Chat is the call's; none for a call of a calendar event.
	Chat   types.IDV7 `json:"chat,omitzero"`
	Call   types.IDV7 `json:"call"`
	User   types.IDV7 `json:"user"`
	Device string     `json:"device"`
	Kind   string     `json:"kind"`
	// Guest tells User is a guest, from outside the workspace.
	Guest bool `json:"guest,omitempty"`
	// IssuedAt is when a guest's token was signed, a Unix time in
	// milliseconds: one signed before they left or lost access is refused.
	IssuedAt int64 `json:"iat,omitempty"`
	// MaxPeople is the most people in the call's room, the workspace's
	// limit when the token was signed; 0: no limit.
	MaxPeople int64 `json:"max,omitempty"`
	// EndsAt is when the room ends, a Unix time in seconds, as the
	// workspace runs out of its monthly call hours; 0: no limit.
	EndsAt int64 `json:"ends,omitempty"`
	// ExpiresAt is a Unix time, in seconds.
	ExpiresAt int64 `json:"exp"`
}

// ICEServer is a STUN or TURN server for a call's WebRTC connections, in
// the shape of the WebRTC RTCIceServer dictionary.
type ICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// SFUAccess lets a device into a call on the SFU media server.
type SFUAccess struct {
	URL       string    `json:"url"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// CallAccess is what a device needs to take part in a call: the SFU and
// its token, and the STUN/TURN servers. Both are absent until configured.
type CallAccess struct {
	Call       Call        `json:"call"`
	SFU        *SFUAccess  `json:"sfu,omitempty"`
	ICEServers []ICEServer `json:"ice_servers,omitempty"`
}

// SignRoomToken signs room claims with the SFU secret: the base64url JSON
// claims, a dot, and the base64url HMAC-SHA256 of the first part.
func SignRoomToken(secret string, c RoomClaims) (string, error) {
	payload, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("failed to encode room claims: %w", err)
	}
	head := base64.RawURLEncoding.EncodeToString(payload)
	return head + "." + roomSignature(secret, head), nil
}

// VerifyRoomToken checks a room token's signature and expiry, and returns
// its claims. For the SFU media server.
func VerifyRoomToken(secret, token string, now time.Time) (RoomClaims, error) {
	head, signature, ok := strings.Cut(token, ".")
	if !ok || !hmac.Equal([]byte(signature), []byte(roomSignature(secret, head))) {
		return RoomClaims{}, ErrInvalidRoomToken
	}
	payload, err := base64.RawURLEncoding.DecodeString(head)
	if err != nil {
		return RoomClaims{}, ErrInvalidRoomToken
	}
	var c RoomClaims
	if err = json.Unmarshal(payload, &c); err != nil || now.Unix() >= c.ExpiresAt {
		return RoomClaims{}, ErrInvalidRoomToken
	}
	return c, nil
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

// UseEmbeddedSFU makes calls use the SFU running in this server when
// calls.sfu_url is empty. Called once, while the app starts.
func (i *Instance) UseEmbeddedSFU(url string) {
	i.embeddedSFUURL = url
}

// EnsureSFUSecret gives calls.sfu_secret a random value when it is empty,
// so the API and the SFU share one without configuration. Runs once across
// instances (an advisory lock); a running one leaves it to the other.
func (i *Instance) EnsureSFUSecret(ctx context.Context) error {
	_, err := db.RunExclusive(ctx, i.db, sfuSecretJob, func(ctx context.Context, _ pgx.Tx) error {
		secret, err := i.settings.GetString(ctx, SettingsCategory, SettingsCallSFUSecret, true)
		if err != nil || secret != "" {
			return err
		}
		random := make([]byte, 32)
		_, _ = rand.Read(random)
		return i.settings.Set(
			ctx,
			SettingsCategory,
			SettingsCallSFUSecret,
			base64.RawURLEncoding.EncodeToString(random),
		)
	})
	return err
}

// sfuSecretJob names the advisory lock of [Instance.EnsureSFUSecret].
const sfuSecretJob = "chats.sfu_secret" //nolint:gosec // a lock name, not a secret

// callAccess builds what a device needs to join a call, from the instance
// settings (or the embedded SFU): nothing of what is not configured.
// `guestSince` is when a guest was let in, zero for a member.
func (i *Instance) callAccess(
	ctx context.Context,
	call Call,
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
	sfuURL, err := i.settings.GetString(ctx, SettingsCategory, SettingsCallSFUURL)
	if err != nil {
		return CallAccess{}, fmt.Errorf("failed to read the SFU address: %w", err)
	}
	sfuSecret, err := i.settings.GetString(ctx, SettingsCategory, SettingsCallSFUSecret)
	if err != nil {
		return CallAccess{}, fmt.Errorf("failed to read the SFU secret: %w", err)
	}
	sfuURL = cmp.Or(sfuURL, i.embeddedSFUURL)
	if sfuURL != "" && sfuSecret != "" {
		token, signErr := i.roomToken(ctx, sfuSecret, call, RoomClaims{
			User: user, Device: device, Guest: guest, IssuedAt: guestSince.UnixMilli(), ExpiresAt: expires.Unix(),
		})
		if signErr != nil {
			return CallAccess{}, signErr
		}
		out.SFU = &SFUAccess{URL: sfuURL, Token: token, ExpiresAt: expires}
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

// roomToken signs the token of a device in the room of a call, with the
// limits of its workspace. Only guests' tokens tell when they were given.
func (i *Instance) roomToken(ctx context.Context, secret string, call Call, claims RoomClaims) (string, error) {
	maxPeople, err := i.callSizeLimit(ctx, call.Workspace)
	if err != nil {
		return "", err
	}
	left, err := i.callTimeLeft(ctx, call.Workspace, time.Now())
	if err != nil {
		return "", err
	}
	claims.Workspace, claims.Chat, claims.Call, claims.Kind = call.Workspace, call.Chat, call.ID, string(call.Kind)
	claims.MaxPeople = maxPeople
	if end := left.callEnd(time.Now()); end != nil {
		claims.EndsAt = end.Unix()
	}
	if !claims.Guest {
		claims.IssuedAt = 0
	}
	return SignRoomToken(secret, claims)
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

func roomSignature(secret, head string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(head))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
