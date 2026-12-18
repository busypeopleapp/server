package settings_test

import (
	"context"
	"maps"
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	"busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	settingsMocks "busypeople.tech/server/testhelpers/mocks/internals/settings"
)

const testCategory settings.Key = "test"

func init() {
	if err := settings.RegisterCategory(settings.CategoryRegisterParams{
		Key:   testCategory,
		Title: "Test category",
	}); err != nil {
		panic(err)
	}
}

type mocks struct {
	adminLogs *settingsMocks.AdminLogs
	broker    *settingsMocks.Broker
	read      pgxmock.PgxConnIface
	store     *cachestore.Storer
	write     pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*settings.Instance, *mocks) {
	t.Helper()

	adminLogsMock := settingsMocks.NewAdminLogs(t)
	brokerMock := settingsMocks.NewBroker(t)
	dbDriver, readMock, writeMock := testhelpers.GetTestDB(t)
	store := cachestore.NewStorer(t)

	t.Cleanup(func() {
		store.AssertExpectations(t)
		brokerMock.AssertExpectations(t)
		adminLogsMock.AssertExpectations(t)
	})

	instance := settings.New(
		adminLogsMock,
		brokerMock,
		settings.SensitiveKey([]byte("12345678901234567890123456789012")), // 32 bytes key for tests
		dbDriver,
		store,
		zap.NewNop(),
	)

	return instance, &mocks{
		adminLogs: adminLogsMock,
		broker:    brokerMock,
		read:      readMock,
		store:     store,
		write:     writeMock,
	}
}

func expectBrokerSet(ctx context.Context, t testing.TB, m *mocks, key settings.Key) {
	t.Helper()

	m.broker.On("Publish",
		ctx,
		broker.ChannelSettings,
		mock.MatchedBy(func(msg *messages.SettingUpdated) bool {
			// The full key: what consumers filter on.
			return msg.Key == string(testCategory)+"."+string(key)
		}),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

// expectAdminLogSet matches an admin log entry whose Admin field equals the
// expected value (nil for system-initiated). The remaining fields are checked
// for the Update/Setting/key triplet.
func expectAdminLogSet(
	ctx context.Context,
	t testing.TB,
	m *mocks,
	key settings.Key,
	expectedAdmin *types.IDV7,
	metadata ...map[string]string,
) {
	t.Helper()

	m.adminLogs.On("Create",
		ctx,
		mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			if p.Action != repository.AdminLogActionUpdate ||
				p.SubjectType != repository.AdminLogSubjectTypeSetting ||
				p.SubjectID != string(testCategory)+"."+string(key) {
				return false
			}
			if len(metadata) > 0 && !maps.Equal(p.Metadata, metadata[0]) {
				return false
			}
			if expectedAdmin == nil {
				return p.Admin == nil
			}
			return p.Admin != nil && *p.Admin == *expectedAdmin
		}),
		mock.Anything,
	).Return(nil, nil).Once()
}

func expectCacheInvalidate(ctx context.Context, t testing.TB, m *mocks, key settings.Key) {
	t.Helper()

	m.store.On("Delete", ctx, "settings:test."+string(key)).Return().Times(1)
	m.store.On("Delete", ctx, "settings:publics").Return().Times(1)
}
