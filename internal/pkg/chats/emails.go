package chats

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// ErrInvalidEmailMode is returned for an unknown email notification mode.
var ErrInvalidEmailMode = errors.New("invalid email notification mode")

// Email notification timing.
const (
	// EmailBatchDelay is how long a message stays unread before a batched
	// email tells about it.
	EmailBatchDelay = 15 * time.Minute
	// EmailBatchGap is the shortest time between two batched emails.
	EmailBatchGap = time.Hour
	// EmailDailyGap is the time between two daily digests.
	EmailDailyGap = 24 * time.Hour
	// emailLookback bounds how far back a user never emailed is looked at.
	emailLookback = 24 * time.Hour
	// emailsPeriod is how often the email job runs.
	emailsPeriod = 5 * time.Minute
	// emailsJob names the single-instance lock of the email job.
	emailsJob = "chats.emails"
	// emailItemsPerUser is the number of messages an email lists.
	emailItemsPerUser = 10
	// emailExcerptLength bounds a message excerpt, in characters.
	emailExcerptLength = 140
)

// emailBatch is the messages of one email.
type emailBatch struct {
	workspace, user types.IDV7
	mode            repository.ChatEmailMode
	items           []*repository.SelectChatEmailItemsRow
	total           int
}

// EmailMode returns how a user is told by email about the chat messages
// they did not read in a workspace: `batched` unless they chose otherwise.
func (i *Instance) EmailMode(ctx context.Context, workspace, user types.IDV7) (repository.ChatEmailMode, error) {
	pref, err := i.db.Read().GetRepository().SelectChatEmailPref(ctx, &repository.SelectChatEmailPrefParams{
		Workspace: workspace, UserID: user,
	})
	if db.IsErrNotFound(err) {
		return repository.ChatEmailModeBatched, nil
	}
	if err != nil {
		i.logger.Warn("failed to read email preference", zap.Error(err))
		return "", db.Error(err)
	}
	return pref.Mode, nil
}

// SetEmailMode changes how a user is told by email about the chat
// messages they did not read in a workspace.
func (i *Instance) SetEmailMode(
	ctx context.Context,
	workspace, user types.IDV7,
	mode repository.ChatEmailMode,
	tx ...pgx.Tx,
) (repository.ChatEmailMode, error) {
	if !mode.Valid() {
		return "", ErrInvalidEmailMode
	}
	pref, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).UpsertChatEmailMode(
		ctx,
		&repository.UpsertChatEmailModeParams{Workspace: workspace, UserID: user, Mode: mode},
	)
	if err != nil {
		i.logger.Warn("failed to set email preference", zap.Error(err))
		return "", db.Error(err)
	}
	return pref.Mode, nil
}

