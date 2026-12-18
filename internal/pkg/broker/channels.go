//go:generate bptool go-enum --output-suffix=.enum --marshal --values --no-iota
package broker

// Channel is a message channel that can be used in the broker.
/*
ENUM(
Normal 		// Normal priority messages
High 		// High priority messages
Chat        // Chat messages
Settings	// Settings messages
Projects	// Projects live updates (boards, tasks)
Calendars	// Calendars live updates (calendars, events)
Documents	// Documents live updates (the tree, access, versions)
Notifications	// Members' notifications, live
).
*/
type Channel string

// ChannelPriorities defines the priorities for each channel.
var ChannelPriorities = map[Channel]uint8{
	ChannelHigh:          0,
	ChannelSettings:      5,
	ChannelNormal:        10,
	ChannelProjects:      15,
	ChannelCalendars:     15,
	ChannelDocuments:     15,
	ChannelNotifications: 15,
	ChannelChat:          20,
}

// GetPriority returns the priority of the channel.
func (c Channel) GetPriority() uint8 {
	if priority, ok := ChannelPriorities[c]; ok {
		return priority
	}
	return 255
}

// ChannelType represents a Channel type, mapped to an AMQP exchange kind.
/*
ENUM(
Topic 	// Topic exchange — work-queue semantics: each message is consumed once across all subscribers.
Fanout 	// Fanout exchange — broadcast semantics: every subscriber receives a copy of each message.
Routed 	// Topic exchange routed by key — every instance subscribed to a message's routing key receives a copy.
).
*/
type ChannelType string

// ChannelTypes defines the type for each channel.
//
// Topic channels are backed by a shared quorum queue, so any number of server
// instances cooperate to drain the channel exactly once per message — the right
// fit for work that should not be duplicated (jobs, notifications, chat fan-in).
//
// Fanout channels are backed by an exclusive auto-delete queue per instance, so
// every running server receives every message — the right fit for cross-instance
// signals (e.g. settings cache invalidation) where each node must react locally.
//
// Routed channels are backed by an exclusive auto-delete queue per instance,
// like fanout ones, but each message carries a routing key (a workspace id)
// and an instance only receives the keys it subscribed to (see
// [Instance.Subscribe]) — the right fit for realtime delivery, where an
// instance only needs the events of the workspaces it has sockets for. Work
// that must run once per message never goes on a routed channel.
var ChannelTypes = map[Channel]ChannelType{
	ChannelHigh:          ChannelTypeTopic,
	ChannelNormal:        ChannelTypeTopic,
	ChannelChat:          ChannelTypeRouted,
	ChannelSettings:      ChannelTypeFanout,
	ChannelProjects:      ChannelTypeRouted,
	ChannelCalendars:     ChannelTypeRouted,
	ChannelDocuments:     ChannelTypeRouted,
	ChannelNotifications: ChannelTypeRouted,
}

// GetType returns the type of the channel.
func (c Channel) GetType() ChannelType {
	if typ, ok := ChannelTypes[c]; ok {
		return typ
	}
	return ChannelTypeTopic
}
