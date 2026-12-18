package workspaces

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// MembersMetric are the metrics of the workspace memberships. See README.md.
// metrics: workspaces/members
/*
ENUM(
added_total    // counter: Members added to workspaces; counted before the commit of a transaction the caller gives, so a rollback still counts
removed_total  // counter: Members removed from workspaces; counted like added_total
active         // gaugefunc: Active memberships, all workspaces together; the same on every instance, read it with max()
).
*/
type MembersMetric string

// CountsMetric are the metrics of the workspaces. See README.md.
// metrics: workspaces/workspaces
/*
ENUM(
count  // gaugefunc: Workspaces of the instance; the same on every instance, read it with max()
).
*/
type CountsMetric string
