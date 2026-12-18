package projects

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// TasksMetric are the metrics of the tasks. See README.md.
// metrics: projects/tasks
/*
ENUM(
created_total    // counter: Tasks created
completed_total  // counter: Tasks marked completed, when they were not (not the ones reopened)
closed_total     // counter: Tasks closed, when they were not (not the ones reopened)
archived_total   // counter: Tasks archived, when they were not (not the ones restored)
).
*/
type TasksMetric string

// LifecycleMetric are the metrics of the projects themselves. See
// README.md.
// metrics: projects/projects
/*
ENUM(
created_total  // counter: Projects created
deleted_total  // counter: Projects deleted
archived_total // counter: Projects archived (each archiving, not the unarchivings)
).
*/
type LifecycleMetric string
