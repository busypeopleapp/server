package documents

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/groups"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	workspacesResource "busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// Reference kinds [Resources.HandleResolve] answers.
const (
	KindDocument = "document"
	KindFolder   = "folder"
	KindTask     = "task"
	KindProject  = "project"
	KindMember   = "member"
	KindGroup    = "group"
)

// HandleResolve returns the display data of up to 100 references, of
// any kind, keyed by kind and id: what the caller cannot see is
// `restricted`, what is gone (or of another workspace) `deleted`.
func (r *Resources) HandleResolve(ctx context.Context, in ResolveInput) (route.Response, error) {
	ids := make(map[string][]types.IDV7)
	var events []ReferenceInput
	for _, ref := range in.References {
		if ref.Kind == KindEvent {
			events = append(events, ref)
			continue
		}
		ids[ref.Kind] = append(ids[ref.Kind], ref.ID)
	}
	res := &resolver{r: r, in: in.AuthenticatedWorkspaceUser}
	out := ResolveOutput{
		Documents: map[string]ResolvedDocument{},
		Folders:   map[string]ResolvedFolder{},
		Tasks:     map[string]ResolvedTask{},
		Projects:  map[string]ResolvedProject{},
		Members:   map[string]ResolvedMember{},
		Groups:    map[string]ResolvedGroup{},
		Messages:  map[string]ResolvedMessage{},
		Events:    map[string]ResolvedEvent{},
		Files:     map[string]ResolvedFile{},
	}
	if err := res.documents(ctx, unique(ids[KindDocument]), &out); err != nil {
		return route.Response{}, err
	}
	if err := res.folders(ctx, unique(ids[KindFolder]), &out); err != nil {
		return route.Response{}, err
	}
	if err := res.projects(ctx, unique(ids[KindProject]), &out); err != nil {
		return route.Response{}, err
	}
	if err := res.tasks(ctx, unique(ids[KindTask]), &out); err != nil {
		return route.Response{}, err
	}
	if err := res.members(ctx, unique(ids[KindMember]), &out); err != nil {
		return route.Response{}, err
	}
	if err := res.groups(ctx, unique(ids[KindGroup]), &out); err != nil {
		return route.Response{}, err
	}
	if err := res.messages(ctx, unique(ids[KindMessage]), &out); err != nil {
		return route.Response{}, err
	}
	if err := res.events(ctx, events, &out); err != nil {
		return route.Response{}, err
	}
	if err := res.files(ctx, unique(ids[KindFile]), &out); err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterResolveRoute registers POST /resolve.
func (r *Resources) RegisterResolveRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/resolve", r.HandleResolve,
		route.WithAllowedInReadOnly(),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &ResolveOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN,
			"The references' display data, by kind and id")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Resolve references")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Return the display data of up to 100 references a page holds, all kinds mixed (document, folder, task, project, member, group, message, event, file), keyed by kind and id; an occurrence of a repeating event is keyed by its id, a slash and its original start (RFC 3339, UTC). What the caller cannot see answers restricted, without a name; what is gone or of another workspace answers deleted. A message of a private (end-to-end encrypted) chat, which documents never quote, answers private, without content; an event the caller sees the busy slot of only comes with busy and its times. A comment comes with its thread and the page or the task it is on (comment). It does not need the documents base.",
		)),
		route.WithScope("pages:read"),
	)
}

// resolver resolves the references of one request.
type resolver struct {
	r  *Resources
	in workspace.AuthenticatedWorkspaceUser

	viewer   *docsModule.Viewer
	memberOf map[types.IDV7]struct{} // memberOf is the caller's projects, read once.
}

// getViewer returns the caller, read once.
func (res *resolver) getViewer(ctx context.Context) (docsModule.Viewer, error) {
	if res.viewer == nil {
		v, err := res.r.viewer(ctx, res.in)
		if err != nil {
			return docsModule.Viewer{}, err
		}
		res.viewer = &v
	}
	return *res.viewer, nil
}

// projectVisible returns a project of the workspace and whether the caller
// sees it: workspace admins and its members always, everyone when it is
// not private. A project that is gone or of another workspace is nil.
func (res *resolver) projectVisible(ctx context.Context, id types.IDV7) (projects.Project, bool, error) {
	p, err := res.r.projects.Get(ctx, id)
	if errors.Is(err, projects.ErrNoSuchProject) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("failed to get project: %w", err)
	}
	if p.Workspace() != res.in.WorkspaceID {
		return nil, false, nil
	}
	if !p.Private() {
		return p, true, nil
	}
	viewer, err := res.getViewer(ctx)
	if err != nil {
		return nil, false, err
	}
	if viewer.Admin {
		return p, true, nil
	}
	if res.memberOf == nil {
		mine, errMine := res.r.projects.GetUserProjectsInWorkspace(ctx, viewer.User, res.in.WorkspaceID)
		if errMine != nil {
			return nil, false, fmt.Errorf("failed to get the caller's projects: %w", errMine)
		}
		res.memberOf = make(map[types.IDV7]struct{}, len(mine))
		for _, m := range mine {
			res.memberOf[m.ID()] = struct{}{}
		}
	}
	_, member := res.memberOf[id]
	return p, member, nil
}

