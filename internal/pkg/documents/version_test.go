package documents_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// versionRowColumns matches RETURNING * for InsertDocumentVersion.
var versionRowColumns = []string{
	"id", "document", "version", "diff", "created_at", "via_app", "via_app_name", "created_by",
}

// captureArg is a pgxmock.Argument that always matches and snapshots
// the value it was passed. Used by the id-based diff test to assert
// on the JSON shape after the call.
type captureArg struct {
	value []byte
}

func (c *captureArg) Match(v any) bool {
	b, ok := v.([]byte)
	if !ok {
		return false
	}
	c.value = append(c.value[:0], b...)
	return true
}

// versionListColumns extends versionRowColumns with the full_count
// window value used by SelectDocumentVersions.
var versionListColumns = append(append([]string{}, versionRowColumns...), "full_count")

// blockRowColumns matches RETURNING * for InsertDocumentBlock.
var blockRowColumns = []string{
	"id", "block_type", "content", "text_content", "created_by",
	"created_at", "updated_at", "file", "via_app", "via_app_name",
}

// versionBlockJoinColumns is the projection of SelectDocumentVersionBlocks
// — block columns plus the `block_order` from the join row.
var versionBlockJoinColumns = append(append([]string{}, blockRowColumns...), "block_order")

func Test_Instance_CreateVersion(t *testing.T) {
	pid := types.NewIDV7Random()
	docID := types.NewIDV7Random()
	actor := types.NewIDV7Random()
	now := time.Now().UTC()

	t.Run("happy path inserts blocks, version row, links, emits broker + activity", func(t *testing.T) {
		i, m := getInstance(t)
		newVerID := types.NewIDV7Random()
		prevVerID := types.NewIDV7Random()
		block1ID := types.NewIDV7Random()
		block2ID := types.NewIDV7Random()

		m.write.ExpectBegin()
		// SELECT FOR UPDATE on the parent document — race-safe version assignment.
		m.write.ExpectQuery("-- name: SelectDocumentByIDForUpdate").
			WithArgs(docID).
			WillReturnRows(m.write.NewRows(documentRowColumns).
				AddRow(docRow{ID: docID, Workspace: pid, Name: "Spec"}.values()...))
		// MAX(version) → 1 ⇒ next = 2; previous-version blocks loaded
		// to compute the id-based diff.
		m.write.ExpectQuery("-- name: SelectMaxDocumentVersion").
			WithArgs(docID).
			WillReturnRows(m.write.NewRows([]string{"max_version"}).AddRow(int32(1)))
		m.write.ExpectQuery("-- name: SelectDocumentVersionByNumber").
			WithArgs(docID, int32(1)).
			WillReturnRows(m.write.NewRows(versionRowColumns).
				AddRow(prevVerID, docID, int32(1), []byte(`{}`), now, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}),
			)
		// v1 had no blocks — every incoming block is "added".
		m.write.ExpectQuery("-- name: SelectDocumentVersionBlocks").
			WithArgs(prevVerID).
			WillReturnRows(m.write.NewRows(versionBlockJoinColumns))
		// Two block inserts in slice order. The block id args are
		// server-generated UUIDv7s when not supplied; pgxmock.AnyArg
		// keeps the assertion stable. text_content is derived from
		// the block's JSON via BlockMarkdown — the paragraph below
		// contains "hello world" → that's what gets written.
		expectReferences(m, docID)
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeParagraph,
				pgxmock.AnyArg(), // content gets the injected id
				pgxmock.AnyArg(), // server-generated block id
				pgtype.Text{Valid: true, String: "hello world"},
				types.NewNullIDV7FromIDV7(&actor), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).
				AddRow(block1ID, repository.DocumentBlockTypeParagraph,
					[]byte(`{"type":"paragraph"}`),
					pgtype.Text{Valid: true, String: "hello world"},
					types.NewNullIDV7FromIDV7(&actor), now, now, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}))
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeHorizontalRule,
				pgxmock.AnyArg(),
				pgxmock.AnyArg(),
				pgxmock.AnyArg(), // horizontalRule renders to "---"
				types.NewNullIDV7FromIDV7(&actor), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).
				AddRow(block2ID, repository.DocumentBlockTypeHorizontalRule,
					[]byte(`{"type":"horizontalRule"}`),
					pgtype.Text{},
					types.NewNullIDV7FromIDV7(&actor), now, now, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}))
		// Diff is server-computed against an empty prev — both blocks
		// are "added". Match shape rather than exact bytes since the
		// keys are random UUIDv7s.
		m.write.ExpectQuery("-- name: InsertDocumentVersion").
			WithArgs(docID, int32(2), pgxmock.AnyArg(), types.NullIDV7{}, pgtype.Text{}, types.NewNullIDV7FromIDV7(&actor)).
			WillReturnRows(m.write.NewRows(versionRowColumns).
				AddRow(newVerID, docID, int32(2), []byte(`{}`), now, types.NullIDV7{}, pgtype.Text{},
					types.NewNullIDV7FromIDV7(&actor)))
		// Two join rows, block_order 0 and 1.
		m.write.ExpectExec("-- name: InsertDocumentVersionBlock").
			WithArgs(newVerID, block1ID, int32(0)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectExec("-- name: InsertDocumentVersionBlock").
			WithArgs(newVerID, block2ID, int32(1)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectTouch(m, docID)
		expectNotLive(m)
		m.broker.On("Publish",
			mock.Anything, broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.DocumentVersionCreated) bool {
				return msg.VersionID == newVerID && msg.DocumentID == docID &&
					msg.WorkspaceID == pid && msg.Version == 2
			}),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		expectLive(m, documents.EventVersionCreated)
		// Activity recorded against the document subject (update action).
		expectActivityDocument(t, m, docID, pid, actor, repository.ProjectActivityActionUpdate)
		m.write.ExpectCommit()

		created := testhelpers.WatchMetric(t, "bp_documents_versions_created_total")
		out, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks: []documents.NewBlock{
				{
					BlockType: documents.BlockTypeParagraph,
					Content:   []byte(`{"type":"paragraph","content":[{"type":"text","text":"hello world"}]}`),
				},
				{
					BlockType: documents.BlockTypeHorizontalRule,
					Content:   []byte(`{"type":"horizontalRule"}`),
				},
			},
			Actor: &actor,
		})
		require.NoError(t, err)
		created(1)
		assert.Equal(t, newVerID, out.ID)
		assert.Equal(t, int32(2), out.Version)
		assert.Equal(t, types.NewNullIDV7FromIDV7(&actor), out.CreatedBy, "who saved it")
	})

	t.Run("invalid block type rejected", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks: []documents.NewBlock{
				{BlockType: "not-a-real-type", Content: []byte(`{}`)},
			},
		})
		require.ErrorIs(t, err, documents.ErrInvalidBlock)
	})

	t.Run("empty block content rejected", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks: []documents.NewBlock{
				{BlockType: documents.BlockTypeParagraph, Content: nil},
			},
		})
		require.ErrorIs(t, err, documents.ErrInvalidBlock)
	})

	t.Run("a quote of a private chat's message is refused", func(t *testing.T) {
		wsID, chat, message := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		for name, private := range map[string]types.IDV7{"by its message": message, "by its chat": chat} {
			t.Run(name, func(t *testing.T) {
				i, m := getInstance(t)
				expectPrevVersion(m, docID, wsID)
				m.write.ExpectQuery("-- name: SelectPrivateQuoteTargets").
					WithArgs([]types.IDV7{chat}, []types.IDV7{message}).
					WillReturnRows(m.write.NewRows([]string{"id"}).AddRow(private))
				m.write.ExpectRollback()

				_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
					Document: docID,
					Blocks: []documents.NewBlock{{BlockType: repository.DocumentBlockTypeMessageQuote, Content: []byte(
						`{"type":"messageQuote","attrs":{"chat":"` + chat.String() + `","message":"` + message.String() + `"}}`,
					)}},
				})
				var contentErr *documents.ContentError
				require.ErrorAs(t, err, &contentErr)
				assert.Equal(t, documents.ContentPrivateMessage, contentErr.Problem)
				assert.Equal(t, "doc.content[0]", contentErr.Path)
				assert.Equal(t, message.String(), contentErr.Value)
				require.NoError(t, m.write.ExpectationsWereMet())
			})
		}
	})

	t.Run("too many blocks rejected", func(t *testing.T) {
		i, _ := getInstance(t)
		blocks := make([]documents.NewBlock, documents.MaxBlocksPerVersion+1)
		for k := range blocks {
			blocks[k] = documents.NewBlock{
				BlockType: documents.BlockTypeParagraph,
				Content:   []byte(`{"type":"paragraph"}`),
			}
		}
		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks:   blocks,
		})
		require.ErrorIs(t, err, documents.ErrInvalidBlock)
		// Sanity: pre-flight rejection happens before any DB call.
		assert.Contains(t, err.Error(), "too many blocks")
	})

	t.Run("id-based diff: reuse unchanged, edit, add, remove", func(t *testing.T) {
		// Covers every branch of the diff resolution in one shot.
		// Prev v1 had three blocks: A (unchanged), B (edited), C (gone).
		// Incoming has: A (same id, same text), B (same id, new text),
		// D (brand-new id), E (no id supplied).
		i, m := getInstance(t)
		newVerID := types.NewIDV7Random()
		prevVerID := types.NewIDV7Random()
		idA := types.NewIDV7Random()
		idB := types.NewIDV7Random()
		idC := types.NewIDV7Random()
		idD := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectDocumentByIDForUpdate").
			WithArgs(docID).
			WillReturnRows(m.write.NewRows(documentRowColumns).
				AddRow(docRow{ID: docID, Workspace: pid, Name: "Spec"}.values()...))
		m.write.ExpectQuery("-- name: SelectMaxDocumentVersion").
			WithArgs(docID).
			WillReturnRows(m.write.NewRows([]string{"max_version"}).AddRow(int32(1)))
		m.write.ExpectQuery("-- name: SelectDocumentVersionByNumber").
			WithArgs(docID, int32(1)).
			WillReturnRows(m.write.NewRows(versionRowColumns).
				AddRow(prevVerID, docID, int32(1), []byte(`{}`), now, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}),
			)
		// Prev-version blocks carry real ProseMirror content so that
		// BlockMarkdown can derive `from` text for the diff entries
		// of the edited / removed blocks.
		paragraphWith := func(text string) []byte {
			return []byte(`{"type":"paragraph","content":[{"type":"text","text":"` + text + `"}]}`)
		}
		m.write.ExpectQuery("-- name: SelectDocumentVersionBlocks").
			WithArgs(prevVerID).
			WillReturnRows(m.write.NewRows(versionBlockJoinColumns).
				AddRow(idA, repository.DocumentBlockTypeParagraph,
					paragraphWith("alpha"),
					pgtype.Text{Valid: true, String: "alpha"},
					types.NullIDV7{}, now, now, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, int32(0)).
				AddRow(idB, repository.DocumentBlockTypeParagraph,
					paragraphWith("beta"),
					pgtype.Text{Valid: true, String: "beta"},
					types.NullIDV7{}, now, now, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, int32(1)).
				AddRow(idC, repository.DocumentBlockTypeParagraph,
					paragraphWith("gamma"),
					pgtype.Text{Valid: true, String: "gamma"},
					types.NullIDV7{}, now, now, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, int32(2)))

		// A is reused — no InsertDocumentBlock call for it.
		// B is an edit — server generates a fresh id (AnyArg). Returns
		// row id newRowB.
		newRowB := types.NewIDV7Random()
		expectReferences(m, docID)
		// D's id is new to the page: no block of the page replaced it, and
		// it is free in the database.
		m.write.ExpectQuery("-- name: SelectBlockSuccessors").WithArgs([]types.IDV7{idD}, []types.IDV7{idA, idB, idC}).
			WillReturnRows(pgxmock.NewRows([]string{"current", "stale"}))
		m.write.ExpectQuery("-- name: SelectTakenBlockIDs").WithArgs([]types.IDV7{idD}).
			WillReturnRows(pgxmock.NewRows([]string{"id"}))
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeParagraph,
				pgxmock.AnyArg(),
				pgxmock.AnyArg(),
				pgtype.Text{Valid: true, String: "beta v2"},
				types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).
				AddRow(newRowB, repository.DocumentBlockTypeParagraph,
					[]byte(`{"type":"paragraph"}`),
					pgtype.Text{Valid: true, String: "beta v2"},
					types.NullIDV7{}, now, now, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}))
		// D — stale paste, supplied id kept.
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeParagraph,
				pgxmock.AnyArg(),
				types.NewNullIDV7FromIDV7(&idD),
				pgtype.Text{Valid: true, String: "delta"},
				types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).
				AddRow(idD, repository.DocumentBlockTypeParagraph,
					[]byte(`{"type":"paragraph"}`),
					pgtype.Text{Valid: true, String: "delta"},
					types.NullIDV7{}, now, now, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}))
		// E — no id supplied, server generates one.
		newRowE := types.NewIDV7Random()
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeParagraph,
				pgxmock.AnyArg(),
				pgxmock.AnyArg(),
				pgtype.Text{Valid: true, String: "epsilon"},
				types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).
				AddRow(newRowE, repository.DocumentBlockTypeParagraph,
					[]byte(`{"type":"paragraph"}`),
					pgtype.Text{Valid: true, String: "epsilon"},
					types.NullIDV7{}, now, now, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}))

		// Capture the diff payload to assert structure. pgxmock's
		// WithArgs uses its own `Argument` interface (not testify's
		// matchers), so we use a tiny inline matcher.
		diffCapture := &captureArg{}
		m.write.ExpectQuery("-- name: InsertDocumentVersion").
			WithArgs(docID, int32(2), diffCapture, types.NullIDV7{}, pgtype.Text{}, pgxmock.AnyArg()).
			WillReturnRows(m.write.NewRows(versionRowColumns).
				AddRow(newVerID, docID, int32(2), []byte(`{}`), now, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}))
		// Link rows for A (reused), B (new), D (stale), E (new),
		// in incoming order.
		m.write.ExpectExec("-- name: InsertDocumentVersionBlock").
			WithArgs(newVerID, idA, int32(0)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectExec("-- name: InsertDocumentVersionBlock").
			WithArgs(newVerID, newRowB, int32(1)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectExec("-- name: InsertDocumentVersionBlock").
			WithArgs(newVerID, idD, int32(2)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectExec("-- name: InsertDocumentVersionBlock").
			WithArgs(newVerID, newRowE, int32(3)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectTouch(m, docID)
		expectLineage(m)
		expectNotLive(m)
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
			mock.AnythingOfType("*messages.DocumentVersionCreated"),
			mock.Anything).Return(types.NewIDV7Random(), nil).Once()
		expectLive(m, documents.EventVersionCreated)
		m.write.ExpectCommit()

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks: []documents.NewBlock{
				{ID: types.NewNullIDV7FromIDV7(&idA), BlockType: documents.BlockTypeParagraph,
					Content: paragraphWith("alpha")},
				{ID: types.NewNullIDV7FromIDV7(&idB), BlockType: documents.BlockTypeParagraph,
					Content: paragraphWith("beta v2")},
				{ID: types.NewNullIDV7FromIDV7(&idD), BlockType: documents.BlockTypeParagraph,
					Content: paragraphWith("delta")},
				{BlockType: documents.BlockTypeParagraph,
					Content: paragraphWith("epsilon")},
			},
		})
		require.NoError(t, err)

		type diffEntry struct {
			Action string  `json:"action"`
			From   *string `json:"from"`
			To     *string `json:"to"`
		}
		var diff map[string]diffEntry
		require.NoError(t, json.Unmarshal(diffCapture.value, &diff))
		// A unchanged — no entry.
		_, hasA := diff[idA.String()]
		assert.False(t, hasA, "unchanged block should not appear in diff")
		// C deleted — keyed by old id, action=delete, from=prev text.
		cEntry := diff[idC.String()]
		assert.Equal(t, "delete", cEntry.Action)
		require.NotNil(t, cEntry.From)
		assert.Equal(t, "gamma", *cEntry.From)
		assert.Nil(t, cEntry.To)
		// D create with stale id kept — action=create, to=new text.
		dEntry := diff[idD.String()]
		assert.Equal(t, "create", dEntry.Action)
		require.NotNil(t, dEntry.To)
		assert.Equal(t, "delta", *dEntry.To)
		assert.Nil(t, dEntry.From)
		// B updated and E created without id are keyed by
		// server-generated ids; assert by content membership instead.
		type signature struct {
			Action string
			From   string
			To     string
		}
		var others []signature
		for k, v := range diff {
			if k == idC.String() || k == idD.String() {
				continue
			}
			sig := signature{Action: v.Action}
			if v.From != nil {
				sig.From = *v.From
			}
			if v.To != nil {
				sig.To = *v.To
			}
			others = append(others, sig)
		}
		assert.ElementsMatch(t, []signature{
			{Action: "update", From: "beta", To: "beta v2"},
			{Action: "create", To: "epsilon"},
		}, others)
	})

	t.Run(
		"internal doc that backs a task description records a task update with details=description",
		func(t *testing.T) {
			// CreateVersion against an internal doc should NOT record a
			// `document` subject activity — instead the activity is
			// emitted on the `task` subject with details=description.
			i, m := getInstance(t)
			newVerID := types.NewIDV7Random()
			prevVerID := types.NewIDV7Random()
			newRowID := types.NewIDV7Random()
			taskID := types.NewIDV7Random()

			m.write.ExpectBegin()
			// Internal=true is the key trigger.
			m.write.ExpectQuery("-- name: SelectDocumentByIDForUpdate").
				WithArgs(docID).
				WillReturnRows(m.write.NewRows(documentRowColumns).
					AddRow(docRow{ID: docID, Workspace: pid, Project: types.NewNullIDV7FromIDV7(&pid), Profile: repository.DocumentProfileTaskDescription, Name: "Task description"}.values()...),
				)
			m.write.ExpectQuery("-- name: SelectMaxDocumentVersion").
				WithArgs(docID).
				WillReturnRows(m.write.NewRows([]string{"max_version"}).AddRow(int32(1)))
			m.write.ExpectQuery("-- name: SelectDocumentVersionByNumber").
				WithArgs(docID, int32(1)).
				WillReturnRows(m.write.NewRows(versionRowColumns).
					AddRow(prevVerID, docID, int32(1), []byte(`{}`), now, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}),
				)
			m.write.ExpectQuery("-- name: SelectDocumentVersionBlocks").
				WithArgs(prevVerID).
				WillReturnRows(m.write.NewRows(versionBlockJoinColumns))
			expectDescriptionReferences(m, docID)
			m.write.ExpectQuery("-- name: InsertDocumentBlock").
				WithArgs(repository.DocumentBlockTypeParagraph,
					pgxmock.AnyArg(), pgxmock.AnyArg(),
					pgxmock.AnyArg(),
					types.NewNullIDV7FromIDV7(&actor), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
				WillReturnRows(m.write.NewRows(blockRowColumns).
					AddRow(newRowID, repository.DocumentBlockTypeParagraph,
						[]byte(`{"type":"paragraph"}`), pgtype.Text{Valid: true, String: "new text"},
						types.NewNullIDV7FromIDV7(&actor), now, now, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}))
			m.write.ExpectQuery("-- name: InsertDocumentVersion").
				WithArgs(docID, int32(2), pgxmock.AnyArg(), types.NullIDV7{}, pgtype.Text{}, pgxmock.AnyArg()).
				WillReturnRows(m.write.NewRows(versionRowColumns).
					AddRow(newVerID, docID, int32(2), []byte(`{}`), now, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}),
				)
			m.write.ExpectExec("-- name: InsertDocumentVersionBlock").
				WithArgs(newVerID, newRowID, int32(0)).
				WillReturnResult(pgxmock.NewResult("INSERT", 1))
			expectTouch(m, docID)
			m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
				mock.AnythingOfType("*messages.DocumentVersionCreated"),
				mock.Anything).Return(types.NewIDV7Random(), nil).Once()
			expectLive(m, documents.EventVersionCreated)
			// Redirect: doc is a task's description → expect a
			// GetTaskByDescriptionDocument hit returning the task, then
			// a RecordActivity call with subject=task, details=description.
			m.projects.On("GetTaskByDescriptionDocument", mock.Anything, docID, mock.Anything).
				Return(projectsPkg.Task{
					ID: taskID, Project: pid,
					ParentTask: types.NullIDV7{}, // top-level → subject = task
				}, nil).Once()
			m.projects.On("RecordActivity",
				mock.Anything,
				mock.MatchedBy(func(p projectsPkg.RecordActivityParams) bool {
					return p.User == actor && p.Project == pid &&
						p.Subject == repository.ProjectActivitySubjectTask &&
						p.SubjectID == taskID &&
						p.Action == repository.ProjectActivityActionUpdate &&
						p.Details != nil && *p.Details == "description"
				}),
				mock.Anything,
			).Return(projectsPkg.Activity{}, nil).Once()
			m.write.ExpectCommit()

			_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
				Document: docID,
				Blocks: []documents.NewBlock{
					{
						BlockType: documents.BlockTypeParagraph,
						Content:   []byte(`{"type":"paragraph","content":[{"type":"text","text":"new text"}]}`),
					},
				},
				Actor: &actor,
			})
			require.NoError(t, err)
		},
	)

	t.Run("internal doc unattached to any task or milestone records no activity", func(t *testing.T) {
		// Same internal-doc flow but the reverse lookup misses — no
		// activity should be recorded anywhere (NOT a document subject
		// either; that's the whole point of internal).
		i, m := getInstance(t)
		newVerID := types.NewIDV7Random()
		prevVerID := types.NewIDV7Random()
		newRowID := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectDocumentByIDForUpdate").
			WithArgs(docID).
			WillReturnRows(m.write.NewRows(documentRowColumns).
				AddRow(docRow{ID: docID, Workspace: pid, Project: types.NewNullIDV7FromIDV7(&pid), Profile: repository.DocumentProfileTaskDescription, Name: "Internal"}.values()...),
			)
		m.write.ExpectQuery("-- name: SelectMaxDocumentVersion").
			WithArgs(docID).
			WillReturnRows(m.write.NewRows([]string{"max_version"}).AddRow(int32(1)))
		m.write.ExpectQuery("-- name: SelectDocumentVersionByNumber").
			WithArgs(docID, int32(1)).
			WillReturnRows(m.write.NewRows(versionRowColumns).
				AddRow(prevVerID, docID, int32(1), []byte(`{}`), now, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}),
			)
		m.write.ExpectQuery("-- name: SelectDocumentVersionBlocks").
			WithArgs(prevVerID).
			WillReturnRows(m.write.NewRows(versionBlockJoinColumns))
		expectDescriptionReferences(m, docID)
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeParagraph,
				pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), types.NewNullIDV7FromIDV7(&actor), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).
				AddRow(newRowID, repository.DocumentBlockTypeParagraph,
					[]byte(`{"type":"paragraph"}`), pgtype.Text{},
					types.NewNullIDV7FromIDV7(&actor), now, now, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}))
		m.write.ExpectQuery("-- name: InsertDocumentVersion").
			WithArgs(docID, int32(2), pgxmock.AnyArg(), types.NullIDV7{}, pgtype.Text{}, pgxmock.AnyArg()).
			WillReturnRows(m.write.NewRows(versionRowColumns).
				AddRow(newVerID, docID, int32(2), []byte(`{}`), now, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}))
		m.write.ExpectExec("-- name: InsertDocumentVersionBlock").
			WithArgs(newVerID, newRowID, int32(0)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectTouch(m, docID)
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
			mock.AnythingOfType("*messages.DocumentVersionCreated"),
			mock.Anything).Return(types.NewIDV7Random(), nil).Once()
		expectLive(m, documents.EventVersionCreated)
		// Both reverse lookups miss → no further calls.
		m.projects.On("GetTaskByDescriptionDocument", mock.Anything, docID, mock.Anything).
			Return(projectsPkg.Task{}, projectsPkg.ErrNoSuchTask).Once()
		m.projects.On("GetMilestoneByDescriptionDocument", mock.Anything, docID, mock.Anything).
			Return(projectsPkg.Milestone{}, projectsPkg.ErrNoSuchMilestone).Once()
		// Critically: NO RecordActivity expectation.
		m.write.ExpectCommit()

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks: []documents.NewBlock{
				{
					BlockType: documents.BlockTypeParagraph,
					Content:   []byte(`{"type":"paragraph","content":[{"type":"text","text":"x"}]}`),
				},
			},
			Actor: &actor,
		})
		require.NoError(t, err)
	})
	t.Run("internal doc backing a milestone description records a milestone activity", func(t *testing.T) {
		// Same internal-doc flow but the reverse lookup misses — no
		// activity should be recorded anywhere (NOT a document subject
		// either; that's the whole point of internal).
		i, m := getInstance(t)
		newVerID := types.NewIDV7Random()
		prevVerID := types.NewIDV7Random()
		newRowID := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectDocumentByIDForUpdate").
			WithArgs(docID).
			WillReturnRows(m.write.NewRows(documentRowColumns).
				AddRow(docRow{ID: docID, Workspace: pid, Project: types.NewNullIDV7FromIDV7(&pid), Profile: repository.DocumentProfileTaskDescription, Name: "Internal"}.values()...),
			)
		m.write.ExpectQuery("-- name: SelectMaxDocumentVersion").
			WithArgs(docID).
			WillReturnRows(m.write.NewRows([]string{"max_version"}).AddRow(int32(1)))
		m.write.ExpectQuery("-- name: SelectDocumentVersionByNumber").
			WithArgs(docID, int32(1)).
			WillReturnRows(m.write.NewRows(versionRowColumns).
				AddRow(prevVerID, docID, int32(1), []byte(`{}`), now, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}),
			)
		m.write.ExpectQuery("-- name: SelectDocumentVersionBlocks").
			WithArgs(prevVerID).
			WillReturnRows(m.write.NewRows(versionBlockJoinColumns))
		expectDescriptionReferences(m, docID)
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeParagraph,
				pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), types.NewNullIDV7FromIDV7(&actor), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).
				AddRow(newRowID, repository.DocumentBlockTypeParagraph,
					[]byte(`{"type":"paragraph"}`), pgtype.Text{},
					types.NewNullIDV7FromIDV7(&actor), now, now, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}))
		m.write.ExpectQuery("-- name: InsertDocumentVersion").
			WithArgs(docID, int32(2), pgxmock.AnyArg(), types.NullIDV7{}, pgtype.Text{}, pgxmock.AnyArg()).
			WillReturnRows(m.write.NewRows(versionRowColumns).
				AddRow(newVerID, docID, int32(2), []byte(`{}`), now, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}))
		m.write.ExpectExec("-- name: InsertDocumentVersionBlock").
			WithArgs(newVerID, newRowID, int32(0)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectTouch(m, docID)
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
			mock.AnythingOfType("*messages.DocumentVersionCreated"),
			mock.Anything).Return(types.NewIDV7Random(), nil).Once()
		expectLive(m, documents.EventVersionCreated)
		// Not a task description, but a milestone's: the edit is logged
		// on the milestone with details=description.
		milestoneID := types.NewIDV7Random()
		m.projects.On("GetTaskByDescriptionDocument", mock.Anything, docID, mock.Anything).
			Return(projectsPkg.Task{}, projectsPkg.ErrNoSuchTask).Once()
		m.projects.On("GetMilestoneByDescriptionDocument", mock.Anything, docID, mock.Anything).
			Return(projectsPkg.Milestone{ID: milestoneID, Project: pid}, nil).Once()
		m.projects.On("RecordActivity",
			mock.Anything,
			mock.MatchedBy(func(p projectsPkg.RecordActivityParams) bool {
				return p.User == actor && p.Project == pid &&
					p.Subject == repository.ProjectActivitySubjectMilestone &&
					p.SubjectID == milestoneID &&
					p.Action == repository.ProjectActivityActionUpdate &&
					p.Details != nil && *p.Details == "description"
			}),
			mock.Anything,
		).Return(projectsPkg.Activity{}, nil).Once()
		m.write.ExpectCommit()

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks: []documents.NewBlock{
				{
					BlockType: documents.BlockTypeParagraph,
					Content:   []byte(`{"type":"paragraph","content":[{"type":"text","text":"x"}]}`),
				},
			},
			Actor: &actor,
		})
		require.NoError(t, err)
	})
}

