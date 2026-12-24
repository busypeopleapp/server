package workspaces_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/groups"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
	workspacesMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func Test_Resource_HandlePostMember(t *testing.T) {
	const email = "alice@example.com"
	setup := func(t *testing.T) (*workspaces.Resources, *mocks, workspaces.PostMemberInput, *usersMocks.User) {
		t.Helper()
		r, m := getInstance(t)
		wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()

		ws := workspacesMocks.NewWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("Name").Return("Test").Maybe()
		ws.On("NullID").Return(types.NewNullIDV7FromIDV7(&wsID)).Maybe()
		ws.On("URL", mock.Anything).Return("https://test.example.com", nil).Maybe()

		usr := usersMocks.NewUser(t)
		usr.On("ID").Return(userID).Maybe()
		usr.On("Locale").Return(i18n.DefaultLocale).Maybe()
		usr.On("TimeZone").Return((*string)(nil)).Maybe()
		usr.On("GetNames", mock.Anything, mock.Anything).Return(usersPkg.Names{}, nil).Maybe()

		in := workspaces.PostMemberInput{Email: email, FirstName: "Alice", LastName: "Anderson"}
		in.Workspace, in.WorkspaceID = ws, wsID
		in.Session.User = types.NewIDV7Random()
		return r, m, in, usr
	}
	added := func(in workspaces.PostMemberInput, usr *usersMocks.User, invited bool) any {
		return mock.MatchedBy(func(p wsPkg.AddMemberParams) bool {
			return p.Workspace == in.WorkspaceID && p.User == usr.ID() && p.Invited == invited &&
				p.Position == in.Position &&
				*p.Names.FirstName == "Alice" && *p.Names.LastName == "Anderson" && *p.Actor == in.Session.User
		})
	}
	expectMember := func(m *mocks, in workspaces.PostMemberInput, usr *usersMocks.User, hasPassword bool) {
		m.ws.On("GetMember", mock.Anything, in.WorkspaceID, usr.ID()).Return(wsPkg.WorkspaceMember{
			UserID: usr.ID(), Email: email, Active: hasPassword, HasPassword: hasPassword, Since: time.Now(),
		}, nil).Once()
	}

	t.Run("an existing account is added", func(t *testing.T) {
		r, m, in, usr := setup(t)
		in.Position = new("Designer")
		usr.On("HasPassword").Return(true).Once()

		m.write.ExpectBegin()
		m.users.On("GetByEmail", mock.Anything, email, mock.Anything).Return(usr, nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.ws.On("AddMember", mock.Anything, added(in, usr, false), mock.Anything).Return(nil).Once()
		m.write.ExpectCommit()
		expectMember(m, in, usr, true)

		resp, err := r.HandlePostMember(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(workspaces.PostMemberOutput)
		require.True(t, ok)
		assert.Equal(t, workspaces.AccountActive, out.Account)
		assert.Empty(t, out.ActivationLink)
	})

	t.Run("an unknown address gets an account and an invitation", func(t *testing.T) {
		r, m, in, usr := setup(t)
		usr.On("HasPassword").Return(false).Once()
		usr.On("SetNames", mock.Anything, types.NullIDV7{}, mock.MatchedBy(func(n usersPkg.Names) bool {
			return *n.FirstName == "Alice" && *n.LastName == "Anderson"
		}), mock.Anything).Return(usersPkg.Names{}, nil).Once()

		m.write.ExpectBegin()
		m.users.On("GetByEmail", mock.Anything, email, mock.Anything).Return(nil, usersPkg.ErrNoSuchUser).Once()
		m.wsSettings.On("String", mock.Anything, in.WorkspaceID, workspacesettings.DefaultLocale).
			Return("fr_FR", nil).Once()
		m.users.On("Create", mock.Anything, mock.MatchedBy(func(p usersPkg.CreateParams) bool {
			return p.Email == email && p.Locale == repository.LocaleFrFR && !p.Active && p.Password == ""
		}), mock.Anything).Return(usr, nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.ws.On("AddMember", mock.Anything, added(in, usr, true), mock.Anything).Return(nil).Once()
		m.tokens.On("GetValidOneTimeToken", mock.Anything, usr.ID(), "activate", mock.Anything).
			Return("tok", time.Now().Add(time.Hour), nil).Once()
		inviter := usersMocks.NewUser(t)
		inviter.On("Email").Return("lea@example.com").Maybe()
		inviter.On("GetNames", mock.Anything, mock.Anything, mock.Anything).
			Return(usersPkg.Names{FirstName: new("Léa"), LastName: new("Martin")}, nil).Once()
		m.users.On("Get", mock.Anything, in.Session.User, mock.Anything).Return(inviter, nil).Once()
		m.invMailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
			return msg.Data.Layout == mailing.LayoutPass && msg.Data.Facts[0].Value == "Léa Martin" &&
				msg.Data.Workspace.Initial == "T"
		}), mock.Anything).Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()
		expectMember(m, in, usr, false)

		resp, err := r.HandlePostMember(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.PostMemberOutput)
		require.True(t, ok)
		assert.Equal(t, workspaces.AccountPending, out.Account)
		assert.Empty(t, out.ActivationLink, "the link is mailed")
	})

	t.Run("without mailing, the response carries the activation link", func(t *testing.T) {
		r, m, in, usr := setup(t)
		in.Locale = new(repository.LocaleEnUS)
		usr.On("HasPassword").Return(false).Once()
		usr.On("SetNames", mock.Anything, types.NullIDV7{}, mock.Anything, mock.Anything).
			Return(usersPkg.Names{}, nil).Once()

		m.write.ExpectBegin()
		m.users.On("GetByEmail", mock.Anything, email, mock.Anything).Return(nil, usersPkg.ErrNoSuchUser).Once()
		m.users.On("Create", mock.Anything, mock.MatchedBy(func(p usersPkg.CreateParams) bool {
			return p.Locale == repository.LocaleEnUS
		}), mock.Anything).Return(usr, nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(false).Once()
		m.ws.On("AddMember", mock.Anything, added(in, usr, false), mock.Anything).Return(nil).Once()
		m.tokens.On("GetValidOneTimeToken", mock.Anything, usr.ID(), "activate", mock.Anything).
			Return("tok", time.Now().Add(time.Hour), nil).Once()
		m.write.ExpectCommit()
		expectMember(m, in, usr, false)

		resp, err := r.HandlePostMember(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.PostMemberOutput)
		require.True(t, ok)
		assert.Equal(t, "https://test.example.com/activate/tok?locale=en_US", out.ActivationLink)
	})

	t.Run("an active member is a conflict", func(t *testing.T) {
		r, m, in, usr := setup(t)
		usr.On("HasPassword").Return(true).Once()

		m.write.ExpectBegin()
		m.users.On("GetByEmail", mock.Anything, email, mock.Anything).Return(usr, nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.ws.On("AddMember", mock.Anything, mock.Anything, mock.Anything).Return(wsPkg.ErrAlreadyMember).Once()
		m.write.ExpectRollback()

		_, err := r.HandlePostMember(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
	})

	t.Run("an email outside the allowed domains names the field", func(t *testing.T) {
		r, m, in, usr := setup(t)
		usr.On("HasPassword").Return(true).Once()

		m.write.ExpectBegin()
		m.users.On("GetByEmail", mock.Anything, email, mock.Anything).Return(usr, nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.ws.On("AddMember", mock.Anything, mock.Anything, mock.Anything).
			Return(wsPkg.ErrEmailDomainNotAllowed).Once()
		m.write.ExpectRollback()

		_, err := r.HandlePostMember(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Contains(t, restErr.Fields, "email")
	})

	t.Run("invalid names name the field", func(t *testing.T) {
		r, m, in, usr := setup(t)
		usr.On("HasPassword").Return(true).Once()

		m.write.ExpectBegin()
		m.users.On("GetByEmail", mock.Anything, email, mock.Anything).Return(usr, nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.ws.On("AddMember", mock.Anything, mock.Anything, mock.Anything).
			Return(&wsPkg.MemberNameError{Field: "title", Max: wsPkg.MaxMemberTitleLength}).Once()
		m.write.ExpectRollback()

		_, err := r.HandlePostMember(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Contains(t, restErr.Fields, "title")
	})

	t.Run("an unknown locale is refused", func(t *testing.T) {
		r, _, in, _ := setup(t)
		in.Locale = new(repository.Locale("xx_XX"))

		_, err := r.HandlePostMember(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	project := func(t *testing.T, ws types.IDV7, archived bool) *projectsMocks.Project {
		t.Helper()
		p := projectsMocks.NewProject(t)
		id := types.NewIDV7Random()
		p.On("ID").Return(id).Maybe()
		p.On("Workspace").Return(ws).Maybe()
		p.On("Slug").Return("apollo").Maybe()
		p.On("Name").Return("Apollo").Maybe()
		var at *time.Time
		if archived {
			at = new(time.Now())
		}
		p.On("ArchivedAt").Return(at).Maybe()
		return p
	}

	t.Run("projects and groups are joined with the member, and echoed", func(t *testing.T) {
		r, m, in, usr := setup(t)
		p := project(t, in.WorkspaceID, false)
		group := types.NewIDV7Random()
		in.Projects = []types.IDV7{p.ID(), p.ID()}
		in.Groups = []types.IDV7{group}
		m.projects.On("Get", mock.Anything, p.ID()).Return(p, nil).Once()
		m.groups.On("Get", mock.Anything, in.WorkspaceID, group).
			Return(groups.Group{ID: group, Name: "Design"}, nil).Once()
		usr.On("HasPassword").Return(true).Once()

		m.write.ExpectBegin()
		m.users.On("GetByEmail", mock.Anything, email, mock.Anything).Return(usr, nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.ws.On("AddMember", mock.Anything, added(in, usr, false), mock.Anything).Return(nil).Once()
		m.projects.On("AddMemberWithWorkspace", mock.Anything, p.ID(), usr.ID(), &in.Session.User, mock.Anything).
			Return(nil).Once()
		m.groups.On("AddMembers", mock.Anything, in.WorkspaceID, group, []types.IDV7{usr.ID()},
			&in.Session.User, mock.Anything).Return(nil).Once()
		m.write.ExpectCommit()
		expectMember(m, in, usr, true)

		resp, err := r.HandlePostMember(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.PostMemberOutput)
		require.True(t, ok)
		assert.Equal(t, []workspaces.JoinedProjectOutput{{ID: p.ID(), Slug: "apollo", Name: "Apollo"}}, out.Projects)
		assert.Equal(t, []workspaces.JoinedGroupOutput{{ID: group, Name: "Design"}}, out.Groups)
	})

	t.Run("an unknown, archived or other workspace's project names the field, before any change", func(t *testing.T) {
		for name, get := range map[string]func(t *testing.T, ws types.IDV7) (any, error){
			"unknown":  func(*testing.T, types.IDV7) (any, error) { return nil, projectsPkg.ErrNoSuchProject },
			"archived": func(t *testing.T, ws types.IDV7) (any, error) { return project(t, ws, true), nil },
			"foreign": func(t *testing.T, _ types.IDV7) (any, error) {
				return project(t, types.NewIDV7Random(), false), nil
			},
		} {
			t.Run(name, func(t *testing.T) {
				r, m, in, _ := setup(t)
				id := types.NewIDV7Random()
				in.Projects = []types.IDV7{id}
				p, err := get(t, in.WorkspaceID)
				m.projects.On("Get", mock.Anything, id).Return(p, err).Once()

				_, err = r.HandlePostMember(t.Context(), in)
				var restErr *resterrors.Error
				require.ErrorAs(t, err, &restErr)
				assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
				assert.Contains(t, restErr.Fields, "projects")
			})
		}
	})

	t.Run("an unknown group names the field", func(t *testing.T) {
		r, m, in, _ := setup(t)
		group := types.NewIDV7Random()
		in.Groups = []types.IDV7{group}
		m.groups.On("Get", mock.Anything, in.WorkspaceID, group).Return(groups.Group{}, groups.ErrNoSuchGroup).Once()

		_, err := r.HandlePostMember(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Contains(t, restErr.Fields, "groups")
	})

	t.Run("a failure joining a project rolls the member back", func(t *testing.T) {
		r, m, in, usr := setup(t)
		p := project(t, in.WorkspaceID, false)
		in.Projects = []types.IDV7{p.ID()}
		m.projects.On("Get", mock.Anything, p.ID()).Return(p, nil).Once()
		usr.On("HasPassword").Return(true).Once()
		m.write.ExpectBegin()
		m.users.On("GetByEmail", mock.Anything, email, mock.Anything).Return(usr, nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.ws.On("AddMember", mock.Anything, added(in, usr, false), mock.Anything).Return(nil).Once()
		m.projects.On("AddMemberWithWorkspace", mock.Anything, p.ID(), usr.ID(), &in.Session.User, mock.Anything).
			Return(assert.AnError).Once()
		m.write.ExpectRollback()

		_, err := r.HandlePostMember(t.Context(), in)
		require.ErrorIs(t, err, assert.AnError)
	})
}
