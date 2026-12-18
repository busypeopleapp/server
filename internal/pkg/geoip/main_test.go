package geoip_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/geoip"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	geoipMocks "busypeople.tech/server/testhelpers/mocks/internals/geoip"
)

type mocks struct {
	broker   *geoipMocks.Broker
	settings *geoipMocks.Settings
	storage  *geoipMocks.Storage
	write    pgxmock.PgxConnIface
	files    *memDriver
}

// getInstance builds an instance whose default storage is an in-memory
// one, downloading from the given test server addresses.
func getInstance(
	t *testing.T,
	geoacumenURL, maxMindURL string,
	change ...func(*geoip.Options),
) (*geoip.Instance, *mocks) {
	t.Helper()
	dbHandler, _, write := testhelpers.GetTestDB(t)
	m := &mocks{
		broker:   geoipMocks.NewBroker(t),
		settings: geoipMocks.NewSettings(t),
		storage:  geoipMocks.NewStorage(t),
		write:    write,
		files:    &memDriver{files: map[string][]byte{}},
	}
	m.storage.On("DefaultDriver", mock.Anything).Return(types.IDV7{}, m.files, nil).Maybe()
	opts := geoip.DefaultOptions()
	opts.GeoacumenURL = geoacumenURL
	opts.MaxMindURL = maxMindURL
	opts.HTTPClient = &http.Client{Timeout: 5 * time.Second}
	for _, c := range change {
		c(&opts)
	}
	i := geoip.New(m.broker, m.settings, m.storage, dbHandler, zap.NewNop(), opts)
	return i, m
}

// expectLock expects the update's advisory lock, taken or not.
func (m *mocks) expectLock(locked bool) {
	m.write.ExpectBegin()
	m.write.ExpectQuery("pg_try_advisory_xact_lock").WithArgs("geoip.update").
		WillReturnRows(m.write.NewRows([]string{"locked"}).AddRow(locked))
}

// geoacumen makes the settings ask for the Geoacumen database.
func (m *mocks) geoacumen() {
	m.settings.On("GetString", mock.Anything, geoip.SettingsCategory, geoip.SettingsMaxMindAccountID, true).
		Return("", nil).Once()
	m.settings.On("GetString", mock.Anything, geoip.SettingsCategory, geoip.SettingsMaxMindLicenseKey, true).
		Return("", nil).Once()
}

// maxMind makes the settings ask for the GeoLite2-City edition.
func (m *mocks) maxMind() {
	m.settings.On("GetString", mock.Anything, geoip.SettingsCategory, geoip.SettingsMaxMindAccountID, true).
		Return("42", nil).Once()
	m.settings.On("GetString", mock.Anything, geoip.SettingsCategory, geoip.SettingsMaxMindLicenseKey, true).
		Return("secret", nil).Once()
	m.settings.On("GetString", mock.Anything, geoip.SettingsCategory, geoip.SettingsMaxMindEditionID, true).
		Return("GeoLite2-City", nil).Once()
}

// testDatabase builds a small MaxMind City database: 81.2.69.0/24 in
// London, England, GB, and 2.125.160.0/24 in FR with no city.
func testDatabase(t *testing.T) []byte {
	t.Helper()
	tree, err := mmdbwriter.New(mmdbwriter.Options{DatabaseType: "Test-City", RecordSize: 24})
	require.NoError(t, err)
	_, london, err := net.ParseCIDR("81.2.69.0/24")
	require.NoError(t, err)
	require.NoError(t, tree.Insert(london, mmdbtype.Map{
		"country": mmdbtype.Map{"iso_code": mmdbtype.String("GB")},
		"subdivisions": mmdbtype.Slice{
			mmdbtype.Map{"names": mmdbtype.Map{"en": mmdbtype.String("England")}},
		},
		"city": mmdbtype.Map{"names": mmdbtype.Map{"en": mmdbtype.String("London")}},
	}))
	_, france, err := net.ParseCIDR("2.125.160.0/24")
	require.NoError(t, err)
	require.NoError(t, tree.Insert(france, mmdbtype.Map{
		"country": mmdbtype.Map{"iso_code": mmdbtype.String("FR")},
	}))
	var buf bytes.Buffer
	_, err = tree.WriteTo(&buf)
	require.NoError(t, err)
	return buf.Bytes()
}

// tarGz wraps a database as MaxMind serves it.
func tarGz(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	require.NoError(t, tw.WriteHeader(&tar.Header{
		Name: "GeoLite2-City_20261212/", Typeflag: tar.TypeDir, Mode: 0o755,
	}))
	require.NoError(t, tw.WriteHeader(&tar.Header{
		Name: "GeoLite2-City_20261212/GeoLite2-City.mmdb", Typeflag: tar.TypeReg,
		Mode: 0o644, Size: int64(len(data)),
	}))
	_, err := tw.Write(data)
	require.NoError(t, err)
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	return buf.Bytes()
}

// memDriver is an in-memory storage driver.
type memDriver struct {
	mtx   sync.Mutex
	files map[string][]byte
}

func (d *memDriver) Delete(_ context.Context, path string) error {
	d.mtx.Lock()
	defer d.mtx.Unlock()
	delete(d.files, path)
	return nil
}

func (d *memDriver) Exists(_ context.Context, path string) (bool, error) {
	d.mtx.Lock()
	defer d.mtx.Unlock()
	_, ok := d.files[path]
	return ok, nil
}

func (d *memDriver) Get(_ context.Context, path string) (io.ReadCloser, error) {
	d.mtx.Lock()
	defer d.mtx.Unlock()
	return io.NopCloser(bytes.NewReader(d.files[path])), nil
}

func (d *memDriver) Put(_ context.Context, path string, content io.Reader) error {
	data, err := io.ReadAll(content)
	if err != nil {
		return err
	}
	d.mtx.Lock()
	defer d.mtx.Unlock()
	d.files[path] = data
	return nil
}

func (d *memDriver) get(path string) []byte {
	d.mtx.Lock()
	defer d.mtx.Unlock()
	return d.files[path]
}
