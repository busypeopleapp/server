package oauth

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// Metric are the metrics of the authorization server. See README.md.
// metrics: oauth/server
/*
ENUM(
clients_registered_total  // counter: Clients registered dynamically (RFC 7591)
authorizations_total      // counter[result]{3}: Authorization requests, by result: started, approved or denied
tokens_issued_total       // counter[grant_type]{2}: Token pairs issued, by grant type: authorization_code or refresh_token
refresh_reuses_total      // counter: Refresh tokens used twice, which revoked their grant
grants_revoked_total      // counter: Grants revoked by their user
cleaned_total             // counter[kind]{3}: Rows deleted by the cleaner, by kind: calls, tokens or clients
).
*/
type Metric string
