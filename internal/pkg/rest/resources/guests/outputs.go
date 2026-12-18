package guests

import (
	module "busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/rest/guestsrest"
	"busypeople.tech/server/pkg/types"
)

// ListOutput is a page of the invitations of a workspace.
type ListOutput struct {
	List []InvitationOutput `json:"list" validate:"required" description:"Invitations, the last first"`
}

// InvitationOutput is an invitation, with what it opens.
type InvitationOutput struct {
	guestsrest.InvitationOutput

	Kind     string          `json:"kind"     validate:"required,oneof=page call" description:"What it opens: page or call"`
	Document *DocumentOutput `json:"document"                                     description:"The page it opens; null for a call"`
	Chat     *ChatOutput     `json:"chat"                                         description:"The channel of the call it opens; null for a page, or for the call of an event"`
	Event    *EventOutput    `json:"event"                                        description:"The event whose call it opens; null for a page, or for the call of a channel"`
}

// ChatOutput names a channel.
type ChatOutput struct {
	ID   types.IDV7 `json:"id"   validate:"required"`
	Name string     `json:"name"`
}

// EventOutput names an event.
type EventOutput struct {
	ID    types.IDV7 `json:"id"    validate:"required"`
	Title *string    `json:"title"                     description:"Null for a private event, one of a private calendar, or once it is deleted"`
}

// DocumentOutput names a page.
type DocumentOutput struct {
	ID   types.IDV7 `json:"id"   validate:"required"`
	Name string     `json:"name"`
}

func getInvitationOutput(v module.Invitation) InvitationOutput {
	out := InvitationOutput{InvitationOutput: guestsrest.NewInvitationOutput(v), Kind: string(v.Kind())}
	if v.Kind() == module.KindPage {
		out.Document = &DocumentOutput{ID: v.Document, Name: v.DocumentName}
	}
	if v.Chat != nil {
		out.Chat = &ChatOutput{ID: *v.Chat, Name: v.ChatName}
	}
	if v.Event != nil {
		out.Event = &EventOutput{ID: *v.Event}
		if v.EventTitle != "" {
			out.Event.Title = &v.EventTitle
		}
	}
	return out
}
