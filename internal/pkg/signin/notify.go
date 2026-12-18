package signin

import (
	"context"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// notifyLinked tells a user by mail that an identity at provider was
// linked to their account.
func (i *Instance) notifyLinked(ctx context.Context, usr users.User, workspace types.NullIDV7, provider string) {
	i.notify(ctx, "linked", func() (*mailing.Message, error) {
		return mails.SignInMethodLinked(ctx, usr, workspace, i.methodLabel(ctx, provider))
	})
}

// notify queues a mail about the account's sign-in methods, once the
// change is saved: a mail that cannot be built or queued is logged, never
// an error.
func (i *Instance) notify(ctx context.Context, what string, build func() (*mailing.Message, error)) {
	if !i.mailing.Enabled(ctx) {
		return
	}
	msg, err := build()
	if err == nil {
		_, err = i.mailing.NewMail(ctx, msg)
	}
	if err != nil {
		i.logger.Warn("failed to send the sign-in method mail", zap.String("change", what), zap.Error(err))
	}
}

// methodLabel is the name of a sign-in method in a mail: the provider's or
// the connection's, else the method itself.
func (i *Instance) methodLabel(ctx context.Context, method string) string {
	if name, ok := i.MethodName(ctx, method); ok {
		return name
	}
	return method
}
