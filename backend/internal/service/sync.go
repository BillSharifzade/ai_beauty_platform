package service

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/db"
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/ingest"
	"beauty-ai/internal/profile"
	"beauty-ai/internal/source"
	"bytes"
	"context"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.uber.org/zap"
)

// syncTick is how often the scheduler looks for work. Each source declares its
// own interval; this only bounds how late a due source can start.
const syncTick = time.Minute

func (s *Service) runSyncLoop(ctx context.Context) {
	ticker := time.NewTicker(syncTick)
	defer ticker.Stop()

	// What runs out when, from the purchases: once at start and then once a
	// day. Cheap — one statement over a year of receipts — and the banners
	// read the table, not the receipts.
	var lifecycleRan time.Time
	rebuild := func() {
		if time.Since(lifecycleRan) < 24*time.Hour {
			return
		}
		lifecycleRan = time.Now()
		if n, err := s.RebuildLifecycles(ctx); err != nil {
			s.log.Warn("lifecycle rebuild", zap.Error(err))
		} else {
			s.log.Info("lifecycles rebuilt", zap.Int("rows", n))
		}
	}
	rebuild()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rebuild()
			s.syncDueSources(ctx)
			s.enrichPendingSources(ctx)
		}
	}
}

// enrichPendingSources reads whatever arrived since the last tick.
//
// This is deliberately not chained onto the end of a sync. Products reach the
// catalogue by more than one road — a scheduled pull, a CSV an admin uploads,
// a seed — and hanging the work off one of them leaves the others unread. It
// is also slow and priced, so an admin uploading a file would have waited
// minutes for their HTTP response while a model read four thousand names.
//
// Asking the table what still needs reading, on a timer, covers every road and
// heals by itself: a pass that dies halfway leaves the rest of the queue
// exactly where it was.
func (s *Service) enrichPendingSources(ctx context.Context) {
	if !s.light.Enabled() {
		return
	}

	// The product cards, for whatever in-stock good arrived or changed
	// since the last tick. Bounded per tick so a fresh catalogue is read
	// over hours of ticks rather than in one call that holds the loop;
	// the whole catalogue at once, any stock, is `go run ./cmd/profile -all`.
	s.profilePending(ctx)

	for _, src := range s.sources.All() {
		pending, err := s.store.CountPendingEnrichment(ctx, src.ID)
		if err != nil {
			s.log.Warn("failed to count products awaiting structure",
				zap.String("source", src.Code),
				zap.Error(err),
			)
			continue
		}

		// Two queues, one pass, and both have to be asked.
		//
		// This gate used to read the structural queue alone, which was correct
		// while that was the only work there was. It stopped being correct the
		// moment a second reading arrived: a catalogue fully structured and
		// entirely untranslated reports nothing pending and is skipped
		// forever, so the Tajik columns would have filled up only for shops
		// that happened to receive new products.
		untranslated, err := s.store.CountPendingTranslation(ctx, src.ID)
		if err != nil {
			s.log.Warn("failed to count products awaiting a tajik name",
				zap.String("source", src.Code),
				zap.Error(err),
			)
		}

		// And a third queue, for the same reason as the second. A catalogue
		// that arrives already structured — the real one, whose shop says what
		// each product is — skips the structural pass, and the embedding used
		// to be computed only inside that pass. Forty-four thousand rows with
		// a type, a brand and no vector, and semantic search silently matching
		// nothing.
		unembedded, err := s.countPendingEmbedding(ctx, src.ID)
		if err != nil {
			s.log.Warn("failed to count products awaiting an embedding",
				zap.String("source", src.Code),
				zap.Error(err),
			)
		}

		if pending == 0 && untranslated == 0 && unembedded == 0 {
			continue
		}

		s.log.Info("reading new products",
			zap.String("source", src.Code),
			zap.Int64("pending", pending),
			zap.Int64("untranslated", untranslated),
			zap.Int64("unembedded", unembedded),
		)

		run, err := s.enrichSource(ctx, src.ID)
		if err != nil {
			s.log.Warn("enrichment pass failed",
				zap.String("source", src.Code),
				zap.Error(err),
			)
			continue
		}

		s.log.Info("products read",
			zap.String("source", src.Code),
			zap.Int64("read", run.Read),
			zap.Int64("typed", run.Typed),
			zap.Int64("embedded", run.Embedded),
			zap.Int64("types", run.Types),
			zap.Int64("translated", run.Translated),
			zap.Int64("tajik_named", run.TajikNamed),
			zap.String("took", run.Took),
		)
	}
}

