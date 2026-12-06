package domain

// ExpiredStep is the reminder step sent once after the expiry date has passed.
const ExpiredStep = -1

// ExpiredNoticeDays limits the "expired" reminder to documents that expired at most this many days ago, so that
// a newly installed tracker full of long-expired records does not send a flood of mail.
const ExpiredNoticeDays = 30

// DueStep returns the reminder step that is due today for a document, and false when none is.
//
// Steps are days before the expiry date (for example 90, 30, 7). On a given day the due step is the most urgent
// step whose day has come: with steps 90, 30 and 7 and the expiry 20 days away, the 30-day step is due. A step
// is sent once per expiry date (see the delivery log), so the next reminder comes when the 7-day step's day
// arrives. If the tracker was not running on a step's day, the step is sent on the next run, with the real
// number of days left in the message. After the expiry date the ExpiredStep is due, for ExpiredNoticeDays.
func DueStep(expiry Date, steps []int, today Date) (int, bool) {
	if expiry.IsZero() {
		return 0, false
	}
	left := DaysLeft(expiry, today)
	if left < 0 {
		if -left > ExpiredNoticeDays || len(steps) == 0 {
			return 0, false
		}
		return ExpiredStep, true
	}
	due, found := 0, false
	for _, s := range steps {
		if s >= left && (!found || s < due) {
			due, found = s, true
		}
	}
	return due, found
}

// NextReminder returns the date of the next reminder after today for a document, and false when no more
// reminders are coming for the current expiry date.
func NextReminder(expiry Date, steps []int, today Date) (Date, bool) {
	if expiry.IsZero() {
		return Date{}, false
	}
	var next Date
	for _, s := range steps {
		d := expiry.AddDays(-s)
		if d.After(today) && (next.IsZero() || d.Before(next)) {
			next = d
		}
	}
	// After the last step, the "expired" reminder follows on the day after the expiry date.
	if next.IsZero() && len(steps) > 0 && !today.After(expiry) {
		return expiry.AddDays(1), true
	}
	return next, !next.IsZero()
}
