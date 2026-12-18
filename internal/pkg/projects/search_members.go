package projects

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// SearchMembersParams represents the parameters to search project
// members. Both `Project` and `Workspace` are required: `Project`
// scopes the result; `Workspace` scopes the per-user names join. Only
// workspace-specific names are read — members without a workspace name
// come back with empty name fields (UIs should fall back to `Email`).
type SearchMembersParams struct {
	Project   types.IDV7 // Required.
	Workspace types.IDV7 // Required (used to scope the names join).
	// Text is split on whitespace into words, each found, case- and
	// accent-insensitive, inside the first name, last name, email or
	// nickname. Members where a word starts a field (or a word within it)
	// come first, then by name, instead of admins first.
	Text      *string
	Email     *string      // Exact email match.
	Users     []types.IDV7 // Match any of these user ids (empty for no filter).
	AdminOnly bool         // If true, only return project admins.
	// Source restricts to the project's own members or to its group's;
	// empty for both.
	Source MemberSource

	Limit  int32 // Max items returned.
	Offset int32 // Items skipped.
}

// ProjectMember is a flat read-model returned by `SearchMembers`.
// `IsAdmin` reports the PROJECT admin flag (`users_projects.is_admin`)
// — distinct from `workspaces.WorkspaceMember.IsAdmin`, which carries
// workspace admin status.
type ProjectMember struct {
	// Where each right in the project comes from: its own members, its
	// group's, or both.
	Membership

	UserID        types.IDV7
	Email         string
	Active        bool
	InstanceAdmin bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
	Locale        string

	// Project membership, own or inherited from the project's group.
	IsAdmin bool
	Since   time.Time

	// Workspace-specific names (empty strings when none is set).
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
	Picture *workspaces.MemberPicture
}

// SearchMembers runs `SearchProjectMembers` and converts the rows
// into [ProjectMember] values. Pagination follows the same convention
// as the rest of this package: `Limit`/`Offset` + a window
// `COUNT(1) OVER()` total returned as the second value.
func (i *Instance) SearchMembers(
	ctx context.Context,
	params SearchMembersParams,
	tx ...pgx.Tx,
) ([]ProjectMember, int64, error) {
	dbParams := &repository.SearchProjectMembersParams{
		Project:   params.Project,
		Workspace: params.Workspace,
		Limit:     params.Limit,
		Offset:    params.Offset,
		UserIds:   params.Users,
	}
	if params.Text != nil {
		dbParams.Words, dbParams.RankPatterns = db.SearchWords(*params.Text)
	}
	if params.Email != nil {
		dbParams.Email = db.FromString(*params.Email)
	}
	if params.AdminOnly {
		dbParams.Admin = db.FromBool(true)
	}
	if params.Source != "" {
		dbParams.Source = db.FromString(string(params.Source))
	}

	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SearchProjectMembers(ctx, dbParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to search project members")
		return nil, 0, db.Error(err)
	}

	return i.membersFromRows(ctx, params.Workspace, rows)
}

// membersFromRows converts member search rows to [ProjectMember] values,
// with the total of the search for pagination. Pictures are given only
// when the workspace uses them.
func (i *Instance) membersFromRows(
	ctx context.Context,
	workspace types.IDV7,
	rows []*repository.SearchProjectMembersRow,
) ([]ProjectMember, int64, error) {
	var total int64
	if len(rows) > 0 {
		total = rows[0].FullCount
	}
	pictures := false
	for _, r := range rows {
		pictures = pictures || r.Picture.Valid
	}
	if pictures {
		var err error
		if pictures, err = i.workspaces.MemberPicturesUsed(ctx, workspace); err != nil {
			return nil, 0, err
		}
	}
	out := slicesteroid.Map(rows, func(r *repository.SearchProjectMembersRow) ProjectMember {
		var picture *workspaces.MemberPicture
		if pictures && r.Picture.Valid {
			picture = &workspaces.MemberPicture{File: r.Picture.IDV7, Color: db.ToString(r.PictureColor)}
		}
		var locale string
		if r.User.Locale.Valid {
			locale = string(r.User.Locale.Locale)
		}
		return ProjectMember{
			UserID:        r.User.ID,
			Email:         r.User.Email,
			Active:        r.User.Active,
			InstanceAdmin: r.User.InstanceAdmin,
			CreatedAt:     r.User.CreatedAt,
			UpdatedAt:     r.User.UpdatedAt,
			Locale:        locale,
			IsAdmin:       r.IsAdmin,
			Since:         r.AddedOn,
			Direct:        r.Direct,
			DirectAdmin:   r.DirectAdmin,
			GroupMember:   r.GroupMember,
			GroupAdmin:    r.GroupAdmin,
			Title:         db.ToString(r.Title),
			FirstName:     db.ToString(r.FirstName),
			MiddleName:    db.ToString(r.MiddleName),
			LastName:      db.ToString(r.LastName),
			Nickname:      db.ToString(r.Nickname),
			Position:      db.ToStringPTR(r.Position),
			Picture:       picture,
		}
	})
	return out, total, nil
}
