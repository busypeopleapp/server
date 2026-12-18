package mfa

import (
	"context"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// notifyAdded tells a user by mail that a second factor was added to their
// account.
func (i *Instance) notifyAdded(ctx context.Context, user types.IDV7, workspace types.NullIDV7, factor Factor) {
	i.notify(ctx, user, "factor_added", func(usr users.User) (*mailing.Message, error) {
		return mails.MFAFactorAdded(ctx, usr, workspace, factor.Name)
	})
}

// notify queues a mail about a user's second factors, once the change is
// saved: a mail that cannot be built or queued is logged, never an error.
func (i *Instance) notify(
	ctx context.Context,
	user types.IDV7,
	what string,
	build func(usr users.User) (*mailing.Message, error),
) {
	if !i.mailing.Enabled(ctx) {
		return
	}
	usr, err := i.users.Get(ctx, user)
	if err == nil {
		var msg *mailing.Message
		if msg, err = build(usr); err == nil {
			_, err = i.mailing.NewMail(ctx, msg)
		}
	}
	if err != nil {
		i.logger.Warn("failed to send the second factor mail", zap.String("change", what), zap.Error(err))
	}
}
