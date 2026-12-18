package projects

// ActivityDetailReopened details a `complete` activity of a task or a
// milestone reopened; without it, a `complete` activity is a completion.
const ActivityDetailReopened = "reopened"

// completionDetails details a `complete` activity: nothing for a
// completion, [ActivityDetailReopened] for a reopening.
func completionDetails(completed bool) *string {
	if completed {
		return nil
	}
	return new(ActivityDetailReopened)
}

// ActivityDetailUnarchived details an `archive` activity of a task
// unarchived; without it, an `archive` activity is an archiving.
const ActivityDetailUnarchived = "unarchived"

// archivingDetails details an `archive` activity: nothing for an
// archiving, [ActivityDetailUnarchived] for an unarchiving.
func archivingDetails(archived bool) *string {
	if archived {
		return nil
	}
	return new(ActivityDetailUnarchived)
}
