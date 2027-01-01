package integrationtest

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The page of a list, as the server's.
const (
	defaultPage = 20
	maxPage     = 100
)

// The fields of a task the fake works with.
const (
	keyNumber      = "number"
	keyProject     = "project"
	keyParentTask  = "parent_task"
	keyStatus      = "status"
	keyLabels      = "labels"
	keyCompletedAt = "completed_at"
	keyClosed      = "closed"
	keyArchivedAt  = "archived_at"
	keyDescription = "description_document"
)

// fakeProject is a project, with what its tasks may have.
type fakeProject struct {
	id, name   string
	createdAt  time.Time
	statuses   []map[string]any
	milestones []map[string]any
	labels     []map[string]any
}

// AddProject adds a project the bots are members of; it returns its id.
func (s *Server) AddProject(name string) string {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return s.project(NewID(), name).id
}

// AddTaskStatus adds a status to a project, which completes the tasks that
// reach it or not; it returns its id.
func (s *Server) AddTaskStatus(project, name string, completes bool) string {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	id, p := NewID(), s.project(project, "")
	p.statuses = append(p.statuses, map[string]any{
		"id": id, keyProject: project, "scope": "project", "name": name, "completes": completes,
	})
	return id
}

// AddMilestone adds a milestone to a project; it returns its id.
func (s *Server) AddMilestone(project, name string) string {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	id, p := NewID(), s.project(project, "")
	p.milestones = append(p.milestones, map[string]any{"id": id, keyProject: project, "name": name})
	return id
}

// AddTaskLabel adds the label category::value to a project, with its category
// the first time; it returns the id of the value.
func (s *Server) AddTaskLabel(project, category, value string) string {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	p := s.project(project, "")
	at := slices.IndexFunc(p.labels, func(c map[string]any) bool { return c["name"] == category })
	if at < 0 {
		at = len(p.labels)
		p.labels = append(p.labels, map[string]any{
			"id": NewID(), "name": category, "color": "#888888", "multiple": false, "values": []map[string]any{},
		})
	}
	id := NewID()
	c := maps.Clone(p.labels[at])
	values, _ := c["values"].([]map[string]any)
	c["values"] = append(slices.Clone(values), map[string]any{"id": id, "name": value, "color": "#888888"})
	p.labels[at] = c
	return id
}

// AddTask adds a task to a project, that it adds too when needed; it returns
// the task.
func (s *Server) AddTask(project, name string) map[string]any {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.project(project, "")
	return s.addTask(project, map[string]any{"name": name}, "")
}

// Tasks are the tasks as they are now, as the REST API answers them, oldest
// first.
func (s *Server) Tasks() []map[string]any {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return s.sortedTasks()
}

// TaskDescription is the description of a task, in Markdown.
func (s *Server) TaskDescription(task string) string {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if p := s.pages[fmt.Sprint(s.tasks[task][keyDescription])]; p != nil {
		return p.Markdown
	}
	return ""
}

// routeTasks serves the routes of the projects and their tasks.
func (s *Server) routeTasks(mux *http.ServeMux) {
	mux.Handle("GET /projects/my", s.api("tasks:read", s.serveProjects))
	mux.Handle("GET /projects/tasks/by_number/{number}", s.api("tasks:read", s.serveTaskByNumber))
	mux.Handle("GET /projects/{id}/tasks", s.api("tasks:read", s.serveTasks))
	mux.Handle("GET /projects/{id}/tasks/{task}", s.api("tasks:read", s.serveTask))
	mux.Handle("POST /projects/{id}/tasks", s.api("tasks:write", s.servePostTask))
	mux.Handle("PATCH /projects/{id}/tasks/{task}", s.api("tasks:write", s.serveTaskChange(s.editTask)))
	for _, flag := range []string{"completed", "closed", "archived"} {
		mux.Handle("PUT /projects/{id}/tasks/{task}/"+flag, s.api("tasks:write", s.serveTaskChange(
			func(p *fakeProject, t, in map[string]any) *refusal { return s.flagTask(p, t, in, flag) })))
	}
	mux.Handle("PUT /projects/{id}/tasks/{task}/position", s.api("tasks:write", s.serveTaskChange(s.moveTask)))
	mux.Handle("GET /projects/{id}/task-statuses", s.api("tasks:read",
		s.serveOfProject(func(p *fakeProject) []map[string]any { return p.statuses })))
	mux.Handle("GET /projects/{id}/milestones", s.api("tasks:read",
		s.serveOfProject(func(p *fakeProject) []map[string]any { return p.milestones })))
	mux.Handle("GET /projects/{id}/labels", s.api("tasks:read",
		s.serveOfProject(func(p *fakeProject) []map[string]any { return p.labels })))
}

