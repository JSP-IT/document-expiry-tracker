package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/auth"
	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/store"
	"github.com/JSP-IT/document-expiry-tracker/internal/suitetasks"
)

// "Send as a task": the renewal of an expiring or expired document goes as a task to another JSP-IT Business
// Suite app (SUITE_TASK_URLS), such as Business Checklists or an onboarding in Employee Onboarding, and the document
// shows the task's status there. The browser talks only to the tracker; the tracker calls the other apps with the
// person's own access token, which never reaches the browser. A task that is done does not renew the document:
// the new expiry date is still recorded in the tracker.

// taskStatusInterval: each task is asked about at most once in this time.
const taskStatusInterval = time.Minute

// taskSendable tells whether a document's renewal can be sent as a task: a current document that is expiring or
// has expired.
func taskSendable(d store.Document, today domain.Date) bool {
	st := d.Status(today)
	return st == domain.StatusExpired || st == domain.StatusExpiring
}

// taskCheckDue tells whether a task's status should be asked about now: it may still change, it is not example
// data, its id can be asked about, and it was not asked about in the last minute.
func taskCheckDue(t store.DocumentTask, now time.Time) bool {
	return !t.Final() && !t.Demo && suitetasks.IDPattern.MatchString(t.TaskID) &&
		(t.CheckedAt.IsZero() || now.Sub(t.CheckedAt) >= taskStatusInterval)
}

// taskKey is the idempotency key of the renewal of a document's expiry date sent to app:
// document-expiry-tracker:renewal:<document id>-<expiry date>-<added>:<app>. After a renewal, the new expiry date gives
// a new key, so the next renewal becomes a new task. <added> comes from the time when the document was added: the
// database gives the number of a deleted newest document to the next one, which must not get the deleted one's task.
// A zero added gives the earlier key without it. A key longer than the contract allows is shortened to a hash.
func taskKey(docID int64, expiry domain.Date, added time.Time, app string) string {
	key := suiteApp + ":renewal:" + strconv.FormatInt(docID, 10) + "-" + strings.ReplaceAll(expiry.String(), "-", "")
	if !added.IsZero() {
		key += "-" + strconv.FormatInt(added.Unix(), 36)
	}
	key += ":" + app
	if len(key) <= 80 {
		return key
	}
	sum := sha256.Sum256([]byte(key))
	return suiteApp + ":renewal:" + hex.EncodeToString(sum[:])[:48]
}

// sendKey is the idempotency key for sending the document's current renewal to app: the one it was sent with before,
// or a new one.
func (s *Server) sendKey(ctx context.Context, d store.Document, app string) (string, error) {
	sent, err := s.store.DocumentTasks(ctx, d.ID)
	if err != nil {
		return "", err
	}
	for _, t := range sent {
		if t.App == app && t.ExpiryDate == d.ExpiryDate && !t.Demo {
			if t.SendKey != "" {
				return t.SendKey, nil
			}
			return taskKey(d.ID, d.ExpiryDate, time.Time{}, app), nil
		}
	}
	return taskKey(d.ID, d.ExpiryDate, d.CreatedAt, app), nil
}

// taskView is a sent task as the document page shows it.
type taskView struct {
	store.DocumentTask
	Link       bool   // TaskURL is an http or https address
	StatusText string // the status in words, or "" before it is known
	StatusTone string // the badge's class
	Current    bool   // the task is for the document's current expiry date
	Sent       string // when and by whom it was sent, in words
}

func (s *Server) taskViews(l i18n.Localizer, d store.Document, tasks []store.DocumentTask) []taskView {
	out := make([]taskView, len(tasks))
	for i, t := range tasks {
		v := taskView{DocumentTask: t, Link: suitetasks.WebAddress(t.TaskURL), Current: t.ExpiryDate.Equal(d.ExpiryDate)}
		switch t.Status {
		case store.TaskOpen:
			v.StatusText, v.StatusTone = l.T("task.status_open"), "status-no-expiry"
		case store.TaskDone:
			v.StatusText, v.StatusTone = l.T("task.status_done"), "status-valid"
			if !t.DoneAt.IsZero() {
				v.StatusText = l.T("task.status_done_on", l.Date(domain.DateOf(t.DoneAt, s.cfg.Location)))
			}
		case store.TaskCancelled:
			v.StatusText, v.StatusTone = l.T("task.status_cancelled"), "status-archived"
		}
		sent := l.Date(domain.DateOf(t.SentAt, s.cfg.Location))
		v.Sent = l.T("task.sent_on", sent)
		if t.SentBy != "" {
			v.Sent = l.T("task.sent_by", sent, t.SentBy)
		}
		out[i] = v
	}
	return out
}

