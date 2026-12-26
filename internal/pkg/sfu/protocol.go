package sfu

import (
	"encoding/json"

	"github.com/pion/webrtc/v4"

	"busypeople.tech/server/pkg/types"
)

// Subprotocol is the WebSocket subprotocol browsers must ask for.
const Subprotocol = "busypeople-sfu.v1"

// Close codes of the signaling socket.
const (
	CloseNormal       = 1000
	CloseFailure      = 1011
	CloseBadRequest   = 4400
	CloseUnauthorized = 4401
	CloseRemoved      = 4403
	CloseTimeout      = 4408
	CloseReplaced     = 4409
	CloseCallEnded    = 4410
	CloseCallFull     = 4413
)

// End reasons, the close reason of 4410: the call's `end_reason` (see the
// chats README), or `ended` when the SFU does not know it.
const (
	EndEnded   = "ended"
	EndExpired = "expired"
	EndQuota   = "quota"
)

// Error codes of error frames.
const (
	ErrorBadSDP             = "bad_sdp"
	ErrorKindNotAllowed     = "kind_not_allowed"
	ErrorUnknownParticipant = "unknown_participant"
	ErrorNotJoined          = "not_joined"
	ErrorUnknownBot         = "unknown_bot"
)

// Frame types, both ways.
const (
	FrameJoin              = "join"
	FrameJoined            = "joined"
	FramePublishOffer      = "publish_offer"
	FramePublishAnswer     = "publish_answer"
	FrameSubscribeOffer    = "subscribe_offer"
	FrameSubscribeAnswer   = "subscribe_answer"
	FrameCandidate         = "candidate"
	FrameMute              = "mute"
	FrameMuted             = "muted"
	FrameLayer             = "layer"
	FrameRefresh           = "refresh"
	FrameLeave             = "leave"
	FramePing              = "ping"
	FramePong              = "pong"
	FrameParticipantJoined = "participant_joined"
	FrameParticipantLeft   = "participant_left"
	FrameTracks            = "tracks"
	FrameSpeaking          = "speaking"
	FrameScreenTaken       = "screen_taken"
	FrameError             = "error"
	FrameBotsChanged       = "bots_changed"
	FrameRefuseAudio       = "refuse_audio"
	FrameAudioRefused      = "audio_refused"
)

// Peer connections, as candidate frames name them.
const (
	PCPublish   = "publish"
	PCSubscribe = "subscribe"
)

// Sources of tracks.
const (
	SourceAudio  = "audio"
	SourceVideo  = "video"
	SourceScreen = "screen"
)

// Simulcast qualities a subscriber picks with a layer frame.
const (
	QualityLow    = "low"
	QualityMedium = "medium"
	QualityHigh   = "high"
)

// InFrame is a frame a browser sends: its type and the fields of every
// type, unused ones left empty.
type InFrame struct {
	Type      string                   `json:"type"`
	ID        *int64                   `json:"id,omitempty"`
	Token     string                   `json:"token,omitempty"`
	SDP       string                   `json:"sdp,omitempty"`
	PC        string                   `json:"pc,omitempty"`
	Candidate *webrtc.ICECandidateInit `json:"candidate,omitempty"`
	Source    string                   `json:"source,omitempty"`
	Muted     bool                     `json:"muted,omitempty"`
	User      types.IDV7               `json:"user,omitzero"`
	Device    string                   `json:"device,omitempty"`
	Quality   string                   `json:"quality,omitempty"`
	// Bot is a presence of a bot in the call, and AnswerNumber the last
	// answer to it the app knows (refuse_audio).
	Bot          types.IDV7 `json:"bot,omitzero"`
	AnswerNumber int64      `json:"answer_number,omitempty"`
}

// OutFrame is a frame the SFU sends: its type and the fields of every
// type, unused ones left out.
type OutFrame struct {
	Type         string            `json:"type"`
	Re           *int64            `json:"re,omitempty"`
	Session      string            `json:"session,omitempty"`
	Participants []ParticipantInfo `json:"participants,omitzero"`
	SDP          string            `json:"sdp,omitempty"`
	PC           string            `json:"pc,omitempty"`
	// Candidate is null at the end of gathering, absent on other frames.
	Candidate json.RawMessage `json:"candidate,omitempty"`
	User      types.IDV7      `json:"user,omitzero"`
	Device    string          `json:"device,omitempty"`
	Tracks    []TrackInfo     `json:"tracks,omitzero"`
	Source    string          `json:"source,omitempty"`
	Muted     *bool           `json:"muted,omitempty"`
	Level     *int            `json:"level,omitempty"`
	Code      string          `json:"code,omitempty"`
	Message   string          `json:"message,omitempty"`
	// Call, Bot and Reason (why it left) are of bots_changed, Bot and
	// AnswerNumber of audio_refused.
	Call         types.IDV7 `json:"call,omitzero"`
	Bot          types.IDV7 `json:"bot,omitzero"`
	Reason       string     `json:"reason,omitempty"`
	AnswerNumber *int64     `json:"answer_number,omitempty"`
}

// ParticipantInfo is a device in a room, in joined frames.
type ParticipantInfo struct {
	User   types.IDV7  `json:"user"`
	Device string      `json:"device"`
	Tracks []TrackInfo `json:"tracks"`
}

// TrackInfo is a track a device publishes. Its id is the track id of its
// msid in the subscribe connection.
type TrackInfo struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Muted  bool   `json:"muted"`
}

// nullCandidate ends gathering in candidate frames.
var nullCandidate = json.RawMessage("null")
