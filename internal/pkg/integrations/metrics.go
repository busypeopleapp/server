package integrations

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// CallsMetric are the metrics of the integrations' REST API calls, next to
// the REST ones (bp_rest_requests_*). They are not labelled by
// integration, which would make a series per installation: the call
// history tells them apart. See README.md.
// metrics: integrations/calls
/*
ENUM(
total              // counter[outcome,scope]{100}: API calls of integrations, by outcome (ok, denied, rate_limited, client_error or server_error) and scope the route declares (* for any integration, none for a route closed to them)
duration_seconds   // histogram[scope](0.005,0.025,0.1,0.5,2.5,10){20}: Time to answer an integration's API call, by scope of the route
tokens_refused_total // counter[reason]{3}: Integration tokens refused before any route ran, by reason: invalid (unknown or expired) or off (a switch stops the integration)
dropped_total      // counter: Calls left out of the call history, its queue being full
).
*/
type CallsMetric string

// EventsMetric are the metrics of the integrations' events. See
// README.md.
// metrics: integrations/events
/*
ENUM(
stored_total  // counter[event]{21}: Events stored for integrations, by event type
).
*/
type EventsMetric string

// DeliveriesMetric are the metrics of the webhook deliveries. See
// README.md.
// metrics: integrations/deliveries
/*
ENUM(
total             // counter[outcome,event]{63}: Webhook attempts, by outcome (delivered, failed or dropped) and event type
duration_seconds  // histogram[outcome](0.05,0.1,0.25,0.5,1,2.5,5,10){3}: Time a webhook attempt takes, by outcome
dropped_total     // counter[reason]{4}: Deliveries given up, by reason: backlog, expired, removed or no_webhook
).
*/
type DeliveriesMetric string

// WebhooksMetric are the metrics of the webhooks' health. See README.md.
// metrics: integrations/webhooks
/*
ENUM(
paused_total   // counter: Webhooks paused after a day of failures
resumed_total  // counter[by]{2}: Webhooks resumed, by an admin or a probe
).
*/
type WebhooksMetric string
