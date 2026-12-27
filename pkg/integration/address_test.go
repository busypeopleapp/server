package integration_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

// errTest is the refusal of the tests' checks.
var errTest = errors.New("not this one")

// checked is a check that remembers the addresses it was given.
type checked struct {
	mtx   sync.Mutex
	addrs []netip.Addr
	// refuses tells which are refused.
	refuses func(netip.Addr) bool
}

// check is the check given to the SDK.
func (c *checked) check(addr netip.Addr) error {
	c.mtx.Lock()
	defer c.mtx.Unlock()
	c.addrs = append(c.addrs, addr)
	if c.refuses(addr) {
		return errTest
	}
	return nil
}

// count is how many addresses were checked.
func (c *checked) count() int {
	c.mtx.Lock()
	defer c.mtx.Unlock()
	return len(c.addrs)
}

// all refuses, and none accepts, every address.
func all(netip.Addr) bool  { return true }
func none(netip.Addr) bool { return false }

// trap is a TCP server nobody should connect to.
type trap struct {
	net.Listener

	hits atomic.Int64
}

// newTrap listens on an address of the machine, skipping the test when it
// does not have it.
func newTrap(t *testing.T, host string) *trap {
	t.Helper()
	l, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Skipf("no %s here: %v", host, err)
	}
	tr := &trap{Listener: l}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, errAccept := l.Accept()
			if errAccept != nil {
				return
			}
			tr.hits.Add(1)
			_ = c.Close()
		}
	}()
	t.Cleanup(func() {
		_ = l.Close()
		<-done
	})
	return tr
}

// untouched fails the test when someone connected.
func (tr *trap) untouched(t *testing.T) {
	t.Helper()
	time.Sleep(50 * time.Millisecond) // Accepting is asynchronous.
	if n := tr.hits.Load(); n != 0 {
		t.Errorf("connected %d times to a refused address", n)
	}
}

// refused fails the test when err is not a refusal.
func refused(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, integration.ErrAddressRefused) {
		t.Errorf("expected a refused address, got %v", err)
	}
}

func TestPublicAddress(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"1.1.1.1", "9.9.9.9", "100.63.255.255", "100.128.0.0", "198.17.0.1", "223.255.255.255",
		"2606:4700:4700::1111", "2a00:1450::1", "2001:4860:4860::8888"} {
		if err := integration.PublicAddress(netip.MustParseAddr(s)); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	for _, s := range []string{
		"0.0.0.0", "0.1.2.3", "10.0.0.1", "100.64.0.1", "100.127.255.255", "127.0.0.1", "169.254.169.254",
		"172.16.0.1", "172.31.255.255", "192.0.0.1", "192.0.2.1", "192.168.1.1", "198.18.0.1", "198.19.255.255",
		"224.0.0.1", "240.0.0.1", "255.255.255.255",
		"::", "::1", "::7f00:1", "fe80::1", "fe80::1%eth0", "fc00::1", "fd00::1", "ff02::1", "2001:db8::1",
		// Each embeds an IPv4 address: 8.8.8.8 is refused too.
		"::ffff:127.0.0.1", "::ffff:8.8.8.8", "64:ff9b::7f00:1", "64:ff9b::808:808", "64:ff9b:1::a00:1",
		"2002:7f00:1::1", "2002:808:808::1", "2001:0:7f00:1::1", "2002:7f00:1::1%eth0",
	} {
		if integration.PublicAddress(netip.MustParseAddr(s)) == nil {
			t.Errorf("%s is accepted", s)
		}
	}
	if integration.PublicAddress(netip.Addr{}) == nil {
		t.Error("no address is accepted")
	}
}

func TestAddressCheck_API(t *testing.T) {
	t.Parallel()
	tr := newTrap(t, "127.0.0.1")
	_, port, _ := net.SplitHostPort(tr.Addr().String())
	for _, host := range []string{"127.0.0.1", "localhost", "[::ffff:127.0.0.1]"} {
		c := integration.NewClient(integration.Installation{
			ID: "id", ClientSecret: "secret", APIURL: "http://" + host + ":" + port,
			TokenURL: "http://" + host + ":" + port + "/token",
		}, integration.WithAddressCheck(integration.PublicAddress))
		_, err := c.Token(t.Context())
		refused(t, err)
		_, err = integration.Exchange(t.Context(), c.HTTPClient(), "http://"+host+":"+port, "code")
		refused(t, err)
	}
	tr.untouched(t)
}

func TestAddressCheck_PlainAddress(t *testing.T) {
	t.Parallel()
	c := &checked{refuses: all}
	client := integration.NewClient(integration.Installation{}, integration.WithAddressCheck(c.check))
	check := client.AddressCheck()
	for _, s := range []string{"::ffff:10.0.0.1", "fe80::1%eth0"} {
		err := check(netip.MustParseAddr(s))
		refused(t, err)
		if !errors.Is(err, errTest) {
			t.Errorf("the check's error is lost: %v", err)
		}
	}
	refused(t, check(netip.Addr{}))
	if len(c.addrs) != 2 || c.addrs[0].String() != "10.0.0.1" || c.addrs[1].String() != "fe80::1" {
		t.Errorf("checked %v", c.addrs)
	}
	if integration.NewClient(integration.Installation{}).AddressCheck() != nil {
		t.Error("a check without the option")
	}
}

