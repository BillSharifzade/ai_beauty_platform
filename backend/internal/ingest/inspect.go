package ingest

import (
	"context"
	"encoding/csv"
	json "encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// sampleRows is how much of a shop's data we look at when proposing a mapping.
// Enough for the model to tell a price from a stock count, small enough that
// nothing sensitive is dragged across in bulk.
const sampleRows = 15

const inspectTimeout = 30 * time.Second

// Shape is what we learned about a shop's data before anything is imported.
type Shape struct {
	Columns []string
	Sample  []map[string]string
}

// InspectPostgres reads the column names and a handful of rows from the shop's
// table so the mapping can be proposed instead of typed.
func InspectPostgres(ctx context.Context, dsn, table string) (Shape, error) {
	var shape Shape

	table = strings.TrimSpace(table)
	if table == "" {
		return shape, fmt.Errorf("no table selected")
	}

	ctx, cancel := context.WithTimeout(ctx, inspectTimeout)
	defer cancel()

	conn, err := connect(ctx, dsn)
	if err != nil {
		return shape, err
	}
	defer func() { _ = conn.Close(ctx) }()

	rows, err := conn.Query(ctx, fmt.Sprintf(
		"SELECT * FROM %s LIMIT %d", quoteIdentifierPath(table), sampleRows,
	))
	if err != nil {
		return shape, fmt.Errorf("read the table: %w", err)
	}
	defer rows.Close()

	for _, field := range rows.FieldDescriptions() {
		shape.Columns = append(shape.Columns, field.Name)
	}

	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return shape, fmt.Errorf("read a row: %w", err)
		}

		record := make(map[string]string, len(shape.Columns))
		for i, column := range shape.Columns {
			if i < len(values) {
				record[column] = truncate(asString(values[i]))
			}
		}
		shape.Sample = append(shape.Sample, record)
	}

	if err := rows.Err(); err != nil {
		return shape, fmt.Errorf("read the table: %w", err)
	}
	return shape, nil
}

// ListTables offers the admin something to choose from instead of asking them
// to remember the name.
func ListTables(ctx context.Context, dsn string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, inspectTimeout)
	defer cancel()

	conn, err := connect(ctx, dsn)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close(ctx) }()

	rows, err := conn.Query(ctx, `
		SELECT table_schema || '.' || table_name
		FROM information_schema.tables
		WHERE table_schema NOT IN ('pg_catalog', 'information_schema')
		ORDER BY table_schema, table_name
		LIMIT 500
	`)
	if err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}
	defer rows.Close()

	out := make([]string, 0, 64)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("read a table name: %w", err)
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// InspectAPI fetches the endpoint once and reports the fields it returns.
func InspectAPI(ctx context.Context, token, url, itemsPath string) (Shape, error) {
	var shape Shape

	ctx, cancel := context.WithTimeout(ctx, inspectTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(url), nil)
	if err != nil {
		return shape, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if token = strings.TrimSpace(token); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return shape, fmt.Errorf("call the API: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return shape, fmt.Errorf("API returned %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIBytes))
	if err != nil {
		return shape, fmt.Errorf("read the response: %w", err)
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return shape, fmt.Errorf("decode the response: %w", err)
	}

	items, err := itemsAt(payload, itemsPath)
	if err != nil {
		return shape, err
	}

	seen := map[string]struct{}{}
	for i, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}

		record := make(map[string]string, len(object))
		for key, value := range object {
			if _, known := seen[key]; !known {
				seen[key] = struct{}{}
				shape.Columns = append(shape.Columns, key)
			}
			record[key] = truncate(asString(value))
		}
		shape.Sample = append(shape.Sample, record)

		if i+1 == sampleRows {
			break
		}
	}
	return shape, nil
}

// InspectCSV reads the header and a few lines of an uploaded file.
func InspectCSV(body string) (Shape, error) {
	var shape Shape

	reader := csv.NewReader(strings.NewReader(body))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true

	header, err := reader.Read()
	if err != nil {
		return shape, fmt.Errorf("read the header row: %w", err)
	}
	for _, name := range header {
		shape.Columns = append(shape.Columns, strings.TrimSpace(name))
	}

	for len(shape.Sample) < sampleRows {
		record, err := reader.Read()
		if err != nil {
			break
		}

		row := make(map[string]string, len(shape.Columns))
		for i, column := range shape.Columns {
			if i < len(record) {
				row[column] = truncate(strings.TrimSpace(record[i]))
			}
		}
		shape.Sample = append(shape.Sample, row)
	}
	return shape, nil
}

// truncate keeps a sample readable and bounds what is sent to the model.
func truncate(value string) string {
	const limit = 120
	if runes := []rune(value); len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return value
}