// refusal is why a task is not written.
type refusal struct {
	status int
	typ    string
	detail string
}

func notFound(what string) *refusal {
	return &refusal{status: http.StatusNotFound, typ: "NotFound", detail: what}
}

func invalid(why string) *refusal {
	return &refusal{status: http.StatusUnprocessableEntity, typ: "InvalidRequest", detail: why}
}

// project finds a project, or adds it; the lock is held.
func (s *Server) project(id, name string) *fakeProject {
	p := s.projects[id]
	if p == nil {
		p = &fakeProject{id: id, name: cmp.Or(name, "Project"), createdAt: time.Now().UTC()}
		s.projects[id] = p
	}
	return p
}

// addTask keeps a new task, with its description; the lock is held.
func (s *Server) addTask(project string, fields map[string]any, description string) map[string]any {
	now := time.Now().UTC()
	doc := &fakePage{ID: NewID(), Version: 1, createdAt: now, description: true}
	if description != "" {
		doc.Markdown = description
	}
	s.pages[doc.ID] = doc
	t := map[string]any{keyLabels: []any{}}
	maps.Copy(t, fields)
	maps.Copy(t, map[string]any{
		"id": NewID(), keyNumber: len(s.tasks) + 1, keyProject: project, keyDescription: doc.ID,
		"created_at": now, "updated_at": now,
	})
	s.tasks[fmt.Sprint(t["id"])] = t
	return t
}

// sortedTasks are the tasks by number; the lock is held.
func (s *Server) sortedTasks() []map[string]any {
	return slices.SortedFunc(maps.Values(s.tasks), func(a, b map[string]any) int {
		return number(a) - number(b)
	})
}

// serveProjects lists the projects.
func (s *Server) serveProjects(w http.ResponseWriter, _ *http.Request) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	list := make([]map[string]any, 0, len(s.projects))
	for _, p := range s.projects {
		list = append(list, map[string]any{
			"id": p.id, "name": p.name, "slug": strings.ToLower(strings.ReplaceAll(p.name, " ", "-")),
			"workspace": s.WorkspaceID, "private": false, "milestones_enabled": true, "sprints_enabled": true,
			"current_sprint": 1, "created_at": p.createdAt, "updated_at": p.createdAt, keyArchivedAt: nil,
		})
	}
	slices.SortFunc(list, func(a, b map[string]any) int {
		return strings.Compare(fmt.Sprint(a["name"], a["id"]), fmt.Sprint(b["name"], b["id"]))
	})
	writeJSON(w, http.StatusOK, map[string]any{"list": list})
}

// serveOfProject lists something of a project.
func (s *Server) serveOfProject(of func(p *fakeProject) []map[string]any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mtx.Lock()
		defer s.mtx.Unlock()
		p := s.projects[r.PathValue("id")]
		if p == nil {
			writeError(w, http.StatusNotFound, "NotFound")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"list": append([]map[string]any{}, of(p)...)})
	}
}

// serveTask answers a task.
func (s *Server) serveTask(w http.ResponseWriter, r *http.Request) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	t := s.tasks[r.PathValue("task")]
	if t == nil || t[keyProject] != r.PathValue("id") {
		writeError(w, http.StatusNotFound, "NotFound")
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// serveTaskByNumber answers a task found by its number.
func (s *Server) serveTaskByNumber(w http.ResponseWriter, r *http.Request) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	for _, t := range s.tasks {
		if strconv.Itoa(number(t)) == r.PathValue("number") {
			writeJSON(w, http.StatusOK, t)
			return
		}
	}
	writeError(w, http.StatusNotFound, "NotFound")
}

