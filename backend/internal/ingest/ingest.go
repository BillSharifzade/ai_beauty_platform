// Package ingest pulls a shop's catalogue into our own tables.
//
// We deliberately keep a copy rather than querying the shop live: our search
// depends on full-text, trigram and tag indexes that only exist on our side,
// and a shop's production database is not somewhere to run a search per
// keystroke.
package ingest

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
)

// Kind is how a shop hands us its catalogue.
type Kind string

const (
	KindPostgres Kind = "postgres"
	KindAPI      Kind = "api"
	KindCSV      Kind = "csv"
)

// Row is one product, already normalised onto our shape.
type Row struct {
	ExtID string
	Name  string
	Price decimal.Decimal
	Stock int32
	IsRx  bool
}

// Hash fingerprints a row so the sync can tell a changed product from an
// unchanged one without comparing every column in SQL.
func (r Row) Hash() string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		r.ExtID,
		r.Name,
		r.Price.String(),
		strconv.Itoa(int(r.Stock)),
		strconv.FormatBool(r.IsRx),
	}, "\x1f")))
	return hex.EncodeToString(sum[:])
}

// Mapping says which of the shop's columns or JSON fields feed ours. Only
// ext_id and name are required: a catalogue without a stable id cannot be
// diffed, and one without a name cannot be searched.
type Mapping struct {
	ExtID string `json:"ext_id"`
	Name  string `json:"name"`
	Price string `json:"price"`
	Stock string `json:"stock"`
	IsRx  string `json:"is_rx"`
}

func (m Mapping) Validate() error {
	if strings.TrimSpace(m.ExtID) == "" {
		return fmt.Errorf("mapping is missing the id column")
	}
	if strings.TrimSpace(m.Name) == "" {
		return fmt.Errorf("mapping is missing the name column")
	}
	return nil
}

// Columns lists the mapped source columns, skipping the ones left unset.
func (m Mapping) Columns() []string {
	out := make([]string, 0, 5)
	for _, c := range []string{m.ExtID, m.Name, m.Price, m.Stock, m.IsRx} {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// Settings is the non-secret half of a connection.
type Settings struct {
	// Postgres: the table or view to read.
	Table string `json:"table,omitempty"`

	// API: where to GET, and where the array of products sits in the response.
	// An empty ItemsPath means the response is the array itself.
	URL       string `json:"url,omitempty"`
	ItemsPath string `json:"items_path,omitempty"`

	Mapping Mapping `json:"mapping"`
}

// PayloadHash is the cheap gate: identical payloads mean nothing changed and
// the whole diff is skipped. Rows are sorted first so that a shop returning
// the same products in a different order does not look like a change.
func PayloadHash(rows []Row) string {
	hashes := make([]string, 0, len(rows))
	for _, r := range rows {
		hashes = append(hashes, r.Hash())
	}
	sort.Strings(hashes)

	sum := sha256.Sum256([]byte(strings.Join(hashes, "")))
	return hex.EncodeToString(sum[:])
}

// Normalise drops rows that cannot be stored and collapses duplicate ids,
// keeping the last one. A shop sending the same id twice is a mistake on their
// side that must not abort the whole sync.
func Normalise(rows []Row) []Row {
	byID := make(map[string]Row, len(rows))
	order := make([]string, 0, len(rows))

	for _, r := range rows {
		r.ExtID = strings.TrimSpace(r.ExtID)
		r.Name = strings.TrimSpace(r.Name)

		if r.ExtID == "" || r.Name == "" {
			continue
		}
		if r.Price.IsNegative() {
			r.Price = decimal.Zero
		}
		if r.Stock < 0 {
			r.Stock = 0
		}

		if _, seen := byID[r.ExtID]; !seen {
			order = append(order, r.ExtID)
		}
		byID[r.ExtID] = r
	}

	out := make([]Row, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out
}
