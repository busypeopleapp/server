package callnodes

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/sealed"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

const (
	// KeyRotation is how often the keys rotate by themselves.
	KeyRotation = 90 * 24 * time.Hour
	// PreviousKeyValidity is how long the previous key works once every
	// node has the new one: as long as the tokens it signed.
	PreviousKeyValidity = time.Hour
	// TURNRefreshValidity is how long the previous TURN key refreshes the
	// relays opened with it: the longest call.
	TURNRefreshValidity = 12 * time.Hour

	// keysLock names the lock of the changes of the keys.
	keysLock = "callnodes.keys"
)

// The setting of the TURN secret. The chats package owns it; it depends on
// this one, so the names are repeated here (a test compares them).
const (
	// TURNSecretCategory is the category of the setting.
	TURNSecretCategory settings.Key = "chats"
	// TURNSecretKey is its key.
	TURNSecretKey settings.Key = "calls.turn_secret" //nolint:gosec // a setting key, not a secret
)

var (
	// ErrTURNSecretSet is returned when rotating the TURN key while an
	// instance admin set the secret (calls.turn_secret).
	ErrTURNSecretSet = errors.New("the TURN secret is set by an instance admin")
	// ErrKeyRotating is returned when rotating a key while nodes still wait
	// for the current one.
	ErrKeyRotating = errors.New("the key is already rotating")
)

// Key is a key of the calls, with its secret. The newest of its kind is the
// current one.
type Key struct {
	ID   string
	Kind repository.CallKeyKind
	// Private signs the room tokens; nil for a TURN key.
	Private ed25519.PrivateKey
	// Secret derives the TURN credentials; empty for a room key.
	Secret    string
	CreatedAt time.Time
	// ValidUntil is when the key stops being accepted for something new;
	// nil for the current key, and while nodes wait for it.
	ValidUntil *time.Time
}

// NodeRef names a node.
type NodeRef struct {
	ID   types.IDV7
	Name string
}

// KeyState is what instance admins see of a key: never its secret.
type KeyState struct {
	Kind repository.CallKeyKind
	// Rotatable is false for the TURN key when an instance admin set the
	// secret: the other fields are then nil.
	Rotatable      bool
	ID             *string
	CreatedAt      *time.Time
	NextRotationAt *time.Time
	// Rotating tells that nodes in service (WaitingNodes) do not hold the
	// current key yet.
	Rotating     *bool
	WaitingNodes []NodeRef
	// PreviousValidUntil is when the previous key stops working; nil while
	// rotating, and when there is none.
	PreviousValidUntil *time.Time
}

// ring are the keys of a kind, the newest first, and the nodes that use
// them, as read in a transaction.
type ring struct {
	kind  repository.CallKeyKind
	keys  []*repository.CallsKey
	nodes []*repository.CallsNode
	// changed tells that the transaction changed the keys.
	changed bool
}

// Keys gives the keys of a kind that are still stored, the current one
// first, with their secrets.
func (i *Instance) Keys(ctx context.Context, kind repository.CallKeyKind, tx ...pgx.Tx) ([]Key, error) {
	rows, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).SelectCallKeys(ctx, kind)
	if err != nil {
		i.logger.Warn("failed to read the keys of the calls", zap.Error(err))
		return nil, db.Error(err)
	}
	keys := make([]Key, len(rows))
	for j, row := range rows {
		secret, errOpen := sealed.Open(i.key, row.Secret)
		if errOpen != nil {
			return nil, fmt.Errorf("failed to decrypt the key %s of the calls: %w", row.ID, errOpen)
		}
		keys[j] = Key{
			ID: row.ID, Kind: row.Kind, CreatedAt: row.CreatedAt, ValidUntil: db.ToTimePTR(row.ValidUntil),
		}
		if kind == repository.CallKeyKindTurn {
			keys[j].Secret = string(secret)
			continue
		}
		if len(secret) != ed25519.SeedSize {
			return nil, fmt.Errorf("the key %s of the calls is not an Ed25519 one: %w", row.ID, sealed.ErrCiphertext)
		}
		keys[j].Private = ed25519.NewKeyFromSeed(secret)
	}
	return keys, nil
}

