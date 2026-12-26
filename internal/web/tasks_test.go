package web

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/outbound"
	"github.com/JSP-IT/document-expiry-tracker/internal/sso"
	"github.com/JSP-IT/document-expiry-tracker/internal/sso/ssotest"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

// fakeTaskApp is an app that takes tasks (Business Checklists or Employee Onboarding): it records the calls and
// answers "METHOD path" with the answer set for it, 404 otherwise.
type fakeTaskApp struct {
	*httptest.Server
	mu      sync.Mutex
	calls   []taskCall
	answers map[string]fakeAnswer
}

type taskCall struct {
	method, path, query, auth, key, lang string
	body                                 map[string]any
}

type fakeAnswer struct {
	status int
	body   string
}

func newFakeTaskApp(t *testing.T) *fakeTaskApp {
	a := &fakeTaskApp{answers: map[string]fakeAnswer{}}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := taskCall{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, auth: r.Header.Get("Authorization"),
			key: r.Header.Get("Idempotency-Key"), lang: r.Header.Get("Accept-Language")}
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			json.Unmarshal(b, &c.body)
		}
		a.mu.Lock()
		a.calls = append(a.calls, c)
		answer, ok := a.answers[r.Method+" "+r.URL.Path]
		a.mu.Unlock()
		if !ok {
			answer = fakeAnswer{status: http.StatusNotFound, body: `{"error":"not_found","message":"Not found"}`}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(answer.status)
		w.Write([]byte(answer.body))
	}))
	t.Cleanup(a.Close)
	return a
}

func (a *fakeTaskApp) answer(route string, status int, body string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.answers[route] = fakeAnswer{status, body}
}

func (a *fakeTaskApp) log(method, path string) []taskCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []taskCall
	for _, c := range a.calls {
		if c.method == method && c.path == path {
			out = append(out, c)
		}
	}
	return out
}

const (
	checklistTargets = `{"contract": 1, "app": "business-checklists", "name": "Business Checklists",
		"targets": [{"id": "new", "title": "New one-off checklist", "detail": "A checklist with the task as its only item"}]}`
	onboardingTargets = `{"contract": 1, "app": "employee-onboarding", "name": "Employee Onboarding",
		"targets": [{"id": "plan:4", "title": "Aino Example", "detail": "Starts 7.1.2027"}]}`
	checklistTask = `{"contract": 1, "app": "business-checklists", "task": {"id": "checklist-981", "title": "Renew",
		"url": "https://checklists.example.com/checklists/981", "assignee": "admin@example.com"}}`
)

// newTaskEnv is a tracker with single sign-on and SUITE_TASK_URLS (without SUITE_URL), and the two apps.
func newTaskEnv(t *testing.T) (*env, *ssotest.Provider, *fakeTaskApp, *fakeTaskApp) {
	t.Helper()
	p := ssotest.New(t)
	checklists, onboarding := newFakeTaskApp(t), newFakeTaskApp(t)
	checklists.answer("GET /api/suite/tasks/targets", http.StatusOK, checklistTargets)
	onboarding.answer("GET /api/suite/tasks/targets", http.StatusOK, onboardingTargets)
	e := newEnvWith(t, func(c *Config) {
		c.BaseURL = "http://documents.example.test"
		c.SSO = sso.New(sso.Config{Issuer: p.URL, ClientID: clientID, ClientSecret: "secret",
			RedirectURL: c.BaseURL + "/auth/oidc/callback"}, outbound.New(false))
		c.SuiteTaskURLs = []string{checklists.URL + "/", onboarding.URL}
	})
	return e, p, checklists, onboarding
}

func adminSignIn(t *testing.T, e *env, p *ssotest.Provider) *client {
	t.Helper()
	return barSignIn(t, e, p, ssotest.Person("sub-admin", "admin@example.com", clientID, "admin"))
}

