package documents

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/pkg/types"
)

// Status is the status of a page.
type Status = repository.DocumentStatus

// MaxReviewers is how many reviewers a page has at most.
const MaxReviewers = 20

var (
	// ErrInvalidReviewer is returned when a reviewer is not an active member
	// of the workspace.
	ErrInvalidReviewer = errors.New("reviewers are active members of the workspace")
	// ErrInvalidStatus is returned for a status not in the list.
	ErrInvalidStatus = errors.New("invalid page status")
	// ErrTooManyProperties is returned when a page would have too many
	// reviewers.
	ErrTooManyProperties = errors.New("too many reviewers")
)

// Properties are the properties of a page: a status, a review date (the
// page is verified until then), reviewers and labels of the workspace's
// page label categories.
type Properties struct {
	Status     *Status
	ReviewDate *time.Time
	Reviewers  []types.IDV7
	// Labels are the page's labels, by category priority then value
	// position; never nil.
	Labels    []labels.Label
	UpdatedAt *time.Time
	UpdatedBy types.NullIDV7
}

// SetPropertiesParams carries the properties [Instance.SetProperties]
// sets, replacing them all.
type SetPropertiesParams struct {
	Status     *Status
	ReviewDate *time.Time
	Reviewers  []types.IDV7
	// Labels are value ids of the workspace's page label categories.
	Labels []types.IDV7
	Actor  *types.IDV7
}

// Properties returns the properties of a page; none when never set.
func (i *Instance) Properties(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (Properties, error) {
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	var p Properties
	row, err := q.SelectDocumentProperties(ctx, id)
	switch {
	case db.IsErrNotFound(err):
	case err != nil:
		i.logger.Warn("failed to read page properties", zap.Error(err))
		return Properties{}, db.Error(err)
	default:
		if row.Status.Valid {
			p.Status = &row.Status.DocumentStatus
		}
		p.ReviewDate = db.ToDatePTR(row.ReviewDate)
		p.UpdatedAt = &row.UpdatedAt
		p.UpdatedBy = row.UpdatedBy
	}
	if p.Reviewers, err = q.SelectDocumentReviewers(ctx, id); err != nil {
		i.logger.Warn("failed to read page reviewers", zap.Error(err))
		return Properties{}, db.Error(err)
	}
	byPage, err := i.labels.DocumentsLabels(ctx, []types.IDV7{id}, tx...)
	if err != nil {
		return Properties{}, err
	}
	p.Labels = nonNilLabels(byPage[id])
	return p, nil
}

// SetProperties replaces the properties of a page of a workspace: the
// reviewers are active members, the labels values of the workspace's page
// label categories (see [labels.Instance.SetDocumentLabels]). A new review
// date notifies its reviewers again when it comes.
//
// Emits a `properties.changed` live event.
func (i *Instance) SetProperties(
	ctx context.Context,
	workspace, id types.IDV7,
	params SetPropertiesParams,
	tx ...pgx.Tx,
) (Properties, error) {
	reviewers := unique(params.Reviewers)
	if params.Status != nil && !params.Status.Valid() {
		return Properties{}, ErrInvalidStatus
	}
	if len(reviewers) > MaxReviewers {
		return Properties{}, ErrTooManyProperties
	}
	var out Properties
	err := i.write(ctx, tx, func(q repository.TXQuerier, tx pgx.Tx) error {
		if _, err := i.changeablePage(ctx, q, workspace, id); err != nil {
			return err
		}
		if err := i.setReviewers(ctx, q, workspace, id, reviewers); err != nil {
			return err
		}
		pageLabels, err := i.labels.SetDocumentLabels(ctx, labels.PagesScope(workspace), id, params.Labels, tx)
		if err != nil {
			return err
		}
		status := repository.NullDocumentStatus{}
		if params.Status != nil {
			status = repository.NullDocumentStatus{DocumentStatus: *params.Status, Valid: true}
		}
		row, err := q.UpsertDocumentProperties(ctx, &repository.UpsertDocumentPropertiesParams{
			Document:   id,
			Status:     status,
			ReviewDate: db.FromDatePTR(params.ReviewDate),
			UpdatedBy:  types.NewNullIDV7FromIDV7(params.Actor),
		})
		if err != nil {
			i.logger.Warn("failed to set page properties", zap.Error(err))
			return db.Error(err)
		}
		out = Properties{
			Status:     params.Status,
			ReviewDate: db.ToDatePTR(row.ReviewDate),
			Reviewers:  reviewers,
			Labels:     nonNilLabels(pageLabels),
			UpdatedAt:  &row.UpdatedAt,
			UpdatedBy:  row.UpdatedBy,
		}
		return i.live(ctx, tx, workspace, EventPropertiesChanged, documentEvent(id))
	})
	return out, err
}

// setReviewers replaces the reviewers of a page, all active members.
func (i *Instance) setReviewers(
	ctx context.Context,
	q repository.TXQuerier,
	workspace, id types.IDV7,
	reviewers []types.IDV7,
) error {
	if len(reviewers) > 0 {
		active, err := q.SelectActiveMembersAmong(ctx, &repository.SelectActiveMembersAmongParams{
			Workspace: workspace, Users: reviewers,
		})
		if err != nil {
			i.logger.Warn("failed to check page reviewers", zap.Error(err))
			return db.Error(err)
		}
		if len(active) != len(reviewers) {
			return ErrInvalidReviewer
		}
	}
	if err := q.DeleteDocumentReviewers(ctx, id); err != nil {
		i.logger.Warn("failed to drop page reviewers", zap.Error(err))
		return db.Error(err)
	}
	if len(reviewers) == 0 {
		return nil
	}
	if err := q.InsertDocumentReviewers(ctx, &repository.InsertDocumentReviewersParams{
		Document: id, Users: reviewers,
	}); err != nil {
		i.logger.Warn("failed to set page reviewers", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// unique returns ids without repeats, in their order.
func unique(ids []types.IDV7) []types.IDV7 {
	out := make([]types.IDV7, 0, len(ids))
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// nonNilLabels is labels, or an empty list.
func nonNilLabels(l []labels.Label) []labels.Label {
	if l == nil {
		return []labels.Label{}
	}
	return l
}
