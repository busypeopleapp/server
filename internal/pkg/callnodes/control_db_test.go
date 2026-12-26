package callnodes_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/timeout"
	callnodesResource "busypeople.tech/server/internal/pkg/rest/resources/callnodes"
	"busypeople.tech/server/pkg/types"
)

// patience is how long a test waits for what must happen.
const patience = 5 * time.Second

// control is the API's end on a real database. Its transaction serves one
// goroutine at a time: tests read it only once the node's last message was
// acknowledged.
type control struct {
	*callnodes.Control

	t     *testing.T
	nodes *callnodes.Instance
	tx    pgx.Tx

	mu         sync.Mutex
	handlers   map[messages.Type]broker.MessageHandler
	published  []messages.Message
	subscribed map[string]int
}

func newControl(t *testing.T, turnSecret string) *control {
	t.Helper()
	nodes, m, tx := getSQLInstance(t)
	clearNodes(t, tx)
	anyLog(m)
	c := &control{
		t: t, nodes: nodes, tx: tx,
		handlers: map[messages.Type]broker.MessageHandler{}, subscribed: map[string]int{},
	}
	m.settings.On("GetString", mock.Anything, callnodes.TURNSecretCategory, callnodes.TURNSecretKey, true).
		Return(turnSecret, nil).Maybe()
	m.settings.On("GetString", mock.Anything, callnodes.TURNSecretCategory, callnodes.ICEURLsKey, true).
		Return("stun:stun.example.test, turn:turn.example.test", nil).Maybe()
	m.settings.On("GetString", mock.Anything, mock.Anything, mock.Anything, true).Return("", nil).Maybe()
	m.settings.On("GetBool", mock.Anything, mock.Anything, mock.Anything, true).Return(true, nil).Maybe()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			kind, _ := args.Get(2).(messages.Type)
			run, _ := args.Get(3).(broker.MessageHandler)
			c.handlers[kind] = run
		}).Return(nil)
	m.broker.On("UnregisterHandler", mock.Anything, mock.Anything, mock.Anything).Return()
	m.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.Anything).
		Run(func(args mock.Arguments) {
			msg, _ := args.Get(2).(messages.Message)
			c.mu.Lock()
			defer c.mu.Unlock()
			c.published = append(c.published, msg)
		}).Return(types.NewIDV7Random(), nil).Maybe()
	subscribe := func(by int) func(mock.Arguments) {
		return func(args mock.Arguments) {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.subscribed[args.String(2)] += by
		}
	}
	m.broker.On("Subscribe", mock.Anything, broker.ChannelChat, mock.Anything).Run(subscribe(1)).Return(nil).Maybe()
	m.broker.On("Unsubscribe", mock.Anything, broker.ChannelChat, mock.Anything).Run(subscribe(-1)).Return(nil).Maybe()

	require.NoError(t, nodes.MaintainKeysOnce(t.Context()))
	c.Control = callnodes.NewControl(nodes, callnodes.ControlTimings{
		Hello: patience, Recheck: 10 * time.Millisecond, Refresh: time.Hour,
	})
	require.NoError(t, c.Start())
	t.Cleanup(func() { c.Stop(t.Context()) })
	return c
}

// sfu registers an SFU, and gives it with its key.
func (c *control) sfu(name string) (*callnodes.Node, string) {
	c.t.Helper()
	n, key, err := c.nodes.Create(c.t.Context(), callnodes.CreateParams{
		Kind: repository.CallNodeKindSfu, Name: name, URL: "wss://sfu.example.test/", Capacity: 100,
	})
	require.NoError(c.t, err)
	return n, key
}

// broadcast is a message of the broker, as every API instance gets it.
func (c *control) broadcast(m messages.Message) {
	c.t.Helper()
	env, err := messages.NewEnvelope("test", m, types.NullIDV7{})
	require.NoError(c.t, err)
	require.NoError(c.t, c.handlers[m.GetType()](c.t.Context(), nil, env))
}

func (c *control) events() []messages.Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	events := c.published
	c.published = nil
	return events
}

func (c *control) subscriptions(workspace types.IDV7) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.subscribed[workspace.String()]
}

// peer is a node connected to the API.
type peer struct {
	t     *testing.T
	conn  callcontrol.Conn
	ended chan struct{}
	// other are the messages read while waiting for an acknowledgment.
	other []callcontrol.Message
}

