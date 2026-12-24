package workspaces

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/slugs"
	"busypeople.tech/server/pkg/types"
)

const (
	// MaxNameLength is the maximum length of a workspace name.
	MaxNameLength = 64
	// MaxSlugLength is the maximum length of a workspace slug, shared by
	// every slug (see [slugs.MaxLength]).
	MaxSlugLength = slugs.MaxLength
	// AdminSlug is the host of the instance admin UI under the app
	// domain: admin.<domain>. No workspace can take it.
	AdminSlug = "admin"
)

// ReservedSlugs are the hosts under the app domain kept for the instance,
// that no workspace can take as its slug. The migration
// reserve_workspace_slugs checks the same list.
var ReservedSlugs = []string{AdminSlug, "api", "www"}

var (
	// ErrInvalidSlug is returned when using an invalid slug.
	ErrInvalidSlug = errors.New("invalid slug")
	// ErrReservedSlug is returned when using one of [ReservedSlugs]. It is
	// an [ErrInvalidSlug] too.
	ErrReservedSlug = fmt.Errorf("%w: reserved", ErrInvalidSlug)
	// ErrUsedSlug is returned when using a slug that is already taken.
	ErrUsedSlug = errors.New("used slug")
	// ErrInvalidStorage is returned when the storage referenced at
	// workspace creation or update does not exist. Surfaced from the
	// FK constraint on the `storage` column.
	ErrInvalidStorage = errors.New("invalid storage")
	// ErrStorageAlreadySet is returned when an Update tries to assign
	// a storage to a workspace that already has one. Workspace storage
	// is sticky once set: callers may transition NULL → an id, never
	// the other way and never id → another id.
	ErrStorageAlreadySet = errors.New("workspace storage is already set")
	// ErrInvalidState is returned when a workspace state is not one of
	// active, read_only and locked.
	ErrInvalidState = errors.New("invalid workspace state")
	// ErrInvalidLocale is returned when a workspace's default language is
	// not a supported locale.
	ErrInvalidLocale = errors.New("invalid workspace locale")
)

// CreateParams represents the parameters to create a workspace.
type CreateParams struct {
	Name        string         // Workspace name (required, 1..MaxNameLength).
	Description string         // Optional description.
	Slug        string         // Optional slug; generated from name when empty.
	Plan        types.NullIDV7 // Optional plan assignment.
	// Storage is the optional storage assigned to the workspace. When
	// invalid, ErrInvalidStorage is returned. When unset, the workspace
	// falls back to the instance default storage at the SQL layer; if
	// no default is configured either, the workspace is created with
	// no storage at all (Storage() returns an invalid NullIDV7).
	// Storage is sticky — there is no path to change it after creation.
	Storage types.NullIDV7
	// NoStorage creates the workspace without a storage on purpose, the
	// instance default included: it takes no file, and
	// [Instance.AssignDefaultStorage] leaves it so. It wins over Storage.
	// One can be assigned later, once (see [UpdateParams]).
	NoStorage bool
	// Locale is the workspace's default language, stored as its
	// `workspace.default_locale` setting; empty leaves the setting's
	// default. An unsupported one is ErrInvalidLocale.
	Locale repository.Locale
	// ExternalID is the identifier a SaaS manages the workspace under (nil
	// for a local workspace); taken by another, ErrUsedExternalID.
	ExternalID *string
	// Admin is the acting admin recorded on the audit log entry.
	// nil records a system-initiated event. The REST layer typically sets this
	// from the authenticated context (`authctx.GetUserID(ctx)`).
	Admin *types.IDV7
}

