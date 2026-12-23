package users

import (
	"context"
	"fmt"
	"time"

	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// UserOutput represents a user in REST responses.
type UserOutput struct {
	ID            types.IDV7 `json:"id"`
	Kind          string     `json:"kind"           validate:"required,oneof=person bot" description:"person, or bot: an integration's bot, managed by its integration"`
	Email         string     `json:"email"          validate:"email"`
	InstanceAdmin bool       `json:"instance_admin"                                      description:"User is instance administrator"`
	Active        bool       `json:"active"                                              description:"User account is active"`
	HasPassword   bool       `json:"password"                                            description:"User account has a password"`
	CreatedAt     time.Time  `json:"created_at"                                          description:"Date of user creation"`
	UpdatedAt     time.Time  `json:"updated_at"                                          description:"Date of user last update"`
	Locale        string     `json:"locale"                                              description:"Locale of the user"`
	TimeZone      *string    `json:"time_zone"                                           description:"IANA time zone of the user; null means the device's"`
}

// PostOutput is the user created, with the link to give them when the
// instance cannot send mails.
type PostOutput struct {
	UserOutput

	ActivationLink string `json:"activation_link,omitempty" description:"Only when the instance has mailing disabled: the link to give the user to choose their password"`
}

// UserSessionsOutput is a page of the user's active sessions.
type UserSessionsOutput struct {
	List []UserSessionOutput `json:"list" description:"The user's active sessions: the current one first, then the most recently used"`
}

// UserSessionOutput is one of the user's sessions. Unknown values are
// null, never empty strings.
type UserSessionOutput struct {
	ID         types.IDV7                  `json:"id"           description:"Identifier of the session"`
	Name       *string                     `json:"name"         description:"The name the user gave the session (PATCH /sessions); null when none"`
	DeviceName *string                     `json:"device_name"  description:"The device's name as its app gave it (X-BusyPeople-Device), null when none; the session's own name is name"`
	Client     UserSessionClientOutput     `json:"client"       description:"The client that opened the session"`
	Browser    *string                     `json:"browser"      description:"The browser, read from the user agent (Firefox, Chrome, Safari...); null when unknown"`
	OS         *string                     `json:"os"           description:"The operating system, read from the user agent (macOS, Windows, iOS, Android...); null when unknown"`
	IP         *string                     `json:"ip"           description:"The IP the session signed in from; null when unknown"`
	Location   *UserSessionLocationOutput  `json:"location"     description:"Where the IP is, at sign-in; null when unknown"`
	Method     string                      `json:"method"       description:"How the session signed in: password, or an identity provider or connection"`
	MethodName *string                     `json:"method_name"  description:"Name of the identity provider or connection; null for a password"`
	Created    time.Time                   `json:"created"      description:"When the session signed in"`
	LastUsedAt time.Time                   `json:"last_used_at" description:"When the session was last refreshed"`
	ExpiresAt  time.Time                   `json:"expires_at"   description:"When the session expires unless refreshed again"`
	Workspace  *UserSessionWorkspaceOutput `json:"workspace"    description:"The workspace the session was opened in; null outside any (the admin host)"`
	Current    bool                        `json:"current"      description:"This is the session making the request"`
}

// UserSessionClientOutput is the client that opened a session.
type UserSessionClientOutput struct {
	Kind    string  `json:"kind"    validate:"required,oneof=web desktop android iphone ipad cli unknown" description:"Kind of client; the list may grow: show an unknown value as unknown"`
	Name    string  `json:"name"                                                                          description:"The kind's name, in the request's locale"`
	Version *string `json:"version"                                                                       description:"The client's version (1.2.3, dev); null when not given"`
}

// UserSessionLocationOutput is where a session's IP is.
type UserSessionLocationOutput struct {
	Country string  `json:"country" description:"ISO 3166-1 alpha-2 country code"`
	Region  *string `json:"region"  description:"Region, in English; null when unknown (always with a country-only database)"`
	City    *string `json:"city"    description:"City, in English; null when unknown (always with a country-only database)"`
}

// UserSessionWorkspaceOutput is the workspace a session was opened in.
type UserSessionWorkspaceOutput struct {
	ID   types.IDV7 `json:"id"`
	Name string     `json:"name"`
	Slug string     `json:"slug"`
}

// EndedSessionsOutput tells how many sessions ended.
type EndedSessionsOutput struct {
	Ended int `json:"ended" description:"How many sessions ended"`
}

// UserNamesOutput represents user's names in REST responses.
type UserNamesOutput struct {
	Title      string `json:"title,omitempty"       validate:"omitempty,max=8"`
	FirstName  string `json:"first_name,omitempty"  validate:"omitempty,max=128"`
	MiddleName string `json:"middle_name,omitempty" validate:"omitempty,max=128"`
	LastName   string `json:"last_name,omitempty"   validate:"omitempty,max=128"`
	NickName   string `json:"nickname,omitempty"    validate:"omitempty,max=64"`
}

// UserDetailsOutput represents a user with details in REST responses.
type UserDetailsOutput struct {
	UserOutput

	Workspaces map[string]string          `json:"workspaces"  description:"A map [workspace id]: slug of the user's workspaces"`
	Names      map[string]UserNamesOutput `json:"names"       description:"A map [workspace id]: names of the user in the workspace; the empty key is for their names in the instance"`
	MFAEnabled bool                       `json:"mfa_enabled" description:"The user has a second factor"`
}

// ActivatedOutput is the answer of an activation: the session it opened,
// as signing in would, and the activated user.
type ActivatedOutput struct {
	Session SessionOutput `json:"session" description:"The session opened for the user"`
	User    UserOutput    `json:"user"    description:"The activated user"`
}

// SessionOutput is a session opened for a user.
type SessionOutput struct {
	ID         types.IDV7  `json:"id"                   description:"Identifier of the session"`
	Token      string      `json:"token"                description:"JWT token"`
	Expire     time.Time   `json:"expire"               description:"When the session expires"`
	Workspace  *types.IDV7 `json:"workspace"            description:"Workspace of the session: the one of the request's workspace header; null outside any workspace"`
	Restricted *string     `json:"restricted,omitempty" description:"mfa_enrollment when the workspace requires a second factor: the session may only add one (POST /users/me/mfa/totp)"`
}

// UserWorkspaceMembershipOutput represents a workspace membership in REST responses.
type UserWorkspaceMembershipOutput struct {
	ID      types.IDV7 `json:"id"       description:"Workspace identifier"`
	Slug    string     `json:"slug"     description:"Workspace slug"`
	Name    string     `json:"name"     description:"Workspace name"`
	URL     string     `json:"url"      description:"Address of the workspace's web app"`
	State   string     `json:"state"    description:"State of the workspace: active, read_only or locked"`
	IsAdmin bool       `json:"is_admin" description:"User is workspace administrator"`
	Since   time.Time  `json:"since"    description:"Date user joined the workspace"`
}

// UserWorkspaceMembershipsOutput represents a list of workspace membership in REST responses.
type UserWorkspaceMembershipsOutput struct {
	List []UserWorkspaceMembershipOutput `json:"memberships" description:"List of users workspace memberships"`
}

// UsersOutput represents a paginated list of users in REST responses.
//
//nolint:revive // Name convention for resources
type UsersOutput struct {
	List []UserOutput `json:"list" description:"List of users" validate:"required"`
}

func getUserOutput(usr users.User) UserOutput {
	return UserOutput{
		ID:            usr.ID(),
		Kind:          kindOf(usr),
		Email:         usr.Email(),
		InstanceAdmin: usr.InstanceAdmin(),
		Active:        usr.Active(),
		HasPassword:   usr.HasPassword(),
		CreatedAt:     usr.CreatedAt(),
		UpdatedAt:     usr.UpdatedAt(),
		Locale:        string(usr.Locale().Code()),
		TimeZone:      usr.TimeZone(),
	}
}

// kindOf is whether a user is a person or an integration's bot.
func kindOf(usr users.User) string {
	if usr.Bot() {
		return "bot"
	}
	return "person"
}

func derefOr(ptr *string) string {
	if ptr == nil {
		return ""
	}
	return *ptr
}

func getUserNamesOutput(names users.Names) UserNamesOutput {
	return UserNamesOutput{
		Title:      derefOr(names.Title),
		FirstName:  derefOr(names.FirstName),
		MiddleName: derefOr(names.MiddleName),
		LastName:   derefOr(names.LastName),
		NickName:   derefOr(names.NickName),
	}
}

func (r *Resources) getUserDetailsOutput(ctx context.Context, usr users.User) (UserDetailsOutput, error) {
	simple := getUserOutput(usr)

	var (
		wsList    map[string]string
		wssErr    error
		namesList map[string]UserNamesOutput
		namesErr  error
	)

	done := make(chan struct{}, 2)

	go func() {
		wss, err := r.workspaces.GetUserWorkspaces(ctx, usr.ID())
		if err == nil {
			wsList = slicesteroid.Reduce(
				wss,
				make(map[string]string, len(wss)),
				func(list map[string]string, ws workspaces.Workspace) map[string]string {
					list[ws.ID().String()] = ws.Slug()
					return list
				},
			)
		}
		wssErr = err
		done <- struct{}{}
	}()

	go func() {
		names, err := usr.GetAllNames(ctx)
		if err == nil {
			namesList = make(map[string]UserNamesOutput, len(names))
			for ws, n := range names {
				namesList[ws.String()] = getUserNamesOutput(n)
			}
		}
		namesErr = err
		done <- struct{}{}
	}()

	<-done
	<-done

	if wssErr != nil {
		return UserDetailsOutput{}, fmt.Errorf("failed to get user workspaces: %w", wssErr)
	}
	if namesErr != nil {
		return UserDetailsOutput{}, fmt.Errorf("failed to get user names: %w", namesErr)
	}

	return UserDetailsOutput{
		UserOutput: simple,
		Workspaces: wsList,
		Names:      namesList,
	}, nil
}

// OnboardingStepOutput is a step of the caller's checklist.
type OnboardingStepOutput struct {
	Key       string     `json:"key"                  description:"profile, time_zone, encryption, calls, palette, projects, calendar_app or hello"                                             validate:"required"`
	Status    string     `json:"status"               description:"done (read from what the caller did; calls and palette reported by the client), skipped or todo"                             validate:"required,oneof=done skipped todo"`
	DoneAt    *time.Time `json:"done_at,omitempty"    description:"When it was done, when known: the first active device, calls or palette reported, project joined, app password or .ics link"`
	SkippedAt *time.Time `json:"skipped_at,omitempty" description:"When it was skipped"`
}

// OnboardingOutput is the caller's "Get set up" checklist in the session
// workspace.
type OnboardingOutput struct {
	State       string                 `json:"state"                  description:"active, completed (every step done or skipped once; kept) or dismissed (hidden before completed)" validate:"required,oneof=active completed dismissed"`
	CompletedAt *time.Time             `json:"completed_at,omitempty" description:"When it was completed; members from before the checklist were completed when they joined"`
	DismissedAt *time.Time             `json:"dismissed_at,omitempty" description:"When it was dismissed"`
	Steps       []OnboardingStepOutput `json:"steps"                  description:"Its steps, in order; calendar_app is left out while calendars are off"                            validate:"required"`
}
