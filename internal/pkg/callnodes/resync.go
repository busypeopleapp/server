package callnodes

import (
	"context"
	"slices"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// joinGrace is how long a device that joined a call may take to reach the
// SFU.
const joinGrace = time.Minute

// The differences a comparison fixes, in the metrics.
const (
	differenceCallEnded    = "call_ended"
	differenceGuestRemoved = "guest_removed"
	differenceDeviceLeft   = "device_left"
	differenceBotLost      = "bot_lost"
)

// callDevice is a device in a call.
type callDevice struct {
	call, user types.IDV7
	device     string
	guest      bool
}

// resync compares the rooms of an SFU that connects with the calls placed on
// it, and answers with the calls that ended, the guests removed while it was
// away and the bots of its rooms. The devices and bots it lacks are compared
// again later ([connection.compareAgain]).
func (n *connection) resync(
	ctx context.Context,
	rooms []callcontrol.Room,
	answer *callcontrol.Welcome,
) error {
	ControlResyncsTotal.Inc()
	for _, r := range rooms {
		if err := n.open(ctx, callcontrol.RoomRef{Workspace: r.Workspace, Call: r.Call}); err != nil {
			return err
		}
	}
	// Taken before the reads: a guest who comes back meanwhile has a newer
	// token.
	now := time.Now()
	calls, err := n.calls(ctx, rooms)
	if err != nil {
		return err
	}
	answer.EndedCalls = endedCalls(rooms, calls)
	devices, err := n.devices(ctx)
	if err != nil {
		return err
	}
	answer.RemovedDevices = removedGuests(rooms, calls, devices, now)
	bots, err := n.bots(ctx, nil)
	if err != nil {
		return err
	}
	open := make([]types.IDV7, len(rooms))
	for j, r := range rooms {
		open[j] = r.Call
	}
	if answer.Bots, err = n.botChanges(ctx, open, bots); err != nil {
		return err
	}
	n.noteMissing(missingFrom(rooms, devices), missingBots(rooms, bots))
	return nil
}

// compareAgain makes the devices that an SFU lacks for the second time in a
// row leave their call, says the bots it lacks so disconnected, and looks
// again later while it lacks some.
func (n *connection) compareAgain(ctx context.Context, answer callcontrol.Rooms) error {
	if len(n.missing) == 0 && len(n.missingBots) == 0 {
		return nil
	}
	devices, err := n.devices(ctx)
	if err != nil {
		return err
	}
	lost, err := n.loseBots(ctx, answer.Rooms)
	if err != nil {
		return err
	}
	missing := missingFrom(answer.Rooms, devices)
	for d := range missing {
		row := devices[d]
		_, before := n.missing[d]
		if !before || time.Since(row.JoinedAt) < joinGrace {
			continue
		}
		if err = n.publish(
			ctx,
			messages.NewCallDeviceLeft(
				row.Workspace,
				row.Chat.IDV7,
				row.Call,
				row.User,
				row.Device,
				row.External,
			),
		); err != nil {
			return err
		}
		delete(missing, d)
		ControlDifferencesTotal.Inc(differenceDeviceLeft)
		n.logger.Info("a device the SFU does not have leaves its call",
			zap.Stringer("call", row.Call), zap.Stringer("user", row.User))
	}
	n.noteMissing(missing, lost)
	return nil
}

// loseBots says disconnected the bots that an SFU lacks for the second time
// in a row, and returns the others it lacks.
func (n *connection) loseBots(ctx context.Context, rooms []callcontrol.Room) (map[types.IDV7]struct{}, error) {
	bots, err := n.bots(ctx, nil)
	if err != nil {
		return nil, err
	}
	missing := missingBots(rooms, bots)
	for _, b := range bots {
		if _, ok := missing[b.ID]; !ok {
			continue
		}
		if _, before := n.missingBots[b.ID]; !before || time.Since(b.JoinedAt.Time) < joinGrace {
			continue
		}
		// Right after the last state known: whatever the SFU tells next
		// counts, on its own clock.
		if err = n.publish(ctx, messages.NewCallBotState(b.Workspace, b.Call, b.ID, false, b.StateAt+1)); err != nil {
			return nil, err
		}
		delete(missing, b.ID)
		ControlDifferencesTotal.Inc(differenceBotLost)
	}
	return missing, nil
}

func (n *connection) noteMissing(missing map[callDevice]struct{}, bots map[types.IDV7]struct{}) {
	n.missing, n.missingBots = missing, bots
	if len(missing) > 0 || len(bots) > 0 {
		n.recheck.Reset(n.control.timings.Recheck)
	}
}

// endedCalls are the rooms of an SFU without a call going on there.
func endedCalls(
	rooms []callcontrol.Room,
	calls map[types.IDV7]*repository.SelectCallsOfNodeRow,
) []callcontrol.CallEnded {
	var ended []callcontrol.CallEnded
	for _, r := range rooms {
		call := calls[r.Call]
		if call != nil && call.Workspace == r.Workspace && !call.EndedAt.Valid {
			continue
		}
		e := callcontrol.CallEnded{Call: r.Call, Reason: endedReason}
		if call != nil && call.EndReason.Valid {
			e.Reason = string(call.EndReason.ChatCallEnd)
		}
		ended = append(ended, e)
		ControlDifferencesTotal.Inc(differenceCallEnded)
	}
	return ended
}

// removedGuests are the guests' devices in the rooms of an SFU that are no
// longer in the call, as of a time.
func removedGuests(
	rooms []callcontrol.Room,
	calls map[types.IDV7]*repository.SelectCallsOfNodeRow,
	devices map[callDevice]*repository.SelectCallDevicesOfNodeRow,
	now time.Time,
) []callcontrol.DeviceRemoved {
	var removed []callcontrol.DeviceRemoved
	for _, r := range rooms {
		if call := calls[r.Call]; call == nil || call.EndedAt.Valid {
			continue
		}
		for _, d := range r.Devices {
			if _, ok := devices[callDevice{r.Call, d.User, d.Device, true}]; ok || !d.Guest {
				continue
			}
			removed = append(removed, callcontrol.DeviceRemoved{
				Call: r.Call, Guest: d.User, Device: d.Device, IssuedBefore: now.UnixMilli(),
			})
			ControlDifferencesTotal.Inc(differenceGuestRemoved)
		}
	}
	return removed
}

// missingFrom are the devices of the calls that the rooms of an SFU lack.
func missingFrom(
	rooms []callcontrol.Room,
	devices map[callDevice]*repository.SelectCallDevicesOfNodeRow,
) map[callDevice]struct{} {
	missing := make(map[callDevice]struct{}, len(devices))
	for d := range devices {
		missing[d] = struct{}{}
	}
	for _, r := range rooms {
		for _, d := range r.Devices {
			delete(missing, callDevice{r.Call, d.User, d.Device, d.Guest})
		}
	}
	return missing
}

// missingBots are the bots said connected that the rooms of an SFU lack.
func missingBots(rooms []callcontrol.Room, bots []*repository.SelectBotsOfNodeCallsRow) map[types.IDV7]struct{} {
	missing := map[types.IDV7]struct{}{}
	for _, b := range bots {
		if b.Connected && !b.LeftReason.Valid {
			missing[b.ID] = struct{}{}
		}
	}
	for _, r := range rooms {
		for _, d := range r.Devices {
			delete(missing, d.Bot)
		}
	}
	return missing
}

// bots reads the bots of the calls going on on the node, those that left
// included: of some calls, or of all of them (nil).
func (n *connection) bots(ctx context.Context, calls []types.IDV7) ([]*repository.SelectBotsOfNodeCallsRow, error) {
	rows, err := n.nodes.db.Write().GetRepository().SelectBotsOfNodeCalls(ctx, &repository.SelectBotsOfNodeCallsParams{
		Node: n.id, Calls: calls,
	})
	if err != nil {
		n.logger.Warn("failed to read the bots of the calls of a node", zap.Error(err))
		return nil, db.Error(err)
	}
	return rows, nil
}

// botChanges is what the node must know of the bots of some calls: that they
// left, or everyone's answer.
func (n *connection) botChanges(
	ctx context.Context,
	calls []types.IDV7,
	bots []*repository.SelectBotsOfNodeCallsRow,
) ([]callcontrol.BotChanged, error) {
	bots = slices.DeleteFunc(slices.Clone(bots), func(b *repository.SelectBotsOfNodeCallsRow) bool {
		return !slices.Contains(calls, b.Call)
	})
	if len(bots) == 0 {
		return nil, nil
	}
	rows, err := n.nodes.db.Write().GetRepository().SelectAnswersOfNodeCalls(
		ctx, &repository.SelectAnswersOfNodeCallsParams{Node: n.id, Calls: calls},
	)
	if err != nil {
		n.logger.Warn("failed to read the answers to the bots of a node", zap.Error(err))
		return nil, db.Error(err)
	}
	answers := map[types.IDV7][]callcontrol.BotAnswer{}
	for _, r := range rows {
		a := callcontrol.BotAnswer{User: r.User.IDV7, Number: r.Number, Accepted: r.Accepted}
		if r.Guest.Valid {
			a.User, a.Guest = r.Guest.IDV7, true
		}
		answers[r.Bot] = append(answers[r.Bot], a)
	}
	changes := make([]callcontrol.BotChanged, len(bots))
	for j, b := range bots {
		changes[j] = callcontrol.BotChanged{Call: b.Call, Bot: b.ID, Answers: answers[b.ID]}
		if b.LeftReason.Valid {
			changes[j].Left = string(b.LeftReason.ChatCallBotLeft)
		}
	}
	return changes, nil
}

// calls reads the calls of the rooms that are placed on the node, by id.
func (n *connection) calls(
	ctx context.Context,
	rooms []callcontrol.Room,
) (map[types.IDV7]*repository.SelectCallsOfNodeRow, error) {
	if len(rooms) == 0 {
		return nil, nil //nolint:nilnil // no call to read
	}
	params := &repository.SelectCallsOfNodeParams{
		Node: n.id, Workspaces: make([]types.IDV7, len(rooms)), Calls: make([]types.IDV7, len(rooms)),
	}
	for j, r := range rooms {
		params.Workspaces[j], params.Calls[j] = r.Workspace, r.Call
	}
	rows, err := n.nodes.db.Write().GetRepository().SelectCallsOfNode(ctx, params)
	if err != nil {
		n.logger.Warn("failed to read the calls of a node", zap.Error(err))
		return nil, db.Error(err)
	}
	calls := make(map[types.IDV7]*repository.SelectCallsOfNodeRow, len(rows))
	for _, row := range rows {
		calls[row.ID] = row
	}
	return calls, nil
}

// devices reads the devices in the calls of the node, as the database has
// them.
func (n *connection) devices(ctx context.Context) (map[callDevice]*repository.SelectCallDevicesOfNodeRow, error) {
	rows, err := n.nodes.db.Write().GetRepository().SelectCallDevicesOfNode(ctx, n.id)
	if err != nil {
		n.logger.Warn("failed to read the devices of the calls of a node", zap.Error(err))
		return nil, db.Error(err)
	}
	devices := make(map[callDevice]*repository.SelectCallDevicesOfNodeRow, len(rows))
	for _, row := range rows {
		devices[callDevice{row.Call, row.User, row.Device, row.External}] = row
	}
	return devices, nil
}
