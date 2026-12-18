package chats

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

const (
	// EventMLSCommit tells the members of a private chat that its MLS group
	// moved to a new epoch: their clients fetch the commit.
	EventMLSCommit = "mls.commit"
	// EventMLSReset tells the members of a private chat that its MLS group
	// restarted in a new generation, at epoch 0: nobody was left to add
	// devices to the previous one.
	EventMLSReset = "mls.reset"
)

const (
	// MaxMLSMessageSize is the largest MLS commit or welcome, in bytes.
	MaxMLSMessageSize = 1 << 20
	// MaxMLSWelcomes is the most welcomes one commit carries.
	MaxMLSWelcomes = 500
)

var (
	// ErrEpochConflict is returned for a commit whose epoch is not the
	// chat's: another commit came first. The client fetches it and retries.
	ErrEpochConflict = errors.New("MLS epoch conflict")
	// ErrGenerationConflict is returned for a commit or an encrypted
	// message whose MLS group generation is not the chat's: the group
	// restarted. The client joins the new generation and retries.
	ErrGenerationConflict = errors.New("MLS generation conflict")
	// ErrInvalidMLSMessage is returned for an empty or too large commit or
	// welcome, or too many welcomes.
	ErrInvalidMLSMessage = errors.New("invalid MLS message")
	// ErrInvalidMLSDevice is returned for an e2ee device that is not the
	// actor's, a welcome for a device of someone who is not a member, or a
	// revoked device.
	ErrInvalidMLSDevice = errors.New("invalid end-to-end encryption device")
	// ErrNoSuchWelcome is returned for a welcome the device does not have.
	ErrNoSuchWelcome = errors.New("no such welcome")
)

// Welcome is an MLS welcome a device takes to join a private chat's group.
type Welcome struct {
	ID         types.IDV7 `json:"id"`
	Chat       types.IDV7 `json:"chat"`
	Device     types.IDV7 `json:"device"`
	Generation int64      `json:"generation"`
	Epoch      int64      `json:"epoch"`
	Welcome    []byte     `json:"welcome"`
	CreatedAt  time.Time  `json:"created_at"`
}

// Commit is an MLS commit of a private chat: it moves its group, in
// `Generation`, from `Epoch` to the next.
type Commit struct {
	Generation   int64       `json:"generation"`
	Epoch        int64       `json:"epoch"`
	Commit       []byte      `json:"commit"`
	Sender       *types.IDV7 `json:"sender,omitempty"`
	SenderDevice *types.IDV7 `json:"sender_device,omitempty"`
	CreatedAt    time.Time   `json:"created_at"`
}

// WelcomeParams is a welcome for a device a commit adds to the group.
type WelcomeParams struct {
	Device  types.IDV7
	Welcome []byte
}

// CommitParams is a commit a device posts to a private chat's group, at
// the chat's current generation and epoch.
type CommitParams struct {
	Device     types.IDV7
	Generation int64
	Epoch      int64
	Commit     []byte
	Welcomes   []WelcomeParams
	Actor      Actor
}

// mlsCommitData is the data of an mls.commit event.
type mlsCommitData struct {
	Generation int64      `json:"generation"`
	Epoch      int64      `json:"epoch"`
	Sender     types.IDV7 `json:"sender"`
	Device     types.IDV7 `json:"device"`
	// Confirmed are the pending members the commit added.
	Confirmed []types.IDV7 `json:"confirmed,omitempty"`
}

// PostCommit stores a commit of a private chat's MLS group, posted by an
// active member's device, and the welcomes of the devices it adds. The
// server never parses MLS: it orders commits by generation and epoch, the
// members' clients check them. Their owners, pending members, become
// active. A group with no active member left is founded again by the first
// pending member to commit at its epoch 0, who becomes active.
func (i *Instance) PostCommit(ctx context.Context, workspace, chat types.IDV7, p CommitParams, tx ...pgx.Tx) (
	int64,
	error,
) {
	epoch, err := i.postCommit(ctx, workspace, chat, p, tx...)
	switch {
	case err == nil:
		MlsCommitsTotal.Inc("accepted")
	case errors.Is(err, ErrEpochConflict):
		MlsCommitsTotal.Inc("epoch_conflict")
	case errors.Is(err, ErrGenerationConflict):
		MlsCommitsTotal.Inc("generation_conflict")
	case !errors.Is(err, db.ErrDB):
		MlsCommitsTotal.Inc("refused")
	}
	return epoch, err
}

