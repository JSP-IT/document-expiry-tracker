package demo

import (
	"strings"
	"testing"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

func TestSuiteDatesAreRelativeToNow(t *testing.T) {
	helsinki, err := time.LoadLocation("Europe/Helsinki")
	if err != nil {
		t.Fatal(err)
	}
	for _, now := range []time.Time{
		time.Date(2026, 12, 7, 12, 0, 0, 0, helsinki),
		time.Date(2026, 12, 7, 0, 5, 30, 0, helsinki), // just after midnight
		time.Date(2026, 12, 7, 0, 0, 0, 0, helsinki),
		time.Date(2027, 3, 28, 23, 59, 59, 0, helsinki),
		time.Date(2028, 2, 29, 9, 0, 0, 0, time.UTC),
	} {
		today := domain.DateOf(now, helsinki)
		start := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, helsinki)
		data := Suite("en", now, helsinki)
		if len(data.Documents) < 10 || len(data.Documents) > 30 || len(data.Users) == 0 {
			t.Fatalf("%s: %d documents, %d users", now, len(data.Documents), len(data.Users))
		}
		var overdue, dueToday, week, month, later, renewedToday, history int
		for _, d := range data.Documents {
			expiry := d.Input.ExpiryDate
			if n := len(d.Renewals); n > 0 {
				expiry = d.Renewals[n-1].NewExpiry
			}
			if d.CreatedAt.After(now) {
				t.Errorf("%s: %q created in the future", now, d.Input.Title)
			}
			for _, r := range d.Renewals {
				switch {
				case r.At.After(now):
					t.Errorf("%s: %q renewed in the future, at %s", now, d.Input.Title, r.At)
				case r.RenewedOn.Equal(today) && !r.At.Before(start):
					renewedToday++
				case r.RenewedOn.Before(today) && r.At.Before(start):
					history++
				default:
					t.Errorf("%s: %q renewed on %s at %s", now, d.Input.Title, r.RenewedOn, r.At)
				}
			}
			if d.Archived || expiry.IsZero() {
				continue
			}
			switch left := domain.DaysLeft(expiry, today); {
			case left < 0:
				overdue++
			case left == 0:
				dueToday++
			case left <= 7:
				week++
			case left <= 30:
				month++
			default:
				later++
			}
		}
		if overdue == 0 || dueToday == 0 || week == 0 || month == 0 || later == 0 || renewedToday < 2 || history == 0 {
			t.Errorf("%s: overdue %d, today %d, week %d, month %d, later %d, renewed today %d, history %d",
				now, overdue, dueToday, week, month, later, renewedToday, history)
		}
	}
}

func TestSuitePeopleAndLanguages(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	en, fi := Suite("en", now, time.UTC), Suite("fi", now, time.UTC)
	for _, u := range en.Users {
		if !strings.HasSuffix(u.Email, "@demo.invalid") || u.PasswordHash != "" || u.OIDCSubject != "" || !u.Role.Valid() {
			t.Errorf("demo user %+v", u)
		}
	}
	var own int
	for i, d := range en.Documents {
		if d.Input.Title == fi.Documents[i].Input.Title && d.Input.Title != "" {
			t.Errorf("%q is not translated", d.Input.Title)
		}
		if d.Responsible == store.DemoCaller {
			own++
		}
	}
	if own < 3 || own > len(en.Documents)/2 {
		t.Errorf("the caller is responsible for %d of %d documents", own, len(en.Documents))
	}
	if en.Categories[0].Name == fi.Categories[0].Name || fi.Users[0].Language != "fi" {
		t.Error("categories or people are not in the language")
	}
	// One expired document's renewal was sent as a task yesterday, in the language of the data.
	var tasks int
	for i, d := range en.Documents {
		if d.Task == nil {
			continue
		}
		tasks++
		today := domain.DateOf(now, time.UTC)
		expiry := d.Input.ExpiryDate
		for _, r := range d.Renewals {
			expiry = r.NewExpiry
		}
		fiTask := fi.Documents[i].Task
		if d.Task.Title != "Renew "+d.Input.Title || fiTask == nil || fiTask.Title != "Uusittava: "+fi.Documents[i].Input.Title ||
			!d.Task.SentAt.Before(now) || !expiry.Before(today) || d.Task.App != "business-checklists" {
			t.Errorf("demo task %+v of %q", d.Task, d.Input.Title)
		}
	}
	if tasks != 1 {
		t.Errorf("%d demo tasks", tasks)
	}
}
