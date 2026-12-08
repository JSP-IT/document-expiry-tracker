package web

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/reminders"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

// Limits of an import's URL rewrites.
const (
	maxURLRewrites = 100
	maxURL         = 500
)

// applyURLRewrites replaces a leading from with to in the documents' references, the one stored absolute address
// that may point to a suite app. The longest matching from wins; other text is left alone.
func applyURLRewrites(rewrites []urlRewrite, data *store.SuiteData) error {
	if len(rewrites) > maxURLRewrites {
		return fmt.Errorf("urlRewrites: at most %d", maxURLRewrites)
	}
	for i, rw := range rewrites {
		for _, v := range []string{rw.From, rw.To} {
			u, err := url.Parse(v)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || len(v) > maxURL {
				return fmt.Errorf("urlRewrites[%d]: from and to must be http or https addresses", i)
			}
		}
	}
	sorted := slices.Clone(rewrites)
	slices.SortStableFunc(sorted, func(a, b urlRewrite) int { return cmp.Compare(len(b.From), len(a.From)) })
	for i, d := range data.Documents {
		for _, rw := range sorted {
			if rest, ok := strings.CutPrefix(d.Reference, rw.From); ok {
				data.Documents[i].Reference = rw.To + rest
				break
			}
		}
	}
	return nil
}

// asciiLower folds case like SQLite's NOCASE collation, which the tracker's unique names and addresses use.
func asciiLower(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, s)
}

