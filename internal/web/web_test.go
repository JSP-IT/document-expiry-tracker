package web

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/auth"
	"github.com/JSP-IT/document-expiry-tracker/internal/demo"
	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/outbound"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

const testPassword = "correct horse battery"

var testNow = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

type env struct {
	t       *testing.T
	st      *store.Store
	ts      *httptest.Server
	srv     *Server
	admin   int64
	editor  int64
	viewer  int64
	other   int64 // a second editor
	secret  int64 // a confidential document the admin is responsible for
	expired int64 // a document that has expired
}

func newEnv(t *testing.T) *env { t.Helper(); return newEnvWith(t, nil) }

// newEnvWith is newEnv with a change to the server configuration.
func newEnvWith(t *testing.T, configure func(*Config)) *env {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	st.Now = func() time.Time { return testNow }
	ctx := context.Background()
	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	add := func(email string, role store.Role, lang string) int64 {
		id, err := st.CreateUser(ctx, store.User{Email: email, Name: strings.Split(email, "@")[0], Role: role, Language: lang, Active: true, PasswordHash: hash})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	e := &env{t: t, st: st}
	e.admin = add("admin@example.com", store.RoleAdmin, "en")
	e.editor = add("editor@example.com", store.RoleEditor, "fi")
	e.viewer = add("viewer@example.com", store.RoleViewer, "en")
	e.other = add("other@example.com", store.RoleEditor, "en")
	today := domain.DateOf(testNow, time.UTC)
	if err := demo.Seed(ctx, st, "en", today, e.admin); err != nil {
		t.Fatal(err)
	}
	docs, err := st.Documents(ctx, store.Filter{Today: today}, store.Viewer{UserID: e.admin, Admin: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range docs {
		if d.Confidential {
			e.secret = d.ID
		}
		if d.Status(today) == domain.StatusExpired && e.expired == 0 {
			e.expired = d.ID
		}
	}
	if e.secret == 0 || e.expired == 0 {
		t.Fatal("demo data lacks a confidential or an expired document")
	}
	cfg := Config{Location: time.UTC, DefaultLang: "en", Version: "test", Out: outbound.New(false)}
	if configure != nil {
		configure(&cfg)
	}
	srv, err := New(cfg, st, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	srv.Now = func() time.Time { return testNow }
	e.srv = srv
	e.ts = httptest.NewServer(srv.Handler())
	t.Cleanup(e.ts.Close)
	return e
}

type client struct {
	e    *env
	http *http.Client
	csrf string
}

func (e *env) anonymous() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e: e, http: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

var csrfMeta = regexp.MustCompile(`<meta name="csrf-token" content="([^"]+)">`)

func (e *env) login(email string) *client {
	e.t.Helper()
	c := e.anonymous()
	resp := c.post("/login", url.Values{"email": {email}, "password": {testPassword}})
	if resp.StatusCode != http.StatusSeeOther {
		e.t.Fatalf("login %s: status %d", email, resp.StatusCode)
	}
	_, body := c.get("/account")
	m := csrfMeta.FindStringSubmatch(body)
	if m == nil {
		e.t.Fatal("no CSRF token on the page")
	}
	c.csrf = m[1]
	return c
}

func (c *client) do(req *http.Request) (*http.Response, string) {
	c.e.t.Helper()
	resp, err := c.http.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func (c *client) get(path string, headers ...string) (*http.Response, string) {
	req, _ := http.NewRequest(http.MethodGet, c.e.ts.URL+path, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	return c.do(req)
}

func (c *client) postBody(path string, form url.Values) (*http.Response, string) {
	if c.csrf != "" && form.Get("csrf") == "" {
		form.Set("csrf", c.csrf)
	}
	req, _ := http.NewRequest(http.MethodPost, c.e.ts.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.do(req)
}

func (c *client) post(path string, form url.Values) *http.Response {
	resp, _ := c.postBody(path, form)
	return resp
}

var leftoverKey = regexp.MustCompile(`>\s*(nav|field|document|documents|category|user|account|settings|renewal|status|role|error|notice|filter|calendar|dashboard|delivery|lang|login|common|export|step|days|report|task)\.[a-z_.]+\s*<`)

func checkPage(t *testing.T, path, body string) {
	t.Helper()
	if strings.Contains(body, "%!") {
		t.Errorf("%s: formatting error in output", path)
	}
	if m := leftoverKey.FindString(body); m != "" {
		t.Errorf("%s: untranslated message key %q", path, m)
	}
}

func TestEveryPageRendersInBothLanguages(t *testing.T) {
	e := newEnv(t)
	pages := []string{"/", "/documents", "/documents?status=expired", "/documents?archived=1", "/documents?q=forklift",
		"/documents/new", fmt.Sprintf("/documents/%d", e.expired), fmt.Sprintf("/documents/%d/edit", e.expired),
		fmt.Sprintf("/documents/%d", e.secret), "/calendar", "/calendar?month=2027-02", "/calendar?month=nonsense",
		"/categories", "/categories/new", "/categories/1/edit", "/users", "/users/new", fmt.Sprintf("/users/%d/edit", e.editor),
		"/settings", "/account"}
	for _, lang := range []string{"en", "fi"} {
		c := e.login("admin@example.com")
		if resp := c.post("/account/language", url.Values{"lang": {lang}}); resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("language: %d", resp.StatusCode)
		}
		for _, p := range pages {
			resp, body := c.get(p)
			if resp.StatusCode != http.StatusOK {
				t.Errorf("%s %s: status %d", lang, p, resp.StatusCode)
				continue
			}
			if !strings.Contains(body, `<html lang="`+lang+`">`) {
				t.Errorf("%s %s: wrong language", lang, p)
			}
			checkPage(t, lang+" "+p, body)
		}
	}
	// The sign-in page in both languages.
	for _, lang := range []string{"en", "fi"} {
		c := e.anonymous()
		c.post("/language", url.Values{"lang": {lang}})
		_, body := c.get("/login")
		if !strings.Contains(body, `<html lang="`+lang+`">`) {
			t.Errorf("login page not in %s", lang)
		}
		checkPage(t, "login "+lang, body)
	}
}

func TestSignInRequiredAndNextIsLocal(t *testing.T) {
	e := newEnv(t)
	c := e.anonymous()
	resp, _ := c.get("/documents?status=expired")
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/login?next=%2Fdocuments%3Fstatus%3Dexpired" {
		t.Fatalf("redirect: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp, _ = c.get("/documents", "HX-Request", "true")
	if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("HX-Redirect") == "" {
		t.Errorf("htmx request without session: %d", resp.StatusCode)
	}
	for _, next := range []string{"//evil.example", "https://evil.example", "/\\evil.example", "/\t/evil.example"} {
		resp := c.post("/login", url.Values{"email": {"admin@example.com"}, "password": {testPassword}, "next": {next}})
		if loc := resp.Header.Get("Location"); loc != "/" {
			t.Errorf("next %q: redirected to %q", next, loc)
		}
		c = e.anonymous()
	}
	resp = c.post("/login", url.Values{"email": {"admin@example.com"}, "password": {testPassword}, "next": {"/calendar"}})
	if loc := resp.Header.Get("Location"); loc != "/calendar" {
		t.Errorf("local next: %q", loc)
	}
}

func TestLoginFailuresAreThrottled(t *testing.T) {
	e := newEnv(t)
	c := e.anonymous()
	// An unknown address gets the same answer as a wrong password.
	resp, body := c.postBody("/login", url.Values{"email": {"nobody@example.com"}, "password": {"wrong password!"}})
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "The email address or password is wrong.") {
		t.Errorf("unknown user: %d", resp.StatusCode)
	}
	for i := 0; i < 4; i++ {
		if resp := c.post("/login", url.Values{"email": {"admin@example.com"}, "password": {"wrong password!"}}); resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d", i, resp.StatusCode)
		}
	}
	// Five failures from one address block it, even with the right password.
	if resp := c.post("/login", url.Values{"email": {"admin@example.com"}, "password": {testPassword}}); resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("after 5 failures: %d", resp.StatusCode)
	}
}

func TestInactiveUserCannotSignIn(t *testing.T) {
	e := newEnv(t)
	u, _ := e.st.UserByID(context.Background(), e.other)
	u.Active = false
	if err := e.st.UpdateUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	if resp := e.anonymous().post("/login", url.Values{"email": {"other@example.com"}, "password": {testPassword}}); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("inactive user: %d", resp.StatusCode)
	}
}

func TestCSRFAndOrigin(t *testing.T) {
	e := newEnv(t)
	c := e.login("admin@example.com")
	form := url.Values{"org_name": {"Example Ltd"}, "csrf": {"wrong"}}
	if resp := c.post("/settings", form); resp.StatusCode != http.StatusForbidden {
		t.Errorf("wrong token: %d", resp.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodPost, e.ts.URL+"/settings", strings.NewReader(url.Values{"org_name": {"X"}, "csrf": {c.csrf}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://evil.example")
	if resp, _ := c.do(req); resp.StatusCode != http.StatusForbidden {
		t.Errorf("foreign origin: %d", resp.StatusCode)
	}
	// The htmx header works as well as the form field.
	req, _ = http.NewRequest(http.MethodPost, e.ts.URL+"/settings", strings.NewReader("org_name=Example+Ltd"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", c.csrf)
	req.Header.Set("HX-Request", "true")
	if resp, _ := c.do(req); resp.StatusCode != http.StatusNoContent || resp.Header.Get("HX-Redirect") != "/settings?notice=saved" {
		t.Errorf("htmx header: %d %q", resp.StatusCode, resp.Header.Get("HX-Redirect"))
	}
	if got := e.st.Setting(context.Background(), "org_name", ""); got != "Example Ltd" {
		t.Errorf("org name %q", got)
	}
}

func TestSecurityHeadersAndNoInlineCode(t *testing.T) {
	e := newEnv(t)
	c := e.login("admin@example.com")
	resp, body := c.get(fmt.Sprintf("/documents/%d", e.expired))
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe") {
		t.Errorf("CSP %q", csp)
	}
	if resp.Header.Get("X-Frame-Options") != "DENY" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("missing security headers")
	}
	for _, bad := range []string{"<script>", "style=", "onclick", "onsubmit", "javascript:"} {
		if strings.Contains(body, bad) {
			t.Errorf("page contains %q", bad)
		}
	}
}

func TestRoles(t *testing.T) {
	e := newEnv(t)
	viewer := e.login("viewer@example.com")
	for _, p := range []string{"/documents/new", fmt.Sprintf("/documents/%d/edit", e.expired), "/categories/new", "/users", "/settings"} {
		if resp, _ := viewer.get(p); resp.StatusCode != http.StatusForbidden {
			t.Errorf("viewer GET %s: %d", p, resp.StatusCode)
		}
	}
	if resp := viewer.post(fmt.Sprintf("/documents/%d/archive", e.expired), url.Values{}); resp.StatusCode != http.StatusForbidden {
		t.Errorf("viewer archive: %d", resp.StatusCode)
	}
	if resp, _ := viewer.get("/export/documents.csv"); resp.StatusCode != http.StatusOK {
		t.Errorf("viewer export: %d", resp.StatusCode)
	}

	editor := e.login("editor@example.com")
	for _, p := range []string{"/users", "/settings"} {
		if resp, _ := editor.get(p); resp.StatusCode != http.StatusForbidden {
			t.Errorf("editor GET %s: %d", p, resp.StatusCode)
		}
	}
	if resp := editor.post(fmt.Sprintf("/documents/%d/delete", e.expired), url.Values{}); resp.StatusCode != http.StatusForbidden {
		t.Errorf("editor delete: %d", resp.StatusCode)
	}
	if resp, _ := editor.get("/categories/new"); resp.StatusCode != http.StatusOK {
		t.Errorf("editor categories: %d", resp.StatusCode)
	}

	admin := e.login("admin@example.com")
	if resp := admin.post(fmt.Sprintf("/documents/%d/delete", e.expired), url.Values{}); resp.StatusCode != http.StatusSeeOther {
		t.Errorf("admin delete: %d", resp.StatusCode)
	}
	if resp, _ := admin.get(fmt.Sprintf("/documents/%d", e.expired)); resp.StatusCode != http.StatusNotFound {
		t.Errorf("deleted document: %d", resp.StatusCode)
	}
}

func TestConfidentialDocumentsAreHidden(t *testing.T) {
	e := newEnv(t)
	d, _ := e.st.DocumentByID(context.Background(), e.secret, store.Viewer{Admin: true})
	editor := e.login("editor@example.com")
	path := fmt.Sprintf("/documents/%d", e.secret)
	for _, p := range []string{path, path + "/edit"} {
		if resp, _ := editor.get(p); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", p, resp.StatusCode)
		}
	}
	if resp := editor.post(path+"/archive", url.Values{}); resp.StatusCode != http.StatusNotFound {
		t.Errorf("archive: %d", resp.StatusCode)
	}
	for _, p := range []string{"/", "/documents", "/calendar?month=2027-10", "/export/documents.csv"} {
		if _, body := editor.get(p); strings.Contains(body, d.Title) {
			t.Errorf("%s shows the confidential document", p)
		}
	}
	admin := e.login("admin@example.com")
	if _, body := admin.get("/documents"); !strings.Contains(body, d.Title) {
		t.Error("the administrator does not see the confidential document")
	}
}

func TestEditorCannotMakeOthersDocumentsConfidential(t *testing.T) {
	e := newEnv(t)
	editor := e.login("editor@example.com")
	form := url.Values{"title": {"Crane inspection"}, "responsible_id": {fmt.Sprint(e.other)}, "confidential": {"on"},
		"reminder_mode": {"category"}, "renewal_mode": {"category"}}
	if resp := editor.post("/documents", form); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("confidential for someone else: %d", resp.StatusCode)
	}
	form.Set("responsible_id", fmt.Sprint(e.editor))
	if resp := editor.post("/documents", form); resp.StatusCode != http.StatusSeeOther {
		t.Errorf("confidential for oneself: %d", resp.StatusCode)
	}
}

func TestCreateValidateAndRenew(t *testing.T) {
	e := newEnv(t)
	c := e.login("editor@example.com")
	form := url.Values{"title": {"Crane inspection"}, "category_id": {"3"}, "owner": {"Crane 1"}, "responsible_id": {fmt.Sprint(e.editor)},
		"issue_date": {"2026-01-10"}, "expiry_date": {"2027-01-09"}, "reminder_mode": {"own"}, "reminder_days": {"30, 7"},
		"renewal_mode": {"own"}, "renewal_months": {"12"}, "reference": {"javascript:alert(1)"}}
	resp, body := c.postBody("/documents", form)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "aria-invalid") {
		t.Fatalf("unsafe reference accepted: %d", resp.StatusCode)
	}
	for _, bad := range []string{"data:text/html,x", "//evil.example/x", "https://user:pw@example.com/", "vbscript:x"} {
		form.Set("reference", bad)
		if resp := c.post("/documents", form); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("reference %q accepted", bad)
		}
	}
	form.Set("reference", "https://files.example.com/crane.pdf")
	form.Set("reminder_days", "30, 7, 900")
	if resp := c.post("/documents", form); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Error("reminder day 900 accepted")
	}
	form.Set("reminder_days", "30, 7")
	form.Set("expiry_date", "2025-12-31")
	if resp := c.post("/documents", form); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Error("expiry before issue accepted")
	}
	form.Set("expiry_date", "2027-01-09")
	resp = c.post("/documents", form)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create: %d", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	if !strings.HasSuffix(loc, "?notice=created") {
		t.Fatalf("location %q", loc)
	}
	path := strings.TrimSuffix(loc, "?notice=created")
	_, body = c.get(path)
	if !strings.Contains(body, `href="https://files.example.com/crane.pdf" rel="noopener noreferrer nofollow"`) {
		t.Error("reference link missing")
	}
	if !strings.Contains(body, `value="2028-01-09"`) {
		t.Error("renewal form does not suggest expiry + 12 months")
	}

	// A renewal must move the expiry date forward and cannot be dated in the future.
	if resp := c.post(path+"/renew", url.Values{"renewed_on": {"2026-12-01"}, "issue_date": {"2026-12-01"}, "expiry_date": {"2027-01-01"}}); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("earlier expiry accepted: %d", resp.StatusCode)
	}
	if resp := c.post(path+"/renew", url.Values{"renewed_on": {"2026-12-24"}, "issue_date": {"2026-12-24"}, "expiry_date": {"2028-01-09"}}); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("future renewal accepted: %d", resp.StatusCode)
	}
	resp = c.post(path+"/renew", url.Values{"renewed_on": {"2026-12-05"}, "issue_date": {"2026-12-05"}, "expiry_date": {"2028-01-09"}, "note": {"New inspection report"}})
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("renew: %d", resp.StatusCode)
	}
	_, body = c.get(path)
	if !strings.Contains(body, "New inspection report") || !strings.Contains(body, "9.1.2028") {
		t.Error("renewal not shown") // the editor uses Finnish
	}
}

