package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/JSP-IT/document-expiry-tracker/internal/sso/ssotest"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

func putLinks(e *env, token, body string) int {
	e.t.Helper()
	req, _ := http.NewRequest(http.MethodPut, e.ts.URL+"/api/suite/demo/links", strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

func TestDemoRecordAddresses(t *testing.T) {
	e, p := newSSOEnv(t, true)
	tok := adminToken(t, p)
	_, d := demoRequest(e, http.MethodPost, "?tz=UTC", tok, "fi")
	want := map[string]string{"document-clubroom-insurance": "Vastuuvakuutustodistus", "document-safety-card": "Työturvallisuuskortti"}
	if len(d.Demo.Records) != len(want) {
		t.Fatalf("records: %v", d.Demo.Records)
	}
	c := e.login("admin@example.com")
	for key, title := range want {
		path, ok := strings.CutPrefix(d.Demo.Records[key], "http://documents.example.test")
		if !ok || !strings.HasPrefix(path, "/documents/") {
			t.Fatalf("%s: %q", key, d.Demo.Records[key])
		}
		if resp, body := c.get(path); resp.StatusCode != http.StatusOK || !strings.Contains(body, title) {
			t.Errorf("%s leads to another page than %s", key, title)
		}
	}
	// A record that somebody has deleted is left out; without example data there are none.
	for _, doc := range demoDocumentsOf(e) {
		if doc.Source.App == "employee-onboarding" {
			if err := e.st.DeleteDocument(context.Background(), doc.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, d := demoRequest(e, http.MethodGet, "", tok, ""); len(d.Demo.Records) != 1 || d.Demo.Records["document-clubroom-insurance"] == "" {
		t.Errorf("after deleting one: %v", d.Demo.Records)
	}
	if _, d := demoRequest(e, http.MethodDelete, "", tok, ""); d.Demo.Records != nil {
		t.Errorf("after removing the example data: %v", d.Demo.Records)
	}
}

func TestDemoLinks(t *testing.T) {
	e, p, checklists, _ := newTaskEnv(t)
	ctx := context.Background()
	tok := adminToken(t, p)
	demoRequest(e, http.MethodPost, "?tz=UTC", tok, "en")
	// A real document from the same app, which must not get the example link.
	real, _, err := e.st.CreateSuiteDocument(ctx, store.DocumentInput{Title: "Real certificate"},
		store.DocumentSource{App: "contract-reminder", Title: "Real contract", URL: "https://contracts.example.test/contracts/7"}, e.admin, "real-1", "f")
	if err != nil {
		t.Fatal(err)
	}
	const contract, onboarding, task = "https://contracts.example.test/contracts/1", "https://onboarding.example.test/people/2", "http://checklists.example.test/tasks/3"
	body := fmt.Sprintf(`{"links": {"contract-clubroom": %q, "onboarding-antti": %q, "task-document-renewal": %q, "something-new": "https://x.example.test/"}}`,
		contract, onboarding, task)

	user := p.Sign(t, ssotest.Person("sub-user", "viewer@example.com", clientID, "user"))
	for name, c := range map[string]struct {
		token, body string
		status      int
	}{
		"no token":       {"", body, http.StatusUnauthorized},
		"not an admin":   {user, body, http.StatusForbidden},
		"not JSON":       {tok, "links", http.StatusBadRequest},
		"no links":       {tok, "{}", http.StatusBadRequest},
		"wrong shape":    {tok, `{"links": ["https://x.example.test/"]}`, http.StatusBadRequest},
		"not a text":     {tok, `{"links": {"contract-clubroom": 5}}`, http.StatusBadRequest},
		"a script":       {tok, `{"links": {"contract-clubroom": "javascript:alert(1)"}}`, http.StatusBadRequest},
		"a path":         {tok, `{"links": {"unknown": "/contracts/1"}}`, http.StatusBadRequest},
		"empty":          {tok, `{"links": {"contract-clubroom": ""}}`, http.StatusBadRequest},
		"too long":       {tok, `{"links": {"contract-clubroom": "https://x.example.test/` + strings.Repeat("a", 2000) + `"}}`, http.StatusBadRequest},
		"too many links": {tok, `{"links": {` + manyLinks(101) + `}}`, http.StatusBadRequest},
	} {
		if status := putLinks(e, c.token, c.body); status != c.status {
			t.Errorf("%s: status %d, want %d", name, status, c.status)
		}
	}
	for _, d := range demoDocumentsOf(e) {
		if d.Source.URL != "" {
			t.Fatalf("a refused request set a link: %+v", d.Source)
		}
	}

	// Setting them twice is the same as once.
	for range 2 {
		if status := putLinks(e, tok, body); status != http.StatusOK {
			t.Fatalf("setting the links: status %d", status)
		}
	}
	if status := putLinks(e, tok, `{"links": {`+manyLinks(100)+`}}`); status != http.StatusOK {
		t.Errorf("100 unknown links: status %d", status)
	}
	c := adminSignIn(t, e, p)
	links := map[string]string{"contract-reminder": contract, "employee-onboarding": onboarding}
	for _, d := range demoDocumentsOf(e) {
		if d.Source.URL != links[d.Source.App] {
			t.Errorf("%s: source %+v", d.Title, d.Source)
		}
		_, page := c.get(fmt.Sprintf("/documents/%d", d.ID))
		if d.Source.App != "" && !strings.Contains(page, `href="`+d.Source.URL+`"`) {
			t.Errorf("%s: the link is not on the page", d.Title)
		}
		if d.Title == "Lifting platform inspection" {
			if !strings.Contains(page, `href="`+task+`"`) {
				t.Error("the link of the task is not on the page")
			}
			c.refreshTasks(d.ID)
		}
	}
	if n := len(checklists.log(http.MethodGet, "/api/suite/tasks")); n != 0 {
		t.Errorf("the status of the example task was asked %d times", n)
	}
	if d, err := e.st.DocumentByID(ctx, real, store.Viewer{Admin: true}); err != nil || d.Source.URL != "https://contracts.example.test/contracts/7" {
		t.Errorf("the real document: %+v, %v", d.Source, err)
	}

	// New example data starts without links.
	demoRequest(e, http.MethodPost, "?tz=UTC", tok, "en")
	for _, d := range demoDocumentsOf(e) {
		if d.Source.URL != "" {
			t.Errorf("after replacing the example data: %+v", d.Source)
		}
	}
}

func manyLinks(n int) string {
	list := make([]string, n)
	for i := range list {
		list[i] = fmt.Sprintf(`"key-%d": "https://x.example.test/%d"`, i, i)
	}
	return strings.Join(list, ",")
}
