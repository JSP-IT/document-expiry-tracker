package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/sso/ssotest"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

// docCall calls a document endpoint with a bearer token and a JSON body (when not nil), and the headers given as
// name, value pairs.
func docCall(e *env, method, path, token string, body []byte, headers ...string) (*http.Response, []byte) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.ts.URL+path, bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp, out
}

// apiErrorOf reads an error answer and checks its form: a stable code and a message.
func apiErrorOf(t *testing.T, resp *http.Response, body []byte) apiError {
	t.Helper()
	var e apiError
	if err := json.Unmarshal(body, &e); err != nil || e.Error == "" || e.Message == "" ||
		!strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		t.Errorf("not an error of the interoperability standard (status %d): %s", resp.StatusCode, body)
	}
	return e
}

func documentCount(e *env) int {
	n := 0
	for _, ds := range allDocuments(e) {
		n += len(ds)
	}
	return n
}

func personToken(t *testing.T, p *ssotest.Provider, who, role string) string {
	return p.Sign(t, ssotest.Person("sub-"+who, who+"@example.com", clientID, role))
}

func TestSuiteDocumentEndpointsNeedSingleSignOnAndAToken(t *testing.T) {
	plain := newEnv(t)
	calls := []struct {
		method, path string
		body         []byte
	}{{http.MethodGet, "/api/suite/documents/targets", nil}, {http.MethodGet, "/api/suite/documents?ids=1", nil},
		{http.MethodPost, "/api/suite/documents", []byte(`{"target":"none","title":"x"}`)}}
	for _, c := range calls {
		resp, body := docCall(plain, c.method, c.path, "x", c.body)
		if resp.StatusCode != http.StatusNotFound || apiErrorOf(t, resp, body).Error != "not_found" {
			t.Errorf("%s %s without single sign-on: status %d", c.method, c.path, resp.StatusCode)
		}
	}

	e, p := newSSOEnv(t, true)
	for _, c := range calls {
		resp, body := docCall(e, c.method, c.path, "", c.body)
		if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("WWW-Authenticate") == "" ||
			resp.Header.Get("Cache-Control") != "no-store" || apiErrorOf(t, resp, body).Error != "unauthorized" {
			t.Errorf("%s %s without a token: status %d", c.method, c.path, resp.StatusCode)
		}
		resp, body = docCall(e, c.method, c.path, p.SignWithUnknownKey(t, ssotest.Person("sub-admin", "admin@example.com", clientID, "admin")), c.body)
		if resp.StatusCode != http.StatusUnauthorized || apiErrorOf(t, resp, body).Error != "invalid_token" {
			t.Errorf("%s %s with a bad token: status %d", c.method, c.path, resp.StatusCode)
		}
		resp, body = docCall(e, c.method, c.path, p.Sign(t, ssotest.Person("sub-x", "x@example.com", clientID)), c.body, "Accept-Language", "fi")
		if e := apiErrorOf(t, resp, body); resp.StatusCode != http.StatusForbidden || e.Error != "forbidden" || !strings.Contains(e.Message, "oikeutta") {
			t.Errorf("%s %s without a role: status %d: %s", c.method, c.path, resp.StatusCode, body)
		}
	}
}

