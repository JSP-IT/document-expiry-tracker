package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
)

// Document is the record of a document, certificate, permit or qualification kept elsewhere.
type Document struct {
	ID              int64
	Title           string
	CategoryID      int64 // 0: no category
	CategoryName    string
	Identifier      string // certificate or permit number
	Owner           string // whom or what the document is for: a person, a machine, a site, the company
	ResponsibleID   int64  // the user who takes care of the renewal and gets the reminders; 0: none
	ResponsibleName string
	// ResponsibleEmail is the responsible user's email address, or "".
	ResponsibleEmail string
	// ResponsibleActive tells whether the responsible user is active; reminders go only to active users.
	ResponsibleActive bool
	Issuer            string
	IssueDate         domain.Date
	ExpiryDate        domain.Date
	// OwnReminderDays and OwnRenewalMonths are the document's own settings; nil means the category's.
	OwnReminderDays  []int
	OwnRenewalMonths *int
	// ReminderDays and RenewalMonths are the settings in effect.
	ReminderDays    []int
	RenewalMonths   int
	Reference       string // where the document is kept: a link or a description
	Notes           string
	ExtraRecipients string // more reminder addresses, comma separated
	Confidential    bool
	Archived        bool
	Demo            bool // example data of JSP-IT Business Suite; never reminded by email
	// Source is the record in another suite app that the document was made from; empty for the tracker's own.
	Source    DocumentSource
	CreatedAt time.Time
	UpdatedAt time.Time
}

// DocumentSource is the record in another JSP-IT Business Suite app that a document was made from, such as a
// contract in Contract Reminder: the app's id, the record's title there and its address (http or https, or "").
type DocumentSource struct {
	App   string
	Title string
	URL   string
}

// Status returns the document's status on the given day.
func (d Document) Status(today domain.Date) domain.Status {
	if d.Archived {
		return ""
	}
	return domain.StatusOn(d.ExpiryDate, d.ReminderDays, today)
}

// DaysLeft returns the days from today to the expiry date.
func (d Document) DaysLeft(today domain.Date) int { return domain.DaysLeft(d.ExpiryDate, today) }

// Viewer is who is looking: confidential documents are visible only to administrators and to the
// responsible person.
type Viewer struct {
	UserID int64
	Admin  bool
}

func (v Viewer) clause() (string, []any) {
	if v.Admin {
		return "", nil
	}
	return " AND (d.confidential = 0 OR d.responsible_user_id = ?)", []any{v.UserID}
}

const documentSelect = `SELECT d.id, d.title, COALESCE(d.category_id, 0), COALESCE(c.name, ''), d.identifier, d.owner,
	COALESCE(d.responsible_user_id, 0), COALESCE(u.name, ''), COALESCE(u.active, 0), d.issuer, COALESCE(d.issue_date, ''), COALESCE(d.expiry_date, ''),
	d.reminder_days, d.renewal_months, COALESCE(c.reminder_days, '30'), COALESCE(c.renewal_months, 0),
	d.reference, d.notes, d.extra_recipients, d.confidential, d.archived, d.demo, d.created_at, d.updated_at,
	d.source_app, d.source_title, d.source_url, COALESCE(u.email, '')
	FROM documents d
	LEFT JOIN categories c ON c.id = d.category_id
	LEFT JOIN users u ON u.id = d.responsible_user_id`

func scanDocument(row interface{ Scan(...any) error }) (Document, error) {
	var d Document
	var issue, expiry, catDays string
	var ownDays sql.NullString
	var ownMonths sql.NullInt64
	var catMonths int
	var created, updated sql.NullString
	err := row.Scan(&d.ID, &d.Title, &d.CategoryID, &d.CategoryName, &d.Identifier, &d.Owner, &d.ResponsibleID, &d.ResponsibleName,
		&d.ResponsibleActive, &d.Issuer, &issue, &expiry, &ownDays, &ownMonths, &catDays, &catMonths,
		&d.Reference, &d.Notes, &d.ExtraRecipients, &d.Confidential, &d.Archived, &d.Demo, &created, &updated,
		&d.Source.App, &d.Source.Title, &d.Source.URL, &d.ResponsibleEmail)
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	if err != nil {
		return d, err
	}
	d.IssueDate, _ = domain.ParseDate(issue)
	d.ExpiryDate, _ = domain.ParseDate(expiry)
	d.ReminderDays, _ = domain.ParseReminderDays(catDays)
	d.RenewalMonths = catMonths
	if ownDays.Valid {
		d.OwnReminderDays, _ = domain.ParseReminderDays(ownDays.String)
		if d.OwnReminderDays == nil {
			d.OwnReminderDays = []int{}
		}
		d.ReminderDays = d.OwnReminderDays
	}
	if ownMonths.Valid {
		m := int(ownMonths.Int64)
		d.OwnRenewalMonths = &m
		d.RenewalMonths = m
	}
	d.CreatedAt, d.UpdatedAt = parseTime(created), parseTime(updated)
	return d, nil
}

