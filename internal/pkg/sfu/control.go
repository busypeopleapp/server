package sfu

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"net/url"
	"time"

	"github.com/pion/webrtc/v4"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/metrics/exporter"
	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/pkg/types"
)

// setup is what the API configured: replaced as a whole, never changed.
type setup struct {
	node  types.IDV7
	state string
	keys  map[string]ed25519.PublicKey
	// path is where sockets connect, that of the node's address.
	path string
	// ice are the STUN servers, none when the public addresses are known.
	ice []webrtc.ICEServer
}

// Configure implements [callcontrol.Handler]: the new keys apply first, then
// the sessions opened with a key that is gone are closed.
func (i *Instance) Configure(c callcontrol.Config) {
	next := &setup{node: c.Node, state: c.State, keys: map[string]ed25519.PublicKey{}, path: pathOf(c.URL)}
	for _, k := range c.RoomKeys {
		next.keys[k.ID] = k.Public
	}
	// STUN servers tell the SFU its public address, at the cost of a UDP
	// port each for every connection: useless when SFU_PUBLIC_IPS gives it.
	if len(c.STUNURLs) > 0 && len(i.cfg.PublicIPs) == 0 {
		next.ice = []webrtc.ICEServer{{URLs: c.STUNURLs}}
	}
	previous := i.setup.Swap(next)
	if previous == nil || previous.state != next.state {
		i.logger.Info("configured by the API", zap.Stringer("node", next.node), zap.String("state", next.state))
	}
	if i.metrics != nil {
		served := exporter.Config(c.Metrics)
		served.Listen = cmp.Or(i.cfg.MetricsListen, served.Listen)
		i.metrics.Apply(context.Background(), served)
	}
	if previous.keptBy(next) {
		return
	}
	for _, r := range i.openRooms() {
		r.call(r.dropKeys)
	}
}

// EndCall implements [callcontrol.Handler]: it closes the room of a call,
// telling why, and refuses its tokens from now on.
func (i *Instance) EndCall(e callcontrol.CallEnded) {
	now := time.Now()
	i.mu.Lock()
	for id, at := range i.ended {
		if now.Sub(at) > roomtoken.TTL {
			delete(i.ended, id)
		}
	}
	i.ended[e.Call] = now
	for of := range i.refusals {
		if of.call == e.Call {
			delete(i.refusals, of)
		}
	}
	r := i.rooms[e.Call]
	i.mu.Unlock()
	if r != nil {
		r.do(func() { r.end(CloseCallEnded, cmp.Or(e.Reason, EndEnded)) })
	}
}

// RemoveGuest implements [callcontrol.Handler]: it closes the sessions of a
// guest who lost access to a call.
func (i *Instance) RemoveGuest(g callcontrol.GuestRemoved) {
	i.remove(callGuest{g.Call, g.Guest, ""}, g.IssuedBefore)
}

// RemoveDevice implements [callcontrol.Handler]: it closes the session of a
// guest's device that left a call, unless it is back since.
func (i *Instance) RemoveDevice(d callcontrol.DeviceRemoved) {
	i.remove(callGuest{d.Call, d.Guest, d.Device}, d.IssuedBefore)
}

// Rooms implements [callcontrol.Handler]: the rooms open, with their
// devices, those that may still come back included.
func (i *Instance) Rooms() []callcontrol.Room {
	open := i.openRooms()
	out := make([]callcontrol.Room, 0, len(open))
	for _, r := range open {
		info := callcontrol.Room{Workspace: r.workspace, Call: r.callID}
		r.call(func() { info.Devices = r.devices() })
		out = append(out, info)
	}
	return out
}

// Load implements [callcontrol.Handler].
func (i *Instance) Load() callcontrol.Load {
	var devices int64
	rooms := i.Rooms()
	for _, r := range rooms {
		devices += int64(len(r.Devices))
	}
	load := callcontrol.Load{Rooms: new(int64(len(rooms))), Devices: &devices}
	load.BandwidthOut, load.CPU = i.meter.Read()
	return load
}

func (i *Instance) remove(g callGuest, issuedBefore int64) {
	now := time.Now()
	i.mu.Lock()
	for other, r := range i.removed {
		if now.Sub(r.at) > roomtoken.GuestTTL {
			delete(i.removed, other)
		}
	}
	i.removed[g] = removal{issuedBefore: max(issuedBefore, i.removed[g].issuedBefore), at: now}
	r := i.rooms[g.call]
	i.mu.Unlock()
	if r != nil {
		r.do(func() { r.removeGuest(g.guest, g.device, issuedBefore) })
	}
}

// deviceGone tells the API that a device left a room for good, without
// leaving: its socket dropped and it did not come back in time.
func (i *Instance) deviceGone(r *room, p *participant) {
	i.control.DeviceLeft(callcontrol.DeviceLeft{
		Workspace: r.workspace, Chat: r.chat, Call: r.callID, User: p.user, Device: p.device, Guest: p.guest,
	})
}

// holds tells whether tokens signed with a key are accepted.
func (s *setup) holds(keyID string) bool {
	return s != nil && s.keys[keyID] != nil
}

// keptBy tells whether every key of a setup is in the next one.
func (s *setup) keptBy(next *setup) bool {
	if s == nil {
		return true
	}
	for id, key := range s.keys {
		if !key.Equal(next.keys[id]) {
			return false
		}
	}
	return true
}

// pathOf is the path of the node's address, where sockets connect.
func pathOf(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Path == "" {
		return "/"
	}
	return u.Path
}