func (s *Service) syncDueSources(ctx context.Context) {
	connections, err := s.store.ListSourceConnections(ctx)
	if err != nil {
		s.log.Warn("failed to list connections", zap.Error(err))
		return
	}

	for _, conn := range connections {
		// A CSV is uploaded by hand; there is nowhere to poll.
		if conn.Kind == sqlc.ConnectionKindCsv {
			continue
		}
		if !s.syncIsDue(ctx, conn) {
			continue
		}

		if _, err := s.SyncSource(ctx, conn.SourceID); err != nil && !errors.Is(err, db.ErrSyncBusy) {
			s.log.Warn("scheduled sync failed",
				zap.Int16("source_id", conn.SourceID),
				zap.Error(err),
			)
		}
	}
}

func (s *Service) syncIsDue(ctx context.Context, conn sqlc.SourceConnection) bool {
	state, err := s.store.GetSyncState(ctx, conn.SourceID)
	if err != nil {
		// No state yet means the source has never synced.
		return errors.Is(err, pgx.ErrNoRows)
	}
	if !state.LastRunAt.Valid {
		return true
	}

	interval := time.Duration(conn.SyncIntervalSeconds) * time.Second
	return time.Since(state.LastRunAt.Time) >= interval
}

// SyncSource pulls a shop's catalogue and makes our copy match it. It is safe
// to call from the scheduler and from the admin panel at the same time: the
// second caller is turned away by the advisory lock rather than queued.
func (s *Service) SyncSource(ctx context.Context, sourceID int16) (*dto.SyncRun, error) {
	started := time.Now()

	src, ok := s.sources.ByID(sourceID)
	if !ok {
		return nil, apperr.NotFound("источник не найден")
	}

	conn, err := s.store.GetSourceConnection(ctx, sourceID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.BadRequest("у источника не настроено подключение")
		}
		return nil, apperr.Internal("failed to read the connection", err)
	}

	rows, err := s.fetch(ctx, conn)
	if err != nil {
		return s.finishSync(ctx, sourceID, started, sqlc.SyncStatusFailed, "", db.SyncResult{}, err)
	}

	return s.applyRows(ctx, src, started, conn, rows)
}

// applyRows is shared by the scheduler and by a CSV upload: everything after
// "we have the shop's rows in hand" is identical.
func (s *Service) applyRows(
	ctx context.Context,
	src source.Source,
	started time.Time,
	conn sqlc.SourceConnection,
	rows []ingest.Row,
) (*dto.SyncRun, error) {
	rows = ingest.Normalise(rows)
	hash := ingest.PayloadHash(rows)

	// The cheap gate. An unchanged payload means the diff, the writes and the
	// index churn are all skipped.
	if state, err := s.store.GetSyncState(ctx, conn.SourceID); err == nil && state.PayloadHash == hash {
		return s.finishSync(ctx, conn.SourceID, started, sqlc.SyncStatusUnchanged, hash, db.SyncResult{
			Seen: int64(len(rows)),
		}, nil)
	}

	result, err := s.store.ApplyCatalogue(ctx, conn.SourceID, rows, db.DefaultDeleteGuard())
	switch {
	case errors.Is(err, db.ErrSyncBusy):
		return nil, apperr.Conflict("этот источник уже синхронизируется")
	case errors.Is(err, db.ErrDeleteGuard):
		return s.finishSync(ctx, conn.SourceID, started, sqlc.SyncStatusBlocked, "", result, err)
	case err != nil:
		return s.finishSync(ctx, conn.SourceID, started, sqlc.SyncStatusFailed, "", result, err)
	}

	// Newly arrived products carry no tags, so the search would only find them
	// by name until the next manual enrichment.
	if result.Inserted > 0 {
		if _, err := s.store.ApplyRules(ctx, conn.SourceID); err != nil {
			s.log.Warn("failed to tag new products",
				zap.String("source", src.Code),
				zap.Error(err),
			)
		}
	}

	return s.finishSync(ctx, conn.SourceID, started, sqlc.SyncStatusOk, hash, result, nil)
}

