package files_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/testhelpers"
)

// expectUploadLinks sets the upload link secret and duration.
func expectUploadLinks(m mocks, secret string, duration time.Duration) {
	m.settings.On(
		"GetString", mock.Anything, settings.FilesCategory, settings.FilesUploadURLSecret,
	).Return(secret, nil).Maybe()
	m.settings.On(
		"GetDuration", mock.Anything, settings.FilesCategory, settings.FilesUploadURLDuration,
	).Return(duration, nil).Maybe()
}

func Test_Instance_UploadToken(t *testing.T) {
	t.Run("a pending file gets a token valid for the setting's duration", func(t *testing.T) {
		i, m := getInstance(t)
		expectUploadLinks(m, "secret", time.Hour)

		token, expires, err := i.UploadToken(t.Context(), files.FromDB(testDBFile()))
		require.NoError(t, err)
		assert.NotEmpty(t, token)
		assert.WithinDuration(t, time.Now().Add(time.Hour), expires, 2*time.Second)
	})

	t.Run("a file that has its content gets none", func(t *testing.T) {
		i, _ := getInstance(t)

		row := testDBFile()
		row.Status = repository.FileStatusReady
		_, _, err := i.UploadToken(t.Context(), files.FromDB(row))
		require.ErrorIs(t, err, files.ErrNotPending)
	})

	t.Run("without a secret, no token is made", func(t *testing.T) {
		i, m := getInstance(t)
		expectUploadLinks(m, "", time.Hour)

		_, _, err := i.UploadToken(t.Context(), files.FromDB(testDBFile()))
		require.Error(t, err)
	})
}

func Test_Instance_UploadWithToken(t *testing.T) {
	token := func(t *testing.T, i *files.Instance, row *repository.File) string {
		t.Helper()
		tok, _, err := i.UploadToken(t.Context(), files.FromDB(row))
		require.NoError(t, err)
		return tok
	}

	t.Run("the body may not pass the declared size", func(t *testing.T) {
		i, m := getInstance(t)
		expectUploadLinks(m, "secret", time.Hour)

		row := testDBFile()
		row.DeclaredBytes = 8
		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(row)).
			Times(1)
		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(row)).
			Times(1)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Twice()
		expectMaxSize(m, 1<<20)
		m.driver.On("Put", mock.Anything, row.Path, mock.Anything).
			Return(nil).
			Run(drainReader(t)).
			Once()
		m.driver.On("Delete", mock.Anything, row.Path).Return(nil).Once()

		tooLarge := testhelpers.WatchMetric(t, "bp_files_uploads_total", "result", "too_large")
		got, err := i.UploadWithToken(t.Context(), token(t, i, row), strings.NewReader("%PDF-1.4 and much more"))
		require.ErrorIs(t, err, files.ErrTooLarge)
		tooLarge(1)
		assert.Nil(t, got)
	})

	t.Run("a token for another declared size is refused", func(t *testing.T) {
		i, m := getInstance(t)
		expectUploadLinks(m, "secret", time.Hour)

		tok := token(t, i, testDBFile())
		row := testDBFile()
		row.DeclaredBytes = 4096
		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(row)).
			Times(1)

		_, err := i.UploadWithToken(t.Context(), tok, strings.NewReader("%PDF-1.4"))
		require.ErrorIs(t, err, files.ErrInvalidUploadToken)
	})

	t.Run("a forged, malformed or expired token is refused before any read", func(t *testing.T) {
		i, m := getInstance(t)
		expectUploadLinks(m, "secret", time.Hour)
		good := token(t, i, testDBFile())
		payload, _, _ := strings.Cut(good, ".")

		other, otherMocks := getInstance(t)
		expectUploadLinks(otherMocks, "another secret", time.Hour)
		forged := token(t, other, testDBFile())

		expired, expiredMocks := getInstance(t)
		expectUploadLinks(expiredMocks, "secret", -time.Minute)
		stale := token(t, expired, testDBFile())

		for _, tok := range []string{"", "nodot", payload + ".AAAA", payload + "!.x", forged, stale} {
			_, err := i.UploadWithToken(t.Context(), tok, strings.NewReader("%PDF-1.4"))
			require.ErrorIs(t, err, files.ErrInvalidUploadToken, tok)
		}
	})
}
