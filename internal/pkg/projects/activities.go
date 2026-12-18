package projects

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// ActivityDetailDescription is the detail of the activity of a description
// edit, recorded on the task (or milestone) it describes.
const ActivityDetailDescription = "description"

// ActivityDetailParent is the detail of the activity of a task moved under
// another task, or made a task of its own ([Activity.Parent] tells which).
const ActivityDetailParent = "parent"

// Activity is a flat read-model for `projects_activities`. The PG enum
// types are surfaced as-is from the repository layer so callers don't
// have to redeclare them; the row is append-only so there is no
// `UpdatedAt`.
//
// `Details` is an optional free-form discriminator paired with
// `(Subject, SubjectID)` — e.g. "status" / "due_date" /
// "description" — telling clients *what kind* of change happened.
// Nil for self-describing actions (create / archive / delete).
type Activity struct {
	ID types.IDV7
	// User is the actor; null once they were erased from the workspace.
	User      types.NullIDV7
	Project   types.IDV7
	Subject   repository.ProjectActivitySubject
	SubjectID types.IDV7
	Action    repository.ProjectActivityAction
	Details   *string
	// ViaApp is the AI app the activity was made with; nil for a member
	// in BusyPeople.
	ViaApp *viaapp.Mark
	// Parent is the task a move ([ActivityDetailParent]) put the subject
	// under; nil for other activities and for a task made a task of its own.
	Parent *ActivityParent
	// PreviousMilestone is the milestone a task left, on the activity
	// detailed [activityDetailMilestone] that a move under a parent
	// records; nil otherwise.
	PreviousMilestone *ActivityMilestone
	// PreviousSprint is the sprint a task left, on the activity detailed
	// [activityDetailSprint] that a move under a parent records; nil
	// otherwise.
	PreviousSprint *int32
	// StatusFrom and StatusTo are the statuses a status change (detailed
	// `status`) left and reached, nil for todo, and on other activities
	// and those recorded before they were kept.
	StatusFrom *ActivityStatus
	StatusTo   *ActivityStatus
	// Thread is the comment thread of the activity: the one a `comment`
	// activity opened, or the one opened on a status change, a completion
	// or an archiving. Zero without one, and once the thread is gone.
	Thread    types.NullIDV7
	CreatedAt time.Time
}

// ActivityParent is the parent task of a move activity. Number and Name
// are nil once that task is deleted, and always nil on the activity
// [Instance.RecordActivity] returns.
type ActivityParent struct {
	ID     types.IDV7
	Number *int64
	Name   *string
}

// ActivityStatus is a task status an activity names: its id, and its
// name when the activity was recorded (nil when it was already gone).
type ActivityStatus struct {
	ID   types.IDV7
	Name *string
}

// ActivityMilestone is a milestone an activity names: its id, and its
// name when the activity was recorded (nil when it was already gone).
type ActivityMilestone struct {
	ID   types.IDV7
	Name *string
}

// RecordActivityParams carries the non-derived columns of a project activity row.
//
// `User` is the actor (the user that performed the action).
// `Subject` + `SubjectID` identify the affected entity (task / sub-task /
// milestone / ...). `Project` is required and FK-checked. `Details` is
// the optional free-form discriminator (see [Activity.Details]).
type RecordActivityParams struct {
	User      types.IDV7
	Project   types.IDV7
	Subject   repository.ProjectActivitySubject
	SubjectID types.IDV7
	Action    repository.ProjectActivityAction
	Details   *string
	// Parent is the new parent task of a move ([ActivityDetailParent]).
	Parent *types.IDV7
	// Thread is the comment thread a `comment` activity opened.
	Thread *types.IDV7
	// PreviousMilestone and PreviousSprint are the milestone and the
	// sprint a task left (see [Activity.PreviousMilestone]).
	PreviousMilestone *types.IDV7
	PreviousSprint    *int32
	// StatusFrom and StatusTo are the statuses a status change left and
	// reached, zero for todo (see [Activity.StatusFrom]).
	StatusFrom types.NullIDV7
	StatusTo   types.NullIDV7
}

