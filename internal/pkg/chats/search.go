package chats

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrInvalidQuery is returned for a search without any word.
var ErrInvalidQuery = errors.New("invalid search query")

// Search bounds.
const (
	// MaxSearchWords is the number of words of a search; more are ignored.
	MaxSearchWords = 10
	// maxSearchWordLength bounds a word, in characters.
	maxSearchWordLength = 64
	// DefaultSearchPage is the number of results of a page when none is
	// asked.
	DefaultSearchPage = 20
	// MaxSearchPage is the largest page of results.
	MaxSearchPage = 100
)

// SearchParams describes a message search.
type SearchParams struct {
	// Query is matched word by word, as prefixes, regardless of case and
	// accents: "réu plan" finds "Réunion de planning".
	Query  string
	Chat   *types.IDV7
	Author *types.IDV7
	// After and Before bound the messages' dates.
	After       *time.Time
	Before      *time.Time
	ByRelevance bool
	Offset      int32
	Limit       int32
}

// SearchResult is a message a search found, with its chat's name and kind,
// to show where it was said.
type SearchResult struct {
	Message

	ChatName string
	ChatKind repository.ChatKind
}

// Search finds messages in the chats the actor is a member of and in every
// public channel of the workspace, joined or not (but those the actor is
// banned from). Private chats are left out (their content is end-to-end
// encrypted), so direct chats and groups never match; closed channels and
// topics only when the actor is a member. The topics of deleted tasks
// (archived) are left out too, unless p.Chat names one: its members still
// read it. Deleted messages never match. Newest first unless sorted by
// relevance. `more` tells another page follows.
func (i *Instance) Search(
	ctx context.Context,
	workspace types.IDV7,
	actor Actor,
	p SearchParams,
) ([]SearchResult, bool, error) {
	query := searchQuery(p.Query)
	if query == "" {
		return nil, false, ErrInvalidQuery
	}
	limit := p.Limit
	switch {
	case limit <= 0:
		limit = DefaultSearchPage
	case limit > MaxSearchPage:
		limit = MaxSearchPage
	}
	params := &repository.SearchChatMessagesParams{
		UserID:      actor.User,
		Workspace:   workspace,
		Query:       query,
		Chat:        types.NewNullIDV7FromIDV7(p.Chat),
		Author:      types.NewNullIDV7FromIDV7(p.Author),
		ByRelevance: p.ByRelevance,
		SkipRows:    max(p.Offset, 0),
		MaxRows:     limit + 1,
	}
	if p.After != nil {
		params.FromID = types.NewNullIDV7FromIDV7(new(uuidFloor(*p.After)))
	}
	if p.Before != nil {
		params.ToID = types.NewNullIDV7FromIDV7(new(uuidFloor(*p.Before)))
	}
	q := i.db.Read().GetRepository()
	rows, err := q.SearchChatMessages(ctx, params)
	if err != nil {
		i.logger.Warn("failed to search chat messages", zap.Error(err))
		return nil, false, db.Error(err)
	}
	more := len(rows) > int(limit)
	if more {
		rows = rows[:limit]
	}
	msgs := make([]Message, 0, len(rows))
	for _, r := range rows {
		msgs = append(msgs, messageFromDB(&r.ChatsMessage, false))
	}
	msgs, err = i.withExtras(ctx, q, workspace, actor.User, msgs)
	if err != nil {
		return nil, false, err
	}
	out := make([]SearchResult, len(msgs))
	for k, msg := range msgs {
		out[k] = SearchResult{Message: msg, ChatName: rows[k].ChatName.String, ChatKind: rows[k].ChatKind}
	}
	return out, more, nil
}

// searchQuery turns a search into a tsquery: its words, letters and
// digits only (nothing else of the tsquery syntax gets through), each a
// prefix, all required. Empty when there is no word.
func searchQuery(s string) string {
	words := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	terms := make([]string, 0, min(len(words), MaxSearchWords))
	for _, w := range words {
		if len(terms) == MaxSearchWords {
			break
		}
		if runes := []rune(w); len(runes) > maxSearchWordLength {
			w = string(runes[:maxSearchWordLength])
		}
		terms = append(terms, strings.ToLower(w)+":*")
	}
	return strings.Join(terms, " & ")
}
