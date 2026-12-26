package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/demo"
	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/sso/ssotest"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

func demoRequest(e *env, method, query, token, lang string) (*http.Response, demoResponse) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.ts.URL+"/api/suite/demo"+query, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if lang != "" {
		req.Header.Set("Accept-Language", lang)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var d demoResponse
	if resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(&d); err != nil {
			e.t.Fatal(err)
		}
	} else {
		io.Copy(io.Discard, resp.Body)
	}
	return resp, d
}

func testDay() domain.Date { return domain.DateOf(testNow, time.UTC) }

// clearDocuments removes the documents of the test setup, so that the tests see only what the demo adds.
func clearDocuments(e *env) {
	e.t.Helper()
	ctx := context.Background()
	for _, archived := range []bool{false, true} {
		docs, err := e.st.Documents(ctx, store.Filter{Archived: archived}, store.Viewer{Admin: true})
		if err != nil {
			e.t.Fatal(err)
		}
		for _, d := range docs {
			if err := e.st.DeleteDocument(ctx, d.ID); err != nil {
				e.t.Fatal(err)
			}
		}
	}
}

// allDocuments returns every document, archived ones included, by title.
func allDocuments(e *env) map[string][]store.Document {
	e.t.Helper()
	out := map[string][]store.Document{}
	for _, archived := range []bool{false, true} {
		docs, err := e.st.Documents(context.Background(), store.Filter{Archived: archived}, store.Viewer{Admin: true})
		if err != nil {
			e.t.Fatal(err)
		}
		for _, d := range docs {
			out[d.Title] = append(out[d.Title], d)
		}
	}
	return out
}

// demoItems is the number of records the demo stores when all its categories exist already.
func demoItems(lang string) int {
	data := demo.Suite(lang, testNow, time.UTC)
	n := len(data.Users) + len(data.Documents)
	for _, d := range data.Documents {
		n += len(d.Renewals)
		if d.Task != nil {
			n++
		}
	}
	return n
}

func TestSuiteDemoAccess(t *testing.T) {
	plain := newEnv(t)
	if resp, _ := demoRequest(plain, http.MethodPost, "", "x", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("without single sign-on: status %d", resp.StatusCode)
	}

	e, p := newSSOEnv(t, true)
	for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		resp, _ := demoRequest(e, m, "", "", "")
		if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("WWW-Authenticate") == "" || resp.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s without a token: status %d", m, resp.StatusCode)
		}
		if resp, _ := demoRequest(e, m, "", p.Sign(t, ssotest.Person("sub-x", "x@example.com", clientID)), ""); resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s without a role: status %d", m, resp.StatusCode)
		}
	}
	for _, role := range []string{"viewer", "editor"} {
		tok := p.Sign(t, ssotest.Person("sub-"+role, role+"@example.com", clientID, role))
		if resp, d := demoRequest(e, http.MethodGet, "", tok, ""); resp.StatusCode != http.StatusOK || d.Contract != 1 || d.App != clientID ||
			d.Demo.Present || d.Demo.Items != 0 {
			t.Errorf("%s GET: status %d, %+v", role, resp.StatusCode, d)
		}
		for _, m := range []string{http.MethodPost, http.MethodDelete} {
			if resp, _ := demoRequest(e, m, "", tok, ""); resp.StatusCode != http.StatusForbidden {
				t.Errorf("%s %s: status %d", role, m, resp.StatusCode)
			}
		}
	}
	admin := p.Sign(t, ssotest.Person("sub-admin", "admin@example.com", clientID, "admin"))
	for _, q := range []string{"?tz=Mars/Olympus", "?tz=Local", "?tz=../../etc/passwd"} {
		if resp, _ := demoRequest(e, http.MethodPost, q, admin, ""); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("POST %s: status %d", q, resp.StatusCode)
		}
	}
	if resp, d := demoRequest(e, http.MethodGet, "", admin, ""); resp.StatusCode != http.StatusOK || d.Demo.Present {
		t.Errorf("nothing was added on errors: %+v", d)
	}
}

