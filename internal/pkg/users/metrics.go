package users

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// AccountsMetric are the metrics of the user accounts. See README.md.
// metrics: users/accounts
/*
ENUM(
created_total     // counter: User accounts created; counted before the commit of a transaction the caller gives, so a rollback still counts
recoveries_total  // counter[step]: Account recoveries, by step: requested (the recovery mail is queued), ignored (unknown email or not allowed to recover: no mail, the same answer) or completed (a new password is set)
active            // gaugefunc: Active user accounts; the same on every instance, read it with max()
).
*/
type AccountsMetric string
