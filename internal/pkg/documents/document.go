package documents

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

const (
	// MaxDocumentNameLength is the application-level limit for a
	// document name. Mirrors the VARCHAR(256) column type.
	MaxDocumentNameLength = 256
)

var (
	// ErrNoSuchDocument is returned when a requested document does not
	// exist, or is not a page of the workspace.
	ErrNoSuchDocument = errors.New("no such document")
	// ErrInvalidDocumentName is returned when a document name is empty
	// or exceeds [MaxDocumentNameLength].
	ErrInvalidDocumentName = errors.New("invalid document name")
	// ErrTrashed is returned when changing a page or folder in the trash.
	ErrTrashed = errors.New("in the trash")
)

// Profile is the kind of a document, which decides what its content may
// hold and where it lives.
type Profile string

const (
	// ProfilePage is a page of the documents base, in the folder tree.
	ProfilePage Profile = "page"
	// ProfileTaskDescription is the description of a task.
	ProfileTaskDescription Profile = "task_description"
	// ProfileMilestoneDescription is the description of a milestone.
	ProfileMilestoneDescription Profile = "milestone_description"
	// ProfileComment is the body of a comment.
	ProfileComment Profile = "comment"
)

// Document is a flat read-model for the `documents` row.
//
// A page lives in the folder tree: `Folder` is its home (null: the root)
// and `Rank` its place among its siblings. Descriptions and comments are
// out of the tree and belong to `Project`; they don't count against the
// workspace's documents quota.
type Document struct {
	ID         types.IDV7
	Workspace  types.IDV7
	Profile    Profile
	Project    types.NullIDV7
	Folder     types.NullIDV7
	Rank       string
	Name       string
	Restricted bool
	CreatedBy  types.NullIDV7
	CreatedAt  time.Time
	UpdatedAt  time.Time
	TrashedAt  *time.Time
	// CreatedViaApp is the AI app the document was created with,
	// UpdatedViaApp the one of its latest version (nil when a member wrote
	// it in BusyPeople).
	CreatedViaApp *viaapp.Mark
	UpdatedViaApp *viaapp.Mark
}

// IsPage reports whether the document is a page of the documents base.
func (d Document) IsPage() bool { return d.Profile == ProfilePage }

// CreateParams carries the columns settable when creating a page.
//
// `Actor` is the acting user, who owns the page; when nil, the page has no
// owner and no activity is recorded (system or seed flow).
type CreateParams struct {
	Workspace types.IDV7
	Folder    types.NullIDV7 // Folder is the home folder; null for the root.
	Name      string
	Actor     *types.IDV7
}

// UpdateParams is a partial update. `Name` is the only mutable column.
type UpdateParams struct {
	Name  *string
	Actor *types.IDV7
}

// ListParams carries the filters of [Instance.List]: pages of a workspace,
// not trashed, sorted by name.
type ListParams struct {
	Workspace types.IDV7
	Project   *types.IDV7 // Project keeps the pages linked to it.
	Task      *types.IDV7 // Task keeps the pages linked to it.
	// TodoTask keeps the pages with a to-do linked to this task, in their
	// current version.
	TodoTask *types.IDV7
	Name     *string        // Name partial-matches case-insensitively.
	Status   *Status        // Status keeps the pages with this status.
	Labels   *labels.Filter // Labels keeps the pages matching a label filter.
	Reviewer *types.IDV7    // Reviewer keeps the pages this member reviews.
	// Viewer keeps the pages it sees; nil keeps them all.
	Viewer *Viewer

	Limit  int32
	Offset int32
}

