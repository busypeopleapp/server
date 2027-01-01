package files_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	filesMock "busypeople.tech/server/testhelpers/mocks/internals/files"
	storerMock "busypeople.tech/server/testhelpers/mocks/internals/storage/storer"
	wsMock "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

var (
	testFileID, _      = types.NewIDV7("0199aa00-0000-7000-8000-000000000001")
	testWorkspaceID, _ = types.NewIDV7("e076cc31-16e1-745c-b346-f6fd503c7bb7")
	testStorageID, _   = types.NewIDV7("a1ceab08-1e2d-7d47-a563-e68c1d685b28")
	testUploaderID, _  = types.NewIDV7("0199aa00-0000-7000-8000-0000000000ff")

	fileColumns = []string{
		"id", "workspace", "storage", "uploader", "status", "name", "mime_type",
		"declared_bytes", "size_bytes", "path", "content_hash", "created_at", "uploaded_at",
		"width", "height", "chat", "chat_message", "background", "profile_picture", "emoji",
		"removed_at",
	}

	variantColumns = []string{
		"id", "file", "kind", "width", "height", "mime_type", "size_bytes", "path", "created_at",
	}
)

type mocks struct {
	driver       *storerMock.Driver
	plans        *filesMock.Plans
	settings     *filesMock.Settings
	storage      *filesMock.Storage
	workspaces   *filesMock.Workspaces
	integrations *filesMock.IntegrationEvents
	read         pgxmock.PgxConnIface
	write        pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*files.Instance, mocks) {
	t.Helper()

	dbDriver, readMock, writeMock := testhelpers.GetTestDB(t)

	m := mocks{
		driver:       storerMock.NewDriver(t),
		plans:        filesMock.NewPlans(t),
		settings:     filesMock.NewSettings(t),
		storage:      filesMock.NewStorage(t),
		workspaces:   filesMock.NewWorkspaces(t),
		integrations: filesMock.NewIntegrationEvents(t),
		read:         readMock,
		write:        writeMock,
	}

	// Integration changes are tested where they are published.
	m.integrations.On("Publish", mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	i := files.New(
		m.plans,
		m.settings,
		m.storage,
		m.workspaces,
		m.integrations,
		dbDriver,
		zap.NewNop(),
	)

	t.Cleanup(func() {
		m.driver.AssertExpectations(t)
		m.plans.AssertExpectations(t)
		m.settings.AssertExpectations(t)
		m.storage.AssertExpectations(t)
		m.workspaces.AssertExpectations(t)
	})

	return i, m
}

// testDBFile returns a pending file row.
func testDBFile() *repository.File {
	return &repository.File{
		ID:            testFileID,
		Workspace:     testWorkspaceID,
		Storage:       testStorageID,
		Uploader:      types.NewNullIDV7FromIDV7(&testUploaderID),
		Status:        repository.FileStatusPending,
		Name:          "report.pdf",
		MimeType:      "application/pdf",
		DeclaredBytes: 1024,
		SizeBytes:     0,
		Path:          "workspaces/" + testWorkspaceID.String() + "/" + testFileID.String(),
		CreatedAt:     time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
}

func fileRowValues(f *repository.File) []any {
	return []any{
		f.ID, f.Workspace, f.Storage, f.Uploader, f.Status, f.Name, f.MimeType,
		f.DeclaredBytes, f.SizeBytes, f.Path, f.ContentHash, f.CreatedAt, f.UploadedAt,
		f.Width, f.Height, f.Chat, f.ChatMessage, f.Background, f.ProfilePicture, f.Emoji,
		f.RemovedAt,
	}
}

func fileRows(f *repository.File) *pgxmock.Rows {
	return pgxmock.NewRows(fileColumns).AddRow(fileRowValues(f)...)
}

// testWorkspace builds a workspace mock with explicit storage and quota
// assignments.
//
// It does not layer over testhelpers.GetTestWorkspace: testify answers
// from the first matching expectation, so a later On("Plan") registered
// on top of that helper's own would never be reached.
func testWorkspace(t testing.TB, storage, quota types.NullIDV7) *wsMock.Workspace {
	t.Helper()

	ws := wsMock.NewWorkspace(t)
	ws.On("ID").Return(testWorkspaceID).Maybe()
	ws.On("NullID").Return(types.NewNullIDV7FromIDV7(&testWorkspaceID)).Maybe()
	ws.On("Name").Return("Test Workspace").Maybe()
	ws.On("Slug").Return("test-slug").Maybe()
	ws.On("Description").Return("Test workspace description").Maybe()
	ws.On("Storage").Return(storage).Maybe()
	ws.On("Plan").Return(quota).Maybe()
	return ws
}

// testVariantRows builds a rendition result set.
func testVariantRows(rows ...*repository.FilesVariant) *pgxmock.Rows {
	out := pgxmock.NewRows(variantColumns)
	for _, v := range rows {
		out = out.AddRow(
			v.ID, v.File, v.Kind, v.Width, v.Height,
			v.MimeType, v.SizeBytes, v.Path, v.CreatedAt,
		)
	}
	return out
}

// anyArgs builds n wildcard argument matchers.
//
// pgxmock reads a missing WithArgs as "expects zero arguments", so every
// expectation for a parameterised query needs one even when the values
// themselves are not what the test is pinning down.
// captureArg is a pgxmock argument matcher that accepts any value and
// records it, for arguments the code under test generates itself.
type captureArg struct {
	value any
}

// Match implements pgxmock.Argument.
func (c *captureArg) Match(v any) bool {
	c.value = v
	return true
}

func anyArgs(n int) []any {
	args := make([]any, n)
	for i := range args {
		args[i] = pgxmock.AnyArg()
	}
	return args
}