func TestHTMXPartials(t *testing.T) {
	e := newEnv(t)
	c := e.login("admin@example.com")
	resp, body := c.get("/documents?status=expired", "HX-Request", "true", "HX-Target", "document-rows")
	if resp.StatusCode != http.StatusOK || strings.Contains(body, "<html") || !strings.Contains(body, "<table") {
		t.Errorf("document rows partial: %d", resp.StatusCode)
	}
	if got := resp.Header.Get("HX-Replace-Url"); got != "/documents?status=expired" {
		t.Errorf("HX-Replace-Url %q", got)
	}
	resp, body = c.get("/calendar?month=2027-01", "HX-Request", "true", "HX-Target", "calendar")
	if resp.StatusCode != http.StatusOK || strings.Contains(body, "<html") || !strings.Contains(body, "January 2027") {
		t.Errorf("calendar partial: %d", resp.StatusCode)
	}
	// An unknown target gets the full page.
	_, body = c.get("/documents", "HX-Request", "true", "HX-Target", "layoutx")
	if !strings.Contains(body, "<html") {
		t.Error("unknown target did not get the full page")
	}
}

func TestCalendarMonth(t *testing.T) {
	e := newEnv(t)
	c := e.login("admin@example.com")
	_, body := c.get("/calendar?month=2027-02")
	// February 2027 starts on a Monday and has four full weeks.
	if n := strings.Count(body, `<span class="cal-day">`); n != 28 {
		t.Errorf("February 2027 has %d day cells", n)
	}
	_, body = c.get("/calendar?month=2026-12")
	// December 2026: Monday 30 November to Sunday 3 January.
	if n := strings.Count(body, `<span class="cal-day">`); n != 35 {
		t.Errorf("December 2026 has %d day cells", n)
	}
	if !strings.Contains(body, `class=" today"`) {
		t.Error("today is not marked")
	}
}