// prevBlock is a block of the previous version, for expectPrevVersion.
type prevBlock struct {
	id        types.IDV7
	blockType repository.DocumentBlockType
	content   string
	file      types.NullIDV7
}

// expectPrevVersion wires the document lock and a previous version 1
// holding `blocks`, so the call under test creates version 2.
func expectPrevVersion(m mocks, docID, wsID types.IDV7, blocks ...prevBlock) {
	now := time.Now()
	prevVerID := types.NewIDV7Random()
	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: SelectDocumentByIDForUpdate").
		WithArgs(docID).
		WillReturnRows(m.write.NewRows(documentRowColumns).
			AddRow(docRow{ID: docID, Workspace: wsID, Name: "Spec"}.values()...))
	m.write.ExpectQuery("-- name: SelectMaxDocumentVersion").
		WithArgs(docID).
		WillReturnRows(m.write.NewRows([]string{"max_version"}).AddRow(int32(1)))
	m.write.ExpectQuery("-- name: SelectDocumentVersionByNumber").
		WithArgs(docID, int32(1)).
		WillReturnRows(m.write.NewRows(versionRowColumns).
			AddRow(prevVerID, docID, int32(1), []byte(`{}`), now, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}))
	rows := m.write.NewRows(versionBlockJoinColumns)
	for idx, b := range blocks {
		rows.AddRow(b.id, b.blockType, []byte(b.content), pgtype.Text{},
			types.NullIDV7{}, now, now, b.file, types.NullIDV7{}, pgtype.Text{}, int32(idx))
	}
	m.write.ExpectQuery("-- name: SelectDocumentVersionBlocks").
		WithArgs(prevVerID).
		WillReturnRows(rows)
}

