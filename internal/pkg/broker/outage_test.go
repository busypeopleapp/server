package broker_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Azure/go-amqp"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// errUnavailable is what the drivers' senders return when the broker is
// unavailable.
var errUnavailable = fmt.Errorf("%w: %w", broker.ErrPublish, broker.ErrUnavailable)

// outageMaxRetries is the default of BROKER_OUTBOX_MAX_RETRY.
const outageMaxRetries = 3

func TestBroker_ProcessOutbox_outage(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		// noticed is whether the driver knows it is disconnected.
		noticed bool
	}{
		"the driver knows it is disconnected":           {noticed: true},
		"the driver has not noticed it is disconnected": {noticed: false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			i, store, driver := startWithFakes(t)

			driver.down.Store(true)
			driver.connected.Store(!tt.noticed)
			var ids []types.IDV7
			// Each new message wakes the processor, on each channel.
			for range 5 * (outageMaxRetries + 1) {
				ids = append(ids,
					save(t, i, broker.ChannelNormal),
					save(t, i, broker.ChannelHigh),
				)
				i.ProcessOutbox(t.Context(), 500, outageMaxRetries)
			}
			assert.Empty(t, driver.sentIDs())
			for _, id := range ids {
				row := store.row(id)
				assert.False(t, row.Fatal, "an outage gives up on no message")
				assert.Zero(t, row.Retries, "an outage uses up no attempt")
			}

			driver.down.Store(false)
			driver.connected.Store(true)
			i.ProcessOutbox(t.Context(), 500, outageMaxRetries)
			assert.ElementsMatch(t, ids, driver.sentIDs(), "every message leaves, once")
		})
	}
}

func TestBroker_ProcessOutbox_outageInBatch(t *testing.T) {
	t.Parallel()
	i, store, driver := startWithFakes(t)
	first, second, third := save(t, i, broker.ChannelNormal), save(t, i, broker.ChannelNormal),
		save(t, i, broker.ChannelNormal)
	driver.onSend = func(id types.IDV7) error {
		if id == first {
			return nil
		}
		driver.connected.Store(false)
		return errUnavailable
	}
	i.ProcessOutbox(t.Context(), 500, outageMaxRetries)
	assert.True(t, store.row(first).PublishedAt.Valid, "what was sent before is not sent again")
	assert.Equal(t, 2, driver.attempts(), "the rest of the batch is not tried")
	for _, id := range []types.IDV7{second, third} {
		assert.False(t, store.row(id).Fatal)
		assert.Zero(t, store.row(id).Retries)
	}
}

// One channel that cannot be sent to does not hold back the others.
func TestBroker_ProcessOutbox_channelUnavailable(t *testing.T) {
	t.Parallel()
	i, store, driver := startWithFakes(t)
	stuck := []types.IDV7{save(t, i, broker.ChannelHigh), save(t, i, broker.ChannelHigh)}
	other := save(t, i, broker.ChannelNormal)
	driver.onSend = func(id types.IDV7) error {
		if slices.Contains(stuck, id) {
			return errUnavailable
		}
		return nil
	}
	i.ProcessOutbox(t.Context(), 500, outageMaxRetries)
	assert.True(t, store.row(other).PublishedAt.Valid)
	assert.Equal(t, 2, driver.attempts(), "the stuck channel is tried once")
	assert.Zero(t, store.row(stuck[0]).Retries)
}

func TestBroker_ProcessOutbox_refused(t *testing.T) {
	t.Parallel()
	i, store, driver := startWithFakes(t)
	bad := save(t, i, broker.ChannelHigh)
	driver.onSend = func(id types.IDV7) error {
		if id == bad {
			return broker.ErrPublish
		}
		return nil
	}

	for attempt := range outageMaxRetries + 1 {
		assert.False(t, store.row(bad).Fatal)
		// New messages wake the processor, and leave.
		for range 5 {
			good := save(t, i, broker.ChannelHigh)
			i.ProcessOutbox(t.Context(), 500, outageMaxRetries)
			assert.True(t, store.row(good).PublishedAt.Valid, "a refused message does not hold back the others")
		}
		if attempt < outageMaxRetries {
			assert.EqualValues(t, attempt+1, store.row(bad).Retries, "a burst of messages uses up one attempt only")
			store.waitedRetry(bad)
		}
	}
	assert.True(t, store.row(bad).Fatal, "the broker kept refusing it")
	assert.Equal(t, []float64{10, 20, 40}, store.retryDelays())
}