func (c *client) refreshTasks(docID int64) (*http.Response, string) {
	req, _ := http.NewRequest(http.MethodPost, c.e.ts.URL+"/documents/"+strconv.FormatInt(docID, 10)+"/task-status", nil)
	req.Header.Set("X-CSRF-Token", c.csrf)
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Target", "sent-tasks")
	return c.do(req)
}

func TestSendAsTask(t *testing.T) {
	e, p, checklists, onboarding := newTaskEnv(t)
	ctx := context.Background()
	c := adminSignIn(t, e, p)
	doc, err := e.st.DocumentByID(ctx, e.expired, store.Viewer{Admin: true})
	if err != nil {
		t.Fatal(err)
	}
	page := fmt.Sprintf("/documents/%d", doc.ID)
	old, _ := e.st.Renewals(ctx, doc.ID)
	renewalsBefore := len(old)
	if _, body := c.get(page); !strings.Contains(body, `href="`+page+`/task"`) || strings.Contains(body, "task-status") {
		t.Error("the expired document does not offer sending its renewal as a task")
	}

	// The page lists every app's targets, asked with the person's own token, in their language.
	resp, body := c.get(page + "/task")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("task page: status %d", resp.StatusCode)
	}
	for _, want := range []string{"Renew " + html.EscapeString(doc.Title), "Business Checklists", "New one-off checklist", "Employee Onboarding", "Aino Example",
		`value="business-checklists/new"`, `value="employee-onboarding/plan:4"`, `name="due" value="2026-12-06"`} {
		if !strings.Contains(body, want) {
			t.Errorf("task page lacks %s", want)
		}
	}
	checkPage(t, "task page", body)
	for _, a := range []*fakeTaskApp{checklists, onboarding} {
		if calls := a.log(http.MethodGet, "/api/suite/tasks/targets"); len(calls) != 1 || calls[0].auth != "Bearer "+p.LastAccessToken() || calls[0].lang != "en" {
			t.Errorf("targets calls: %+v", calls)
		}
	}

	// Sending creates the task with an idempotency key, and the document shows it.
	checklists.answer("POST /api/suite/tasks", http.StatusCreated, checklistTask)
	resp = c.post(page+"/task", url.Values{"target": {"business-checklists/new"}, "due": {"2026-12-20"}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != page+"?notice=task_sent" {
		t.Fatalf("send: status %d, location %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	posts := checklists.log(http.MethodPost, "/api/suite/tasks")
	wantKey := fmt.Sprintf("document-expiry-tracker:renewal:%d-%s-%s:business-checklists", doc.ID,
		strings.ReplaceAll(doc.ExpiryDate.String(), "-", ""), strconv.FormatInt(doc.CreatedAt.Unix(), 36))
	if len(posts) != 1 || posts[0].key != wantKey || posts[0].auth != "Bearer "+p.LastAccessToken() {
		t.Fatalf("task posts: %+v (want key %s)", posts, wantKey)
	}
	b := posts[0].body
	source, _ := b["source"].(map[string]any)
	detail, _ := b["detail"].(string)
	if b["target"] != "new" || b["title"] != "Renew "+doc.Title || b["due"] != "2026-12-20" || source["app"] != "document-expiry-tracker" ||
		source["title"] != doc.Title || source["url"] != "http://documents.example.test"+page ||
		!strings.Contains(detail, "Expired on "+i18nDate(doc.ExpiryDate)) || !strings.Contains(detail, "record the new expiry date") {
		t.Errorf("task body: %+v", b)
	}
	if doc.ResponsibleID > 0 {
		u, _ := e.st.UserByID(ctx, doc.ResponsibleID)
		if b["assignee"] != u.Email {
			t.Errorf("assignee %v, want %s", b["assignee"], u.Email)
		}
	} else if b["assignee"] != nil {
		t.Errorf("assignee %v without a responsible person", b["assignee"])
	}
	_, body = c.get(page + "?notice=task_sent")
	for _, want := range []string{"The renewal was sent as a task.", `<a href="https://checklists.example.com/checklists/981" target="_blank" rel="noopener noreferrer">Sent as a task to Business Checklists: Renew ` + html.EscapeString(doc.Title),
		"(opens in a new tab)", `hx-post="` + page + `/task-status"`, "Sent 6 Dec 2026 by Test sub-admin"} {
		if !strings.Contains(body, want) {
			t.Errorf("document page lacks %s", want)
		}
	}
	checkPage(t, "document with a task", body)
	// In Finnish the other app has its Finnish name, although the saved name is English.
	if err := e.st.SetLanguage(ctx, e.admin, "fi"); err != nil {
		t.Fatal(err)
	}
	if _, body := c.get(page); !strings.Contains(body, "Lähetetty tehtäväksi sovellukseen Tarkistuslistat: ") || strings.Contains(body, "Business Checklists") {
		t.Error("the Finnish document page has the English name of the other app")
	}
	if err := e.st.SetLanguage(ctx, e.admin, "en"); err != nil {
		t.Fatal(err)
	}

	// Sending again gives the same task there and changes nothing here.
	checklists.answer("POST /api/suite/tasks", http.StatusOK, checklistTask)
	c.post(page+"/task", url.Values{"target": {"business-checklists/new"}, "due": {""}})
	posts = checklists.log(http.MethodPost, "/api/suite/tasks")
	tasks, _ := e.st.DocumentTasks(ctx, doc.ID)
	if len(posts) != 2 || posts[1].key != wantKey || posts[1].body["due"] != nil || len(tasks) != 1 || tasks[0].TaskID != "checklist-981" {
		t.Errorf("repeat: posts %d, tasks %+v", len(posts), tasks)
	}
	if _, body := c.get(page + "/task"); !strings.Contains(body, "Already sent here") {
		t.Error("the page does not tell that the renewal was sent already")
	}

	// A renewal sent by an earlier version, whose key had no time, keeps that key.
	sent := tasks[0]
	sent.SendKey = ""
	if err := e.st.SaveDocumentTask(ctx, sent, doc.ResponsibleID); err != nil {
		t.Fatal(err)
	}
	c.post(page+"/task", url.Values{"target": {"business-checklists/new"}, "due": {""}})
	posts = checklists.log(http.MethodPost, "/api/suite/tasks")
	if want := taskKey(doc.ID, doc.ExpiryDate, time.Time{}, "business-checklists"); len(posts) != 3 || posts[2].key != want {
		t.Errorf("earlier key: posts %+v, want %s", posts, want)
	}

	// The status is asked when the page asks for it, at most once a minute per task.
	checklists.answer("GET /api/suite/tasks", http.StatusOK, `{"contract": 1, "app": "business-checklists", "tasks": [{"id": "checklist-981", "status": "open", "doneAt": null}]}`)
	resp, body = c.refreshTasks(doc.ID)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "Not done yet") || strings.Contains(body, "hx-post") || strings.Contains(body, "<html") {
		t.Errorf("refresh: status %d: %s", resp.StatusCode, body)
	}
	if gets := checklists.log(http.MethodGet, "/api/suite/tasks"); len(gets) != 1 || gets[0].query != "ids=checklist-981" {
		t.Errorf("status calls: %+v", gets)
	}
	c.refreshTasks(doc.ID)
	if gets := checklists.log(http.MethodGet, "/api/suite/tasks"); len(gets) != 1 {
		t.Errorf("asked again within a minute: %d calls", len(gets))
	}
	if _, body := c.get(page); strings.Contains(body, "task-status") {
		t.Error("the page asks for the status again within a minute")
	}

	// A task done there shows as done, and the document is not renewed by itself.
	e.srv.Now = func() time.Time { return testNow.Add(2 * time.Minute) }
	checklists.answer("GET /api/suite/tasks", http.StatusOK, `{"contract": 1, "app": "business-checklists", "tasks": [{"id": "checklist-981", "status": "done", "doneAt": "2026-12-06T09:30:00Z"}]}`)
	_, body = c.refreshTasks(doc.ID)
	if !strings.Contains(body, "Done 6 Dec 2026") || !strings.Contains(body, "Record the renewal below with the new expiry date") {
		t.Errorf("done task: %s", body)
	}
	after, _ := e.st.DocumentByID(ctx, doc.ID, store.Viewer{Admin: true})
	if renewals, _ := e.st.Renewals(ctx, doc.ID); !after.ExpiryDate.Equal(doc.ExpiryDate) || len(renewals) != renewalsBefore {
		t.Errorf("the document changed: %+v", after)
	}
	// A done task is not asked about again.
	e.srv.Now = func() time.Time { return testNow.Add(10 * time.Minute) }
	c.refreshTasks(doc.ID)
	if gets := checklists.log(http.MethodGet, "/api/suite/tasks"); len(gets) != 2 {
		t.Errorf("status calls after done: %d", len(gets))
	}

	// After the renewal is recorded, the next expiry date can be sent again as a new task.
	e.srv.Now = func() time.Time { return testNow }
	c.post(page+"/renew", url.Values{"renewed_on": {"2026-12-06"}, "issue_date": {"2026-12-06"}, "expiry_date": {"2026-12-10"}})
	renewed, _ := e.st.DocumentByID(ctx, doc.ID, store.Viewer{Admin: true})
	if !renewed.ExpiryDate.Equal(domain.MustDate("2026-12-10")) {
		t.Fatalf("renewal not recorded: %s", renewed.ExpiryDate)
	}
	_, body = c.get(page)
	if !strings.Contains(body, "for the expiry date "+i18nDate(doc.ExpiryDate)) || strings.Contains(body, "Record the renewal below") {
		t.Error("the earlier task is not shown as one of the earlier expiry date")
	}
	checklists.answer("POST /api/suite/tasks", http.StatusCreated, strings.ReplaceAll(checklistTask, "981", "982"))
	c.post(page+"/task", url.Values{"target": {"business-checklists/new"}})
	posts = checklists.log(http.MethodPost, "/api/suite/tasks")
	if tasks, _ := e.st.DocumentTasks(ctx, doc.ID); len(tasks) != 2 || posts[len(posts)-1].key == wantKey {
		t.Errorf("new expiry date: tasks %+v", tasks)
	}
}

// i18nDate is a date as the English pages write it.
func i18nDate(d domain.Date) string {
	months := []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	return fmt.Sprintf("%d %s %d", d.Day(), months[d.Month()-1], d.Year())
}

func TestSendAsTaskFailures(t *testing.T) {
	e, p, checklists, onboarding := newTaskEnv(t)
	ctx := context.Background()
	c := adminSignIn(t, e, p)
	page := fmt.Sprintf("/documents/%d", e.expired)
	send := func() (*http.Response, string) {
		return c.postBody(page+"/task", url.Values{"target": {"business-checklists/new"}, "due": {"2026-12-20"}})
	}
	nothingStored := func(what string) {
		t.Helper()
		if tasks, _ := e.st.DocumentTasks(ctx, e.expired); len(tasks) != 0 {
			t.Errorf("%s: a task was stored: %+v", what, tasks)
		}
	}
	for _, f := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"unavailable", http.StatusServiceUnavailable, `{}`, "Business Checklists is not reachable right now. Nothing was sent"},
		{"forbidden", http.StatusForbidden, `{"error":"forbidden","message":"No"}`, "You are not allowed to add tasks in Business Checklists."},
		{"target gone", http.StatusNotFound, `{"error":"not_found","message":"No such target"}`, "That place no longer exists in Business Checklists."},
		{"sign in", http.StatusUnauthorized, `{}`, "Your sign-in for other apps has ended."},
		{"wrong shape", http.StatusCreated, `{"contract": 1, "app": "employee-onboarding", "task": {"id": "x"}}`, "Business Checklists is not reachable right now."},
		{"not JSON", http.StatusCreated, `<html>`, "Business Checklists is not reachable right now."},
	} {
		checklists.answer("POST /api/suite/tasks", f.status, f.body)
		resp, body := send()
		if resp.StatusCode != http.StatusOK || !strings.Contains(body, f.want) {
			t.Errorf("%s: status %d, page lacks %q", f.name, resp.StatusCode, f.want)
		}
		checkPage(t, f.name, body)
		nothingStored(f.name)
	}

	// Invalid input is refused before anything is sent.
	before := len(checklists.log(http.MethodPost, "/api/suite/tasks"))
	for _, f := range []struct {
		form url.Values
		want string
	}{
		{url.Values{"target": {""}}, "Choose where the task goes."},
		{url.Values{"target": {"Bad App/new"}}, "Choose where the task goes."},
		{url.Values{"target": {"business-checklists/bad id"}}, "Choose where the task goes."},
		{url.Values{"target": {"business-checklists/new"}, "due": {"2026-12-05"}}, "The due date cannot be in the past."},
		{url.Values{"target": {"business-checklists/new"}, "due": {"next week"}}, "Enter a valid date."},
	} {
		resp, body := c.postBody(page+"/task", f.form)
		if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, f.want) {
			t.Errorf("%v: status %d, page lacks %q", f.form, resp.StatusCode, f.want)
		}
	}
	if n := len(checklists.log(http.MethodPost, "/api/suite/tasks")); n != before {
		t.Errorf("invalid input was sent: %d posts", n-before)
	}
	// An app that is not configured is not called.
	if _, body := c.postBody(page+"/task", url.Values{"target": {"office-booking/new"}}); !strings.Contains(body, "is not reachable right now") {
		t.Error("an unknown app was not refused")
	}
	nothingStored("unknown app")

	// One app down or refusing the token does not hide the other.
	onboarding.Close()
	checklists.answer("GET /api/suite/tasks/targets", http.StatusUnauthorized, `{}`)
	_, body := c.get(page + "/task")
	if !strings.Contains(body, "is not reachable right now.") || !strings.Contains(body, "Sign in again") ||
		!strings.Contains(body, "/auth/oidc/login?next=%2Fdocuments%2F"+strconv.FormatInt(e.expired, 10)+"%2Ftask") {
		t.Errorf("one app down and one refusing: %s", body)
	}
	checklists.answer("GET /api/suite/tasks/targets", http.StatusOK, checklistTargets)
	if _, body := c.get(page + "/task"); !strings.Contains(body, "New one-off checklist") || !strings.Contains(body, "is not reachable right now.") {
		t.Error("the app that answers is hidden by the one that is down")
	}
	// The tracker's own pages still work.
	if resp, _ := c.get(page); resp.StatusCode != http.StatusOK {
		t.Errorf("document page: status %d", resp.StatusCode)
	}

	// The status of a task whose app is down stays as it was, and is asked again only after a minute.
	if err := e.st.SaveDocumentTask(ctx, store.DocumentTask{DocumentID: e.expired, ExpiryDate: domain.MustDate("2026-12-01"), App: "employee-onboarding",
		AppName: "Employee Onboarding", TaskID: "task-7", Title: "Renew"}, e.admin); err != nil {
		t.Fatal(err)
	}
	if resp, _ := c.refreshTasks(e.expired); resp.StatusCode != http.StatusOK {
		t.Errorf("refresh with the app down: status %d", resp.StatusCode)
	}
	tasks, _ := e.st.DocumentTasks(ctx, e.expired)
	if len(tasks) != 1 || tasks[0].Status != "" || tasks[0].CheckedAt.IsZero() {
		t.Errorf("after a failed status check: %+v", tasks)
	}
}

