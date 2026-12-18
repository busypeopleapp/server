package documents

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/viaapp"
	reactions "busypeople.tech/server/pkg/emoji"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrInvalidEmoji is returned for a reaction that is neither one
	// Unicode emoji (see [reactions.Valid]) nor `:shortcode:` of a custom
	// emoji of the workspace.
	ErrInvalidEmoji = errors.New("invalid emoji")
	// ErrTooManyReactions is returned when a comment would have more than
	// [reactions.MaxReactions] distinct emoji.
	ErrTooManyReactions = errors.New("too many distinct reactions")
)

// Reaction is an emoji on a comment and who reacted with it, earliest
// first.
type Reaction struct {
	Emoji string
	Users []types.IDV7
}

// AddCommentReaction adds a member's reaction to a comment of a page or of
// a task: one Unicode emoji, or `:shortcode:` of a custom emoji of the
// workspace, not deleted. Reacting twice with the same emoji does nothing.
func (i *Instance) AddCommentReaction(
	ctx context.Context,
	workspace types.IDV7,
	c Comment,
	reaction string,
	actor types.IDV7,
) error {
	shortcode, custom := reactions.Custom(reaction)
	if !custom && !reactions.Valid(reaction) {
		return ErrInvalidEmoji
	}
	return i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		if custom {
			live, err := i.shareCustomEmoji(ctx, q, workspace, shortcode)
			if err != nil {
				return err
			}
			if !live {
				return ErrInvalidEmoji
			}
		}
		emojis, err := q.SelectCommentEmojis(ctx, &repository.SelectCommentEmojisParams{
			Emoji: reaction, Comment: c.ID,
		})
		if err != nil {
			i.logger.Warn("failed to count reactions", zap.Error(err))
			return db.Error(err)
		}
		if !emojis.Present && emojis.Emojis >= reactions.MaxReactions {
			return ErrTooManyReactions
		}
		added, err := q.InsertCommentReaction(ctx, &repository.InsertCommentReactionParams{
			Comment: c.ID, UserID: actor, Emoji: reaction,
		})
		if err != nil {
			i.logger.Warn("failed to add a reaction", zap.Error(err))
			return db.Error(err)
		}
		if added == 0 {
			return nil
		}
		return i.reactionChanged(ctx, tx, workspace, c, EventTaskCommentReactionAdded, actor, reaction)
	})
}

// RemoveCommentReaction removes a member's reaction from a comment of a
// page or of a task.
func (i *Instance) RemoveCommentReaction(
	ctx context.Context,
	workspace types.IDV7,
	c Comment,
	reaction string,
	actor types.IDV7,
) error {
	return i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		if shortcode, custom := reactions.Custom(reaction); custom {
			// A deleted custom emoji has no reaction left.
			live, err := i.shareCustomEmoji(ctx, q, workspace, shortcode)
			if err != nil || !live {
				return err
			}
		}
		removed, err := q.DeleteCommentReaction(ctx, &repository.DeleteCommentReactionParams{
			Comment: c.ID, UserID: actor, Emoji: reaction,
		})
		if err != nil {
			i.logger.Warn("failed to remove a reaction", zap.Error(err))
			return db.Error(err)
		}
		if removed == 0 {
			return nil
		}
		return i.reactionChanged(ctx, tx, workspace, c, EventTaskCommentReactionRemoved, actor, reaction)
	})
}