func TestBroker_Flush_outage(t *testing.T) {
	t.Parallel()
	i, store, driver := startWithFakes(t)
	id := save(t, i, broker.ChannelNormal)

	driver.connected.Store(false)
	i.Flush(t.Context(), id)
	assert.Zero(t, driver.attempts(), "nothing is tried while disconnected")

	driver.connected.Store(true)
	driver.down.Store(true)
	other := save(t, i, broker.ChannelNormal)
	i.Flush(t.Context(), id, other)
	assert.Equal(t, 1, driver.attempts(), "the first failure leaves the rest to the processor")
	assert.Zero(t, store.row(id).Retries)
}

// The messages leave when the connection is back, not at the next tick.
func TestBroker_reconnectWakes(t *testing.T) {
	t.Parallel()
	i, _, driver := startWithFakes(t)
	driver.connected.Store(false)
	id := save(t, i, broker.ChannelNormal)
	driver.connected.Store(true)
	(*driver.onReconnect.Load())()
	require.Eventually(t, func() bool { return slices.Contains(driver.sentIDs(), id) },
		5*time.Second, 5*time.Millisecond)
}

func TestRabbitSendError(t *testing.T) {
	t.Parallel()
	refusal := &amqp.Error{Condition: amqp.ErrCondMessageSizeExceeded}
	tests := map[string]struct {
		err         error
		closed      bool
		unavailable bool
	}{
		"connection lost": {err: &amqp.ConnError{}, unavailable: true},
		"session closed":  {err: &amqp.SessionError{}, unavailable: true},
		"link closed":     {err: &amqp.LinkError{}, unavailable: true},
		"broker stopping": {
			err:         &amqp.ConnError{RemoteErr: &amqp.Error{Condition: amqp.ErrCondConnectionForced}},
			unavailable: true,
		},
		"interrupted": {err: context.Canceled, unavailable: true},
		"timeout":     {err: context.DeadlineExceeded, unavailable: true},
		"no credit before the timeout": {
			err:         &amqp.Error{Condition: amqp.ErrCondTransferLimitExceeded},
			unavailable: true,
		},
		"unknown, connection closed":          {err: assert.AnError, closed: true, unavailable: true},
		"unknown, connection open":            {err: assert.AnError},
		"message refused":                     {err: refusal},
		"link closed because of the message":  {err: &amqp.LinkError{RemoteErr: refusal}},
		"refused, then the connection closed": {err: refusal, closed: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := broker.RabbitSendError(tt.err, !tt.closed)
			require.ErrorIs(t, err, broker.ErrPublish)
			assert.Equal(t, tt.unavailable, errors.Is(err, broker.ErrUnavailable))
		})
	}
}

// startWithFakes starts a broker on a fake driver and an in-memory outbox.
// Its ticker is too slow to matter: the tests run the processor.
func startWithFakes(t *testing.T) (*broker.Instance, *fakeOutbox, *fakeDriver) {
	t.Helper()
	store := &fakeOutbox{}
	driver := &fakeDriver{}
	driver.connected.Store(true)
	i := broker.New(db.NewDB(store, store), zap.NewNop())
	require.NoError(t, i.Start(t.Context(), driver, broker.Config{
		OutboxFrequency: 60, OutboxCount: 500, OutboxMaxRetry: outageMaxRetries,
	}))
	t.Cleanup(func() { i.Stop(context.Background()) })
	return i, store, driver
}

func save(t *testing.T, i *broker.Instance, channel broker.Channel) types.IDV7 {
	t.Helper()
	id, err := i.Publish(t.Context(), channel, messages.NewUserLogin(types.NewIDV7Random()))
	require.NoError(t, err)
	return id
}

