package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/sso/ssotest"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

func feedRequest(e *env, token, query, lang string) (*http.Response, feedResponse) {
	e.t.Helper()
	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+"/api/suite/feed"+query, nil)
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
	var f feedResponse
	if resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(&f); err != nil {
			e.t.Fatal(err)
		}
	}
	return resp, f
}

func TestSuiteFeedAccess(t *testing.T) {
	plain := newEnv(t)
	if resp, _ := feedRequest(plain, "x", "", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("without single sign-on: status %d", resp.StatusCode)
	}

	e, p := newSSOEnv(t, false)
	resp, _ := feedRequest(e, "", "", "")
	if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("WWW-Authenticate") == "" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("no token: status %d", resp.StatusCode)
	}
	admin := ssotest.Person("sub-admin", "admin@example.com", clientID, "admin")
	for name, tok := range map[string]string{"garbage": "not.a.token", "unknown key": p.SignWithUnknownKey(t, admin)} {
		if resp, _ := feedRequest(e, tok, "", ""); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: status %d", name, resp.StatusCode)
		}
	}
	if resp, _ := feedRequest(e, p.Sign(t, ssotest.Person("sub-x", "x@example.com", clientID)), "", ""); resp.StatusCode != http.StatusForbidden {
		t.Errorf("no role: status %d", resp.StatusCode)
	}
	u, _ := e.st.UserByEmail(context.Background(), "other@example.com")
	u.Active = false
	if err := e.st.UpdateUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	if resp, _ := feedRequest(e, p.Sign(t, ssotest.Person("sub-other", "other@example.com", clientID, "editor")), "", ""); resp.StatusCode != http.StatusForbidden {
		t.Errorf("deactivated user: status %d", resp.StatusCode)
	}

	tok := p.Sign(t, admin)
	for _, q := range []string{"?date=2026-13-01", "?date=07.12.2026", "?date=2026-12-7", "?date=today",
		"?tz=Mars/Olympus", "?tz=Local", "?tz=../../etc/passwd", "?date=2026-12-06&tz=Europe/Nowhere"} {
		resp, _ := feedRequest(e, tok, q, "")
		if resp.StatusCode != http.StatusBadRequest || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
			t.Errorf("%s: status %d, content type %q", q, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
	}
	resp, f := feedRequest(e, tok, "?date=2026-12-06&tz=Europe/Helsinki", "")
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" || f.Contract != 1 || f.App != clientID ||
		f.Date != "2026-12-06" || f.Items == nil {
		t.Errorf("feed: status %d, %+v", resp.StatusCode, f)
	}
}

var feedID = regexp.MustCompile(`^[a-z0-9_.:-]{1,80}$`)

// checkFeed checks the rules every answer follows and returns the items by ID.
func checkFeed(t *testing.T, name string, f feedResponse, day string, loc *time.Location) map[string]feedItem {
	t.Helper()
	start, _ := time.ParseInLocation(time.DateOnly, day, loc)
	end := start.AddDate(0, 0, 1)
	if f.Date != day {
		t.Errorf("%s: date %q", name, f.Date)
	}
	if len(f.Items) > maxFeedItems {
		t.Errorf("%s: %d items", name, len(f.Items))
	}
	byID := map[string]feedItem{}
	var prev time.Time
	for i, it := range f.Items {
		if _, dup := byID[it.ID]; dup || !feedID.MatchString(it.ID) {
			t.Errorf("%s: id %q", name, it.ID)
		}
		byID[it.ID] = it
		at, err := time.Parse(time.RFC3339, it.Time)
		if err != nil {
			t.Errorf("%s %s: time %q", name, it.ID, it.Time)
		}
		if i > 0 && at.Before(prev) {
			t.Errorf("%s: %s is not in time order", name, it.ID)
		}
		prev = at
		if !strings.HasPrefix(it.URL, "http://documents.example.test/documents/") {
			t.Errorf("%s %s: url %q", name, it.ID, it.URL)
		}
		if it.Title == "" || utf8.RuneCountInString(it.Title) > maxFeedTitle || utf8.RuneCountInString(it.Detail) > maxFeedDetail {
			t.Errorf("%s %s: title %q, detail %q", name, it.ID, it.Title, it.Detail)
		}
		switch it.Kind {
		case "agenda":
			if !it.AllDay || !at.Equal(start) || it.Time != start.Format(time.RFC3339) {
				t.Errorf("%s %s: all-day item at %s", name, it.ID, it.Time)
			}
		case "activity":
			if it.AllDay || at.Before(start) || !at.Before(end) || at.After(testNow) || it.Tone != "good" {
				t.Errorf("%s %s: activity at %s, tone %s", name, it.ID, it.Time, it.Tone)
			}
		default:
			t.Errorf("%s %s: kind %q", name, it.ID, it.Kind)
		}
	}
	return byID
}

