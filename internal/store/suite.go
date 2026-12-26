package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
)

// Moving the organization's data to another JSP-IT Business Suite installation (GET /api/suite/export and POST
// /api/suite/import). The export holds every non-demo record with its original ID; people are referred to by a
// ref and listed once with their email address, which identifies them in the other installation.

// SuiteUser is a person in an export.
type SuiteUser struct {
	Ref    string         `json:"ref"`
	Email  string         `json:"email"`
	Name   string         `json:"name"`
	Active bool           `json:"active"`
	Prefs  SuiteUserPrefs `json:"prefs"`
}

// SuiteUserPrefs are a person's own settings.
type SuiteUserPrefs struct {
	Language string `json:"language,omitempty"` // "en" or "fi"
}

// SuiteData is the tracker's content in an export.
type SuiteData struct {
	Settings   SuiteSettings   `json:"settings"`
	Categories []SuiteCategory `json:"categories"`
	Documents  []SuiteDocument `json:"documents"`
	Renewals   []SuiteRenewal  `json:"renewals"`
	// ReminderDeliveries is the reminder log: a reminder in it is not sent again.
	ReminderDeliveries []SuiteDelivery `json:"reminderDeliveries"`
	// DocumentTasks are the renewals sent as tasks to other suite apps (since 0.7.0; older exports have none).
	DocumentTasks []SuiteDocumentTask `json:"documentTasks"`
}

// SuiteDocumentTask is a renewal sent as a task to another suite app, with its status there as last told.
type SuiteDocumentTask struct {
	DocumentID int64   `json:"documentId"`
	ExpiryDate string  `json:"expiryDate"` // the expiry date the renewal was for
	App        string  `json:"app"`
	AppName    string  `json:"appName"`
	TaskID     string  `json:"taskId"`
	TaskURL    string  `json:"taskUrl"` // an http or https address, or ""
	Title      string  `json:"title"`
	SentAt     string  `json:"sentAt"`
	SentBy     *string `json:"sentBy"` // user ref
	Status     string  `json:"status"` // "", "open", "done" or "cancelled"
	DoneAt     *string `json:"doneAt"`
	SendKey    string  `json:"sendKey"` // the idempotency key it was sent with, or "" for the earlier form
}

// SuiteSettings are the organization's shared settings.
type SuiteSettings struct {
	OrgName string `json:"orgName"`
}

// SuiteCategory is a category.
type SuiteCategory struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	ReminderDays  []int  `json:"reminderDays"`
	RenewalMonths int    `json:"renewalMonths"`
}

// SuiteDocument is a document record. Dates are YYYY-MM-DD, times RFC 3339 in UTC; null ReminderDays or
// RenewalMonths mean the category's.
type SuiteDocument struct {
	ID              int64   `json:"id"`
	Title           string  `json:"title"`
	CategoryID      *int64  `json:"categoryId"`
	Identifier      string  `json:"identifier"`
	Owner           string  `json:"owner"`
	Responsible     *string `json:"responsible"` // user ref
	Issuer          string  `json:"issuer"`
	IssueDate       *string `json:"issueDate"`
	ExpiryDate      *string `json:"expiryDate"`
	ReminderDays    []int   `json:"reminderDays"`
	RenewalMonths   *int    `json:"renewalMonths"`
	Reference       string  `json:"reference"`
	Notes           string  `json:"notes"`
	ExtraRecipients string  `json:"extraRecipients"`
	Confidential    bool    `json:"confidential"`
	Archived        bool    `json:"archived"`
	CreatedAt       string  `json:"createdAt"`
	UpdatedAt       string  `json:"updatedAt"`
	CreatedBy       *string `json:"createdBy"` // user ref
	UpdatedBy       *string `json:"updatedBy"` // user ref
	// SourceApp, SourceTitle and SourceURL are the record in another suite app that the document was made from;
	// SuiteKey (null for none) and SuiteFingerprint are that app's idempotency key, per CreatedBy, and the hash of
	// its request. Since 0.8.0; older exports have none.
	SourceApp        string  `json:"sourceApp"`
	SourceTitle      string  `json:"sourceTitle"`
	SourceURL        string  `json:"sourceUrl"`
	SuiteKey         *string `json:"suiteKey"`
	SuiteFingerprint string  `json:"suiteFingerprint"`
}

