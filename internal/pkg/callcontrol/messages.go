// Package callcontrol is the control protocol between the API and the
// servers that carry the calls (nodes: SFUs and TURN servers): its messages,
// its transports, and the node's end. The API's end is in callnodes. It
// depends on no database, broker or setting, so that nodes run without
// them. See README.md.
package callcontrol

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"busypeople.tech/server/pkg/types"
)

const (
	// Path is where the API serves the protocol, under its public address.
	Path = "/sfu/control"
	// SubprotocolPrefix starts the WebSocket subprotocol of every version.
	SubprotocolPrefix = "busypeople-control."
	// Subprotocol is the version this package speaks.
	Subprotocol = SubprotocolPrefix + "v1"
	// MaxMessageSize caps a message, in bytes.
	MaxMessageSize = 1 << 20
)

// Close codes of a connection.
const (
	CloseNormal   = 1000 // The node stops.
	CloseStopping = 1001 // The API instance stops: connect to another one.
	CloseFailure  = 1011 // The API failed: try again.
	CloseInvalid  = 4400 // A message the protocol does not allow.
	CloseRevoked  = 4401 // The node's key was revoked.
	CloseReplaced = 4409 // Another process connected with this key.
	CloseVersion  = 4426 // The API does not speak this version.
	closeAbnormal = 1006 // No close frame came.
)

// ErrInvalidMessage is returned for what is not a message of the protocol.
var ErrInvalidMessage = errors.New("invalid control message")

// Type is the type of a message.
type Type string

// The messages of a node.
const (
	TypeHello        Type = "hello"
	TypeRoomOpened   Type = "room_opened"
	TypeRoomClosed   Type = "room_closed"
	TypeDeviceLeft   Type = "device_left"
	TypeQuotaReached Type = "quota_reached"
	TypeRooms        Type = "rooms"
	TypeLoad         Type = "load"
)

// The messages of the API.
const (
	TypeWelcome       Type = "welcome"
	TypeConfig        Type = "config"
	TypeCallEnded     Type = "call_ended"
	TypeGuestRemoved  Type = "guest_removed"
	TypeDeviceRemoved Type = "device_removed"
	TypeListRooms     Type = "list_rooms"
)

// TypeAck acknowledges the message whose id it carries, in both directions.
const TypeAck Type = "ack"

// Message is the envelope of every message.
type Message struct {
	ID   types.IDV7      `json:"id"`
	Type Type            `json:"type"`
	Data json.RawMessage `json:"data,omitempty"`
}

// NewMessage wraps the data of a message, nil for none.
func NewMessage(t Type, data any) (Message, error) {
	m := Message{ID: types.NewIDV7Random(), Type: t}
	if data == nil {
		return m, nil
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return Message{}, fmt.Errorf("failed to encode a %s message: %w", t, err)
	}
	m.Data = raw
	return m, nil
}

// Ack acknowledges a message.
func Ack(id types.IDV7) Message {
	return Message{ID: id, Type: TypeAck}
}

// Decode reads the data of a message.
func Decode[T any](m Message) (T, error) {
	var data T
	if err := json.Unmarshal(m.Data, &data); err != nil {
		return data, fmt.Errorf("%w: %s: %w", ErrInvalidMessage, m.Type, err)
	}
	return data, nil
}

// Hello is the first message of a connection: what the node is, and the
// rooms it has.
type Hello struct {
	// Version is the version of the node's software.
	Version string `json:"version"`
	// BootID identifies the process: two of them with one key replace each
	// other.
	BootID    types.IDV7 `json:"boot_id"`
	StartedAt time.Time  `json:"started_at"`
	Clock     time.Time  `json:"clock"`
	PublicIPs []string   `json:"public_ips,omitempty"`
	Rooms     []Room     `json:"rooms,omitempty"`
}

// Room is the room of a call, with its devices.
type Room struct {
	Workspace types.IDV7 `json:"workspace"`
	Call      types.IDV7 `json:"call"`
	Devices   []Device   `json:"devices,omitempty"`
}

// Device is a device in a room. A guest is from outside the workspace.
type Device struct {
	User   types.IDV7 `json:"user"`
	Device string     `json:"device"`
	Guest  bool       `json:"guest,omitempty"`
}

