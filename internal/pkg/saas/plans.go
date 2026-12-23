package saas

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"busypeople.tech/server/internal/pkg/plans"
)

// ErrPlanInUse is returned when deleting a managed plan that workspaces
// still have.
var ErrPlanInUse = errors.New("plan assigned to workspaces")

// PlanSpec is a managed plan as the SaaS sends it: a nil limit is
// unlimited, the features and limits on settings left out are not
// included.
type PlanSpec struct {
	Name             string
	Description      *string
	Users            *int32
	Storage          *int64
	Messages         *int64
	Projects         *int32
	Documents        *int32
	CallParticipants *int32
	CallHours        *int32
	Features         []plans.Feature
	Limits           map[plans.LimitKey]int64
}

// PutPlan creates the plan managed under `externalID`, or brings it to
// `spec`; true when it was created. Sent again, the same spec changes
// nothing. Errors of [plans.Instance.Create] and [plans.Instance.Update]
// are returned as they are ([plans.ErrNameAlreadyExists],
// [plans.ErrUnknownFeature], [plans.ErrUnknownLimit],
// [plans.ErrUsedExternalID] when created at the same time).
func (i *Instance) PutPlan(ctx context.Context, externalID string, spec PlanSpec) (*plans.Plan, bool, error) {
	existing, err := i.plans.GetByExternalID(ctx, externalID)
	if errors.Is(err, plans.ErrNoSuchPlan) {
		created, createErr := i.plans.Create(ctx, plans.CreateParams{
			Name:             spec.Name,
			Users:            spec.Users,
			Storage:          spec.Storage,
			Messages:         spec.Messages,
			Projects:         spec.Projects,
			Documents:        spec.Documents,
			CallParticipants: spec.CallParticipants,
			CallHours:        spec.CallHours,
			Description:      spec.Description,
			Features:         spec.Features,
			Limits:           spec.Limits,
			ExternalID:       &externalID,
		})
		if createErr != nil {
			return nil, false, fmt.Errorf("failed to create the plan: %w", createErr)
		}
		return created, true, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("failed to get the plan: %w", err)
	}
	if planMatches(existing, spec) {
		return existing, false, nil
	}
	updated, err := i.plans.Update(ctx, existing.ID(), planUpdate(existing, spec))
	if err != nil {
		return nil, false, fmt.Errorf("failed to update the plan: %w", err)
	}
	return updated, false, nil
}

// DeletePlan deletes the plan managed under `externalID`; nothing when
// there is none. [ErrPlanInUse] while workspaces have it.
func (i *Instance) DeletePlan(ctx context.Context, externalID string) error {
	existing, err := i.plans.GetByExternalID(ctx, externalID)
	if errors.Is(err, plans.ErrNoSuchPlan) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to get the plan: %w", err)
	}
	count, err := i.plans.WorkspacesCount(ctx, existing.ID())
	if err != nil {
		return fmt.Errorf("failed to count the workspaces of the plan: %w", err)
	}
	if count > 0 {
		return ErrPlanInUse
	}
	err = i.plans.Delete(ctx, existing.ID())
	if errors.Is(err, plans.ErrPlanInUse) { // given to a workspace since the count
		return ErrPlanInUse
	}
	if err != nil && !errors.Is(err, plans.ErrNoSuchPlan) {
		return fmt.Errorf("failed to delete the plan: %w", err)
	}
	return nil
}

// planMatches tells whether a plan already is as `spec` describes it.
func planMatches(p *plans.Plan, spec PlanSpec) bool {
	features := slices.Clone(spec.Features)
	slices.Sort(features)
	current := p.Features()
	slices.Sort(current)
	limits := spec.Limits
	if limits == nil {
		limits = make(map[plans.LimitKey]int64)
	}
	return p.Name() == spec.Name &&
		sameValue(p.Description(), emptyIsNil(spec.Description)) &&
		sameValue(p.Users(), spec.Users) &&
		sameValue(p.Storage(), spec.Storage) &&
		sameValue(p.Messages(), spec.Messages) &&
		sameValue(p.Projects(), spec.Projects) &&
		sameValue(p.Documents(), spec.Documents) &&
		sameValue(p.CallParticipants(), spec.CallParticipants) &&
		sameValue(p.CallHours(), spec.CallHours) &&
		slices.Equal(slices.Compact(features), current) &&
		maps.Equal(p.Limits(), limits)
}

// planUpdate are the changes that bring a plan to `spec`: a limit it
// leaves out is removed (a negative value), and so are the description
// and the limits on settings it does not give.
func planUpdate(p *plans.Plan, spec PlanSpec) plans.UpdateParams {
	features := spec.Features
	if features == nil {
		features = []plans.Feature{}
	}
	limits := make(map[plans.LimitKey]*int64, len(spec.Limits))
	for k := range p.Limits() {
		limits[k] = nil
	}
	for k, v := range spec.Limits {
		limits[k] = new(v)
	}
	description := ""
	if spec.Description != nil {
		description = *spec.Description
	}
	return plans.UpdateParams{
		Name:             new(spec.Name),
		Users:            orRemove(spec.Users),
		Storage:          orRemove(spec.Storage),
		Messages:         orRemove(spec.Messages),
		Projects:         orRemove(spec.Projects),
		Documents:        orRemove(spec.Documents),
		CallParticipants: orRemove(spec.CallParticipants),
		CallHours:        orRemove(spec.CallHours),
		Description:      &description,
		Features:         &features,
		Limits:           limits,
	}
}

// orRemove is a limit to set, or -1 to remove it when there is none.
func orRemove[T int32 | int64](v *T) *T {
	if v == nil {
		return new(T(-1))
	}
	return v
}

// sameValue tells whether two optional values are both nil or equal.
func sameValue[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// emptyIsNil is nil for an empty text, as plans store no empty one.
func emptyIsNil(s *string) *string {
	if s == nil || *s == "" {
		return nil
	}
	return s
}
