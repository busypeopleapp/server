package settings_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/settings"
)

func Test_Key_Valid(t *testing.T) {
	tests := []struct {
		name    string
		val     string
		wantErr string
	}{
		{
			name: "happy path 1",
			val:  "hello",
		},
		{
			name: "happy path 2",
			val:  "hey",
		},
		{
			name: "happy path 3",
			val:  "hello.world",
		},
		{
			name: "happy path 4",
			val:  "hello.world.blah",
		},
		{
			name: "happy path 5",
			val:  "hello.world.blah_blah",
		},
		{
			name:    "empty",
			val:     "",
			wantErr: "empty key",
		},
		{
			name:    "empty 2",
			val:     "  \t ",
			wantErr: "empty key",
		},
		{
			name:    "spaces",
			val:     " test.lol ",
			wantErr: "name must only contain a-z 0-9 underscore and dots",
		},
		{
			name:    "consecutive dots",
			val:     "test.lol..blah",
			wantErr: "name cannot contain consecutive dots",
		},
		{
			name:    "invalid characters",
			val:     "test.lol.$",
			wantErr: "name must only contain a-z 0-9 underscore and dots",
		},
		{
			name:    "dashes",
			val:     "test.lol.5-blah",
			wantErr: "name must only contain a-z 0-9 underscore and dots",
		},
		{
			name:    "too long",
			val:     "123456789012345678901234567890123456789012345678901234567890123456789012345678901234567890123456789012345678901234567890123456789012345678901234567890123456789012345678901234567890123456789012345678901234567890123456789012345678901234567890123456789012345678901234567890123456789012345678901234567890",
			wantErr: "key must be at most 255 characters",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := settings.Key(tt.val).Valid()
			if tt.wantErr != "" {
				require.Error(t, err, "expected an error")
				require.ErrorIs(t, err, settings.ErrInvalidKey, "expected an ErrInvalidKey error")
				require.ErrorContains(t, err, tt.wantErr, "expected the valid error message")
				return
			}
			require.NoError(t, err, "expected no error")
		})
	}
}
