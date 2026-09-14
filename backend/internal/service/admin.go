package service

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/ingest"
	"beauty-ai/internal/secret"
	"beauty-ai/internal/source"
	"context"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"
)

const (
	defaultSyncInterval int32 = 300
	maxCatalogueLimit   int32 = 200
	syncRunHistory      int32 = 20
)

// visibleSources is the single place that answers "which shops may this admin
// touch". Every admin endpoint goes through it, so there is one rule to get
// right instead of one per handler.
//
// A superadmin sees everything. A local admin sees the shops they own plus the
// ones a superadmin granted them. Anyone else sees nothing.
func (s *Service) visibleSources(ctx context.Context, userID int64) ([]source.Source, error) {
	role, err := s.UserRole(ctx, userID)
	if err != nil {
		return nil, err
	}

	all := s.sources.All()

	switch role {
	case dto.RoleSuperadmin:
		return all, nil
	case dto.RoleAdmin:
	default:
		return nil, apperr.Forbidden("недостаточно прав")
	}

	allowed, err := s.store.ListAccessibleSourceIDs(ctx, userID)
	if err != nil {
		return nil, apperr.Internal("failed to read access", err)
	}

	out := make([]source.Source, 0, len(allowed))
	for _, src := range all {
		if slices.Contains(allowed, src.ID) {
			out = append(out, src)
		}
	}
	return out, nil
}

// requireSource is visibleSources narrowed to one shop. It answers 404 rather
// than 403 for a shop the admin cannot see: whether it exists is itself
// information they are not entitled to.
func (s *Service) requireSource(ctx context.Context, userID int64, sourceID int16) (source.Source, error) {
	visible, err := s.visibleSources(ctx, userID)
	if err != nil {
		return source.Source{}, err
	}

	for _, src := range visible {
		if src.ID == sourceID {
			return src, nil
		}
	}
	return source.Source{}, apperr.NotFound("источник не найден")
}

func (s *Service) ListSources(ctx context.Context, userID int64) ([]dto.SourceView, error) {
	visible, err := s.visibleSources(ctx, userID)
	if err != nil {
		return nil, err
	}

	out := make([]dto.SourceView, 0, len(visible))
	for _, src := range visible {
		out = append(out, s.sourceView(ctx, src))
	}
	return out, nil
}

func (s *Service) sourceView(ctx context.Context, src source.Source) dto.SourceView {
	view := dto.SourceView{
		ID:          src.ID,
		Code:        src.Code,
		Name:        src.Name,
		Category:    src.Category,
		Description: src.Description,
		Disclaimer:  src.Disclaimer,
		ExcludeRx:   src.ExcludeRx,
		Status:      dto.SourceStatus(src.Status),
	}

	if counts, err := s.store.CountSourceProducts(ctx, src.ID); err == nil {
		view.Products = counts.Live
		view.Tagged = counts.Tagged
		view.Retired = counts.Retired
	}

	if conn, err := s.store.GetSourceConnection(ctx, src.ID); err == nil {
		view.Connection = s.connectionView(conn)
	}

	if state, err := s.store.GetSyncState(ctx, src.ID); err == nil {
		sync := &dto.SyncState{
			LastError: state.LastError,
			Seen:      state.RowsSeen,
			Inserted:  state.RowsInserted,
			Updated:   state.RowsUpdated,
			Deleted:   state.RowsDeleted,
		}
		if state.LastRunAt.Valid {
			sync.LastRunAt = state.LastRunAt.Time.Format(time.RFC3339)
		}
		if state.LastOkAt.Valid {
			sync.LastOkAt = state.LastOkAt.Time.Format(time.RFC3339)
		}
		view.Sync = sync
	}

	return view
}

func (s *Service) connectionView(conn sqlc.SourceConnection) *dto.ConnectionView {
	settings, err := decodeSettings(conn.Settings)
	if err != nil {
		s.log.Warn("connection has unreadable settings",
			zap.Int16("source_id", conn.SourceID), zap.Error(err))
	}

	view := &dto.ConnectionView{
		Kind:            dto.ConnectionKind(conn.Kind),
		Table:           settings.Table,
		URL:             settings.URL,
		ItemsPath:       settings.ItemsPath,
		Mapping:         toDTOMapping(settings.Mapping),
		HasSecret:       len(conn.Secret) > 0,
		IntervalSeconds: conn.SyncIntervalSeconds,
	}

	// The credential is shown as a mask so an admin can tell one is stored,
	// and never as a value.
	if view.HasSecret {
		if plain, err := s.secrets.Open(conn.Secret); err == nil {
			view.SecretMask = secret.Mask(plain)
		} else {
			view.SecretMask = "••••••"
		}
	}

	return view
}

