package notifications

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// ErrInvalidEmailPrefs is returned for an unknown email mode, a daily time
// not as HH:MM, or a number of batched emails a day out of 1 to
// [MaxBatchedPerDay].
var ErrInvalidEmailPrefs = errors.New("invalid notification email preferences")

// EmailPrefs are how a member is told by email about their unread
// notifications in a workspace.
type EmailPrefs struct {
	// Mode is `daily` (the default), `batched` or `off`.
	Mode repository.NotificationEmailMode
	// DailyTime is when the daily email goes, as HH:MM in the member's time
	// zone (else the workspace's).
	DailyTime string
	// BatchedPerDay is how many batched emails a day the member gets at
	// most: they are spaced 24 h / BatchedPerDay apart.
	BatchedPerDay int
}

// DefaultEmailPrefs are a member's email preferences until they choose:
// daily at 08:00, four batched emails a day at most.
var DefaultEmailPrefs = EmailPrefs{Mode: repository.NotificationEmailModeDaily, DailyTime: "08:00", BatchedPerDay: 4}

// Email digest timing.
const (
	// EmailBatchDelay is how long a notification stays unread before a
	// batched email tells about it.
	EmailBatchDelay = 15 * time.Minute
	// MaxBatchedPerDay bounds how many batched emails a member chooses to
	// get a day, at most.
	MaxBatchedPerDay = 24
	// emailLookback is how old an unread notification may be to be
	// emailed.
	emailLookback = 48 * time.Hour
	// emailsPeriod is how often the email job runs.
	emailsPeriod = 5 * time.Minute
	// emailsJob names the single-instance lock of the email job.
	emailsJob = "notifications.emails"
	// emailItemsPerUser is the number of notifications an email lists.
	emailItemsPerUser = 10
)

// EmailLine is how a notification reads in an email: the whole sentence,
// the part of it to stress (a page name), the kind of thing it is about,
// and where it happened.
type EmailLine struct {
	Kind    mailing.ItemKind
	Text    string
	Subject string
	Place   string
	// Excerpt is the start of what was written, if any.
	Excerpt string
}

// Describer turns a notification of the kinds it was registered for into
// a line of an email, in a locale, given the display name of its actor
// (empty without one); false to leave it out of the lines (it still
// counts).
type Describer func(ctx context.Context, tx pgx.Tx, n Notification, actor string, l i18n.Locale) (EmailLine, bool)

// describers are the describers of each kind.
type describers struct {
	mu    sync.RWMutex
	kinds map[string]Describer
}

// RegisterDescriber registers how a kind of notification reads in an
// email. The domain notifying with that kind registers it.
func (i *Instance) RegisterDescriber(kind string, d Describer) {
	i.describers.mu.Lock()
	defer i.describers.mu.Unlock()
	if i.describers.kinds == nil {
		i.describers.kinds = map[string]Describer{}
	}
	i.describers.kinds[kind] = d
}

// GetEmailPrefs returns how a member is told by email about their unread
// notifications in a workspace: [DefaultEmailPrefs] until they choose.
func (i *Instance) GetEmailPrefs(ctx context.Context, workspace, user types.IDV7) (EmailPrefs, error) {
	row, err := i.db.Read().GetRepository().SelectNotificationEmailPrefs(ctx,
		&repository.SelectNotificationEmailPrefsParams{Workspace: workspace, UserID: user})
	if db.IsErrNotFound(err) {
		return DefaultEmailPrefs, nil
	}
	if err != nil {
		i.logger.Warn("failed to read the notification email preferences", zap.Error(err))
		return EmailPrefs{}, db.Error(err)
	}
	return EmailPrefs{Mode: row.Mode, DailyTime: clockOf(row.DailyTime), BatchedPerDay: int(row.BatchedPerDay)}, nil
}

// SetEmailPrefs changes how a member is told by email about their unread
// notifications in a workspace.
func (i *Instance) SetEmailPrefs(
	ctx context.Context,
	workspace, user types.IDV7,
	prefs EmailPrefs,
) (EmailPrefs, error) {
	daily, err := time.Parse("15:04", prefs.DailyTime)
	if err != nil || !prefs.Mode.Valid() || prefs.BatchedPerDay < 1 || prefs.BatchedPerDay > MaxBatchedPerDay {
		return EmailPrefs{}, ErrInvalidEmailPrefs
	}
	row, err := i.db.Write().GetRepository().UpsertNotificationEmailPrefs(ctx,
		&repository.UpsertNotificationEmailPrefsParams{
			Workspace: workspace,
			UserID:    user,
			Mode:      prefs.Mode,
			DailyTime: pgtype.Time{
				Microseconds: int64(daily.Hour()*3600+daily.Minute()*60) * int64(time.Second/time.Microsecond),
				Valid:        true,
			},
			BatchedPerDay: int16(prefs.BatchedPerDay),
		})
	if err != nil {
		i.logger.Warn("failed to set the notification email preferences", zap.Error(err))
		return EmailPrefs{}, db.Error(err)
	}
	return EmailPrefs{Mode: row.Mode, DailyTime: clockOf(row.DailyTime), BatchedPerDay: int(row.BatchedPerDay)}, nil
}

