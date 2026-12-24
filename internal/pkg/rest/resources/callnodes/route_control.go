package callnodes

import (
	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/rest"
)

// RegisterControlRoute serves the control channel of the nodes, a WebSocket.
// It is outside the REST middlewares: the authentication one refuses the
// bearer tokens it does not know, as the key of a node.
func (r *Resources) RegisterControlRoute(s *rest.Server) {
	s.AddRawMatch(func(path string) bool { return path == callcontrol.Path }, r.control)
}
