// Package booking books visits with a form in two steps: the day, then a
// time still free that day.
package booking

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/forms"
)

// Key names the button that opens the form.
const Key = "book"

// The inputs and buttons of the form.
const (
	InputDay  = "day"
	InputTime = "time"

	ButtonNext = "next"
	ButtonBack = "back"
	ButtonBook = "book"
)

// en and fr are the languages of the texts: en_US is required.
const (
	en = "en_US"
	fr = "fr_FR"
)

// times are when visits start.
var times = []string{"09:00", "11:00", "14:00", "16:00"}

// visits are the times booked, by day.
type visits struct {
	mtx    sync.Mutex
	booked map[string][]string
}

// Register makes a bot answer mentions with the button, and handle the form.
func Register(bot *integration.Bot) {
	v := &visits{booked: map[string][]string{}}
	bot.OnMention(func(ctx context.Context, m *integration.Mention) error {
		if m.Chat == "" {
			return m.Reply(ctx, "Mention me in a channel to book a visit.")
		}
		_, err := m.Client().PostMessage(ctx, m.Chat, integration.NewMessage{
			Body: "Book a visit:",
			Actions: []integration.Action{{
				Name:   map[string]string{en: "Choose a day", fr: "Choisir un jour"},
				Style:  integration.ActionPrimary,
				Target: integration.OpenForm(Key, dayForm("")),
			}},
		})
		return err
	})
	bot.OnForm(Key, v.handle)
}

// handle answers what a person submitted, at each step.
func (v *visits) handle(ctx context.Context, e *integration.FormEvent) error {
	switch e.Button {
	case ButtonBack:
		// The day chosen before is in the context of the second step.
		return e.Next(ctx, dayForm(e.Context))
	case ButtonBook:
		return v.book(ctx, e)
	}
	day := e.Values.String(InputDay)
	at, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return fmt.Errorf("failed to read the day: %w", err)
	}
	if at.Weekday() == time.Saturday || at.Weekday() == time.Sunday {
		return e.Errors(ctx, map[string]forms.Text{
			InputDay: {en: "No visits on weekends", fr: "Pas de visite le week-end"},
		}, nil)
	}
	free := v.free(day)
	if len(free) == 0 {
		return e.Errors(ctx, map[string]forms.Text{
			InputDay: {en: "This day is full", fr: "Cette journée est complète"},
		}, nil)
	}
	return e.Next(ctx, timeForm(day, free))
}

// book takes the time chosen, unless someone else did meanwhile.
func (v *visits) book(ctx context.Context, e *integration.FormEvent) error {
	day, at := e.Context, e.Values.String(InputTime)
	v.mtx.Lock()
	taken := slices.Contains(v.booked[day], at)
	if !taken {
		v.booked[day] = append(v.booked[day], at)
	}
	v.mtx.Unlock()
	if taken {
		return e.Errors(ctx, map[string]forms.Text{
			InputTime: {en: "Just taken: choose another", fr: "Vient d'être pris : choisissez-en un autre"},
		}, nil)
	}
	return e.Done(ctx, forms.Text{
		en: "Booked on " + day + " at " + at,
		fr: "Réservé le " + day + " à " + at,
	})
}

// free gives the times left on a day.
func (v *visits) free(day string) []string {
	v.mtx.Lock()
	defer v.mtx.Unlock()
	return slices.DeleteFunc(slices.Clone(times), func(at string) bool { return slices.Contains(v.booked[day], at) })
}

// dayForm is the first step.
func dayForm(day string) *forms.Form {
	input := forms.Item{
		Type: forms.TypeDate, ID: InputDay, Label: forms.Text{en: "Day", fr: "Jour"},
		Required: true, Rules: &forms.Rules{Min: forms.Today},
	}
	if day != "" {
		input.Value = day
	}
	return &forms.Form{
		Title: forms.Text{en: "Book a visit", fr: "Réserver une visite"},
		Groups: []forms.Group{{Items: []forms.Item{input}}, {Items: []forms.Item{
			{
				Type: forms.TypeSubmit, ID: ButtonNext, Style: forms.StylePrimary,
				Label: forms.Text{en: "Next", fr: "Suivant"},
			},
			{Type: forms.TypeCancel},
		}}},
	}
}

// timeForm is the second step: the times free on a day.
func timeForm(day string, free []string) *forms.Form {
	options := make([]forms.Option, len(free))
	for n, at := range free {
		options[n] = forms.Option{ID: at, Label: forms.Text{en: at}}
	}
	return &forms.Form{
		Title:   forms.Text{en: "Choose a time", fr: "Choisir une heure"},
		Context: day,
		Groups: []forms.Group{{Items: []forms.Item{{
			Type: forms.TypeSelect, ID: InputTime, Label: forms.Text{en: "Time", fr: "Heure"},
			Required: true, Display: forms.DisplayOptions, Options: options,
		}}}, {Items: []forms.Item{
			{
				Type: forms.TypeSubmit, ID: ButtonBook, Style: forms.StylePrimary,
				Label:   forms.Text{en: "Book", fr: "Réserver"},
				Waiting: forms.Text{en: "Booking...", fr: "Réservation..."},
			},
			{
				Type: forms.TypeSubmit, ID: ButtonBack, Validate: new(false),
				Label: forms.Text{en: "Back", fr: "Retour"},
			},
		}}},
	}
}