func TestSuiteDocumentTargets(t *testing.T) {
	e, p := newSSOEnv(t, true)
	cats, err := e.st.Categories(context.Background())
	if err != nil || len(cats) == 0 {
		t.Fatalf("categories: %v", err)
	}
	for _, lang := range []string{"en", "fi"} {
		resp, body := docCall(e, http.MethodGet, "/api/suite/documents/targets", personToken(t, p, "editor", "editor"), nil, "Accept-Language", lang)
		var got documentTargetsResponse
		if err := json.Unmarshal(body, &got); err != nil || resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("targets: status %d: %s", resp.StatusCode, body)
		}
		if got.Contract != 1 || got.App != clientID || got.Name != map[string]string{"en": "Document Expiry Tracker", "fi": "Asiakirjaseuranta"}[lang] || len(got.Targets) != len(cats)+1 {
			t.Fatalf("targets: %+v", got)
		}
		if got.Targets[0].ID != categoryTarget(cats[0].ID) || got.Targets[0].Title != cats[0].Name || got.Targets[0].Detail == "" {
			t.Errorf("first target: %+v", got.Targets[0])
		}
		last := got.Targets[len(got.Targets)-1]
		want := map[string]string{"en": "No category", "fi": "Ei luokkaa"}[lang]
		if last.ID != "none" || last.Title != want || !strings.Contains(last.Detail, "30") {
			t.Errorf("%s: last target %+v", lang, last)
		}
	}
	// A viewer may not add documents: no targets.
	resp, body := docCall(e, http.MethodGet, "/api/suite/documents/targets", personToken(t, p, "viewer", "viewer"), nil)
	var got documentTargetsResponse
	if json.Unmarshal(body, &got); resp.StatusCode != http.StatusOK || got.Targets == nil || len(got.Targets) != 0 {
		t.Errorf("viewer's targets: status %d: %s", resp.StatusCode, body)
	}
}

const contractSource = `"source":{"app":"contract-reminder","title":"Office cleaning","url":"https://contracts.example.test/contracts/12"}`