func (i *Instance) postCommit(ctx context.Context, workspace, chat types.IDV7, p CommitParams, tx ...pgx.Tx) (
	int64,
	error,
) {
	if err := checkCommit(p); err != nil {
		return 0, err
	}
	o, err := i.begin(ctx, tx)
	if err != nil {
		return 0, err
	}
	defer o.rollback(ctx)

	c, founder, err := i.lockCommitter(ctx, o, workspace, chat, p)
	if err != nil {
		return 0, err
	}
	if !writable(c) {
		return 0, ErrReadOnly
	}
	if c.MLSGeneration == nil || *c.MLSGeneration != p.Generation {
		return 0, ErrGenerationConflict
	}
	if err = i.requireOwnDevice(ctx, o.q, p.Actor.User, p.Device); err != nil {
		return 0, err
	}
	next, err := o.q.AdvanceChatMLSEpoch(ctx, &repository.AdvanceChatMLSEpochParams{
		Workspace: workspace, ID: chat, Generation: p.Generation, Epoch: p.Epoch,
	})
	if db.IsErrNotFound(err) {
		return 0, ErrEpochConflict
	}
	if err != nil {
		i.logger.Warn("failed to advance MLS epoch", zap.Error(err))
		return 0, db.Error(err)
	}
	if err = o.q.InsertChatMLSCommit(ctx, &repository.InsertChatMLSCommitParams{
		Workspace:    workspace,
		Chat:         chat,
		Generation:   p.Generation,
		Epoch:        p.Epoch,
		MlsCommit:    p.Commit,
		Sender:       types.NewNullIDV7FromIDV7(&p.Actor.User),
		SenderDevice: types.NewNullIDV7FromIDV7(&p.Device),
	}); err != nil {
		i.logger.Warn("failed to store MLS commit", zap.Error(err))
		return 0, db.Error(err)
	}
	confirmed, err := i.storeWelcomes(ctx, o, c, next.Int64, p.Welcomes)
	if err != nil {
		return 0, err
	}
	if founder {
		if confirmed, err = i.confirmFounder(ctx, o, c, p.Actor.User, confirmed); err != nil {
			return 0, err
		}
	}
	if err = o.appendEvent(ctx, workspace, chat, EventMLSCommit, mlsCommitData{
		Generation: p.Generation, Epoch: p.Epoch, Sender: p.Actor.User, Device: p.Device, Confirmed: confirmed,
	}, nil, nil); err != nil {
		return 0, err
	}
	if err = o.commit(ctx); err != nil {
		return 0, err
	}
	return next.Int64, nil
}

// Commits lists the commits of a private chat's current group generation
// from an epoch on, oldest first, for an active member's device to catch
// up.
func (i *Instance) Commits(
	ctx context.Context,
	workspace, chat types.IDV7,
	from int64,
	limit int32,
	actor Actor,
) ([]Commit, error) {
	c, err := i.Get(ctx, workspace, chat, actor)
	if err != nil {
		return nil, err
	}
	if c.Visibility != repository.ChatVisibilityPrivate {
		return nil, ErrNotPrivate
	}
	if !active(c.Membership) {
		return nil, ErrNotMember
	}
	rows, err := i.db.Read().GetRepository().SelectChatMLSCommits(ctx, &repository.SelectChatMLSCommitsParams{
		Workspace: workspace, Chat: chat, Generation: *c.MLSGeneration, FromEpoch: from, MaxRows: limit,
	})
	if err != nil {
		i.logger.Warn("failed to list MLS commits", zap.Error(err))
		return nil, db.Error(err)
	}
	out := make([]Commit, 0, len(rows))
	for _, r := range rows {
		out = append(out, Commit{
			Generation:   r.Generation,
			Epoch:        r.Epoch,
			Commit:       r.Commit,
			Sender:       idPTR(r.Sender),
			SenderDevice: idPTR(r.SenderDevice),
			CreatedAt:    r.CreatedAt,
		})
	}
	return out, nil
}

