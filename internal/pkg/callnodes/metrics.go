package callnodes

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// ControlMetric are the metrics of the nodes connected to this API instance.
// See README.md.
// metrics: callnodes/control
/*
ENUM(
nodes              // gauge[kind]: Nodes connected to this API instance, by kind: sfu or turn
messages_total     // counter[direction,type]: Messages of the control channel, by direction (in: from the nodes, out: to them) and type
ack_seconds        // histogram[type](0.005,0.01,0.025,0.05,0.1,0.25,0.5,1,2.5,5,10,30): Time until a node acknowledged a message, by type
resyncs_total      // counter: Connections of SFUs whose rooms were compared with the calls
differences_total  // counter[kind]: Differences those comparisons fixed, by kind: call_ended (a room without call), guest_removed (a guest no longer in the call), device_left (a device the SFU no longer has) or bot_lost (a bot it no longer has)
).
*/
type ControlMetric string

// NodesMetric are the metrics of the health of the nodes, on the API
// instance that checks them. See README.md.
// metrics: callnodes/nodes
/*
ENUM(
lost_total         // counter[kind]: Nodes lost, down for 5 minutes, by kind: sfu or turn
calls_ended_total  // counter: Calls ended as their SFU was lost
).
*/
type NodesMetric string