// fakeDriver is a driver whose connection the tests cut.
type fakeDriver struct {
	// connected is what the driver says, down what its sends meet.
	connected   atomic.Bool
	down        atomic.Bool
	onReconnect atomic.Pointer[func()]
	// onSend decides the outcome of a send, when set.
	onSend func(id types.IDV7) error

	mtx   sync.Mutex
	tried int
	sent  []types.IDV7
}

func (d *fakeDriver) Stop(context.Context)                                 {}
func (d *fakeDriver) Connected() bool                                      { return d.connected.Load() }
func (d *fakeDriver) OnReconnect(fn func())                                { d.onReconnect.Store(&fn) }
func (d *fakeDriver) Bind(context.Context, broker.Channel, string) error   { return nil }
func (d *fakeDriver) Unbind(context.Context, broker.Channel, string) error { return nil }
func (d *fakeDriver) MakeSender(context.Context, broker.Channel) (broker.Sender, error) {
	return d, nil
}

func (d *fakeDriver) MakeReceiver(context.Context, broker.Channel) (chan broker.Incoming, error) {
	return make(chan broker.Incoming), nil
}

func (d *fakeDriver) Send(_ context.Context, env *messages.Envelope) error {
	d.mtx.Lock()
	defer d.mtx.Unlock()
	d.tried++
	if d.down.Load() {
		return errUnavailable
	}
	if d.onSend != nil {
		if err := d.onSend(env.ID); err != nil {
			return err
		}
	}
	d.sent = append(d.sent, env.ID)
	return nil
}

func (d *fakeDriver) sentIDs() []types.IDV7 {
	d.mtx.Lock()
	defer d.mtx.Unlock()
	return slices.Clone(d.sent)
}

func (d *fakeDriver) attempts() int {
	d.mtx.Lock()
	defer d.mtx.Unlock()
	return d.tried
}

// fakeOutbox is a database connection that holds an outbox in memory and
// answers its queries, matched by name. It has no transaction: what is
// written stays.
type fakeOutbox struct {
	mtx    sync.Mutex
	rows   []*repository.Outbox
	delays []float64
}

func (o *fakeOutbox) Begin(context.Context) (pgx.Tx, error) { return fakeTx{fakeOutbox: o}, nil }

func (o *fakeOutbox) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	o.mtx.Lock()
	defer o.mtx.Unlock()
	switch queryName(sql) {
	case "NotifyOutbox":
	case "UpdateOutboxPublished":
		o.find(args[0]).PublishedAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
	case "UpdateOutboxFatal":
		o.find(args[0]).Fatal = true
	case "UpdateOutboxRetry":
		delay, _ := args[0].(float64)
		row := o.find(args[1])
		row.Retries++
		row.RetryAt = pgtype.Timestamptz{Time: time.Now().Add(time.Duration(delay) * time.Second), Valid: true}
		o.delays = append(o.delays, delay)
	default:
		return pgconn.CommandTag{}, fmt.Errorf("unexpected statement: %s", sql)
	}
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

func (o *fakeOutbox) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	o.mtx.Lock()
	defer o.mtx.Unlock()
	var match func(row *repository.Outbox) bool
	switch queryName(sql) {
	case "SelectOutboxToSend":
		match = func(row *repository.Outbox) bool {
			return !row.RetryAt.Valid || !row.RetryAt.Time.After(time.Now())
		}
	case "SelectOutboxByIDsToSend":
		ids, _ := args[0].([]types.IDV7)
		match = func(row *repository.Outbox) bool { return slices.Contains(ids, row.ID) }
	default:
		return nil, fmt.Errorf("unexpected query: %s", sql)
	}
	res := &fakeRows{}
	for _, row := range o.rows {
		if !row.PublishedAt.Valid && !row.Fatal && match(row) {
			res.rows = append(res.rows, *row)
		}
	}
	slices.SortStableFunc(res.rows, func(a, b repository.Outbox) int {
		return cmp.Or(cmp.Compare(a.Priority, b.Priority), cmp.Compare(a.Retries, b.Retries),
			a.CreatedAt.Compare(b.CreatedAt))
	})
	return res, nil
}

