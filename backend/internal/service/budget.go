package service

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"beauty-ai/internal/db/sqlc"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

// The sum the buyer names, and the shelf that never hears it.
//
// From live QA. «Подарок девушке за 100 сомон» — the checklist closed every
// graph it has, including the one about money, and the list came back at 121
// сомони: крем для рук 38, крем для тела 66, маска 17. Nothing was wrong with
// the products. The budget had simply never left the conversation: there was no
// field for it in the plan and no code anywhere that compared a total to
// anything, so the answer to a question the assistant itself insisted on asking
// decided precisely nothing.
//
// The same defect the fragrance field had, one axis over — a wish collected and
// dropped — and it fails worse. A perfume that smells wrong is still a perfume;
// a gift twenty per cent over the money somebody has is a list they cannot buy.
//
// Two rules keep the correction honest.
//
// It only ever picks cheaper. A budget is a ceiling, not a target: nobody who
// says «за 100» wants the assistant to spend the rest of it on a better cream
// than the shelf would have chosen for them, so no position is ever upgraded
// past the pick relevance had already made.
//
// And it only picks from the card. Every swap lands on a product that was
// already among the alternatives under that line, so the buyer can see what was
// traded and undo it in one tap. Reaching past them for a cheaper bottle the
// card never offered would fix the total by making the choice unverifiable.
//
// Nothing is ever removed. When even the cheapest of everything is over budget,
// the list stands as it is and the note says so plainly: which position to drop
// is the buyer's decision, and an assistant that quietly deletes the маска to
// make its arithmetic work has answered a question nobody asked it.

// The other half of the same defect: the sum that was never reached.
//
// The rule above — a budget is a ceiling, never a target — is right about a
// shopping list and wrong about a present, and it took a live run to see which
// one was being served. «Бюджет 1000 сомони, хочу сделать подарок девушке» came
// back at 336: парфюм 281, крем для рук 38, маска 17. Nothing was over
// anything, so this file did nothing at all, correctly by its own rule.
//
// Raising the sum made the answer worse, which is what makes it a defect rather
// than a preference. The same request at 200 сомони produced 174 — a sensible
// 87% of the money. At 3000 it produced 167: five per cent, a cheaper basket out
// of fifteen times the budget, because the extra money reached no decision
// anywhere. A ceiling that is never approached is not a constraint, it is a
// number the buyer typed into a form.
//
// A present is the case where the sum is the point. Nobody sets aside a thousand
// сомони for somebody's birthday hoping to be talked down to three hundred: the
// money is a statement about the occasion, and a list that spends a third of it
// has misread the occasion, not saved the buyer anything. So for a gift — and
// only for a gift, because «молоко, хлеб, до 500» means the opposite — the pass
// runs in both directions.
//
// Every rule the downward pass keeps, this one keeps too. It only picks from the
// card, so the swap is visible and undoable in one tap. It never adds a
// position, so the shape of the list is still the planner's. It never exceeds
// the sum. And it says what it did, for the same reason the other sentence
// exists: a list that quietly costs three times what it did a moment ago is the
// assistant spending somebody's money without telling them.

// The dear half of the shelf, which nothing could see.
//
// The upward pass above can only land on a product that is already among the
// alternatives on the card — deliberately, so the buyer can see what was chosen
// and undo it in one tap. That rule is only worth anything if the card carries
// the range. It did not.
//
// PriceCandidates ends its ordering with "cheapest last" and then takes
// @row_limit rows, which makes the limit a price ceiling as much as a size one:
// for «парфюмерная вода» the thirty rows a position gets top out at 154 сомони
// against a shelf that reaches 1043. So the whole pipeline — the pick, the card,
// the budget pass, the model's own sense of what a present costs — was reading
// the bottom of every category and nothing else. A thousand сомони could not
// have been spent by any code path that existed, which is why raising the sum
// made the basket cheaper rather than dearer.
//
// Reading deeper is only done for a present with a sum behind it. On an ordinary
// list cheap-first is the right default and there is nothing to look for at the
// dear end, so that path keeps the thirty rows it always had.

