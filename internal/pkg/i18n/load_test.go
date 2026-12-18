package i18n_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/pkg/types"
	mocks "busypeople.tech/server/testhelpers/mocks/internals/i18n"
)

func Test_locale_Load(t *testing.T) {
	locFR, errNew := i18n.NewLocale(
		"fr_FR",
		"test",
		"test",
		"👍",
		2,
		"n>1",
		"02/01/2006",
		"02/01/2006 15:04",
		"2 January 2006",
		"2 January 2006 15:04:05",
	)
	require.NoError(t, errNew)
	mockDB, errMock := pgxmock.NewConn()
	require.NoError(t, errMock)

	t.Run("happy path", func(t *testing.T) {
		mockDB.ExpectQuery("-- name: SelectAllForLocale").
			WithArgs(locFR.Code()).
			WillReturnRows(
				pgxmock.NewRows([]string{
					"id",
					"locale",
					"test domain",
					"test context",
					"message",
					"message_plural",
					"translations",
				}).
					// Get
					AddRow(types.NewIDV7Random(), locFR.Code(), nil, nil, "single message db", nil, []string{"from db 1"}).

					// GetN
					AddRow(types.NewIDV7Random(), locFR.Code(), nil, nil, "plural message db", "plural message db 2", []string{"from db 2", "from db 3"}).

					// GetC
					AddRow(types.NewIDV7Random(), locFR.Code(), nil, "test context", "single message db", nil, []string{"from db 4"}).

					// GetNC
					AddRow(types.NewIDV7Random(), locFR.Code(), nil, "test context", "plural message db", "plural message db 2", []string{"from db 5", "from db 6"}).

					// GetD
					AddRow(types.NewIDV7Random(), locFR.Code(), "test domain", nil, "single message db", nil, []string{"from db 7"}).

					// GetDN
					AddRow(types.NewIDV7Random(), locFR.Code(), "test domain", nil, "plural message db", "plural message db 2", []string{"from db 8", "from db 9"}).

					// GetDC
					AddRow(types.NewIDV7Random(), locFR.Code(), "test domain", "test context", "single message db", nil, []string{"from db 10"}).

					// GetDNC
					AddRow(types.NewIDV7Random(), locFR.Code(), "test domain", "test context", "plural message db", "plural message db 2", []string{"from db 11", "from db 12"}),
			).Times(1)

		require.NoError(t, locFR.Load(t.Context(), repository.New(mockDB)))

		// Values from embed PO are correctly loaded
		assert.Equal(t, "depuis statique 1", locFR.Get("single message static"))
		assert.Equal(t, "depuis statique 2", locFR.GetN("plural message static", "plural message static 2", 1))
		assert.Equal(t, "depuis statique 3", locFR.GetN("plural message static", "plural message static 2", 2))
		assert.Equal(t, "depuis statique 4", locFR.GetC("test context", "single message static"))
		assert.Equal(
			t,
			"depuis statique 5",
			locFR.GetCN("test context", "plural message static", "plural message static 2", 1),
		)
		assert.Equal(
			t,
			"depuis statique 6",
			locFR.GetCN("test context", "plural message static", "plural message static 2", 2),
		)
		assert.Equal(t, "depuis statique 7", locFR.GetD("test domain", "single message static"))
		assert.Equal(
			t,
			"depuis statique 8",
			locFR.GetDN("test domain", "plural message static", "plural message static 2", 1),
		)
		assert.Equal(
			t,
			"depuis statique 9",
			locFR.GetDN("test domain", "plural message static", "plural message static 2", 2),
		)
		assert.Equal(t, "depuis statique 10", locFR.GetDC("test domain", "test context", "single message static"))
		assert.Equal(
			t,
			"depuis statique 11",
			locFR.GetDCN("test domain", "test context", "plural message static", "plural message static 2", 1),
		)
		assert.Equal(
			t,
			"depuis statique 12",
			locFR.GetDCN("test domain", "test context", "plural message static", "plural message static 2", 2),
		)

		// Values from DB are correctly loaded
		assert.Equal(t, "from db 1", locFR.Get("single message db"))
		assert.Equal(t, "from db 2", locFR.GetN("plural message db", "plural message db 2", 1))
		assert.Equal(t, "from db 3", locFR.GetN("plural message db", "plural message db 2", 2))
		assert.Equal(t, "from db 4", locFR.GetC("test context", "single message db"))
		assert.Equal(t, "from db 5", locFR.GetCN("test context", "plural message db", "plural message db 2", 1))
		assert.Equal(t, "from db 6", locFR.GetCN("test context", "plural message db", "plural message db 2", 2))
		assert.Equal(t, "from db 7", locFR.GetD("test domain", "single message db"))
		assert.Equal(t, "from db 8", locFR.GetDN("test domain", "plural message db", "plural message db 2", 1))
		assert.Equal(t, "from db 9", locFR.GetDN("test domain", "plural message db", "plural message db 2", 2))
		assert.Equal(t, "from db 10", locFR.GetDC("test domain", "test context", "single message db"))
		assert.Equal(
			t,
			"from db 11",
			locFR.GetDCN("test domain", "test context", "plural message db", "plural message db 2", 1),
		)
		assert.Equal(
			t,
			"from db 12",
			locFR.GetDCN("test domain", "test context", "plural message db", "plural message db 2", 2),
		)
	})

	t.Run("fails to read dir", func(t *testing.T) {
		embed := mocks.NewEmbeddedFS(t)
		embed.On("ReadDir", "fr_FR").Return(nil, errors.New("kaboom"))

		err := locFR.Load(t.Context(), repository.New(mockDB), embed)
		require.Error(t, err, "should have returned an error")
		require.ErrorContains(t, err, "kaboom", "should have returned the right error")
	})

	t.Run("fails to open file", func(t *testing.T) {
		embed := mocks.NewEmbeddedFS(t)
		entry := mocks.NewEmbeddedDirEntry(t)

		entry.On("Name").Return("test.po")

		embed.On("ReadDir", "fr_FR").Return([]i18n.EmbeddedDirEntry{entry}, nil)
		embed.On("Open", "fr_FR/test.po").Return(nil, errors.New("yes, rico, kaaboom"))

		err := locFR.Load(t.Context(), repository.New(mockDB), embed)
		require.Error(t, err, "should have returned an error")
		require.ErrorContains(t, err, "yes, rico, kaaboom", "should have returned the right error")
	})

	t.Run("fails to parse file", func(t *testing.T) {
		embed := mocks.NewEmbeddedFS(t)
		entry := mocks.NewEmbeddedDirEntry(t)
		data, err := os.ReadFile("testdata/unknown_keyword.po")
		require.NoError(t, err)
		rdr := io.NopCloser(bytes.NewBuffer(data))

		entry.On("Name").Return("test.po")

		embed.On("ReadDir", "fr_FR").Return([]i18n.EmbeddedDirEntry{entry}, nil)
		embed.On("Open", "fr_FR/test.po").Return(rdr, nil)

		err = locFR.Load(t.Context(), repository.New(mockDB), embed)
		require.Error(t, err, "should have returned an error")
		require.ErrorContains(
			t,
			err,
			"failed to parse embed file fr_FR/test.po: unknown keyword",
			"should have returned the right error",
		)
	})

	t.Run("no domain in PO", func(t *testing.T) {
		embed := mocks.NewEmbeddedFS(t)
		entry := mocks.NewEmbeddedDirEntry(t)
		data, err := os.ReadFile("testdata/example1.po")
		require.NoError(t, err)
		rdr := io.NopCloser(bytes.NewBuffer(data))

		entry.On("Name").Return("test.po")

		embed.On("ReadDir", "fr_FR").Return([]i18n.EmbeddedDirEntry{entry}, nil)
		embed.On("Open", "fr_FR/test.po").Return(rdr, nil)

		err = locFR.Load(t.Context(), repository.New(mockDB), embed)
		require.Error(t, err, "should have returned an error")
		require.ErrorContains(
			t,
			err,
			"fr_FR/test.po: file has no X-BusyPeople-Domain",
			"should have returned the right error",
		)
	})

	t.Run("db error", func(t *testing.T) {
		mockDB.ExpectQuery("-- name: SelectAllForLocale").
			WithArgs(locFR.Code()).
			Times(1).
			WillReturnError(errors.New("ho dear, we are in trouble"))

		err := locFR.Load(t.Context(), repository.New(mockDB))
		require.Error(t, err, "should have returned an error")
		require.ErrorContains(t, err, "ho dear, we are in trouble", "should have returned the right error")
	})
}

type MockFileInfo struct {
	FileName    string
	IsDirectory bool
}

func (mfi MockFileInfo) Name() string       { return mfi.FileName }
func (mfi MockFileInfo) Size() int64        { return int64(8) }
func (mfi MockFileInfo) Mode() os.FileMode  { return os.ModePerm }
func (mfi MockFileInfo) ModTime() time.Time { return time.Now() }
func (mfi MockFileInfo) IsDir() bool        { return mfi.IsDirectory }
func (mfi MockFileInfo) Sys() any           { return nil }

func TestGetPOFileForDomain(t *testing.T) {
	tests := []struct {
		domain  string
		want    string
		wantErr bool
	}{
		{domain: "default", want: "default.po"},
		{domain: "test domain", want: "test_domain.po"},
		{domain: "My-Custom Domain", want: "my_custom_domain.po"},
		{domain: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.domain, func(t *testing.T) {
			got, err := i18n.GetPOFileForDomain(tt.domain)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
