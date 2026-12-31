package chats

import (
	"context"
	"encoding/json"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

// formsPeriod is how often the forms are swept: an integration that does not
// answer is given up that much later at most.
const formsPeriod = 5 * time.Second

// formUpdate is the data of a form.updated frame.
type formUpdate struct {
	ID         types.IDV7 `json:"id"`
	State      string     `json:"state"`
	Submission int32      `json:"submission"`
}

// SweepForms opens again the forms whose integration did not answer in time,
// ends those of the integrations removed, and deletes those left for
// [FormTTL]; the people filling them in are told. Several servers may run it
// at once: each change is made, and told, by one. Returns how many forms
// changed.
func (i *Instance) SweepForms(ctx context.Context, now time.Time) (int, error) {
	q := i.db.Write().GetRepository()
	late, err := q.TimeOutChatForms(ctx, now)
	if err != nil {
		i.logger.Warn("failed to time out forms", zap.Error(err))
		return 0, db.Error(err)
	}
	for _, r := range late {
		FormsTimeoutsTotal.Inc()
		i.relayForm(ctx, r.Workspace, r.User, formUpdate{ID: r.ID, State: string(r.State), Submission: r.Submission})
	}
	removed, err := q.CancelChatFormsOfRemovedIntegrations(ctx)
	if err != nil {
		i.logger.Warn("failed to cancel the forms of removed integrations", zap.Error(err))
		return len(late), db.Error(err)
	}
	for _, r := range removed {
		i.relayForm(ctx, r.Workspace, r.User, formUpdate{ID: r.ID, State: string(r.State), Submission: r.Submission})
	}
	old, err := q.DeleteOldChatForms(ctx, now.Add(-FormTTL))
	if err != nil {
		i.logger.Warn("failed to delete old forms", zap.Error(err))
		return len(late) + len(removed), db.Error(err)
	}
	for _, r := range old {
		if r.State == repository.ChatFormStateOpen || r.State == repository.ChatFormStateWaiting {
			i.relayForm(
				ctx,
				r.Workspace,
				r.User,
				formUpdate{ID: r.ID, State: FormStateExpired, Submission: r.Submission},
			)
		}
	}
	return len(late) + len(removed) + len(old), nil
}

// cancelForms ends the forms opened from a message, which is deleted.
func (o *op) cancelForms(ctx context.Context, workspace, message types.IDV7) error {
	rows, err := o.q.CancelChatFormsOfMessage(ctx, &repository.CancelChatFormsOfMessageParams{
		Workspace: workspace, Message: message,
	})
	if err != nil {
		o.i.logger.Warn("failed to cancel the forms of a message", zap.Error(err))
		return db.Error(err)
	}
	for _, r := range rows {
		o.after = append(o.after, func(ctx context.Context) {
			o.i.relayForm(ctx, r.Workspace, r.User, formUpdate{
				ID: r.ID, State: string(r.State), Submission: r.Submission,
			})
		})
	}
	return nil
}

// relayForm tells the apps of a person that their form changed: they read it
// again. Missing it is harmless, they also do once connected again.
func (i *Instance) relayForm(ctx context.Context, workspace, user types.IDV7, u formUpdate) {
	data, err := json.Marshal(u)
	if err != nil {
		return
	}
	if err = i.realtime.Relay(ctx, workspace, []types.IDV7{user}, realtime.Frame{
		Type: realtime.FrameFormUpdated, Workspace: &workspace, Data: data,
	}); err != nil {
		i.logger.Warn("failed to tell that a form changed", zap.Error(err))
	}
}

func (i *Instance) runFormsJob() {
	t := time.NewTicker(formsPeriod)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			if n, err := i.SweepForms(i.runningCtx, time.Now()); err != nil {
				i.logger.Warn("sweep of the forms failed", zap.Error(err))
			} else if n > 0 {
				i.logger.Debug("swept the forms", zap.Int("count", n))
			}
		case <-i.runningCtx.Done():
			return
		}
	}
}
