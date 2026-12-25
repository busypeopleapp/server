package callnodes

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

// ListInput is the input for listing the nodes.
type ListInput struct {
	auth.AuthenticatedInstanceAdmin
	route.PaginationInput

	Name      string `query:"name"       description:"Search nodes by name"`
	Kind      string `query:"kind"       description:"Only the nodes of this kind: sfu or turn"            validate:"omitempty,oneof=sfu turn"`
	Order     string `query:"order"      description:"Sort order: created (default, oldest first) or name" validate:"omitempty,oneof=created name" default:"created"`
	OrderDesc bool   `query:"order_desc" description:"Reverse the sort order"`
}

// GetInput is the input for reading a node.
type GetInput struct {
	auth.AuthenticatedInstanceAdmin

	ID types.IDV7 `path:"id" description:"Identifier of the node"`
}

// PostInput is the input for registering a node.
type PostInput struct {
	auth.AuthenticatedInstanceAdmin

	Kind     string   `json:"kind"                validate:"required,oneof=sfu turn"         description:"sfu (media) or turn (relays); it cannot change later"`
	Name     string   `json:"name"                validate:"required,min=1,max=128"          description:"Name of the node, unique"`
	Capacity int32    `json:"capacity"            validate:"required,min=1,max=100000"       description:"Most devices of an SFU, or relays of a TURN server, that its host takes: the lowest of what its bandwidth and its ports allow"`
	URL      string   `json:"url,omitempty"                                                  description:"Signaling address, ws:// or wss://: required for an SFU, refused for a TURN server"`
	TURNURLs []string `json:"turn_urls,omitempty"                                            description:"Relay addresses, 1 to 8, turn: or turns:. Required for a TURN server, refused for an SFU"`
	Region   string   `json:"region,omitempty"    validate:"max=64"                          description:"Where the node is, for information"`
	State    string   `json:"state,omitempty"     validate:"omitempty,oneof=active draining" description:"active (default), or draining to check its connection before it gets calls"`
}

// PatchInput is the input for changing a node: an absent field is left.
type PatchInput struct {
	auth.AuthenticatedInstanceAdmin

	ID       types.IDV7 `path:"id" description:"Identifier of the node"`
	Name     *string    `          description:"Name of the node, unique"                                                                                              json:"name,omitempty"      validate:"omitempty,min=1,max=128"`
	Capacity *int32     `          description:"Most devices of an SFU, or relays of a TURN server"                                                                    json:"capacity,omitempty"  validate:"omitempty,min=1,max=100000"`
	URL      *string    `          description:"Signaling address of an SFU, ws:// or wss://. During calls, the previous one must lead to the same SFU until they end" json:"url,omitempty"`
	TURNURLs *[]string  `          description:"Relay addresses of a TURN server, 1 to 8, turn: or turns:, replacing the current ones"                                 json:"turn_urls,omitempty"`
	Region   *string    `          description:"Where the node is; empty clears it"                                                                                    json:"region,omitempty"    validate:"omitempty,max=64"`
	State    *string    `          description:"draining: no new call is placed on the node, its calls go on; active: back in service"                                 json:"state,omitempty"     validate:"omitempty,oneof=active draining"`
}

// PostKeyInput is the input for replacing the key of a node.
type PostKeyInput struct {
	auth.AuthenticatedInstanceAdmin

	ID      types.IDV7 `path:"id" description:"Identifier of the node"`
	DropOld bool       `          description:"Revoke the current key at once, instead of when the new one is first used" json:"drop_old,omitempty"`
}

// DeleteInput is the input for deleting a node.
type DeleteInput struct {
	auth.AuthenticatedInstanceAdmin

	ID    types.IDV7 `path:"id" description:"Identifier of the node"`
	Force bool       `          description:"Delete the node even in use, which ends its calls" query:"force"`
}

// GetKeysInput is the input for reading the state of the keys.
type GetKeysInput struct {
	auth.AuthenticatedInstanceAdmin
}

// PostRotateInput is the input for rotating a key.
type PostRotateInput struct {
	auth.AuthenticatedInstanceAdmin

	Kind    string `path:"kind" description:"room (tokens of the calls) or turn (credentials of the relays)"                                                         validate:"required,oneof=room turn"`
	DropOld bool   `            description:"For a key that leaked: remove every previous key at once, even during a rotation, which cuts what was opened with them"                                     json:"drop_old,omitempty"`
}
