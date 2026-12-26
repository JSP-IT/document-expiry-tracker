package web

import (
	"cmp"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/JSP-IT/document-expiry-tracker/internal/auth"
	"github.com/JSP-IT/document-expiry-tracker/internal/demo"
	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/reminders"
	"github.com/JSP-IT/document-expiry-tracker/internal/sso"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
	"github.com/JSP-IT/document-expiry-tracker/internal/suitebar"
)

// authInfo tells the templates how people sign in.
type authInfo struct {
	SSO          bool   // single sign-on is configured
	LocalLogin   bool   // password sign-in is available
	ProviderName string // name on the single sign-on button, or ""
	SuiteURL     string // link back to JSP-IT Business Suite, or ""
	SuiteBar     bool   // the suite bar (bell and messages) may load: single sign-on and SuiteURL are set
	Isolated     bool   // isolated mode: no connections to other servers
}

func (s *Server) authInfo() authInfo {
	return authInfo{SSO: s.cfg.SSO != nil, LocalLogin: s.localLogin(), ProviderName: s.cfg.SSOProviderName,
		SuiteURL: s.cfg.SuiteURL, SuiteBar: s.bar != nil, Isolated: s.cfg.Out.Isolated()}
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

// ssoLogin starts single sign-on: authorization code flow with PKCE. The suite's links have the person's language in
// lang; another value is ignored.
func (s *Server) ssoLogin(w http.ResponseWriter, r *http.Request) {
	if s.cfg.SSO == nil {
		http.NotFound(w, r)
		return
	}
	lang := r.URL.Query().Get("lang")
	if !i18n.Supported(lang) {
		lang = ""
	}
	p, ok := s.pending.Begin(safeNext(r.URL.Query().Get("next")), lang)
	if !ok {
		s.ssoError(w, r, http.StatusServiceUnavailable, "sso.unavailable")
		return
	}
	target, err := s.cfg.SSO.AuthCodeURL(r.Context(), p.State, p.Nonce, p.Verifier, p.Lang)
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
	claims, tokens, err := s.cfg.SSO.Exchange(r.Context(), q.Get("code"), p.Verifier, p.Nonce)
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
	// The language chosen in the suite is saved before the first page. A failure does not stop the sign-in.
	if p.Lang != "" && p.Lang != user.Language {
		if err := s.store.SetLanguage(r.Context(), user.ID, p.Lang); err != nil {
			s.log.Error("the suite's language could not be saved", "error", err)
		}
	}
	token, err := s.store.CreateSSOSession(r.Context(), user.ID, tokens.IDToken, claims.SessionID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	// The suite bar and "Send as a task" call other suite apps with the person's own access token, kept in the
	// server's memory.
	if s.tokens != nil && tokens.AccessToken != "" {
		s.tokens.Put(store.HashToken(token), suitebar.Tokens{Access: tokens.AccessToken, Refresh: tokens.RefreshToken,
			Expiry: tokens.Expiry})
	}
	s.store.RecordLogin(r.Context(), user.ID)
	s.setSessionCookie(w, token, int(s.cfg.SessionMax.Seconds()))
	http.Redirect(w, r, p.Next, http.StatusSeeOther)
}

// backchannelLogout ends sessions when the provider tells that the person signed out there or in another app (OpenID
// Connect Back-Channel Logout). The provider calls it from its server, so there is no cookie and no CSRF token: the
// signature of the logout token is the authorization.
func (s *Server) backchannelLogout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.cfg.SSO == nil {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	invalid := func() { writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"}) }
	if err := r.ParseForm(); err != nil {
		invalid()
		return
	}
	sid, subject, err := s.cfg.SSO.VerifyLogoutToken(r.Context(), r.PostForm.Get("logout_token"))
	if errors.Is(err, sso.ErrUnavailable) {
		s.log.Warn("sign-out from the provider could not be checked", "error", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "unavailable"})
		return
	}
	if err != nil {
		s.log.Warn("sign-out from the provider refused", "error", err)
		invalid()
		return
	}
	ended, err := s.store.EndSSOSessions(r.Context(), sid, subject)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	for _, session := range ended {
		s.forgetTokens(session)
	}
	s.log.Info("signed out by the provider", "sessions", len(ended))
	w.WriteHeader(http.StatusOK)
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
	case errors.Is(err, store.ErrEmailUnverified), errors.Is(err, store.ErrEmailLinked), errors.Is(err, store.ErrDemoUser):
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

// --- summary for the JSP-IT Business Suite dashboard (integration contract 1) ---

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

// suiteApp is the tracker's name in the suite's answers.
const suiteApp = "document-expiry-tracker"

// suiteUser checks a suite request: single sign-on must be on and the bearer access token valid for a person with
// a role and an active user. It returns the user and the localizer for Accept-Language; on failure it has written
// the answer (404, 401, 403, 503 or 500).
func (s *Server) suiteUser(w http.ResponseWriter, r *http.Request) (store.User, i18n.Localizer, bool) {
	if s.cfg.SSO == nil {
		http.NotFound(w, r)
		return store.User{}, i18n.Localizer{}, false
	}
	w.Header().Set("Cache-Control", "no-store")
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || strings.TrimSpace(raw) == "" {
		s.bearerError(w, http.StatusUnauthorized, "missing bearer token")
		return store.User{}, i18n.Localizer{}, false
	}
	claims, err := s.cfg.SSO.VerifyAccessToken(r.Context(), strings.TrimSpace(raw))
	if err != nil {
		if errors.Is(err, sso.ErrUnavailable) {
			http.Error(w, "single sign-on provider is not reachable", http.StatusServiceUnavailable)
			return store.User{}, i18n.Localizer{}, false
		}
		s.bearerError(w, http.StatusUnauthorized, "invalid token")
		return store.User{}, i18n.Localizer{}, false
	}
	user, status, key := s.linkIdentity(r, claims)
	if key != "" {
		if status == http.StatusInternalServerError {
			http.Error(w, "internal error", status)
			return store.User{}, i18n.Localizer{}, false
		}
		http.Error(w, "no access", http.StatusForbidden)
		return store.User{}, i18n.Localizer{}, false
	}
	return user, i18n.For(i18n.Pick(r.Header.Get("Accept-Language"), s.cfg.DefaultLang)), true
}

// suiteURL returns the absolute address of a page under the public base URL, or "" without one.
func (s *Server) suiteURL(path string) string {
	base := strings.TrimRight(s.cfg.BaseURL, "/")
	if base == "" {
		return ""
	}
	return base + path
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) suiteSummary(w http.ResponseWriter, r *http.Request) {
	user, l, ok := s.suiteUser(w, r)
	if !ok {
		return
	}
	today := s.today()
	docs, err := s.store.Documents(r.Context(), store.Filter{Today: today}, auth.ViewerOf(user))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var expired, expiring, mine int
	for _, d := range docs {
		// Expired here is an expiry before today in agendaItems, so the number and the dashboard's list agree.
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
	tone := func(n int, t string) string {
		if n == 0 {
			return "neutral"
		}
		return t
	}
	writeJSON(w, http.StatusOK, summaryResponse{Contract: 1, App: suiteApp, Items: []summaryItem{
		{ID: "expired", Label: l.T("summary.expired"), Value: expired, Tone: tone(expired, "danger"),
			URL: s.suiteURL("/documents?status=" + string(domain.StatusExpired))},
		{ID: "expiring_soon", Label: l.T("summary.expiring"), Value: expiring, Tone: tone(expiring, "warning"),
			URL: s.suiteURL("/documents?status=" + string(domain.StatusExpiring))},
		{ID: "mine_attention", Label: l.T("summary.mine"), Value: mine, Tone: tone(mine, "warning"),
			URL: s.suiteURL("/documents?responsible=" + strconv.FormatInt(user.ID, 10))},
		{ID: "total", Label: l.T("summary.total"), Value: len(docs), Tone: "neutral", URL: s.suiteURL("/documents")},
	}})
}

// --- feed for the JSP-IT Business Suite dashboard's "Today" list (integration contract 1) ---

type feedItem struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"` // "agenda" or "activity"
	Time   string `json:"time"`
	End    string `json:"end,omitempty"`
	AllDay bool   `json:"allDay"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	Tone   string `json:"tone"`
	URL    string `json:"url"`
	Mine   bool   `json:"mine"` // the item is the person's own; the dashboard's "Only my tasks" shows these
}

type feedResponse struct {
	Contract int        `json:"contract"`
	App      string     `json:"app"`
	Date     string     `json:"date"`
	Items    []feedItem `json:"items"`
}

// Limits of the feed (in items and characters).
const (
	maxFeedItems  = 50
	maxFeedTitle  = 160
	maxFeedDetail = 200
)

// Importance of feed items, the most important first: when there are more than maxFeedItems, the least important
// are left out.
const (
	feedOwnExpiry = iota // a document the person is responsible for expires
	feedReminder         // a reminder the person gets falls on the day
	feedExpiry           // another document the person can see expires
	feedActivity         // a renewal was recorded
)

// suiteLocation reads the optional tz parameter: an IANA time zone, by default the tracker's own. On a bad one it
// answers 400 and returns false.
func (s *Server) suiteLocation(w http.ResponseWriter, r *http.Request) (*time.Location, bool) {
	tz := r.URL.Query().Get("tz")
	if tz == "" {
		return s.cfg.Location, true
	}
	z, err := time.LoadLocation(tz)
	if err != nil || tz == "Local" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid tz: use an IANA time zone such as Europe/Helsinki"})
		return nil, false
	}
	return z, true
}

// suiteFeed lists what is on the person's day: documents that expire on the day (danger) and reminders the person
// gets on the day (warning), and the renewals recorded during the day up to now (good). Only documents the person
// may see are included.
func (s *Server) suiteFeed(w http.ResponseWriter, r *http.Request) {
	user, l, ok := s.suiteUser(w, r)
	if !ok {
		return
	}
	loc, ok := s.suiteLocation(w, r)
	if !ok {
		return
	}
	day := domain.DateOf(s.Now(), loc)
	if ds := r.URL.Query().Get("date"); ds != "" {
		d, err := domain.ParseDate(ds)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid date: use YYYY-MM-DD"})
			return
		}
		day = d
	}
	items, err := s.feedItems(r.Context(), user, l, day, loc)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, feedResponse{Contract: 1, App: suiteApp, Date: day.String(), Items: items})
}

type rankedFeedItem struct {
	feedItem
	rank int
	at   time.Time
}

// dayStart returns the start of day in loc: the time of all-day items.
func dayStart(day domain.Date, loc *time.Location) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
}

// agendaItems lists the all-day items of the days from first to last (inclusive) for the person: the documents
// that expire on a day (danger) and the reminders the person gets on a day (warning). An expired document stays on
// its expiry date until it is renewed or archived; a reminder whose day has passed is over (neutral), because only
// the document itself can be late. The person's own are the documents they are responsible for. Only documents the
// person may see are included. The feed and the agenda share them, so an item has the same ID in both.
func (s *Server) agendaItems(ctx context.Context, user store.User, l i18n.Localizer, first, last domain.Date, loc *time.Location) ([]rankedFeedItem, error) {
	var out []rankedFeedItem
	agenda := func(day domain.Date, id string, rank int, tone, title, detail string, d store.Document) {
		start := dayStart(day, loc)
		out = append(out, rankedFeedItem{rank: rank, at: start, feedItem: feedItem{ID: id, Kind: "agenda",
			Time: start.Format(time.RFC3339), AllDay: true, Title: clip(title, maxFeedTitle), Detail: clip(detail, maxFeedDetail),
			Tone: tone, URL: s.suiteURL("/documents/" + strconv.FormatInt(d.ID, 10)), Mine: d.ResponsibleID == user.ID}})
	}
	today := s.today()
	within := func(day domain.Date) bool { return !day.Before(first) && !day.After(last) }

	// Reminders come at most MaxReminderDays before the expiry date.
	docs, err := s.store.Documents(ctx, store.Filter{Today: first, From: first, To: last.AddDays(domain.MaxReminderDays)}, auth.ViewerOf(user))
	if err != nil {
		return nil, err
	}
	for _, d := range docs {
		if !auth.CanView(user, d) {
			continue
		}
		id := strconv.FormatInt(d.ID, 10)
		if within(d.ExpiryDate) {
			rank := feedExpiry
			if d.ResponsibleID == user.ID {
				rank = feedOwnExpiry
			}
			var detail []string
			if d.Owner != "" {
				detail = append(detail, l.T("field.owner")+": "+d.Owner)
			}
			if d.ResponsibleName != "" {
				detail = append(detail, l.T("field.responsible")+": "+d.ResponsibleName)
			}
			agenda(d.ExpiryDate, "expiry:"+id, rank, "danger", l.T("feed.expires", d.Title), strings.Join(detail, " · "), d)
		}
		if !remindedOf(user, d) {
			continue
		}
		for _, step := range d.ReminderDays {
			// Step 0 is the expiry day itself, which is listed above.
			if day := d.ExpiryDate.AddDays(-step); step > 0 && within(day) {
				tone := "warning"
				if day.Before(today) {
					tone = "neutral"
				}
				agenda(day, "reminder:"+id+":"+strconv.Itoa(step), feedReminder, tone, l.T("feed.reminder", d.Title),
					l.T("feed.reminder_detail", l.Date(d.ExpiryDate), l.DaysLeft(step)), d)
			}
		}
	}
	return out, nil
}

func (s *Server) feedItems(ctx context.Context, user store.User, l i18n.Localizer, day domain.Date, loc *time.Location) ([]feedItem, error) {
	start, end := dayStart(day, loc), dayStart(day.AddDays(1), loc)
	out, err := s.agendaItems(ctx, user, l, day, day, loc)
	if err != nil {
		return nil, err
	}

	// Renewals recorded during the day, up to now.
	now := s.Now()
	if now.After(start) {
		renewals, err := s.store.RenewalsRecorded(ctx, start, end, auth.ViewerOf(user))
		if err != nil {
			return nil, err
		}
		for _, rn := range renewals {
			if rn.CreatedAt.After(now) {
				continue
			}
			detail := l.T("feed.renewed_detail", l.Date(rn.NewExpiryDate))
			if rn.RenewedBy != "" {
				detail = l.T("feed.renewed_by", l.Date(rn.NewExpiryDate), rn.RenewedBy)
			}
			out = append(out, rankedFeedItem{rank: feedActivity, at: rn.CreatedAt, feedItem: feedItem{
				ID: "renewal:" + strconv.FormatInt(rn.ID, 10), Kind: "activity", Time: rn.CreatedAt.In(loc).Format(time.RFC3339),
				Title: clip(l.T("feed.renewed", rn.Title), maxFeedTitle), Detail: clip(detail, maxFeedDetail),
				Tone: "good", URL: s.suiteURL("/documents/" + strconv.FormatInt(rn.DocumentID, 10)), Mine: rn.ResponsibleID == user.ID}})
		}
	}

	// Keep the most important items, then order them by time (the most important first at the same time).
	slices.SortStableFunc(out, func(a, b rankedFeedItem) int { return cmp.Or(cmp.Compare(a.rank, b.rank), a.at.Compare(b.at)) })
	if len(out) > maxFeedItems {
		out = out[:maxFeedItems]
	}
	slices.SortStableFunc(out, func(a, b rankedFeedItem) int { return a.at.Compare(b.at) })
	items := make([]feedItem, len(out))
	for i, it := range out {
		items[i] = it.feedItem
	}
	return items, nil
}

// --- agenda for calendars of JSP-IT Business Suite (integration contract 1) ---

type agendaResponse struct {
	Contract int        `json:"contract"`
	App      string     `json:"app"`
	From     string     `json:"from"`
	To       string     `json:"to"`
	Items    []feedItem `json:"items"`
}

// Limits of the agenda.
const (
	maxAgendaItems = 500
	maxAgendaDays  = 92
)

// nearestItems keeps at most maxAgendaItems items: those that are over go first, then those farthest from today.
func nearestItems(items []rankedFeedItem, today time.Time) []rankedFeedItem {
	if len(items) <= maxAgendaItems {
		return items
	}
	over := func(it rankedFeedItem) int {
		if it.Tone == "neutral" {
			return 1
		}
		return 0
	}
	slices.SortFunc(items, func(a, b rankedFeedItem) int {
		return cmp.Or(cmp.Compare(over(a), over(b)), cmp.Compare(a.at.Sub(today).Abs(), b.at.Sub(today).Abs()), cmp.Compare(a.ID, b.ID))
	})
	return items[:maxAgendaItems]
}

// suiteAgenda lists the feed's agenda items of every day from from to to (inclusive): the documents that expire
// and the reminders the person gets, sorted by time and ID. The tracker has nothing that recurs: a document
// expires once, and its next expiry date comes from a renewal. These are all the documents the person may see, the
// same that the summary counts, so scope=all has nothing to add and the parameter is not read.
func (s *Server) suiteAgenda(w http.ResponseWriter, r *http.Request) {
	user, l, ok := s.suiteUser(w, r)
	if !ok {
		return
	}
	loc, ok := s.suiteLocation(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	from, errFrom := domain.ParseDate(q.Get("from"))
	to, errTo := domain.ParseDate(q.Get("to"))
	switch {
	case errFrom != nil || errTo != nil || from.IsZero() || to.IsZero():
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "from and to are required: use YYYY-MM-DD"})
		return
	case to.Before(from):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "to is before from"})
		return
	case from.DaysUntil(to)+1 > maxAgendaDays:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the range is longer than " + strconv.Itoa(maxAgendaDays) + " days"})
		return
	}
	out, err := s.agendaItems(r.Context(), user, l, from, to, loc)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out = nearestItems(out, dayStart(s.today(), loc))
	slices.SortFunc(out, func(a, b rankedFeedItem) int { return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.ID, b.ID)) })
	items := make([]feedItem, len(out))
	for i, it := range out {
		items[i] = it.feedItem
	}
	writeJSON(w, http.StatusOK, agendaResponse{Contract: 1, App: suiteApp, From: from.String(), To: to.String(), Items: items})
}

// --- demo data for JSP-IT Business Suite (integration contract 1) ---

type demoStatus struct {
	Present bool `json:"present"`
	Items   int  `json:"items"`
	// Records are the addresses of the example records that other apps' example data links to, by the keys of the
	// integration contract.
	Records map[string]string `json:"records,omitempty"`
}

type demoResponse struct {
	Contract int        `json:"contract"`
	App      string     `json:"app"`
	Demo     demoStatus `json:"demo"`
}

// suiteDemo tells whether there is demo data (GET, any role), adds a fresh set of it (POST) or removes it (DELETE).
// Adding and removing need the admin role. The demo data is in the language of Accept-Language, and its dates
// are relative to today in tz.
func (s *Server) suiteDemo(w http.ResponseWriter, r *http.Request) {
	user, l, ok := s.suiteUser(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet && user.Role != store.RoleAdmin {
		http.Error(w, "no access", http.StatusForbidden)
		return
	}
	ctx := r.Context()
	switch r.Method {
	case http.MethodPost:
		loc, ok := s.suiteLocation(w, r)
		if !ok {
			return
		}
		if _, err := s.store.ReplaceDemo(ctx, demo.Suite(l.Lang, s.Now(), loc), user.ID); err != nil {
			if errors.Is(err, store.ErrEmailTaken) {
				writeJSON(w, http.StatusConflict, map[string]string{"error": "a real user has the address of a demo user"})
				return
			}
			s.serverError(w, r, err)
			return
		}
	case http.MethodDelete:
		if err := s.store.RemoveDemo(ctx); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	s.writeDemo(w, r)
}

// writeDemo answers how much example data there is and where the records are that other apps link to.
func (s *Server) writeDemo(w http.ResponseWriter, r *http.Request) {
	n, err := s.store.DemoCount(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	ids, err := s.store.DemoRecords(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	records := map[string]string{}
	for key, id := range ids {
		if u := s.suiteURL("/documents/" + strconv.FormatInt(id, 10)); u != "" {
			records[key] = u
		}
	}
	writeJSON(w, http.StatusOK, demoResponse{Contract: 1, App: suiteApp, Demo: demoStatus{Present: n > 0, Items: n, Records: records}})
}

// maxDemoLinks is how many addresses PUT /api/suite/demo/links takes at a time.
const maxDemoLinks = 100

// suiteDemoLinks sets where the example records that came from other apps lead: the suite collects the addresses of
// the example records from every app and hands them out here. Only example rows get a link, keys this app does not
// know are ignored, and the addresses are never opened by the server.
func (s *Server) suiteDemoLinks(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.suiteAdmin(w, r); !ok {
		return
	}
	var in struct {
		Links map[string]string `json:"links"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Links == nil || len(in.Links) > maxDemoLinks {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("links must be an object of at most %d addresses", maxDemoLinks)})
		return
	}
	for _, link := range in.Links {
		if !demoLink(link) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "every link must be an absolute http or https address of at most 2000 characters"})
			return
		}
	}
	if err := s.store.SetDemoLinks(r.Context(), in.Links); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.writeDemo(w, r)
}

