package export

import (
	"fmt"
	"io"
	"time"

	"codeberg.org/go-pdf/fpdf"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

// ReportInfo describes a PDF report.
type ReportInfo struct {
	OrgName     string
	FilterText  string // what the report includes, for example "Category: Equipment inspections"
	GeneratedAt time.Time
	Location    *time.Location
}

type column struct {
	key   string
	width float64
}

var columns = []column{
	{"field.title", 84}, {"field.category", 44}, {"field.owner", 44}, {"field.responsible", 40}, {"field.expiry", 26}, {"field.days_left", 35},
}

// PDF writes a status report: the documents grouped by status (expired, expiring, valid, without expiry date).
func PDF(w io.Writer, docs []store.Document, l i18n.Localizer, today domain.Date, info ReportInfo) error {
	pdf := fpdf.New("L", "mm", "A4", "")
	tr := pdf.UnicodeTranslatorFromDescriptor("") // cp1252: covers Finnish and most Western European text
	title := l.T("report.title")
	pdf.SetTitle(title, true)
	pdf.SetCreator("Document Expiry Tracker", true)
	pdf.SetMargins(12, 12, 12)
	pdf.SetAutoPageBreak(true, 16)
	pdf.AliasNbPages("{nb}")
	pdf.SetFooterFunc(func() {
		pdf.SetY(-12)
		pdf.SetFont("Helvetica", "", 7.5)
		pdf.SetTextColor(110, 110, 110)
		pdf.CellFormat(220, 5, tr(l.T("report.disclaimer")), "", 0, "L", false, 0, "")
		pdf.CellFormat(0, 5, tr(l.T("report.page", pdf.PageNo(), "{nb}")), "", 0, "R", false, 0, "")
	})

	header := func() {
		pdf.SetFont("Helvetica", "B", 8.5)
		pdf.SetFillColor(235, 238, 242)
		pdf.SetTextColor(40, 40, 40)
		for _, c := range columns {
			pdf.CellFormat(c.width, 7, tr(l.T(c.key)), "B", 0, "L", true, 0, "")
		}
		pdf.Ln(-1)
	}

	pdf.AddPage()
	pdf.SetFont("Helvetica", "B", 17)
	pdf.SetTextColor(20, 20, 20)
	pdf.CellFormat(0, 9, tr(title), "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 9.5)
	pdf.SetTextColor(80, 80, 80)
	sub := l.T("report.generated", l.DateTime(info.GeneratedAt, info.Location))
	if info.OrgName != "" {
		sub = info.OrgName + " · " + sub
	}
	pdf.CellFormat(0, 5.5, tr(sub), "", 1, "L", false, 0, "")
	if info.FilterText != "" {
		pdf.CellFormat(0, 5.5, tr(info.FilterText), "", 1, "L", false, 0, "")
	}

	groups := map[domain.Status][]store.Document{}
	for _, d := range docs {
		st := d.Status(today)
		groups[st] = append(groups[st], d)
	}
	pdf.Ln(2)
	pdf.SetFont("Helvetica", "B", 10)
	pdf.SetTextColor(20, 20, 20)
	summary := l.T("report.summary", len(docs))
	for _, st := range domain.Statuses {
		summary += fmt.Sprintf("   %s: %d", l.Status(st), len(groups[st]))
	}
	pdf.CellFormat(0, 6, tr(summary), "", 1, "L", false, 0, "")

	if len(docs) == 0 {
		pdf.Ln(4)
		pdf.SetFont("Helvetica", "", 10)
		pdf.CellFormat(0, 6, tr(l.T("report.empty")), "", 1, "L", false, 0, "")
	}

	fit := func(s string, width float64) string {
		s = tr(s)
		if pdf.GetStringWidth(s) <= width-2 {
			return s
		}
		ell := tr("…")
		r := []byte(s) // cp1252: one byte per character
		for len(r) > 0 && pdf.GetStringWidth(string(r)+ell) > width-2 {
			r = r[:len(r)-1]
		}
		return string(r) + ell
	}

	for _, st := range domain.Statuses {
		list := groups[st]
		if len(list) == 0 {
			continue
		}
		pdf.Ln(4)
		if pdf.GetY() > 170 {
			pdf.AddPage()
		}
		pdf.SetFont("Helvetica", "B", 12)
		switch st {
		case domain.StatusExpired:
			pdf.SetTextColor(176, 0, 32)
		case domain.StatusExpiring:
			pdf.SetTextColor(150, 85, 0)
		default:
			pdf.SetTextColor(20, 20, 20)
		}
		pdf.CellFormat(0, 7, tr(fmt.Sprintf("%s (%d)", l.Status(st), len(list))), "", 1, "L", false, 0, "")
		header()
		pdf.SetFont("Helvetica", "", 8.5)
		for i, d := range list {
			if pdf.GetY() > 185 {
				pdf.AddPage()
				header()
				pdf.SetFont("Helvetica", "", 8.5)
			}
			fill := i%2 == 1
			pdf.SetFillColor(248, 249, 251)
			pdf.SetTextColor(30, 30, 30)
			title := d.Title
			if d.Identifier != "" {
				title += " (" + d.Identifier + ")"
			}
			if d.Confidential {
				title += " · " + l.T("field.confidential")
			}
			days := "–"
			if !d.ExpiryDate.IsZero() {
				days = l.DaysLeft(d.DaysLeft(today))
			}
			cells := []string{title, d.CategoryName, d.Owner, d.ResponsibleName, l.Date(d.ExpiryDate), days}
			for j, c := range columns {
				if j == 5 && st == domain.StatusExpired {
					pdf.SetTextColor(176, 0, 32)
				}
				pdf.CellFormat(c.width, 6.5, fit(cells[j], c.width), "", 0, "L", fill, 0, "")
			}
			pdf.Ln(-1)
		}
	}
	return pdf.Output(w)
}
