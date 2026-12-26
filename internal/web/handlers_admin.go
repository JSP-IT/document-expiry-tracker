package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/auth"
	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/reminders"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
)

// --- categories ---

type categoryForm struct {
	ID            int64
	Name          string
	Description   string
	ReminderDays  string
	RenewalMonths string
	Documents     int
	Errors        map[string]string
}

func (f *categoryForm) validate() (store.Category, bool) {
	f.Errors = map[string]string{}
	c := store.Category{ID: f.ID, Name: f.Name, Description: f.Description}
	switch {
	case f.Name == "":
		f.Errors["name"] = "error.required"
	case tooLong(f.Name, 100) || hasControl(f.Name, false):
		f.Errors["name"] = "error.too_long"
	}
	if tooLong(f.Description, 500) || hasControl(f.Description, true) {
		f.Errors["description"] = "error.too_long"
	}
	days, err := domain.ParseReminderDays(f.ReminderDays)
	if err != nil {
		f.Errors["reminder_days"] = "error.reminder_days"
	}
	c.ReminderDays = days
	if f.RenewalMonths != "" {
		n, err := strconv.Atoi(f.RenewalMonths)
		if err != nil || n < 0 || n > domain.MaxRenewalMonths {
			f.Errors["renewal_months"] = "error.renewal_months"
		}
		c.RenewalMonths = n
	}
	return c, len(f.Errors) == 0
}

func readCategoryForm(r *http.Request) categoryForm {
	return categoryForm{Name: strings.TrimSpace(r.PostFormValue("name")), Description: strings.TrimSpace(r.PostFormValue("description")),
		ReminderDays: strings.TrimSpace(r.PostFormValue("reminder_days")), RenewalMonths: strings.TrimSpace(r.PostFormValue("renewal_months"))}
}

func (s *Server) categoryList(w http.ResponseWriter, r *http.Request, req *request) {
	cats, err := s.store.Categories(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "categories", s.page(r, req, "categories", req.l.T("nav.categories"), cats))
}

func (s *Server) categoryNew(w http.ResponseWriter, r *http.Request, req *request) {
	if !auth.CanManageCategories(req.user) {
		s.forbidden(w, r, req)
		return
	}
	f := categoryForm{ReminderDays: domain.FormatReminderDays([]int{domain.DefaultWarningDays})}
	s.render(w, r, http.StatusOK, "category_form", s.page(r, req, "categories", req.l.T("category.new"), f))
}

func (s *Server) categoryCreate(w http.ResponseWriter, r *http.Request, req *request) {
	if !auth.CanManageCategories(req.user) {
		s.forbidden(w, r, req)
		return
	}
	s.saveCategory(w, r, req, readCategoryForm(r), req.l.T("category.new"))
}

func (s *Server) loadCategory(w http.ResponseWriter, r *http.Request, req *request) (store.Category, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.notFound(w, r, req)
		return store.Category{}, false
	}
	c, err := s.store.CategoryByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r, req)
		return c, false
	}
	if err != nil {
		s.serverError(w, r, err)
		return c, false
	}
	return c, true
}

func (s *Server) categoryEdit(w http.ResponseWriter, r *http.Request, req *request) {
	if !auth.CanManageCategories(req.user) {
		s.forbidden(w, r, req)
		return
	}
	c, ok := s.loadCategory(w, r, req)
	if !ok {
		return
	}
	f := categoryForm{ID: c.ID, Name: c.Name, Description: c.Description, ReminderDays: domain.FormatReminderDays(c.ReminderDays)}
	if c.RenewalMonths > 0 {
		f.RenewalMonths = strconv.Itoa(c.RenewalMonths)
	}
	s.render(w, r, http.StatusOK, "category_form", s.page(r, req, "categories", req.l.T("category.edit"), f))
}

func (s *Server) categoryUpdate(w http.ResponseWriter, r *http.Request, req *request) {
	if !auth.CanManageCategories(req.user) {
		s.forbidden(w, r, req)
		return
	}
	c, ok := s.loadCategory(w, r, req)
	if !ok {
		return
	}
	f := readCategoryForm(r)
	f.ID = c.ID
	s.saveCategory(w, r, req, f, req.l.T("category.edit"))
}

