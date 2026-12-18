package turn

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// AllocationsMetric are the metrics of the relays of this TURN server. See
// README.md.
// metrics: turn/allocations
/*
ENUM(
active          // gauge[protocol]: Relays open on this TURN server, by transport of the client (udp, tcp or tls)
created_total   // counter[protocol]: Relays opened, by transport of the client
refused_total   // counter[reason]: Requests refused, by reason: auth (bad or expired credentials), quota (the user holds too many relays) or peer (a peer address that is not allowed)
).
*/
type AllocationsMetric string
