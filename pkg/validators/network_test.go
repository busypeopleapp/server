package validators_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"busypeople.tech/server/pkg/validators"
)

func TestIsIPOrResolvableHost(t *testing.T) {
	failedContext, cancel := context.WithCancel(t.Context())
	cancel()
	tests := []struct {
		name    string
		ctx     context.Context
		value   any
		wantErr string
	}{
		{
			name:  "valid IPv4",
			ctx:   t.Context(),
			value: "192.168.3.6",
		},
		{
			name:  "valid IPv6 full",
			ctx:   t.Context(),
			value: "2001:0db8:85a3:0000:0000:8a2e:0370:7334",
		},
		{
			name:  "valid IPv6 compressed",
			ctx:   t.Context(),
			value: "2001:db8:85a3::8a2e:370:7334",
		},
		{
			name:  "valid IPv6 bracketed",
			ctx:   t.Context(),
			value: "[::1]",
		},
		{
			name:  "valid hostname",
			ctx:   t.Context(),
			value: "www.google.com",
		},
		{
			name:    "invalid ipv4",
			ctx:     t.Context(),
			value:   "192.168.",
			wantErr: "failed to lookup",
		},
		{
			name:    "invalid ipv6",
			ctx:     t.Context(),
			value:   "2001:1",
			wantErr: "failed to lookup",
		},
		{
			name:    "invalid hostname",
			ctx:     t.Context(),
			value:   "fdsfsdfdshdjsghdsgfkgfkfg.com",
			wantErr: "failed to lookup",
		},
		{
			name:    "not a string",
			ctx:     t.Context(),
			value:   5,
			wantErr: "not string but a int",
		},
		{
			name:    "not a string",
			ctx:     t.Context(),
			value:   5,
			wantErr: "not string but a int",
		},
		{
			name:    "context canceled",
			ctx:     failedContext,
			value:   "www.google.com",
			wantErr: "failed to lookup: lookup www.google.com: operation was canceled",
		},
		{
			name:    "no A",
			ctx:     t.Context(),
			value:   "_dmarc.gmail.com",
			wantErr: "no such host",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validators.IsIPOrResolvableHost(tt.ctx, tt.value)
			if tt.wantErr != "" {
				require.Error(t, err)
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}