// documents resolves documents: pages, descriptions and comments.
func (res *resolver) documents(ctx context.Context, ids []types.IDV7, out *ResolveOutput) error {
	docs := make([]docsModule.Document, 0, len(ids))
	for _, id := range ids {
		d, err := res.r.documents.Get(ctx, id)
		if errors.Is(err, docsModule.ErrNoSuchDocument) || (err == nil && d.Workspace != res.in.WorkspaceID) {
			out.Documents[id.String()] = ResolvedDocument{Deleted: true}
			continue
		}
		if err != nil {
			return fmt.Errorf("failed to get document: %w", err)
		}
		docs = append(docs, d)
	}
	if len(docs) == 0 {
		return nil
	}
	viewer, err := res.getViewer(ctx)
	if err != nil {
		return err
	}
	levels, err := res.r.documents.DocumentLevels(ctx, res.in.WorkspaceID, viewer, docs)
	if err != nil {
		return fmt.Errorf("failed to resolve document access: %w", err)
	}
	comments, err := res.comments(ctx, docs, levels)
	if err != nil {
		return err
	}
	for _, d := range docs {
		level := levels[d.ID]
		if level < docsModule.LevelView {
			out.Documents[d.ID.String()] = ResolvedDocument{Restricted: true}
			continue
		}
		out.Documents[d.ID.String()] = ResolvedDocument{
			Name:    d.Name,
			Profile: string(d.Profile),
			Folder:  d.Folder,
			Project: d.Project,
			Access:  level.String(),
			Trashed: d.TrashedAt != nil,
			Comment: comments[d.ID],
		}
	}
	return nil
}

// comments returns where the comments the caller sees among documents are,
// by document. A task's is left out for an integration that reads no task.
func (res *resolver) comments(
	ctx context.Context,
	docs []docsModule.Document,
	levels map[types.IDV7]docsModule.Level,
) (map[types.IDV7]*ResolvedComment, error) {
	var bodies []types.IDV7
	for _, d := range docs {
		if d.Profile == docsModule.ProfileComment && levels[d.ID] >= docsModule.LevelView {
			bodies = append(bodies, d.ID)
		}
	}
	if len(bodies) == 0 {
		return map[types.IDV7]*ResolvedComment{}, nil
	}
	targets, err := res.r.documents.CommentTargets(ctx, bodies)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve where comments are: %w", err)
	}
	out := make(map[types.IDV7]*ResolvedComment, len(targets))
	for body, t := range targets {
		if t.Task.Valid && res.lacks(ctx, "tasks:read") {
			continue
		}
		out[body] = &ResolvedComment{Thread: t.Thread, Document: t.Document, Task: t.Task}
	}
	return out, nil
}

// folders resolves folders.
func (res *resolver) folders(ctx context.Context, ids []types.IDV7, out *ResolveOutput) error {
	folders := make([]docsModule.Folder, 0, len(ids))
	for _, id := range ids {
		f, err := res.r.documents.GetFolder(ctx, res.in.WorkspaceID, id)
		if errors.Is(err, docsModule.ErrNoSuchFolder) {
			out.Folders[id.String()] = ResolvedFolder{Deleted: true}
			continue
		}
		if err != nil {
			return fmt.Errorf("failed to get folder: %w", err)
		}
		folders = append(folders, f)
	}
	if len(folders) == 0 {
		return nil
	}
	viewer, err := res.getViewer(ctx)
	if err != nil {
		return err
	}
	folderIDs := make([]types.IDV7, 0, len(folders))
	for _, f := range folders {
		folderIDs = append(folderIDs, f.ID)
	}
	levels, err := res.r.documents.FolderLevels(ctx, res.in.WorkspaceID, viewer, folderIDs)
	if err != nil {
		return fmt.Errorf("failed to resolve folder access: %w", err)
	}
	for _, f := range folders {
		level := levels[f.ID]
		if level < docsModule.LevelView {
			out.Folders[f.ID.String()] = ResolvedFolder{Restricted: true}
			continue
		}
		out.Folders[f.ID.String()] = ResolvedFolder{
			Name:    f.Name,
			Parent:  f.Parent,
			System:  string(f.System),
			Project: f.Project,
			Access:  level.String(),
			Trashed: f.TrashedAt != nil,
		}
	}
	return nil
}

