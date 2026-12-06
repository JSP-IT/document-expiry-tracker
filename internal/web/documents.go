package web

import (
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/reminders"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

// Field length limits (in characters).
const (
	maxTitle      = 200
	maxShort      = 200
	maxReference  = 500
	maxNotes      = 4000
	maxRecipients = 10
)

// documentForm is the document editor's state: the values as typed and the errors by field.
type documentForm struct {
	ID              int64
	Title           string
	CategoryID      int64
	Identifier      string
	Owner           string
	ResponsibleID   int64
	Issuer          string
	IssueDate       string
	ExpiryDate      string
	ReminderMode    string // "category" or "own"
	ReminderDays    string
	RenewalMode     string // "category" or "own"
	RenewalMonths   string
	Reference       string
	Notes           string
	ExtraRecipients string
	Confidential    bool
	Errors          map[string]string // field -> message key
}

func formFromDocument(d store.Document) documentForm {
	f := documentForm{ID: d.ID, Title: d.Title, CategoryID: d.CategoryID, Identifier: d.Identifier, Owner: d.Owner,
		ResponsibleID: d.ResponsibleID, Issuer: d.Issuer, IssueDate: d.IssueDate.String(), ExpiryDate: d.ExpiryDate.String(),
		ReminderMode: "category", RenewalMode: "category", Reference: d.Reference, Notes: d.Notes,
		ExtraRecipients: d.ExtraRecipients, Confidential: d.Confidential}
	if d.OwnReminderDays != nil {
		f.ReminderMode, f.ReminderDays = "own", domain.FormatReminderDays(d.OwnReminderDays)
	}
	if d.OwnRenewalMonths != nil {
		f.RenewalMode, f.RenewalMonths = "own", strconv.Itoa(*d.OwnRenewalMonths)
	}
	return f
}

type formValues interface{ FormValue(string) string }

func readDocumentForm(r formValues) documentForm {
	id := func(k string) int64 { n, _ := strconv.ParseInt(r.FormValue(k), 10, 64); return n }
	return documentForm{
		Title: strings.TrimSpace(r.FormValue("title")), CategoryID: id("category_id"),
		Identifier: strings.TrimSpace(r.FormValue("identifier")), Owner: strings.TrimSpace(r.FormValue("owner")),
		ResponsibleID: id("responsible_id"), Issuer: strings.TrimSpace(r.FormValue("issuer")),
		IssueDate: strings.TrimSpace(r.FormValue("issue_date")), ExpiryDate: strings.TrimSpace(r.FormValue("expiry_date")),
		ReminderMode: r.FormValue("reminder_mode"), ReminderDays: strings.TrimSpace(r.FormValue("reminder_days")),
		RenewalMode: r.FormValue("renewal_mode"), RenewalMonths: strings.TrimSpace(r.FormValue("renewal_months")),
		Reference: strings.TrimSpace(r.FormValue("reference")), Notes: strings.TrimSpace(r.FormValue("notes")),
		ExtraRecipients: strings.TrimSpace(r.FormValue("extra_recipients")), Confidential: r.FormValue("confidential") == "on",
	}
}

func tooLong(s string, n int) bool { return utf8.RuneCountInString(s) > n }

// hasControl reports control characters other than line breaks and tabs.
func hasControl(s string, multiline bool) bool {
	for _, r := range s {
		if unicode.IsControl(r) && !(multiline && (r == '\n' || r == '\r' || r == '\t')) {
			return true
		}
	}
	return false
}

// ReferenceKind classifies where a document is kept.
type ReferenceKind int

const (
	ReferenceNone ReferenceKind = iota
	ReferenceLink               // an http or https address, shown as a link
	ReferenceText               // a description or a path, shown as text and never opened by the tracker
)

var errUnsafeReference = errors.New("unsafe reference")

var schemePattern = regexp.MustCompile(`^[a-z][a-z0-9+.-]*:`)

// dangerousSchemes are refused even without "//" after them.
var dangerousSchemes = map[string]bool{"javascript": true, "vbscript": true, "data": true, "file": true, "blob": true,
	"about": true, "filesystem": true, "jar": true, "view-source": true, "http": true, "https": true}

// ClassifyReference checks a reference to the place where a document is kept. Web addresses must use http or
// https and may not contain credentials; any other scheme (javascript:, data:, file:, …) is refused. Other text,
// such as "HR binder 3" or a network path, is kept as plain text: the tracker never opens or follows it.
func ClassifyReference(s string) (ReferenceKind, error) {
	if s == "" {
		return ReferenceNone, nil
	}
	if hasControl(s, false) {
		return 0, errUnsafeReference
	}
	lower := strings.ToLower(s)
	if m := schemePattern.FindString(lower); m != "" {
		scheme := strings.TrimSuffix(m, ":")
		if strings.HasPrefix(lower[len(m):], "//") || dangerousSchemes[scheme] {
			if scheme != "http" && scheme != "https" {
				return 0, errUnsafeReference
			}
			u, err := url.Parse(s)
			if err != nil || u.Host == "" || u.User != nil {
				return 0, errUnsafeReference
			}
			return ReferenceLink, nil
		}
	}
	if strings.HasPrefix(lower, "//") {
		return 0, errUnsafeReference // a protocol-relative address would be a link to another site
	}
	return ReferenceText, nil
}

// validate checks the form and returns the input to store. users are the people who can be made responsible.
func (f *documentForm) validate(u store.User, users map[int64]store.User, categories map[int64]store.Category) (store.DocumentInput, bool) {
	f.Errors = map[string]string{}
	in := store.DocumentInput{Title: f.Title, CategoryID: f.CategoryID, Identifier: f.Identifier, Owner: f.Owner,
		ResponsibleID: f.ResponsibleID, Issuer: f.Issuer, Reference: f.Reference, Notes: f.Notes, Confidential: f.Confidential}
	switch {
	case f.Title == "":
		f.Errors["title"] = "error.required"
	case tooLong(f.Title, maxTitle) || hasControl(f.Title, false):
		f.Errors["title"] = "error.too_long"
	}
	for field, v := range map[string]string{"identifier": f.Identifier, "owner": f.Owner, "issuer": f.Issuer} {
		if tooLong(v, maxShort) || hasControl(v, false) {
			f.Errors[field] = "error.too_long"
		}
	}
	if tooLong(f.Notes, maxNotes) || hasControl(f.Notes, true) {
		f.Errors["notes"] = "error.too_long"
	}
	if f.CategoryID != 0 {
		if _, ok := categories[f.CategoryID]; !ok {
			f.Errors["category_id"] = "error.invalid"
		}
	}
	if f.ResponsibleID != 0 {
		if ru, ok := users[f.ResponsibleID]; !ok || !ru.Active {
			f.Errors["responsible_id"] = "error.invalid"
		}
	}
	var err error
	if in.IssueDate, err = domain.ParseDate(f.IssueDate); err != nil {
		f.Errors["issue_date"] = "error.date"
	}
	if in.ExpiryDate, err = domain.ParseDate(f.ExpiryDate); err != nil {
		f.Errors["expiry_date"] = "error.date"
	}
	if !in.IssueDate.IsZero() && !in.ExpiryDate.IsZero() && in.IssueDate.After(in.ExpiryDate) {
		f.Errors["expiry_date"] = "error.expiry_before_issue"
	}
	if f.ReminderMode == "own" {
		days, err := domain.ParseReminderDays(f.ReminderDays)
		if err != nil {
			f.Errors["reminder_days"] = "error.reminder_days"
		}
		if days == nil {
			days = []int{}
		}
		in.OwnReminderDays = days
	} else {
		f.ReminderMode = "category"
	}
	if f.RenewalMode == "own" {
		n, err := strconv.Atoi(f.RenewalMonths)
		if f.RenewalMonths == "" {
			n, err = 0, nil
		}
		if err != nil || n < 0 || n > domain.MaxRenewalMonths {
			f.Errors["renewal_months"] = "error.renewal_months"
		}
		in.OwnRenewalMonths = &n
	} else {
		f.RenewalMode = "category"
	}
	if tooLong(f.Reference, maxReference) {
		f.Errors["reference"] = "error.too_long"
	} else if _, err := ClassifyReference(f.Reference); err != nil {
		f.Errors["reference"] = "error.reference"
	}
	addrs := reminders.SplitAddresses(f.ExtraRecipients)
	if len(addrs) > maxRecipients {
		f.Errors["extra_recipients"] = "error.too_many_recipients"
	}
	for _, a := range addrs {
		if !reminders.ValidAddress(a) {
			f.Errors["extra_recipients"] = "error.email"
		}
	}
	in.ExtraRecipients = strings.Join(addrs, ", ")
	f.ExtraRecipients = in.ExtraRecipients
	// Only administrators may make a document confidential for someone else: anyone else would lose sight of it.
	if f.Confidential && u.Role != store.RoleAdmin && f.ResponsibleID != u.ID {
		f.Errors["confidential"] = "error.confidential_self"
	}
	return in, len(f.Errors) == 0
}
