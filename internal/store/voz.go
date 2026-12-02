package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/AnhTuan2111/nichegraph/internal/store/db"
)

// VozTitle is one thread of the Voz title index: its id and its title folded as Voz spells it in URLs.
type VozTitle struct {
	ThreadID int64
	Title    string
}

// VozSitemap returns the record of the last read of Voz's sitemap, and false when the index was never built.
func (s *Store) VozSitemap(ctx context.Context) (db.VozSitemap, bool, error) {
	m, err := s.GetVozSitemap(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return db.VozSitemap{}, false, nil
	}

	if err != nil {
		return db.VozSitemap{}, false, fmt.Errorf("reading the Voz sitemap record: %w", err)
	}

	return m, true, nil
}

// ClearVozTitles empties the title index before it is built again from the sitemap's first part.
func (s *Store) ClearVozTitles(ctx context.Context) error {
	if _, err := s.sql.ExecContext(ctx, `DELETE FROM voz_titles`); err != nil {
		return fmt.Errorf("clearing the Voz title index: %w", err)
	}

	return nil
}

// AddVozTitles adds threads to the title index in one transaction, one sitemap part at a time, so the index grows
// while it downloads and the database is not held for the whole build.
func (s *Store) AddVozTitles(ctx context.Context, titles []VozTitle) error {
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning a transaction: %w", err)
	}

	if err := addVozTitles(ctx, tx, titles); err != nil {
		return errors.Join(err, tx.Rollback())
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing the titles: %w", err)
	}

	return nil
}

func addVozTitles(ctx context.Context, tx *sql.Tx, titles []VozTitle) error {
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO voz_titles (title, thread_id) VALUES (?, ?)`)
	if err != nil {
		return fmt.Errorf("preparing the title insert: %w", err)
	}

	defer func() { _ = stmt.Close() }()

	for _, t := range titles {
		if _, err := stmt.ExecContext(ctx, t.Title, t.ThreadID); err != nil {
			return fmt.Errorf("adding thread %d to the title index: %w", t.ThreadID, err)
		}
	}

	return nil
}

// SearchVozTitles returns at most limit threads for a keyword already folded into words (voz.Fold): first those whose
// title holds the words as a phrase, then, when that finds fewer than limit, those holding all the words anywhere.
// Each group is ranked by BM25, then newest first. Measured on 30 questions on 2026-12-02: a phrase finds the threads
// that ask what the keyword says ("chon crf hay wr"), and the words find the rest ("thue nha sai gon" found nothing as
// a phrase) (docs/research/2026-12-02-reading-voz.md).
func (s *Store) SearchVozTitles(ctx context.Context, words []string, limit int) ([]VozTitle, error) {
	if len(words) == 0 || limit <= 0 {
		return nil, nil
	}

	// Each word is an FTS5 string, so no word is read as an operator or a column name; a Run folds them to [a-z0-9].
	queries := []string{ftsString(strings.Join(words, " "))}

	if len(words) > 1 {
		quoted := make([]string, 0, len(words))
		for _, w := range words {
			quoted = append(quoted, ftsString(w))
		}

		queries = append(queries, strings.Join(quoted, " "))
	}

	var (
		out  []VozTitle
		seen = map[int64]bool{}
	)

	for _, q := range queries {
		if len(out) >= limit {
			break
		}

		found, err := s.matchVozTitles(ctx, q, limit)
		if err != nil {
			return nil, err
		}

		for _, t := range found {
			if !seen[t.ThreadID] && len(out) < limit {
				seen[t.ThreadID] = true
				out = append(out, t)
			}
		}
	}

	return out, nil
}

func (s *Store) matchVozTitles(ctx context.Context, match string, limit int) ([]VozTitle, error) {
	rows, err := s.sql.QueryContext(ctx,
		`SELECT thread_id, title FROM voz_titles WHERE voz_titles MATCH ? ORDER BY bm25(voz_titles), thread_id DESC LIMIT ?`,
		match, limit)
	if err != nil {
		return nil, fmt.Errorf("searching the Voz title index for %s: %w", match, err)
	}

	defer func() { _ = rows.Close() }()

	var out []VozTitle

	for rows.Next() {
		var t VozTitle
		if err := rows.Scan(&t.ThreadID, &t.Title); err != nil {
			return nil, fmt.Errorf("reading a Voz title: %w", err)
		}

		out = append(out, t)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the Voz titles: %w", err)
	}

	return out, nil
}

// ftsString writes s as an FTS5 string: in double quotes, a double quote inside doubled (sqlite.org/fts5.html, 3.1,
// "FTS5 Strings").
func ftsString(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}