// projects resolves projects.
func (res *resolver) projects(ctx context.Context, ids []types.IDV7, out *ResolveOutput) error {
	for _, id := range ids {
		if res.lacks(ctx, "tasks:read") {
			out.Projects[id.String()] = ResolvedProject{Restricted: true}
			continue
		}
		p, visible, err := res.projectVisible(ctx, id)
		switch {
		case err != nil:
			return err
		case p == nil:
			out.Projects[id.String()] = ResolvedProject{Deleted: true}
		case !visible:
			out.Projects[id.String()] = ResolvedProject{Restricted: true}
		default:
			out.Projects[id.String()] = ResolvedProject{
				Name:       p.Name(),
				Slug:       p.Slug(),
				LucideIcon: p.LucideIcon(),
				Private:    p.Private(),
				Archived:   p.ArchivedAt() != nil,
			}
		}
	}
	return nil
}

// tasks resolves tasks: they follow their project's visibility.
func (res *resolver) tasks(ctx context.Context, ids []types.IDV7, out *ResolveOutput) error {
	for _, id := range ids {
		if res.lacks(ctx, "tasks:read") {
			out.Tasks[id.String()] = ResolvedTask{Restricted: true}
			continue
		}
		t, err := res.r.projects.GetTask(ctx, id)
		if errors.Is(err, projects.ErrNoSuchTask) {
			out.Tasks[id.String()] = ResolvedTask{Deleted: true}
			continue
		}
		if err != nil {
			return fmt.Errorf("failed to get task: %w", err)
		}
		p, visible, err := res.projectVisible(ctx, t.Project)
		switch {
		case err != nil:
			return err
		case p == nil:
			out.Tasks[id.String()] = ResolvedTask{Deleted: true}
		case !visible:
			out.Tasks[id.String()] = ResolvedTask{Restricted: true}
		default:
			out.Tasks[id.String()] = ResolvedTask{
				Number:    t.Number,
				Name:      t.Name,
				Project:   types.NewNullIDV7FromIDV7(&t.Project),
				Status:    t.Status,
				Assignee:  t.Assignee,
				DueDate:   t.DueDate,
				Completed: t.CompletedAt != nil,
				Archived:  t.ArchivedAt != nil,
			}
		}
	}
	return nil
}

// members resolves members, removed ones included.
func (res *resolver) members(ctx context.Context, ids []types.IDV7, out *ResolveOutput) error {
	if len(ids) == 0 {
		return nil
	}
	found, err := res.r.members.GetMembers(ctx, res.in.WorkspaceID, ids)
	if err != nil {
		return fmt.Errorf("failed to get members: %w", err)
	}
	for _, id := range ids {
		out.Members[id.String()] = ResolvedMember{Deleted: true}
	}
	for _, m := range found {
		out.Members[m.UserID.String()] = ResolvedMember{
			Title:      m.Title,
			FirstName:  m.FirstName,
			MiddleName: m.MiddleName,
			LastName:   m.LastName,
			Nickname:   m.Nickname,
			Position:   m.Position,
			Picture:    workspacesResource.NewMemberPictureOutput(m.Picture),
			Active:     m.Active && !m.Removed,
			Removed:    m.Removed,
		}
	}
	return nil
}

// groups resolves groups.
func (res *resolver) groups(ctx context.Context, ids []types.IDV7, out *ResolveOutput) error {
	if len(ids) == 0 {
		return nil
	}
	found, _, err := res.r.groups.List(ctx, groups.ListParams{
		Workspace: res.in.WorkspaceID,
		IDs:       ids,
		Limit:     int32(len(ids)),
	})
	if err != nil {
		return fmt.Errorf("failed to get groups: %w", err)
	}
	for _, id := range ids {
		out.Groups[id.String()] = ResolvedGroup{Deleted: true}
	}
	for _, g := range found {
		out.Groups[g.ID.String()] = ResolvedGroup{Name: g.Name, MembersCount: g.MembersCount}
	}
	return nil
}

// unique returns the ids once each, in their first order.
func unique(ids []types.IDV7) []types.IDV7 {
	seen := make(map[types.IDV7]struct{}, len(ids))
	out := make([]types.IDV7, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	return out
}

// lacks tells whether the caller is an integration whose token does not
// hold `scope`: what it would resolve is restricted.
func (res *resolver) lacks(ctx context.Context, scope string) bool {
	return auth.IsIntegration(ctx) && auth.RequireScope(ctx, scope) != nil
}