// giftCandidates is how deep a budgeted present reads its shelf.
//
// Past the widest category this catalogue has — помада is 405 rows — because a
// limit short of the category is the same price ceiling in a different disguise.
// It costs one query per position, on the one turn that assembles a gift.
const giftCandidates = 500

// giftAlternatives is how many dearer options such a position gains.
//
// Three, spread across the range rather than bunched at its top: the card is
// meant to show the buyer what their money reaches, and three points between
// what relevance picked and what they set aside says that better than one
// expensive bottle appended to a list of cheap ones.
const giftAlternatives = 3

// spreadGiftOptions puts the dear end of each position on the card.
//
// It only ever adds. What relevance picked stays picked and stays where it was —
// this runs before the passes that re-choose, and its whole job is to make sure
// they and the buyer have the range in front of them when they do.
func (s *Service) spreadGiftOptions(
	ctx context.Context, resolved []resolvedItem, budget float64,
) {
	// Against the share rather than the whole sum when the list is for several
	// people. A card offering the mother a bottle that would eat both halves of
	// the budget is showing her a choice the basket will refuse to make.
	ceiling := decimal.NewFromFloat(budget)
	if groups := recipientGroups(resolved); len(groups) > 1 {
		ceiling = decimal.NewFromFloat(budget / float64(len(groups)))
	}

	for i := range resolved {
		entry := &resolved[i]
		if entry.chosen == nil || len(entry.options) == 0 {
			continue
		}

		// Pinned to a product the buyer named. They chose it; the shelf around
		// it is not the answer to anything they asked.
		if entry.item.ProductRef > 0 {
			continue
		}

		wide, err := s.candidatesFor(
			ctx, entry.src.ID, entry.src.ExcludeRx, entry.item, giftCandidates)
		if err != nil {
			s.log.Warn("failed to widen a gift position",
				zap.String("query", entry.item.Query), zap.Error(err))
			continue
		}

		added := dearerOptions(wide, entry.options, entry.chosen.Price, ceiling)
		if len(added) == 0 {
			continue
		}

		// chosen points into the option slice, and appending can move it.
		chosenID := entry.chosen.ID
		entry.options = append(entry.options, added...)
		for j := range entry.options {
			if entry.options[j].ID == chosenID {
				entry.chosen = &entry.options[j]
				break
			}
		}
	}
}

// dearerOptions picks the alternatives worth adding: dearer than what is on the
// card, no dearer than the sum, and spaced across that range.
func dearerOptions(
	pool, have []sqlc.PriceCandidatesRow,
	floor, ceiling decimal.Decimal,
) []sqlc.PriceCandidatesRow {
	seen := make(map[int64]struct{}, len(have))
	for _, h := range have {
		seen[h.ID] = struct{}{}
	}

	up := make([]sqlc.PriceCandidatesRow, 0, len(pool))
	for _, c := range pool {
		if _, ok := seen[c.ID]; ok {
			continue
		}
		if !c.Price.GreaterThan(floor) || c.Price.GreaterThan(ceiling) {
			continue
		}
		up = append(up, c)
	}
	if len(up) == 0 {
		return nil
	}

	sort.Slice(up, func(a, b int) bool { return up[a].Price.LessThan(up[b].Price) })
	if len(up) <= giftAlternatives {
		return up
	}

	// Evenly spaced and ending on the dearest that fits: the top of the range is
	// the part the budget was actually about.
	out := make([]sqlc.PriceCandidatesRow, 0, giftAlternatives)
	for k := 1; k <= giftAlternatives; k++ {
		out = append(out, up[len(up)*k/giftAlternatives-1])
	}
	return out
}

// aimShare is how much of a gift's budget has to be unspent before the upward
// pass is worth running.
//
// Three fifths, so that a list which already lands near the sum is left exactly
// as relevance built it. The failures worth correcting were at a third and at a
// twentieth; a basket at seventy per cent of the budget is a sensible present,
// and nudging it to ninety would be the shop upselling for the sake of the
// arithmetic — which is the thing the ceiling rule was written to prevent, and
// it is still right about that.
const aimShare = 0.6

