package integrations_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/integrations"
)

func Test_SignWebhook(t *testing.T) {
	body := []byte(`{"id":"e","type":"task.created"}`)
	got := integrations.SignWebhook("secret", 1700000000, body)

	mac := hmac.New(sha256.New, []byte("secret"))
	mac.Write([]byte("1700000000." + string(body)))
	assert.Equal(t, "v1="+hex.EncodeToString(mac.Sum(nil)), got)

	assert.NotEqual(t, got, integrations.SignWebhook("other", 1700000000, body), "another secret")
	assert.NotEqual(t, got, integrations.SignWebhook("secret", 1700000001, body), "another time")
	assert.NotEqual(t, got, integrations.SignWebhook("secret", 1700000000, []byte("{}")), "another body")
}

// Test_SignWebhook_vector checks the signature test vector shared with
// the integrations SDK (pkg/integration, TestSignVector): the server and
// the SDK sign alike.
func Test_SignWebhook_vector(t *testing.T) {
	body := []byte(`{"id":"0193b8c4-7e2a-7c3d-9f00-5b1e2a3c4d5e","type":"bot.mentioned"}`)
	assert.Equal(t,
		"v1=18d12ee4a6affc7e44073b0cf4cf73c959a915b3ab77f4b53099089fdd3b642c",
		integrations.SignWebhook("test-signing-secret", 1765190520, body),
	)
}

func Test_RetryDelay(t *testing.T) {
	// within d ± 20%
	within := func(t *testing.T, d, want time.Duration) {
		t.Helper()
		assert.GreaterOrEqual(t, d, time.Duration(float64(want)*0.8))
		assert.LessOrEqual(t, d, time.Duration(float64(want)*1.2))
	}
	for attempt, want := range map[int]time.Duration{
		1: 30 * time.Second, 2: time.Minute, 3: 2 * time.Minute, 4: 4 * time.Minute,
		7: 32 * time.Minute, 8: time.Hour, 20: time.Hour, 1000: time.Hour,
	} {
		t.Run(strconv.Itoa(attempt), func(t *testing.T) {
			for range 50 {
				within(t, integrations.RetryDelay(attempt), want)
			}
		})
	}

	t.Run("a day of retries", func(t *testing.T) {
		// The schedule keeps trying through the retry window: about 30
		// attempts within a day.
		var total time.Duration
		n := 0
		for total < integrations.RetryWindow {
			n++
			total += integrations.RetryDelay(n)
		}
		assert.Greater(t, n, 20)
		assert.Less(t, n, 40)
	})
}

func Test_HTTPWebhookSender(t *testing.T) {
	var got *http.Request
	var gotBody []byte
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		gotBody, _ = io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
		case "/fail":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(srv.Close)
	roots := srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	s := integrations.NewHTTPWebhookSender(roots)

	t.Run("a round trip, signed", func(t *testing.T) {
		got, gotBody = nil, nil
		body := []byte(`{"type":"task.created"}`)
		ts := time.Now().Unix()
		h := http.Header{}
		h.Set(integrations.HeaderEvent, "task.created")
		h.Set(integrations.HeaderEventID, "0190b8c4-0000-7000-8000-000000000000")
		h.Set(integrations.HeaderTimestamp, strconv.FormatInt(ts, 10))
		h.Set(integrations.HeaderSignature, integrations.SignWebhook("secret", ts, body))
		status, err := s.Send(t.Context(), srv.URL+"/hook", h, body, integrations.ReachPrivate)
		require.NoError(t, err)
		assert.Equal(t, http.StatusNoContent, status)
		require.NotNil(t, got)
		assert.Equal(t, http.MethodPost, got.Method)
		assert.Equal(t, body, gotBody)
		assert.Equal(t, "task.created", got.Header.Get(integrations.HeaderEvent))
		// What an integration checks: the signature of the timestamp and body.
		sentTS, err := strconv.ParseInt(got.Header.Get(integrations.HeaderTimestamp), 10, 64)
		require.NoError(t, err)
		assert.Equal(t, integrations.SignWebhook("secret", sentTS, gotBody),
			got.Header.Get(integrations.HeaderSignature))
	})

	t.Run("an error status", func(t *testing.T) {
		status, err := s.Send(t.Context(), srv.URL+"/fail", http.Header{}, []byte("{}"), integrations.ReachPrivate)
		require.NoError(t, err)
		assert.Equal(t, http.StatusServiceUnavailable, status)
	})

	t.Run("redirects are not followed", func(t *testing.T) {
		status, err := s.Send(t.Context(), srv.URL+"/redirect", http.Header{}, []byte("{}"), integrations.ReachPrivate)
		require.NoError(t, err)
		assert.Equal(t, http.StatusFound, status)
	})

	t.Run("private addresses are refused unless allowed", func(t *testing.T) {
		got = nil
		_, err := s.Send(t.Context(), srv.URL+"/hook", http.Header{}, []byte("{}"), integrations.ReachPublic)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "address not allowed")
		assert.Nil(t, got)
	})

	t.Run("https only", func(t *testing.T) {
		_, err := s.Send(t.Context(), "http://bot.example/hook", http.Header{}, []byte("{}"), integrations.ReachPrivate)
		require.Error(t, err)
	})

	t.Run("http on a local address for local integrations", func(t *testing.T) {
		plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
		t.Cleanup(plain.Close)
		status, err := s.Send(t.Context(), plain.URL+"/hook", http.Header{}, []byte("{}"), integrations.ReachLocal)
		require.NoError(t, err)
		assert.Equal(t, http.StatusNoContent, status)
	})
}
