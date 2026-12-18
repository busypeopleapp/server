package broker_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/testhelpers"
	brokerMocks "busypeople.tech/server/testhelpers/mocks/internals/broker"
)

type mocks struct {
	read     pgxmock.PgxConnIface
	write    pgxmock.PgxConnIface
	incoming *brokerMocks.Incoming
	sender   *brokerMocks.Sender
}

func getTestInstance(t testing.TB) (*broker.Instance, *mocks) {
	t.Helper()

	dbDriver, readMock, writeMock := testhelpers.GetTestDB(t)
	incoming := brokerMocks.NewIncoming(t)
	sender := brokerMocks.NewSender(t)

	t.Cleanup(func() {
		incoming.AssertExpectations(t)
		sender.AssertExpectations(t)
	})

	i := broker.New(
		dbDriver,
		zap.NewNop(),
	)

	require.NoError(t, i.RegisterSender(broker.ChannelNormal, sender))

	return i, &mocks{
		read:     readMock,
		write:    writeMock,
		incoming: incoming,
		sender:   sender,
	}
}
