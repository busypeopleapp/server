package connect_test

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"busypeople.tech/server/pkg/integration/internal/connect"
)

// A WebSocket opens on a server which also speaks HTTP/2, as those behind a
// reverse proxy do.
func TestWebSocketHTTP2Server(t *testing.T) {
	upgrader := websocket.Upgrader{}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if conn, err := upgrader.Upgrade(w, r, nil); err == nil {
			_ = conn.Close()
		}
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	t.Cleanup(server.Close)

	accept := func(netip.Addr) error { return nil }
	checked := connect.Client(server.Client(), accept, func(err error) error { return err })
	for name, test := range map[string]struct {
		client *http.Client
		check  connect.Check
	}{
		"without a check": {client: server.Client()},
		"with a check":    {client: checked, check: accept},
	} {
		t.Run(name, func(t *testing.T) {
			// The transport adds h2 to its TLS configuration by its first request.
			resp, err := test.client.Get(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.ProtoMajor != 2 {
				t.Fatalf("the requests use %s, want HTTP/2", resp.Proto)
			}
			conn, resp, err := connect.WebSocket(test.client, test.check, 5*time.Second).
				DialContext(t.Context(), "wss"+server.URL[len("https"):], nil)
			if err != nil {
				t.Fatalf("opening a WebSocket: %v", err)
			}
			_ = resp.Body.Close()
			_ = conn.Close()
		})
	}
}
