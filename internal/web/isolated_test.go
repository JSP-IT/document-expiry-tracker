package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/JSP-IT/document-expiry-tracker/internal/outbound"
)

// newIsolatedEnv is a server in isolated mode, configured as cmd does it: without the outbound settings.
func newIsolatedEnv(t *testing.T) *env {
	return newEnvWith(t, func(c *Config) { c.Out, c.BaseURL = outbound.New(true), "http://app.example.test" })
}

func TestIsolatedModeHasNoSuite(t *testing.T) {
	e := newIsolatedEnv(t)
	c := e.anonymous()
	for _, call := range []string{"GET /auth/oidc/login", "GET /auth/oidc/callback", "POST /auth/oidc/backchannel-logout", "GET /api/suite/summary", "GET /api/suite/feed",
		"GET /api/suite/agenda", "GET /api/suite/demo", "POST /api/suite/demo", "DELETE /api/suite/demo", "PUT /api/suite/demo/links", "GET /api/suite/export",
		"GET /api/suite/import", "POST /api/suite/import", "GET /api/suite/notifications",
		"GET /api/suite/documents/targets", "GET /api/suite/documents", "POST /api/suite/documents"} {
		method, path, _ := strings.Cut(call, " ")
		req, _ := http.NewRequest(method, e.ts.URL+path, nil)
		req.Header.Set("Authorization", "Bearer x.y.z")
		if resp, _ := c.do(req); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: status %d", call, resp.StatusCode)
		}
	}
	admin := e.login("admin@example.com")
	if resp, _ := admin.get("/suite-bar"); resp.StatusCode != http.StatusNoContent {
		t.Errorf("suite bar: status %d", resp.StatusCode)
	}
	if _, body := c.get("/login"); strings.Contains(body, "/auth/oidc/") || !strings.Contains(body, `name="password"`) {
		t.Error("the sign-in page offers single sign-on or no password")
	}
}

func TestIsolatedModeIsShown(t *testing.T) {
	e := newIsolatedEnv(t)
	admin := e.login("admin@example.com")
	for lang, want := range map[string][3]string{
		"en": {">Isolated</a>", "Isolated mode: this app makes no connections to other servers.", "Email is off in isolated mode"},
		"fi": {">Eristetty</a>", "Eristetty tila: sovellus ei ota yhteyksiä muihin palvelimiin.", "Sähköposti on pois päältä eristetyssä tilassa"},
	} {
		if err := e.st.SetLanguage(context.Background(), e.admin, lang); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/", "/settings", "/users", "/account", "/documents", "/calendar"} {
			_, body := admin.get(path)
			checkPage(t, path, body)
			if !strings.Contains(body, want[0]) {
				t.Errorf("%s in %s: no badge", path, lang)
			}
			if strings.Contains(body, "suite-bell") || strings.Contains(body, "suite-link") {
				t.Errorf("%s in %s: a part of the suite", path, lang)
			}
		}
		_, body := admin.get("/settings")
		if !strings.Contains(body, want[1]) || !strings.Contains(body, want[2]) || strings.Contains(body, "SMTP_HOST") {
			t.Errorf("the settings page in %s does not tell about isolated mode", lang)
		}
		for _, path := range []string{"/settings/test-email", "/settings/run-reminders"} {
			if resp, body := admin.postBody(path, url.Values{}); resp.StatusCode != http.StatusConflict || !strings.Contains(body, want[2]) {
				t.Errorf("%s in %s: status %d", path, lang, resp.StatusCode)
			}
		}
	}
	// Only administrators see it, and only in isolated mode.
	if _, body := e.login("viewer@example.com").get("/"); strings.Contains(body, "Isolated") || strings.Contains(body, "Eristetty") {
		t.Error("the badge is shown to others than administrators")
	}
	if _, body := newEnv(t).login("admin@example.com").get("/settings"); strings.Contains(body, "Isolated") {
		t.Error("the badge is shown outside isolated mode")
	}
}
