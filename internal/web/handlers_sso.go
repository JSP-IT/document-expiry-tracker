package web

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/JSP-IT/document-expiry-tracker/internal/auth"
	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/sso"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

// authInfo tells the templates how people sign in.
type authInfo struct {
	SSO          bool   // single sign-on is configured
	LocalLogin   bool   // password sign-in is available
	ProviderName string // name on the single sign-on button, or ""
	SuiteURL     string // link back to JSP Business Suite, or ""
}

func (s *Server) authInfo() authInfo {
	return authInfo{SSO: s.cfg.SSO != nil, LocalLogin: s.localLogin(), ProviderName: s.cfg.SSOProviderName,
		SuiteURL: s.cfg.SuiteURL}
}

// localLogin tells whether password sign-in is on. It is always on without single sign-on.
func (s *Server) localLogin() bool { return s.cfg.SSO == nil || !s.cfg.NoLocalLogin }

func (s *Server) ssoCookieName() string { return s.hostCookie("det_sso") }

// Short-lived cookies for the sign-in page: the browser was just signed out at the provider, or was just sent to
// single sign-on automatically.
const (
	signedOutCookie = "det_signed_out"
	ssoAutoCookie   = "det_sso_auto"
)

// hostCookie gives a cookie name the __Host- prefix when cookies are Secure.
func (s *Server) hostCookie(name string) string {
	if s.cfg.CookieSecure {
		return "__Host-" + name
	}
	return name
}

// setFlagCookie sets a flag cookie for maxAge seconds, or removes it when maxAge is negative.
func (s *Server) setFlagCookie(w http.ResponseWriter, name string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: s.hostCookie(name), Value: "1", Path: "/", MaxAge: maxAge, HttpOnly: true,
		Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode})
}

