package integrationtest

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Comment is a comment an integration wrote, as it is now.
type Comment struct {
	ID string
	// On is the route of the task or the page it is on, such as
	// /projects/{id}/tasks/{task}.
	On string
	// Thread is the id of its thread.
	Thread string
	// Author is the bot that wrote it.
	Author string
	// Content is its ProseMirror document.
	Content json.RawMessage
	// Images are the ids of the files it shows, in their order.
	Images []string
}

// fakeComment is a comment, with when it was written.
type fakeComment struct {
	Comment

	createdAt time.Time
}

// Comments are the comments the integrations wrote and did not delete, oldest
// first.
func (s *Server) Comments() []Comment {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	list := make([]*fakeComment, 0, len(s.comments))
	for _, c := range s.comments {
		list = append(list, c)
	}
	slices.SortFunc(list, func(a, b *fakeComment) int { return a.createdAt.Compare(b.createdAt) })
	out := make([]Comment, 0, len(list))
	for _, c := range list {
		out = append(out, c.Comment)
	}
	return out
}

// routeComments serves the routes of the comments on tasks and pages.
func (s *Server) routeComments(mux *http.ServeMux) {
	for _, on := range []struct{ path, scope, kind string }{
		{"/projects/{id}/tasks/{task}", "tasks:write", "task_comment"},
		{"/documents/{id}", "pages:write", "page_comment"},
	} {
		mux.Handle("POST "+on.path+"/threads", s.api(on.scope, s.servePostComment(on.kind)))
		mux.Handle("POST "+on.path+"/threads/{thread}/comments", s.api(on.scope, s.servePostComment(on.kind)))
		mux.Handle("PATCH "+on.path+"/comments/{comment}", s.api(on.scope, s.serveEditComment(on.kind)))
		mux.Handle("DELETE "+on.path+"/comments/{comment}", s.api(on.scope, s.serveDeleteComment))
	}
}

// servePostComment records a comment, and answers it, or the thread it opens.
func (s *Server) servePostComment(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body := s.record(r, kind)
		s.mtx.Lock()
		defer s.mtx.Unlock()
		content, images, ok := s.commentContent(w, r, body, nil)
		if !ok {
			return
		}
		on, _, _ := strings.Cut(r.URL.Path, "/threads")
		thread := r.PathValue("thread")
		c := &fakeComment{
			ID: NewID(), On: on, Thread: thread, Author: caller(r).BotID, Content: content, Images: images,
			createdAt: time.Now().UTC(),
		}
		if thread == "" {
			c.Thread = NewID()
		}
		s.comments[c.ID] = c
		if thread != "" {
			writeJSON(w, http.StatusCreated, c.output())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"id": c.Thread, "comments": []any{c.output()}})
	}
}

// serveEditComment records the edit of a comment of the bot, and answers it.
func (s *Server) serveEditComment(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body := s.record(r, kind+"_edit")
		s.mtx.Lock()
		defer s.mtx.Unlock()
		c := s.ownComment(w, r)
		if c == nil {
			return
		}
		content, images, ok := s.commentContent(w, r, body, c.Content)
		if !ok {
			return
		}
		c.Content, c.Images = content, images
		writeJSON(w, http.StatusOK, c.output())
	}
}

// serveDeleteComment deletes a comment of the bot.
func (s *Server) serveDeleteComment(w http.ResponseWriter, r *http.Request) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if c := s.ownComment(w, r); c != nil {
		delete(s.comments, c.ID)
		w.WriteHeader(http.StatusNoContent)
	}
}

// ownComment is the comment of a request, which only its author changes; nil
// once an error is answered. The lock is held.
func (s *Server) ownComment(w http.ResponseWriter, r *http.Request) *fakeComment {
	on, _, _ := strings.Cut(r.URL.Path, "/comments/")
	c := s.comments[r.PathValue("comment")]
	switch {
	case c == nil || c.On != on:
		writeError(w, http.StatusNotFound, "NotFound")
		return nil
	case c.Author != caller(r).BotID:
		writeError(w, http.StatusForbidden, "Forbidden")
		return nil
	}
	return c
}

// commentContent reads the content of a comment, which replaces another, and
// the files it shows; false once an error is answered. The lock is held.
func (s *Server) commentContent(
	w http.ResponseWriter,
	r *http.Request,
	body, before json.RawMessage,
) (json.RawMessage, []string, bool) {
	var in struct {
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(body, &in) != nil || len(in.Content) == 0 {
		writeError(w, http.StatusBadRequest, "InvalidRequest", "content is required")
		return nil, nil, false
	}
	shown := contentFiles(in.Content)
	images := make([]string, 0, len(shown))
	for _, ref := range shown {
		if !ref.image {
			writeError(w, http.StatusUnprocessableEntity, "InvalidRequest", "a comment has no attachment")
			return nil, nil, false
		}
		images = append(images, ref.id)
	}
	if refused := s.checkShown(r, shown, contentFiles(before)); refused != nil {
		refused.write(w)
		return nil, nil, false
	}
	return in.Content, images, true
}

// output is the comment, as the routes answer it.
func (c *fakeComment) output() map[string]any {
	return map[string]any{
		"id": c.ID, "body": c.ID, "author": c.Author, "content": c.Content, "created_at": c.createdAt,
		"reactions": []any{},
	}
}