// Create inserts a page and its empty v1 version atomically, last of its
// folder. The actor owns it. A page created in a project's folder is
// linked to that project.
//
// Emits a `DocumentCreated` broker event and, for a page linked to a
// project, a `create` activity when `Actor` is non-nil.
func (i *Instance) Create(ctx context.Context, params CreateParams, tx ...pgx.Tx) (Document, error) {
	name, err := validName(params.Name)
	if err != nil {
		return Document{}, err
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Document{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	if err = i.checkDocumentsQuota(ctx, params.Workspace, tx...); err != nil {
		return Document{}, err
	}

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	folder, err := i.writableFolder(ctx, q, params.Workspace, params.Folder)
	if err != nil {
		return Document{}, err
	}
	rank, err := i.lastRank(ctx, q, params.Workspace, params.Folder)
	if err != nil {
		return Document{}, err
	}

	d, err := i.insert(ctx, q, &repository.InsertDocumentParams{
		Workspace: params.Workspace,
		Folder:    params.Folder,
		Rank:      rank,
		Profile:   repository.DocumentProfilePage,
		Name:      name,
		CreatedBy: types.NewNullIDV7FromIDV7(params.Actor),
	})
	if err != nil {
		return Document{}, err
	}
	if params.Actor != nil {
		if err = q.InsertDocumentOwner(ctx, &repository.InsertDocumentOwnerParams{
			Document: d.ID,
			User:     *params.Actor,
		}); err != nil {
			i.logger.Warn("failed to add document owner", zap.Error(err))
			return Document{}, db.Error(err)
		}
	}
	if err = i.insertPageEntries(ctx, q, d, folder, params.Actor); err != nil {
		return Document{}, err
	}

	if err = i.publishDocumentCreated(ctx, tx[0], d); err != nil {
		return Document{}, err
	}
	if err = i.live(ctx, tx[0], d.Workspace, EventDocumentCreated, documentEvent(d.ID, d.Folder)); err != nil {
		return Document{}, err
	}
	if err = i.recordActivity(ctx, tx[0], d, repository.ProjectActivityActionCreate, params.Actor); err != nil {
		return Document{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Document{}, err
	}
	DocumentsCreatedTotal.Inc()
	return d, nil
}

// insertPageEntries gives a new page its default access: at the root, the
// workspace members view it; in a project's folder, it is linked to the
// project, whose members view it.
func (i *Instance) insertPageEntries(
	ctx context.Context,
	q repository.TXQuerier,
	d Document,
	folder *Folder,
	actor *types.IDV7,
) error {
	if folder == nil {
		return i.insertRootEntries(ctx, q, d.Workspace, types.NewNullIDV7FromIDV7(&d.ID), types.NullIDV7{}, actor)
	}
	if !folder.Project.Valid {
		return nil
	}
	if _, err := q.InsertDocumentProject(ctx, &repository.InsertDocumentProjectParams{
		Document:  d.ID,
		Project:   folder.Project.IDV7,
		CreatedBy: types.NewNullIDV7FromIDV7(actor),
	}); err != nil {
		i.logger.Warn("failed to link document to project", zap.Error(err))
		return db.Error(err)
	}
	return i.insertProjectLinkEntry(ctx, q, d, folder.Project.IDV7, actor)
}

// CreateDescription creates the empty description document of a task or
// milestone of `project`, out of the tree: `profile` is
// [ProfileTaskDescription] or [ProfileMilestoneDescription]. Deleting the
// project deletes it.
func (i *Instance) CreateDescription(
	ctx context.Context,
	project types.IDV7,
	profile Profile,
	actor *types.IDV7,
	tx ...pgx.Tx,
) (Document, error) {
	if profile != ProfileTaskDescription && profile != ProfileMilestoneDescription {
		return Document{}, fmt.Errorf("%s is not a description profile", profile)
	}
	p, err := i.projects.Get(ctx, project, tx...)
	if err != nil {
		return Document{}, err
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Document{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	d, err := i.insert(ctx, repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...),
		&repository.InsertDocumentParams{
			Workspace: p.Workspace(),
			Profile:   repository.DocumentProfile(profile),
			Name:      "",
			Project:   types.NewNullIDV7FromIDV7(&project),
			CreatedBy: types.NewNullIDV7FromIDV7(actor),
		})
	if err != nil {
		return Document{}, err
	}
	if err = i.publishDocumentCreated(ctx, tx[0], d); err != nil {
		return Document{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Document{}, err
	}
	return d, nil
}

// Get retrieves a document by id. Cross-workspace access must be enforced
// by the caller (compare `Document.Workspace` against the request).
func (i *Instance) Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (Document, error) {
	row, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectDocumentByID(ctx, id)
	if db.IsErrNotFound(err) {
		return Document{}, ErrNoSuchDocument
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to get document")
		return Document{}, db.Error(err)
	}
	return documentFromDB(row), nil
}

// Update renames a document, emits a DocumentUpdated broker message and an
// `update` activity. Returns the updated row.
func (i *Instance) Update(
	ctx context.Context,
	id types.IDV7,
	params UpdateParams,
	tx ...pgx.Tx,
) (Document, error) {
	dbParams := &repository.UpdateDocumentParams{ID: id}
	if params.Name != nil {
		name, err := validName(*params.Name)
		if err != nil {
			return Document{}, err
		}
		dbParams.Name = db.FromString(name)
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Document{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	current, err := q.SelectDocumentByID(ctx, id)
	if db.IsErrNotFound(err) {
		return Document{}, ErrNoSuchDocument
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to get document")
		return Document{}, db.Error(err)
	}
	if err = i.requireChangeable(ctx, q, documentFromDB(current)); err != nil {
		return Document{}, err
	}

	row, err := q.UpdateDocument(ctx, dbParams)
	if db.IsErrNotFound(err) {
		return Document{}, ErrNoSuchDocument
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to update document")
		return Document{}, db.Error(err)
	}
	d := documentFromDB(row)

	if err = i.publishDocumentUpdated(ctx, tx[0], d, integrationevents.ChangeName); err != nil {
		return Document{}, err
	}
	if d.IsPage() {
		if err = i.live(ctx, tx[0], d.Workspace, EventDocumentRenamed, documentEvent(d.ID, d.Folder)); err != nil {
			return Document{}, err
		}
	}
	if err = i.recordActivity(ctx, tx[0], d, repository.ProjectActivityActionUpdate, params.Actor); err != nil {
		return Document{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Document{}, err
	}
	return d, nil
}

// Delete drops a document for good. Cascades to its versions, links and
// owners; blocks stay behind (FK is RESTRICT) for the cleanup ticker.
//
// Emits a `DocumentDeleted` broker event and a `delete` activity.
func (i *Instance) Delete(ctx context.Context, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	row, err := q.SelectDocumentByID(ctx, id)
	if db.IsErrNotFound(err) {
		return ErrNoSuchDocument
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to read document before delete")
		return db.Error(err)
	}
	d := documentFromDB(row)

	// The activity is recorded while the project links still exist.
	if err = i.recordActivity(ctx, tx[0], d, repository.ProjectActivityActionDelete, actor); err != nil {
		return err
	}
	if err = q.DeleteDocument(ctx, id); err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to delete document")
		return db.Error(err)
	}
	if err = i.publishDocumentDeleted(ctx, tx[0], d); err != nil {
		return err
	}
	if d.IsPage() {
		if err = i.live(ctx, tx[0], d.Workspace, EventDocumentDeleted, documentEvent(d.ID, d.Folder)); err != nil {
			return err
		}
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	DocumentsDeletedTotal.Inc()
	return nil
}

// List returns pages of a workspace with optional filters, by name.
// Pagination follows the package convention: `Limit` / `Offset` plus a
// window `COUNT(1) OVER()` returned as the second value.
func (i *Instance) List(ctx context.Context, params ListParams, tx ...pgx.Tx) ([]Document, int64, error) {
	dbParams := &repository.SelectDocumentsParams{
		Workspace:  params.Workspace,
		Limit:      params.Limit,
		Offset:     params.Offset,
		Project:    types.NewNullIDV7FromIDV7(params.Project),
		Task:       types.NewNullIDV7FromIDV7(params.Task),
		TodoTask:   types.NewNullIDV7FromIDV7(params.TodoTask),
		Name:       db.FromStringPTR(params.Name),
		Reviewer:   types.NewNullIDV7FromIDV7(params.Reviewer),
		AllVisible: params.Viewer == nil,
	}
	if params.Status != nil {
		dbParams.Status = repository.NullDocumentStatus{DocumentStatus: *params.Status, Valid: true}
	}
	raw, err := filterJSON(params.Labels)
	if err != nil {
		return nil, 0, err
	}
	dbParams.Labels = raw
	dbParams.LabelValues, dbParams.LabelCategories = labels.PrefilterArgs(params.Labels)
	if params.Viewer != nil {
		if err = i.newAccess(params.Workspace, *params.Viewer).listFilter(ctx, dbParams); err != nil {
			return nil, 0, err
		}
	}
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).SelectDocuments(ctx, dbParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list documents")
		return nil, 0, db.Error(err)
	}

	var total int64
	if len(rows) > 0 {
		total = rows[0].FullCount
	}
	return slicesteroid.Map(rows, func(r *repository.SelectDocumentsRow) Document {
		return documentFromDB(&repository.Document{
			ID: r.ID, Project: r.Project, Name: r.Name, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt,
			UpdatedAt: r.UpdatedAt, ArchivedAt: r.ArchivedAt, Workspace: r.Workspace, Profile: r.Profile,
			Folder: r.Folder, Rank: r.Rank, Restricted: r.Restricted, TrashedAt: r.TrashedAt, TrashedBy: r.TrashedBy,
			CreatedViaApp: r.CreatedViaApp, CreatedViaAppName: r.CreatedViaAppName,
			UpdatedViaApp: r.UpdatedViaApp, UpdatedViaAppName: r.UpdatedViaAppName,
		})
	}), total, nil
}

// requireChangeable checks a page can change: not trashed, and not homed
// in an archived project's folder. Descriptions follow their project,
// which the caller checks.
func (i *Instance) requireChangeable(ctx context.Context, q repository.TXQuerier, d Document) error {
	if !d.IsPage() {
		return nil
	}
	if d.TrashedAt != nil {
		return ErrTrashed
	}
	if _, err := i.writableDepth(ctx, q, d.Workspace, d.Folder); errors.Is(err, projects.ErrProjectArchived) {
		return err
	}
	return nil
}

// insert writes a document row and its empty v1 version.
func (i *Instance) insert(
	ctx context.Context,
	q repository.TXQuerier,
	params *repository.InsertDocumentParams,
) (Document, error) {
	params.ViaApp, params.ViaAppName = viaapp.Columns(ctx)
	row, err := q.InsertDocument(ctx, params)
	if db.IsForeignKeyViolation(err) {
		return Document{}, fmt.Errorf("invalid workspace, folder or project: %w", err)
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to insert document")
		return Document{}, db.Error(err)
	}
	// v1 carries an empty diff — no prior state to diff against.
	if _, err = q.InsertDocumentVersion(ctx, &repository.InsertDocumentVersionParams{
		Document:   row.ID,
		Version:    1,
		Diff:       []byte(`{}`),
		ViaApp:     params.ViaApp,
		ViaAppName: params.ViaAppName,
		CreatedBy:  params.CreatedBy,
	}); err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to insert initial document version")
		return Document{}, db.Error(err)
	}
	return documentFromDB(row), nil
}

// recordActivity emits project_activity rows for a document event.
// Skipped when actor is nil — same convention as `recordTaskActivity`.
//
// A page records it on every project it is linked to. Descriptions are
// hidden from the activity feed under their own subject: an `update` of a
// task or milestone description is recorded against the task (or
// milestone) itself with `Details == "description"`, so its history
// surfaces what changed without leaking the backing document.
func (i *Instance) recordActivity(
	ctx context.Context,
	tx pgx.Tx,
	d Document,
	action repository.ProjectActivityAction,
	actor *types.IDV7,
) error {
	if actor == nil {
		return nil
	}
	if !d.IsPage() {
		return i.recordInternalDocumentActivity(ctx, tx, d, action, actor)
	}
	linked, err := repository.New(tx).SelectDocumentProjects(ctx, d.ID)
	if err != nil {
		i.logger.Warn("failed to read document projects", zap.Error(err))
		return db.Error(err)
	}
	for _, project := range linked {
		if _, err = i.projects.RecordActivity(ctx, projects.RecordActivityParams{
			User:      *actor,
			Project:   project,
			Subject:   repository.ProjectActivitySubjectDocument,
			SubjectID: d.ID,
			Action:    action,
		}, tx); err != nil {
			return fmt.Errorf("failed to record document activity: %w", err)
		}
	}
	return nil
}

// recordInternalDocumentActivity handles the activity-feed policy for
// descriptions and comments. Most actions are silently dropped; an
// `update` on a doc that backs a task or milestone description is
// forwarded to the task (or milestone) subject with
// `Details == "description"`.
func (i *Instance) recordInternalDocumentActivity(
	ctx context.Context,
	tx pgx.Tx,
	d Document,
	action repository.ProjectActivityAction,
	actor *types.IDV7,
) error {
	if action != repository.ProjectActivityActionUpdate || !d.Project.Valid {
		return nil
	}
	subject, subjectID, found, err := i.describedEntity(ctx, tx, d.ID)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	details := projects.ActivityDetailDescription
	if _, err = i.projects.RecordActivity(ctx, projects.RecordActivityParams{
		User:      *actor,
		Project:   d.Project.IDV7,
		Subject:   subject,
		SubjectID: subjectID,
		Action:    repository.ProjectActivityActionUpdate,
		Details:   &details,
	}, tx); err != nil {
		return fmt.Errorf("failed to record description activity: %w", err)
	}
	return nil
}

// describedEntity finds the task or milestone whose description is the
// document `documentID`, as the activity subject to record its edits on.
// `found` is false when the document describes neither.
func (i *Instance) describedEntity(
	ctx context.Context,
	tx pgx.Tx,
	documentID types.IDV7,
) (repository.ProjectActivitySubject, types.IDV7, bool, error) {
	task, err := i.projects.GetTaskByDescriptionDocument(ctx, documentID, tx)
	switch {
	case err == nil && task.IsSubTask():
		return repository.ProjectActivitySubjectSubTask, task.ID, true, nil
	case err == nil:
		return repository.ProjectActivitySubjectTask, task.ID, true, nil
	case !errors.Is(err, projects.ErrNoSuchTask):
		return "", types.IDV7{}, false, fmt.Errorf("failed to look up task for internal document activity: %w", err)
	}

	milestone, err := i.projects.GetMilestoneByDescriptionDocument(ctx, documentID, tx)
	switch {
	case err == nil:
		return repository.ProjectActivitySubjectMilestone, milestone.ID, true, nil
	case errors.Is(err, projects.ErrNoSuchMilestone):
		return "", types.IDV7{}, false, nil
	default:
		return "", types.IDV7{}, false, fmt.Errorf(
			"failed to look up milestone for internal document activity: %w",
			err,
		)
	}
}

func (i *Instance) publishDocumentCreated(ctx context.Context, tx pgx.Tx, d Document) error {
	if err := i.publish(ctx, tx, messages.NewDocumentCreated(d.ID, d.Workspace)); err != nil {
		return err
	}
	return i.pageChange(ctx, tx, d, integrationevents.PageCreated, nil, nil)
}

// publishDocumentUpdated publishes a change of a document; `change` names
// it for integrations ([integrationevents.ChangeName]...).
func (i *Instance) publishDocumentUpdated(ctx context.Context, tx pgx.Tx, d Document, change string) error {
	if err := i.publish(ctx, tx, messages.NewDocumentUpdated(d.ID, d.Workspace)); err != nil {
		return err
	}
	return i.pageChange(ctx, tx, d, integrationevents.PageUpdated, []string{change}, nil)
}

func (i *Instance) publishDocumentDeleted(ctx context.Context, tx pgx.Tx, d Document) error {
	return i.publish(ctx, tx, messages.NewDocumentDeleted(d.ID, d.Workspace))
}

// publish sends a document message in the caller's transaction.
func (i *Instance) publish(ctx context.Context, tx pgx.Tx, msg messages.Message) error {
	if _, err := i.broker.Publish(ctx, broker.ChannelNormal, msg, broker.WithTX(tx)); err != nil {
		return fmt.Errorf("failed to publish %s message: %w", msg.GetType(), err)
	}
	return nil
}

// validName trims a document or folder name and checks its length.
func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxDocumentNameLength {
		return "", ErrInvalidDocumentName
	}
	return name, nil
}

func documentFromDB(r *repository.Document) Document {
	return Document{
		ID:         r.ID,
		Workspace:  r.Workspace,
		Profile:    Profile(r.Profile),
		Project:    r.Project,
		Folder:     r.Folder,
		Rank:       r.Rank,
		Name:       r.Name,
		Restricted: r.Restricted,
		CreatedBy:  r.CreatedBy,
		CreatedAt:  r.CreatedAt,
		UpdatedAt:  r.UpdatedAt,
		TrashedAt:  db.ToTimePTR(r.TrashedAt),

		CreatedViaApp: viaapp.FromColumns(r.CreatedViaApp, r.CreatedViaAppName),
		UpdatedViaApp: viaapp.FromColumns(r.UpdatedViaApp, r.UpdatedViaAppName),
	}
}
