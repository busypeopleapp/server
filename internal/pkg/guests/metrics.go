package guests

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// Metric are the metrics of the guests. See README.md.
// metrics: guests/invitations
/*
ENUM(
sent_total     // counter: Invitations to pages and calls sent to people outside the workspaces, again included
revoked_total  // counter[reason]{2}: Invitations revoked, by reason: member (someone did) or access (who invited no longer manages the page)
held_total // counter: Mails of changes of events not sent, their address having got too many that day
cleaned_total  // counter[kind]{3}: Rows deleted after the retention, by kind: invitations, guests or attendees (of events)
approvals_total // counter: Page versions approved by guests, again included
codes_sent_total // counter: One-time codes mailed to guests
codes_checked_total // counter[result]{4}: Codes given by guests, by result: valid, invalid, expired or too_many
).
*/
type Metric string
