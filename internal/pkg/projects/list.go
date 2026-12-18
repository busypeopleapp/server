package projects

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// ListParams represents the parameters to list projects of a workspace.
//
// `Caller` and `CallerIsWorkspaceAdmin` drive the private-project
// visibility filter:
//   - public projects are always returned;
//   - private projects are returned only when `CallerIsWorkspaceAdmin`
//     is true OR `Caller` is set AND the caller is a member of the
//     project.
//
// A zero `Caller` (no logged-in user) hides every private project —
// that's the safe default for service-to-service or pre-auth callers.
type ListParams struct {
	Workspace types.IDV7 // Workspace owning the projects (required).
	Name      *string    // Optional name filter.

	// Caller is the authenticated user the list is rendered for; used
	// by the visibility filter for private projects. Zero value means
	// "no caller" — private projects are hidden.
	Caller types.IDV7
	// CallerIsWorkspaceAdmin short-circuits the private filter when
	// true (workspace admins see every project in their workspace).
	CallerIsWorkspaceAdmin bool
	// Archived tells whether archived projects are listed; the zero
	// value hides them.
	Archived ArchivedFilter
	// Group, when set, lists only the projects of this project group.
	Group *types.IDV7
	// WithoutGroup lists only the projects in no group.
	WithoutGroup bool

	Limit  int32 // Number of items to return.
	Offset int32 // Number of items to skip.
}

// ArchivedFilter tells whether a listing includes archived projects.
type ArchivedFilter string

const (
	// ArchivedHide leaves archived projects out (the default).
	ArchivedHide ArchivedFilter = "hide"
	// ArchivedShow lists archived projects with the others.
	ArchivedShow ArchivedFilter = "show"
	// ArchivedOnly lists only archived projects.
	ArchivedOnly ArchivedFilter = "only"
)

// List returns a paginated list of projects matching the given parameters.
func (i *Instance) List(ctx context.Context, params ListParams, tx ...pgx.Tx) ([]Project, int64, error) {
	dbParams := &repository.SelectProjectsParams{
		Workspace:       params.Workspace,
		Limit:           params.Limit,
		Offset:          params.Offset,
		CallerIsWsAdmin: db.FromBool(params.CallerIsWorkspaceAdmin),
		Archived:        string(params.Archived),
	}
	if !params.Caller.Zero() {
		dbParams.Caller = types.NewNullIDV7FromIDV7(&params.Caller)
	}

	if params.Name != nil {
		dbParams.Name = db.FromString(*params.Name)
	}
	if params.Group != nil {
		dbParams.ProjectGroup = types.NewNullIDV7FromIDV7(params.Group)
		if params.WithoutGroup {
			dbParams.WithoutGroup = db.FromBool(true)
		}
	}

	queries := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	dbRes, err := queries.SelectProjects(ctx, dbParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list projects")
		return nil, 0, db.Error(err)
	}

	var total int64
	if len(dbRes) > 0 {
		total = dbRes[0].FullCount
	}

	return slicesteroid.Map(dbRes, func(p *repository.SelectProjectsRow) Project {
		return i.ProjectFromDB(p.Project, p.MemberCount, p.AdminCount, p.OpenedTasksCount)
	}), total, nil
}
