package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/JSP-IT/document-expiry-tracker/internal/auth"
	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/reminders"
	"github.com/JSP-IT/document-expiry-tracker/internal/sso"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
	"github.com/JSP-IT/document-expiry-tracker/internal/suitetasks"
)

// Documents from other JSP-IT Business Suite apps (integration contract 1, "Document endpoints"): a contract in
// Contract Reminder or an onboarding in Employee Onboarding makes a document here, such as the insurance certificate
// the contract requires or the newcomer's work permit, with a link back, and later asks how the documents are doing.
//
//	GET  /api/suite/documents/targets   the categories a new document can go to
//	POST /api/suite/documents           makes a document (Idempotency-Key)
//	GET  /api/suite/documents?ids=      the documents' expiry status
//
// The calls carry the person's own bearer token, so the tracker's own rules apply: the roles that add documents on
// its pages may post, and a confidential document is visible only to administrators and its responsible person.
// Errors follow the JSP-IT interoperability standard: {"error": code, "message": translated text}.

// Limits of the document endpoints.
const (
	maxSourceTitle   = 200
	maxStatusIDs     = 50
	maxResponsibleEm = 254
)

// suiteAppNames names the JSP-IT apps by their ids, for the "From <app>" line of a document.
var suiteAppNames = map[string]string{
	"business-calendar":    "Business Calendar",
	"business-checklists":  "Business Checklists",
	"cashflow-planner":     "Cashflow Planner",
	"contract-reminder":    "Contract Reminder",
	"employee-onboarding":  "Employee Onboarding",
	"equipment-checkout":   "Equipment Checkout",
	"handover-log":         "Handover Log",
	"meeting-minutes":      "Meeting Minutes",
	"office-booking":       "Office Booking",
	"price-list-builder":   "Price List Builder",
	"quotation-calculator": "Quotation Calculator",
	"staff-manager":        "JSP-StaffManager",
	"timesheet":            "JSP-Timesheet",
}

// suiteAppName names an app by its id, or gives the id for an app that is not in the list.
func suiteAppName(app string) string {
	if n, ok := suiteAppNames[app]; ok {
		return n
	}
	return app
}

type apiIssue struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

type apiError struct {
	Error   string     `json:"error"`
	Message string     `json:"message"`
	Issues  []apiIssue `json:"issues,omitempty"`
}

// apiFail answers an error of the interoperability standard, with the message in the request's language.
func apiFail(w http.ResponseWriter, l i18n.Localizer, status int, code string, issues ...apiIssue) {
	writeJSON(w, status, apiError{Error: code, Message: l.T("api." + code), Issues: issues})
}

// targetGone answers 404 not_found for a target that does not exist, with a message that says so.
func targetGone(w http.ResponseWriter, l i18n.Localizer) {
	writeJSON(w, http.StatusNotFound, apiError{Error: "not_found", Message: l.T("api.target_not_found")})
}

// suiteAPIUser is suiteUser for the document endpoints, with errors as JSON: 404 not_found without single sign-on,
// 401 unauthorized or invalid_token, 403 forbidden, 503 unavailable.
func (s *Server) suiteAPIUser(w http.ResponseWriter, r *http.Request) (store.User, i18n.Localizer, bool) {
	l := i18n.For(i18n.Pick(r.Header.Get("Accept-Language"), s.cfg.DefaultLang))
	if s.cfg.SSO == nil {
		apiFail(w, l, http.StatusNotFound, "not_found")
		return store.User{}, l, false
	}
	w.Header().Set("Cache-Control", "no-store")
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || strings.TrimSpace(raw) == "" {
		w.Header().Set("WWW-Authenticate", "Bearer")
		apiFail(w, l, http.StatusUnauthorized, "unauthorized")
		return store.User{}, l, false
	}
	claims, err := s.cfg.SSO.VerifyAccessToken(r.Context(), strings.TrimSpace(raw))
	if err != nil {
		if errors.Is(err, sso.ErrUnavailable) {
			apiFail(w, l, http.StatusServiceUnavailable, "unavailable")
			return store.User{}, l, false
		}
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		apiFail(w, l, http.StatusUnauthorized, "invalid_token")
		return store.User{}, l, false
	}
	user, status, key := s.linkIdentity(r, claims)
	if key != "" {
		if status == http.StatusInternalServerError {
			apiFail(w, l, http.StatusInternalServerError, "internal")
			return store.User{}, l, false
		}
		apiFail(w, l, http.StatusForbidden, "forbidden")
		return store.User{}, l, false
	}
	return user, l, true
}

// --- targets ---

