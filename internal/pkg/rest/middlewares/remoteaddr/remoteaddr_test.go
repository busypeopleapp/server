package remoteaddr_test

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	"busypeople.tech/server/pkg/config"
)

func TestProxies_UnmarshalText(t *testing.T) {
	t.Run("parses IPs and CIDRs, IPv4 and IPv6", func(t *testing.T) {
		var p remoteaddr.Proxies
		require.NoError(t, p.UnmarshalText([]byte(" 172.30.0.0/24, fd00:30::/64,10.0.0.7,::1 ,")))

		assert.Equal(t, remoteaddr.Proxies{
			netip.MustParsePrefix("172.30.0.0/24"),
			netip.MustParsePrefix("fd00:30::/64"),
			netip.MustParsePrefix("10.0.0.7/32"),
			netip.MustParsePrefix("::1/128"),
		}, p)
	})

	t.Run("masks the host bits of a CIDR", func(t *testing.T) {
		var p remoteaddr.Proxies
		require.NoError(t, p.UnmarshalText([]byte("172.30.0.12/24")))

		assert.Equal(t, remoteaddr.Proxies{netip.MustParsePrefix("172.30.0.0/24")}, p)
	})

	t.Run("unmaps an IPv4-mapped IP", func(t *testing.T) {
		var p remoteaddr.Proxies
		require.NoError(t, p.UnmarshalText([]byte("::ffff:10.0.0.7")))

		assert.Equal(t, remoteaddr.Proxies{netip.MustParsePrefix("10.0.0.7/32")}, p)
	})

	t.Run("empty is no proxy", func(t *testing.T) {
		var p remoteaddr.Proxies
		require.NoError(t, p.UnmarshalText([]byte("")))

		assert.Empty(t, p)
	})

	for _, entry := range []string{"proxy.local", "10.0.0.300", "10.0.0.0/33", "fe80::1%eth0", "10.0.0.0/"} {
		t.Run("rejects "+entry, func(t *testing.T) {
			var p remoteaddr.Proxies
			err := p.UnmarshalText([]byte("10.0.0.1," + entry))

			require.Error(t, err)
			assert.Contains(t, err.Error(), fmt.Sprintf("%q", entry))
		})
	}
}

func TestProxies_FromEnvironment(t *testing.T) {
	type cfg struct {
		TrustedProxies remoteaddr.Proxies `env:"TRUSTED_PROXIES"`
	}

	t.Run("parses the variable", func(t *testing.T) {
		t.Setenv("REST_TRUSTED_PROXIES", "172.30.0.0/24,fd00:30::/64")

		got, err := config.Parse[cfg]("REST")

		require.NoError(t, err)
		assert.Equal(t, mustProxies(t, "172.30.0.0/24,fd00:30::/64"), got.TrustedProxies)
	})

	t.Run("unset is no proxy", func(t *testing.T) {
		got, err := config.Parse[cfg]("REST")

		require.NoError(t, err)
		assert.Empty(t, got.TrustedProxies)
	})

	t.Run("an invalid entry fails, named", func(t *testing.T) {
		t.Setenv("REST_TRUSTED_PROXIES", "172.30.0.0/24,proxy.local")

		_, err := config.Parse[cfg]("REST")

		require.ErrorIs(t, err, config.ErrParsing)
		assert.Contains(t, err.Error(), `"proxy.local"`)
	})
}