// ListActivitiesParams carries the optional filters for [Instance.ListActivities].
//
// `Project` is required. `Subject` filters to a single subject kind; nil
// means "all subjects". `SubjectID` narrows further to a single entity
// of that subject kind; it is only meaningful when `Subject` is set
// (the SQL `subject = X AND subject_id = Y` predicate aligns the row
// with the `(subject, subject_id, id DESC)` index — callers passing
// `SubjectID` without `Subject` get a partial filter, but the handler
// rejects that combination before this layer is reached). `Since`
// returns rows strictly newer than the given activity id (UUIDv7
// monotonicity makes id-based "since" equivalent to time-based but
// with a unique tiebreaker). `SinceDate` returns rows created at or
// after the given time (inclusive); nil means no bound. Both since
// filters apply when set.
type ListActivitiesParams struct {
	Project   types.IDV7
	Subject   *repository.ProjectActivitySubject
	SubjectID *types.IDV7
	Since     *types.IDV7
	SinceDate *time.Time

	Limit  int32
	Offset int32
}

// CountActivitiesParams carries the filters for [Instance.CountActivities].
// They mean the same as in [ListActivitiesParams], which adds pagination.
type CountActivitiesParams struct {
	Project   types.IDV7
	Subject   *repository.ProjectActivitySubject
	SubjectID *types.IDV7
	Since     *types.IDV7
	SinceDate *time.Time
}

// CountActivities returns the number of activities of a project matching
// the filters, without pagination.
func (i *Instance) CountActivities(
	ctx context.Context,
	params CountActivitiesParams,
	tx ...pgx.Tx,
) (int64, error) {
	count, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		CountProjectActivities(ctx, params.toDB())
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to count project activities")
		return 0, db.Error(err)
	}
	return count, nil
}

// RecordActivity inserts an activity row. Append-only by design — there
// is no update or delete API beyond the retention sweep. Exposed so other
// packages (documents, for descriptions) record without depending on the
// repository directly. The row keeps the AI app of the context, if any;
// a task's description edit ([ActivityDetailDescription]) also becomes
// the task's last change, with that app or none.
func (i *Instance) RecordActivity(
	ctx context.Context,
	params RecordActivityParams,
	tx ...pgx.Tx,
) (Activity, error) {
	dbParams := &repository.InsertProjectActivityParams{
		User:      params.User,
		Project:   params.Project,
		Subject:   params.Subject,
		SubjectID: params.SubjectID,
		Action:    params.Action,
		Parent:    types.NewNullIDV7FromIDV7(params.Parent),
		Thread:    types.NewNullIDV7FromIDV7(params.Thread),

		PreviousMilestone: types.NewNullIDV7FromIDV7(params.PreviousMilestone),
		PreviousSprint:    db.FromInt4PTR(params.PreviousSprint),
		StatusFrom:        params.StatusFrom,
		StatusTo:          params.StatusTo,
	}
	if params.Details != nil {
		dbParams.Details = db.FromString(*params.Details)
	}
	dbParams.ViaApp, dbParams.ViaAppName = viaapp.Columns(ctx)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	row, err := q.InsertProjectActivity(ctx, dbParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to record project activity")
		return Activity{}, db.Error(err)
	}
	if err = i.integrationChange(ctx, params, tx...); err != nil {
		return Activity{}, err
	}
	if params.Details != nil && *params.Details == ActivityDetailDescription &&
		(params.Subject == repository.ProjectActivitySubjectTask ||
			params.Subject == repository.ProjectActivitySubjectSubTask) {
		if err = q.SetTaskUpdatedViaApp(ctx, &repository.SetTaskUpdatedViaAppParams{
			ID: params.SubjectID, ViaApp: dbParams.ViaApp, ViaAppName: dbParams.ViaAppName,
		}); err != nil {
			i.logger.With(zap.Error(err)).Warn("failed to mark the task's description change")
			return Activity{}, db.Error(err)
		}
	}
	return activityFromDB(row), nil
}

