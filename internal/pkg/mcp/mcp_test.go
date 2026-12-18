package mcp_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/oauth"
)

func Test_Resource(t *testing.T) {
	r, err := oauth.Resource(mcp.Resource)
	require.NoError(t, err)
	assert.Equal(t, mcp.Path, r.Path)
	assert.Equal(t, []oauth.Scope{mcp.ScopeRead, mcp.ScopeWrite, mcp.ScopeInvite}, r.Scopes)
	assert.Equal(t, []oauth.Scope{mcp.ScopeRead}, r.Normalize([]oauth.Scope{mcp.ScopeInvite}),
		"inviting people needs writing")
	assert.Equal(t, mcp.ScopeRead, r.BaseScope())
	assert.Equal(t, mcp.PlanFeature, r.Feature)
	assert.Equal(t, mcp.WorkspaceEnabled, r.Setting)
}