// expectVersion wires the insertion of version `version`, capturing its
// diff, and the links of `blockIDs` in order.
// expectReferences expects a page version's to-do links and references to
// be replaced: none.
func expectReferences(m mocks, docID types.IDV7) {
	m.write.ExpectExec("-- name: DeleteStaleTodoTaskLinks").WithArgs(docID, []types.IDV7(nil)).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
	expectDescriptionReferences(m, docID)
}

// expectDescriptionReferences expects a description version's references
// to be replaced: none.
func expectDescriptionReferences(m mocks, docID types.IDV7) {
	m.write.ExpectExec("-- name: DeleteDocumentReferences").WithArgs(docID).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
}

func expectVersion(m mocks, docID types.IDV7, version int32, diff *captureArg, blockIDs ...types.IDV7) {
	expectVersionRows(m, docID, version, diff, blockIDs...)
	expectVersionDone(m)
}

// expectVersionWithLineage expects a version changing blocks: their
// lineage is recorded.
func expectVersionWithLineage(m mocks, docID types.IDV7, version int32, diff *captureArg, blockIDs ...types.IDV7) {
	expectVersionRows(m, docID, version, diff, blockIDs...)
	expectLineage(m)
	expectVersionDone(m)
}

// expectLineage expects the lineage of a page's changed blocks to be
// recorded, and its threads moved.
func expectLineage(m mocks) {
	m.write.ExpectExec("-- name: InsertBlockLineage").WithArgs(pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	// A page's threads follow their blocks: none here.
	m.write.ExpectExec("-- name: MoveThreadBlocks").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))
}

