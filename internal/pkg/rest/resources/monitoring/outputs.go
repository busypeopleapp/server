package monitoring

import (
	"time"

	"busypeople.tech/server/internal/pkg/health"
)

// ReadinessOutput is the health of the server and of each of its checks.
type ReadinessOutput struct {
	Status    health.Status                   `json:"status"     description:"Health of the server: the worst of its checks (red: not ready)"                           validate:"required,oneof=green yellow red"`
	CheckedAt time.Time                       `json:"checked_at" description:"When the checks ran (they are run again after a few seconds)"                             validate:"required"`
	Checks    map[string]ReadinessCheckOutput `json:"checks"     description:"Health of each check, by name (db, broker, cachestore, storage, gotenberg, mailing, ...)" validate:"required"`
}

// ReadinessCheckOutput is the health of one check.
type ReadinessCheckOutput struct {
	Status     health.Status  `json:"status"            description:"green: works; yellow: does not fully work, the server still serves its requests; red: the server cannot serve them" validate:"required,oneof=green yellow red"`
	DurationMS int64          `json:"duration_ms"       description:"Time the check took, in milliseconds"`
	Message    string         `json:"message,omitempty" description:"Why the check is not green; instance administrators only"`
	Details    map[string]any `json:"details,omitempty" description:"Measures behind the status; instance administrators only"`
}

// VersionOutput is the version of the server.
type VersionOutput struct {
	Version string `json:"version"         description:"Semantic version of the server (v1.2.3); 0.0.0 for a build that is not a release" validate:"required"`
	Build   string `json:"build,omitempty" description:"Build of the server, when it has one"`
}

// getReadinessOutput is the output of a report, with the checks' messages
// and details when withDetails.
func getReadinessOutput(r health.Report, withDetails bool) ReadinessOutput {
	out := ReadinessOutput{
		Status:    r.Status,
		CheckedAt: r.CheckedAt,
		Checks:    make(map[string]ReadinessCheckOutput, len(r.Checks)),
	}
	for name, c := range r.Checks {
		check := ReadinessCheckOutput{
			Status:     c.Status,
			DurationMS: c.Duration.Milliseconds(),
		}
		if withDetails {
			check.Message = c.Message
			check.Details = c.Details
		}
		out.Checks[name] = check
	}
	return out
}
