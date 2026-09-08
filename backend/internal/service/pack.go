package service

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

/*
Pack sizes.

The planner asks for "1 кг риса"; the shop sells packs. Nothing used to
reconcile the two: a 500 g pack was added once and the list still reported the
task fully covered, so a buyer following it came home with half the rice.

The shop's catalogue has no pack column — the size is only ever in the name
("Рис Алянга круглозёрный Файз 500 г"), so that is what we read. When it cannot
be read the quantity is left at one and the position is marked unverified,
which is honest; quietly guessing would put the wrong amount in the basket.
*/

// packPattern matches the last "число + единица" in a product name.
//
// The boundary is spelled out rather than written `\b`, because `\b` in RE2 is
// defined on ASCII word characters and every unit here is Cyrillic: there is
// no word boundary after "л", so the pattern only ever matched when the unit
// ended the name. "Рис ... Файз 500 г" worked; "Сироп 100 мл №1" did not, and
// its pack size was silently unreadable.
var packPattern = regexp.MustCompile(
	`(?i)(\d+(?:[.,]\d+)?)\s*(кг|гр|г|мл|л|шт|уп|таб|капс)(?:[^а-яёa-z]|$)`)

// countPattern reads the chemist's own notation for what is in the box.
//
// A pharmacy writes "Парацетамол таблетки 500 мг №10": 500 мг is the dose and
// №10 is the pack. packPattern sees neither — "мг" is not a unit anything is
// sold by, and "№10" carries no unit at all. So a request for ten tablets
// found no pack size, fell through to "counting by pieces needs no pack size",
// and put ten boxes in the basket: a hundred tablets of paracetamol, marked
// verified because the arithmetic it did was internally consistent.
var countPattern = regexp.MustCompile(`(?i)№\s*(\d+)`)

// maxPacks stops an unreasonable multiplication: asking for 2 кг of a spice
// sold in 10 г jars should not silently drop 200 jars into the basket.
const maxPacks = 12

type measure int

const (
	measureUnknown measure = iota
	measureWeight          // normalised to grams
	measureVolume          // normalised to millilitres
	measureCount           // pieces or packs
)

type quantity struct {
	amount float64
	kind   measure
	unit   string
}

func parseQuantity(amount float64, unit string) quantity {
	unit = strings.ToLower(strings.TrimSpace(unit))

	switch unit {
	case "кг":
		return quantity{amount: amount * 1000, kind: measureWeight, unit: unit}
	case "г", "гр":
		return quantity{amount: amount, kind: measureWeight, unit: unit}
	case "л":
		return quantity{amount: amount * 1000, kind: measureVolume, unit: unit}
	case "мл":
		return quantity{amount: amount, kind: measureVolume, unit: unit}
	case "шт", "уп", "таб", "капс":
		return quantity{amount: amount, kind: measureCount, unit: unit}
	default:
		return quantity{amount: amount, kind: measureUnknown, unit: unit}
	}
}

// packOf reads the pack size out of a product name.
func packOf(name string) (quantity, bool) {
	matches := packPattern.FindAllStringSubmatch(name, -1)
	if len(matches) == 0 {
		// No unit anywhere in the name. "№10" is the last chance to learn how
		// many are in the box, and for a pharmacy catalogue it is the usual
		// one.
		if counted := countPattern.FindStringSubmatch(name); counted != nil {
			amount, err := strconv.ParseFloat(counted[1], 64)
			if err == nil && amount > 0 {
				return quantity{amount: amount, kind: measureCount, unit: "таб"}, true
			}
		}
		return quantity{}, false
	}

	// The size is conventionally last: "Молоко Нур 3,2% 1 л".
	last := matches[len(matches)-1]

	amount, err := strconv.ParseFloat(strings.ReplaceAll(last[1], ",", "."), 64)
	if err != nil || amount <= 0 {
		return quantity{}, false
	}

	parsed := parseQuantity(amount, last[2])
	if parsed.kind == measureUnknown {
		return quantity{}, false
	}
	return parsed, true
}

