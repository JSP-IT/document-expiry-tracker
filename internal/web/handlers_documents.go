package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/JSP-IT/document-expiry-tracker/internal/auth"
	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
	"github.com/JSP-IT/document-expiry-tracker/internal/suitetasks"
)

// --- dashboard ---

type dashboardData struct {
	Counts    map[string]int // by status
	Total     int
	Attention []store.Document // expired and expiring
	Upcoming  int              // expiring within 90 days
	Renewals  []store.Renewal
	Titles    map[int64]string
	Reminders bool // email reminders are configured
}

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request, req *request) {
	today := s.today()
	docs, err := s.store.Documents(r.Context(), store.Filter{Today: today}, auth.ViewerOf(req.user))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	d := dashboardData{Counts: map[string]int{}, Reminders: s.mailer != nil}
	for _, doc := range docs {
		st := doc.Status(today)
		d.Counts[string(st)]++
		d.Total++
		if st == domain.StatusExpired || st == domain.StatusExpiring {
			d.Attention = append(d.Attention, doc)
		}
		if !doc.ExpiryDate.IsZero() {
			if left := doc.DaysLeft(today); left >= 0 && left <= 90 {
				d.Upcoming++
			}
		}
	}
	d.Renewals, d.Titles, err = s.store.RecentRenewals(r.Context(), 5, auth.ViewerOf(req.user))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "dashboard", s.page(r, req, "dashboard", req.l.T("nav.dashboard"), d))
}

// --- list ---

type listData struct {
	Filter     listFilter
	Documents  []store.Document
	Categories []store.Category
	Users      []store.User
	Statuses   []domain.Status
	Query      string // the filter as a query string, for export links
}

type listFilter struct {
	Q             string
	CategoryID    int64
	ResponsibleID int64
	Status        string
	Archived      bool
}

func readListFilter(q url.Values) listFilter {
	id := func(k string) int64 { n, _ := strconv.ParseInt(q.Get(k), 10, 64); return n }
	f := listFilter{Q: strings.TrimSpace(q.Get("q")), CategoryID: id("category"), ResponsibleID: id("responsible"),
		Status: q.Get("status"), Archived: q.Get("archived") == "1"}
	if len(f.Q) > 200 {
		f.Q = f.Q[:200]
	}
	valid := false
	for _, st := range domain.Statuses {
		valid = valid || string(st) == f.Status
	}
	if !valid {
		f.Status = ""
	}
	return f
}

func (f listFilter) storeFilter(today domain.Date) store.Filter {
	return store.Filter{Query: f.Q, CategoryID: f.CategoryID, ResponsibleID: f.ResponsibleID, Status: domain.Status(f.Status),
		Archived: f.Archived, Today: today}
}

func (f listFilter) query() string {
	v := url.Values{}
	if f.Q != "" {
		v.Set("q", f.Q)
	}
	if f.CategoryID > 0 {
		v.Set("category", strconv.FormatInt(f.CategoryID, 10))
	}
	if f.ResponsibleID > 0 {
		v.Set("responsible", strconv.FormatInt(f.ResponsibleID, 10))
	}
	if f.Status != "" {
		v.Set("status", f.Status)
	}
	if f.Archived {
		v.Set("archived", "1")
	}
	return v.Encode()
}