// ssoLogin starts single sign-on: authorization code flow with PKCE.
func (s *Server) ssoLogin(w http.ResponseWriter, r *http.Request) {
	if s.cfg.SSO == nil {
		http.NotFound(w, r)
		return
	}
	p, ok := s.pending.Begin(safeNext(r.URL.Query().Get("next")))
	if !ok {
		s.ssoError(w, r, http.StatusServiceUnavailable, "sso.unavailable")
		return
	}
	target, err := s.cfg.SSO.AuthCodeURL(r.Context(), p.State, p.Nonce, p.Verifier)
	if err != nil {
		s.log.Warn("single sign-on provider not reachable", "error", err)
		s.ssoError(w, r, http.StatusServiceUnavailable, "sso.unavailable")
		return
	}
	// The callback is a cross-site navigation from the provider, so this cookie must be SameSite=Lax.
	http.SetCookie(w, &http.Cookie{Name: s.ssoCookieName(), Value: p.State, Path: "/", MaxAge: 600, HttpOnly: true,
		Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// ssoCallback finishes single sign-on.
func (s *Server) ssoCallback(w http.ResponseWriter, r *http.Request) {
	if s.cfg.SSO == nil {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	c, cookieErr := r.Cookie(s.ssoCookieName())
	http.SetCookie(w, &http.Cookie{Name: s.ssoCookieName(), Value: "", Path: "/", MaxAge: -1, HttpOnly: true,
		Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode})
	state := q.Get("state")
	if cookieErr != nil || state == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(state)) != 1 {
		s.ssoError(w, r, http.StatusBadRequest, "sso.failed")
		return
	}
	p, ok := s.pending.Finish(state)
	if !ok {
		s.ssoError(w, r, http.StatusBadRequest, "sso.failed")
		return
	}
	if e := q.Get("error"); e != "" {
		s.log.Info("single sign-on refused by the provider", "error", e)
		s.ssoError(w, r, http.StatusBadRequest, "sso.failed")
		return
	}
	claims, idToken, err := s.cfg.SSO.Exchange(r.Context(), q.Get("code"), p.Verifier, p.Nonce)
	if err != nil {
		if errors.Is(err, sso.ErrUnavailable) {
			s.ssoError(w, r, http.StatusServiceUnavailable, "sso.unavailable")
			return
		}
		s.log.Warn("single sign-on failed", "error", err)
		s.ssoError(w, r, http.StatusBadRequest, "sso.failed")
		return
	}
	user, status, key := s.linkIdentity(r, claims)
	if key != "" {
		s.ssoError(w, r, status, key)
		return
	}
	token, err := s.store.CreateSessionWithIDToken(r.Context(), user.ID, idToken)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.store.RecordLogin(r.Context(), user.ID)
	s.setSessionCookie(w, token, int(s.cfg.SessionMax.Seconds()))
	http.Redirect(w, r, p.Next, http.StatusSeeOther)
}

// linkIdentity maps the claims to a local user. On failure it returns the status and message key to show.
func (s *Server) linkIdentity(r *http.Request, claims sso.Claims) (store.User, int, string) {
	role, ok := claims.Role()
	if !ok {
		return store.User{}, http.StatusForbidden, "sso.no_access"
	}
	if claims.Email == "" {
		return store.User{}, http.StatusForbidden, "sso.no_email"
	}
	user, err := s.store.LinkIdentity(r.Context(), claims.Identity(role, s.anonymousLang(r)))
	switch {
	case errors.Is(err, store.ErrEmailUnverified), errors.Is(err, store.ErrEmailLinked):
		s.log.Warn("single sign-on could not be linked to a user", "error", err)
		return store.User{}, http.StatusForbidden, "sso.email_conflict"
	case err != nil:
		s.log.Error("single sign-on linking failed", "error", err)
		return store.User{}, http.StatusInternalServerError, "sso.failed"
	case !user.Active:
		return store.User{}, http.StatusForbidden, "sso.inactive"
	}
	return user, 0, ""
}

func (s *Server) ssoError(w http.ResponseWriter, r *http.Request, status int, key string) {
	p := s.page(r, nil, "", "", nil)
	p.Title, p.Data = p.L.T("sso.error_title"), p.L.T(key)
	s.render(w, r, status, "error", p)
}

// --- summary for the JSP Business Suite dashboard (integration contract 1) ---

type summaryItem struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Value int    `json:"value"`
	Tone  string `json:"tone"`
	URL   string `json:"url"`
}

type summaryResponse struct {
	Contract int           `json:"contract"`
	App      string        `json:"app"`
	Items    []summaryItem `json:"items"`
}

func (s *Server) suiteSummary(w http.ResponseWriter, r *http.Request) {
	if s.cfg.SSO == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || strings.TrimSpace(raw) == "" {
		s.bearerError(w, http.StatusUnauthorized, "missing bearer token")
		return
	}
	claims, err := s.cfg.SSO.VerifyAccessToken(r.Context(), strings.TrimSpace(raw))
	if err != nil {
		if errors.Is(err, sso.ErrUnavailable) {
			http.Error(w, "single sign-on provider is not reachable", http.StatusServiceUnavailable)
			return
		}
		s.bearerError(w, http.StatusUnauthorized, "invalid token")
		return
	}
	user, status, key := s.linkIdentity(r, claims)
	if key != "" {
		if status == http.StatusInternalServerError {
			http.Error(w, "internal error", status)
			return
		}
		http.Error(w, "no access", http.StatusForbidden)
		return
	}
	lang := i18n.Pick(r.Header.Get("Accept-Language"), s.cfg.DefaultLang)
	l := i18n.For(lang)
	today := s.today()
	docs, err := s.store.Documents(r.Context(), store.Filter{Today: today}, auth.ViewerOf(user))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var expired, expiring, mine int
	for _, d := range docs {
		st := d.Status(today)
		if st == domain.StatusExpired {
			expired++
		}
		if st == domain.StatusExpiring {
			expiring++
		}
		if (st == domain.StatusExpired || st == domain.StatusExpiring) && d.ResponsibleID == user.ID {
			mine++
		}
	}
	base := strings.TrimRight(s.cfg.BaseURL, "/")
	tone := func(n int, t string) string {
		if n == 0 {
			return "neutral"
		}
		return t
	}
	resp := summaryResponse{Contract: 1, App: "document-expiry-tracker", Items: []summaryItem{
		{ID: "expired", Label: l.T("summary.expired"), Value: expired, Tone: tone(expired, "danger"),
			URL: base + "/documents?status=" + string(domain.StatusExpired)},
		{ID: "expiring_soon", Label: l.T("summary.expiring"), Value: expiring, Tone: tone(expiring, "warning"),
			URL: base + "/documents?status=" + string(domain.StatusExpiring)},
		{ID: "mine_attention", Label: l.T("summary.mine"), Value: mine, Tone: tone(mine, "warning"),
			URL: base + "/documents?responsible=" + strconv.FormatInt(user.ID, 10)},
		{ID: "total", Label: l.T("summary.total"), Value: len(docs), Tone: "neutral", URL: base + "/documents"},
	}}
	if base == "" {
		for i := range resp.Items {
			resp.Items[i].URL = ""
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) bearerError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
	http.Error(w, msg, status)
}
