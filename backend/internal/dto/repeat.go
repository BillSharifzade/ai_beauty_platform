package dto

// CustomerRefRequest binds an account to the pseudonym its till receipts carry.
//
// An empty string unbinds it. Kept as an explicit case rather than a separate
// DELETE route because unbinding is a correction of a mistaken binding, and a
// correction should be one call away from the thing it corrects.
type CustomerRefRequest struct {
	CustomerRef string `json:"customer_ref" validate:"omitempty,max=64"`
}

// RepeatNudge is one product the receipts say is about due.
//
// Every field is a fact from the shop's own data, and they travel together on
// purpose: the buyer is told when they last bought the thing and how often
// they usually do, so the reminder can be checked rather than believed.
type RepeatNudge struct {
	ProductID int64   `json:"product_id"`
	Product   string  `json:"product"`
	Brand     string  `json:"brand,omitempty"`
	Price     float64 `json:"price"`
	InStock   int     `json:"in_stock"`

	LastBought   string `json:"last_bought"`
	DaysSince    int    `json:"days_since"`
	IntervalDays int    `json:"interval_days"`
	Purchases    int    `json:"purchases"`

	ExpectedOn  string  `json:"expected_on"`
	DaysOverdue int     `json:"days_overdue"`
	Confidence  float64 `json:"confidence"`
}

// NudgeResponse says whether the assistant opened a conversation, and about
// what.
//
// Delivered is false far more often than true — once a day at most, and only
// when something is actually due — so the client has to treat "nothing to say"
// as the normal answer rather than as a failure.
type NudgeResponse struct {
	Delivered bool          `json:"delivered"`
	SessionID int64         `json:"session_id,omitzero"`
	Message   string        `json:"message,omitempty"`
	Items     []RepeatNudge `json:"items"`
}

// RetentionRow is one shopper-product pair on the shop's retention screen.
type RetentionRow struct {
	CustomerRef string `json:"customer_ref"`
	Product     string `json:"product"`

	LastBought   string `json:"last_bought"`
	IntervalDays int    `json:"interval_days"`
	Purchases    int    `json:"purchases"`

	ExpectedOn  string  `json:"expected_on"`
	DaysOverdue int     `json:"days_overdue"`
	Confidence  float64 `json:"confidence"`
}

// Retention is the answer to "кто созрел и кого мы теряем".
type Retention struct {
	// Due within the next seven days: the shoppers worth reaching now.
	DueThisWeek int `json:"due_this_week"`

	// More than a week past their expected date. Not proof they left — they
	// may have bought elsewhere, or simply used less — which is why the label
	// on the screen is "под вопросом" and not "потеряны".
	Overdue int `json:"overdue"`

	// Distinct shoppers behind that overdue count. The number of people, not
	// of products, because a person who has stopped coming shows up once here
	// and four times in the list.
	AtRiskCustomers int `json:"at_risk_customers"`

	// How many pairs the estimator is confident enough about to say anything
	// unprompted. The gap between this and the total is the honest measure of
	// how much of the retention picture is guesswork.
	Confident int `json:"confident"`

	Total      int            `json:"total"`
	ComputedAt string         `json:"computed_at,omitempty"`
	Rows       []RetentionRow `json:"rows"`
}
