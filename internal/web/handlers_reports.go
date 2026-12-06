package web

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"

	"github.com/JSP-IT/document-expiry-tracker/internal/auth"
	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/export"
	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

// --- calendar ---

type calendarDay struct {
	Date    domain.Date
	InMonth bool
	Today   bool
	Docs    []store.Document
}

type calendarData struct {
	Month    domain.Date // first day of the month
	Prev     string      // YYYY-MM
	Next     string
	Current  string // this month, YYYY-MM
	Weeks    [][]calendarDay
	Agenda   []store.Document // the month's expiries in date order
	Weekdays []string
}

func monthParam(d domain.Date) string { return fmt.Sprintf("%04d-%02d", d.Year(), int(d.Month())) }

// parseMonth reads YYYY-MM; anything else gives this month.
func parseMonth(s string, today domain.Date) domain.Date {
	if d, err := domain.ParseDate(s + "-01"); err == nil && len(s) == 7 && !d.IsZero() {
		return d
	}
	return today.FirstOfMonth()
}

func (s *Server) calendar(w http.ResponseWriter, r *http.Request, req *request) {
	today := s.today()
	first := parseMonth(r.URL.Query().Get("month"), today)
	last := first.AddMonths(1).AddDays(-1)
	docs, err := s.store.Documents(r.Context(), store.Filter{From: first, To: last, Today: today}, auth.ViewerOf(req.user))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	byDay := map[string][]store.Document{}
	for _, d := range docs {
		byDay[d.ExpiryDate.String()] = append(byDay[d.ExpiryDate.String()], d)
	}
	agenda := append([]store.Document(nil), docs...)
	sortByExpiry(agenda)

	// Weeks run from Monday to Sunday.
	start := first.AddDays(-((int(first.Weekday()) + 6) % 7))
	end := last.AddDays((7 - int(last.Weekday())) % 7)
	var weeks [][]calendarDay
	for day := start; !day.After(end); day = day.AddDays(1) {
		if len(weeks) == 0 || len(weeks[len(weeks)-1]) == 7 {
			weeks = append(weeks, nil)
		}
		weeks[len(weeks)-1] = append(weeks[len(weeks)-1], calendarDay{Date: day, InMonth: day.Month() == first.Month(),
			Today: day.Equal(today), Docs: byDay[day.String()]})
	}
	data := calendarData{Month: first, Prev: monthParam(first.AddMonths(-1)), Next: monthParam(first.AddMonths(1)),
		Current: monthParam(today), Weeks: weeks, Agenda: agenda, Weekdays: req.l.Weekdays()}
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Push-Url", "/calendar?month="+monthParam(first))
	}
	s.render(w, r, http.StatusOK, "calendar", s.page(r, req, "calendar", req.l.T("nav.calendar"), data))
}

func sortByExpiry(docs []store.Document) {
	for i := 1; i < len(docs); i++ {
		for j := i; j > 0 && (docs[j].ExpiryDate.Before(docs[j-1].ExpiryDate) ||
			(docs[j].ExpiryDate.Equal(docs[j-1].ExpiryDate) && strings.ToLower(docs[j].Title) < strings.ToLower(docs[j-1].Title))); j-- {
			docs[j], docs[j-1] = docs[j-1], docs[j]
		}
	}
}

// --- exports ---

func (s *Server) exportDocuments(r *http.Request, req *request) ([]store.Document, listFilter, error) {
	f := readListFilter(r.URL.Query())
	docs, err := s.store.Documents(r.Context(), f.storeFilter(s.today()), auth.ViewerOf(req.user))
	return docs, f, err
}

func attachment(w http.ResponseWriter, contentType, name string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
}

func (s *Server) exportCSV(w http.ResponseWriter, r *http.Request, req *request) {
	docs, _, err := s.exportDocuments(r, req)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var buf bytes.Buffer
	if err := export.CSV(&buf, docs, req.l, s.today()); err != nil {
		s.serverError(w, r, err)
		return
	}
	attachment(w, "text/csv; charset=utf-8", "documents-"+s.today().String()+".csv")
	buf.WriteTo(w)
}

func (s *Server) exportPDF(w http.ResponseWriter, r *http.Request, req *request) {
	docs, f, err := s.exportDocuments(r, req)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	info := export.ReportInfo{OrgName: s.store.Setting(r.Context(), "org_name", ""), GeneratedAt: s.Now(), Location: s.cfg.Location,
		FilterText: s.describeFilter(r, req.l, f)}
	var buf bytes.Buffer
	if err := export.PDF(&buf, docs, req.l, s.today(), info); err != nil {
		s.serverError(w, r, err)
		return
	}
	attachment(w, "application/pdf", "documents-"+s.today().String()+".pdf")
	buf.WriteTo(w)
}

// describeFilter says in words which documents a report includes.
func (s *Server) describeFilter(r *http.Request, l i18n.Localizer, f listFilter) string {
	var parts []string
	if f.CategoryID > 0 {
		if c, err := s.store.CategoryByID(r.Context(), f.CategoryID); err == nil {
			parts = append(parts, l.T("field.category")+": "+c.Name)
		}
	}
	if f.ResponsibleID > 0 {
		if u, err := s.store.UserByID(r.Context(), f.ResponsibleID); err == nil {
			parts = append(parts, l.T("field.responsible")+": "+u.Name)
		}
	}
	if f.Status != "" {
		parts = append(parts, l.T("field.status")+": "+l.Status(domain.Status(f.Status)))
	}
	if f.Q != "" {
		parts = append(parts, l.T("filter.search")+": "+f.Q)
	}
	if f.Archived {
		parts = append(parts, l.T("filter.archived_only"))
	}
	if len(parts) == 0 {
		return l.T("report.all")
	}
	return strings.Join(parts, " · ")
}
