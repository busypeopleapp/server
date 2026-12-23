package realtime

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// SocketsMetric are the metrics of the sockets of this instance. See
// README.md.
// metrics: realtime/sockets
/*
ENUM(
open          // gauge: Sockets open on this instance
opened_total  // counter: Sockets opened on this instance
closed_total  // counter[reason]: Sockets closed, by reason: client (it left), write_failed (a frame or ping could not be written), session_ended, removed (from a workspace), too_slow or server_stop
catchups_total // counter[outcome]: Members' sockets opened with a last event id: replayed (caught up from it) or gap (too old, or too many changes)
).
*/
type SocketsMetric string

// FramesMetric are the metrics of the frames sent to sockets. See
// README.md.
// metrics: realtime/frames
/*
ENUM(
sent_total       // counter[type]{50}: Frames queued to sockets, by frame type: one per socket
dropped_total    // counter: Frames not queued because a socket's buffer was full: that socket is closed as too slow
relayed_total    // counter: Frames relayed to the other instances through Redis
).
*/
type FramesMetric string

// IntegrationsMetric are the metrics of the integrations' sockets. See
// README.md.
// metrics: realtime/integrations
/*
ENUM(
sockets_open          // gauge: Integration sockets open on this instance
sockets_refused_total // counter: Integration sockets refused, past MaxIntegrationSockets open for their integration
catchups_total        // counter[outcome]: Integration sockets opened with a last event id: replayed (caught up from it) or gap (no longer stored)
events_sent_total     // counter[via]: Integration events queued to sockets: replay (catching up) or live
).
*/
type IntegrationsMetric string

// PresenceMetric are the metrics of the users' presence. See README.md.
// metrics: realtime/presence
/*
ENUM(
online  // gaugefunc: Users online, on every instance (those with a heartbeat or pong in the last minute); the same on every instance, read it with max()
).
*/
type PresenceMetric string
