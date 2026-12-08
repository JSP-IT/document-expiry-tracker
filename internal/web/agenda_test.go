package web

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/sso/ssotest"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

func agendaRequest(e *env, token, query, lang string) (*http.Response, agendaResponse, string) {
	e.t.Helper()
	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+"/api/suite/agenda"+query, nil)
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
	body, _ := io.ReadAll(resp.Body)
	var a agendaResponse
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(body, &a); err != nil {
			e.t.Fatal(err)
		}
	}
	return resp, a, string(body)
}

func agendaQuery(from, to, tz string) string {
	v := url.Values{"from": {from}, "to": {to}}
	if tz != "" {
		v.Set("tz", tz)
	}
	return "?" + v.Encode()
}

func TestSuiteAgendaAccess(t *testing.T) {
	plain := newEnv(t)
	if resp, _, _ := agendaRequest(plain, "x", agendaQuery("2026-12-01", "2026-12-31", ""), ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("without single sign-on: status %d", resp.StatusCode)
	}

	e, p := newSSOEnv(t, false)
	q := agendaQuery("2026-12-01", "2026-12-31", "Europe/Helsinki")
	resp, _, _ := agendaRequest(e, "", q, "")
	if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("WWW-Authenticate") == "" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("no token: status %d", resp.StatusCode)
	}
	if resp, _, _ := agendaRequest(e, "not.a.token", q, ""); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("garbage token: status %d", resp.StatusCode)
	}
	if resp, _, _ := agendaRequest(e, p.Sign(t, ssotest.Person("sub-x", "x@example.com", clientID)), q, ""); resp.StatusCode != http.StatusForbidden {
		t.Errorf("no role: status %d", resp.StatusCode)
	}

	tok := p.Sign(t, ssotest.Person("sub-admin", "admin@example.com", clientID, "admin"))
	for _, bad := range []string{"", "?from=2026-12-01", "?to=2026-12-01", agendaQuery("2026-13-01", "2026-12-31", ""),
		agendaQuery("2026-12-01", "31.12.2026", ""), agendaQuery("2026-12-1", "2026-12-31", ""), agendaQuery("today", "2026-12-31", ""),
		agendaQuery("2026-12-02", "2026-12-01", ""), agendaQuery("2026-01-01", "2026-04-03", ""),
		agendaQuery("2026-12-01", "2026-12-31", "Mars/Olympus"), agendaQuery("2026-12-01", "2026-12-31", "Local")} {
		resp, _, _ := agendaRequest(e, tok, bad, "")
		if resp.StatusCode != http.StatusBadRequest || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
			t.Errorf("%s: status %d", bad, resp.StatusCode)
		}
	}
	// 92 days is the longest range, and one day the shortest.
	for _, ok := range []string{agendaQuery("2026-01-01", "2026-04-02", ""), agendaQuery("2026-12-06", "2026-12-06", "")} {
		resp, a, _ := agendaRequest(e, tok, ok, "")
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" || a.Contract != 1 || a.App != clientID {
			t.Errorf("%s: status %d", ok, resp.StatusCode)
		}
	}
	// A range without anything has an empty list.
	resp, a, body := agendaRequest(e, tok, agendaQuery("2001-01-01", "2001-01-31", ""), "")
	if resp.StatusCode != http.StatusOK || a.From != "2001-01-01" || a.To != "2001-01-31" || !strings.Contains(body, `"items":[]`) {
		t.Errorf("empty agenda: status %d, %s", resp.StatusCode, body)
	}
}

// checkAgenda checks the rules every agenda follows and returns the items by ID.
func checkAgenda(t *testing.T, name string, a agendaResponse, from, to string, loc *time.Location) map[string]feedItem {
	t.Helper()
	first, _ := time.ParseInLocation(time.DateOnly, from, loc)
	last, _ := time.ParseInLocation(time.DateOnly, to, loc)
	end := last.AddDate(0, 0, 1)
	if a.From != from || a.To != to || len(a.Items) > maxAgendaItems {
		t.Errorf("%s: from %q, to %q, %d items", name, a.From, a.To, len(a.Items))
	}
	byID := map[string]feedItem{}
	var prev feedItem
	for i, it := range a.Items {
		if _, dup := byID[it.ID]; dup || !feedID.MatchString(it.ID) {
			t.Errorf("%s: id %q", name, it.ID)
		}
		byID[it.ID] = it
		at, err := time.Parse(time.RFC3339, it.Time)
		if err != nil || at.Before(first) || !at.Before(end) {
			t.Errorf("%s %s: time %q outside the range", name, it.ID, it.Time)
		}
		day := at.In(loc)
		if start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc); it.Kind != "agenda" || !it.AllDay || it.Time != start.Format(time.RFC3339) {
			t.Errorf("%s %s: kind %s, all day %v at %s", name, it.ID, it.Kind, it.AllDay, it.Time)
		}
		if !strings.HasPrefix(it.URL, "http://documents.example.test/documents/") || it.Title == "" {
			t.Errorf("%s %s: url %q, title %q", name, it.ID, it.URL, it.Title)
		}
		if i > 0 {
			pt, _ := time.Parse(time.RFC3339, prev.Time)
			if cmp.Or(pt.Compare(at), cmp.Compare(prev.ID, it.ID)) > 0 {
				t.Errorf("%s: %s is not after %s", name, it.ID, prev.ID)
			}
		}
		prev = it
	}
	return byID
}

