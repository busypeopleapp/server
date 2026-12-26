package callnodes

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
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

// TURNServersPerDevice is how many TURN nodes a device gets: browsers open
// relays on all of them, and the second is there if the first fails.
const TURNServersPerDevice = 2

// TURNAccess is what a device needs to relay its media.
type TURNAccess struct {
	URLs       []string
	Username   string
	Credential string
}

// RoomAccess is what a device needs to join the room of a call.
type RoomAccess struct {
	// URL is the signaling address of the SFU.
	URL   string
	Token string
	// Bots tells the SFU takes bots, hence the refuse_audio frame.
	Bots bool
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
		if int64(node.Capacity) <= node.Devices {
			i.logger.Warn("a call goes to an SFU that is full, as every other one: add an SFU",
				zap.String("name", node.Name), zap.Int64("devices", node.Devices), zap.Int32("capacity", node.Capacity))
		}
		return &node.ID, nil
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
	status, err := statusOf(row)
	if err != nil {
		return RoomAccess{}, err
	}
	return RoomAccess{URL: db.ToString(row.Url), Token: token, Bots: status.takesBots()}, nil
}

// TakesBots tells whether an SFU lets bots into its rooms: an older one does
// not know them, and would send them everyone's audio.
func (i *Instance) TakesBots(ctx context.Context, node types.IDV7) (bool, error) {
	row, err := i.db.Write().GetRepository().SelectCallNode(ctx, node)
	if db.IsErrNotFound(err) {
		return false, nil
	}
	if err != nil {
		i.logger.Warn("failed to read the SFU of a call", zap.Error(err))
		return false, db.Error(err)
	}
	status, err := statusOf(row)
	if err != nil {
		return false, err
	}
	return status.takesBots(), nil
}

// TURNServers gives a user TURN servers and credentials for them: the
// [TURNServersPerDevice] least loaded of those that are active and up, or
// others (addresses of servers that are not nodes) when there is none.
// Nothing when no server can be used: without any, or when nothing signs
// credentials (no secret set by an instance admin, no TURN node registered).
func (i *Instance) TURNServers(
	ctx context.Context, user types.IDV7, expires time.Time, others []string,
) (TURNAccess, error) {
	secret, err := i.settings.GetString(ctx, TURNSecretCategory, TURNSecretKey, true)
	if err != nil {
		return TURNAccess{}, fmt.Errorf("failed to read the TURN secret: %w", err)
	}
	r, err := i.ring(ctx, i.db.Write().GetRepository(), repository.CallKeyKindTurn)
	if err != nil {
		return TURNAccess{}, err
	}
	now := time.Now()
	urls, err := leastLoaded(r.nodes, now)
	if err != nil {
		return TURNAccess{}, err
	}
	if len(urls) == 0 {
		urls = others
	}
	if len(urls) == 0 {
		return TURNAccess{}, nil
	}
	access := TURNAccess{URLs: urls}
	if secret != "" {
		access.Username, access.Credential = roomtoken.TURNCredentials(secret, "", user, expires)
		return access, nil
	}
	if len(r.keys) == 0 || len(r.nodes) == 0 {
		return TURNAccess{}, nil
	}
	key := r.signing(now)
	opened, err := sealed.Open(i.key, key.Secret)
	if err != nil {
		return TURNAccess{}, fmt.Errorf("failed to decrypt the key %s of the calls: %w", key.ID, err)
	}
	access.Username, access.Credential = roomtoken.TURNCredentials(string(opened), key.ID, user, expires)
	return access, nil
}

// leastLoaded are the addresses of the TURN nodes to give to a device, by
// the relays they told last. Among equals, chance decides: loads are up to
// 10 seconds old, and devices that join together must not all go to one.
func leastLoaded(nodes []*repository.CallsNode, now time.Time) ([]string, error) {
	type loaded struct {
		node  *repository.CallsNode
		ratio float64
	}
	var able []loaded
	for _, n := range nodes {
		if n.State != repository.CallNodeStateActive || healthOf(n, now) != HealthUp {
			continue
		}
		status, err := statusOf(n)
		if err != nil {
			return nil, err
		}
		var relays int64
		if status.Load != nil && status.Load.Relays != nil {
			relays = *status.Load.Relays
		}
		able = append(able, loaded{node: n, ratio: float64(relays) / float64(n.Capacity)})
	}
	rand.Shuffle(len(able), func(a, b int) { able[a], able[b] = able[b], able[a] })
	slices.SortStableFunc(able, func(a, b loaded) int { return cmp.Compare(a.ratio, b.ratio) })
	var urls []string
	for _, l := range able[:min(len(able), TURNServersPerDevice)] {
		urls = append(urls, l.node.TurnUrls...)
	}
	return urls, nil
}

// signingKey is the key an SFU holds, or the current one when that key no
// longer works.
func signingKey(keys []Key, acked string, now time.Time) Key {
	held := slices.IndexFunc(keys, func(k Key) bool {
		return k.ID == acked && (k.ValidUntil == nil || k.ValidUntil.After(now))
	})
	return keys[max(held, 0)]
}
