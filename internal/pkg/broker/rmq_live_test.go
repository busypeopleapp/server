package broker_test

import (
	"context"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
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

// Test_RabbitMQ_Live_outage cuts the connection to a real RabbitMQ, named by
// BP_TEST_RABBIT_URL, for longer than the retries of the outbox allow, while
// messages keep coming, then brings it back: the handlers get every message,
// published before, during and after the outage. The outbox is a copy of the
// one of BP_TEST_DATABASE_URL, in a schema of its own dropped at the end.
// RabbitMQ must be a throwaway one: the test consumes the shared queues.
// BP_TEST_OUTAGE sets how long the outage lasts; the shared queues expire
// after 60 s.
func Test_RabbitMQ_Live_outage(t *testing.T) {
	rabbitURL, dbURL := os.Getenv("BP_TEST_RABBIT_URL"), os.Getenv(testhelpers.RealDBEnv)
	if rabbitURL == "" || dbURL == "" {
		t.Skipf("BP_TEST_RABBIT_URL or %s is not set: RabbitMQ is not tested live", testhelpers.RealDBEnv)
	}
	outage := 4 * time.Second
	if v := os.Getenv("BP_TEST_OUTAGE"); v != "" {
		var err error
		outage, err = time.ParseDuration(v)
		require.NoError(t, err)
	}
	pool := liveOutbox(t, dbURL)
	upstream, err := url.Parse(rabbitURL)
	require.NoError(t, err)
	proxy := newCutProxy(t, upstream.Host)
	upstream.Host = proxy.addr
	t.Setenv("RABBIT_SERVERS", upstream.String())

	var i *broker.Instance
	app := fxtest.New(t,
		broker.Module,
		fx.Provide(func() db.Handler { return db.NewDB(pool, pool) }, zap.NewNop,
			func() broker.HealthSettings { return nil }),
		fx.Populate(&i),
	)
	received := &sync.Map{}
	for _, channel := range []broker.Channel{broker.ChannelNormal, broker.ChannelSettings, broker.ChannelChat} {
		require.NoError(t, i.RegisterHandler("test", channel, messages.TypeUserLogin,
			func(_ context.Context, _ pgx.Tx, env *messages.Envelope) error {
				received.Store(env.ID, true)
				return nil
			}))
	}
	app.RequireStart()
	defer app.RequireStop()
	workspace := types.NewIDV7Random().String()
	require.NoError(t, i.Subscribe(t.Context(), broker.ChannelChat, workspace))
	var ids []types.IDV7
	publish := func() {
		for channel, options := range map[broker.Channel][]broker.PublishOption{
			broker.ChannelNormal:   nil,
			broker.ChannelSettings: nil,
			broker.ChannelChat:     {broker.WithRoutingKey(workspace)},
		} {
			id, errPublish := i.Publish(t.Context(), channel, messages.NewUserLogin(types.NewIDV7Random()), options...)
			require.NoError(t, errPublish)
			ids = append(ids, id)
		}
	}
	missing := func() int {
		n := 0
		for _, id := range ids {
			if _, ok := received.Load(id); !ok {
				n++
			}
		}
		return n
	}
	publish()
	require.Eventually(t, func() bool { return missing() == 0 }, 5*time.Second, 10*time.Millisecond)

	proxy.cut()
	for start := time.Now(); time.Since(start) < outage; time.Sleep(200 * time.Millisecond) {
		publish()
	}
	var fatal int
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT COUNT(1) FROM outbox WHERE fatal`).Scan(&fatal))
	assert.Zero(t, fatal, "an outage gives up on no message, out of %d", len(ids))

	proxy.restore()
	restored := time.Now()
	// The driver waits 45 s at most between two attempts to connect.
	assert.Eventually(t, func() bool { return missing() == 0 }, min(75*time.Second, 2*outage+15*time.Second),
		50*time.Millisecond)
	var unsent int
	require.NoError(t, pool.QueryRow(t.Context(),
		`SELECT COUNT(1) FROM outbox WHERE published_at IS NULL`).Scan(&unsent))
	assert.Zero(t, unsent, "every message is sent")
	publish()
	assert.Eventually(t, func() bool { return missing() == 0 }, 5*time.Second, 10*time.Millisecond)
	t.Logf("%d messages, %d not received %s after the outage", len(ids), missing(), time.Since(restored))
}

// Test_RabbitMQ_Live_refused sends a message over RabbitMQ's size limit: it
// is refused, and the next one still leaves.
func Test_RabbitMQ_Live_refused(t *testing.T) {
	rabbitURL, dbURL := os.Getenv("BP_TEST_RABBIT_URL"), os.Getenv(testhelpers.RealDBEnv)
	if rabbitURL == "" || dbURL == "" {
		t.Skipf("BP_TEST_RABBIT_URL or %s is not set: RabbitMQ is not tested live", testhelpers.RealDBEnv)
	}
	pool := liveOutbox(t, dbURL)
	t.Setenv("RABBIT_SERVERS", rabbitURL)
	t.Setenv("BROKER_OUTBOX_MAX_RETRY", "0")
	var i *broker.Instance
	app := fxtest.New(t,
		broker.Module,
		fx.Provide(func() db.Handler { return db.NewDB(pool, pool) }, zap.NewNop,
			func() broker.HealthSettings { return nil }),
		fx.Populate(&i),
	)
	app.RequireStart()
	defer app.RequireStop()

	bad := envelope(broker.ChannelNormal, "", 0)
	bad.Data = []byte(`"` + strings.Repeat("x", 17<<20) + `"`)
	require.NoError(t, i.SaveToOutbox(t.Context(), bad, 0))
	good := envelope(broker.ChannelNormal, "", 0)
	good.Data = []byte(`{}`)
	require.NoError(t, i.SaveToOutbox(t.Context(), good, 1))
	require.Eventually(t, func() bool {
		var fatal, sent bool
		err := pool.QueryRow(t.Context(), `SELECT
			(SELECT fatal FROM outbox WHERE id = $1), (SELECT published_at IS NOT NULL FROM outbox WHERE id = $2)`,
			bad.ID, good.ID).Scan(&fatal, &sent)
		return err == nil && fatal && sent
	}, 20*time.Second, 100*time.Millisecond)
}

// liveOutbox is a pool on an empty copy of the outbox, in its own schema.
func liveOutbox(t *testing.T, dbURL string) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	schema := "outbox_test_" + strings.ReplaceAll(types.NewIDV7Random().String(), "-", "")
	cfg, err := pgxpool.ParseConfig(dbURL)
	require.NoError(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, errDrop := pool.Exec(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
		assert.NoError(t, errDrop)
		pool.Close()
	})
	_, err = pool.Exec(ctx, "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, "CREATE TABLE "+schema+".outbox (LIKE public.outbox INCLUDING ALL)")
	require.NoError(t, err)
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	testhelpers.RunMigration(t, tx, "20261228092508_add_retry_at_to_outbox.sql")
	require.NoError(t, tx.Commit(ctx))
	return pool
}

// cutProxy forwards TCP connections to a server, until they are cut.
type cutProxy struct {
	addr     string
	upstream string
	mtx      sync.Mutex
	down     bool
	conns    []net.Conn
}

func newCutProxy(t *testing.T, upstream string) *cutProxy {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	p := &cutProxy{addr: listener.Addr().String(), upstream: upstream}
	t.Cleanup(func() {
		_ = listener.Close()
		p.cut()
	})
	go func() {
		for {
			client, errAccept := listener.Accept()
			if errAccept != nil {
				return
			}
			p.forward(client)
		}
	}()
	return p
}

// cut closes the connections and refuses new ones.
func (p *cutProxy) cut() {
	p.mtx.Lock()
	defer p.mtx.Unlock()
	p.down = true
	for _, conn := range p.conns {
		_ = conn.Close()
	}
	p.conns = nil
}

func (p *cutProxy) restore() {
	p.mtx.Lock()
	defer p.mtx.Unlock()
	p.down = false
}

func (p *cutProxy) forward(client net.Conn) {
	p.mtx.Lock()
	defer p.mtx.Unlock()
	if p.down {
		_ = client.Close()
		return
	}
	server, err := (&net.Dialer{Timeout: 5 * time.Second}).Dial("tcp", p.upstream)
	if err != nil {
		_ = client.Close()
		return
	}
	p.conns = append(p.conns, client, server)
	pipe := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		_ = dst.Close()
	}
	go pipe(server, client)
	go pipe(client, server)
}
