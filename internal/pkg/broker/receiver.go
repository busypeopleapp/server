package broker

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
)

// MessageHandler is the interface of messages handler.
type MessageHandler func(ctx context.Context, tx pgx.Tx, envelope *messages.Envelope) error

type registeredHandler[T any] struct {
	handler MessageHandler
	name    string
}

func (b *Instance) createReceivers(ctx context.Context, only []Channel) error {
	channels := only
	if len(channels) == 0 {
		channels = ChannelValues()
	}
	for _, channel := range channels {
		ch, err := b.driver.MakeReceiver(ctx, channel)
		if err != nil {
			return fmt.Errorf("failed to create receiver for channel %s: %w", channel, err)
		}
		go func(ch chan Incoming) {
			for {
				select {
				case <-b.runningCtx.Done():
					return
				case msg := <-ch:
					go b.HandleMessage(channel, msg)
				}
			}
		}(ch)
	}
	return nil
}

// RegisterHandler registers a handler for a specific message type.
func (b *Instance) RegisterHandler(
	name string,
	channel Channel,
	msgType messages.Type,
	handler MessageHandler,
) error {
	b.handlersMtx.Lock()
	defer b.handlersMtx.Unlock()
	if _, ok := b.handlers[channel]; !ok {
		b.handlers[channel] = make(map[messages.Type][]*registeredHandler[any])
	}
	list := b.handlers[channel][msgType]
	for _, h := range list {
		if h.name == name {
			return fmt.Errorf("handler %s for message type %s on channel %s already registered", name, msgType, channel)
		}
	}
	b.handlers[channel][msgType] = append(b.handlers[channel][msgType], &registeredHandler[any]{
		handler: handler,
		name:    name,
	})
	return nil
}

// UnregisterHandler unregisters an handler.
func (b *Instance) UnregisterHandler(name string, channel Channel, msgType messages.Type) {
	b.handlersMtx.Lock()
	defer b.handlersMtx.Unlock()

	if _, ok := b.handlers[channel]; !ok {
		return
	}
	if _, ok := b.handlers[channel][msgType]; !ok {
		return
	}

	oldList := b.handlers[channel][msgType]
	newList := make([]*registeredHandler[any], 0, len(oldList))
	for _, h := range oldList {
		if h.name != name {
			newList = append(newList, h)
		}
	}
	b.handlers[channel][msgType] = newList
}

// UnregisterHandlers unregisters all handlers.
func (b *Instance) UnregisterHandlers() {
	b.handlersMtx.Lock()
	defer b.handlersMtx.Unlock()
	b.handlers = make(map[Channel]map[messages.Type][]*registeredHandler[any])
}

// HandleMessage processes an incoming message by invoking the registered
// handlers for the message type.
func (b *Instance) HandleMessage(channel Channel, msg Incoming) {
	b.handlersMtx.RLock()
	if _, ok := b.handlers[channel]; !ok {
		reject(channel, msg)
		b.handlersMtx.RUnlock()
		return
	}
	handlers := make([]*registeredHandler[any], len(b.handlers[channel][msg.Envelope().Type]))
	copy(handlers, b.handlers[channel][msg.Envelope().Type])
	b.handlersMtx.RUnlock()

	if len(handlers) == 0 {
		reject(channel, msg)
		return
	}
	start := time.Now()
	msgType := string(msg.Envelope().Type)
	done := func(result string) {
		MessagesHandledTotal.Inc(channel.String(), msgType, result)
		MessagesHandlerDurationSeconds.Since(start, channel.String(), msgType)
	}
	tx, errBegin := b.db.Write().GetConn().Begin(b.runningCtx)
	if errBegin != nil {
		done("error")
		b.logger.Error(
			"failed to begin transaction for message handling",
			zap.Error(errBegin),
		)
		reject(channel, msg)
		return
	}

	ok := true
	for _, h := range handlers {
		if err := h.handler(b.runningCtx, tx, msg.Envelope()); err != nil {
			b.logger.Error(
				"handler failed",
				zap.Error(err),
				zap.String("message_type", string(msg.Envelope().Type)),
				zap.String("handler", h.name),
			)
			ok = false
			break
		}
	}
	if ok {
		if err := tx.Commit(b.runningCtx); err != nil {
			b.logger.Error(
				"failed to commit transaction after message handling",
				zap.Error(err),
			)
			done("error")
			reject(channel, msg)
			return
		}
		done("ok")
		msg.Ack()
		return
	}
	done("error")
	if err := tx.Rollback(b.runningCtx); err != nil {
		b.logger.Error(
			"failed to rollback transaction after message handling",
			zap.Error(err),
		)
	}
	reject(channel, msg)
}

// reject gives back a message that could not be handled. It is requeued,
// except on routed channels: their queue belongs to this instance only, so
// a requeued message would loop on it forever, and their delivery is at
// most once (clients catch up from the database), so it is dropped.
func reject(channel Channel, msg Incoming) {
	if channel.GetType() == ChannelTypeRouted {
		msg.Ack()
		return
	}
	msg.Nack()
}
