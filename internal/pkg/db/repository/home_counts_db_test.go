package repository_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// The Home counts (route GET /home/summary) are each checked against the
// query of the route that counts the same thing, on the same rows.

// seed runs statements in a real database transaction.
type seed struct {
	t  *testing.T
	tx pgx.Tx
}

func (s seed) exec(sql string, args ...any) {
	s.t.Helper()
	_, err := s.tx.Exec(context.Background(), sql, args...)
	require.NoError(s.t, err, sql)
}

// workspace creates a workspace with an active member.
func (s seed) workspace(members ...types.IDV7) types.IDV7 {
	ws := types.NewIDV7Random()
	s.exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Home', $2)`, ws, ws.String())
	for _, m := range members {
		s.exec(`INSERT INTO users_workspaces ("user", workspace, active) VALUES ($1, $2, TRUE)`, m, ws)
	}
	return ws
}

func (s seed) user() types.IDV7 {
	id := types.NewIDV7Random()
	s.exec(`INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
		id, id.String()+"@home.test")
	return id
}

func TestCountPendingInvitations_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	s := seed{t, tx}
	me, organizer := s.user(), s.user()
	ws := s.workspace(me, organizer)
	cal := types.NewIDV7Random()
	s.exec(`INSERT INTO calendars (id, workspace, kind, visibility, owner, name)
		VALUES ($1, $2, 'personal', 'private', $3, 'Work')`,
		cal, ws, organizer)
	now := time.Now().UTC().Truncate(time.Second)
	// invite adds an event (a series with `rule`) I am invited to.
	invite := func(start time.Time, status, answer string, hidden bool, rule string) {
		id := types.NewIDV7Random()
		var rrule, lastEnd any
		lastEnd = start.Add(time.Hour)
		if rule != "" {
			rrule, lastEnd = rule, nil
		}
		s.exec(`INSERT INTO calendars_events (id, workspace, calendar, uid, starts_at, ends_at, time_zone, title,
			status, rrule, last_ends_at, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, 'UTC', 'x', $7, $8, $9, $10)`,
			id, ws, cal, id.String(), start, start.Add(time.Hour), status, rrule, lastEnd, organizer)
		s.exec(`INSERT INTO calendars_attendees (workspace, event, "user", answer, hidden) VALUES ($1, $2, $3, $4, $5)`,
			ws, id, me, answer, hidden)
	}
	invite(now.Add(24*time.Hour), "confirmed", "needs_action", false, "")               // counted
	invite(now.Add(-30*24*time.Hour), "confirmed", "needs_action", false, "FREQ=DAILY") // a series, counted once
	invite(now.Add(48*time.Hour), "confirmed", "accepted", false, "")                   // answered
	invite(now.Add(48*time.Hour), "cancelled", "needs_action", false, "")               // cancelled
	invite(now.Add(48*time.Hour), "confirmed", "needs_action", true, "")                // removed
	invite(now.Add(-200*24*time.Hour), "confirmed", "needs_action", false, "")          // too old
	invite(now.Add(400*24*time.Hour), "confirmed", "needs_action", false, "")           // too far

	q := repository.New(tx)
	from, to := now.Add(-180*24*time.Hour), now.Add(366*24*time.Hour)
	n, err := q.CountPendingInvitations(t.Context(), &repository.CountPendingInvitationsParams{
		Workspace: ws, UserID: me, RangeFrom: from, RangeTo: to,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(2), n)

	// The invitations list has the same events, answered or not.
	listed, err := q.SelectInvitationsInRange(t.Context(), &repository.SelectInvitationsInRangeParams{
		Workspace: ws, UserID: me, RangeFrom: from, RangeTo: to, MaxRows: 100,
	})
	require.NoError(t, err)
	ids := make([]types.IDV7, 0, len(listed))
	for _, e := range listed {
		ids = append(ids, e.ID)
	}
	attendees, err := q.SelectEventAttendees(t.Context(), &repository.SelectEventAttendeesParams{
		Workspace: ws, Events: ids,
	})
	require.NoError(t, err)
	pending := 0
	for _, a := range attendees {
		if a.User == me && !a.Occurrence.Valid && a.Answer == repository.CalendarAnswerNeedsAction {
			pending++
		}
	}
	assert.Equal(t, int64(pending), n, "as the invitations list, answer needs_action")
}

func TestCountUnreadMentions_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	s := seed{t, tx}
	me, other := s.user(), s.user()
	ws := s.workspace(me, other)
	// chat adds a channel I read up to seq 1, muted or not, with messages.
	chat := func(visibility string, muted bool, messages ...func(chat types.IDV7, seq int64)) {
		id := types.NewIDV7Random()
		var epoch *int64
		if visibility == "private" {
			epoch = new(int64(0))
		}
		s.exec(
			`INSERT INTO chats (id, workspace, kind, visibility, name, mls_epoch) VALUES ($1, $2, 'channel', $3, $4, $5)`,
			id,
			ws,
			visibility,
			id.String(),
			epoch,
		)
		s.exec(`INSERT INTO chats_members (workspace, chat, "user", last_read_seq, muted) VALUES ($1, $2, $3, 1, $4)`,
			ws, id, me, muted)
		for k, m := range messages {
			m(id, int64(k+1))
		}
	}
	// message adds a message by `author` mentioning me, the channel or no one.
	message := func(author types.IDV7, mention string, deleted bool) func(types.IDV7, int64) {
		return func(chat types.IDV7, seq int64) {
			mentions := []types.IDV7{}
			if mention == "me" {
				mentions = []types.IDV7{me}
			}
			var deletedAt *time.Time
			if deleted {
				deletedAt = new(time.Now())
			}
			s.exec(`INSERT INTO chats_messages (workspace, id, chat, seq, kind, author, mentions, mention_channel,
				deleted_at) VALUES ($1, $2, $3, $4, 'text', $5, $6, $7, $8)`,
				ws, types.NewIDV7Random(), chat, seq, author, mentions, mention == "channel", deletedAt)
		}
	}
	chat("public", false,
		message(other, "me", false),      // seq 1: read
		message(other, "me", false),      // counted
		message(other, "channel", false), // counted
		message(me, "channel", false),    // mine
		message(other, "me", true),       // deleted
		message(other, "", false))        // no mention
	chat("public", true, message(other, "me", false), message(other, "me", false))   // muted
	chat("private", false, message(other, "me", false), message(other, "me", false)) // private, counted with them

	q := repository.New(tx)
	for _, withPrivate := range []bool{false, true} {
		n, err := q.CountUnreadMentions(t.Context(), &repository.CountUnreadMentionsParams{
			Workspace: ws, UserID: me, WithPrivate: withPrivate,
		})
		require.NoError(t, err)
		// The sync counts each chat's: their sum, muted chats left out.
		rows, err := q.SelectChatsSync(t.Context(), &repository.SelectChatsSyncParams{
			Workspace: ws, UserID: me, WithPrivate: withPrivate,
		})
		require.NoError(t, err)
		var synced int64
		for _, r := range rows {
			synced += int64(r.Mentions)
		}
		muted := int64(1) // the muted chat's unread mention
		want := map[bool]int64{false: 2, true: 3}[withPrivate]
		assert.Equal(t, want, n, "with private: %v", withPrivate)
		assert.Equal(t, synced-muted, n, "as the sync counts them, muted chats left out")
	}
}

func TestCountVisibleReviews_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	s := seed{t, tx}
	me, other := s.user(), s.user()
	ws := s.workspace(me, other)
	today := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	// page adds a page with properties, reviewed by `reviewer`.
	page := func(reviewDate *time.Time, status string, reviewer types.IDV7, restricted, trashed bool) {
		id := types.NewIDV7Random()
		var trashedAt *time.Time
		if trashed {
			trashedAt = new(time.Now())
		}
		s.exec(`INSERT INTO documents (id, name, workspace, profile, restricted, trashed_at, created_by)
			VALUES ($1, 'Page', $2, 'page', $3, $4, $5)`, id, ws, restricted, trashedAt, other)
		var st any
		if status != "" {
			st = status
		}
		s.exec(
			`INSERT INTO documents_properties (document, review_date, status) VALUES ($1, $2, $3)`,
			id,
			reviewDate,
			st,
		)
		s.exec(`INSERT INTO documents_reviewers (document, "user") VALUES ($1, $2)`, id, reviewer)
		if !restricted {
			s.exec(`INSERT INTO documents_acl (workspace, document, principal, level)
				VALUES ($1, $2, 'workspace_members', 'view')`, ws, id)
		}
	}
	page(new(today), "", me, false, false)                            // due today
	page(new(today.AddDate(0, 0, -3)), "in_review", me, false, false) // due, in review
	page(new(today.AddDate(0, 0, 1)), "", me, false, false)           // not yet
	page(new(today), "", other, false, false)                         // not mine
	page(new(today), "in_review", me, true, false)                    // a page I cannot open
	page(new(today), "", me, false, true)                             // trashed
	page(nil, "in_review", other, false, false)                       // in review

	q := repository.New(tx)
	count := func(all bool) *repository.CountVisibleReviewsRow {
		t.Helper()
		row, err := q.CountVisibleReviews(t.Context(), &repository.CountVisibleReviewsParams{
			Workspace: ws, Viewer: me, Today: db.FromDate(today), AllVisible: all,
		})
		require.NoError(t, err)
		return row
	}
	got := count(false)
	assert.Equal(t, int64(2), got.ReviewsDue)
	assert.Equal(t, int64(2), got.InReview)
	got = count(true) // a workspace admin sees the restricted page too
	assert.Equal(t, int64(3), got.ReviewsDue)
	assert.Equal(t, int64(3), got.InReview)
}
