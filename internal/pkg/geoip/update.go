package geoip

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/oschwald/maxminddb-golang/v2"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/internal/pkg/storage/storer"
)

// ErrNoDatabase is returned when the default storage holds no database.
var ErrNoDatabase = errors.New("no GeoIP database stored")

// ErrRateLimited is returned when the source refused the download for
// too many of them (HTTP 429).
var ErrRateLimited = errors.New("GeoIP download rate limited")

// ErrDownload is returned when the source answered with an error.
var ErrDownload = errors.New("GeoIP download failed")

// ErrInvalidDatabase is returned when a downloaded file is not a usable
// MaxMind database.
var ErrInvalidDatabase = errors.New("invalid GeoIP database")

// State is what was stored, recorded next to the database ([StatePath]).
type State struct {
	// Source is where the database came from: [SourceGeoacumen] or
	// [SourceMaxMind].
	Source string `json:"source"`
	// Edition is the MaxMind edition; empty for Geoacumen.
	Edition string `json:"edition,omitempty"`
	// Version is the source's version of the file: its ETag (Geoacumen) or
	// its Last-Modified date (MaxMind).
	Version string `json:"version,omitempty"`
	// Checked is when the source was last checked successfully.
	Checked time.Time `json:"checked"`
}

// Reload loads the database stored in the default storage, replacing the
// one in use. [ErrNoDatabase] when none is stored; the storage's errors
// ([storage.ErrNoDefaultStorage]...) as they are.
func (i *Instance) Reload(ctx context.Context) error {
	_, drv, err := i.storage.DefaultDriver(ctx)
	if err != nil {
		return err
	}
	exists, err := drv.Exists(ctx, DatabasePath)
	if err != nil {
		return fmt.Errorf("failed to check the stored GeoIP database: %w", err)
	}
	if !exists {
		return ErrNoDatabase
	}
	rc, err := drv.Get(ctx, DatabasePath)
	if err != nil {
		return fmt.Errorf("failed to open the stored GeoIP database: %w", err)
	}
	defer func() { _ = rc.Close() }()
	data, err := readLimited(rc, i.opts.MaxSize)
	if err != nil {
		return fmt.Errorf("failed to read the stored GeoIP database: %w", err)
	}
	reader, err := openDatabase(data)
	if err != nil {
		return err
	}
	source := SourceGeoacumen
	if state, stateErr := readState(ctx, drv); stateErr == nil && state != nil {
		source = state.Source
	}
	i.install(reader, source)
	i.logger.Info("GeoIP database loaded", zap.String("source", source),
		zap.String("type", reader.Metadata.DatabaseType))
	return nil
}

// Update downloads the database when it is due: none stored, another
// source or edition set, or the stored one older than the update interval.
// It runs on one instance at a time (an advisory lock); it returns false
// when another instance holds the lock. A new database is stored in the
// default storage, loaded here, and announced to the other instances
// ([messages.GeoIPUpdated]). A failure keeps the database in use.
func (i *Instance) Update(ctx context.Context) (bool, error) {
	return db.RunExclusive(ctx, i.db, updateJob, func(ctx context.Context, tx pgx.Tx) error {
		return i.update(ctx, tx)
	})
}

// updateJob names the advisory lock of [Instance.Update].
const updateJob = "geoip.update"

// source is the database source the settings ask for.
type source struct {
	name      string
	edition   string
	accountID string
	key       string
}

func (i *Instance) update(ctx context.Context, tx pgx.Tx) error {
	src, err := i.currentSource(ctx)
	if err != nil {
		return err
	}
	_, drv, err := i.storage.DefaultDriver(ctx)
	if err != nil {
		if !errors.Is(err, storage.ErrNoDefaultStorage) {
			DatabaseUpdatesTotal.Inc(src.name, "storage_error")
		}
		return err
	}
	state, err := readState(ctx, drv)
	if err != nil {
		DatabaseUpdatesTotal.Inc(src.name, "storage_error")
		return err
	}
	exists, err := drv.Exists(ctx, DatabasePath)
	if err != nil {
		DatabaseUpdatesTotal.Inc(src.name, "storage_error")
		return fmt.Errorf("failed to check the stored GeoIP database: %w", err)
	}
	same := exists && state != nil && state.Source == src.name && state.Edition == src.edition
	if same && time.Since(state.Checked) < i.opts.Interval {
		return nil
	}
	known := ""
	if same {
		known = state.Version
	}

	var data []byte
	var version string
	if src.name == SourceMaxMind {
		data, version, err = i.fetchMaxMind(ctx, src, known)
	} else {
		data, version, err = i.fetchGeoacumen(ctx, known)
	}
	if err != nil {
		DatabaseUpdatesTotal.Inc(src.name, failureResult(err))
		return err
	}

	newState := State{Source: src.name, Edition: src.edition, Version: version, Checked: time.Now()}
	if data == nil {
		if err = writeState(ctx, drv, newState); err != nil {
			DatabaseUpdatesTotal.Inc(src.name, "storage_error")
			return err
		}
		DatabaseUpdatesTotal.Inc(src.name, "unchanged")
		DatabaseLastSuccessSeconds.Set(float64(time.Now().Unix()))
		return nil
	}
	return i.store(ctx, tx, drv, data, newState)
}

