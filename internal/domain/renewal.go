package domain

import "errors"

// MaxRenewalMonths is the longest renewal period (50 years).
const MaxRenewalMonths = 600

// SuggestRenewal proposes the dates of a renewal made on renewedOn for a document that expires on expiry and
// is renewed every periodMonths months.
//
// A renewal made before or on the expiry date continues the cycle: the new expiry date is the old one plus the
// period, so renewing a yearly inspection two weeks early does not move next year's date. A renewal made after
// the expiry date starts a new cycle from the renewal date. Without a period (periodMonths <= 0) or without an
// old expiry date there is no suggested expiry date.
func SuggestRenewal(expiry Date, periodMonths int, renewedOn Date) (issue, newExpiry Date) {
	issue = renewedOn
	if periodMonths <= 0 {
		return issue, Date{}
	}
	if expiry.IsZero() || renewedOn.After(expiry) {
		return issue, renewedOn.AddMonths(periodMonths)
	}
	return issue, expiry.AddMonths(periodMonths)
}

// Renewal errors.
var (
	ErrRenewalNoExpiry   = errors.New("the new expiry date is required")
	ErrRenewalNotLater   = errors.New("the new expiry date must be after the current one")
	ErrRenewalIssueLater = errors.New("the issue date cannot be after the expiry date")
	ErrRenewalInFuture   = errors.New("the renewal date cannot be in the future")
)

// ValidateRenewal checks the dates of a renewal entered by a user.
func ValidateRenewal(oldExpiry, renewedOn, newIssue, newExpiry, today Date) error {
	switch {
	case newExpiry.IsZero():
		return ErrRenewalNoExpiry
	case !oldExpiry.IsZero() && !newExpiry.After(oldExpiry):
		return ErrRenewalNotLater
	case !newIssue.IsZero() && newIssue.After(newExpiry):
		return ErrRenewalIssueLater
	case renewedOn.After(today):
		return ErrRenewalInFuture
	}
	return nil
}