func TestSuiteDemoAddsMarkedData(t *testing.T) {
	e, p := newSSOEnv(t, true)
	ctx := context.Background()
	clearDocuments(e)
	real, err := e.st.CreateDocument(ctx, store.DocumentInput{Title: "Real permit", ExpiryDate: testDay().AddDays(90)}, e.admin)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := e.st.DocumentByID(ctx, real, store.Viewer{Admin: true})
	usersBefore, _ := e.st.Users(ctx)
	categoriesBefore, _ := e.st.Categories(ctx)

	adminTok := p.Sign(t, ssotest.Person("sub-admin", "admin@example.com", clientID, "admin"))
	started := time.Now()
	resp, d := demoRequest(e, http.MethodPost, "?tz=Europe/Helsinki", adminTok, "en")
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Errorf("adding the demo data took %s", elapsed)
	}
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" || d.Contract != 1 || d.App != clientID ||
		!d.Demo.Present || d.Demo.Items != demoItems("en") {
		t.Fatalf("POST: status %d, %+v, want %d items", resp.StatusCode, d, demoItems("en"))
	}
	if _, g := demoRequest(e, http.MethodGet, "", adminTok, ""); !reflect.DeepEqual(g.Demo, d.Demo) {
		t.Errorf("GET after POST: %+v", g.Demo)
	}

	// Posting again leaves one fresh set.
	if _, d2 := demoRequest(e, http.MethodPost, "?tz=Europe/Helsinki", adminTok, "en"); d2.Demo.Items != d.Demo.Items || !d2.Demo.Present {
		t.Errorf("second POST: %+v", d2.Demo)
	}
	docs := allDocuments(e)
	for title, ds := range docs {
		if len(ds) != 1 {
			t.Errorf("%d documents %q", len(ds), title)
		}
	}
	if len(docs) != len(demo.Suite("en", testNow, time.UTC).Documents)+1 {
		t.Errorf("%d documents", len(docs))
	}
	if docs["Forklift 2 periodic inspection"] == nil || docs["Trukki 2, määräaikaistarkastus"] != nil {
		t.Error("the demo is not in English")
	}

	// Real data is untouched, the English categories are used as they are, and the demo people are new.
	if after, _ := e.st.DocumentByID(ctx, real, store.Viewer{Admin: true}); after.Title != before.Title || !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Errorf("real document changed: %+v", after)
	}
	if cats, _ := e.st.Categories(ctx); len(cats) != len(categoriesBefore) {
		t.Errorf("%d categories, %d before", len(cats), len(categoriesBefore))
	}
	users, _ := e.st.Users(ctx)
	if len(users) != len(usersBefore)+4 {
		t.Errorf("%d users, %d before", len(users), len(usersBefore))
	}
	adminUser, _ := e.st.UserByEmail(ctx, "admin@example.com")
	if adminUser.OIDCSubject != "sub-admin" || adminUser.Role != store.RoleAdmin {
		t.Errorf("the caller is not linked like at sign-in: %+v", adminUser)
	}

	// Demo people cannot sign in: no password, inactive, and single sign-on does not link them.
	maija, err := e.st.UserByEmail(ctx, "maija.virtanen@demo.invalid")
	if err != nil || maija.Active || maija.HasPassword() || maija.SingleSignOn() || maija.Name != "Maija Virtanen" {
		t.Fatalf("demo user: %+v, %v", maija, err)
	}
	if resp := e.anonymous().post("/login", url.Values{"email": {maija.Email}, "password": {testPassword}}); resp.StatusCode == http.StatusSeeOther {
		t.Error("a demo user signed in with a password")
	}
	_, resp, body := signIn(t, e, p, ssotest.Person("sub-maija", maija.Email, clientID, "editor"))
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "could not be linked") {
		t.Errorf("single sign-on as a demo user: status %d", resp.StatusCode)
	}
	if resp, _ := summaryRequest(e, p.Sign(t, ssotest.Person("sub-maija", maija.Email, clientID, "admin")), ""); resp.StatusCode != http.StatusForbidden {
		t.Errorf("suite request as a demo user: status %d", resp.StatusCode)
	}
	if u, _ := e.st.UserByEmail(ctx, maija.Email); u.SingleSignOn() {
		t.Error("a demo user was linked to single sign-on")
	}

	// Every number of the summary is non-zero for the caller, with danger and warning tones.
	_, s := summaryRequest(e, adminTok, "en")
	tones := map[string]bool{}
	for _, it := range s.Items {
		if it.Value == 0 {
			t.Errorf("summary %s is 0", it.ID)
		}
		tones[it.Tone] = true
	}
	if !tones["danger"] || !tones["warning"] {
		t.Errorf("summary tones: %v", tones)
	}

	// The caller's day: their own document expires, their reminders fall on it and renewals were recorded earlier.
	helsinki, _ := time.LoadLocation("Europe/Helsinki")
	day := testNow.In(helsinki).Format(time.DateOnly)
	_, f := feedRequest(e, adminTok, "?date="+day+"&tz=Europe/Helsinki", "en")
	items := checkFeed(t, "demo feed", f, day, helsinki)
	own := docs["Forklift 2 periodic inspection"][0]
	if it, ok := items[fmt.Sprintf("expiry:%d", own.ID)]; !ok || it.Tone != "danger" || own.ResponsibleID != e.admin {
		t.Errorf("the caller's own expiry is missing: %+v", f.Items)
	}
	var reminders, activity int
	for _, it := range f.Items {
		switch {
		case strings.HasPrefix(it.ID, "reminder:"):
			reminders++
		case it.Kind == "activity":
			activity++
		}
	}
	if reminders < 2 || activity < 2 {
		t.Errorf("%d reminders and %d activity items: %+v", reminders, activity, f.Items)
	}

	// The tracker's pages work with the demo data.
	c := e.login("admin@example.com")
	for _, path := range []string{"/", "/documents", "/documents?archived=1", "/calendar", "/users", "/categories",
		fmt.Sprintf("/documents/%d", own.ID), fmt.Sprintf("/users/%d/edit", maija.ID)} {
		if resp, body := c.get(path); resp.StatusCode != http.StatusOK {
			t.Errorf("%s: status %d", path, resp.StatusCode)
		} else {
			checkPage(t, path, body)
		}
	}
}

