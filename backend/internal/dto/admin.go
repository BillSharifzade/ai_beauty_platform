package dto

import "github.com/shopspring/decimal"

type SourceStatus string

const (
	SourceDraft    SourceStatus = "draft"
	SourceLive     SourceStatus = "live"
	SourceDisabled SourceStatus = "disabled"
)

type ConnectionKind string

const (
	ConnectionPostgres ConnectionKind = "postgres"
	ConnectionAPI      ConnectionKind = "api"
	ConnectionCSV      ConnectionKind = "csv"
)

// ColumnMapping ties the shop's own column or field names to ours.
type ColumnMapping struct {
	ExtID string `json:"ext_id"`
	Name  string `json:"name"`
	Price string `json:"price,omitempty"`
	Stock string `json:"stock,omitempty"`
	IsRx  string `json:"is_rx,omitempty"`
}

type SourceView struct {
	ID          int16        `json:"id"`
	Code        string       `json:"code"`
	Name        string       `json:"name"`
	Category    string       `json:"category"`
	Description string       `json:"description"`
	Disclaimer  string       `json:"disclaimer,omitempty"`
	ExcludeRx   bool         `json:"exclude_rx"`
	Status      SourceStatus `json:"status"`
	OwnerID     *int64       `json:"owner_id,omitempty"`

	Products int64 `json:"products"`
	Tagged   int64 `json:"tagged"`
	Retired  int64 `json:"retired"`

	Connection *ConnectionView `json:"connection,omitempty"`
	Sync       *SyncState      `json:"sync,omitempty"`
}

type ConnectionView struct {
	Kind ConnectionKind `json:"kind"`

	Table     string `json:"table,omitempty"`
	URL       string `json:"url,omitempty"`
	ItemsPath string `json:"items_path,omitempty"`

	Mapping ColumnMapping `json:"mapping"`

	// SecretMask is all the client ever sees of a stored credential. The value
	// itself never leaves the server; it can only be replaced.
	SecretMask string `json:"secret_mask,omitempty"`
	HasSecret  bool   `json:"has_secret"`

	IntervalSeconds int32 `json:"interval_seconds"`
}

type SyncState struct {
	LastRunAt string `json:"last_run_at,omitempty"`
	LastOkAt  string `json:"last_ok_at,omitempty"`
	LastError string `json:"last_error,omitempty"`

	Seen     int64 `json:"seen"`
	Inserted int64 `json:"inserted"`
	Updated  int64 `json:"updated"`
	Deleted  int64 `json:"deleted"`
}

type SyncRun struct {
	Status   string `json:"status"`
	Seen     int64  `json:"seen"`
	Inserted int64  `json:"inserted"`
	Updated  int64  `json:"updated"`
	Deleted  int64  `json:"deleted"`
	Took     string `json:"took,omitempty"`
	Error    string `json:"error,omitempty"`

	StartedAt  string `json:"started_at,omitempty"`
	FinishedAt string `json:"finished_at,omitempty"`
}

type CreateSourceRequest struct {
	Code        string       `json:"code"        validate:"required,min=2,max=64,alphanum|contains=_"`
	Name        string       `json:"name"        validate:"required,min=2,max=120"`
	Category    string       `json:"category"    validate:"required,min=2,max=64"`
	Description string       `json:"description" validate:"omitempty,max=500"`
	Disclaimer  string       `json:"disclaimer"  validate:"omitempty,max=1000"`
	ExcludeRx   bool         `json:"exclude_rx"`
	Status      SourceStatus `json:"status"      validate:"omitempty,oneof=draft live disabled"`
	OwnerID     *int64       `json:"owner_id"    validate:"omitempty,min=1"`
}

type UpdateSourceRequest struct {
	Name        string       `json:"name"        validate:"required,min=2,max=120"`
	Category    string       `json:"category"    validate:"required,min=2,max=64"`
	Description string       `json:"description" validate:"omitempty,max=500"`
	Disclaimer  string       `json:"disclaimer"  validate:"omitempty,max=1000"`
	ExcludeRx   bool         `json:"exclude_rx"`
	Status      SourceStatus `json:"status"      validate:"required,oneof=draft live disabled"`
}

type SaveConnectionRequest struct {
	Kind ConnectionKind `json:"kind" validate:"required,oneof=postgres api csv"`

	// Secret is write-only. Leaving it empty keeps whatever is stored, which is
	// what an edit of the mapping alone should do.
	Secret string `json:"secret,omitempty" validate:"omitempty,max=2000"`

	Table     string `json:"table,omitempty"      validate:"omitempty,max=200"`
	URL       string `json:"url,omitempty"        validate:"omitempty,url,max=500"`
	ItemsPath string `json:"items_path,omitempty" validate:"omitempty,max=200"`

	Mapping ColumnMapping `json:"mapping"`

	IntervalSeconds int32 `json:"interval_seconds" validate:"omitempty,min=60,max=86400"`
}

// InspectRequest asks the assistant to look at a shop's table and propose how
// its columns line up with ours. The admin confirms or corrects the result.
type InspectRequest struct {
	Kind   ConnectionKind `json:"kind"   validate:"required,oneof=postgres api csv"`
	Secret string         `json:"secret,omitempty" validate:"omitempty,max=2000"`
	Table  string         `json:"table,omitempty"  validate:"omitempty,max=200"`
	URL    string         `json:"url,omitempty"    validate:"omitempty,url,max=500"`
	Sample string         `json:"sample,omitempty" validate:"omitempty,max=20000"`
}