// accessToken returns the person's access token for calls to other suite apps, refreshed when it is about to
// expire. ok is false when the person must sign in again: a password sign-in, a session from before the tracker kept
// tokens (or from before a restart), or a refused refresh.
func (s *Server) accessToken(ctx context.Context, req *request) (string, bool) {
	if s.tokens == nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	token, err := s.tokens.Access(ctx, req.session.TokenHash)
	return token, err == nil
}

// taskDocument loads the document of a "Send as a task" request: 404 when the feature is off or the document is not
// visible, 403 when the person may not change it. A document whose renewal cannot be sent (no longer expiring)
// sends the person back to its page.
func (s *Server) taskDocument(w http.ResponseWriter, r *http.Request, req *request) (store.Document, bool) {
	if s.tasks == nil {
		s.notFound(w, r, req)
		return store.Document{}, false
	}
	d, ok := s.loadDocument(w, r, req)
	if !ok {
		return store.Document{}, false
	}
	if !auth.CanEdit(req.user, d) {
		s.forbidden(w, r, req)
		return store.Document{}, false
	}
	if !taskSendable(d, s.today()) {
		redirect(w, r, "/documents/"+strconv.FormatInt(d.ID, 10))
		return store.Document{}, false
	}
	return d, true
}

// taskSource is one app in the "Send as a task" page.
type taskSource struct {
	App         string
	Name        string
	Targets     []suitetasks.Target
	AlreadySent bool // the renewal of the current expiry date was sent there already
}

type taskPageData struct {
	Doc          store.Document
	Expired      bool
	NextReminder domain.Date
	SignIn       bool   // the person must sign in again
	SignInURL    string // single sign-on, back to this page
	Sources      []taskSource
	Unavailable  []string // names of the apps that did not answer
	Choice       string   // "<app>/<target>"
	Due          string
	DueError     string // message key
	ChoiceError  string // message key
	Failure      string // what went wrong when sending, in words
}

// defaultDue is the suggested due date: the expiry date, or today for a document that has expired already.
func defaultDue(d store.Document, today domain.Date) string {
	if d.ExpiryDate.Before(today) {
		return today.String()
	}
	return d.ExpiryDate.String()
}

func (s *Server) documentTaskPage(w http.ResponseWriter, r *http.Request, req *request) {
	d, ok := s.taskDocument(w, r, req)
	if !ok {
		return
	}
	s.renderTaskPage(w, r, req, d, taskPageData{Due: defaultDue(d, s.today())}, http.StatusOK)
}

// renderTaskPage asks the apps where the task can go and shows the page with data's form and messages.
func (s *Server) renderTaskPage(w http.ResponseWriter, r *http.Request, req *request, d store.Document, data taskPageData, status int) {
	today := s.today()
	data.Doc, data.Expired = d, d.ExpiryDate.Before(today)
	data.NextReminder, _ = domain.NextReminder(d.ExpiryDate, d.ReminderDays, today)
	if data.NextReminder.After(d.ExpiryDate) {
		data.NextReminder = domain.Date{}
	}
	data.SignInURL = "/auth/oidc/login?next=" + url.QueryEscape("/documents/"+strconv.FormatInt(d.ID, 10)+"/task")
	if token, ok := s.accessToken(r.Context(), req); !ok {
		data.SignIn = true
	} else {
		signIn, sources := s.tasks.Targets(r.Context(), token, req.l.Lang)
		data.SignIn = data.SignIn || signIn
		sent, err := s.store.DocumentTasks(r.Context(), d.ID)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		already := map[string]bool{}
		for _, t := range sent {
			if t.ExpiryDate.Equal(d.ExpiryDate) {
				already[t.App] = true
			}
		}
		for _, src := range sources {
			switch {
			case src.State == suitetasks.Unavailable:
				data.Unavailable = append(data.Unavailable, src.Name)
			case src.State == suitetasks.OK && src.App != "" && len(src.Targets) > 0:
				// An app that answers with no targets (the person may not add tasks there) is left out, like one
				// without a role.
				data.Sources = append(data.Sources, taskSource{App: src.App, Name: req.l.App(src.App, src.Name), Targets: src.Targets,
					AlreadySent: already[src.App]})
			}
		}
	}
	p := s.page(r, req, "documents", req.l.T("task.page_title"), data)
	s.render(w, r, status, "document_task", p)
}