// SendEmails emails the users due a notification about the chat messages
// they did not read, on one instance at a time. Batched users online right
// now are left for a later run. Returns how many emails were queued, and
// false when another instance was running it or mailing is off.
func (i *Instance) SendEmails(ctx context.Context, now time.Time) (int, bool, error) {
	if !i.mailing.Enabled(ctx) {
		return 0, false, nil
	}
	sent := 0
	ran, err := db.RunExclusive(ctx, i.db, emailsJob, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := i.db.Write().
			GetRepository().
			WithTx(tx).
			SelectChatEmailItems(ctx, &repository.SelectChatEmailItemsParams{
				FromID:        uuidFloor(now.Add(-emailLookback - EmailDailyGap)),
				Now:           now,
				Since:         now.Add(-emailLookback),
				Cutoff:        now.Add(-EmailBatchDelay),
				DailyBefore:   now.Add(-EmailDailyGap),
				BatchedBefore: now.Add(-EmailBatchGap),
				MaxPerUser:    emailItemsPerUser,
			})
		if err != nil {
			i.logger.Warn("failed to look up chat emails", zap.Error(err))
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

// sendEmail queues the email of a batch and records it. A batched user
// online now is skipped: they will see the messages, or get them later. So
// is a workspace without chats, until they are turned back on.
func (i *Instance) sendEmail(ctx context.Context, tx pgx.Tx, b emailBatch, now time.Time) (bool, error) {
	if err := i.RequireEnabled(ctx, b.workspace); errors.Is(err, ErrDisabled) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if b.mode == repository.ChatEmailModeBatched {
		presence, err := i.realtime.GetPresence(ctx, []types.IDV7{b.user})
		if err == nil && len(presence) == 1 && presence[0].Status == realtime.StatusOnline {
			return false, nil
		}
	}
	user, err := i.users.Get(ctx, b.user, tx)
	if err != nil {
		return false, fmt.Errorf("failed to load the recipient: %w", err)
	}
	w, err := i.workspaces.Get(ctx, b.workspace, tx)
	if err != nil {
		return false, fmt.Errorf("failed to load the workspace: %w", err)
	}
	zone, err := i.workHours.Location(ctx, b.workspace, user.TimeZone())
	if err != nil {
		return false, fmt.Errorf("failed to read the recipient's time zone: %w", err)
	}
	l := user.Locale()
	names := emailNames{nicknames: i.useNicknames(ctx, b.workspace), byID: map[types.IDV7]string{}}
	items := make([]mails.ChatDigestItem, 0, len(b.items))
	for _, r := range b.items {
		items = append(items, mails.ChatDigestItem{
			ChatKind: string(r.ChatKind),
			ChatName: db.ToString(r.ChatName),
			Author:   i.displayName(ctx, tx, w, names, r.Author.IDV7),
			Excerpt:  i.excerpt(ctx, tx, w, names, db.ToString(r.Body)),
			At:       mails.ItemTime(l, r.CreatedAt, now, zone),
		})
	}
	msg, err := mails.ChatDigest(ctx, user, w, items, b.total, b.mode == repository.ChatEmailModeDaily)
	if err != nil {
		return false, fmt.Errorf("failed to build the chat email: %w", err)
	}
	if _, err = i.mailing.NewMail(ctx, msg, tx); err != nil {
		return false, fmt.Errorf("failed to queue the chat email: %w", err)
	}
	until := now.Add(-EmailBatchDelay)
	if b.mode == repository.ChatEmailModeDaily {
		until = now
	}
	if err = i.db.Write().GetRepository().WithTx(tx).MarkChatEmailed(ctx, &repository.MarkChatEmailedParams{
		Workspace: b.workspace, UserID: b.user, Now: now, Until: until,
	}); err != nil {
		i.logger.Warn("failed to record chat email", zap.Error(err))
		return false, db.Error(err)
	}
	EmailsDigestsSentTotal.Inc(string(b.mode))
	return true, nil
}

// emailNames are the names of one email: whether the workspace uses
// nicknames, and the names read so far.
type emailNames struct {
	nicknames bool
	byID      map[types.IDV7]string
}

// displayName names a user in a workspace: nickname (when the workspace
// uses them), else first and last names, else their email. Cached in
// `names` for one email.
func (i *Instance) displayName(
	ctx context.Context,
	tx pgx.Tx,
	w workspaces.Workspace,
	names emailNames,
	id types.IDV7,
) string {
	if name, ok := names.byID[id]; ok {
		return name
	}
	name := "?"
	if u, err := i.users.Get(ctx, id, tx); err == nil {
		name = u.Email()
		if n, namesErr := u.GetNames(ctx, w.NullID(), tx); namesErr == nil {
			name = n.DisplayName(name, names.nicknames)
		}
	}
	names.byID[id] = name
	return name
}

// useNicknames tells whether a workspace uses nicknames; true when it
// cannot be read, as by default.
func (i *Instance) useNicknames(ctx context.Context, workspace types.IDV7) bool {
	used, err := i.workspaceSettings.Bool(ctx, workspace, workspacesettings.UseNicknames)
	if err != nil {
		i.logger.Warn("failed to read whether the workspace uses nicknames", zap.Error(err))
		return true
	}
	return used
}

// excerpt shortens a message for an email: mentions as names, on one
// line, at most [emailExcerptLength] characters.
func (i *Instance) excerpt(
	ctx context.Context,
	tx pgx.Tx,
	w workspaces.Workspace,
	names emailNames,
	body string,
) string {
	body = userMentionPattern.ReplaceAllStringFunc(body, func(token string) string {
		id, err := types.NewIDV7(token[2 : len(token)-1])
		if err != nil {
			return token
		}
		return "@" + i.displayName(ctx, tx, w, names, id)
	})
	body = strings.Join(strings.Fields(body), " ")
	if utf8.RuneCountInString(body) > emailExcerptLength {
		body = string([]rune(body)[:emailExcerptLength-1]) + "…"
	}
	return body
}

func (i *Instance) runEmailsJob() {
	t := time.NewTicker(emailsPeriod)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			if n, _, err := i.SendEmails(i.runningCtx, time.Now()); err != nil {
				i.logger.Warn("chat emails job failed", zap.Error(err))
			} else if n > 0 {
				i.logger.Info("queued chat emails", zap.Int("count", n))
			}
		case <-i.runningCtx.Done():
			return
		}
	}
}

// emailBatches groups the email items by user, in their order.
func emailBatches(rows []*repository.SelectChatEmailItemsRow) []emailBatch {
	var out []emailBatch
	for _, r := range rows {
		if n := len(out); n == 0 || out[n-1].workspace != r.Workspace || out[n-1].user != r.User {
			out = append(out, emailBatch{workspace: r.Workspace, user: r.User, mode: r.Mode, total: int(r.Total)})
		}
		out[len(out)-1].items = append(out[len(out)-1].items, r)
	}
	return out
}
