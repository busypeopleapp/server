package callcontrol_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/pkg/types"
)

// serve is an API that upgrades every request, and gives its sockets.
func serve(t testing.TB) (string, <-chan *websocket.Conn, <-chan *http.Request) {
	t.Helper()
	conns, requests := make(chan *websocket.Conn, 1), make(chan *http.Request, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer wrong" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		upgrader := websocket.Upgrader{Subprotocols: []string{callcontrol.Subprotocol}}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		requests <- r
		conns <- conn
	}))
	t.Cleanup(server.Close)
	return server.URL, conns, requests
}

func open(t testing.TB, url string) callcontrol.Conn {
	t.Helper()
	dial, err := callcontrol.Dial(url, "bpn_key")
	require.NoError(t, err)
	conn, err := dial(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close(callcontrol.CloseNormal, "") })
	return conn
}

func TestDial(t *testing.T) {
	url, conns, requests := serve(t)
	mine := open(t, url+"/base/")
	r := <-requests
	assert.Equal(t, "/base/sfu/control", r.URL.Path)
	assert.Equal(t, "Bearer bpn_key", r.Header.Get("Authorization"))
	assert.Equal(t, []string{callcontrol.Subprotocol}, websocket.Subprotocols(r))

	theirs := callcontrol.NewSocket(<-conns, callcontrol.PingInterval, callcontrol.Silence)
	call := callcontrol.CallEnded{Call: types.NewIDV7Random(), Reason: "ended"}
	id := write(t, theirs, callcontrol.TypeCallEnded, call)
	m := read(t, mine)
	assert.Equal(t, id, m.ID)
	got, err := callcontrol.Decode[callcontrol.CallEnded](m)
	require.NoError(t, err)
	assert.Equal(t, call, got)

	theirs.Close(callcontrol.CloseReplaced, "replaced")
	_, err = readOrError(t, mine)
	assert.Equal(t, callcontrol.CloseError{Code: callcontrol.CloseReplaced, Reason: "replaced"}, err)

	dial, err := callcontrol.Dial(url, "wrong")
	require.NoError(t, err)
	_, err = dial(t.Context())
	require.ErrorIs(t, err, callcontrol.ErrKeyRefused)

	for _, invalid := range []string{"", "api.example.test", "ftp://api.example.test"} {
		_, err = callcontrol.Dial(invalid, "bpn_key")
		require.ErrorIs(t, err, callcontrol.ErrInvalidURL, invalid)
	}
}

func TestSocket_InvalidFrames(t *testing.T) {
	url, conns, _ := serve(t)
	mine := open(t, url)
	raw := <-conns
	for _, frame := range []string{`not json`, `{}`, `{"type":"ack"}`} {
		require.NoError(t, raw.WriteMessage(websocket.TextMessage, []byte(frame)))
		_, err := readOrError(t, mine)
		require.ErrorIs(t, err, callcontrol.ErrInvalidMessage, frame)
	}
	require.NoError(t, raw.WriteMessage(websocket.BinaryMessage, []byte(`{}`)))
	_, err := readOrError(t, mine)
	require.ErrorIs(t, err, callcontrol.ErrInvalidMessage)

	// It may not fit in the buffers of the connection: it is read meanwhile.
	go func() {
		_ = raw.WriteMessage(websocket.TextMessage, []byte(strings.Repeat(" ", callcontrol.MaxMessageSize+1)))
	}()
	_, err = readOrError(t, mine)
	require.ErrorAs(t, err, new(callcontrol.CloseError), "a message too large ends the connection")
}

func TestSocket_Heartbeat(t *testing.T) {
	const interval, silence = 20 * time.Millisecond, 200 * time.Millisecond
	t.Run("a silent peer is left", func(t *testing.T) {
		url, conns, _ := serve(t)
		open(t, url)
		raw := <-conns
		conn := callcontrol.NewSocket(raw, interval, silence)
		ended := make(chan error, 1)
		go func() {
			_, err := conn.Read()
			ended <- err
		}()
		// The other end answers pings only while it reads: it does not here.
		select {
		case err := <-ended:
			require.ErrorAs(t, err, new(callcontrol.CloseError))
		case <-time.After(patience):
			require.Fail(t, "a silent connection stays open")
		}
	})
	t.Run("a peer that reads keeps it open", func(t *testing.T) {
		url, conns, _ := serve(t)
		mine := open(t, url)
		go func() { _, _ = mine.Read() }()
		conn := callcontrol.NewSocket(<-conns, interval, silence)
		ended := make(chan error, 1)
		go func() {
			_, err := conn.Read()
			ended <- err
		}()
		select {
		case err := <-ended:
			require.Fail(t, "the connection closed", err)
		case <-time.After(3 * silence):
		}
	})
}

func TestPipe(t *testing.T) {
	a, b := callcontrol.Pipe()
	id := write(t, a, callcontrol.TypeListRooms, nil)
	a.Close(callcontrol.CloseStopping, "stops")
	a.Close(callcontrol.CloseNormal, "again")
	assert.Equal(t, id, read(t, b).ID, "what was sent before the close still comes")
	want := callcontrol.CloseError{Code: callcontrol.CloseStopping, Reason: "stops"}
	_, err := readOrError(t, b)
	assert.Equal(t, want, err)
	assert.Equal(t, want, b.Write(callcontrol.Ack(id)))
	_, err = readOrError(t, a)
	assert.Equal(t, want, err)
}
