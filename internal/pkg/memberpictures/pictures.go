package memberpictures

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

const (
	// NotificationPictureSet notifies a member a workspace admin set their
	// profile picture.
	NotificationPictureSet = "member.picture_set"
	// NotificationPictureRemoved notifies a member a workspace admin
	// removed their profile picture.
	NotificationPictureRemoved = "member.picture_removed"
)

// Set stores an image as a member's profile picture in a workspace, in
// place of the one they had, which is deleted. The actor is the member or
// a workspace admin (the caller checks it); a member whose picture an
// admin sets is notified.
//
// [workspaces.ErrPicturesDisabled] when the workspace does not use
// pictures, [workspaces.ErrNotMember] when the member is not an active
// one, a [*files.PictureError] for a refused image, and the files errors
// of storing it ([files.ErrQuota], [files.ErrNoStorage]).
func (i *Instance) Set(
	ctx context.Context,
	workspace, member, actor types.IDV7,
	body io.Reader,
) (workspaces.MemberPicture, error) {
	used, err := i.workspaces.MemberPicturesUsed(ctx, workspace)
	if err != nil {
		return workspaces.MemberPicture{}, err
	}
	if !used {
		return workspaces.MemberPicture{}, workspaces.ErrPicturesDisabled
	}
	active, err := i.workspaces.IsMember(ctx, workspace, member)
	if err != nil {
		return workspaces.MemberPicture{}, err
	}
	if !active {
		return workspaces.MemberPicture{}, workspaces.ErrNotMember
	}

	stored, err := i.files.CreateProfilePicture(ctx, workspace, actor, body)
	if err != nil {
		return workspaces.MemberPicture{}, err
	}
	file := stored.File.ID()

	previous, err := i.change(ctx, workspace, member, actor, NotificationPictureSet,
		func(tx pgx.Tx) (*types.IDV7, error) {
			return i.workspaces.SetMemberPicture(ctx, workspace, member, file, stored.Color, tx)
		})
	if err != nil {
		i.files.DeleteFiles(ctx, file)
		return workspaces.MemberPicture{}, err
	}
	if previous != nil {
		i.files.DeleteFiles(ctx, *previous)
	}
	return workspaces.MemberPicture{File: file, Color: stored.Color}, nil
}

// Remove removes a member's profile picture in a workspace and deletes
// it, whether the workspace uses pictures or not. The actor is the member
// or a workspace admin (the caller checks it); a member whose picture an
// admin removes is notified. Nothing happens without a picture.
//
// [workspaces.ErrNotMember] when the member is not an active one.
func (i *Instance) Remove(ctx context.Context, workspace, member, actor types.IDV7) error {
	previous, err := i.change(ctx, workspace, member, actor, NotificationPictureRemoved,
		func(tx pgx.Tx) (*types.IDV7, error) {
			return i.workspaces.RemoveMemberPicture(ctx, workspace, member, tx)
		})
	if err != nil {
		return err
	}
	if previous != nil {
		i.files.DeleteFiles(ctx, *previous)
	}
	return nil
}

// change applies a picture change in a transaction, notifying the member
// in it when someone else made it, and returns the picture replaced.
func (i *Instance) change(
	ctx context.Context,
	workspace, member, actor types.IDV7,
	kind string,
	apply func(tx pgx.Tx) (*types.IDV7, error),
) (*types.IDV7, error) {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return nil, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	previous, err := apply(tx[0])
	if err != nil {
		return nil, err
	}
	// Removing a picture the member did not have changes nothing.
	changed := kind == NotificationPictureSet || previous != nil
	if changed && actor != member {
		if _, err = i.notifications.Notify(ctx, tx[0], notifications.NotifyParams{
			Workspace: workspace,
			Users:     []types.IDV7{member},
			Kind:      kind,
			Data:      json.RawMessage(`{}`),
			Actor:     &actor,
		}); err != nil {
			return nil, fmt.Errorf("failed to notify a picture change: %w", err)
		}
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}
	return previous, nil
}

// describe reads a picture notification in an email.
func describe(
	_ context.Context,
	_ pgx.Tx,
	n notifications.Notification,
	actor string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	var text string
	switch {
	case n.Kind == NotificationPictureSet && actor != "":
		text = l.Get("%s changed your profile picture", actor)
	case n.Kind == NotificationPictureSet:
		text = l.Get("Your profile picture was changed")
	case n.Kind == NotificationPictureRemoved && actor != "":
		text = l.Get("%s removed your profile picture", actor)
	case n.Kind == NotificationPictureRemoved:
		text = l.Get("Your profile picture was removed")
	default:
		return notifications.EmailLine{}, false
	}
	return notifications.EmailLine{Kind: mailing.ItemOther, Text: text}, true
}

// registerDescribers tells notifications how picture changes read in
// emails.
func registerDescribers(i *Instance) {
	i.notifications.RegisterDescriber(NotificationPictureSet, describe)
	i.notifications.RegisterDescriber(NotificationPictureRemoved, describe)
}