func (c *control) connect(node *callnodes.Node, key string) *peer {
	mine, theirs := callcontrol.Pipe()
	p := &peer{t: c.t, conn: mine, ended: make(chan struct{})}
	var keyHash []byte
	if key != "" {
		keyHash = hash(key)
	}
	go func() {
		defer close(p.ended)
		c.Serve(theirs, node.ID, keyHash)
	}()
	c.t.Cleanup(p.leave)
	return p
}

// greet connects a node, and gives the answer to its hello.
func (c *control) greet(node *callnodes.Node, key string, hello callcontrol.Hello) (*peer, callcontrol.Welcome) {
	c.t.Helper()
	if hello.BootID.Zero() {
		hello.BootID = types.NewIDV7Random()
	}
	p := c.connect(node, key)
	p.tell(callcontrol.TypeHello, hello)
	welcome := p.next(callcontrol.TypeWelcome)
	w, err := callcontrol.Decode[callcontrol.Welcome](welcome)
	require.NoError(c.t, err)
	return p, w
}

// leave closes the connection, and waits until the API is done with it.
func (p *peer) leave() {
	p.conn.Close(callcontrol.CloseNormal, "")
	select {
	case <-p.ended:
	case <-time.After(patience):
		assert.Fail(p.t, "the connection does not end")
	}
}

func (p *peer) read() (callcontrol.Message, error) {
	p.t.Helper()
	got := make(chan callcontrol.Received, 1)
	go func() {
		m, err := p.conn.Read()
		got <- callcontrol.Received{Message: m, Err: err}
	}()
	select {
	case r := <-got:
		return r.Message, r.Err
	case <-time.After(patience):
		require.Fail(p.t, "nothing came")
		return callcontrol.Message{}, nil
	}
}

// send sends a message without waiting for its acknowledgment.
func (p *peer) send(kind callcontrol.Type, data any) types.IDV7 {
	p.t.Helper()
	m, err := callcontrol.NewMessage(kind, data)
	require.NoError(p.t, err)
	require.NoError(p.t, p.conn.Write(m))
	return m.ID
}

// tell sends a message, and waits for its acknowledgment.
func (p *peer) tell(kind callcontrol.Type, data any) {
	p.t.Helper()
	id := p.send(kind, data)
	for {
		m, err := p.read()
		require.NoError(p.t, err)
		if m.Type == callcontrol.TypeAck && m.ID == id {
			return
		}
		p.other = append(p.other, m)
	}
}

// next is the next message of the API, which must be of a type.
func (p *peer) next(kind callcontrol.Type) callcontrol.Message {
	p.t.Helper()
	if len(p.other) > 0 {
		m := p.other[0]
		p.other = p.other[1:]
		require.Equal(p.t, kind, m.Type)
		return m
	}
	m, err := p.read()
	require.NoError(p.t, err)
	require.Equal(p.t, kind, m.Type)
	return m
}

// closed waits for the end of the connection, and gives its code.
func (p *peer) closed() int {
	p.t.Helper()
	for {
		_, err := p.read()
		if err == nil {
			continue
		}
		var e callcontrol.CloseError
		require.ErrorAs(p.t, err, &e)
		<-p.ended
		return e.Code
	}
}

// calls creates a workspace with a chat, for calls.
type calls struct {
	*control

	ws, chat types.IDV7
}

func (c *control) workspace() *calls {
	w := &calls{control: c, ws: types.NewIDV7Random(), chat: types.NewIDV7Random()}
	exec(c.t, c.tx, `INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, w.ws, w.ws.String())
	return w
}

// call places an ongoing call, without chat, on a node.
func (w *calls) call(node types.IDV7) types.IDV7 {
	id := types.NewIDV7Random()
	exec(w.t, w.tx, `INSERT INTO chats_calls (workspace, id, kind, node) VALUES ($1, $2, 'audio', $3)`, w.ws, id, node)
	return id
}

func (w *calls) end(call types.IDV7) {
	exec(w.t, w.tx, `UPDATE chats_calls SET ended_at = NOW(), end_reason = 'quota' WHERE id = $1`, call)
}

// member adds a member's device to a call, which joined some time ago.
func (w *calls) member(call types.IDV7, joined time.Duration) callcontrol.Device {
	id := types.NewIDV7Random()
	exec(w.t, w.tx, `INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
		id, id.String()+"@busy.test")
	exec(w.t, w.tx, `INSERT INTO chats_calls_participants (workspace, "call", "user", device, joined_at)
		VALUES ($1, $2, $3, 'web', $4)`, w.ws, call, id, time.Now().Add(-joined))
	return callcontrol.Device{User: id, Device: "web"}
}

