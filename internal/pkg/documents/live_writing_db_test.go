package documents_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// liveWritingMigration creates the live writings.
const liveWritingMigration = "20261226160436_add_documents_live.sql"

// liveScene is a page of a workspace, a bot that writes it live and a
// person, on a real database.
type liveScene struct {
	*testing.T

	i               *documents.Instance
	exec            func(sql string, args ...any)
	count           func(sql string, args ...any) int
	ws, page        types.IDV7
	bot, person     types.IDV7
	liveEvents      []string
	versionsCreated int
}

func newLiveScene(t *testing.T) *liveScene {
	t.Helper()
	tx := testhelpers.RealDBTx(t, liveWritingMigration)
	i, m := getInstanceWithDB(t, db.NewDB(tx, tx))
	s := &liveScene{
		T:      t,
		i:      i,
		ws:     types.NewIDV7Random(),
		page:   types.NewIDV7Random(),
		bot:    types.NewIDV7Random(),
		person: types.NewIDV7Random(),
	}
	m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			s.published(args.Get(2))
		}).Return(types.NewIDV7Random(), nil).Maybe()
	m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { s.published(args.Get(2)) }).Return(types.NewIDV7Random(), nil).Maybe()
	m.wsSettings.On("GetSetting", mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	w := wsMocks.NewWorkspace(t)
	w.On("Plan").Return(types.NullIDV7{}).Maybe()
	m.workspaces.On("Get", mock.Anything, mock.Anything, mock.Anything).Return(w, nil).Maybe()
	m.realtime.On("RoomMembers", mock.Anything, mock.Anything).Return([]types.IDV7{s.person}, nil).Maybe()
	m.realtime.On("Relay", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	s.exec = func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	s.count = func(sql string, args ...any) int {
		t.Helper()
		var n int
		require.NoError(t, tx.QueryRow(t.Context(), sql, args...).Scan(&n))
		return n
	}
	s.exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, s.ws, s.ws.String())
	for id, kind := range map[types.IDV7]string{s.bot: "bot", s.person: "person"} {
		s.exec(`INSERT INTO users (id, email, instance_admin, active, kind) VALUES ($1, $2, FALSE, TRUE, $3)`,
			id, id.String()+"@busy.test", kind)
	}
	s.exec(`INSERT INTO documents (id, workspace, name) VALUES ($1, $2, 'Transcript')`, s.page, s.ws)
	return s
}

func (s *liveScene) published(message any) {
	switch m := message.(type) {
	case *messages.DocumentEvent:
		s.liveEvents = append(s.liveEvents, m.EventType)
	case *messages.DocumentVersionCreated:
		s.versionsCreated++
	}
}

func (s *liveScene) paragraph(id types.NullIDV7, text string) string {
	attrs := ""
	if id.Valid {
		attrs = fmt.Sprintf(`"attrs":{%q:%q},`, documents.BlockIDAttr, id.IDV7)
	}
	return fmt.Sprintf(`{"type":"paragraph",%s"content":[{"type":"text","text":%q}]}`, attrs, text)
}

func (s *liveScene) blocks(paragraphs ...string) []documents.NewBlock {
	s.Helper()
	blocks, err := documents.ParseProseMirror(
		json.RawMessage(`{"type":"doc","content":[` + strings.Join(paragraphs, ",") + `]}`))
	require.NoError(s, err)
	return blocks
}

func (s *liveScene) save(writer types.IDV7, version int32, paragraphs ...string) (documents.Version, error) {
	s.Helper()
	v, _, err := s.i.SaveLive(s.Context(), documents.SaveLiveParams{
		Workspace: s.ws, Document: s.page, Version: version, Blocks: s.blocks(paragraphs...), Writer: writer,
	})
	return v, err
}

func (s *liveScene) saved(version int32, paragraphs ...string) documents.Version {
	s.Helper()
	v, err := s.save(s.bot, version, paragraphs...)
	require.NoError(s, err)
	return v
}

func (s *liveScene) plain(actor types.IDV7, paragraphs ...string) documents.Version {
	s.Helper()
	v, err := s.i.CreateVersion(s.Context(), documents.CreateVersionParams{
		Document: s.page, Blocks: s.blocks(paragraphs...), Actor: &actor,
	})
	require.NoError(s, err)
	return v
}

