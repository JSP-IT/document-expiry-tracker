package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/sso/ssotest"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

func notificationsRequest(e *env, token, query, lang string) (*http.Response, notificationsResponse, map[string]string) {
	e.t.Helper()
	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+"/api/suite/notifications"+query, nil)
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
	var n notificationsResponse
	var problem map[string]string
	switch resp.StatusCode {
	case http.StatusOK:
		if err := json.NewDecoder(resp.Body).Decode(&n); err != nil {
			e.t.Fatal(err)
		}
	case http.StatusBadRequest:
		if err := json.NewDecoder(resp.Body).Decode(&problem); err != nil {
			e.t.Fatal(err)
		}
	}
	return resp, n, problem
}

func TestSuiteNotificationsAccess(t *testing.T) {
	plain := newEnv(t)
	if resp, _, _ := notificationsRequest(plain, "x", "", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("without single sign-on: status %d", resp.StatusCode)
	}

	e, p := newSSOEnv(t, false)
	resp, _, _ := notificationsRequest(e, "", "", "")
	if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("WWW-Authenticate") == "" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("no token: status %d", resp.StatusCode)
	}
	admin := ssotest.Person("sub-admin", "admin@example.com", clientID, "admin")
	for name, tok := range map[string]string{"garbage": "not.a.token", "unknown key": p.SignWithUnknownKey(t, admin)} {
		if resp, _, _ := notificationsRequest(e, tok, "", ""); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: status %d", name, resp.StatusCode)
		}
	}
	if resp, _, _ := notificationsRequest(e, p.Sign(t, ssotest.Person("sub-x", "x@example.com", clientID)), "", ""); resp.StatusCode != http.StatusForbidden {
		t.Errorf("no role: status %d", resp.StatusCode)
	}

	tok := p.Sign(t, admin)
	for _, since := range []string{"yesterday", "2026-11-12", "2026-11-12T08:00:00", "2026-11-12 08:00:00Z", "12.11.2026"} {
		resp, _, problem := notificationsRequest(e, tok, "?since="+url.QueryEscape(since), "fi")
		if resp.StatusCode != http.StatusBadRequest || problem["error"] != "invalid_since" || !strings.Contains(problem["message"], "RFC 3339 -aika") {
			t.Errorf("since %q: status %d, %v", since, resp.StatusCode, problem)
		}
	}
	resp, n, _ := notificationsRequest(e, tok, "?since=2026-11-12T08:00:00Z", "en")
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" || n.Contract != 1 || n.App != clientID ||
		n.Items == nil || len(n.Kinds) != 3 {
		t.Fatalf("notifications: status %d, %+v", resp.StatusCode, n)
	}
	_, fi, _ := notificationsRequest(e, tok, "?since=2026-11-12T08:00:00%2B02:00", "fi-FI,fi;q=0.9")
	labels := map[string][2]string{}
	for i, k := range n.Kinds {
		labels[k.ID] = [2]string{k.Label, fi.Kinds[i].Label}
	}
	want := map[string][2]string{
		kindReminder: {"Reminders of documents", "Asiakirjojen muistutukset"},
		kindExpired:  {"Expired documents", "Vanhentuneet asiakirjat"},
		kindRenewed:  {"Your documents renewed by someone else", "Muiden uusimat asiakirjasi"},
	}
	for id, w := range want {
		if labels[id] != w {
			t.Errorf("kind %s: labels %v, want %v", id, labels[id], w)
		}
	}
}

// checkNotifications checks the rules every answer follows and returns the items by ID.
func checkNotifications(t *testing.T, name string, n notificationsResponse, since, now time.Time) map[string]notificationItem {
	t.Helper()
	kinds := map[string]bool{}
	for _, k := range n.Kinds {
		if k.Label == "" || utf8.RuneCountInString(k.Label) > 80 {
			t.Errorf("%s: kind %+v", name, k)
		}
		kinds[k.ID] = true
	}
	if len(n.Items) > maxNotifications {
		t.Errorf("%s: %d items", name, len(n.Items))
	}
	byID := map[string]notificationItem{}
	var prev time.Time
	for i, it := range n.Items {
		if _, dup := byID[it.ID]; dup || !feedID.MatchString(it.ID) {
			t.Errorf("%s: id %q", name, it.ID)
		}
		byID[it.ID] = it
		if !kinds[it.Kind] {
			t.Errorf("%s %s: kind %q is not in kinds", name, it.ID, it.Kind)
		}
		at, err := time.Parse(time.RFC3339, it.Time)
		if err != nil || at.Before(since) || at.After(now) {
			t.Errorf("%s %s: time %q outside %s..%s", name, it.ID, it.Time, since, now)
		}
		if i > 0 && at.After(prev) {
			t.Errorf("%s: %s is not newest first", name, it.ID)
		}
		prev = at
		if it.Severity != "info" && it.Severity != "warning" && it.Severity != "danger" {
			t.Errorf("%s %s: severity %q", name, it.ID, it.Severity)
		}
		if it.Title == "" || utf8.RuneCountInString(it.Title) > 160 || utf8.RuneCountInString(it.Detail) > 200 {
			t.Errorf("%s %s: title %q, detail %q", name, it.ID, it.Title, it.Detail)
		}
		if !strings.HasPrefix(it.URL, "http://documents.example.test/documents/") {
			t.Errorf("%s %s: url %q", name, it.ID, it.URL)
		}
	}
	return byID
}

