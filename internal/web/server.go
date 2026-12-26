// Package web serves the tracker's pages: server-rendered HTML with htmx for partial updates. Every page also
// works without JavaScript.
package web

import (
	"context"
	"crypto/subtle"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/auth"
	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/outbound"
	"github.com/JSP-IT/document-expiry-tracker/internal/reminders"
	"github.com/JSP-IT/document-expiry-tracker/internal/sso"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
	"github.com/JSP-IT/document-expiry-tracker/internal/suitebar"
	"github.com/JSP-IT/document-expiry-tracker/internal/suitetasks"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// Config holds the server settings.
type Config struct {
	CookieSecure bool
	TrustProxy   bool
	SessionIdle  time.Duration
	SessionMax   time.Duration
	Location     *time.Location
	DefaultLang  string
	BaseURL      string
	Version      string

	// Out is the way of every connection to another server. When it is closed (ISOLATED_MODE), the pages say so to the
	// administrators.
	Out outbound.Gate

	// SSO is the single sign-on client, or nil when single sign-on is off.
	SSO *sso.Client
	// NoLocalLogin turns off password sign-in when single sign-on is on (AUTH_LOCAL_LOGIN=false).
	NoLocalLogin bool
	// SSOProviderName is shown on the single sign-on button; empty gives a generic text.
	SSOProviderName string
	// SuiteURL is the JSP-IT Business Suite dashboard, linked from the header; empty hides the link.
	SuiteURL string
	// SuiteInternalURL is the dashboard's address for calls from the server (the suite bar); empty: SuiteURL.
	SuiteInternalURL string
	// SuiteTaskURLs are the internal base addresses of the suite apps that take renewals as tasks
	// (SUITE_TASK_URLS); empty hides "Send as a task".
	SuiteTaskURLs []string
}

// Server handles HTTP requests.
type Server struct {
	cfg       Config
	store     *store.Store
	mailer    reminders.Mailer // nil when SMTP is not configured
	scheduler *reminders.Scheduler
	throttle  *auth.Throttle
	pending   *sso.Pendings
	bar       *suitebar.Client     // nil without single sign-on or SUITE_URL
	tokens    *suitebar.TokenStore // single sign-on tokens for calls to other suite apps; nil when nothing calls them
	tasks     *suitetasks.Client   // "Send as a task"; nil without single sign-on or SUITE_TASK_URLS
	csp       string
	pages     map[string]*template.Template
	log       *slog.Logger
	Now       func() time.Time
}

// New builds a server.
func New(cfg Config, st *store.Store, mailer reminders.Mailer, scheduler *reminders.Scheduler, log *slog.Logger) (*Server, error) {
	if cfg.Location == nil {
		cfg.Location = time.Local
	}
	if cfg.SessionIdle == 0 {
		cfg.SessionIdle = 8 * time.Hour
	}
	if cfg.SessionMax == 0 {
		cfg.SessionMax = 7 * 24 * time.Hour
	}
	s := &Server{cfg: cfg, store: st, mailer: mailer, scheduler: scheduler, log: log,
		throttle: auth.NewThrottle(5, 15*time.Minute), pending: &sso.Pendings{}, Now: time.Now}
	formAction := "'self'"
	if cfg.SSO != nil {
		// Signing out redirects the form submission to the provider.
		formAction += " " + cfg.SSO.IssuerOrigin()
	}
	s.csp = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
		"connect-src 'self'; form-action " + formAction + "; frame-ancestors 'none'; base-uri 'none'; object-src 'none'"
	pages, err := parseTemplates()
	if err != nil {
		return nil, err
	}
	s.pages = pages
	if cfg.SSO != nil && (cfg.SuiteURL != "" || len(cfg.SuiteTaskURLs) > 0) {
		s.tokens = newTokenStore(cfg)
	}
	if cfg.SSO != nil && cfg.SuiteURL != "" {
		s.bar = newSuiteBar(cfg, s.tokens)
	}
	if cfg.SSO != nil && len(cfg.SuiteTaskURLs) > 0 {
		urls := make([]string, len(cfg.SuiteTaskURLs))
		for i, u := range cfg.SuiteTaskURLs {
			urls[i] = strings.TrimRight(u, "/")
		}
		s.tasks = &suitetasks.Client{URLs: urls, Timeout: 5 * time.Second, Out: cfg.Out}
	}
	return s, nil
}

// newSuiteBar makes the suite bar's client: the dashboard at SuiteInternalURL (or SuiteURL), 3 seconds per call
// and answers reused for a minute.
func newSuiteBar(cfg Config, tokens *suitebar.TokenStore) *suitebar.Client {
	internal := cfg.SuiteInternalURL
	if internal == "" {
		internal = cfg.SuiteURL
	}
	return &suitebar.Client{PublicURL: strings.TrimRight(cfg.SuiteURL, "/"), InternalURL: strings.TrimRight(internal, "/"),
		Timeout: 3 * time.Second, CacheFor: time.Minute, Out: cfg.Out, Tokens: tokens}
}

// newTokenStore keeps the people's tokens from single sign-on in memory for as long as a session can last, and
// refreshes them at the provider.
func newTokenStore(cfg Config) *suitebar.TokenStore {
	provider := cfg.SSO
	refresh := func(ctx context.Context, refreshToken string) (suitebar.Tokens, error) {
		t, err := provider.Refresh(ctx, refreshToken)
		if errors.Is(err, sso.ErrRefreshRefused) {
			return suitebar.Tokens{}, fmt.Errorf("%w: %v", suitebar.ErrRefused, err)
		}
		if err != nil {
			return suitebar.Tokens{}, err
		}
		return suitebar.Tokens{Access: t.AccessToken, Refresh: t.RefreshToken, Expiry: t.Expiry}, nil
	}
	return &suitebar.TokenStore{Refresh: refresh, MaxAge: cfg.SessionMax}
}

func (s *Server) today() domain.Date { return domain.DateOf(s.Now(), s.cfg.Location) }

const sessionCookie = "det_session"

func (s *Server) cookieName() string {
	if s.cfg.CookieSecure {
		return "__Host-" + sessionCookie
	}
	return sessionCookie
}

// Handler returns the HTTP handler with all routes and middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheStatic(http.FileServerFS(static))))
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.login)
	mux.HandleFunc("POST /logout", s.logout)
	mux.HandleFunc("POST /language", s.setLanguage)
	mux.HandleFunc("GET /auth/oidc/login", s.ssoLogin)
	mux.HandleFunc("GET /auth/oidc/callback", s.ssoCallback)
	mux.HandleFunc("POST /auth/oidc/backchannel-logout", s.backchannelLogout)
	mux.HandleFunc("GET /api/suite/summary", s.suiteSummary)
	mux.HandleFunc("GET /api/suite/feed", s.suiteFeed)
	mux.HandleFunc("GET /api/suite/agenda", s.suiteAgenda)
	mux.HandleFunc("GET /api/suite/demo", s.suiteDemo)
	mux.HandleFunc("POST /api/suite/demo", s.suiteDemo)
	mux.HandleFunc("DELETE /api/suite/demo", s.suiteDemo)
	mux.HandleFunc("PUT /api/suite/demo/links", s.suiteDemoLinks)
	mux.HandleFunc("GET /api/suite/export", s.suiteExport)
	mux.HandleFunc("GET /api/suite/import", s.suiteImportStatus)
	mux.HandleFunc("POST /api/suite/import", s.suiteImportPost)
	mux.HandleFunc("GET /api/suite/notifications", s.suiteNotifications)
	mux.HandleFunc("GET /api/suite/documents/targets", s.suiteDocumentTargets)
	mux.HandleFunc("GET /api/suite/documents", s.suiteDocumentStatus)
	mux.HandleFunc("POST /api/suite/documents", s.suiteDocumentCreate)
	mux.HandleFunc("GET /suite-bar", s.suiteBarGet)
	mux.HandleFunc("POST /suite-bar/messages/{id}/dismiss", s.suiteBarDismiss)

	authed := func(pattern string, h func(http.ResponseWriter, *http.Request, *request)) {
		mux.Handle(pattern, s.requireUser(h))
	}
	authed("GET /{$}", s.dashboard)
	authed("GET /documents", s.documentList)
	authed("GET /documents/new", s.documentNew)
	authed("POST /documents", s.documentCreate)
	authed("GET /documents/{id}", s.documentShow)
	authed("GET /documents/{id}/edit", s.documentEdit)
	authed("POST /documents/{id}", s.documentUpdate)
	authed("POST /documents/{id}/renew", s.documentRenew)
	authed("POST /documents/{id}/archive", s.documentArchive)
	authed("POST /documents/{id}/restore", s.documentRestore)
	authed("POST /documents/{id}/delete", s.documentDelete)
	authed("GET /documents/{id}/task", s.documentTaskPage)
	authed("POST /documents/{id}/task", s.documentTaskSend)
	authed("POST /documents/{id}/task-status", s.documentTaskStatus)
	authed("GET /calendar", s.calendar)
	authed("GET /export/documents.csv", s.exportCSV)
	authed("GET /export/documents.pdf", s.exportPDF)
	authed("GET /categories", s.categoryList)
	authed("GET /categories/new", s.categoryNew)
	authed("POST /categories", s.categoryCreate)
	authed("GET /categories/{id}/edit", s.categoryEdit)
	authed("POST /categories/{id}", s.categoryUpdate)
	authed("POST /categories/{id}/delete", s.categoryDelete)
	authed("GET /users", s.userList)
	authed("GET /users/new", s.userNew)
	authed("POST /users", s.userCreate)
	authed("GET /users/{id}/edit", s.userEdit)
	authed("POST /users/{id}", s.userUpdate)
	authed("POST /users/{id}/password", s.userPassword)
	authed("GET /settings", s.settingsPage)
	authed("POST /settings", s.settingsSave)
	authed("POST /settings/test-email", s.settingsTestEmail)
	authed("POST /settings/run-reminders", s.settingsRunReminders)
	authed("GET /account", s.accountPage)
	authed("POST /account/password", s.accountPassword)
	authed("POST /account/language", s.accountLanguage)

	return s.recover(s.securityHeaders(s.limitBody(s.loadSession(s.checkCSRF(mux)))))
}