func (w *calls) guest(call types.IDV7) callcontrol.Device {
	id := types.NewIDV7Random()
	exec(w.t, w.tx, `INSERT INTO guests (workspace, id, email) VALUES ($1, $2, $3)`, w.ws, id, id.String()+"@busy.test")
	exec(w.t, w.tx, `INSERT INTO chats_calls_guests (workspace, "call", guest, name, device, joined_at)
		VALUES ($1, $2, $3, 'Cleo', 'web', $4)`, w.ws, call, id, time.Now().Add(-time.Hour))
	return callcontrol.Device{User: id, Device: "web", Guest: true}
}

func (w *calls) room(call types.IDV7, devices ...callcontrol.Device) callcontrol.Room {
	return callcontrol.Room{Workspace: w.ws, Call: call, Devices: devices}
}

func Test_Control_Connect_SQL(t *testing.T) {
	c := newControl(t, "")
	node, key := c.sfu("calls-1")
	ctx := t.Context()

	hello := callcontrol.Hello{Version: "1.2.3", BootID: types.NewIDV7Random(), PublicIPs: []string{"192.0.2.1"}}
	p, w := c.greet(node, key, hello)
	assert.Equal(t, node.ID, w.Config.Node)
	assert.Equal(t, "active", w.Config.State)
	assert.Equal(t, "wss://sfu.example.test/", w.Config.URL)
	assert.Equal(t, []string{"stun:stun.example.test"}, w.Config.STUNURLs, "an SFU needs no relay")
	assert.True(t, w.Config.Metrics.Enabled)
	assert.Empty(t, w.Config.TURNKeys)
	require.Len(t, w.Config.RoomKeys, 1)
	assert.WithinDuration(t, time.Now(), w.Clock, patience)

	states, err := c.nodes.KeyStates(ctx)
	require.NoError(t, err)
	assert.Equal(t, []callnodes.NodeRef{{ID: node.ID, Name: "calls-1"}}, states[0].WaitingNodes)

	got, err := c.nodes.Get(ctx, node.ID)
	require.NoError(t, err)
	assert.Equal(t, callnodes.HealthUp, got.Health)
	assert.Equal(t, new("1.2.3"), got.Version)
	assert.Equal(t, []string{"192.0.2.1"}, got.PublicIPs)
	assert.Nil(t, got.LoadAt)

	t.Run("its load is saved", func(t *testing.T) {
		p.tell(callcontrol.TypeLoad, callcontrol.Load{BandwidthOut: 5000, CPU: 42})
		got, err = c.nodes.Get(ctx, node.ID)
		require.NoError(t, err)
		assert.Equal(t, new(int64(5000)), got.BandwidthOut)
		assert.Equal(t, new(42.0), got.CPU)
	})

	t.Run("the key it acknowledged is no longer waited for", func(t *testing.T) {
		// Its only message not acknowledged is the welcome, read by greet.
		p.leave()
		mine := c.connect(node, key)
		mine.tell(callcontrol.TypeHello, hello)
		require.NoError(t, mine.conn.Write(callcontrol.Ack(mine.next(callcontrol.TypeWelcome).ID)))
		mine.tell(callcontrol.TypeLoad, callcontrol.Load{})
		states, err = c.nodes.KeyStates(ctx)
		require.NoError(t, err)
		assert.Empty(t, states[0].WaitingNodes)
		p = mine
	})

	t.Run("a new key reaches it", func(t *testing.T) {
		_, err = c.nodes.RotateKey(ctx, repository.CallKeyKindRoom, false, nil)
		require.NoError(t, err)
		c.broadcast(messages.NewCallNodesChanged())
		cfg, errDecode := callcontrol.Decode[callcontrol.Config](p.next(callcontrol.TypeConfig))
		require.NoError(t, errDecode)
		require.Len(t, cfg.RoomKeys, 2)
		assert.Equal(t, w.Config.RoomKeys[0], cfg.RoomKeys[1], "the current key comes first")
	})

	t.Run("a change that is not about it sends nothing", func(t *testing.T) {
		c.broadcast(messages.NewSettingUpdated("chats.calls.ice_urls"))
		c.broadcast(messages.NewSettingUpdated("mailing.from"))
		p.tell(callcontrol.TypeLoad, callcontrol.Load{})
		assert.Empty(t, p.other)
	})

	t.Run("a deleted node is disconnected", func(t *testing.T) {
		require.NoError(t, c.nodes.Delete(ctx, node.ID, true, nil))
		c.broadcast(messages.NewCallNodesChanged())
		assert.Equal(t, callcontrol.CloseRevoked, p.closed())
	})
}

