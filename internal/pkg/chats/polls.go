package chats

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrInvalidPoll is returned for a poll with fewer than 2 or more than
	// 20 options, an empty, duplicated or too long option, a closing date
	// in the past, or attachments.
	ErrInvalidPoll = errors.New("invalid poll")
	// ErrNotPoll is returned when voting on, or closing, a message that is
	// not a poll.
	ErrNotPoll = errors.New("not a poll")
	// ErrPollClosed is returned when voting on a closed poll.
	ErrPollClosed = errors.New("poll is closed")
	// ErrInvalidVote is returned for a vote without options, with options
	// out of range or repeated, or with several options on a single-choice
	// poll.
	ErrInvalidVote = errors.New("invalid vote")
	// ErrFixedOptions is returned when adding an option to a poll whose
	// author did not open its options.
	ErrFixedOptions = errors.New("poll options are fixed")
	// ErrInvalidPollOption is returned for an added option that is empty,
	// too long or already there, or when the poll has its 20 options.
	ErrInvalidPollOption = errors.New("invalid poll option")
)

// Poll bounds.
const (
	MinPollOptions      = 2
	MaxPollOptions      = 20
	MaxPollOptionLength = 200
)

// Poll events.
const (
	EventPollVoted  = "poll.voted"
	EventPollClosed = "poll.closed"
	// EventPollOptionAdded is an option added to a poll by one who
	// answers it.
	EventPollOptionAdded = "poll.option_added"
	// SystemPollClosed is the system message of a poll closed early.
	SystemPollClosed = "poll_closed"
)

// PollParams describes a new poll; its question is the message body.
type PollParams struct {
	Options   []string
	Multiple  bool
	Anonymous bool
	// OpenOptions lets those who answer add options.
	OpenOptions bool
	// ClosesAt closes the poll at a date; votes are refused after it.
	ClosesAt *time.Time
}

// PollOption is an option of a poll with its votes. Voters are left out
// of anonymous polls.
type PollOption struct {
	Text   string       `json:"text"`
	Votes  int          `json:"votes"`
	Voters []types.IDV7 `json:"voters,omitempty"`
}

// Poll is a poll with its results.
type Poll struct {
	Options   []PollOption `json:"options"`
	Multiple  bool         `json:"multiple"`
	Anonymous bool         `json:"anonymous"`
	// OpenOptions tells that those who answer can add options.
	OpenOptions bool       `json:"open_options"`
	ClosesAt    *time.Time `json:"closes_at,omitempty"`
	ClosedAt    *time.Time `json:"closed_at,omitempty"`
	Closed      bool       `json:"closed"`
	// MyVotes are the options the reader chose; also known in anonymous
	// polls. Not part of change events, which every member gets.
	MyVotes []int `json:"my_votes,omitempty"`
}

// pollEventData is the data of poll events: the poll's counts, and who
// voted unless it is anonymous.
type pollEventData struct {
	Message    types.IDV7  `json:"message"`
	ThreadRoot *types.IDV7 `json:"thread_root,omitempty"`
	User       *types.IDV7 `json:"user,omitempty"`
	Counts     []int       `json:"counts"`
	// Option is the added option of `poll.option_added`.
	Option *AddedPollOption `json:"option,omitempty"`
}

// AddedPollOption is an option added to a poll, at `Index`.
type AddedPollOption struct {
	Index int    `json:"index"`
	Text  string `json:"text"`
}

