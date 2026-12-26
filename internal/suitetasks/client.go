// Package suitetasks sends document renewals as tasks to other JSP-IT Business Suite apps, such as Business
// Checklists and Employee Onboarding (SUITE_TASK_URLS), and asks them how the tasks are doing: their targets
// (GET /api/suite/tasks/targets), a new task (POST /api/suite/tasks) and the tasks' status (GET
// /api/suite/tasks?ids=). The calls go from the tracker's server with the person's own access token (integration
// contract, "Calls between apps" and "Task endpoints"). Answers from the other apps are untrusted: their shape is
// checked, text is only ever shown escaped, and only http and https addresses are linked.
package suitetasks

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/JSP-IT/document-expiry-tracker/internal/i18n"
	"github.com/JSP-IT/document-expiry-tracker/internal/outbound"
)

// State tells how another app answered: OK; SignIn when the person must sign in again (no token, a refused
// refresh or 401); Forbidden when the person has no role there (403); Unsupported when that app's version does not
// have the endpoint (404, 405); Unavailable for anything else: a network error, a timeout or an answer of the wrong
// shape. Sending also gives NotFound (the target is gone there) and UnknownApp (no configured address answers as
// the app).
type State string

// The states of a call.
const (
	OK          State = "ok"
	SignIn      State = "sign_in"
	Forbidden   State = "forbidden"
	Unsupported State = "unsupported"
	Unavailable State = "unavailable"
	NotFound    State = "not_found"
	UnknownApp  State = "unknown_app"
)

// Limits of the contract and of the answers.
const (
	TitleMax       = 160 // a task's title
	DetailMax      = 2000
	SourceTitleMax = 200
	maxTargets     = 100
	maxNameLen     = 100
	maxTargetTitle = 300
	maxTargetInfo  = 500
	maxTaskID      = 200
	maxURL         = 500
	maxAnswer      = 1 << 20
	// StatusBatch is the most task ids asked about in one status request.
	StatusBatch = 50
)

var (
	appIDPattern = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
	// IDPattern is the form of target ids, task ids that can be asked about and idempotency keys.
	IDPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,80}$`)
)

// Target is a place in another app where a task can go.
type Target struct {
	ID     string
	Title  string
	Detail string
}

// Source is one configured app in the "Send as a task" page. App is "" when the app did not tell its id.
type Source struct {
	App     string
	Name    string
	State   State
	Targets []Target
}

// Task is a task that another app created.
type Task struct {
	ID  string
	URL string // an http or https address, or ""
}

// Status is how a task is doing in its app.
type Status struct {
	Status string    // "open", "done" or "cancelled"
	DoneAt time.Time // when it was done, in UTC; zero unless done (or when the app did not tell)
}

// Request is the body of POST /api/suite/tasks.
type Request struct {
	Target   string     `json:"target"`
	Title    string     `json:"title"`
	Detail   string     `json:"detail"`
	Due      *string    `json:"due"`
	Assignee *string    `json:"assignee"`
	Source   SourceLink `json:"source"`
}

// SourceLink tells the other app where the task comes from.
type SourceLink struct {
	App   string `json:"app"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

// Client calls the apps at URLs (their internal base addresses, without a trailing slash).
type Client struct {
	URLs    []string
	Out     outbound.Gate // every call goes through it
	Timeout time.Duration // per call; 5 seconds when zero

	mu      sync.Mutex
	appURLs map[string]string // which configured URL answered as which app
	names   map[string]string // the apps' names from their targets answers
}

func (c *Client) client() *http.Client {
	// Redirects are not followed: the token goes only to the configured addresses.
	return c.Out.Direct()
}

func (c *Client) timeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return 5 * time.Second
}

// result is the answer of one call.
type result struct {
	state  State
	status int // the HTTP status, 0 without an answer
	body   []byte
}

// call calls another app with the person's access token. It never fails: the state tells what happened.
func (c *Client) call(ctx context.Context, method, target, token, lang string, body any, headers map[string]string) result {
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return result{state: Unavailable}
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return result{state: Unavailable}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept-Language", lang)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return result{state: Unavailable}
	}
	defer resp.Body.Close()
	status := resp.StatusCode
	if status < 200 || status > 299 {
		io.Copy(io.Discard, io.LimitReader(resp.Body, maxAnswer))
		switch status {
		case http.StatusUnauthorized:
			return result{state: SignIn, status: status}
		case http.StatusForbidden:
			return result{state: Forbidden, status: status}
		case http.StatusNotFound, http.StatusMethodNotAllowed:
			return result{state: Unsupported, status: status}
		}
		return result{state: Unavailable, status: status}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil || len(b) > maxAnswer || !json.Valid(b) {
		return result{state: Unavailable, status: status}
	}
	return result{state: OK, status: status, body: b}
}

