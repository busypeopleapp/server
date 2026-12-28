package broker_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestOutboxOnly(t *testing.T) {
	// Nothing listens there: connecting would fail the start.
	t.Setenv("RABBIT_SERVERS", "amqp://127.0.0.1:1")
	dbDriver, _, write := testhelpers.GetTestDB(t)
	var i *broker.Instance
	app := fxtest.New(t,
		broker.Module,
		fx.Provide(func() db.Handler { return dbDriver }, zap.NewNop),
		broker.OutboxOnly(),
		fx.Populate(&i),
	)
	app.RequireStart()
	defer app.RequireStop()

	// A message is saved for a server to send, not sent nor lost.
	id := types.NewIDV7Random()
	args := make([]any, 8)
	for j := range args {
		args[j] = pgxmock.AnyArg()
	}
	write.ExpectQuery("-- name: InsertOutbox").WithArgs(args...).WillReturnRows(pgxmock.NewRows(outboxColumns).
		AddRow(id, time.Now(), nil, broker.ChannelNormal.String(), uint8(10), messages.TypeUserLogin.String(),
			types.NullIDV7{}, []byte("{}"), uint8(0), false, pgtype.Text{}, pgtype.Timestamptz{}))
	write.ExpectExec("-- name: NotifyOutbox").WillReturnResult(pgxmock.NewResult("SELECT", 1))
	_, err := i.Publish(t.Context(), broker.ChannelNormal, messages.NewUserLogin(types.NewIDV7Random()))
	require.NoError(t, err)
	assert.NoError(t, write.ExpectationsWereMet())
}