// SendEmails emails the members due a digest of their unread
// notifications, on one instance at a time. Batched members online right
// now are left for a later run. Returns how many emails were queued, and
// false when another instance was running it or mailing is off.
func (i *Instance) SendEmails(ctx context.Context, now time.Time) (int, bool, error) {
	if !i.mailing.Enabled(ctx) {
		return 0, false, nil
	}
	sent := 0
	ran, err := db.RunExclusive(ctx, i.db, emailsJob, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := i.db.Write().GetRepository().WithTx(tx).SelectNotificationEmailItems(ctx,
			&repository.SelectNotificationEmailItemsParams{
				Since:      now.Add(-emailLookback),
				Cutoff:     now.Add(-EmailBatchDelay),
				MaxPerUser: emailItemsPerUser,
			})
		if err != nil {
			i.logger.Warn("failed to look up notification emails", zap.Error(err))
			return db.Error(err)
		}
		for _, b := range emailBatches(rows) {
			queued, sendErr := i.sendEmail(ctx, tx, b, now)
			if sendErr != nil {
				return sendErr
			}
			if queued {
				sent++
			}
		}
		return nil
	})
	return sent, ran, err
}

// emailBatch is the notifications of one email, and its member's
// preferences.
type emailBatch struct {
	workspace, user types.IDV7
	mode            repository.NotificationEmailMode
	dailyTime       pgtype.Time
	batchedPerDay   int
	lastEmailedAt   *time.Time
	items           []Notification
	total           int
}

// sendEmail queues the email of a batch, when its member is due one, and
// records it. A batched member is due once 24 h / their emails a day have
// passed since the last one, and not while online (they will see them, or
// get them later); a daily member once their daily time, in their time
// zone, has passed since the last one.
func (i *Instance) sendEmail(ctx context.Context, tx pgx.Tx, b emailBatch, now time.Time) (bool, error) {
	user, due, err := i.due(ctx, tx, b, now)
	if err != nil || !due {
		return false, err
	}
	daily := b.mode == repository.NotificationEmailModeDaily
	w, err := i.workspaces.Get(ctx, b.workspace, tx)
	if err != nil {
		return false, fmt.Errorf("failed to load the workspace: %w", err)
	}
	zone, err := i.timeZone(ctx, b.workspace, user.TimeZone())
	if err != nil {
		return false, err
	}
	l := user.Locale()
	names := emailNames{nicknames: i.useNicknames(ctx, b.workspace), byID: map[types.IDV7]string{}}
	items := make([]mailing.MessageItem, 0, len(b.items))
	for _, n := range b.items {
		if line, ok := i.describe(ctx, tx, n, i.actorName(ctx, tx, w, names, n.Actor), l); ok {
			items = append(items, mailing.MessageItem{
				Kind: line.Kind, Text: line.Text, Subject: line.Subject, Place: line.Place,
				Excerpt: line.Excerpt,
				At:      mails.ItemTime(l, n.CreatedAt, now, zone),
			})
		}
	}
	msg, err := mails.NotificationsDigest(ctx, user, w, items, b.total, daily)
	if err != nil {
		return false, fmt.Errorf("failed to build the notifications email: %w", err)
	}
	if _, err = i.mailing.NewMail(ctx, msg, tx); err != nil {
		return false, fmt.Errorf("failed to queue the notifications email: %w", err)
	}
	until := now.Add(-EmailBatchDelay)
	if daily {
		until = now
	}
	if err = i.db.Write().GetRepository().WithTx(tx).MarkNotificationsEmailed(ctx,
		&repository.MarkNotificationsEmailedParams{Workspace: b.workspace, UserID: b.user, Now: now, Until: until},
	); err != nil {
		i.logger.Warn("failed to record a notifications email", zap.Error(err))
		return false, db.Error(err)
	}
	NotificationsDigestsSentTotal.Inc(string(b.mode))
	return true, nil
}

// due tells whether a batch's member is due an email now (see
// [Instance.sendEmail]); returns the member when they may be.
func (i *Instance) due(ctx context.Context, tx pgx.Tx, b emailBatch, now time.Time) (users.User, bool, error) {
	if b.mode != repository.NotificationEmailModeDaily {
		gap := 24 * time.Hour / time.Duration(b.batchedPerDay)
		if b.lastEmailedAt != nil && now.Sub(*b.lastEmailedAt) < gap {
			return nil, false, nil
		}
		presence, err := i.realtime.GetPresence(ctx, []types.IDV7{b.user})
		if err == nil && len(presence) == 1 && presence[0].Status == realtime.StatusOnline {
			return nil, false, nil
		}
	}
	user, err := i.users.Get(ctx, b.user, tx)
	if err != nil {
		return nil, false, fmt.Errorf("failed to load the recipient: %w", err)
	}
	if b.mode != repository.NotificationEmailModeDaily {
		return user, true, nil
	}
	zone, err := i.timeZone(ctx, b.workspace, user.TimeZone())
	if err != nil {
		return nil, false, err
	}
	return user, dailyDue(now, zone, b.dailyTime, b.lastEmailedAt), nil
}