// Create creates a new workspace, publishes a WorkspaceCreated broker
// message and records an admin log entry — all within a single transaction.
// If the caller passes an existing tx, it is reused (the caller owns commit).
func (i *Instance) Create(
	ctx context.Context,
	params CreateParams,
	tx ...pgx.Tx,
) (Workspace, error) {
	if err := validateCreate(params); err != nil {
		return nil, err
	}
	if params.Slug == "" {
		var err error
		params.Slug, err = i.GenerateSlug(ctx, params.Name, tx...)
		if err != nil {
			return nil, fmt.Errorf("failed to generate unique slug: %w", err)
		}
	}
	if err := i.validateSlug(params.Slug); err != nil {
		return nil, err
	}

	var dbDesc pgtype.Text
	if params.Description != "" {
		dbDesc = db.FromString(params.Description)
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return nil, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	res, err := q.InsertWorkspace(ctx, &repository.InsertWorkspaceParams{
		Name:        params.Name,
		Description: dbDesc,
		Slug:        params.Slug,
		NoStorage:   params.NoStorage,
		Storage:     params.Storage,
		ExternalID:  db.FromStringPTR(params.ExternalID),
	})
	if db.IsUniqueViolationOn(err, externalIDIndex) {
		return nil, ErrUsedExternalID
	}
	if db.IsUniqueViolation(err) {
		return nil, ErrUsedSlug
	}
	if db.IsForeignKeyViolation(err) {
		// The only FK on workspaces (today) is `storage`, so an FK
		// violation here means a non-existent storage id was passed.
		return nil, ErrInvalidStorage
	}
	if err != nil {
		i.logger.Warn("failed to create workspace", zap.Error(err))
		return nil, db.Error(err)
	}

	if params.Plan.Valid {
		if err = i.setWorkspacePlan(ctx, q, res.ID, params.Plan); err != nil {
			return nil, err
		}
	}

	if err = i.publishWorkspaceCreated(ctx, tx[0], res.ID); err != nil {
		return nil, err
	}

	if err = i.logWorkspaceCreated(ctx, tx[0], res.ID, params.Admin); err != nil {
		return nil, err
	}

	// Nothing to forget: a workspace being created has no cached settings.
	if err = i.setLocale(ctx, tx[0], res.ID, params.Locale, params.Admin); err != nil {
		return nil, err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}

	return i.WorkspaceFromDB(*res, params.Plan), nil
}

// validateCreate checks a new workspace's name and locale (empty means the
// default one). Its slug is checked once generated.
func validateCreate(params CreateParams) error {
	if params.Name == "" || len(params.Name) > MaxNameLength {
		return fmt.Errorf("workspace name must be between 1 and %d characters", MaxNameLength)
	}
	if params.Locale != "" && !params.Locale.Valid() {
		return ErrInvalidLocale
	}
	return nil
}

// setLocale sets the default language of a workspace, as its admins do in
// its settings; nothing when `locale` is empty.
func (i *Instance) setLocale(
	ctx context.Context,
	tx pgx.Tx,
	id types.IDV7,
	locale repository.Locale,
	admin *types.IDV7,
) error {
	if locale == "" {
		return nil
	}
	if err := i.wsSettings.SetTx(ctx, tx, id, []workspacesettings.Change{
		{Key: workspacesettings.DefaultLocale, Value: new(string(locale))},
	}, admin); err != nil {
		return fmt.Errorf("failed to set the workspace's default language: %w", err)
	}
	return nil
}

func (i *Instance) validateSlug(s string) error {
	if !slugs.Valid(s) {
		return fmt.Errorf(
			"%w: must be lowercase letters and digits in words joined by single hyphens, up to %d characters",
			ErrInvalidSlug,
			MaxSlugLength,
		)
	}
	if slices.Contains(ReservedSlugs, s) {
		return fmt.Errorf("%w: %q", ErrReservedSlug, s)
	}
	return nil
}

func (i *Instance) publishWorkspaceCreated(ctx context.Context, tx pgx.Tx, id types.IDV7) error {
	if _, err := i.broker.Publish(
		ctx,
		broker.ChannelNormal,
		messages.NewWorkspaceCreated(id),
		broker.WithTX(tx),
	); err != nil {
		return fmt.Errorf("failed to publish workspace created message: %w", err)
	}
	return nil
}

func (i *Instance) logWorkspaceCreated(
	ctx context.Context,
	tx pgx.Tx,
	id types.IDV7,
	admin *types.IDV7,
) error {
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       admin,
		Action:      repository.AdminLogActionCreate,
		SubjectType: repository.AdminLogSubjectTypeWorkspace,
		SubjectID:   id.String(),
	}, tx); err != nil {
		return fmt.Errorf("failed to create admin log entry: %w", err)
	}
	return nil
}