func (s *Server) documentTaskSend(w http.ResponseWriter, r *http.Request, req *request) {
	d, ok := s.taskDocument(w, r, req)
	if !ok {
		return
	}
	l := req.l
	today := s.today()
	form := taskPageData{Choice: r.PostFormValue("target"), Due: strings.TrimSpace(r.PostFormValue("due"))}
	app, target, _ := strings.Cut(form.Choice, "/")
	if !suiteAppID.MatchString(app) || !suitetasks.IDPattern.MatchString(target) {
		form.ChoiceError = "task.choose"
	}
	var due *string
	if form.Due != "" {
		switch day, err := domain.ParseDate(form.Due); {
		case err != nil:
			form.DueError = "error.date"
		case day.Before(today):
			form.DueError = "task.due_past"
		default:
			v := day.String()
			due = &v
		}
	}
	if form.ChoiceError != "" || form.DueError != "" {
		s.renderTaskPage(w, r, req, d, form, http.StatusUnprocessableEntity)
		return
	}
	token, ok := s.accessToken(r.Context(), req)
	if !ok {
		form.SignIn = true
		s.renderTaskPage(w, r, req, d, form, http.StatusOK)
		return
	}
	body, err := s.taskRequest(r.Context(), l, d, target, due, today)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	key, err := s.sendKey(r.Context(), d, app)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	state, task := s.tasks.Send(r.Context(), token, l.Lang, app, body, key)
	name := s.tasks.AppName(app, l.Lang)
	switch state {
	case suitetasks.OK:
		err := s.store.SaveDocumentTask(r.Context(), store.DocumentTask{DocumentID: d.ID, ExpiryDate: d.ExpiryDate, App: app,
			AppName: s.tasks.AppName(app, "en"), TaskID: task.ID, TaskURL: task.URL, Title: body.Title, SendKey: key}, req.user.ID)
		if errors.Is(err, store.ErrNotFound) {
			s.notFound(w, r, req)
			return
		}
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		redirect(w, r, "/documents/"+strconv.FormatInt(d.ID, 10)+"?notice=task_sent")
		return
	case suitetasks.SignIn:
		form.SignIn = true
	case suitetasks.Forbidden:
		form.Failure = l.T("task.forbidden", name)
	case suitetasks.NotFound:
		form.Failure, form.Choice = l.T("task.target_gone", name), ""
	default:
		form.Failure = l.T("task.failed", name)
	}
	s.log.Info("a renewal could not be sent as a task", "document", d.ID, "app", app, "state", string(state))
	s.renderTaskPage(w, r, req, d, form, http.StatusOK)
}

// taskRequest is the task of a document's renewal: "Renew <title>", the expiry date and the document's details
// (not those of a confidential document), the responsible person as the assignee and a link back to the document.
func (s *Server) taskRequest(ctx context.Context, l i18n.Localizer, d store.Document, target string, due *string, today domain.Date) (suitetasks.Request, error) {
	lines := []string{l.T("task.detail_expires", l.Date(d.ExpiryDate))}
	if d.ExpiryDate.Before(today) {
		lines[0] = l.T("task.detail_expired", l.Date(d.ExpiryDate))
	}
	if !d.Confidential {
		for _, f := range []struct{ key, value string }{{"field.identifier", d.Identifier}, {"field.owner", d.Owner}, {"field.issuer", d.Issuer}} {
			if v := strings.TrimSpace(f.value); v != "" {
				lines = append(lines, l.T(f.key)+": "+v)
			}
		}
	}
	lines = append(lines, l.T("task.detail_record"))
	var assignee *string
	if d.ResponsibleID > 0 {
		u, err := s.store.UserByID(ctx, d.ResponsibleID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return suitetasks.Request{}, err
		}
		if err == nil && u.Email != "" {
			assignee = &u.Email
		}
	}
	return suitetasks.Request{
		Target:   target,
		Title:    clip(l.T("task.title", strings.TrimSpace(d.Title)), suitetasks.TitleMax),
		Detail:   clip(strings.Join(lines, "\n"), suitetasks.DetailMax),
		Due:      due,
		Assignee: assignee,
		Source: suitetasks.SourceLink{App: suiteApp, Title: clip(strings.TrimSpace(d.Title), suitetasks.SourceTitleMax),
			URL: s.suiteURL("/documents/" + strconv.FormatInt(d.ID, 10))},
	}, nil
}