// store checks a downloaded database, stores it with its state, loads it
// and announces it to the other instances.
func (i *Instance) store(ctx context.Context, tx pgx.Tx, drv storer.Driver, data []byte, state State) error {
	reader, err := openDatabase(data)
	if err != nil {
		DatabaseUpdatesTotal.Inc(state.Source, "invalid")
		return err
	}
	if err = drv.Put(ctx, DatabasePath, bytes.NewReader(data)); err != nil {
		DatabaseUpdatesTotal.Inc(state.Source, "storage_error")
		return fmt.Errorf("failed to store the GeoIP database: %w", err)
	}
	if err = writeState(ctx, drv, state); err != nil {
		DatabaseUpdatesTotal.Inc(state.Source, "storage_error")
		return err
	}
	if _, err = i.broker.Publish(ctx, broker.ChannelSettings,
		messages.NewGeoIPUpdated(state.Source, state.Version), broker.WithTX(tx)); err != nil {
		return fmt.Errorf("failed to announce the GeoIP database: %w", err)
	}
	i.install(reader, state.Source)
	DatabaseUpdatesTotal.Inc(state.Source, "updated")
	DatabaseLastSuccessSeconds.Set(float64(time.Now().Unix()))
	i.logger.Info("GeoIP database updated", zap.String("source", state.Source),
		zap.String("version", state.Version), zap.String("type", reader.Metadata.DatabaseType))
	return nil
}

func (i *Instance) currentSource(ctx context.Context) (source, error) {
	account, err := i.settings.GetString(ctx, SettingsCategory, SettingsMaxMindAccountID, true)
	if err != nil {
		return source{}, fmt.Errorf("failed to read the MaxMind account ID: %w", err)
	}
	key, err := i.settings.GetString(ctx, SettingsCategory, SettingsMaxMindLicenseKey, true)
	if err != nil {
		return source{}, fmt.Errorf("failed to read the MaxMind license key: %w", err)
	}
	if account == "" || key == "" {
		return source{name: SourceGeoacumen}, nil
	}
	edition, err := i.settings.GetString(ctx, SettingsCategory, SettingsMaxMindEditionID, true)
	if err != nil {
		return source{}, fmt.Errorf("failed to read the MaxMind edition: %w", err)
	}
	return source{name: SourceMaxMind, edition: edition, accountID: account, key: key}, nil
}

// fetchGeoacumen downloads the Geoacumen database; nil data when its ETag
// is still known.
func (i *Instance) fetchGeoacumen(ctx context.Context, knownETag string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, i.opts.GeoacumenURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrDownload, err)
	}
	if knownETag != "" {
		req.Header.Set("If-None-Match", knownETag)
	}
	resp, err := i.opts.HTTPClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrDownload, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotModified {
		return nil, knownETag, nil
	}
	if err = statusError(resp.StatusCode); err != nil {
		return nil, "", err
	}
	data, err := readLimited(resp.Body, i.opts.MaxSize)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrDownload, err)
	}
	return data, resp.Header.Get("ETag"), nil
}

// fetchMaxMind downloads a MaxMind database (a tar.gz holding the .mmdb);
// nil data when its Last-Modified date is still the known one.
func (i *Instance) fetchMaxMind(ctx context.Context, src source, knownVersion string) ([]byte, string, error) {
	url := fmt.Sprintf(i.opts.MaxMindURL, src.edition)
	version := ""
	if knownVersion != "" {
		// A HEAD does not count against MaxMind's download limits.
		resp, err := i.maxMindRequest(ctx, http.MethodHead, url, src)
		if err != nil {
			return nil, "", err
		}
		_ = resp.Body.Close()
		if err = statusError(resp.StatusCode); err != nil {
			return nil, "", err
		}
		version = resp.Header.Get("Last-Modified")
		if version != "" && version == knownVersion {
			return nil, knownVersion, nil
		}
	}
	resp, err := i.maxMindRequest(ctx, http.MethodGet, url, src)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if err = statusError(resp.StatusCode); err != nil {
		return nil, "", err
	}
	if lm := resp.Header.Get("Last-Modified"); lm != "" {
		version = lm
	}
	data, err := extractDatabase(resp.Body, i.opts.MaxSize)
	if err != nil {
		return nil, "", err
	}
	return data, version, nil
}