// coverage is how the packs on the shelf add up against what was asked for.
type coverage struct {
	// Packs is how many to buy so the request is met.
	Packs int32
	// Text explains the arithmetic to the buyer, or says it could not be done.
	Text string
	// Verified is false when the pack size could not be read, so the buyer
	// should check the amount themselves.
	Verified bool
}

// coverageFor decides how many packs of a product cover the requested amount.
func coverageFor(requestedAmount float64, requestedUnit, productName string) coverage {
	needed := parseQuantity(requestedAmount, requestedUnit)

	// Nothing was asked for in particular: one of whatever it is.
	if requestedAmount <= 0 || needed.kind == measureUnknown {
		return coverage{Packs: 1, Verified: false, Text: ""}
	}

	pack, ok := packOf(productName)
	if !ok {
		// Counting by pieces needs no pack size: three onions is three onions.
		//
		// Tablets are the exception, and it is not a small one. Nothing sells
		// a tablet singly — they come in boxes — so "ten of them" is ten boxes
		// under this rule, which is how a request for ten paracetamol became a
		// hundred, with the position marked verified. When the box size cannot
		// be read, one box and an honest note is the only answer available.
		if needed.kind == measureCount && !soldInBoxes(requestedUnit) {
			return coverage{
				Packs:    clampPacks(math.Ceil(requestedAmount)),
				Verified: true,
				Text:     fmt.Sprintf("%s %s", trimFloat(requestedAmount), requestedUnit),
			}
		}
		return coverage{
			Packs:    1,
			Verified: false,
			Text:     "фасовка не указана — проверьте количество",
		}
	}

	// Asked in pieces, sold in a bottle with its volume printed on the label:
	// one bottle is one piece, and the arithmetic is the buyer's own.
	//
	// From live QA. A basket holding «Zenkai шампунь пантенол, 250 мл» and
	// «добавь ещё 5 таких». The line was correctly rewritten to six, and the
	// packs stayed at one: six pieces against a 250 мл pack read as two units
	// that cannot be compared, so it fell to the cautious single pack and the
	// note below. But there is nothing to compare — «шт» is not a rival
	// measure of the same thing, it is a count of the packs themselves, and
	// that is exactly the answer.
	if needed.kind == measureCount && pack.kind != needed.kind && countsAsPacks(requestedUnit, productName) {
		packs := clampPacks(math.Ceil(requestedAmount))
		return coverage{
			Packs:    packs,
			Verified: true,
			Text: fmt.Sprintf(
				"%d × %s %s",
				packs, trimFloat(pack.amount/scaleOf(pack)), pack.unit,
			),
		}
	}

	// Asked in pieces, sold by weight, or the other way round: the two cannot
	// be compared, and buying several packs on a guess is worse than saying so.
	if pack.kind != needed.kind {
		return coverage{
			Packs:    1,
			Verified: false,
			Text: fmt.Sprintf(
				"нужно %s %s, продаётся по %s %s — проверьте",
				trimFloat(requestedAmount), requestedUnit,
				trimFloat(pack.amount/scaleOf(pack)), pack.unit,
			),
		}
	}

	packs := clampPacks(math.Ceil(needed.amount / pack.amount))

	return coverage{
		Packs:    packs,
		Verified: true,
		Text: fmt.Sprintf(
			"%d × %s %s",
			packs, trimFloat(pack.amount/scaleOf(pack)), pack.unit,
		),
	}
}