func (o *fakeOutbox) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	o.mtx.Lock()
	defer o.mtx.Unlock()
	if queryName(sql) != "InsertOutbox" {
		panic("unexpected query: " + sql)
	}
	row := &repository.Outbox{}
	row.ID, _ = args[0].(types.IDV7)
	row.CreatedAt, _ = args[1].(time.Time)
	row.Channel, _ = args[2].(string)
	row.Priority, _ = args[3].(uint8)
	row.Type, _ = args[4].(string)
	row.Data, _ = args[5].([]byte)
	o.rows = append(o.rows, row)
	return &fakeRows{rows: []repository.Outbox{*row}, next: 1}
}

// row is the current state of a message.
func (o *fakeOutbox) row(id types.IDV7) repository.Outbox {
	o.mtx.Lock()
	defer o.mtx.Unlock()
	return *o.find(id)
}

// waitedRetry makes the delay before the next attempt of a message pass.
func (o *fakeOutbox) waitedRetry(id types.IDV7) {
	o.mtx.Lock()
	defer o.mtx.Unlock()
	o.find(id).RetryAt.Time = time.Now().Add(-time.Second)
}

func (o *fakeOutbox) retryDelays() []float64 {
	o.mtx.Lock()
	defer o.mtx.Unlock()
	return slices.Clone(o.delays)
}

func (o *fakeOutbox) find(id any) *repository.Outbox {
	for _, row := range o.rows {
		if row.ID == id {
			return row
		}
	}
	panic(fmt.Sprintf("no message %v", id))
}

// queryName is the sqlc name of a query.
func queryName(sql string) string {
	_, name, _ := strings.Cut(sql, "-- name: ")
	name, _, _ = strings.Cut(name, " ")
	return name
}

type fakeTx struct {
	pgx.Tx
	*fakeOutbox
}

func (t fakeTx) Begin(ctx context.Context) (pgx.Tx, error) { return t.fakeOutbox.Begin(ctx) }
func (t fakeTx) Commit(context.Context) error              { return nil }
func (t fakeTx) Rollback(context.Context) error            { return nil }

func (t fakeTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return t.fakeOutbox.Exec(ctx, sql, args...)
}

func (t fakeTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return t.fakeOutbox.Query(ctx, sql, args...)
}

func (t fakeTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return t.fakeOutbox.QueryRow(ctx, sql, args...)
}

// fakeRows are rows of the outbox; next is the one after the current one.
type fakeRows struct {
	pgx.Rows

	rows []repository.Outbox
	next int
}

func (r *fakeRows) Close()     {}
func (r *fakeRows) Err() error { return nil }

func (r *fakeRows) Next() bool {
	r.next++
	return r.next <= len(r.rows)
}

func (r *fakeRows) Scan(dest ...any) error {
	row := r.rows[r.next-1]
	values := []any{
		row.ID, row.CreatedAt, row.PublishedAt, row.Channel, row.Priority, row.Type,
		row.CorrelationID, row.Data, row.Retries, row.Fatal, row.RoutingKey, row.RetryAt,
	}
	if len(dest) != len(values) {
		return fmt.Errorf("%d columns scanned, not %d", len(dest), len(values))
	}
	for i, value := range values {
		if err := assign(dest[i], value); err != nil {
			return err
		}
	}
	return nil
}

func assign(dest, value any) error {
	switch d := dest.(type) {
	case *types.IDV7:
		*d, _ = value.(types.IDV7)
	case *types.NullIDV7:
		*d, _ = value.(types.NullIDV7)
	case *time.Time:
		*d, _ = value.(time.Time)
	case *pgtype.Timestamptz:
		*d, _ = value.(pgtype.Timestamptz)
	case *pgtype.Text:
		*d, _ = value.(pgtype.Text)
	case *string:
		*d, _ = value.(string)
	case *uint8:
		*d, _ = value.(uint8)
	case *bool:
		*d, _ = value.(bool)
	case *[]byte:
		*d, _ = value.([]byte)
	default:
		return fmt.Errorf("unexpected destination %T", dest)
	}
	return nil
}
