package exports_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/exports"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// Two servers can build the same export: the job's lock goes with the
// connection that holds it, not with the build. Whatever the slower one
// does once the other marked the export ready, its archive must stay.
func Test_Instance_Build_concurrent(t *testing.T) {
	for name, putErr := range map[string]error{
		"the slower server finishes after the export is ready": nil,
		"the slower server's upload fails after it is ready":   errors.New("connection reset"),
	} {
		t.Run(name, func(t *testing.T) {
			b := newBuild(t)
			slow, slowMocks := getInstance(t)
			fast, fastMocks := getInstance(t)
			paused := &pausedDriver{
				Driver: localDriver(t, b.root), err: putErr,
				written: make(chan struct{}), resume: make(chan struct{}),
			}

			b.expectClaim(slowMocks, paused, nil)
			b.expectArchive(slowMocks)
			if putErr == nil {
				slowMocks.write.ExpectBegin()
				slowMocks.write.ExpectQuery("-- name: MarkWorkspaceExportReady ").
					WithArgs(b.storage, pgxmock.AnyArg(), testhelpers.PgxMockAnyTime{}, b.export.ID, pgxmock.AnyArg()).
					WillReturnRows(pgxmock.NewRows(exportColumns)) // not pending any more
				slowMocks.write.ExpectRollback()
			}
			b.expectClaim(fastMocks, localDriver(t, b.root), nil)
			b.expectArchive(fastMocks)
			var ready string
			b.expectReady(fastMocks, &ready)
			fastMocks.write.ExpectCommit()

			slowErr := make(chan error, 1)
			go func() { slowErr <- slow.Build(t.Context(), b.export) }()
			select {
			case <-paused.written:
			case err := <-slowErr:
				require.NoError(t, err, "the slower build ended before its upload")
			}
			require.NoError(t, fast.Build(t.Context(), b.export))
			before, err := os.ReadFile(filepath.Join(b.root, ready))
			require.NoError(t, err)
			close(paused.resume)
			require.Error(t, <-slowErr)

			after, err := os.ReadFile(filepath.Join(b.root, ready))
			require.NoError(t, err, "the archive of a ready export must stay")
			assert.Equal(t, before, after)
			assert.Equal(t, []string{ready}, b.stored(), "the slower server deletes its own archive")
		})
	}
}

// A commit can succeed on the database and still return an error, its
// answer lost: the export may be ready, so its archive must stay.
func Test_Instance_Build_unknownCommit(t *testing.T) {
	b := newBuild(t)
	i, m := getInstance(t)
	b.expectClaim(m, localDriver(t, b.root), nil)
	b.expectArchive(m)
	var ready string
	b.expectReady(m, &ready)
	m.write.ExpectCommit().WillReturnError(io.ErrUnexpectedEOF)
	m.write.ExpectRollback()

	require.ErrorIs(t, i.Build(t.Context(), b.export), io.ErrUnexpectedEOF)
	assert.FileExists(t, filepath.Join(b.root, ready))
}

// A crashed attempt cannot delete what it wrote: the next one does.
func Test_Instance_Build_previousAttempt(t *testing.T) {
	b := newBuild(t)
	i, m := getInstance(t)
	drv := localDriver(t, b.root)
	left := "exports/" + b.workspace.String() + "/left.zip"
	require.NoError(t, drv.Put(t.Context(), left, strings.NewReader("half an archive")))
	b.expectClaim(m, drv, &left)
	b.expectArchive(m)
	var ready string
	b.expectReady(m, &ready)
	m.write.ExpectCommit()

	require.NoError(t, i.Build(t.Context(), b.export))
	assert.Equal(t, []string{ready}, b.stored())
}

// An export another server finished is not built again, nor is an attempt
// counted.
func Test_Instance_BuildOnce_superseded(t *testing.T) {
	b := newBuild(t)
	i, m := getInstance(t)
	m.write.ExpectBegin()
	m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("workspaces.exports").
		WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
	m.write.ExpectQuery("-- name: SelectPendingWorkspaceExports ").WithArgs(int32(5)).
		WillReturnRows(exportRows(exportRow{
			id: b.export.ID, workspace: b.workspace, user: b.requester, requestedBy: b.requester, status: "pending",
		}))
	m.workspaces.On("Get", mock.Anything, b.workspace).Return(testhelpers.GetTestWorkspace(t), nil).Once()
	m.storage.On("DefaultDriver", mock.Anything).Return(b.storage, localDriver(t, b.root), nil).Once()
	m.users.On("Get", mock.Anything, b.requester).Return(testhelpers.GetTestUser(t, b.requester), nil).Once()
	m.write.ExpectQuery("-- name: ClaimWorkspaceExport ").WithArgs(b.storage, pgxmock.AnyArg(), b.export.ID).
		WillReturnRows(pgxmock.NewRows([]string{"storage", "path"}))
	m.write.ExpectCommit()

	n, err := i.BuildOnce(t.Context())
	require.NoError(t, err)
	assert.Zero(t, n)
	assert.Empty(t, b.stored())
}

