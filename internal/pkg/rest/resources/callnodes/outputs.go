package callnodes

import (
	"time"

	module "busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// NodeOutput is a node in REST responses. A field that does not apply to
// it, or is not known yet, is null, never 0.
type NodeOutput struct {
	ID             types.IDV7               `json:"id"               validate:"required"`
	Kind           repository.CallNodeKind  `json:"kind"             validate:"required"                               description:"sfu (media) or turn (relays)"`
	Name           string                   `json:"name"             validate:"required"`
	Region         *string                  `json:"region"                                                             description:"Where the node is"`
	Capacity       int32                    `json:"capacity"         validate:"required"                               description:"Most devices of an SFU, or relays of a TURN server"`
	URL            *string                  `json:"url"                                                                description:"Signaling address of an SFU"`
	TURNURLs       []string                 `json:"turn_urls"                                                          description:"Relay addresses of a TURN server"`
	Embedded       bool                     `json:"embedded"                                                           description:"The SFU inside the API server: it cannot be changed"`
	State          repository.CallNodeState `json:"state"            validate:"required"                               description:"What the admin chose: active or draining"`
	StateChangedAt time.Time                `json:"state_changed_at" validate:"required"`
	Health         string                   `json:"health"           validate:"required,oneof=registered up down lost" description:"What the API observes: registered (it never connected), up, down (silent), or lost (down for 5 minutes: its calls ended)"`
	AcceptsCalls   *bool                    `json:"accepts_calls"                                                      description:"SFU: it can get new calls"`
	InUse          bool                     `json:"in_use"                                                             description:"Deleting it would answer 409. A drained node can be stopped once false"`
	Calls          *int64                   `json:"calls"                                                              description:"SFU: its ongoing calls"`
	Devices        *int64                   `json:"devices"                                                            description:"SFU: the devices in its calls"`
	Relays         *int64                   `json:"relays"                                                             description:"TURN server: its open relays, at load_at"`
	LoadAt         *time.Time               `json:"load_at"                                                            description:"When the node last sent its load"`
	BandwidthOut   *int64                   `json:"bandwidth_out"                                                      description:"Bits per second, at load_at"`
	CPU            *float64                 `json:"cpu"                                                                description:"Percent of the whole machine, from 0 to 100, at load_at"`
	Version        *string                  `json:"version"`
	LastSeenAt     *time.Time               `json:"last_seen_at"`
	DownSince      *time.Time               `json:"down_since"`
	PublicIPs      []string                 `json:"public_ips"                                                         description:"Those the node reported"`
	KeyPending     bool                     `json:"key_pending"                                                        description:"A new key was created and not used yet: the previous one still works"`
	KeyConflictAt  *time.Time               `json:"key_conflict_at"                                                    description:"When two processes last used its key at once; null 10 minutes later"`
	FromInit       bool                     `json:"from_init"                                                          description:"Listed in INIT_CALLS_NODES at the last server init, which would create it again"`
}

// NodesOutput is a page of nodes.
type NodesOutput struct {
	List []NodeOutput `json:"list" validate:"required" description:"List of nodes"`
}

// NodeKeyOutput is a node with its new key.
type NodeKeyOutput struct {
	Node       NodeOutput `json:"node"        validate:"required"`
	Key        string     `json:"key"         validate:"required" description:"Key of the node (SFU_CONTROL_KEY or TURN_CONTROL_KEY), shown only once"`
	ControlURL string     `json:"control_url" validate:"required" description:"Address of the API for the node (SFU_CONTROL_URL or TURN_CONTROL_URL)"`
}

// KeyOutput is the state of a key of the calls, without its secret.
type KeyOutput struct {
	Kind               repository.CallKeyKind `json:"kind"                 validate:"required" description:"room (tokens of the calls) or turn (credentials of the relays)"`
	Rotatable          bool                   `json:"rotatable"                                description:"False for turn when the calls.turn_secret setting is set: the other fields are then null"`
	ID                 *string                `json:"id"                                       description:"Identifier of the current key"`
	CreatedAt          *time.Time             `json:"created_at"`
	NextRotationAt     *time.Time             `json:"next_rotation_at"                         description:"When the key rotates by itself"`
	Rotating           *bool                  `json:"rotating"                                 description:"Nodes in service do not have the current key yet"`
	WaitingNodes       []WaitingNodeOutput    `json:"waiting_nodes"                            description:"The nodes in service that do not have the current key yet"`
	PreviousValidUntil *time.Time             `json:"previous_valid_until"                     description:"When the previous key stops working; null while rotating, or when there is none"`
}

// WaitingNodeOutput is a node that does not have the current key yet.
type WaitingNodeOutput struct {
	ID   types.IDV7 `json:"id"   validate:"required"`
	Name string     `json:"name" validate:"required"`
}

// KeysOutput are the states of the keys of the calls.
type KeysOutput struct {
	List []KeyOutput `json:"list" validate:"required" description:"The room key, then the TURN one"`
}

func getNodeOutput(n *module.Node) NodeOutput {
	return NodeOutput{
		ID:             n.ID,
		Kind:           n.Kind,
		Name:           n.Name,
		Region:         n.Region,
		Capacity:       n.Capacity,
		URL:            n.URL,
		TURNURLs:       n.TURNURLs,
		Embedded:       n.Embedded,
		State:          n.State,
		StateChangedAt: n.StateChangedAt,
		Health:         string(n.Health),
		AcceptsCalls:   n.AcceptsCalls,
		InUse:          n.InUse,
		Calls:          n.Calls,
		Devices:        n.Devices,
		Relays:         n.Relays,
		LoadAt:         n.LoadAt,
		BandwidthOut:   n.BandwidthOut,
		CPU:            n.CPU,
		Version:        n.Version,
		LastSeenAt:     n.LastSeenAt,
		DownSince:      n.DownSince,
		PublicIPs:      n.PublicIPs,
		KeyPending:     n.KeyPending,
		KeyConflictAt:  n.KeyConflictAt,
		FromInit:       n.FromInit,
	}
}

func getKeyOutput(k module.KeyState) KeyOutput {
	out := KeyOutput{
		Kind:               k.Kind,
		Rotatable:          k.Rotatable,
		ID:                 k.ID,
		CreatedAt:          k.CreatedAt,
		NextRotationAt:     k.NextRotationAt,
		Rotating:           k.Rotating,
		PreviousValidUntil: k.PreviousValidUntil,
	}
	if k.WaitingNodes != nil {
		out.WaitingNodes = slicesteroid.Map(k.WaitingNodes, func(n module.NodeRef) WaitingNodeOutput {
			return WaitingNodeOutput(n)
		})
	}
	return out
}