// DocumentByID returns a document if the viewer may see it.
func (s *Store) DocumentByID(ctx context.Context, id int64, v Viewer) (Document, error) {
	clause, args := v.clause()
	return scanDocument(s.db.QueryRowContext(ctx, documentSelect+" WHERE d.id = ?"+clause, append([]any{id}, args...)...))
}

// Filter selects documents for lists, the calendar and reports.
type Filter struct {
	Query         string
	CategoryID    int64
	ResponsibleID int64
	Status        domain.Status // "" for all
	Archived      bool          // list archived documents instead of current ones
	From, To      domain.Date   // expiry date range (inclusive); zero for open
	Today         domain.Date
}

// Documents lists the documents the viewer may see that match the filter, the most urgent first: expired and
// expiring by expiry date, then valid ones, then those without an expiry date by title.
func (s *Store) Documents(ctx context.Context, f Filter, v Viewer) ([]Document, error) {
	where := []string{"d.archived = ?"}
	args := []any{f.Archived}
	if q := strings.TrimSpace(f.Query); q != "" {
		where = append(where, `(d.title LIKE ? ESCAPE '\' OR d.identifier LIKE ? ESCAPE '\' OR d.owner LIKE ? ESCAPE '\'
			OR d.issuer LIKE ? ESCAPE '\' OR d.notes LIKE ? ESCAPE '\' OR COALESCE(c.name, '') LIKE ? ESCAPE '\'
			OR COALESCE(u.name, '') LIKE ? ESCAPE '\')`)
		p := like(q)
		args = append(args, p, p, p, p, p, p, p)
	}
	if f.CategoryID > 0 {
		where = append(where, "d.category_id = ?")
		args = append(args, f.CategoryID)
	}
	if f.ResponsibleID > 0 {
		where = append(where, "d.responsible_user_id = ?")
		args = append(args, f.ResponsibleID)
	}
	if !f.From.IsZero() {
		where = append(where, "d.expiry_date >= ?")
		args = append(args, f.From.String())
	}
	if !f.To.IsZero() {
		where = append(where, "d.expiry_date <= ?")
		args = append(args, f.To.String())
	}
	clause, vargs := v.clause()
	rows, err := s.db.QueryContext(ctx, documentSelect+" WHERE "+strings.Join(where, " AND ")+clause, append(args, vargs...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Document
	for rows.Next() {
		d, err := scanDocument(rows)
		if err != nil {
			return nil, err
		}
		if f.Status != "" && domain.StatusOn(d.ExpiryDate, d.ReminderDays, f.Today) != f.Status {
			continue
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	SortByUrgency(out)
	return out, nil
}

// SortByUrgency orders documents by expiry date (earliest first), documents without one last, then by title.
func SortByUrgency(docs []Document) {
	slices.SortStableFunc(docs, func(a, b Document) int {
		switch {
		case a.ExpiryDate.IsZero() != b.ExpiryDate.IsZero():
			if a.ExpiryDate.IsZero() {
				return 1
			}
			return -1
		case !a.ExpiryDate.Equal(b.ExpiryDate):
			return a.ExpiryDate.Time().Compare(b.ExpiryDate.Time())
		}
		return cmp.Or(cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)), cmp.Compare(a.ID, b.ID))
	})
}

// DocumentInput is what a user enters for a document.
type DocumentInput struct {
	Title            string
	CategoryID       int64
	Identifier       string
	Owner            string
	ResponsibleID    int64
	Issuer           string
	IssueDate        domain.Date
	ExpiryDate       domain.Date
	OwnReminderDays  []int // nil: the category's
	OwnRenewalMonths *int  // nil: the category's
	Reference        string
	Notes            string
	ExtraRecipients  string
	Confidential     bool
}

func nullDate(d domain.Date) any {
	if d.IsZero() {
		return nil
	}
	return d.String()
}

func (in DocumentInput) args() []any {
	var days, months any
	if in.OwnReminderDays != nil {
		days = domain.FormatReminderDays(in.OwnReminderDays)
	}
	if in.OwnRenewalMonths != nil {
		months = *in.OwnRenewalMonths
	}
	var category, responsible any
	if in.CategoryID > 0 {
		category = in.CategoryID
	}
	if in.ResponsibleID > 0 {
		responsible = in.ResponsibleID
	}
	return []any{in.Title, category, in.Identifier, in.Owner, responsible, in.Issuer, nullDate(in.IssueDate), nullDate(in.ExpiryDate),
		days, months, in.Reference, in.Notes, in.ExtraRecipients, in.Confidential}
}

// CreateDocument adds a document and returns its ID.
func (s *Store) CreateDocument(ctx context.Context, in DocumentInput, by int64) (int64, error) {
	now := s.nowText()
	res, err := s.db.ExecContext(ctx, `INSERT INTO documents (title, category_id, identifier, owner, responsible_user_id, issuer,
		issue_date, expiry_date, reminder_days, renewal_months, reference, notes, extra_recipients, confidential,
		created_at, updated_at, created_by, updated_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		append(in.args(), now, now, nullID(by), nullID(by))...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateDocument changes a document.
func (s *Store) UpdateDocument(ctx context.Context, id int64, in DocumentInput, by int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE documents SET title = ?, category_id = ?, identifier = ?, owner = ?,
		responsible_user_id = ?, issuer = ?, issue_date = ?, expiry_date = ?, reminder_days = ?, renewal_months = ?,
		reference = ?, notes = ?, extra_recipients = ?, confidential = ?, updated_at = ?, updated_by = ? WHERE id = ?`,
		append(in.args(), s.nowText(), nullID(by), id)...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func nullID(id int64) any {
	if id <= 0 {
		return nil
	}
	return id
}

// SetArchived archives a document (it disappears from lists, reminders and reports) or restores it.
func (s *Store) SetArchived(ctx context.Context, id int64, archived bool, by int64) error {
	res, err := s.db.ExecContext(ctx, "UPDATE documents SET archived = ?, updated_at = ?, updated_by = ? WHERE id = ?",
		archived, s.nowText(), nullID(by), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteDocument removes a document with its renewal history and reminder log.
func (s *Store) DeleteDocument(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM documents WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Renewal is one entry of a document's renewal history.
type Renewal struct {
	ID                 int64
	DocumentID         int64
	RenewedOn          domain.Date
	PreviousIssueDate  domain.Date
	PreviousExpiryDate domain.Date
	NewIssueDate       domain.Date
	NewExpiryDate      domain.Date
	Note               string
	RenewedBy          string
	CreatedAt          time.Time
}

// Renew records a renewal: the document gets the new dates and the old ones go to its history, in one
// transaction. Reminders start again for the new expiry date.
func (s *Store) Renew(ctx context.Context, docID int64, renewedOn, newIssue, newExpiry domain.Date, note string, by int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var issue, expiry sql.NullString
		err := tx.QueryRowContext(ctx, "SELECT issue_date, expiry_date FROM documents WHERE id = ?", docID).Scan(&issue, &expiry)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		now := s.nowText()
		if _, err := tx.ExecContext(ctx, `INSERT INTO renewals (document_id, renewed_on, previous_issue_date, previous_expiry_date,
			new_issue_date, new_expiry_date, note, renewed_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			docID, renewedOn.String(), issue, expiry, nullDate(newIssue), newExpiry.String(), note, nullID(by), now); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE documents SET issue_date = ?, expiry_date = ?, archived = 0, updated_at = ?, updated_by = ? WHERE id = ?",
			nullDate(newIssue), newExpiry.String(), now, nullID(by), docID)
		return err
	})
}

// Renewals returns a document's renewal history, the latest first.
func (s *Store) Renewals(ctx context.Context, docID int64) ([]Renewal, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id, r.document_id, r.renewed_on, COALESCE(r.previous_issue_date, ''),
		COALESCE(r.previous_expiry_date, ''), COALESCE(r.new_issue_date, ''), r.new_expiry_date, r.note, COALESCE(u.name, ''), r.created_at
		FROM renewals r LEFT JOIN users u ON u.id = r.renewed_by WHERE r.document_id = ? ORDER BY r.renewed_on DESC, r.id DESC`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Renewal
	for rows.Next() {
		var r Renewal
		var on, pi, pe, ni, ne string
		var created sql.NullString
		if err := rows.Scan(&r.ID, &r.DocumentID, &on, &pi, &pe, &ni, &ne, &r.Note, &r.RenewedBy, &created); err != nil {
			return nil, err
		}
		r.RenewedOn, _ = domain.ParseDate(on)
		r.PreviousIssueDate, _ = domain.ParseDate(pi)
		r.PreviousExpiryDate, _ = domain.ParseDate(pe)
		r.NewIssueDate, _ = domain.ParseDate(ni)
		r.NewExpiryDate, _ = domain.ParseDate(ne)
		r.CreatedAt = parseTime(created)
		out = append(out, r)
	}
	return out, rows.Err()
}

// RecentRenewals returns the latest renewals of documents the viewer may see.
func (s *Store) RecentRenewals(ctx context.Context, limit int, v Viewer) ([]Renewal, map[int64]string, error) {
	clause, args := v.clause()
	rows, err := s.db.QueryContext(ctx, `SELECT r.id, r.document_id, d.title, r.renewed_on, r.new_expiry_date, COALESCE(u.name, '')
		FROM renewals r JOIN documents d ON d.id = r.document_id LEFT JOIN users u ON u.id = r.renewed_by
		WHERE 1 = 1`+clause+` ORDER BY r.renewed_on DESC, r.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []Renewal
	titles := map[int64]string{}
	for rows.Next() {
		var r Renewal
		var title, on, ne string
		if err := rows.Scan(&r.ID, &r.DocumentID, &title, &on, &ne, &r.RenewedBy); err != nil {
			return nil, nil, err
		}
		r.RenewedOn, _ = domain.ParseDate(on)
		r.NewExpiryDate, _ = domain.ParseDate(ne)
		titles[r.DocumentID] = title
		out = append(out, r)
	}
	return out, titles, rows.Err()
}

// RenewalsByOthers returns the renewals recorded from from up to (not including) to of the documents userID is
// responsible for, recorded by another user, the latest first, with the documents' titles. Renewals without a
// recorded user are left out: they may be the person's own.
func (s *Store) RenewalsByOthers(ctx context.Context, userID int64, from, to time.Time, limit int) ([]Renewal, map[int64]string, error) {
	bounds := []any{userID, userID, from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339), limit}
	rows, err := s.db.QueryContext(ctx, `SELECT r.id, r.document_id, d.title, r.renewed_on, r.new_expiry_date, COALESCE(u.name, ''), r.created_at
		FROM renewals r JOIN documents d ON d.id = r.document_id LEFT JOIN users u ON u.id = r.renewed_by
		WHERE d.responsible_user_id = ? AND r.renewed_by IS NOT NULL AND r.renewed_by != ? AND r.created_at >= ? AND r.created_at < ?
		ORDER BY r.created_at DESC, r.id DESC LIMIT ?`, bounds...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []Renewal
	titles := map[int64]string{}
	for rows.Next() {
		var r Renewal
		var title, on, ne string
		var created sql.NullString
		if err := rows.Scan(&r.ID, &r.DocumentID, &title, &on, &ne, &r.RenewedBy, &created); err != nil {
			return nil, nil, err
		}
		r.RenewedOn, _ = domain.ParseDate(on)
		r.NewExpiryDate, _ = domain.ParseDate(ne)
		r.CreatedAt = parseTime(created)
		titles[r.DocumentID] = title
		out = append(out, r)
	}
	return out, titles, rows.Err()
}

// RecordedRenewal is a renewal with what tells about its document.
type RecordedRenewal struct {
	Renewal
	Title         string
	ResponsibleID int64
}

// RenewalsRecorded returns the renewals recorded from from up to (not including) to of documents the viewer may
// see, the earliest first.
func (s *Store) RenewalsRecorded(ctx context.Context, from, to time.Time, v Viewer) ([]RecordedRenewal, error) {
	clause, args := v.clause()
	// Times are stored in UTC as RFC 3339 with whole seconds, so they compare correctly as text.
	bounds := []any{from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339)}
	rows, err := s.db.QueryContext(ctx, `SELECT r.id, r.document_id, d.title, COALESCE(d.responsible_user_id, 0), r.renewed_on,
		r.new_expiry_date, COALESCE(u.name, ''), r.created_at
		FROM renewals r JOIN documents d ON d.id = r.document_id LEFT JOIN users u ON u.id = r.renewed_by
		WHERE r.created_at >= ? AND r.created_at < ?`+clause+` ORDER BY r.created_at, r.id`, append(bounds, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RecordedRenewal
	for rows.Next() {
		var r RecordedRenewal
		var on, ne string
		var created sql.NullString
		if err := rows.Scan(&r.ID, &r.DocumentID, &r.Title, &r.ResponsibleID, &on, &ne, &r.RenewedBy, &created); err != nil {
			return nil, err
		}
		r.RenewedOn, _ = domain.ParseDate(on)
		r.NewExpiryDate, _ = domain.ParseDate(ne)
		r.CreatedAt = parseTime(created)
		out = append(out, r)
	}
	return out, rows.Err()
}
