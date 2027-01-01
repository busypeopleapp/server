package integrationtest

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"time"
)

// LiveLifetime is how long a page shows as written live after a live save,
// as the server's.
const LiveLifetime = time.Minute

// PageAccess is who may read or write a page or a folder.
type PageAccess struct {
	Restricted bool              `json:"restricted"`
	Entries    []PageAccessEntry `json:"entries"`
}

// PageAccessEntry gives someone access.
type PageAccessEntry struct {
	Principal   string `json:"principal"`
	PrincipalID string `json:"principal_id,omitempty"`
	Level       string `json:"level"`
}

// Page is a page an integration created.
type Page struct {
	ID     string
	Name   string
	Folder string
	Access PageAccess
	// Markdown is its last content; Content when it was written as a
	// ProseMirror document.
	Markdown string
	Content  json.RawMessage
	// Version is the number of its last version: 1, empty, once created.
	Version int
	// Live tells it is written live.
	Live bool
}

// fakeFolder is a folder of an installation.
type fakeFolder struct {
	id, name, parent string
	// integration is set on an integration's own folder.
	integration string
	// owner is the installation that manages it.
	owner     string
	access    PageAccess
	createdAt time.Time
}

// fakePage is a page of an installation.
type fakePage struct {
	Page

	owner       string
	createdAt   time.Time
	liveStarted time.Time
	liveUntil   time.Time
	// edited tells members edit it.
	edited bool
	// description tells it is a task's description, that every bot sees.
	description bool
}

// Pages are the pages the integrations created, oldest first.
func (s *Server) Pages() []Page {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	out := make([]Page, 0, len(s.pages))
	for _, p := range s.pages {
		if p.description {
			continue
		}
		page := p.Page
		page.Live = p.live()
		out = append(out, page)
	}
	slices.SortFunc(out, func(a, b Page) int {
		return s.pages[a.ID].createdAt.Compare(s.pages[b.ID].createdAt)
	})
	return out
}

// EditPage makes a member save a version of a page, which ends its live
// writing: the next save on an older version is refused (PageChanged).
func (s *Server) EditPage(id, markdown string) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if p := s.pages[id]; p != nil {
		p.Markdown, p.Content, p.liveUntil = markdown, nil, time.Time{}
		p.Version++
	}
}

// SetPageEdited tells whether members edit a page: it cannot be written
// live meanwhile (PageLiveEdited).
func (s *Server) SetPageEdited(id string, edited bool) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if p := s.pages[id]; p != nil {
		p.edited = edited
	}
}

// routePages serves the pages' routes.
func (s *Server) routePages(mux *http.ServeMux) {
	mux.Handle("GET /documents/integration-folder", s.api("pages:read", s.serveIntegrationFolder))
	mux.Handle("POST /documents/folders", s.api("pages:write", s.servePostFolder))
	mux.Handle("POST /documents", s.api("pages:write", s.servePostPage))
	mux.Handle("GET /documents/{id}/access", s.api("pages:write", s.serveAccess(s.pageAccess)))
	mux.Handle("PUT /documents/{id}/access", s.api("pages:write", s.serveAccess(s.pageAccess)))
	mux.Handle("GET /documents/folders/{id}/access", s.api("pages:write", s.serveAccess(s.folderAccess)))
	mux.Handle("PUT /documents/folders/{id}/access", s.api("pages:write", s.serveAccess(s.folderAccess)))
	mux.Handle("GET /documents/{id}/versions", s.api("pages:read", s.serveVersions))
	mux.Handle("PUT /documents/{id}/live", s.api("pages:write", s.serveSave(true)))
	mux.Handle("POST /documents/{id}/versions", s.api("pages:write", s.serveSave(false)))
}

// addFolder keeps a folder; the lock is held.
func (s *Server) addFolder(f *fakeFolder) {
	f.id, f.createdAt, f.access.Entries = NewID(), time.Now().UTC(), []PageAccessEntry{}
	s.folders[f.id] = f
}

// serveIntegrationFolder answers the integration's own folder.
func (s *Server) serveIntegrationFolder(w http.ResponseWriter, r *http.Request) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	for _, f := range s.folders {
		if f.integration == caller(r).ID {
			writeJSON(w, http.StatusOK, f.output())
			return
		}
	}
	writeError(w, http.StatusNotFound, "NotFound")
}

// servePostFolder creates a folder.
func (s *Server) servePostFolder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Parent string `json:"parent"`
		Name   string `json:"name"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in)
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if !s.checkNew(w, r, in.Parent, in.Name) {
		return
	}
	f := &fakeFolder{name: in.Name, parent: in.Parent, owner: caller(r).ID}
	s.addFolder(f)
	writeJSON(w, http.StatusCreated, f.output())
}

// servePostPage creates a page: its version 1 is empty, and the content of
// its template makes another.
func (s *Server) servePostPage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Folder   string `json:"folder"`
		Name     string `json:"name"`
		Template string `json:"template"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in)
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if !s.checkNew(w, r, in.Folder, in.Name) {
		return
	}
	p := &fakePage{
		ID: NewID(), Name: in.Name, Folder: in.Folder, Access: PageAccess{Entries: []PageAccessEntry{}},
		Version: 1, owner: caller(r).ID, createdAt: time.Now().UTC(),
	}
	if in.Template != "" {
		t := s.pages[in.Template]
		if t == nil || t.owner != p.owner {
			writeError(w, http.StatusNotFound, "NotFound")
			return
		}
		p.save(t.Markdown, t.Content, false)
	}
	s.pages[p.ID] = p
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": p.ID, "name": p.Name, "profile": "page", "folder": nullable(p.Folder), "access": "manage",
		"restricted": false, "created_by": caller(r).BotID, "created_at": p.createdAt, "updated_at": p.createdAt,
	})
}

