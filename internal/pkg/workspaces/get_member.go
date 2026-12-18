package workspaces

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrNotMember is returned when the user is not an active member of the
// workspace ([Instance.GetMember]: never was one). Callers map this to a
// 404.
var ErrNotMember = errors.New("user is not a member of this workspace")

// GetMember returns the workspace-membership read-model for a single
// user, removed members included (Removed is true). Returns
// [ErrNotMember] when the user never was a member of the workspace.
//
// Effective names follow the same workspace-overrides-instance rule as
// [Instance.SearchMembers] (resolved at the SQL layer).
func (i *Instance) GetMember(
	ctx context.Context,
	workspace types.IDV7,
	user types.IDV7,
	tx ...pgx.Tx,
) (WorkspaceMember, error) {
	row, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectWorkspaceMember(ctx, &repository.SelectWorkspaceMemberParams{
			ID:        user,
			Workspace: workspace,
		})
	if db.IsErrNotFound(err) {
		return WorkspaceMember{}, ErrNotMember
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to get workspace member")
		return WorkspaceMember{}, db.Error(err)
	}

	members := []WorkspaceMember{memberFromRow(row.User, row.IsAdmin, row.AddedOn, row.MemberActive,
		row.Title, row.FirstName, row.MiddleName, row.LastName, row.Nickname, row.Position,
		row.Picture, row.PictureColor)}
	if err = i.hidePictures(ctx, workspace, members); err != nil {
		return WorkspaceMember{}, err
	}
	return members[0], nil
}

// memberFromRow assembles a [WorkspaceMember] from the columns shared
// by SearchWorkspaceMembers, SelectWorkspaceMember (single) and
// SelectWorkspaceMembersByIDs (batch). The two queries return slightly different sqlc-generated
// row types but project the same field set — this helper lets both
// callers re-use the same mapping logic.
func memberFromRow(
	u repository.User,
	isAdmin bool,
	addedOn time.Time,
	memberActive bool,
	title, firstName, middleName, lastName, nickname, position pgtype.Text,
	picture types.NullIDV7,
	pictureColor pgtype.Text,
) WorkspaceMember {
	var locale string
	if u.Locale.Valid {
		locale = string(u.Locale.Locale)
	}
	var pic *MemberPicture
	if picture.Valid {
		pic = &MemberPicture{File: picture.IDV7, Color: db.ToString(pictureColor)}
	}
	return WorkspaceMember{
		UserID:        u.ID,
		Bot:           u.Kind == repository.UserKindBot,
		Email:         u.Email,
		Active:        u.Active,
		InstanceAdmin: u.InstanceAdmin,
		CreatedAt:     u.CreatedAt,
		UpdatedAt:     u.UpdatedAt,
		Locale:        locale,
		TimeZone:      db.ToStringPTR(u.TimeZone),
		HasPassword:   u.Password.Valid,
		IsAdmin:       isAdmin,
		Since:         addedOn,
		Removed:       !memberActive,
		Title:         db.ToString(title),
		FirstName:     db.ToString(firstName),
		MiddleName:    db.ToString(middleName),
		LastName:      db.ToString(lastName),
		Nickname:      db.ToString(nickname),
		Position:      db.ToStringPTR(position),
		Picture:       pic,
	}
}

// hidePictures drops the members' pictures when the workspace does not use
// them.
func (i *Instance) hidePictures(ctx context.Context, workspace types.IDV7, members []WorkspaceMember) error {
	shown := false
	for _, m := range members {
		shown = shown || m.Picture != nil
	}
	if !shown {
		return nil
	}
	used, err := i.MemberPicturesUsed(ctx, workspace)
	if err != nil {
		return err
	}
	if used {
		return nil
	}
	for j := range members {
		members[j].Picture = nil
	}
	return nil
}