func TestSuiteAgendaItems(t *testing.T) {
	e, p := newSSOEnv(t, false)
	ctx := context.Background()
	clearDocuments(e)
	day := testDay() // 2026-12-06
	none := []int{}
	add := func(title string, expiry domain.Date, responsible int64, steps []int, confidential bool) int64 {
		t.Helper()
		id, err := e.st.CreateDocument(ctx, store.DocumentInput{Title: title, ExpiryDate: expiry, ResponsibleID: responsible,
			OwnReminderDays: steps, Confidential: confidential}, e.admin)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	// The range is 2026-12-04 to 2026-12-20.
	before := add("Before the range", day.AddDays(-3), e.admin, none, false)
	first := add("First day", day.AddDays(-2), e.viewer, none, false)
	last := add("Last day", day.AddDays(14), e.admin, none, false)
	after := add("After the range", day.AddDays(15), e.admin, []int{30, 1}, false)
	secret := add("Personal vetting", day.AddDays(3), e.other, none, true)
	viewerSteps := add("Gas detector calibration", day.AddDays(40), e.viewer, []int{60, 30, 7}, false)
	noResponsible := add("Water permit", day.AddDays(10), 0, []int{7}, false)
	// The responsible user is deactivated, so the reminders go to the administrators.
	gone, err := e.st.CreateUser(ctx, store.User{Email: "gone@example.com", Name: "Gone", Role: store.RoleEditor, Language: "en", Active: false})
	if err != nil {
		t.Fatal(err)
	}
	inactive := add("Boiler permit", day.AddDays(12), gone, []int{5}, false)
	archived := add("Old permit", day.AddDays(5), e.admin, none, false)
	if err := e.st.SetArchived(ctx, archived, true, e.admin); err != nil {
		t.Fatal(err)
	}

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

	adminTok := p.Sign(t, ssotest.Person("sub-admin", "admin@example.com", clientID, "admin"))
	q := agendaQuery("2026-12-04", "2026-12-20", "Europe/Helsinki")
	resp, a, _ := agendaRequest(e, adminTok, q, "en")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin agenda: status %d", resp.StatusCode)
	}
	items := checkAgenda(t, "admin", a, "2026-12-04", "2026-12-20", helsinki)
	has("admin", items, map[string]bool{
		id("expiry", before): false, id("expiry", first): true, id("expiry", last): true, id("expiry", after): false,
		id("reminder", after, ":1"): true, id("reminder", after, ":30"): false, id("expiry", secret): true,
		id("reminder", viewerSteps, ":30"): false, id("reminder", noResponsible, ":7"): true, id("reminder", inactive, ":5"): true,
		id("expiry", archived): false,
	})
	if it := items[id("expiry", first)]; it.Time != "2026-12-04T00:00:00+02:00" || it.Tone != "danger" || it.Title != "Expires: First day" {
		t.Errorf("expiry item: %+v", it)
	}
	if it := items[id("reminder", after, ":1")]; it.Time != "2026-12-20T00:00:00+02:00" || it.Tone != "warning" {
		t.Errorf("reminder item: %+v", it)
	}

	// A viewer sees only what they may open and the reminders they get.
	viewerTok := p.Sign(t, ssotest.Person("sub-viewer", "viewer@example.com", clientID, "viewer"))
	_, a, _ = agendaRequest(e, viewerTok, q, "fi")
	items = checkAgenda(t, "viewer", a, "2026-12-04", "2026-12-20", helsinki)
	has("viewer", items, map[string]bool{
		id("expiry", first): true, id("expiry", secret): false, id("reminder", viewerSteps, ":30"): true,
		id("reminder", noResponsible, ":7"): false, id("reminder", inactive, ":5"): false, id("reminder", after, ":1"): false,
	})
	if it := items[id("expiry", first)]; it.Title != "Päättyy: First day" {
		t.Errorf("Finnish item: %+v", it)
	}

	// Every day of the range has the same agenda items, with the same IDs, as the feed of that day.
	for _, tok := range []string{adminTok, viewerTok} {
		_, a, _ := agendaRequest(e, tok, q, "en")
		byDay := map[string][]feedItem{}
		for _, it := range a.Items {
			byDay[it.Time[:10]] = append(byDay[it.Time[:10]], it)
		}
		for d := domain.MustDate("2026-12-04"); !d.After(domain.MustDate("2026-12-20")); d = d.AddDays(1) {
			_, f := feedRequest(e, tok, "?date="+d.String()+"&tz=Europe/Helsinki", "en")
			feed := map[string]feedItem{}
			for _, it := range f.Items {
				if it.Kind == "agenda" {
					feed[it.ID] = it
				}
			}
			if len(feed) != len(byDay[d.String()]) {
				t.Errorf("%s: feed has %d agenda items, agenda %d", d, len(feed), len(byDay[d.String()]))
			}
			for _, it := range byDay[d.String()] {
				if feed[it.ID] != it {
					t.Errorf("%s: agenda %+v, feed %+v", d, it, feed[it.ID])
				}
			}
		}
	}

	// Without tz the tracker's own zone (UTC here) is used.
	_, a, _ = agendaRequest(e, adminTok, agendaQuery("2026-12-04", "2026-12-04", ""), "en")
	items = checkAgenda(t, "UTC", a, "2026-12-04", "2026-12-04", time.UTC)
	if it := items[id("expiry", first)]; it.Time != "2026-12-04T00:00:00Z" {
		t.Errorf("all-day time in UTC: %+v", it)
	}
}