func (s *Server) saveCategory(w http.ResponseWriter, r *http.Request, req *request, f categoryForm, title string) {
	c, ok := f.validate()
	if ok {
		_, err := s.store.SaveCategory(r.Context(), c)
		switch {
		case errors.Is(err, store.ErrCategoryTaken):
			f.Errors["name"] = "error.category_taken"
		case err != nil:
			s.serverError(w, r, err)
			return
		default:
			redirect(w, r, "/categories?notice=saved")
			return
		}
	}
	p := s.page(r, req, "categories", title, f)
	p.Error = req.l.T("error.form")
	s.render(w, r, http.StatusUnprocessableEntity, "category_form", p)
}

func (s *Server) categoryDelete(w http.ResponseWriter, r *http.Request, req *request) {
	if !auth.CanManageCategories(req.user) {
		s.forbidden(w, r, req)
		return
	}
	c, ok := s.loadCategory(w, r, req)
	if !ok {
		return
	}
	if err := s.store.DeleteCategory(r.Context(), c.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	redirect(w, r, "/categories?notice=deleted")
}

// --- users ---

type userForm struct {
	ID       int64
	Email    string
	Name     string
	Role     string
	Language string
	Active   bool
	Self     bool
	Roles    []store.Role
	// SSOUser and HasPassword describe an existing user: linked to single sign-on, able to use a password.
	SSOUser     bool
	HasPassword bool
	Languages   []string
	Errors      map[string]string
}

func readUserForm(r *http.Request) userForm {
	return userForm{Email: strings.TrimSpace(r.PostFormValue("email")), Name: strings.TrimSpace(r.PostFormValue("name")),
		Role: r.PostFormValue("role"), Language: r.PostFormValue("language"), Active: r.PostFormValue("active") == "on",
		Roles: store.Roles, Languages: i18n.Languages}
}

func (f *userForm) validate() store.User {
	f.Errors = map[string]string{}
	switch {
	case f.Name == "":
		f.Errors["name"] = "error.required"
	case tooLong(f.Name, 100) || hasControl(f.Name, false):
		f.Errors["name"] = "error.too_long"
	}
	switch {
	case f.Email == "":
		f.Errors["email"] = "error.required"
	case len(f.Email) > 254 || !reminders.ValidAddress(f.Email):
		f.Errors["email"] = "error.email"
	}
	if !store.Role(f.Role).Valid() {
		f.Errors["role"] = "error.invalid"
	}
	if !i18n.Supported(f.Language) {
		f.Errors["language"] = "error.invalid"
	}
	return store.User{ID: f.ID, Email: f.Email, Name: f.Name, Role: store.Role(f.Role), Language: f.Language, Active: f.Active}
}

type userListData struct {
	Users []store.User
	Loc   *time.Location
}

func (s *Server) userList(w http.ResponseWriter, r *http.Request, req *request) {
	if !auth.CanManageUsers(req.user) {
		s.forbidden(w, r, req)
		return
	}
	users, err := s.store.Users(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "users", s.page(r, req, "users", req.l.T("nav.users"), userListData{Users: users, Loc: s.cfg.Location}))
}

func (s *Server) userNew(w http.ResponseWriter, r *http.Request, req *request) {
	if !auth.CanManageUsers(req.user) {
		s.forbidden(w, r, req)
		return
	}
	// With single sign-on only, people and their passwords are managed at the provider.
	if !s.localLogin() {
		s.notFound(w, r, req)
		return
	}
	f := userForm{Role: string(store.RoleEditor), Language: req.user.Language, Active: true, Roles: store.Roles, Languages: i18n.Languages}
	s.render(w, r, http.StatusOK, "user_form", s.page(r, req, "users", req.l.T("user.new"), f))
}

func (s *Server) userCreate(w http.ResponseWriter, r *http.Request, req *request) {
	if !auth.CanManageUsers(req.user) {
		s.forbidden(w, r, req)
		return
	}
	// With single sign-on only, people and their passwords are managed at the provider.
	if !s.localLogin() {
		s.notFound(w, r, req)
		return
	}
	f := readUserForm(r)
	f.Active = true
	u := f.validate()
	password := r.PostFormValue("password")
	if err := auth.ValidatePassword(password); err != nil {
		f.Errors["password"] = passwordErrorKey(err)
	}
	if len(f.Errors) == 0 {
		hash, err := auth.HashPassword(password)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		u.PasswordHash = hash
		_, err = s.store.CreateUser(r.Context(), u)
		switch {
		case errors.Is(err, store.ErrEmailTaken):
			f.Errors["email"] = "error.email_taken"
		case err != nil:
			s.serverError(w, r, err)
			return
		default:
			redirect(w, r, "/users?notice=user_created")
			return
		}
	}
	p := s.page(r, req, "users", req.l.T("user.new"), f)
	p.Error = req.l.T("error.form")
	s.render(w, r, http.StatusUnprocessableEntity, "user_form", p)
}

func (s *Server) loadUser(w http.ResponseWriter, r *http.Request, req *request) (store.User, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.notFound(w, r, req)
		return store.User{}, false
	}
	u, err := s.store.UserByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r, req)
		return u, false
	}
	if err != nil {
		s.serverError(w, r, err)
		return u, false
	}
	return u, true
}

