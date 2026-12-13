package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/JSP-IT/document-expiry-tracker/internal/domain"
)

// Documents made by other JSP-IT Business Suite apps (POST /api/suite/documents) and their status for those apps
// (GET /api/suite/documents?ids=).

// ErrKeyReused is returned when a person's idempotency key was used before with another request.
var ErrKeyReused = errors.New("the idempotency key was used with another request")

// CreateSuiteDocument adds a document that another suite app made for the user by, with its source. With a key,
// it is one transaction with the key: when by has made a document with the same key before, nothing is added and
// that document's ID is returned with replayed true, or ErrKeyReused when that request's fingerprint was another.
// A key whose document has been deleted can make a new one.
func (s *Store) CreateSuiteDocument(ctx context.Context, in DocumentInput, src DocumentSource, by int64, key, fingerprint string) (id int64, replayed bool, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if key != "" {
			var stored string
			err := tx.QueryRowContext(ctx, "SELECT id, suite_fingerprint FROM documents WHERE created_by = ? AND suite_key = ?", by, key).
				Scan(&id, &stored)
			switch {
			case err == nil && stored == fingerprint:
				replayed = true
				return nil
			case err == nil:
				return ErrKeyReused
			case !errors.Is(err, sql.ErrNoRows):
				return err
			}
		}
		var k any
		if key != "" {
			k = key
		}
		now := s.nowText()
		res, err := tx.ExecContext(ctx, `INSERT INTO documents (title, category_id, identifier, owner, responsible_user_id, issuer,
			issue_date, expiry_date, reminder_days, renewal_months, reference, notes, extra_recipients, confidential,
			created_at, updated_at, created_by, updated_by, source_app, source_title, source_url, suite_key, suite_fingerprint)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			append(in.args(), now, now, nullID(by), nullID(by), src.App, src.Title, src.URL, k, fingerprint)...)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return 0, false, err
	}
	return id, replayed, nil
}

// DocumentsByIDs returns the documents with the given IDs that the viewer may see, in the order of ids. IDs of
// documents that do not exist or are not visible are left out.
func (s *Store) DocumentsByIDs(ctx context.Context, ids []int64, v Viewer) ([]Document, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(ids)), ", ")
	args := make([]any, 0, len(ids)+1)
	for _, id := range ids {
		args = append(args, id)
	}
	clause, vargs := v.clause()
	rows, err := s.db.QueryContext(ctx, documentSelect+" WHERE d.id IN ("+marks+")"+clause, append(args, vargs...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := map[int64]Document{}
	for rows.Next() {
		d, err := scanDocument(rows)
		if err != nil {
			return nil, err
		}
		byID[d.ID] = d
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Document, 0, len(byID))
	for _, id := range ids {
		if d, ok := byID[id]; ok {
			out = append(out, d)
		}
	}
	return out, nil
}

// LastRenewals returns the date of each document's latest renewal, for the documents with the given IDs that have
// been renewed.
func (s *Store) LastRenewals(ctx context.Context, ids []int64) (map[int64]domain.Date, error) {
	out := map[int64]domain.Date{}
	if len(ids) == 0 {
		return out, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(ids)), ", ")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx, "SELECT document_id, MAX(renewed_on) FROM renewals WHERE document_id IN ("+marks+") GROUP BY document_id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var on string
		if err := rows.Scan(&id, &on); err != nil {
			return nil, err
		}
		if d, err := domain.ParseDate(on); err == nil && !d.IsZero() {
			out[id] = d
		}
	}
	return out, rows.Err()
}
