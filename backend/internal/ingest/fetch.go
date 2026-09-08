package ingest

import (
	"context"
	"encoding/csv"
	json "encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// maxRows caps a single sync. A shop that suddenly returns millions of rows is
// far more likely to be misconfigured than to have grown.
const maxRows = 500_000

// maxAPIBytes caps an API response so a broken endpoint cannot exhaust memory.
const maxAPIBytes = 256 << 20

// fetchTimeout bounds one pull. The scheduler runs every few minutes; a fetch
// that outlives several intervals is a failure, not slowness.
const fetchTimeout = 2 * time.Minute

// FetchPostgres reads the shop's own table over a read-only connection.
//
// The table and column names come from the admin's confirmed mapping, so they
// are quoted as identifiers rather than interpolated: an admin should not be
// able to turn a mapping into arbitrary SQL, deliberately or by accident.
func FetchPostgres(ctx context.Context, dsn string, settings Settings) ([]Row, error) {
	if err := settings.Mapping.Validate(); err != nil {
		return nil, err
	}
	table := strings.TrimSpace(settings.Table)
	if table == "" {
		return nil, fmt.Errorf("no table selected")
	}

	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	conn, err := connect(ctx, dsn)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close(ctx) }()

	m := settings.Mapping
	query := fmt.Sprintf(
		"SELECT %s AS ext_id, %s AS name, %s AS price, %s AS stock, %s AS is_rx FROM %s LIMIT %d",
		quoteOrNull(m.ExtID, "text"),
		quoteOrNull(m.Name, "text"),
		quoteOrNull(m.Price, "numeric"),
		quoteOrNull(m.Stock, "int"),
		quoteOrNull(m.IsRx, "boolean"),
		quoteIdentifierPath(table),
		maxRows,
	)

	rows, err := conn.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("read the source table: %w", err)
	}
	defer rows.Close()

	out := make([]Row, 0, 1024)
	for rows.Next() {
		var (
			extID string
			name  string
			price *decimal.Decimal
			stock *int32
			isRx  *bool
		)
		if err := rows.Scan(&extID, &name, &price, &stock, &isRx); err != nil {
			return nil, fmt.Errorf("read a row: %w", err)
		}

		row := Row{ExtID: extID, Name: name}
		if price != nil {
			row.Price = *price
		}
		if stock != nil {
			row.Stock = *stock
		}
		if isRx != nil {
			row.IsRx = *isRx
		}
		out = append(out, row)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the source table: %w", err)
	}
	return out, nil
}

// connect opens a single short-lived connection to a shop's database. We never
// pool these: a shop is read a few times an hour, and holding open connections
// into someone else's production server is not ours to do.
func connect(ctx context.Context, dsn string) (*pgx.Conn, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, fmt.Errorf("no credentials stored for this source")
	}

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("connect to the source database: %w", err)
	}
	return conn, nil
}

// quoteIdentifierPath quotes "schema.table" or "table" one part at a time.
func quoteIdentifierPath(name string) string {
	parts := strings.Split(name, ".")
	quoted := make([]string, 0, len(parts))
	for _, p := range parts {
		quoted = append(quoted, pgx.Identifier{strings.TrimSpace(p)}.Sanitize())
	}
	return strings.Join(quoted, ".")
}

// quoteOrNull renders an unmapped optional column as a typed NULL, so the
// query shape stays the same whether or not the shop tracks stock.
func quoteOrNull(column, sqlType string) string {
	if column = strings.TrimSpace(column); column == "" {
		return "NULL::" + sqlType
	}
	return pgx.Identifier{column}.Sanitize() + "::" + sqlType
}

// FetchAPI pulls the catalogue from an HTTP endpoint the shop exposes.
func FetchAPI(ctx context.Context, token string, settings Settings) ([]Row, error) {
	if err := settings.Mapping.Validate(); err != nil {
		return nil, err
	}
	url := strings.TrimSpace(settings.URL)
	if url == "" {
		return nil, fmt.Errorf("no URL configured")
	}

	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if token = strings.TrimSpace(token); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call the source API: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("source API returned %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIBytes))
	if err != nil {
		return nil, fmt.Errorf("read the response: %w", err)
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("decode the response: %w", err)
	}

	items, err := itemsAt(payload, settings.ItemsPath)
	if err != nil {
		return nil, err
	}

	out := make([]Row, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, rowFromObject(object, settings.Mapping))
		if len(out) == maxRows {
			break
		}
	}
	return out, nil
}