// KeyStates gives the state of the room key, then of the TURN one.
func (i *Instance) KeyStates(ctx context.Context) ([]KeyState, error) {
	q := i.db.Write().GetRepository()
	states := make([]KeyState, 0, len(repository.AllCallKeyKindValues()))
	for _, kind := range repository.AllCallKeyKindValues() {
		static, err := i.static(ctx, kind)
		if err != nil {
			return nil, err
		}
		if static {
			states = append(states, KeyState{Kind: kind})
			continue
		}
		r, err := i.ring(ctx, q, kind)
		if err != nil {
			return nil, err
		}
		states = append(states, r.state(time.Now()))
	}
	return states, nil
}

// RotateKey creates a new key of a kind, and gives its state. The previous
// one works until every node in service holds the new one, and
// [PreviousKeyValidity] more. A key still rotating is refused
// ([ErrKeyRotating]), unless dropOld, which removes every previous key at
// once.
func (i *Instance) RotateKey(
	ctx context.Context,
	kind repository.CallKeyKind,
	dropOld bool,
	actor *types.IDV7,
) (KeyState, error) {
	static, err := i.static(ctx, kind)
	if err != nil {
		return KeyState{}, err
	}
	if static {
		return KeyState{}, ErrTURNSecretSet
	}
	var state KeyState
	err = i.inTx(ctx, func(q repository.Querier, tx pgx.Tx) error {
		r, errRing := i.lockedRing(ctx, q, kind)
		if errRing != nil {
			return errRing
		}
		now := time.Now()
		if !dropOld && len(r.keys) > 0 && len(r.waiting(now)) > 0 {
			return ErrKeyRotating
		}
		if errAdd := i.addKey(ctx, q, r); errAdd != nil {
			return errAdd
		}
		if dropOld {
			if errDrop := i.dropOlder(ctx, q, r, nil); errDrop != nil {
				return errDrop
			}
		}
		if errSettle := i.settle(ctx, q, r, now); errSettle != nil {
			return errSettle
		}
		state = r.state(now)
		if errPublish := i.publishChange(ctx, tx); errPublish != nil {
			return errPublish
		}
		if _, errLog := i.adminLogs.Create(ctx, adminlogs.CreateParams{
			Admin:       actor,
			Action:      repository.AdminLogActionUpdate,
			SubjectType: repository.AdminLogSubjectTypeCallKey,
			SubjectID:   string(kind),
			Metadata:    map[string]string{"key": r.keys[0].ID, "drop_old": strconv.FormatBool(dropOld)},
		}, tx); errLog != nil {
			return fmt.Errorf("failed to create admin log entry: %w", errLog)
		}
		return nil
	})
	return state, err
}