func cacheStatic(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Vendored files have the version in their name; the app's own files change with releases.
		if strings.HasPrefix(r.URL.Path, "vendor/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		h.ServeHTTP(w, r)
	})
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte("ok\n"))
}

// request carries the signed-in user and the per-request helpers.
type request struct {
	user    store.User
	session store.Session
	l       i18n.Localizer
}

type ctxKey int

const sessionKey ctxKey = 1

func (s *Server) loadSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(s.cookieName()); err == nil && c.Value != "" && len(c.Value) < 200 {
			lookup := s.store.SessionByToken
			if r.URL.Path == "/suite-bar" {
				// The page refreshes the bar by itself; that is no activity of the person.
				lookup = s.store.PeekSession
			}
			sess, err := lookup(r.Context(), c.Value, s.cfg.SessionIdle, s.cfg.SessionMax)
			if err == nil {
				r = r.WithContext(context.WithValue(r.Context(), sessionKey, sess))
			} else if !errors.Is(err, store.ErrNotFound) {
				s.log.Error("session lookup failed", "error", err)
			}
		}
		next.ServeHTTP(w, r)
	})
}

func sessionOf(r *http.Request) (store.Session, bool) {
	sess, ok := r.Context().Value(sessionKey).(store.Session)
	return sess, ok
}

