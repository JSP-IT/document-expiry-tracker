// Package export writes document status reports as CSV and PDF.
package export

import (
	"encoding/csv"
	"io"
	"strconv"
	"strings"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

// safeCell prefixes values that a spreadsheet would run as a formula with an apostrophe.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// CSV writes the documents as a CSV report in the localizer's language: Finnish reports use semicolons (as
// Excel expects with Finnish settings), English ones commas. Dates are ISO dates so that spreadsheets read them
// as dates in every locale. A UTF-8 byte order mark makes Excel read the characters right.
func CSV(w io.Writer, docs []store.Document, l i18n.Localizer, today domain.Date) error {
	if _, err := io.WriteString(w, "\uFEFF"); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	cw.UseCRLF = true
	if l.Lang == "fi" {
		cw.Comma = ';'
	}
	header := []string{"field.title", "field.category", "field.identifier", "field.owner", "field.responsible", "field.issuer",
		"field.issue", "field.expiry", "field.days_left", "field.status", "field.renewal", "field.reminders",
		"field.reference", "field.confidential"}
	for i, k := range header {
		header[i] = l.T(k)
	}
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, d := range docs {
		days := ""
		if !d.ExpiryDate.IsZero() {
			days = strconv.Itoa(d.DaysLeft(today))
		}
		renewal := ""
		if d.RenewalMonths > 0 {
			renewal = strconv.Itoa(d.RenewalMonths)
		}
		confidential := l.T("common.no")
		if d.Confidential {
			confidential = l.T("common.yes")
		}
		row := []string{d.Title, d.CategoryName, d.Identifier, d.Owner, d.ResponsibleName, d.Issuer,
			d.IssueDate.String(), d.ExpiryDate.String(), days, l.Status(d.Status(today)), renewal,
			domain.FormatReminderDays(d.ReminderDays), d.Reference, confidential}
		for i := range row {
			if i != 6 && i != 7 && i != 8 && i != 10 { // dates and numbers are not text
				row[i] = safeCell(row[i])
			}
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