// MaintainKeysOnce creates the missing keys, rotates those older than
// [KeyRotation], ends the validity of the previous ones once every node in
// service holds the current one, and deletes those that ended. Runs on one
// server at a time. Exported so tests can drive a run without the ticker.
func (i *Instance) MaintainKeysOnce(ctx context.Context) error {
	_, err := db.RunExclusive(ctx, i.db, keysLock, func(ctx context.Context, tx pgx.Tx) error {
		for _, kind := range repository.AllCallKeyKindValues() {
			static, err := i.static(ctx, kind)
			if err != nil {
				return err
			}
			if static {
				continue
			}
			if err = i.maintainKeys(ctx, tx, kind); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}

func (i *Instance) maintainKeys(ctx context.Context, tx pgx.Tx, kind repository.CallKeyKind) error {
	q := i.db.Write().GetRepository().WithTx(tx)
	r, err := i.ring(ctx, q, kind)
	if err != nil {
		return err
	}
	now := time.Now()
	missing := len(r.keys) == 0
	if missing || (now.Sub(r.keys[0].CreatedAt) >= KeyRotation && len(r.waiting(now)) == 0) {
		if err = i.addKey(ctx, q, r); err != nil {
			return err
		}
		i.logger.Info("new key for the calls", zap.String("kind", string(kind)), zap.String("key", r.keys[0].ID))
	}
	if err = i.settle(ctx, q, r, now); err != nil {
		return err
	}
	if len(r.keys) > 1 {
		endedBefore := now
		if kind == repository.CallKeyKindTurn {
			endedBefore = now.Add(PreviousKeyValidity - TURNRefreshValidity)
		}
		if err = i.dropOlder(ctx, q, r, &endedBefore); err != nil {
			return err
		}
	}
	if !r.changed {
		return nil
	}
	return i.publishChange(ctx, tx)
}

// rotateAfterTURNNode rotates the TURN key after the deletion of a TURN
// server, even during another rotation: that server knew the key.
func (i *Instance) rotateAfterTURNNode(ctx context.Context, q repository.Querier) error {
	static, err := i.static(ctx, repository.CallKeyKindTurn)
	if err != nil || static {
		return err
	}
	r, err := i.lockedRing(ctx, q, repository.CallKeyKindTurn)
	if err != nil {
		return err
	}
	if err = i.addKey(ctx, q, r); err != nil {
		return err
	}
	return i.settle(ctx, q, r, time.Now())
}

// signing is the key of a ring that signs what every node must accept: the
// newest that all those in service hold. A node that holds none of the ring
// does not count: it gets them all as it connects.
func (r *ring) signing(now time.Time) *repository.CallsKey {
	newest := 0
	for _, n := range r.nodes {
		if health := healthOf(n, now); health != HealthUp && health != HealthDown {
			continue
		}
		newest = max(newest, slices.IndexFunc(r.keys, func(k *repository.CallsKey) bool {
			return k.ID == db.ToString(n.AckedKey)
		}))
	}
	if until := r.keys[newest].ValidUntil; until.Valid && !until.Time.After(now) {
		newest = 0
	}
	return r.keys[newest]
}

// static tells whether an instance admin set the secret of a kind of key.
func (i *Instance) static(ctx context.Context, kind repository.CallKeyKind) (bool, error) {
	if kind != repository.CallKeyKindTurn {
		return false, nil
	}
	secret, err := i.settings.GetString(ctx, TURNSecretCategory, TURNSecretKey, true)
	if err != nil {
		return false, fmt.Errorf("failed to read the TURN secret: %w", err)
	}
	return secret != "", nil
}

// lockedRing is [Instance.ring], once nothing else changes the keys until
// the end of the transaction.
func (i *Instance) lockedRing(
	ctx context.Context,
	q repository.Querier,
	kind repository.CallKeyKind,
) (*ring, error) {
	if err := q.LockCalls(ctx, keysLock); err != nil {
		i.logger.Warn("failed to lock the keys of the calls", zap.Error(err))
		return nil, db.Error(err)
	}
	return i.ring(ctx, q, kind)
}

func (i *Instance) ring(ctx context.Context, q repository.Querier, kind repository.CallKeyKind) (*ring, error) {
	keys, err := q.SelectCallKeys(ctx, kind)
	if err != nil {
		i.logger.Warn("failed to read the keys of the calls", zap.Error(err))
		return nil, db.Error(err)
	}
	nodeKind := repository.CallNodeKindSfu
	if kind == repository.CallKeyKindTurn {
		nodeKind = repository.CallNodeKindTurn
	}
	nodes, err := q.SelectCallNodesOfKind(ctx, nodeKind)
	if err != nil {
		i.logger.Warn("failed to read the call nodes", zap.Error(err))
		return nil, db.Error(err)
	}
	return &ring{kind: kind, keys: keys, nodes: nodes}, nil
}

// addKey creates the new current key of a ring.
func (i *Instance) addKey(ctx context.Context, q repository.Querier, r *ring) error {
	secret := make([]byte, ed25519.SeedSize)
	_, _ = rand.Read(secret)
	params := &repository.InsertCallKeyParams{ID: newKeyID(r.kind), Kind: r.kind}
	if r.kind == repository.CallKeyKindRoom {
		params.Public, _ = ed25519.NewKeyFromSeed(secret).Public().(ed25519.PublicKey)
	} else {
		secret = []byte(base64.RawURLEncoding.EncodeToString(secret))
	}
	var err error
	if params.Secret, err = sealed.Seal(i.key, secret); err != nil {
		return fmt.Errorf("failed to encrypt a key of the calls: %w", err)
	}
	row, err := q.InsertCallKey(ctx, params)
	if err != nil {
		i.logger.Warn("failed to create a key of the calls", zap.Error(err))
		return db.Error(err)
	}
	r.keys = append([]*repository.CallsKey{row}, r.keys...)
	r.changed = true
	return nil
}

// settle ends a rotation once no node waits for the current key: the
// previous ones work for [PreviousKeyValidity] more.
func (i *Instance) settle(ctx context.Context, q repository.Querier, r *ring, now time.Time) error {
	if !r.unsettled() || len(r.waiting(now)) > 0 {
		return nil
	}
	until := now.Add(PreviousKeyValidity)
	if _, err := q.SetOlderCallKeysValidity(ctx, &repository.SetOlderCallKeysValidityParams{
		Kind: r.kind, Current: r.keys[0].ID, ValidUntil: until,
	}); err != nil {
		i.logger.Warn("failed to end the validity of a key of the calls", zap.Error(err))
		return db.Error(err)
	}
	r.changed = true
	for _, k := range r.keys[1:] {
		if !k.ValidUntil.Valid {
			k.ValidUntil = db.FromTime(until)
		}
	}
	return nil
}

// dropOlder deletes the previous keys of a ring: those that ended before a
// time, or all of them when nil.
func (i *Instance) dropOlder(ctx context.Context, q repository.Querier, r *ring, endedBefore *time.Time) error {
	dropped, err := q.DeleteOlderCallKeys(ctx, &repository.DeleteOlderCallKeysParams{
		Kind: r.kind, Current: r.keys[0].ID, EndedBefore: db.FromTimePTR(endedBefore),
	})
	if err != nil {
		i.logger.Warn("failed to delete the previous keys of the calls", zap.Error(err))
		return db.Error(err)
	}
	r.changed = r.changed || dropped > 0
	if endedBefore == nil {
		r.keys = r.keys[:1]
	}
	return nil
}

// waiting are the nodes in service that do not hold the current key. Those
// that never connected and the lost ones do not count: they get the keys
// when they connect.
func (r *ring) waiting(now time.Time) []NodeRef {
	nodes := []NodeRef{}
	for _, n := range r.nodes {
		health := healthOf(n, now)
		if health != HealthUp && health != HealthDown {
			continue
		}
		if len(r.keys) == 0 || db.ToString(n.AckedKey) != r.keys[0].ID {
			nodes = append(nodes, NodeRef{ID: n.ID, Name: n.Name})
		}
	}
	return nodes
}

// unsettled tells whether a previous key has no end yet.
func (r *ring) unsettled() bool {
	for j, k := range r.keys {
		if j > 0 && !k.ValidUntil.Valid {
			return true
		}
	}
	return false
}

// state is what instance admins see of the ring. Without any key, before
// the first maintenance, only its kind.
func (r *ring) state(now time.Time) KeyState {
	s := KeyState{Kind: r.kind, Rotatable: true, WaitingNodes: r.waiting(now)}
	s.Rotating = new(len(s.WaitingNodes) > 0)
	if len(r.keys) == 0 {
		return s
	}
	current := r.keys[0]
	s.ID, s.CreatedAt = &current.ID, &current.CreatedAt
	s.NextRotationAt = new(current.CreatedAt.Add(KeyRotation))
	if *s.Rotating || r.unsettled() {
		return s
	}
	for _, k := range r.keys[1:] {
		until := k.ValidUntil.Time
		if until.After(now) && (s.PreviousValidUntil == nil || until.After(*s.PreviousValidUntil)) {
			s.PreviousValidUntil = &until
		}
	}
	return s
}

// newKeyID is a short identifier for a key, without the colon that
// separates the parts of a TURN username.
func newKeyID(kind repository.CallKeyKind) string {
	random := make([]byte, 5)
	_, _ = rand.Read(random)
	return string(kind[:1]) + strings.ToLower(base32.StdEncoding.EncodeToString(random))
}
