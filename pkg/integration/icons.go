package integration

import (
	"context"
	"errors"
	"slices"
	"strings"

	"busypeople.tech/server/pkg/integration/forms"
)

// Icon is the icon of a button, under a message ([Action.Icon]) or in a form
// ([forms.Item.Icon]).
type Icon = forms.Icon

// The positions of an [Icon].
const (
	IconLeft  = forms.IconLeft
	IconRight = forms.IconRight
)

// unknownIcon ends what a server without icons says of one in a form.
const unknownIcon = ".icon: unknown field"

// doWithIcons is [Client.Do] for what may have forms with icons. A server too
// old for them refuses the whole form: it then gets plain, without them. It
// stored nothing of the first call.
func (c *Client) doWithIcons(ctx context.Context, method, path string, in any, plain func() any, out any) error {
	err := c.Do(ctx, method, path, in, out)
	apiErr, ok := errors.AsType[*APIError](err)
	if !ok || !slices.ContainsFunc(apiErr.Details, func(d string) bool { return strings.HasSuffix(d, unknownIcon) }) {
		return err
	}
	return c.Do(ctx, method, path, plain(), out)
}

// withoutFormIcons gives the actions with their forms without icons. Those of
// the actions stay: a server too old for them ignores them.
func withoutFormIcons(actions []Action) []Action {
	out := slices.Clone(actions)
	for n := range out {
		if f := out[n].Target.Form; f != nil {
			out[n].Target.Form = new(f.WithoutIcons())
		}
	}
	return out
}