// expectVersionRows expects a version and its blocks to be stored.
func expectVersionRows(m mocks, docID types.IDV7, version int32, diff *captureArg, blockIDs ...types.IDV7) {
	verID := types.NewIDV7Random()
	m.write.ExpectQuery("-- name: InsertDocumentVersion").
		WithArgs(docID, version, diff, types.NullIDV7{}, pgtype.Text{}, pgxmock.AnyArg()).
		WillReturnRows(m.write.NewRows(versionRowColumns).
			AddRow(verID, docID, version, []byte(`{}`), time.Now(), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}))
	for idx, id := range blockIDs {
		m.write.ExpectExec("-- name: InsertDocumentVersionBlock").
			WithArgs(verID, id, int32(idx)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
	}
	expectTouch(m, docID)
}

// expectTouch expects a document to be marked updated by a new version
// saved outside co-editing, which starts co-editing again from it.
func expectTouch(m mocks, docID types.IDV7) {
	m.write.ExpectExec("-- name: TouchDocument").
		WithArgs(types.NullIDV7{}, pgtype.Text{}, docID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	m.write.ExpectQuery("-- name: ResetCollab").WithArgs(docID, pgxmock.AnyArg()).
		WillReturnRows(m.write.NewRows([]string{"version"}).AddRow(int32(8)))
	m.write.ExpectExec("-- name: DeleteStepsUpTo").WithArgs(docID, int32(8)).
		WillReturnResult(pgxmock.NewResult("DELETE", 7))
}

// expectVersionDone expects a stored version to be announced and committed.
func expectVersionDone(m mocks) {
	expectNotLive(m)
	m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
		mock.AnythingOfType("*messages.DocumentVersionCreated"),
		mock.Anything).Return(types.NewIDV7Random(), nil).Once()
	expectLive(m, documents.EventVersionCreated)
	m.write.ExpectCommit()
}