// held returns the blocks of a version, with their text.
func (s *liveScene) held(version types.IDV7) ([]types.NullIDV7, []string) {
	s.Helper()
	blocks, err := s.i.GetVersionBlocks(s.Context(), version)
	require.NoError(s, err)
	var (
		ids   []types.NullIDV7
		texts []string
	)
	for _, b := range blocks {
		ids = append(ids, types.NewNullIDV7FromIDV7(&b.ID))
		texts = append(texts, documents.BlockMarkdown(b.Content))
	}
	return ids, texts
}

func (s *liveScene) events() []string {
	out := s.liveEvents
	s.liveEvents = nil
	return out
}

// Test_SaveLive_NewPage_SQL writes live a page just created: it has a version
// already, which integrations start from.
func Test_SaveLive_NewPage_SQL(t *testing.T) {
	s := newLiveScene(t)
	page, err := s.i.Create(t.Context(), documents.CreateParams{Workspace: s.ws, Name: "Minutes", Actor: &s.bot})
	require.NoError(t, err)
	s.page = page.ID
	versions, total, err := s.i.ListVersions(t.Context(), documents.ListVersionsParams{Document: page.ID, Limit: 1})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.EqualValues(t, 1, versions[0].Version)

	_, err = s.save(s.bot, 0, s.paragraph(types.NullIDV7{}, "Hello"))
	require.ErrorIs(t, err, documents.ErrVersionConflict)
	first := s.saved(versions[0].Version, s.paragraph(types.NullIDV7{}, "Hello"))
	assert.EqualValues(t, 2, first.Version)
	assert.EqualValues(t, 2, s.saved(first.Version, s.paragraph(types.NullIDV7{}, "Hello all")).Version)
}

func Test_SaveLive_SQL(t *testing.T) {
	s := newLiveScene(t)
	before := s.plain(s.person, s.paragraph(types.NullIDV7{}, "Intro"))
	baseIDs, _ := s.held(before.ID)
	s.events()
	s.versionsCreated = 0

	first := s.saved(1, s.paragraph(baseIDs[0], "Intro"), s.paragraph(types.NullIDV7{}, "Hel"))
	assert.EqualValues(t, 2, first.Version)
	assert.Equal(t, []string{documents.EventVersionCreated, documents.EventLiveSaved}, s.events())
	ids, _ := s.held(first.ID)
	mark, err := s.i.LiveWriting(t.Context(), s.page)
	require.NoError(t, err)
	require.NotNil(t, mark)
	assert.Equal(t, s.bot, mark.Writer)
	assert.EqualValues(t, 2, mark.Version)

	// Many saves: one version, the ids kept.
	for n := range 120 {
		v := s.saved(2, s.paragraph(baseIDs[0], "Intro"), s.paragraph(ids[1], fmt.Sprintf("Hello %d", n)))
		require.Equal(t, first.ID, v.ID)
		require.EqualValues(t, 2, v.Version)
	}
	kept, texts := s.held(first.ID)
	assert.Equal(t, ids, kept)
	assert.Equal(t, []string{"Intro", "Hello 119"}, texts)
	assert.Equal(t, 2, s.count(`SELECT COUNT(*) FROM documents_versions WHERE document = $1`, s.page))
	assert.Equal(t, 1, s.versionsCreated, "followers hear of the first save only")
	assert.NotContains(t, s.events(), documents.EventVersionCreated)

	// The diff is with the version before, blocks of its own included.
	v := s.saved(2, s.paragraph(baseIDs[0], "Introduction"), s.paragraph(ids[1], "Hello all"))
	replaced, _ := s.held(v.ID)
	assert.NotEqual(t, baseIDs[0], replaced[0], "version 1 keeps its block")
	v = s.saved(2, s.paragraph(replaced[0], "Introductions"), s.paragraph(ids[1], "Hello all"))
	again, _ := s.held(v.ID)
	assert.Equal(t, replaced, again)
	assert.JSONEq(t, fmt.Sprintf(
		`{%q:{"action":"update","from":"Intro","to":"Introductions"},%q:{"action":"create","to":"Hello all"}}`,
		replaced[0].IDV7, ids[1].IDV7), string(v.Diff))
	_, texts = s.held(before.ID)
	assert.Equal(t, []string{"Intro"}, texts)

	// The same content tells nobody.
	s.events()
	s.saved(2, s.paragraph(replaced[0], "Introductions"), s.paragraph(ids[1], "Hello all"))
	assert.Empty(t, s.events())

	// A decision on the version does not outlive its content.
	s.exec(`INSERT INTO documents_approvals (document, version, "user", decision) VALUES ($1, 2, $2, 'approved')`,
		s.page, s.person)
	s.saved(2, s.paragraph(replaced[0], "Introductions"))
	assert.Zero(t, s.count(`SELECT COUNT(*) FROM documents_approvals WHERE document = $1`, s.page))
	assert.Equal(t, []string{documents.EventApprovalsChanged, documents.EventLiveSaved}, s.events())

	// A plain save ends it, with the next number.
	last := s.plain(s.bot, s.paragraph(replaced[0], "The end"))
	assert.EqualValues(t, 3, last.Version)
	assert.Equal(t, []string{documents.EventLiveEnded, documents.EventVersionCreated}, s.events())
	mark, err = s.i.LiveWriting(t.Context(), s.page)
	require.NoError(t, err)
	assert.Nil(t, mark)
}