type InspectResponse struct {
	Columns []string      `json:"columns"`
	Mapping ColumnMapping `json:"mapping"`
	Sample  []SampleRow   `json:"sample"`
	Note    string        `json:"note,omitempty"`
}

type SampleRow map[string]string

type ConceptSuggestion struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Aliases     []string `json:"aliases"`
	Patterns    []string `json:"patterns"`
}

type SuggestConceptsResponse struct {
	Concepts []ConceptSuggestion `json:"concepts"`
	Note     string              `json:"note,omitempty"`
}

// TagRun reports a full pass over a catalogue: how far the coverage got and
// what it cost.
type TagRun struct {
	Rounds   int    `json:"rounds"`
	Concepts int    `json:"concepts"`
	Tagged   int64  `json:"tagged"`
	Untagged int64  `json:"untagged"`
	Total    int64  `json:"total"`
	Took     string `json:"took"`
	Note     string `json:"note,omitempty"`
}

type ApplyConceptsRequest struct {
	Concepts []ConceptSuggestion `json:"concepts" validate:"required,min=1,dive"`
}

type CatalogueProduct struct {
	ID      int64           `json:"id"`
	Source  Source          `json:"source"`
	ExtID   string          `json:"ext_id"`
	Name    string          `json:"name"`
	Price   decimal.Decimal `json:"price"`
	Stock   int32           `json:"stock"`
	IsRx    bool            `json:"is_rx,omitzero"`
	Tags    []string        `json:"tags"`
	Retired bool            `json:"retired,omitzero"`

	// What the shop's own catalogue says about the row, for a list that is
	// looked at rather than read: the photograph, the brand, the kind.
	ImageURL    string `json:"image_url,omitempty"`
	Brand       string `json:"brand,omitempty"`
	ProductType string `json:"product_type,omitempty"`

	// The label as somebody typed it in, empty when nobody has.
	//
	// Carried on the list row rather than fetched per product when the editor
	// opens. A page is fifty rows, an INCI list is a line of text, and the
	// screen's whole job is to show which rows are missing one — which it
	// cannot do without having looked.
	Ingredients string `json:"ingredients,omitempty"`

	// How long it lasts and keeps: the shop's own numbers (zero when
	// unset) and the effective ones after the kind's defaults.
	Lifecycle *ProductLifecycleInfo `json:"lifecycle,omitempty"`
}

// ProductLifecycleInfo is the shop's numbers and the effective ones for one
// product row of the catalogue.
type ProductLifecycleInfo struct {
	UsageDays      int    `json:"usage_days,omitzero"`
	ShelfLifeDays  int    `json:"shelf_life_days,omitzero"`
	EffectiveUsage int    `json:"effective_usage"`
	EffectiveShelf int    `json:"effective_shelf"`
	Step           string `json:"step,omitempty"`
	StepRU         string `json:"step_ru,omitempty"`
}

type CatalogueResponse struct {
	Products []CatalogueProduct `json:"products"`
	Total    int64              `json:"total"`
	Limit    int32              `json:"limit"`
	Offset   int32              `json:"offset"`
}

type AdminUser struct {
	ID        int64       `json:"id"`
	Phone     string      `json:"phone"`
	Name      string      `json:"name,omitempty"`
	Role      UserRole    `json:"role"`
	CreatedAt string      `json:"created_at"`
	Grants    []UserGrant `json:"grants"`
}

type UserGrant struct {
	SourceID   int16  `json:"source_id"`
	SourceCode string `json:"source_code"`
	SourceName string `json:"source_name"`
	Level      string `json:"level"`
}

// SetIngredientsRequest carries one product's label, as typed.
//
// No `required`: clearing the field is a legitimate edit. Somebody who typed a
// list against the wrong product has to be able to take it back, and the only
// alternative — leaving a wrong composition in place because the form will not
// accept an empty one — is the worse of the two failures by a distance.
type SetIngredientsRequest struct {
	Ingredients string `json:"ingredients" validate:"omitempty,max=2000"`
}

type SetRoleRequest struct {
	Role UserRole `json:"role" validate:"required,oneof=customer admin superadmin"`
}

type GrantRequest struct {
	SourceID int16  `json:"source_id" validate:"required,min=1"`
	Level    string `json:"level"     validate:"omitempty,oneof=read manage"`
}

// EnrichRun reports a pass of the structural reading: how much of the
// catalogue has been read, and how far the vocabulary has grown.
//
// Read counts what this pass wrote. Enriched, Typed and Embedded describe the
// shop as a whole afterwards, which is what an admin actually wants to know:
// a pass that read forty products is only interesting next to the four
// thousand that were already done.
type EnrichRun struct {
	Rounds  int   `json:"rounds"`
	Pending int64 `json:"pending"`
	Read    int64 `json:"read"`

	Live     int64 `json:"live"`
	Enriched int64 `json:"enriched"`
	Typed    int64 `json:"typed"`
	Embedded int64 `json:"embedded"`
	Types    int64 `json:"types"`

	// The Tajik reading, counted separately because it is a separate pass over
	// the same queue and can be behind or ahead of the structural one. An
	// admin looking at "4460 read" and wondering why half the shop still names
	// things in Russian is owed the second number.
	//
	// Translated counts distinct names this pass wrote; TajikNamed counts rows
	// in the shop that now carry one.
	Translated int64 `json:"translated"`
	TajikNamed int64 `json:"tajik_named"`

	Took string `json:"took"`
	Note string `json:"note,omitempty"`
}
