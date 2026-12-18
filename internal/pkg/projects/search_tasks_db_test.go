package projects_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// describe gives a task a description whose latest version holds these
// blocks' texts, after an older version holding `old`.
func (s *tasksSeed) describe(task types.IDV7, old string, texts ...string) {
	s.t.Helper()
	doc := types.NewIDV7Random()
	s.exec(`INSERT INTO documents (id, name, workspace, project, profile)
		SELECT $1, '', $2, project, 'task_description' FROM tasks WHERE id = $3`, doc, s.ws, task)
	for v, blocks := range [][]string{{old}, texts} {
		version := types.NewIDV7Random()
		s.exec(`INSERT INTO documents_versions (id, document, version, diff) VALUES ($1, $2, $3, '{}')`,
			version, doc, v+1)
		for order, text := range blocks {
			block := types.NewIDV7Random()
			s.exec(`INSERT INTO documents_blocks (id, block_type, content, text_content)
				VALUES ($1, 'paragraph', '{}', $2)`, block, text)
			s.exec(
				`INSERT INTO documents_versions_blocks (document_version, block_id, block_order) VALUES ($1, $2, $3)`,
				version,
				block,
				order,
			)
		}
	}
	s.exec(`UPDATE tasks SET description_document = $1 WHERE id = $2`, doc, task)
}

func Test_Instance_SearchTasks_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, "20261214145242_add_task_search_and_clear_non_page_document_names.sql")
	s := newTasksSeed(t, tx)
	me, member := s.user(), s.user()

	web := s.project("Web", 0, false, me)
	secret := s.project("Secret", 0, false, member)
	s.exec(`UPDATE projects SET private = TRUE WHERE id = $1`, secret)
	old := s.project("Old", 0, true, me)

	s.task(seedTask{name: "Déployer le serveur", project: web})               // #1
	login := s.task(seedTask{name: "Fix login", project: web})                // #2
	s.task(seedTask{name: "Déployer le secret", project: secret})             // #3
	s.task(seedTask{name: "Deployer v2", project: web, completed: true})      // #4
	s.task(seedTask{name: "Deployer l'archive", project: old})                // #5
	s.task(seedTask{name: "Deployer la suite", project: web, archived: true}) // #6
	s.describe(login, "Old notes about a deployment", "Le serveur plante au déploiement de minuit.",
		"Second block.")
	for range 116 {
		s.number++
	}
	s.task(seedTask{name: "Unrelated", project: web}) // #123

	i, _ := getInstance(t)
	search := func(t *testing.T, user types.IDV7, admin bool, p projects.SearchTasksParams) ([]string, []string, int64) {
		t.Helper()
		p.Workspace = s.ws
		if p.Limit == 0 {
			p.Limit = 20
		}
		found, total, err := i.SearchTasks(
			t.Context(),
			projects.Actor{User: user, Workspace: projects.Admin(admin)},
			p,
			tx,
		)
		require.NoError(t, err)
		names := make([]string, 0, len(found))
		excerpts := make([]string, 0, len(found))
		for _, f := range found {
			names = append(names, f.Name)
			excerpts = append(excerpts, f.Excerpt)
			assert.NotEmpty(t, f.Project.Name)
		}
		return names, excerpts, total
	}

	t.Run("a title word, accents and case ignored, open tasks first, a private project's left out", func(t *testing.T) {
		names, _, total := search(t, me, false, projects.SearchTasksParams{Query: "DEPLOY"})
		require.NotEmpty(t, names)
		assert.Equal(t, "Déployer le serveur", names[0], "the open one first")
		assert.ElementsMatch(t, []string{
			"Déployer le serveur", "Deployer v2", "Deployer l'archive", "Deployer la suite",
		}, names)
		assert.Equal(t, int64(4), total)
		assert.NotContains(t, names, "Déployer le secret")
	})

	t.Run("a member of the private project, and a workspace admin, find its task", func(t *testing.T) {
		names, _, _ := search(t, member, false, projects.SearchTasksParams{Query: "déployer secret"})
		assert.Equal(t, []string{"Déployer le secret"}, names)
		names, _, _ = search(t, me, true, projects.SearchTasksParams{Query: "deployer secret"})
		assert.Equal(t, []string{"Déployer le secret"}, names)
	})

	t.Run("a description word, with an excerpt, after the title matches", func(t *testing.T) {
		names, excerpts, _ := search(t, me, false, projects.SearchTasksParams{Query: "serveur"})
		assert.Equal(t, []string{"Déployer le serveur", "Fix login"}, names)
		assert.Empty(t, excerpts[0])
		assert.Equal(t, "\x02serveur\x03 plante au déploiement de minuit. Second block", excerpts[1],
			"the latest version's blocks, on one line, the word marked as written")
	})

	t.Run("every word, from the title or the description; an older version is not searched", func(t *testing.T) {
		names, _, _ := search(t, me, false, projects.SearchTasksParams{Query: "login minuit"})
		assert.Equal(t, []string{"Fix login"}, names)
		names, _, _ = search(t, me, false, projects.SearchTasksParams{Query: "login absent"})
		assert.Empty(t, names)
		names, _, _ = search(t, me, false, projects.SearchTasksParams{Query: "notes"})
		assert.Empty(t, names)
	})

	t.Run("a number finds its task first", func(t *testing.T) {
		for _, q := range []string{"123", "#123"} {
			names, _, _ := search(t, me, false, projects.SearchTasksParams{Query: q})
			require.NotEmpty(t, names, q)
			assert.Equal(t, "Unrelated", names[0], q)
		}
	})

	t.Run("open only, and pages keep the total", func(t *testing.T) {
		names, _, total := search(t, me, false, projects.SearchTasksParams{Query: "deploy", OpenOnly: true})
		assert.Equal(t, []string{"Déployer le serveur"}, names)
		assert.Equal(t, int64(1), total)
		names, _, total = search(t, me, false, projects.SearchTasksParams{Query: "deploy", Limit: 2, Offset: 1})
		assert.Len(t, names, 2)
		assert.Equal(t, int64(4), total)
	})
}
