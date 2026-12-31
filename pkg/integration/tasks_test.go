package integration_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

func TestTaskWrites(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, _ := newClient(t, fake, []string{"tasks:write", "pages:write"})
	ctx := t.Context()
	project, alice := fake.AddProject("Website"), fake.AddMember("Alice", "Martin")
	doing, done := fake.AddTaskStatus(project, "Doing", false), fake.AddTaskStatus(project, "Done", true)
	milestone := fake.AddMilestone(project, "Beta")
	fake.AddTaskLabel(project, "priority", "high")
	due := time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)

	task, err := c.CreateTask(ctx, project, integration.NewTask{
		Name: "Ship it", Description: "**Soon**", Assignee: alice, Status: doing, DueDate: &due,
		Milestone: milestone, Sprint: new(int32(3)), Labels: []string{"priority::high"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if task.Name != "Ship it" || task.Assignee != alice || task.Status != doing || !task.DueDate.Equal(due) ||
		task.Milestone != milestone || *task.Sprint != 3 || len(task.Labels) != 1 ||
		task.Labels[0].String() != "priority::high" || fake.TaskDescription(task.ID) != "**Soon**" {
		t.Fatalf("CreateTask answered %+v", task)
	}
	if _, err = c.SavePage(ctx, task.DescriptionDocument, integration.PageContent{Markdown: "Later"}, 0); err != nil ||
		fake.TaskDescription(task.ID) != "Later" || len(fake.Pages()) != 0 {
		t.Fatalf("the description is %q, %v", fake.TaskDescription(task.ID), err)
	}

	// Only what is given changes.
	task, err = c.UpdateTask(ctx, project, task.ID, integration.TaskEdit{Name: "Ship it now", Status: &done})
	if err != nil || task.Name != "Ship it now" || task.Assignee != alice || task.CompletedAt == nil {
		t.Fatalf("UpdateTask answered %+v, %v", task, err)
	}
	task, err = c.UpdateTask(ctx, project, task.ID, integration.TaskEdit{
		Assignee: new(""), Status: new(""), Milestone: new(""), Sprint: new(int32(0)), DueDate: &time.Time{},
		Labels: []string{},
	})
	if err != nil || task.Assignee != "" || task.Status != "" || task.Milestone != "" || task.Sprint != nil ||
		task.DueDate != nil || len(task.Labels) != 0 || task.CompletedAt != nil || task.Name != "Ship it now" {
		t.Fatalf("UpdateTask answered %+v, %v", task, err)
	}
}

func TestMoveTask(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, _ := newClient(t, fake, []string{"tasks:write"})
	ctx, project := t.Context(), fake.AddProject("Website")
	doing := fake.AddTaskStatus(project, "Doing", false)
	task, err := c.CreateTask(ctx, project, integration.NewTask{Name: "Ship it"})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := c.CreateTask(ctx, project, integration.NewTask{Name: "Test it"})
	if err != nil {
		t.Fatal(err)
	}
	sub, err = c.MoveTask(ctx, project, sub.ID, integration.TaskMove{ParentTask: &task.ID, Status: &doing})
	if err != nil || sub.ParentTask != task.ID || sub.Status != doing {
		t.Fatalf("MoveTask answered %+v, %v", sub, err)
	}
}

func TestTaskRefusals(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, _ := newClient(t, fake, []string{"tasks:write"})
	reader, _ := newClient(t, fake, []string{"tasks:read"})
	ctx, project := t.Context(), fake.AddProject("Website")
	task, _ := fake.AddTask(project, "Ship it")["id"].(string)

	_, err := c.CreateTask(ctx, integrationtest.NewID(), integration.NewTask{Name: "x"})
	if !errors.Is(err, integration.ErrNotFound) {
		t.Errorf("an unknown project answered %v", err)
	}
	_, err = c.UpdateTask(ctx, project, task, integration.TaskEdit{Status: new(integrationtest.NewID())})
	if !errors.Is(err, integration.ErrNotFound) {
		t.Errorf("an unknown status answered %v", err)
	}
	_, err = c.CreateTask(ctx, project, integration.NewTask{Name: "x", Labels: []string{"priority::none"}})
	if apiErr, ok := errors.AsType[*integration.APIError](err); !ok || apiErr.Type != "InvalidRequest" {
		t.Errorf("an unknown label answered %v", err)
	}
	if _, err = reader.CreateTask(ctx, project, integration.NewTask{Name: "x"}); !errors.Is(err, integration.ErrScope) {
		t.Errorf("without tasks:write, CreateTask answered %v", err)
	}
	if got, errGet := c.GetTask(ctx, project, task); errGet != nil || got.Name != "Ship it" || got.Status != "" {
		t.Errorf("a refused change left %+v, %v", got, errGet)
	}
}

func TestTaskStates(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, _ := newClient(t, fake, []string{"tasks:write"})
	ctx, project := t.Context(), fake.AddProject("Website")
	parent, err := c.CreateTask(ctx, project, integration.NewTask{Name: "Ship it"})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := c.CreateTask(ctx, project, integration.NewTask{Name: "Test it", ParentTask: parent.ID})
	if err != nil {
		t.Fatal(err)
	}
	// check reads both tasks after a call.
	check := func(call string, err error, want func(parent, sub *integration.Task) bool) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s answered %v", call, err)
		}
		p, errParent := c.GetTask(ctx, project, parent.ID)
		s, errSub := c.GetTask(ctx, project, sub.ID)
		if err = errors.Join(errParent, errSub); err != nil {
			t.Fatal(err)
		}
		if !want(p, s) {
			t.Fatalf("after %s: %+v, %+v", call, p, s)
		}
	}
	_, err = c.CompleteTask(ctx, project, parent.ID, false)
	check("CompleteTask", err, func(p, s *integration.Task) bool {
		return p.CompletedAt != nil && !p.Closed && s.CompletedAt == nil
	})
	_, err = c.CloseTask(ctx, project, parent.ID, true)
	check("CloseTask", err, func(p, s *integration.Task) bool { return p.Closed && s.Closed })
	_, err = c.ReopenTask(ctx, project, parent.ID)
	check("ReopenTask", err, func(p, s *integration.Task) bool {
		return p.CompletedAt == nil && !p.Closed && s.Closed
	})
	_, err = c.ArchiveTask(ctx, project, parent.ID)
	check("ArchiveTask", err, func(p, s *integration.Task) bool { return p.ArchivedAt != nil && s.ArchivedAt != nil })
	_, err = c.UnarchiveTask(ctx, project, parent.ID)
	check("UnarchiveTask", err, func(p, s *integration.Task) bool { return p.ArchivedAt == nil && s.ArchivedAt == nil })
}