// RoomRef names a room that opened or closed.
type RoomRef struct {
	Workspace types.IDV7 `json:"workspace"`
	Call      types.IDV7 `json:"call"`
}

// DeviceLeft tells that a device left a room for good, without saying so.
type DeviceLeft struct {
	Workspace types.IDV7 `json:"workspace"`
	// Chat is none for the call of a calendar event.
	Chat   types.IDV7 `json:"chat,omitzero"`
	Call   types.IDV7 `json:"call"`
	User   types.IDV7 `json:"user"`
	Device string     `json:"device"`
	Guest  bool       `json:"guest,omitempty"`
}

// QuotaReached tells that a room ended as its workspace ran out of its
// monthly call hours.
type QuotaReached struct {
	Workspace types.IDV7 `json:"workspace"`
	Chat      types.IDV7 `json:"chat,omitzero"`
	Call      types.IDV7 `json:"call"`
}

// Rooms answers list_rooms.
type Rooms struct {
	Rooms []Room `json:"rooms,omitempty"`
}

// Load is how busy a node is: rooms and devices for an SFU, relays for a
// TURN server.
type Load struct {
	Rooms   *int64 `json:"rooms,omitempty"`
	Devices *int64 `json:"devices,omitempty"`
	Relays  *int64 `json:"relays,omitempty"`
	// BandwidthOut is in bits per second, CPU in percent of the machine.
	BandwidthOut int64   `json:"bandwidth_out"`
	CPU          float64 `json:"cpu"`
}

// Welcome answers hello: what changed while the node was away.
type Welcome struct {
	Config         Config          `json:"config"`
	EndedCalls     []CallEnded     `json:"ended_calls,omitempty"`
	RemovedDevices []DeviceRemoved `json:"removed_devices,omitempty"`
	Clock          time.Time       `json:"clock"`
}

// Config is the whole configuration of a node. An SFU gets URL, RoomKeys and
// STUNURLs, a TURN server TURNKeys.
type Config struct {
	Node     types.IDV7 `json:"node"`
	State    string     `json:"state"`
	URL      string     `json:"url,omitempty"`
	RoomKeys []RoomKey  `json:"room_keys,omitempty"`
	STUNURLs []string   `json:"stun_urls,omitempty"`
	TURNKeys []TURNKey  `json:"turn_keys,omitempty"`
	Metrics  Metrics    `json:"metrics"`
}

// RoomKey is the public part of a key that signs room tokens (Ed25519). The
// current one comes first.
type RoomKey struct {
	ID     string `json:"id"`
	Public []byte `json:"public"`
}

// TURNKey is a key of the TURN credentials. The current one comes first.
type TURNKey struct {
	// ID is empty for the secret an instance admin set.
	ID     string `json:"id,omitempty"`
	Secret string `json:"secret"`
	// OpensUntil is when the key stops opening relays; it goes on refreshing
	// the open ones. None for the current key.
	OpensUntil *time.Time `json:"opens_until,omitempty"`
}

// Metrics is how a node serves its metrics.
type Metrics struct {
	Enabled    bool   `json:"enabled"`
	Listen     string `json:"listen,omitempty"`
	AllowedIPs string `json:"allowed_ips,omitempty"`
	Token      string `json:"token,omitempty"`
	Prefix     string `json:"prefix,omitempty"`
}

// CallEnded tells that a call is over: its room closes, and its tokens are
// refused.
type CallEnded struct {
	Call   types.IDV7 `json:"call"`
	Reason string     `json:"reason"`
}

// GuestRemoved tells that a guest lost access to a call: their sessions
// close, and the tokens signed until IssuedBefore (a Unix time in
// milliseconds, on the API's clock) are refused.
type GuestRemoved struct {
	Call         types.IDV7 `json:"call"`
	Guest        types.IDV7 `json:"guest"`
	IssuedBefore int64      `json:"issued_before"`
}

// DeviceRemoved is [GuestRemoved] for one device of a guest, which left.
type DeviceRemoved struct {
	Call         types.IDV7 `json:"call"`
	Guest        types.IDV7 `json:"guest"`
	Device       string     `json:"device"`
	IssuedBefore int64      `json:"issued_before"`
}
