package guestsrest

import (
	"time"

	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/pkg/types"
)

// InvitationOutput is someone from outside the workspace, invited by
// email.
type InvitationOutput struct {
	ID         types.IDV7  `json:"id"          validate:"required"`
	Email      string      `json:"email"       validate:"required"`
	Name       string      `json:"name"                                                                   description:"The name they gave; empty until they come in"`
	State      string      `json:"state"       validate:"required,oneof=pending accepted expired revoked" description:"pending (not come in yet), accepted, expired, or revoked (by someone, or because who invited left the workspace or no longer manages the page)"`
	CanApprove bool        `json:"can_approve"                                                            description:"They may approve the page"`
	InvitedBy  *types.IDV7 `json:"invited_by"                                                             description:"Who invited them last; null once their data is erased"`
	CreatedAt  time.Time   `json:"created_at"  validate:"required"                                        description:"When they were invited last"`
	ExpiresAt  *time.Time  `json:"expires_at"                                                             description:"When it stops working; null for the calls of an event that repeats without end"`
	OpenedAt   *time.Time  `json:"opened_at"                                                              description:"When they first came in with this invitation; null until then"`
	RevokedAt  *time.Time  `json:"revoked_at"`
}

// NewInvitationOutput is an invitation, for the API.
func NewInvitationOutput(v guests.Invitation) InvitationOutput {
	out := InvitationOutput{
		ID: v.ID, Email: v.Email, Name: v.Name, State: string(v.State()), CanApprove: v.CanApprove,
		InvitedBy: v.InvitedBy, CreatedAt: v.CreatedAt, OpenedAt: v.OpenedAt, RevokedAt: v.RevokedAt,
	}
	if v.ExpiresAt.Before(guests.NoEnd) {
		out.ExpiresAt = &v.ExpiresAt
	}
	return out
}
