package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/auth"
	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/sso/ssotest"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

func suiteCall(e *env, method, path, token string, body []byte) (*http.Response, []byte) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.ts.URL+path, bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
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

func adminToken(t *testing.T, p *ssotest.Provider) string {
	return p.Sign(t, ssotest.Person("sub-admin", "admin@example.com", clientID, "admin"))
}

func exportDocument(e *env, token string) (suiteExportDocument, []byte) {
	e.t.Helper()
	resp, body := suiteCall(e, http.MethodGet, "/api/suite/export", token, nil)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" ||
		!strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		e.t.Fatalf("export: status %d, headers %v: %s", resp.StatusCode, resp.Header, body)
	}
	var doc suiteExportDocument
	if err := json.Unmarshal(body, &doc); err != nil {
		e.t.Fatal(err)
	}
	return doc, body
}

func importStatus(e *env, token string) importStatusResponse {
	e.t.Helper()
	resp, body := suiteCall(e, http.MethodGet, "/api/suite/import", token, nil)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" {
		e.t.Fatalf("import status: status %d: %s", resp.StatusCode, body)
	}
	var st importStatusResponse
	if err := json.Unmarshal(body, &st); err != nil {
		e.t.Fatal(err)
	}
	return st
}

func importBody(t *testing.T, exportID string, document any, rewrites ...urlRewrite) []byte {
	t.Helper()
	raw, ok := document.([]byte)
	if !ok {
		var err error
		if raw, err = json.Marshal(document); err != nil {
			t.Fatal(err)
		}
	}
	body, err := json.Marshal(importRequest{Contract: 1, ExportID: exportID, Document: raw, URLRewrites: rewrites})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// newEmptySSOEnv is a tracker with single sign-on, its users and default categories, and no documents.
func newEmptySSOEnv(t *testing.T) (*env, *ssotest.Provider) {
	e, p := newSSOEnv(t, true)
	clearDocuments(e)
	return e, p
}

// fillSuiteData adds varied data of every kind to the test setup's: settings, a deactivated user with their own
// language, a category, documents with their own settings, links and recipients, renewals and reminder
// deliveries. It returns the deactivated user.
func fillSuiteData(e *env) int64 {
	e.t.Helper()
	ctx := context.Background()
	must := func(err error) {
		e.t.Helper()
		if err != nil {
			e.t.Fatal(err)
		}
	}
	must(e.st.SetSetting(ctx, "org_name", "Example Ltd"))
	hash, err := auth.HashPassword(testPassword)
	must(err)
	former, err := e.st.CreateUser(ctx, store.User{Email: "Former.Employee@Example.com", Name: "Former Employee", Role: store.RoleEditor,
		Language: "fi", Active: true, PasswordHash: hash})
	must(err)
	cat, err := e.st.SaveCategory(ctx, store.Category{Name: "Vehicle registrations", Description: "Vans\nand cars",
		ReminderDays: []int{60, 7, 0}, RenewalMonths: 12})
	must(err)
	months := 24
	van, err := e.st.CreateDocument(ctx, store.DocumentInput{Title: "Van inspection", CategoryID: cat, Identifier: "ABC-123", Owner: "Van 1",
		ResponsibleID: former, Issuer: "Inspector Oy", IssueDate: testDay().AddDays(-300), ExpiryDate: testDay().AddDays(65),
		OwnReminderDays: []int{}, OwnRenewalMonths: &months, Reference: "https://checklists.old.example/checklists/12",
		Notes: "Two\nlines", ExtraRecipients: "fleet@example.com, other@example.com", Confidential: true}, e.editor)
	must(err)
	must(e.st.Renew(ctx, van, testDay(), testDay(), testDay().AddDays(365), "Renewed early", former))
	old, err := e.st.CreateDocument(ctx, store.DocumentInput{Title: "Old permit", OwnReminderDays: []int{90, 30}, Reference: "Binder 3"}, e.admin)
	must(err)
	must(e.st.SetArchived(ctx, old, true, e.admin))
	// The deactivated user still has their records.
	u, err := e.st.UserByID(ctx, former)
	must(err)
	u.Active = false
	must(e.st.UpdateUser(ctx, u))

	expired, err := e.st.DocumentByID(ctx, e.expired, store.Viewer{Admin: true})
	must(err)
	id, claimed, err := e.st.ClaimDelivery(ctx, expired.ID, expired.ExpiryDate, domain.ExpiredStep, "admin@example.com")
	must(err)
	if !claimed {
		e.t.Fatal("delivery not claimed")
	}
	must(e.st.FinishDelivery(ctx, id, nil))
	id, _, err = e.st.ClaimDelivery(ctx, expired.ID, expired.ExpiryDate, domain.ExpiredStep, "fleet@example.com")
	must(err)
	must(e.st.FinishDelivery(ctx, id, errors.New("mailbox full")))

	// Renewals sent as tasks to other apps: one done there, one not asked about yet.
	must(e.st.SaveDocumentTask(ctx, store.DocumentTask{DocumentID: van, ExpiryDate: testDay().AddDays(65), App: "business-checklists",
		AppName: "Business Checklists", TaskID: "checklist-981", TaskURL: "https://checklists.old.example/checklists/981",
		Title: "Renew Van inspection"}, former))
	sent := store.DocumentTask{DocumentID: expired.ID, ExpiryDate: expired.ExpiryDate, App: "employee-onboarding", AppName: "Employee Onboarding",
		TaskID: "task-7", Title: "Renew " + expired.Title}
	must(e.st.SaveDocumentTask(ctx, sent, e.admin))
	_, err = e.st.SetDocumentTaskStatus(ctx, sent, store.TaskDone, testNow.Add(-time.Hour))
	must(err)

	// A document that Contract Reminder made, with its link back and the idempotency key.
	_, _, err = e.st.CreateSuiteDocument(ctx, store.DocumentInput{Title: "Liability insurance of the cleaner", ExpiryDate: testDay().AddDays(200),
		ResponsibleID: e.editor}, store.DocumentSource{App: "contract-reminder", Title: "Office cleaning",
		URL: "https://contracts.old.example/contracts/12"}, e.editor, "contract-reminder:contract:12:document:1", "f1")
	must(err)
	return former
}

// canonicalExport writes an export with people named by their email address instead of their ref (refs are
// local IDs) and without the export time, for comparing exports of two trackers.
func canonicalExport(t *testing.T, doc suiteExportDocument) string {
	t.Helper()
	emails := map[string]string{}
	for i, u := range doc.Users {
		emails[u.Ref] = u.Email
		doc.Users[i].Ref = u.Email
	}
	fix := func(r *string) *string {
		if r == nil {
			return nil
		}
		e, ok := emails[*r]
		if !ok {
			t.Errorf("unknown ref %q", *r)
		}
		return &e
	}
	for i := range doc.Data.Documents {
		d := &doc.Data.Documents[i]
		d.Responsible, d.CreatedBy, d.UpdatedBy = fix(d.Responsible), fix(d.CreatedBy), fix(d.UpdatedBy)
	}
	for i := range doc.Data.Renewals {
		doc.Data.Renewals[i].RenewedBy = fix(doc.Data.Renewals[i].RenewedBy)
	}
	for i := range doc.Data.DocumentTasks {
		doc.Data.DocumentTasks[i].SentBy = fix(doc.Data.DocumentTasks[i].SentBy)
	}
	doc.ExportedAt = ""
	out, err := json.MarshalIndent(doc, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestSuiteExportImportAccess(t *testing.T) {
	plain := newEnv(t)
	for _, c := range []struct{ method, path string }{{http.MethodGet, "/api/suite/export"}, {http.MethodGet, "/api/suite/import"},
		{http.MethodPost, "/api/suite/import"}} {
		if resp, _ := suiteCall(plain, c.method, c.path, "x", []byte("{}")); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s %s without single sign-on: status %d", c.method, c.path, resp.StatusCode)
		}
	}

	e, p := newSSOEnv(t, true)
	for _, c := range []struct{ method, path string }{{http.MethodGet, "/api/suite/export"}, {http.MethodGet, "/api/suite/import"},
		{http.MethodPost, "/api/suite/import"}} {
		resp, _ := suiteCall(e, c.method, c.path, "", nil)
		if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("WWW-Authenticate") == "" || resp.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s without a token: status %d", c.method, c.path, resp.StatusCode)
		}
		if resp, _ := suiteCall(e, c.method, c.path, p.Sign(t, ssotest.Person("sub-x", "x@example.com", clientID)), nil); resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s without a role: status %d", c.method, c.path, resp.StatusCode)
		}
		for _, role := range []string{"viewer", "editor"} {
			tok := p.Sign(t, ssotest.Person("sub-"+role, role+"@example.com", clientID, role))
			if resp, _ := suiteCall(e, c.method, c.path, tok, importBody(t, "x", minimalExport())); resp.StatusCode != http.StatusForbidden {
				t.Errorf("%s %s as %s: status %d", c.method, c.path, role, resp.StatusCode)
			}
		}
	}
	// The import takes only a bearer token, never the session cookie, so it needs no CSRF token.
	if resp, _ := suiteCall(e, http.MethodPost, "/api/suite/import", adminToken(t, p), []byte("{")); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("import without a CSRF token: status %d", resp.StatusCode)
	}
}

