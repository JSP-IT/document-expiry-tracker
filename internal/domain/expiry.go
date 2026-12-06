package domain

import (
	"errors"
	"slices"
	"strconv"
	"strings"
)

// Status tells where a document stands on a given day.
type Status string

const (
	// StatusExpired: the expiry date has passed. A document is valid through its expiry date and expired from
	// the next day on.
	StatusExpired Status = "expired"
	// StatusExpiring: the expiry date is within the document's warning period (its longest reminder step).
	StatusExpiring Status = "expiring"
	// StatusValid: the expiry date is further away than the warning period.
	StatusValid Status = "valid"
	// StatusNoExpiry: the document has no expiry date.
	StatusNoExpiry Status = "no_expiry"
)

// Statuses lists the statuses from the most to the least urgent.
var Statuses = []Status{StatusExpired, StatusExpiring, StatusValid, StatusNoExpiry}

// DefaultWarningDays is the warning period of a document without reminder steps.
const DefaultWarningDays = 30

// DaysLeft returns the days from today to the expiry date: 0 on the expiry date, negative once expired.
func DaysLeft(expiry, today Date) int { return today.DaysUntil(expiry) }

// StatusOn returns the status of a document with the given expiry date and reminder steps on the given day.
func StatusOn(expiry Date, steps []int, today Date) Status {
	if expiry.IsZero() {
		return StatusNoExpiry
	}
	left := DaysLeft(expiry, today)
	switch {
	case left < 0:
		return StatusExpired
	case left <= WarningDays(steps):
		return StatusExpiring
	default:
		return StatusValid
	}
}

// WarningDays is the longest reminder step, or DefaultWarningDays when there are none.
func WarningDays(steps []int) int {
	if len(steps) == 0 {
		return DefaultWarningDays
	}
	return slices.Max(steps)
}

// Limits of reminder steps.
const (
	MaxReminderSteps = 8
	MaxReminderDays  = 730
)

// ErrReminderDays is returned for a reminder list that cannot be read.
var ErrReminderDays = errors.New("reminder days must be whole numbers of days between 0 and 730, separated by commas")

// ParseReminderDays reads a list such as "90, 30, 7" (days before the expiry date; 0 is the expiry day itself).
// The result is sorted from the earliest reminder to the last, without duplicates. An empty string gives no steps.
func ParseReminderDays(s string) ([]int, error) {
	fields := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\t' })
	steps := make([]int, 0, len(fields))
	for _, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 || n > MaxReminderDays {
			return nil, ErrReminderDays
		}
		if !slices.Contains(steps, n) {
			steps = append(steps, n)
		}
	}
	if len(steps) > MaxReminderSteps {
		return nil, errors.New("at most 8 reminders per document")
	}
	slices.Sort(steps)
	slices.Reverse(steps)
	return steps, nil
}

// FormatReminderDays writes steps in the form ParseReminderDays reads.
func FormatReminderDays(steps []int) string {
	parts := make([]string, len(steps))
	for i, s := range steps {
		parts[i] = strconv.Itoa(s)
	}
	return strings.Join(parts, ", ")
}
