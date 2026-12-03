package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/AnhTuan2111/nichegraph/internal/store/db"
)

// SaveAnswer records the answer a Run wrote and the threads it cites, in one transaction (issue #52). An empty text
// is an answer too: no thread was found for the question.
func (s *Store) SaveAnswer(ctx context.Context, runID int64, text string, at int64,
	sources []db.AddAnswerSourceParams,
) error {
	return s.Tx(ctx, func(q *db.Queries) error {
		if err := q.SetRunAnswer(ctx, db.SetRunAnswerParams{
			Answer: sql.NullString{String: text, Valid: true}, AnsweredAt: NullInt64(at), ID: runID,
		}); err != nil {
			return fmt.Errorf("storing the answer: %w", err)
		}

		for _, src := range sources {
			src.RunID = runID

			if err := q.AddAnswerSource(ctx, src); err != nil {
				return fmt.Errorf("storing the answer's source %d: %w", src.Number, err)
			}
		}

		return nil
	})
}