// ListActivities returns activities of a project ordered newest-first.
// Pagination follows the package convention: `Limit` / `Offset` plus a
// window `COUNT(1) OVER()` returned as the second value.
func (i *Instance) ListActivities(
	ctx context.Context,
	params ListActivitiesParams,
	tx ...pgx.Tx,
) ([]Activity, int64, error) {
	filter := CountActivitiesParams{
		Project:   params.Project,
		Subject:   params.Subject,
		SubjectID: params.SubjectID,
		Since:     params.Since,
		SinceDate: params.SinceDate,
	}.toDB()
	dbParams := &repository.SelectProjectActivitiesParams{
		Project:   filter.Project,
		Subject:   filter.Subject,
		SubjectID: filter.SubjectID,
		Since:     filter.Since,
		SinceDate: filter.SinceDate,
		Limit:     params.Limit,
		Offset:    params.Offset,
	}

	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectProjectActivities(ctx, dbParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list project activities")
		return nil, 0, db.Error(err)
	}

	var total int64
	if len(rows) > 0 {
		total = rows[0].FullCount
	}
	return slicesteroid.Map(rows, func(r *repository.SelectProjectActivitiesRow) Activity {
		return Activity{
			ID:        r.ID,
			User:      r.User,
			Project:   r.Project,
			Subject:   r.Subject,
			SubjectID: r.SubjectID,
			Action:    r.Action,
			Details:   db.ToStringPTR(r.Details),
			ViaApp:    viaapp.FromColumns(r.ViaApp, r.ViaAppName),
			Parent:    activityParent(r.Parent, r.ParentNumber, r.ParentName),
			Thread:    r.Thread,
			CreatedAt: r.CreatedAt,

			PreviousMilestone: activityMilestone(r.PreviousMilestone, r.PreviousMilestoneName),
			PreviousSprint:    db.ToInt4PTR(r.PreviousSprint),
			StatusFrom:        activityStatus(r.StatusFrom, r.StatusFromName),
			StatusTo:          activityStatus(r.StatusTo, r.StatusToName),
		}
	}), total, nil
}

// toDB converts the filters to the repository's nullable params, shared
// by [Instance.CountActivities] and [Instance.ListActivities].
func (p CountActivitiesParams) toDB() *repository.CountProjectActivitiesParams {
	out := &repository.CountProjectActivitiesParams{
		Project:   p.Project,
		SinceDate: db.FromTimePTR(p.SinceDate),
	}
	if p.Subject != nil {
		out.Subject = repository.NullProjectActivitySubject{
			ProjectActivitySubject: *p.Subject,
			Valid:                  true,
		}
	}
	if p.SubjectID != nil {
		out.SubjectID = types.NewNullIDV7FromIDV7(p.SubjectID)
	}
	if p.Since != nil {
		out.Since = types.NewNullIDV7FromIDV7(p.Since)
	}
	return out
}

func activityFromDB(r *repository.ProjectsActivity) Activity {
	return Activity{
		ID:        r.ID,
		User:      r.User,
		Project:   r.Project,
		Subject:   r.Subject,
		SubjectID: r.SubjectID,
		Action:    r.Action,
		Details:   db.ToStringPTR(r.Details),
		ViaApp:    viaapp.FromColumns(r.ViaApp, r.ViaAppName),
		Parent:    activityParent(r.Parent, pgtype.Int8{}, pgtype.Text{}),
		Thread:    r.Thread,
		CreatedAt: r.CreatedAt,

		PreviousMilestone: activityMilestone(r.PreviousMilestone, r.PreviousMilestoneName),
		PreviousSprint:    db.ToInt4PTR(r.PreviousSprint),
		StatusFrom:        activityStatus(r.StatusFrom, r.StatusFromName),
		StatusTo:          activityStatus(r.StatusTo, r.StatusToName),
	}
}

func activityStatus(id types.NullIDV7, name pgtype.Text) *ActivityStatus {
	if id.Zero() {
		return nil
	}
	return &ActivityStatus{ID: id.IDV7, Name: db.ToStringPTR(name)}
}

func activityMilestone(id types.NullIDV7, name pgtype.Text) *ActivityMilestone {
	if id.Zero() {
		return nil
	}
	return &ActivityMilestone{ID: id.IDV7, Name: db.ToStringPTR(name)}
}

func activityParent(id types.NullIDV7, number pgtype.Int8, name pgtype.Text) *ActivityParent {
	if id.Zero() {
		return nil
	}
	return &ActivityParent{ID: id.IDV7, Number: db.ToInt8PTR(number), Name: db.ToStringPTR(name)}
}
