package chats

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/integration/forms"
	"busypeople.tech/server/pkg/types"
)

// pickerScopes are the scopes the pickers of a form need; none for members.
//
//nolint:exhaustive // the pickers
var pickerScopes = map[forms.ItemType]integrations.Scope{
	forms.TypeChat:    integrations.ScopeChatsRead,
	forms.TypeProject: integrations.ScopeTasksRead,
	forms.TypeLabel:   integrations.ScopeTasksRead,
	forms.TypePage:    integrations.ScopePagesRead,
}

// checkFormTarget tells what keeps a bot from putting a form on a button,
// empty when nothing does.
func (i *Instance) checkFormTarget(
	ctx context.Context,
	o *op,
	workspace types.IDV7,
	in integrations.Integration,
	t *ActionTarget,
	actor Actor,
) (string, error) {
	if !in.HearsForms(false) {
		return "the manifest must ask for the event form.submitted", nil
	}
	if t.Form == nil {
		if !in.HearsForms(true) {
			return "without a form, the manifest must ask for the event form.opened", nil
		}
		return "", nil
	}
	problems, err := i.formNeeds(ctx, o, workspace, in, t.Form, actor)
	return strings.Join(problems, "; "), err
}

// formNeeds tells what a bot lacks for the pickers of its form: a scope, or
// the project whose labels to show.
func (i *Instance) formNeeds(
	ctx context.Context,
	o *op,
	workspace types.IDV7,
	in integrations.Integration,
	f *forms.Form,
	actor Actor,
) ([]string, error) {
	var problems []string
	for _, t := range f.Pickers() {
		if scope, needs := pickerScopes[t]; needs && !integrations.Grants(in.Manifest.Scopes, scope) {
			problems = append(problems, fmt.Sprintf("form: an input of type %s needs the scope %s", t, scope))
		}
	}
	for _, g := range f.Groups {
		for _, it := range g.Items {
			if it.Type != forms.TypeLabel {
				continue
			}
			sees, err := i.botSeesPicked(ctx, o, workspace, forms.TypeProject, it.Project, actor)
			if err != nil {
				return nil, err
			}
			if !sees {
				problems = append(
					problems,
					fmt.Sprintf("form: the bot does not see the project of the input %s", it.ID),
				)
			}
		}
	}
	return problems, nil
}

// checkPicked checks that the person and the bot both see the items chosen,
// and adds to the rules broken those they do not. With a button that skips
// the rules, such items are left out instead: going back must work.
func (i *Instance) checkPicked(
	ctx context.Context,
	o *op,
	row *repository.ChatsForm,
	res *forms.Result,
	actor Actor,
) error {
	strict := res.Button.Validate == nil || *res.Button.Validate
	count := 0
	for _, p := range res.Picked {
		// Past the limit, nothing more is read.
		rule := forms.RuleMaxItems
		if count += len(p.IDs); count <= MaxFormPicked {
			var err error
			if rule, err = i.pickedRule(ctx, o, row, p, actor); err != nil {
				return err
			}
		}
		switch {
		case rule == "":
		case strict:
			res.Broken[p.Input] = []forms.Rule{rule}
		default:
			delete(res.Values, p.Input)
		}
	}
	return nil
}

// pickedRule gives the rule the items chosen in a picker break; empty for
// none.
func (i *Instance) pickedRule(
	ctx context.Context,
	o *op,
	row *repository.ChatsForm,
	p forms.Picked,
	actor Actor,
) (forms.Rule, error) {
	bot := Actor{User: row.Bot, Bot: true}
	if p.Type == forms.TypeLabel {
		return i.pickedLabels(ctx, o, row.Workspace, p, actor, bot)
	}
	for _, id := range p.IDs {
		sees, err := i.personSeesPicked(ctx, o, row.Workspace, p.Type, id, actor)
		if err != nil {
			return "", err
		}
		if !sees {
			return forms.RuleNotFound, nil
		}
		if p.Type == forms.TypeMember {
			continue
		}
		if sees, err = i.botSeesPicked(ctx, o, row.Workspace, p.Type, id, bot); err != nil {
			return "", err
		}
		if !sees {
			return forms.RuleBotAccess, nil
		}
	}
	return "", nil
}