func toDTOMapping(m ingest.Mapping) dto.ColumnMapping {
	return dto.ColumnMapping{
		ExtID: m.ExtID, Name: m.Name, Price: m.Price, Stock: m.Stock, IsRx: m.IsRx,
	}
}

func toIngestMapping(m dto.ColumnMapping) ingest.Mapping {
	return ingest.Mapping{
		ExtID: strings.TrimSpace(m.ExtID),
		Name:  strings.TrimSpace(m.Name),
		Price: strings.TrimSpace(m.Price),
		Stock: strings.TrimSpace(m.Stock),
		IsRx:  strings.TrimSpace(m.IsRx),
	}
}

func (s *Service) CreateSource(
	ctx context.Context,
	userID int64,
	req dto.CreateSourceRequest,
) (*dto.SourceView, error) {
	role, err := s.UserRole(ctx, userID)
	if err != nil {
		return nil, err
	}
	if role != dto.RoleSuperadmin {
		return nil, apperr.Forbidden("подключать новые магазины может только суперадмин")
	}
	if err := s.validate.Struct(req); err != nil {
		return nil, apperr.FromValidator(err)
	}

	status := req.Status
	if status == "" {
		// A new shop starts invisible: it has no products yet, and an empty
		// shop in a buyer's results is worse than no shop at all.
		status = dto.SourceDraft
	}

	row, err := s.store.CreateSource(ctx, sqlc.CreateSourceParams{
		Code:        strings.ToLower(strings.TrimSpace(req.Code)),
		Name:        strings.TrimSpace(req.Name),
		Category:    strings.ToLower(strings.TrimSpace(req.Category)),
		Description: strings.TrimSpace(req.Description),
		Disclaimer:  strings.TrimSpace(req.Disclaimer),
		ExcludeRx:   req.ExcludeRx,
		Status:      sqlc.SourceStatus(status),
		OwnerID:     req.OwnerID,
	})
	if err != nil {
		return nil, apperr.Internal("failed to create the source", err)
	}

	if err := s.loadSources(ctx); err != nil {
		s.log.Warn("failed to reload sources", zap.Error(err))
	}

	view := s.sourceView(ctx, fromRow(row.ID, row.Code, row.Name, row.Category,
		row.Description, row.Disclaimer, row.ExcludeRx, string(row.Status)))
	return &view, nil
}

func fromRow(
	id int16,
	code, name, category, description, disclaimer string,
	excludeRx bool,
	status string,
) source.Source {
	return source.Source{
		ID:          id,
		Code:        code,
		Name:        name,
		Category:    category,
		Description: description,
		Disclaimer:  disclaimer,
		ExcludeRx:   excludeRx,
		Status:      source.Status(status),
	}
}

func (s *Service) UpdateSource(
	ctx context.Context,
	userID int64,
	sourceID int16,
	req dto.UpdateSourceRequest,
) (*dto.SourceView, error) {
	if _, err := s.requireSource(ctx, userID, sourceID); err != nil {
		return nil, err
	}
	if err := s.validate.Struct(req); err != nil {
		return nil, apperr.FromValidator(err)
	}

	row, err := s.store.UpdateSource(ctx, sqlc.UpdateSourceParams{
		ID:          sourceID,
		Name:        strings.TrimSpace(req.Name),
		Category:    strings.ToLower(strings.TrimSpace(req.Category)),
		Description: strings.TrimSpace(req.Description),
		Disclaimer:  strings.TrimSpace(req.Disclaimer),
		ExcludeRx:   req.ExcludeRx,
		Status:      sqlc.SourceStatus(req.Status),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.NotFound("источник не найден")
		}
		return nil, apperr.Internal("failed to update the source", err)
	}

	if err := s.loadSources(ctx); err != nil {
		s.log.Warn("failed to reload sources", zap.Error(err))
	}

	view := s.sourceView(ctx, fromRow(row.ID, row.Code, row.Name, row.Category,
		row.Description, row.Disclaimer, row.ExcludeRx, string(row.Status)))
	return &view, nil
}

