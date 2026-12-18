package realtime_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	rtMocks "busypeople.tech/server/testhelpers/mocks/internals/realtime"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

const prefix = "test:realtime"

type mocks struct {
	broker     *rtMocks.Broker
	pubsub     *rtMocks.PubSub
	read       pgxmock.PgxConnIface
	write      pgxmock.PgxConnIface
	redis      *rtMocks.Redis
	relayed    chan *redis.Message
	workspaces *rtMocks.Workspaces
}

func getInstance(t testing.TB) (*realtime.Instance, *mocks) {
	t.Helper()
	dbDriver, read, write := testhelpers.GetTestDB(t)
	m := &mocks{
		broker:     rtMocks.NewBroker(t),
		pubsub:     rtMocks.NewPubSub(t),
		read:       read,
		write:      write,
		redis:      rtMocks.NewRedis(t),
		relayed:    make(chan *redis.Message, 1),
		workspaces: rtMocks.NewWorkspaces(t),
	}
	m.broker.On("UnregisterHandler", mock.Anything, mock.Anything, mock.Anything).Return().Maybe()
	m.pubsub.On("Channel").Return((<-chan *redis.Message)(m.relayed)).Maybe()
	m.pubsub.On("Subscribe", mock.Anything, mock.Anything).Return(nil).Maybe()
	m.pubsub.On("Unsubscribe", mock.Anything, mock.Anything).Return(nil).Maybe()
	m.pubsub.On("Close").Return(nil).Maybe()
	i := realtime.New(m.broker, m.workspaces, dbDriver, m.redis, m.pubsub, prefix, zap.NewNop())
	t.Cleanup(i.Stop)
	return i, m
}

func workspaceMock(t testing.TB, id types.IDV7) *wsMocks.Workspace {
	t.Helper()
	w := wsMocks.NewWorkspace(t)
	w.On("ID").Return(id).Maybe()
	return w
}
