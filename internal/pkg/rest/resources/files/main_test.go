package files_test

import (
	"testing"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	filesPkg "busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resources/files"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	filesMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/files"
)

var (
	testFileID, _       = types.NewIDV7("0199aa00-0000-7000-8000-000000000001")
	testWorkspaceID, _  = types.NewIDV7("e076cc31-16e1-745c-b346-f6fd503c7bb7")
	otherWorkspaceID, _ = types.NewIDV7("e076cc31-16e1-745c-b346-f6fd503c7bb8")
	testStorageID, _    = types.NewIDV7("a1ceab08-1e2d-7d47-a563-e68c1d685b28")
)

type mocks struct {
	chats *filesMocks.Chats
	files *filesMocks.Files
}

func getInstance(t testing.TB) (*files.Resources, *mocks) {
	t.Helper()

	m := mocks{
		chats: filesMocks.NewChats(t),
		files: filesMocks.NewFiles(t),
	}

	t.Cleanup(func() {
		m.files.AssertExpectations(t)
	})

	return files.New(m.files, m.chats, zap.NewNop()), &m
}

// readyFile builds a file that has its content, in testWorkspaceID.
func readyFile(t testing.TB, workspace types.IDV7) *filesPkg.File {
	t.Helper()

	uploaded := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	return filesPkg.FromDB(&repository.File{
		ID:            testFileID,
		Workspace:     workspace,
		Storage:       testStorageID,
		Status:        repository.FileStatusReady,
		Name:          "report.pdf",
		MimeType:      "application/pdf",
		DeclaredBytes: 14,
		SizeBytes:     14,
		Path:          "workspaces/" + workspace.String() + "/" + testFileID.String(),
		ContentHash:   []byte{0xde, 0xad, 0xbe, 0xef},
		CreatedAt:     time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		UploadedAt:    db.FromTime(uploaded),
	})
}

// pendingFile builds a file still awaiting its content.
func pendingFile(t testing.TB, workspace types.IDV7) *filesPkg.File {
	t.Helper()

	return filesPkg.FromDB(&repository.File{
		ID:            testFileID,
		Workspace:     workspace,
		Storage:       testStorageID,
		Status:        repository.FileStatusPending,
		Name:          "report.pdf",
		MimeType:      "application/pdf",
		DeclaredBytes: 1024,
		Path:          "workspaces/" + workspace.String() + "/" + testFileID.String(),
		CreatedAt:     time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	})
}

// wsUser builds the embedded auth state a request carries once the
// workspace and auth middlewares have run.
func wsUser(t testing.TB) workspace.AuthenticatedWorkspaceUser {
	t.Helper()

	// embedlit suggests eliding these type names, which does not
	// compile: Go allows that for slice, array and map elements only,
	// never for struct fields.
	//nolint:modernize // see above
	return workspace.AuthenticatedWorkspaceUser{
		ValidWorkspace: workspace.ValidWorkspace{WorkspaceID: testWorkspaceID},
		AuthenticatedUser: auth.AuthenticatedUser{
			MaybeAuthenticatedUser: auth.MaybeAuthenticatedUser{User: testhelpers.GetTestUser(t)},
		},
	}
}