func (s *Service) SaveConnection(
	ctx context.Context,
	userID int64,
	sourceID int16,
	req dto.SaveConnectionRequest,
) (*dto.SourceView, error) {
	if _, err := s.requireSource(ctx, userID, sourceID); err != nil {
		return nil, err
	}
	if err := s.validate.Struct(req); err != nil {
		return nil, apperr.FromValidator(err)
	}

	mapping := toIngestMapping(req.Mapping)
	if err := mapping.Validate(); err != nil {
		return nil, apperr.BadRequest(err.Error())
	}

	switch req.Kind {
	case dto.ConnectionPostgres:
		if strings.TrimSpace(req.Table) == "" {
			return nil, apperr.BadRequest("укажите таблицу")
		}
	case dto.ConnectionAPI:
		if strings.TrimSpace(req.URL) == "" {
			return nil, apperr.BadRequest("укажите адрес API")
		}
	}

	settings, err := json.Marshal(ingest.Settings{
		Table:     strings.TrimSpace(req.Table),
		URL:       strings.TrimSpace(req.URL),
		ItemsPath: strings.TrimSpace(req.ItemsPath),
		Mapping:   mapping,
	})
	if err != nil {
		return nil, apperr.Internal("failed to encode settings", err)
	}

	var sealed []byte
	if credential := strings.TrimSpace(req.Secret); credential != "" {
		sealed, err = s.secrets.Seal(credential)
		if errors.Is(err, secret.ErrNotConfigured) {
			return nil, apperr.BadRequest(
				"хранилище секретов не настроено: задайте ENCRYPTION_KEY, иначе чужие доступы будут лежать открыто",
			)
		}
		if err != nil {
			return nil, apperr.Internal("failed to encrypt the credential", err)
		}
	}

	interval := req.IntervalSeconds
	if interval == 0 {
		interval = defaultSyncInterval
	}

	if _, err := s.store.UpsertSourceConnection(ctx, sqlc.UpsertSourceConnectionParams{
		SourceID:            sourceID,
		Kind:                sqlc.ConnectionKind(req.Kind),
		Secret:              sealed,
		Settings:            settings,
		SyncIntervalSeconds: interval,
	}); err != nil {
		return nil, apperr.Internal("failed to save the connection", err)
	}

	src, _ := s.sources.ByID(sourceID)
	view := s.sourceView(ctx, src)
	return &view, nil
}

// SyncNow runs a sync on demand from the admin panel.
func (s *Service) SyncNow(ctx context.Context, userID int64, sourceID int16) (*dto.SyncRun, error) {
	if _, err := s.requireSource(ctx, userID, sourceID); err != nil {
		return nil, err
	}
	return s.SyncSource(ctx, sourceID)
}

func (s *Service) UploadCSV(
	ctx context.Context,
	userID int64,
	sourceID int16,
	body []byte,
) (*dto.SyncRun, error) {
	if _, err := s.requireSource(ctx, userID, sourceID); err != nil {
		return nil, err
	}
	return s.ImportCSV(ctx, sourceID, body)
}

func (s *Service) SyncHistory(ctx context.Context, userID int64, sourceID int16) ([]dto.SyncRun, error) {
	if _, err := s.requireSource(ctx, userID, sourceID); err != nil {
		return nil, err
	}

	rows, err := s.store.ListSyncRuns(ctx, sqlc.ListSyncRunsParams{
		SourceID: sourceID,
		RowLimit: syncRunHistory,
	})
	if err != nil {
		return nil, apperr.Internal("failed to read sync history", err)
	}

	out := make([]dto.SyncRun, 0, len(rows))
	for _, r := range rows {
		run := dto.SyncRun{
			Status:   string(r.Status),
			Seen:     r.RowsSeen,
			Inserted: r.RowsInserted,
			Updated:  r.RowsUpdated,
			Deleted:  r.RowsDeleted,
			Error:    r.Error,
		}
		if r.StartedAt.Valid {
			run.StartedAt = r.StartedAt.Time.Format(time.RFC3339)
		}
		if r.FinishedAt.Valid {
			run.FinishedAt = r.FinishedAt.Time.Format(time.RFC3339)
			if r.StartedAt.Valid {
				run.Took = r.FinishedAt.Time.Sub(r.StartedAt.Time).Round(time.Millisecond).String()
			}
		}
		out = append(out, run)
	}
	return out, nil
}

// CatalogueQuery is what one page of the catalogue screen is asked for.
//
// A struct rather than the positional list this used to be, and the reason is
// the second boolean. `includeDeleted` and `missingIngredients` are both bools
// and adjacent, and a call site that swapped them would compile, run, and
// quietly show the wrong page — the one class of bug a named field removes
// entirely.
type CatalogueQuery struct {
	SourceID int16
	Term     string

	IncludeDeleted bool

	// MissingIngredients narrows the page to products with no label typed in.
	// The working queue for whoever is filling them.
	MissingIngredients bool

	Limit, Offset int32
}