// validateSuiteImport checks an export as the tracker's own forms check what people enter, and that every
// reference points to a record in the document. It returns the first problem found.
func validateSuiteImport(users []store.SuiteUser, data *store.SuiteData) error {
	refs := map[string]bool{}
	emails := map[string]bool{}
	for i, u := range users {
		at := fmt.Sprintf("users[%d]", i)
		switch {
		case u.Ref == "" || tooLong(u.Ref, 100) || hasControl(u.Ref, false):
			return fmt.Errorf("%s.ref: required, at most 100 characters", at)
		case refs[u.Ref]:
			return fmt.Errorf("%s.ref: duplicate %q", at, u.Ref)
		case !reminders.ValidAddress(strings.TrimSpace(u.Email)):
			return fmt.Errorf("%s.email: not a valid email address", at)
		case emails[asciiLower(strings.TrimSpace(u.Email))]:
			return fmt.Errorf("%s.email: duplicate %q", at, u.Email)
		case strings.TrimSpace(u.Name) == "" || tooLong(u.Name, 200) || hasControl(u.Name, false):
			return fmt.Errorf("%s.name: required, at most 200 characters", at)
		case u.Prefs.Language != "" && !i18n.Supported(u.Prefs.Language):
			return fmt.Errorf("%s.prefs.language: en or fi", at)
		}
		refs[u.Ref], emails[asciiLower(strings.TrimSpace(u.Email))] = true, true
	}
	userRef := func(at string, r *string) error {
		if r != nil && !refs[*r] {
			return fmt.Errorf("%s: unknown user ref %q", at, *r)
		}
		return nil
	}
	date := func(at string, s *string, required bool) (domain.Date, error) {
		if s == nil || *s == "" {
			if required {
				return domain.Date{}, fmt.Errorf("%s: required", at)
			}
			return domain.Date{}, nil
		}
		d, err := domain.ParseDate(*s)
		if err != nil {
			return d, fmt.Errorf("%s: %v", at, err)
		}
		return d, nil
	}
	timestamp := func(at, s string) error {
		if _, err := time.Parse(time.RFC3339, s); err != nil {
			return fmt.Errorf("%s: not an RFC 3339 time", at)
		}
		return nil
	}
	reminderDays := func(at string, days []int) error {
		if len(days) > domain.MaxReminderSteps {
			return fmt.Errorf("%s: at most %d reminders", at, domain.MaxReminderSteps)
		}
		for j, n := range days {
			if n < 0 || n > domain.MaxReminderDays || slices.Contains(days[:j], n) {
				return fmt.Errorf("%s: days between 0 and %d, each once", at, domain.MaxReminderDays)
			}
		}
		return nil
	}

	categories := map[int64]bool{}
	names := map[string]bool{}
	for i, c := range data.Categories {
		at := fmt.Sprintf("data.categories[%d]", i)
		switch {
		case c.ID <= 0:
			return fmt.Errorf("%s.id: must be a positive number", at)
		case categories[c.ID]:
			return fmt.Errorf("%s.id: duplicate %d", at, c.ID)
		case strings.TrimSpace(c.Name) == "" || tooLong(c.Name, 100) || hasControl(c.Name, false):
			return fmt.Errorf("%s.name: required, at most 100 characters", at)
		case names[asciiLower(c.Name)]:
			return fmt.Errorf("%s.name: duplicate %q", at, c.Name)
		case tooLong(c.Description, 500) || hasControl(c.Description, true):
			return fmt.Errorf("%s.description: at most 500 characters", at)
		case c.RenewalMonths < 0 || c.RenewalMonths > domain.MaxRenewalMonths:
			return fmt.Errorf("%s.renewalMonths: between 0 and %d", at, domain.MaxRenewalMonths)
		}
		if err := reminderDays(at+".reminderDays", c.ReminderDays); err != nil {
			return err
		}
		if c.ReminderDays == nil {
			data.Categories[i].ReminderDays = []int{}
		}
		categories[c.ID], names[asciiLower(c.Name)] = true, true
	}

	documents := map[int64]bool{}
	for i, d := range data.Documents {
		at := fmt.Sprintf("data.documents[%d]", i)
		switch {
		case d.ID <= 0:
			return fmt.Errorf("%s.id: must be a positive number", at)
		case documents[d.ID]:
			return fmt.Errorf("%s.id: duplicate %d", at, d.ID)
		case strings.TrimSpace(d.Title) == "" || tooLong(d.Title, maxTitle) || hasControl(d.Title, false):
			return fmt.Errorf("%s.title: required, at most %d characters", at, maxTitle)
		case d.CategoryID != nil && !categories[*d.CategoryID]:
			return fmt.Errorf("%s.categoryId: unknown category %d", at, *d.CategoryID)
		case tooLong(d.Notes, maxNotes) || hasControl(d.Notes, true):
			return fmt.Errorf("%s.notes: at most %d characters", at, maxNotes)
		case d.RenewalMonths != nil && (*d.RenewalMonths < 0 || *d.RenewalMonths > domain.MaxRenewalMonths):
			return fmt.Errorf("%s.renewalMonths: between 0 and %d", at, domain.MaxRenewalMonths)
		case tooLong(d.Reference, maxReference):
			return fmt.Errorf("%s.reference: at most %d characters", at, maxReference)
		}
		for field, v := range map[string]string{"identifier": d.Identifier, "owner": d.Owner, "issuer": d.Issuer} {
			if tooLong(v, maxShort) || hasControl(v, false) {
				return fmt.Errorf("%s.%s: at most %d characters", at, field, maxShort)
			}
		}
		if _, err := ClassifyReference(d.Reference); err != nil {
			return fmt.Errorf("%s.reference: only http and https links or plain text", at)
		}
		addrs := reminders.SplitAddresses(d.ExtraRecipients)
		if len(addrs) > maxRecipients || hasControl(d.ExtraRecipients, false) {
			return fmt.Errorf("%s.extraRecipients: at most %d addresses", at, maxRecipients)
		}
		for _, a := range addrs {
			if !reminders.ValidAddress(a) {
				return fmt.Errorf("%s.extraRecipients: %q is not a valid email address", at, a)
			}
		}
		issue, err := date(at+".issueDate", d.IssueDate, false)
		if err != nil {
			return err
		}
		expiry, err := date(at+".expiryDate", d.ExpiryDate, false)
		if err != nil {
			return err
		}
		if !issue.IsZero() && !expiry.IsZero() && issue.After(expiry) {
			return fmt.Errorf("%s.expiryDate: before the issue date", at)
		}
		for _, err := range []error{
			reminderDays(at+".reminderDays", d.ReminderDays),
			userRef(at+".responsible", d.Responsible), userRef(at+".createdBy", d.CreatedBy), userRef(at+".updatedBy", d.UpdatedBy),
			timestamp(at+".createdAt", d.CreatedAt), timestamp(at+".updatedAt", d.UpdatedAt),
		} {
			if err != nil {
				return err
			}
		}
		documents[d.ID] = true
	}

	renewals := map[int64]bool{}
	for i, r := range data.Renewals {
		at := fmt.Sprintf("data.renewals[%d]", i)
		switch {
		case r.ID <= 0:
			return fmt.Errorf("%s.id: must be a positive number", at)
		case renewals[r.ID]:
			return fmt.Errorf("%s.id: duplicate %d", at, r.ID)
		case !documents[r.DocumentID]:
			return fmt.Errorf("%s.documentId: unknown document %d", at, r.DocumentID)
		case tooLong(r.Note, 500) || hasControl(r.Note, false):
			return fmt.Errorf("%s.note: at most 500 characters", at)
		}
		for _, f := range []struct {
			at       string
			v        *string
			required bool
		}{{".renewedOn", &r.RenewedOn, true}, {".previousIssueDate", r.PreviousIssueDate, false},
			{".previousExpiryDate", r.PreviousExpiryDate, false}, {".newIssueDate", r.NewIssueDate, false},
			{".newExpiryDate", &r.NewExpiryDate, true}} {
			if _, err := date(at+f.at, f.v, f.required); err != nil {
				return err
			}
		}
		if err := cmp.Or(userRef(at+".renewedBy", r.RenewedBy), timestamp(at+".createdAt", r.CreatedAt)); err != nil {
			return err
		}
		renewals[r.ID] = true
	}

	deliveries := map[int64]bool{}
	keys := map[string]bool{}
	for i, d := range data.ReminderDeliveries {
		at := fmt.Sprintf("data.reminderDeliveries[%d]", i)
		key := fmt.Sprintf("%d|%s|%d|%s", d.DocumentID, d.ExpiryDate, d.Step, asciiLower(d.Recipient))
		switch {
		case d.ID <= 0:
			return fmt.Errorf("%s.id: must be a positive number", at)
		case deliveries[d.ID]:
			return fmt.Errorf("%s.id: duplicate %d", at, d.ID)
		case !documents[d.DocumentID]:
			return fmt.Errorf("%s.documentId: unknown document %d", at, d.DocumentID)
		case d.Step < domain.ExpiredStep || d.Step > domain.MaxReminderDays:
			return fmt.Errorf("%s.step: between %d and %d", at, domain.ExpiredStep, domain.MaxReminderDays)
		case d.Recipient == "" || len(d.Recipient) > 254 || hasControl(d.Recipient, false):
			return fmt.Errorf("%s.recipient: required, at most 254 characters", at)
		case d.Status != store.DeliveryPending && d.Status != store.DeliverySent && d.Status != store.DeliveryFailed:
			return fmt.Errorf("%s.status: pending, sent or failed", at)
		case d.Attempts < 0 || d.Attempts > 1000:
			return fmt.Errorf("%s.attempts: between 0 and 1000", at)
		case tooLong(d.LastError, 1000):
			return fmt.Errorf("%s.lastError: at most 1000 characters", at)
		case keys[key]:
			return fmt.Errorf("%s: the same reminder twice", at)
		}
		if _, err := date(at+".expiryDate", &d.ExpiryDate, true); err != nil {
			return err
		}
		if err := cmp.Or(timestamp(at+".createdAt", d.CreatedAt), timestamp(at+".updatedAt", d.UpdatedAt)); err != nil {
			return err
		}
		deliveries[d.ID], keys[key] = true, true
	}

	if org := data.Settings.OrgName; tooLong(org, 100) || hasControl(org, false) {
		return fmt.Errorf("data.settings.orgName: at most 100 characters")
	}
	return nil
}