// SuiteRenewal is an entry of a document's renewal history.
type SuiteRenewal struct {
	ID                 int64   `json:"id"`
	DocumentID         int64   `json:"documentId"`
	RenewedOn          string  `json:"renewedOn"`
	PreviousIssueDate  *string `json:"previousIssueDate"`
	PreviousExpiryDate *string `json:"previousExpiryDate"`
	NewIssueDate       *string `json:"newIssueDate"`
	NewExpiryDate      string  `json:"newExpiryDate"`
	Note               string  `json:"note"`
	RenewedBy          *string `json:"renewedBy"` // user ref
	CreatedAt          string  `json:"createdAt"`
}

// SuiteDelivery is a reminder sent (or being sent) to one recipient.
type SuiteDelivery struct {
	ID         int64  `json:"id"`
	DocumentID int64  `json:"documentId"`
	ExpiryDate string `json:"expiryDate"`
	Step       int    `json:"step"`
	Recipient  string `json:"recipient"`
	Status     string `json:"status"`
	Attempts   int    `json:"attempts"`
	LastError  string `json:"lastError"`
	CreatedAt  string `json:"createdAt"`
	UpdatedAt  string `json:"updatedAt"`
}

// Counts returns the number of records per kind, as the export and import report them.
func (d SuiteData) Counts() map[string]int {
	return map[string]int{"categories": len(d.Categories), "documents": len(d.Documents), "renewals": len(d.Renewals),
		"reminderDeliveries": len(d.ReminderDeliveries)}
}

// Settings keys.
const (
	settingOrgName      = "org_name"
	settingImportedFrom = "suite_imported_from" // the exportId of the last suite import
)

// UserRef is the ref of a local user in an export.
func UserRef(id int64) string { return "u" + strconv.FormatInt(id, 10) }

func userRef(id sql.NullInt64) *string {
	if !id.Valid {
		return nil
	}
	r := UserRef(id.Int64)
	return &r
}

func nullText(s sql.NullString) *string {
	if !s.Valid || s.String == "" {
		return nil
	}
	return &s.String
}