// expectNotLive expects a page saved not to be written live.
func expectNotLive(m mocks) {
	m.write.ExpectExec("-- name: DeleteLiveWriting").WithArgs(pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
}

// versionDiff is the decoded shape of a version diff.
type versionDiff map[string]struct {
	Action string  `json:"action"`
	From   *string `json:"from"`
	To     *string `json:"to"`
}

// linkMarkdown is how "alpha" linked to example.com renders.
const linkMarkdown = "[alpha](https://example.com)"

// linkMark is a link mark to example.com, with a rel the Markdown does
// not render.
func linkMark(rel string) string {
	return `{"type":"link","attrs":{"href":"https://example.com","rel":"` + rel + `"}}`
}

func Test_Instance_CreateVersion_UnchangedBlockDetection(t *testing.T) {
	pid := types.NewIDV7Random()
	docID := types.NewIDV7Random()

	t.Run("reuses a row whose content only differs in key order and whitespace", func(t *testing.T) {
		i, m := getInstance(t)
		idA := types.NewIDV7Random()
		expectPrevVersion(m, docID, pid, prevBlock{
			id:        idA,
			blockType: repository.DocumentBlockTypeParagraph,
			content: `{"type":"paragraph","attrs":{"busypeople.id":"` + idA.String() +
				`"},"content":[{"type":"text","text":"alpha"}]}`,
		})
		diff := &captureArg{}
		// No InsertDocumentBlock: the previous row is linked as is.
		expectReferences(m, docID)
		expectVersion(m, docID, 2, diff, idA)

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks: []documents.NewBlock{{
				ID:        types.NewNullIDV7FromIDV7(&idA),
				BlockType: documents.BlockTypeParagraph,
				Content: []byte(`{ "content": [ { "text": "alpha", "type": "text" } ],
					"attrs": { "busypeople.id": "` + idA.String() + `" },
					"type": "paragraph" }`),
			}},
		})
		require.NoError(t, err)
		assert.JSONEq(t, `{}`, string(diff.value))
	})

	t.Run("reuses a legacy row without a block id attr", func(t *testing.T) {
		i, m := getInstance(t)
		idA := types.NewIDV7Random()
		expectPrevVersion(m, docID, pid, prevBlock{
			id:        idA,
			blockType: repository.DocumentBlockTypeParagraph,
			content:   `{"type":"paragraph","content":[{"type":"text","text":"alpha"}]}`,
		})
		diff := &captureArg{}
		expectReferences(m, docID)
		expectVersion(m, docID, 2, diff, idA)

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks: []documents.NewBlock{{
				ID:        types.NewNullIDV7FromIDV7(&idA),
				BlockType: documents.BlockTypeParagraph,
				Content: []byte(`{"type":"paragraph","attrs":{"busypeople.id":"` + idA.String() +
					`"},"content":[{"type":"text","text":"alpha"}]}`),
			}},
		})
		require.NoError(t, err)
		assert.JSONEq(t, `{}`, string(diff.value))
	})

	t.Run("a block sent with an id a save replaced is an edit of its successor", func(t *testing.T) {
		i, m := getInstance(t)
		// The client still holds idB, which the previous save replaced by
		// idB2: its edit reads as an update of idB2, with lineage.
		idB, idB2 := types.NewIDV7Random(), types.NewIDV7Random()
		expectPrevVersion(m, docID, pid, prevBlock{
			id: idB2, blockType: repository.DocumentBlockTypeParagraph,
			content: `{"type":"paragraph","attrs":{"busypeople.id":"` + idB2.String() +
				`"},"content":[{"type":"text","text":"beta v2"}]}`,
		})
		expectReferences(m, docID)
		m.write.ExpectQuery("-- name: SelectBlockSuccessors").WithArgs([]types.IDV7{idB}, []types.IDV7{idB2}).
			WillReturnRows(pgxmock.NewRows([]string{"current", "stale"}).AddRow(idB2, idB))
		newRow := types.NewIDV7Random()
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeParagraph, pgxmock.AnyArg(), notID{idB}, pgxmock.AnyArg(),
				types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).
				AddRow(newRow, repository.DocumentBlockTypeParagraph, []byte(`{}`),
					pgtype.Text{}, types.NullIDV7{}, time.Now(), time.Now(), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}),
			)
		diff := &captureArg{}
		expectVersionRows(m, docID, 2, diff, newRow)
		expectLineage(m)
		expectVersionDone(m)

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks: []documents.NewBlock{{BlockType: documents.BlockTypeParagraph, Content: []byte(
				`{"type":"paragraph","attrs":{"busypeople.id":"` + idB.String() +
					`"},"content":[{"type":"text","text":"beta v3"}]}`,
			)}},
		})
		require.NoError(t, err)
		var d versionDiff
		require.NoError(t, json.Unmarshal(diff.value, &d))
		require.Len(t, d, 1, "an update, not a create and a delete")
		for _, entry := range d {
			assert.Equal(t, "update", entry.Action)
		}
	})

	t.Run("the threads of an edited block move to the block that replaced it", func(t *testing.T) {
		i, m := getInstance(t)
		idA := types.NewIDV7Random()
		para := func(text string) string {
			return `{"type":"paragraph","attrs":{"busypeople.id":"` + idA.String() +
				`"},"content":[{"type":"text","text":"` + text + `"}]}`
		}
		expectPrevVersion(m, docID, pid, prevBlock{
			id: idA, blockType: repository.DocumentBlockTypeParagraph, content: para("alpha"),
		})
		expectReferences(m, docID)
		newRow := types.NewIDV7Random()
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeParagraph, pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).
				AddRow(newRow, repository.DocumentBlockTypeParagraph, []byte(`{}`),
					pgtype.Text{}, types.NullIDV7{}, time.Now(), time.Now(), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}),
			)
		expectVersionRows(m, docID, 2, &captureArg{}, newRow)
		m.write.ExpectExec("-- name: InsertBlockLineage").WithArgs(pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		moves := &captureArg{}
		m.write.ExpectExec("-- name: MoveThreadBlocks").WithArgs(docID, moves).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectLive(m, documents.EventCommentsChanged)
		expectVersionDone(m)

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks: []documents.NewBlock{
				{
					ID: types.NewNullIDV7FromIDV7(
						&idA,
					),
					BlockType: documents.BlockTypeParagraph,
					Content:   []byte(para("alpha v2")),
				},
			},
		})
		require.NoError(t, err)
		assert.Contains(t, string(moves.value), `":"`+idA.String()+`"`, "the new block maps to idA")
	})

	t.Run("a pasted block whose id another block has gets a fresh one", func(t *testing.T) {
		i, m := getInstance(t)
		idA, pasted := types.NewIDV7Random(), types.NewIDV7Random()
		alpha := `{"type":"paragraph","attrs":{"busypeople.id":"` + idA.String() +
			`"},"content":[{"type":"text","text":"alpha"}]}`
		expectPrevVersion(m, docID, pid, prevBlock{
			id: idA, blockType: repository.DocumentBlockTypeParagraph, content: alpha,
		})
		expectReferences(m, docID)
		m.write.ExpectQuery("-- name: SelectBlockSuccessors").WithArgs([]types.IDV7{pasted}, []types.IDV7{idA}).
			WillReturnRows(pgxmock.NewRows([]string{"current", "stale"}))
		m.write.ExpectQuery("-- name: SelectTakenBlockIDs").WithArgs([]types.IDV7{pasted}).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pasted))
		newRow := types.NewIDV7Random()
		stored := &captureArg{}
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeParagraph, stored, notID{pasted}, pgxmock.AnyArg(),
				types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).
				AddRow(newRow, repository.DocumentBlockTypeParagraph, []byte(`{}`),
					pgtype.Text{}, types.NullIDV7{}, time.Now(), time.Now(), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}),
			)
		expectVersionRows(m, docID, 2, &captureArg{}, idA, newRow)
		expectVersionDone(m)

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks: []documents.NewBlock{
				{ID: types.NewNullIDV7FromIDV7(&idA), BlockType: documents.BlockTypeParagraph, Content: []byte(alpha)},
				{
					BlockType: documents.BlockTypeParagraph,
					Content: []byte(`{"type":"paragraph","attrs":{"busypeople.id":"` +
						pasted.String() + `"},"content":[{"type":"text","text":"pasted"}]}`),
				},
			},
		})
		require.NoError(t, err)
		assert.NotContains(t, string(stored.value), pasted.String())
	})

	t.Run("stores a change to an attr the Markdown does not render", func(t *testing.T) {
		i, m := getInstance(t)
		idA := types.NewIDV7Random()
		expectPrevVersion(m, docID, pid, prevBlock{
			id:        idA,
			blockType: repository.DocumentBlockTypeParagraph,
			content: `{"type":"paragraph","attrs":{"busypeople.id":"` + idA.String() +
				`"},"content":[{"type":"text","text":"alpha","marks":[` + linkMark("nofollow") + `]}]}`,
		})

		stored := &captureArg{}
		newRow := types.NewIDV7Random()
		expectReferences(m, docID)
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeParagraph, stored, pgxmock.AnyArg(),
				pgtype.Text{
					Valid:  true,
					String: linkMarkdown,
				}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).
				AddRow(newRow, repository.DocumentBlockTypeParagraph, []byte(`{}`),
					pgtype.Text{}, types.NullIDV7{}, time.Now(), time.Now(), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}),
			)
		diff := &captureArg{}
		expectVersionWithLineage(m, docID, 2, diff, newRow)

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks: []documents.NewBlock{{
				ID:        types.NewNullIDV7FromIDV7(&idA),
				BlockType: documents.BlockTypeParagraph,
				Content: []byte(`{"type":"paragraph","attrs":{"busypeople.id":"` + idA.String() +
					`"},"content":[{"type":"text","text":"alpha","marks":[` + linkMark("noopener") + `]}]}`),
			}},
		})
		require.NoError(t, err)

		assert.Contains(t, string(stored.value), `"rel":"noopener"`)

		var d versionDiff
		require.NoError(t, json.Unmarshal(diff.value, &d))
		require.Len(t, d, 1)
		for key, entry := range d {
			assert.NotEqual(t, idA.String(), key, "an update gets a fresh block id")
			assert.Equal(t, "update", entry.Action)
			require.NotNil(t, entry.From)
			require.NotNil(t, entry.To)
			assert.Equal(t, linkMarkdown, *entry.From)
			assert.Equal(t, linkMarkdown, *entry.To)
		}
	})
}