// serveTasks lists the tasks of a project, newest first. Of the filters, it
// knows the name, the parent, the assignees, the statuses, the completed and
// the archived ones.
func (s *Server) serveTasks(w http.ResponseWriter, r *http.Request) {
	first, last, ok := pageOf(r.Header.Get("Range"))
	if !ok {
		writeError(w, http.StatusBadRequest, "BadRequest", "invalid range")
		return
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if s.projects[r.PathValue("id")] == nil {
		writeError(w, http.StatusNotFound, "NotFound")
		return
	}
	q := r.URL.Query()
	list := slices.DeleteFunc(s.sortedTasks(), func(t map[string]any) bool {
		return t[keyProject] != r.PathValue("id") || !listed(t, q)
	})
	slices.Reverse(list)
	writeJSON(w, http.StatusOK, map[string]any{"list": list[min(first, len(list)):min(last+1, len(list))]})
}

// servePostTask creates a task.
func (s *Server) servePostTask(w http.ResponseWriter, r *http.Request) {
	var in map[string]any
	_ = json.Unmarshal(s.record(r, "task"), &in)
	s.mtx.Lock()
	defer s.mtx.Unlock()
	p := s.projects[r.PathValue("id")]
	if p == nil {
		writeError(w, http.StatusNotFound, "NotFound")
		return
	}
	description, _ := in["description_markdown"].(string)
	delete(in, "description_markdown")
	t := map[string]any{"name": "", "created_by": caller(r).BotID}
	if refused := s.writeFields(p, t, in); refused != nil {
		writeError(w, refused.status, refused.typ, refused.detail)
		return
	}
	if refused := s.checkShown(r, markdownFiles(description), nil); refused != nil {
		refused.write(w)
		return
	}
	writeJSON(w, http.StatusCreated, s.addTask(p.id, t, description))
}

// serveTaskChange changes a task: a copy, that replaces it unless refused.
func (s *Server) serveTaskChange(change func(p *fakeProject, t, in map[string]any) *refusal) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		err := json.Unmarshal(s.record(r, "task_edit"), &in)
		s.mtx.Lock()
		defer s.mtx.Unlock()
		id := r.PathValue("task")
		t := maps.Clone(s.tasks[id])
		if t == nil || t[keyProject] != r.PathValue("id") {
			writeError(w, http.StatusNotFound, "NotFound")
			return
		}
		refused := invalid("not a JSON object")
		if err == nil {
			refused = change(s.projects[r.PathValue("id")], t, in)
		}
		if refused != nil {
			writeError(w, refused.status, refused.typ, refused.detail)
			return
		}
		t["updated_at"] = time.Now().UTC()
		s.tasks[id] = t
		writeJSON(w, http.StatusOK, t)
	}
}

// editTask changes the fields of a task, but its parent.
func (s *Server) editTask(p *fakeProject, t, in map[string]any) *refusal {
	delete(in, keyParentTask)
	return s.writeFields(p, t, in)
}

// flagTask completes, closes or archives a task, or the reverse, and its
// sub-tasks when asked.
func (s *Server) flagTask(_ *fakeProject, t, in map[string]any, flag string) *refusal {
	on, ok := in[flag].(bool)
	if !ok {
		return invalid(flag + " is required")
	}
	setFlag(t, flag, on)
	if !on && flag != "archived" || flag != "archived" && in["with_sub_tasks"] != true {
		return nil
	}
	for id, sub := range s.tasks {
		if sub[keyParentTask] != t["id"] || flag != "archived" && sub[keyCompletedAt] != nil {
			continue
		}
		sub = maps.Clone(sub)
		setFlag(sub, flag, on)
		s.tasks[id] = sub
	}
	return nil
}

// moveTask changes the parent and the status of a task: the manual order
// itself is not kept.
func (s *Server) moveTask(p *fakeProject, t, in map[string]any) *refusal {
	if after, ok := in["after"].(string); ok && s.tasks[after] == nil {
		return invalid("the after task must be in the column or parent the task is moved to")
	}
	if in["reopen"] == true {
		setFlag(t, "completed", false)
	}
	fields := maps.Clone(in)
	maps.DeleteFunc(fields, func(key string, _ any) bool { return key != keyParentTask && key != keyStatus })
	if in[keyParentTask] != nil {
		if in[keyParentTask] == t["id"] {
			return invalid("a task cannot be its own parent")
		}
		delete(t, "milestone")
		delete(t, "sprint")
	}
	return s.writeFields(p, t, fields)
}

