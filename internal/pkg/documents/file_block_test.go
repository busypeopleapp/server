package documents_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/pkg/types"
)

// readyFile builds a ready file row in `workspace`.
func readyFile(workspace types.IDV7, mimeType string, width, height pgtype.Int4) *files.File {
	return files.FromDB(&repository.File{
		ID:         types.NewIDV7Random(),
		Workspace:  workspace,
		Status:     repository.FileStatusReady,
		Name:       "report.pdf",
		MimeType:   mimeType,
		SizeBytes:  4096,
		UploadedAt: db.FromTime(time.Now()),
		Width:      width,
		Height:     height,
	})
}

// blockAttrs decodes the attrs of a stored block's content.
type blockAttrs struct {
	Attrs map[string]any `json:"attrs"`
}

// fileBlock builds an incoming block referencing `fileID`, with the
// extra attrs merged in.
func fileBlock(t testing.TB, bt documents.BlockType, fileID types.IDV7, extra map[string]any) documents.NewBlock {
	t.Helper()
	attrs := map[string]any{documents.BlockFileAttr: fileID.String()}
	maps.Copy(attrs, extra)
	content, err := json.Marshal(map[string]any{"type": string(bt), "attrs": attrs})
	require.NoError(t, err)
	return documents.NewBlock{BlockType: bt, Content: content}
}

// displayWidthBlock builds an image block on the given file with
// `attrs.displayWidth` set to `value`.
func displayWidthBlock(value any) func(t testing.TB, f *files.File) documents.NewBlock {
	return func(t testing.TB, f *files.File) documents.NewBlock {
		return fileBlock(t, documents.BlockTypeImage, f.ID(), map[string]any{"displayWidth": value})
	}
}

// expectFileBlockPrelude wires the lock and the version lookup (no
// previous version) shared by every case.
func expectFileBlockPrelude(t testing.TB, m mocks, docID, wsID types.IDV7) {
	t.Helper()
	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: SelectDocumentByIDForUpdate").
		WithArgs(docID).
		WillReturnRows(m.write.NewRows(documentRowColumns).
			AddRow(docRow{ID: docID, Workspace: wsID, Name: "Spec"}.values()...))
	m.write.ExpectQuery("-- name: SelectMaxDocumentVersion").
		WithArgs(docID).
		WillReturnRows(m.write.NewRows([]string{"max_version"}).AddRow(int32(0)))
}