func (s *Service) finishSync(
	ctx context.Context,
	sourceID int16,
	started time.Time,
	status sqlc.SyncStatus,
	hash string,
	result db.SyncResult,
	cause error,
) (*dto.SyncRun, error) {
	message := ""
	if cause != nil {
		message = cause.Error()
	}

	var okAt pgtype.Timestamptz
	if status == sqlc.SyncStatusOk || status == sqlc.SyncStatusUnchanged {
		okAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
	}

	// A failed run keeps the previous payload hash: otherwise the next run
	// would compare against an empty string and always look changed.
	saveHash := hash
	if saveHash == "" {
		if previous, err := s.store.GetSyncState(ctx, sourceID); err == nil {
			saveHash = previous.PayloadHash
		}
	}

	err := s.store.SaveSyncState(ctx, sqlc.SaveSyncStateParams{
		SourceID:     sourceID,
		PayloadHash:  saveHash,
		LastOkAt:     okAt,
		LastError:    message,
		RowsSeen:     result.Seen,
		RowsInserted: result.Inserted,
		RowsUpdated:  result.Updated,
		RowsDeleted:  result.Deleted,
	})
	if err != nil {
		s.log.Warn("failed to save sync state", zap.Error(err))
	}

	_, err = s.store.RecordSyncRun(ctx, sqlc.RecordSyncRunParams{
		SourceID:     sourceID,
		Status:       status,
		StartedAt:    pgtype.Timestamptz{Time: started, Valid: true},
		RowsSeen:     result.Seen,
		RowsInserted: result.Inserted,
		RowsUpdated:  result.Updated,
		RowsDeleted:  result.Deleted,
		Error:        message,
	})
	if err != nil {
		s.log.Warn("failed to record sync run", zap.Error(err))
	}

	run := &dto.SyncRun{
		Status:   string(status),
		Seen:     result.Seen,
		Inserted: result.Inserted,
		Updated:  result.Updated,
		Deleted:  result.Deleted,
		Took:     time.Since(started).Round(time.Millisecond).String(),
		Error:    message,
	}

	if cause != nil {
		s.log.Warn("sync did not complete",
			zap.Int16("source_id", sourceID),
			zap.String("status", string(status)),
			zap.Error(cause),
		)
		if errors.Is(cause, db.ErrDeleteGuard) {
			return run, apperr.Conflict(
				"синхронизация остановлена: источник хотел удалить слишком большую часть каталога",
			)
		}
		return run, apperr.Unavailable("не удалось синхронизировать источник", cause)
	}

	return run, nil
}

func (s *Service) fetch(ctx context.Context, conn sqlc.SourceConnection) ([]ingest.Row, error) {
	settings, err := decodeSettings(conn.Settings)
	if err != nil {
		return nil, err
	}

	credential, err := s.secrets.Open(conn.Secret)
	if err != nil {
		return nil, fmt.Errorf("read the stored credential: %w", err)
	}

	switch conn.Kind {
	case sqlc.ConnectionKindPostgres:
		return ingest.FetchPostgres(ctx, credential, settings)
	case sqlc.ConnectionKindApi:
		return ingest.FetchAPI(ctx, credential, settings)
	case sqlc.ConnectionKindCsv:
		return nil, fmt.Errorf("a CSV source is uploaded, not polled")
	default:
		return nil, fmt.Errorf("unknown connection kind: %s", conn.Kind)
	}
}

// ImportCSV runs the same diff as a scheduled sync over an uploaded file.
func (s *Service) ImportCSV(ctx context.Context, sourceID int16, body []byte) (*dto.SyncRun, error) {
	started := time.Now()

	src, ok := s.sources.ByID(sourceID)
	if !ok {
		return nil, apperr.NotFound("источник не найден")
	}

	conn, err := s.store.GetSourceConnection(ctx, sourceID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.BadRequest("у источника не настроено подключение")
		}
		return nil, apperr.Internal("failed to read the connection", err)
	}

	settings, err := decodeSettings(conn.Settings)
	if err != nil {
		return nil, apperr.BadRequest(err.Error())
	}

	rows, err := ingest.ParseCSV(bytes.NewReader(body), settings.Mapping)
	if err != nil {
		return nil, apperr.BadRequest(fmt.Sprintf("не удалось разобрать файл: %v", err))
	}

	return s.applyRows(ctx, src, started, conn, rows)
}

func decodeSettings(raw []byte) (ingest.Settings, error) {
	var settings ingest.Settings
	if len(raw) == 0 {
		return settings, fmt.Errorf("connection has no settings")
	}
	if err := json.Unmarshal(raw, &settings); err != nil {
		return settings, fmt.Errorf("decode settings: %w", err)
	}
	return settings, nil
}

// profileTick is how many goods one tick of the sync loop reads into cards.
const profileTick = 60

// profilePausedEnv stops the background card pass. Set it when the light
// model is on a metered or per-day-capped key: sixty cards an hour is the
// whole free quota before a single buyer has asked anything.
const profilePausedEnv = "BAI_PROFILE__PAUSED"

func (s *Service) profilePending(ctx context.Context) {
	if v := strings.ToLower(os.Getenv(profilePausedEnv)); v == "1" || v == "true" || v == "yes" {
		return
	}
	p := profile.New(s.store.Pool(), s.light, s.log)
	p.Workers = 2
	for _, src := range s.sources.Live() {
		f := profile.Filter{Source: src.ID, InStock: true, Limit: profileTick}
		pending, err := p.Pending(ctx, f)
		if err != nil {
			s.log.Warn("failed to count goods awaiting a card", zap.String("source", src.Code), zap.Error(err))
			continue
		}
		if len(pending) == 0 {
			continue
		}
		stats, err := p.Run(ctx, f, nil)
		if err != nil {
			s.log.Warn("card pass failed", zap.String("source", src.Code), zap.Error(err))
			continue
		}
		s.log.Info("product cards written",
			zap.String("source", src.Code),
			zap.Int("read", stats.Read), zap.Int("written", stats.Written),
			zap.Int("failed", stats.Failed), zap.String("took", stats.Took.Round(time.Second).String()))
	}
}
