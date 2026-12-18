package projects

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/pkg/types"
)

// labelMove is what a project's move does to its labels, with the boards
// whose filters it rewrites.
type labelMove struct {
	plan   *labels.GroupMove
	boards []*repository.SelectProjectBoardsLabelsRow
	// filters are the boards' filters, in the order of boards.
	filters []*labels.Filter
}

// planLabelMove reads what moving a project from a group to another does
// to its labels, the project and both groups locked.
func (i *Instance) planLabelMove(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	project types.IDV7,
	from, to *types.IDV7,
) (*labelMove, error) {
	boards, err := q.SelectProjectBoardsLabels(ctx, project)
	if err != nil {
		i.logger.Warn("failed to list board label filters", zap.Error(err))
		return nil, db.Error(err)
	}
	out := &labelMove{boards: boards, filters: make([]*labels.Filter, len(boards))}
	uses := make([][]types.IDV7, len(boards))
	for k, b := range boards {
		if out.filters[k], err = boardLabels(b.Labels); err != nil {
			return nil, err
		}
		uses[k] = out.filters[k].IDs()
	}
	if out.plan, err = i.labels.PlanGroupMove(ctx, project, from, to, uses, tx); err != nil {
		return nil, err
	}
	return out, nil
}

// applyLabelMove relabels the project's tasks as planned, then rewrites
// its board filters and its `label` activities to the matched or copied
// categories and values.
func (i *Instance) applyLabelMove(ctx context.Context, q repository.TXQuerier, tx pgx.Tx, m *labelMove) error {
	ids, err := i.labels.ApplyGroupMove(ctx, m.plan, tx)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	for k, b := range m.boards {
		remapped := m.filters[k].Remap(ids)
		if remapped == m.filters[k] {
			continue
		}
		raw, errFilter := marshalLabels(remapped)
		if errFilter != nil {
			return errFilter
		}
		if err = q.UpdateProjectBoardLabels(
			ctx,
			&repository.UpdateProjectBoardLabelsParams{ID: b.ID, Labels: raw},
		); err != nil {
			i.logger.Warn("failed to rewrite a board label filter", zap.Error(err))
			return db.Error(err)
		}
	}
	params := &repository.RemapProjectLabelActivitiesParams{Project: m.plan.Project}
	for from, to := range ids {
		params.OldIds = append(params.OldIds, from)
		params.NewIds = append(params.NewIds, to)
	}
	if err = q.RemapProjectLabelActivities(ctx, params); err != nil {
		i.logger.Warn("failed to rewrite label activities", zap.Error(err))
		return db.Error(err)
	}
	return nil
}
