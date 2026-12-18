package documents

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/types"
)

// NotificationReviewDue is the kind of the notification of a page whose
// review date has come; its data is the page and the date.
const NotificationReviewDue = "document.review_due"

const (
	// reviewsJob names the lock of the review notifications job.
	reviewsJob = "documents.reviews"
	// reviewsPeriod is how often the job looks for reviews due.
	reviewsPeriod = time.Hour
	// reviewsBatch is how many pages a run notifies at most.
	reviewsBatch = 500
)

// reviewData is the data of a review notification.
type reviewData struct {
	Document   types.IDV7 `json:"document"`
	ReviewDate string     `json:"review_date"`
}

// NotifyDueReviews notifies the reviewers of the pages whose review date
// has come (UTC), or their owners when they have none, among the active
// members who see them, once per review date. Runs on one instance at a
// time; returns how many pages it handled.
func (i *Instance) NotifyDueReviews(ctx context.Context, now time.Time) (int, error) {
	handled := 0
	_, err := db.RunExclusive(ctx, i.db, reviewsJob, func(ctx context.Context, tx pgx.Tx) error {
		q := i.db.Write().GetRepository().WithTx(tx)
		rows, err := q.SelectDueReviews(ctx, &repository.SelectDueReviewsParams{
			Today: db.FromDate(now.UTC()), Limit: reviewsBatch,
		})
		if err != nil {
			i.logger.Warn("failed to list due reviews", zap.Error(err))
			return db.Error(err)
		}
		for _, r := range rows {
			if err = i.notifyReview(ctx, q, tx, r); err != nil {
				return err
			}
			handled++
		}
		return nil
	})
	return handled, err
}

// notifyReview notifies the reviewers (or owners) of a page due for review.
func (i *Instance) notifyReview(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	r *repository.SelectDueReviewsRow,
) error {
	users, err := q.SelectDocumentReviewers(ctx, r.ID)
	if err == nil && len(users) == 0 {
		users, err = q.SelectDocumentOwners(ctx, r.ID)
	}
	if err != nil {
		i.logger.Warn("failed to read who reviews a page", zap.Error(err))
		return db.Error(err)
	}
	doc, err := q.SelectDocumentByID(ctx, r.ID)
	if err != nil {
		i.logger.Warn("failed to read a page due for review", zap.Error(err))
		return db.Error(err)
	}
	active, err := q.SelectActiveMembersAmong(ctx, &repository.SelectActiveMembersAmongParams{
		Workspace: r.Workspace, Users: users,
	})
	if err != nil {
		i.logger.Warn("failed to read active reviewers", zap.Error(err))
		return db.Error(err)
	}
	if users, err = i.seeing(ctx, tx, documentFromDB(doc), active, map[types.IDV7]bool{}); err != nil {
		return err
	}
	date := r.ReviewDate.Time.Format(time.DateOnly)
	if len(users) > 0 {
		data, _ := json.Marshal(reviewData{Document: r.ID, ReviewDate: date})
		if _, err = i.notifications.Notify(ctx, tx, notifications.NotifyParams{
			Workspace: r.Workspace,
			Users:     users,
			Kind:      NotificationReviewDue,
			Data:      data,
			Key:       NotificationReviewDue + ":" + r.ID.String() + ":" + date,
		}); err != nil {
			return fmt.Errorf("failed to notify a review: %w", err)
		}
	}
	if err = q.MarkReviewNotified(ctx, r.ID); err != nil {
		i.logger.Warn("failed to mark a review notified", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// DescribeReviewDue reads a review notification in an email.
func (i *Instance) DescribeReviewDue(
	ctx context.Context,
	tx pgx.Tx,
	n notifications.Notification,
	_ string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	var data reviewData
	if err := json.Unmarshal(n.Data, &data); err != nil {
		return notifications.EmailLine{}, false
	}
	d, err := i.Get(ctx, data.Document, tx)
	if err != nil {
		return notifications.EmailLine{}, false
	}
	return documentLine(l, mailing.ItemReview, d.Name, l.Get("%s is due for review", d.Name)), true
}

// runReviewsJob notifies the reviews due every [reviewsPeriod] until the
// module stops.
func (i *Instance) runReviewsJob() {
	t := time.NewTicker(reviewsPeriod)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			if n, err := i.NotifyDueReviews(i.runningCtx, time.Now()); err != nil {
				i.logger.Warn("review notifications job failed", zap.Error(err))
			} else if n > 0 {
				i.logger.Info("notified reviews due", zap.Int("count", n))
			}
		case <-i.runningCtx.Done():
			return
		}
	}
}

// documentLine is a line about a page in a notifications email.
func documentLine(l i18n.Locale, kind mailing.ItemKind, name, text string) notifications.EmailLine {
	return notifications.EmailLine{Kind: kind, Text: text, Subject: name, Place: l.Get("Documents")}
}