// countsAsPacks reports whether "N штук" of this product simply means N of
// whatever is on the shelf.
//
// It is the ordinary case for a catalogue of bottles and jars: the size in the
// name describes one item, so counting items needs no conversion. Two things
// are held out of it.
//
// A unit that names the contents rather than the container — «таб», «капс» —
// is not a count of packs, and treating it as one is how a request for ten
// paracetamol became ten boxes.
//
// And a box that says how many are inside. «Витамин C 0,5 г №20» carries a
// readable weight, so the pack reads as 0.5 g and «20 шт» would multiply out
// to twenty boxes; the «№» is the shop telling us the pieces are inside the
// box rather than being the box. One of them and an honest note is the right
// answer there, exactly as before. A «№1» is not such a box — it says the
// carton holds a single bottle — so it stays a countable thing.
func countsAsPacks(requestedUnit, productName string) bool {
	if soldInBoxes(requestedUnit) {
		return false
	}
	if counted := countPattern.FindStringSubmatch(productName); counted != nil {
		if inside, err := strconv.ParseFloat(counted[1], 64); err == nil && inside > 1 {
			return false
		}
	}
	return true
}

// soldInBoxes reports whether the unit names something a shop never sells one
// of. A shopper can buy three onions; nobody sells three tablets.
func soldInBoxes(unit string) bool {
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "таб", "капс":
		return true
	default:
		return false
	}
}

func scaleOf(q quantity) float64 {
	switch q.unit {
	case "кг", "л":
		return 1000
	default:
		return 1
	}
}

func clampPacks(value float64) int32 {
	switch {
	case value < 1 || math.IsNaN(value):
		return 1
	case value > maxPacks:
		return maxPacks
	default:
		return int32(value)
	}
}

func trimFloat(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// coverageOfBasket describes what is actually in the basket against what was
// asked for. Unlike coverageFor, which decides how much to add, this reports on
// a selection the buyer may since have changed by hand.
func coverageOfBasket(
	requestedAmount float64,
	requestedUnit, productName string,
	packs int32,
) coverage {
	needed := parseQuantity(requestedAmount, requestedUnit)
	if requestedAmount <= 0 || needed.kind == measureUnknown {
		return coverage{Packs: packs, Verified: true}
	}

	pack, ok := packOf(productName)
	if !ok {
		if needed.kind == measureCount {
			return coverage{
				Packs:    packs,
				Verified: float64(packs) >= requestedAmount,
				Text: fmt.Sprintf(
					"нужно %s %s, взято %d",
					trimFloat(requestedAmount), requestedUnit, packs,
				),
			}
		}
		return coverage{
			Packs:    packs,
			Verified: false,
			Text:     "фасовка не указана — проверьте количество",
		}
	}

	// Counted in pieces against a countable thing: the packs in the basket are
	// the pieces, so the line reads as plainly as any other and the warning
	// that used to sit under it was describing a mismatch that is not there.
	if needed.kind == measureCount && pack.kind != needed.kind && countsAsPacks(requestedUnit, productName) {
		if float64(packs) < requestedAmount {
			return coverage{
				Packs:    packs,
				Verified: false,
				Text: fmt.Sprintf(
					"нужно %s %s, взято %d",
					trimFloat(requestedAmount), requestedUnit, packs,
				),
			}
		}
		return coverage{
			Packs:    packs,
			Verified: true,
			Text: fmt.Sprintf(
				"%d × %s %s",
				packs, trimFloat(pack.amount/scaleOf(pack)), pack.unit,
			),
		}
	}

	if pack.kind != needed.kind {
		return coverage{
			Packs:    packs,
			Verified: false,
			Text: fmt.Sprintf(
				"нужно %s %s, продаётся по %s %s — проверьте",
				trimFloat(requestedAmount), requestedUnit,
				trimFloat(pack.amount/scaleOf(pack)), pack.unit,
			),
		}
	}

	have := pack.amount * float64(packs)

	return coverage{
		Packs:    packs,
		Verified: have >= needed.amount,
		Text: fmt.Sprintf(
			"%d × %s %s = %s %s",
			packs,
			trimFloat(pack.amount/scaleOf(pack)), pack.unit,
			trimFloat(have/scaleOf(needed)), needed.unit,
		),
	}
}
