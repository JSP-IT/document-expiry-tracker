package web

import (
	"bytes"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"reflect"
	"strings"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/auth"
	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

var funcs = template.FuncMap{
	"statusClass":  statusClass,
	"reminderDays": domain.FormatReminderDays,
	"add":          func(a, b int) int { return a + b },
	"badge": func(l i18n.Localizer, st domain.Status) badge {
		return badge{Class: statusClass(st), Text: l.Status(st)}
	},
	"languages": func() []string { return i18n.Languages },
	// inherited reports whether a document setting is taken from its category (nil), as opposed to its own
	// setting, which may be an empty list.
	"inherited": func(v any) bool {
		rv := reflect.ValueOf(v)
		return !rv.IsValid() || ((rv.Kind() == reflect.Slice || rv.Kind() == reflect.Pointer) && rv.IsNil())
	},
	"err":  func(errs map[string]string, field string) string { return errs[field] },
	"docs": func(p Page, docs []store.Document) docRows { return docRows{P: p, Docs: docs} },
}

func statusClass(s domain.Status) string {
	if s == "" {
		return "status-archived"
	}
	return "status-" + strings.ReplaceAll(string(s), "_", "-")
}

// badge is a status label.
type badge struct{ Class, Text string }

// docRows passes a document list and the page to the shared table partial.
type docRows struct {
	P    Page
	Docs []store.Document
}

// parseTemplates parses each page together with the layout and the shared partials.
func parseTemplates() (map[string]*template.Template, error) {
	names, err := fs.Glob(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	pages := map[string]*template.Template{}
	for _, name := range names {
		base := path.Base(name)
		if base == "layout.html" || base == "partials.html" {
			continue
		}
		t, err := template.New(base).Funcs(funcs).ParseFS(templateFS, "templates/layout.html", "templates/partials.html", name)
		if err != nil {
			return nil, err
		}
		pages[strings.TrimSuffix(base, ".html")] = t
	}
	return pages, nil
}

// Page is the data every template gets.
type Page struct {
	L       i18n.Localizer
	User    store.User
	CSRF    string
	Title   string
	Nav     string
	Notice  string
	Error   string
	OrgName string
	Today   domain.Date
	Version string
	Loc     *time.Location
	Data    any
	Auth    authInfo
	// CanReload: the page is the answer to a GET, so its script may load it again to follow the suite's language.
	CanReload bool
}

// CanCreate and the other Can methods tell the templates which actions to offer.
func (p Page) CanCreate() bool                 { return auth.CanCreate(p.User) }
func (p Page) CanManageCategories() bool       { return auth.CanManageCategories(p.User) }
func (p Page) CanManageUsers() bool            { return auth.CanManageUsers(p.User) }
func (p Page) CanEdit(d store.Document) bool   { return auth.CanEdit(p.User, d) }
func (p Page) CanDelete(d store.Document) bool { return auth.CanDelete(p.User, d) }
func (p Page) SignedIn() bool                  { return p.User.ID != 0 }

func (s *Server) page(r *http.Request, req *request, nav, title string, data any) Page {
	p := Page{Nav: nav, Title: title, Data: data, Today: s.today(), Version: s.cfg.Version, Loc: s.cfg.Location,
		OrgName: s.store.Setting(r.Context(), "org_name", ""), Auth: s.authInfo(),
		CanReload: r.Method == http.MethodGet}
	if req != nil {
		p.L, p.User, p.CSRF = req.l, req.user, req.session.CSRFToken
	} else {
		p.L = i18n.For(s.anonymousLang(r))
	}
	switch r.URL.Query().Get("notice") {
	case "":
	default:
		key := "notice." + r.URL.Query().Get("notice")
		if _, ok := i18n.Keys("en")[key]; ok {
			p.Notice = p.L.T(key)
		}
	}
	return p
}

func (s *Server) anonymousLang(r *http.Request) string {
	if c, err := r.Cookie("lang"); err == nil && i18n.Supported(c.Value) {
		return c.Value
	}
	return i18n.Pick(r.Header.Get("Accept-Language"), s.cfg.DefaultLang)
}

// render writes a page, or only its "content" block (or the named block) for htmx requests that target part of
// the page.
func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, name string, p Page) {
	t, ok := s.pages[name]
	if !ok {
		s.log.Error("unknown template", "name", name)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	block := "layout"
	if part := r.Header.Get("HX-Target"); r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Boosted") != "true" && part != "" {
		if t.Lookup(part) != nil {
			block = part
		}
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, block, p); err != nil {
		s.log.Error("template failed", "name", name, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Add("Vary", "HX-Request, HX-Target")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request, req *request) {
	s.render(w, r, http.StatusNotFound, "error", s.page(r, req, "", req.l.T("error.notfound.title"), req.l.T("error.notfound")))
}

func (s *Server) forbidden(w http.ResponseWriter, r *http.Request, req *request) {
	s.render(w, r, http.StatusForbidden, "error", s.page(r, req, "", req.l.T("error.forbidden.title"), req.l.T("error.forbidden")))
}

func (s *Server) serverError(w http.ResponseWriter, r *http.Request, err error) {
	s.log.Error("request failed", "path", r.URL.Path, "error", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

// redirect sends the browser to target after a POST; htmx follows it as a full navigation.
func redirect(w http.ResponseWriter, r *http.Request, target string) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", target)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}
