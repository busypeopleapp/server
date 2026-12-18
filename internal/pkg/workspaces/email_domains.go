package workspaces

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// ErrEmailDomainNotAllowed is returned when adding a person whose email is
// outside the workspace's allowed email domains.
var ErrEmailDomainNotAllowed = errors.New("email domain not allowed in this workspace")

// ExcludedMembersCount counts the active members of a workspace (bots left
// out) whose email is outside domains, in the stored form of
// workspacesettings.AllowedEmailDomains; no domains excludes nobody.
func (i *Instance) ExcludedMembersCount(
	ctx context.Context,
	workspace types.IDV7,
	domains []string,
	tx ...pgx.Tx,
) (int64, error) {
	if len(domains) == 0 {
		return 0, nil
	}
	emails, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectActiveWorkspaceMemberEmails(ctx, workspace)
	if err != nil {
		i.logger.Warn(
			"failed to list the emails of the workspace's members",
			zap.String("workspace_id", workspace.String()),
			zap.Error(err),
		)
		return 0, fmt.Errorf("failed to list the emails of the workspace's members: %w", db.Error(err))
	}
	var count int64
	for _, email := range emails {
		if !workspacesettings.EmailDomainAllowed(domains, email) {
			count++
		}
	}
	return count, nil
}

// checkEmailDomain refuses a person whose email is outside the workspace's
// allowed email domains ([ErrEmailDomainNotAllowed]); bots are not checked.
func (i *Instance) checkEmailDomain(ctx context.Context, workspace, user types.IDV7, tx ...pgx.Tx) error {
	domains, err := i.wsSettings.EmailDomains(ctx, workspace)
	if err != nil {
		return err
	}
	if len(domains) == 0 {
		return nil
	}
	u, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).SelectUserByID(ctx, user)
	if err != nil {
		i.logger.Warn("failed to read the user being added to a workspace", zap.Error(err))
		return db.Error(err)
	}
	if u.Kind == repository.UserKindBot || workspacesettings.EmailDomainAllowed(domains, u.Email) {
		return nil
	}
	return ErrEmailDomainNotAllowed
}