func Test_Instance_GetVersionBlocks(t *testing.T) {
	verID := types.NewIDV7Random()
	now := time.Now().UTC()

	i, m := getInstance(t)
	b1, b2 := types.NewIDV7Random(), types.NewIDV7Random()

	m.read.ExpectQuery("-- name: SelectDocumentVersionBlocks").
		WithArgs(verID).
		WillReturnRows(m.read.NewRows(versionBlockJoinColumns).
			AddRow(b1, repository.DocumentBlockTypeParagraph,
				[]byte(`{"type":"paragraph"}`),
				pgtype.Text{Valid: true, String: "hello"},
				types.NullIDV7{}, now, now, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, int32(0)).
			AddRow(b2, repository.DocumentBlockTypeHardBreak,
				[]byte(`{"type":"hardBreak"}`),
				pgtype.Text{},
				types.NullIDV7{}, now, now, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, int32(1)))

	out, err := i.GetVersionBlocks(t.Context(), verID)
	require.NoError(t, err)
	require.Len(t, out, 2)
	assert.Equal(t, int32(0), out[0].Order)
	assert.Equal(t, int32(1), out[1].Order)
	require.NotNil(t, out[0].TextContent)
	assert.Equal(t, "hello", *out[0].TextContent)
	assert.Nil(t, out[1].TextContent)

	// Read-side guarantee: even legacy rows that were stored without
	// the busypeople.id attr surface with the row id injected into
	// the ProseMirror JSON before being returned to callers.
	var node1, node2 struct {
		Attrs map[string]string `json:"attrs"`
	}
	require.NoError(t, json.Unmarshal(out[0].Content, &node1))
	require.NoError(t, json.Unmarshal(out[1].Content, &node2))
	assert.Equal(t, b1.String(), node1.Attrs[documents.BlockIDAttr])
	assert.Equal(t, b2.String(), node2.Attrs[documents.BlockIDAttr])
}

