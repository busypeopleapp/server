package auth

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// LoginsMetric are the metrics of the sign-ins by email and password. See
// README.md.
// metrics: auth/logins
/*
ENUM(
total  // counter[result]: Sign-in attempts, by result: success, bad_credentials, inactive or error
).
*/
type LoginsMetric string

// SessionsMetric are the metrics of the sessions. See README.md.
// metrics: auth/sessions
/*
ENUM(
created_total    // counter: Sessions created
refreshed_total  // counter: Sessions refreshed
ended_total      // counter[reason]: Sessions ended, by reason: signed_out, ended_elsewhere, password_changed, password_reset, ended_by_admin, account_deactivated, or expired (deleted by the cleaner)
active           // gaugefunc: Sessions not expired; the same on every instance, read it with max()
).
*/
type SessionsMetric string

// TokensMetric are the metrics of the session tokens. See README.md.
// metrics: auth/tokens
/*
ENUM(
refused_total  // counter[reason]: Tokens refused, by reason: malformed, expired, ended_session or unknown_session
).
*/
type TokensMetric string
