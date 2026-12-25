package callnodes

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
)

var (
	// ErrInvalidNodeKey is returned for a key that is not `bpn_` and at
	// least 43 URL-safe characters.
	ErrInvalidNodeKey = errors.New("invalid call node key")
	// ErrDuplicateNode is returned when two nodes of a list have the same
	// name or key.
	ErrDuplicateNode = errors.New("call node listed twice")
)

// initLock keeps two initializations from creating the same nodes.
const initLock = "callnodes.init"

// InitNode is a node listed for the initialization of the instance, with
// the key it is given.
type InitNode struct {
	Kind     repository.CallNodeKind
	Name     string
	URL      string
	TURNURLs []string
	Region   string
	Capacity int32
	Key      string
}

// Seed creates the nodes of a list that do not exist: none has their name
// nor their key. The others are kept as they are. Listed nodes are then
// marked ([Node.FromInit]), and the others no longer. It returns how many
// were created; an invalid list creates none.
func (i *Instance) Seed(ctx context.Context, nodes []InitNode) (int, error) {
	list, err := checkedInitNodes(nodes)
	if err != nil {
		return 0, err
	}
	created := 0
	err = i.inTx(ctx, func(q repository.Querier, tx pgx.Tx) error {
		if errLock := q.LockCalls(ctx, initLock); errLock != nil {
			i.logger.Warn("failed to lock the call nodes", zap.Error(errLock))
			return db.Error(errLock)
		}
		marks := &repository.SetCallNodesFromInitParams{Names: []string{}, KeyHashes: [][]byte{}}
		for j, f := range list {
			added, errSeed := i.seedNode(ctx, q, tx, f, nodes[j].Key)
			if errSeed != nil {
				return errSeed
			}
			if added {
				created++
			}
			marks.Names = append(marks.Names, f.name)
			marks.KeyHashes = append(marks.KeyHashes, hashNodeKey(nodes[j].Key))
		}
		if errMark := q.SetCallNodesFromInit(ctx, marks); errMark != nil {
			i.logger.Warn("failed to mark the call nodes of the initialization", zap.Error(errMark))
			return db.Error(errMark)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return created, nil
}

// seedNode creates a listed node unless it exists, and tells whether it
// did.
func (i *Instance) seedNode(ctx context.Context, q repository.Querier, tx pgx.Tx, f fields, key string) (bool, error) {
	exists, err := q.CallNodeExists(ctx, &repository.CallNodeExistsParams{Name: f.name, KeyHash: hashNodeKey(key)})
	if err != nil {
		i.logger.Warn("failed to look for a call node", zap.Error(err))
		return false, db.Error(err)
	}
	if exists {
		return false, nil
	}
	id, err := i.insert(ctx, q, f, key, true)
	if err != nil {
		return false, err
	}
	return true, i.logNode(ctx, tx, repository.AdminLogActionCreate, id, nil, f.metadata())
}

// checkedInitNodes are the fields of listed nodes, once all are valid.
func checkedInitNodes(nodes []InitNode) ([]fields, error) {
	list := make([]fields, len(nodes))
	names, keys := make(map[string]bool, len(nodes)), make(map[string]bool, len(nodes))
	for j, n := range nodes {
		f := fields{
			kind: n.Kind, name: n.Name, url: n.URL, turnURLs: n.TURNURLs, region: n.Region, capacity: n.Capacity,
			state: repository.CallNodeStateActive,
		}.normalized()
		if err := f.validate(); err != nil {
			return nil, fmt.Errorf("node %q: %w", f.name, err)
		}
		if !nodeKeyFormat.MatchString(n.Key) {
			return nil, fmt.Errorf("node %q: %w", f.name, ErrInvalidNodeKey)
		}
		if names[f.name] || keys[n.Key] {
			return nil, fmt.Errorf("node %q: %w", f.name, ErrDuplicateNode)
		}
		names[f.name], keys[n.Key], list[j] = true, true, f
	}
	return list, nil
}
