package callnodes

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/internal/pkg/sealed"
	"busypeople.tech/server/pkg/types"
)

// ErrNoMediaServer is returned when SFUs are registered and none can carry a
// call.
var ErrNoMediaServer = errors.New("no media server can carry the call")

// RoomAccess is what a device needs to join the room of a call.
type RoomAccess struct {
	// URL is the signaling address of the SFU.
	URL   string
	Token string
}

// Place chooses the SFU of a call, for the transaction that saves it: until
// its end, no admin can drain or delete that SFU. Nil when no SFU is
// registered, [ErrNoMediaServer] when none can take the call.
func (i *Instance) Place(ctx context.Context, tx pgx.Tx) (*types.IDV7, error) {
	q := i.db.Write().GetRepository().WithTx(tx)
	now := time.Now()
	node, err := q.PlaceCall(ctx, &repository.PlaceCallParams{
		UpSince: now.Add(-DownAfter), LostBefore: now.Add(-LostAfter),
	})
	if err == nil {
		return &node, nil
	}
	if !db.IsErrNotFound(err) {
		i.logger.Warn("failed to place a call", zap.Error(err))
		return nil, db.Error(err)
	}
	registered, err := q.SFUExists(ctx)
	if err != nil {
		i.logger.Warn("failed to look for an SFU", zap.Error(err))
		return nil, db.Error(err)
	}
	if !registered {
		return nil, nil //nolint:nilnil // calls without media server, as documented
	}
	i.logger.Error("no SFU can take a new call: all are draining, lost or never connected")
	return nil, ErrNoMediaServer
}

// Access lets a device into a room of an SFU: the claims signed with the
// newest key that the SFU holds. [ErrNoMediaServer] when the SFU is gone.
func (i *Instance) Access(ctx context.Context, node types.IDV7, claims roomtoken.Claims) (RoomAccess, error) {
	// From the primary database: a key just dropped must not sign any more.
	row, err := i.db.Write().GetRepository().SelectCallNode(ctx, node)
	if db.IsErrNotFound(err) {
		return RoomAccess{}, ErrNoMediaServer
	}
	if err != nil {
		i.logger.Warn("failed to read the SFU of a call", zap.Error(err))
		return RoomAccess{}, db.Error(err)
	}
	keys, err := i.Keys(ctx, repository.CallKeyKindRoom)
	if err != nil {
		return RoomAccess{}, err
	}
	if len(keys) == 0 {
		i.logger.Error("no key signs the room tokens yet")
		return RoomAccess{}, ErrNoMediaServer
	}
	key := signingKey(keys, db.ToString(row.AckedKey), time.Now())
	claims.Node = node
	token, err := roomtoken.Sign(key.ID, key.Private, claims)
	if err != nil {
		return RoomAccess{}, err
	}
	return RoomAccess{URL: db.ToString(row.Url), Token: token}, nil
}

// TURNCredentials lets a user open relays on the TURN servers: a username and
// a credential, empty when nothing can sign them (no secret set by an
// instance admin, and no TURN server registered).
func (i *Instance) TURNCredentials(
	ctx context.Context, user types.IDV7, expires time.Time,
) (string, string, error) {
	secret, err := i.settings.GetString(ctx, TURNSecretCategory, TURNSecretKey, true)
	if err != nil {
		return "", "", fmt.Errorf("failed to read the TURN secret: %w", err)
	}
	if secret != "" {
		username, credential := roomtoken.TURNCredentials(secret, "", user, expires)
		return username, credential, nil
	}
	r, err := i.ring(ctx, i.db.Write().GetRepository(), repository.CallKeyKindTurn)
	if err != nil {
		return "", "", err
	}
	if len(r.keys) == 0 || len(r.nodes) == 0 {
		return "", "", nil
	}
	key := r.signing(time.Now())
	opened, err := sealed.Open(i.key, key.Secret)
	if err != nil {
		return "", "", fmt.Errorf("failed to decrypt the key %s of the calls: %w", key.ID, err)
	}
	username, credential := roomtoken.TURNCredentials(string(opened), key.ID, user, expires)
	return username, credential, nil
}

// signingKey is the key an SFU holds, or the current one when that key no
// longer works.
func signingKey(keys []Key, acked string, now time.Time) Key {
	held := slices.IndexFunc(keys, func(k Key) bool {
		return k.ID == acked && (k.ValidUntil == nil || k.ValidUntil.After(now))
	})
	return keys[max(held, 0)]
}