// RemoveEmojiReactions removes every reaction of a workspace's comments
// with an emoji, in the caller's transaction: `comments.changed` once for
// each page, `task.comment.reaction.removed` for each reaction to a task
// comment. For a deleted custom emoji: the caller holds it locked, so no
// reaction with it is being added.
func (i *Instance) RemoveEmojiReactions(ctx context.Context, tx pgx.Tx, workspace types.IDV7, reaction string) error {
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx)
	rows, err := q.DeleteWorkspaceCommentEmojiReactions(ctx, &repository.DeleteWorkspaceCommentEmojiReactionsParams{
		Workspace: workspace, Emoji: reaction,
	})
	if err != nil {
		i.logger.Warn("failed to remove the reactions with an emoji", zap.Error(err))
		return db.Error(err)
	}
	pages := make(map[types.IDV7]bool)
	for _, r := range rows {
		switch {
		case r.Document.Valid:
			if pages[r.Document.IDV7] {
				continue
			}
			pages[r.Document.IDV7] = true
			err = i.live(ctx, tx, workspace, EventCommentsChanged, documentEvent(r.Document.IDV7))
		case r.Task.Valid && r.Project.Valid:
			data := taskCommentEvent{
				Project: r.Project.IDV7, Task: r.Task.IDV7,
				Thread: r.Thread, Comment: r.Comment, User: new(r.UserID), Emoji: reaction,
			}
			if r.ParentTask.Valid {
				data.ParentTask = new(r.ParentTask.IDV7)
			}
			err = i.projects.PublishLive(ctx, tx, r.Project.IDV7, EventTaskCommentReactionRemoved, data)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// reactionChanged tells a comment's reactions changed: `comments.changed`
// for a page, the task event for a task.
func (i *Instance) reactionChanged(
	ctx context.Context,
	tx pgx.Tx,
	workspace types.IDV7,
	c Comment,
	taskEvent string,
	actor types.IDV7,
	reaction string,
) error {
	if c.task == nil {
		return i.live(ctx, tx, workspace, EventCommentsChanged, documentEvent(c.document))
	}
	data := taskCommentEventFor(*c.task, c)
	data.User, data.Emoji = &actor, reaction
	return i.projects.PublishLive(ctx, tx, c.task.Project, taskEvent, data)
}

// shareCustomEmoji locks a custom emoji of the workspace against its
// deletion until the change ends, and tells whether it is live.
func (i *Instance) shareCustomEmoji(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	shortcode string,
) (bool, error) {
	_, err := q.ShareLiveWorkspaceEmoji(ctx, &repository.ShareLiveWorkspaceEmojiParams{
		Workspace: workspace, Shortcode: shortcode,
	})
	if db.IsErrNotFound(err) {
		return false, nil
	}
	if err != nil {
		i.logger.Warn("failed to lock a custom emoji", zap.Error(err))
		return false, db.Error(err)
	}
	return true, nil
}

// threadsDetails sets the apps and reactions of the comments of threads.
func (i *Instance) threadsDetails(ctx context.Context, q repository.Querier, threads []Thread) error {
	var comments []*Comment
	for t := range threads {
		for c := range threads[t].Comments {
			comments = append(comments, &threads[t].Comments[c])
		}
	}
	return i.commentsDetails(ctx, q, comments)
}

// commentsDetails sets the apps comments were written and edited with, and
// their reactions; deleted comments get none.
func (i *Instance) commentsDetails(ctx context.Context, q repository.Querier, comments []*Comment) error {
	var ids, bodies []types.IDV7
	for _, c := range comments {
		if c.DeletedAt == nil {
			ids, bodies = append(ids, c.ID), append(bodies, c.Body)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	apps, err := q.SelectCommentsBodies(ctx, bodies)
	if err != nil {
		i.logger.Warn("failed to read the bodies of comments", zap.Error(err))
		return db.Error(err)
	}
	byBody := make(map[types.IDV7]*repository.SelectCommentsBodiesRow, len(apps))
	for _, a := range apps {
		byBody[a.ID] = a
	}
	rows, err := q.SelectCommentsReactions(ctx, ids)
	if err != nil {
		i.logger.Warn("failed to read the reactions of comments", zap.Error(err))
		return db.Error(err)
	}
	byComment := make(map[types.IDV7][]Reaction, len(ids))
	for _, r := range rows {
		byComment[r.Comment] = append(byComment[r.Comment], Reaction{Emoji: r.Emoji, Users: r.Users})
	}
	for _, c := range comments {
		if c.DeletedAt != nil {
			continue
		}
		c.Reactions = byComment[c.ID]
		if a, ok := byBody[c.Body]; ok {
			c.ViaApp = viaapp.FromColumns(a.CreatedViaApp, a.CreatedViaAppName)
			if c.EditedAt != nil {
				c.EditedViaApp = viaapp.FromColumns(a.UpdatedViaApp, a.UpdatedViaAppName)
			}
		}
	}
	return nil
}