// checkNew refuses a page or a folder without a name, or in a folder the
// bot does not see.
func (s *Server) checkNew(w http.ResponseWriter, r *http.Request, folder, name string) bool {
	if name == "" {
		writeError(w, http.StatusUnprocessableEntity, "InvalidRequest")
		return false
	}
	if f := s.folders[folder]; folder != "" && (f == nil || f.owner != caller(r).ID) {
		writeError(w, http.StatusNotFound, "NotFound")
		return false
	}
	return true
}

// serveAccess reads or replaces an access.
func (s *Server) serveAccess(find func(r *http.Request) *PageAccess) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mtx.Lock()
		defer s.mtx.Unlock()
		a := find(r)
		if a == nil {
			writeError(w, http.StatusNotFound, "NotFound")
			return
		}
		if r.Method == http.MethodPut {
			in := PageAccess{}
			if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in) != nil || len(in.Entries) > 100 {
				writeError(w, http.StatusUnprocessableEntity, "InvalidRequest")
				return
			}
			*a = in
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"restricted": a.Restricted, "access": "manage", "entries": a.Entries, "inherited": []any{},
		})
	}
}

// pageAccess is the access of the page of a request; the lock is held.
func (s *Server) pageAccess(r *http.Request) *PageAccess {
	if p := s.pages[r.PathValue("id")]; p != nil && p.owner == caller(r).ID {
		return &p.Access
	}
	return nil
}

// folderAccess is the access of the folder of a request.
func (s *Server) folderAccess(r *http.Request) *PageAccess {
	if f := s.folders[r.PathValue("id")]; f != nil && f.owner == caller(r).ID {
		return &f.access
	}
	return nil
}

// serveVersions lists the last version of a page: the older ones are not
// kept.
func (s *Server) serveVersions(w http.ResponseWriter, r *http.Request) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	p := s.pages[r.PathValue("id")]
	if !p.seenBy(caller(r).ID) {
		writeError(w, http.StatusNotFound, "NotFound")
		return
	}
	v := p.version()
	delete(v, "live") // Only the saves tell it.
	writeJSON(w, http.StatusOK, map[string]any{"list": []any{v}})
}

// serveSave saves the content of a page, live or not.
func (s *Server) serveSave(live bool) http.HandlerFunc {
	kind, status := "page_version", http.StatusCreated
	if live {
		kind, status = "page_live", http.StatusOK
	}
	return func(w http.ResponseWriter, r *http.Request) {
		body := s.record(r, kind)
		var in struct {
			Markdown    string          `json:"markdown"`
			Content     json.RawMessage `json:"content"`
			BaseVersion *int            `json:"base_version"`
		}
		if json.Unmarshal(body, &in) != nil || (in.Markdown == "") == (len(in.Content) == 0) ||
			live && in.BaseVersion == nil {
			writeError(w, http.StatusUnprocessableEntity, "InvalidRequest")
			return
		}
		s.mtx.Lock()
		defer s.mtx.Unlock()
		p := s.pages[r.PathValue("id")]
		switch {
		case !p.seenBy(caller(r).ID):
			writeError(w, http.StatusNotFound, "NotFound")
			return
		case in.BaseVersion != nil && *in.BaseVersion != p.Version:
			writeError(w, http.StatusConflict, "PageChanged")
			return
		case live && p.edited:
			writeError(w, http.StatusConflict, "PageLiveEdited")
			return
		}
		shown := append(markdownFiles(in.Markdown), contentFiles(in.Content)...)
		before := append(markdownFiles(p.Markdown), contentFiles(p.Content)...)
		if refused := s.checkShown(r, shown, before); refused != nil {
			refused.write(w)
			return
		}
		p.save(in.Markdown, in.Content, live)
		writeJSON(w, status, p.version())
	}
}

// save saves a content: a live save replaces the last one.
func (p *fakePage) save(markdown string, content json.RawMessage, live bool) {
	now := time.Now().UTC()
	if !live || !p.live() {
		p.Version++
		p.liveStarted = now
	}
	p.Markdown, p.Content, p.liveUntil = markdown, content, time.Time{}
	if live {
		p.liveUntil = now.Add(LiveLifetime)
	}
}

// seenBy tells whether an installation may read and write the page.
func (p *fakePage) seenBy(installation string) bool {
	return p != nil && (p.description || p.owner == installation)
}

// live tells the page is written live.
func (p *fakePage) live() bool {
	return time.Now().Before(p.liveUntil)
}

// version is the page's last version, as the routes answer it.
func (p *fakePage) version() map[string]any {
	out := map[string]any{"id": NewID(), "document": p.ID, "version": p.Version, "created_at": time.Now().UTC()}
	if p.live() {
		out["live"] = map[string]any{
			"version": p.Version, "writer": p.owner, "started_at": p.liveStarted, "expires_at": p.liveUntil,
		}
	}
	return out
}

// output is the folder, as the routes answer it.
func (f *fakeFolder) output() map[string]any {
	out := map[string]any{
		"id": f.id, "name": f.name, "parent": nullable(f.parent), "restricted": f.access.Restricted,
		"access": "manage", "created_at": f.createdAt, "updated_at": f.createdAt,
	}
	if f.integration != "" {
		out["system"], out["integration"] = "integration", f.integration
	}
	return out
}

// nullable is an id, null when empty.
func nullable(id string) any {
	if id == "" {
		return nil
	}
	return id
}