func TestSendAsTaskHiddenAndAccess(t *testing.T) {
	// Without single sign-on: no button, and the routes do not exist.
	plain := newEnvWith(t, func(c *Config) { c.SuiteTaskURLs = []string{"http://checklists:3000"} })
	if plain.srv.tasks != nil || plain.srv.tokens != nil {
		t.Error("the feature is on without single sign-on")
	}
	admin := plain.login("admin@example.com")
	page := fmt.Sprintf("/documents/%d", plain.expired)
	if _, body := admin.get(page); strings.Contains(body, page+"/task") || strings.Contains(body, "Send the renewal as a task") {
		t.Error("without single sign-on: the button is shown")
	}
	if resp, _ := admin.get(page + "/task"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("without single sign-on: status %d", resp.StatusCode)
	}
	if resp := admin.post(page+"/task-status", url.Values{}); resp.StatusCode != http.StatusNotFound {
		t.Errorf("status without single sign-on: status %d", resp.StatusCode)
	}

	// With single sign-on but without SUITE_TASK_URLS: no button either.
	ssoEnv, p := newSSOEnv(t, true)
	c := adminSignIn(t, ssoEnv, p)
	if _, body := c.get(page); strings.Contains(body, page+"/task") {
		t.Error("without SUITE_TASK_URLS: the button is shown")
	}
	if resp, _ := c.get(page + "/task"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("without SUITE_TASK_URLS: status %d", resp.StatusCode)
	}

	e, p, checklists, _ := newTaskEnv(t)
	// The tokens are kept for the calls without SUITE_URL, and forgotten at sign-out.
	c = adminSignIn(t, e, p)
	if e.srv.bar != nil || !e.srv.tokens.Has(c.sessionKey()) {
		t.Error("the token is not kept for sending tasks")
	}
	// The form needs the CSRF token.
	resp, _ := c.postBody(page+"/task", url.Values{"target": {"business-checklists/new"}, "csrf": {"wrong"}})
	if resp.StatusCode != http.StatusForbidden || len(checklists.log(http.MethodPost, "/api/suite/tasks")) != 0 {
		t.Errorf("without the CSRF token: status %d", resp.StatusCode)
	}
	key := c.sessionKey()
	c.post("/logout", url.Values{})
	if e.srv.tokens.Has(key) {
		t.Error("the token outlived the session")
	}

	// A viewer may not send tasks.
	viewer := barSignIn(t, e, p, ssotest.Person("sub-viewer", "viewer@example.com", clientID, "viewer"))
	if _, body := viewer.get(page); strings.Contains(body, page+"/task") {
		t.Error("a viewer is offered the button")
	}
	if resp, _ := viewer.get(page + "/task"); resp.StatusCode != http.StatusForbidden {
		t.Errorf("viewer: status %d", resp.StatusCode)
	}
	if resp, _ := viewer.refreshTasks(e.expired); resp.StatusCode != http.StatusForbidden {
		t.Errorf("viewer status refresh: status %d", resp.StatusCode)
	}

	// A valid document has nothing to renew yet: no button, and the page goes back to the document.
	editor := barSignIn(t, e, p, ssotest.Person("sub-editor", "editor@example.com", clientID, "editor"))
	docs, _ := e.st.Documents(context.Background(), store.Filter{Today: testDay(), Status: domain.StatusValid}, store.Viewer{UserID: e.editor})
	if len(docs) == 0 {
		t.Fatal("no valid document")
	}
	valid := fmt.Sprintf("/documents/%d", docs[0].ID)
	if _, body := editor.get(valid); strings.Contains(body, valid+"/task") {
		t.Error("a valid document offers the button")
	}
	if resp, _ := editor.get(valid + "/task"); resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != valid {
		t.Errorf("valid document: status %d", resp.StatusCode)
	}
	// The editor's page is in Finnish.
	resp, body := editor.get(page + "/task")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "Lähetä uusiminen tehtäväksi") || !strings.Contains(body, "Uusittava: ") {
		t.Errorf("Finnish task page: status %d", resp.StatusCode)
	}
	checkPage(t, "Finnish task page", body)

	// A password sign-in has no token: the page asks to sign in again and no app is called.
	calls := len(checklists.log(http.MethodGet, "/api/suite/tasks/targets"))
	pw := e.login("admin@example.com")
	if _, body := pw.get(page + "/task"); !strings.Contains(body, "Sign in again") || strings.Contains(body, "New one-off checklist") {
		t.Error("password sign-in: no request to sign in again")
	}
	if resp := pw.post(page+"/task", url.Values{"target": {"business-checklists/new"}}); resp.StatusCode != http.StatusOK {
		t.Errorf("password sign-in send: status %d", resp.StatusCode)
	}
	if n := len(checklists.log(http.MethodGet, "/api/suite/tasks/targets")); n != calls || len(checklists.log(http.MethodPost, "/api/suite/tasks")) != 0 {
		t.Error("an app was called without a token")
	}
}

