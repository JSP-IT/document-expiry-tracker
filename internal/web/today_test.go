package web

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/sso/ssotest"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

// These tests keep the dashboard's Today the same as the tracker: what the summary counts as expired is what Today
// shows as overdue, for every role.

// todayQuery is the range that the dashboard's Today asks for: 84 days back and 7 ahead.
func todayQuery(scope string) string {
	q := agendaQuery(testDay().AddDays(-84).String(), testDay().AddDays(7).String(), "UTC")
	if scope != "" {
		q += "&scope=" + scope
	}
	return q
}

type person struct {
	name, token string
	id          int64
	role        store.Role
}

// persons gives a person of every role.
func persons(t *testing.T, e *env, p *ssotest.Provider) []person {
	t.Helper()
	var out []person
	for _, u := range []struct {
		name string
		id   int64
	}{{"viewer", e.viewer}, {"editor", e.editor}, {"admin", e.admin}} {
		out = append(out, person{name: u.name, id: u.id, role: store.Role(u.name),
			token: p.Sign(t, ssotest.Person("sub-"+u.name, u.name+"@example.com", clientID, u.name))})
	}
	return out
}

// addDocument adds a document that expires days from today and reminds at the steps.
func addDocument(e *env, title string, days int, responsible int64, confidential bool, steps ...int) int64 {
	e.t.Helper()
	if steps == nil {
		steps = []int{}
	}
	id, err := e.st.CreateDocument(context.Background(), store.DocumentInput{Title: title, ExpiryDate: testDay().AddDays(days),
		ResponsibleID: responsible, Confidential: confidential, OwnReminderDays: steps}, e.admin)
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

// overdue lists the items that the dashboard shows as overdue: before today, with the tone warning or danger.
func overdue(items []feedItem) map[string]feedItem {
	out := map[string]feedItem{}
	for _, it := range items {
		if it.Time[:10] < testDay().String() && (it.Tone == "warning" || it.Tone == "danger") {
			out[it.ID] = it
		}
	}
	return out
}

func summaryValue(t *testing.T, s summaryResponse, id string) int {
	t.Helper()
	for _, it := range s.Items {
		if it.ID == id {
			return it.Value
		}
	}
	t.Fatalf("no %s in the summary: %+v", id, s.Items)
	return 0
}

func TestTodayHasExpiredDocumentUntilDone(t *testing.T) {
	e, p := newSSOEnv(t, false)
	ctx := context.Background()
	for _, who := range persons(t, e, p) {
		t.Run(who.name, func(t *testing.T) {
			clearDocuments(e)
			renewed, archived := addDocument(e, "Fire permit", -10, who.id, false), addDocument(e, "Old lease", -20, e.other, false)
			_, a, _ := agendaRequest(e, who.token, todayQuery("all"), "en")
			late := overdue(a.Items)
			if len(late) != 2 {
				t.Fatalf("overdue: %+v", late)
			}
			if it := late[fmt.Sprint("expiry:", renewed)]; it.Tone != "danger" || it.Time != "2026-11-26T00:00:00Z" || it.Title != "Expires: Fire permit" {
				t.Errorf("expired document: %+v", it)
			}
			if err := e.st.Renew(ctx, renewed, testDay(), testDay(), testDay().AddDays(365), "", e.editor); err != nil {
				t.Fatal(err)
			}
			if err := e.st.SetArchived(ctx, archived, true, e.admin); err != nil {
				t.Fatal(err)
			}
			if _, a, _ := agendaRequest(e, who.token, todayQuery("all"), "en"); len(overdue(a.Items)) != 0 {
				t.Errorf("after the renewal and the archiving: %+v", a.Items)
			}
		})
	}
}

func TestTodayAgreesWithSummary(t *testing.T) {
	e, p := newSSOEnv(t, false)
	clearDocuments(e)
	for i, who := range []int64{e.viewer, e.editor, e.admin, e.other, 0} {
		addDocument(e, fmt.Sprintf("Expired %d", i), -1-i*20, who, false, 60, 30, 7, 1)
		addDocument(e, fmt.Sprintf("Expired in confidence %d", i), -2-i*20, who, true, 30)
		addDocument(e, fmt.Sprintf("Today %d", i), 0, who, i%2 == 0, 30, 7)
		addDocument(e, fmt.Sprintf("Later %d", i), 5, who, false, 60, 30, 5)
	}
	want := map[string]int{"viewer": 6, "editor": 6, "admin": 10}
	check := func(t *testing.T, who person) {
		t.Helper()
		_, s := summaryRequest(e, who.token, "en")
		_, a, _ := agendaRequest(e, who.token, todayQuery("all"), "en")
		late := overdue(a.Items)
		if n := summaryValue(t, s, "expired"); n != len(late) || n != want[who.name] {
			t.Errorf("the summary has %d expired documents, Today %d, want %d", n, len(late), want[who.name])
		}
		// The feed of today is the agenda's today.
		_, f := feedRequest(e, who.token, "?tz=UTC", "en")
		feed := map[string]feedItem{}
		for _, it := range f.Items {
			if it.Kind == "agenda" {
				feed[it.ID] = it
			}
		}
		n := 0
		for _, it := range a.Items {
			if it.Time[:10] == testDay().String() {
				n++
				if feed[it.ID] != it {
					t.Errorf("agenda %+v, feed %+v", it, feed[it.ID])
				}
			}
		}
		if n == 0 || n != len(feed) {
			t.Errorf("today the agenda has %d items, the feed %d", n, len(feed))
		}
	}
	for _, who := range persons(t, e, p) {
		t.Run(who.name, func(t *testing.T) { check(t, who) })
	}
}

func TestTodayAgreesWithSummaryInDemoData(t *testing.T) {
	e, p := newSSOEnv(t, false)
	clearDocuments(e)
	all := persons(t, e, p)
	demoRequest(e, "POST", "?tz=UTC", all[2].token, "en")
	for _, who := range all {
		_, s := summaryRequest(e, who.token, "en")
		_, a, _ := agendaRequest(e, who.token, todayQuery("all"), "en")
		if n := summaryValue(t, s, "expired"); n == 0 || n != len(overdue(a.Items)) {
			t.Errorf("%s: the summary has %d expired documents, Today %d", who.name, n, len(overdue(a.Items)))
		}
	}
}

func TestTodayMine(t *testing.T) {
	e, p := newSSOEnv(t, false)
	ctx := context.Background()
	for _, who := range persons(t, e, p) {
		t.Run(who.name, func(t *testing.T) {
			clearDocuments(e)
			// The owner is free text: the person's name there does not make the document theirs.
			own, others := addDocument(e, "Own", 0, who.id, false, 7), addDocument(e, who.name, 0, e.other, false)
			nobody := addDocument(e, "Nobody's", 0, 0, false)
			late, othersLate := addDocument(e, "Own late", -3, who.id, false, 7), addDocument(e, "Other's late", -3, e.other, false)
			renewed, othersRenewed := addDocument(e, "Own renewed", 5, who.id, false), addDocument(e, "Other's renewed", 5, e.other, false)
			for _, id := range []int64{renewed, othersRenewed} {
				if err := e.st.Renew(ctx, id, testDay(), testDay(), testDay().AddDays(365), "", e.other); err != nil {
					t.Fatal(err)
				}
			}
			want := map[string]bool{fmt.Sprint("expiry:", own): true, fmt.Sprint("expiry:", others): false, fmt.Sprint("expiry:", nobody): false,
				fmt.Sprint("expiry:", late): true, fmt.Sprint("expiry:", othersLate): false,
				fmt.Sprintf("reminder:%d:7", own): true, fmt.Sprintf("reminder:%d:7", late): true}
			_, a, body := agendaRequest(e, who.token, todayQuery("all"), "en")
			if strings.Count(body, `"mine":`) != len(a.Items) || len(a.Items) != len(want) {
				t.Errorf("agenda: %s", body)
			}
			for _, it := range a.Items {
				if mine, ok := want[it.ID]; !ok || it.Mine != mine {
					t.Errorf("agenda item %+v", it)
				}
			}
			activities := map[string]bool{}
			_, f := feedRequest(e, who.token, "?tz=UTC", "en")
			for _, it := range f.Items {
				if it.Kind == "activity" {
					activities[it.Title] = it.Mine
				} else if it.Mine != want[it.ID] {
					t.Errorf("feed item %+v", it)
				}
			}
			if len(activities) != 2 || !activities["Renewed: Own renewed"] || activities["Renewed: Other's renewed"] {
				t.Errorf("renewals: %v", activities)
			}
		})
	}
}

// Neither scope=all nor the lack of it shows a person more than the tracker's own list does.
func TestTodayShowsOnlyVisibleDocuments(t *testing.T) {
	e, p := newSSOEnv(t, false)
	clearDocuments(e)
	open := addDocument(e, "Lift inspection", -4, e.other, false, 30)
	secret := addDocument(e, "Personal vetting", -4, e.other, true, 30)
	secretToday := addDocument(e, "Background check", 0, e.other, true)
	for _, who := range persons(t, e, p) {
		t.Run(who.name, func(t *testing.T) {
			var bodies []string
			for _, scope := range []string{"", "all", "everything"} {
				resp, a, body := agendaRequest(e, who.token, todayQuery(scope), "en")
				if resp.StatusCode != 200 {
					t.Fatalf("scope %q: status %d", scope, resp.StatusCode)
				}
				bodies = append(bodies, body)
				got := map[string]bool{}
				for _, it := range a.Items {
					got[it.ID] = true
					if strings.HasPrefix(it.ID, "reminder:") {
						t.Errorf("scope %q: another person's reminder %+v", scope, it)
					}
				}
				admin := who.role == store.RoleAdmin
				if !got[fmt.Sprint("expiry:", open)] || got[fmt.Sprint("expiry:", secret)] != admin || got[fmt.Sprint("expiry:", secretToday)] != admin {
					t.Errorf("scope %q: %v", scope, got)
				}
			}
			if bodies[0] != bodies[1] || bodies[0] != bodies[2] {
				t.Errorf("the scope changes the agenda: %v", bodies)
			}
			_, f := feedRequest(e, who.token, "?tz=UTC", "en")
			if has := len(f.Items) == 1; has != (who.role == store.RoleAdmin) {
				t.Errorf("feed: %+v", f.Items)
			}
		})
	}
}

// Reminders are not work that piles up: however many have been sent, only the documents that have expired are overdue.
func TestTodayOldRemindersAreNotOverdue(t *testing.T) {
	e, p := newSSOEnv(t, false)
	for _, who := range persons(t, e, p) {
		t.Run(who.name, func(t *testing.T) {
			clearDocuments(e)
			for i := range 30 {
				addDocument(e, fmt.Sprintf("Permit %02d", i), 3+i%5, who.id, false, 60, 45, 30, 14, 10)
			}
			expired := addDocument(e, "Expired permit", -70, who.id, false, 10, 5)
			dueNow := addDocument(e, "Reminder today", 14, who.id, false, 60, 14)
			_, a, _ := agendaRequest(e, who.token, todayQuery("all"), "en")
			if late := overdue(a.Items); len(late) != 1 || late[fmt.Sprint("expiry:", expired)].Tone != "danger" {
				t.Errorf("overdue: %+v", late)
			}
			passed := 0
			for _, it := range a.Items {
				switch day := it.Time[:10]; {
				case !strings.HasPrefix(it.ID, "reminder:"):
				case day < testDay().String():
					passed++
					if it.Tone != "neutral" {
						t.Errorf("passed reminder: %+v", it)
					}
				case it.Tone != "warning":
					t.Errorf("reminder: %+v", it)
				}
				if it.ID == fmt.Sprintf("reminder:%d:14", dueNow) && it.Time[:10] != testDay().String() {
					t.Errorf("reminder of today: %+v", it)
				}
			}
			if passed < 100 {
				t.Errorf("%d passed reminders, the test needs many", passed)
			}
		})
	}
}

func TestNearestItems(t *testing.T) {
	today := dayStart(testDay(), time.UTC)
	item := func(id string, days int, tone string) rankedFeedItem {
		return rankedFeedItem{at: today.AddDate(0, 0, days), feedItem: feedItem{ID: id, Tone: tone}}
	}
	items := []rankedFeedItem{item("late", -84, "danger")}
	for i := range maxAgendaItems {
		items = append(items, item(fmt.Sprintf("old:%d", i), -1, "neutral"))
	}
	items = append(items, item("near", 1, "warning"), item("far", 90, "warning"))
	kept := map[string]bool{}
	got := nearestItems(items, today)
	for _, it := range got {
		kept[it.ID] = true
	}
	if len(got) != maxAgendaItems || !kept["late"] || !kept["near"] || !kept["far"] {
		t.Errorf("%d kept, late %v, near %v, far %v", len(got), kept["late"], kept["near"], kept["far"])
	}
	var open []rankedFeedItem
	for i := range maxAgendaItems {
		open = append(open, item(fmt.Sprintf("late:%d", i), -i%20, "danger"))
	}
	for _, it := range nearestItems(append(open, item("far", 40, "warning")), today) {
		if it.ID == "far" {
			t.Error("the farthest item is kept")
		}
	}
}
