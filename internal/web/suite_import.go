package web

import (
	"cmp"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/reminders"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
	"github.com/JSP-IT/document-expiry-tracker/internal/suitetasks"
)

// suiteAppID is the form of a suite app's id.
var suiteAppID = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

// Limits of an import's URL rewrites.
const (
	maxURLRewrites = 100
	maxURL         = 500
)

// applyURLRewrites replaces a leading from with to in the documents' references and the links of tasks sent to
// other apps, the stored absolute addresses that may point to a suite app. The longest matching from wins; other
// text is left alone.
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
	rewrite := func(s *string) {
		for _, rw := range sorted {
			if rest, ok := strings.CutPrefix(*s, rw.From); ok {
				*s = rw.To + rest
				return
			}
		}
	}
	for i := range data.Documents {
		rewrite(&data.Documents[i].Reference)
		rewrite(&data.Documents[i].SourceURL)
	}
	for i := range data.DocumentTasks {
		rewrite(&data.DocumentTasks[i].TaskURL)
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
	suiteKeys := map[string]bool{}
	for i, d := range data.Documents {
		at := fmt.Sprintf("data.documents[%d]", i)
		if d.SuiteKey != nil && *d.SuiteKey == "" {
			data.Documents[i].SuiteKey, d.SuiteKey = nil, nil
		}
		keyOf := ""
		if d.SuiteKey != nil && d.CreatedBy != nil {
			keyOf = *d.CreatedBy + "|" + *d.SuiteKey
		}
		switch {
		case d.SourceApp != "" && !suiteAppID.MatchString(d.SourceApp):
			return fmt.Errorf("%s.sourceApp: an app id or empty", at)
		case tooLong(d.SourceTitle, maxSourceTitle) || hasControl(d.SourceTitle, false):
			return fmt.Errorf("%s.sourceTitle: at most %d characters", at, maxSourceTitle)
		case d.SourceURL != "" && !suitetasks.WebAddress(d.SourceURL):
			return fmt.Errorf("%s.sourceUrl: an http or https address or empty", at)
		case d.SuiteKey != nil && !suitetasks.IDPattern.MatchString(*d.SuiteKey):
			return fmt.Errorf("%s.suiteKey: an idempotency key or null", at)
		case keyOf != "" && suiteKeys[keyOf]:
			return fmt.Errorf("%s.suiteKey: the same key twice from one person", at)
		case tooLong(d.SuiteFingerprint, 100) || hasControl(d.SuiteFingerprint, false):
			return fmt.Errorf("%s.suiteFingerprint: at most 100 characters", at)
		}
		if keyOf != "" {
			suiteKeys[keyOf] = true
		}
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

	sent := map[string]bool{}
	for i, t := range data.DocumentTasks {
		at := fmt.Sprintf("data.documentTasks[%d]", i)
		key := fmt.Sprintf("%d|%s|%s", t.DocumentID, t.ExpiryDate, t.App)
		switch {
		case !documents[t.DocumentID]:
			return fmt.Errorf("%s.documentId: unknown document %d", at, t.DocumentID)
		case !suiteAppID.MatchString(t.App):
			return fmt.Errorf("%s.app: an app id", at)
		case strings.TrimSpace(t.AppName) == "" || tooLong(t.AppName, 200) || hasControl(t.AppName, false):
			return fmt.Errorf("%s.appName: required, at most 200 characters", at)
		case strings.TrimSpace(t.TaskID) == "" || tooLong(t.TaskID, 200) || hasControl(t.TaskID, false):
			return fmt.Errorf("%s.taskId: required, at most 200 characters", at)
		case t.TaskURL != "" && !suitetasks.WebAddress(t.TaskURL):
			return fmt.Errorf("%s.taskUrl: an http or https address or empty", at)
		case strings.TrimSpace(t.Title) == "" || tooLong(t.Title, 200) || hasControl(t.Title, false):
			return fmt.Errorf("%s.title: required, at most 200 characters", at)
		case t.Status != "" && t.Status != store.TaskOpen && t.Status != store.TaskDone && t.Status != store.TaskCancelled:
			return fmt.Errorf("%s.status: empty, open, done or cancelled", at)
		case sent[key]:
			return fmt.Errorf("%s: the same renewal sent to the same app twice", at)
		}
		if _, err := date(at+".expiryDate", &t.ExpiryDate, true); err != nil {
			return err
		}
		if err := cmp.Or(userRef(at+".sentBy", t.SentBy), timestamp(at+".sentAt", t.SentAt)); err != nil {
			return err
		}
		if t.Status != store.TaskDone {
			data.DocumentTasks[i].DoneAt = nil
		} else if t.DoneAt != nil {
			if err := timestamp(at+".doneAt", *t.DoneAt); err != nil {
				return err
			}
		}
		sent[key] = true
	}

	if org := data.Settings.OrgName; tooLong(org, 100) || hasControl(org, false) {
		return fmt.Errorf("data.settings.orgName: at most 100 characters")
	}
	return nil
}