func TestExports(t *testing.T) {
	e := newEnv(t)
	c := e.login("admin@example.com")
	resp, body := c.get("/export/documents.csv?status=expired")
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(body, "\uFEFF") || !strings.Contains(resp.Header.Get("Content-Disposition"), "documents-2026-12-06.csv") {
		t.Fatalf("csv: %d %q", resp.StatusCode, resp.Header.Get("Content-Disposition"))
	}
	if strings.Contains(body, "Vehicle fleet") {
		t.Error("the CSV ignores the status filter")
	}
	resp, body = c.get("/export/documents.pdf")
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(body, "%PDF-") || resp.Header.Get("Content-Type") != "application/pdf" {
		t.Errorf("pdf: %d", resp.StatusCode)
	}
}

func TestUserAdministration(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com")
	resp := admin.post("/users", url.Values{"name": {"New Person"}, "email": {"new@example.com"}, "role": {"viewer"}, "language": {"fi"}, "password": {"short"}})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("short password accepted: %d", resp.StatusCode)
	}
	resp = admin.post("/users", url.Values{"name": {"New Person"}, "email": {"editor@example.com"}, "role": {"viewer"}, "language": {"fi"}, "password": {testPassword}})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("duplicate email accepted: %d", resp.StatusCode)
	}
	resp = admin.post("/users", url.Values{"name": {"New Person"}, "email": {"new@example.com"}, "role": {"viewer"}, "language": {"fi"}, "password": {testPassword}})
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create user: %d", resp.StatusCode)
	}
	e.login("new@example.com")

	// The only administrator cannot remove their own administrator role.
	resp = admin.post(fmt.Sprintf("/users/%d", e.admin), url.Values{"name": {"admin"}, "email": {"admin@example.com"}, "role": {"editor"}, "language": {"en"}, "active": {"on"}})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("last administrator demoted: %d", resp.StatusCode)
	}

	// Resetting a password signs the user out.
	editor := e.login("editor@example.com")
	if resp := admin.post(fmt.Sprintf("/users/%d/password", e.editor), url.Values{"password": {"another long password"}}); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("set password: %d", resp.StatusCode)
	}
	if resp, _ := editor.get("/documents"); resp.StatusCode != http.StatusSeeOther {
		t.Errorf("the editor's session survived a password reset: %d", resp.StatusCode)
	}
	if resp, _ := admin.get("/users"); resp.StatusCode != http.StatusOK {
		t.Errorf("the administrator was signed out: %d", resp.StatusCode)
	}
}