// Targets asks every configured app, in parallel, where the person can send a task. signIn tells that the person
// must sign in again (an app did not accept the token); such apps are left out. One app failing hides no other.
func (c *Client) Targets(ctx context.Context, token, lang string) (signIn bool, sources []Source) {
	type answer struct {
		source Source
		signIn bool
	}
	answers := make([]answer, len(c.URLs))
	var wg sync.WaitGroup
	for i, base := range c.URLs {
		wg.Go(func() {
			fallback := Source{Name: NameForURL(base, lang), Targets: []Target{}}
			res := c.call(ctx, http.MethodGet, base+"/api/suite/tasks/targets", token, lang, nil, nil)
			switch {
			case res.state == SignIn:
				answers[i] = answer{signIn: true}
				return
			case res.state != OK:
				fallback.State = res.state
				answers[i] = answer{source: fallback}
				return
			}
			app, name, targets, ok := parseTargets(res.body)
			if !ok {
				fallback.State = Unavailable
				answers[i] = answer{source: fallback}
				return
			}
			c.mu.Lock()
			// The first URL that answers as an app is that app; another URL that claims to be it is left out.
			if known, ok := c.appURLs[app]; ok && known != base {
				c.mu.Unlock()
				fallback.State = Unsupported
				answers[i] = answer{source: fallback}
				return
			}
			if c.appURLs == nil {
				c.appURLs, c.names = map[string]string{}, map[string]string{}
			}
			c.appURLs[app], c.names[app] = base, name
			c.mu.Unlock()
			answers[i] = answer{source: Source{App: app, Name: name, State: OK, Targets: targets}}
		})
	}
	wg.Wait()
	for _, a := range answers {
		if a.signIn {
			signIn = true
			continue
		}
		sources = append(sources, a.source)
	}
	return signIn, sources
}

// base returns the address of app, learned from the targets answers; it asks the apps first when it is not known.
func (c *Client) base(ctx context.Context, token, lang, app string) (string, bool) {
	c.mu.Lock()
	base, ok := c.appURLs[app]
	c.mu.Unlock()
	if ok {
		return base, true
	}
	c.Targets(ctx, token, lang)
	c.mu.Lock()
	defer c.mu.Unlock()
	base, ok = c.appURLs[app]
	return base, ok
}

// AppName returns the name of app in lang: the name the suite has for its id, or for another app the name it gave in its
// targets answer.
func (c *Client) AppName(app, lang string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return i18n.For(lang).App(app, c.names[app])
}

// Send creates a task in app with the idempotency key key: the same key from the same person gives the task
// created earlier.
func (c *Client) Send(ctx context.Context, token, lang, app string, req Request, key string) (State, Task) {
	base, ok := c.base(ctx, token, lang, app)
	if !ok {
		return UnknownApp, Task{}
	}
	res := c.call(ctx, http.MethodPost, base+"/api/suite/tasks", token, lang, req, map[string]string{"Idempotency-Key": key})
	// For a task, 404 means that the target is gone: the targets answer showed that the endpoint is there.
	if res.status == http.StatusNotFound {
		return NotFound, Task{}
	}
	if res.state != OK {
		return res.state, Task{}
	}
	task, ok := parseTask(res.body, app)
	if !ok {
		return Unavailable, Task{}
	}
	return OK, task
}

// Statuses asks app how the tasks ids are doing (at most StatusBatch of them, each matching IDPattern). The map has
// the tasks the app told about; a task it left out (deleted, or one the person may not see) is not in it.
func (c *Client) Statuses(ctx context.Context, token, lang, app string, ids []string) (State, map[string]Status) {
	base, ok := c.base(ctx, token, lang, app)
	if !ok {
		return UnknownApp, nil
	}
	q := url.Values{"ids": {strings.Join(ids, ",")}}
	res := c.call(ctx, http.MethodGet, base+"/api/suite/tasks?"+q.Encode(), token, lang, nil, nil)
	if res.state != OK {
		return res.state, nil
	}
	tasks, ok := parseStatuses(res.body, app)
	if !ok {
		return Unavailable, nil
	}
	return OK, tasks
}

// --- reading the answers ---

func fields(b []byte) (map[string]json.RawMessage, bool) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil || m == nil {
		return nil, false
	}
	return m, true
}

// contractOne tells whether the answer is of contract 1 (the JSON number 1, not a string).
func contractOne(m map[string]json.RawMessage) bool {
	raw := bytes.TrimSpace(m["contract"])
	if len(raw) == 0 || raw[0] == '"' {
		return false
	}
	var n json.Number
	if err := json.Unmarshal(raw, &n); err != nil {
		return false
	}
	i, err := strconv.ParseInt(n.String(), 10, 64)
	return err == nil && i == 1
}

func str(raw json.RawMessage) (string, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '"' {
		return "", false
	}
	var s string
	return s, json.Unmarshal(raw, &s) == nil
}

// plain returns s trimmed when it is at most max characters without control characters other than tab and line
// breaks.
func plain(s string, max int) (string, bool) {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > max {
		return "", false
	}
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' {
			return "", false
		}
	}
	return strings.TrimSpace(s), true
}

