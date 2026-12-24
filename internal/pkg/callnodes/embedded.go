package callnodes

import (
	"context"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
)

// EmbeddedName is the name of the SFU embedded in the API server.
const EmbeddedName = "embedded"

// Embedded is the dialer of the SFU embedded in this server: it registers
// its node, and connects it within the process.
func (c *Control) Embedded(url string, capacity int32) callcontrol.Dialer {
	return func(ctx context.Context) (callcontrol.Conn, error) {
		id, err := c.nodes.db.Write().GetRepository().SaveEmbeddedCallNode(ctx,
			&repository.SaveEmbeddedCallNodeParams{Name: EmbeddedName, Url: url, Capacity: capacity})
		if err != nil {
			c.logger.Error("failed to register the embedded SFU", zap.Error(err))
			return nil, db.Error(err)
		}
		node, api := callcontrol.Pipe()
		go c.Serve(api, id, nil)
		return node, nil
	}
}