// itemsAt walks a dotted path to the array of products, so a response wrapped
// in {"data": {"items": [...]}} does not need a bespoke connector.
func itemsAt(payload any, path string) ([]any, error) {
	current := payload

	for _, step := range strings.Split(strings.TrimSpace(path), ".") {
		if step == "" {
			continue
		}
		object, ok := current.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("path %q does not match the response", path)
		}
		current, ok = object[step]
		if !ok {
			return nil, fmt.Errorf("path %q does not match the response", path)
		}
	}

	items, ok := current.([]any)
	if !ok {
		return nil, fmt.Errorf("expected a list of products at %q", path)
	}
	return items, nil
}

func rowFromObject(object map[string]any, m Mapping) Row {
	row := Row{
		ExtID: asString(object[m.ExtID]),
		Name:  asString(object[m.Name]),
	}
	if m.Price != "" {
		row.Price = asDecimal(object[m.Price])
	}
	if m.Stock != "" {
		row.Stock = clampStock(asDecimal(object[m.Stock]).IntPart())
	}
	if m.IsRx != "" {
		row.IsRx = asBool(object[m.IsRx])
	}
	return row
}

// ParseCSV reads an uploaded file. The first line must be a header: the
// mapping the admin confirmed refers to columns by name.
func ParseCSV(r io.Reader, m Mapping) ([]Row, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}

	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true

	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("read the header row: %w", err)
	}

	index := make(map[string]int, len(header))
	for i, name := range header {
		index[strings.TrimSpace(name)] = i
	}

	at := func(record []string, column string) string {
		if column == "" {
			return ""
		}
		i, ok := index[column]
		if !ok || i >= len(record) {
			return ""
		}
		return strings.TrimSpace(record[i])
	}

	out := make([]Row, 0, 1024)
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read a row: %w", err)
		}

		row := Row{
			ExtID: at(record, m.ExtID),
			Name:  at(record, m.Name),
			Price: parseDecimal(at(record, m.Price)),
			IsRx:  parseBool(at(record, m.IsRx)),
		}
		if stock, err := strconv.ParseInt(at(record, m.Stock), 10, 64); err == nil {
			row.Stock = clampStock(stock)
		}

		out = append(out, row)
		if len(out) == maxRows {
			break
		}
	}
	return out, nil
}

// clampStock keeps a shop's number inside the column it has to fit. A
// catalogue claiming four billion units in stock is a data error, and wrapping
// it into a negative number would silently hide the product instead.
func clampStock(value int64) int32 {
	switch {
	case value < 0:
		return 0
	case value > int64(maxStock):
		return maxStock
	default:
		return int32(value)
	}
}

const maxStock int32 = 1_000_000_000

func asString(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return decimal.NewFromFloat(v).String()
	case bool:
		return strconv.FormatBool(v)
	default:
		return fmt.Sprint(v)
	}
}

func asDecimal(value any) decimal.Decimal {
	switch v := value.(type) {
	case float64:
		return decimal.NewFromFloat(v)
	case string:
		return parseDecimal(v)
	default:
		return decimal.Zero
	}
}

func asBool(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case string:
		return parseBool(v)
	case float64:
		return v != 0
	default:
		return false
	}
}

func parseDecimal(raw string) decimal.Decimal {
	raw = strings.ReplaceAll(strings.TrimSpace(raw), ",", ".")
	if raw == "" {
		return decimal.Zero
	}
	parsed, err := decimal.NewFromString(raw)
	if err != nil {
		return decimal.Zero
	}
	return parsed
}

func parseBool(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "t", "yes", "y", "да":
		return true
	default:
		return false
	}
}