// pickedLabels is pickedRule for the labels of a project.
func (i *Instance) pickedLabels(
	ctx context.Context,
	o *op,
	workspace types.IDV7,
	p forms.Picked,
	actor, bot Actor,
) (forms.Rule, error) {
	sees, err := i.personSeesPicked(ctx, o, workspace, forms.TypeProject, p.Project, actor)
	if err != nil {
		return "", err
	}
	if !sees {
		return forms.RuleNotFound, nil
	}
	if sees, err = i.botSeesPicked(ctx, o, workspace, forms.TypeProject, p.Project, bot); err != nil {
		return "", err
	}
	if !sees {
		return forms.RuleBotAccess, nil
	}
	project, err := types.NewIDV7(p.Project)
	if err != nil {
		return forms.RuleNotFound, nil //nolint:nilerr // no project has such an id
	}
	labels, err := o.q.SelectLabelValuesOfScope(ctx, &repository.SelectLabelValuesOfScopeParams{
		Project: types.NewNullIDV7FromIDV7(&project), Workspace: workspace,
	})
	if err != nil {
		i.logger.Warn("failed to read the labels of a form", zap.Error(err))
		return "", db.Error(err)
	}
	for _, id := range p.IDs {
		if !slices.ContainsFunc(labels, func(l *repository.LabelsValue) bool { return l.ID.String() == id }) {
			return forms.RuleNotFound, nil
		}
	}
	return "", nil
}

// personSeesPicked tells whether a person sees an item they chose.
func (i *Instance) personSeesPicked(
	ctx context.Context,
	o *op,
	workspace types.IDV7,
	t forms.ItemType,
	raw string,
	actor Actor,
) (bool, error) {
	id, err := types.NewIDV7(raw)
	if err != nil {
		return false, nil //nolint:nilerr // nothing has such an id
	}
	switch t { //nolint:exhaustive // the pickers
	case forms.TypeMember:
		return i.workspaces.IsMember(ctx, workspace, id, o.tx)
	case forms.TypeProject:
		_, err = i.projects.VisibleProject(ctx, projects.Actor{
			User: actor.User, Workspace: projects.Admin(actor.WorkspaceAdmin),
		}, workspace, id, o.tx)
		if errors.Is(err, projects.ErrNoSuchProject) {
			return false, nil
		}
		return err == nil, err
	case forms.TypeChat:
		c, getErr := i.Get(ctx, workspace, id, actor, o.tx)
		if errors.Is(getErr, ErrNoSuchChat) || errors.Is(getErr, ErrPrivateUnavailable) {
			return false, nil
		}
		// Bots cannot be in an encrypted chat: the picker leaves them out.
		return getErr == nil && c.Visibility != repository.ChatVisibilityPrivate, getErr
	case forms.TypePage:
		return i.seesPage(ctx, o, workspace, id, documents.Viewer{User: actor.User, Admin: actor.WorkspaceAdmin})
	default:
		return false, nil
	}
}

// botSeesPicked tells whether a bot sees an item chosen.
func (i *Instance) botSeesPicked(
	ctx context.Context,
	o *op,
	workspace types.IDV7,
	t forms.ItemType,
	raw string,
	bot Actor,
) (bool, error) {
	id, err := types.NewIDV7(raw)
	if err != nil {
		return false, nil //nolint:nilerr // nothing has such an id
	}
	return i.locate(ctx, o, workspace, &ActionTarget{Type: ActionTargetType(t), ID: &id}, bot)
}

// seesPage tells whether someone may view a page.
func (i *Instance) seesPage(
	ctx context.Context,
	o *op,
	workspace, page types.IDV7,
	viewer documents.Viewer,
) (bool, error) {
	_, _, err := i.documents.AccessDocumentInTx(ctx, o.tx, workspace, viewer, page, documents.LevelView)
	if errors.Is(err, documents.ErrNoSuchDocument) || errors.Is(err, documents.ErrForbidden) ||
		errors.Is(err, documents.ErrDisabled) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to read a page: %w", err)
	}
	return true, nil
}
