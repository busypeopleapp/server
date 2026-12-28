package broker

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// OutboxMetric are the metrics of the outbox: messages saved in the
// transaction of a change, then sent to the broker by the processor, a
// flush, or right away. See README.md.
// metrics: broker/outbox
/*
ENUM(
saved_total             // counter[channel]: Messages saved to the outbox, by channel; their transaction may still roll back
sent_total              // counter[channel,via]: Messages sent to the broker, by channel and how: processor, flush or immediate
retries_total           // counter[channel]: Sends that failed and will be retried, by channel
failed_total            // counter[channel,reason]: Messages given up, by channel and reason: permanent, or max_retries when the broker kept refusing them
runs_total              // counter[trigger]: Processing runs, by what started them: ticker, notify or reconnect
run_duration_seconds    // histogram(0.005,0.01,0.025,0.05,0.1,0.25,0.5,1,2.5,5): Time a processing run takes
run_messages            // histogram(1,5,10,25,50,100,250,500,1000): Messages a processing run took, when it took any
pending                 // gaugefunc: Messages waiting to be sent; the same on every instance, read it with max()
oldest_pending_seconds  // gaugefunc: Age of the oldest message waiting to be sent; the same on every instance
).
*/
type OutboxMetric string

// MessagesMetric are the metrics of the messages received from the broker
// and handled. See README.md.
// metrics: broker/messages
/*
ENUM(
handled_total             // counter[channel,type,result]{200}: Received messages handled, by channel, message type and result: ok, or error when a handler or the transaction failed (the message is then given back); messages no handler wants are not counted
handler_duration_seconds  // histogram[channel,type](0.005,0.01,0.025,0.05,0.1,0.25,0.5,1,2.5,5,10){200}: Time the handlers of a received message take, with their transaction, by channel and message type, whatever the result
).
*/
type MessagesMetric string

// ConnectionMetric are the metrics of the connection to the broker. See
// README.md.
// metrics: broker/connection
/*
ENUM(
up                // gauge: 1 while the connection to the broker is open, 0 while it is reconnecting or closed
reconnections_total  // counter: Times the connection was lost then recovered
).
*/
type ConnectionMetric string