func TestSuiteDemoRemovesOnlyDemoData(t *testing.T) {
	e, p := newSSOEnv(t, true)
	ctx := context.Background()
	adminTok := p.Sign(t, ssotest.Person("sub-admin", "admin@example.com", clientID, "admin"))
	// The tracker's categories are in English, and "Equipment inspections" was deleted: the Finnish demo uses
	// the other categories as they are and brings that one, as "Laitteiden tarkastukset".
	if err := e.st.DeleteCategory(ctx, categoryID(e, "Equipment inspections")); err != nil {
		t.Fatal(err)
	}
	docsBefore := allDocuments(e)
	usersBefore, _ := e.st.Users(ctx)
	categoriesBefore, _ := e.st.Categories(ctx)

	resp, d := demoRequest(e, http.MethodPost, "", adminTok, "fi-FI,fi;q=0.9")
	if resp.StatusCode != http.StatusOK || d.Demo.Items != demoItems("fi")+1 {
		t.Fatalf("POST: status %d, %+v", resp.StatusCode, d)
	}
	docs := allDocuments(e)
	if docs["Trukki 2, määräaikaistarkastus"] == nil {
		t.Fatal("the demo is not in Finnish")
	}
	_, f := feedRequest(e, adminTok, "", "fi")
	if !slices.ContainsFunc(f.Items, func(it feedItem) bool { return it.Title == "Päättyy: Trukki 2, määräaikaistarkastus" }) {
		t.Errorf("Finnish feed: %+v", f.Items)
	}

	// Real records that refer to demo records: a document whose responsible person is a demo user, in a demo
	// category, with a demo user among its reminder recipients; and a renewal recorded on a real document by a
	// demo user.
	juha, _ := e.st.UserByEmail(ctx, "juha.nieminen@demo.invalid")
	var demoCategory int64
	cats, _ := e.st.Categories(ctx)
	for _, c := range cats {
		if c.Name == "Laitteiden tarkastukset" {
			demoCategory = c.ID
		}
	}
	if demoCategory == 0 {
		t.Fatal("no Finnish demo category")
	}
	real, err := e.st.CreateDocument(ctx, store.DocumentInput{Title: "Real permit", CategoryID: demoCategory, ResponsibleID: juha.ID,
		ExpiryDate: testDay().AddDays(40), ExtraRecipients: "boss@example.com, Juha.Nieminen@demo.invalid"}, e.admin)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.Renew(ctx, real, testDay(), testDay(), testDay().AddDays(400), "", juha.ID); err != nil {
		t.Fatal(err)
	}

	resp, d = demoRequest(e, http.MethodDelete, "", adminTok, "")
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" || d.Demo.Present || d.Demo.Items != 0 {
		t.Fatalf("DELETE: status %d, %+v", resp.StatusCode, d)
	}
	after := allDocuments(e)
	if len(after) != len(docsBefore)+1 {
		t.Errorf("%d documents after, %d before", len(after), len(docsBefore))
	}
	for title := range docsBefore {
		if len(after[title]) != len(docsBefore[title]) {
			t.Errorf("document %q: %d, %d before", title, len(after[title]), len(docsBefore[title]))
		}
	}
	kept, err := e.st.DocumentByID(ctx, real, store.Viewer{Admin: true})
	if err != nil || kept.ResponsibleID != 0 || kept.CategoryID != 0 || kept.ExtraRecipients != "boss@example.com" {
		t.Errorf("real document after DELETE: %+v, %v", kept, err)
	}
	if renewals, _ := e.st.Renewals(ctx, real); len(renewals) != 1 || renewals[0].RenewedBy != "" {
		t.Errorf("real renewal after DELETE: %+v", renewals)
	}
	if users, _ := e.st.Users(ctx); len(users) != len(usersBefore) {
		t.Errorf("%d users after, %d before", len(users), len(usersBefore))
	}
	if cats, _ := e.st.Categories(ctx); len(cats) != len(categoriesBefore) {
		t.Errorf("%d categories after, %d before", len(cats), len(categoriesBefore))
	}
	if _, err := e.st.UserByEmail(ctx, juha.Email); err == nil {
		t.Error("a demo user is left")
	}

	// The tracker works as before, and removing again is harmless.
	if resp, s := summaryRequest(e, adminTok, "en"); resp.StatusCode != http.StatusOK || len(s.Items) != 4 {
		t.Errorf("summary after DELETE: status %d", resp.StatusCode)
	}
	if resp, d := demoRequest(e, http.MethodDelete, "", adminTok, ""); resp.StatusCode != http.StatusOK || d.Demo.Present {
		t.Errorf("second DELETE: status %d, %+v", resp.StatusCode, d)
	}
	c := e.login("admin@example.com")
	for _, path := range []string{"/", "/documents", "/users", "/categories", fmt.Sprintf("/documents/%d", real)} {
		if resp, _ := c.get(path); resp.StatusCode != http.StatusOK {
			t.Errorf("%s: status %d", path, resp.StatusCode)
		}
	}
}