func (s *Server) documentList(w http.ResponseWriter, r *http.Request, req *request) {
	f := readListFilter(r.URL.Query())
	docs, err := s.store.Documents(r.Context(), f.storeFilter(s.today()), auth.ViewerOf(req.user))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	cats, err := s.store.Categories(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	users, err := s.store.Users(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	data := listData{Filter: f, Documents: docs, Categories: cats, Users: users, Statuses: domain.Statuses, Query: f.query()}
	if r.Header.Get("HX-Request") == "true" {
		// Keep the address bar in step with the filters, so the list can be bookmarked and reloaded.
		w.Header().Set("HX-Replace-Url", "/documents?"+data.Query)
	}
	s.render(w, r, http.StatusOK, "documents", s.page(r, req, "documents", req.l.T("nav.documents"), data))
}

// --- editor ---

type editorData struct {
	Form       documentForm
	Categories []store.Category
	Users      []store.User
	IsNew      bool
}

func (s *Server) editorData(r *http.Request, f documentForm, isNew bool) (editorData, map[int64]store.User, map[int64]store.Category, error) {
	cats, err := s.store.Categories(r.Context())
	if err != nil {
		return editorData{}, nil, nil, err
	}
	users, err := s.store.Users(r.Context())
	if err != nil {
		return editorData{}, nil, nil, err
	}
	byUser := map[int64]store.User{}
	var active []store.User
	for _, u := range users {
		byUser[u.ID] = u
		if u.Active || u.ID == f.ResponsibleID {
			active = append(active, u)
		}
	}
	byCat := map[int64]store.Category{}
	for _, c := range cats {
		byCat[c.ID] = c
	}
	return editorData{Form: f, Categories: cats, Users: active, IsNew: isNew}, byUser, byCat, nil
}

func (s *Server) documentNew(w http.ResponseWriter, r *http.Request, req *request) {
	if !auth.CanCreate(req.user) {
		s.forbidden(w, r, req)
		return
	}
	f := documentForm{ReminderMode: "category", RenewalMode: "category", ResponsibleID: req.user.ID}
	if c, err := strconv.ParseInt(r.URL.Query().Get("category"), 10, 64); err == nil {
		f.CategoryID = c
	}
	data, _, _, err := s.editorData(r, f, true)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "document_form", s.page(r, req, "documents", req.l.T("document.new"), data))
}

func (s *Server) documentCreate(w http.ResponseWriter, r *http.Request, req *request) {
	if !auth.CanCreate(req.user) {
		s.forbidden(w, r, req)
		return
	}
	f := readDocumentForm(r)
	data, users, cats, err := s.editorData(r, f, true)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	in, ok := f.validate(req.user, users, cats)
	if !ok {
		data.Form = f
		p := s.page(r, req, "documents", req.l.T("document.new"), data)
		p.Error = req.l.T("error.form")
		s.render(w, r, http.StatusUnprocessableEntity, "document_form", p)
		return
	}
	id, err := s.store.CreateDocument(r.Context(), in, req.user.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	redirect(w, r, "/documents/"+strconv.FormatInt(id, 10)+"?notice=created")
}

// loadDocument returns the document in the path if the user may see it, or writes 404.
func (s *Server) loadDocument(w http.ResponseWriter, r *http.Request, req *request) (store.Document, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.notFound(w, r, req)
		return store.Document{}, false
	}
	d, err := s.store.DocumentByID(r.Context(), id, auth.ViewerOf(req.user))
	if errors.Is(err, store.ErrNotFound) || (err == nil && !auth.CanView(req.user, d)) {
		s.notFound(w, r, req)
		return store.Document{}, false
	}
	if err != nil {
		s.serverError(w, r, err)
		return store.Document{}, false
	}
	return d, true
}

type showData struct {
	Doc           store.Document
	Renewals      []store.Renewal
	Deliveries    []store.Delivery
	ReferenceLink bool
	NextReminder  domain.Date
	Renewal       renewalForm
	// Tasks are the renewals sent as tasks to other suite apps; CanSendTask offers sending this one, and
	// TaskRefresh asks the page to check their status in the other apps.
	Tasks       []taskView
	CanSendTask bool
	TaskRefresh bool
	// Source is the record in another suite app that the document was made from, or nil.
	Source *sourceView
}

// sourceView is the "From <app>: <title>" line of a document made by another app, with a link when its address is
// an http or https one.
type sourceView struct {
	Text string
	URL  string
}

func documentSource(l i18n.Localizer, src store.DocumentSource) *sourceView {
	if src.App == "" {
		return nil
	}
	v := &sourceView{Text: l.T("source.from_app", suiteAppName(src.App))}
	if src.Title != "" {
		v.Text = l.T("source.from", suiteAppName(src.App), src.Title)
	}
	if suitetasks.WebAddress(src.URL) {
		v.URL = src.URL
	}
	return v
}

type renewalForm struct {
	RenewedOn string
	IssueDate string
	Expiry    string
	Note      string
	Error     string // message key
}

func suggestRenewal(d store.Document, today domain.Date) renewalForm {
	issue, expiry := domain.SuggestRenewal(d.ExpiryDate, d.RenewalMonths, today)
	return renewalForm{RenewedOn: today.String(), IssueDate: issue.String(), Expiry: expiry.String()}
}

func (s *Server) showData(r *http.Request, req *request, d store.Document) (showData, error) {
	data := showData{Doc: d, Renewal: suggestRenewal(d, s.today()), Source: documentSource(req.l, d.Source)}
	tasks, err := s.store.DocumentTasks(r.Context(), d.ID)
	if err != nil {
		return data, err
	}
	data.Tasks = s.taskViews(req.l, d, tasks)
	if s.tasks != nil && auth.CanEdit(req.user, d) {
		data.CanSendTask = taskSendable(d, s.today())
		now := s.Now()
		for _, t := range tasks {
			data.TaskRefresh = data.TaskRefresh || taskCheckDue(t, now)
		}
	}
	if data.Renewals, err = s.store.Renewals(r.Context(), d.ID); err != nil {
		return data, err
	}
	if data.Deliveries, err = s.store.Deliveries(r.Context(), d.ID); err != nil {
		return data, err
	}
	kind, _ := ClassifyReference(d.Reference)
	data.ReferenceLink = kind == ReferenceLink
	if !d.Archived {
		data.NextReminder, _ = domain.NextReminder(d.ExpiryDate, d.ReminderDays, s.today())
	}
	return data, nil
}

func (s *Server) documentShow(w http.ResponseWriter, r *http.Request, req *request) {
	d, ok := s.loadDocument(w, r, req)
	if !ok {
		return
	}
	data, err := s.showData(r, req, d)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "document", s.page(r, req, "documents", d.Title, data))
}

