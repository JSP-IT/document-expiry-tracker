package web

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/auth"
	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

// --- notifications for the JSP-IT Business Suite dashboard's bell (integration contract 1) ---

type notificationKind struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type notificationItem struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Detail   string `json:"detail,omitempty"`
	Time     string `json:"time"`
	URL      string `json:"url,omitempty"`
}

type notificationsResponse struct {
	Contract int                `json:"contract"`
	App      string             `json:"app"`
	Kinds    []notificationKind `json:"kinds"`
	Items    []notificationItem `json:"items"`
}

// The kinds of notifications. Every person can get each of them: any role can be responsible for a document or
// be one of its reminder recipients.
const (
	kindReminder = "document_reminder"         // a reminder step of a document the person gets reminders of
	kindExpired  = "document_expired"          // a document the person gets reminders of has expired
	kindRenewed  = "document_renewed_by_other" // someone else renewed a document the person is responsible for
)

// Limits of the notifications.
const (
	maxNotifications    = 100
	notificationsWindow = 30 * 24 * time.Hour // the default of since
)

// suiteNotifications answers the dashboard's bell with the person's notifications since the given time (by
// default 30 days back), the newest first:
//
//   - document_reminder (warning): a document reaches a reminder step for a person who gets its reminders, the
//     same people and steps as the reminder emails and the agenda. One per document; its time is the start of the
//     day of the latest step reached, so each later step, and the steps of a new expiry date after a renewal, make
//     it new again. It goes away when the document expires.
//   - document_expired (danger): such a document has expired; the time is the start of the day after its expiry
//     date. A document without reminder steps sends neither, like the emails.
//   - document_renewed_by_other (info): another user recorded a renewal of a document the person is responsible
//     for; the time is when it was recorded.
//
// Day starts are in the tracker's time zone, and only documents the person may see are included.
func (s *Server) suiteNotifications(w http.ResponseWriter, r *http.Request) {
	user, l, ok := s.suiteUser(w, r)
	if !ok {
		return
	}
	now := s.Now()
	since := now.Add(-notificationsWindow)
	if v := r.URL.Query().Get("since"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_since", "message": l.T("notify.invalid_since")})
			return
		}
		since = t
	}
	items, err := s.notificationItems(r.Context(), user, l, since, now)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, notificationsResponse{Contract: 1, App: suiteApp, Kinds: []notificationKind{
		{ID: kindReminder, Label: l.T("notify.kind.reminder")},
		{ID: kindExpired, Label: l.T("notify.kind.expired")},
		{ID: kindRenewed, Label: l.T("notify.kind.renewed")},
	}, Items: items})
}

type timedNotification struct {
	notificationItem
	at time.Time
}

func (s *Server) notificationItems(ctx context.Context, user store.User, l i18n.Localizer, since, now time.Time) ([]notificationItem, error) {
	loc := s.cfg.Location
	today := domain.DateOf(now, loc)
	var out []timedNotification
	add := func(at time.Time, it notificationItem) {
		if at.Before(since) || at.After(now) {
			return
		}
		it.Time = at.In(loc).Format(time.RFC3339)
		it.Title, it.Detail = clip(it.Title, maxFeedTitle), clip(it.Detail, maxFeedDetail)
		out = append(out, timedNotification{notificationItem: it, at: at})
	}

	docs, err := s.store.Documents(ctx, store.Filter{Today: today}, auth.ViewerOf(user))
	if err != nil {
		return nil, err
	}
	for _, d := range docs {
		if d.ExpiryDate.IsZero() || len(d.ReminderDays) == 0 || !auth.CanView(user, d) || !remindedOf(user, d) {
			continue
		}
		id := strconv.FormatInt(d.ID, 10)
		url := s.suiteURL("/documents/" + id)
		left := domain.DaysLeft(d.ExpiryDate, today)
		detail := l.T("feed.reminder_detail", l.Date(d.ExpiryDate), l.DaysLeft(left))
		if left < 0 {
			add(dayStart(d.ExpiryDate.AddDays(1), loc), notificationItem{ID: "expired:" + id, Kind: kindExpired, Severity: "danger",
				Title: l.T("notify.expired", d.Title), Detail: detail, URL: url})
			continue
		}
		if step, ok := domain.DueStep(d.ExpiryDate, d.ReminderDays, today); ok {
			add(dayStart(d.ExpiryDate.AddDays(-step), loc), notificationItem{ID: "reminder:" + id, Kind: kindReminder,
				Severity: "warning", Title: l.T("feed.reminder", d.Title), Detail: detail, URL: url})
		}
	}

	// Renewals by others; the newest come first, and more than the limit would be left out anyway.
	renewals, titles, err := s.store.RenewalsByOthers(ctx, user.ID, since, now.Add(time.Second), maxNotifications)
	if err != nil {
		return nil, err
	}
	for _, rn := range renewals {
		add(rn.CreatedAt, notificationItem{ID: "renewal:" + strconv.FormatInt(rn.ID, 10), Kind: kindRenewed, Severity: "info",
			Title: l.T("feed.renewed", titles[rn.DocumentID]), Detail: l.T("feed.renewed_by", l.Date(rn.NewExpiryDate), rn.RenewedBy),
			URL: s.suiteURL("/documents/" + strconv.FormatInt(rn.DocumentID, 10))})
	}

	slices.SortFunc(out, func(a, b timedNotification) int { return cmp.Or(b.at.Compare(a.at), strings.Compare(a.ID, b.ID)) })
	if len(out) > maxNotifications {
		out = out[:maxNotifications]
	}
	items := make([]notificationItem, len(out))
	for i, it := range out {
		items[i] = it.notificationItem
	}
	return items, nil
}

// --- the suite bar in the tracker's pages: the bell and the administrators' messages ---

// suiteBarGet answers the page's script with the person's suite bar (the dashboard's answer, checked), or 204
// when there is none: no suite bar configured, not signed in, no stored token, or the dashboard refused, did not
// answer within 3 seconds or answered something invalid. The suite's language, when it is another one than the person's
// here, is saved like a choice under Account: the next page is in it, and the script loads an untouched page again.
func (s *Server) suiteBarGet(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	sess, ok := sessionOf(r)
	if s.bar == nil || !ok {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	l := i18n.For(sess.User.Language)
	// The answer is cached for the next page even when this page has gone away in the meantime.
	bar := s.bar.Bar(context.WithoutCancel(r.Context()), sess.TokenHash, l.Lang, func(n int) string { return l.N("bar.unread", n) })
	if bar == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if bar.Language != "" && bar.Language != sess.User.Language {
		if err := s.store.SetLanguage(context.WithoutCancel(r.Context()), sess.User.ID, bar.Language); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, bar)
}

// suiteBarDismiss forwards the dismissal of a message to the dashboard. It answers 204 also when that fails: the
// banner goes away for this page anyway. The CSRF check has already passed.
func (s *Server) suiteBarDismiss(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	sess, ok := sessionOf(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if s.bar != nil && ok && err == nil && id > 0 {
		s.bar.Dismiss(context.WithoutCancel(r.Context()), sess.TokenHash, i18n.For(sess.User.Language).Lang, id)
	}
	w.WriteHeader(http.StatusNoContent)
}
