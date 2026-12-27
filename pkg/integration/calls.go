package integration

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// What a call is about ([CallInfo.Kind]).
const (
	// CallInChannel is a call of a channel ([CallInfo.Chat] is set).
	CallInChannel = "channel"
	// CallInTopic is a call of a task's topic (Chat and Task are set).
	CallInTopic = "topic"
	// CallOfEvent is a call of a calendar event (Event is set).
	CallOfEvent = "event"
)

// The bot's state in a call ([CallInfo.State]).
const (
	// CallInvited is a bot that has not joined yet.
	CallInvited = "invited"
	// CallListening is a bot connected to the call.
	CallListening = "listening"
	// CallDisconnected is a bot that lost its connection, and may join
	// again.
	CallDisconnected = "disconnected"
)

// What someone answered to a bot asking for their audio
// ([CallParticipant.Answer]).
const (
	// AnswerNone is no answer yet: the bot does not get their audio.
	AnswerNone = ""
	// AnswerAccepted lets the bot get their audio.
	AnswerAccepted = "accepted"
	// AnswerRefused does not.
	AnswerRefused = "refused"
)

// Why a bot is no longer in a call ([CallBotRemovedEvent.Reason]).
const (
	// BotRemoved is someone removing the bot.
	BotRemoved = "removed"
	// BotExpired is an invitation the bot did not answer in time.
	BotExpired = "expired"
	// BotIntegrationOff is the integration turned off or removed.
	BotIntegrationOff = "integration_off"
)

// CallInfo is a call the bot is invited to, or in: what it is about, and
// who takes part in it.
type CallInfo struct {
	// ID is the bot's presence in the call, which the calls routes take:
	// another one when the bot is removed, then invited again.
	ID string `json:"id"`
	// Call is the call itself.
	Call      string    `json:"call"`
	StartedAt time.Time `json:"started_at"`
	// State is [CallInvited], [CallListening] or [CallDisconnected].
	State string `json:"state"`
	// InvitedBy is who invited the bot; nil when they no longer exist.
	InvitedBy *CallPerson `json:"invited_by,omitempty"`
	InvitedAt time.Time   `json:"invited_at"`
	// ExpiresAt is until when the bot may join, while it is invited: 1
	// minute after the invitation.
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// JoinedAt is when the bot joined for the first time.
	JoinedAt *time.Time `json:"joined_at,omitempty"`
	// Kind is [CallInChannel], [CallInTopic] or [CallOfEvent].
	Kind string `json:"kind"`
	// Chat is the channel or topic of the call.
	Chat *CallChat `json:"chat,omitempty"`
	// Task is the task of a topic, whatever else the bot may read.
	Task *CallTask `json:"task,omitempty"`
	// Event is the calendar event of the call.
	Event *CallEvent `json:"event,omitempty"`
	// Project is the project of the task, else the one named in the
	// invitation.
	Project *CallProject `json:"project,omitempty"`
	// Participants are the people in the call, or who were in it.
	Participants []CallParticipant `json:"participants"`
}

// CallPerson is a member, by name.
type CallPerson struct {
	User string `json:"user"`
	Name string `json:"name"`
}

// CallParticipant is someone who takes part in a call, or did.
type CallParticipant struct {
	// User is the member, or the guest when External.
	User string `json:"user"`
	Name string `json:"name"`
	// External tells a guest, from outside the workspace.
	External bool `json:"external"`
	// Present tells they are in the call now.
	Present bool `json:"present"`
	// Answer is whether they let the bot get their audio: [AnswerNone],
	// [AnswerAccepted] or [AnswerRefused].
	Answer string `json:"answer"`
}

// CallChat is the chat of a call.
type CallChat struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// CallTask is the task of a topic.
type CallTask struct {
	ID     string `json:"id"`
	Number int64  `json:"number"`
	Name   string `json:"name"`
	// Description is in Markdown. call.invited leaves it out:
	// [Client.GetCall] gives it.
	Description string `json:"description,omitempty"`
	// Status is the name of its status.
	Status      string      `json:"status,omitempty"`
	Assignee    *CallPerson `json:"assignee,omitempty"`
	DueDate     *time.Time  `json:"due_date,omitempty"`
	CompletedAt *time.Time  `json:"completed_at,omitempty"`
	// URL is its address, for people.
	URL string `json:"url"`
}