// fitBudget re-picks a list so its total fits the sum the buyer named, and
// returns the sentence explaining what it did — empty when it did nothing.
//
// The picks are rewritten in place, so the proposal and the approval get the
// same list out of the same stored budget. That is not a nicety: the card is
// drawn from one pass and the basket assembled from another, and a budget
// applied to only one of them would put a product on screen and a different one
// in the basket, which is the class of defect this file's neighbours exist to
// close.
// budgetLine is one position as the two passes see it: where it sits in the
// resolved list, which option is on it now, and what every option under it
// would cost.
//
// A position nothing answered costs nothing and never becomes a line; a position
// pinned to a product the buyer named has one option and stays on it.
type budgetLine struct {
	at       int             // index into resolved
	current  int             // index into options of what is picked now
	original decimal.Decimal // what relevance picked, the ceiling for the downward pass
	cheapest int             // index into options
	cost     []decimal.Decimal
}

// One sum, more than one person.
//
// «Подарок девушке и маме, бюджет 1000» is one errand with one budget and two
// people in it, and every pass in this file was written for a list with one.
// Left alone, the upward pass would walk the positions in planner order and
// hand the first person most of the thousand — the girlfriend's perfume at 893
// and the mother's hand cream at whatever was left — which is a worse answer
// than the under-spending it was written to fix, because now the money went
// somewhere and it went to the wrong place.
//
// So the sum is split before anything is fitted, and each person's share is
// fitted on its own. Evenly, and that is a decision rather than an oversight:
// the buyer said one number about two people and nothing about the ratio, so
// any other split would be the shop deciding whose present matters more. The
// sentence says the split out loud, which is what makes it correctable —
// «девушке 700, маме 300» is a thing somebody can then ask for.

// fitBudget fits a list to the sum the buyer named, and returns the sentence
// explaining what it did — empty when it did nothing.
//
// The picks are rewritten in place, so the proposal and the approval get the
// same list out of the same stored budget. That is not a nicety: the card is
// drawn from one pass and the basket assembled from another, and a budget
// applied to only one of them would put a product on screen and a different one
// in the basket, which is the class of defect this file's neighbours exist to
// close.
func fitBudget(resolved []resolvedItem, budget float64, gift, tajik bool) string {
	if budget <= 0 || len(resolved) == 0 {
		return ""
	}

	groups := recipientGroups(resolved)

	// One person, or nobody named — which is what almost every list is.
	if len(groups) < 2 {
		spent, outcome := fitShare(resolved, everyIndex(resolved), budget, gift)
		return outcome.sayOf(decimal.NewFromFloat(budget), spent, tajik)
	}

	share := budget / float64(len(groups))
	shares := make([]spentShare, 0, len(groups))
	moved := false

	for _, g := range groups {
		spent, outcome := fitShare(resolved, g.at, share, gift)
		if outcome != budgetUntouched {
			moved = true
		}
		shares = append(shares, spentShare{
			who:   g.who,
			spent: spent,
			over:  outcome == budgetOverflow,
		})
	}

	if !moved {
		return ""
	}
	return saySplit(decimal.NewFromFloat(budget), decimal.NewFromFloat(share), shares, tajik)
}

// recipientGroup is one person's half of a shared list.
type recipientGroup struct {
	who string
	at  []int
}

// recipientGroups splits the resolved list by who each position is for, keeping
// the order the planner wrote them in.
//
// Positions with nobody on them join the first group rather than forming one of
// their own. A list where the model attributed three lines out of four is not a
// list for three people and a ghost; the unattributed line is part of the errand
// and has to be paid for out of somebody's share.
func recipientGroups(resolved []resolvedItem) []recipientGroup {
	groups := make([]recipientGroup, 0, 2)
	index := make(map[string]int, 2)

	for i := range resolved {
		who := resolved[i].item.For
		if who == "" {
			if len(groups) == 0 {
				continue
			}
			groups[0].at = append(groups[0].at, i)
			continue
		}
		at, ok := index[who]
		if !ok {
			index[who] = len(groups)
			groups = append(groups, recipientGroup{who: who, at: []int{i}})
			continue
		}
		groups[at].at = append(groups[at].at, i)
	}

	// Nothing was attributed at all, or only one person was: the caller treats
	// both as the ordinary single-budget list.
	if len(groups) < 2 {
		return nil
	}

	// Unattributed positions that came before the first named one.
	for i := range resolved {
		if resolved[i].item.For != "" {
			break
		}
		groups[0].at = append([]int{i}, groups[0].at...)
	}
	return groups
}

