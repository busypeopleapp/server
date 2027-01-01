package forms

import (
	"encoding/json"
	"regexp"
	"slices"
)

// IconPosition is the side of the label an icon is on: the left when empty.
type IconPosition string

// The positions.
const (
	IconLeft  IconPosition = "left"
	IconRight IconPosition = "right"
)

// iconPattern is the shape of the names of Lucide.
var iconPattern = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

// Icon is a small drawing beside the label of a button. It only decorates: the
// label says everything, and an app that does not know the icon leaves it out.
type Icon struct {
	// Name is the one of a Lucide icon (https://lucide.dev/icons), such as
	// bot or arrow-right. Only its shape is checked: lowercase letters,
	// digits and dashes, 64 at most.
	Name string `json:"name"`
	// Position is [IconLeft] when empty.
	Position IconPosition `json:"position,omitempty"`
}

// Validate checks an icon as the server does. The error is an
// [*InvalidError].
func (i Icon) Validate() error {
	raw, err := json.Marshal(i)
	if err != nil {
		return &InvalidError{Problems: []string{err.Error()}}
	}
	v, err := decode(raw)
	if err != nil {
		return &InvalidError{Problems: []string{err.Error()}}
	}
	r := &reader{}
	r.icon("", v)
	return r.err()
}

// Normal is the icon as the server keeps it: on the left without a position,
// so that saying it or not is the same.
func (i Icon) Normal() Icon {
	if i.Position == IconLeft {
		i.Position = ""
	}
	return i
}

// WithoutIcons is the form without the icons of its buttons, for who does not
// know or show them. The form itself does not change.
func (f Form) WithoutIcons() Form {
	f.Groups = slices.Clone(f.Groups)
	for g := range f.Groups {
		items := slices.Clone(f.Groups[g].Items)
		for n := range items {
			if items[n].Type.button() {
				items[n].Icon = nil
			}
		}
		f.Groups[g].Items = items
	}
	return f
}

// icon reads the icon of a button.
func (o *object) icon(key string) *Icon {
	v, ok := o.get(key, false)
	if !ok {
		return nil
	}
	return o.r.icon(o.at(key), v)
}

func (r *reader) icon(path string, v any) *Icon {
	o := r.object(path, v)
	icon := &Icon{}
	if name, ok := o.get("name", true); ok {
		icon.Name, _ = name.(string)
		if !iconPattern.MatchString(icon.Name) {
			r.addf(o.at("name"), "1 to 64 lowercase letters, digits and -")
		}
	}
	icon.Position = oneOf(o, "position", IconLeft, IconRight)
	o.end()
	return new(icon.Normal())
}
