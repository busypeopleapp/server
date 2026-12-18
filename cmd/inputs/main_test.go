package main_test

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	inputs "busypeople.tech/server/cmd/inputs"
)

var update = flag.Bool("update", false, "update golden files")

func TestGenerate(t *testing.T) {
	cases := []struct {
		name        string
		wantErr     bool
		errContains string
	}{
		{name: "simple_auth_only"},
		{name: "wrapped_handler"},
		{name: "path_string"},
		{name: "path_IDV7"},
		{name: "query_types"},
		{name: "header_param"},
		{name: "transforms"},
		{name: "workspace_auth"},
		{name: "multiple_checkers"},
		{name: "pagination"},
		{name: "query_slices"},
		{name: "default_value"},
		{name: "error_no_auth", wantErr: true, errContains: "does not embed an auth type"},
		{name: "error_multi_auth", wantErr: true, errContains: "embeds multiple auth types"},
		{name: "error_field_shadow", wantErr: true, errContains: "shadows field from embedded type"},
		{name: "error_unsupported_type", wantErr: true, errContains: "unsupported type"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, err := filepath.Abs(filepath.Join("testdata", tc.name))
			require.NoError(t, err)

			inPath := filepath.Join(dir, "route.go")
			genPath := filepath.Join(dir, "route.gen.go")
			goldenPath := filepath.Join(dir, "route.gen.go.golden")

			t.Cleanup(func() {
				os.Remove(genPath)
			})

			err = inputs.Run(inPath)

			if tc.wantErr {
				require.Error(t, err)
				require.ErrorContains(t, err, tc.errContains)
				return
			}
			require.NoError(t, err)

			got, err := os.ReadFile(genPath)
			require.NoError(t, err, "generated file not found")

			if *update {
				err = os.WriteFile(goldenPath, got, 0o644)
				require.NoError(t, err)
				t.Logf("updated golden file: %s", goldenPath)
				return
			}

			golden, err := os.ReadFile(goldenPath)
			require.NoError(t, err, "golden file not found, run with -update to create")

			assert.Equal(t, string(golden), string(got))
		})
	}
}
