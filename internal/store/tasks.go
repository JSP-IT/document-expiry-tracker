package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
)

// Task statuses in the other app, as last told.
const (
	TaskOpen      = "open"
	TaskDone      = "done"
	TaskCancelled = "cancelled"
)

// DocumentTask is a document's renewal sent as a task to another JSP-IT Business Suite app.
type DocumentTask struct {
	DocumentID int64
	ExpiryDate domain.Date // the expiry date the renewal was for
	App        string      // the other app's id, such as business-checklists
	AppName    string
	TaskID     string
	TaskURL    string // an http or https address, or ""
	Title      string // the task's title as sent the first time
	SentAt     time.Time
	SentBy     string    // the name of the user who sent it, or ""
	Status     string    // "", TaskOpen, TaskDone or TaskCancelled
	DoneAt     time.Time // zero unless done (and told when)
	CheckedAt  time.Time // when the status was last asked; zero: never
	Demo       bool      // example data: never asked about
	SendKey    string    // the idempotency key it was sent with; "": the earlier form, without the time the document was added
}

// Final tells whether the task's status no longer changes.
func (t DocumentTask) Final() bool { return t.Status == TaskDone || t.Status == TaskCancelled }

// DocumentTasks returns the tasks sent of a document's renewals: the latest expiry date first, then by app name.
func (s *Store) DocumentTasks(ctx context.Context, docID int64) ([]DocumentTask, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT t.document_id, t.expiry_date, t.app, t.app_name, t.task_id, t.task_url, t.title,
		t.sent_at, COALESCE(u.name, ''), t.status, t.done_at, t.status_checked_at, t.demo, t.send_key
		FROM document_tasks t LEFT JOIN users u ON u.id = t.sent_by
		WHERE t.document_id = ? ORDER BY t.expiry_date DESC, t.app_name, t.app`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DocumentTask
	for rows.Next() {
		var t DocumentTask
		var expiry string
		var sent, done, checked sql.NullString
		if err := rows.Scan(&t.DocumentID, &expiry, &t.App, &t.AppName, &t.TaskID, &t.TaskURL, &t.Title, &sent, &t.SentBy,
			&t.Status, &done, &checked, &t.Demo, &t.SendKey); err != nil {
			return nil, err
		}
		t.ExpiryDate, _ = domain.ParseDate(expiry)
		t.SentAt, t.DoneAt, t.CheckedAt = parseTime(sent), parseTime(done), parseTime(checked)
		out = append(out, t)
	}
	return out, rows.Err()
}

// SaveDocumentTask records a renewal sent as a task by the user by. The same task again (a repeated idempotency key)
// keeps the title, time, person and status of the first sending; a new task there (the old one was deleted)
// replaces the record. It returns ErrNotFound when the document no longer exists.
func (s *Store) SaveDocumentTask(ctx context.Context, t DocumentTask, by int64) error {
	var exists int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM documents WHERE id = ?", t.DocumentID).Scan(&exists)
	if err != nil {
		return err
	}
	if exists == 0 {
		return ErrNotFound
	}
	// In an upsert, the columns name the row as it was; excluded.* the new values.
	_, err = s.db.ExecContext(ctx, `INSERT INTO document_tasks (document_id, expiry_date, app, app_name, task_id, task_url, title,
		sent_at, sent_by, send_key) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (document_id, expiry_date, app) DO UPDATE SET app_name = excluded.app_name, task_id = excluded.task_id,
			task_url = excluded.task_url, send_key = excluded.send_key,
			title = CASE WHEN task_id = excluded.task_id THEN title ELSE excluded.title END,
			sent_at = CASE WHEN task_id = excluded.task_id THEN sent_at ELSE excluded.sent_at END,
			sent_by = CASE WHEN task_id = excluded.task_id THEN sent_by ELSE excluded.sent_by END,
			status = CASE WHEN task_id = excluded.task_id THEN status ELSE '' END,
			done_at = CASE WHEN task_id = excluded.task_id THEN done_at ELSE NULL END,
			status_checked_at = CASE WHEN task_id = excluded.task_id THEN status_checked_at ELSE NULL END,
			demo = CASE WHEN task_id = excluded.task_id THEN demo ELSE 0 END`,
		t.DocumentID, t.ExpiryDate.String(), t.App, t.AppName, t.TaskID, t.TaskURL, t.Title, s.nowText(), nullID(by), t.SendKey)
	return err
}

// SetDocumentTaskChecked records that the status of a task was asked about at at.
func (s *Store) SetDocumentTaskChecked(ctx context.Context, t DocumentTask, at time.Time) error {
	_, err := s.db.ExecContext(ctx, "UPDATE document_tasks SET status_checked_at = ? WHERE document_id = ? AND expiry_date = ? AND app = ?",
		at.UTC().Format(time.RFC3339), t.DocumentID, t.ExpiryDate.String(), t.App)
	return err
}

// SetDocumentTaskStatus records a task's status in its app (doneAt only for a done task). It reports whether
// anything changed.
func (s *Store) SetDocumentTaskStatus(ctx context.Context, t DocumentTask, status string, doneAt time.Time) (bool, error) {
	var done any
	if status == TaskDone && !doneAt.IsZero() {
		done = doneAt.UTC().Format(time.RFC3339)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE document_tasks SET status = ?, done_at = ?
		WHERE document_id = ? AND expiry_date = ? AND app = ? AND task_id = ? AND (status != ? OR done_at IS NOT ?)`,
		status, done, t.DocumentID, t.ExpiryDate.String(), t.App, t.TaskID, status, done)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
