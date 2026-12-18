package memberpictures

import (
	"context"
	"io"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/types"
)

// Files stores profile pictures and deletes the ones no longer used.
type Files interface {
	CreateProfilePicture(
		ctx context.Context,
		workspace, uploader types.IDV7,
		body io.Reader,
	) (*files.ProfilePicture, error)
	DeleteFiles(ctx context.Context, ids ...types.IDV7)
}

// Workspaces sets members' pictures.
type Workspaces interface {
	IsMember(ctx context.Context, workspace types.IDV7, user types.IDV7, tx ...pgx.Tx) (bool, error)
	MemberPicturesUsed(ctx context.Context, workspace types.IDV7) (bool, error)
	SetMemberPicture(
		ctx context.Context,
		workspace, user, file types.IDV7,
		color string,
		tx ...pgx.Tx,
	) (*types.IDV7, error)
	RemoveMemberPicture(ctx context.Context, workspace, user types.IDV7, tx ...pgx.Tx) (*types.IDV7, error)
}

// Notifications tells members an admin changed their picture.
type Notifications interface {
	Notify(ctx context.Context, tx pgx.Tx, params notifications.NotifyParams) ([]types.IDV7, error)
	RegisterDescriber(kind string, d notifications.Describer)
}
