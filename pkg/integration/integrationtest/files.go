package integrationtest

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The defaults of [FileRules], as the server's.
const (
	// DefaultMaxFileSize is the largest file, in bytes.
	DefaultMaxFileSize = 100 << 20
	// DefaultMaxFiles is how many files a message has at most.
	DefaultMaxFiles = 10
)

const (
	// scopeChatsWrite is the scope the files of a chat need too.
	scopeChatsWrite = "chats:write"
	// scopeFilesRead is the scope to show a file in a task, a page or a
	// comment.
	scopeFilesRead = "files:read"
	// keyFileIDs is where a message keeps the ids of its files.
	keyFileIDs = "-files"
)

// FileRules are the limits of the fake's workspace on files.
type FileRules struct {
	// MaxSize is the largest file, in bytes: 413 past it.
	MaxSize int64
	// Quota is what all the files take at most, in bytes: 403 PlanQuota past
	// it. No limit when 0.
	Quota int64
	// Types are the media types accepted, 415 for another. Any but the ones a
	// browser runs (HTML, SVG, scripts) when empty.
	Types []string
	// MaxPerMessage is how many files a message has at most.
	MaxPerMessage int
	// NoStorage tells the workspace has nowhere to store files: 503.
	NoStorage bool
}

// File is a file of the fake's workspace.
type File struct {
	ID       string
	Name     string
	MimeType string
	// Size is the size of its content; the one announced before it is
	// uploaded.
	Size int64
	// Chat is the chat it is for; empty for a file of the workspace.
	Chat string
	// Message is the message it was attached to, even once removed from it.
	Message string
	// Uploader is the member who uploaded it.
	Uploader string
	// Ready tells its content was uploaded.
	Ready   bool
	Content []byte
}

// fakeFile is a file, with when it was registered.
type fakeFile struct {
	File

	createdAt time.Time
}

// deniedTypes are the media types the server never takes.
var deniedTypes = []string{
	"text/html", "application/xhtml+xml", "image/svg+xml", "text/javascript", "application/javascript",
}

// inlineTypes are the images shown in a description, a page or a comment.
var inlineTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

// fileLinkPattern matches a link to a file, or an image of one when it starts
// with !, short or as the server writes it, with an image's title and width.
var fileLinkPattern = regexp.MustCompile(
	`^(!?)\[(?:\\.|[^\]\\])*\]\((?:file|x-busypeople:file:[^\s()]*):` +
		`([0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12})(?:\s+"(?:\\.|[^"\\])*")?\)(?:\s*\{width=\d+\})?$`,
)

// SetFileRules changes the limits on files. A zero MaxSize or MaxPerMessage
// is the default.
func (s *Server) SetFileRules(r FileRules) {
	d := defaultFileRules()
	if r.MaxSize == 0 {
		r.MaxSize = d.MaxSize
	}
	if r.MaxPerMessage == 0 {
		r.MaxPerMessage = d.MaxPerMessage
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.fileRules = r
}

// AddFile adds a file a member uploaded, such as one the integration may not
// use: for a chat, or for the workspace when chat is empty. It returns its id.
func (s *Server) AddFile(uploader, chat, name, mimeType string, content []byte) string {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	f := &fakeFile{
		ID: NewID(), Name: name, MimeType: mimeType, Size: int64(len(content)), Chat: chat, Uploader: uploader,
		Ready: true, Content: bytes.Clone(content),
		createdAt: time.Now().UTC(),
	}
	s.files[f.ID] = f
	return f.ID
}

// Files are the files, oldest first, those whose content never came included.
func (s *Server) Files() []File {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	list := make([]*fakeFile, 0, len(s.files))
	for _, f := range s.files {
		list = append(list, f)
	}
	slices.SortFunc(list, func(a, b *fakeFile) int { return a.createdAt.Compare(b.createdAt) })
	out := make([]File, 0, len(list))
	for _, f := range list {
		out = append(out, f.File)
	}
	return out
}

// defaultFileRules are the server's.
func defaultFileRules() FileRules {
	return FileRules{MaxSize: DefaultMaxFileSize, MaxPerMessage: DefaultMaxFiles}
}

// MessageFiles are the ids of the files a message shows, in their order.
func (s *Server) MessageFiles(message string) []string {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	ids, _ := s.messages[message][keyFileIDs].([]string)
	return slices.Clone(ids)
}

// routeFiles serves the files' routes.
func (s *Server) routeFiles(mux *http.ServeMux) {
	mux.Handle("POST /files", s.api("files:write", s.servePostFile))
	mux.Handle("PUT /files/{id}/content", s.api("files:write", s.serveFileContent))
	mux.Handle("DELETE /files/{id}", s.api("files:write", s.serveDeleteFile))
}

// servePostFile registers a file.
func (s *Server) servePostFile(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		MimeType string `json:"mime_type"`
		Size     int64  `json:"size"`
		Chat     string `json:"chat"`
	}
	err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in)
	if in.Chat != "" && !grants(caller(r).Scopes, scopeChatsWrite) {
		writeError(w, http.StatusForbidden, "IntegrationScope", scopeChatsWrite)
		return
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	mimeType, _, _ := strings.Cut(strings.ToLower(in.MimeType), ";")
	mimeType = strings.TrimSpace(mimeType)
	switch {
	case err != nil || strings.TrimSpace(in.Name) == "" || len(in.Name) > 255 || mimeType == "" || in.Size < 0:
		writeError(w, http.StatusUnprocessableEntity, "InvalidRequest")
	case !s.fileRules.takes(mimeType):
		writeError(w, http.StatusUnsupportedMediaType, "UnsupportedMediaType")
	case in.Size > s.fileRules.MaxSize:
		writeError(w, http.StatusRequestEntityTooLarge, "PayloadTooLarge")
	case s.fileRules.NoStorage:
		writeError(w, http.StatusServiceUnavailable, "NoStorage")
	case s.overQuota(in.Size):
		writeError(w, http.StatusForbidden, "PlanQuota")
	default:
		f := &fakeFile{
			ID: NewID(), Name: in.Name, MimeType: mimeType, Size: in.Size, Chat: in.Chat, Uploader: caller(r).BotID,
			createdAt: time.Now().UTC(),
		}
		s.files[f.ID] = f
		writeJSON(w, http.StatusCreated, f.output())
	}
}