// demoLink reports whether s is an absolute http or https address of at most 2000 characters.
func demoLink(s string) bool {
	u, err := url.Parse(s)
	return err == nil && len(s) <= 2000 && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil
}

// --- moving to another JSP-IT Business Suite installation: export and import (integration contract 1) ---

// The export format, and the newest version of it that this release reads.
const (
	suiteExportFormat  = suiteApp + "-suite-export"
	suiteFormatVersion = 1
	// maxImportBody limits the body of POST /api/suite/import; the other routes keep the usual limit.
	maxImportBody = 64 << 20
)

// suiteExportDocument is the export: every non-demo record of the organization (see store.SuiteData).
type suiteExportDocument struct {
	Contract      int               `json:"contract"`
	App           string            `json:"app"`
	Format        string            `json:"format"`
	FormatVersion int               `json:"formatVersion"`
	AppVersion    string            `json:"appVersion"`
	ExportedAt    string            `json:"exportedAt"`
	Users         []store.SuiteUser `json:"users"`
	Data          store.SuiteData   `json:"data"`
	Counts        map[string]int    `json:"counts"`
}

// suiteAdmin is suiteUser for the export and import endpoints, which need the admin role (403 otherwise).
func (s *Server) suiteAdmin(w http.ResponseWriter, r *http.Request) (store.User, bool) {
	user, _, ok := s.suiteUser(w, r)
	if !ok {
		return store.User{}, false
	}
	if user.Role != store.RoleAdmin {
		http.Error(w, "no access", http.StatusForbidden)
		return store.User{}, false
	}
	return user, true
}

