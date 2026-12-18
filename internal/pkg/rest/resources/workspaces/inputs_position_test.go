package workspaces_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/pkg/types"
)

func Test_PositionInputs_Max(t *testing.T) {
	long, fits := strings.Repeat("é", 101), strings.Repeat("é", 100)
	require.Error(t, rest.Validator.Var(new(long), "omitempty,max=100"))
	require.NoError(t, rest.Validator.Var(new(fits), "omitempty,max=100"))
	require.Error(t, rest.Validator.StructPartial(
		workspaces.PatchMyMemberInput{Position: types.Patch[string]{Set: true, Value: new(long)}}, "Position"))
	require.NoError(t, rest.Validator.StructPartial(
		workspaces.PatchMyMemberInput{Position: types.Patch[string]{Set: true, Value: new(fits)}}, "Position"))
	require.NoError(t, rest.Validator.StructPartial(workspaces.PatchMyMemberInput{}, "Position"), "left out")
	require.NoError(t, rest.Validator.StructPartial(
		workspaces.PatchMyMemberInput{Position: types.Patch[string]{Set: true}}, "Position"), "null")
}
