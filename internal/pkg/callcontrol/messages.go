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

// FeatureBots is what an SFU that takes bots tells in its hello: it knows
// their room tokens, forwards them only the audio of those who accepted, and
// takes refusals from the apps. The API gives no token of a bot for an SFU
// without it, which would send the bot everything.
const FeatureBots = "bots"

// Who is told of a change of a bot, in [BotChanged].
const (
	// NotifyRoom is everyone in the call.
	NotifyRoom = "room"
	// NotifyPerson is the person of the answers it carries, on all their
	// devices.
	NotifyPerson = "person"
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
	TypeBotState     Type = "bot_state"
	TypeAudioRefused Type = "audio_refused"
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
	TypeBotChanged    Type = "bot_changed"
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
	// Features are what the node can do that older ones cannot
	// ([FeatureBots]).
	Features []string `json:"features,omitempty"`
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
	// Bot is the presence of a bot in the call; none for a person.
	Bot types.IDV7 `json:"bot,omitzero"`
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

// BotState tells that a bot reached its room, or lost it: it may come back.
type BotState struct {
	Workspace types.IDV7 `json:"workspace"`
	Call      types.IDV7 `json:"call"`
	Bot       types.IDV7 `json:"bot"`
	Connected bool       `json:"connected"`
	// At is when, a Unix time in microseconds on the SFU's clock: of two
	// states, the later one counts.
	At int64 `json:"at"`
}

// AudioRefused tells that a person refused a bot their audio with the SFU,
// which cut it.
type AudioRefused struct {
	Workspace types.IDV7 `json:"workspace"`
	Call      types.IDV7 `json:"call"`
	Bot       types.IDV7 `json:"bot"`
	User      types.IDV7 `json:"user"`
	Guest     bool       `json:"guest,omitempty"`
	// Number is the last answer of theirs the SFU knew: a later one undoes
	// the refusal.
	Number int64 `json:"number"`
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
	// Bots are those of the calls of the rooms told, that left included.
	Bots  []BotChanged `json:"bots,omitempty"`
	Clock time.Time    `json:"clock"`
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

// BotChanged tells what an SFU must know of a bot in a call. Messages may
// come twice, or out of order: answers are told apart by their number, and a
// bot that left never comes back under the same id.
type BotChanged struct {
	Call types.IDV7 `json:"call"`
	Bot  types.IDV7 `json:"bot"`
	// Left is why the bot left; empty while it is in the call, or invited.
	Left string `json:"left,omitempty"`
	// Answers are the answers of people, all of them or those that changed.
	Answers []BotAnswer `json:"answers,omitempty"`
	// Notify is who to tell ([NotifyRoom], [NotifyPerson]); empty for nobody.
	Notify string `json:"notify,omitempty"`
}

// BotAnswer is what a person answered to a bot that asks for their audio.
// Who has none is not heard.
type BotAnswer struct {
	User  types.IDV7 `json:"user"`
	Guest bool       `json:"guest,omitempty"`
	// Number grows with each answer of the person to the bot.
	Number   int64 `json:"number"`
	Accepted bool  `json:"accepted,omitempty"`
}