// documentTaskStatus asks the other apps how the document's tasks are doing and records it; the document page
// asks for it (with htmx) when it shows tasks whose status may still change. An htmx request gets the tasks' part of
// the page back; another goes back to the document.
func (s *Server) documentTaskStatus(w http.ResponseWriter, r *http.Request, req *request) {
	if s.tasks == nil {
		s.notFound(w, r, req)
		return
	}
	d, ok := s.loadDocument(w, r, req)
	if !ok {
		return
	}
	if !auth.CanEdit(req.user, d) {
		s.forbidden(w, r, req)
		return
	}
	if err := s.refreshTaskStatus(r.Context(), req, d); err != nil {
		s.serverError(w, r, err)
		return
	}
	if r.Header.Get("HX-Request") != "true" {
		redirect(w, r, "/documents/"+strconv.FormatInt(d.ID, 10))
		return
	}
	data, err := s.showData(r, req, d)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	// The part comes back without asking again, whatever the other apps answered.
	data.TaskRefresh = false
	s.render(w, r, http.StatusOK, "document", s.page(r, req, "documents", d.Title, data))
}

// refreshTaskStatus asks the apps how the document's tasks are doing (GET /api/suite/tasks?ids=), with the person's
// token, and records it. Only tasks whose status may still change and that were not asked about in the last minute
// are asked about, in batches of 50 per app, the apps in parallel. Whatever the answer, each task waits a minute
// before it is asked about again. A task the app no longer shows keeps what was known. Failures of the other apps
// are not errors.
func (s *Server) refreshTaskStatus(ctx context.Context, req *request, d store.Document) error {
	tasks, err := s.store.DocumentTasks(ctx, d.ID)
	if err != nil {
		return err
	}
	now := s.Now()
	byApp := map[string][]store.DocumentTask{}
	var apps []string
	for _, t := range tasks {
		if !taskCheckDue(t, now) {
			continue
		}
		if _, ok := byApp[t.App]; !ok {
			apps = append(apps, t.App)
		}
		byApp[t.App] = append(byApp[t.App], t)
	}
	if len(apps) == 0 {
		return nil
	}
	token, ok := s.accessToken(ctx, req)
	if !ok {
		return nil
	}
	var mu sync.Mutex
	var firstErr error
	keep := func(err error) {
		mu.Lock()
		defer mu.Unlock()
		if firstErr == nil {
			firstErr = err
		}
	}
	var wg sync.WaitGroup
	for _, app := range apps {
		wg.Go(func() {
			list := byApp[app]
			for start := 0; start < len(list); start += suitetasks.StatusBatch {
				batch := list[start:min(start+suitetasks.StatusBatch, len(list))]
				seen := map[string]bool{}
				var ids []string
				for _, t := range batch {
					if !seen[t.TaskID] {
						seen[t.TaskID] = true
						ids = append(ids, t.TaskID)
					}
				}
				state, statuses := s.tasks.Statuses(ctx, token, req.l.Lang, app, ids)
				at := s.Now()
				for _, t := range batch {
					if err := s.store.SetDocumentTaskChecked(ctx, t, at); err != nil {
						keep(err)
						return
					}
				}
				if state != suitetasks.OK {
					s.log.Info("task status not available", "app", app, "state", string(state))
					continue
				}
				for _, t := range batch {
					st, ok := statuses[t.TaskID]
					if !ok {
						continue
					}
					if _, err := s.store.SetDocumentTaskStatus(ctx, t, st.Status, st.DoneAt); err != nil {
						keep(err)
						return
					}
				}
			}
		})
	}
	wg.Wait()
	return firstErr
}
