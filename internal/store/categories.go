package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
)

// Category groups documents and gives them default reminders and a default renewal period.
type Category struct {
	ID            int64
	Name          string
	Description   string
	ReminderDays  []int
	RenewalMonths int // 0: not renewed on a fixed cycle
	Documents     int // number of documents (not archived)
}

// ErrCategoryTaken is returned when another category has the name.
var ErrCategoryTaken = errors.New("a category with this name already exists")

// Categories lists the categories by name, with their document counts.
func (s *Store) Categories(ctx context.Context) ([]Category, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.id, c.name, c.description, c.reminder_days, c.renewal_months,
		(SELECT COUNT(*) FROM documents d WHERE d.category_id = c.id AND d.archived = 0)
		FROM categories c ORDER BY c.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Category
	for rows.Next() {
		var c Category
		var days string
		if err := rows.Scan(&c.ID, &c.Name, &c.Description, &days, &c.RenewalMonths, &c.Documents); err != nil {
			return nil, err
		}
		c.ReminderDays, _ = domain.ParseReminderDays(days)
		out = append(out, c)
	}
	return out, rows.Err()
}

// CategoryByID returns a category.
func (s *Store) CategoryByID(ctx context.Context, id int64) (Category, error) {
	var c Category
	var days string
	err := s.db.QueryRowContext(ctx, "SELECT id, name, description, reminder_days, renewal_months FROM categories WHERE id = ?", id).
		Scan(&c.ID, &c.Name, &c.Description, &days, &c.RenewalMonths)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	c.ReminderDays, _ = domain.ParseReminderDays(days)
	return c, err
}

// SaveCategory creates (ID 0) or updates a category and returns its ID.
func (s *Store) SaveCategory(ctx context.Context, c Category) (int64, error) {
	days := domain.FormatReminderDays(c.ReminderDays)
	var err error
	if c.ID == 0 {
		var res sql.Result
		res, err = s.db.ExecContext(ctx, "INSERT INTO categories (name, description, reminder_days, renewal_months) VALUES (?, ?, ?, ?)",
			strings.TrimSpace(c.Name), strings.TrimSpace(c.Description), days, c.RenewalMonths)
		if err == nil {
			c.ID, err = res.LastInsertId()
		}
	} else {
		var res sql.Result
		res, err = s.db.ExecContext(ctx, "UPDATE categories SET name = ?, description = ?, reminder_days = ?, renewal_months = ? WHERE id = ?",
			strings.TrimSpace(c.Name), strings.TrimSpace(c.Description), days, c.RenewalMonths, c.ID)
		if err == nil {
			if n, _ := res.RowsAffected(); n == 0 {
				return 0, ErrNotFound
			}
		}
	}
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return 0, ErrCategoryTaken
	}
	return c.ID, err
}

// DeleteCategory removes a category. Its documents keep their data but lose the category.
func (s *Store) DeleteCategory(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM categories WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
