package realtime_test

import (
	"encoding/json"
	"testing"
	"time"

	"busypeople.tech/server/pkg/realtime"
)

func TestFrame_ProjectEvent(t *testing.T) {
	f := realtime.Frame{Type: realtime.FrameProjectEvent, Workspace: "w",
		Data: json.RawMessage(`{"type":"task.updated","project":"p","data":{"id":"t","parent_task":"pt"}}`)}
	e, err := f.ProjectEvent()
	if err != nil {
		t.Fatal(err)
	}
	if e.Type != realtime.TaskUpdated || e.Project != "p" {
		t.Errorf("event %+v", e)
	}
	c, err := e.Change()
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != "t" || c.ParentTask != "pt" || c.Sprint != nil {
		t.Errorf("change %+v", c)
	}
	if _, err = (realtime.Frame{Type: realtime.FrameChatEvent}).ProjectEvent(); err == nil {
		t.Error("a chat.event reads as a project event")
	}
	if c, err = (realtime.ProjectEvent{Type: "labels.changed"}).Change(); err != nil ||
		c != (realtime.ProjectChange{}) {
		t.Errorf("no data: %+v, %v", c, err)
	}
}

func TestFrame_Presence(t *testing.T) {
	p, err := realtime.Frame{Type: realtime.FramePresence, Workspace: "w",
		Data: json.RawMessage(`{"user":"u","status":"away","auto":true}`)}.Presence()
	if err != nil || p.User != "u" || p.Status != realtime.StatusAway || !p.Auto || p.LastSeen != nil {
		t.Errorf("auto away %+v, %v", p, err)
	}
	p, err = realtime.Frame{Type: realtime.FramePresence,
		Data: json.RawMessage(`{"user":"u","status":"offline","last_seen":"2026-12-20T12:00:00Z"}`)}.Presence()
	if err != nil || p.Status != realtime.StatusOffline || p.Auto || p.LastSeen == nil ||
		!p.LastSeen.Equal(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)) {
		t.Errorf("offline %+v, %v", p, err)
	}
	if _, err = (realtime.Frame{Type: realtime.FrameTyping}).Presence(); err == nil {
		t.Error("a typing frame reads as a presence")
	}
}

func TestFrame_documents(t *testing.T) {
	e, err := realtime.Frame{Type: realtime.FrameDocumentEvent,
		Data: json.RawMessage(`{"type":"document.moved","data":{"document":"d","folders":["a","b"],"root":true}}`),
	}.DocumentEvent()
	if err != nil || e.Type != "document.moved" || e.Data.Document != "d" || len(e.Data.Folders) != 2 || !e.Data.Root {
		t.Errorf("document event %+v, %v", e, err)
	}

	s, err := realtime.Frame{Type: realtime.FrameDocumentSteps,
		Data: json.RawMessage(`{"document":"d","version":12,"client_id":"c"}`)}.DocumentSteps()
	if err != nil || s.Document != "d" || s.Version != 12 || s.ClientID != "c" {
		t.Errorf("steps %+v, %v", s, err)
	}

	ed, err := realtime.Frame{Type: realtime.FrameDocumentEditors,
		Data: json.RawMessage(`{"document":"d","editors":["u1","u2"]}`)}.DocumentEditors()
	if err != nil || ed.Document != "d" || len(ed.Editors) != 2 {
		t.Errorf("editors %+v, %v", ed, err)
	}

	a, err := realtime.Frame{Type: realtime.FrameDocumentAwareness,
		Data: json.RawMessage(`{"document":"d","user":"u","client_id":"c","state":{"x":1}}`)}.DocumentAwareness()
	if err != nil || a.User != "u" || string(a.State) != `{"x":1}` {
		t.Errorf("awareness %+v, %v", a, err)
	}

	if _, err = (realtime.Frame{Type: realtime.FrameDocumentSteps, Data: json.RawMessage(`nope`)}).DocumentSteps(); err == nil {
		t.Error("unreadable data: no error")
	}
}

func TestFrame_NotificationsRead(t *testing.T) {
	r, err := realtime.Frame{Type: realtime.FrameNotificationsRead, Workspace: "w",
		Data: json.RawMessage(`{"ids":["a","b"]}`)}.NotificationsRead()
	if err != nil || len(r.IDs) != 2 || r.All {
		t.Errorf("some read %+v, %v", r, err)
	}
	r, err = realtime.Frame{Type: realtime.FrameNotificationsRead,
		Data: json.RawMessage(`{"all":true}`)}.NotificationsRead()
	if err != nil || len(r.IDs) != 0 || !r.All {
		t.Errorf("all read %+v, %v", r, err)
	}
}