type documentTarget struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

type documentTargetsResponse struct {
	Contract int              `json:"contract"`
	App      string           `json:"app"`
	Name     string           `json:"name"`
	Targets  []documentTarget `json:"targets"`
}

// noCategoryTarget is the target of a document without a category.
const noCategoryTarget = "none"

// categoryTarget is the target id of a category.
func categoryTarget(id int64) string { return "category:" + strconv.FormatInt(id, 10) }

// remindersText describes reminder steps: "90, 30, 7 days before expiry".
func remindersText(l i18n.Localizer, days []int) string {
	if len(days) == 0 {
		return l.T("document.no_reminders")
	}
	return l.T("document.reminder_steps", domain.FormatReminderDays(days))
}

// suiteDocumentTargets lists where a new document can go: the categories, by name, and last "No category". A
// person who may not add documents gets an empty list.
func (s *Server) suiteDocumentTargets(w http.ResponseWriter, r *http.Request) {
	user, l, ok := s.suiteAPIUser(w, r)
	if !ok {
		return
	}
	resp := documentTargetsResponse{Contract: 1, App: suiteApp, Name: l.T("app.name"), Targets: []documentTarget{}}
	if auth.CanCreate(user) {
		cats, err := s.store.Categories(r.Context())
		if err != nil {
			s.apiServerError(w, r, l, err)
			return
		}
		for _, c := range cats {
			detail := remindersText(l, c.ReminderDays)
			if d := strings.TrimSpace(c.Description); d != "" {
				detail = d
			}
			resp.Targets = append(resp.Targets, documentTarget{ID: categoryTarget(c.ID), Title: c.Name, Detail: clip(detail, 500)})
		}
		resp.Targets = append(resp.Targets, documentTarget{ID: noCategoryTarget, Title: l.T("document.no_category"),
			Detail: remindersText(l, []int{domain.DefaultWarningDays})})
	}
	writeJSON(w, http.StatusOK, resp)
}

// --- creating a document ---

// suiteDocumentRequest is the body of POST /api/suite/documents. Unknown fields are ignored.
type suiteDocumentRequest struct {
	Target      *string         `json:"target"`
	Title       *string         `json:"title"`
	Identifier  *string         `json:"identifier"`
	Owner       *string         `json:"owner"`
	Issuer      *string         `json:"issuer"`
	IssueDate   *string         `json:"issueDate"`
	ExpiryDate  *string         `json:"expiryDate"`
	Responsible *string         `json:"responsible"`
	Notes       *string         `json:"notes"`
	Source      *suiteDocSource `json:"source"`
}

type suiteDocSource struct {
	App   *string `json:"app"`
	Title *string `json:"title"`
	URL   *string `json:"url"`
}

// suiteDocumentJSON is a document in the answers.
type suiteDocumentJSON struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Category    *string `json:"category"`
	Identifier  string  `json:"identifier"`
	Owner       string  `json:"owner"`
	ExpiryDate  *string `json:"expiryDate"`
	Status      string  `json:"status"`
	RenewedOn   *string `json:"renewedOn"`
	Responsible *string `json:"responsible"`
	URL         string  `json:"url"`
}

type suiteDocumentResponse struct {
	Contract int               `json:"contract"`
	App      string            `json:"app"`
	Document suiteDocumentJSON `json:"document"`
}

type suiteDocumentsResponse struct {
	Contract  int                 `json:"contract"`
	App       string              `json:"app"`
	Documents []suiteDocumentJSON `json:"documents"`
}

// documentJSON is d as the answers give it: its status on today ("archived" for an archived document) and the
// date of its latest renewal.
func (s *Server) documentJSON(d store.Document, renewed domain.Date, today domain.Date) suiteDocumentJSON {
	text := func(v string) *string {
		if v == "" {
			return nil
		}
		return &v
	}
	date := func(v domain.Date) *string {
		if v.IsZero() {
			return nil
		}
		return text(v.String())
	}
	status := string(d.Status(today))
	if d.Archived {
		status = "archived"
	}
	return suiteDocumentJSON{ID: strconv.FormatInt(d.ID, 10), Title: d.Title, Category: text(d.CategoryName),
		Identifier: d.Identifier, Owner: d.Owner, ExpiryDate: date(d.ExpiryDate), Status: status, RenewedOn: date(renewed),
		Responsible: text(strings.ToLower(d.ResponsibleEmail)), URL: s.suiteURL("/documents/" + strconv.FormatInt(d.ID, 10))}
}

