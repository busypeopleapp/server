package mcp

import (
	"context"
	"fmt"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"busypeople.tech/server/internal/pkg/oauth"
)

// ListEmojiInput lists the custom emoji of the workspace.
type ListEmojiInput struct{}

// ListEmojiOutput is the custom emoji of the workspace.
type ListEmojiOutput struct {
	Emoji []EmojiRef `json:"emoji"`
}

// EmojiRef is a custom emoji of the workspace.
type EmojiRef struct {
	Shortcode string `json:"shortcode" jsonschema:"the emoji's shortcode, written :shortcode:"`
}

// registerEmojiTools adds the tool listing the workspace's custom emoji.
func (h *Handler) registerEmojiTools(full, read *sdk.Server) {
	addTool(h, full, read, toolSpec{
		name:  "list_emoji",
		title: "List custom emoji",
		description: "Lists the custom emoji of the workspace, by shortcode. Members write them :shortcode: in " +
			"messages and comments, next to Unicode emoji.",
	}, h.listEmoji)
}

func (h *Handler) listEmoji(ctx context.Context, c *Caller, _ ListEmojiInput) (ListEmojiOutput, *oauth.Target, error) {
	list, err := h.emoji.List(ctx, c.Workspace.ID())
	if err != nil {
		return ListEmojiOutput{}, nil, fmt.Errorf("failed to list the emoji: %w", err)
	}
	out := ListEmojiOutput{Emoji: make([]EmojiRef, 0, len(list))}
	for _, e := range list {
		out.Emoji = append(out.Emoji, EmojiRef{Shortcode: e.Shortcode})
	}
	return out, nil, nil
}