func Test_Instance_GetVersionBlocks_PreservesAlreadyIDdContent(t *testing.T) {
	// The fast-path in injectBlockID returns the input verbatim when
	// the attrs.busypeople.id field already matches the row id —
	// important so we don't reorder a client's careful JSON
	// formatting on every read.
	verID := types.NewIDV7Random()
	blockID := types.NewIDV7Random()
	now := time.Now().UTC()

	i, m := getInstance(t)
	// `attrs` is placed first in the stored bytes so a
	// normalize-on-read would lexicographically reorder the keys —
	// assert byte equality to catch any such reorder.
	stored := []byte(
		`{"attrs":{"busypeople.id":"` + blockID.String() + `"},"type":"paragraph","content":[{"type":"text","text":"hi"}]}`,
	)
	m.read.ExpectQuery("-- name: SelectDocumentVersionBlocks").
		WithArgs(verID).
		WillReturnRows(m.read.NewRows(versionBlockJoinColumns).
			AddRow(blockID, repository.DocumentBlockTypeParagraph,
				stored, pgtype.Text{Valid: true, String: "hi"},
				types.NullIDV7{}, now, now, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, int32(0)))

	out, err := i.GetVersionBlocks(t.Context(), verID)
	require.NoError(t, err)
	require.Len(t, out, 1)
	assert.Equal(
		t,
		string(stored),
		string(out[0].Content),
		"content should be returned verbatim when attrs.busypeople.id already matches",
	)
}

