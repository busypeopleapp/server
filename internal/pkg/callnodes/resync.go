package callnodes

import (
	"context"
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
)

// callDevice is a device in a call.
type callDevice struct {
	call, user types.IDV7
	device     string
	guest      bool
}

// resync compares the rooms of an SFU that connects with the calls placed on
// it: the calls that ended and the guests removed while it was away. The
// devices it lacks are compared again later ([connection.compareAgain]).
func (n *connection) resync(
	ctx context.Context,
	rooms []callcontrol.Room,
) ([]callcontrol.CallEnded, []callcontrol.DeviceRemoved, error) {
	ControlResyncsTotal.Inc()
	for _, r := range rooms {
		if err := n.open(ctx, callcontrol.RoomRef{Workspace: r.Workspace, Call: r.Call}); err != nil {
			return nil, nil, err
		}
	}
	// Taken before the reads: a guest who comes back meanwhile has a newer
	// token.
	now := time.Now()
	calls, err := n.calls(ctx, rooms)
	if err != nil {
		return nil, nil, err
	}
	ended := endedCalls(rooms, calls)
	devices, err := n.devices(ctx)
	if err != nil {
		return nil, nil, err
	}
	removed := removedGuests(rooms, calls, devices, now)
	n.noteMissing(missingFrom(rooms, devices))
	return ended, removed, nil
}

// compareAgain makes the devices that an SFU lacks for the second time in a
// row leave their call, and looks again later while it lacks some.
func (n *connection) compareAgain(ctx context.Context, answer callcontrol.Rooms) error {
	if len(n.missing) == 0 {
		return nil
	}
	devices, err := n.devices(ctx)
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
	n.noteMissing(missing)
	return nil
}

func (n *connection) noteMissing(missing map[callDevice]struct{}) {
	n.missing = missing
	if len(missing) > 0 {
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