func TestSuiteExportRoundTrip(t *testing.T) {
	ctx := context.Background()
	src, p := newSSOEnv(t, true)
	fillSuiteData(src)
	srcAdmin := adminToken(t, p)
	// Example data stays out of the export.
	if resp, d := demoRequest(src, http.MethodPost, "?tz=UTC", srcAdmin, "en"); resp.StatusCode != http.StatusOK || !d.Demo.Present {
		t.Fatalf("demo: status %d", resp.StatusCode)
	}
	demoBefore, _ := src.st.DemoCount(ctx)

	first, raw := exportDocument(src, srcAdmin)
	if first.Contract != 1 || first.App != clientID || first.Format != "document-expiry-tracker-suite-export" || first.FormatVersion != 1 ||
		first.AppVersion != "test" || first.ExportedAt != "2026-12-06T10:00:00Z" {
		t.Errorf("export header: %+v", first)
	}
	for _, secret := range []string{"password", "argon2", "subject", "session", "demo.invalid"} {
		if bytes.Contains(bytes.ToLower(raw), []byte(strings.ToLower(secret))) {
			t.Errorf("the export contains %q", secret)
		}
	}
	if n, _ := src.st.DemoCount(ctx); n != demoBefore {
		t.Errorf("the export changed the demo data: %d, %d before", n, demoBefore)
	}
	var docs, archived int
	for _, archivedToo := range []bool{false, true} {
		ds, _ := src.st.Documents(ctx, store.Filter{Archived: archivedToo}, store.Viewer{Admin: true})
		for _, d := range ds {
			if !d.Demo {
				docs++
				if d.Archived {
					archived++
				}
			}
		}
	}
	want := map[string]int{"categories": len(first.Data.Categories), "documents": docs, "renewals": len(first.Data.Renewals), "reminderDeliveries": 2}
	if len(first.Data.Documents) != docs || archived == 0 || len(first.Data.Renewals) < 2 || len(first.Data.ReminderDeliveries) != 2 ||
		!mapsEqual(first.Counts, want) {
		t.Errorf("export has %d documents (want %d), %d renewals, %d deliveries, counts %v", len(first.Data.Documents), docs,
			len(first.Data.Renewals), len(first.Data.ReminderDeliveries), first.Counts)
	}
	// The renewals sent as tasks come with their links and status; the example data's sent task stays out.
	if tasks := first.Data.DocumentTasks; len(tasks) != 2 || tasks[0].TaskURL == "" && tasks[1].TaskURL == "" {
		t.Errorf("sent tasks: %+v", tasks)
	} else {
		for _, task := range tasks {
			if task.App == "employee-onboarding" && (task.Status != "done" || task.DoneAt == nil || *task.DoneAt != "2026-12-06T09:00:00Z" || task.SentBy == nil) {
				t.Errorf("sent task: %+v", task)
			}
		}
	}
	if first.Data.Settings.OrgName != "Example Ltd" {
		t.Errorf("settings: %+v", first.Data.Settings)
	}
	var former *store.SuiteUser
	for i, u := range first.Users {
		if u.Email == "former.employee@example.com" {
			former = &first.Users[i]
		}
	}
	srcUsers, _ := src.st.Users(ctx)
	if len(first.Users) != len(srcUsers)-4 || former == nil || former.Active || former.Prefs.Language != "fi" || former.Name != "Former Employee" {
		t.Errorf("users: %+v", first.Users)
	}
	if !slices.IsSortedFunc(first.Data.Documents, func(a, b store.SuiteDocument) int { return int(a.ID - b.ID) }) {
		t.Error("documents are not sorted by id")
	}
	fromContract := 0
	for _, d := range first.Data.Documents {
		if d.Title == "Van inspection" && (d.ReminderDays == nil || len(d.ReminderDays) != 0 || d.RenewalMonths == nil || *d.RenewalMonths != 24 ||
			d.Responsible == nil || *d.Responsible != former.Ref || !d.Confidential || d.CategoryID == nil) {
			t.Errorf("own settings of a document: %+v", d)
		}
		if d.SourceApp != "" {
			fromContract++
			if d.SourceApp != "contract-reminder" || d.SourceTitle != "Office cleaning" || d.SourceURL != "https://contracts.old.example/contracts/12" ||
				d.SuiteKey == nil || *d.SuiteKey != "contract-reminder:contract:12:document:1" || d.SuiteFingerprint != "f1" || d.CreatedBy == nil {
				t.Errorf("document from another app: %+v", d)
			}
		} else if d.SuiteKey != nil || d.SourceURL != "" {
			t.Errorf("own document with a source: %+v", d)
		}
	}
	// The example data's documents from other apps stay out.
	if fromContract != 1 {
		t.Errorf("%d documents from other apps", fromContract)
	}
	again, _ := exportDocument(src, srcAdmin)
	if canonicalExport(t, again) != canonicalExport(t, first) {
		t.Error("two exports of the same data differ")
	}

	// Import into an empty tracker that has example data.
	dst, p2 := newEmptySSOEnv(t)
	dstAdmin := adminToken(t, p2)
	if resp, _ := demoRequest(dst, http.MethodPost, "?tz=UTC", dstAdmin, "en"); resp.StatusCode != http.StatusOK {
		t.Fatalf("demo: status %d", resp.StatusCode)
	}
	st := importStatus(dst, dstAdmin)
	if st.Contract != 1 || st.App != clientID || !st.Empty || len(st.Blocking) != 0 || !st.Demo || st.ImportedFrom != nil ||
		len(st.Accepts) != 1 || st.Accepts[0].Format != first.Format || !slices.Equal(st.Accepts[0].FormatVersions, []int{1}) {
		t.Fatalf("status before: %+v", st)
	}
	resp, body := suiteCall(dst, http.MethodPost, "/api/suite/import", dstAdmin, importBody(t, "8a4f-export-1", raw))
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("import: status %d: %s", resp.StatusCode, body)
	}
	var res importResponse
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatal(err)
	}
	if res.Contract != 1 || res.App != clientID || !mapsEqual(res.Imported, first.Counts) || res.Users != (importUsers{Matched: len(first.Users) - 1, Created: 1}) {
		t.Errorf("import result: %+v", res)
	}
	st = importStatus(dst, dstAdmin)
	if st.Empty || st.Demo || st.ImportedFrom == nil || *st.ImportedFrom != "8a4f-export-1" || st.Blocking["documents"] != docs {
		t.Errorf("status after: %+v", st)
	}

	second, _ := exportDocument(dst, dstAdmin)
	if a, b := canonicalExport(t, first), canonicalExport(t, second); a != b {
		t.Errorf("the export after the import differs:\n%s\n---\n%s", a, b)
	}

	// The new user has the lowest role, no password and no single sign-on subject.
	u, err := dst.st.UserByEmail(ctx, "former.employee@example.com")
	if err != nil || u.Role != store.RoleViewer || u.Active || u.HasPassword() || u.SingleSignOn() || u.Language != "fi" {
		t.Errorf("created user: %+v, %v", u, err)
	}

	// New records get IDs after the imported ones.
	var maxDoc, maxCat int64
	for _, d := range first.Data.Documents {
		maxDoc = max(maxDoc, d.ID)
	}
	for _, c := range first.Data.Categories {
		maxCat = max(maxCat, c.ID)
	}
	id, err := dst.st.CreateDocument(ctx, store.DocumentInput{Title: "After the import"}, dst.admin)
	if err != nil || id <= maxDoc {
		t.Errorf("new document: %d, %v (largest imported %d)", id, err, maxDoc)
	}
	if err := dst.st.Renew(ctx, id, testDay(), domain.Date{}, testDay().AddDays(30), "", dst.admin); err != nil {
		t.Errorf("renewal after the import: %v", err)
	}
	if cid, err := dst.st.SaveCategory(ctx, store.Category{Name: "New after import"}); err != nil || cid <= maxCat {
		t.Errorf("new category: %d, %v", cid, err)
	}
	// Sent reminders are not sent again.
	for _, d := range first.Data.ReminderDeliveries {
		if d.Status != store.DeliverySent {
			continue
		}
		expiry, _ := domain.ParseDate(d.ExpiryDate)
		if _, claimed, err := dst.st.ClaimDelivery(ctx, d.DocumentID, expiry, d.Step, d.Recipient); err != nil || claimed {
			t.Errorf("a sent reminder would be sent again: %v", err)
		}
	}
	// The idempotency key of the document from another app still gives the same document after the import.
	for _, d := range first.Data.Documents {
		if d.SuiteKey == nil {
			continue
		}
		got, replayed, err := dst.st.CreateSuiteDocument(ctx, store.DocumentInput{Title: "Again"}, store.DocumentSource{}, dst.editor, *d.SuiteKey, "f1")
		if err != nil || !replayed || got != d.ID {
			t.Errorf("idempotency key after the import: %d, %v, %v (want %d)", got, replayed, err, d.ID)
		}
	}
	// A second import is refused.
	if resp, _ := suiteCall(dst, http.MethodPost, "/api/suite/import", dstAdmin, importBody(t, "again", raw)); resp.StatusCode != http.StatusConflict {
		t.Errorf("second import: status %d", resp.StatusCode)
	}
}

