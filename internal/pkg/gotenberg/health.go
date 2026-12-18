package gotenberg

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/health"
)

// CheckHealth asks the Gotenberg service for its health. PDF conversion is
// optional, so it is yellow at worst, when the service does not answer or
// says it is unhealthy; green when it is disabled.
func (i *Instance) CheckHealth(ctx context.Context) health.Result {
	base := i.serviceURL(ctx)
	if base == "" {
		return health.Green(map[string]any{"enabled": false})
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/health", nil)
	if err != nil {
		return unhealthy("the Gotenberg URL is invalid", err.Error())
	}
	resp, err := i.client.Do(req)
	if err != nil {
		return unhealthy("Gotenberg does not answer: PDF exports fail", err.Error())
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return unhealthy("Gotenberg is unhealthy: PDF exports fail", fmt.Sprintf("status %d", resp.StatusCode))
	}
	return health.Green(nil)
}

// unhealthy is a yellow result, with the error behind it.
func unhealthy(message, cause string) health.Result {
	return health.Yellow(message, map[string]any{"error": cause})
}

// newHealthCheck registers the Gotenberg service's health check.
func newHealthCheck(i *Instance) health.Check {
	return health.Check{Name: "gotenberg", Func: i.CheckHealth}
}