func everyIndex(resolved []resolvedItem) []int {
	at := make([]int, len(resolved))
	for i := range resolved {
		at[i] = i
	}
	return at
}

// budgetOutcome is what a pass did to one share.
type budgetOutcome int

const (
	budgetUntouched budgetOutcome = iota
	budgetTrimmed
	budgetOverflow
	budgetAimed
)

// spentShare is what one person's half came to.
type spentShare struct {
	who   string
	spent decimal.Decimal
	over  bool
}

// fitShare fits the positions at the given indexes to one sum.
func fitShare(
	resolved []resolvedItem, at []int, budget float64, gift bool,
) (decimal.Decimal, budgetOutcome) {
	limit := decimal.NewFromFloat(budget)

	lines := make([]budgetLine, 0, len(at))
	total := decimal.Zero

	for _, i := range at {
		entry := &resolved[i]
		if entry.chosen == nil || len(entry.options) == 0 {
			continue
		}

		costs := make([]decimal.Decimal, len(entry.options))
		cheapest := 0

		// Which option is the one on the card. Found by id rather than by
		// pointer: a position the buyer pinned carries a row built for it
		// rather than one taken out of the option slice, and comparing
		// addresses would silently make every pinned line look re-pickable.
		current := -1
		for j, option := range entry.options {
			costs[j] = costOf(entry.item.Qty, entry.item.Unit, option)
			if costs[j].LessThan(costs[cheapest]) {
				cheapest = j
			}
			if option.ID == entry.chosen.ID {
				current = j
			}
		}

		original := costOf(entry.item.Qty, entry.item.Unit, *entry.chosen)
		total = total.Add(original)
		lines = append(lines, budgetLine{
			at:       i,
			current:  current,
			original: original,
			cheapest: cheapest,
			cost:     costs,
		})
	}

	if len(lines) == 0 {
		return total, budgetUntouched
	}

	if total.GreaterThan(limit) {
		return trimToBudget(resolved, lines, limit)
	}

	// A present is the one list where the sum named is a target rather than a
	// ceiling. Everywhere else an unspent budget is the buyer's to keep.
	if gift && total.LessThan(limit.Mul(decimal.NewFromFloat(aimShare))) {
		return aimAtBudget(resolved, lines, total, limit)
	}
	return total, budgetUntouched
}

// trimToBudget re-picks a list downwards until it fits.
func trimToBudget(
	resolved []resolvedItem, lines []budgetLine, limit decimal.Decimal,
) (decimal.Decimal, budgetOutcome) {
	// The floor: the cheapest the card can offer for every line.
	floor := decimal.Zero
	for _, l := range lines {
		floor = floor.Add(l.cost[l.cheapest])
		resolved[l.at].chosen = &resolved[l.at].options[l.cheapest]
	}

	if floor.GreaterThan(limit) {
		return floor, budgetOverflow
	}

	// It fits at the floor, so the rest of the budget goes back into the list —
	// in the order the planner wrote it, which is the order it thought in: the
	// core positions are first, and they are the ones worth spending on.
	spent := floor
	for _, l := range lines {
		room := limit.Sub(spent)
		best := l.cheapest

		for j, cost := range l.cost {
			if cost.GreaterThan(l.original) {
				continue // never more than relevance would have picked
			}
			if cost.Sub(l.cost[l.cheapest]).GreaterThan(room) {
				continue // does not fit in what is left
			}
			if cost.GreaterThan(l.cost[best]) {
				best = j
			}
		}

		spent = spent.Add(l.cost[best]).Sub(l.cost[l.cheapest])
		resolved[l.at].chosen = &resolved[l.at].options[best]
	}
	return spent, budgetTrimmed
}