// suiteExport answers the whole export document. Demo data, sessions, passwords and single sign-on subjects are
// left out.
func (s *Server) suiteExport(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.suiteAdmin(w, r); !ok {
		return
	}
	users, data, err := s.store.SuiteExport(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, suiteExportDocument{Contract: 1, App: suiteApp, Format: suiteExportFormat,
		FormatVersion: suiteFormatVersion, AppVersion: s.cfg.Version, ExportedAt: s.Now().UTC().Format(time.RFC3339),
		Users: users, Data: data, Counts: data.Counts()})
}

type importFormat struct {
	Format         string `json:"format"`
	FormatVersions []int  `json:"formatVersions"`
}

type importStatusResponse struct {
	Contract     int            `json:"contract"`
	App          string         `json:"app"`
	Empty        bool           `json:"empty"`
	Blocking     map[string]int `json:"blocking"`
	Demo         bool           `json:"demo"`
	Accepts      []importFormat `json:"accepts"`
	ImportedFrom *string        `json:"importedFrom"`
}

// suiteImportStatus tells whether the tracker can take an import: it has no documents, renewals or reminder
// deliveries of its own (users, settings, categories and demo data do not count).
func (s *Server) suiteImportStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.suiteAdmin(w, r); !ok {
		return
	}
	ctx := r.Context()
	blocking, importedFrom, err := s.store.SuiteImportStatus(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	n, err := s.store.DemoCount(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	resp := importStatusResponse{Contract: 1, App: suiteApp, Empty: len(blocking) == 0, Blocking: blocking, Demo: n > 0,
		Accepts: []importFormat{{Format: suiteExportFormat, FormatVersions: []int{1}}}}
	if importedFrom != "" {
		resp.ImportedFrom = &importedFrom
	}
	writeJSON(w, http.StatusOK, resp)
}

type urlRewrite struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type importRequest struct {
	Contract    int             `json:"contract"`
	ExportID    string          `json:"exportId"`
	Document    json.RawMessage `json:"document"`
	URLRewrites []urlRewrite    `json:"urlRewrites"`
}

type importUsers struct {
	Matched int `json:"matched"`
	Created int `json:"created"`
}

type importResponse struct {
	Contract int            `json:"contract"`
	App      string         `json:"app"`
	Imported map[string]int `json:"imported"`
	Users    importUsers    `json:"users"`
}

func invalidDocument(w http.ResponseWriter, detail string) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_document", "detail": detail})
}