func TestSendAsTaskDemoData(t *testing.T) {
	e, p, checklists, _ := newTaskEnv(t)
	if resp, _ := demoRequest(e, http.MethodPost, "?tz=UTC", adminToken(t, p), "en"); resp.StatusCode != http.StatusOK {
		t.Fatalf("demo: status %d", resp.StatusCode)
	}
	var lifting int64
	for _, d := range demoDocumentsOf(e) {
		if d.Title == "Lifting platform inspection" {
			lifting = d.ID
		}
	}
	tasks, _ := e.st.DocumentTasks(context.Background(), lifting)
	if lifting == 0 || len(tasks) != 1 || !tasks[0].Demo || tasks[0].TaskURL != "" {
		t.Fatalf("demo task: %+v", tasks)
	}
	c := adminSignIn(t, e, p)
	_, body := c.get(fmt.Sprintf("/documents/%d", lifting))
	if !strings.Contains(body, "Sent as a task to Business Checklists: Renew Lifting platform inspection") || !strings.Contains(body, "Not done yet") ||
		strings.Contains(body, "task-status") {
		t.Error("the demo task is not shown, or its status would be asked")
	}
	c.refreshTasks(lifting)
	if len(checklists.log(http.MethodGet, "/api/suite/tasks")) != 0 {
		t.Error("the demo task's status was asked")
	}
	// Removing the demo data removes its task.
	if resp, _ := demoRequest(e, http.MethodDelete, "", adminToken(t, p), ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("demo removal: status %d", resp.StatusCode)
	}
	if n, _ := e.st.DemoCount(context.Background()); n != 0 {
		t.Errorf("%d demo records left", n)
	}
}

