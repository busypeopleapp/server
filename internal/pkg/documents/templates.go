package documents

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// NotificationUpdated is the kind of the notification of a followed page
// changed; its data is the page and the version.
const NotificationUpdated = "document.updated"

// handlerFollowers names the broker handler notifying followers.
const handlerFollowers = "documents_followers"

// updatedData is the data of an update notification.
type updatedData struct {
	Document types.IDV7 `json:"document"`
	Version  int32      `json:"version"`
}

// SetTemplate flags a page of a workspace as a template, or no longer.
//
// Emits a `templates.changed` live event.
func (i *Instance) SetTemplate(ctx context.Context, workspace, id types.IDV7, template bool, actor *types.IDV7) error {
	return i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		if _, err := i.changeablePage(ctx, q, workspace, id); err != nil {
			return err
		}
		var err error
		if template {
			err = q.InsertTemplate(ctx, &repository.InsertTemplateParams{
				Document: id, CreatedBy: types.NewNullIDV7FromIDV7(actor),
			})
		} else {
			err = q.DeleteTemplate(ctx, id)
		}
		if err != nil {
			i.logger.Warn("failed to flag a template", zap.Error(err))
			return db.Error(err)
		}
		return i.live(ctx, tx, workspace, EventTemplatesChanged, documentEvent(id))
	})
}

// IsTemplate tells whether a page is a template.
func (i *Instance) IsTemplate(ctx context.Context, id types.IDV7) (bool, error) {
	template, err := i.db.Read().GetRepository().IsTemplate(ctx, id)
	if err != nil {
		i.logger.Warn("failed to read whether a page is a template", zap.Error(err))
		return false, db.Error(err)
	}
	return template, nil
}

// Templates lists the templates of a workspace, not trashed, by name.
// Callers keep those the member sees.
func (i *Instance) Templates(ctx context.Context, workspace types.IDV7) ([]Document, error) {
	rows, err := i.db.Read().GetRepository().SelectTemplateDocuments(ctx, workspace)
	if err != nil {
		i.logger.Warn("failed to list templates", zap.Error(err))
		return nil, db.Error(err)
	}
	return slicesteroid.Map(rows, documentFromDB), nil
}

// CreateFromTemplate creates a page, as [Instance.Create] does, with the
// content of another page (a template) as its first saved version: its
// blocks come as new ones.
func (i *Instance) CreateFromTemplate(ctx context.Context, params CreateParams, template types.IDV7) (Document, error) {
	var out Document
	err := i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		source, err := i.page(ctx, q, params.Workspace, template)
		if err != nil {
			return err
		}
		latest, err := q.SelectMaxDocumentVersion(ctx, source.ID)
		if err != nil {
			i.logger.Warn("failed to read the latest document version", zap.Error(err))
			return db.Error(err)
		}
		blocks, err := i.loadPreviousVersionBlocks(ctx, q, source.ID, latest)
		if err != nil {
			return err
		}
		if out, err = i.Create(ctx, params, tx); err != nil {
			return err
		}
		content := make([]NewBlock, 0, len(blocks))
		for _, b := range blocks {
			stripped, errStrip := withoutBlockID(b.Content)
			if errStrip != nil {
				return errStrip
			}
			content = append(content, NewBlock{BlockType: b.BlockType, Content: stripped})
		}
		_, err = i.CreateVersion(
			ctx,
			CreateVersionParams{Document: out.ID, Blocks: content, Actor: params.Actor, copied: true},
			tx,
		)
		return err
	})
	return out, err
}