// aimAtBudget re-picks a gift upwards, toward the sum that was set aside.
//
// The mirror image of the loop above and bounded in the same three ways. It
// walks the lines in the order the planner wrote them, so the position it
// thought of first is the one the money reaches; it never moves a line past
// what is left, so the total cannot cross the sum; and it only ever lands on a
// product already among the alternatives on that card, so the buyer can see what
// was chosen and put it back in one tap.
//
// Nothing is added. A present with more money behind it is a better version of
// the same present, not a longer list — inventing a fourth position to use up
// the budget would be this pass deciding what the gift is, which is the
// planner's job and was done with the whole conversation in front of it.
func aimAtBudget(
	resolved []resolvedItem,
	lines []budgetLine,
	total, limit decimal.Decimal,
) (decimal.Decimal, budgetOutcome) {
	spent := total
	moved := false

	for _, l := range lines {
		// Pinned to a product the buyer named. Their choice is not ours to
		// improve on, however much room is left.
		if l.current < 0 {
			continue
		}

		room := limit.Sub(spent)
		best := l.current

		for j, cost := range l.cost {
			if !cost.GreaterThan(l.cost[best]) {
				continue // only ever upwards from what is on the card now
			}
			if cost.Sub(l.cost[l.current]).GreaterThan(room) {
				continue // does not fit in what is left
			}
			best = j
		}

		if best == l.current {
			continue
		}

		spent = spent.Add(l.cost[best]).Sub(l.cost[l.current])
		resolved[l.at].chosen = &resolved[l.at].options[best]
		moved = true
	}

	// Nothing better was on any card. The list stands, and there is nothing to
	// tell the buyer: a sentence about a budget that changed no decision is the
	// defect this whole file exists to close, one level up.
	if !moved {
		return spent, budgetUntouched
	}
	return spent, budgetAimed
}

// sayOf is what the buyer is told about a list with one budget behind it.
//
// The spent total travels out of the pass rather than being recomputed here, so
// the number in the sentence is the one the pass actually arrived at.
func (o budgetOutcome) sayOf(limit, spent decimal.Decimal, tajik bool) string {
	switch o {
	case budgetOverflow:
		if tajik {
			return fmt.Sprintf(overBudgetTG, trimDecimal(limit), trimDecimal(spent))
		}
		return fmt.Sprintf(overBudgetRU, trimDecimal(limit), trimDecimal(spent))
	case budgetTrimmed:
		if tajik {
			return fmt.Sprintf(underBudgetTG, trimDecimal(limit), trimDecimal(spent))
		}
		return fmt.Sprintf(underBudgetRU, trimDecimal(limit), trimDecimal(spent))
	case budgetAimed:
		if tajik {
			return fmt.Sprintf(aimedTG, trimDecimal(limit), trimDecimal(spent))
		}
		return fmt.Sprintf(aimedRU, trimDecimal(limit), trimDecimal(spent))
	default:
		return ""
	}
}

// saySplit is what the buyer is told when one sum was divided between people.
//
// It names the split and then each person's total, because those are the two
// numbers somebody would otherwise have to reconstruct off the card — and the
// split is the assumption most worth contradicting. A buyer who reads «поровну,
// по 500» and wanted 700 and 300 now knows exactly what to say next; one who
// reads only a grand total has to work out that a decision was made at all.
func saySplit(budget, share decimal.Decimal, shares []spentShare, tajik bool) string {
	parts := make([]string, 0, len(shares))
	over := make([]string, 0, len(shares))

	for _, s := range shares {
		parts = append(parts, s.who+" — "+trimDecimal(s.spent))
		if s.over {
			over = append(over, s.who)
		}
	}

	line := fmt.Sprintf(splitRU, trimDecimal(budget), trimDecimal(share),
		strings.Join(parts, ", "))
	if tajik {
		line = fmt.Sprintf(splitTG, trimDecimal(budget), trimDecimal(share),
			strings.Join(parts, ", "))
	}

	if len(over) > 0 {
		if tajik {
			return line + " " + fmt.Sprintf(splitOverTG, strings.Join(over, ", "))
		}
		return line + " " + fmt.Sprintf(splitOverRU, strings.Join(over, ", "))
	}
	return line
}

