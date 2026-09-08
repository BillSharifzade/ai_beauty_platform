package db

import (
	"context"
	"fmt"
)

// ApplyRules tags a source's products by the concept rules. Used by the sync
// after an import and by the assistant's self-repair; the setup page that
// once called it for every shop is gone with the demo catalogue it was for.
func (s *Store) ApplyRules(ctx context.Context, source int16) (int64, error) {
	var tagged int64
	err := s.pool.QueryRow(ctx, "SELECT enrich_apply_rules($1::smallint)", source).Scan(&tagged)
	if err != nil {
		return 0, fmt.Errorf("apply rules for source %d: %w", source, err)
	}
	return tagged, nil
}