func Test_Control_Keys_SQL(t *testing.T) {
	c := newControl(t, "")
	node, key := c.sfu("calls-1")
	ctx := t.Context()
	old, _ := c.greet(node, key, callcontrol.Hello{})

	_, next, err := c.nodes.ReplaceKey(ctx, node.ID, false, nil)
	require.NoError(t, err)
	c.broadcast(messages.NewCallNodesChanged())
	old.tell(callcontrol.TypeLoad, callcontrol.Load{})

	p, _ := c.greet(node, next, callcontrol.Hello{})
	got, err := c.nodes.Get(ctx, node.ID)
	require.NoError(t, err)
	assert.False(t, got.KeyPending, "the new key is used: it is the node's")
	old.send(callcontrol.TypeLoad, callcontrol.Load{})
	assert.Equal(t, callcontrol.CloseRevoked, old.closed(), "the old key works no longer")

	late := c.connect(node, key)
	late.send(callcontrol.TypeHello, callcontrol.Hello{BootID: types.NewIDV7Random()})
	assert.Equal(t, callcontrol.CloseRevoked, late.closed())

	_, _, err = c.nodes.ReplaceKey(ctx, node.ID, true, nil)
	require.NoError(t, err)
	c.broadcast(messages.NewCallNodesChanged())
	assert.Equal(t, callcontrol.CloseRevoked, p.closed(), "drop_old revokes at once")
}

func Test_Control_Replaced_SQL(t *testing.T) {
	c := newControl(t, "")
	node, key := c.sfu("calls-1")
	conflict := func() *time.Time {
		n, err := c.nodes.Get(t.Context(), node.ID)
		require.NoError(t, err)
		return n.KeyConflictAt
	}
	first, second := callcontrol.Hello{BootID: types.NewIDV7Random()}, callcontrol.Hello{BootID: types.NewIDV7Random()}

	p1, _ := c.greet(node, key, first)
	again, _ := c.greet(node, key, first)
	p1.send(callcontrol.TypeLoad, callcontrol.Load{})
	assert.Equal(t, callcontrol.CloseReplaced, p1.closed(), "a session replaced closes at its next load")
	p2, _ := c.greet(node, key, second)
	assert.Nil(t, conflict(), "neither a reconnection nor a restart is a conflict")
	again.send(callcontrol.TypeLoad, callcontrol.Load{})
	assert.Equal(t, callcontrol.CloseReplaced, again.closed())

	c.greet(node, key, first)
	assert.NotNil(t, conflict(), "the process that was replaced comes back: two share the key")
	p2.send(callcontrol.TypeLoad, callcontrol.Load{})
	assert.Equal(t, callcontrol.CloseReplaced, p2.closed())
}

func Test_Control_Resync_SQL(t *testing.T) {
	c := newControl(t, "")
	node, key := c.sfu("calls-1")
	other, _ := c.sfu("calls-2")
	w := c.workspace()

	ongoing, ended, elsewhere, unknown := w.call(node.ID), w.call(node.ID), w.call(other.ID), types.NewIDV7Random()
	ada, away, justJoined := w.member(ongoing, time.Hour), w.member(ongoing, time.Hour), w.member(ongoing, time.Second)
	cleo := w.guest(ongoing)
	w.end(ended)
	stranger := callcontrol.Device{User: types.NewIDV7Random(), Device: "web"}
	goneGuest := callcontrol.Device{User: types.NewIDV7Random(), Device: "web", Guest: true}
	before := time.Now().UnixMilli()

	room := w.room(ongoing, ada, cleo, stranger, goneGuest)
	p, welcome := c.greet(node, key, callcontrol.Hello{Rooms: []callcontrol.Room{
		room, w.room(ended, ada), w.room(elsewhere), w.room(unknown),
	}})
	assert.Equal(t, []callcontrol.CallEnded{
		{Call: ended, Reason: "quota"}, {Call: elsewhere, Reason: "ended"}, {Call: unknown, Reason: "ended"},
	}, welcome.EndedCalls, "no room without a call going on on this node")
	require.Len(t, welcome.RemovedDevices, 1, "a member's device is left alone")
	removed := welcome.RemovedDevices[0]
	assert.Equal(t, []any{ongoing, goneGuest.User, "web"}, []any{removed.Call, removed.Guest, removed.Device})
	assert.GreaterOrEqual(t, removed.IssuedBefore, before)
	assert.Equal(t, 1, c.subscriptions(w.ws), "one subscription for the rooms of a workspace")

	p.next(callcontrol.TypeListRooms)
	assert.Empty(t, c.events(), "a device missing once stays in its call")
	p.tell(callcontrol.TypeRooms, callcontrol.Rooms{Rooms: []callcontrol.Room{room}})
	assert.Equal(t, []messages.Message{
		messages.NewCallDeviceLeft(w.ws, types.IDV7{}, ongoing, away.User, "web", false),
	}, c.events(), "missing twice, it leaves; one that just joined does not")

	// The device that just joined is looked for again, until it comes.
	p.next(callcontrol.TypeListRooms)
	exec(t, c.tx, `UPDATE chats_calls_participants SET left_at = NOW() WHERE "user" = $1`, away.User)
	room.Devices = append(room.Devices, justJoined)
	p.tell(callcontrol.TypeRooms, callcontrol.Rooms{Rooms: []callcontrol.Room{room}})
	assert.Empty(t, c.events())
	p.tell(callcontrol.TypeRooms, callcontrol.Rooms{})
	assert.Empty(t, c.events(), "rooms that were not asked for change nothing")

	p.leave()
	assert.Zero(t, c.subscriptions(w.ws))
}