func TestAddressCheck_Setup(t *testing.T) {
	t.Parallel()
	fake := integrationtest.NewServer()
	defer fake.Close()
	in := fake.AddInstallation("Hello", nil, nil)
	for _, refuse := range []bool{true, false} {
		c := &checked{refuses: func(netip.Addr) bool { return refuse }}
		bot := integration.New(integration.Manifest{Name: "Hello"}, integration.NewMemoryStore(),
			integration.WithHTTPClient(fake.Client()), integration.WithAddressCheck(c.check),
			integration.WithLogger(slog.New(slog.DiscardHandler)))
		u, err := url.Parse(fake.SetupRedirect("/setup", in.ID))
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		bot.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, u.String(), nil))
		if done := rec.Code == http.StatusFound; done == refuse || c.count() == 0 {
			t.Errorf("setup answered %d, refused: %t, %d addresses checked", rec.Code, refuse, c.count())
		}
		if refuse && strings.Contains(rec.Body.String(), "127.0.0.1") {
			t.Error("the setup page tells the address refused")
		}
	}
}

func TestAddressCheck_Redirect(t *testing.T) {
	t.Parallel()
	tr := newTrap(t, "::1")
	front := httptest.NewServer(http.RedirectHandler("http://"+tr.Addr().String()+"/", http.StatusTemporaryRedirect))
	defer front.Close()
	c := &checked{refuses: netip.Addr.Is6}
	client := integration.NewClient(
		integration.Installation{TokenURL: front.URL},
		integration.WithAddressCheck(c.check),
	)
	_, err := client.Token(t.Context())
	refused(t, err)
	if c.count() != 2 {
		t.Errorf("checked %v", c.addrs)
	}
	tr.untouched(t)
}

func TestAddressCheck_HTTPClient(t *testing.T) {
	t.Parallel()
	hello := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "hello")
	}))
	defer hello.Close()
	proxy := newTrap(t, "127.0.0.1")
	var dialed atomic.Bool
	base := &http.Transport{
		Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: proxy.Addr().String()}),
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			dialed.Store(true)
			return nil, errTest
		},
	}
	given := &http.Client{Transport: base, Timeout: 7 * time.Second}
	get := func(opts ...integration.Option) (*http.Client, error) {
		c := integration.NewClient(integration.Installation{}, opts...).HTTPClient()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, hello.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
		return c, err
	}

	accept := &checked{refuses: none}
	c, err := get(integration.WithAddressCheck(accept.check), integration.WithHTTPClient(given))
	if err != nil || accept.count() != 1 || dialed.Load() || c.Timeout != given.Timeout {
		t.Errorf("error %v, %d addresses checked, own dialer %t, timeout %s",
			err, accept.count(), dialed.Load(), c.Timeout)
	}
	proxy.untouched(t)
	if given.Transport != base || base.Proxy == nil || base.DialContext == nil {
		t.Error("the client given was changed")
	}

	// Its connections cannot be checked.
	other := &http.Client{Transport: roundTripper(func(*http.Request) (*http.Response, error) {
		t.Error("called through a transport that is not checked")
		return nil, errTest
	})}
	_, err = get(integration.WithHTTPClient(other), integration.WithAddressCheck(accept.check))
	refused(t, err)

	// Without a check, the client is the one given.
	if integration.NewClient(integration.Installation{}, integration.WithHTTPClient(given)).HTTPClient() != given {
		t.Error("the client given was replaced without a check")
	}
}

// roundTripper is a transport made of a function.
type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAddressCheck_Stream(t *testing.T) {
	t.Parallel()
	fake := integrationtest.NewServer()
	defer fake.Close()
	setup, err := url.Parse(fake.SetupRedirect("/setup", fake.AddInstallation("Hello", nil, nil).ID))
	if err != nil {
		t.Fatal(err)
	}
	in, err := integration.Exchange(t.Context(), fake.Client(), fake.URL, setup.Query().Get(integration.ParamCode))
	if err != nil {
		t.Fatal(err)
	}
	for _, refuse := range []bool{true, false} {
		// The address is refused from the ticket on: the WebSocket is next.
		var ticket atomic.Bool
		var sockets atomic.Int64
		front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/realtime/tickets":
				ticket.Store(true)
			case "/realtime":
				sockets.Add(1)
			}
			fake.Config.Handler.ServeHTTP(w, r)
		}))
		store := integration.NewMemoryStore()
		in.APIURL, in.TokenURL = front.URL, front.URL+"/oauth/"+integrationtest.WorkspaceSlug+"/token"
		if err = store.Save(t.Context(), in); err != nil {
			t.Fatal(err)
		}
		var refusals atomic.Int64
		check := func(netip.Addr) error {
			if refuse && ticket.Load() {
				refusals.Add(1)
				return errTest
			}
			return nil
		}
		bot := integration.New(integration.Manifest{Name: "Hello", Delivery: integration.WebSocket}, store,
			integration.WithAddressCheck(check), integration.WithLogger(slog.New(slog.DiscardHandler)))
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = bot.Stream(ctx)
		}()
		waitFor(t, func() bool { return refusals.Load() > 0 || sockets.Load() > 0 })
		cancel()
		<-done
		front.Close()
		if opened := sockets.Load() > 0; opened == refuse {
			t.Errorf("refused: %t, %d sockets opened", refuse, sockets.Load())
		}
	}
}

// waitFor waits for cond, failing the test after 10 s.
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}
}