// writeFields sets the fields given, null removing them, after checking them
// as the server does; the lock is held.
func (s *Server) writeFields(p *fakeProject, t, in map[string]any) *refusal {
	before := byID(p.statuses, t[keyStatus])
	for key, v := range in {
		if v == nil {
			delete(t, key)
			continue
		}
		t[key] = v
	}
	if name, _ := t["name"].(string); name == "" || len([]rune(name)) > 256 {
		return invalid("invalid task name")
	}
	if id := in[keyParentTask]; id != nil {
		parent := s.tasks[fmt.Sprint(id)]
		if parent == nil {
			return notFound("parent task does not exist")
		}
		if parent[keyParentTask] != nil {
			return invalid("sub-tasks may not have sub-tasks")
		}
	}
	if id := in["milestone"]; id != nil && byID(p.milestones, id) == nil {
		return notFound("milestone does not exist")
	}
	if names, ok := in[keyLabels].([]any); ok {
		labels, refused := p.labelsOf(names)
		if refused != nil {
			return refused
		}
		t[keyLabels] = labels
	}
	return p.reachStatus(t, in, before)
}

// reachStatus completes a task that reaches a status that does, and reopens
// one that leaves it, before.
func (p *fakeProject) reachStatus(t, in, before map[string]any) *refusal {
	id, given := in[keyStatus]
	if !given {
		return nil
	}
	status := byID(p.statuses, id)
	if id != nil && status == nil {
		return notFound("status does not exist in this project")
	}
	switch {
	case status != nil && status["completes"] == true:
		setFlag(t, "completed", true)
	case before != nil && before["completes"] == true:
		setFlag(t, "completed", false)
	}
	return nil
}

// labelsOf finds labels by category::value or by the id of a value.
func (p *fakeProject) labelsOf(names []any) ([]any, *refusal) {
	out := make([]any, 0, len(names))
	for _, name := range names {
		label := p.label(name)
		if label == nil {
			return nil, invalid(fmt.Sprintf("label %v does not exist", name))
		}
		out = append(out, label)
	}
	return out, nil
}

func (p *fakeProject) label(name any) map[string]any {
	for _, c := range p.labels {
		values, _ := c["values"].([]map[string]any)
		for _, v := range values {
			if v["id"] == name || fmt.Sprint(c["name"], "::", v["name"]) == name {
				category := maps.Clone(c)
				delete(category, "values")
				return map[string]any{"id": v["id"], "category": category, "value": v}
			}
		}
	}
	return nil
}

// listed tells whether a task passes the filters of a list.
func listed(t map[string]any, q map[string][]string) bool {
	get := func(key string) string {
		if len(q[key]) == 0 {
			return ""
		}
		return q[key][0]
	}
	if t[keyCompletedAt] != nil && get("completed") != "true" || t[keyArchivedAt] != nil && get("archived") != "true" {
		return false
	}
	if parent := get(keyParentTask); parent != "" && t[keyParentTask] != parent {
		return false
	}
	if get("top_level_only") == "true" && t[keyParentTask] != nil {
		return false
	}
	name, text := strings.ToLower(fmt.Sprint(t["name"])), strings.ToLower(get("name"))
	if !strings.Contains(name, text) && strconv.Itoa(number(t)) != strings.TrimPrefix(text, "#") {
		return false
	}
	return among(t["assignee"], q["assignee"], get("assigned")) && among(t[keyStatus], q[keyStatus], get("with_status"))
}

// among tells whether an id is one of a filter's: with "false", none passes
// too.
func among(id any, ids []string, with string) bool {
	switch {
	case id == nil:
		return with == "false" || with == "" && len(ids) == 0
	case with == "false" && len(ids) == 0:
		return false
	}
	return len(ids) == 0 || slices.Contains(ids, fmt.Sprint(id))
}

// pageOf reads a Range header, items=0-19: the first and the last items.
func pageOf(header string) (int, int, bool) {
	if header == "" {
		return 0, defaultPage - 1, true
	}
	var first, last int
	n, err := fmt.Sscanf(header, "items=%d-%d", &first, &last)
	return first, last, err == nil && n == 2 && first >= 0 && last >= first && last-first < maxPage
}

// setFlag completes, closes or archives a task, or the reverse.
func setFlag(t map[string]any, flag string, on bool) {
	key := keyCompletedAt
	if flag == "archived" {
		key = keyArchivedAt
	} else {
		delete(t, keyClosed)
	}
	if !on {
		delete(t, key)
		return
	}
	t[key] = time.Now().UTC()
	if flag == keyClosed {
		t[keyClosed] = true
	}
}

func byID(list []map[string]any, id any) map[string]any {
	for _, one := range list {
		if one["id"] == id {
			return one
		}
	}
	return nil
}

func number(t map[string]any) int {
	n, _ := t[keyNumber].(int)
	return n
}