func TestTaskLists(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, _ := newClient(t, fake, []string{"tasks:write"})
	ctx, project := t.Context(), fake.AddProject("Website")
	doing := fake.AddTaskStatus(project, "Doing", false)
	for _, name := range []string{"One", "Two", "Three"} {
		fake.AddTask(project, name)
	}
	fake.AddTask(fake.AddProject("Other"), "Elsewhere")

	two, err := c.GetTaskByNumber(ctx, 2)
	if err != nil || two.Name != "Two" {
		t.Fatalf("GetTaskByNumber answered %+v, %v", two, err)
	}
	if _, err = c.UpdateTask(ctx, project, two.ID, integration.TaskEdit{Status: &doing}); err != nil {
		t.Fatal(err)
	}
	for want, query := range map[string]integration.TasksQuery{
		"Three Two One": {},
		"Two One":       {Offset: 1, Limit: 2},
		"Two":           {Statuses: []string{doing}},
		"Three One":     {WithStatus: new(false)},
		"Three":         {Text: "thr"},
	} {
		tasks, errList := c.ListTasks(ctx, project, query)
		names := make([]string, len(tasks))
		for n, task := range tasks {
			names[n] = task.Name
		}
		if got := strings.Join(names, " "); errList != nil || got != want {
			t.Errorf("ListTasks(%+v) answered %q, %v, want %q", query, got, errList, want)
		}
	}
}

