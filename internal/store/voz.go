package store

import (
	"context"
	"database/sql"
	"encoding/json"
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

// LockVozIndex waits until no other Run builds or refreshes the title index and returns the function that lets the
// next one in. The index is shared by every Topic and two Topics may run at once, so a Run reads the sitemap record,
// clears, adds and records under this lock, and reads the record only once it holds it (CodeRabbit on #50).
func (s *Store) LockVozIndex(ctx context.Context) (func(), error) {
	select {
	case s.vozIndex <- struct{}{}:
		return func() { <-s.vozIndex }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting for the Voz title index: %w", ctx.Err())
	}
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
// while it downloads and the database is not held for the whole build. A thread is keyed by its id (the FTS5 rowid),
// so a thread added again replaces its row: a refresh cut off after it stored a part reads that part again without
// adding its threads twice (CodeRabbit on #50).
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
	stmt, err := tx.PrepareContext(ctx, `INSERT OR REPLACE INTO voz_titles (rowid, title) VALUES (?, ?)`)
	if err != nil {
		return fmt.Errorf("preparing the title insert: %w", err)
	}

	defer func() { _ = stmt.Close() }()

	for _, t := range titles {
		if _, err := stmt.ExecContext(ctx, t.ThreadID, t.Title); err != nil {
			return fmt.Errorf("adding thread %d to the title index: %w", t.ThreadID, err)
		}
	}

	return nil
}

// RemoveVozTitles takes threads out of the title index. A Run removes the threads Voz answered 404 for, so later
// searches reach the threads ranked after them instead of reading the gone ones again (CodeRabbit on #50). A thread
// removed is not found again if Voz shows it later: a refresh adds only threads newer than the last it read.
func (s *Store) RemoveVozTitles(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}

	encoded, err := json.Marshal(ids)
	if err != nil {
		return fmt.Errorf("encoding the threads to remove: %w", err)
	}

	if _, err := s.sql.ExecContext(ctx, `DELETE FROM voz_titles WHERE rowid IN (SELECT value FROM json_each(?))`,
		string(encoded)); err != nil {
		return fmt.Errorf("removing threads from the Voz title index: %w", err)
	}

	return nil
}

// SearchVozTitles returns at most limit threads for a keyword already folded into words (voz.Fold), leaving out the
// threads in skip: first those whose title holds the words as a phrase, then, when that finds fewer than limit, those
// holding all the words anywhere. Each group is ranked by BM25, then newest first. The threads in skip are left out
// before the limit applies, so a keyword whose best threads a Topic already holds still brings the next ones
// (CodeRabbit on #50). Measured on 30 questions on 2026-12-02: a phrase finds the threads that ask what the keyword
// says ("chon crf hay wr"), and the words find the rest ("thue nha sai gon" found nothing as a phrase)
// (docs/research/2026-12-02-reading-voz.md).
func (s *Store) SearchVozTitles(ctx context.Context, words []string, limit int, skip []int64) ([]VozTitle, error) {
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

	// The second query leaves out what the first found too, so its limit counts only threads not found yet.
	left := append([]int64(nil), skip...)

	var out []VozTitle

	for _, q := range queries {
		if len(out) >= limit {
			break
		}

		found, err := s.matchVozTitles(ctx, q, left, limit-len(out))
		if err != nil {
			return nil, err
		}

		for _, t := range found {
			out = append(out, t)
			left = append(left, t.ThreadID)
		}
	}

	return out, nil
}

// SearchVozTitlesAny returns at most limit threads whose title holds any of the words, already folded, ranked by BM25
// and newest first among equals: the search the answer makes with the question's own words (issue #52; #48 item 1),
// as index_or did in the quick answer measured on 2026-12-02 (.tmp/sources/fast_answer2.py). Words of one letter are
// left out, as there, since they match nearly every title.
func (s *Store) SearchVozTitlesAny(ctx context.Context, words []string, limit int) ([]VozTitle, error) {
	seen := map[string]bool{}

	var quoted []string

	for _, w := range words {
		if len([]rune(w)) < 2 || seen[w] {
			continue
		}

		seen[w] = true
		quoted = append(quoted, ftsString(w))
	}

	if len(quoted) == 0 || limit <= 0 {
		return nil, nil
	}

	return s.matchVozTitles(ctx, strings.Join(quoted, " OR "), nil, limit)
}

func (s *Store) matchVozTitles(ctx context.Context, match string, skip []int64, limit int) ([]VozTitle, error) {
	ids, err := json.Marshal(nonNil(skip))
	if err != nil {
		return nil, fmt.Errorf("encoding the threads to leave out: %w", err)
	}

	rows, err := s.sql.QueryContext(ctx, `SELECT rowid, title FROM voz_titles
		WHERE voz_titles MATCH ? AND rowid NOT IN (SELECT value FROM json_each(?))
		ORDER BY bm25(voz_titles), rowid DESC LIMIT ?`, match, string(ids), limit)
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

// nonNil turns a nil slice into an empty one, so it encodes as [] rather than null.
func nonNil(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}

	return ids
}
