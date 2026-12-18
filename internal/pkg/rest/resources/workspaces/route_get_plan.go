package workspaces

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetPlan returns what the workspace's plan allows: its features,
// its limits on settings, and its quotas with what the workspace uses.
func (r *Resources) HandleGetPlan(ctx context.Context, in GetPlanInput) (route.Response, error) {
	ent, err := r.plans.Entitlements(ctx, in.WorkspaceID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the workspace's plan: %w", err)
	}
	quotas, err := r.planQuotas(ctx, in.WorkspaceID, ent)
	if err != nil {
		return route.Response{}, err
	}
	loc := locale.Get(ctx)
	out := WorkspacePlanOutput{
		Features: []PlanFeatureOutput{},
		Limits:   []PlanSettingLimitOutput{},
		Quotas:   quotas,
	}
	if p := ent.Plan(); p != nil {
		out.Plan = &PlanInfoOutput{Name: p.Name(), Description: p.Description()}
	}
	for _, f := range plans.Features() {
		out.Features = append(out.Features, PlanFeatureOutput{
			Key:         string(f.Key),
			Title:       loc.GetC(settings.SETTING_TITLE_CONTEXT, f.Title),
			Description: translatedDescription(loc, f.Description),
			Included:    ent.Includes(f.Key),
		})
	}
	for _, l := range plans.Limits() {
		item := PlanSettingLimitOutput{
			Key:         string(l.Key),
			Title:       loc.GetC(settings.SETTING_TITLE_CONTEXT, l.Title),
			Description: translatedDescription(loc, l.Description),
		}
		if v, ok := ent.Limit(l.Key); ok {
			item.Value = new(numbers.Unsigned[uint64](v))
		}
		out.Limits = append(out.Limits, item)
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterGetPlanRoute registers GET /plan.
func (r *Resources) RegisterGetPlanRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/plan",
		r.HandleGetPlan,
		route.WithResponse(
			http.StatusOK,
			&WorkspacePlanOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The workspace's plan, its features, limits and quotas"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get the workspace's plan")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns what the session workspace's plan allows (admins only): which features it includes, its limits on workspace settings, and its usage quotas with what the workspace uses of them. Without a plan, everything is included and nothing is limited",
		)),
	)
}

// planQuotas lists the usage quotas of a plan with what the workspace uses,
// each counted as the quota itself counts it.
func (r *Resources) planQuotas(
	ctx context.Context,
	workspace types.IDV7,
	ent plans.Entitlements,
) ([]PlanQuotaOutput, error) {
	loc := locale.Get(ctx)
	p := ent.Plan()
	members, err := r.ws.MembersCount(ctx, workspace)
	if err != nil {
		return nil, err
	}
	storage, err := r.storage.StorageUsed(ctx, workspace)
	if err != nil {
		return nil, err
	}
	messages, err := r.chats.MessagesCount(ctx, workspace)
	if err != nil {
		return nil, err
	}
	projectsCount, err := r.projects.CountInWorkspace(ctx, workspace)
	if err != nil {
		return nil, err
	}
	documentsCount, err := r.documents.CountInWorkspace(ctx, workspace)
	if err != nil {
		return nil, err
	}
	callTime, err := r.chats.CallTimeUsed(ctx, workspace, time.Now())
	if err != nil {
		return nil, err
	}
	var users, projectsLimit, documentsLimit, callHours, callParticipants *int32
	var storageLimit, messagesLimit *int64
	if p != nil {
		users, projectsLimit, documentsLimit = p.Users(), p.Projects(), p.Documents()
		callHours, callParticipants = p.CallHours(), p.CallParticipants()
		storageLimit, messagesLimit = p.Storage(), p.Messages()
	}
	var callLimit *uint64
	if callHours != nil {
		callLimit = new(numbers.Unsigned[uint64](int64(*callHours) * int64(time.Hour/time.Second)))
	}
	used := func(v int64) *uint64 { return new(numbers.Unsigned[uint64](v)) }
	return []PlanQuotaOutput{
		{Key: "users", Title: loc.Get("Members"), Unit: unitCount,
			Limit: numbers.UnsignedPTR[uint64](users), Used: used(members)},
		{Key: "storage", Title: loc.Get("Storage"), Unit: "bytes",
			Limit: numbers.UnsignedPTR[uint64](storageLimit), Used: used(storage)},
		{Key: "messages", Title: loc.Get("Messages"), Unit: unitCount,
			Limit: numbers.UnsignedPTR[uint64](messagesLimit), Used: used(messages)},
		{Key: "projects", Title: loc.Get("Projects"), Unit: unitCount,
			Limit: numbers.UnsignedPTR[uint64](projectsLimit), Used: used(projectsCount)},
		{Key: "documents", Title: loc.Get("Documents"), Unit: unitCount,
			Limit: numbers.UnsignedPTR[uint64](documentsLimit), Used: used(documentsCount)},
		{Key: "call_time", Title: loc.Get("Call time this month"), Unit: "seconds",
			Limit: callLimit, Used: used(int64(callTime / time.Second))},
		{Key: "call_participants", Title: loc.Get("People in a call"), Unit: unitCount,
			Limit: numbers.UnsignedPTR[uint64](callParticipants)},
	}, nil
}

// unitCount is the unit of the quotas that count things.
const unitCount = "count"

// translatedDescription translates a registered description, if any.
func translatedDescription(loc i18n.Locale, description string) string {
	if description == "" {
		return ""
	}
	return loc.GetC(settings.SETTING_DESCRIPTION_CONTEXT, description)
}