func TestSuiteAgendaLimit(t *testing.T) {
	e, p := newSSOEnv(t, false)
	ctx := context.Background()
	clearDocuments(e)
	start := domain.MustDate("2027-03-01")
	for i := range 520 {
		if _, err := e.st.CreateDocument(ctx, store.DocumentInput{Title: fmt.Sprintf("Permit %03d", i), ExpiryDate: start.AddDays(i % 30),
			OwnReminderDays: []int{}}, e.admin); err != nil {
			t.Fatal(err)
		}
	}
	tok := p.Sign(t, ssotest.Person("sub-admin", "admin@example.com", clientID, "admin"))
	_, a, _ := agendaRequest(e, tok, agendaQuery("2027-03-01", "2027-03-31", "UTC"), "en")
	if len(a.Items) != maxAgendaItems {
		t.Fatalf("%d items, want %d", len(a.Items), maxAgendaItems)
	}
	checkAgenda(t, "busy month", a, "2027-03-01", "2027-03-31", time.UTC)
	// The earliest are kept.
	if a.Items[0].Time != "2027-03-01T00:00:00Z" || a.Items[len(a.Items)-1].Time != "2027-03-29T00:00:00Z" {
		t.Errorf("kept %s to %s", a.Items[0].Time, a.Items[len(a.Items)-1].Time)
	}
}

func TestSuiteAgendaWithDemoData(t *testing.T) {
	e, p := newSSOEnv(t, false)
	clearDocuments(e)
	tok := p.Sign(t, ssotest.Person("sub-admin", "admin@example.com", clientID, "admin"))
	if resp, _ := demoRequest(e, http.MethodPost, "?tz=Europe/Helsinki", tok, "en"); resp.StatusCode != http.StatusOK {
		t.Fatalf("POST demo: status %d", resp.StatusCode)
	}
	helsinki, _ := time.LoadLocation("Europe/Helsinki")
	from := testNow.In(helsinki).AddDate(0, 0, -14).Format(time.DateOnly)
	to := testNow.In(helsinki).AddDate(0, 0, 45).Format(time.DateOnly)
	_, a, _ := agendaRequest(e, tok, agendaQuery(from, to, "Europe/Helsinki"), "en")
	checkAgenda(t, "demo", a, from, to, helsinki)
	var expiries, reminders int
	for _, it := range a.Items {
		if strings.HasPrefix(it.ID, "expiry:") {
			expiries++
		} else {
			reminders++
		}
	}
	if expiries < 10 || reminders < 5 {
		t.Errorf("%d expiries and %d reminders in the demo agenda", expiries, reminders)
	}
}
