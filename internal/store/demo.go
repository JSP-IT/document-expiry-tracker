package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
)

// Demo data is example content that JSP-IT Business Suite adds and removes (POST and DELETE /api/suite/demo). Every
// row it adds has demo = 1, so that removing it never touches real data.

// DemoData is a set of example people, categories and documents.
type DemoData struct {
	// Users are made-up people. They are stored inactive, without a password and without a single sign-on
	// subject, so they cannot sign in.
	Users []User
	// Categories are those the documents use. An existing category with the same name, or with one of its other
	// names, is used as it is; otherwise the category is created and marked.
	Categories []DemoCategory
	Documents  []DemoDocument
}

// DemoCategory is a category of the demo data. OtherNames are its names in the other languages: the default
// categories are created on first start in the tracker's language, and the demo data in another language uses
// them too, so that it is the same data, with the same number of records, in every language.
type DemoCategory struct {
	Category
	OtherNames []string
}

// DemoDocument is an example document with its renewal history.
type DemoDocument struct {
	// Input holds the document's first dates; Renewals bring it up to date. CategoryID and ResponsibleID are
	// ignored: Category and Responsible say them.
	Input       DocumentInput
	Category    int // index in DemoData.Categories, or -1 for none
	Responsible int // index in DemoData.Users, DemoCaller or DemoNobody
	Archived    bool
	CreatedAt   time.Time
	Renewals    []DemoRenewal // the earliest first
	Task        *DemoTask     // the renewal of the current expiry date sent as a task, or nil
	// Source is the record in another app that the document was made from, or nil. It has no link until the suite
	// gives one (see SetDemoLinks).
	Source *DocumentSource
}

// DemoTask is an example of a renewal sent as a task to another app. It has no link until the suite gives one (see
// SetDemoLinks), and its status is never asked about.
type DemoTask struct {
	App, AppName, Title string
	SentAt              time.Time
	By                  int // index in DemoData.Users or DemoCaller
}

// DemoRenewal is a renewal in an example document's history.
type DemoRenewal struct {
	RenewedOn, NewIssue, NewExpiry domain.Date
	By                             int       // index in DemoData.Users or DemoCaller
	At                             time.Time // when it was recorded
}

// Special people of demo data.
const (
	DemoCaller = -1 // the person who adds the demo data
	DemoNobody = -2 // no one
)

// ErrDemoUser is returned when single sign-on would link a person to a made-up demo user.
var ErrDemoUser = errors.New("the email address belongs to a demo user")

