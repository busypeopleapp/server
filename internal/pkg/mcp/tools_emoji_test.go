package mcp_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/customemoji"
	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_ListEmoji(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	m.emoji.On("List", mock.Anything, testhelpers.GetTestWorkspace(t).ID()).Return([]customemoji.Emoji{
		{ID: types.NewIDV7Random(), Shortcode: "party", File: types.NewIDV7Random()},
		{ID: types.NewIDV7Random(), Shortcode: "wave", File: types.NewIDV7Random()},
	}, nil).Once()

	var out mcp.ListEmojiOutput
	res := call(t, h, "list_emoji", map[string]any{}, &out)

	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, []mcp.EmojiRef{{Shortcode: "party"}, {Shortcode: "wave"}}, out.Emoji)
}