func (s *Server) userEdit(w http.ResponseWriter, r *http.Request, req *request) {
	if !auth.CanManageUsers(req.user) {
		s.forbidden(w, r, req)
		return
	}
	u, ok := s.loadUser(w, r, req)
	if !ok {
		return
	}
	f := userForm{ID: u.ID, Email: u.Email, Name: u.Name, Role: string(u.Role), Language: u.Language, Active: u.Active,
		Self: u.ID == req.user.ID, Roles: store.Roles, Languages: i18n.Languages, SSOUser: u.SingleSignOn(), HasPassword: u.HasPassword()}
	s.render(w, r, http.StatusOK, "user_form", s.page(r, req, "users", req.l.T("user.edit"), f))
}

func (s *Server) userUpdate(w http.ResponseWriter, r *http.Request, req *request) {
	if !auth.CanManageUsers(req.user) {
		s.forbidden(w, r, req)
		return
	}
	old, ok := s.loadUser(w, r, req)
	if !ok {
		return
	}
	f := readUserForm(r)
	f.ID, f.Self, f.SSOUser, f.HasPassword = old.ID, old.ID == req.user.ID, old.SingleSignOn(), old.HasPassword()
	u := f.validate()
	if len(f.Errors) == 0 {
		err := s.store.UpdateUser(r.Context(), u)
		switch {
		case errors.Is(err, store.ErrEmailTaken):
			f.Errors["email"] = "error.email_taken"
		case errors.Is(err, store.ErrLastAdmin):
			f.Errors["role"] = "error.last_admin"
		case err != nil:
			s.serverError(w, r, err)
			return
		default:
			if f.Self && u.Language != old.Language {
				s.tellSuiteLanguage(r, req, u.Language)
			}
			redirect(w, r, "/users?notice=saved")
			return
		}
	}
	p := s.page(r, req, "users", req.l.T("user.edit"), f)
	p.Error = req.l.T("error.form")
	s.render(w, r, http.StatusUnprocessableEntity, "user_form", p)
}

