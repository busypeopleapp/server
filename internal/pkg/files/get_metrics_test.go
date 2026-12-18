package files_test

import (
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/testhelpers"
)

func TestInstance_GetContent_CountsBytesRead(t *testing.T) {
	i, m := getInstance(t)
	row := testDBFile()
	row.Status = repository.FileStatusReady
	f := files.FromDB(row)

	m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
	m.driver.On("Get", mock.Anything, row.Path).Return(io.NopCloser(strings.NewReader("hello world")), nil).Once()

	opened := testhelpers.WatchMetric(t, "bp_files_downloads_total", "kind", "content")
	read := testhelpers.WatchMetric(t, "bp_files_downloads_bytes_total", "kind", "content")
	r, err := i.GetContent(t.Context(), f)
	require.NoError(t, err)
	opened(1)
	read(0)

	b, err := io.ReadAll(r)
	require.NoError(t, err)
	assert.Equal(t, "hello world", string(b))
	require.NoError(t, r.Close())
	read(11)
}

func TestInstance_GetVariantContent_CountsBytesCopied(t *testing.T) {
	i, m := getInstance(t)
	row := testDBFile()
	row.Status = repository.FileStatusReady
	f := files.FromDB(row)
	v := files.VariantFromDB(&repository.FilesVariant{File: row.ID, Path: row.Path + "-320"})

	m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
	m.driver.On("Get", mock.Anything, row.Path+"-320").Return(io.NopCloser(strings.NewReader("thumb")), nil).Once()

	read := testhelpers.WatchMetric(t, "bp_files_downloads_bytes_total", "kind", "variant")
	r, err := i.GetVariantContent(t.Context(), f, v)
	require.NoError(t, err)
	var out strings.Builder
	n, err := io.Copy(&out, r)
	require.NoError(t, err)
	assert.Equal(t, int64(5), n)
	read(5)
}
