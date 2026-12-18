package projects

import (
	"context"
	"errors"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

const (
	// maxSearchWords is how many words a task search keeps.
	maxSearchWords = 10
	// maxSearchWord is the longest word a task search keeps, in characters.
	maxSearchWord = 64
)

// ErrInvalidSearch is returned for a task search without a word or number
// to look for.
var ErrInvalidSearch = errors.New("search for at least one word")

// SearchTasksParams carries a search of the tasks of a workspace.
type SearchTasksParams struct {
	Workspace types.IDV7
	// Query is the words to look for: tasks whose title and description
	// hold, together, words starting with each of them. A number (`123`,
	// `#123`) also finds the task with that number.
	Query string
	// OpenOnly leaves out the completed, closed and archived tasks, and
	// those of archived projects.
	OpenOnly bool
	Limit    int32
	Offset   int32
}

// FoundTask is a task a search found, with its project.
type FoundTask struct {
	MyTask

	// Excerpt is the best matching text of its description, matches
	// between U+0002 and U+0003; empty when the description holds none of
	// the words.
	Excerpt string
}

// SearchTasks finds the tasks of the workspace's projects the actor may
// read (public projects, private ones they are a member of, every one for
// a workspace admin) whose title and latest description text hold words
// starting with each word of the query, case and accents ignored, or whose
// number the query is. The numbered task first, then title matches, then
// open tasks, then the latest updated; with their total, their parents and
// their labels. [ErrInvalidSearch] without a word to look for.
func (i *Instance) SearchTasks(
	ctx context.Context,
	actor Actor,
	params SearchTasksParams,
	tx ...pgx.Tx,
) ([]FoundTask, int64, error) {
	words := searchWords(params.Query)
	if len(words) == 0 {
		return nil, 0, ErrInvalidSearch
	}
	wsAdmin, err := actor.workspaceAdmin(ctx)
	if err != nil {
		return nil, 0, err
	}
	var number *int64
	if n, ok := ParseTaskNumber(params.Query); ok {
		number = &n
	}
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	rows, err := q.SearchTasks(ctx, &repository.SearchTasksParams{
		Workspace: params.Workspace, Query: strings.Join(words, " & "), AnyQuery: strings.Join(words, " | "),
		Number: db.FromInt8PTR(number), OpenOnly: params.OpenOnly, CallerIsWsAdmin: wsAdmin, Caller: actor.User,
		Limit: params.Limit, Offset: params.Offset,
	})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to search tasks")
		return nil, 0, db.Error(err)
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].FullCount
	}
	tasks := slicesteroid.Map(rows, func(r *repository.SearchTasksRow) Task {
		return taskWithCounts(&r.Task, r.SubTasksCount, r.SubTasksDoneCount, r.CommentsCount)
	})
	if err = i.loadTasksLabels(ctx, tasks, tx...); err != nil {
		return nil, 0, err
	}
	out := make([]FoundTask, len(rows))
	for k, r := range rows {
		out[k] = FoundTask{Task: tasks[k], Project: ProjectRef{
			ID: r.Task.Project, Name: r.ProjectName, Slug: r.ProjectSlug,
			MilestonesEnabled: r.ProjectMilestonesEnabled, SprintsEnabled: r.ProjectSprintsEnabled,
		}, Excerpt: r.Excerpt}
		if r.Task.ParentTask.Valid && r.ParentNumber.Valid {
			out[k].Parent = &TaskParent{
				ID: r.Task.ParentTask.IDV7, Number: r.ParentNumber.Int64, Name: r.ParentName.String,
				SubTasksCount: r.ParentSubTasksCount, SubTasksDoneCount: r.ParentSubTasksDoneCount,
			}
		}
	}
	return out, total, nil
}

// searchWords are the prefix terms of a full-text query (`ship:*`): the
// words of the query, letters and digits, lowercase, 10 at most, each cut
// at 64 characters.
func searchWords(query string) []string {
	words := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	terms := make([]string, 0, min(len(words), maxSearchWords))
	for _, w := range words {
		if len(terms) == maxSearchWords {
			break
		}
		if runes := []rune(w); len(runes) > maxSearchWord {
			w = string(runes[:maxSearchWord])
		}
		terms = append(terms, w+":*")
	}
	return terms
}