// build is an export to build, by one server or several on one storage.
type build struct {
	t                    *testing.T
	export               exports.Export
	storage              types.IDV7
	workspace, requester types.IDV7
	root                 string
}

func newBuild(t *testing.T) build {
	t.Helper()
	ws, requester := testhelpers.GetTestWorkspace(t).ID(), types.NewIDV7Random()
	return build{
		t: t, storage: types.NewIDV7Random(), workspace: ws, requester: requester, root: t.TempDir(),
		export: exports.Export{
			ID: types.NewIDV7Random(), Workspace: types.NewNullIDV7FromIDV7(&ws), User: requester,
			RequestedBy: requester, Status: exports.StatusPending,
		},
	}
}

// stored are the paths of the archives in the storage.
func (b build) stored() []string {
	b.t.Helper()
	files, err := filepath.Glob(filepath.Join(b.root, "exports", "*", "*"))
	require.NoError(b.t, err)
	for n, f := range files {
		files[n], err = filepath.Rel(b.root, f)
		require.NoError(b.t, err)
	}
	return files
}

// expectClaim expects a server to claim the export, whose previous attempt
// wrote to a path, if any.
func (b build) expectClaim(m mocks, drv storer.Driver, previous *string) {
	m.workspaces.On("Get", mock.Anything, b.workspace).Return(testhelpers.GetTestWorkspace(b.t), nil).Once()
	m.storage.On("DefaultDriver", mock.Anything).Return(b.storage, drv, nil).Once()
	m.users.On("Get", mock.Anything, b.requester).Return(testhelpers.GetTestUser(b.t, b.requester), nil).Once()
	var storageID *types.IDV7
	if previous != nil {
		storageID = &b.storage
		m.storage.On("Driver", b.storage).Return(drv, nil).Once()
	}
	m.write.ExpectQuery("-- name: ClaimWorkspaceExport ").WithArgs(b.storage, pgxmock.AnyArg(), b.export.ID).
		WillReturnRows(claimRows(storageID, previous))
}

// expectArchive expects a server to read what goes in the archive.
func (b build) expectArchive(m mocks) {
	m.workspaces.On("Get", mock.Anything, b.workspace).Return(testhelpers.GetTestWorkspace(b.t), nil).Maybe()
	page := types.NewIDV7Random()
	expectArchive(m, b.workspace, b.requester, page, types.NewIDV7Random(), types.NewIDV7Random())
	m.documents.On("LatestContent", mock.Anything, page).
		Return(json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[`+
			`{"type":"customEmoji","attrs":{"shortcode":"gone"}}]}]}`), nil).Once()
	m.files.On("GetContent", mock.Anything, mock.Anything).
		Return(io.NopCloser(strings.NewReader("file bytes")), nil).Once()
}

// expectReady expects a server to mark the export ready, noting the path
// it gives, up to the commit.
func (b build) expectReady(m mocks, path *string) {
	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: MarkWorkspaceExportReady ").
		WithArgs(b.storage, pgxmock.AnyArg(), testhelpers.PgxMockAnyTime{}, b.export.ID, captured{path}).
		WillReturnRows(exportRows(exportRow{
			id: b.export.ID, workspace: b.workspace, user: b.requester, requestedBy: b.requester, status: "ready",
			storage: types.NewNullIDV7FromIDV7(&b.storage), path: new("p"), size: new(int64(1)),
			readyAt: &testNow, expiresAt: &testNow,
		}))
	m.write.ExpectQuery("-- name: SelectExportActiveMember ").WithArgs(b.workspace, b.requester).
		WillReturnRows(pgxmock.NewRows([]string{"member"}).AddRow(false))
	m.mailing.On("Enabled", mock.Anything).Return(false).Once()
}

// captured matches any text argument, keeping it.
type captured struct{ value *string }

func (c captured) Match(v any) bool {
	s, ok := v.(string)
	if ok {
		*c.value = s
	}
	return ok
}

// pausedDriver writes objects, then holds each Put until resume is closed,
// and makes it return err.
type pausedDriver struct {
	storer.Driver

	err             error
	written, resume chan struct{}
}

func (d *pausedDriver) Put(ctx context.Context, path string, content io.Reader) error {
	if err := d.Driver.Put(ctx, path, content); err != nil {
		return err
	}
	close(d.written)
	<-d.resume
	return d.err
}
