package geoip_test

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/geoip"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_Lookup(t *testing.T) {
	i, m := getInstance(t, "", "")

	t.Run("nothing is located without a database", func(t *testing.T) {
		_, ok := i.Lookup(net.ParseIP("81.2.69.160"))
		assert.False(t, ok)
	})

	m.files.files[geoip.DatabasePath] = testDatabase(t)
	require.NoError(t, i.Reload(t.Context()))
	require.True(t, i.Loaded())

	t.Run("a known address gives its country, region and city", func(t *testing.T) {
		loc, ok := i.Lookup(net.ParseIP("81.2.69.160"))
		require.True(t, ok)
		assert.Equal(t, geoip.Location{Country: "GB", Region: "England", City: "London"}, loc)
	})

	t.Run("an IPv4 address in IPv6 form is found", func(t *testing.T) {
		loc, ok := i.Lookup(net.ParseIP("::ffff:81.2.69.160"))
		require.True(t, ok)
		assert.Equal(t, "GB", loc.Country)
	})

	t.Run("a country-only record leaves region and city empty", func(t *testing.T) {
		loc, ok := i.Lookup(net.ParseIP("2.125.160.216"))
		require.True(t, ok)
		assert.Equal(t, geoip.Location{Country: "FR"}, loc)
	})

	t.Run("an unknown address is not located", func(t *testing.T) {
		_, ok := i.Lookup(net.ParseIP("8.8.8.8"))
		assert.False(t, ok)
	})

	for _, ip := range []string{"10.1.2.3", "192.168.1.1", "127.0.0.1", "::1", "169.254.1.1", "fe80::1", "0.0.0.0", "fd00::1"} {
		t.Run("a non public address is not located: "+ip, func(t *testing.T) {
			_, ok := i.Lookup(net.ParseIP(ip))
			assert.False(t, ok)
		})
	}

	t.Run("a nil address is not located", func(t *testing.T) {
		_, ok := i.Lookup(nil)
		assert.False(t, ok)
	})
}

func TestInstance_Reload(t *testing.T) {
	t.Run("nothing stored", func(t *testing.T) {
		i, _ := getInstance(t, "", "")
		require.ErrorIs(t, i.Reload(t.Context()), geoip.ErrNoDatabase)
		assert.False(t, i.Loaded())
	})

	t.Run("no default storage", func(t *testing.T) {
		i, m := getInstance(t, "", "")
		m.storage.ExpectedCalls = nil
		m.storage.On("DefaultDriver", mock.Anything).Return(types.IDV7{}, nil, storage.ErrNoDefaultStorage)
		require.ErrorIs(t, i.Reload(t.Context()), storage.ErrNoDefaultStorage)
	})

	t.Run("a broken file is refused", func(t *testing.T) {
		i, m := getInstance(t, "", "")
		m.files.files[geoip.DatabasePath] = []byte("not a database")
		require.ErrorIs(t, i.Reload(t.Context()), geoip.ErrInvalidDatabase)
		assert.False(t, i.Loaded())
	})
}