func TestSuiteFeedItems(t *testing.T) {
	e, p := newSSOEnv(t, false)
	ctx := context.Background()
	day := domain.DateOf(testNow, time.UTC) // 2026-12-06; now is 10:00 UTC
	none := []int{}
	add := func(title string, expiry domain.Date, responsible int64, steps []int, confidential bool, extra string) int64 {
		t.Helper()
		id, err := e.st.CreateDocument(ctx, store.DocumentInput{Title: title, ExpiryDate: expiry, ResponsibleID: responsible,
			Owner: "Main office", OwnReminderDays: steps, Confidential: confidential, ExtraRecipients: extra}, e.admin)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	mine := add("Crane inspection", day, e.admin, none, false, "")
	shared := add("Boiler permit", day, e.viewer, none, false, "")
	secret := add("Background check", day, e.other, none, true, "")
	tomorrow := add("Ladder check", day.AddDays(1), e.admin, none, false, "")
	viewerReminder := add("Gas detector calibration", day.AddDays(7), e.viewer, []int{30, 7}, false, "")
	adminReminder := add("Water permit", day.AddDays(14), 0, []int{14}, false, "")
	extraReminder := add("Alarm service", day.AddDays(30), e.other, []int{30}, false, "Viewer@Example.com")

	// Renewals recorded at different times. In Helsinki (UTC+2) the day starts at 22:00 UTC the day before.
	renew := func(title string, at time.Time, confidential bool) int64 {
		t.Helper()
		id := add(title, day.AddDays(400), e.other, none, confidential, "")
		e.st.Now = func() time.Time { return at }
		defer func() { e.st.Now = func() time.Time { return testNow } }()
		if err := e.st.Renew(ctx, id, day, day, day.AddDays(800), "", e.editor); err != nil {
			t.Fatal(err)
		}
		renewals, _ := e.st.Renewals(ctx, id)
		return renewals[0].ID
	}
	dayBefore := renew("Forklift licence", time.Date(2026, 12, 5, 21, 30, 0, 0, time.UTC), false)    // 23:30 the day before in Helsinki
	earlyHelsinki := renew("Scaffold permit", time.Date(2026, 12, 5, 22, 30, 0, 0, time.UTC), false) // 00:30 in Helsinki
	future := renew("Fire door service", time.Date(2026, 12, 6, 11, 0, 0, 0, time.UTC), false)       // after now
	secretRenewal := renew("Personal vetting", time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC), true)

	helsinki, _ := time.LoadLocation("Europe/Helsinki")
	id := func(prefix string, n int64, rest ...string) string {
		return prefix + ":" + fmt.Sprint(n) + strings.Join(rest, "")
	}
	has := func(name string, items map[string]feedItem, want map[string]bool) {
		t.Helper()
		for k, w := range want {
			if _, ok := items[k]; ok != w {
				t.Errorf("%s: %s present %v, want %v", name, k, ok, w)
			}
		}
	}

	// The administrator sees every document and gets the reminders of documents without other recipients.
	adminTok := p.Sign(t, ssotest.Person("sub-admin", "admin@example.com", clientID, "admin"))
	resp, f := feedRequest(e, adminTok, "?date=2026-12-06&tz=Europe/Helsinki", "en")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin feed: status %d", resp.StatusCode)
	}
	items := checkFeed(t, "admin", f, "2026-12-06", helsinki)
	has("admin", items, map[string]bool{
		id("expiry", mine): true, id("expiry", shared): true, id("expiry", secret): true, id("expiry", tomorrow): false,
		id("reminder", viewerReminder, ":7"): false, id("reminder", adminReminder, ":14"): true, id("reminder", extraReminder, ":30"): false,
		id("renewal", dayBefore): false, id("renewal", earlyHelsinki): true, id("renewal", future): false, id("renewal", secretRenewal): true,
	})
	if it := items[id("expiry", mine)]; it.Title != "Expires: Crane inspection" || it.Tone != "danger" || it.Time != "2026-12-06T00:00:00+02:00" ||
		it.URL != fmt.Sprintf("http://documents.example.test/documents/%d", mine) || !strings.Contains(it.Detail, "Main office") {
		t.Errorf("expiry item: %+v", it)
	}
	if it := items[id("reminder", adminReminder, ":14")]; it.Title != "Reminder: Water permit" || it.Tone != "warning" ||
		it.Detail != "Expiry date 20 Dec 2026, expires in 14 days" {
		t.Errorf("reminder item: %+v", it)
	}
	if it := items[id("renewal", earlyHelsinki)]; it.Time != "2026-12-06T00:30:00+02:00" || it.Title != "Renewed: Scaffold permit" ||
		it.Detail != "Valid until 13 Feb 2029, recorded by editor" {
		t.Errorf("renewal item: %+v", it)
	}

	// A viewer does not see a confidential document of someone else, and gets only the reminders sent to them.
	resp, f = feedRequest(e, p.Sign(t, ssotest.Person("sub-viewer", "viewer@example.com", clientID, "viewer")), "?date=2026-12-06&tz=Europe/Helsinki", "en")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("viewer feed: status %d", resp.StatusCode)
	}
	items = checkFeed(t, "viewer", f, "2026-12-06", helsinki)
	has("viewer", items, map[string]bool{
		id("expiry", mine): true, id("expiry", shared): true, id("expiry", secret): false,
		id("reminder", viewerReminder, ":7"): true, id("reminder", adminReminder, ":14"): false, id("reminder", extraReminder, ":30"): true,
		id("renewal", earlyHelsinki): true, id("renewal", secretRenewal): false,
	})

	// Without date and tz the day is today in the tracker's own time zone (UTC in these tests).
	_, f = feedRequest(e, adminTok, "", "en")
	items = checkFeed(t, "default", f, "2026-12-06", time.UTC)
	has("default", items, map[string]bool{id("expiry", mine): true, id("renewal", earlyHelsinki): false, id("renewal", secretRenewal): true})
	if it := items[id("expiry", mine)]; it.Time != "2026-12-06T00:00:00Z" {
		t.Errorf("all-day time in UTC: %q", it.Time)
	}

	// Activity belongs to its own day; a day in the future has none yet.
	_, f = feedRequest(e, adminTok, "?date=2026-12-05&tz=Europe/Helsinki", "en")
	items = checkFeed(t, "day before", f, "2026-12-05", helsinki)
	has("day before", items, map[string]bool{id("renewal", dayBefore): true, id("renewal", earlyHelsinki): false, id("expiry", mine): false})
	_, f = feedRequest(e, adminTok, "?date=2026-12-07&tz=Europe/Helsinki", "en")
	items = checkFeed(t, "tomorrow", f, "2026-12-07", helsinki)
	has("tomorrow", items, map[string]bool{id("expiry", tomorrow): true, id("expiry", mine): false, id("renewal", future): false})
	for _, it := range items {
		if it.Kind == "activity" {
			t.Errorf("activity in the future: %+v", it)
		}
	}

	// Finnish.
	_, f = feedRequest(e, adminTok, "?date=2026-12-06&tz=Europe/Helsinki", "fi-FI,fi;q=0.9")
	items = checkFeed(t, "fi", f, "2026-12-06", helsinki)
	if it := items[id("expiry", mine)]; it.Title != "Päättyy: Crane inspection" || !strings.Contains(it.Detail, "Koskee: Main office") {
		t.Errorf("Finnish expiry item: %+v", it)
	}
	if it := items[id("renewal", earlyHelsinki)]; it.Detail != "Voimassa 13.2.2029 asti, kirjasi editor" {
		t.Errorf("Finnish renewal item: %+v", it)
	}
	if it := items[id("reminder", adminReminder, ":14")]; it.Detail != "Päättymispäivä 20.12.2026, päättyy 14 päivän päästä" {
		t.Errorf("Finnish reminder item: %+v", it)
	}
}

