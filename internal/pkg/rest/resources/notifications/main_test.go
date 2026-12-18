package notifications_test

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/resources/notifications"
	notificationsMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/notifications"
)

func getInstance(t testing.TB) (*notifications.Resources, *notificationsMocks.Notifications) {
	t.Helper()
	m := notificationsMocks.NewNotifications(t)
	mailing := notificationsMocks.NewMailing(t)
	mailing.On("Enabled", mock.Anything).Return(true).Maybe()
	return notifications.New(m, mailing, zap.NewNop()), m
}

// getInstanceWithoutMailing returns the resource of an instance sending no
// emails.
func getInstanceWithoutMailing(t testing.TB) *notifications.Resources {
	t.Helper()
	mailing := notificationsMocks.NewMailing(t)
	mailing.On("Enabled", mock.Anything).Return(false).Once()
	return notifications.New(notificationsMocks.NewNotifications(t), mailing, zap.NewNop())
}
