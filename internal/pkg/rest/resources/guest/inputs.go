package guest

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/pkg/types"
)

// LinkInput is who opens a link of an invitation: its secret token is the
// only credential. Who is signed in changes nothing.
type LinkInput struct {
	auth.MaybeAuthenticatedUser

	Link string `header:"X-BusyPeople-Guest-Link" validate:"required,max=80" description:"Secret token of the link, from its fragment (#t=)"`
}

// PutEventAnswerInput answers an event by its link.
type PutEventAnswerInput struct {
	auth.MaybeAuthenticatedUser

	Link     string  `header:"X-BusyPeople-Guest-Link" validate:"required,max=80"                            description:"Secret token of the link, from its fragment (#t=)"`
	Answer   string  `                                 validate:"required,oneof=accepted tentative declined" description:"accepted, tentative or declined"                   json:"answer"`
	Comment  string  `                                 validate:"max=500"                                    description:"A note for the organizer"                          json:"comment,omitempty"`
	Revision *uint32 `                                 validate:"required"                                   description:"The event's revision, as it was read"              json:"revision"`
}

// PostSessionInput gives the code of a link.
type PostSessionInput struct {
	auth.MaybeAuthenticatedUser

	Link string `header:"X-BusyPeople-Guest-Link" validate:"required,max=80"       description:"Secret token of the link, from its fragment (#t=)"`
	Code string `                                 validate:"required,len=6,number" description:"The code received by email"                        json:"code"`

	UserAgent string `header:"User-Agent" validate:"max=1024" description:"The browser's user agent: kept on the guest's session"`
}

// SessionInput is a guest: a link, and the session of their browser.
type SessionInput struct {
	auth.MaybeAuthenticatedUser

	Link         string `header:"X-BusyPeople-Guest-Link"    validate:"required,max=80" description:"Secret token of the link, from its fragment (#t=)"`
	GuestSession string `header:"X-BusyPeople-Guest-Session" validate:"max=80"          description:"Secret token of the guest's session (POST /guest/session)"`
}

// PatchSessionInput names a guest.
type PatchSessionInput struct {
	auth.MaybeAuthenticatedUser

	Link         string `header:"X-BusyPeople-Guest-Link"    validate:"required,max=80"  description:"Secret token of the link, from its fragment (#t=)"`
	GuestSession string `header:"X-BusyPeople-Guest-Session" validate:"max=80"           description:"Secret token of the guest's session (POST /guest/session)"`
	Name         string `                                    validate:"required,max=100" description:"The name members see"                                      json:"name"`
}

// PageFileInput names a file of the page a guest reads.
type PageFileInput struct {
	auth.MaybeAuthenticatedUser

	Link         string     `header:"X-BusyPeople-Guest-Link"    validate:"required,max=80" description:"Secret token of the link, from its fragment (#t=)"`
	GuestSession string     `header:"X-BusyPeople-Guest-Session" validate:"max=80"          description:"Secret token of the guest's session (POST /guest/session)"`
	ID           types.IDV7 `                                                               description:"Identifier of the file (busypeople.file in the content)"   path:"id"`
}

// PutPageApprovalInput approves the page a guest reads, or asks for changes.
type PutPageApprovalInput struct {
	auth.MaybeAuthenticatedUser

	Link         string  `header:"X-BusyPeople-Guest-Link"    validate:"required,max=80"                            description:"Secret token of the link, from its fragment (#t=)"`
	GuestSession string  `header:"X-BusyPeople-Guest-Session" validate:"max=80"                                     description:"Secret token of the guest's session (POST /guest/session)"`
	Version      int32   `                                    validate:"min=1"                                      description:"The version read: it must still be the latest"                   json:"version"`
	Decision     string  `                                    validate:"omitempty,oneof=approved changes_requested" description:"approved (by default) or changes_requested"                      json:"decision,omitempty"`
	Note         *string `                                    validate:"omitempty,max=1000"                         description:"Note (1000 characters at most), required with changes_requested" json:"note,omitempty"`
}

// CallDeviceInput names a device of a guest, in the call of their link.
type CallDeviceInput struct {
	auth.MaybeAuthenticatedUser

	Link         string `header:"X-BusyPeople-Guest-Link"    validate:"required,max=80" description:"Secret token of the link, from its fragment (#t=)"`
	GuestSession string `header:"X-BusyPeople-Guest-Session" validate:"max=80"          description:"Secret token of the guest's session (POST /guest/session)"`
	Device       string `                                    validate:"required,max=64" description:"Identifier of the guest's device, telling their devices apart" json:"device"`
}

// PutCallConsentInput answers a bot of the call a guest is in.
type PutCallConsentInput struct {
	auth.MaybeAuthenticatedUser

	Link         string     `header:"X-BusyPeople-Guest-Link"    validate:"required,max=80"                 description:"Secret token of the link, from its fragment (#t=)"`
	GuestSession string     `header:"X-BusyPeople-Guest-Session" validate:"max=80"                          description:"Secret token of the guest's session (POST /guest/session)"`
	Bot          types.IDV7 `                                                                               description:"The id of the bot in the call's bots"                      path:"bot"`
	Answer       string     `                                    validate:"required,oneof=accepted refused" description:"accepted (the bot gets the guest's audio) or refused"                 json:"answer"`
}
