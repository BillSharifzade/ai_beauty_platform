package dto

// TypePrice is what one kind of product costs in this shop, in сомони.
//
// Three numbers rather than an average. An average hides the shape of a shelf
// that runs from a 42-сомони lipstick to a 315-сомони one, and the shape is the
// whole point: what a buyer's money reaches is the top of the range, and what it
// is embarrassed by is the bottom.
//
// It lives here rather than in the planner that reads it because the store that
// computes it is in internal/db, and the planner already imports that package
// for its cache. See internal/planner/prices.go for what these are for.
type TypePrice struct {
	Type   string
	Low    int
	Median int
	High   int

	// Count is how many products of the kind are in stock. Shown beside the
	// kind so a planner choosing between near-synonyms the shop's own tree
	// holds — «духи» with two products, «парфюм» with a hundred and sixty —
	// picks the shelf rather than the word.
	Count int
}