func Test_Control_Events_SQL(t *testing.T) {
	c := newControl(t, "")
	node, key := c.sfu("calls-1")
	other, _ := c.sfu("calls-2")
	w := c.workspace()
	call, second, over, elsewhere := w.call(node.ID), w.call(node.ID), w.call(node.ID), w.call(other.ID)
	w.end(over)
	p, _ := c.greet(node, key, callcontrol.Hello{})
	ref := func(id types.IDV7) callcontrol.RoomRef { return callcontrol.RoomRef{Workspace: w.ws, Call: id} }
	ended := func(m callcontrol.Message) callcontrol.CallEnded {
		e, err := callcontrol.Decode[callcontrol.CallEnded](m)
		require.NoError(t, err)
		return e
	}

	t.Run("a room of a call that is over is closed", func(t *testing.T) {
		p.tell(callcontrol.TypeRoomOpened, ref(over))
		assert.Equal(t, callcontrol.CallEnded{Call: over, Reason: "quota"}, ended(p.next(callcontrol.TypeCallEnded)))
		p.tell(callcontrol.TypeRoomOpened, ref(elsewhere))
		assert.Equal(
			t,
			callcontrol.CallEnded{Call: elsewhere, Reason: "ended"},
			ended(p.next(callcontrol.TypeCallEnded)),
		)
		p.tell(callcontrol.TypeRoomClosed, ref(over))
		p.tell(callcontrol.TypeRoomClosed, ref(elsewhere))
		assert.Zero(t, c.subscriptions(w.ws))
	})

	t.Run("the events of its calls reach it", func(t *testing.T) {
		p.tell(callcontrol.TypeRoomOpened, ref(call))
		p.tell(callcontrol.TypeRoomOpened, ref(call))
		p.tell(callcontrol.TypeRoomOpened, ref(second))
		assert.Equal(t, 1, c.subscriptions(w.ws))

		guest, left := types.NewIDV7Random(), time.UnixMilli(1_800_000_000_000)
		c.broadcast(messages.NewCallGuestRemoved(w.ws, elsewhere, guest))
		c.broadcast(messages.NewCallGuestRemoved(w.ws, call, guest))
		removed, err := callcontrol.Decode[callcontrol.GuestRemoved](p.next(callcontrol.TypeGuestRemoved))
		require.NoError(t, err)
		assert.Equal(t, []any{call, guest}, []any{removed.Call, removed.Guest}, "not those of other calls")
		c.broadcast(messages.NewCallGuestLeft(w.ws, call, guest, "phone", left))
		device, err := callcontrol.Decode[callcontrol.DeviceRemoved](p.next(callcontrol.TypeDeviceRemoved))
		require.NoError(t, err)
		assert.Equal(t, callcontrol.DeviceRemoved{
			Call: call, Guest: guest, Device: "phone", IssuedBefore: left.UnixMilli(),
		}, device)

		c.broadcast(messages.NewCallEnded(w.ws, call, "event_ended"))
		assert.Equal(
			t,
			callcontrol.CallEnded{Call: call, Reason: "event_ended"},
			ended(p.next(callcontrol.TypeCallEnded)),
		)
		data, err := json.Marshal(map[string]any{"id": second})
		require.NoError(t, err)
		c.broadcast(messages.NewChatEvent(w.ws, w.chat, 1, "call.updated", data, nil, nil))
		c.broadcast(messages.NewChatEvent(w.ws, w.chat, 2, callnodes.EventCallEnded, data, nil, nil))
		assert.Equal(t, callcontrol.CallEnded{Call: second, Reason: "ended"}, ended(p.next(callcontrol.TypeCallEnded)))
	})

	t.Run("only the calls placed on it hear from it", func(t *testing.T) {
		user := types.NewIDV7Random()
		for _, id := range []types.IDV7{elsewhere, over, types.NewIDV7Random()} {
			p.tell(
				callcontrol.TypeDeviceLeft,
				callcontrol.DeviceLeft{Workspace: w.ws, Call: id, User: user, Device: "web"},
			)
			p.tell(callcontrol.TypeQuotaReached, callcontrol.QuotaReached{Workspace: w.ws, Call: id})
		}
		assert.Empty(t, c.events())
		p.tell(callcontrol.TypeDeviceLeft, callcontrol.DeviceLeft{
			// The chat of the call is the database's, whatever the node says.
			Workspace: w.ws, Chat: types.NewIDV7Random(), Call: call, User: user, Device: "web", Guest: true,
		})
		p.tell(callcontrol.TypeQuotaReached, callcontrol.QuotaReached{Workspace: w.ws, Call: call})
		assert.Equal(t, []messages.Message{
			messages.NewCallDeviceLeft(w.ws, types.IDV7{}, call, user, "web", true),
			messages.NewCallQuotaReached(w.ws, types.IDV7{}, call),
		}, c.events())
	})

	t.Run("an unknown message ends the connection", func(t *testing.T) {
		p.send("sing", nil)
		assert.Equal(t, callcontrol.CloseInvalid, p.closed())
		assert.Zero(t, c.subscriptions(w.ws))
	})
}