func TestSuiteDocumentCreate(t *testing.T) {
	ctx := context.Background()
	e, p := newSSOEnv(t, true)
	cats, _ := e.st.Categories(ctx)
	editor := personToken(t, p, "editor", "editor")
	body := []byte(fmt.Sprintf(`{"target":%q,"title":" Liability insurance certificate ","identifier":"POL-1","owner":"Cleaning Ltd",
		"issuer":"Insurance company","issueDate":"2026-01-01","expiryDate":"2026-12-20","responsible":"VIEWER@example.com",
		"notes":"Required by the contract.","unknown":{"x":1},%s}`, categoryTarget(cats[0].ID), contractSource))

	// A viewer may not add documents.
	resp, out := docCall(e, http.MethodPost, "/api/suite/documents", personToken(t, p, "viewer", "viewer"), body)
	if resp.StatusCode != http.StatusForbidden || apiErrorOf(t, resp, out).Error != "forbidden" {
		t.Errorf("viewer: status %d", resp.StatusCode)
	}

	// No CSRF token is needed: the endpoint takes only a bearer token.
	resp, out = docCall(e, http.MethodPost, "/api/suite/documents", editor, body, "Idempotency-Key", "contract-reminder:contract:12:document:1")
	if resp.StatusCode != http.StatusCreated || resp.Header.Get("Idempotent-Replayed") != "" {
		t.Fatalf("create: status %d: %s", resp.StatusCode, out)
	}
	var created suiteDocumentResponse
	if err := json.Unmarshal(out, &created); err != nil {
		t.Fatal(err)
	}
	d := created.Document
	if created.Contract != 1 || created.App != clientID || d.Title != "Liability insurance certificate" || d.Identifier != "POL-1" ||
		d.Owner != "Cleaning Ltd" || d.ExpiryDate == nil || *d.ExpiryDate != "2026-12-20" || d.Status != "expiring" || d.RenewedOn != nil ||
		d.Responsible == nil || *d.Responsible != "viewer@example.com" || d.Category == nil || *d.Category != cats[0].Name ||
		d.URL != "http://documents.example.test/documents/"+d.ID {
		t.Errorf("created: %s", out)
	}
	id, _ := strconv.ParseInt(d.ID, 10, 64)
	doc, err := e.st.DocumentByID(ctx, id, store.Viewer{Admin: true})
	if err != nil || doc.ResponsibleID != e.viewer || doc.Issuer != "Insurance company" || doc.IssueDate.String() != "2026-01-01" ||
		doc.Notes != "Required by the contract." || doc.CategoryID != cats[0].ID || doc.Confidential ||
		doc.Source != (store.DocumentSource{App: "contract-reminder", Title: "Office cleaning", URL: "https://contracts.example.test/contracts/12"}) {
		t.Errorf("stored: %+v, %v", doc, err)
	}

	// The same key and body give the same document; another body with the key is refused and makes nothing.
	resp, out = docCall(e, http.MethodPost, "/api/suite/documents", editor, body, "Idempotency-Key", "contract-reminder:contract:12:document:1")
	var again suiteDocumentResponse
	json.Unmarshal(out, &again)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Idempotent-Replayed") != "true" || again.Document.ID != d.ID {
		t.Errorf("repeat: status %d: %s", resp.StatusCode, out)
	}
	before := documentCount(e)
	other := bytes.Replace(body, []byte("POL-1"), []byte("POL-2"), 1)
	resp, out = docCall(e, http.MethodPost, "/api/suite/documents", editor, other, "Idempotency-Key", "contract-reminder:contract:12:document:1")
	if resp.StatusCode != http.StatusUnprocessableEntity || apiErrorOf(t, resp, out).Error != "idempotency_key_reused" {
		t.Errorf("key with another body: status %d: %s", resp.StatusCode, out)
	}
	if n := documentCount(e); n != before {
		t.Errorf("%d documents after a refused request, %d before", n, before)
	}
	// The key is the person's own: another person with the same key makes their own document.
	resp, out = docCall(e, http.MethodPost, "/api/suite/documents", personToken(t, p, "other", "editor"), body,
		"Idempotency-Key", "contract-reminder:contract:12:document:1")
	var theirs suiteDocumentResponse
	json.Unmarshal(out, &theirs)
	if resp.StatusCode != http.StatusCreated || theirs.Document.ID == d.ID {
		t.Errorf("another person's key: status %d: %s", resp.StatusCode, out)
	}

	// Someone who is not an active user of the tracker: the caller becomes responsible. Without a category, with
	// the least the contract needs.
	resp, out = docCall(e, http.MethodPost, "/api/suite/documents", editor,
		[]byte(`{"target":"none","title":"Work permit","responsible":"newcomer@example.com","expiryDate":null}`))
	var minimal suiteDocumentResponse
	json.Unmarshal(out, &minimal)
	if resp.StatusCode != http.StatusCreated || minimal.Document.Responsible == nil || *minimal.Document.Responsible != "editor@example.com" ||
		minimal.Document.Status != "no_expiry" || minimal.Document.Category != nil || minimal.Document.ExpiryDate != nil {
		t.Errorf("minimal: status %d: %s", resp.StatusCode, out)
	}

	// The document page shows where the document came from, with a link that opens in a new tab.
	page := e.login("admin@example.com")
	_, html := page.get("/documents/" + d.ID)
	if !strings.Contains(html, "From Contract Reminder: Office cleaning") ||
		!strings.Contains(html, `href="https://contracts.example.test/contracts/12" target="_blank" rel="noopener noreferrer"`) {
		t.Error("the document page does not show its source")
	}
	checkPage(t, "document from another app", html)
}

