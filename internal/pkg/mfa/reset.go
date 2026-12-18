package mfa

import (
	"context"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// Reset removes every second factor of a user, their recovery codes and
// trusted browsers, for a user who lost them all. An instance admin does
// it (admin log entry `update` on the user, metadata `mfa` `reset`); the
// user is told by mail.
func (i *Instance) Reset(ctx context.Context, user, admin types.IDV7) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(tx[0])

	if _, err = q.DeleteMFAFactorsByUser(ctx, user); err != nil {
		return db.Error(err)
	}
	if err = q.DeleteRecoveryCodesByUser(ctx, user); err != nil {
		return db.Error(err)
	}
	if err = q.DeleteTrustedBrowsersByUser(ctx, user); err != nil {
		return db.Error(err)
	}
	if _, err = i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       &admin,
		Action:      repository.AdminLogActionUpdate,
		SubjectType: repository.AdminLogSubjectTypeUser,
		SubjectID:   user.String(),
		Metadata:    map[string]string{"mfa": "reset"},
	}, tx...); err != nil {
		return err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	i.notify(ctx, user, "reset", func(usr users.User) (*mailing.Message, error) {
		return mails.MFAReset(ctx, usr)
	})
	return nil
}
