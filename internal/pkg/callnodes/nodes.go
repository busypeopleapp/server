package callnodes

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrUsedName is returned when another node has the name.
	ErrUsedName = errors.New("call node name already used")
	// ErrEmbedded is returned when changing the embedded SFU, which the
	// server manages by itself.
	ErrEmbedded = errors.New("the embedded SFU cannot be changed")
)

// The names of the fields of a node in the admin log.
const (
	fieldKind     = "kind"
	fieldName     = "name"
	fieldURL      = "url"
	fieldTURNURLs = "turn_urls"
	fieldRegion   = "region"
	fieldCapacity = "capacity"
	fieldState    = "state"
)

// The orders of the list of the nodes.
const (
	orderCreated = "created"
	orderName    = "name"
)

// nameIndex is the unique index of the names of the nodes.
const nameIndex = "calls_nodes_name_unique"

// InUseError is returned when deleting a node that carries calls: Calls and
// Devices are set for an SFU, Relays for a TURN server.
type InUseError struct {
	Calls   *int64
	Devices *int64
	Relays  *int64
}

// Error implements [error].
func (InUseError) Error() string {
	return "call node in use"
}

// ListParams are the parameters of [Instance.List].
type ListParams struct {
	Name        *string                  // Name is a partial, case-insensitive match.
	Kind        *repository.CallNodeKind // Kind restricts the list to one kind.
	OrderByName bool                     // OrderByName sorts by name instead of creation.
	Desc        bool
	Limit       int32
	Offset      int32
}

// CreateParams are the parameters of [Instance.Create].
type CreateParams struct {
	Kind     repository.CallNodeKind
	Name     string
	URL      string   // URL is required for an SFU, refused for a TURN server.
	TURNURLs []string // TURNURLs are required for a TURN server, refused for an SFU.
	Region   string
	Capacity int32
	State    repository.CallNodeState // State is active when empty.
	Actor    *types.IDV7
}

// UpdateParams changes a node: a nil field is left, an empty region clears
// it.
type UpdateParams struct {
	Name     *string
	URL      *string
	TURNURLs *[]string
	Region   *string
	Capacity *int32
	State    *repository.CallNodeState
	Actor    *types.IDV7
}

// List gives a page of the nodes, and how many there are. It reads the
// primary database: a replica may be late on the calls just placed.
func (i *Instance) List(ctx context.Context, params ListParams) ([]*Node, int64, error) {
	p := &repository.SelectCallNodesParams{
		Name:     db.FromStringPTR(params.Name),
		Order:    orderCreated,
		Desc:     params.Desc,
		MaxRows:  params.Limit,
		SkipRows: params.Offset,
	}
	if params.Kind != nil {
		p.Kind = repository.NullCallNodeKind{CallNodeKind: *params.Kind, Valid: true}
	}
	if params.OrderByName {
		p.Order = orderName
	}
	return i.read(ctx, i.db.Write().GetRepository(), p)
}

// Get gives a node, from the primary database as [Instance.List].
func (i *Instance) Get(ctx context.Context, id types.IDV7) (*Node, error) {
	return i.get(ctx, i.db.Write().GetRepository(), id)
}