// SuiteExport reads everything the organization has in the tracker, without demo data, sessions, passwords and
// single sign-on subjects. It reads inside a transaction that first removes the demo data exactly as DELETE
// /api/suite/demo does and is then rolled back: references from real records to demo records come out cleared
// in the same way, and nothing is changed.
func (s *Store) SuiteExport(ctx context.Context) ([]SuiteUser, SuiteData, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, SuiteData{}, err
	}
	defer tx.Rollback()
	if err := removeDemo(ctx, tx); err != nil {
		return nil, SuiteData{}, err
	}
	users, err := exportUsers(ctx, tx)
	if err != nil {
		return nil, SuiteData{}, err
	}
	data := SuiteData{Categories: []SuiteCategory{}, Documents: []SuiteDocument{}, Renewals: []SuiteRenewal{},
		ReminderDeliveries: []SuiteDelivery{}, DocumentTasks: []SuiteDocumentTask{}}
	var org sql.NullString
	if err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", settingOrgName).Scan(&org); err != nil &&
		!errors.Is(err, sql.ErrNoRows) {
		return nil, SuiteData{}, err
	}
	data.Settings.OrgName = org.String

	if err := scanAll(ctx, tx, "SELECT id, name, description, reminder_days, renewal_months FROM categories ORDER BY id", func(rows *sql.Rows) error {
		var c SuiteCategory
		var days string
		if err := rows.Scan(&c.ID, &c.Name, &c.Description, &days, &c.RenewalMonths); err != nil {
			return err
		}
		c.ReminderDays = reminderList(days)
		data.Categories = append(data.Categories, c)
		return nil
	}); err != nil {
		return nil, SuiteData{}, err
	}

	if err := scanAll(ctx, tx, `SELECT id, title, category_id, identifier, owner, responsible_user_id, issuer, issue_date, expiry_date,
		reminder_days, renewal_months, reference, notes, extra_recipients, confidential, archived, created_at, updated_at, created_by, updated_by,
		source_app, source_title, source_url, suite_key, suite_fingerprint
		FROM documents ORDER BY id`, func(rows *sql.Rows) error {
		var d SuiteDocument
		var category, responsible, months, createdBy, updatedBy sql.NullInt64
		var issue, expiry, days, key sql.NullString
		if err := rows.Scan(&d.ID, &d.Title, &category, &d.Identifier, &d.Owner, &responsible, &d.Issuer, &issue, &expiry, &days, &months,
			&d.Reference, &d.Notes, &d.ExtraRecipients, &d.Confidential, &d.Archived, &d.CreatedAt, &d.UpdatedAt, &createdBy, &updatedBy,
			&d.SourceApp, &d.SourceTitle, &d.SourceURL, &key, &d.SuiteFingerprint); err != nil {
			return err
		}
		d.SuiteKey = nullText(key)
		if category.Valid {
			d.CategoryID = &category.Int64
		}
		if months.Valid {
			m := int(months.Int64)
			d.RenewalMonths = &m
		}
		if days.Valid {
			d.ReminderDays = reminderList(days.String)
		}
		d.Responsible, d.CreatedBy, d.UpdatedBy = userRef(responsible), userRef(createdBy), userRef(updatedBy)
		d.IssueDate, d.ExpiryDate = nullText(issue), nullText(expiry)
		data.Documents = append(data.Documents, d)
		return nil
	}); err != nil {
		return nil, SuiteData{}, err
	}

	if err := scanAll(ctx, tx, `SELECT id, document_id, renewed_on, previous_issue_date, previous_expiry_date, new_issue_date,
		new_expiry_date, note, renewed_by, created_at FROM renewals ORDER BY id`, func(rows *sql.Rows) error {
		var r SuiteRenewal
		var pi, pe, ni sql.NullString
		var by sql.NullInt64
		if err := rows.Scan(&r.ID, &r.DocumentID, &r.RenewedOn, &pi, &pe, &ni, &r.NewExpiryDate, &r.Note, &by, &r.CreatedAt); err != nil {
			return err
		}
		r.PreviousIssueDate, r.PreviousExpiryDate, r.NewIssueDate = nullText(pi), nullText(pe), nullText(ni)
		r.RenewedBy = userRef(by)
		data.Renewals = append(data.Renewals, r)
		return nil
	}); err != nil {
		return nil, SuiteData{}, err
	}

	if err := scanAll(ctx, tx, `SELECT id, document_id, expiry_date, step, recipient, status, attempts, last_error, created_at, updated_at
		FROM reminder_deliveries ORDER BY id`, func(rows *sql.Rows) error {
		var d SuiteDelivery
		if err := rows.Scan(&d.ID, &d.DocumentID, &d.ExpiryDate, &d.Step, &d.Recipient, &d.Status, &d.Attempts, &d.LastError,
			&d.CreatedAt, &d.UpdatedAt); err != nil {
			return err
		}
		data.ReminderDeliveries = append(data.ReminderDeliveries, d)
		return nil
	}); err != nil {
		return nil, SuiteData{}, err
	}

	if err := scanAll(ctx, tx, `SELECT document_id, expiry_date, app, app_name, task_id, task_url, title, sent_at, sent_by, status, done_at, send_key
		FROM document_tasks ORDER BY document_id, expiry_date, app`, func(rows *sql.Rows) error {
		var t SuiteDocumentTask
		var by sql.NullInt64
		var done sql.NullString
		if err := rows.Scan(&t.DocumentID, &t.ExpiryDate, &t.App, &t.AppName, &t.TaskID, &t.TaskURL, &t.Title, &t.SentAt, &by,
			&t.Status, &done, &t.SendKey); err != nil {
			return err
		}
		t.SentBy, t.DoneAt = userRef(by), nullText(done)
		data.DocumentTasks = append(data.DocumentTasks, t)
		return nil
	}); err != nil {
		return nil, SuiteData{}, err
	}
	return users, data, nil
}

