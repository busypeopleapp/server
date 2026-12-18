package chats

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

// TypingInterval is the shortest time between two typing frames of a user
// in a chat that are relayed; clients send one every few seconds while
// typing.
const TypingInterval = 2 * time.Second

// typingPurgeSize is the size of the throttle map above which stale
// entries are purged.
const typingPurgeSize = 10000

// typingKey is a user typing in a chat.
type typingKey struct {
	user, chat types.IDV7
}

// typingData is the data of a typing frame: who types, and in which thread.
type typingData struct {
	User   types.IDV7  `json:"user"`
	Thread *types.IDV7 `json:"thread,omitempty"`
}

// handleTyping relays a member's typing frame to the chat's other members,
// through Redis only: it is never stored.
func (i *Instance) handleTyping(ctx context.Context, user, workspace types.IDV7, f realtime.Frame) {
	if f.Chat == nil || !i.allowTyping(user, *f.Chat, time.Now()) {
		return
	}
	chat := *f.Chat
	var in struct {
		Thread *types.IDV7 `json:"thread"`
	}
	if len(f.Data) > 0 {
		_ = json.Unmarshal(f.Data, &in)
	}
	members, err := i.db.Read().GetRepository().SelectChatMemberIDs(ctx, &repository.SelectChatMemberIDsParams{
		Workspace: workspace,
		Chat:      chat,
	})
	if err != nil {
		i.logger.Warn("failed to load chat members for typing", zap.Error(err))
		return
	}
	if !slices.Contains(members, user) {
		return
	}
	others := slices.DeleteFunc(members, func(u types.IDV7) bool { return u == user })
	data, err := json.Marshal(typingData{User: user, Thread: in.Thread})
	if err != nil {
		return
	}
	if err = i.realtime.Relay(ctx, workspace, others, realtime.Frame{
		Type:      realtime.FrameTyping,
		Workspace: &workspace,
		Chat:      &chat,
		Data:      data,
	}); err != nil {
		i.logger.Warn("failed to relay typing", zap.Error(err))
	}
}

// allowTyping throttles typing frames to one per [TypingInterval] for a
// user in a chat.
func (i *Instance) allowTyping(user, chat types.IDV7, now time.Time) bool {
	i.typingMtx.Lock()
	defer i.typingMtx.Unlock()
	key := typingKey{user: user, chat: chat}
	if last, ok := i.typing[key]; ok && now.Sub(last) < TypingInterval {
		return false
	}
	i.typing[key] = now
	if len(i.typing) > typingPurgeSize {
		for k, at := range i.typing {
			if now.Sub(at) >= TypingInterval {
				delete(i.typing, k)
			}
		}
	}
	return true
}
