// Package chats holds direct chats, groups, channels and topics, their
// members and messages. See README.md.
package chats

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/metrics"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Module is the fx module for chats.
var Module = fx.Module("chats",
	fx.Provide(fx.Annotate(
		newWithHooks,
		fx.From(
			new(*settings.Instance),
			new(*workspacesettings.Instance),
			new(*workspaces.Instance),
			new(*broker.Instance),
			new(*realtime.Instance),
			new(*adminlogs.Instance),
			new(*plans.Instance),
			new(*files.Instance),
			new(*projects.Instance),
			new(*mailing.Instance),
			new(*users.Instance),
			new(*workhours.Instance),
			new(*integrationevents.Instance),
			new(*callnodes.Instance),
			new(*integrations.Directory),
			new(*notifications.Instance),
			new(*documents.Instance),
		),
	)),
	fx.Invoke(func(*Instance) {}),
)

// Instance is the chats handler.
type Instance struct {
	workHours         WorkHours
	callNodes         CallNodes
	callBots          CallBots
	notifications     Notifications
	documents         Documents
	adminLogs         AdminLogs
	integrations      IntegrationEvents
	broker            Broker
	db                db.Handler
	files             Files
	logger            *zap.Logger
	mailing           Mailing
	projects          Projects
	plans             Plans
	realtime          Realtime
	settings          Settings
	users             Users
	workspaceSettings WorkspaceSettings
	workspaces        Workspaces

	// eventLocator finds the events that actions open; nil until set.
	eventLocator atomic.Pointer[EventLocator]

	runningCtx    context.Context
	runningCancel context.CancelCauseFunc

	// typing throttles typing frames by user and chat.
	typingMtx sync.Mutex
	typing    map[typingKey]time.Time
	// messageCounts caches each workspace's message count for the quota.
	messageCountsMtx sync.Mutex
	messageCounts    map[types.IDV7]messageCount
}

// New creates the chats handler. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(
	s Settings,
	ws WorkspaceSettings,
	w Workspaces,
	b Broker,
	rt Realtime,
	al AdminLogs,
	q Plans,
	f Files,
	pr Projects,
	ml Mailing,
	us Users,
	wh WorkHours,
	ie IntegrationEvents,
	cn CallNodes,
	cb CallBots,
	nt Notifications,
	dc Documents,
	handler db.Handler,
	logger *zap.Logger,
) *Instance {
	ctx, cancel := context.WithCancelCause(context.Background())
	return &Instance{
		mailing:           ml,
		users:             us,
		workHours:         wh,
		callNodes:         cn,
		callBots:          cb,
		notifications:     nt,
		documents:         dc,
		files:             f,
		projects:          pr,
		plans:             q,
		typing:            map[typingKey]time.Time{},
		messageCounts:     map[types.IDV7]messageCount{},
		adminLogs:         al,
		integrations:      ie,
		broker:            b,
		db:                handler,
		logger:            log.ComponentLogger(logger, "chats"),
		realtime:          rt,
		settings:          s,
		workspaceSettings: ws,
		workspaces:        w,
		runningCtx:        ctx,
		runningCancel:     cancel,
	}
}

// Start registers the event delivery, topic sync, identity, workspace
// membership and typing handlers and starts the partitions, email and call jobs.
func (i *Instance) Start() error {
	if err := i.broker.RegisterHandler(handlerChatEvent, broker.ChannelChat, messages.TypeChatEvent,
		i.deliverEvent); err != nil {
		return err
	}
	if err := i.registerTopicHandlers(); err != nil {
		return err
	}
	if err := i.registerPrivateHandlers(); err != nil {
		return err
	}
	if err := i.registerWorkspaceHandlers(); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerCallDeviceLeft, broker.ChannelNormal, messages.TypeCallDeviceLeft,
		i.HandleCallDeviceLeft); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerCallQuotaReached, broker.ChannelNormal, messages.TypeCallQuotaReached,
		i.HandleCallQuotaReached); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerCallNodeLost, broker.ChannelNormal, messages.TypeCallNodeLost,
		i.HandleCallNodeLost); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerCallBotState, broker.ChannelNormal, messages.TypeCallBotState,
		i.HandleCallBotState); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerCallAudioRefused, broker.ChannelNormal, messages.TypeCallAudioRefused,
		i.HandleCallAudioRefused); err != nil {
		return err
	}
	i.notifications.RegisterDescriber(NotificationBotNotJoined, i.DescribeBotNotJoined)
	i.realtime.HandleClientFrames(realtime.FrameTyping, i.handleTyping)
	i.realtime.SetWatchChecker(i.CheckWatch)
	go i.runPartitionsJob()
	go i.runEmailsJob()
	go i.runCallsJob()
	go i.runCallBotsJob()
	go i.runFormsJob()
	return nil
}

// Stop stops the background work.
func (i *Instance) Stop() {
	i.runningCancel(errors.New("chats are stopping"))
	i.broker.UnregisterHandler(handlerChatEvent, broker.ChannelChat, messages.TypeChatEvent)
	i.realtime.RemoveClientFrames(realtime.FrameTyping)
	i.realtime.SetWatchChecker(nil)
	i.unregisterTopicHandlers()
	i.unregisterPrivateHandlers()
	i.unregisterWorkspaceHandlers()
	i.broker.UnregisterHandler(handlerCallDeviceLeft, broker.ChannelNormal, messages.TypeCallDeviceLeft)
	i.broker.UnregisterHandler(handlerCallQuotaReached, broker.ChannelNormal, messages.TypeCallQuotaReached)
	i.broker.UnregisterHandler(handlerCallNodeLost, broker.ChannelNormal, messages.TypeCallNodeLost)
	i.broker.UnregisterHandler(handlerCallBotState, broker.ChannelNormal, messages.TypeCallBotState)
	i.broker.UnregisterHandler(handlerCallAudioRefused, broker.ChannelNormal, messages.TypeCallAudioRefused)
}

// newWithHooks builds the instance and registers its hooks. Bridged
// (fx.From) params come first so the annotation maps them positionally.
func newWithHooks(
	s Settings,
	ws WorkspaceSettings,
	w Workspaces,
	b Broker,
	rt Realtime,
	al AdminLogs,
	q Plans,
	f Files,
	pr Projects,
	ml Mailing,
	us Users,
	wh WorkHours,
	ie IntegrationEvents,
	cn CallNodes,
	cb CallBots,
	nt Notifications,
	dc Documents,
	lc fx.Lifecycle,
	handler db.Handler,
	logger *zap.Logger,
) *Instance {
	i := New(s, ws, w, b, rt, al, q, f, pr, ml, us, wh, ie, cn, cb, nt, dc, handler, logger)
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			if n, err := i.RestartStuckGroups(ctx); err != nil {
				i.logger.Error("failed to restart stuck MLS groups", zap.Error(err))
			} else if n > 0 {
				i.logger.Info("restarted stuck MLS groups of private chats", zap.Int("chats", n))
			}
			if err := i.Start(); err != nil {
				return err
			}
			i.startMetrics()
			return nil
		},
		OnStop: func(context.Context) error {
			i.Stop()
			return nil
		},
	})
	return i
}

// startMetrics sets how the gauges of the chats are read.
func (i *Instance) startMetrics() {
	active := metrics.NewCache("the ongoing calls", i.logger, func(ctx context.Context) (int64, error) {
		return i.db.Read().GetRepository().CountOngoingChatCalls(ctx)
	})
	CallsActive.Use(func() float64 { return float64(active.Get()) })
}