// describe turns a notification into an email line, with its kind's
// describer.
func (i *Instance) describe(
	ctx context.Context,
	tx pgx.Tx,
	n Notification,
	actor string,
	l i18n.Locale,
) (EmailLine, bool) {
	i.describers.mu.RLock()
	d, ok := i.describers.kinds[n.Kind]
	i.describers.mu.RUnlock()
	if !ok {
		return EmailLine{}, false
	}
	return d(ctx, tx, n, actor, l)
}

// emailNames are the names of one email: whether the workspace uses
// nicknames, and the names read so far.
type emailNames struct {
	nicknames bool
	byID      map[types.IDV7]string
}

// actorName names a notification's actor in a workspace: nickname (when
// the workspace uses them), else first and last names, else their email;
// empty without an actor. Cached in `names` for one email.
func (i *Instance) actorName(
	ctx context.Context,
	tx pgx.Tx,
	w workspaces.Workspace,
	names emailNames,
	actor types.NullIDV7,
) string {
	if !actor.Valid {
		return ""
	}
	if name, ok := names.byID[actor.IDV7]; ok {
		return name
	}
	name := "?"
	if u, err := i.users.Get(ctx, actor.IDV7, tx); err == nil {
		name = u.Email()
		if n, errNames := u.GetNames(ctx, w.NullID(), tx); errNames == nil {
			name = n.DisplayName(name, names.nicknames)
		}
	}
	names.byID[actor.IDV7] = name
	return name
}

// useNicknames tells whether a workspace uses nicknames; true when it
// cannot be read, as by default.
func (i *Instance) useNicknames(ctx context.Context, workspace types.IDV7) bool {
	used, err := i.settings.Bool(ctx, workspace, workspacesettings.UseNicknames)
	if err != nil {
		i.logger.Warn("failed to read whether the workspace uses nicknames", zap.Error(err))
		return true
	}
	return used
}

func (i *Instance) runEmailsJob() {
	t := time.NewTicker(emailsPeriod)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			if n, _, err := i.SendEmails(i.runningCtx, time.Now()); err != nil {
				i.logger.Warn("notification emails job failed", zap.Error(err))
			} else if n > 0 {
				i.logger.Info("queued notification emails", zap.Int("count", n))
			}
		case <-i.runningCtx.Done():
			return
		}
	}
}

// emailBatches groups the email items by member, in their order.
func emailBatches(rows []*repository.SelectNotificationEmailItemsRow) []emailBatch {
	var out []emailBatch
	for _, r := range rows {
		if n := len(out); n == 0 || out[n-1].workspace != r.Workspace || out[n-1].user != r.User {
			out = append(out, emailBatch{
				workspace: r.Workspace, user: r.User, mode: r.Mode, dailyTime: r.DailyTime,
				batchedPerDay: max(1, int(r.BatchedPerDay)), lastEmailedAt: db.ToTimePTR(r.LastEmailedAt),
				total: int(r.Total),
			})
		}
		out[len(out)-1].items = append(out[len(out)-1].items, Notification{
			ID: r.ID, Workspace: r.Workspace, User: r.User, Kind: r.Kind, Data: r.Data, Actor: r.Actor,
			CreatedAt: r.CreatedAt,
		})
	}
	return out
}

// timeZone is a member's time zone, else the workspace's, else UTC.
func (i *Instance) timeZone(ctx context.Context, workspace types.IDV7, userZone *string) (*time.Location, error) {
	name := ""
	if userZone != nil {
		name = *userZone
	}
	if name == "" {
		var err error
		if name, err = i.settings.String(ctx, workspace, workhours.WorkspaceTimeZone); err != nil {
			return nil, fmt.Errorf("failed to read the workspace time zone: %w", err)
		}
	}
	zone, err := time.LoadLocation(name)
	if err != nil || name == "" {
		return time.UTC, nil //nolint:nilerr // An unknown zone reads as UTC.
	}
	return zone, nil
}

// dailyDue tells whether a daily digest is due: the latest daily time, in
// the zone, has passed since the last email.
func dailyDue(now time.Time, zone *time.Location, daily pgtype.Time, last *time.Time) bool {
	local := now.In(zone)
	minutes := int(daily.Microseconds / int64(time.Minute/time.Microsecond))
	slot := time.Date(local.Year(), local.Month(), local.Day(), minutes/60, minutes%60, 0, 0, zone)
	if local.Before(slot) {
		slot = slot.AddDate(0, 0, -1)
	}
	return last == nil || last.Before(slot)
}

// clockOf writes a time of day as HH:MM.
func clockOf(t pgtype.Time) string {
	minutes := int(t.Microseconds / int64(time.Minute/time.Microsecond))
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}
