package mcp

import (
	"context"
	"errors"
	"strings"

	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// SearchTasksInput searches the tasks of the workspace.
type SearchTasksInput struct {
	Query  string `json:"query"            jsonschema:"words to find in the tasks' titles and descriptions (each word as the start of a word, case and accents ignored), or a number like #123"`
	Open   bool   `json:"open,omitempty"   jsonschema:"only open tasks: not completed, closed or archived, in a project not archived"`
	Limit  int    `json:"limit,omitempty"  jsonschema:"how many tasks to return, 20 by default, 100 at most"`
	Offset int    `json:"offset,omitempty" jsonschema:"how many tasks to skip, for the next page"`
}

// SearchTasksOutput is a page of tasks found, best first.
type SearchTasksOutput struct {
	Tasks []FoundTask `json:"tasks"`
	Total int64       `json:"total" jsonschema:"how many tasks match, all pages included"`
}

// FoundTask is a task of search_tasks.
type FoundTask struct {
	Task

	ProjectName string `json:"project_name"`
	Excerpt     string `json:"excerpt,omitempty" jsonschema:"where the words were found in the description, matches in **bold**"`
}

func (h *Handler) searchTasks(
	ctx context.Context,
	c *Caller,
	in SearchTasksInput,
) (SearchTasksOutput, *oauth.Target, error) {
	params := projects.SearchTasksParams{Workspace: c.Workspace.ID(), Query: in.Query, OpenOnly: in.Open}
	params.Limit, params.Offset = page(in.Limit, in.Offset)
	found, total, err := h.projects.SearchTasks(ctx, h.projectActor(c), params)
	if errors.Is(err, projects.ErrInvalidSearch) {
		return SearchTasksOutput{}, nil, Invalid("query: search for at least one word, or a task number")
	}
	if err != nil {
		return SearchTasksOutput{}, nil, projectError(err)
	}
	out := SearchTasksOutput{Tasks: make([]FoundTask, 0, len(found)), Total: total}
	people := h.newPeople(ctx, c)
	refs := map[types.IDV7]*taskRefs{}
	bold := strings.NewReplacer("\x02", "**", "\x03", "**")
	for _, f := range found {
		r, ok := refs[f.Project.ID]
		if !ok {
			p, perr := h.projects.VisibleProject(ctx, h.projectActor(c), c.Workspace.ID(), f.Project.ID)
			if perr != nil {
				return SearchTasksOutput{}, nil, projectError(perr)
			}
			r = h.newTaskRefs(p)
			refs[f.Project.ID] = r
		}
		out.Tasks = append(out.Tasks, FoundTask{
			Task:        taskOut(ctx, f.Task, r, people),
			ProjectName: f.Project.Name,
			Excerpt:     bold.Replace(f.Excerpt),
		})
	}
	return out, nil, nil
}