// Follow makes a member follow a page of a workspace, or no longer: a
// follower is notified when others change it.
func (i *Instance) Follow(ctx context.Context, workspace, id, user types.IDV7, follow bool) error {
	q := i.db.Write().GetRepository()
	if _, err := i.page(ctx, q, workspace, id); err != nil {
		return err
	}
	var err error
	if follow {
		err = q.InsertFollower(ctx, &repository.InsertFollowerParams{Document: id, User: user})
	} else {
		err = q.DeleteFollower(ctx, &repository.DeleteFollowerParams{Document: id, User: user})
	}
	if err != nil {
		i.logger.Warn("failed to follow a page", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// Following tells whether a member follows a page.
func (i *Instance) Following(ctx context.Context, id, user types.IDV7) (bool, error) {
	following, err := i.db.Read().
		GetRepository().
		IsFollower(ctx, &repository.IsFollowerParams{Document: id, User: user})
	if err != nil {
		i.logger.Warn("failed to read whether a member follows a page", zap.Error(err))
		return false, db.Error(err)
	}
	return following, nil
}

// NotifyFollowers notifies the followers of a page of a new version, but
// its author, among the active members who see it: once an hour at most.
func (i *Instance) NotifyFollowers(ctx context.Context, tx pgx.Tx, m *messages.DocumentVersionCreated) error {
	q := i.db.Write().GetRepository().WithTx(tx)
	followers, err := q.SelectFollowers(ctx, m.DocumentID)
	if err != nil {
		i.logger.Warn("failed to read page followers", zap.Error(err))
		return db.Error(err)
	}
	users := make([]types.IDV7, 0, len(followers))
	for _, u := range followers {
		if !m.ActorID.Valid || u != m.ActorID.IDV7 {
			users = append(users, u)
		}
	}
	if len(users) == 0 {
		return nil
	}
	doc, err := q.SelectDocumentByID(ctx, m.DocumentID)
	if db.IsErrNotFound(err) {
		return nil
	}
	if err != nil {
		i.logger.Warn("failed to read a followed page", zap.Error(err))
		return db.Error(err)
	}
	if doc.Profile != repository.DocumentProfilePage || doc.TrashedAt.Valid {
		return nil
	}
	active, err := q.SelectActiveMembersAmong(ctx, &repository.SelectActiveMembersAmongParams{
		Workspace: doc.Workspace, Users: users,
	})
	if err != nil {
		i.logger.Warn("failed to read active members", zap.Error(err))
		return db.Error(err)
	}
	if users, err = i.seeing(ctx, tx, documentFromDB(doc), active, map[types.IDV7]bool{}); err != nil ||
		len(users) == 0 {
		return err
	}
	data, err := json.Marshal(updatedData{Document: doc.ID, Version: m.Version})
	if err != nil {
		return fmt.Errorf("failed to encode an update: %w", err)
	}
	var actor *types.IDV7
	if m.ActorID.Valid {
		actor = &m.ActorID.IDV7
	}
	if _, err = i.notifications.Notify(ctx, tx, notifications.NotifyParams{
		Workspace: doc.Workspace, Users: users, Kind: NotificationUpdated, Data: data,
		Key:   NotificationUpdated + ":" + doc.ID.String() + ":" + time.Now().UTC().Format("2006-01-02T15"),
		Actor: actor,
	}); err != nil {
		return fmt.Errorf("failed to notify followers: %w", err)
	}
	return nil
}

// DescribeUpdated reads an update notification in an email.
func (i *Instance) DescribeUpdated(
	ctx context.Context,
	tx pgx.Tx,
	n notifications.Notification,
	actor string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	var data updatedData
	if err := json.Unmarshal(n.Data, &data); err != nil {
		return notifications.EmailLine{}, false
	}
	d, err := i.Get(ctx, data.Document, tx)
	if err != nil {
		return notifications.EmailLine{}, false
	}
	if actor == "" {
		return documentLine(l, mailing.ItemOther, d.Name, l.Get("%s was updated", d.Name)), true
	}
	return documentLine(l, mailing.ItemOther, d.Name, l.Get("%s updated %s", actor, d.Name)), true
}

// registerFollowerHandlers notifies followers of new versions, once per
// cluster.
func (i *Instance) registerFollowerHandlers() error {
	if err := i.broker.RegisterHandler(handlerFollowers, broker.ChannelNormal, messages.TypeDocumentVersionCreated,
		func(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
			m, err := messages.FromEnvelope[*messages.DocumentVersionCreated](env)
			if err != nil {
				return err
			}
			return i.NotifyFollowers(ctx, tx, m)
		}); err != nil {
		return fmt.Errorf("failed to register the followers handler: %w", err)
	}
	return nil
}

// unregisterFollowerHandlers stops notifying followers.
func (i *Instance) unregisterFollowerHandlers() {
	i.broker.UnregisterHandler(handlerFollowers, broker.ChannelNormal, messages.TypeDocumentVersionCreated)
}