func TestSuiteDocumentCreateValidation(t *testing.T) {
	e, p := newSSOEnv(t, true)
	editor := personToken(t, p, "editor", "editor")
	cases := map[string]struct {
		body  string
		paths []string
	}{
		"no target or title":    {`{}`, []string{"target", "title"}},
		"bad target":            {`{"target":"a b","title":"x"}`, []string{"target"}},
		"title too long":        {`{"target":"none","title":"` + strings.Repeat("a", 201) + `"}`, []string{"title"}},
		"control characters":    {`{"target":"none","title":"a\tb","owner":"x\ny"}`, []string{"title", "owner"}},
		"bad dates":             {`{"target":"none","title":"x","issueDate":"2027-02-30","expiryDate":"31.12.2027"}`, []string{"issueDate", "expiryDate"}},
		"issued after expiry":   {`{"target":"none","title":"x","issueDate":"2028-01-01","expiryDate":"2027-01-01"}`, []string{"expiryDate"}},
		"bad responsible":       {`{"target":"none","title":"x","responsible":"not an address"}`, []string{"responsible"}},
		"notes too long":        {`{"target":"none","title":"x","notes":"` + strings.Repeat("a", 4001) + `"}`, []string{"notes"}},
		"bad source":            {`{"target":"none","title":"x","source":{"app":"Contract Reminder","title":"` + strings.Repeat("a", 201) + `","url":"javascript:alert(1)"}}`, []string{"source.app", "source.title", "source.url"}},
		"relative source url":   {`{"target":"none","title":"x","source":{"app":"contract-reminder","url":"/contracts/12"}}`, []string{"source.url"}},
		"wrong type of a field": {`{"target":"none","title":5}`, []string{""}},
	}
	for name, c := range cases {
		resp, out := docCall(e, http.MethodPost, "/api/suite/documents", editor, []byte(c.body))
		got := apiErrorOf(t, resp, out)
		if resp.StatusCode != http.StatusBadRequest || got.Error != "validation" || len(got.Issues) != len(c.paths) {
			t.Errorf("%s: status %d: %s", name, resp.StatusCode, out)
			continue
		}
		for i, path := range c.paths {
			if got.Issues[i].Path != path || got.Issues[i].Message == "" {
				t.Errorf("%s: issue %d: %+v (want %s)", name, i, got.Issues[i], path)
			}
		}
	}
	for name, c := range map[string]struct {
		body, contentType string
	}{"not JSON": {"{", "application/json"}, "an array": {"[]", "application/json"}, "a form": {"title=x", "application/x-www-form-urlencoded"}} {
		resp, out := docCall(e, http.MethodPost, "/api/suite/documents", editor, []byte(c.body), "Content-Type", c.contentType)
		if resp.StatusCode != http.StatusBadRequest || apiErrorOf(t, resp, out).Error != "invalid_json" {
			t.Errorf("%s: status %d: %s", name, resp.StatusCode, out)
		}
	}
	resp, out := docCall(e, http.MethodPost, "/api/suite/documents", editor, []byte(`{"target":"none","title":"x"}`), "Idempotency-Key", "a key")
	if resp.StatusCode != http.StatusBadRequest || apiErrorOf(t, resp, out).Issues[0].Path != "Idempotency-Key" {
		t.Errorf("bad key: status %d: %s", resp.StatusCode, out)
	}
	// An unknown category is gone: 404 with the error not_found, so that the caller can tell it from an old version.
	for _, target := range []string{"category:9999", "category:x", "checklist:1"} {
		resp, out := docCall(e, http.MethodPost, "/api/suite/documents", editor, []byte(`{"target":"`+target+`","title":"x"}`))
		if resp.StatusCode != http.StatusNotFound || apiErrorOf(t, resp, out).Error != "not_found" {
			t.Errorf("target %s: status %d: %s", target, resp.StatusCode, out)
		}
	}
}

