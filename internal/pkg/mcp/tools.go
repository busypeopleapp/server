package mcp

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/viaapp"
)

// ToolError is a tool call that failed in a way the app should hear about:
// its message is sent back as the tool's error result, in English.
type ToolError struct {
	// Outcome is [oauth.OutcomeDenied] for what the user may not do,
	// [oauth.OutcomeError] otherwise.
	Outcome string
	Message string
}

// Error returns the message.
func (e *ToolError) Error() string {
	return e.Message
}

// Denied is a tool call refused for the user: something they may not see
// or change.
func Denied(format string, args ...any) *ToolError {
	return &ToolError{Outcome: oauth.OutcomeDenied, Message: fmt.Sprintf(format, args...)}
}

// Invalid is a tool call with arguments the tool cannot use, or about
// something that does not exist.
func Invalid(format string, args ...any) *ToolError {
	return &ToolError{Outcome: oauth.OutcomeError, Message: fmt.Sprintf(format, args...)}
}

// toolSpec declares a tool.
type toolSpec struct {
	name        string
	title       string
	description string
	// write tells the tool changes things: it needs mcp:write, and is not
	// listed for a grant without it.
	write bool
	// destructive tells a write may remove or overwrite something.
	destructive bool
	// readingState tells a write only changes the caller's reading state
	// (what they read): it still runs in a read_only workspace.
	readingState bool
	// openWorld tells it may reach people outside the workspace.
	openWorld bool
}

// toolFunc runs a tool for a caller. It returns what the call acted on,
// for the history, when it acted on one thing.
type toolFunc[In, Out any] func(ctx context.Context, c *Caller, in In) (Out, *oauth.Target, error)

// addTool adds a tool to the full server and, unless it writes, to the
// read-only one, wrapped to check the scope and the rate limit, and to
// record the call. Its output schema accepts unknown fields
// ([openOutputSchema]), its input schema refuses them.
func addTool[In, Out any](h *Handler, full, read *sdk.Server, spec toolSpec, run toolFunc[In, Out]) {
	t := &sdk.Tool{
		Name:        spec.name,
		Title:       spec.title,
		Description: spec.description,
		Annotations: &sdk.ToolAnnotations{
			Title:           spec.title,
			ReadOnlyHint:    !spec.write,
			DestructiveHint: new(spec.destructive),
			IdempotentHint:  !spec.write,
			OpenWorldHint:   new(spec.openWorld),
		},
	}
	// On an error, the SDK infers the schema again below, and reports it.
	if schema, err := jsonschema.For[Out](nil); err == nil {
		openOutputSchema(schema)
		t.OutputSchema = schema
	}
	handler := func(ctx context.Context, _ *sdk.CallToolRequest, in In) (*sdk.CallToolResult, Out, error) {
		var out Out
		c, ok := CallerFrom(ctx)
		if !ok {
			return nil, out, errNoCaller
		}
		start := time.Now()
		var target *oauth.Target
		err := h.allow(ctx, c, spec)
		if err == nil && spec.write {
			ctx, err = h.withApp(ctx, c)
		}
		if err == nil {
			out, target, err = run(ctx, c, in)
		}
		return nil, out, h.record(ctx, c, spec.name, start, target, err)
	}
	h.tools[spec.name] = struct{}{}
	sdk.AddTool(full, t, handler)
	if !spec.write {
		sdk.AddTool(read, t, handler)
	}
}

// openOutputSchema makes a schema inferred from a Go type accept unknown
// fields, at every depth: clients keep the tool list for long, and would
// refuse the answers of a server that gained an output field since. The
// schema of a map's values, in additionalProperties too, is kept.
func openOutputSchema(s *jsonschema.Schema) {
	if s == nil {
		return
	}
	// The false schema, which refuses any value, is written {not: {}}.
	if s.AdditionalProperties != nil && s.AdditionalProperties.Not != nil {
		s.AdditionalProperties = nil
	}
	openOutputSchema(s.AdditionalProperties)
	openOutputSchema(s.Items)
	for _, p := range s.Properties {
		openOutputSchema(p)
	}
}

