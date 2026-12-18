package mailing

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// MailsMetric are the metrics of the mails: queued in the mail outbox,
// then sent by its processor. See README.md.
// metrics: mailing/mails
/*
ENUM(
queued_total            // counter[template]{50}: Mails queued, by template: the kind of mail (account_recover, chat_digest...), other when the message names none; counted before the commit of the caller's transaction, so a rollback still counts
sent_total              // counter[result]: Mail send attempts, by result: sent, skipped (a seeded user's address, no SMTP), retried (it will be tried again) or failed (given up)
dial_failures_total     // counter: Times the SMTP server could not be reached: the batch waits for the next run
send_duration_seconds   // histogram(0.05,0.1,0.25,0.5,1,2.5,5,10,30): Time the SMTP server takes to accept a mail
pending                 // gaugefunc: Mails waiting to be sent; the same on every instance, read it with max()
oldest_pending_seconds  // gaugefunc: Age of the oldest mail waiting to be sent; the same on every instance
expired_last_hour       // gaugefunc: Mails that expired unsent in the last hour (never sent, never failed); the same on every instance
).
*/
type MailsMetric string