// DemoCount returns the number of demo records stored.
func (s *Store) DemoCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM users WHERE demo = 1) + (SELECT COUNT(*) FROM categories WHERE demo = 1)
		+ (SELECT COUNT(*) FROM documents WHERE demo = 1) + (SELECT COUNT(*) FROM renewals WHERE demo = 1)
		+ (SELECT COUNT(*) FROM document_tasks WHERE demo = 1)`).Scan(&n)
	return n, err
}

// The keys of the integration contract for the example documents that other apps' example data links to, by the app
// that the document says it came from: there is one example document from each.
var demoRecords = map[string]string{
	"contract-reminder":   "document-clubroom-insurance",
	"employee-onboarding": "document-safety-card",
}

// demoLinks are the statements that set the links of the example data to the example records of other apps, by the
// contract's keys. They touch example rows only; a real task sent for an example document is not an example row.
var demoLinks = map[string]string{
	"contract-clubroom":     "UPDATE documents SET source_url = ? WHERE demo = 1 AND source_app = 'contract-reminder'",
	"onboarding-antti":      "UPDATE documents SET source_url = ? WHERE demo = 1 AND source_app = 'employee-onboarding'",
	"task-document-renewal": "UPDATE document_tasks SET task_url = ? WHERE demo = 1 AND app = 'business-checklists'",
}

// DemoRecords returns the example documents that other apps' example data links to: the contract's key and the
// document's ID. A document that is no longer there is left out.
func (s *Store) DemoRecords(ctx context.Context) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT source_app, id FROM documents WHERE demo = 1 AND source_app != ''")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var app string
		var id int64
		if err := rows.Scan(&app, &id); err != nil {
			return nil, err
		}
		if key := demoRecords[app]; key != "" {
			out[key] = id
		}
	}
	return out, rows.Err()
}

// SetDemoLinks sets the links of the example data to example records in other apps, by the contract's keys. Other keys
// are ignored. The links go with the example data when it is removed or replaced.
func (s *Store) SetDemoLinks(ctx context.Context, links map[string]string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for key, link := range links {
			if q := demoLinks[key]; q != "" {
				if _, err := tx.ExecContext(ctx, q, link); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// RemoveDemo removes every demo record and nothing else. Real records that refer to one lose the reference, as
// they do when the thing is deleted in the tracker: a real document in a demo category loses its category, one
// whose responsible person is a demo user has no responsible person afterwards (its reminders go to the
// administrators), and demo users' addresses are taken out of real documents' other reminder recipients.
func (s *Store) RemoveDemo(ctx context.Context) error {
	return s.inTx(ctx, func(tx *sql.Tx) error { return removeDemo(ctx, tx) })
}

func removeDemo(ctx context.Context, tx *sql.Tx) error {
	if err := detachDemoAddresses(ctx, tx); err != nil {
		return err
	}
	// Renewals, sent tasks and reminder deliveries of demo documents go with them (ON DELETE CASCADE); real
	// documents lose a demo category and demo users (ON DELETE SET NULL).
	for _, q := range []string{
		"DELETE FROM document_tasks WHERE demo = 1",
		"DELETE FROM renewals WHERE demo = 1",
		"DELETE FROM documents WHERE demo = 1",
		"DELETE FROM categories WHERE demo = 1",
		"DELETE FROM users WHERE demo = 1",
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

// detachDemoAddresses removes demo users' addresses from the other reminder recipients of real documents.
func detachDemoAddresses(ctx context.Context, tx *sql.Tx) error {
	demo := map[string]bool{}
	rows, err := tx.QueryContext(ctx, "SELECT email FROM users WHERE demo = 1")
	if err != nil {
		return err
	}
	for rows.Next() {
		var email string
		if err := rows.Scan(&email); err != nil {
			rows.Close()
			return err
		}
		demo[strings.ToLower(email)] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(demo) == 0 {
		return err
	}
	type change struct {
		id    int64
		extra string
	}
	var changes []change
	rows, err = tx.QueryContext(ctx, "SELECT id, extra_recipients FROM documents WHERE demo = 0 AND extra_recipients != ''")
	if err != nil {
		return err
	}
	for rows.Next() {
		var c change
		if err := rows.Scan(&c.id, &c.extra); err != nil {
			rows.Close()
			return err
		}
		fields := strings.FieldsFunc(c.extra, func(r rune) bool {
			return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\r' || r == '\t'
		})
		kept := fields[:0]
		for _, f := range fields {
			if !demo[strings.ToLower(f)] {
				kept = append(kept, f)
			}
		}
		if len(kept) < len(fields) {
			changes = append(changes, change{c.id, strings.Join(kept, ", ")})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, c := range changes {
		if _, err := tx.ExecContext(ctx, "UPDATE documents SET extra_recipients = ? WHERE id = ?", c.extra, c.id); err != nil {
			return err
		}
	}
	return nil
}

// ReplaceDemo removes the demo data there is and adds data, in one transaction. caller is the user who adds
// it. It returns the number of demo records stored.
func (s *Store) ReplaceDemo(ctx context.Context, data DemoData, caller int64) (int, error) {
	var n int
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := removeDemo(ctx, tx); err != nil {
			return err
		}
		now := s.nowText()
		users := make([]int64, len(data.Users))
		for i, u := range data.Users {
			res, err := tx.ExecContext(ctx, `INSERT INTO users (email, name, password_hash, role, language, active, created_at, demo)
				VALUES (?, ?, '', ?, ?, 0, ?, 1)`, strings.TrimSpace(u.Email), strings.TrimSpace(u.Name), u.Role, u.Language, now)
			if err != nil {
				if strings.Contains(err.Error(), "UNIQUE") {
					return ErrEmailTaken
				}
				return err
			}
			if users[i], err = res.LastInsertId(); err != nil {
				return err
			}
			n++
		}
		person := func(i int) any {
			switch {
			case i == DemoCaller:
				return nullID(caller)
			case i >= 0 && i < len(users):
				return users[i]
			}
			return nil
		}
		categories := make([]int64, len(data.Categories))
		for i, c := range data.Categories {
			found, err := existingCategory(ctx, tx, append([]string{c.Name}, c.OtherNames...))
			if err != nil {
				return err
			}
			if found != 0 {
				categories[i] = found
				continue
			}
			res, err := tx.ExecContext(ctx, "INSERT INTO categories (name, description, reminder_days, renewal_months, demo) VALUES (?, ?, ?, ?, 1)",
				strings.TrimSpace(c.Name), strings.TrimSpace(c.Description), domain.FormatReminderDays(c.ReminderDays), c.RenewalMonths)
			if err != nil {
				return err
			}
			if categories[i], err = res.LastInsertId(); err != nil {
				return err
			}
			n++
		}
		for _, d := range data.Documents {
			in := d.Input
			in.CategoryID, in.ResponsibleID = 0, 0
			args := in.args()
			if d.Category >= 0 && d.Category < len(categories) {
				args[1] = categories[d.Category]
			}
			args[4] = person(d.Responsible)
			// The document has the dates of its latest renewal; the renewals keep the earlier ones.
			for _, r := range d.Renewals {
				args[6], args[7] = nullDate(r.NewIssue), nullDate(r.NewExpiry)
			}
			created := d.CreatedAt.UTC().Format(time.RFC3339)
			updated, updatedBy := created, nullID(caller)
			if k := len(d.Renewals); k > 0 {
				updated, updatedBy = d.Renewals[k-1].At.UTC().Format(time.RFC3339), person(d.Renewals[k-1].By)
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO documents (title, category_id, identifier, owner, responsible_user_id, issuer,
				issue_date, expiry_date, reminder_days, renewal_months, reference, notes, extra_recipients, confidential,
				created_at, updated_at, created_by, updated_by, archived, demo) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)`,
				append(args, created, updated, nullID(caller), updatedBy, d.Archived)...)
			if err != nil {
				return err
			}
			id, err := res.LastInsertId()
			if err != nil {
				return err
			}
			n++
			if src := d.Source; src != nil {
				if _, err := tx.ExecContext(ctx, "UPDATE documents SET source_app = ?, source_title = ? WHERE id = ?",
					src.App, src.Title, id); err != nil {
					return err
				}
			}
			issue, expiry := in.IssueDate, in.ExpiryDate
			for _, r := range d.Renewals {
				if _, err := tx.ExecContext(ctx, `INSERT INTO renewals (document_id, renewed_on, previous_issue_date, previous_expiry_date,
					new_issue_date, new_expiry_date, note, renewed_by, created_at, demo) VALUES (?, ?, ?, ?, ?, ?, '', ?, ?, 1)`,
					id, r.RenewedOn.String(), nullDate(issue), nullDate(expiry), nullDate(r.NewIssue), r.NewExpiry.String(),
					person(r.By), r.At.UTC().Format(time.RFC3339)); err != nil {
					return err
				}
				n++
				issue, expiry = r.NewIssue, r.NewExpiry
			}
			if t := d.Task; t != nil && !expiry.IsZero() {
				if _, err := tx.ExecContext(ctx, `INSERT INTO document_tasks (document_id, expiry_date, app, app_name, task_id, task_url,
					title, sent_at, sent_by, status, demo) VALUES (?, ?, ?, ?, ?, '', ?, ?, ?, 'open', 1)`,
					id, expiry.String(), t.App, t.AppName, "demo-"+strconv.FormatInt(id, 10), t.Title,
					t.SentAt.UTC().Format(time.RFC3339), person(t.By)); err != nil {
					return err
				}
				n++
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// existingCategory returns the ID of the first category that has one of names, or 0 if there is none.
func existingCategory(ctx context.Context, tx *sql.Tx, names []string) (int64, error) {
	for _, name := range names {
		var id int64
		err := tx.QueryRowContext(ctx, "SELECT id FROM categories WHERE name = ?", strings.TrimSpace(name)).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	return 0, nil
}