func Test_Control_TURN_SQL(t *testing.T) {
	for name, secret := range map[string]string{"generated secret": "", "secret of an admin": "shared"} {
		t.Run(name, func(t *testing.T) {
			c := newControl(t, secret)
			node, key, err := c.nodes.Create(t.Context(), callnodes.CreateParams{
				Kind:     repository.CallNodeKindTurn,
				Name:     "turn-1",
				TURNURLs: []string{"turn:turn.example.test"},
				Capacity: 200,
			})
			require.NoError(t, err)
			p, w := c.greet(node, key, callcontrol.Hello{})
			assert.Empty(t, w.Config.RoomKeys)
			assert.Empty(t, w.Config.STUNURLs)
			require.Len(t, w.Config.TURNKeys, 1)
			if secret == "" {
				assert.NotEmpty(t, w.Config.TURNKeys[0].ID)
				assert.NotEmpty(t, w.Config.TURNKeys[0].Secret)
			} else {
				assert.Equal(t, callcontrol.TURNKey{Secret: secret}, w.Config.TURNKeys[0])
			}
			p.tell(callcontrol.TypeLoad, callcontrol.Load{Relays: new(int64(3))})
			got, err := c.nodes.Get(t.Context(), node.ID)
			require.NoError(t, err)
			assert.Equal(t, new(int64(3)), got.Relays)

			p.send(callcontrol.TypeRoomOpened, callcontrol.RoomRef{Workspace: node.ID, Call: node.ID})
			assert.Equal(t, callcontrol.CloseInvalid, p.closed(), "a TURN server has no calls")
		})
	}
}

