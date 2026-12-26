package callnodes

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

const (
	// DownAfter is how long a node stays up without a sign of life.
	DownAfter = 30 * time.Second
	// LostAfter is how long a node may be down before it is lost, and its
	// calls end.
	LostAfter = 5 * time.Minute
	// drainGrace is how long a TURN server just set to draining is still in
	// use: devices that received its addresses open their relay meanwhile.
	drainGrace = time.Minute
	// keyConflictShown is how long a key used by two processes is reported
	// after the last conflict.
	keyConflictShown = 10 * time.Minute
)

// ErrNoSuchNode is returned for a node that does not exist.
var ErrNoSuchNode = errors.New("no such call node")

// Health is what the API observes of a node.
type Health string

// The healths of a node.
const (
	HealthRegistered Health = "registered" // It never connected.
	HealthUp         Health = "up"         // It gave a sign of life less than [DownAfter] ago.
	HealthDown       Health = "down"       // It is silent.
	HealthLost       Health = "lost"       // It was down for [LostAfter]: its calls ended.
)

// Node is a server that carries calls: an SFU or a TURN server.
type Node struct {
	ID       types.IDV7
	Kind     repository.CallNodeKind
	Name     string
	Region   *string
	Capacity int32
	// URL is the signaling address of an SFU, TURNURLs the relay addresses
	// of a TURN server.
	URL      *string
	TURNURLs []string
	// Embedded is the SFU in the API server, which registers itself.
	Embedded       bool
	State          repository.CallNodeState
	StateChangedAt time.Time
	Health         Health
	// AcceptsCalls tells whether an SFU may get new calls; nil for a TURN
	// server.
	AcceptsCalls *bool
	// InUse tells that stopping the node would cut calls.
	InUse bool
	// Calls and Devices are an SFU's ongoing calls and the devices in them,
	// as the database has them; nil for a TURN server.
	Calls   *int64
	Devices *int64
	// Relays are the open relays of a TURN server in its last load; nil for
	// an SFU.
	Relays *int64
	// LoadAt is when the node last sent its load: Relays, BandwidthOut (bits
	// per second) and CPU (0 to 100, of the whole machine) come from it.
	LoadAt       *time.Time
	BandwidthOut *int64
	CPU          *float64
	Version      *string
	PublicIPs    []string // nil until the node connects.
	LastSeenAt   *time.Time
	DownSince    *time.Time
	// KeyPending tells that a new key was created and not used yet.
	KeyPending bool
	// KeyConflictAt is when two processes last fought for the key.
	KeyConflictAt *time.Time
	// FromInit tells that INIT_CALLS_NODES listed it at the last init.
	FromInit bool
}

// Status is what a node tells about itself, stored as JSON.
type Status struct {
	Version   *string  `json:"version,omitempty"`
	PublicIPs []string `json:"public_ips,omitempty"`
	// Features are what it can do that older ones cannot
	// ([callcontrol.FeatureBots]).
	Features []string `json:"features,omitempty"`
	Load     *Load    `json:"load,omitempty"`
}

// Load is how busy a node is, as it measures it.
type Load struct {
	At time.Time `json:"at"`
	// Relays are the open relays, of a TURN server only.
	Relays *int64 `json:"relays,omitempty"`
	// BandwidthOut is in bits per second, CPU in percent of the machine.
	BandwidthOut int64   `json:"bandwidth_out"`
	CPU          float64 `json:"cpu"`
}

// counts are an SFU's ongoing calls and the devices in them.
type counts struct {
	calls   int64
	devices int64
}

// fromDB is a node at a time. embeddedUp tells that the embedded SFU runs:
// it takes every new call.
func fromDB(row *repository.CallsNode, c counts, embeddedUp bool, now time.Time) (*Node, error) {
	status, err := statusOf(row)
	if err != nil {
		return nil, err
	}
	n := &Node{
		ID:             row.ID,
		Kind:           row.Kind,
		Name:           row.Name,
		Region:         db.ToStringPTR(row.Region),
		Capacity:       row.Capacity,
		URL:            db.ToStringPTR(row.Url),
		Embedded:       row.Embedded,
		State:          row.State,
		StateChangedAt: row.StateChangedAt,
		Health:         healthOf(row, now),
		Version:        status.Version,
		PublicIPs:      status.PublicIPs,
		LastSeenAt:     db.ToTimePTR(row.LastSeenAt),
		DownSince:      db.ToTimePTR(row.DownSince),
		KeyPending:     row.NextKeyHash != nil,
		FromInit:       row.FromInit,
	}
	if row.KeyConflictAt.Valid && now.Sub(row.KeyConflictAt.Time) < keyConflictShown {
		n.KeyConflictAt = &row.KeyConflictAt.Time
	}
	if status.Load != nil {
		n.LoadAt = &status.Load.At
		n.BandwidthOut = &status.Load.BandwidthOut
		n.CPU = &status.Load.CPU
	}
	switch row.Kind {
	case repository.CallNodeKindSfu:
		n.Calls, n.Devices = &c.calls, &c.devices
		n.InUse = c.calls > 0
		up := n.Health == HealthUp
		n.AcceptsCalls = new(up && (row.Embedded || (!embeddedUp && row.State == repository.CallNodeStateActive)))
	case repository.CallNodeKindTurn:
		n.TURNURLs = row.TurnUrls
		if status.Load != nil {
			n.Relays = status.Load.Relays
		}
		relays := n.Relays != nil && *n.Relays > 0
		justDrained := row.State == repository.CallNodeStateDraining && now.Sub(row.StateChangedAt) < drainGrace
		n.InUse = n.Health == HealthUp && (relays || justDrained)
	}
	return n, nil
}

// statusOf is what a node told last about itself.
func statusOf(row *repository.CallsNode) (Status, error) {
	var status Status
	if err := json.Unmarshal(row.Status, &status); err != nil {
		return Status{}, fmt.Errorf("failed to decode the status of call node %s: %w", row.ID, err)
	}
	return status, nil
}

func (s Status) takesBots() bool { return slices.Contains(s.Features, callcontrol.FeatureBots) }

// healthOf is the health of a node at a time.
func healthOf(row *repository.CallsNode, now time.Time) Health {
	switch {
	case !row.LastSeenAt.Valid:
		return HealthRegistered
	case row.DownSince.Valid && now.Sub(row.DownSince.Time) >= LostAfter:
		return HealthLost
	case row.DownSince.Valid || now.Sub(row.LastSeenAt.Time) >= DownAfter:
		return HealthDown
	default:
		return HealthUp
	}
}
