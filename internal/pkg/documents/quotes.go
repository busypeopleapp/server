package documents

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ContentPrivateMessage is a quote of a message of a private chat, or a
// quote naming a private chat: private chats are end-to-end encrypted, and
// documents never quote them (`Value` is the quoted message).
const ContentPrivateMessage ContentProblem = "private_message"

// quote is a message quote of a version, where it is.
type quote struct {
	block   int
	path    string
	chat    types.IDV7
	message types.IDV7
}

// refusePrivateQuotes refuses blocks quoting a message of a private chat:
// a [*ContentError] of [ContentPrivateMessage] at the first such quote.
func (i *Instance) refusePrivateQuotes(ctx context.Context, q repository.TXQuerier, blocks []NewBlock) error {
	quotes := collectQuotes(blocks)
	if len(quotes) == 0 {
		return nil
	}
	var params repository.SelectPrivateQuoteTargetsParams
	for _, qt := range quotes {
		params.Chats = append(params.Chats, qt.chat)
		params.Messages = append(params.Messages, qt.message)
	}
	private, err := q.SelectPrivateQuoteTargets(ctx, &params)
	if err != nil {
		i.logger.Warn("failed to check quoted messages", zap.Error(err))
		return db.Error(err)
	}
	for _, qt := range quotes {
		if slices.Contains(private, qt.chat) || slices.Contains(private, qt.message) {
			return &ContentError{
				Problem: ContentPrivateMessage, Block: qt.block, Path: qt.path, Value: qt.message.String(),
			}
		}
	}
	return nil
}

// collectQuotes returns the message quotes of blocks, at any depth.
func collectQuotes(blocks []NewBlock) []quote {
	var out []quote
	for idx, b := range blocks {
		if !bytes.Contains(b.Content, []byte(nodeMessageQuote)) {
			continue
		}
		node, err := decodeNode(b.Content)
		if err != nil {
			continue
		}
		out = walkQuotes(node, idx, blockPath(idx), out)
	}
	return out
}

// walkQuotes adds the quotes of a node and of the nodes it holds.
func walkQuotes(node map[string]any, block int, path string, out []quote) []quote {
	if typ, _ := node["type"].(string); typ == nodeMessageQuote {
		attrs, _ := node["attrs"].(map[string]any)
		chat, _ := attrs["chat"].(string)
		message, _ := attrs["message"].(string)
		chatID, errChat := types.NewIDV7(chat)
		messageID, errMessage := types.NewIDV7(message)
		if errChat == nil && errMessage == nil {
			out = append(out, quote{block: block, path: path, chat: chatID, message: messageID})
		}
	}
	children, _ := node["content"].([]any)
	for idx, raw := range children {
		if child, ok := raw.(map[string]any); ok {
			out = walkQuotes(child, block, fmt.Sprintf("%s.content[%d]", path, idx), out)
		}
	}
	return out
}
