// Package callsrest is what the REST resources serving calls have in
// common. See README.md.
package callsrest

import (
	"time"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// CallParticipantOutput is a device in a call, of a member or of a guest
// from outside the workspace.
type CallParticipantOutput struct {
	User     types.IDV7 `json:"user"              description:"The person: a member, or a guest when external" validate:"required"`
	Name     string     `json:"name,omitempty"    description:"Name of a guest; guests get the members' too"`
	External bool       `json:"external"          description:"A guest, from outside the workspace"`
	Device   string     `json:"device"            description:"Their device"                                   validate:"required"`
	JoinedAt time.Time  `json:"joined_at"         description:"When it joined"                                 validate:"required"`
	LeftAt   *time.Time `json:"left_at,omitempty" description:"When it left"`
}

// CallOutput is a call.
type CallOutput struct {
	ID           types.IDV7              `json:"id"                   validate:"required"`
	Chat         *types.IDV7             `json:"chat"                                                       description:"The chat of the call; null for a guest, and for the call of an event"`
	Event        *types.IDV7             `json:"event,omitempty"                                            description:"The calendar event or series of the call"`
	Occurrence   *time.Time              `json:"occurrence,omitempty"                                       description:"For a series: original start of the occurrence of the call"`
	Kind         string                  `json:"kind"                 validate:"required,oneof=audio video" description:"audio or video"`
	Ring         bool                    `json:"ring"                                                       description:"Whether members are rung (direct chats and groups); channels and topics have huddles"`
	StartedBy    *types.IDV7             `json:"started_by,omitempty"                                       description:"Who started it"`
	StartedAt    time.Time               `json:"started_at"           validate:"required"`
	EndedAt      *time.Time              `json:"ended_at,omitempty"                                         description:"When it ended"`
	EndReason    string                  `json:"end_reason,omitempty"                                       description:"Why it ended: empty (no one left in it), initiator (ended by who started it), admin (ended by a chat or workspace admin, or the creator of its event, or with the event, in ended_by), quota (the workspace used up its monthly call hours), missed (nobody answered), declined, or expired (went on too long)"`
	EndedBy      *types.IDV7             `json:"ended_by,omitempty"                                         description:"Who ended it: the last to leave, the initiator or the admin; none when the server ended it"`
	Message      *types.IDV7             `json:"message,omitempty"                                          description:"The call message in the chat"`
	Participants []CallParticipantOutput `json:"participants"         validate:"required"                   description:"Devices that took part, by arrival"`
	Bots         []CallBotOutput         `json:"bots"                 validate:"required"                   description:"The integrations' bots invited to it or in it now, never among the participants"`
	CanInviteBot bool                    `json:"can_invite_bot"                                             description:"The caller may invite a bot to it now"`
	CanRemoveBot bool                    `json:"can_remove_bot"                                             description:"The caller may remove its bot, or cancel its invitation"`
}

// ICEServerOutput is a STUN or TURN server, as WebRTC's RTCIceServer.
type ICEServerOutput struct {
	URLs       []string `json:"urls"                 description:"Server addresses"            validate:"required"`
	Username   string   `json:"username,omitempty"   description:"Short-lived TURN username"`
	Credential string   `json:"credential,omitempty" description:"Short-lived TURN credential"`
}

// SFUOutput lets a device into a call on the media server.
type SFUOutput struct {
	URL         string    `json:"url"                    description:"Address of the SFU media server"                                                                           validate:"required"`
	Token       string    `json:"token"                  description:"Room token the media server checks"                                                                        validate:"required"`
	ExpiresAt   time.Time `json:"expires_at"             description:"When the token expires"                                                                                    validate:"required"`
	RefuseAudio bool      `json:"refuse_audio,omitempty" description:"It takes the refuse_audio frame, which stops the caller's audio to a bot at once; absent when it does not"`
}

// CallAccessOutput is what a device needs to take part in a call.
type CallAccessOutput struct {
	Call       CallOutput        `json:"call"                  description:"The call"                                                                   validate:"required"`
	SFU        *SFUOutput        `json:"sfu,omitempty"         description:"The media server and its token; absent while no media server is registered"`
	ICEServers []ICEServerOutput `json:"ice_servers,omitempty" description:"STUN and TURN servers; absent until configured"`
}

// NewCallOutput is a call, for the API.
func NewCallOutput(c chats.Call) CallOutput {
	out := CallOutput{
		ID:           c.ID,
		Event:        c.Event,
		Occurrence:   c.Occurrence,
		Kind:         string(c.Kind),
		Ring:         c.Ring,
		StartedBy:    c.StartedBy,
		StartedAt:    c.StartedAt,
		EndedAt:      c.EndedAt,
		EndReason:    c.EndReason,
		EndedBy:      c.EndedBy,
		Message:      c.Message,
		Participants: make([]CallParticipantOutput, 0, len(c.Participants)),
		Bots:         slicesteroid.Map(c.Bots, newCallBotOutput),
		CanInviteBot: c.CanInviteBot,
		CanRemoveBot: c.CanRemoveBot,
	}
	if !c.Chat.Zero() {
		out.Chat = &c.Chat
	}
	for _, p := range c.Participants {
		out.Participants = append(out.Participants, CallParticipantOutput{
			User: p.User, Name: p.Name, External: p.External, Device: p.Device, JoinedAt: p.JoinedAt, LeftAt: p.LeftAt,
		})
	}
	return out
}

// NewCallAccessOutput is what a device needs to take part in a call, for
// the API.
func NewCallAccessOutput(a chats.CallAccess) CallAccessOutput {
	out := CallAccessOutput{Call: NewCallOutput(a.Call)}
	if a.SFU != nil {
		out.SFU = &SFUOutput{
			URL:         a.SFU.URL,
			Token:       a.SFU.Token,
			ExpiresAt:   a.SFU.ExpiresAt,
			RefuseAudio: a.SFU.RefuseAudio,
		}
	}
	for _, s := range a.ICEServers {
		out.ICEServers = append(
			out.ICEServers,
			ICEServerOutput{URLs: s.URLs, Username: s.Username, Credential: s.Credential},
		)
	}
	return out
}
