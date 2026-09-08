package dto

import "time"

// SetupStatus is the deployment as the settings page shows it: what is
// connected, how far the catalogue has been read, which passes have run and
// when, and which services have their keys. Read-only — every action that
// changes any of it lives on the page that owns that thing.
type SetupStatus struct {
	SchemaVersion int64  `json:"schema_version"`
	Tenant        string `json:"tenant"`
	Currency      string `json:"currency"`

	// The catalogue and how much of it each background pass has reached.
	Products   int64 `json:"products"`
	InStock    int64 `json:"in_stock"`
	Structured int64 `json:"structured"`
	Embedded   int64 `json:"embedded"`
	Translated int64 `json:"translated"`
	WithImages int64 `json:"with_images"`

	SourcesLive     int64 `json:"sources_live"`
	SourcesDraft    int64 `json:"sources_draft"`
	SourcesDisabled int64 `json:"sources_disabled"`

	// The history the models learn from, and the passes over it.
	Receipts     int64      `json:"receipts"`
	ReceiptsFrom *time.Time `json:"receipts_from,omitempty"`
	ReceiptsTo   *time.Time `json:"receipts_to,omitempty"`
	Forecasts    int64      `json:"forecasts"`
	ForecastAt   *time.Time `json:"forecast_at,omitempty"`
	Markdowns    int64      `json:"markdowns"`
	RepeatPairs  int64      `json:"repeat_pairs"`
	RepeatAt     *time.Time `json:"repeat_at,omitempty"`
	Orders       int64      `json:"orders"`
	OrdersSent   int64      `json:"orders_sent"`
	Digests      int64      `json:"digests"`
	DigestAt     *time.Time `json:"digest_at,omitempty"`

	Users  int64 `json:"users"`
	Admins int64 `json:"admins"`

	PushConfigured    bool   `json:"push_configured"`
	PushSubscriptions int64  `json:"push_subscriptions"`
	LLMConfigured     bool   `json:"llm_configured"`
	LLMModel          string `json:"llm_model"`

	// Kept for older clients: true once there is a catalogue at all.
	Seeded bool `json:"seeded"`
}

type SetupResult struct {
	Status  SetupStatus `json:"status"`
	Took    string      `json:"took"`
	Message string      `json:"message"`
}
