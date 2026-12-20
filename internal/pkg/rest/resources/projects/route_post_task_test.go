package projects_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePostTask(t *testing.T) {
	wsID := types.NewIDV7Random()
	pid := types.NewIDV7Random()
	uid := types.NewIDV7Random()

	t.Run("happy path creates task", func(t *testing.T) {
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()
		// Project member gate: Workspace.IsAdmin first → false; then
		// Project.IsMember → true.
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("IsAdmin", mock.Anything, uid).Return(false, nil).Once()
		p.On("IsMember", mock.Anything, uid).Return(true, nil).Once()

		now := time.Now().UTC()
		newTID := types.NewIDV7Random()
		description := expectDescription(m, pid, docsModule.ProfileTaskDescription)
		m.projects.On("CreateTask", mock.Anything,
			mock.MatchedBy(func(p projectsPkg.CreateTaskParams) bool {
				return p.Project == pid && p.Name == "Build" &&
					p.Actor != nil && *p.Actor == uid &&
					p.DescriptionDocument != nil && *p.DescriptionDocument == description
			}),
			mock.Anything,
		).Return(projectsPkg.Task{
			ID: newTID, Project: pid, Name: "Build",
			CreatedAt: now, UpdatedAt: now,
		}, nil).Once()
		m.write.ExpectCommit()

		in := projects.PostTaskInput{ID: pid, Name: "Build",
			WorkspaceID: wsID,
			Workspace:   ws,
			User:        testhelpers.GetTestUser(t, uid)}

		resp, err := r.HandlePostTask(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)

		out, ok := resp.Response.(projects.TaskOutput)
		require.True(t, ok)
		assert.Equal(t, newTID, out.ID)
	})

	t.Run("a description in Markdown is its first version", func(t *testing.T) {
		r, m := getInstance(t)
		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("IsAdmin", mock.Anything, uid).Return(false, nil).Once()
		p.On("IsMember", mock.Anything, uid).Return(true, nil).Once()

		blocks := []docsModule.NewBlock{{BlockType: "paragraph", Content: []byte(`{"type":"paragraph"}`)}}
		m.documents.On("MarkdownBlocks", mock.Anything, wsID, "- [ ] Write the tests").Return(blocks, nil).Once()
		description := expectDescription(m, pid, docsModule.ProfileTaskDescription)
		m.documents.On("CreateVersion", mock.Anything,
			docsModule.CreateVersionParams{Document: description, Blocks: blocks, Actor: &uid}, mock.Anything,
		).Return(docsModule.Version{}, nil).Once()
		m.projects.On("CreateTask", mock.Anything, mock.Anything, mock.Anything).
			Return(projectsPkg.Task{ID: types.NewIDV7Random(), Project: pid, Name: "Build"}, nil).Once()
		m.write.ExpectCommit()

		resp, err := r.HandlePostTask(t.Context(), projects.PostTaskInput{
			ID: pid, Name: "Build", DescriptionMarkdown: "- [ ] Write the tests",
			WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, uid),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("non-member non-admin gets 403", func(t *testing.T) {
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("IsAdmin", mock.Anything, uid).Return(false, nil).Once()
		p.On("IsMember", mock.Anything, uid).Return(false, nil).Once()

		in := projects.PostTaskInput{ID: pid, Name: "Build",
			WorkspaceID: wsID,
			Workspace:   ws,
			User:        testhelpers.GetTestUser(t, uid)}

		_, err := r.HandlePostTask(t.Context(), in)
		require.Error(t, err)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Forbidden, restErr.Type)
	})
}