func Test_Control_Socket_SQL(t *testing.T) {
	c := newControl(t, "")
	_, key := c.sfu("calls-1")
	// As the API serves it: the timeout of its requests does not end a
	// connection.
	api := rest.New(
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		rest.Config{
			Timeout: timeout.Config{Default: 100 * time.Millisecond, ReadDefault: 100 * time.Millisecond},
		},
		zap.NewNop(),
	)
	callnodesResource.New(c.nodes, c.Control, rest.Config{}).RegisterControlRoute(api)
	server := httptest.NewServer(api.Handler())
	t.Cleanup(server.Close)
	dial := func(token, protocol string) (*websocket.Conn, int) {
		conn, response, err := (&websocket.Dialer{Subprotocols: []string{protocol}}).DialContext(
			t.Context(),
			"ws"+strings.TrimPrefix(
				server.URL,
				"http",
			)+callcontrol.Path,
			http.Header{"Authorization": {"Bearer " + token}},
		)
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		if err != nil {
			require.NotNil(t, response, err)
			return nil, response.StatusCode
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn, response.StatusCode
	}

	_, status := dial("bpn_"+strings.Repeat("x", 43), callcontrol.Subprotocol)
	assert.Equal(t, http.StatusUnauthorized, status)
	_, status = dial("", callcontrol.Subprotocol)
	assert.Equal(t, http.StatusUnauthorized, status)
	_, status = dial(key, "chat")
	assert.Equal(t, http.StatusBadRequest, status)

	newer, _ := dial(key, callcontrol.SubprotocolPrefix+"v9")
	require.NotNil(t, newer)
	_, _, err := newer.ReadMessage()
	assert.True(t, websocket.IsCloseError(err, callcontrol.CloseVersion), err)

	raw, _ := dial(key, callcontrol.Subprotocol)
	require.NotNil(t, raw)
	conn := callcontrol.NewSocket(raw, callcontrol.PingInterval, callcontrol.Silence)
	hello, err := callcontrol.NewMessage(callcontrol.TypeHello, callcontrol.Hello{BootID: types.NewIDV7Random()})
	require.NoError(t, err)
	require.NoError(t, conn.Write(hello))
	m, err := conn.Read()
	require.NoError(t, err)
	assert.Equal(t, callcontrol.TypeWelcome, m.Type)
	m, err = conn.Read()
	require.NoError(t, err)
	assert.Equal(t, callcontrol.Ack(hello.ID), m)

	time.Sleep(200 * time.Millisecond)
	load, err := callcontrol.NewMessage(callcontrol.TypeLoad, callcontrol.Load{})
	require.NoError(t, err)
	require.NoError(t, conn.Write(load))
	m, err = conn.Read()
	require.NoError(t, err)
	assert.Equal(t, callcontrol.Ack(load.ID), m)

	c.Stop(t.Context())
	_, err = conn.Read()
	assert.Equal(t, callcontrol.CloseError{Code: callcontrol.CloseStopping, Reason: "the API instance stops"}, err)

	for range callnodes.AttemptsPerMinute {
		_, status = dial("", callcontrol.Subprotocol)
	}
	assert.Equal(t, http.StatusTooManyRequests, status)
}

// bot adds a bot to a call: invited, or connected, since some time.
func (w *calls) bot(call types.IDV7, connected bool, joined time.Duration) types.IDV7 {
	id, user, integration := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	exec(w.t, w.tx, `INSERT INTO users (id, email, instance_admin, active, kind) VALUES ($1, $2, FALSE, TRUE, 'bot')`,
		user, user.String()+"@busy.test")
	exec(w.t, w.tx, `INSERT INTO integrations (id, workspace, bot, manifest_url, handle, manifest, manifest_digest)
		VALUES ($1, $2, $3, $4, $5, '{"name": "Bot"}', 'x')`, integration, w.ws, user,
		"https://bot.example.com/"+user.String(), user.String()[24:])
	exec(w.t, w.tx, `INSERT INTO chats_calls_bots (workspace, id, "call", "user", integration, expires_at, connected,
		joined_at, state_at) VALUES ($1, $2, $3, $4, $5, NOW() + INTERVAL '1 minute', $6, $7, 5)`,
		w.ws, id, call, user, integration, connected, time.Now().Add(-joined))
	return id
}

func (w *calls) answer(bot types.IDV7, person callcontrol.Device, number int64, answer string) {
	column := `"user"`
	if person.Guest {
		column = "guest"
	}
	exec(w.t, w.tx, `INSERT INTO chats_calls_bots_answers (workspace, bot, `+column+`, "number", answer, reason_locale,
		privacy_locale) VALUES ($1, $2, $3, $4, $5, 'en_US', 'en_US')`, w.ws, bot, person.User, number, answer)
}

func Test_Control_Bots_SQL(t *testing.T) {
	c := newControl(t, "")
	node, key := c.sfu("calls-1")
	other, _ := c.sfu("calls-2")
	w := c.workspace()
	call, elsewhere := w.call(node.ID), w.call(other.ID)
	ada, cleo := w.member(call, time.Hour), w.guest(call)
	bot := w.bot(call, true, time.Hour)
	w.answer(bot, ada, 1, "refused")
	w.answer(bot, ada, 2, "accepted")
	w.answer(bot, cleo, 1, "refused")
	left := w.bot(call, false, time.Hour)
	exec(t, c.tx, `UPDATE chats_calls_bots SET left_at = NOW(), left_reason = 'removed' WHERE id = $1`, left)
	w.bot(elsewhere, true, time.Hour)

	takes, err := c.nodes.TakesBots(t.Context(), node.ID)
	require.NoError(t, err)
	assert.False(t, takes, "not before it says so")

	device := callcontrol.Device{User: types.NewIDV7Random(), Device: "bot", Bot: bot}
	p, welcome := c.greet(node, key, callcontrol.Hello{
		Features: []string{callcontrol.FeatureBots}, Rooms: []callcontrol.Room{w.room(call, ada, cleo, device)},
	})
	checkBots := func(got []callcontrol.BotChanged) {
		t.Helper()
		require.Len(t, got, 2)
		byBot := map[types.IDV7]callcontrol.BotChanged{got[0].Bot: got[0], got[1].Bot: got[1]}
		assert.Equal(t, callcontrol.BotChanged{Call: call, Bot: left, Left: "removed"}, byBot[left])
		assert.ElementsMatch(t, []callcontrol.BotAnswer{
			{User: ada.User, Number: 2, Accepted: true}, {User: cleo.User, Guest: true, Number: 1},
		}, byBot[bot].Answers, "the last answer of each")
	}
	checkBots(welcome.Bots)
	takes, err = c.nodes.TakesBots(t.Context(), node.ID)
	require.NoError(t, err)
	assert.True(t, takes)
	takes, err = c.nodes.TakesBots(t.Context(), types.NewIDV7Random())
	require.NoError(t, err)
	assert.False(t, takes, "unknown")

	t.Run("a room that opens gets its bots", func(t *testing.T) {
		p.tell(callcontrol.TypeRoomOpened, callcontrol.RoomRef{Workspace: w.ws, Call: call})
		var got []callcontrol.BotChanged
		for range 2 {
			b, errDecode := callcontrol.Decode[callcontrol.BotChanged](p.next(callcontrol.TypeBotChanged))
			require.NoError(t, errDecode)
			got = append(got, b)
		}
		checkBots(got)
	})

	t.Run("changes reach the node of the call only", func(t *testing.T) {
		change := callcontrol.BotChanged{Call: call, Bot: bot, Left: "left", Notify: callcontrol.NotifyRoom}
		c.broadcast(messages.NewCallBotChanged(w.ws, callcontrol.BotChanged{Call: elsewhere, Bot: bot}))
		c.broadcast(messages.NewCallBotChanged(w.ws, change))
		got, errDecode := callcontrol.Decode[callcontrol.BotChanged](p.next(callcontrol.TypeBotChanged))
		require.NoError(t, errDecode)
		assert.Equal(t, change, got)
	})

	t.Run("only the calls placed on it hear from it", func(t *testing.T) {
		for _, id := range []types.IDV7{elsewhere, types.NewIDV7Random(), call} {
			p.tell(callcontrol.TypeBotState, callcontrol.BotState{Workspace: w.ws, Call: id, Bot: bot, At: 9})
			p.tell(callcontrol.TypeAudioRefused, callcontrol.AudioRefused{
				Workspace: w.ws, Call: id, Bot: bot, User: cleo.User, Guest: true, Number: 1,
			})
		}
		assert.Equal(t, []messages.Message{
			messages.NewCallBotState(w.ws, call, bot, false, 9),
			messages.NewCallAudioRefused(w.ws, call, bot, cleo.User, true, 1),
		}, c.events())
	})
}

func Test_Control_LostBots_SQL(t *testing.T) {
	c := newControl(t, "")
	node, key := c.sfu("calls-1")
	w := c.workspace()
	call := w.call(node.ID)
	lost := w.bot(call, true, time.Hour)
	w.bot(call, false, time.Hour)
	w.bot(call, true, time.Second)
	p, _ := c.greet(node, key, callcontrol.Hello{Rooms: []callcontrol.Room{w.room(call)}})

	p.next(callcontrol.TypeListRooms)
	assert.Empty(t, c.events(), "a bot missing once is not lost")
	p.tell(callcontrol.TypeRooms, callcontrol.Rooms{Rooms: []callcontrol.Room{w.room(call)}})
	assert.Equal(t, []messages.Message{messages.NewCallBotState(w.ws, call, lost, false, 6)}, c.events(),
		"missing twice, right after its last state; neither one not connected nor one that just joined")
}
