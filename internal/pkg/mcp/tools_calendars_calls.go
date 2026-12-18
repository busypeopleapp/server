package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/pkg/types"
)

// callGuests is who, among the people invited by email, joins the call of an
// event, as an app asks for it.
type callGuests struct {
	// before is the event as it is; zero for a new one.
	before calendars.Event
	// on tells the event has a call then.
	on bool
	// external are the people invited by email then.
	external []calendars.ExternalInvite
	// chosen are the addresses of those who join; nil when the app does not
	// say.
	chosen []string
}

// choose returns the people invited by email with whether each joins the
// call, when the app says who does. It must when nobody else did and they
// are too many to all join. Someone new in the call needs the grant's
// [ScopeInvite].
func (g callGuests) choose(c *Caller) ([]calendars.ExternalInvite, error) {
	after := calendars.Event{CallEnabled: g.on}
	list, err := g.withChoices()
	if err != nil {
		return nil, err
	}
	undecided := true
	for _, in := range list {
		a := calendars.ExternalAttendee{ID: types.NewIDV7Random(), Email: in.Email, CanJoinCall: in.CanJoinCall}
		n := slices.IndexFunc(g.before.External, func(b calendars.ExternalAttendee) bool { return b.Email == in.Email })
		if n >= 0 && a.CanJoinCall == nil {
			a.CanJoinCall = g.before.External[n].CanJoinCall
		}
		undecided = undecided && a.CanJoinCall == nil
		after.External = append(after.External, a)
	}
	if g.on && undecided && len(list) > guests.MaxCallGuests {
		return nil, Invalid("%d people are invited by email and at most %d of them can join the call: ask the user "+
			"who does, and give their addresses in call_guests (an empty list for none of them)",
			len(list), guests.MaxCallGuests)
	}
	joined := joiners(g.before)
	added := slices.DeleteFunc(joiners(after), func(a string) bool { return slices.Contains(joined, a) })
	if len(added) > 0 && !c.CanInvite() {
		return nil, Denied("this app may not let people from outside the workspace (%s) join a call: reconnect it and "+
			"approve the permission to invite them", strings.Join(added, ", "))
	}
	return list, nil
}

// withChoices are the people invited by email, with what the app chose.
func (g callGuests) withChoices() ([]calendars.ExternalInvite, error) {
	if g.chosen == nil {
		return g.external, nil
	}
	if !g.on {
		return nil, Invalid("call_guests: the event has no call, set call to true")
	}
	if len(g.chosen) > guests.MaxCallGuests {
		return nil, Invalid("call_guests: at most %d people from outside the workspace can join a call",
			guests.MaxCallGuests)
	}
	out := slices.Clone(g.external)
	for n := range out {
		out[n].CanJoinCall = new(false)
	}
	for _, s := range g.chosen {
		address, ok := guests.CleanAddress(s)
		n := slices.IndexFunc(out, func(in calendars.ExternalInvite) bool { return in.Email == address })
		if !ok || n < 0 {
			return nil, Invalid("call_guests: %q is not among the people invited by email; members join the call "+
				"without being listed", s)
		}
		out[n].CanJoinCall = new(true)
	}
	return out, nil
}

// joiners are the addresses of the people invited by email who may join the
// call of an event.
func joiners(e calendars.Event) []string {
	joins := e.CallJoiners()
	var out []string
	for _, a := range e.External {
		if joins[a.ID] {
			out = append(out, a.Email)
		}
	}
	return out
}

// eventOutput writes an event with its details, and who may join its call
// among the people invited by email, or why they cannot.
func (h *Handler) eventOutput(ctx context.Context, c *Caller, e calendars.Event) Event {
	out := eventOut(ctx, e, h.newPeople(ctx, c))
	if !e.CallEnabled || len(e.External) == 0 {
		return out
	}
	err := h.guests.Availability(ctx, c.Workspace.ID())
	joins := e.CallJoiners()
	for n, a := range e.External {
		out.ExternalAttendees[n].JoinsCall = new(err == nil && joins[a.ID])
	}
	if err != nil {
		out.CallNote = h.callNote(err)
	}
	return out
}

// callNote tells why people from outside cannot join the calls of a
// workspace.
func (h *Handler) callNote(err error) string {
	by := "this workspace"
	off, ok := errors.AsType[*guests.UnavailableError](err)
	switch {
	case !ok:
		h.logger.Warn("failed to read whether guest access is on", zap.Error(err))
		return "whether people invited by email can join the call is not known"
	case off.By == guests.StoppedByInstance:
		by = "this instance"
	case off.By == guests.StoppedByPlan:
		by = "the workspace's plan"
	case off.By == guests.StoppedByWorkspace:
	}
	return fmt.Sprintf("people invited by email cannot join the call: guest access is not available in %s. "+
		"Members can", by)
}
