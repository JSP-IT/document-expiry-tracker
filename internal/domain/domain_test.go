package domain

import (
	"testing"
	"time"
)

func TestAddMonthsClampsToTheEndOfTheMonth(t *testing.T) {
	cases := []struct {
		from   string
		months int
		want   string
	}{
		{"2026-01-31", 1, "2026-02-28"},
		{"2028-01-31", 1, "2028-02-29"},
		{"2028-02-29", 12, "2029-02-28"},
		{"2026-03-31", -1, "2026-02-28"},
		{"2026-11-30", 3, "2027-02-28"},
		{"2026-06-15", 24, "2028-06-15"},
		{"2026-12-31", 1, "2027-01-31"},
	}
	for _, c := range cases {
		if got := MustDate(c.from).AddMonths(c.months).String(); got != c.want {
			t.Errorf("%s + %d months = %s, want %s", c.from, c.months, got, c.want)
		}
	}
}

func TestParseDate(t *testing.T) {
	if d, err := ParseDate(""); err != nil || !d.IsZero() {
		t.Fatalf("empty: %v %v", d, err)
	}
	for _, bad := range []string{"2026-02-30", "31.12.2026", "2026-1-1", "1899-12-31", "2201-01-01", "x"} {
		if _, err := ParseDate(bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestDateOfUsesTheTimeZone(t *testing.T) {
	helsinki, err := time.LoadLocation("Europe/Helsinki")
	if err != nil {
		t.Skip("no time zone data")
	}
	// 23:30 UTC on 31 December is already 1 January in Helsinki.
	instant := time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC)
	if got := DateOf(instant, helsinki).String(); got != "2027-01-01" {
		t.Fatalf("got %s", got)
	}
	if got := DateOf(instant, time.UTC).String(); got != "2026-12-31" {
		t.Fatalf("got %s", got)
	}
}

func TestStatusBoundaries(t *testing.T) {
	expiry := MustDate("2026-12-31")
	steps := []int{60, 14}
	// The warning period starts exactly 60 days before the expiry date.
	check := func(today string, want Status, wantLeft int) {
		t.Helper()
		d := MustDate(today)
		if got := StatusOn(expiry, steps, d); got != want {
			t.Errorf("%s: status %s, want %s", today, got, want)
		}
		if got := DaysLeft(expiry, d); got != wantLeft {
			t.Errorf("%s: %d days left, want %d", today, got, wantLeft)
		}
	}
	check("2026-10-31", StatusValid, 61)
	check("2026-11-01", StatusExpiring, 60)
	check("2026-12-31", StatusExpiring, 0) // valid through the expiry date
	check("2027-01-01", StatusExpired, -1)
	if got := StatusOn(Date{}, steps, expiry); got != StatusNoExpiry {
		t.Errorf("no expiry: %s", got)
	}
	// Without reminder steps the warning period is 30 days.
	if got := StatusOn(expiry, nil, MustDate("2026-12-01")); got != StatusExpiring {
		t.Errorf("default warning: %s", got)
	}
	if got := StatusOn(expiry, nil, MustDate("2026-11-30")); got != StatusValid {
		t.Errorf("default warning: %s", got)
	}
}

func TestStatusAcrossALeapDay(t *testing.T) {
	expiry := MustDate("2028-03-01")
	if got := DaysLeft(expiry, MustDate("2028-02-28")); got != 2 {
		t.Fatalf("got %d", got)
	}
}

func TestParseReminderDays(t *testing.T) {
	steps, err := ParseReminderDays(" 7, 90;30 30 0")
	if err != nil {
		t.Fatal(err)
	}
	if got := FormatReminderDays(steps); got != "90, 30, 7, 0" {
		t.Fatalf("got %q", got)
	}
	if steps, err := ParseReminderDays(""); err != nil || len(steps) != 0 {
		t.Fatalf("empty: %v %v", steps, err)
	}
	for _, bad := range []string{"-1", "731", "ten", "1.5", "1,2,3,4,5,6,7,8,9"} {
		if _, err := ParseReminderDays(bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestDueStep(t *testing.T) {
	expiry := MustDate("2026-12-31")
	steps := []int{90, 30, 7}
	cases := []struct {
		today string
		step  int
		due   bool
	}{
		{"2026-10-01", 0, false},          // 91 days left
		{"2026-10-02", 90, true},          // 90 days left: the first reminder
		{"2026-11-15", 90, true},          // still the 90-day step until the 30-day step's day
		{"2026-12-01", 30, true},          // 30 days left
		{"2026-12-24", 7, true},           // 7 days left
		{"2026-12-31", 7, true},           // expiry day: the 7-day step is the most urgent one
		{"2027-01-01", ExpiredStep, true}, // the day after: expired
		{"2027-01-30", ExpiredStep, true}, // 30 days after
		{"2027-01-31", 0, false},          // 31 days after: too old to announce
	}
	for _, c := range cases {
		step, due := DueStep(expiry, steps, MustDate(c.today))
		if due != c.due || step != c.step {
			t.Errorf("%s: got (%d, %v), want (%d, %v)", c.today, step, due, c.step, c.due)
		}
	}
	if _, due := DueStep(Date{}, steps, expiry); due {
		t.Error("no expiry date: nothing is due")
	}
	if _, due := DueStep(expiry, nil, MustDate("2027-01-02")); due {
		t.Error("no steps: no expired notice either")
	}
	// A step of 0 days is sent on the expiry day.
	if step, due := DueStep(expiry, []int{30, 0}, expiry); !due || step != 0 {
		t.Errorf("0-day step: (%d, %v)", step, due)
	}
}

func TestNextReminder(t *testing.T) {
	expiry := MustDate("2026-12-31")
	steps := []int{90, 30, 7}
	check := func(today, want string) {
		t.Helper()
		got, ok := NextReminder(expiry, steps, MustDate(today))
		if want == "" {
			if ok {
				t.Errorf("%s: unexpected %s", today, got)
			}
			return
		}
		if !ok || got.String() != want {
			t.Errorf("%s: got %s, want %s", today, got, want)
		}
	}
	check("2026-09-01", "2026-10-02")
	check("2026-10-02", "2026-12-01")
	check("2026-12-24", "2027-01-01") // then the expired notice
	check("2027-01-01", "")
	if _, ok := NextReminder(expiry, nil, MustDate("2026-01-01")); ok {
		t.Error("no steps, no reminders")
	}
}

func TestSuggestRenewal(t *testing.T) {
	expiry := MustDate("2026-12-31")
	// Renewed early: the cycle continues from the old expiry date.
	issue, next := SuggestRenewal(expiry, 12, MustDate("2026-12-10"))
	if issue.String() != "2026-12-10" || next.String() != "2027-12-31" {
		t.Errorf("early: %s %s", issue, next)
	}
	// Renewed on the expiry date: still continues the cycle.
	if _, next := SuggestRenewal(expiry, 12, expiry); next.String() != "2027-12-31" {
		t.Errorf("on time: %s", next)
	}
	// Renewed late: a new cycle starts from the renewal date.
	if _, next := SuggestRenewal(expiry, 12, MustDate("2027-02-15")); next.String() != "2028-02-15" {
		t.Errorf("late: %s", next)
	}
	// End of month periods keep to the month's last day.
	if _, next := SuggestRenewal(MustDate("2027-02-28"), 6, MustDate("2027-02-01")); next.String() != "2027-08-28" {
		t.Errorf("month end: %s", next)
	}
	// Without a period there is no suggestion.
	if _, next := SuggestRenewal(expiry, 0, MustDate("2026-12-10")); !next.IsZero() {
		t.Errorf("no period: %s", next)
	}
	// Without an old expiry date the period counts from the renewal date.
	if _, next := SuggestRenewal(Date{}, 36, MustDate("2026-05-05")); next.String() != "2029-05-05" {
		t.Errorf("no old expiry: %s", next)
	}
}

func TestValidateRenewal(t *testing.T) {
	today := MustDate("2026-12-06")
	old := MustDate("2026-12-31")
	if err := ValidateRenewal(old, today, today, MustDate("2027-12-31"), today); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		renewed, issue, expiry string
		want                   error
	}{
		{"2026-12-06", "2026-12-06", "", ErrRenewalNoExpiry},
		{"2026-12-06", "2026-12-06", "2026-12-31", ErrRenewalNotLater},
		{"2026-12-06", "2028-01-01", "2027-12-31", ErrRenewalIssueLater},
		{"2026-12-07", "2026-12-07", "2027-12-31", ErrRenewalInFuture},
	}
	for _, c := range cases {
		err := ValidateRenewal(old, MustDate(c.renewed), MustDate(c.issue), MustDate(c.expiry), today)
		if err != c.want {
			t.Errorf("%v: got %v, want %v", c, err, c.want)
		}
	}
}