// categoryID returns the ID of the category with the name.
func categoryID(e *env, name string) int64 {
	e.t.Helper()
	cats, err := e.st.Categories(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	for _, c := range cats {
		if c.Name == name {
			return c.ID
		}
	}
	e.t.Fatalf("no category %q", name)
	return 0
}

// sameCategories tells whether two lists of categories have the same categories with the same settings.
func sameCategories(a, b []store.Category) bool {
	return slices.EqualFunc(a, b, func(x, y store.Category) bool {
		return x.ID == y.ID && x.Name == y.Name && x.Description == y.Description && slices.Equal(x.ReminderDays, y.ReminderDays) &&
			x.RenewalMonths == y.RenewalMonths
	})
}

// The demo data is the same in both languages, with the same number of records, whatever the language of the
// tracker's own (default) categories; removing it leaves the tracker's categories and documents as they were.
func TestSuiteDemoIsTheSameInEveryLanguage(t *testing.T) {
	if demoItems("en") != demoItems("fi") {
		t.Fatalf("%d records in English, %d in Finnish", demoItems("en"), demoItems("fi"))
	}
	for _, trackerLang := range []string{"en", "fi"} {
		e, p := newSSOEnv(t, true)
		ctx := context.Background()
		if trackerLang == "fi" {
			// A Finnish tracker: the default categories were created in Finnish on first start.
			cats, _ := e.st.Categories(ctx)
			for _, c := range cats {
				if err := e.st.DeleteCategory(ctx, c.ID); err != nil {
					t.Fatal(err)
				}
			}
			if err := demo.SeedCategories(ctx, e.st, "fi"); err != nil {
				t.Fatal(err)
			}
		}
		adminTok := p.Sign(t, ssotest.Person("sub-admin", "admin@example.com", clientID, "admin"))
		categoriesBefore, _ := e.st.Categories(ctx)
		docsBefore := allDocuments(e)
		for _, lang := range []string{"en", "fi", "en"} {
			resp, d := demoRequest(e, http.MethodPost, "", adminTok, lang)
			if resp.StatusCode != http.StatusOK || d.Demo.Items != demoItems(lang) {
				t.Errorf("%s tracker, %s demo: status %d, %+v, want %d items", trackerLang, lang, resp.StatusCode, d, demoItems(lang))
			}
			if cats, _ := e.st.Categories(ctx); !sameCategories(cats, categoriesBefore) {
				t.Errorf("%s tracker, %s demo: categories %+v, before %+v", trackerLang, lang, cats, categoriesBefore)
			}
			resp, d = demoRequest(e, http.MethodDelete, "", adminTok, "")
			if resp.StatusCode != http.StatusOK || d.Demo.Present || d.Demo.Items != 0 {
				t.Errorf("%s tracker, %s demo, DELETE: status %d, %+v", trackerLang, lang, resp.StatusCode, d)
			}
			if cats, _ := e.st.Categories(ctx); !sameCategories(cats, categoriesBefore) {
				t.Errorf("%s tracker, %s demo, after DELETE: categories %+v, before %+v", trackerLang, lang, cats, categoriesBefore)
			}
			if docs := allDocuments(e); len(docs) != len(docsBefore) {
				t.Errorf("%s tracker, %s demo, after DELETE: %d documents, %d before", trackerLang, lang, len(docs), len(docsBefore))
			}
		}
	}
}

// A category of the organisation's own with the name of a demo category is used as it is, and removing the
// demo data keeps it, with its settings and its own documents.
func TestSuiteDemoUsesTheOrganisationsCategory(t *testing.T) {
	for _, lang := range []string{"en", "fi"} {
		e, p := newSSOEnv(t, true)
		ctx := context.Background()
		adminTok := p.Sign(t, ssotest.Person("sub-admin", "admin@example.com", clientID, "admin"))
		// The organisation's own "Työturvallisuus" next to the English default categories, with its own settings.
		own, err := e.st.SaveCategory(ctx, store.Category{Name: "Työturvallisuus", Description: "Our own", ReminderDays: []int{45}, RenewalMonths: 24})
		if err != nil {
			t.Fatal(err)
		}
		real, err := e.st.CreateDocument(ctx, store.DocumentInput{Title: "Real safety card", CategoryID: own, ExpiryDate: testDay().AddDays(90)}, e.admin)
		if err != nil {
			t.Fatal(err)
		}
		categoriesBefore, _ := e.st.Categories(ctx)

		resp, d := demoRequest(e, http.MethodPost, "", adminTok, lang)
		if resp.StatusCode != http.StatusOK || d.Demo.Items != demoItems(lang) {
			t.Fatalf("%s: status %d, %+v, want %d items", lang, resp.StatusCode, d, demoItems(lang))
		}
		want := own
		title := "Tulityökortti"
		if lang == "en" {
			want, title = categoryID(e, "Workplace safety"), "Hot work card"
		}
		demoDocs := slices.DeleteFunc(allDocuments(e)[title], func(d store.Document) bool { return !d.Demo })
		if len(demoDocs) != 1 || demoDocs[0].CategoryID != want {
			t.Errorf("%s: %q is not in the existing category: %+v", lang, title, demoDocs)
		}
		if cats, _ := e.st.Categories(ctx); !sameCategories(cats, categoriesBefore) {
			t.Errorf("%s: categories %+v, before %+v", lang, cats, categoriesBefore)
		}

		if resp, d := demoRequest(e, http.MethodDelete, "", adminTok, ""); resp.StatusCode != http.StatusOK || d.Demo.Present {
			t.Fatalf("%s DELETE: status %d, %+v", lang, resp.StatusCode, d)
		}
		if cats, _ := e.st.Categories(ctx); !sameCategories(cats, categoriesBefore) {
			t.Errorf("%s after DELETE: categories %+v, before %+v", lang, cats, categoriesBefore)
		}
		if kept, err := e.st.DocumentByID(ctx, real, store.Viewer{Admin: true}); err != nil || kept.CategoryID != own {
			t.Errorf("%s: real document after DELETE: %+v, %v", lang, kept, err)
		}
	}
}