func (i *Instance) maxMindRequest(ctx context.Context, method, url string, src source) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDownload, err)
	}
	// Go drops the credentials when the download redirects to another
	// host (MaxMind's presigned storage), as it should.
	req.SetBasicAuth(src.accountID, src.key)
	resp, err := i.opts.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDownload, err)
	}
	return resp, nil
}

func (i *Instance) install(reader *maxminddb.Reader, source string) {
	i.reader.Store(reader)
	for _, s := range []string{SourceGeoacumen, SourceMaxMind} {
		loaded := 0.0
		if s == source {
			loaded = 1
		}
		DatabaseLoaded.Set(loaded, s)
	}
}

// extractDatabase reads the first .mmdb file of a tar.gz archive.
func extractDatabase(r io.Reader, maxSize int64) ([]byte, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("%w: not a gzip archive: %w", ErrInvalidDatabase, err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		hdr, nextErr := tr.Next()
		if errors.Is(nextErr, io.EOF) {
			return nil, fmt.Errorf("%w: no .mmdb file in the archive", ErrInvalidDatabase)
		}
		if nextErr != nil {
			return nil, fmt.Errorf("%w: unreadable archive: %w", ErrInvalidDatabase, nextErr)
		}
		if hdr.Typeflag == tar.TypeReg && strings.HasSuffix(hdr.Name, ".mmdb") {
			return readLimited(tr, maxSize)
		}
	}
}

// openDatabase checks a database and opens it: a MaxMind DB of the second
// format version, whose records can be read.
func openDatabase(data []byte) (*maxminddb.Reader, error) {
	reader, err := maxminddb.OpenBytes(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidDatabase, err)
	}
	if reader.Metadata.BinaryFormatMajorVersion != 2 {
		return nil, fmt.Errorf("%w: format version %d", ErrInvalidDatabase, reader.Metadata.BinaryFormatMajorVersion)
	}
	var rec record
	if err = reader.Lookup(netip.MustParseAddr("1.1.1.1")).Decode(&rec); err != nil {
		return nil, fmt.Errorf("%w: unreadable records: %w", ErrInvalidDatabase, err)
	}
	return reader, nil
}

func readState(ctx context.Context, drv storer.Driver) (*State, error) {
	exists, err := drv.Exists(ctx, StatePath)
	if err != nil {
		return nil, fmt.Errorf("failed to check the GeoIP state: %w", err)
	}
	if !exists {
		return nil, nil //nolint:nilnil // no state yet
	}
	rc, err := drv.Get(ctx, StatePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open the GeoIP state: %w", err)
	}
	defer func() { _ = rc.Close() }()
	var state State
	if err = json.NewDecoder(io.LimitReader(rc, 1<<16)).Decode(&state); err != nil {
		// A broken state is like none: the next update rewrites it.
		return nil, nil //nolint:nilnil // see above
	}
	return &state, nil
}

func writeState(ctx context.Context, drv storer.Driver, state State) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("failed to encode the GeoIP state: %w", err)
	}
	if err = drv.Put(ctx, StatePath, bytes.NewReader(data)); err != nil {
		return fmt.Errorf("failed to store the GeoIP state: %w", err)
	}
	return nil
}

func readLimited(r io.Reader, maxSize int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxSize+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxSize {
		return nil, fmt.Errorf("%w: larger than %d bytes", ErrInvalidDatabase, maxSize)
	}
	return data, nil
}

func statusError(status int) error {
	switch {
	case status == http.StatusTooManyRequests:
		return ErrRateLimited
	case status < 200 || status > 299:
		return fmt.Errorf("%w: HTTP %d", ErrDownload, status)
	default:
		return nil
	}
}

func failureResult(err error) string {
	switch {
	case errors.Is(err, ErrRateLimited):
		return "rate_limited"
	case errors.Is(err, ErrInvalidDatabase):
		return "invalid"
	default:
		return "http_error"
	}
}