func TestSuiteDocumentStatus(t *testing.T) {
	ctx := context.Background()
	e, p := newSSOEnv(t, true)
	admin := adminToken(t, p)
	archived, err := e.st.CreateDocument(ctx, store.DocumentInput{Title: "Old permit", ExpiryDate: testDay().AddDays(-400)}, e.admin)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetArchived(ctx, archived, true, e.admin); err != nil {
		t.Fatal(err)
	}
	renewed, err := e.st.CreateDocument(ctx, store.DocumentInput{Title: "Renewed licence", ExpiryDate: testDay().AddDays(-2), ResponsibleID: e.editor}, e.editor)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.Renew(ctx, renewed, testDay().AddDays(-1), domain.Date{}, testDay().AddDays(700), "", e.editor); err != nil {
		t.Fatal(err)
	}
	ids := fmt.Sprintf("%d,%d,999999,%d,%d,%d", e.secret, e.expired, archived, renewed, e.expired)
	status := func(token, ids string) (int, []suiteDocumentJSON) {
		resp, out := docCall(e, http.MethodGet, "/api/suite/documents?ids="+ids, token, nil)
		var got suiteDocumentsResponse
		if resp.StatusCode == http.StatusOK {
			if err := json.Unmarshal(out, &got); err != nil || got.Contract != 1 || got.App != clientID || got.Documents == nil ||
				resp.Header.Get("Cache-Control") != "no-store" {
				t.Errorf("status answer: %s", out)
			}
		}
		return resp.StatusCode, got.Documents
	}
	code, docs := status(admin, ids)
	if code != http.StatusOK || len(docs) != 4 {
		t.Fatalf("admin: status %d, %+v", code, docs)
	}
	want := []struct {
		id     int64
		status string
	}{{e.secret, ""}, {e.expired, "expired"}, {archived, "archived"}, {renewed, "valid"}}
	for i, w := range want {
		if docs[i].ID != strconv.FormatInt(w.id, 10) || (w.status != "" && docs[i].Status != w.status) {
			t.Errorf("document %d: %+v (want %d %s)", i, docs[i], w.id, w.status)
		}
	}
	if r := docs[3]; r.RenewedOn == nil || *r.RenewedOn != testDay().AddDays(-1).String() || r.ExpiryDate == nil ||
		*r.ExpiryDate != testDay().AddDays(700).String() || r.Responsible == nil || *r.Responsible != "editor@example.com" {
		t.Errorf("renewed document: %+v", r)
	}

	// A viewer or an editor who is not responsible does not see the confidential document.
	for _, who := range []string{"viewer", "other"} {
		role := map[string]string{"viewer": "viewer", "other": "editor"}[who]
		if code, docs := status(personToken(t, p, who, role), ids); code != http.StatusOK || len(docs) != 3 || docs[0].ID != strconv.FormatInt(e.expired, 10) {
			t.Errorf("%s: status %d, %+v", who, code, docs)
		}
	}

	// Bad lists.
	many := make([]string, 51)
	for i := range many {
		many[i] = strconv.Itoa(i + 1)
	}
	for _, bad := range []string{"", "x", "1,,2", "-1", "1;2", strings.Join(many, ","), "1&ids=2"} {
		resp, out := docCall(e, http.MethodGet, "/api/suite/documents?ids="+bad, admin, nil)
		if resp.StatusCode != http.StatusBadRequest || apiErrorOf(t, resp, out).Error != "validation" {
			t.Errorf("ids %q: status %d: %s", bad, resp.StatusCode, out)
		}
	}
	resp, out := docCall(e, http.MethodGet, "/api/suite/documents", admin, nil)
	if resp.StatusCode != http.StatusBadRequest || apiErrorOf(t, resp, out).Error != "validation" {
		t.Errorf("no ids: status %d", resp.StatusCode)
	}
	// Fifty distinct ids, some of them repeated, are fine.
	if code, _ := status(admin, strings.Join(append(many[:50], "1", "2"), ",")); code != http.StatusOK {
		t.Errorf("50 ids with repeats: status %d", code)
	}
}

func TestDemoDocumentsFromOtherApps(t *testing.T) {
	e, p := newSSOEnv(t, true)
	clearDocuments(e)
	if resp, _ := demoRequest(e, http.MethodPost, "?tz=UTC", adminToken(t, p), "fi"); resp.StatusCode != http.StatusOK {
		t.Fatalf("demo: status %d", resp.StatusCode)
	}
	var from []store.Document
	for _, d := range demoDocumentsOf(e) {
		if d.Source.App != "" {
			from = append(from, d)
		}
	}
	if len(from) != 2 {
		t.Fatalf("%d example documents from other apps", len(from))
	}
	c := e.login("editor@example.com") // Finnish
	for _, d := range from {
		if d.Source.URL != "" {
			t.Errorf("example source with a link: %+v", d.Source)
		}
		_, html := c.get("/documents/" + strconv.FormatInt(d.ID, 10))
		if !strings.Contains(html, "Sovelluksesta ") || !strings.Contains(html, d.Source.Title) {
			t.Errorf("%s: the source is not shown", d.Title)
		}
	}
}
