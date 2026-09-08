package db

import (
	"beauty-ai/internal/ingest"
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// SyncResult is what one catalogue sync changed.
type SyncResult struct {
	Seen     int64
	Inserted int64
	Updated  int64
	Deleted  int64
}

// ErrDeleteGuard means the sync would have removed an implausible share of the
// catalogue and was refused. A shop's export breaking is far more likely than
// a shop losing most of its products overnight, and we have no tests standing
// between a bad diff and the live catalogue.
var ErrDeleteGuard = errors.New("sync would remove too much of the catalogue")

// DeleteGuard bounds how much one sync may retire. Below the floor the ratio
// is ignored: a shop with nine products is allowed to drop three.
type DeleteGuard struct {
	MaxRatio float64
	Floor    int64
}

func DefaultDeleteGuard() DeleteGuard {
	return DeleteGuard{MaxRatio: 0.2, Floor: 50}
}

// ApplyCatalogue makes our copy of a shop's catalogue match what was fetched:
// new products appear, changed ones are rewritten, and ones that vanished are
// marked deleted. Everything happens in one transaction, so a failure halfway
// leaves the catalogue exactly as it was.
func (s *Store) ApplyCatalogue(
	ctx context.Context,
	sourceID int16,
	rows []ingest.Row,
	guard DeleteGuard,
) (SyncResult, error) {
	var result SyncResult
	result.Seen = int64(len(rows))

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return result, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Held for the transaction and released on commit, so two API replicas
	// cannot sync the same source at the same time.
	var locked bool
	if err := tx.QueryRow(ctx,
		"SELECT pg_try_advisory_xact_lock($1)", advisoryKey(sourceID),
	).Scan(&locked); err != nil {
		return result, fmt.Errorf("take the sync lock: %w", err)
	}
	if !locked {
		return result, ErrSyncBusy
	}

	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE staging (
			ext_id   text NOT NULL,
			name     text NOT NULL,
			price    numeric(12,2) NOT NULL,
			stock    integer NOT NULL,
			is_rx    boolean NOT NULL,
			row_hash text NOT NULL
		) ON COMMIT DROP
	`); err != nil {
		return result, fmt.Errorf("create staging: %w", err)
	}

	source := make([][]any, 0, len(rows))
	for _, r := range rows {
		source = append(source, []any{r.ExtID, r.Name, r.Price, r.Stock, r.IsRx, r.Hash()})
	}

	_, err = tx.CopyFrom(ctx,
		pgx.Identifier{"staging"},
		[]string{"ext_id", "name", "price", "stock", "is_rx", "row_hash"},
		pgx.CopyFromRows(source),
	)
	if err != nil {
		return result, fmt.Errorf("load staging: %w", err)
	}

	if _, err := tx.Exec(ctx, "CREATE INDEX ON staging (ext_id)"); err != nil {
		return result, fmt.Errorf("index staging: %w", err)
	}

	// Counted before anything is written, so the guard can refuse the whole
	// transaction rather than undo it.
	var live, doomed int64
	err = tx.QueryRow(ctx, `
		SELECT
			count(*),
			count(*) FILTER (
				WHERE NOT EXISTS (SELECT 1 FROM staging s WHERE s.ext_id = p.ext_id)
			)
		FROM products p
		WHERE p.source = $1 AND p.deleted_at IS NULL
	`, sourceID).Scan(&live, &doomed)
	if err != nil {
		return result, fmt.Errorf("count retirements: %w", err)
	}

	if blocked(doomed, live, guard) {
		return result, fmt.Errorf("%w: %d of %d products", ErrDeleteGuard, doomed, live)
	}

	err = tx.QueryRow(ctx, `
		SELECT
			count(*) FILTER (WHERE p.id IS NULL OR p.deleted_at IS NOT NULL),
			count(*) FILTER (WHERE p.id IS NOT NULL AND p.deleted_at IS NULL
			                   AND p.row_hash IS DISTINCT FROM s.row_hash)
		FROM staging s
		LEFT JOIN products p ON p.source = $1 AND p.ext_id = s.ext_id
	`, sourceID).Scan(&result.Inserted, &result.Updated)
	if err != nil {
		return result, fmt.Errorf("count changes: %w", err)
	}

	// Only rows whose fingerprint changed are rewritten: a price change on one
	// product must not touch the other fifty thousand.
	_, err = tx.Exec(ctx, `
		INSERT INTO products (source, ext_id, name, price, stock, is_rx, row_hash, synced_at)
		SELECT $1, s.ext_id, s.name, s.price, s.stock, s.is_rx, s.row_hash, now()
		FROM staging s
		ON CONFLICT (source, ext_id) DO UPDATE
		SET name       = EXCLUDED.name,
		    price      = EXCLUDED.price,
		    stock      = EXCLUDED.stock,
		    is_rx      = EXCLUDED.is_rx,
		    row_hash   = EXCLUDED.row_hash,
		    synced_at  = now(),
		    deleted_at = NULL
		WHERE products.row_hash IS DISTINCT FROM EXCLUDED.row_hash
		   OR products.deleted_at IS NOT NULL
	`, sourceID)
	if err != nil {
		return result, fmt.Errorf("upsert products: %w", err)
	}

	// Soft delete: a confirmed cart still refers to these rows, and a receipt
	// that loses its lines is worse than a catalogue that keeps a tombstone.
	tag, err := tx.Exec(ctx, `
		UPDATE products p
		SET deleted_at = now()
		WHERE p.source = $1
		  AND p.deleted_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM staging s WHERE s.ext_id = p.ext_id)
	`, sourceID)
	if err != nil {
		return result, fmt.Errorf("retire products: %w", err)
	}
	result.Deleted = tag.RowsAffected()

	if err := tx.Commit(ctx); err != nil {
		return result, fmt.Errorf("commit: %w", err)
	}
	return result, nil
}

// ErrSyncBusy means another replica holds the lock for this source.
var ErrSyncBusy = errors.New("this source is already syncing")

func blocked(doomed, live int64, guard DeleteGuard) bool {
	if doomed == 0 || live == 0 {
		return false
	}
	if doomed <= guard.Floor {
		return false
	}
	return float64(doomed)/float64(live) > guard.MaxRatio
}

// advisoryKey keeps source locks in their own numeric space so they cannot
// collide with any other advisory lock the application might take later.
func advisoryKey(sourceID int16) int64 {
	const namespace = int64(9_100_000)
	return namespace + int64(sourceID)
}
