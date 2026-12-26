package sfu

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// RoomsMetric are the metrics of the call rooms of this SFU. See
// README.md.
// metrics: sfu/rooms
/*
ENUM(
active        // gauge: Call rooms open on this SFU
participants  // gauge: Devices in the call rooms of this SFU
joins_total   // counter: Sessions that joined a room: new devices, and devices reconnecting
leaves_total  // counter[reason]: Devices that left a room, by reason: left (they said so), timeout (their session dropped and did not come back), removed (a guest who lost access, or a bot that left the call) or call_ended
).
*/
type RoomsMetric string

// MediaMetric are the metrics of the media this SFU forwards. See
// README.md.
// metrics: sfu/media
/*
ENUM(
tracks       // gauge[kind]: Tracks published to this SFU, by kind: audio, video or screen
bytes_total  // counter[direction,kind]: Media payload bytes, by direction (in: received from publishers, out: forwarded to subscribers) and kind (audio, video or screen); counted per packet in memory, added up every speaking tick and when a track or device goes
).
*/
type MediaMetric string