// CallEvent is the calendar event of a call, or the occurrence of a
// series.
type CallEvent struct {
	ID string `json:"id"`
	// Occurrence is the original start of the occurrence of a series.
	Occurrence  *time.Time `json:"occurrence,omitempty"`
	Title       string     `json:"title"`
	Description string     `json:"description,omitempty"`
	Location    string     `json:"location,omitempty"`
	Start       time.Time  `json:"start"`
	End         time.Time  `json:"end"`
	// Attendees are the members invited, bots left out.
	Attendees []CallPerson `json:"attendees"`
}

// CallProject is a project.
type CallProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// CallJoin is how a bot joins a call.
type CallJoin struct {
	// Device names the bot's connection, 64 characters at most. A bot
	// joining again with the same one takes its place back.
	Device string `json:"device"`
	// Reason is why the bot joins, by locale (en_US required), in plain
	// text of 500 characters at most: people read it before they answer.
	// It may be left out once the bot joined, and never changes during
	// the call.
	Reason map[string]string `json:"reason,omitempty"`
	// PrivacyURL is the https address of the bot's privacy terms, by
	// locale (en_US required), as Reason.
	PrivacyURL map[string]string `json:"privacy_url,omitempty"`
}

// CallAccess lets a bot into a call on its media server.
type CallAccess struct {
	Call       CallInfo        `json:"call"`
	SFU        CallMediaServer `json:"sfu"`
	ICEServers []CallICEServer `json:"ice_servers,omitempty"`
}

// CallMediaServer is the media server of a call, and the bot's token.
type CallMediaServer struct {
	URL       string    `json:"url"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// CallICEServer is a STUN or TURN server.
type CallICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// ListCalls lists the calls the bot is invited to or in now
// (calls:read): what a bot that starts may have missed.
func (c *Client) ListCalls(ctx context.Context) ([]CallInfo, error) {
	var out struct {
		List []CallInfo `json:"list"`
	}
	if err := c.Do(ctx, http.MethodGet, "/calls/bots", nil, &out); err != nil {
		return nil, err
	}
	return out.List, nil
}

// GetCall reads a call the bot is invited to or in (calls:read), by the
// bot's presence in it ([CallInfo.ID]).
func (c *Client) GetCall(ctx context.Context, id string) (*CallInfo, error) {
	out := &CallInfo{}
	if err := c.Do(ctx, http.MethodGet, callPath(id), nil, out); err != nil {
		return nil, err
	}
	return out, nil
}

// JoinCall joins a call (calls:read), or renews the access to it: the
// first time within 1 minute of the invitation ([ErrInvitationExpired]
// past it). Package call joins, gets the audio and renews the access by
// itself.
func (c *Client) JoinCall(ctx context.Context, id string, j CallJoin) (*CallAccess, error) {
	out := &CallAccess{}
	if err := c.Do(ctx, http.MethodPost, callPath(id)+"/join", j, out); err != nil {
		return nil, err
	}
	return out, nil
}

// LeaveCall leaves a call (calls:read). It also ends an invitation, without
// telling who invited the bot: [Client.RefuseCall] tells them.
func (c *Client) LeaveCall(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodPost, callPath(id)+"/leave", nil, nil)
}

// RefuseCall refuses the invitation to a call (calls:read). Who invited the
// bot is notified, with the reason if there is one: by locale (en_US
// required), in plain text of 500 characters at most. A bot that joined
// leaves the call instead, which notifies nobody.
func (c *Client) RefuseCall(ctx context.Context, id string, reason map[string]string) error {
	in := struct {
		Reason map[string]string `json:"reason,omitempty"`
	}{reason}
	return c.Do(ctx, http.MethodPost, callPath(id)+"/refuse", in, nil)
}

// callPath is the route of a bot's presence in a call.
func callPath(id string) string {
	return "/calls/bots/" + url.PathEscape(id)
}