// Create registers a node, and gives its key: it cannot be read again.
func (i *Instance) Create(ctx context.Context, params CreateParams) (*Node, string, error) {
	f := fields{
		kind: params.Kind, name: params.Name, url: params.URL, turnURLs: params.TURNURLs,
		region: params.Region, capacity: params.Capacity, state: cmp.Or(params.State, repository.CallNodeStateActive),
	}.normalized()
	if err := f.validate(); err != nil {
		return nil, "", err
	}
	key := newNodeKey()
	var node *Node
	err := i.inTx(ctx, func(q repository.Querier, tx pgx.Tx) error {
		id, err := i.insert(ctx, q, f, key, false)
		if err != nil {
			return err
		}
		if err = i.logNode(ctx, tx, repository.AdminLogActionCreate, id, params.Actor, f.metadata()); err != nil {
			return err
		}
		node, err = i.get(ctx, q, id)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return node, key, nil
}

// Update changes a node. Once a node is set to draining, no new call can be
// placed on it: placing one locks the node's row too.
func (i *Instance) Update(ctx context.Context, id types.IDV7, params UpdateParams) (*Node, error) {
	var node *Node
	err := i.inTx(ctx, func(q repository.Querier, tx pgx.Tx) error {
		row, err := i.lock(ctx, q, id)
		if err != nil {
			return err
		}
		before := fieldsOf(row)
		after := before.patched(params).normalized()
		if err = after.validate(); err != nil {
			return err
		}
		if !after.equal(before) {
			if err = i.update(ctx, q, id, after); err != nil {
				return err
			}
			metadata := after.changedFrom(before)
			if err = i.logNode(ctx, tx, repository.AdminLogActionUpdate, id, params.Actor, metadata); err != nil {
				return err
			}
			if err = i.publishChange(ctx, tx); err != nil {
				return err
			}
		}
		node, err = i.get(ctx, q, id)
		return err
	})
	return node, err
}

// ReplaceKey gives a node a new key, which cannot be read again. The one it
// uses works until the new one is first used, or no longer with dropOld.
func (i *Instance) ReplaceKey(
	ctx context.Context,
	id types.IDV7,
	dropOld bool,
	actor *types.IDV7,
) (*Node, string, error) {
	key := newNodeKey()
	var node *Node
	err := i.inTx(ctx, func(q repository.Querier, tx pgx.Tx) error {
		row, err := i.lock(ctx, q, id)
		if err != nil {
			return err
		}
		params := &repository.SetCallNodeKeysParams{ID: id, KeyHash: row.KeyHash, NextKeyHash: hashNodeKey(key)}
		if dropOld {
			params.KeyHash, params.NextKeyHash = params.NextKeyHash, nil
		}
		if err = q.SetCallNodeKeys(ctx, params); err != nil {
			i.logger.Warn("failed to replace the key of a call node", zap.Error(err))
			return db.Error(err)
		}
		if err = i.logNode(ctx, tx, repository.AdminLogActionUpdate, id, actor, map[string]string{
			fieldName: row.Name, "key": "replaced", "drop_old": strconv.FormatBool(dropOld),
		}); err != nil {
			return err
		}
		if err = i.publishChange(ctx, tx); err != nil {
			return err
		}
		node, err = i.get(ctx, q, id)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return node, key, nil
}

// Delete revokes a node. One in use is refused ([InUseError]) without
// force, which ends its calls. The TURN key rotates after a TURN server,
// which knew it.
func (i *Instance) Delete(ctx context.Context, id types.IDV7, force bool, actor *types.IDV7) error {
	return i.inTx(ctx, func(q repository.Querier, tx pgx.Tx) error {
		row, err := i.lock(ctx, q, id)
		if err != nil {
			return err
		}
		// Counted once the row is locked: no call can be placed on it since.
		node, err := i.get(ctx, q, id)
		if err != nil {
			return err
		}
		if node.InUse && !force {
			return InUseError{Calls: node.Calls, Devices: node.Devices, Relays: node.Relays}
		}
		if _, err = i.endCalls(ctx, q, tx, id); err != nil {
			return err
		}
		if err = q.DeleteCallNode(ctx, id); err != nil {
			i.logger.Warn("failed to delete a call node", zap.Error(err))
			return db.Error(err)
		}
		if row.Kind == repository.CallNodeKindTurn {
			if err = i.rotateAfterTURNNode(ctx, q); err != nil {
				return err
			}
		}
		if err = i.publishChange(ctx, tx); err != nil {
			return err
		}
		return i.logNode(ctx, tx, repository.AdminLogActionDelete, id, actor, map[string]string{
			fieldKind: string(row.Kind), fieldName: row.Name,
			"force": strconv.FormatBool(force), "in_use": strconv.FormatBool(node.InUse),
		})
	})
}

// endCalls makes the chats end the calls going on on a node that is gone,
// once the transaction commits. It gives how many there are.
func (i *Instance) endCalls(ctx context.Context, q repository.Querier, tx pgx.Tx, node types.IDV7) (int, error) {
	calls, err := q.SelectOngoingCallsOfNode(ctx, node)
	if err != nil {
		i.logger.Warn("failed to read the calls of a node", zap.Error(err))
		return 0, db.Error(err)
	}
	for _, call := range calls {
		if _, err = i.broker.Publish(ctx, broker.ChannelNormal, messages.NewCallNodeLost(call.Workspace, call.ID),
			broker.WithTX(tx)); err != nil {
			return 0, fmt.Errorf("failed to end the calls of a node: %w", err)
		}
	}
	return len(calls), nil
}

// inTx runs fn in a transaction, committed when it succeeds.
func (i *Instance) inTx(ctx context.Context, fn func(q repository.Querier, tx pgx.Tx) error) error {
	ownTx, txs, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	if err = fn(repository.QWithOptionalTX(i.db.Write().GetRepository(), txs...), txs[0]); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// lock reads a node an admin changes, and keeps others from changing it, or
// placing a call on it, until the end of the transaction.
func (i *Instance) lock(ctx context.Context, q repository.Querier, id types.IDV7) (*repository.CallsNode, error) {
	row, err := q.SelectCallNodeForUpdate(ctx, id)
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchNode
	}
	if err != nil {
		i.logger.Warn("failed to lock a call node", zap.Error(err))
		return nil, db.Error(err)
	}
	if row.Embedded {
		return nil, ErrEmbedded
	}
	return row, nil
}

func (i *Instance) get(ctx context.Context, q repository.Querier, id types.IDV7) (*Node, error) {
	nodes, _, err := i.read(ctx, q, &repository.SelectCallNodesParams{
		ID: types.NewNullIDV7FromIDV7(&id), Order: orderCreated, MaxRows: 1,
	})
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nil, ErrNoSuchNode
	}
	return nodes[0], nil
}

// read gives the nodes of a query, and how many there are in all.
func (i *Instance) read(
	ctx context.Context,
	q repository.Querier,
	params *repository.SelectCallNodesParams,
) ([]*Node, int64, error) {
	rows, err := q.SelectCallNodes(ctx, params)
	if err != nil {
		i.logger.Warn("failed to read the call nodes", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	if len(rows) == 0 {
		return nil, 0, nil
	}
	now := time.Now()
	embedded, err := q.SelectEmbeddedCallNode(ctx)
	if err != nil && !db.IsErrNotFound(err) {
		i.logger.Warn("failed to read the embedded SFU", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	embeddedUp := err == nil && healthOf(embedded, now) == HealthUp
	nodes := make([]*Node, len(rows))
	for j, row := range rows {
		c := counts{calls: row.Calls, devices: row.MemberDevices + row.GuestDevices}
		if nodes[j], err = fromDB(&row.CallsNode, c, embeddedUp, now); err != nil {
			i.logger.Error("failed to read a call node", zap.Error(err))
			return nil, 0, err
		}
	}
	return nodes, rows[0].FullCount, nil
}

// insert adds a node with its key.
func (i *Instance) insert(
	ctx context.Context,
	q repository.Querier,
	f fields,
	key string,
	fromInit bool,
) (types.IDV7, error) {
	row, err := q.InsertCallNode(ctx, &repository.InsertCallNodeParams{
		Kind: f.kind, Name: f.name, Url: db.NullString(f.url), TurnUrls: f.turnURLs,
		Region: db.NullString(f.region), Capacity: f.capacity, State: f.state,
		FromInit: fromInit, KeyHash: hashNodeKey(key),
	})
	if db.IsUniqueViolationOn(err, nameIndex) {
		return types.IDV7{}, ErrUsedName
	}
	if err != nil {
		i.logger.Warn("failed to create a call node", zap.Error(err))
		return types.IDV7{}, db.Error(err)
	}
	return row.ID, nil
}

func (i *Instance) update(ctx context.Context, q repository.Querier, id types.IDV7, f fields) error {
	err := q.UpdateCallNode(ctx, &repository.UpdateCallNodeParams{
		ID: id, Name: f.name, Url: db.NullString(f.url), TurnUrls: f.turnURLs,
		Region: db.NullString(f.region), Capacity: f.capacity, State: f.state,
	})
	if db.IsUniqueViolationOn(err, nameIndex) {
		return ErrUsedName
	}
	if err != nil {
		i.logger.Warn("failed to update a call node", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// logNode writes the admin log entry of a node's change.
func (i *Instance) logNode(
	ctx context.Context,
	tx pgx.Tx,
	action repository.AdminLogAction,
	id types.IDV7,
	actor *types.IDV7,
	metadata map[string]string,
) error {
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       actor,
		Action:      action,
		SubjectType: repository.AdminLogSubjectTypeCallNode,
		SubjectID:   id.String(),
		Metadata:    metadata,
	}, tx); err != nil {
		return fmt.Errorf("failed to create admin log entry: %w", err)
	}
	return nil
}

// fieldsOf are the fields of a stored node.
func fieldsOf(row *repository.CallsNode) fields {
	return fields{
		kind: row.Kind, name: row.Name, url: db.ToString(row.Url), turnURLs: slices.Clone(row.TurnUrls),
		region: db.ToString(row.Region), capacity: row.Capacity, state: row.State,
	}
}

// patched are the fields with an admin's changes.
func (f fields) patched(p UpdateParams) fields {
	if p.Name != nil {
		f.name = *p.Name
	}
	if p.URL != nil {
		f.url = *p.URL
	}
	if p.TURNURLs != nil {
		f.turnURLs = *p.TURNURLs
	}
	if p.Region != nil {
		f.region = *p.Region
	}
	if p.Capacity != nil {
		f.capacity = *p.Capacity
	}
	if p.State != nil {
		f.state = *p.State
	}
	return f
}

// metadata describes a node in the admin log.
func (f fields) metadata() map[string]string {
	m := map[string]string{
		fieldKind: string(f.kind), fieldName: f.name,
		fieldCapacity: strconv.FormatInt(int64(f.capacity), 10), fieldState: string(f.state),
	}
	if f.url != "" {
		m[fieldURL] = f.url
	}
	if len(f.turnURLs) > 0 {
		m[fieldTURNURLs] = strings.Join(f.turnURLs, ", ")
	}
	if f.region != "" {
		m[fieldRegion] = f.region
	}
	return m
}

// changedFrom describes a change in the admin log: the node's name, the new
// value of each field changed, and its previous one (`previous_<field>`).
func (f fields) changedFrom(before fields) map[string]string {
	m := map[string]string{fieldName: f.name}
	previous, current := before.metadata(), f.metadata()
	for _, field := range []string{fieldName, fieldURL, fieldTURNURLs, fieldRegion, fieldCapacity, fieldState} {
		if previous[field] != current[field] {
			m[field], m["previous_"+field] = current[field], previous[field]
		}
	}
	return m
}