func TestSuiteFeedLimit(t *testing.T) {
	e, p := newSSOEnv(t, false)
	ctx := context.Background()
	busy := domain.MustDate("2027-03-01")
	for i := range 60 {
		if _, err := e.st.CreateDocument(ctx, store.DocumentInput{Title: fmt.Sprintf("Permit %02d", i), ExpiryDate: busy,
			OwnReminderDays: []int{}}, e.admin); err != nil {
			t.Fatal(err)
		}
	}
	// The person's own document is kept although it sorts last.
	own, err := e.st.CreateDocument(ctx, store.DocumentInput{Title: strings.Repeat("Ž", 200), ExpiryDate: busy,
		ResponsibleID: e.viewer, OwnReminderDays: []int{}}, e.admin)
	if err != nil {
		t.Fatal(err)
	}
	tok := p.Sign(t, ssotest.Person("sub-viewer", "viewer@example.com", clientID, "viewer"))
	_, f := feedRequest(e, tok, "?"+url.Values{"date": {"2027-03-01"}, "tz": {"UTC"}}.Encode(), "en")
	if len(f.Items) != maxFeedItems {
		t.Fatalf("%d items, want %d", len(f.Items), maxFeedItems)
	}
	items := checkFeed(t, "busy day", f, "2027-03-01", time.UTC)
	it, ok := items[fmt.Sprintf("expiry:%d", own)]
	if !ok {
		t.Fatal("the person's own document was left out")
	}
	if utf8.RuneCountInString(it.Title) != maxFeedTitle || !strings.HasSuffix(it.Title, "…") {
		t.Errorf("long title not shortened: %d characters", utf8.RuneCountInString(it.Title))
	}
}
