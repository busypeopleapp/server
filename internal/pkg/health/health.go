// Package health gathers the health checks of the modules, runs them
// together and reports the server's health, for the readiness route.
package health

import (
	"context"

	"go.uber.org/fx"
)

// Result is what a check found.
type Result struct {
	// Status is the check's health.
	Status Status
	// Message tells why the status is not green, in English, for operators.
	Message string
	// Details are the measures behind the status (latency, pool usage, ...),
	// for operators.
	Details map[string]any
}

// CheckFunc checks the health of a module. It must return once ctx is done.
type CheckFunc func(ctx context.Context) Result

// Check is a module's health check.
type Check struct {
	// Name identifies the check in reports and metrics: the module's name.
	Name string
	// Func runs the check.
	Func CheckFunc
}

// Register adds the check that the constructor builds to the server's health
// checks. The constructor is an fx constructor returning a [Check]:
//
//	var Module = fx.Module("db",
//		// ...
//		health.Register(newHealthCheck), // func(d *DB) health.Check
//	)
func Register(constructor any) fx.Option {
	return fx.Provide(fx.Annotate(constructor, fx.ResultTags(`group:"`+checksGroup+`"`)))
}

// Green is a green result.
func Green(details map[string]any) Result {
	return Result{Status: StatusGreen, Details: details}
}

// Yellow is a yellow result, with why.
func Yellow(message string, details map[string]any) Result {
	return Result{Status: StatusYellow, Message: message, Details: details}
}

// Red is a red result, with why.
func Red(message string, details map[string]any) Result {
	return Result{Status: StatusRed, Message: message, Details: details}
}

// checksGroup is the fx value group of the checks.
const checksGroup = "health_checks"