// userPassword sets a new password for a user and signs them out everywhere (except this browser, when
// administrators change their own).
func (s *Server) userPassword(w http.ResponseWriter, r *http.Request, req *request) {
	if !auth.CanManageUsers(req.user) {
		s.forbidden(w, r, req)
		return
	}
	// With single sign-on only, people and their passwords are managed at the provider.
	if !s.localLogin() {
		s.notFound(w, r, req)
		return
	}
	u, ok := s.loadUser(w, r, req)
	if !ok {
		return
	}
	password := r.PostFormValue("password")
	if err := auth.ValidatePassword(password); err != nil {
		f := userForm{ID: u.ID, Email: u.Email, Name: u.Name, Role: string(u.Role), Language: u.Language, Active: u.Active,
			Self: u.ID == req.user.ID, Roles: store.Roles, Languages: i18n.Languages, Errors: map[string]string{"password": passwordErrorKey(err)}}
		p := s.page(r, req, "users", req.l.T("user.edit"), f)
		p.Error = req.l.T("error.form")
		s.render(w, r, http.StatusUnprocessableEntity, "user_form", p)
		return
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	keep := ""
	if u.ID == req.user.ID {
		keep = req.session.TokenHash
	}
	if err := s.store.SetPassword(r.Context(), u.ID, hash, keep); err != nil {
		s.serverError(w, r, err)
		return
	}
	redirect(w, r, "/users?notice=password_set")
}

// --- settings ---

type settingsData struct {
	OrgName     string
	SMTP        *reminders.SMTPConfig // nil when email is off
	BaseURL     string
	Timezone    string
	DefaultLang string
	Version     string
	Errors      map[string]string
}

func (s *Server) settingsData(ctx context.Context) settingsData {
	d := settingsData{OrgName: s.store.Setting(ctx, "org_name", ""), BaseURL: s.cfg.BaseURL, Timezone: s.cfg.Location.String(),
		DefaultLang: s.cfg.DefaultLang, Version: s.cfg.Version, Errors: map[string]string{}}
	if m, ok := s.mailer.(*reminders.SMTPMailer); ok {
		c := m.Config
		c.Password = ""
		d.SMTP = &c
	}
	return d
}

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request, req *request) {
	if !auth.CanManageUsers(req.user) {
		s.forbidden(w, r, req)
		return
	}
	s.render(w, r, http.StatusOK, "settings", s.page(r, req, "settings", req.l.T("nav.settings"), s.settingsData(r.Context())))
}

func (s *Server) settingsSave(w http.ResponseWriter, r *http.Request, req *request) {
	if !auth.CanManageUsers(req.user) {
		s.forbidden(w, r, req)
		return
	}
	name := strings.TrimSpace(r.PostFormValue("org_name"))
	if tooLong(name, 100) || hasControl(name, false) {
		d := s.settingsData(r.Context())
		d.OrgName = name
		d.Errors["org_name"] = "error.too_long"
		p := s.page(r, req, "settings", req.l.T("nav.settings"), d)
		p.Error = req.l.T("error.form")
		s.render(w, r, http.StatusUnprocessableEntity, "settings", p)
		return
	}
	if err := s.store.SetSetting(r.Context(), "org_name", name); err != nil {
		s.serverError(w, r, err)
		return
	}
	redirect(w, r, "/settings?notice=saved")
}

// emailOff tells why there is no email.
func (s *Server) emailOff(req *request) string {
	if s.cfg.Out.Isolated() {
		return req.l.T("isolated.email")
	}
	return req.l.T("settings.email_off")
}

// settingsTestEmail sends a test email to the signed-in administrator.
func (s *Server) settingsTestEmail(w http.ResponseWriter, r *http.Request, req *request) {
	if !auth.CanManageUsers(req.user) {
		s.forbidden(w, r, req)
		return
	}
	p := s.page(r, req, "settings", req.l.T("nav.settings"), s.settingsData(r.Context()))
	if s.mailer == nil {
		p.Error = s.emailOff(req)
		s.render(w, r, http.StatusConflict, "settings", p)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	msg := reminders.Message{To: req.user.Email, Subject: req.l.T("settings.test_subject"), Text: req.l.T("settings.test_body")}
	if err := s.mailer.Send(ctx, msg); err != nil {
		s.log.Warn("test email failed", "error", err)
		p.Error = req.l.T("settings.test_failed", err.Error())
		s.render(w, r, http.StatusBadGateway, "settings", p)
		return
	}
	p.Notice = req.l.T("settings.test_sent", req.user.Email)
	s.render(w, r, http.StatusOK, "settings", p)
}

// settingsRunReminders sends the reminders that are due now instead of waiting for the next scheduled run.
func (s *Server) settingsRunReminders(w http.ResponseWriter, r *http.Request, req *request) {
	if !auth.CanManageUsers(req.user) {
		s.forbidden(w, r, req)
		return
	}
	p := s.page(r, req, "settings", req.l.T("nav.settings"), s.settingsData(r.Context()))
	if s.scheduler == nil || s.mailer == nil {
		p.Error = s.emailOff(req)
		s.render(w, r, http.StatusConflict, "settings", p)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	res, err := s.scheduler.Run(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	p.Notice = req.l.T("settings.run_result", res.Sent, res.Items, res.Failed)
	s.render(w, r, http.StatusOK, "settings", p)
}
