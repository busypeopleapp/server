package documents

import (
	"context"
	"errors"
	"strings"
	"unicode"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

const (
	// maxSearchTerms is how many words a search keeps.
	maxSearchTerms = 10
	// maxSearchTerm is the longest word a search keeps, in characters.
	maxSearchTerm = 64
)

// ErrInvalidSearch is returned for a search without a word to look for.
var ErrInvalidSearch = errors.New("search for at least one word")

// SearchParams carries a search of pages.
type SearchParams struct {
	Workspace types.IDV7
	// Query is the words to look for: pages whose name or text holds
	// words starting with each of them.
	Query string
	// Viewer keeps the pages it sees; nil keeps them all.
	Viewer *Viewer
	// Labels keeps the pages matching a label filter; nil keeps them all.
	Labels *labels.Filter
	Limit  int32
	Offset int32
}

// SearchResult is a page a search found.
type SearchResult struct {
	Document

	Score float32
	// Excerpt is the best matching text of its latest version, matches
	// between U+0002 and U+0003; empty when only the name matches.
	Excerpt string
}

// Search finds the pages of a workspace, not trashed, whose name or latest
// version's text holds words starting with each word of the query, best
// first, with their total.
func (i *Instance) Search(ctx context.Context, params SearchParams) ([]SearchResult, int64, error) {
	query := tsQuery(params.Query)
	if query == "" {
		return nil, 0, ErrInvalidSearch
	}
	filter := &repository.SelectDocumentsParams{Workspace: params.Workspace, AllVisible: params.Viewer == nil}
	if params.Viewer != nil {
		if err := i.newAccess(params.Workspace, *params.Viewer).listFilter(ctx, filter); err != nil {
			return nil, 0, err
		}
	}
	raw, err := filterJSON(params.Labels)
	if err != nil {
		return nil, 0, err
	}
	values, categories := labels.PrefilterArgs(params.Labels)
	rows, err := i.db.Read().GetRepository().SearchDocuments(ctx, &repository.SearchDocumentsParams{
		Labels: raw, LabelValues: values, LabelCategories: categories,
		Workspace: params.Workspace, Limit: params.Limit, Offset: params.Offset, Query: query,
		AllVisible: filter.AllVisible, VisibleFolders: filter.VisibleFolders, Viewer: filter.Viewer,
		ViewerGroups: filter.ViewerGroups, ViewerProjects: filter.ViewerProjects,
		ViewerAdminProjects: filter.ViewerAdminProjects, ViewerChats: filter.ViewerChats,
	})
	if err != nil {
		i.logger.Warn("failed to search documents", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].FullCount
	}
	return slicesteroid.Map(rows, func(r *repository.SearchDocumentsRow) SearchResult {
		return SearchResult{
			Document: documentFromDB(&repository.Document{
				ID: r.ID, Project: r.Project, Name: r.Name, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt,
				UpdatedAt: r.UpdatedAt, ArchivedAt: r.ArchivedAt, Workspace: r.Workspace, Profile: r.Profile,
				Folder: r.Folder, Rank: r.Rank, Restricted: r.Restricted, TrashedAt: r.TrashedAt,
				TrashedBy: r.TrashedBy, CreatedViaApp: r.CreatedViaApp, CreatedViaAppName: r.CreatedViaAppName,
				UpdatedViaApp: r.UpdatedViaApp, UpdatedViaAppName: r.UpdatedViaAppName,
			}),
			Score:   r.Score,
			Excerpt: r.Excerpt,
		}
	}), total, nil
}

// tsQuery turns words into a prefix full-text query ("ship:* & it:*"),
// keeping letters and digits; empty without any.
func tsQuery(query string) string {
	words := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	terms := make([]string, 0, min(len(words), maxSearchTerms))
	for _, w := range words {
		if len(terms) == maxSearchTerms {
			break
		}
		if runes := []rune(w); len(runes) > maxSearchTerm {
			w = string(runes[:maxSearchTerm])
		}
		terms = append(terms, w+":*")
	}
	return strings.Join(terms, " & ")
}
