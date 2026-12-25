package messages

// CallNodesChanged is published on the settings channel (fanout) when a call
// node (SFU or TURN server) or a key of the calls was changed or
// removed: every API instance tells the nodes connected to it.
type CallNodesChanged struct{}

// NewCallNodesChanged creates a CallNodesChanged message.
func NewCallNodesChanged() Message {
	return &CallNodesChanged{}
}

// GetType returns the type of the message.
func (m *CallNodesChanged) GetType() Type {
	return TypeCallNodesChanged
}