// serveFileContent stores the content of a file, once.
func (s *Server) serveFileContent(w http.ResponseWriter, r *http.Request) {
	s.mtx.Lock()
	f := s.writableFile(w, r)
	ready := f != nil && f.Ready
	maxSize := s.fileRules.MaxSize
	s.mtx.Unlock()
	if f == nil {
		return
	}
	if ready {
		writeError(w, http.StatusConflict, "Conflict")
		return
	}
	// Read without the lock: a content may take long.
	content, err := io.ReadAll(io.LimitReader(r.Body, maxSize+1))
	s.mtx.Lock()
	defer s.mtx.Unlock()
	switch {
	case err != nil:
		// Cut on the way: the file waits for its content.
		writeError(w, http.StatusInternalServerError, "ServerError")
	case int64(len(content)) > maxSize:
		writeError(w, http.StatusRequestEntityTooLarge, "PayloadTooLarge")
	case !contentMatches(f.MimeType, content):
		writeError(w, http.StatusUnsupportedMediaType, "UnsupportedMediaType")
	case s.overQuota(int64(len(content)) - f.Size):
		writeError(w, http.StatusForbidden, "PlanQuota")
	default:
		f.Ready, f.Content, f.Size = true, content, int64(len(content))
		writeJSON(w, http.StatusOK, f.output())
	}
}

// serveDeleteFile deletes a file.
func (s *Server) serveDeleteFile(w http.ResponseWriter, r *http.Request) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if f := s.writableFile(w, r); f != nil {
		delete(s.files, f.ID)
		w.WriteHeader(http.StatusNoContent)
	}
}

// writableFile is the file of a request, which its uploader alone changes, and
// only while no message shows it; nil once an error is answered. The lock is
// held.
func (s *Server) writableFile(w http.ResponseWriter, r *http.Request) *fakeFile {
	f := s.files[r.PathValue("id")]
	switch {
	case f == nil || f.Uploader != caller(r).BotID:
		writeError(w, http.StatusNotFound, "NotFound")
		return nil
	case f.Chat != "" && !grants(caller(r).Scopes, scopeChatsWrite):
		writeError(w, http.StatusForbidden, "IntegrationScope", scopeChatsWrite)
		return nil
	case s.shown(f):
		writeError(w, http.StatusConflict, "Conflict")
		return nil
	}
	return f
}

// shown tells a message shows a file; the lock is held.
func (s *Server) shown(f *fakeFile) bool {
	if f.Message == "" {
		return false
	}
	ids, _ := s.messages[f.Message][keyFileIDs].([]string)
	return slices.Contains(ids, f.ID)
}

// checkFiles checks the files wanted in a message, which has current ones, as
// the server does; it gives them once each. The lock is held.
func (s *Server) checkFiles(wanted, current []string, message, chat, bot string) ([]string, *fileRefusal) {
	ids := make([]string, 0, len(wanted))
	var invalid []string
	for _, id := range wanted {
		if slices.Contains(ids, id) {
			continue
		}
		ids = append(ids, id)
		if slices.Contains(current, id) {
			continue
		}
		f := s.files[id]
		if f == nil || !f.Ready || f.Chat != chat || f.Uploader != bot || (f.Message != "" && f.Message != message) {
			invalid = append(invalid, id)
		}
	}
	if limit := s.fileRules.MaxPerMessage; len(ids) > limit && len(ids) > len(current) {
		return nil, &fileRefusal{data: map[string]any{"max_files": limit}}
	}
	if len(invalid) > 0 {
		return nil, invalidFiles(invalid...)
	}
	return ids, nil
}

// attach makes files those of a message; the lock is held.
func (s *Server) attach(m map[string]any, files []string) {
	delete(m, "files")
	m[keyFileIDs] = files
	id, _ := m["id"].(string)
	for _, f := range files {
		s.files[f].Message = id
	}
}