// Welcomes lists the welcomes waiting for one of the actor's devices in a
// workspace, oldest first.
func (i *Instance) Welcomes(
	ctx context.Context,
	workspace, device types.IDV7,
	limit int32,
	actor Actor,
) ([]Welcome, error) {
	q := i.db.Read().GetRepository()
	if err := i.requireOwnDevice(ctx, q, actor.User, device); err != nil {
		return nil, err
	}
	rows, err := q.SelectDeviceMLSWelcomes(ctx, &repository.SelectDeviceMLSWelcomesParams{
		Workspace: workspace, Device: device, MaxRows: limit,
	})
	if err != nil {
		i.logger.Warn("failed to list MLS welcomes", zap.Error(err))
		return nil, db.Error(err)
	}
	out := make([]Welcome, 0, len(rows))
	for _, r := range rows {
		out = append(out, Welcome{
			ID:         r.ID,
			Chat:       r.Chat,
			Device:     r.Device,
			Generation: r.Generation,
			Epoch:      r.Epoch,
			Welcome:    r.Welcome,
			CreatedAt:  r.CreatedAt,
		})
	}
	return out, nil
}

// AckWelcome drops a welcome the device processed.
func (i *Instance) AckWelcome(ctx context.Context, workspace, device, id types.IDV7, actor Actor) error {
	q := i.db.Write().GetRepository()
	if err := i.requireOwnDevice(ctx, q, actor.User, device); err != nil {
		return err
	}
	n, err := q.DeleteChatMLSWelcome(ctx, &repository.DeleteChatMLSWelcomeParams{
		Workspace: workspace, ID: id, Device: device,
	})
	if err != nil {
		i.logger.Warn("failed to drop MLS welcome", zap.Error(err))
		return db.Error(err)
	}
	if n == 0 {
		return ErrNoSuchWelcome
	}
	return nil
}

// lockCommitter locks a private chat for a commit: the actor is an active
// member, or founds its group again (see [Instance.canFound]).
func (i *Instance) lockCommitter(ctx context.Context, o *op, workspace, chat types.IDV7, p CommitParams) (
	*Chat,
	bool,
	error,
) {
	c, m, err := i.lock(ctx, o, workspace, chat, p.Actor)
	if err != nil {
		return nil, false, err
	}
	if c.Visibility != repository.ChatVisibilityPrivate {
		return nil, false, ErrNotPrivate
	}
	if active(m) {
		return c, false, nil
	}
	founder, err := i.canFound(ctx, o, c, m, p)
	if err != nil {
		return nil, false, err
	}
	if !founder {
		return nil, false, ErrNotMember
	}
	return c, true, nil
}

// canFound tells whether a pending member's commit founds a private
// chat's group again: nobody is active, so nobody else can, and the group
// of the commit's generation is still at epoch 0.
func (i *Instance) canFound(ctx context.Context, o *op, c *Chat, m *Member, p CommitParams) (bool, error) {
	if m == nil || p.Epoch != 0 || c.MLSEpoch == nil || *c.MLSEpoch != 0 {
		return false, nil
	}
	counts, err := o.q.CountChatMLSMembers(ctx, &repository.CountChatMLSMembersParams{
		Workspace: c.Workspace, Chat: c.ID,
	})
	if err != nil {
		i.logger.Warn("failed to count chat members", zap.Error(err))
		return false, db.Error(err)
	}
	return counts.Active == 0, nil
}

