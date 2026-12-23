package changes_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/realtime/changes"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	changesMocks "busypeople.tech/server/testhelpers/mocks/internals/realtime/changes"
)

type mocks struct {
	settings *changesMocks.Settings
	write    pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*changes.Instance, mocks) {
	t.Helper()
	dbDriver, _, write := testhelpers.GetTestDB(t)
	m := mocks{settings: changesMocks.NewSettings(t), write: write}
	return changes.New(changesMocks.NewBroker(t), changesMocks.NewRealtime(t), m.settings, dbDriver, zap.NewNop()), m
}

func envelope(t testing.TB, channel broker.Channel, msg messages.Message) *messages.Envelope {
	t.Helper()
	env, err := messages.NewEnvelope(channel.String(), msg, types.NullIDV7{})
	require.NoError(t, err)
	return env
}
