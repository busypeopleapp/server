package workspaces

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// SearchMembersParams represents the parameters to search workspace
// members. The workspace identifier is required; everything else is
// optional. A nil filter is "no filter".
//
// Project membership is not searchable from this entry point — that
// listing lives at `projects.SearchMembers` (REST: `/projects/{id}/members`)
// so the response carries the project-level `is_admin` flag rather
// than the workspace-level one.
type SearchMembersParams struct {
	Workspace types.IDV7 // Required.
	// Text is split on whitespace into words, each found, case- and
	// accent-insensitive, inside the first name, last name, email (a
	// bot's mention handle instead) or nickname. Without an Order, members where a word starts a field (or
	// a word within it) come first, then by name.
	Text      *string
	Email     *string // Exact email match.
	AdminOnly bool    // If true, only return workspace admins.
	Order     MembersOrder

	// NotInGroup leaves out the members of this group.
	NotInGroup *types.IDV7
	// NotInProject leaves out the members of this project.
	NotInProject *types.IDV7
	// NotInProjectGroup leaves out the members of this project group.
	NotInProjectGroup *types.IDV7
	// NotInChat leaves out the participants of this chat.
	NotInChat *types.IDV7
	// Exclude leaves out these users.
	Exclude []types.IDV7
	// Kind keeps people only (KindPerson) or bots only (KindBot); empty
	// keeps both.
	Kind MemberKind
	// CallBots keeps the bots whose integration joins calls only.
	CallBots bool

	Limit  int32 // Max items returned.
	Offset int32 // Items skipped.
}

// MemberKind is what a member is: a person or an integration's bot.
type MemberKind string

const (
	// KindPerson is a person.
	KindPerson MemberKind = "person"
	// KindBot is the bot of an integration.
	KindBot MemberKind = "bot"
)

// MembersOrder is the sort order of [Instance.SearchMembers].
type MembersOrder string

const (
	// MembersOrderName sorts by last name, then first name (the default).
	MembersOrderName MembersOrder = "name"
	// MembersOrderJoined sorts the newest members first.
	MembersOrderJoined MembersOrder = "joined"
	// MembersOrderAdminsFirst sorts admins first, then by name.
	MembersOrderAdminsFirst MembersOrder = "admins_first"
)

// WorkspaceMember is a flat read-model returned by `SearchMembers`. It
// captures the user identity, the workspace membership flags, and the
// effective name fields (workspace-specific overrides instance-level,
// already resolved at the SQL layer). Empty name strings mean the user
// has no value for that field.
type WorkspaceMember struct {
	UserID types.IDV7
	// Bot tells the member is the bot of an integration: it has no
	// password, never signs in, and its email reaches no one.
	Bot           bool
	Email         string
	Active        bool
	InstanceAdmin bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
	Locale        string
	// TimeZone is the user's profile IANA time zone; nil when they never
	// set one.
	TimeZone *string

	// HasPassword tells whether the user ever set a password: without
	// one, they were invited and cannot sign in yet.
	HasPassword bool

	// Workspace membership.
	IsAdmin bool
	Since   time.Time
	// Removed tells the user was removed from the workspace: only the
	// single and batch reads return removed members.
	Removed bool

	// Effective names (workspace-specific wins over instance-level).
	Title      string
	FirstName  string
	MiddleName string
	LastName   string
	Nickname   string
	// Position is the member's position in the workspace, nil without
	// one.
	Position *string
	// Picture is the member's profile picture in the workspace, nil
	// without one or when the workspace does not use them.
	Picture *MemberPicture
}

// MemberPicture is a member's profile picture.
type MemberPicture struct {
	// File is the picture's file, with its `avatar` renditions.
	File types.IDV7
	// Color is its dominant colour (#rrggbb), to show while it loads.
	Color string
}

// SearchMembers runs the SearchWorkspaceMembers query against the
// read pool and converts the rows into [WorkspaceMember] domain values.
// Pagination uses `Limit`/`Offset`; the second return value is the
// total match count (window `COUNT(1) OVER()` — same row count whether
// the page is full or partial).
func (i *Instance) SearchMembers(
	ctx context.Context,
	params SearchMembersParams,
	tx ...pgx.Tx,
) ([]WorkspaceMember, int64, error) {
	dbParams := &repository.SearchWorkspaceMembersParams{
		Workspace:         params.Workspace,
		Limit:             params.Limit,
		Offset:            params.Offset,
		OrderBy:           string(MembersOrderName),
		NotInGroup:        types.NewNullIDV7FromIDV7(params.NotInGroup),
		NotInProject:      types.NewNullIDV7FromIDV7(params.NotInProject),
		NotInProjectGroup: types.NewNullIDV7FromIDV7(params.NotInProjectGroup),
		NotInChat:         types.NewNullIDV7FromIDV7(params.NotInChat),
		Exclude:           params.Exclude,
		CallBots:          params.CallBots,
	}
	if params.Order != "" {
		dbParams.OrderBy = string(params.Order)
	}
	if params.Text != nil {
		words, patterns := db.SearchWords(*params.Text)
		dbParams.Words = words
		if params.Order == "" {
			dbParams.RankPatterns = patterns
		}
	}
	if params.Email != nil {
		dbParams.Email = db.FromString(*params.Email)
	}
	if params.AdminOnly {
		dbParams.Admin = db.FromBool(true)
	}
	if params.Kind != "" {
		dbParams.Kind = repository.NullUserKind{Valid: true, UserKind: repository.UserKind(params.Kind)}
	}

	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SearchWorkspaceMembers(ctx, dbParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to search workspace members")
		return nil, 0, db.Error(err)
	}

	var total int64
	if len(rows) > 0 {
		total = rows[0].FullCount
	}

	out := slicesteroid.Map(rows, func(r *repository.SearchWorkspaceMembersRow) WorkspaceMember {
		return memberFromRow(r.User, r.IsAdmin, r.AddedOn, true,
			r.Title, r.FirstName, r.MiddleName, r.LastName, r.Nickname, r.Position, r.Picture, r.PictureColor)
	})
	if err = i.hidePictures(ctx, params.Workspace, out); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}