const (
	splitRU = "Бюджет %s сомони разделил поровну — по %s на человека: %s. " +
		"Если нужно иначе, скажите, сколько на кого."

	splitTG = "Буҷаи %s сомониро баробар тақсим кардам — ба ҳар кас %s: %s. " +
		"Агар тавري дигар лозим бошад, гӯед, ба кӣ чанд."

	// Named rather than folded into the total: whose half did not fit is the
	// one thing the buyer has to decide about, and a sum that is quietly over
	// on one side reads as arithmetic nobody checked.
	splitOverRU = "На %s даже самое доступное выходит дороже этой доли — " +
		"уберите что-нибудь оттуда или подтвердите как есть."

	splitOverTG = "Барои %s ҳатто арзонтарин вариант аз ин ҳисса зиёдтар " +
		"мебарояд — аз он ҷо чизе бароред ё ҳамин тавр тасдиқ кунед."
)

// costOf is what one option costs for one position: its price times the number
// of packs the position actually needs.
//
// The packs matter even though cosmetics are bought by the piece. «Добавь 3
// таких» is one line at three times the price, and a budget check that priced
// it once would approve a basket at three times the sum it just promised.
func costOf(qty float64, unit string, option sqlc.PriceCandidatesRow) decimal.Decimal {
	packs := max(coverageFor(qty, unit, option.Name).Packs, 1)
	return option.Price.Mul(decimal.NewFromInt(int64(packs)))
}

// joinSentences puts our sentence after the assistant's own without gluing the
// two together.
//
// The assistant's comes first, for the reason appendNote gives on the planner's
// side of the same problem: its sentence is about what the buyer asked for, and
// ours is a correction to it. A correction printed above the answer reads as the
// shop arguing before it has helped.
func joinSentences(reply, extra string) string {
	reply = strings.TrimSpace(reply)
	extra = strings.TrimSpace(extra)
	switch {
	case extra == "":
		return reply
	case reply == "":
		return extra
	}
	return reply + "\n\n" + extra
}

// What the buyer is told about their own money.
//
// Both sentences name the two numbers that matter — what they said and what it
// came to — because the whole complaint this file answers is a total nobody
// mentioned. The proposal is present tense and offers rather than reports: the
// basket is still empty at this point, and the note rules that govern the
// model's own sentence govern ours too.
const (
	underBudgetRU = "Уложил в ваш бюджет %s сомони: выходит %s. " +
		"Где можно, предлагаю вариант подешевле — остальные варианты остались в карточке."

	overBudgetRU = "В %s сомони этот список не укладывается: даже самые доступные " +
		"варианты дают %s. Уберите что-нибудь из списка или подтвердите как есть."

	underBudgetTG = "Ба буҷаи шумо — %s сомонӣ — ҷо кардам: ҳамагӣ %s мешавад. " +
		"Дар куҷое ки мумкин буд, варианти арзонтарро пешниҳод мекунам; " +
		"вариантҳои дигар дар корт мондаанд."

	overBudgetTG = "Ин рӯйхат ба %s сомонӣ ҷо намешавад: ҳатто арзонтарин " +
		"вариантҳо %s медиҳанд. Аз рӯйхат чизе бароред ё ҳамин тавр тасдиқ кунед."

	// What a buyer is told when the list was moved up rather than down.
	//
	// It names the same two numbers as its neighbours, and for the same reason:
	// the complaint being answered is a sum that decided nothing. It also offers
	// the way back in the same breath — this pass spends more of somebody's
	// money than relevance would have, and a change in that direction has to
	// come with the door open, not merely be announced.
	aimedRU = "Бюджет %s сомони — собрал ближе к этой сумме: выходит %s. " +
		"Если хочется скромнее, под каждой позицией в карточке есть варианты дешевле."

	aimedTG = "Буҷа %s сомонӣ — наздиктар ба ҳамин маблағ ҷамъ кардам: " +
		"ҳамагӣ %s мешавад. Агар хоҳед арзонтар бошад, дар корт зери ҳар " +
		"мавқеъ вариантҳои арзонтар ҳастанд."
)
