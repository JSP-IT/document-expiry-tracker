package suitetasks

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/outbound"
)

func TestParseTargets(t *testing.T) {
	app, name, targets, ok := parseTargets([]byte(`{"contract": 1, "app": "employee-onboarding", "name": "Employee Onboarding",
		"targets": [
			{"id": "plan:4", "title": "Aino Example", "detail": "Starts 7.1.2027"},
			{"id": "plan:4", "title": "Duplicate"},
			{"id": "bad id", "title": "Space in the id"},
			{"id": "plan:5", "title": ""},
			{"id": "plan:6", "title": "Bell\u0007"},
			{"id": "plan:7", "title": "Detail of a wrong type", "detail": 7},
			{"id": "plan:8", "title": "<b>Escaped later</b>", "detail": null},
			"not an object"
		]}`))
	if !ok || app != "employee-onboarding" || name != "Employee Onboarding" {
		t.Fatalf("answer: %v %q %q", ok, app, name)
	}
	if len(targets) != 2 || targets[0] != (Target{ID: "plan:4", Title: "Aino Example", Detail: "Starts 7.1.2027"}) ||
		targets[1] != (Target{ID: "plan:8", Title: "<b>Escaped later</b>"}) {
		t.Errorf("targets: %+v", targets)
	}
	// Without a usable name, the app's id names it.
	if _, name, _, ok := parseTargets([]byte(`{"contract": 1, "app": "business-checklists", "name": "", "targets": []}`)); !ok || name != "Business Checklists" {
		t.Errorf("name: %q", name)
	}
	for _, bad := range []string{`[]`, `{"contract": 2, "app": "x", "targets": []}`, `{"contract": "1", "app": "x", "targets": []}`,
		`{"contract": 1, "app": "Bad App", "targets": []}`, `{"contract": 1, "app": "x"}`, `{"contract": 1, "app": "x", "targets": {}}`, `null`} {
		if _, _, _, ok := parseTargets([]byte(bad)); ok {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestParseTask(t *testing.T) {
	task, ok := parseTask([]byte(`{"contract": 1, "app": "business-checklists", "task": {"id": "checklist-981",
		"url": "https://checklists.example.com/checklists/981", "assignee": null, "extra": true}}`), "business-checklists")
	if !ok || task != (Task{ID: "checklist-981", URL: "https://checklists.example.com/checklists/981"}) {
		t.Errorf("task: %+v", task)
	}
	// A number id is read as text; a link that is not http or https is dropped.
	task, ok = parseTask([]byte(`{"contract": 1, "app": "x", "task": {"id": 42, "url": "javascript:alert(1)"}}`), "x")
	if !ok || task != (Task{ID: "42"}) {
		t.Errorf("task: %+v", task)
	}
	for _, bad := range []string{`{"contract": 1, "app": "y", "task": {"id": "1"}}`, `{"contract": 1, "app": "x", "task": {"id": ""}}`,
		`{"contract": 1, "app": "x"}`, `{"contract": 1, "app": "x", "task": {"id": "` + strings.Repeat("a", 201) + `"}}`} {
		if _, ok := parseTask([]byte(bad), "x"); ok {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestParseStatuses(t *testing.T) {
	tasks, ok := parseStatuses([]byte(`{"contract": 1, "app": "x", "tasks": [
		{"id": "a", "status": "done", "doneAt": "2026-12-14T15:20:00.123+02:00"},
		{"id": "b", "status": "open", "doneAt": "2026-12-14T13:20:00Z"},
		{"id": "c", "status": "cancelled"},
		{"id": "d", "status": "finished"},
		{"id": "e", "status": "done", "doneAt": "yesterday"},
		{"id": "a", "status": "open"}
	]}`), "x")
	if !ok || len(tasks) != 4 {
		t.Fatalf("statuses: %v %+v", ok, tasks)
	}
	if a := tasks["a"]; a.Status != "done" || !a.DoneAt.Equal(time.Date(2026, 12, 14, 13, 20, 0, 123e6, time.UTC)) || a.DoneAt.Location() != time.UTC {
		t.Errorf("a: %+v", a)
	}
	if tasks["b"].Status != "open" || !tasks["b"].DoneAt.IsZero() || tasks["c"].Status != "cancelled" || tasks["e"].Status != "done" || !tasks["e"].DoneAt.IsZero() {
		t.Errorf("statuses: %+v", tasks)
	}
	if _, ok := parseStatuses([]byte(`{"contract": 1, "app": "y", "tasks": []}`), "x"); ok {
		t.Error("another app's answer accepted")
	}
}

func TestNameForURL(t *testing.T) {
	for in, want := range map[string]string{"http://checklists:3000": "Business Checklists", "http://employee-onboarding.internal": "Employee Onboarding",
		"http://onboarding:8080": "Employee Onboarding", "https://tasks.example.com": "tasks.example.com"} {
		if got := NameForURL(in, "en"); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
	if got := NameForURL("http://checklists:3000", "fi"); got != "Tarkistuslistat" {
		t.Errorf("in Finnish: %q", got)
	}
}

func TestClientStates(t *testing.T) {
	var answer atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status := int(answer.Load())
		if status == http.StatusFound {
			http.Redirect(w, r, "https://elsewhere.example.com/", status)
			return
		}
		w.WriteHeader(status)
		if status == http.StatusOK {
			w.Write([]byte(`not json`))
		}
	}))
	defer srv.Close()
	c := &Client{URLs: []string{srv.URL}, Timeout: time.Second, Out: outbound.New(false)}
	for code, want := range map[int]State{http.StatusUnauthorized: SignIn, http.StatusForbidden: Forbidden, http.StatusNotFound: Unsupported,
		http.StatusMethodNotAllowed: Unsupported, http.StatusInternalServerError: Unavailable, http.StatusFound: Unavailable,
		http.StatusOK: Unavailable} {
		answer.Store(int32(code))
		if res := c.call(context.Background(), http.MethodGet, srv.URL+"/api/suite/tasks/targets", "token", "en", nil, nil); res.state != want {
			t.Errorf("%d: %s", code, res.state)
		}
	}
	// An app that does not answer as an app is not known: sending to it is refused without a call.
	answer.Store(http.StatusOK)
	if state, _ := c.Send(context.Background(), "token", "en", "business-checklists", Request{}, "k"); state != UnknownApp {
		t.Errorf("unknown app: %s", state)
	}
}
