// Package validators holds common validators
package validators

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
)

// IsIPOrResolvableHost validates that the given string is either a valid IP address.
func IsIPOrResolvableHost(ctx context.Context, value any) error {
	host, ok := value.(string)
	if !ok {
		return fmt.Errorf("invalid hostname: not string but a %T", value)
	}

	// Try direct IP parse first (covers plain IPv4/IPv6)
	if ip := net.ParseIP(host); ip != nil {
		return nil
	}

	// If host is bracketed IPv6 literal like [::1], strip brackets and re-check IP
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	}
	if ip := net.ParseIP(host); ip != nil {
		return nil
	}

	// Perform DNS resolution using the provided context (respect timeouts/cancellation)
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return fmt.Errorf("failed to lookup: %w", err)
	}
	if len(ips) == 0 {
		return errors.New("invalid hostname: does not resolve")
	}
	return nil
}