// readSuiteDocument checks the body of POST /api/suite/documents like the tracker's own form checks what people
// enter. It returns the document, its source, the target and the problems found.
func readSuiteDocument(l i18n.Localizer, req suiteDocumentRequest) (store.DocumentInput, store.DocumentSource, string, []apiIssue) {
	var issues []apiIssue
	fail := func(path, key string) { issues = append(issues, apiIssue{Path: path, Message: l.T(key)}) }
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return strings.TrimSpace(*p)
	}
	var in store.DocumentInput
	target := str(req.Target)
	if target == "" {
		fail("target", "api.issue_required")
	} else if !suitetasks.IDPattern.MatchString(target) {
		fail("target", "api.issue_target")
	}
	in.Title = str(req.Title)
	switch {
	case in.Title == "":
		fail("title", "api.issue_required")
	case tooLong(in.Title, maxTitle) || hasControl(in.Title, false):
		fail("title", "api.issue_too_long")
	}
	for _, f := range []struct {
		path string
		v    *string
		to   *string
	}{{"identifier", req.Identifier, &in.Identifier}, {"owner", req.Owner, &in.Owner}, {"issuer", req.Issuer, &in.Issuer}} {
		*f.to = str(f.v)
		if tooLong(*f.to, maxShort) || hasControl(*f.to, false) {
			fail(f.path, "api.issue_too_long")
		}
	}
	in.Notes = str(req.Notes)
	if tooLong(in.Notes, maxNotes) || hasControl(in.Notes, true) {
		fail("notes", "api.issue_too_long")
	}
	var err error
	if in.IssueDate, err = domain.ParseDate(str(req.IssueDate)); err != nil {
		fail("issueDate", "api.issue_date")
	}
	if in.ExpiryDate, err = domain.ParseDate(str(req.ExpiryDate)); err != nil {
		fail("expiryDate", "api.issue_date")
	}
	if !in.IssueDate.IsZero() && !in.ExpiryDate.IsZero() && in.IssueDate.After(in.ExpiryDate) {
		fail("expiryDate", "api.issue_expiry_before_issue")
	}
	if r := str(req.Responsible); r != "" && (len(r) > maxResponsibleEm || !reminders.ValidAddress(r)) {
		fail("responsible", "api.issue_email")
	}
	var src store.DocumentSource
	if req.Source != nil {
		src = store.DocumentSource{App: str(req.Source.App), Title: str(req.Source.Title), URL: str(req.Source.URL)}
		if src.App != "" && !suiteAppID.MatchString(src.App) {
			fail("source.app", "api.issue_app")
		}
		if tooLong(src.Title, maxSourceTitle) || hasControl(src.Title, false) {
			fail("source.title", "api.issue_too_long")
		}
		if src.URL != "" && !suitetasks.WebAddress(src.URL) {
			fail("source.url", "api.issue_url")
		}
	}
	return in, src, target, issues
}

// fingerprint is the hash of a request to make a document, for its idempotency key: the same fields with the same
// values give the same fingerprint, whatever their order and spacing in the body.
func fingerprint(req suiteDocumentRequest) string {
	b, _ := json.Marshal(req)
	sum := sha256.Sum256(append([]byte("POST /api/suite/documents\n"), b...))
	return hex.EncodeToString(sum[:])
}