func TestAccountPassword(t *testing.T) {
	e := newEnv(t)
	c := e.login("viewer@example.com")
	other := e.login("viewer@example.com")
	if resp := c.post("/account/password", url.Values{"current": {"wrong one"}, "new": {"a new long password"}, "confirm": {"a new long password"}}); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("wrong current password: %d", resp.StatusCode)
	}
	if resp := c.post("/account/password", url.Values{"current": {testPassword}, "new": {"a new long password"}, "confirm": {"different"}}); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("mismatch: %d", resp.StatusCode)
	}
	if resp := c.post("/account/password", url.Values{"current": {testPassword}, "new": {"a new long password"}, "confirm": {"a new long password"}}); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("change: %d", resp.StatusCode)
	}
	if resp, _ := c.get("/account"); resp.StatusCode != http.StatusOK {
		t.Error("the current session was signed out")
	}
	if resp, _ := other.get("/account"); resp.StatusCode != http.StatusSeeOther {
		t.Error("another session survived the password change")
	}
}

func TestLogout(t *testing.T) {
	e := newEnv(t)
	c := e.login("viewer@example.com")
	if resp := c.post("/logout", url.Values{}); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("logout: %d", resp.StatusCode)
	}
	if resp, _ := c.get("/"); resp.StatusCode != http.StatusSeeOther {
		t.Error("still signed in after logout")
	}
}

func TestHealthz(t *testing.T) {
	e := newEnv(t)
	resp, body := e.anonymous().get("/healthz")
	if resp.StatusCode != http.StatusOK || body != "ok\n" {
		t.Errorf("healthz: %d %q", resp.StatusCode, body)
	}
}