// confirmFounder makes the member who founded a group again active, with
// the members their commit confirmed.
func (i *Instance) confirmFounder(ctx context.Context, o *op, c *Chat, founder types.IDV7, confirmed []types.IDV7) (
	[]types.IDV7,
	error,
) {
	if slices.Contains(confirmed, founder) {
		return confirmed, nil
	}
	if _, err := o.q.ConfirmChatMembers(ctx, &repository.ConfirmChatMembersParams{
		Workspace: c.Workspace, Chat: c.ID, Users: []types.IDV7{founder},
	}); err != nil {
		i.logger.Warn("failed to confirm chat founder", zap.Error(err))
		return nil, db.Error(err)
	}
	return append(confirmed, founder), nil
}

// storeWelcomes stores the welcomes of a commit, for devices of members of
// the chat, and confirms their pending owners. Returns the users confirmed.
func (i *Instance) storeWelcomes(ctx context.Context, o *op, c *Chat, epoch int64, welcomes []WelcomeParams) (
	[]types.IDV7,
	error,
) {
	var owners []types.IDV7
	for _, w := range welcomes {
		owner, err := i.welcomedOwner(ctx, o, c, w.Device)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(owners, owner) {
			owners = append(owners, owner)
		}
		if err = o.q.InsertChatMLSWelcome(ctx, &repository.InsertChatMLSWelcomeParams{
			Workspace:  c.Workspace,
			Chat:       c.ID,
			Device:     w.Device,
			Generation: *c.MLSGeneration,
			Epoch:      epoch,
			Welcome:    w.Welcome,
		}); err != nil {
			i.logger.Warn("failed to store MLS welcome", zap.Error(err))
			return nil, db.Error(err)
		}
	}
	if len(owners) == 0 {
		return nil, nil
	}
	confirmed, err := o.q.ConfirmChatMembers(ctx, &repository.ConfirmChatMembersParams{
		Workspace: c.Workspace, Chat: c.ID, Users: owners,
	})
	if err != nil {
		i.logger.Warn("failed to confirm chat members", zap.Error(err))
		return nil, db.Error(err)
	}
	return confirmed, nil
}

// welcomedOwner returns the owner of a device a commit adds: an active
// device of a member, pending or not.
func (i *Instance) welcomedOwner(ctx context.Context, o *op, c *Chat, device types.IDV7) (types.IDV7, error) {
	d, err := o.q.SelectE2EEDevice(ctx, device)
	if db.IsErrNotFound(err) {
		return types.IDV7{}, ErrInvalidMLSDevice
	}
	if err != nil {
		i.logger.Warn("failed to load e2ee device", zap.Error(err))
		return types.IDV7{}, db.Error(err)
	}
	if d.RevokedAt.Valid {
		return types.IDV7{}, ErrInvalidMLSDevice
	}
	m, err := i.membership(ctx, o.q, c.Workspace, c.ID, d.User)
	if err != nil {
		return types.IDV7{}, err
	}
	if m == nil {
		return types.IDV7{}, ErrInvalidMLSDevice
	}
	return d.User, nil
}

// requireOwnDevice checks that a device is the user's and not revoked.
func (i *Instance) requireOwnDevice(ctx context.Context, q repository.TXQuerier, user, device types.IDV7) error {
	d, err := q.SelectE2EEDevice(ctx, device)
	if db.IsErrNotFound(err) {
		return ErrInvalidMLSDevice
	}
	if err != nil {
		i.logger.Warn("failed to load e2ee device", zap.Error(err))
		return db.Error(err)
	}
	if d.User != user || d.RevokedAt.Valid {
		return ErrInvalidMLSDevice
	}
	return nil
}

// checkCommit checks a commit's shape before touching the database.
func checkCommit(p CommitParams) error {
	if p.Epoch < 0 || len(p.Commit) == 0 || len(p.Commit) > MaxMLSMessageSize || len(p.Welcomes) > MaxMLSWelcomes {
		return ErrInvalidMLSMessage
	}
	for _, w := range p.Welcomes {
		if len(w.Welcome) == 0 || len(w.Welcome) > MaxMLSMessageSize {
			return ErrInvalidMLSMessage
		}
	}
	return nil
}