func TestResolver_Middleware(t *testing.T) {
	trusted := mustProxies(t, "10.0.0.0/8,fd00:30::/64")

	tests := []struct {
		name      string
		trusted   remoteaddr.Proxies
		remote    string
		forwarded []string
		want      string
	}{
		{name: "no header: the connection", trusted: trusted, remote: "192.0.2.1:12345", want: "192.0.2.1"},
		{name: "connection without port", trusted: trusted, remote: "192.0.2.1", want: "192.0.2.1"},
		{name: "IPv6 connection", trusted: trusted, remote: "[2001:db8::1]:8080", want: "2001:db8::1"},
		{
			name: "untrusted connection: forged header ignored", trusted: trusted,
			remote: "192.0.2.1:12345", forwarded: []string{"1.2.3.4"}, want: "192.0.2.1",
		},
		{
			name: "no trusted proxies: header ignored", trusted: nil,
			remote: "10.0.0.2:12345", forwarded: []string{"203.0.113.50"}, want: "10.0.0.2",
		},
		{
			name: "one trusted proxy", trusted: trusted,
			remote: "10.0.0.2:12345", forwarded: []string{"203.0.113.50"}, want: "203.0.113.50",
		},
		{
			name: "two trusted proxies", trusted: trusted,
			remote: "10.0.0.2:12345", forwarded: []string{"203.0.113.50, 10.0.0.3"}, want: "203.0.113.50",
		},
		{
			name: "forged entry on the left", trusted: trusted,
			remote: "10.0.0.2:12345", forwarded: []string{"1.2.3.4, 203.0.113.50, 10.0.0.3"}, want: "203.0.113.50",
		},
		{
			name: "header split over several lines", trusted: trusted,
			remote: "10.0.0.2:12345", forwarded: []string{"1.2.3.4", "203.0.113.50"}, want: "203.0.113.50",
		},
		{
			name: "unparsable entry: the last trusted hop", trusted: trusted,
			remote: "10.0.0.2:12345", forwarded: []string{"203.0.113.50, not-an-ip, 10.0.0.3"}, want: "10.0.0.3",
		},
		{
			name: "unparsable only entry: the connection", trusted: trusted,
			remote: "10.0.0.2:12345", forwarded: []string{"not-an-ip"}, want: "10.0.0.2",
		},
		{
			name: "every entry trusted: the leftmost", trusted: trusted,
			remote: "10.0.0.2:12345", forwarded: []string{"10.0.0.4, 10.0.0.3"}, want: "10.0.0.4",
		},
		{
			name: "IPv4-mapped connection and entry", trusted: trusted,
			remote: "[::ffff:10.0.0.2]:12345", forwarded: []string{"::ffff:203.0.113.50"}, want: "203.0.113.50",
		},
		{
			name: "IPv6 proxy and client", trusted: trusted,
			remote: "[fd00:30::2]:12345", forwarded: []string{"2001:db8::7"}, want: "2001:db8::7",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tt.remote
			for _, value := range tt.forwarded {
				req.Header.Add(remoteaddr.Header, value)
			}

			got := serve(remoteaddr.New(tt.trusted, "REST_TRUSTED_PROXIES", zap.NewNop()), req)

			assert.Equal(t, net.ParseIP(tt.want), got.IP)
		})
	}

	t.Run("zero address when nothing parses", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = "garbage"
		req.Header.Set(remoteaddr.Header, "203.0.113.50")

		got := serve(remoteaddr.New(trusted, "", nil), req)

		assert.Nil(t, got.IP)
	})

	t.Run("keeps the address an outer server resolved", func(t *testing.T) {
		outer := remoteaddr.New(trusted, "REST_TRUSTED_PROXIES", nil)
		inner := remoteaddr.New(nil, "SFU_TRUSTED_PROXIES", nil)
		var got net.IPAddr
		handler := outer.Middleware(inner.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got = remoteaddr.Get(r.Context())
		})))

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = "10.0.0.2:12345"
		req.Header.Set(remoteaddr.Header, "203.0.113.50")
		handler.ServeHTTP(httptest.NewRecorder(), req)

		assert.Equal(t, net.ParseIP("203.0.113.50"), got.IP)
	})
}

func TestResolver_Warning(t *testing.T) {
	t.Run("once per untrusted address that sends the header", func(t *testing.T) {
		core, logs := observer.New(zapcore.WarnLevel)
		r := remoteaddr.New(mustProxies(t, "10.0.0.0/8"), "REST_TRUSTED_PROXIES", zap.New(core))

		for range 3 {
			serve(r, forwardedRequest("192.0.2.1:1", "1.2.3.4"))
		}
		serve(r, forwardedRequest("192.0.2.2:1", "1.2.3.4"))
		serve(r, forwardedRequest("192.0.2.3:1", ""))       // no header
		serve(r, forwardedRequest("10.0.0.2:1", "1.2.3.4")) // trusted

		entries := logs.All()
		require.Len(t, entries, 2)
		assert.Equal(t, "192.0.2.1", entries[0].ContextMap()["address"])
		assert.Equal(t, "REST_TRUSTED_PROXIES", entries[0].ContextMap()["setting"])
		assert.Equal(t, "192.0.2.2", entries[1].ContextMap()["address"])
	})

	t.Run("for the first addresses only", func(t *testing.T) {
		core, logs := observer.New(zapcore.WarnLevel)
		r := remoteaddr.New(nil, "REST_TRUSTED_PROXIES", zap.New(core))

		for i := range remoteaddr.MaxWarnedAddresses + 5 {
			serve(r, forwardedRequest(fmt.Sprintf("192.0.2.%d:1", i+1), "1.2.3.4"))
		}

		assert.Len(t, logs.All(), remoteaddr.MaxWarnedAddresses)
	})
}

func TestGet(t *testing.T) {
	t.Run("returns zero IPAddr when not in context", func(t *testing.T) {
		got := remoteaddr.Get(t.Context())
		assert.Nil(t, got.IP)
	})
}

func forwardedRequest(remote, forwarded string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = remote
	if forwarded != "" {
		req.Header.Set(remoteaddr.Header, forwarded)
	}
	return req
}

func mustProxies(t *testing.T, text string) remoteaddr.Proxies {
	t.Helper()
	var p remoteaddr.Proxies
	require.NoError(t, p.UnmarshalText([]byte(text)))
	return p
}

func serve(r *remoteaddr.Resolver, req *http.Request) net.IPAddr {
	var got net.IPAddr
	r.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		got = remoteaddr.Get(req.Context())
	})).ServeHTTP(httptest.NewRecorder(), req)
	return got
}
