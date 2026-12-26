package workspaces

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// withBots fills the bot block of the bot members, from their
// integrations.
func (r *Resources) withBots(
	ctx context.Context,
	workspace types.IDV7,
	members []WorkspaceMemberOutput,
) ([]WorkspaceMemberOutput, error) {
	var bots []types.IDV7
	for _, m := range members {
		if m.Kind == KindBot {
			bots = append(bots, m.UserID)
		}
	}
	if len(bots) == 0 {
		return members, nil
	}
	byBot, err := r.integrations.Bots(ctx, workspace, bots)
	if err != nil {
		return nil, fmt.Errorf("failed to read the bots' integrations: %w", err)
	}
	on := true
	if err = r.integrations.Availability(ctx, workspace); err != nil {
		if !errors.Is(err, integrations.ErrUnavailable) {
			return nil, fmt.Errorf("failed to read whether integrations are on: %w", err)
		}
		on = false
	}
	for idx, m := range members {
		if in, ok := byBot[m.UserID]; ok {
			members[idx].Bot = r.memberBotOutput(in, on, locale.GetID(ctx))
		}
	}
	return members, nil
}

// withBot fills the bot block of a member, when a bot.
func (r *Resources) withBot(
	ctx context.Context,
	workspace types.IDV7,
	member WorkspaceMemberOutput,
) (WorkspaceMemberOutput, error) {
	out, err := r.withBots(ctx, workspace, []WorkspaceMemberOutput{member})
	if err != nil {
		return WorkspaceMemberOutput{}, err
	}
	return out[0], nil
}

// memberBotOutput is the integration behind a bot, on telling whether
// integrations are on in the workspace, its texts in loc.
func (r *Resources) memberBotOutput(in integrations.Integration, on bool, loc repository.Locale) *MemberBotOutput {
	out := &MemberBotOutput{
		Integration:      in.ID,
		Handle:           in.Handle,
		Summary:          in.Manifest.Summary.Resolve(loc),
		Description:      in.Manifest.Description.Resolve(loc),
		HomepageURL:      in.Manifest.HomepageURL,
		DocumentationURL: in.Manifest.DocumentationURL,
		TermsURL:         in.Manifest.TermsURL,
		PrivacyURL:       in.Manifest.PrivacyURL,
		AddedBy:          in.AddedBy,
		AddedAt:          in.AddedAt,
		Removed:          in.RemovedAt != nil,
		CanMessage: on && in.RemovedAt == nil && in.SetUp &&
			integrations.Grants(in.Manifest.Scopes, integrations.ScopeChatsWrite),
		Mentionable:  on && in.Mentionable(),
		CanJoinCalls: on && in.CanJoinCalls(),
	}
	if p := in.LogoPath(); p != "" {
		out.LogoURL = new(r.publicURL + p)
	}
	if p := in.Manifest.Publisher; p != (integrations.Publisher{}) {
		out.Publisher = &MemberBotPublisherOutput{Name: p.Name, URL: p.URL}
	}
	if s := in.Manifest.Support; s != (integrations.Support{}) {
		out.Support = &MemberBotSupportOutput{URL: s.URL, Email: s.Email}
	}
	return out
}

// refuseBot refuses to manage a bot as a person: its integration manages
// it. An unknown user goes on, for the route to answer.
func (r *Resources) refuseBot(ctx context.Context, user types.IDV7) error {
	u, err := r.users.Get(ctx, user)
	if errors.Is(err, usersPkg.ErrNoSuchUser) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to read the user: %w", err)
	}
	if u.Bot() {
		return resterrors.NewManagedByIntegration()
	}
	return nil
}

// managedByIntegrationResponse documents the refusal of refuseBot.
func managedByIntegrationResponse() route.Option {
	return route.WithResponse(http.StatusConflict, &resterrors.Error{}, i18n.DefaultLocale.GetD(
		route.SPECS_DOC_DOMAIN,
		"The user is an integration's bot, managed from its integration (ManagedByIntegration)",
	))
}
