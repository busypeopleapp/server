// Package geoip locates IP addresses (country, region, city) from a
// MaxMind-format database, kept in the instance's default storage and
// downloaded weekly by one instance.
package geoip

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/oschwald/maxminddb-golang/v2"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
)

// SourceGeoacumen is the free, country-only database used when no MaxMind
// account is set.
const SourceGeoacumen = "geoacumen"

// SourceMaxMind is a MaxMind database, downloaded with the instance's
// MaxMind account.
const SourceMaxMind = "maxmind"

// DatabasePath is where the database is stored in the default storage.
const DatabasePath = "geoip/current.mmdb"

// StatePath is where what was stored (source, version, date) is recorded
// in the default storage, next to the database.
const StatePath = "geoip/current.json"

// Location is where an IP address is. Unknown parts are empty.
type Location struct {
	// Country is the ISO 3166-1 alpha-2 code of the country.
	Country string
	// Region is the English name of the first subdivision (state,
	// region...).
	Region string
	// City is the English name of the city.
	City string
}

// Options are the addresses and timings of the downloads. [DefaultOptions]
// gives the real ones; tests point them to their own servers.
type Options struct {
	// GeoacumenURL is the address of the Geoacumen country database.
	GeoacumenURL string
	// MaxMindURL is the MaxMind download address, with %s for the edition.
	MaxMindURL string
	// HTTPClient makes the downloads.
	HTTPClient *http.Client
	// Interval is how old the stored database may get before a download is
	// tried.
	Interval time.Duration
	// CheckPeriod is how often the stored database's age is checked.
	CheckPeriod time.Duration
	// RetryPeriod is how often loading is retried while no database is
	// loaded (no default storage yet, or nothing stored).
	RetryPeriod time.Duration
	// StartDelay is how long after start the first load is tried, for the
	// storages to be up.
	StartDelay time.Duration
	// MaxSize is the largest database accepted, in bytes.
	MaxSize int64
}

// Instance locates IP addresses. Safe for concurrent use.
type Instance struct {
	broker   Broker
	settings Settings
	storage  Storage
	db       db.Handler
	logger   *zap.Logger
	opts     Options

	reader atomic.Pointer[maxminddb.Reader]
	reload atomic.Bool

	trigger chan struct{}
	cancel  context.CancelFunc
	done    sync.WaitGroup
}

// DefaultOptions are the real download addresses and a weekly update.
func DefaultOptions() Options {
	return Options{
		GeoacumenURL: "https://raw.githubusercontent.com/geoacumen/geoacumen-country/master/Geoacumen-Country.mmdb",
		MaxMindURL:   "https://download.maxmind.com/geoip/databases/%s/download?suffix=tar.gz",
		HTTPClient:   &http.Client{Timeout: 10 * time.Minute},
		Interval:     7 * 24 * time.Hour,
		CheckPeriod:  time.Hour,
		RetryPeriod:  time.Minute,
		StartDelay:   5 * time.Second,
		MaxSize:      1 << 30,
	}
}

// New creates the GeoIP instance. No database is loaded until [Instance.Reload]
// or the background loop runs.
func New(
	broker Broker,
	settings Settings,
	storage Storage,
	dbHandler db.Handler,
	logger *zap.Logger,
	opts Options,
) *Instance {
	return &Instance{
		broker:   broker,
		settings: settings,
		storage:  storage,
		db:       dbHandler,
		logger:   log.ComponentLogger(logger, "geoip"),
		opts:     opts,
		trigger:  make(chan struct{}, 1),
	}
}

// Lookup locates an IP address. It answers false for a nil, private,
// loopback, link-local, multicast or unspecified address, when no database
// is loaded, or when the database does not know the address's country.
func (i *Instance) Lookup(ip net.IP) (Location, bool) {
	if !Public(ip) {
		return Location{}, false
	}
	reader := i.reader.Load()
	if reader == nil {
		return Location{}, false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return Location{}, false
	}
	var rec record
	if err := reader.Lookup(addr.Unmap()).Decode(&rec); err != nil {
		i.logger.Debug("failed to look an address up", zap.Error(err))
		return Location{}, false
	}
	if rec.Country.ISOCode == "" {
		return Location{}, false
	}
	loc := Location{Country: rec.Country.ISOCode, City: rec.City.Names["en"]}
	if len(rec.Subdivisions) > 0 {
		loc.Region = rec.Subdivisions[0].Names["en"]
	}
	return loc, true
}

// Loaded tells whether a database is loaded.
func (i *Instance) Loaded() bool {
	return i.reader.Load() != nil
}

// Public tells whether an IP address can be located: not nil, private,
// loopback, link-local, multicast or unspecified.
func Public(ip net.IP) bool {
	return len(ip) > 0 &&
		!ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() &&
		!ip.IsLinkLocalMulticast() && !ip.IsInterfaceLocalMulticast() &&
		!ip.IsMulticast() && !ip.IsUnspecified()
}

// record is the part of a MaxMind City or Country record read.
type record struct {
	Country struct {
		ISOCode string `maxminddb:"iso_code"`
	} `maxminddb:"country"`
	Subdivisions []struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"subdivisions"`
	City struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"city"`
}
