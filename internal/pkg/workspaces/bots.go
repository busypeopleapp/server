package workspaces

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// AddBotParams adds the bot of an integration to a workspace.
type AddBotParams struct {
	Workspace types.IDV7
	// User is the bot's user (users.CreateParams.Bot).
	User types.IDV7
	// Name is the bot's display name: its workspace first name.
	Name string
	// Actor is the admin adding its integration.
	Actor *types.IDV7
}

// AddBot makes the bot of an integration a member of a workspace, or
// brings a removed one back. A bot is not a person: it does not count in
// the users quota, is not welcomed by mail and joins no chat on its own,
// so WorkspaceAddedBot is published instead of WorkspaceAddedMember: chats
// open again the direct chats of a bot brought back. The admin log records
// it as any member added. [ErrInvalidMemberName] for a blank or too long
// name.
func (i *Instance) AddBot(ctx context.Context, params AddBotParams, tx ...pgx.Tx) error {
	if err := validateBotName(params.Name); err != nil {
		return err
	}
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	if _, err = q.AddUserWorkspace(ctx, &repository.AddUserWorkspaceParams{
		User:      params.User,
		Workspace: params.Workspace,
	}); err != nil && !db.IsErrNotFound(err) {
		i.logger.Warn("failed to add a bot to a workspace", zap.Error(err))
		return db.Error(err)
	}
	if err = i.upsertMemberNames(
		ctx,
		q,
		params.Workspace,
		params.User,
		MemberNames{FirstName: &params.Name},
	); err != nil {
		return err
	}
	if _, err = i.broker.Publish(ctx, broker.ChannelNormal,
		messages.NewWorkspaceAddedBot(params.Workspace, params.User), broker.WithTX(tx[0])); err != nil {
		return fmt.Errorf("failed to publish workspace bot message: %w", err)
	}
	if err = i.logWorkspaceMember(ctx, tx[0], params.Workspace, params.User, true, params.Actor); err != nil {
		return err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	i.cache.Delete(ctx, getWorkspaceMemberInfosCacheKey(params.User, params.Workspace))
	return nil
}

// RenameBot changes the display name of an integration's bot, and
// publishes WorkspaceMemberUpdated. [ErrInvalidMemberName] for a blank or
// too long name.
func (i *Instance) RenameBot(ctx context.Context, workspace, user types.IDV7, name string, tx ...pgx.Tx) error {
	if err := validateBotName(name); err != nil {
		return err
	}
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	if err = i.upsertMemberNames(ctx, q, workspace, user, MemberNames{FirstName: &name}); err != nil {
		return err
	}
	if err = i.publishMemberUpdated(ctx, tx[0], workspace, user); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// TouchBot tells the workspace's sockets an integration's bot changed
// (WorkspaceMemberUpdated, bot set): its integration's name, handle, logo
// or scopes, which clients read again with the member.
func (i *Instance) TouchBot(ctx context.Context, workspace, user types.IDV7, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	if err = i.publishMemberUpdated(ctx, tx[0], workspace, user); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// fieldFirstName is the field of a member's first name, a bot's name.
const fieldFirstName = "first_name"

// validateBotName checks the name of a bot: its first name.
func validateBotName(name string) error {
	if strings.TrimSpace(name) == "" {
		return &MemberNameError{Field: fieldFirstName}
	}
	if utf8.RuneCountInString(name) > MaxMemberNameLength {
		return &MemberNameError{Field: fieldFirstName, Max: MaxMemberNameLength}
	}
	return nil
}