func (s *Service) Catalogue(
	ctx context.Context,
	userID int64,
	q CatalogueQuery,
) (*dto.CatalogueResponse, error) {
	sourceID, term := q.SourceID, q.Term
	includeDeleted := q.IncludeDeleted
	limit, offset := q.Limit, q.Offset

	visible, err := s.visibleSources(ctx, userID)
	if err != nil {
		return nil, err
	}

	ids := make([]int16, 0, len(visible))
	for _, src := range visible {
		if sourceID == 0 || src.ID == sourceID {
			ids = append(ids, src.ID)
		}
	}
	if len(ids) == 0 {
		return &dto.CatalogueResponse{
			Products: []dto.CatalogueProduct{},
			Limit:    limit,
			Offset:   offset,
		}, nil
	}

	if limit <= 0 || limit > maxCatalogueLimit {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	term = strings.TrimSpace(term)

	rows, err := s.store.BrowseProducts(ctx, sqlc.BrowseProductsParams{
		Sources:            ids,
		IncludeDeleted:     includeDeleted,
		Term:               term,
		MissingIngredients: q.MissingIngredients,
		RowLimit:           limit,
		RowOffset:          offset,
	})
	if err != nil {
		return nil, apperr.Internal("failed to read the catalogue", err)
	}

	total, err := s.store.CountBrowseProducts(ctx, sqlc.CountBrowseProductsParams{
		Sources:            ids,
		IncludeDeleted:     includeDeleted,
		Term:               term,
		MissingIngredients: q.MissingIngredients,
	})
	if err != nil {
		return nil, apperr.Internal("failed to count the catalogue", err)
	}

	products := make([]dto.CatalogueProduct, 0, len(rows))
	for _, r := range rows {
		product := dto.CatalogueProduct{
			ID:          r.ID,
			ExtID:       r.ExtID,
			Name:        r.Name,
			Price:       r.Price,
			Stock:       r.Stock,
			IsRx:        r.IsRx,
			Tags:        r.Tags,
			Retired:     r.DeletedAt.Valid,
			Ingredients: r.Ingredients,
			ImageURL:    r.ImageUrl,
			Brand:       r.Brand,
			ProductType: r.ProductType,
		}
		if src, ok := s.sources.ByID(r.Source); ok {
			product.Source = dto.Source(src.Code)
		}
		products = append(products, product)
	}

	// How long each lasts and keeps, for the two editable cells of the row.
	productIDs := make([]int64, 0, len(products))
	for _, p := range products {
		productIDs = append(productIDs, p.ID)
	}
	info := s.lifecycleInfo(ctx, productIDs)
	for i := range products {
		if li, ok := info[products[i].ID]; ok {
			li := li
			products[i].Lifecycle = &li
		}
	}

	return &dto.CatalogueResponse{
		Products: products,
		Total:    total,
		Limit:    limit,
		Offset:   offset,
	}, nil
}

// SetIngredients writes one product's label.
//
// The access check and the write are the same statement — the update carries
// the caller's visible shops in its WHERE clause, so a product id belonging to
// a shop this admin cannot see matches nothing. An admin with no shops at all
// gets the same "не найден": whether a product exists elsewhere is itself
// something they are not entitled to learn.
func (s *Service) SetIngredients(
	ctx context.Context, userID, productID int64, req dto.SetIngredientsRequest,
) (*dto.CatalogueProduct, error) {
	if err := s.validate.Struct(req); err != nil {
		return nil, apperr.FromValidator(err)
	}

	visible, err := s.visibleSources(ctx, userID)
	if err != nil {
		return nil, err
	}

	ids := make([]int16, 0, len(visible))
	for _, src := range visible {
		ids = append(ids, src.ID)
	}
	if len(ids) == 0 {
		return nil, apperr.NotFound("товар не найден")
	}

	row, err := s.store.SetProductIngredients(ctx, sqlc.SetProductIngredientsParams{
		ID:          productID,
		Sources:     ids,
		Ingredients: req.Ingredients,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.NotFound("товар не найден")
		}
		return nil, apperr.Internal("failed to save the ingredients", err)
	}

	out := &dto.CatalogueProduct{
		ID:          row.ID,
		ExtID:       row.ExtID,
		Name:        row.Name,
		Price:       row.Price,
		Stock:       row.Stock,
		IsRx:        row.IsRx,
		Tags:        row.Tags,
		Retired:     row.DeletedAt.Valid,
		Ingredients: row.Ingredients,
	}
	if src, ok := s.sources.ByID(row.Source); ok {
		out.Source = dto.Source(src.Code)
	}
	return out, nil
}

func (s *Service) ListAdminUsers(ctx context.Context, userID int64) ([]dto.AdminUser, error) {
	role, err := s.UserRole(ctx, userID)
	if err != nil {
		return nil, err
	}
	if role != dto.RoleSuperadmin {
		return nil, apperr.Forbidden("список пользователей доступен только суперадмину")
	}

	rows, err := s.store.ListUsers(ctx, sqlc.ListUsersParams{RowLimit: 200, RowOffset: 0})
	if err != nil {
		return nil, apperr.Internal("failed to read users", err)
	}

	out := make([]dto.AdminUser, 0, len(rows))
	for _, r := range rows {
		user := dto.AdminUser{
			ID:        r.ID,
			Phone:     r.Phone,
			Name:      r.Name,
			Role:      dto.UserRole(r.Role),
			CreatedAt: r.CreatedAt.Time.Format(time.RFC3339),
			Grants:    []dto.UserGrant{},
		}

		if r.Grants > 0 {
			grants, err := s.store.ListGrants(ctx, r.ID)
			if err != nil {
				return nil, apperr.Internal("failed to read grants", err)
			}
			for _, g := range grants {
				user.Grants = append(user.Grants, dto.UserGrant{
					SourceID:   g.SourceID,
					SourceCode: g.Code,
					SourceName: g.Name,
					Level:      string(g.Level),
				})
			}
		}

		out = append(out, user)
	}
	return out, nil
}

func (s *Service) SetUserRole(
	ctx context.Context,
	actorID, targetID int64,
	req dto.SetRoleRequest,
) (*dto.AdminUser, error) {
	if err := s.requireSuperadmin(ctx, actorID); err != nil {
		return nil, err
	}
	if err := s.validate.Struct(req); err != nil {
		return nil, apperr.FromValidator(err)
	}
	// Losing the last superadmin would lock everyone out of the admin panel
	// with no way back except SQL.
	if actorID == targetID && req.Role != dto.RoleSuperadmin {
		return nil, apperr.Conflict("нельзя снять роль суперадмина с самого себя")
	}

	row, err := s.store.SetUserRole(ctx, sqlc.SetUserRoleParams{
		ID:   targetID,
		Role: sqlc.UserRole(req.Role),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.NotFound("пользователь не найден")
		}
		return nil, apperr.Internal("failed to set the role", err)
	}

	return &dto.AdminUser{
		ID:        row.ID,
		Phone:     row.Phone,
		Name:      row.Name,
		Role:      dto.UserRole(row.Role),
		CreatedAt: row.CreatedAt.Time.Format(time.RFC3339),
		Grants:    []dto.UserGrant{},
	}, nil
}

func (s *Service) GrantAccess(
	ctx context.Context,
	actorID, targetID int64,
	req dto.GrantRequest,
) error {
	if err := s.requireSuperadmin(ctx, actorID); err != nil {
		return err
	}
	if err := s.validate.Struct(req); err != nil {
		return apperr.FromValidator(err)
	}
	if _, ok := s.sources.ByID(req.SourceID); !ok {
		return apperr.NotFound("источник не найден")
	}

	level := req.Level
	if level == "" {
		level = "read"
	}

	err := s.store.GrantSourceAccess(ctx, sqlc.GrantSourceAccessParams{
		UserID:    targetID,
		SourceID:  req.SourceID,
		Level:     sqlc.AccessLevel(level),
		GrantedBy: actorID,
	})
	if err != nil {
		return apperr.Internal("failed to grant access", err)
	}
	return nil
}

func (s *Service) RevokeAccess(ctx context.Context, actorID, targetID int64, sourceID int16) error {
	if err := s.requireSuperadmin(ctx, actorID); err != nil {
		return err
	}

	affected, err := s.store.RevokeSourceAccess(ctx, sqlc.RevokeSourceAccessParams{
		UserID:   targetID,
		SourceID: sourceID,
	})
	if err != nil {
		return apperr.Internal("failed to revoke access", err)
	}
	if affected == 0 {
		return apperr.NotFound("доступ не найден")
	}
	return nil
}

func (s *Service) requireSuperadmin(ctx context.Context, userID int64) error {
	role, err := s.UserRole(ctx, userID)
	if err != nil {
		return err
	}
	if role != dto.RoleSuperadmin {
		return apperr.Forbidden("недостаточно прав")
	}
	return nil
}

var errNoModel = fmt.Errorf("model is not configured")