// Vote replaces the actor's votes on a poll by `options` (indexes of its
// options); none retracts them.
func (i *Instance) Vote(
	ctx context.Context,
	workspace, chat, message types.IDV7,
	options []int,
	actor Actor,
	tx ...pgx.Tx,
) error {
	if err := i.workHours.Check(ctx, workspace, actor.User, workhours.Chat); err != nil {
		return err
	}
	o, _, row, err := i.beginOnMessage(ctx, workspace, chat, message, actor, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	poll, err := i.openPoll(ctx, o, row)
	if err != nil {
		return err
	}
	choices, err := checkVote(poll, options)
	if err != nil {
		return err
	}
	if err = o.q.DeleteChatPollVotes(ctx, &repository.DeleteChatPollVotesParams{
		Workspace: workspace, Message: message, UserID: actor.User,
	}); err != nil {
		i.logger.Warn("failed to clear poll votes", zap.Error(err))
		return db.Error(err)
	}
	if len(choices) > 0 {
		if err = o.q.InsertChatPollVotes(ctx, &repository.InsertChatPollVotesParams{
			Workspace: workspace, Message: message, UserID: actor.User, Options: choices,
		}); err != nil {
			i.logger.Warn("failed to vote", zap.Error(err))
			return db.Error(err)
		}
	}
	data, err := i.pollEvent(ctx, o, row, poll)
	if err != nil {
		return err
	}
	if !poll.Anonymous {
		data.User = &actor.User
	}
	if err = o.appendEvent(ctx, workspace, chat, EventPollVoted, data, nil, nil); err != nil {
		return err
	}
	return o.commit(ctx)
}

// AddPollOption adds an option to an open poll whose author lets those who
// answer add options: any member who can vote. The option goes last; it
// is trimmed, up to 200 characters, not already there, and the poll keeps
// at most 20 options. Returns the added option.
func (i *Instance) AddPollOption(
	ctx context.Context,
	workspace, chat, message types.IDV7,
	text string,
	actor Actor,
	tx ...pgx.Tx,
) (AddedPollOption, error) {
	if err := i.workHours.Check(ctx, workspace, actor.User, workhours.Chat); err != nil {
		return AddedPollOption{}, err
	}
	o, _, row, err := i.beginOnMessage(ctx, workspace, chat, message, actor, tx)
	if err != nil {
		return AddedPollOption{}, err
	}
	defer o.rollback(ctx)

	poll, err := i.openPoll(ctx, o, row)
	if err != nil {
		return AddedPollOption{}, err
	}
	if !poll.OpenOptions {
		return AddedPollOption{}, ErrFixedOptions
	}
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > MaxPollOptionLength ||
		slices.Contains(poll.Options, text) || len(poll.Options) >= MaxPollOptions {
		return AddedPollOption{}, ErrInvalidPollOption
	}
	poll, err = o.q.AddChatPollOption(ctx, &repository.AddChatPollOptionParams{
		Option: text, Workspace: workspace, Message: message, MaxOptions: MaxPollOptions,
	})
	if db.IsErrNotFound(err) {
		// Another option filled the poll, or the same one was added first.
		return AddedPollOption{}, ErrInvalidPollOption
	}
	if err != nil {
		i.logger.Warn("failed to add poll option", zap.Error(err))
		return AddedPollOption{}, db.Error(err)
	}
	added := AddedPollOption{Index: len(poll.Options) - 1, Text: text}
	data, err := i.pollEvent(ctx, o, row, poll)
	if err != nil {
		return AddedPollOption{}, err
	}
	data.Option = &added
	if !poll.Anonymous {
		data.User = &actor.User
	}
	if err = o.appendEvent(ctx, workspace, chat, EventPollOptionAdded, data, nil, nil); err != nil {
		return AddedPollOption{}, err
	}
	if err = o.commit(ctx); err != nil {
		return AddedPollOption{}, err
	}
	return added, nil
}

// ClosePoll closes a poll before its closing date. Its author, the chat's
// admins and workspace admins can (the latter recorded in the admin log).
func (i *Instance) ClosePoll(
	ctx context.Context,
	workspace, chat, message types.IDV7,
	actor Actor,
	tx ...pgx.Tx,
) error {
	if err := i.workHours.Check(ctx, workspace, actor.User, workhours.Chat); err != nil {
		return err
	}
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	c, m, err := i.lock(ctx, o, workspace, chat, actor)
	if err != nil {
		return err
	}
	row, err := i.message(ctx, o.q, c, message)
	if err != nil {
		return err
	}
	own := m != nil && isAuthor(row, actor.User)
	if !own && !canManage(c, m, actor) {
		return ErrForbidden
	}
	if row.Kind != repository.ChatMessageKindPoll {
		return ErrNotPoll
	}
	poll, err := o.q.CloseChatPoll(ctx, &repository.CloseChatPollParams{
		ClosedBy: types.NewNullIDV7FromIDV7(&actor.User), Workspace: workspace, Message: message,
	})
	if db.IsErrNotFound(err) {
		return nil
	}
	if err != nil {
		i.logger.Warn("failed to close poll", zap.Error(err))
		return db.Error(err)
	}
	data, err := i.pollEvent(ctx, o, row, poll)
	if err != nil {
		return err
	}
	if err = o.appendEvent(ctx, workspace, chat, EventPollClosed, data, nil, nil); err != nil {
		return err
	}
	if err = o.systemMessage(
		ctx,
		c,
		SystemData{Event: SystemPollClosed, By: &actor.User, Message: &message},
	); err != nil {
		return err
	}
	if !own {
		if err = i.logAdminAction(ctx, o, c, m, actor, repository.AdminLogActionUpdate, "close_poll",
			"message", message.String()); err != nil {
			return err
		}
	}
	return o.commit(ctx)
}

// checkPoll checks a new poll and trims its options.
func checkPoll(p *PollParams, now time.Time) (*PollParams, error) {
	if len(p.Options) < MinPollOptions || len(p.Options) > MaxPollOptions ||
		(p.ClosesAt != nil && !p.ClosesAt.After(now)) {
		return nil, ErrInvalidPoll
	}
	out := *p
	out.Options = make([]string, 0, len(p.Options))
	for _, option := range p.Options {
		option = strings.TrimSpace(option)
		if option == "" || utf8.RuneCountInString(option) > MaxPollOptionLength ||
			slices.Contains(out.Options, option) {
			return nil, ErrInvalidPoll
		}
		out.Options = append(out.Options, option)
	}
	return &out, nil
}

// insertPoll stores the options of a new poll message.
func (i *Instance) insertPoll(ctx context.Context, o *op, c *Chat, message types.IDV7, p *PollParams) (*Poll, error) {
	if err := o.q.InsertChatPoll(ctx, &repository.InsertChatPollParams{
		Workspace:   c.Workspace,
		Message:     message,
		Chat:        c.ID,
		Options:     p.Options,
		Multiple:    p.Multiple,
		Anonymous:   p.Anonymous,
		OpenOptions: p.OpenOptions,
		ClosesAt:    db.FromTimePTR(p.ClosesAt),
	}); err != nil {
		i.logger.Warn("failed to insert poll", zap.Error(err))
		return nil, db.Error(err)
	}
	poll := &Poll{Multiple: p.Multiple, Anonymous: p.Anonymous, OpenOptions: p.OpenOptions, ClosesAt: p.ClosesAt}
	for _, option := range p.Options {
		poll.Options = append(poll.Options, PollOption{Text: option})
	}
	return poll, nil
}

// openPoll loads the poll of a message that can be voted on.
func (i *Instance) openPoll(ctx context.Context, o *op, row *repository.ChatsMessage) (*repository.ChatsPoll, error) {
	if row.Kind != repository.ChatMessageKindPoll {
		return nil, ErrNotPoll
	}
	if row.DeletedAt.Valid {
		return nil, ErrMessageDeleted
	}
	poll, err := o.q.SelectChatPoll(ctx, &repository.SelectChatPollParams{Workspace: row.Workspace, Message: row.ID})
	if db.IsErrNotFound(err) {
		return nil, ErrNotPoll
	}
	if err != nil {
		i.logger.Warn("failed to load poll", zap.Error(err))
		return nil, db.Error(err)
	}
	if pollClosed(poll, time.Now()) {
		return nil, ErrPollClosed
	}
	return poll, nil
}

// pollEvent builds the data of a poll event: its counts after the change.
func (i *Instance) pollEvent(
	ctx context.Context,
	o *op,
	row *repository.ChatsMessage,
	poll *repository.ChatsPoll,
) (pollEventData, error) {
	votes, err := o.q.SelectChatPollsVotes(ctx, &repository.SelectChatPollsVotesParams{
		Workspace: row.Workspace, Messages: []types.IDV7{row.ID},
	})
	if err != nil {
		i.logger.Warn("failed to count poll votes", zap.Error(err))
		return pollEventData{}, db.Error(err)
	}
	counts := make([]int, len(poll.Options))
	for _, v := range votes {
		if int(v.Option) < len(counts) {
			counts[v.Option] = len(v.Users)
		}
	}
	return pollEventData{Message: row.ID, ThreadRoot: idPTR(row.ThreadRoot), Counts: counts}, nil
}

// attachPolls loads the polls of poll messages with their results for a
// reader, deleted ones aside.
func (i *Instance) attachPolls(
	ctx context.Context,
	q repository.TXQuerier,
	workspace, reader types.IDV7,
	msgs []Message,
) error {
	ids := make([]types.IDV7, 0, len(msgs))
	for _, m := range msgs {
		if m.Kind == repository.ChatMessageKindPoll && m.DeletedAt == nil {
			ids = append(ids, m.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	polls, err := q.SelectChatPolls(ctx, &repository.SelectChatPollsParams{Workspace: workspace, Messages: ids})
	if err != nil {
		i.logger.Warn("failed to load polls", zap.Error(err))
		return db.Error(err)
	}
	votes, err := q.SelectChatPollsVotes(
		ctx,
		&repository.SelectChatPollsVotesParams{Workspace: workspace, Messages: ids},
	)
	if err != nil {
		i.logger.Warn("failed to load poll votes", zap.Error(err))
		return db.Error(err)
	}
	byMessage := pollsOf(polls, time.Now())
	addVotes(byMessage, votes, reader)
	for j := range msgs {
		if poll := byMessage[msgs[j].ID]; poll != nil {
			slices.Sort(poll.MyVotes)
			msgs[j].Poll = poll
		}
	}
	return nil
}

// pollsOf builds the polls of rows, without votes, by message.
func pollsOf(rows []*repository.ChatsPoll, now time.Time) map[types.IDV7]*Poll {
	out := make(map[types.IDV7]*Poll, len(rows))
	for _, p := range rows {
		poll := &Poll{
			Multiple:    p.Multiple,
			Anonymous:   p.Anonymous,
			OpenOptions: p.OpenOptions,
			ClosesAt:    db.ToTimePTR(p.ClosesAt),
			ClosedAt:    db.ToTimePTR(p.ClosedAt),
			Closed:      pollClosed(p, now),
		}
		for _, option := range p.Options {
			poll.Options = append(poll.Options, PollOption{Text: option})
		}
		out[p.Message] = poll
	}
	return out
}

// addVotes adds votes to polls: counts, voters unless anonymous, and the
// reader's own votes.
func addVotes(polls map[types.IDV7]*Poll, votes []*repository.SelectChatPollsVotesRow, reader types.IDV7) {
	for _, v := range votes {
		poll := polls[v.Message]
		if poll == nil || int(v.Option) >= len(poll.Options) {
			continue
		}
		option := &poll.Options[v.Option]
		option.Votes = len(v.Users)
		if !poll.Anonymous {
			option.Voters = v.Users
		}
		if slices.Contains(v.Users, reader) {
			poll.MyVotes = append(poll.MyVotes, int(v.Option))
		}
	}
}

// checkVote checks the options of a vote against a poll.
func checkVote(poll *repository.ChatsPoll, options []int) ([]int16, error) {
	if !poll.Multiple && len(options) > 1 {
		return nil, ErrInvalidVote
	}
	out := make([]int16, 0, len(options))
	for _, option := range options {
		if option < 0 || option >= len(poll.Options) || slices.Contains(out, int16(option)) {
			return nil, ErrInvalidVote
		}
		out = append(out, int16(option))
	}
	return out, nil
}

// pollClosed tells whether a poll was closed, or reached its closing date.
func pollClosed(p *repository.ChatsPoll, now time.Time) bool {
	return p.ClosedAt.Valid || (p.ClosesAt.Valid && !p.ClosesAt.Time.After(now))
}