func TestSuiteNotificationsItems(t *testing.T) {
	e, p := newSSOEnv(t, false)
	ctx := context.Background()
	day := domain.DateOf(testNow, time.UTC) // 2026-12-06; now is 10:00 UTC
	add := func(title string, expiry domain.Date, responsible int64, steps []int, confidential bool, extra string) int64 {
		t.Helper()
		id, err := e.st.CreateDocument(ctx, store.DocumentInput{Title: title, ExpiryDate: expiry, ResponsibleID: responsible,
			OwnReminderDays: steps, Confidential: confidential, ExtraRecipients: extra}, e.admin)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	reminder := add("Gas detector calibration", day.AddDays(20), e.viewer, []int{30, 7}, false, "")
	expired := add("Boiler permit", day.AddDays(-3), e.viewer, []int{30}, false, "")
	longAgo := add("Old licence", day.AddDays(-40), e.viewer, []int{7}, false, "")
	noSteps := add("Quiet permit", day.AddDays(-3), e.viewer, []int{}, false, "")
	notYet := add("Far permit", day.AddDays(100), e.viewer, []int{30}, false, "")
	secret := add("Background check", day.AddDays(-1), e.other, []int{7}, true, "viewer@example.com")
	unassigned := add("Water permit", day.AddDays(5), 0, []int{7}, false, "")

	renew := func(doc, by int64, at time.Time) int64 {
		t.Helper()
		e.st.Now = func() time.Time { return at }
		defer func() { e.st.Now = func() time.Time { return testNow } }()
		if err := e.st.Renew(ctx, doc, day, day, day.AddDays(800), "", by); err != nil {
			t.Fatal(err)
		}
		renewals, _ := e.st.Renewals(ctx, doc)
		return renewals[0].ID
	}
	byOther := renew(add("Crane inspection", day.AddDays(400), e.viewer, []int{}, false, ""), e.editor, testNow.Add(-2*time.Hour))
	bySelf := renew(add("Ladder check", day.AddDays(400), e.viewer, []int{}, false, ""), e.viewer, testNow.Add(-time.Hour))
	othersDoc := renew(add("Alarm service", day.AddDays(400), e.other, []int{}, false, ""), e.editor, testNow.Add(-time.Hour))
	future := renew(add("Fire door service", day.AddDays(400), e.viewer, []int{}, false, ""), e.editor, testNow.Add(time.Hour))

	id := func(prefix string, n int64) string { return prefix + ":" + fmt.Sprint(n) }
	has := func(name string, items map[string]notificationItem, want map[string]bool) {
		t.Helper()
		for k, w := range want {
			if _, ok := items[k]; ok != w {
				t.Errorf("%s: %s present %v, want %v", name, k, ok, w)
			}
		}
	}
	since := testNow.Add(-30 * 24 * time.Hour)

	viewerTok := p.Sign(t, ssotest.Person("sub-viewer", "viewer@example.com", clientID, "viewer"))
	resp, n, _ := notificationsRequest(e, viewerTok, "", "en")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("viewer: status %d", resp.StatusCode)
	}
	items := checkNotifications(t, "viewer", n, since, testNow)
	has("viewer", items, map[string]bool{
		id("reminder", reminder): true, id("expired", expired): true, id("reminder", expired): false,
		id("expired", longAgo): false, id("expired", noSteps): false, id("reminder", noSteps): false, id("reminder", notYet): false,
		id("expired", secret): false, id("reminder", unassigned): false,
		id("renewal", byOther): true, id("renewal", bySelf): false, id("renewal", othersDoc): false, id("renewal", future): false,
	})
	if it := items[id("reminder", reminder)]; it.Kind != kindReminder || it.Severity != "warning" || it.Time != "2026-11-26T00:00:00Z" ||
		it.Title != "Reminder: Gas detector calibration" || it.Detail != "Expiry date 26 Dec 2026, expires in 20 days" ||
		it.URL != fmt.Sprintf("http://documents.example.test/documents/%d", reminder) {
		t.Errorf("reminder: %+v", it)
	}
	if it := items[id("expired", expired)]; it.Kind != kindExpired || it.Severity != "danger" || it.Time != "2026-12-04T00:00:00Z" ||
		it.Title != "Expired: Boiler permit" || it.Detail != "Expiry date 3 Dec 2026, expired 3 days ago" {
		t.Errorf("expired: %+v", it)
	}
	if it := items[id("renewal", byOther)]; it.Kind != kindRenewed || it.Severity != "info" || it.Time != "2026-12-06T08:00:00Z" ||
		it.Title != "Renewed: Crane inspection" || it.Detail != "Valid until 13 Feb 2029, recorded by editor" {
		t.Errorf("renewal: %+v", it)
	}

	// The administrator gets the reminders of documents without a responsible person, and nothing of the viewer's.
	adminTok := p.Sign(t, ssotest.Person("sub-admin", "admin@example.com", clientID, "admin"))
	_, n, _ = notificationsRequest(e, adminTok, "", "en")
	items = checkNotifications(t, "admin", n, since, testNow)
	has("admin", items, map[string]bool{id("reminder", unassigned): true, id("reminder", reminder): false, id("expired", expired): false,
		id("renewal", byOther): false})
	if it := items[id("reminder", unassigned)]; it.Time != "2026-12-04T00:00:00Z" {
		t.Errorf("unassigned reminder: %+v", it)
	}
	// The other editor is responsible for the confidential document and gets it.
	_, n, _ = notificationsRequest(e, p.Sign(t, ssotest.Person("sub-other", "other@example.com", clientID, "editor")), "", "en")
	has("other", checkNotifications(t, "other", n, since, testNow), map[string]bool{id("expired", secret): true, id("renewal", othersDoc): true})

	// since leaves out what is older; an earlier since brings it back.
	later := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	_, n, _ = notificationsRequest(e, viewerTok, "?since=2026-12-05T00:00:00Z", "en")
	has("since", checkNotifications(t, "since", n, later, testNow), map[string]bool{
		id("reminder", reminder): false, id("expired", expired): false, id("renewal", byOther): true})
	earlier := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	_, n, _ = notificationsRequest(e, viewerTok, "?since=2026-10-01T00:00:00Z", "en")
	has("earlier", checkNotifications(t, "earlier", n, earlier, testNow), map[string]bool{id("expired", longAgo): true})

	// The same answer again has the same IDs and times.
	_, again, _ := notificationsRequest(e, viewerTok, "", "en")
	_, first, _ := notificationsRequest(e, viewerTok, "", "en")
	if fmt.Sprint(again.Items) != fmt.Sprint(first.Items) {
		t.Error("the answer changed without a change in the data")
	}

	// Two weeks later the 7-day step has come: the same notification with a later time. Once the document has
	// expired, it is an expiry notification of its own.
	at := func(d domain.Date) time.Time { return time.Date(d.Year(), d.Month(), d.Day(), 10, 0, 0, 0, time.UTC) }
	e.srv.Now = func() time.Time { return at(day.AddDays(14)) }
	_, n, _ = notificationsRequest(e, viewerTok, "", "en")
	items = checkNotifications(t, "two weeks later", n, at(day.AddDays(14)).Add(-30*24*time.Hour), at(day.AddDays(14)))
	if it := items[id("reminder", reminder)]; it.Time != "2026-12-19T00:00:00Z" {
		t.Errorf("reminder at the 7-day step: %+v", it)
	}
	e.srv.Now = func() time.Time { return at(day.AddDays(21)) }
	_, n, _ = notificationsRequest(e, viewerTok, "", "en")
	items = checkNotifications(t, "after expiry", n, at(day.AddDays(21)).Add(-30*24*time.Hour), at(day.AddDays(21)))
	has("after expiry", items, map[string]bool{id("reminder", reminder): false, id("expired", reminder): true})
	if it := items[id("expired", reminder)]; it.Time != "2026-12-27T00:00:00Z" {
		t.Errorf("expired after the reminders: %+v", it)
	}
	e.srv.Now = func() time.Time { return testNow }

	// Finnish.
	_, n, _ = notificationsRequest(e, viewerTok, "", "fi")
	items = checkNotifications(t, "fi", n, since, testNow)
	if it := items[id("expired", expired)]; it.Title != "Vanhentunut: Boiler permit" || it.Detail != "Päättymispäivä 3.12.2026, vanheni 3 päivää sitten" {
		t.Errorf("Finnish expired: %+v", it)
	}
	if it := items[id("renewal", byOther)]; it.Title != "Uusittu: Crane inspection" || it.Detail != "Voimassa 13.2.2029 asti, kirjasi editor" {
		t.Errorf("Finnish renewal: %+v", it)
	}
}

func TestSuiteNotificationsLimit(t *testing.T) {
	e, p := newSSOEnv(t, false)
	ctx := context.Background()
	day := domain.DateOf(testNow, time.UTC)
	for i := range 110 {
		if _, err := e.st.CreateDocument(ctx, store.DocumentInput{Title: fmt.Sprintf("Permit %03d %s", i, strings.Repeat("Ž", 200)),
			ExpiryDate: day.AddDays(-1 - i%20), ResponsibleID: e.viewer, OwnReminderDays: []int{1}}, e.admin); err != nil {
			t.Fatal(err)
		}
	}
	_, n, _ := notificationsRequest(e, p.Sign(t, ssotest.Person("sub-viewer", "viewer@example.com", clientID, "viewer")), "", "en")
	if len(n.Items) != maxNotifications {
		t.Fatalf("%d items, want %d", len(n.Items), maxNotifications)
	}
	checkNotifications(t, "limit", n, testNow.Add(-30*24*time.Hour), testNow)
	if n.Items[0].Time != "2026-12-06T00:00:00Z" || !strings.HasSuffix(n.Items[0].Title, "…") {
		t.Errorf("newest first, long titles shortened: %+v", n.Items[0])
	}
}