func Test_SaveLive_Refused_SQL(t *testing.T) {
	s := newLiveScene(t)
	other := types.NewIDV7Random()
	s.exec(`INSERT INTO users (id, email, instance_admin, active, kind) VALUES ($1, $2, FALSE, TRUE, 'bot')`,
		other, other.String()+"@busy.test")
	text := func(v string) string { return s.paragraph(types.NullIDV7{}, v) }
	s.saved(0, text("One"))

	_, err := s.save(other, 1, text("Mine"))
	require.ErrorIs(t, err, documents.ErrLiveEditing, "another bot writes it")

	person := s.plain(s.person, text("Fixed"))
	_, err = s.save(s.bot, 1, text("One two"))
	require.ErrorIs(t, err, documents.ErrVersionConflict, "a person saved it since")
	_, texts := s.held(person.ID)
	assert.Equal(t, []string{"Fixed"}, texts)

	next := s.saved(2, text("Fixed, two"))
	assert.EqualValues(t, 3, next.Version, "a version of its own again")
	_, texts = s.held(person.ID)
	assert.Equal(t, []string{"Fixed"}, texts, "the person's version stays")
}

// A live save starts co-editing again, though the number of the version
// stays.
func Test_SaveLive_Collab_SQL(t *testing.T) {
	s := newLiveScene(t)
	text := func(v string) string { return s.paragraph(types.NullIDV7{}, v) }
	s.saved(0, text("One"))
	opened, err := s.i.Collab(t.Context(), s.page)
	require.NoError(t, err)
	push := func(state documents.Collab) (int32, error) {
		return s.i.PushSteps(t.Context(), documents.PushStepsParams{
			Workspace:       s.ws,
			Document:        s.page,
			Version:         state.Version,
			DocumentVersion: state.DocumentVersion,
			ClientID:        "tab-1",
			Actor:           &s.person,
			Steps:           []json.RawMessage{json.RawMessage(`{"stepType":"replace","from":1,"to":1}`)},
		})
	}
	s.saved(1, text("One two"))
	_, err = push(opened)
	require.Error(t, err, "steps on the text before")

	fresh, err := s.i.Collab(t.Context(), s.page)
	require.NoError(t, err)
	assert.EqualValues(t, 1, fresh.DocumentVersion)
	assert.Greater(t, fresh.BaseVersion, opened.Version, "it reloads")
	_, err = push(fresh)
	require.NoError(t, err)

	_, err = s.save(s.bot, 1, text("One two three"))
	require.ErrorIs(t, err, documents.ErrLiveEditing, "it would drop the person's edits")
}

func Test_EndExpiredLiveWritings_SQL(t *testing.T) {
	s := newLiveScene(t)
	text := func(v string) string { return s.paragraph(types.NullIDV7{}, v) }
	s.saved(0, text("One"))
	s.saved(1, text("One two"))
	s.events()
	s.versionsCreated = 0

	n, err := s.i.EndExpiredLiveWritings(t.Context(), time.Now())
	require.NoError(t, err)
	assert.Zero(t, n, "saved just now")

	n, err = s.i.EndExpiredLiveWritings(t.Context(), time.Now().Add(documents.LiveWritingExpiry+time.Second))
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Equal(t, []string{documents.EventLiveEnded, documents.EventVersionCreated}, s.events())
	assert.Equal(t, 1, s.versionsCreated)
	assert.Zero(t, s.count(`SELECT COUNT(*) FROM documents_live`))
	assert.Equal(t, 1, s.count(`SELECT COUNT(*) FROM documents_versions WHERE document = $1`, s.page))

	assert.EqualValues(t, 2, s.saved(1, text("Back")).Version, "a bot back writes a version of its own")
}