func (s *Server) documentEdit(w http.ResponseWriter, r *http.Request, req *request) {
	d, ok := s.loadDocument(w, r, req)
	if !ok {
		return
	}
	if !auth.CanEdit(req.user, d) {
		s.forbidden(w, r, req)
		return
	}
	data, _, _, err := s.editorData(r, formFromDocument(d), false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "document_form", s.page(r, req, "documents", req.l.T("document.edit"), data))
}

func (s *Server) documentUpdate(w http.ResponseWriter, r *http.Request, req *request) {
	d, ok := s.loadDocument(w, r, req)
	if !ok {
		return
	}
	if !auth.CanEdit(req.user, d) {
		s.forbidden(w, r, req)
		return
	}
	f := readDocumentForm(r)
	f.ID = d.ID
	data, users, cats, err := s.editorData(r, f, false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	in, valid := f.validate(req.user, users, cats)
	if !valid {
		data.Form = f
		p := s.page(r, req, "documents", req.l.T("document.edit"), data)
		p.Error = req.l.T("error.form")
		s.render(w, r, http.StatusUnprocessableEntity, "document_form", p)
		return
	}
	if err := s.store.UpdateDocument(r.Context(), d.ID, in, req.user.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	redirect(w, r, "/documents/"+strconv.FormatInt(d.ID, 10)+"?notice=saved")
}

func (s *Server) documentRenew(w http.ResponseWriter, r *http.Request, req *request) {
	d, ok := s.loadDocument(w, r, req)
	if !ok {
		return
	}
	if !auth.CanEdit(req.user, d) {
		s.forbidden(w, r, req)
		return
	}
	form := renewalForm{RenewedOn: strings.TrimSpace(r.PostFormValue("renewed_on")), IssueDate: strings.TrimSpace(r.PostFormValue("issue_date")),
		Expiry: strings.TrimSpace(r.PostFormValue("expiry_date")), Note: strings.TrimSpace(r.PostFormValue("note"))}
	today := s.today()
	renewedOn, err1 := domain.ParseDate(form.RenewedOn)
	issue, err2 := domain.ParseDate(form.IssueDate)
	expiry, err3 := domain.ParseDate(form.Expiry)
	var key string
	switch {
	case err1 != nil || err2 != nil || err3 != nil || renewedOn.IsZero():
		key = "error.date"
	case tooLong(form.Note, 500) || hasControl(form.Note, false):
		key = "error.too_long"
	default:
		switch domain.ValidateRenewal(d.ExpiryDate, renewedOn, issue, expiry, today) {
		case nil:
		case domain.ErrRenewalNoExpiry:
			key = "error.renewal_expiry_required"
		case domain.ErrRenewalNotLater:
			key = "error.renewal_not_later"
		case domain.ErrRenewalIssueLater:
			key = "error.expiry_before_issue"
		case domain.ErrRenewalInFuture:
			key = "error.renewal_future"
		}
	}
	if key != "" {
		data, err := s.showData(r, req, d)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		form.Error = key
		data.Renewal = form
		s.render(w, r, http.StatusUnprocessableEntity, "document", s.page(r, req, "documents", d.Title, data))
		return
	}
	if err := s.store.Renew(r.Context(), d.ID, renewedOn, issue, expiry, form.Note, req.user.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	redirect(w, r, "/documents/"+strconv.FormatInt(d.ID, 10)+"?notice=renewed")
}

func (s *Server) documentArchive(w http.ResponseWriter, r *http.Request, req *request) {
	s.setArchived(w, r, req, true)
}

func (s *Server) documentRestore(w http.ResponseWriter, r *http.Request, req *request) {
	s.setArchived(w, r, req, false)
}

func (s *Server) setArchived(w http.ResponseWriter, r *http.Request, req *request, archived bool) {
	d, ok := s.loadDocument(w, r, req)
	if !ok {
		return
	}
	if !auth.CanEdit(req.user, d) {
		s.forbidden(w, r, req)
		return
	}
	if err := s.store.SetArchived(r.Context(), d.ID, archived, req.user.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	notice := "restored"
	if archived {
		notice = "archived"
	}
	redirect(w, r, "/documents/"+strconv.FormatInt(d.ID, 10)+"?notice="+notice)
}

func (s *Server) documentDelete(w http.ResponseWriter, r *http.Request, req *request) {
	d, ok := s.loadDocument(w, r, req)
	if !ok {
		return
	}
	if !auth.CanDelete(req.user, d) {
		s.forbidden(w, r, req)
		return
	}
	if err := s.store.DeleteDocument(r.Context(), d.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	redirect(w, r, "/documents?notice=deleted")
}