func mapsEqual(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

func TestSuiteExportLeavesOutDemoData(t *testing.T) {
	ctx := context.Background()
	e, p := newSSOEnv(t, true)
	tok := adminToken(t, p)
	// Without "Equipment inspections" the demo adds that category of its own.
	if err := e.st.DeleteCategory(ctx, categoryID(e, "Equipment inspections")); err != nil {
		t.Fatal(err)
	}
	cats, _ := e.st.Categories(ctx)
	if resp, _ := demoRequest(e, http.MethodPost, "", tok, "fi"); resp.StatusCode != http.StatusOK {
		t.Fatalf("demo: status %d", resp.StatusCode)
	}
	var demoCat int64
	after, _ := e.st.Categories(ctx)
	for _, c := range after {
		if !slices.ContainsFunc(cats, func(o store.Category) bool { return o.ID == c.ID }) {
			demoCat = c.ID
		}
	}
	maija, err := e.st.UserByEmail(ctx, "maija.virtanen@demo.invalid")
	if err != nil || demoCat == 0 {
		t.Fatalf("demo user %v, category %d", err, demoCat)
	}
	real, err := e.st.CreateDocument(ctx, store.DocumentInput{Title: "Real record", CategoryID: demoCat, ResponsibleID: maija.ID,
		ExtraRecipients: "maija.virtanen@demo.invalid, keep@example.com"}, maija.ID)
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := exportDocument(e, tok)
	for _, u := range doc.Users {
		if strings.HasSuffix(u.Email, ".invalid") {
			t.Errorf("demo user exported: %+v", u)
		}
	}
	for _, c := range doc.Data.Categories {
		if c.ID == demoCat {
			t.Errorf("demo category exported: %+v", c)
		}
	}
	found := false
	for _, d := range doc.Data.Documents {
		if d.ID == real {
			found = true
			if d.CategoryID != nil || d.Responsible != nil || d.CreatedBy != nil || d.UpdatedBy != nil || d.ExtraRecipients != "keep@example.com" {
				t.Errorf("references to demo data are not cleared: %+v", d)
			}
		}
	}
	if !found || len(doc.Data.Documents) != len(allDocuments(e))-len(demoDocumentsOf(e)) {
		t.Errorf("exported %d documents", len(doc.Data.Documents))
	}
	// Nothing changed in the tracker.
	if d, _ := e.st.DocumentByID(ctx, real, store.Viewer{Admin: true}); d.CategoryID != demoCat || d.ResponsibleID != maija.ID {
		t.Errorf("the export changed a document: %+v", d)
	}
}

func demoDocumentsOf(e *env) []store.Document {
	var out []store.Document
	for _, ds := range allDocuments(e) {
		for _, d := range ds {
			if d.Demo {
				out = append(out, d)
			}
		}
	}
	return out
}

func ptr[T any](v T) *T { return &v }

// minimalExport is a small hand-made export with one of each kind.
func minimalExport() suiteExportDocument {
	created := "2026-01-02T03:04:05Z"
	return suiteExportDocument{Contract: 1, App: suiteApp, Format: suiteExportFormat, FormatVersion: 1, AppVersion: "0.5.0",
		ExportedAt: "2026-12-08T10:15:00Z",
		Users: []store.SuiteUser{
			{Ref: "u1", Email: "Editor@EXAMPLE.com", Name: "Editor From Elsewhere", Active: true, Prefs: store.SuiteUserPrefs{Language: "fi"}},
			{Ref: "u2", Email: "new.person@example.com", Name: "New Person", Active: false},
		},
		Data: store.SuiteData{
			Settings:   store.SuiteSettings{OrgName: "Imported Oy"},
			Categories: []store.SuiteCategory{{ID: 40, Name: "Permits", ReminderDays: []int{30}, RenewalMonths: 12}},
			Documents: []store.SuiteDocument{
				{ID: 70, Title: "Permit", CategoryID: ptr[int64](40), Responsible: ptr("u1"), ExpiryDate: ptr("2027-03-01"),
					Reference: "https://checklists.old.example/checklists/7", CreatedAt: created, UpdatedAt: created, CreatedBy: ptr("u1")},
				{ID: 71, Title: "Text reference", Reference: "See https://checklists.old.example/a", CreatedAt: created, UpdatedAt: created},
				{ID: 72, Title: "Other link", Reference: "https://checklists.old.example/checklists/1", CreatedAt: created, UpdatedAt: created,
					SourceApp: "contract-reminder", SourceTitle: "Cleaning", SourceURL: "https://checklists.old.example/contracts/3",
					SuiteKey: ptr("contract-reminder:contract:3:document:1"), SuiteFingerprint: "abc", CreatedBy: ptr("u1")},
			},
			Renewals: []store.SuiteRenewal{{ID: 90, DocumentID: 70, RenewedOn: "2026-02-01", PreviousExpiryDate: ptr("2026-03-01"),
				NewExpiryDate: "2027-03-01", RenewedBy: ptr("u2"), CreatedAt: created}},
			ReminderDeliveries: []store.SuiteDelivery{{ID: 95, DocumentID: 70, ExpiryDate: "2027-03-01", Step: 30, Recipient: "editor@example.com",
				Status: store.DeliverySent, Attempts: 1, CreatedAt: created, UpdatedAt: created}},
		},
	}
}

func TestSuiteImportMatchesUsersAndRewritesURLs(t *testing.T) {
	ctx := context.Background()
	e, p := newEmptySSOEnv(t)
	tok := adminToken(t, p)
	usersBefore, _ := e.st.Users(ctx)
	resp, body := suiteCall(e, http.MethodPost, "/api/suite/import", tok, importBody(t, "exp-42", minimalExport(),
		urlRewrite{From: "https://checklists.old.example", To: "https://checklists.new.example"},
		urlRewrite{From: "https://checklists.old.example/checklists/7", To: "https://special.new.example/x"}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("import: status %d: %s", resp.StatusCode, body)
	}
	var res importResponse
	json.Unmarshal(body, &res)
	if res.Users != (importUsers{Matched: 1, Created: 1}) || res.Imported["documents"] != 3 || res.Imported["reminderDeliveries"] != 1 {
		t.Errorf("result: %+v", res)
	}
	// The editor is matched by email whatever the case, and keeps their own name, role and language.
	editor, _ := e.st.UserByID(ctx, e.editor)
	if editor.Name != "editor" || editor.Role != store.RoleEditor || editor.Language != "fi" {
		t.Errorf("matched user changed: %+v", editor)
	}
	if users, _ := e.st.Users(ctx); len(users) != len(usersBefore)+1 {
		t.Errorf("%d users, %d before", len(users), len(usersBefore))
	}
	newUser, err := e.st.UserByEmail(ctx, "new.person@example.com")
	if err != nil || newUser.Active || newUser.Role != store.RoleViewer || newUser.Language != "en" || newUser.HasPassword() {
		t.Errorf("new user: %+v, %v", newUser, err)
	}
	permit, err := e.st.DocumentByID(ctx, 70, store.Viewer{Admin: true})
	if err != nil || permit.ResponsibleID != e.editor || permit.CategoryID != 40 || permit.Reference != "https://special.new.example/x" ||
		!slices.Equal(permit.ReminderDays, []int{30}) || permit.RenewalMonths != 12 {
		t.Errorf("permit: %+v, %v", permit, err)
	}
	if d, _ := e.st.DocumentByID(ctx, 71, store.Viewer{Admin: true}); d.Reference != "See https://checklists.old.example/a" {
		t.Errorf("plain text was rewritten: %q", d.Reference)
	}
	if d, _ := e.st.DocumentByID(ctx, 72, store.Viewer{Admin: true}); d.Reference != "https://checklists.new.example/checklists/1" ||
		d.Source != (store.DocumentSource{App: "contract-reminder", Title: "Cleaning", URL: "https://checklists.new.example/contracts/3"}) {
		t.Errorf("links not rewritten: %q, %+v", d.Reference, d.Source)
	}
	renewals, _ := e.st.Renewals(ctx, 70)
	if len(renewals) != 1 || renewals[0].ID != 90 || renewals[0].RenewedBy != "New Person" {
		t.Errorf("renewals: %+v", renewals)
	}
	// The imported categories replace the default ones, and the organization name is imported.
	if cats, _ := e.st.Categories(ctx); len(cats) != 1 || cats[0].ID != 40 || cats[0].Name != "Permits" {
		t.Errorf("categories: %+v", cats)
	}
	if got := e.st.Setting(ctx, "org_name", ""); got != "Imported Oy" {
		t.Errorf("org name %q", got)
	}
	if st := importStatus(e, tok); st.ImportedFrom == nil || *st.ImportedFrom != "exp-42" || st.Empty {
		t.Errorf("status: %+v", st)
	}
	// The sent reminder is not sent again.
	if _, claimed, err := e.st.ClaimDelivery(ctx, 70, domain.MustDate("2027-03-01"), 30, "EDITOR@example.com"); err != nil || claimed {
		t.Errorf("sent reminder claimed again: %v", err)
	}
	if id, err := e.st.CreateDocument(ctx, store.DocumentInput{Title: "Next"}, e.admin); err != nil || id != 73 {
		t.Errorf("next document: %d, %v", id, err)
	}
}

func TestSuiteImportRefusals(t *testing.T) {
	ctx := context.Background()

	// A tracker with documents of its own is not empty.
	full, p := newSSOEnv(t, true)
	tok := adminToken(t, p)
	st := importStatus(full, tok)
	docs := len(allDocuments(full))
	if st.Empty || st.Blocking["documents"] != docs || st.Blocking["renewals"] == 0 || st.Demo {
		t.Errorf("status of a full tracker: %+v", st)
	}
	resp, body := suiteCall(full, http.MethodPost, "/api/suite/import", tok, importBody(t, "x", minimalExport()))
	var conflict struct {
		Error    string         `json:"error"`
		Blocking map[string]int `json:"blocking"`
	}
	json.Unmarshal(body, &conflict)
	if resp.StatusCode != http.StatusConflict || conflict.Error != "not_empty" || !mapsEqual(conflict.Blocking, st.Blocking) {
		t.Errorf("import into a full tracker: status %d: %s", resp.StatusCode, body)
	}

	// Invalid documents change nothing, not even the example data.
	e, p := newEmptySSOEnv(t)
	tok = adminToken(t, p)
	if resp, _ := demoRequest(e, http.MethodPost, "", tok, "en"); resp.StatusCode != http.StatusOK {
		t.Fatal("demo")
	}
	demoBefore, _ := e.st.DemoCount(ctx)
	usersBefore, _ := e.st.Users(ctx)
	catsBefore, _ := e.st.Categories(ctx)

	cases := map[string]struct {
		body  []byte
		error string
	}{}
	add := func(name, want string, change func(*suiteExportDocument)) {
		doc := minimalExport()
		change(&doc)
		cases[name] = struct {
			body  []byte
			error string
		}{importBody(t, "bad", doc), want}
	}
	add("newer format version", "unsupported_format", func(d *suiteExportDocument) { d.FormatVersion = 2 })
	add("another app's format", "unsupported_format", func(d *suiteExportDocument) { d.Format = "contract-reminder-suite-export" })
	add("unknown category", "invalid_document", func(d *suiteExportDocument) { d.Data.Documents[0].CategoryID = ptr[int64](999) })
	add("unknown user", "invalid_document", func(d *suiteExportDocument) { d.Data.Documents[0].Responsible = ptr("u9") })
	add("renewal of an unknown document", "invalid_document", func(d *suiteExportDocument) { d.Data.Renewals[0].DocumentID = 999 })
	add("delivery of an unknown document", "invalid_document", func(d *suiteExportDocument) { d.Data.ReminderDeliveries[0].DocumentID = 999 })
	add("duplicate document id", "invalid_document", func(d *suiteExportDocument) { d.Data.Documents[1].ID = 70 })
	add("duplicate email", "invalid_document", func(d *suiteExportDocument) { d.Users[1].Email = "EDITOR@example.com" })
	add("bad date", "invalid_document", func(d *suiteExportDocument) { d.Data.Documents[0].ExpiryDate = ptr("2027-02-30") })
	add("issue after expiry", "invalid_document", func(d *suiteExportDocument) { d.Data.Documents[0].IssueDate = ptr("2028-01-01") })
	add("unsafe link", "invalid_document", func(d *suiteExportDocument) { d.Data.Documents[0].Reference = "javascript:alert(1)" })
	add("empty title", "invalid_document", func(d *suiteExportDocument) { d.Data.Documents[0].Title = " " })
	add("bad reminder days", "invalid_document", func(d *suiteExportDocument) { d.Data.Categories[0].ReminderDays = []int{30, 30} })
	add("bad status", "invalid_document", func(d *suiteExportDocument) { d.Data.ReminderDeliveries[0].Status = "lost" })
	add("bad time", "invalid_document", func(d *suiteExportDocument) { d.Data.Renewals[0].CreatedAt = "yesterday" })
	add("unsafe source link", "invalid_document", func(d *suiteExportDocument) { d.Data.Documents[2].SourceURL = "javascript:alert(1)" })
	add("bad source app", "invalid_document", func(d *suiteExportDocument) { d.Data.Documents[2].SourceApp = "Contract Reminder" })
	add("bad idempotency key", "invalid_document", func(d *suiteExportDocument) { d.Data.Documents[2].SuiteKey = ptr("a key") })
	add("the same key twice", "invalid_document", func(d *suiteExportDocument) {
		d.Data.Documents[0].SuiteKey = d.Data.Documents[2].SuiteKey
	})
	cases["wrong types"] = struct {
		body  []byte
		error string
	}{importBody(t, "bad", []byte(`{"contract":1,"format":"document-expiry-tracker-suite-export","formatVersion":1,"data":{"documents":[{"id":"x"}]}}`)), "invalid_document"}
	cases["not JSON"] = struct {
		body  []byte
		error string
	}{[]byte("{nope"), "invalid_document"}
	cases["no export id"] = struct {
		body  []byte
		error string
	}{importBody(t, "", minimalExport()), "invalid_document"}
	cases["bad rewrite"] = struct {
		body  []byte
		error string
	}{importBody(t, "bad", minimalExport(), urlRewrite{From: "javascript:", To: "https://x.example"}), "invalid_document"}

	for name, c := range cases {
		resp, body := suiteCall(e, http.MethodPost, "/api/suite/import", tok, c.body)
		var got struct {
			Error string `json:"error"`
		}
		json.Unmarshal(body, &got)
		if resp.StatusCode != http.StatusBadRequest || got.Error != c.error {
			t.Errorf("%s: status %d: %s", name, resp.StatusCode, body)
		}
	}
	st = importStatus(e, tok)
	if !st.Empty || st.ImportedFrom != nil || !st.Demo {
		t.Errorf("status after refused imports: %+v", st)
	}
	if n, _ := e.st.DemoCount(ctx); n != demoBefore {
		t.Errorf("demo data changed: %d, %d before", n, demoBefore)
	}
	users, _ := e.st.Users(ctx)
	cats, _ := e.st.Categories(ctx)
	if len(users) != len(usersBefore) || len(cats) != len(catsBefore) || e.st.Setting(ctx, "org_name", "") != "" {
		t.Errorf("refused imports changed users (%d, %d before) or categories (%d, %d before)", len(users), len(usersBefore), len(cats), len(catsBefore))
	}
}

func TestSuiteImportTakesLargeDocuments(t *testing.T) {
	e, p := newEmptySSOEnv(t)
	doc := minimalExport()
	notes := strings.Repeat("Notes of a large organization. ", 120)
	for i := range 400 {
		doc.Data.Documents = append(doc.Data.Documents, store.SuiteDocument{ID: int64(1000 + i), Title: "Document", Notes: notes,
			CreatedAt: "2026-01-02T03:04:05Z", UpdatedAt: "2026-01-02T03:04:05Z"})
	}
	body := importBody(t, "large", doc)
	if len(body) < 1<<20 {
		t.Fatalf("the body is only %d bytes", len(body))
	}
	if resp, out := suiteCall(e, http.MethodPost, "/api/suite/import", adminToken(t, p), body); resp.StatusCode != http.StatusOK {
		t.Errorf("large import: status %d: %.300s", resp.StatusCode, out)
	}
}
