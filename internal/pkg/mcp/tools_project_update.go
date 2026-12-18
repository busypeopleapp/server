package mcp

import (
	"context"
	"strings"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/projects"
)

// UpdateProjectInput changes a project: only the fields given.
type UpdateProjectInput struct {
	Project           string  `json:"project"                      jsonschema:"the project's id"`
	Name              *string `json:"name,omitempty"               jsonschema:"the project's new name, 128 characters at most"`
	Description       *string `json:"description,omitempty"        jsonschema:"the project's new description, plain text, 1024 characters at most; empty clears it"`
	MilestonesEnabled *bool   `json:"milestones_enabled,omitempty" jsonschema:"turn milestones on, or off: off hides the milestones and the tasks' links to them, deleting nothing, and on again brings them back"`
}

// UpdateProjectOutput is a project once changed.
type UpdateProjectOutput struct {
	Project

	MilestonesEnabled bool `json:"milestones_enabled" jsonschema:"whether the project groups its tasks in milestones"`
	SprintsEnabled    bool `json:"sprints_enabled"    jsonschema:"whether the project plans its tasks in sprints (see update_sprint_settings)"`
}

// registerProjectUpdateTools adds the tools that change a project.
func (h *Handler) registerProjectUpdateTools(full, read *sdk.Server) {
	addTool(h, full, read, toolSpec{
		name:  "update_project",
		title: "Update a project",
		description: "Changes a project's name or description, or turns its milestones on or off (off hides them " +
			"and deletes nothing). Sprints are turned on or off with update_sprint_settings. Only the fields " +
			"given change. Project and workspace admins only. Returns the project.",
		write:       true,
		destructive: true,
	}, h.updateProject)
}

func (h *Handler) updateProject(
	ctx context.Context,
	c *Caller,
	in UpdateProjectInput,
) (UpdateProjectOutput, *oauth.Target, error) {
	params, err := projectUpdateParams(in)
	if err != nil {
		return UpdateProjectOutput{}, nil, err
	}
	p, err := h.adminProject(ctx, c, in.Project)
	if err != nil {
		return UpdateProjectOutput{}, nil, err
	}
	params.Admin = new(c.User.ID())
	p, err = h.projects.Update(ctx, p.ID(), params)
	if err != nil {
		return UpdateProjectOutput{}, nil, projectError(err)
	}
	out, err := h.projectWithGroup(ctx, c, p)
	if err != nil {
		return UpdateProjectOutput{}, nil, err
	}
	return UpdateProjectOutput{
		Project:           out,
		MilestonesEnabled: p.MilestonesEnabled(),
		SprintsEnabled:    p.Sprints().Enabled,
	}, projectTarget(p), nil
}

// projectUpdateParams reads update_project's fields, as PATCH
// /projects/{id} checks them.
func projectUpdateParams(in UpdateProjectInput) (projects.UpdateParams, error) {
	if in.Name == nil && in.Description == nil && in.MilestonesEnabled == nil {
		return projects.UpdateParams{}, Invalid("nothing to change: give name, description or milestones_enabled")
	}
	params := projects.UpdateParams{MilestonesEnabled: in.MilestonesEnabled}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || utf8.RuneCountInString(name) > maxProjectName {
			return params, Invalid("name is required, %d characters at most", maxProjectName)
		}
		params.Name = &name
	}
	if in.Description != nil {
		description := strings.TrimSpace(*in.Description)
		if utf8.RuneCountInString(description) > maxProjectDescription {
			return params, Invalid("description is %d characters at most", maxProjectDescription)
		}
		params.Description = &description
	}
	return params, nil
}

// The limits of PATCH /projects/{id}.
const (
	maxProjectName        = 128
	maxProjectDescription = 1024
)