// checkCSRF rejects state-changing requests without the session's CSRF token (form field or htmx header) or
// from another origin. The suite's demo data, import and document endpoints are left alone: they accept only a
// bearer token, never the session cookie, so another site cannot make a browser use them with the person's rights. The
// provider's sign-out is authorized by its signed token.
func (s *Server) checkCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.URL.Path == "/api/suite/demo" || r.URL.Path == "/api/suite/demo/links" ||
			r.URL.Path == "/api/suite/import" || r.URL.Path == "/api/suite/documents" || r.URL.Path == "/auth/oidc/backchannel-logout" {
			next.ServeHTTP(w, r)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "null" {
			u, err := url.Parse(origin)
			if err != nil || !strings.EqualFold(u.Host, r.Host) {
				http.Error(w, "cross-origin request refused", http.StatusForbidden)
				return
			}
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" {
			http.Error(w, "cross-site request refused", http.StatusForbidden)
			return
		}
		// The sign-in form has no session yet; it is protected by the origin checks above and SameSite cookies.
		if r.URL.Path == "/login" || r.URL.Path == "/language" {
			next.ServeHTTP(w, r)
			return
		}
		sess, ok := sessionOf(r)
		token := r.Header.Get("X-CSRF-Token")
		if token == "" {
			token = r.PostFormValue("csrf")
		}
		if !ok || subtle.ConstantTimeCompare([]byte(token), []byte(sess.CSRFToken)) != 1 {
			http.Error(w, "the form has expired; reload the page and try again", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireUser(h func(http.ResponseWriter, *http.Request, *request)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, ok := sessionOf(r)
		if !ok {
			target := "/login"
			if r.Method == http.MethodGet && r.URL.Path != "/" {
				target += "?next=" + url.QueryEscape(r.URL.RequestURI())
			}
			if r.Header.Get("HX-Request") == "true" {
				w.Header().Set("HX-Redirect", target)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, target, http.StatusSeeOther)
			return
		}
		h(w, r, &request{user: sess.User, session: sess, l: i18n.For(sess.User.Language)})
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", s.csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		if s.cfg.CookieSecure {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(256 << 10)
		if r.Method == http.MethodPost && r.URL.Path == "/api/suite/import" {
			limit = maxImportBody // a whole export document
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				s.log.Error("panic", "path", r.URL.Path, "value", v)
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// clientIP returns the client's address, from X-Forwarded-For only behind a trusted proxy.
func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.TrustProxy {
		if f := r.Header.Get("X-Forwarded-For"); f != "" {
			parts := strings.Split(f, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) setSessionCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(), Value: token, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode})
}