// TestProjectLists lists what a bot chooses from to write a task.
func TestProjectLists(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, _ := newClient(t, fake, []string{"tasks:read"})
	ctx, project := t.Context(), fake.AddProject("Website")
	doing, milestone := fake.AddTaskStatus(project, "Doing", false), fake.AddMilestone(project, "Beta")
	fake.AddTaskLabel(project, "priority", "high")
	fake.AddTaskLabel(project, "priority", "low")
	fake.AddProject("Other")

	if got, errList := c.ListProjects(ctx); errList != nil || len(got) != 2 || got[1].ID != project {
		t.Errorf("ListProjects answered %+v, %v", got, errList)
	}
	if got, errList := c.ListTaskStatuses(ctx, project); errList != nil || len(got) != 1 || got[0].ID != doing {
		t.Errorf("ListTaskStatuses answered %+v, %v", got, errList)
	}
	if got, errList := c.ListMilestones(ctx, project); errList != nil || len(got) != 1 || got[0].ID != milestone {
		t.Errorf("ListMilestones answered %+v, %v", got, errList)
	}
	if got, errList := c.ListTaskLabels(ctx, project); errList != nil || len(got) != 1 || len(got[0].Values) != 2 {
		t.Errorf("ListTaskLabels answered %+v, %v", got, errList)
	}
}

// TestTasksQuery checks the query string, whose filters the fake server does
// not all know.
func TestTasksQuery(t *testing.T) {
	var got url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token":"t","token_type":"Bearer","expires_in":3600}`))
			return
		}
		got = r.URL.Query()
		_, _ = w.Write([]byte(`{"list":[]}`))
	}))
	defer srv.Close()
	c := integration.NewClient(integration.Installation{
		ID: "i", ClientSecret: "s", APIURL: srv.URL, TokenURL: srv.URL + "/token",
	}, integration.WithHTTPClient(srv.Client()))
	at := time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
	_, err := c.ListTasks(t.Context(), "p", integration.TasksQuery{
		Text: "ship", ParentTask: "t", TopLevelOnly: true, Assignees: []string{"a", "b"}, Assigned: new(false),
		Statuses: []string{"s"}, WithStatus: new(true), Milestones: []string{"m"}, Sprints: []string{"current"},
		Labels: "priority::high", DueAfter: at, DueBefore: at.AddDate(0, 0, 1), Completed: true, Archived: true,
		Order: integration.TaskOrderDueDate, Reverse: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	const want = "archived=true&assigned=false&assignee=a&assignee=b&completed=true&due_after=2027-01-04T09%3A00%3A00Z" +
		"&due_before=2027-01-05T09%3A00%3A00Z&labels=priority%3A%3Ahigh&milestone=m&name=ship&order=due_date" +
		"&order_desc=true&parent_task=t&sprint=current&status=s&top_level_only=true&with_status=true"
	if got.Encode() != want {
		t.Errorf("asked %s", got.Encode())
	}
}

// TestTaskEditJSON checks what is kept is left out, and what is removed null.
func TestTaskEditJSON(t *testing.T) {
	for want, v := range map[string]any{
		`{}`: integration.TaskEdit{},
		`{"assignee":null,"due_date":null,"labels":[],"sprint":null,"status":"s"}`: integration.TaskEdit{
			Assignee: new(""), Status: new("s"), Sprint: new(int32(0)), DueDate: &time.Time{}, Labels: []string{},
		},
		`{"after":"t","parent_task":null,"reopen":true}`: integration.TaskMove{
			ParentTask: new(""), After: "t", Reopen: true,
		},
	} {
		if got, err := json.Marshal(v); err != nil || string(got) != want {
			t.Errorf("%+v is written %s, %v, want %s", v, got, err, want)
		}
	}
}