func TestInstance_Update_Geoacumen(t *testing.T) {
	db := testDatabase(t)

	serve := func(t *testing.T, handler http.HandlerFunc) string {
		t.Helper()
		srv := httptest.NewServer(handler)
		t.Cleanup(srv.Close)
		return srv.URL
	}

	t.Run("a first download is stored, loaded and announced", func(t *testing.T) {
		url := serve(t, func(w http.ResponseWriter, r *http.Request) {
			assert.Empty(t, r.Header.Get("If-None-Match"))
			w.Header().Set("ETag", `"v1"`)
			_, _ = w.Write(db)
		})
		i, m := getInstance(t, url, "")
		m.expectLock(true)
		m.geoacumen()
		var published messages.Message
		m.broker.On("Publish", mock.Anything, broker.ChannelSettings, mock.Anything, mock.Anything).
			Run(func(a mock.Arguments) { published, _ = a.Get(2).(messages.Message) }).
			Return(types.IDV7{}, nil).Once()
		m.write.ExpectCommit()

		ran, err := i.Update(t.Context())
		require.NoError(t, err)
		assert.True(t, ran)
		assert.Equal(t, db, m.files.get(geoip.DatabasePath))
		var state geoip.State
		require.NoError(t, json.Unmarshal(m.files.get(geoip.StatePath), &state))
		assert.Equal(t, geoip.SourceGeoacumen, state.Source)
		assert.Equal(t, `"v1"`, state.Version)
		assert.WithinDuration(t, time.Now(), state.Checked, time.Minute)
		assert.Equal(t, &messages.GeoIPUpdated{Source: geoip.SourceGeoacumen, Version: `"v1"`}, published)
		assert.True(t, i.Loaded())
	})

	t.Run("an unchanged file is not downloaded again", func(t *testing.T) {
		url := serve(t, func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, `"v1"`, r.Header.Get("If-None-Match"))
			w.WriteHeader(http.StatusNotModified)
		})
		i, m := getInstance(t, url, "")
		m.files.files[geoip.DatabasePath] = db
		old := time.Now().Add(-8 * 24 * time.Hour)
		m.files.files[geoip.StatePath] = stateJSON(t, geoip.State{
			Source: geoip.SourceGeoacumen, Version: `"v1"`, Checked: old,
		})
		m.expectLock(true)
		m.geoacumen()
		m.write.ExpectCommit()

		_, err := i.Update(t.Context())
		require.NoError(t, err)
		var state geoip.State
		require.NoError(t, json.Unmarshal(m.files.get(geoip.StatePath), &state))
		assert.True(t, state.Checked.After(old))
		assert.Equal(t, `"v1"`, state.Version)
	})

	t.Run("a recent check is not repeated", func(t *testing.T) {
		var calls atomic.Int32
		url := serve(t, func(http.ResponseWriter, *http.Request) { calls.Add(1) })
		i, m := getInstance(t, url, "")
		m.files.files[geoip.DatabasePath] = db
		m.files.files[geoip.StatePath] = stateJSON(t, geoip.State{
			Source: geoip.SourceGeoacumen, Version: `"v1"`, Checked: time.Now().Add(-time.Hour),
		})
		m.expectLock(true)
		m.geoacumen()
		m.write.ExpectCommit()

		_, err := i.Update(t.Context())
		require.NoError(t, err)
		assert.Zero(t, calls.Load())
	})

	t.Run("a rate limit keeps what is stored", func(t *testing.T) {
		url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
		})
		i, m := getInstance(t, url, "")
		m.expectLock(true)
		m.geoacumen()
		m.write.ExpectRollback()

		_, err := i.Update(t.Context())
		require.ErrorIs(t, err, geoip.ErrRateLimited)
		assert.Nil(t, m.files.get(geoip.DatabasePath))
		assert.False(t, i.Loaded())
	})

	t.Run("an HTTP error keeps what is stored", func(t *testing.T) {
		url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
		})
		i, m := getInstance(t, url, "")
		m.expectLock(true)
		m.geoacumen()
		m.write.ExpectRollback()

		_, err := i.Update(t.Context())
		require.ErrorIs(t, err, geoip.ErrDownload)
	})

	t.Run("a bad file is refused", func(t *testing.T) {
		url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("<html>not a database</html>"))
		})
		i, m := getInstance(t, url, "")
		m.expectLock(true)
		m.geoacumen()
		m.write.ExpectRollback()

		_, err := i.Update(t.Context())
		require.ErrorIs(t, err, geoip.ErrInvalidDatabase)
		assert.Nil(t, m.files.get(geoip.DatabasePath))
	})

	t.Run("another instance updating is left alone", func(t *testing.T) {
		i, m := getInstance(t, "http://127.0.0.1:1", "")
		m.expectLock(false)
		m.write.ExpectRollback()

		ran, err := i.Update(t.Context())
		require.NoError(t, err)
		assert.False(t, ran)
	})

	t.Run("no default storage", func(t *testing.T) {
		i, m := getInstance(t, "http://127.0.0.1:1", "")
		m.storage.ExpectedCalls = nil
		m.storage.On("DefaultDriver", mock.Anything).Return(types.IDV7{}, nil, storage.ErrNoDefaultStorage)
		m.expectLock(true)
		m.geoacumen()
		m.write.ExpectRollback()

		_, err := i.Update(t.Context())
		require.ErrorIs(t, err, storage.ErrNoDefaultStorage)
	})
}