// exportUsers lists every user (the demo users have been removed), by ID.
func exportUsers(ctx context.Context, tx *sql.Tx) ([]SuiteUser, error) {
	users := []SuiteUser{}
	err := scanAll(ctx, tx, "SELECT id, email, name, active, language FROM users ORDER BY id", func(rows *sql.Rows) error {
		var id int64
		var u SuiteUser
		if err := rows.Scan(&id, &u.Email, &u.Name, &u.Active, &u.Prefs.Language); err != nil {
			return err
		}
		u.Ref, u.Email = UserRef(id), strings.ToLower(u.Email)
		users = append(users, u)
		return nil
	})
	return users, err
}

func reminderList(s string) []int {
	days, _ := domain.ParseReminderDays(s)
	if days == nil {
		days = []int{}
	}
	return days
}

func scanAll(ctx context.Context, tx *sql.Tx, query string, scan func(*sql.Rows) error) error {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// suiteBlocking counts the organization's own records that keep an import out: documents, renewals and reminder
// deliveries that are not demo data. Users, settings and categories do not count: a new tracker has its default
// categories, and an import replaces the categories like the other shared settings.
func suiteBlocking(ctx context.Context, q queryer) (map[string]int, error) {
	var docs, renewals, deliveries int
	err := q.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM documents WHERE demo = 0),
		(SELECT COUNT(*) FROM renewals r JOIN documents d ON d.id = r.document_id WHERE r.demo = 0 AND d.demo = 0),
		(SELECT COUNT(*) FROM reminder_deliveries rd JOIN documents d ON d.id = rd.document_id WHERE d.demo = 0)`).
		Scan(&docs, &renewals, &deliveries)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for k, n := range map[string]int{"documents": docs, "renewals": renewals, "reminderDeliveries": deliveries} {
		if n > 0 {
			out[k] = n
		}
	}
	return out, nil
}

// SuiteImportStatus tells what keeps an import out (empty when nothing does) and the exportId of the last
// import ("" for none).
func (s *Store) SuiteImportStatus(ctx context.Context) (blocking map[string]int, importedFrom string, err error) {
	blocking, err = suiteBlocking(ctx, s.db)
	if err != nil {
		return nil, "", err
	}
	return blocking, s.Setting(ctx, settingImportedFrom, ""), nil
}

// NotEmptyError is returned by SuiteImport when the tracker has records of its own.
type NotEmptyError struct{ Blocking map[string]int }

func (e *NotEmptyError) Error() string {
	return fmt.Sprintf("the tracker is not empty: %v", e.Blocking)
}

// SuiteImportResult tells what an import did.
type SuiteImportResult struct {
	Matched, Created int // users
}

// SuiteImport stores an export in an empty tracker, in one transaction: on any error nothing changes. The caller
// has validated users and data. It removes the demo data first (as DELETE /api/suite/demo does) and returns a
// *NotEmptyError when the tracker has documents, renewals or reminder deliveries of its own. Categories and the
// organization name are replaced by the imported ones. Each person is the local user with the same email address
// (case-insensitive), or a new user without a password or single sign-on subject, with the lowest role, linked at
// their first single sign-on. Records keep their IDs; SQLite gives later records IDs after the largest one.
func (s *Store) SuiteImport(ctx context.Context, users []SuiteUser, data SuiteData, exportID string) (SuiteImportResult, error) {
	var res SuiteImportResult
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := removeDemo(ctx, tx); err != nil {
			return err
		}
		blocking, err := suiteBlocking(ctx, tx)
		if err != nil {
			return err
		}
		if len(blocking) > 0 {
			return &NotEmptyError{Blocking: blocking}
		}
		now := s.nowText()
		ids := map[string]int64{}
		for _, u := range users {
			var id int64
			err := tx.QueryRowContext(ctx, "SELECT id FROM users WHERE email = ?", strings.TrimSpace(u.Email)).Scan(&id)
			switch {
			case err == nil:
				res.Matched++
			case errors.Is(err, sql.ErrNoRows):
				lang := u.Prefs.Language
				if lang == "" {
					lang = "en"
				}
				r, err := tx.ExecContext(ctx, `INSERT INTO users (email, name, password_hash, role, language, active, created_at)
					VALUES (?, ?, '', ?, ?, ?, ?)`, strings.TrimSpace(u.Email), strings.TrimSpace(u.Name), RoleViewer, lang, u.Active, now)
				if err != nil {
					return err
				}
				if id, err = r.LastInsertId(); err != nil {
					return err
				}
				res.Created++
			default:
				return err
			}
			ids[u.Ref] = id
		}
		ref := func(r *string) any {
			if r == nil {
				return nil
			}
			return ids[*r]
		}
		text := func(p *string) any {
			if p == nil {
				return nil
			}
			return *p
		}

		if _, err := tx.ExecContext(ctx, "DELETE FROM categories"); err != nil {
			return err
		}
		for _, c := range data.Categories {
			if _, err := tx.ExecContext(ctx, "INSERT INTO categories (id, name, description, reminder_days, renewal_months) VALUES (?, ?, ?, ?, ?)",
				c.ID, c.Name, c.Description, domain.FormatReminderDays(c.ReminderDays), c.RenewalMonths); err != nil {
				return err
			}
		}
		for _, d := range data.Documents {
			var category, days, months any
			if d.CategoryID != nil {
				category = *d.CategoryID
			}
			if d.ReminderDays != nil {
				days = domain.FormatReminderDays(d.ReminderDays)
			}
			if d.RenewalMonths != nil {
				months = *d.RenewalMonths
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO documents (id, title, category_id, identifier, owner, responsible_user_id, issuer,
				issue_date, expiry_date, reminder_days, renewal_months, reference, notes, extra_recipients, confidential, archived,
				created_at, updated_at, created_by, updated_by, source_app, source_title, source_url, suite_key, suite_fingerprint)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				d.ID, d.Title, category, d.Identifier, d.Owner, ref(d.Responsible), d.Issuer, text(d.IssueDate), text(d.ExpiryDate),
				days, months, d.Reference, d.Notes, d.ExtraRecipients, d.Confidential, d.Archived, utcText(d.CreatedAt), utcText(d.UpdatedAt),
				ref(d.CreatedBy), ref(d.UpdatedBy), d.SourceApp, d.SourceTitle, d.SourceURL, text(d.SuiteKey), d.SuiteFingerprint); err != nil {
				return err
			}
		}
		for _, r := range data.Renewals {
			if _, err := tx.ExecContext(ctx, `INSERT INTO renewals (id, document_id, renewed_on, previous_issue_date, previous_expiry_date,
				new_issue_date, new_expiry_date, note, renewed_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				r.ID, r.DocumentID, r.RenewedOn, text(r.PreviousIssueDate), text(r.PreviousExpiryDate), text(r.NewIssueDate),
				r.NewExpiryDate, r.Note, ref(r.RenewedBy), utcText(r.CreatedAt)); err != nil {
				return err
			}
		}
		for _, d := range data.ReminderDeliveries {
			if _, err := tx.ExecContext(ctx, `INSERT INTO reminder_deliveries (id, document_id, expiry_date, step, recipient, status,
				attempts, last_error, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				d.ID, d.DocumentID, d.ExpiryDate, d.Step, d.Recipient, d.Status, d.Attempts, d.LastError,
				utcText(d.CreatedAt), utcText(d.UpdatedAt)); err != nil {
				return err
			}
		}
		for _, t := range data.DocumentTasks {
			var done any
			if t.DoneAt != nil {
				done = utcText(*t.DoneAt)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO document_tasks (document_id, expiry_date, app, app_name, task_id, task_url,
				title, sent_at, sent_by, status, done_at, send_key) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				t.DocumentID, t.ExpiryDate, t.App, t.AppName, t.TaskID, t.TaskURL, t.Title, utcText(t.SentAt), ref(t.SentBy),
				t.Status, done, t.SendKey); err != nil {
				return err
			}
		}
		for k, v := range map[string]string{settingOrgName: data.Settings.OrgName, settingImportedFrom: exportID} {
			if _, err := tx.ExecContext(ctx, "INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value",
				k, v); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return SuiteImportResult{}, err
	}
	return res, nil
}

// utcText writes an RFC 3339 time in UTC, the form the tracker stores times in (they are compared as text).
func utcText(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.UTC().Format(time.RFC3339)
}
