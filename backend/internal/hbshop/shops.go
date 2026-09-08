package hbshop

import (
	"fmt"
	"sort"
	"strings"

	"beauty-ai/internal/synth"
)

// The shops as the chain actually has them: three stores in Dushanbe and the
// site that sells out of all three.
//
// Codes are stable names rather than the shop's numeric ids, because a source
// code is what an admin types and what the planner's prompt lists. The online
// code is the one the synthetic chain already used, so every session that
// routed to «hayat:hb-online» keeps routing somewhere real.
const (
	CodeShop1  = "hb-siema"   // ТЦ «Сиема Молл»
	CodeShop2  = "hb-sadbarg" // ТЦ Садбарг
	CodeShop3  = "hb-vatan"   // ул. Х. Дехлави, 2 (Ватан)
	CodeOnline = "hb-online"
)

// Shops builds the simulator's shops from the shop list and the stock.
//
// The three stores are matched to the API's shop1..shop3 stock columns by id
// order, which is the only order the API gives. Footfall is read off the
// stock each store holds: a store that carries twice the units is, to a good
// first approximation, a store that sells twice as many, and the alternative
// is inventing the ratio. The mall branches carry the gifting trade.
func Shops(d *Dump) ([]synth.Shop, error) {
	if len(d.Shops) != 3 {
		return nil, fmt.Errorf("expected 3 physical shops, the API lists %d", len(d.Shops))
	}

	byID := append([]Shop(nil), d.Shops...)
	sort.Slice(byID, func(a, b int) bool { return byID[a].ID < byID[b].ID })

	// Units on hand per store, for the footfall ratio.
	var units [3]float64
	for _, it := range d.Items {
		units[0] += float64(max(it.Shop1, 0))
		units[1] += float64(max(it.Shop2, 0))
		units[2] += float64(max(it.Shop3, 0))
	}
	peak := 1.0
	for _, u := range units {
		peak = maxf(peak, u)
	}

	codes := [3]string{CodeShop1, CodeShop2, CodeShop3}
	out := make([]synth.Shop, 0, 4)
	for i, s := range byID {
		scale := units[i] / peak
		if scale < 0.3 {
			scale = 0.3 // a store with thin stock is still a store
		}
		gifting := 1.0
		if strings.Contains(s.Address, "ТЦ") {
			gifting = 1.4
		}
		out = append(out, synth.Shop{
			Code:        codes[i],
			Name:        "Hayat Beauty — " + shortAddress(s.Address),
			Scale:       scale,
			GiftingBias: gifting,
		})
	}

	out = append(out, synth.Shop{
		Code:        CodeOnline,
		Online:      true,
		Name:        "Hayat Beauty — Онлайн",
		Scale:       0.55,
		GiftingBias: 1.10,
	})
	return out, nil
}

// shortAddress is what a shop is called in conversation: the mall, or the
// street.
func shortAddress(addr string) string {
	addr = strings.TrimSpace(addr)

	// «ул. Х. Дехлави, 2 (Ватан)» is known as Ватан: the name in brackets
	// is what people call the place, and it wins over the street.
	if i := strings.Index(addr, "("); i >= 0 {
		if j := strings.Index(addr[i:], ")"); j > 0 {
			if name := strings.TrimSpace(addr[i+1 : i+j]); name != "" {
				return name
			}
		}
	}

	addr = strings.TrimPrefix(addr, "ТЦ ")
	addr = strings.Trim(addr, "«»")
	if i := strings.Index(addr, ","); i > 0 {
		addr = addr[:i]
	}
	return strings.TrimSpace(addr)
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
