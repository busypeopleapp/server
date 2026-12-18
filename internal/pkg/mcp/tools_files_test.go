package mcp_test

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// testFile is a file of the test workspace: an image with dimensions
// when width is positive.
func testFile(
	t testing.TB,
	id types.IDV7,
	name, mimeType string,
	status repository.FileStatus,
	width int32,
) *files.File {
	t.Helper()
	row := &repository.File{
		ID:            id,
		Workspace:     testhelpers.GetTestWorkspace(t).ID(),
		Status:        status,
		Name:          name,
		MimeType:      mimeType,
		DeclaredBytes: 3,
		SizeBytes:     3,
	}
	if width > 0 {
		row.Width, row.Height = db.FromInt4(width), db.FromInt4(width/2)
	}
	return files.FromDB(row)
}

// expectLinkBase answers the workspace's link base.
func (m *mocks) expectLinkBase(t testing.TB) documents.LinkBase {
	t.Helper()
	links := documents.LinkBase{Domain: "example", Workspace: testhelpers.GetTestWorkspace(t).ID()}
	m.documents.On("LinkBase", mock.Anything, mock.Anything).Return(links, nil).Maybe()
	return links
}

func Test_UploadFile(t *testing.T) {
	t.Run("an image is uploaded, and its Markdown shows it", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		links := m.expectLinkBase(t)
		id := types.NewIDV7Random()
		m.files.On("Create", mock.Anything, mock.MatchedBy(func(p files.CreateParams) bool {
			return p.Name == "shot [1].png" && p.MimeType == "image/png" && p.DeclaredBytes == 3 && p.Uploader == userID
		})).Return(testFile(t, id, "shot [1].png", "image/png", repository.FileStatusPending, 0), nil).Once()
		m.files.On("Upload", mock.Anything, id, mock.Anything).
			Return(testFile(t, id, "shot [1].png", "image/png", repository.FileStatusReady, 640), nil).Once()

		var out mcp.FileRef
		res := call(t, h, "upload_file", map[string]any{
			"name":      "shot [1].png",
			"mime_type": "image/png",
			"content":   base64.StdEncoding.EncodeToString([]byte("abc")),
		}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, "ready", out.Status)
		assert.True(t, out.Image)
		assert.Equal(t, int32(640), out.Width)
		assert.Equal(t, `![shot \[1\].png](`+links.FileLink(id)+")", out.Markdown)
		assert.Equal(t, "file", m.calls[0].Target.Type)
	})

	t.Run("refused content is not kept", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		id := types.NewIDV7Random()
		m.files.On("Create", mock.Anything, mock.Anything).
			Return(testFile(t, id, "a.png", "image/png", repository.FileStatusPending, 0), nil).Once()
		m.files.On("Upload", mock.Anything, id, mock.Anything).Return(nil, files.ErrContentMismatch).Once()
		m.files.On("Delete", mock.Anything, id).Return(nil).Once()

		res := call(t, h, "upload_file", map[string]any{
			"name": "a.png", "mime_type": "image/png", "content": base64.RawStdEncoding.EncodeToString([]byte("abc")),
		}, nil)
		require.True(t, res.IsError)
		assert.Contains(t, toolText(res), "does not match its media type")
	})

	t.Run("past 5 MiB, or not base64, nothing is registered", func(t *testing.T) {
		for _, content := range []string{
			base64.StdEncoding.EncodeToString(make([]byte, mcp.MaxInlineUpload+1)),
			"not base64!",
		} {
			h, m := getHandler(t)
			m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
			m.expectToolCall()
			res := call(
				t,
				h,
				"upload_file",
				map[string]any{"name": "a.bin", "mime_type": "application/pdf", "content": content},
				nil,
			)
			require.True(t, res.IsError)
		}
	})
}

func Test_CreateUpload(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	links := m.expectLinkBase(t)
	id := types.NewIDV7Random()
	pending := testFile(t, id, "talk.pdf", "application/pdf", repository.FileStatusPending, 0)
	m.files.On("Create", mock.Anything, mock.MatchedBy(func(p files.CreateParams) bool {
		return p.DeclaredBytes == 9_000_000
	})).Return(pending, nil).Once()
	expires := time.Date(2026, 12, 18, 17, 0, 0, 0, time.UTC)
	m.files.On("UploadToken", mock.Anything, pending).Return("tok.sig", expires, nil).Once()

	var out mcp.CreateUploadOutput
	res := call(t, h, "create_upload", map[string]any{
		"name": "talk.pdf", "mime_type": "application/pdf", "size": 9_000_000,
	}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, "https://api.example/files/uploads/tok.sig", out.UploadURL)
	assert.Equal(t, "2026-12-18T17:00:00Z", out.ExpiresAt)
	assert.Equal(t, "pending", out.File.Status)
	assert.Equal(t, "[talk.pdf]("+links.FileLink(id)+")", out.File.Markdown)
}