// withApp marks what a tool writes as written with the caller's app
// (package viaapp).
func (h *Handler) withApp(ctx context.Context, c *Caller) (context.Context, error) {
	client, err := h.oauth.ClientByID(ctx, c.Access.Grant.Client)
	if err != nil {
		return ctx, fmt.Errorf("failed to read the app's client: %w", err)
	}
	return viaapp.WithMark(ctx, h.marks.Mark(client.ID, client.Name, client.LogoHash)), nil
}

// allow checks a caller may call a tool now: with mcp:write for a tool
// that writes, in a workspace that is not read-only for one that changes
// more than the caller's reading state, and within the calls per minute of its grant.
func (h *Handler) allow(ctx context.Context, c *Caller, spec toolSpec) error {
	if spec.write && !c.CanWrite() {
		return Denied("this app was approved for reading only: reconnect it with write access to use %s", spec.name)
	}
	if spec.write && !spec.readingState && c.Workspace.State() == repository.WorkspaceStateReadOnly {
		return Denied("the workspace is read-only: %s cannot change it", spec.name)
	}
	limit, err := h.settings.GetUint16(ctx, SettingsCategory, SettingsCallsPerMinute)
	if err != nil {
		return fmt.Errorf("failed to read the calls per minute: %w", err)
	}
	minute := time.Now().Unix() / 60
	key := "mcp:calls:" + c.Access.Grant.ID.String() + ":" + strconv.FormatInt(minute, 10)
	if h.cache.Incr(ctx, key, 2*time.Minute) > int64(limit) {
		return &ToolError{
			Outcome: oauth.OutcomeRateLimited,
			Message: fmt.Sprintf("too many calls: at most %d a minute, try again in a minute", limit),
		}
	}
	return nil
}

// record records a tool call (never its arguments nor results), counts
// and logs it, and returns the error to send back to the app: a
// [ToolError]'s message, or a generic one for anything unexpected.
func (h *Handler) record(
	ctx context.Context,
	c *Caller,
	tool string,
	start time.Time,
	target *oauth.Target,
	err error,
) error {
	d := time.Since(start)
	outcome, public, unexpected := oauth.OutcomeOK, error(nil), false
	var te *ToolError
	switch {
	case err == nil:
	case errors.As(err, &te):
		outcome, public = te.Outcome, te
	case errors.Is(err, context.DeadlineExceeded):
		outcome, public, unexpected = oauth.OutcomeError, errTimeout, true
	default:
		outcome, public, unexpected = oauth.OutcomeError, errInternal, true
	}
	var msg string
	if public != nil {
		msg = public.Error()
	}
	// The call happened: record it even if the request was canceled.
	h.oauth.RecordCall(context.WithoutCancel(ctx), oauth.CallParams{
		Access: c.Access, Tool: tool, Outcome: outcome, ErrorMsg: msg, Target: target, Duration: d,
	})
	label := h.toolLabel(tool)
	ToolsCallsTotal.Inc(label, outcome)
	ToolsDurationSeconds.Observe(d.Seconds(), label)
	fields := []zap.Field{
		zap.String("tool", tool), zap.String("outcome", outcome), zap.Duration("duration", d),
		zap.String("grant", c.Access.Grant.ID.String()), zap.String("user", c.User.ID().String()),
		zap.String("workspace", c.Workspace.ID().String()),
	}
	if unexpected {
		h.logger.Error("mcp tool call failed", append(fields, zap.Error(err))...)
	} else {
		h.logger.Debug("mcp tool call", fields...)
	}
	return public
}

// toolLabel is the metrics label of a tool: its name for a tool the
// server registered, [OtherTool] for anything else, so that a name an app
// sends cannot add series.
func (h *Handler) toolLabel(tool string) string {
	if _, ok := h.tools[tool]; ok {
		return tool
	}
	return OtherTool
}

var (
	// errNoCaller is a tool called without an authenticated caller, which
	// ServeHTTP always sets.
	errNoCaller = errors.New("no authenticated caller")
	errTimeout  = errors.New("the call took too long and was stopped")
	errInternal = errors.New("internal error: the call failed on the server")
)
