package workspaces

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrPicturesDisabled is returned when setting a profile picture in a
// workspace that does not use them.
var ErrPicturesDisabled = errors.New("the workspace does not use profile pictures")

// MemberPicturesUsed tells whether members have profile pictures in a
// workspace (its `workspace.member_pictures` setting).
func (i *Instance) MemberPicturesUsed(ctx context.Context, workspace types.IDV7) (bool, error) {
	used, err := i.wsSettings.MemberPicturesUsed(ctx, workspace)
	if err != nil {
		return false, fmt.Errorf("failed to read whether the workspace uses pictures: %w", err)
	}
	return used, nil
}

// SetMemberPicture makes a stored profile picture an active member's
// picture in a workspace, with its dominant colour, and tells the
// workspace's sockets. It returns the picture it replaces, nil without
// one: the caller deletes its file.
//
// [ErrPicturesDisabled] when the workspace does not use pictures,
// [ErrNotMember] when the user is not an active member.
func (i *Instance) SetMemberPicture(
	ctx context.Context,
	workspace, user, file types.IDV7,
	color string,
	tx ...pgx.Tx,
) (*types.IDV7, error) {
	used, err := i.MemberPicturesUsed(ctx, workspace)
	if err != nil {
		return nil, err
	}
	if !used {
		return nil, ErrPicturesDisabled
	}
	return i.setMemberPicture(ctx, workspace, user, &file, color, tx...)
}

// RemoveMemberPicture removes an active member's profile picture in a
// workspace and tells the workspace's sockets. It returns the picture
// removed, nil when they had none (nothing changes then): the caller
// deletes its file. It works whether the workspace uses pictures or not.
//
// [ErrNotMember] when the user is not an active member.
func (i *Instance) RemoveMemberPicture(
	ctx context.Context,
	workspace, user types.IDV7,
	tx ...pgx.Tx,
) (*types.IDV7, error) {
	return i.setMemberPicture(ctx, workspace, user, nil, "", tx...)
}

// setMemberPicture sets or (file nil) clears a member's picture.
func (i *Instance) setMemberPicture(
	ctx context.Context,
	workspace, user types.IDV7,
	file *types.IDV7,
	color string,
	tx ...pgx.Tx,
) (*types.IDV7, error) {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return nil, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	params := &repository.SetUserWorkspacePictureParams{
		Picture:   types.NewNullIDV7FromIDV7(file),
		UserID:    user,
		Workspace: workspace,
	}
	if file != nil {
		params.PictureColor = db.FromString(color)
	}
	previous, err := q.SetUserWorkspacePicture(ctx, params)
	if db.IsErrNotFound(err) {
		return nil, ErrNotMember
	}
	if err != nil {
		i.logger.Warn("failed to set a member's picture", zap.Error(err))
		return nil, db.Error(err)
	}
	if file == nil && !previous.Valid {
		return nil, nil
	}
	if err = i.publishMemberUpdated(ctx, tx[0], workspace, user); err != nil {
		return nil, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}
	if !previous.Valid {
		return nil, nil
	}
	return &previous.IDV7, nil
}

// pictureMessage is a member's picture in a broker message.
func pictureMessage(p *MemberPicture) *messages.MemberPicture {
	if p == nil {
		return nil
	}
	return &messages.MemberPicture{ID: p.File, Color: p.Color}
}
