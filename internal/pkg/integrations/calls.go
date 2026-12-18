package integrations

import (
	"context"
	"net/http"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Outcome is how an integration's API call ended.
type Outcome string

// The outcomes.
const (
	// OutcomeOK is an answer below 400.
	OutcomeOK Outcome = "ok"
	// OutcomeDenied is a call its token does not allow: a scope missing,
	// a route closed to integrations, an admin route, another workspace.
	OutcomeDenied Outcome = "denied"
	// OutcomeRateLimited is a call past the integration's calls per
	// minute.
	OutcomeRateLimited Outcome = "rate_limited"
	// OutcomeClientError is any other answer from 400 to 499.
	OutcomeClientError Outcome = "client_error"
	// OutcomeServerError is an answer of 500 or more.
	OutcomeServerError Outcome = "server_error"
)

// Target is what a call acted on: the object its path names (the last
// identifier in it).
type Target struct {
	// Type is the kind of object, from the path parameter's name (`task`
	// for `{task_id}`), or the route's resource for a plain `{id}`
	// (`projects`, `chats`).
	Type string
	ID   string
}

// CallParams describes an API call of an integration, recorded in its
// history and counted in the metrics.
type CallParams struct {
	Access Access
	Method string
	// Route is the route's template (`/projects/{id}/tasks`), never the
	// path called.
	Route string
	// Scope is the scope the route declares: empty for a route closed to
	// integrations, `*` for one open to any.
	Scope    string
	Status   int
	Outcome  Outcome
	Target   *Target
	Duration time.Duration
	At       time.Time
	// NoHistory counts the call in the metrics only: the calls refused
	// past the rate limit, but the first of their window.
	NoHistory bool
}

// Call is an API call of an integration, without its body nor answer.
type Call struct {
	ID        types.IDV7
	Method    string
	Route     string
	Scope     string
	Status    int
	Outcome   Outcome
	Target    *Target
	Duration  time.Duration
	CreatedAt time.Time
}

// OutcomeOf is the outcome of a call answered with `status`; `denied` when
// its token did not allow it.
func OutcomeOf(status int, denied bool) Outcome {
	switch {
	case denied:
		return OutcomeDenied
	case status == http.StatusTooManyRequests:
		return OutcomeRateLimited
	case status >= http.StatusInternalServerError:
		return OutcomeServerError
	case status >= http.StatusBadRequest:
		return OutcomeClientError
	default:
		return OutcomeOK
	}
}

// RecordCall counts a call in the metrics and queues it for the call
// history, written in batches by the worker: it never waits on the
// database. A full queue drops the call from the history (counted).
func (i *Instance) RecordCall(p CallParams) {
	scope := p.Scope
	if scope == "" {
		scope = scopeNone
	}
	CallsTotal.Inc(string(p.Outcome), scope)
	CallsDurationSeconds.Observe(p.Duration.Seconds(), scope)
	if p.NoHistory {
		return
	}
	if p.At.IsZero() {
		p.At = time.Now()
	}
	select {
	case i.calls <- p:
	default:
		CallsDroppedTotal.Inc()
	}
}

// Calls returns a page of the calls of an integration in place in a
// workspace, newest first, and their total.
func (i *Instance) Calls(ctx context.Context, workspace, id types.IDV7, limit, offset int32) ([]Call, int64, error) {
	if _, err := i.Get(ctx, workspace, id); err != nil {
		return nil, 0, err
	}
	rows, err := i.db.Read().GetRepository().SelectIntegrationCalls(ctx, &repository.SelectIntegrationCallsParams{
		Integration: id, RowLimit: limit, RowOffset: offset,
	})
	if err != nil {
		i.logger.Warn("failed to list integration calls", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	out := make([]Call, len(rows))
	var total int64
	for k, r := range rows {
		total = r.FullCount
		out[k] = Call{
			ID:        r.ID,
			Method:    r.Method,
			Route:     r.Route,
			Scope:     db.ToString(r.Scope),
			Status:    int(r.Status),
			Outcome:   Outcome(r.Outcome),
			Duration:  time.Duration(r.DurationMs) * time.Millisecond,
			CreatedAt: r.CreatedAt,
		}
		if r.TargetType.Valid {
			out[k].Target = &Target{Type: r.TargetType.String, ID: db.ToString(r.TargetID)}
		}
	}
	return out, total, nil
}

const (
	// callQueueSize is how many calls may wait to be written; past it,
	// calls are left out of the history (and counted).
	callQueueSize = 4096
	// callBatchSize is the most calls written at once.
	callBatchSize = 256
	// callFlushInterval is how often the calls waiting are written.
	callFlushInterval = time.Second
	// callWriteTimeout bounds the writing of a batch.
	callWriteTimeout = 10 * time.Second
	// scopeNone is the scope label of a route closed to integrations.
	scopeNone = "none"
)

// writeCalls runs until stop is closed: it writes the calls queued, in
// batches, at least every [callFlushInterval], and the ones left when it
// stops.
func (i *Instance) writeCalls(stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	ticker := time.NewTicker(callFlushInterval)
	defer ticker.Stop()
	batch := make([]CallParams, 0, callBatchSize)
	flush := func() {
		if len(batch) > 0 {
			i.insertCalls(batch)
			batch = batch[:0]
		}
	}
	for {
		select {
		case p := <-i.calls:
			batch = append(batch, p)
			if len(batch) >= callBatchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-stop:
			for {
				select {
				case p := <-i.calls:
					batch = append(batch, p)
					if len(batch) >= callBatchSize {
						flush()
					}
				default:
					flush()
					return
				}
			}
		}
	}
}

// insertCalls writes a batch of calls. Failures are logged: the calls
// happened, their history is best effort.
func (i *Instance) insertCalls(batch []CallParams) {
	ctx, cancel := context.WithTimeout(context.Background(), callWriteTimeout)
	defer cancel()
	n := len(batch)
	p := &repository.InsertIntegrationCallsParams{
		Integrations: make([]types.IDV7, n),
		Workspaces:   make([]types.IDV7, n),
		Methods:      make([]string, n),
		Routes:       make([]string, n),
		Scopes:       make([]string, n),
		Statuses:     make([]int32, n),
		Outcomes:     make([]string, n),
		TargetTypes:  make([]string, n),
		TargetIds:    make([]string, n),
		DurationsMs:  make([]int32, n),
		CreatedAts:   make([]time.Time, n),
	}
	for k, c := range batch {
		p.Integrations[k] = c.Access.Integration
		p.Workspaces[k] = c.Access.Workspace
		p.Methods[k] = c.Method
		p.Routes[k] = c.Route
		p.Scopes[k] = c.Scope
		p.Statuses[k] = int32(min(max(c.Status, 0), 999))
		p.Outcomes[k] = string(c.Outcome)
		if c.Target != nil {
			p.TargetTypes[k], p.TargetIds[k] = c.Target.Type, c.Target.ID
		}
		p.DurationsMs[k] = int32(min(c.Duration.Milliseconds(), int64(1<<31-1)))
		p.CreatedAts[k] = c.At
	}
	if err := i.db.Write().GetRepository().InsertIntegrationCalls(ctx, p); err != nil {
		i.logger.Warn("failed to record integration calls", zap.Int("count", n), zap.Error(err))
	}
}

// deleteOldCalls deletes the calls older than the retention.
func (i *Instance) deleteOldCalls(ctx context.Context) error {
	days, err := i.settings.GetUint16(ctx, SettingsCategory, SettingsCallsRetentionDays)
	if err != nil {
		return err
	}
	if days == 0 {
		return nil
	}
	n, err := i.db.Write().GetRepository().DeleteIntegrationCallsBefore(
		ctx,
		time.Now().Add(-time.Duration(days)*24*time.Hour),
	)
	if err != nil {
		return db.Error(err)
	}
	if n > 0 {
		i.logger.Debug("deleted old integration calls", zap.Int64("count", n))
	}
	return nil
}
