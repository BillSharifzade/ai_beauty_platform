// Package shopfeed reads a retailer's public catalogue — a chain of three
// stores and a web shop, whose goods the demo world runs on — and turns it
// into the catalogue the rest of this system uses.
//
// The shop is a React application over a Django REST API at /api/, and the API
// is the source here rather than the rendered pages: it is paginated, it is
// JSON, and its item detail carries everything a page shows and a good deal a
// page does not — the INCI composition, the per-shop stock counts, the date the
// product was added. Nothing is scraped out of HTML.
//
// Two commands use this package. cmd/shopfeed pulls the catalogue down to files;
// cmd/synth reads those files back and simulates trading over them, so the
// goods are real and the history — which the shop does not publish — is
// generated to fit them. See catalogue.go for why that split exists.
package shopfeed

import (
	"encoding/json"
	"time"
)

// Item is one SKU as the detail endpoint returns it: /api/items/{id}/.
//
// A "good" on this shop is a product, and an item is one purchasable variant of
// it — a shade, a size. GoodID groups the variants. Most goods have exactly one
// item; a lipstick has thirty.
//
// Fields are kept as the API names them, including its spelling. The struct
// is the wire format, and renaming fields here would mean two names for every
// column between the file on disk and the code that reads it.
type Item struct {
	ID     int64  `json:"id"`
	GoodID int64  `json:"good_id"`
	Name   string `json:"name"`

	// Money, as strings, because that is how the API sends decimals. Price is
	// what is charged now; OldPrice is what it was before the discount, and
	// equals Price when there is none.
	Price    string  `json:"price"`
	OldPrice string  `json:"old_price"`
	Discount float64 `json:"discount"`

	// Stock. Amount is the total across the shops; Shop1..3 are the counts in
	// each of the three physical stores, in the order /api/shops/ lists them
	// by id. Online orders are picked from whichever store has it.
	Amount int `json:"amount"`
	Shop1  int `json:"shop1"`
	Shop2  int `json:"shop2"`
	Shop3  int `json:"shop3"`

	IsAvailable   bool `json:"is_avaiable"` // sic: the API's own spelling
	IsHit         bool `json:"is_hit"`
	IsNew         bool `json:"is_new"`
	IsInteresting bool `json:"is_interesting"`

	// How many units the shop has sold, ever. The only demand signal the API
	// publishes, and the one the simulation calibrates popularity from.
	NumberOfSales int `json:"number_of_sales"`

	Images []string `json:"images"`

	// What it is. ProductType is coarse — «Крем», «Помада», «Парфюм» — and
	// Appointment says what part of the body it is for — «Лицо», «Волосы» —
	// so the pair together is what the catalogue here calls a product type.
	// CategoryName is the leaf category the item sits in.
	ProductType  string `json:"product_type"`
	Appointment  string `json:"appointment"`
	CategoryName string `json:"category_name"`

	// The declared attributes. Most are empty strings for most items; a
	// non-empty one is the shop's own statement and is carried as such.
	Volume          float64 `json:"volume"` // ml, or 0 when the size is only in the name
	Quantity        string  `json:"quantity"`
	Skin            *string `json:"skin"`
	Texture         string  `json:"texture"`
	Finish          *string `json:"finish"`
	SPF             string  `json:"spf"`
	Effect          string  `json:"effect"`
	Durability      string  `json:"durability"`
	WaterResistance string  `json:"water_resistance"`

	// The INCI list, as printed on the box. Often empty.
	Composition string `json:"composition"`
	Description string `json:"description"`

	Brand      *Brand    `json:"brand"`
	Color      *Color    `json:"color"`
	Categories *Category `json:"categories"`

	AddDate string `json:"add_date"`
}

// Added is when the shop first listed the item, or the zero time when the
// field is missing or unreadable.
func (it Item) Added() time.Time {
	for _, layout := range []string{"2006-01-02T15:04:05.999999", "2006-01-02T15:04:05", time.RFC3339} {
		if t, err := time.Parse(layout, it.AddDate); err == nil {
			return t
		}
	}
	return time.Time{}
}

// Color is the variant axis of an item. On makeup it is a shade with a swatch;
// on everything else the shop reuses the field for the size — «30мл» with a
// white swatch — which is why a shade is only ever read off a decorative item.
type Color struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Hex  string `json:"hex_value"`
}

type Brand struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Country string `json:"country"`
	Image   string `json:"image"`
}

// Category is a node of the category tree.
//
// The tree endpoint and the item detail describe the same nodes in opposite
// directions: /api/categories nests children under parents, while an item
// carries its leaf with the chain of parents inside it. Both shapes land here.
type Category struct {
	ID         int64       `json:"id"`
	Name       string      `json:"name"`
	Parent     *int64      `json:"parent,omitempty"`
	Image      string      `json:"image,omitempty"`
	IsOnMain   bool        `json:"is_on_main,omitempty"`
	ItemsCount int         `json:"items_count,omitempty"`
	GoodsCount int         `json:"goods_count,omitempty"`
	Children   []*Category `json:"childrens,omitempty"`
	Parents    *Category   `json:"parents,omitempty"`
}

// Root walks up an item's category chain to the top-level department —
// «Макияж», «Уход», «Парфюмерия» — which is what decides whether a variant is
// a shade and which shelf of the world a product belongs to.
func (c *Category) Root() *Category {
	if c == nil {
		return nil
	}
	for c.Parents != nil {
		c = c.Parents
	}
	return c
}

// Shop is one physical store, from /api/shops/.
type Shop struct {
	ID       int64    `json:"id"`
	Address  string   `json:"address"`
	Schedule string   `json:"shedule"` // sic
	Phone    string   `json:"phone"`
	Images   []string `json:"images"`
}

// page is the envelope every list endpoint wraps its results in.
type page struct {
	Count    int               `json:"count"`
	Next     *string           `json:"next"`
	Previous *string           `json:"previous"`
	Results  []json.RawMessage `json:"results"`
}