// WebAddress tells whether s is an absolute http or https address of at most 500 characters with a host and
// without credentials.
func WebAddress(s string) bool {
	if len(s) > maxURL {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return scheme == "http" || scheme == "https"
}

// parseTargets reads a targets answer; ok is false when its shape is wrong. Targets of a wrong shape are left out.
func parseTargets(b []byte) (app, name string, targets []Target, ok bool) {
	m, ok := fields(b)
	if !ok || !contractOne(m) {
		return "", "", nil, false
	}
	app, ok = str(m["app"])
	if !ok || !appIDPattern.MatchString(app) {
		return "", "", nil, false
	}
	var list []json.RawMessage
	if err := json.Unmarshal(m["targets"], &list); err != nil || list == nil {
		return "", "", nil, false
	}
	name = i18n.For("en").App(app, "")
	if s, ok := str(m["name"]); ok {
		if n, ok := plain(s, maxNameLen); ok && n != "" {
			name = n
		}
	}
	targets = []Target{}
	seen := map[string]bool{}
	for _, raw := range list[:min(len(list), maxTargets)] {
		t, ok := fields(raw)
		if !ok {
			continue
		}
		id, ok := str(t["id"])
		if !ok || !IDPattern.MatchString(id) || seen[id] {
			continue
		}
		s, _ := str(t["title"])
		title, ok := plain(s, maxTargetTitle)
		if !ok || title == "" {
			continue
		}
		detail := ""
		if raw := bytes.TrimSpace(t["detail"]); len(raw) > 0 && string(raw) != "null" {
			s, ok := str(raw)
			if !ok {
				continue
			}
			if detail, ok = plain(s, maxTargetInfo); !ok {
				continue
			}
		}
		seen[id] = true
		targets = append(targets, Target{ID: id, Title: title, Detail: detail})
	}
	return app, name, targets, true
}

// parseTask reads the created task of a task answer; ok is false when its shape is wrong. An address that is not
// http or https is dropped.
func parseTask(b []byte, app string) (Task, bool) {
	m, ok := fields(b)
	if !ok || !contractOne(m) {
		return Task{}, false
	}
	if a, ok := str(m["app"]); !ok || a != app {
		return Task{}, false
	}
	t, ok := fields(m["task"])
	if !ok {
		return Task{}, false
	}
	var id string
	if s, ok := str(t["id"]); ok {
		id = s
	} else {
		var n json.Number
		raw := bytes.TrimSpace(t["id"])
		if len(raw) == 0 || json.Unmarshal(raw, &n) != nil {
			return Task{}, false
		}
		id = n.String()
	}
	if id, ok = plain(id, maxTaskID); !ok || id == "" {
		return Task{}, false
	}
	task := Task{ID: id}
	if s, ok := str(t["url"]); ok && WebAddress(s) {
		task.URL = s
	}
	return task, true
}

// parseStatuses reads a task status answer; ok is false when its shape is wrong. Tasks of a wrong shape are left
// out; DoneAt is kept only for a done task.
func parseStatuses(b []byte, app string) (map[string]Status, bool) {
	m, ok := fields(b)
	if !ok || !contractOne(m) {
		return nil, false
	}
	if a, ok := str(m["app"]); !ok || a != app {
		return nil, false
	}
	var list []json.RawMessage
	if err := json.Unmarshal(m["tasks"], &list); err != nil || list == nil {
		return nil, false
	}
	out := map[string]Status{}
	for _, raw := range list[:min(len(list), StatusBatch)] {
		t, ok := fields(raw)
		if !ok {
			continue
		}
		id, ok := str(t["id"])
		if !ok || !IDPattern.MatchString(id) {
			continue
		}
		if _, dup := out[id]; dup {
			continue
		}
		status, _ := str(t["status"])
		if status != "open" && status != "done" && status != "cancelled" {
			continue
		}
		st := Status{Status: status}
		if s, ok := str(t["doneAt"]); ok && status == "done" {
			if at, err := time.Parse(time.RFC3339Nano, s); err == nil {
				st.DoneAt = at.UTC()
			}
		}
		out[id] = st
	}
	return out, true
}

// taskApps are the JSP-IT apps that take tasks by their ids and by their service names in the suite, for an app that did
// not answer.
var taskApps = map[string]string{
	"business-checklists": "business-checklists",
	"checklists":          "business-checklists",
	"employee-onboarding": "employee-onboarding",
	"onboarding":          "employee-onboarding",
}

// NameForURL names a configured app in lang before (or without) its answer: the JSP-IT app its host name names, else the
// host.
func NameForURL(base, lang string) string {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" {
		return base
	}
	host := strings.ToLower(u.Hostname())
	for service, id := range taskApps {
		if host == service || strings.HasPrefix(host, service+".") || strings.HasPrefix(host, service+"-") {
			return i18n.For(lang).App(id, "")
		}
	}
	return host
}