func TestInstance_Update_MaxMind(t *testing.T) {
	db := testDatabase(t)
	archive := tarGz(t, db)
	const lastModified = "Tue, 08 Dec 2026 12:00:00 GMT"

	type hits struct{ head, get atomic.Int32 }
	serve := func(t *testing.T, h *hits) string {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, pass, ok := r.BasicAuth()
			if !ok || user != "42" || pass != "secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			assert.True(t, strings.HasPrefix(r.URL.Path, "/GeoLite2-City/"), r.URL.Path)
			w.Header().Set("Last-Modified", lastModified)
			if r.Method == http.MethodHead {
				h.head.Add(1)
				return
			}
			h.get.Add(1)
			_, _ = w.Write(archive)
		}))
		t.Cleanup(srv.Close)
		return srv.URL + "/%s/download?suffix=tar.gz"
	}

	t.Run("the archive's database is stored with its date", func(t *testing.T) {
		var h hits
		i, m := getInstance(t, "", serve(t, &h))
		m.expectLock(true)
		m.maxMind()
		m.broker.On("Publish", mock.Anything, broker.ChannelSettings, mock.Anything, mock.Anything).
			Return(types.IDV7{}, nil).Once()
		m.write.ExpectCommit()

		_, err := i.Update(t.Context())
		require.NoError(t, err)
		assert.Equal(t, db, m.files.get(geoip.DatabasePath))
		var state geoip.State
		require.NoError(t, json.Unmarshal(m.files.get(geoip.StatePath), &state))
		assert.Equal(t, geoip.State{
			Source: geoip.SourceMaxMind, Edition: "GeoLite2-City", Version: lastModified, Checked: state.Checked,
		}, state)
		assert.Zero(t, h.head.Load())
		assert.Equal(t, int32(1), h.get.Load())
		loc, ok := i.Lookup(net.ParseIP("81.2.69.1"))
		require.True(t, ok)
		assert.Equal(t, "London", loc.City)
	})

	t.Run("a known date is checked with a HEAD only", func(t *testing.T) {
		var h hits
		i, m := getInstance(t, "", serve(t, &h))
		m.files.files[geoip.DatabasePath] = db
		m.files.files[geoip.StatePath] = stateJSON(t, geoip.State{
			Source: geoip.SourceMaxMind, Edition: "GeoLite2-City", Version: lastModified,
			Checked: time.Now().Add(-8 * 24 * time.Hour),
		})
		m.expectLock(true)
		m.maxMind()
		m.write.ExpectCommit()

		_, err := i.Update(t.Context())
		require.NoError(t, err)
		assert.Equal(t, int32(1), h.head.Load())
		assert.Zero(t, h.get.Load())
	})

	t.Run("switching from Geoacumen downloads at once", func(t *testing.T) {
		var h hits
		i, m := getInstance(t, "", serve(t, &h))
		m.files.files[geoip.DatabasePath] = db
		m.files.files[geoip.StatePath] = stateJSON(t, geoip.State{
			Source: geoip.SourceGeoacumen, Version: `"v1"`, Checked: time.Now(),
		})
		m.expectLock(true)
		m.maxMind()
		m.broker.On("Publish", mock.Anything, broker.ChannelSettings, mock.Anything, mock.Anything).
			Return(types.IDV7{}, nil).Once()
		m.write.ExpectCommit()

		_, err := i.Update(t.Context())
		require.NoError(t, err)
		assert.Equal(t, int32(1), h.get.Load())
	})

	t.Run("an archive without a database is refused", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("not gzip"))
		}))
		t.Cleanup(srv.Close)
		i, m := getInstance(t, "", srv.URL+"/%s")
		m.expectLock(true)
		m.maxMind()
		m.write.ExpectRollback()

		_, err := i.Update(t.Context())
		require.ErrorIs(t, err, geoip.ErrInvalidDatabase)
	})
}

func TestInstance_Start(t *testing.T) {
	i, m := getInstance(t, "http://127.0.0.1:1", "", func(o *geoip.Options) {
		o.StartDelay = time.Millisecond
		o.CheckPeriod = time.Hour
	})
	m.files.files[geoip.DatabasePath] = testDatabase(t)
	// Another instance holds the update lock.
	m.expectLock(false)
	m.write.ExpectRollback()

	i.Start()
	t.Cleanup(i.Stop)
	require.Eventually(t, i.Loaded, 5*time.Second, 10*time.Millisecond)
	loc, ok := i.Lookup(net.ParseIP("81.2.69.1"))
	require.True(t, ok)
	assert.Equal(t, "GB", loc.Country)
	require.Eventually(t, func() bool { return m.write.ExpectationsWereMet() == nil },
		5*time.Second, 10*time.Millisecond)
}

func stateJSON(t *testing.T, state geoip.State) []byte {
	t.Helper()
	data, err := json.Marshal(state)
	require.NoError(t, err)
	return data
}