func Test_Instance_ListVersions(t *testing.T) {
	docID := types.NewIDV7Random()
	now := time.Now().UTC()

	i, m := getInstance(t)
	v1 := types.NewIDV7Random()
	v2 := types.NewIDV7Random()
	author := types.NewIDV7Random()

	m.read.ExpectQuery("-- name: SelectDocumentVersions").
		WithArgs(docID, int32(10), int32(0)).
		WillReturnRows(m.read.NewRows(versionListColumns).
			AddRow(v2, docID, int32(2), []byte(`{"a":1}`), now, types.NullIDV7{}, pgtype.Text{},
				types.NewNullIDV7FromIDV7(&author), int64(2)).
			AddRow(v1, docID, int32(1), []byte(`{}`), now, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, int64(2)))

	out, total, err := i.ListVersions(t.Context(), documents.ListVersionsParams{
		Document: docID, Limit: 10,
	})
	require.NoError(t, err)
	require.Len(t, out, 2)
	assert.Equal(t, int64(2), total)
	// Newest-first.
	assert.Equal(t, int32(2), out[0].Version)
	assert.Equal(t, int32(1), out[1].Version)
	// Who saved each, null before it was recorded.
	assert.Equal(t, types.NewNullIDV7FromIDV7(&author), out[0].CreatedBy)
	assert.False(t, out[1].CreatedBy.Valid)
}

// notID matches a set block id other than one.
type notID struct{ id types.IDV7 }

func (n notID) Match(v any) bool {
	id, ok := v.(types.NullIDV7)
	return ok && id.Valid && id.IDV7 != n.id
}
