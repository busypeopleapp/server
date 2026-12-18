package realtime

import (
	"context"
	"slices"

	"busypeople.tech/server/pkg/types"
)

// MaxWatchedChats is the number of chats a socket watches at once; watching
// one more drops the oldest.
const MaxWatchedChats = 5

// WatchChecker tells whether a user may watch a chat: nil when they may
// read it. It runs in the socket's read loop.
type WatchChecker func(ctx context.Context, user, workspace, chat types.IDV7) error

// watchKey is a watched chat.
type watchKey struct {
	workspace types.IDV7
	chat      types.IDV7
}

// SetWatchChecker sets who may watch a chat (chats sets it); without one,
// every chat.watch is refused.
func (i *Instance) SetWatchChecker(f WatchChecker) {
	i.watchCheckMtx.Lock()
	defer i.watchCheckMtx.Unlock()
	i.watchCheck = f
}

// Watchers returns the users with a local socket watching a chat.
func (i *Instance) Watchers(workspace, chat types.IDV7) []types.IDV7 {
	i.clientsMtx.RLock()
	defer i.clientsMtx.RUnlock()
	var out []types.IDV7
	for c := range i.byWatch[watchKey{workspace: workspace, chat: chat}] {
		if !slices.Contains(out, c.user) {
			out = append(out, c.user)
		}
	}
	return out
}

// SendToWatchers sends a frame to the local sockets of some users that
// watch a chat.
func (i *Instance) SendToWatchers(workspace, chat types.IDV7, users []types.IDV7, frame Frame) {
	k := watchKey{workspace: workspace, chat: chat}
	i.send(frame, func() []*client {
		var out []*client
		for c := range i.byWatch[k] {
			if slices.Contains(users, c.user) {
				out = append(out, c)
			}
		}
		return out
	})
}

// Unwatch stops the local sockets of some users (all of them when `users`
// is nil) from watching a chat: they joined it, or may no longer read it.
func (i *Instance) Unwatch(workspace, chat types.IDV7, users []types.IDV7) {
	k := watchKey{workspace: workspace, chat: chat}
	i.clientsMtx.Lock()
	defer i.clientsMtx.Unlock()
	for c := range i.byWatch[k] {
		if users == nil || slices.Contains(users, c.user) {
			i.dropWatch(c, k)
		}
	}
}

// handleWatchFrame starts or stops watching a chat for a socket. Watching
// needs the right to read the chat (not_allowed otherwise).
func (i *Instance) handleWatchFrame(c *client, f Frame) {
	if f.Workspace == nil || !c.inWorkspace(*f.Workspace) {
		i.replyError(c, "invalid_workspace")
		return
	}
	if f.Chat == nil {
		i.replyError(c, "invalid_chat")
		return
	}
	k := watchKey{workspace: *f.Workspace, chat: *f.Chat}
	if f.Type == FrameChatUnwatch {
		i.clientsMtx.Lock()
		i.dropWatch(c, k)
		i.clientsMtx.Unlock()
		return
	}
	i.watchCheckMtx.RLock()
	check := i.watchCheck
	i.watchCheckMtx.RUnlock()
	if check == nil || check(i.runningCtx, c.user, k.workspace, k.chat) != nil {
		i.replyError(c, "not_allowed")
		return
	}
	i.clientsMtx.Lock()
	defer i.clientsMtx.Unlock()
	if slices.Contains(c.watched, k) {
		return
	}
	if len(c.watched) >= MaxWatchedChats {
		i.dropWatch(c, c.watched[0])
	}
	c.watched = append(c.watched, k)
	set, ok := i.byWatch[k]
	if !ok {
		set = map[*client]struct{}{}
		i.byWatch[k] = set
	}
	set[c] = struct{}{}
}

// dropWatch stops a socket watching a chat; under clientsMtx.
func (i *Instance) dropWatch(c *client, k watchKey) {
	c.watched = slices.DeleteFunc(c.watched, func(w watchKey) bool { return w == k })
	removeWatcher(i.byWatch, k, c)
}

func removeWatcher(index map[watchKey]map[*client]struct{}, k watchKey, c *client) {
	set, ok := index[k]
	if !ok {
		return
	}
	delete(set, c)
	if len(set) == 0 {
		delete(index, k)
	}
}