func TestTaskKeyAndRewrites(t *testing.T) {
	expiry := domain.MustDate("2027-01-15")
	added := time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC)
	if k := taskKey(12, expiry, added, "business-checklists"); k != "document-expiry-tracker:renewal:12-20270115-"+strconv.FormatInt(added.Unix(), 36)+":business-checklists" {
		t.Errorf("key %q", k)
	}
	// A later document with the number of a deleted one has a key of its own.
	if taskKey(12, expiry, added, "business-checklists") == taskKey(12, expiry, added.Add(time.Minute), "business-checklists") {
		t.Error("two documents with the same number have the same key")
	}
	// The earlier form, for renewals sent with it.
	if k := taskKey(12, expiry, time.Time{}, "business-checklists"); k != "document-expiry-tracker:renewal:12-20270115:business-checklists" {
		t.Errorf("earlier key %q", k)
	}
	long := taskKey(1234567, expiry, added, strings.Repeat("a", 40))
	if len(long) != 80 || !strings.HasPrefix(long, "document-expiry-tracker:renewal:") || long != taskKey(1234567, expiry, added, strings.Repeat("a", 40)) {
		t.Errorf("long key %q", long)
	}
	data := store.SuiteData{DocumentTasks: []store.SuiteDocumentTask{{TaskURL: "https://checklists.old.example/checklists/981"}, {TaskURL: ""}}}
	if err := applyURLRewrites([]urlRewrite{{From: "https://checklists.old.example", To: "https://checklists.new.example"}}, &data); err != nil {
		t.Fatal(err)
	}
	if data.DocumentTasks[0].TaskURL != "https://checklists.new.example/checklists/981" || data.DocumentTasks[1].TaskURL != "" {
		t.Errorf("rewritten: %+v", data.DocumentTasks)
	}
}