func Test_GetFile(t *testing.T) {
	t.Run("a file of the workspace", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		m.expectLinkBase(t)
		id := types.NewIDV7Random()
		m.files.On("Get", mock.Anything, id).
			Return(testFile(t, id, "a.pdf", "application/pdf", repository.FileStatusReady, 0), nil).Once()

		var out mcp.FileRef
		res := call(t, h, "get_file", map[string]any{"file": id.String()}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.False(t, out.Image)
		assert.Equal(t, "ready", out.Status)
	})

	t.Run("another workspace's file reads as missing", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		id := types.NewIDV7Random()
		m.files.On("Get", mock.Anything, id).Return(files.FromDB(&repository.File{
			ID: id, Workspace: types.NewIDV7Random(), Status: repository.FileStatusReady,
		}), nil).Once()

		res := call(t, h, "get_file", map[string]any{"file": id.String()}, nil)
		require.True(t, res.IsError)
		assert.Contains(t, toolText(res), "no such file")
	})
}

func Test_CreateTask_Files(t *testing.T) {
	setup := func(t *testing.T) (*mcp.Handler, *mocks, *planning, *[]documents.NewBlock) {
		t.Helper()
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		m.expectNicknames(false)
		p := newPlanning(t, m, false)
		p.visible(m)
		m.expectLinkBase(t)
		m.emoji.On("List", mock.Anything, mock.Anything).Return(nil, nil).Maybe()
		m.db.ExpectBegin()
		descID := types.NewIDV7Random()
		m.documents.On("CreateDescription", mock.Anything, p.projectID, documents.ProfileTaskDescription,
			mock.Anything, mock.Anything).Return(documents.Document{ID: descID}, nil).Once()
		var blocks []documents.NewBlock
		m.documents.On("CreateVersion", mock.Anything, mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
			blocks = args.Get(1).(documents.CreateVersionParams).Blocks
		}).Return(func(_ context.Context, v documents.CreateVersionParams, _ ...pgx.Tx) (documents.Version, error) {
			if strings.Contains(string(v.Blocks[0].Content), "attachment") {
				return documents.Version{}, errors.Join(errors.New("failed to create version"),
					errors.New(documents.ErrInvalidBlock.Error()+": file x does not exist"), documents.ErrInvalidBlock)
			}
			return documents.Version{}, nil
		}).Once()
		return h, m, p, &blocks
	}

	t.Run("short file links become an image, its width kept, and an attachment", func(t *testing.T) {
		h, m, p, blocks := setup(t)
		m.projects.On("CreateTask", mock.Anything, mock.Anything, mock.Anything).
			Return(projects.Task{ID: types.NewIDV7Random(), Number: 1, Project: p.projectID}, nil).Once()
		m.db.ExpectCommit()
		image, pdf := types.NewIDV7Random(), types.NewIDV7Random()
		res := call(t, h, "create_task", map[string]any{
			"project": p.projectID.String(), "name": "Files",
			"description": "![Mockup](file:" + image.String() + "){width=320}\n\n[spec.pdf](file:" + pdf.String() + ")",
		}, nil)
		require.False(t, res.IsError, toolText(res))
		require.Len(t, *blocks, 2)
		assert.JSONEq(
			t,
			`{"type":"image","attrs":{"busypeople.file":"`+image.String()+`","alt":"Mockup","displayWidth":320}}`,
			string((*blocks)[0].Content),
		)
		assert.Contains(t, string((*blocks)[1].Content), `"type":"attachment"`)
	})

	t.Run("a file the description may not hold is refused, named", func(t *testing.T) {
		h, m, p, _ := setup(t)
		m.db.ExpectRollback()
		res := call(t, h, "create_task", map[string]any{
			"project": p.projectID.String(), "name": "Files",
			"description": "[spec.pdf](file:" + types.NewIDV7Random().String() + ")",
		}, nil)
		require.True(t, res.IsError)
		assert.Contains(t, toolText(res), "file x does not exist")
	})
}