// suiteImportPost stores an export in an empty tracker, all or nothing. The whole document is validated before
// anything is written; demo data is removed in the same transaction. Nothing is sent: imported reminder
// deliveries keep reminders that were sent already from going out again.
func (s *Server) suiteImportPost(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.suiteAdmin(w, r); !ok {
		return
	}
	// A large document may take longer to arrive than the server's usual read timeout.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(10 * time.Minute))
	var req importRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "too_large"})
			return
		}
		invalidDocument(w, "the body is not valid JSON: "+err.Error())
		return
	}
	switch {
	case req.Contract != 1:
		invalidDocument(w, "contract: must be 1")
		return
	case strings.TrimSpace(req.ExportID) == "" || tooLong(req.ExportID, 100) || hasControl(req.ExportID, false):
		invalidDocument(w, "exportId: required, at most 100 characters")
		return
	case len(req.Document) == 0 || string(req.Document) == "null":
		invalidDocument(w, "document: required")
		return
	}
	var head struct {
		Contract      int    `json:"contract"`
		Format        string `json:"format"`
		FormatVersion int    `json:"formatVersion"`
	}
	if err := json.Unmarshal(req.Document, &head); err != nil {
		invalidDocument(w, "document: "+err.Error())
		return
	}
	if head.Contract != 1 || head.Format != suiteExportFormat || head.FormatVersion < 1 || head.FormatVersion > suiteFormatVersion {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_format"})
		return
	}
	var doc suiteExportDocument
	if err := json.Unmarshal(req.Document, &doc); err != nil {
		invalidDocument(w, "document: "+err.Error())
		return
	}
	if err := applyURLRewrites(req.URLRewrites, &doc.Data); err != nil {
		invalidDocument(w, err.Error())
		return
	}
	if err := validateSuiteImport(doc.Users, &doc.Data); err != nil {
		invalidDocument(w, err.Error())
		return
	}
	res, err := s.store.SuiteImport(r.Context(), doc.Users, doc.Data, strings.TrimSpace(req.ExportID))
	if err != nil {
		var notEmpty *store.NotEmptyError
		if errors.As(err, &notEmpty) {
			writeJSON(w, http.StatusConflict, map[string]any{"error": "not_empty", "blocking": notEmpty.Blocking})
			return
		}
		s.serverError(w, r, err)
		return
	}
	s.log.Info("suite import", "export_id", strings.TrimSpace(req.ExportID), "documents", len(doc.Data.Documents),
		"users_matched", res.Matched, "users_created", res.Created)
	writeJSON(w, http.StatusOK, importResponse{Contract: 1, App: suiteApp, Imported: doc.Data.Counts(),
		Users: importUsers{Matched: res.Matched, Created: res.Created}})
}

// remindedOf reports whether u gets the reminders of d, like the scheduler sends them: as its responsible person,
// as one of its other recipients, or as an administrator when it has neither (or its responsible user is not
// active).
func remindedOf(u store.User, d store.Document) bool {
	if d.ResponsibleID == u.ID {
		return true
	}
	extra := reminders.SplitAddresses(d.ExtraRecipients)
	for _, a := range extra {
		if strings.EqualFold(a, u.Email) {
			return true
		}
	}
	// A responsible user who is not active gets no reminders, so they go to the administrators.
	return u.Role == store.RoleAdmin && (d.ResponsibleID == 0 || !d.ResponsibleActive) && len(extra) == 0
}

// clip shortens s to at most n characters, ending it with an ellipsis when it was cut.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

func (s *Server) bearerError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
	http.Error(w, msg, status)
}