// messageOutput is a message as the routes answer it: with its files, even
// none for an edit. The lock is held.
func (s *Server) messageOutput(m map[string]any, edit bool) map[string]any {
	out := maps.Clone(m)
	ids, _ := out[keyFileIDs].([]string)
	delete(out, keyFileIDs)
	files := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		f := s.files[id]
		files = append(files, map[string]any{"id": f.ID, "name": f.Name, "mime_type": f.MimeType, "size": f.Size})
	}
	if edit || len(files) > 0 {
		out["files"] = files
	}
	return out
}

// checkShown checks the files a description, a page or a comment shows, as the
// server does: those it did not show before need files:read, and each must be
// a file of the workspace with a content, an image where one is needed. The
// lock is held.
func (s *Server) checkShown(r *http.Request, shown, before []fileRef) *fileRefusal {
	if !grants(caller(r).Scopes, scopeFilesRead) {
		for _, ref := range shown {
			if !slices.ContainsFunc(before, func(b fileRef) bool { return b.id == ref.id }) {
				return &fileRefusal{scope: scopeFilesRead}
			}
		}
	}
	for _, ref := range shown {
		f := s.files[ref.id]
		if f == nil || !f.Ready || f.Chat != "" || (ref.image && !slices.Contains(inlineTypes, f.MimeType)) {
			return invalidFiles(ref.id)
		}
	}
	return nil
}

// fileRef is a file a content shows.
type fileRef struct {
	id    string
	image bool
}

// markdownFiles are the files a Markdown shows: links to a file, alone in
// their paragraph, out of the blocks of code.
func markdownFiles(markdown string) []fileRef {
	var out []fileRef
	var paragraph []string
	fence := ""
	flush := func() {
		if m := fileLinkPattern.FindStringSubmatch(strings.TrimSpace(strings.Join(paragraph, " "))); m != nil {
			out = append(out, fileRef{id: strings.ToLower(m[2]), image: m[1] != ""})
		}
		paragraph = nil
	}
	for line := range strings.Lines(markdown) {
		line = strings.TrimSpace(line)
		mark := ""
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			mark = line[:3]
		}
		switch {
		case fence != "":
			if mark == fence {
				fence = ""
			}
		case mark != "":
			flush()
			fence = mark
		case line == "":
			flush()
		default:
			paragraph = append(paragraph, line)
		}
	}
	flush()
	return out
}

// contentFiles are the files a ProseMirror content shows.
func contentFiles(content json.RawMessage) []fileRef {
	var n struct {
		Type  string `json:"type"`
		Attrs struct {
			File string `json:"busypeople.file"`
		} `json:"attrs"`
		Content []json.RawMessage `json:"content"`
	}
	if len(content) == 0 || json.Unmarshal(content, &n) != nil {
		return nil
	}
	var out []fileRef
	if n.Type == "image" || n.Type == "attachment" {
		out = append(out, fileRef{id: strings.ToLower(n.Attrs.File), image: n.Type == "image"})
	}
	for _, child := range n.Content {
		out = append(out, contentFiles(child)...)
	}
	return out
}

// fileRefusal is why files are refused: a scope lacks, or data tells it.
type fileRefusal struct {
	scope string
	data  map[string]any
}

// invalidFiles refuses files.
func invalidFiles(ids ...string) *fileRefusal {
	return &fileRefusal{data: map[string]any{"invalid_files": ids}}
}

// write answers the error.
func (f *fileRefusal) write(w http.ResponseWriter) {
	if f.scope != "" {
		writeError(w, http.StatusForbidden, "IntegrationScope", f.scope)
		return
	}
	writeDataError(w, http.StatusUnprocessableEntity, "InvalidRequest", f.data)
}

// overQuota tells whether size more bytes pass the quota; the lock is held.
func (s *Server) overQuota(size int64) bool {
	for _, f := range s.files {
		size += f.Size
	}
	return s.fileRules.Quota > 0 && size > s.fileRules.Quota
}

// takes tells whether files of a media type are accepted.
func (r FileRules) takes(mimeType string) bool {
	return !slices.Contains(deniedTypes, mimeType) && (len(r.Types) == 0 || slices.Contains(r.Types, mimeType))
}

// contentMatches tells whether a content may be what its media type says: an
// image is one, and nothing else is a web page.
func contentMatches(mimeType string, content []byte) bool {
	if len(content) == 0 {
		return true
	}
	found, _, _ := strings.Cut(http.DetectContentType(content), ";")
	if slices.Contains(deniedTypes, found) {
		return false
	}
	return !slices.Contains(inlineTypes, mimeType) || strings.HasPrefix(found, "image/")
}

// output is the file, as the routes answer it.
func (f *fakeFile) output() map[string]any {
	status := "pending"
	if f.Ready {
		status = "ready"
	}
	return map[string]any{
		"id": f.ID, "name": f.Name, "mime_type": f.MimeType, "status": status, "size": f.Size, "variants": []any{},
		"created_at": f.createdAt,
	}
}