// suiteDocumentCreate makes a document for another app (the roles that add documents on the tracker's pages). The
// responsible person is the active user with the email address in responsible, or else the caller; the answer
// tells who it is. The same Idempotency-Key from the same person gives the document made earlier, as it is now, with
// 200 and Idempotent-Replayed: true; with another body it gives 422.
func (s *Server) suiteDocumentCreate(w http.ResponseWriter, r *http.Request) {
	user, l, ok := s.suiteAPIUser(w, r)
	if !ok {
		return
	}
	if !auth.CanCreate(user) {
		apiFail(w, l, http.StatusForbidden, "forbidden")
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key != "" && !suitetasks.IDPattern.MatchString(key) {
		apiFail(w, l, http.StatusBadRequest, "validation", apiIssue{Path: "Idempotency-Key", Message: l.T("api.issue_key")})
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		apiFail(w, l, http.StatusBadRequest, "invalid_json")
		return
	}
	var raw json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			apiFail(w, l, http.StatusRequestEntityTooLarge, "too_large")
			return
		}
		apiFail(w, l, http.StatusBadRequest, "invalid_json")
		return
	}
	var req suiteDocumentRequest
	if t := bytes.TrimSpace(raw); len(t) == 0 || t[0] != '{' || json.Unmarshal(raw, &req) != nil {
		// Not an object, or fields of the wrong type.
		if len(t) > 0 && t[0] == '{' {
			apiFail(w, l, http.StatusBadRequest, "validation", apiIssue{Path: "", Message: l.T("api.issue_types")})
			return
		}
		apiFail(w, l, http.StatusBadRequest, "invalid_json")
		return
	}
	in, src, target, issues := readSuiteDocument(l, req)
	if len(issues) > 0 {
		apiFail(w, l, http.StatusBadRequest, "validation", issues...)
		return
	}
	ctx := r.Context()
	if target != noCategoryTarget {
		idText, found := strings.CutPrefix(target, "category:")
		id, err := strconv.ParseInt(idText, 10, 64)
		if !found || err != nil || id <= 0 {
			targetGone(w, l)
			return
		}
		if _, err := s.store.CategoryByID(ctx, id); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				targetGone(w, l)
				return
			}
			s.apiServerError(w, r, l, err)
			return
		}
		in.CategoryID = id
	}
	in.ResponsibleID = user.ID
	if email := strings.TrimSpace(deref(req.Responsible)); email != "" {
		u, err := s.store.UserByEmail(ctx, email)
		switch {
		case err == nil && u.Active:
			in.ResponsibleID = u.ID
		case err != nil && !errors.Is(err, store.ErrNotFound):
			s.apiServerError(w, r, l, err)
			return
		}
	}
	id, replayed, err := s.store.CreateSuiteDocument(ctx, in, src, user.ID, key, fingerprint(req))
	if errors.Is(err, store.ErrKeyReused) {
		apiFail(w, l, http.StatusUnprocessableEntity, "idempotency_key_reused")
		return
	}
	if err != nil {
		s.apiServerError(w, r, l, err)
		return
	}
	docs, err := s.store.DocumentsByIDs(ctx, []int64{id}, auth.ViewerOf(user))
	if err != nil {
		s.apiServerError(w, r, l, err)
		return
	}
	if len(docs) == 0 || !auth.CanView(user, docs[0]) {
		// Only a replay can come here: the document was made confidential for someone else since.
		apiFail(w, l, http.StatusNotFound, "not_found")
		return
	}
	renewed, err := s.store.LastRenewals(ctx, []int64{id})
	if err != nil {
		s.apiServerError(w, r, l, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
		w.Header().Set("Idempotent-Replayed", "true")
	} else {
		s.log.Info("document made by another app", "document", id, "app", src.App)
	}
	writeJSON(w, status, suiteDocumentResponse{Contract: 1, App: suiteApp, Document: s.documentJSON(docs[0], renewed[id], s.today())})
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// --- status ---

// suiteDocumentStatus tells how the documents ids are doing (any role): the ones that still exist and that the person
// may see, in the order of ids. ids are 1 to 50 distinct document ids, separated by commas.
func (s *Server) suiteDocumentStatus(w http.ResponseWriter, r *http.Request) {
	user, l, ok := s.suiteAPIUser(w, r)
	if !ok {
		return
	}
	values, present := r.URL.Query()["ids"]
	var ids []int64
	valid := present && len(values) == 1 && strings.TrimSpace(values[0]) != ""
	if valid {
		for _, part := range strings.Split(values[0], ",") {
			part = strings.TrimSpace(part)
			id, err := strconv.ParseInt(part, 10, 64)
			if err != nil || id <= 0 || !suitetasks.IDPattern.MatchString(part) {
				valid = false
				break
			}
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
			if len(ids) > maxStatusIDs {
				break
			}
		}
	}
	if !valid || len(ids) > maxStatusIDs {
		apiFail(w, l, http.StatusBadRequest, "validation", apiIssue{Path: "ids", Message: l.T("api.issue_ids")})
		return
	}
	ctx := r.Context()
	docs, err := s.store.DocumentsByIDs(ctx, ids, auth.ViewerOf(user))
	if err != nil {
		s.apiServerError(w, r, l, err)
		return
	}
	renewed, err := s.store.LastRenewals(ctx, ids)
	if err != nil {
		s.apiServerError(w, r, l, err)
		return
	}
	today := s.today()
	out := suiteDocumentsResponse{Contract: 1, App: suiteApp, Documents: []suiteDocumentJSON{}}
	for _, d := range docs {
		if auth.CanView(user, d) {
			out.Documents = append(out.Documents, s.documentJSON(d, renewed[d.ID], today))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) apiServerError(w http.ResponseWriter, r *http.Request, l i18n.Localizer, err error) {
	s.log.Error("suite document endpoint failed", "path", r.URL.Path, "error", err)
	apiFail(w, l, http.StatusInternalServerError, "internal")
}