func Test_Instance_CreateVersion_FileBlocks(t *testing.T) {
	pid := types.NewIDV7Random()
	docID := types.NewIDV7Random()
	wsID := types.NewIDV7Random()
	actor := types.NewIDV7Random()

	t.Run("files nested in a block are stamped and recorded", func(t *testing.T) {
		i, m := getInstance(t)
		expectFileBlockPrelude(t, m, docID, wsID)

		img := readyFile(wsID, "image/png", db.FromInt4(640), db.FromInt4(480))
		doc := readyFile(wsID, "application/pdf", pgtype.Int4{}, pgtype.Int4{})
		// The image is used twice: its file is read once.
		m.files.On("Get", mock.Anything, img.ID(), mock.Anything).Return(img, nil).Once()
		m.files.On("Get", mock.Anything, doc.ID(), mock.Anything).Return(doc, nil).Once()

		stored := &captureArg{}
		rowID := types.NewIDV7Random()
		// A callout is not a file block: no file of its own.
		expectReferences(m, docID)
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeCallout, stored, pgxmock.AnyArg(), pgxmock.AnyArg(),
				types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).
				AddRow(rowID, repository.DocumentBlockTypeCallout, []byte(`{}`), pgtype.Text{},
					types.NullIDV7{}, time.Now(), time.Now(), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}))
		m.write.ExpectExec("-- name: InsertDocumentBlockFiles").
			WithArgs(rowID, []types.IDV7{img.ID(), doc.ID()}).
			WillReturnResult(pgxmock.NewResult("INSERT", 2))
		expectVersion(m, docID, 1, &captureArg{}, rowID)

		image := `{"type":"image","attrs":{"busypeople.file":"` + img.ID().String() + `"}}`
		blocks, err := documents.ParseProseMirror([]byte(`{"type":"doc","content":[{"type":"callout",
			"attrs":{"variant":"info"},"content":[` + image + `,{"type":"blockquote","content":[` + image + `,
			{"type":"attachment","attrs":{"busypeople.file":"` + doc.ID().String() + `"}}]}]}]}`))
		require.NoError(t, err)
		_, err = i.CreateVersion(t.Context(), documents.CreateVersionParams{Document: docID, Blocks: blocks})
		require.NoError(t, err)

		assert.Contains(t, string(stored.value), `"width":640`)
		assert.Contains(t, string(stored.value), `"name":"`+doc.Name()+`"`)
	})

	t.Run("image and attachment blocks get the file's metadata and link", func(t *testing.T) {
		i, m := getInstance(t)
		now := time.Now()
		expectFileBlockPrelude(t, m, docID, wsID)

		img := readyFile(wsID, "image/png", db.FromInt4(640), db.FromInt4(480))
		doc := readyFile(wsID, "application/pdf", pgtype.Int4{}, pgtype.Int4{})
		m.files.On("Get", mock.Anything, img.ID(), mock.Anything).Return(img, nil).Once()
		m.files.On("Get", mock.Anything, doc.ID(), mock.Anything).Return(doc, nil).Once()

		var imgContent, docContent captureArg
		imgRowID := types.NewIDV7Random()
		docRowID := types.NewIDV7Random()
		expectReferences(m, docID)
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeImage,
				&imgContent,
				pgxmock.AnyArg(),
				db.FromString(fmt.Sprintf("![a cat](file:%s)", img.ID())),
				types.NewNullIDV7FromIDV7(&actor),
				types.NewNullIDV7FromIDV7(new(img.ID())), types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).
				AddRow(imgRowID, repository.DocumentBlockTypeImage, []byte(`{}`), pgtype.Text{},
					types.NullIDV7{}, now, now, types.NewNullIDV7FromIDV7(new(img.ID())), types.NullIDV7{}, pgtype.Text{}),
			)
		m.write.ExpectExec("-- name: InsertDocumentBlockFiles").WithArgs(imgRowID, []types.IDV7{img.ID()}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeAttachment,
				&docContent,
				pgxmock.AnyArg(),
				db.FromString(fmt.Sprintf("[report.pdf](file:%s)", doc.ID())),
				types.NewNullIDV7FromIDV7(&actor),
				types.NewNullIDV7FromIDV7(new(doc.ID())), types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).
				AddRow(docRowID, repository.DocumentBlockTypeAttachment, []byte(`{}`), pgtype.Text{},
					types.NullIDV7{}, now, now, types.NewNullIDV7FromIDV7(new(doc.ID())), types.NullIDV7{}, pgtype.Text{}),
			)
		m.write.ExpectExec("-- name: InsertDocumentBlockFiles").WithArgs(docRowID, []types.IDV7{doc.ID()}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))

		verID := types.NewIDV7Random()
		m.write.ExpectQuery("-- name: InsertDocumentVersion").
			WithArgs(docID, int32(1), pgxmock.AnyArg(), types.NullIDV7{}, pgtype.Text{}, pgxmock.AnyArg()).
			WillReturnRows(m.write.NewRows(versionRowColumns).AddRow(verID, docID, int32(1), []byte(`{}`), now, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}))
		m.write.ExpectExec("-- name: InsertDocumentVersionBlock").
			WithArgs(verID, imgRowID, int32(0)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectExec("-- name: InsertDocumentVersionBlock").
			WithArgs(verID, docRowID, int32(1)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectTouch(m, docID)
		expectNotLive(m)
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.Anything, mock.Anything).
			Return(types.NewIDV7Random(), nil).Once()
		expectLive(m, documents.EventVersionCreated)
		expectActivityDocument(t, m, docID, pid, actor, repository.ProjectActivityActionUpdate)
		m.write.ExpectCommit()

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks: []documents.NewBlock{
				// Client-sent dimensions are overwritten by the file's.
				fileBlock(t, documents.BlockTypeImage, img.ID(), map[string]any{
					"alt": "a cat", "width": 1, "height": 1,
				}),
				fileBlock(t, documents.BlockTypeAttachment, doc.ID(), map[string]any{"name": "forged.exe"}),
			},
			Actor: &actor,
		})
		require.NoError(t, err)

		var gotImg blockAttrs
		require.NoError(t, json.Unmarshal(imgContent.value, &gotImg))
		assert.InDelta(t, 640, gotImg.Attrs["width"], 0)
		assert.InDelta(t, 480, gotImg.Attrs["height"], 0)
		assert.Equal(t, "a cat", gotImg.Attrs["alt"])
		assert.Equal(t, img.ID().String(), gotImg.Attrs[documents.BlockFileAttr])

		var gotDoc blockAttrs
		require.NoError(t, json.Unmarshal(docContent.value, &gotDoc))
		assert.Equal(t, "report.pdf", gotDoc.Attrs["name"])
		assert.Equal(t, "application/pdf", gotDoc.Attrs["mimeType"])
		assert.InDelta(t, 4096, gotDoc.Attrs["size"], 0)
	})

	rejections := []struct {
		name  string
		file  func() *files.File
		block func(t testing.TB, f *files.File) documents.NewBlock
		err   error
		// schema is set when the content schema refuses it, before its
		// file is read.
		schema bool
	}{
		{
			name: "a file from another workspace",
			file: func() *files.File {
				return readyFile(types.NewIDV7Random(), "application/pdf", pgtype.Int4{}, pgtype.Int4{})
			},
		},
		{
			name: "a file still pending",
			file: func() *files.File {
				return files.FromDB(&repository.File{
					ID: types.NewIDV7Random(), Workspace: wsID, Status: repository.FileStatusPending,
				})
			},
		},
		{
			name: "an image block on a non-image file",
			file: func() *files.File {
				return readyFile(wsID, "application/pdf", pgtype.Int4{}, pgtype.Int4{})
			},
			block: func(t testing.TB, f *files.File) documents.NewBlock {
				return fileBlock(t, documents.BlockTypeImage, f.ID(), nil)
			},
		},
		{
			name: "an image block on an image without dimensions",
			file: func() *files.File {
				return readyFile(wsID, "image/png", pgtype.Int4{}, pgtype.Int4{})
			},
			block: func(t testing.TB, f *files.File) documents.NewBlock {
				return fileBlock(t, documents.BlockTypeImage, f.ID(), nil)
			},
		},
		{
			name: "a zero displayWidth",
			file: func() *files.File {
				return readyFile(wsID, "image/png", db.FromInt4(640), db.FromInt4(480))
			},
			block:  displayWidthBlock(0),
			schema: true,
		},
		{
			name: "a negative displayWidth",
			file: func() *files.File {
				return readyFile(wsID, "image/png", db.FromInt4(640), db.FromInt4(480))
			},
			block:  displayWidthBlock(-5),
			schema: true,
		},
		{
			name: "a non-integer displayWidth",
			file: func() *files.File {
				return readyFile(wsID, "image/png", db.FromInt4(640), db.FromInt4(480))
			},
			block: displayWidthBlock(320.5),
		},
		{
			name: "a string displayWidth",
			file: func() *files.File {
				return readyFile(wsID, "image/png", db.FromInt4(640), db.FromInt4(480))
			},
			block:  displayWidthBlock("320"),
			schema: true,
		},
		{
			name: "a displayWidth larger than the original",
			file: func() *files.File {
				return readyFile(wsID, "image/png", db.FromInt4(640), db.FromInt4(480))
			},
			block: displayWidthBlock(641),
		},
		{
			name: "a missing file",
			file: func() *files.File {
				return readyFile(wsID, "application/pdf", pgtype.Int4{}, pgtype.Int4{})
			},
			err: files.ErrNoSuchFile,
		},
	}
	for _, tc := range rejections {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			i, m := getInstance(t)
			expectFileBlockPrelude(t, m, docID, wsID)

			f := tc.file()
			switch {
			case tc.schema:
			case tc.err != nil:
				m.files.On("Get", mock.Anything, f.ID(), mock.Anything).Return(nil, tc.err).Once()
			default:
				m.files.On("Get", mock.Anything, f.ID(), mock.Anything).Return(f, nil).Once()
			}
			block := fileBlock(t, documents.BlockTypeAttachment, f.ID(), nil)
			if tc.block != nil {
				block = tc.block(t, f)
			}
			m.write.ExpectRollback()

			_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
				Document: docID,
				Blocks:   []documents.NewBlock{block},
				Actor:    &actor,
			})
			if tc.schema {
				require.ErrorIs(t, err, documents.ErrInvalidContent)
				return
			}
			require.ErrorIs(t, err, documents.ErrInvalidBlock)
			if invalid, ok := errors.AsType[*documents.InvalidFileError](err); ok {
				assert.Equal(t, f.ID(), invalid.File)
			}
		})
	}

	for _, tc := range []struct {
		name         string
		displayWidth any
	}{
		{name: "a smaller displayWidth", displayWidth: float64(320)},
		{name: "a displayWidth equal to the original", displayWidth: float64(640)},
		{name: "a null displayWidth", displayWidth: nil},
	} {
		t.Run("keeps "+tc.name+" and stamps the original size", func(t *testing.T) {
			i, m := getInstance(t)
			expectFileBlockPrelude(t, m, docID, wsID)

			img := readyFile(wsID, "image/png", db.FromInt4(640), db.FromInt4(480))
			m.files.On("Get", mock.Anything, img.ID(), mock.Anything).Return(img, nil).Once()

			stored := &captureArg{}
			rowID := types.NewIDV7Random()
			expectReferences(m, docID)
			m.write.ExpectQuery("-- name: InsertDocumentBlock").
				WithArgs(repository.DocumentBlockTypeImage, stored, pgxmock.AnyArg(), pgxmock.AnyArg(),
					types.NullIDV7{}, types.NewNullIDV7FromIDV7(new(img.ID())), types.NullIDV7{}, pgtype.Text{}).
				WillReturnRows(m.write.NewRows(blockRowColumns).
					AddRow(rowID, repository.DocumentBlockTypeImage, []byte(`{}`), pgtype.Text{},
						types.NullIDV7{}, time.Now(), time.Now(), types.NewNullIDV7FromIDV7(new(img.ID())), types.NullIDV7{}, pgtype.Text{}),
				)
			m.write.ExpectExec("-- name: InsertDocumentBlockFiles").WithArgs(rowID, []types.IDV7{img.ID()}).
				WillReturnResult(pgxmock.NewResult("INSERT", 1))
			expectVersion(m, docID, 1, &captureArg{}, rowID)

			_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
				Document: docID,
				Blocks: []documents.NewBlock{fileBlock(t, documents.BlockTypeImage, img.ID(), map[string]any{
					"displayWidth": tc.displayWidth, "width": 1, "height": 1,
				})},
			})
			require.NoError(t, err)

			var got blockAttrs
			require.NoError(t, json.Unmarshal(stored.value, &got))
			assert.Equal(t, tc.displayWidth, got.Attrs["displayWidth"])
			assert.Contains(t, got.Attrs, "displayWidth")
			assert.InDelta(t, 640, got.Attrs["width"], 0)
			assert.InDelta(t, 480, got.Attrs["height"], 0)
		})
	}

	t.Run("an untouched image block reuses its row", func(t *testing.T) {
		i, m := getInstance(t)
		img := readyFile(wsID, "image/png", db.FromInt4(640), db.FromInt4(480))
		blockID := types.NewIDV7Random()
		// Stored content carries the attrs stamped when it was written.
		expectPrevVersion(m, docID, wsID, prevBlock{
			id:        blockID,
			blockType: repository.DocumentBlockTypeImage,
			content: `{"type":"image","attrs":{"busypeople.id":"` + blockID.String() +
				`","busypeople.file":"` + img.ID().String() + `","alt":"a cat","width":640,"height":480}}`,
			file: types.NewNullIDV7FromIDV7(new(img.ID())),
		})
		m.files.On("Get", mock.Anything, img.ID(), mock.Anything).Return(img, nil).Once()
		diff := &captureArg{}
		// No InsertDocumentBlock: the previous row is linked as is.
		expectReferences(m, docID)
		expectVersion(m, docID, 2, diff, blockID)

		// The client resends the node without the server-stamped attrs.
		block := fileBlock(t, documents.BlockTypeImage, img.ID(), map[string]any{
			documents.BlockIDAttr: blockID.String(), "alt": "a cat",
		})
		block.ID = types.NewNullIDV7FromIDV7(&blockID)
		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks:   []documents.NewBlock{block},
		})
		require.NoError(t, err)
		assert.JSONEq(t, `{}`, string(diff.value))
	})

	t.Run("a displayWidth-only change stores the new content", func(t *testing.T) {
		i, m := getInstance(t)
		img := readyFile(wsID, "image/png", db.FromInt4(640), db.FromInt4(480))
		blockID := types.NewIDV7Random()
		expectPrevVersion(m, docID, wsID, prevBlock{
			id:        blockID,
			blockType: repository.DocumentBlockTypeImage,
			content: `{"type":"image","attrs":{"busypeople.id":"` + blockID.String() +
				`","busypeople.file":"` + img.ID().String() + `","alt":"a cat","width":640,"height":480}}`,
			file: types.NewNullIDV7FromIDV7(new(img.ID())),
		})
		m.files.On("Get", mock.Anything, img.ID(), mock.Anything).Return(img, nil).Once()

		markdown := fmt.Sprintf("![a cat](file:%s)", img.ID())
		stored := &captureArg{}
		newRow := types.NewIDV7Random()
		expectReferences(m, docID)
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeImage, stored, pgxmock.AnyArg(),
				db.FromString(markdown),
				types.NullIDV7{}, types.NewNullIDV7FromIDV7(new(img.ID())), types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).
				AddRow(newRow, repository.DocumentBlockTypeImage, []byte(`{}`), pgtype.Text{},
					types.NullIDV7{}, time.Now(), time.Now(), types.NewNullIDV7FromIDV7(new(img.ID())), types.NullIDV7{}, pgtype.Text{}),
			)
		m.write.ExpectExec("-- name: InsertDocumentBlockFiles").WithArgs(newRow, []types.IDV7{img.ID()}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		diff := &captureArg{}
		expectVersionWithLineage(m, docID, 2, diff, newRow)

		block := fileBlock(t, documents.BlockTypeImage, img.ID(), map[string]any{
			documents.BlockIDAttr: blockID.String(), "alt": "a cat", "displayWidth": 320,
		})
		block.ID = types.NewNullIDV7FromIDV7(&blockID)
		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks:   []documents.NewBlock{block},
		})
		require.NoError(t, err)

		var got blockAttrs
		require.NoError(t, json.Unmarshal(stored.value, &got))
		assert.InDelta(t, 320, got.Attrs["displayWidth"], 0)
		assert.InDelta(t, 640, got.Attrs["width"], 0)
		assert.InDelta(t, 480, got.Attrs["height"], 0)

		var d versionDiff
		require.NoError(t, json.Unmarshal(diff.value, &d))
		require.Len(t, d, 1)
		for _, entry := range d {
			assert.Equal(t, "update", entry.Action)
			require.NotNil(t, entry.From)
			require.NotNil(t, entry.To)
			assert.Equal(t, markdown, *entry.From)
			assert.Equal(t, markdown, *entry.To)
		}
	})

	t.Run("an integration needs files:read to add a file, not to keep one", func(t *testing.T) {
		img := readyFile(wsID, "image/png", db.FromInt4(640), db.FromInt4(480))
		blockID := types.NewIDV7Random()
		// save saves a file block over a version that has img.
		save := func(t *testing.T, scopes []integrations.Scope, file *files.File, ok bool) error {
			t.Helper()
			i, m := getInstance(t)
			prev := prevBlock{
				id: blockID, blockType: repository.DocumentBlockTypeImage,
				content: `{"type":"image","attrs":{"busypeople.id":"` + blockID.String() +
					`","busypeople.file":"` + img.ID().String() + `","alt":"a cat","width":640,"height":480}}`,
				file: types.NewNullIDV7FromIDV7(new(img.ID())),
			}
			expectPrevVersion(m, docID, wsID, prev)
			if ok {
				m.files.On("Get", mock.Anything, file.ID(), mock.Anything).Return(file, nil).Once()
				expectReferences(m, docID)
				expectVersion(m, docID, 2, &captureArg{}, blockID)
			} else {
				// The file is not even looked at.
				m.write.ExpectRollback()
			}
			block := fileBlock(t, documents.BlockTypeImage, file.ID(), map[string]any{
				documents.BlockIDAttr: blockID.String(), "alt": "a cat",
			})
			block.ID = types.NewNullIDV7FromIDV7(&blockID)
			_, err := i.CreateVersion(
				integrations.WithAccess(t.Context(), integrations.Access{Scopes: scopes}),
				documents.CreateVersionParams{Document: docID, Blocks: []documents.NewBlock{block}},
			)
			return err
		}
		other := readyFile(wsID, "image/png", db.FromInt4(640), db.FromInt4(480))
		without := []integrations.Scope{integrations.ScopePagesWrite}
		require.NoError(t, save(t, without, img, true))
		require.ErrorIs(t, save(t, without, other, false), documents.ErrFilesScope)
		require.NoError(t, save(t, []integrations.Scope{integrations.ScopeFilesWrite}, img, true))
	})

	t.Run("rejects a file block without a file id", func(t *testing.T) {
		i, m := getInstance(t)
		expectFileBlockPrelude(t, m, docID, wsID)
		m.write.ExpectRollback()

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks: []documents.NewBlock{{
				BlockType: documents.BlockTypeAttachment,
				Content:   []byte(`{"type":"attachment","attrs":{}}`),
			}},
			Actor: &actor,
		})
		require.ErrorIs(t, err, documents.ErrInvalidContent)
	})
}
