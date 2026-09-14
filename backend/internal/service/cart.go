package service

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/planner"
	"beauty-ai/internal/profile"
	"beauty-ai/internal/refresh"
	"beauty-ai/internal/retrieve"
	"beauty-ai/internal/source"
	"context"
	json "encoding/json/v2"
	"errors"
	"github.com/pgvector/pgvector-go"
	"math"
	"slices"
	"strings"
	"time"

	"beauty-ai/internal/markdown"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

const (
	priceCandidates = 30
	shownOptions    = 7
)

const (
	noteNotFound   = "не нашлось ни в одном магазине"
	noteOutOfStock = "закончился"
	noteGone       = "товара больше нет в каталоге"
	noteNothing    = "ничего не выбрано"
	noteExcluded   = "выключено"
)

// defaultGoal labels a list the planner could not name. It still needs a goal
// row: without one the position belongs to no task and never gets checked for
// completeness.
const defaultGoal = "Список покупок"

// resolvedItem is one requested position matched against the catalogues,
// together with the shop it was found in. Positions carry their own shop
// because a task rarely lives on one set of shelves: a packing list is food,
// soap and a plaster, and those are three different counters.
type resolvedItem struct {
	item    dto.SearchItem
	src     source.Source
	chosen  *sqlc.PriceCandidatesRow
	options []sqlc.PriceCandidatesRow

	// viaCard says the position was answered from the product cards, which
	// is what makes it the chooser's business; reason is the chooser's one
	// line about the pick, empty until it has spoken.
	viaCard bool
	reason  string
}

// pinnedProduct is a position the assistant has already named, resolved to that
// exact product rather than to whatever the shelf ranks first.
//
// The defect it answers: the consultation recommends Sanoro, the buyer writes
// "добавьте его", and the position that reaches this file is the ordinary query
// "крем для тела" — which the catalogue answers with its own best pick. Zenkai
// went into the basket under a sentence recommending Sanoro, and nothing on
// screen said the two were different products.
//
// Every failure falls back to the ordinary search rather than to an error. An
// id that names nothing, a product from a shop that has since gone dark, a
// model that invented a number: none of those is a reason to refuse the
// position, and the search is what would have happened anyway.
func (s *Service) pinnedProduct(ctx context.Context, item dto.SearchItem) (resolvedItem, bool) {
	if item.ProductRef <= 0 {
		return resolvedItem{}, false
	}

	product, err := s.store.GetProduct(ctx, item.ProductRef)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			s.log.Warn("failed to read the pinned product",
				zap.Int64("product_id", item.ProductRef), zap.Error(err))
		}
		return resolvedItem{}, false
	}

	src, ok := s.sources.ByID(product.Source)
	if !ok || !src.IsLive() {
		return resolvedItem{}, false
	}

	row := sqlc.PriceCandidatesRow{
		ID:    product.ID,
		ExtID: product.ExtID,
		Name:  product.Name,
		// Already net of any expiry discount, with the three fields beside it
		// so the card can say why — the same shape AddAlternative writes.
		Price:         product.Price,
		ListPrice:     product.ListPrice,
		DiscountPct:   product.DiscountPct,
		DiscountUntil: product.DiscountUntil,
		Stock:         product.Stock,
		IsRx:          product.IsRx,
		ImageUrl:      product.ImageUrl,
		ImageAlt:      product.ImageAlt,
		Brand:         product.Brand,
		VolumeMl:      product.VolumeMl,
		Actives:       product.Actives,
		Spf:           product.Spf,

		// It was named, not merely matched. Nothing another shop offers can
		// answer this position better.
		ByName: true,
	}

	// The one product is also the whole option list: the buyer asked for this
	// one, and offering alternatives under it would re-open the choice they
	// have just made.
	return resolvedItem{
		item:    item,
		src:     src,
		chosen:  &row,
		options: []sqlc.PriceCandidatesRow{row},
	}, true
}

// resolveIn matches one position against one shop.
func (s *Service) resolveIn(
	ctx context.Context,
	src source.Source,
	item dto.SearchItem,
) (resolvedItem, error) {
	candidates, pick, viaCard, err := s.candidatesWithPick(ctx, src.ID, src.ExcludeRx, item, priceCandidates)
	if err != nil {
		return resolvedItem{}, err
	}

	// The chooser's word from the turn the card was drawn: nothing on the
	// shelf fits, or this bottle — when it is still on the shelf. Either way
	// the approval assembles what the card showed rather than choosing again.
	if item.Pick == pickNone {
		_, options := pickForRequest(item, candidates)
		return resolvedItem{item: item, src: src, options: options, viaCard: viaCard, reason: item.Reason}, nil
	}
	reason := ""
	if item.Pick > 0 {
		for i := range candidates {
			if candidates[i].ID == item.Pick {
				pick = i
				reason = item.Reason
				break
			}
		}
	}
	if pick >= 0 && pick < len(candidates) {
		return resolvedItem{
			item: item, src: src, chosen: &candidates[pick],
			options: showOptions(candidates, pick), viaCard: viaCard, reason: reason,
		}, nil
	}

	chosen, options := pickForRequest(item, candidates)
	return resolvedItem{item: item, src: src, chosen: chosen, options: options, viaCard: viaCard}, nil
}

// resolveItems places every position in the shop that actually stocks it.
//
// The planner names one shop before it knows what is on any shelf, and the
// list used to be priced there and nowhere else: a packing list landed in the
// supermarket, and the plaster and the antiseptic came back as "нет в этом
// магазине" with a button to fetch them from the pharmacy by hand. The list is
// the buyer's task, not the shop's assortment, so the shops are matched to it
// rather than the other way round.
//
// The planner's shop still wins ties. It read the request and is usually right
// about where the bulk of the list belongs, and moving a position to another
// shop over a few tenge is not a service.
func (s *Service) resolveItems(
	ctx context.Context,
	preferred source.Source,
	items []dto.SearchItem,
) ([]resolvedItem, int, error) {
	shops := s.sources.Live()
	resolved := make([]resolvedItem, 0, len(items))
	covered := 0

	for _, item := range items {
		// A position pinned to a product the assistant already named is not
		// searched for at all: the choice has been made, in front of the buyer.
		if pinned, ok := s.pinnedProduct(ctx, item); ok {
			resolved = append(resolved, pinned)
			covered++
			continue
		}

		best, err := s.resolveIn(ctx, preferred, item)
		if err != nil {
			return nil, 0, err
		}

		// The preferred shop sells the thing under its own name: nothing
		// another shop offers can be a better answer, so stop looking. Nor
		// is a position the chooser left open re-filled from another shop:
		// «ничего не подошло» was said about the cards, not about the branch.
		if !namedMatch(best) && best.item.Pick != pickNone {
			for _, shop := range shops {
				if shop.ID == preferred.ID {
					continue
				}

				other, err := s.resolveIn(ctx, shop, item)
				if err != nil {
					return nil, 0, err
				}
				if betterMatch(other, best) {
					best = other
				}
			}
		}

		if best.chosen != nil {
			covered++
		}
		resolved = append(resolved, best)
	}

	return resolved, covered, nil
}

// resolveWithinBudget resolves a plan's positions and fits what they cost to
// the sum the buyer named.
//
// Both halves of the turn call this rather than resolveItems: the card is drawn
// from one pass and the basket assembled from another, and a budget honoured in
// only one of them would name one product on screen and put a different one in
// the basket. The same stored budget over the same catalogue gives the same
// answer twice, which is what makes the two passes agree.
//
// The sentence it returns is for the proposal, where the buyer is still
// deciding. The approval says what it added in the names of the products it
// added, and those are already the fitted ones.
func (s *Service) resolveWithinBudget(
	ctx context.Context,
	preferred source.Source,
	plan *planner.Plan,
) ([]resolvedItem, string, error) {
	resolved, _, err := s.resolveItems(ctx, preferred, plan.Items)
	if err != nil {
		return nil, "", err
	}

	// The chooser reads the cards of what the shelf ranked and settles each
	// care position once, on the turn the card is drawn. Its picks — and the
	// shelf's own, where it did not speak — are written into the plan, so
	// the approval, which resolves this same plan again, assembles the
	// bottles the card showed. A plan that already carries picks is that
	// approval, and is left alone.
	rejected := ""
	if !hasPicks(plan.Items) {
		rejected = s.choose(ctx, plan, resolved)
		// The set as chemistry: actives that must not be layered and strong
		// actives that must not be doubled are re-picked here, before the
		// picks are frozen, so the card and the basket both show the set
		// that passed. See harmonise.
		rejected = joinSentences(rejected, s.harmonise(ctx, plan, resolved))
		freezePicks(plan, resolved)
	}

	// Which language to say it in, read off the plan rather than the
	// conversation: the goal and the note are the model's own words in the
	// buyer's language, and they are what travels with a stored list into the
	// approval, where the conversation no longer does.
	tajik := planner.WrittenInTajik(plan.Goal + " " + plan.Note)

	// Whether the sum is a ceiling or a target, read off the same stored plan
	// for the same reason the language is: the conversation is gone by the time
	// an approval is priced, and both passes have to reach the same verdict for
	// the card and the basket to agree.
	gift := planner.IsGift(plan.Goal, plan.Note)

	// The card has to carry the range before anything can choose across it.
	if gift && plan.Budget > 0 {
		s.spreadGiftOptions(ctx, resolved, plan.Budget)
	}

	told := fitBudget(resolved, plan.Budget, gift, tajik)
	if told != "" {
		s.log.Info("list re-picked against the stated budget",
			zap.Float64("budget", plan.Budget), zap.Bool("gift", gift),
			zap.String("goal", plan.Goal))
	}
	return resolved, joinSentences(rejected, told), nil
}

// hasPicks reports whether the chooser has already spoken about this plan.
func hasPicks(items []dto.SearchItem) bool {
	for _, it := range items {
		if it.Pick != 0 {
			return true
		}
	}
	return false
}

// freezePicks writes the shelf's own choice into every card-answered position
// the chooser left alone, so a failed or silent chooser still leaves a plan
// the approval resolves the same way the card did.
func freezePicks(plan *planner.Plan, resolved []resolvedItem) {
	for i := range resolved {
		if i >= len(plan.Items) || !resolved[i].viaCard || plan.Items[i].Pick != 0 {
			continue
		}
		if resolved[i].chosen != nil {
			plan.Items[i].Pick = resolved[i].chosen.ID
		}
	}
}

// namedMatch reports whether the position was found under its own name rather
// than through the shop's tags. A name match is the specific one.
func namedMatch(r resolvedItem) bool {
	return r.chosen != nil && r.chosen.ByName
}

// betterMatch ranks one shop's answer against another's for the same position:
// something beats nothing, and a name match beats a tag match.
func betterMatch(candidate, current resolvedItem) bool {
	if candidate.chosen == nil {
		return false
	}
	if current.chosen == nil {
		return true
	}
	return namedMatch(candidate) && !namedMatch(current)
}

// assembled is what one approval actually did to the basket.
//
// The count and the products are both carried because they answer different
// halves of the same sentence: how many positions were written, and which
// things the buyer will be handed at the till. Saying "добавил крем для тела
// 1 шт" — the position, echoed back — tells somebody nothing they did not just
// read on screen, and it is the same sentence whichever of three creams went in.
type assembled struct {
	Cart *dto.Cart

	// Added counts the positions written, including the ones no shop could
	// answer: they are in the list, they are simply not buyable yet.
	Added int

	// Bought are the products chosen for those positions, in the order they
	// were added. Shorter than Added whenever something was not found.
	Bought []boughtProduct

	// Updated counts the positions that were already in the basket and whose
	// amount this approval changed.
	//
	// Kept apart from Added because they answer different questions and the
	// buyer asked both: nothing was added — the bottle was already there — and
	// something did change, which is the whole reason they wrote. Folding an
	// update into Added would claim a second bottle went in; leaving it out of
	// the count entirely is what made «добавь мне 3 таких штук» answer «ничего
	// не добавлял» over a list that had just been told to say four.
	Updated int

	// Changed are those positions, in the order they were updated.
	Changed []requantified
}

// requantified is one position of the basket whose amount an approval changed,
// reduced to what a sentence says about it.
type requantified struct {
	// Title is what the line is called: the product actually in the basket when
	// there is one, and the position's own words when no shop could answer it.
	//
	// The product in the basket rather than the one this turn resolved. A
	// position with no product_ref is re-resolved on every pass and the
	// catalogue's second-best answer is a different SKU — naming that one would
	// tell the buyer their basket holds a bottle it does not.
	Title string

	// Qty and Unit are the amount the position asks for now, which is the only
	// number worth printing: the buyer knows what it was.
	Qty  float64
	Unit string
}

// boughtProduct is one SKU, reduced to what a sentence names it by.
type boughtProduct struct {
	Name   string
	Brand  string
	Volume *decimal.Decimal
	Price  decimal.Decimal

	// For is the person this line is for, on a list that serves several. It is
	// carried here rather than looked up again because the sentence groups by
	// it, and the grouping has to agree with the basket it describes.
	For string

	// ID and ImageURL travel to the card: a proposal is judged by looking at
	// the products as much as by reading their names.
	ID       int64
	ImageURL string

	// Reason is the chooser's line about why this bottle and not the next
	// one — «матирует, салициловая кислота под поры» — printed after the
	// price on the card. Empty for every position the chooser did not read.
	Reason string
}

// boughtFrom reduces a chosen candidate to the four fields a sentence names it
// by.
//
// One function for both halves of the turn on purpose. The proposal says what
// it is about to add and the approval says what it added, and those two
// sentences describing the same row differently — a brand printed in one and
// not the other, a volume that appears only after the button — is the same
// class of defect as the abstract "парфюмерная вода, 1 шт" this exists to
// replace, only harder to notice.
func boughtFrom(row *sqlc.PriceCandidatesRow, forWhom string) boughtProduct {
	return boughtProduct{
		Name:     row.Name,
		Brand:    deref(row.Brand),
		Volume:   row.VolumeMl,
		Price:    row.Price,
		For:      forWhom,
		ID:       row.ID,
		ImageURL: deref(row.ImageUrl),
	}
}

// preselection is what the positions of a proposal currently resolve to, in
// the two shapes the turn needs them in.
//
// One resolution, two readers. The sentence above the card names the products
// once each, and the card names one per line; deriving both from the same pass
// is what keeps them from disagreeing about a list neither of them re-resolves.
type preselection struct {
	// ByItem is the product chosen for each position, index for index with the
	// plan's items, nil where no shop could answer one.
	ByItem []*boughtProduct

	// Named is the same products deduped by SKU, in the order they were chosen.
	// Two positions that land on one bottle put one bottle in the basket, and
	// naming it twice would misstate what approval does.
	Named []boughtProduct

	// Note is what the resolution has to say for itself — at present, that the
	// list was re-picked to fit the budget, or that it could not be. It rides
	// here because the sentence and the products are one answer: a total
	// quietly reduced without a word about it is the same silence that let the
	// budget be ignored in the first place, only more expensive to discover.
	Note string
}

// titles is what each position is called on the card, line for line with the
// plan's items and empty where nothing was found.
//
// Nothing resolved at all returns nothing rather than a slice of blanks: the
// card is then exactly the card it was before any of this existed.
func (p preselection) titles() []string {
	out := make([]string, len(p.ByItem))
	any := false
	for i, product := range p.ByItem {
		if product == nil {
			continue
		}
		out[i] = productTitle(*product)
		any = true
	}
	if !any {
		return nil
	}
	return out
}

// identities is the product id and photograph behind each position, line for
// line with titles(): zero and empty where nothing was found.
// prices is the third reading of the same pass: what each picked product
// costs, index for index, so the card can print the sum the sentence quotes.
func (p preselection) prices() []float64 {
	out := make([]float64, len(p.ByItem))
	for i, product := range p.ByItem {
		if product == nil {
			continue
		}
		out[i], _ = product.Price.Float64()
	}
	return out
}

func (p preselection) identities() (ids []int64, images []string) {
	ids = make([]int64, len(p.ByItem))
	images = make([]string, len(p.ByItem))
	for i, product := range p.ByItem {
		if product == nil {
			continue
		}
		ids[i] = product.ID
		images[i] = product.ImageURL
	}
	return ids, images
}

// preselected is which products the positions of a proposal currently resolve
// to — the ones the approval would put in the basket.
//
// It exists because the proposal used to be described in categories alone.
// «какие духи подходят парням» → «свежий» came back as "парфюмерная вода, 1
// шт", while the choice underneath it had already been made: one specific
// bottle, of one specific brand, at one specific price, pre-selected on the
// card. The buyer was asked to approve a category and handed a product. Naming
// it before the button is the whole fix, and there is nothing to name it from
// except the resolution itself.
//
// The same resolveItems the approval runs, so what is promised here is what
// arrives there rather than a second opinion about it. It is one pass, not a
// second one: nothing before this point in a proposal has touched the shelves.
//
// A position no shop can answer is simply absent from the list. It has no
// product to name, and inventing a line for it would be the abstract naming
// again with extra words.
//
// Every failure is silent and names nothing. A proposal that cannot be priced
// is still a proposal; refusing to show it because the shelves could not be
// read would turn a cosmetic improvement into an outage.
//
// A position that lands on something already in the basket is named by the
// basket's own bottle, not by whatever the shelf resolves to now. That is the
// second half of the same defect: «добавь мне 3 таких штук» about a Sanoro in
// the list drew a card reading «Hanabi парфюмерная вода восточные — 281
// сомони», because a position with no product_ref is re-resolved on every pass
// and the catalogue's answer had moved on. Approving it raises the Sanoro, and
// the sentence afterwards says Sanoro. Only the card said Hanabi, which is the
// one place the buyer decides from.
func (s *Service) preselected(
	ctx context.Context,
	sessionID int64,
	plan *planner.Plan,
) preselection {
	if plan == nil || len(plan.Items) == 0 {
		return preselection{}
	}

	src, err := s.resolveSource(plan.Source)
	if err != nil {
		s.log.Warn("propose: no shop to price the proposal in", zap.Error(err))
		return preselection{}
	}

	resolved, told, err := s.resolveWithinBudget(ctx, src, plan)
	if err != nil {
		s.log.Warn("propose: failed to resolve the proposed list", zap.Error(err))
		return preselection{}
	}

	// Silent again, and for the same reason. A basket that could not be read
	// costs the card its knowledge of what is already in the list, which is the
	// behaviour this whole function had until now — not an outage.
	index, err := s.heldForProposal(ctx, sessionID, plan)
	if err != nil {
		s.log.Warn("propose: failed to read the basket the list would join",
			zap.Int64("session_id", sessionID), zap.Error(err))
	}

	out := preselection{
		// resolveItems answers every position in order, so the positions of the
		// plan and the entries here are the same list read twice. A card line
		// borrowing its neighbour's product would be the original defect with
		// a specific name on it, which is worse than the category.
		ByItem: make([]*boughtProduct, 0, len(resolved)),
		Named:  make([]boughtProduct, 0, len(resolved)),
		Note:   told,
	}
	seen := make(map[int64]struct{}, len(resolved))

	for _, entry := range resolved {
		product, id := cardProduct(index, entry)
		if product == nil {
			out.ByItem = append(out.ByItem, nil)
			continue
		}
		if entry.reason != "" {
			// A copy: the basket's own line, when the position lands on one,
			// is shared with the index and must not grow a reason of its own.
			withReason := *product
			withReason.Reason = entry.reason
			product = &withReason
		}
		out.ByItem = append(out.ByItem, product)

		// Deduped by product, exactly as the assembly dedupes it — but only for
		// the sentence. A card line still names its own product, because the
		// line is about that position rather than about the basket.
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		out.Named = append(out.Named, *product)
	}

	return out
}

// cardProduct is the SKU one line of the card should name, with the id the
// sentence dedupes it by.
//
// The basket's bottle wins whenever the position would land on one, because
// that is the bottle the button will act on. Everything else is the shelf's
// answer, which is what a genuinely new position gets.
func cardProduct(index heldIndex, entry resolvedItem) (*boughtProduct, int64) {
	if have, duplicate := index.lookup(entry.item, entry.chosen); duplicate &&
		have != nil && have.Product != nil {
		return have.Product, have.ProductIDs[0]
	}
	if entry.chosen == nil {
		return nil, 0
	}
	product := boughtFrom(entry.chosen, entry.item.For)
	return &product, entry.chosen.ID
}

func (s *Service) assembleCart(
	ctx context.Context,
	userID, sessionID int64,
	plan *planner.Plan,
) (assembled, error) {
	var out assembled

	cart, err := s.draftCart(ctx, userID, sessionID)
	if err != nil {
		return out, err
	}

	src, err := s.resolveSource(plan.Source)
	if err != nil {
		return out, err
	}

	resolved, _, err := s.resolveWithinBudget(ctx, src, plan)
	if err != nil {
		return out, err
	}

	goal, err := s.goalFor(ctx, cart.ID, plan.Goal, plan.Items)
	if err != nil {
		return out, err
	}

	position, err := s.store.NextCartPosition(ctx, cart.ID)
	if err != nil {
		return out, apperr.Internal("failed to read cart position", err)
	}

	// The same index the card was drawn from, read again rather than carried
	// over: the proposal and the approval are two turns and two requests, and a
	// basket that changed in between is exactly what must not be assembled from
	// a stale copy.
	index, err := s.heldIndex(ctx, cart.ID, goal.ID)
	if err != nil {
		return out, err
	}

	for _, entry := range resolved {
		chosen := entry.chosen

		if have, duplicate := index.lookup(entry.item, chosen); duplicate {
			if err := s.requantify(ctx, have, entry.item, &out); err != nil {
				return out, err
			}
			continue
		}

		index.claim(entry.item, chosen)

		itemID, err := s.store.AddCartItem(ctx, sqlc.AddCartItemParams{
			CartID: cart.ID,
			GoalID: goal.ID,
			// Whichever shop had it, not whichever shop the planner named.
			SourceID:      entry.src.ID,
			Query:         entry.item.Query,
			RequestedQty:  decimal.NewFromFloat(entry.item.Qty),
			RequestedUnit: entry.item.Unit,
			Role:          sqlc.ItemRole(entry.item.Role.OrCore()),
			Options:       s.encodeOptions(entry.options),
			Position:      position,
			SkinType:      entry.item.SkinType,
			Fragrance:     entry.item.Fragrance,
		})
		if err != nil {
			return out, apperr.Internal("failed to add cart item", err)
		}

		if chosen != nil {
			// How many packs it takes to actually meet the request. Adding one
			// of whatever was found is how "1 кг риса" became a single 500 g
			// pack while the list still claimed the task was covered.
			packs := coverageFor(entry.item.Qty, entry.item.Unit, chosen.Name)

			err = s.store.SelectProduct(ctx, sqlc.SelectProductParams{
				ItemID:    itemID,
				ProductID: chosen.ID,
				Price:     chosen.Price,
				Qty:       packs.Packs,
			})
			if err != nil {
				return out, apperr.Internal("failed to select product", err)
			}

			out.Bought = append(out.Bought, boughtFrom(chosen, entry.item.For))
		}

		position++
		out.Added++
	}

	if err := s.store.TouchCart(ctx, cart.ID); err != nil {
		s.log.Warn("failed to touch cart", zap.Int64("cart_id", cart.ID), zap.Error(err))
	}

	loaded, err := s.loadCart(ctx, cart.ID, dto.CartDraft, "")
	if err != nil {
		return out, err
	}
	out.Cart = loaded
	return out, nil
}

// heldPosition is one line already in the basket, in the terms an incoming
// position has to be compared against: what it asked for, how much of it, and
// which SKU it settled on.
type heldPosition struct {
	ItemID   int64
	GoalID   int64
	Query    string
	Excluded bool

	// Qty and Unit are what the position currently asks for. The amount is why
	// this type exists: the duplicate tests used to compare identities alone,
	// and two requests for the same bottle differing only in how many is
	// exactly the case they then swallowed.
	Qty  decimal.Decimal
	Unit string

	// ProductIDs are the SKUs chosen for the position — usually one, sometimes
	// several when the buyer took two variants of the same line.
	ProductIDs []int64

	// Product is the first of them as a sentence names it, nil when no shop
	// could answer the position. Read out of the option snapshot stored on the
	// row, which is where the brand and the volume live.
	Product *boughtProduct
}

// heldPositions reads the basket as the assembly needs to see it: every
// position with its amount and the products it holds.
//
// One pass for both duplicate tests. They used to be two reads — the product
// ids for one, the whole item list for the other — and neither carried the
// amount, so a position that repeated an existing one with a new quantity
// looked identical to a position that repeated it exactly.
func (s *Service) heldPositions(ctx context.Context, cartID int64) ([]heldPosition, error) {
	rows, err := s.store.ListCartItems(ctx, cartID)
	if err != nil {
		return nil, apperr.Internal("failed to read cart items", err)
	}

	selections, err := s.store.ListCartSelections(ctx, cartID)
	if err != nil {
		return nil, apperr.Internal("failed to read cart selections", err)
	}

	chosen := make(map[int64][]int64, len(rows))
	for _, sel := range selections {
		chosen[sel.ItemID] = append(chosen[sel.ItemID], sel.ProductID)
	}

	held := make([]heldPosition, 0, len(rows))
	for _, row := range rows {
		position := heldPosition{
			ItemID:     row.ID,
			Query:      row.Query,
			Excluded:   row.Excluded,
			Qty:        row.RequestedQty,
			Unit:       row.RequestedUnit,
			ProductIDs: chosen[row.ID],
		}
		if row.GoalID != nil {
			position.GoalID = *row.GoalID
		}
		if len(position.ProductIDs) > 0 {
			position.Product = storedProduct(row.Options, position.ProductIDs[0])
		}
		held = append(held, position)
	}
	return held, nil
}

// storedProduct finds one chosen SKU in a position's frozen options, as a
// sentence names it. Nothing found returns nil rather than a blank line: a
// half-named product is worse than an honest fallback to the position's words.
func storedProduct(options []byte, productID int64) *boughtProduct {
	if len(options) == 0 {
		return nil
	}

	var stored []storedOption
	if err := json.Unmarshal(options, &stored); err != nil {
		return nil
	}
	for _, opt := range stored {
		if opt.ID != productID || strings.TrimSpace(opt.Name) == "" {
			continue
		}
		return &boughtProduct{
			Name:   opt.Name,
			Brand:  opt.Brand,
			Volume: opt.VolumeML,
			Price:  opt.Price,
		}
	}
	return nil
}

// heldIndex answers the one question both halves of a turn ask about a planned
// position: is this already in the basket, and if so, which line is it?
//
// One structure because the two halves must never disagree. The card is drawn
// from it before the button and the basket is assembled from it after, and a
// card naming a bottle the assembly then does not touch is the defect this
// exists to prevent — the whole point of the pre-selection is that what is
// promised is what arrives.
type heldIndex struct {
	// byProduct is every SKU the basket holds, whichever task holds it. Deduping
	// a plan's positions against the whole basket rather than against one task
	// is the older, cruder half of the test, and it is still the exact one.
	byProduct map[int64]*heldPosition

	// byQuery is what one task has already been asked for, normalised.
	//
	// The same position asked for twice, answered with two different jars, is
	// what makes this necessary: "крем для лица" carries no product_ref, so the
	// second copy is resolved afresh, the catalogue's second-best answer is a
	// different SKU, and the id check waves it through. The buyer who wrote
	// «ничего не меняй, оставь как есть» got a second face cream and a reply
	// claiming it had been added — which it had.
	//
	// Within one task rather than across the whole basket: two tasks in one
	// draft — «подарок маме» and «себе на каждый день» — can each want a face
	// cream, and refusing the second because the first has one would be the same
	// silent nothing pointed at a buyer who did ask for something.
	byQuery map[string]*heldPosition
}

// heldForProposal is the same index, built for a list nobody has agreed to yet.
//
// Read-only throughout, which is the whole difference from the assembly's own
// path: a proposal creates neither a basket nor a task, so a first list — no
// draft basket behind it, or a task the buyer has not started — comes back as
// an empty index, and every position of it is new. That is exactly the answer
// the card wants in that case.
//
// It costs one more read of the basket per proposal than the turn used to do,
// and it is deliberately not shared with the approval that follows. They are
// two requests, minutes apart in the worst case, and a basket edited in between
// would be assembled from a copy taken before the edit. A cache across turns
// buys one SELECT and sells correctness.
func (s *Service) heldForProposal(
	ctx context.Context,
	sessionID int64,
	plan *planner.Plan,
) (heldIndex, error) {
	cart, err := s.store.GetDraftCart(ctx, sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return heldIndex{}, nil
	}
	if err != nil {
		return heldIndex{}, apperr.Internal("failed to read the draft cart", err)
	}

	goal, _, found, err := s.existingGoal(ctx, cart.ID, goalName(plan.Goal), plan.Items)
	if err != nil {
		return heldIndex{}, err
	}

	// Zero when the task is new, which leaves the query index empty: nothing has
	// been asked for yet under a task that does not exist, and the positions of
	// the plan can only repeat by naming a product the basket already holds.
	goalID := int64(0)
	if found {
		goalID = goal.ID
	}

	return s.heldIndex(ctx, cart.ID, goalID)
}

// heldIndex reads the basket and indexes it for one task of it.
func (s *Service) heldIndex(ctx context.Context, cartID, goalID int64) (heldIndex, error) {
	held, err := s.heldPositions(ctx, cartID)
	if err != nil {
		return heldIndex{}, err
	}
	return indexHeld(held, goalID), nil
}

// indexHeld builds both indexes in one pass over the basket.
//
// Excluded positions are left out of the query index on purpose. A line the
// buyer struck off is a line they no longer want, and asking for it again is a
// new request rather than a repeat — treating it as taken would make «верни
// крем для лица» silently do nothing, which is the defect that guard exists to
// prevent, only pointed the other way.
//
// A SKU can sit in two tasks at once, and only one of them is the position this
// plan is talking about, so the task being filed under is indexed first: «добавь
// ещё три» raises the count on the list the buyer is looking at rather than on
// some other one that happens to hold the same bottle. Goal zero is "no task at
// all" rather than a task to prefer — a position filed under nothing belongs to
// no plan.
func indexHeld(held []heldPosition, goalID int64) heldIndex {
	index := heldIndex{
		byProduct: make(map[int64]*heldPosition, len(held)),
		byQuery:   make(map[string]*heldPosition, len(held)),
	}

	for _, mine := range []bool{true, false} {
		for i := range held {
			if (goalID != 0 && held[i].GoalID == goalID) != mine {
				continue
			}
			for _, id := range held[i].ProductIDs {
				if _, seen := index.byProduct[id]; !seen {
					index.byProduct[id] = &held[i]
				}
			}
		}
	}

	for i := range held {
		if held[i].Excluded || goalID == 0 || held[i].GoalID != goalID {
			continue
		}
		key := normaliseQuery(held[i].Query)
		if key == "" {
			continue
		}
		if _, seen := index.byQuery[key]; seen {
			continue
		}
		index.byQuery[key] = &held[i]
	}

	return index
}

// lookup is the line of the basket a planned position would land on.
//
// The second return is the whole answer: true means the position is a repeat
// and adds nothing, and the position it repeats comes back with it — nil when
// that line was written by this same pass and so has no stored amount of its
// own to compare against.
//
// An explicit product_ref is exempt from the query test: naming an id is the
// buyer choosing this particular thing, and «а добавь ещё и Sanoro» beside a
// face cream already in the list is a request, not a repeat.
func (x heldIndex) lookup(
	item dto.SearchItem,
	chosen *sqlc.PriceCandidatesRow,
) (*heldPosition, bool) {
	if chosen != nil {
		if have, duplicate := x.byProduct[chosen.ID]; duplicate {
			return have, true
		}
	}
	if item.ProductRef <= 0 {
		if key := normaliseQuery(item.Query); key != "" {
			if have, duplicate := x.byQuery[key]; duplicate {
				return have, true
			}
		}
	}
	return nil, false
}

// claim records a position this pass has just written, so the same plan cannot
// ask for it twice. It carries no line of the basket: the amount it has is the
// one this plan just gave it, and there is nothing there to disagree with.
func (x heldIndex) claim(item dto.SearchItem, chosen *sqlc.PriceCandidatesRow) {
	if chosen != nil {
		x.byProduct[chosen.ID] = nil
	}
	if key := normaliseQuery(item.Query); key != "" {
		x.byQuery[key] = nil
	}
}

// requantify is the second half of every duplicate test: the position is
// already in the basket, and the only thing left to ask is whether it is still
// being asked for in the same amount.
//
// From live QA. A basket holding one bottle of «Dermavia парфюмерная вода
// древесные, 50 мл», and «добавь мне 3 таких штук». The planner answered
// correctly — the same position, four of them, said so in its note, and the
// card showed four — and the assembly then dropped the whole thing on the
// floor: the SKU was already taken, so it skipped, counted nothing, and the
// approval replied «ничего не добавлял» over a basket still saying one. The
// dedupe was right that this is not a second bottle. It was wrong that there
// was nothing to do.
//
// A repeat with the same amount is still the silent skip it was: that is
// «оставь список как есть», and it must keep changing nothing.
func (s *Service) requantify(
	ctx context.Context,
	have *heldPosition,
	item dto.SearchItem,
	out *assembled,
) error {
	// Added by this very approval. There is no stored amount to disagree with —
	// the position is the plan, written down a moment ago.
	if have == nil {
		return nil
	}

	// A line the buyer struck off. It is still in the basket, and the dedupe by
	// product id still sees it, but raising the count on something switched off
	// changes a number nobody is looking at and reports it as work done.
	if have.Excluded {
		return nil
	}

	// The planner left the amount out, which it is allowed to do. Writing a
	// blank over a number the basket already has is losing the buyer's
	// quantity, not updating it.
	if item.Qty <= 0 || sameAmount(have.Qty, have.Unit, item.Qty, item.Unit) {
		return nil
	}

	unit := strings.TrimSpace(item.Unit)
	if unit == "" {
		unit = have.Unit
	}

	if err := s.store.UpdateCartItemQty(ctx, sqlc.UpdateCartItemQtyParams{
		ID:            have.ItemID,
		RequestedQty:  decimal.NewFromFloat(item.Qty),
		RequestedUnit: unit,
	}); err != nil {
		return apperr.Internal("failed to update cart item quantity", err)
	}

	// The packs follow the amount, by the same arithmetic that decided them
	// when the position was added. Leaving them alone would put four written on
	// the line and one in the basket, which is the defect moved rather than
	// fixed.
	if have.Product != nil && len(have.ProductIDs) > 0 {
		packs := coverageFor(item.Qty, unit, have.Product.Name)
		if err := s.store.UpdateSelectionQty(ctx, sqlc.UpdateSelectionQtyParams{
			ItemID:    have.ItemID,
			ProductID: have.ProductIDs[0],
			Qty:       packs.Packs,
		}); err != nil {
			return apperr.Internal("failed to update selection quantity", err)
		}
	}

	changed := requantified{Title: item.Query, Qty: item.Qty, Unit: unit}
	if have.Product != nil {
		changed.Title = productTitle(*have.Product)
	}

	// The row now says what the plan asked for, so a plan that asks for it twice
	// finds nothing left to change rather than reporting the same line again.
	have.Qty = decimal.NewFromFloat(item.Qty)
	have.Unit = unit

	out.Updated++
	out.Changed = append(out.Changed, changed)
	return nil
}

// sameAmount reports whether two requested quantities ask for the same thing.
//
// Compared through the unit reader rather than as raw numbers, so «0.5 л» and
// «500 мл» are one amount and not an update. Units that cannot be compared —
// or that the reader does not know — fall back to the number, because a
// difference nobody can measure is not a difference worth rewriting the basket
// over.
func sameAmount(have decimal.Decimal, haveUnit string, want float64, wantUnit string) bool {
	from, to := parseQuantity(have.InexactFloat64(), haveUnit), parseQuantity(want, wantUnit)
	if from.kind != measureUnknown && from.kind == to.kind {
		return math.Abs(from.amount-to.amount) < amountEpsilon
	}
	return math.Abs(have.InexactFloat64()-want) < amountEpsilon
}

// amountEpsilon is how close two quantities have to be to count as one. They
// arrive as floats from the model and as decimals from the database, and
// "1 == 1" across that boundary is not a comparison to make exactly.
const amountEpsilon = 1e-9

// goalOverlapDenominator sets how much of an existing task a plan has to
// repeat before it counts as a rewrite of that task rather than a new one: one
// position in every goalOverlapDenominator of it, which is to say half.
//
// Compared as counts rather than as a ratio, so "two of four" lands on the
// reuse side without depending on how a float divides. A plan that adds one
// position to a list of three still repeats all three; a plan that drops one
// repeats two of three. Both are the same task being edited. A plan that
// shares one position out of four is more likely a new task that happens to
// want a cleanser too.
const goalOverlapDenominator = 2

// existingGoal is the task a plan would be filed under, if the basket already
// has one. It creates nothing.
//
// Split out of goalFor for the proposal, which has to know which task a list
// will join before anybody has agreed to it — and must not bring that task into
// existence by asking. A proposal nobody approves leaves no trace.
//
// The second return distinguishes the two ways of finding it: by name, and by
// what is in it. Only the second is worth a log line, and only from the caller
// that is actually going to write.
func (s *Service) existingGoal(
	ctx context.Context,
	cartID int64,
	name string,
	items []dto.SearchItem,
) (goal sqlc.CartGoal, renamed, found bool, err error) {
	existing, err := s.store.FindCartGoal(ctx, sqlc.FindCartGoalParams{
		CartID: cartID,
		Goal:   name,
	})
	if err == nil {
		return existing, false, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return sqlc.CartGoal{}, false, false,
			apperr.Internal("failed to read cart goal", err)
	}

	// The name missed, which is not the same as the task being new.
	reused, found, err := s.goalByItems(ctx, cartID, items)
	if err != nil {
		return sqlc.CartGoal{}, false, false, err
	}
	return reused, found, found, nil
}

// goalName is what a task is called once the planner's blank has been filled
// in, and the one place that decision is made.
func goalName(name string) string {
	if name = strings.TrimSpace(name); name == "" {
		return defaultGoal
	}
	return name
}

// goalFor reuses an existing task when the buyer refines one ("на 6 человек"
// after "плов") and starts a new one otherwise, so a refinement does not
// produce a second half-empty pilaf.
func (s *Service) goalFor(
	ctx context.Context,
	cartID int64,
	name string,
	items []dto.SearchItem,
) (sqlc.CartGoal, error) {
	name = goalName(name)

	reused, renamed, found, err := s.existingGoal(ctx, cartID, name, items)
	if err != nil {
		return sqlc.CartGoal{}, err
	}
	if found {
		if renamed {
			s.log.Info("reusing a cart goal the plan renamed",
				zap.Int64("cart_id", cartID),
				zap.String("existing_goal", reused.Goal),
				zap.String("planned_goal", name),
			)
		}
		return reused, nil
	}

	position, err := s.store.NextCartGoalPosition(ctx, cartID)
	if err != nil {
		return sqlc.CartGoal{}, apperr.Internal("failed to read goal position", err)
	}

	created, err := s.store.CreateCartGoal(ctx, sqlc.CreateCartGoalParams{
		CartID:   cartID,
		Goal:     name,
		Position: position,
	})
	if err != nil {
		return sqlc.CartGoal{}, apperr.Internal("failed to create cart goal", err)
	}
	return created, nil
}

// goalPositions is one existing task and the positions filed under it.
type goalPositions struct {
	goal  sqlc.CartGoal
	items []string
}

// goalByItems finds the task a plan is a rewrite of when its name no longer
// matches.
//
// A name is not an identity. The planner writes the goal afresh every turn,
// from a temperature that is low but not zero, so asked to add a shampoo to
// «Подарок маме — уход за кожей до 3000 сомон» it returned «Подарочный набор
// универсальных средств ухода» — the same task, spelled differently. Matched by
// string equality that is a miss, and a miss creates a second goal: the buyer
// ends up with two lists, the original untouched, and an assistant reporting
// that it added to the first.
//
// What identifies the task is what is in it. A plan that repeats most of a
// list's positions is that list being rewritten, whatever it now calls itself;
// a plan that shares nothing with any of them is a new task and gets a new
// goal, exactly as before. Products are not resolved for this — two turns can
// pick different jars for "крем для лица" and it is still the same position —
// so it is the requested queries that are compared.
func (s *Service) goalByItems(
	ctx context.Context,
	cartID int64,
	items []dto.SearchItem,
) (sqlc.CartGoal, bool, error) {
	if len(items) == 0 {
		return sqlc.CartGoal{}, false, nil
	}

	goals, err := s.store.ListCartGoals(ctx, cartID)
	if err != nil {
		return sqlc.CartGoal{}, false, apperr.Internal("failed to list cart goals", err)
	}
	if len(goals) == 0 {
		return sqlc.CartGoal{}, false, nil
	}

	rows, err := s.store.ListCartItems(ctx, cartID)
	if err != nil {
		return sqlc.CartGoal{}, false, apperr.Internal("failed to read cart items", err)
	}

	queries := make(map[int64][]string, len(goals))
	for _, row := range rows {
		if row.GoalID == nil {
			continue
		}
		queries[*row.GoalID] = append(queries[*row.GoalID], row.Query)
	}

	existing := make([]goalPositions, 0, len(goals))
	for _, goal := range goals {
		existing = append(existing, goalPositions{goal: goal, items: queries[goal.ID]})
	}

	planned := make([]string, 0, len(items))
	for _, item := range items {
		planned = append(planned, item.Query)
	}

	matched, ok := matchGoalByItems(existing, planned)
	return matched, ok, nil
}

// matchGoalByItems picks the task a plan repeats the most of, if any repeats
// enough of it.
//
// Kept separate from the reads above so the rule can be tested without a
// database, which is the only part of this that is worth arguing about.
func matchGoalByItems(existing []goalPositions, planned []string) (sqlc.CartGoal, bool) {
	inPlan := make(map[string]struct{}, len(planned))
	for _, query := range planned {
		if key := normaliseQuery(query); key != "" {
			inPlan[key] = struct{}{}
		}
	}
	if len(inPlan) == 0 {
		return sqlc.CartGoal{}, false
	}

	var best sqlc.CartGoal
	bestShared, bestTotal := 0, 0

	for _, candidate := range existing {
		seen := make(map[string]struct{}, len(candidate.items))
		shared := 0

		for _, query := range candidate.items {
			key := normaliseQuery(query)
			if key == "" {
				continue
			}
			if _, duplicate := seen[key]; duplicate {
				continue
			}
			seen[key] = struct{}{}

			if _, ok := inPlan[key]; ok {
				shared++
			}
		}

		total := len(seen)
		if total == 0 || shared*goalOverlapDenominator < total {
			continue
		}

		// Most repeated wins, and ties go to whichever repeated a larger share
		// of itself: a two-position task fully re-emitted is a better answer
		// than a ten-position one that happens to share the same two.
		if shared > bestShared || (shared == bestShared && total < bestTotal) {
			best, bestShared, bestTotal = candidate.goal, shared, total
		}
	}

	return best, bestShared > 0
}

// normaliseQuery folds a position's wording to what is worth comparing.
// "Крем  для лица" and "крем для лица" are one position written twice.
func normaliseQuery(query string) string {
	return strings.ToLower(strings.Join(strings.Fields(query), " "))
}

func deref(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// candidatesFor reads the products that can answer one position.
//
// The depth is a parameter because the ordering ends in "cheapest last", which
// makes any limit a price cut as well as a size one: the thirty rows a position
// normally gets are the thirty cheapest of its relevance tier, and for a shelf
// of 215 perfumes running from 127 to 1043 сомони that tier ends at 154. Fine
// for a shopping list, where cheap is the right default and nobody is looking
// for the dear end. Not fine for a present with a budget behind it, which is
// what spreadGiftOptions reads deeper for.
func (s *Service) candidatesFor(
	ctx context.Context,
	source int16,
	excludeRx bool,
	item dto.SearchItem,
	limit int32,
) ([]sqlc.PriceCandidatesRow, error) {
	rows, _, _, err := s.candidatesWithPick(ctx, source, excludeRx, item, limit)
	return rows, err
}

// oneOfEachName collapses rows that are the same product listed twice.
//
// The shop lists a good again when it is re-stocked from another supplier,
// and the two rows differ only in price: «CERAVE resurfacing retinol serum»
// at 248 and at 348. Shown side by side they read as a choice that is not
// one, and averaged they skew the price the shelf picks by. The first row
// of a name wins — the lists arrive ordered by relevance and then price, so
// that is the better-ranked or the cheaper one — and a row with stock wins
// over one without. Sizes are not collapsed: a repeated name that differs
// by volume carries the volume in it (see hbshop.Catalogue), so the two are
// two names.
func oneOfEachName(rows []sqlc.PriceCandidatesRow) []sqlc.PriceCandidatesRow {
	if len(rows) < 2 {
		return rows
	}
	at := make(map[string]int, len(rows))
	out := make([]sqlc.PriceCandidatesRow, 0, len(rows))
	for _, r := range rows {
		key := strings.ToLower(strings.Join(strings.Fields(r.Name), " "))
		if i, seen := at[key]; seen {
			if out[i].Stock <= 0 && r.Stock > 0 {
				out[i] = r
			}
			continue
		}
		at[key] = len(out)
		out = append(out, r)
	}
	return out
}

// candidatesWithPick is candidatesFor with two more answers: which row the
// shelf itself would choose, or -1 when that is left to pickForRequest, and
// whether the rows came from the product cards.
//
// The readings run from the most specific to the least, and the first that
// answers wins:
//
//  1. a position that names a maker or a product goes through the retriever,
//     which knows the brand list by similarity and the names in both scripts;
//  2. a step of a face routine is answered from the cards, ordered by how
//     well each product fits the skin and the concerns the position carries;
//  3. the name by prefix, then by the words of the request and the words the
//     shop files the same kind under;
//  4. last, the name by similarity — the one reading that survives a misspelt
//     kind, and kept last because at 0.6 it also reads «тонирующий» as
//     «тоник» and «сыворотка для волос» as «сыворотка для лица», which is how
//     a routine came back with a foundation and a hair serum in it.
func (s *Service) candidatesWithPick(
	ctx context.Context,
	source int16,
	excludeRx bool,
	item dto.SearchItem,
	limit int32,
) ([]sqlc.PriceCandidatesRow, int, bool, error) {
	rows, pick, viaCard, err := s.rankedCandidates(ctx, source, excludeRx, item, limit)
	if err != nil || len(rows) < 2 {
		return rows, pick, viaCard, err
	}
	// The pick survives the collapse by identity, not by index.
	var pickID int64
	if pick >= 0 && pick < len(rows) {
		pickID = rows[pick].ID
	}
	rows = oneOfEachName(rows)
	pick = -1
	for i := range rows {
		if pickID != 0 && rows[i].ID == pickID {
			pick = i
			break
		}
	}
	if pickID != 0 && pick < 0 && viaCard {
		// The picked row was the duplicate that lost: choose again among what
		// is left, the same way the cards did.
		pick = 0
	}
	return rows, pick, viaCard, nil
}

// rankedCandidates is candidatesWithPick before duplicates are collapsed.
func (s *Service) rankedCandidates(
	ctx context.Context,
	source int16,
	excludeRx bool,
	item dto.SearchItem,
	limit int32,
) ([]sqlc.PriceCandidatesRow, int, bool, error) {
	named := strings.TrimSpace(item.Brand + " " + item.Query)

	if namesProduct(item) {
		rows, err := s.namedCandidates(ctx, source, excludeRx, named, limit)
		if err != nil {
			s.log.Warn("named candidates", zap.Error(err))
		} else if len(rows) > 0 {
			return rows, -1, false, nil
		}
	}

	if ask := profile.Read(item.Query); ask.IsCare() {
		rows, pick, err := s.profileCandidates(ctx, source, excludeRx, item, ask, limit)
		if err != nil {
			s.log.Warn("card candidates", zap.Error(err))
		} else if len(rows) > 0 {
			return rows, pick, true, nil
		}
	} else if !namesProduct(item) {
		// A kind the step tables do not know: the cards by meaning, grounded
		// by the words of the request.
		rows, err := s.semanticCandidates(ctx, source, excludeRx, item, limit)
		if err != nil {
			s.log.Warn("semantic candidates", zap.Error(err))
		} else if len(rows) > 0 {
			return rows, 0, true, nil
		}
	}

	prefixed, err := s.store.PriceCandidatesByPrefix(ctx, sqlc.PriceCandidatesByPrefixParams{
		Source:    source,
		ExcludeRx: excludeRx,
		Prefix:    item.Query,
		SkinType:  item.SkinType,
		Fragrance: item.Fragrance,
		RowLimit:  limit,
	})
	if err != nil {
		return nil, -1, false, apperr.Internal("failed to read prefix candidates", err)
	}
	if len(prefixed) > 0 {
		out := make([]sqlc.PriceCandidatesRow, 0, len(prefixed))
		for _, r := range prefixed {
			out = append(out, sqlc.PriceCandidatesRow(r))
		}
		return out, -1, false, nil
	}

	// The request under its own word and under the words the shop may file
	// the same kind under: «духи» is «парфюм» to this shelf. See
	// dto.KindAliases. Concepts stay tied to the request itself.
	terms := append([]string{item.Query}, dto.KindAliases(item.Query)...)

	exact, err := s.store.PriceCandidates(ctx, sqlc.PriceCandidatesParams{
		Source:       source,
		ExcludeRx:    excludeRx,
		Domain:       dto.NormaliseDomain(item.Domain),
		Terms:        terms,
		ConceptTerms: []string{item.Query},
		SkinType:     item.SkinType,
		Fragrance:    item.Fragrance,
		RowLimit:     limit,
	})
	if err != nil {
		return nil, -1, false, apperr.Internal("failed to read price candidates", err)
	}
	if len(exact) > 0 {
		return exact, -1, false, nil
	}

	if len(item.Synonyms) > 0 {
		widened, err := s.store.PriceCandidates(ctx, sqlc.PriceCandidatesParams{
			Source:    source,
			ExcludeRx: excludeRx,
			Domain:    dto.NormaliseDomain(item.Domain),
			Terms:     append(terms, item.Synonyms...),
			// Concepts stay tied to what was actually asked for: a synonym widens
			// the names searched, never the group.
			ConceptTerms: []string{item.Query},
			SkinType:     item.SkinType,
			Fragrance:    item.Fragrance,
			RowLimit:     limit,
		})
		if err != nil {
			return nil, -1, false, apperr.Internal("failed to read price candidates", err)
		}
		if len(widened) > 0 {
			return widened, -1, false, nil
		}
	}

	if !namesProduct(item) {
		rows, err := s.namedCandidates(ctx, source, excludeRx, named, limit)
		if err != nil {
			s.log.Warn("named candidates", zap.Error(err))
		} else if len(rows) > 0 {
			return rows, -1, false, nil
		}
	}
	return nil, -1, false, nil
}

// namedCandidates answers a position that names a brand or a product.
//
// Only those. A position like «увлажняющий крем» has no brand and no name to
// be similar to, and the retriever's word and meaning readings would return
// the same rows the full-text search does, minus its domain and concept
// rules — so it is left to the query that has them.
//
// With a brand, the rest of the position still has to hold: «vivene sabo
// помада» is the brand's lipsticks, not the brand's cheapest anything. The
// rest is matched by stem against the words of the product and by
// similarity against its name in both scripts («тонер» against «toner»),
// and a brand that has nothing of the kind yields to the ordinary search,
// which will at least find the kind.
func (s *Service) namedCandidates(
	ctx context.Context, source int16, excludeRx bool, query string, limit int32,
) ([]sqlc.PriceCandidatesRow, error) {
	if s.retriever == nil {
		return nil, nil
	}
	res, err := s.retriever.Find(ctx, source, retrieve.Query{
		Text:        query,
		Limit:       int(limit) * 3,
		InStockOnly: true,
		MinName:     0.6,
	})
	if err != nil {
		return nil, err
	}

	var ids []int64
	if res.Brand != nil {
		clean := strings.Join(retrieve.Words(retrieve.Normalize(query)), " ")
		rest := " " + clean + " "
		for _, w := range strings.Fields(res.Brand.Matched) {
			rest = strings.ReplaceAll(rest, " "+w+" ", " ")
		}
		rest = strings.TrimSpace(rest)
		terms := []string{rest}
		if rest != "" {
			terms = append(terms, dto.KindAliases(rest)...)
		}
		// Within the brand, the meaning orders: «помада матовая» puts the
		// matte lipsticks ahead of the glossy ones even though the shop
		// writes «matte» in Latin and no word of the request is in the name.
		var vec any
		if v := s.retriever.EmbedText(ctx, query); v != nil {
			vec = pgvector.NewVector(v)
		}
		rows, err := s.store.Pool().Query(ctx, `
			SELECT p.id
			  FROM products p
			 WHERE p.source = $1 AND p.deleted_at IS NULL AND p.stock > 0
			   AND lower(COALESCE(p.brand, '')) = lower($2)
			   AND (NOT $6::bool OR NOT p.is_rx)
			   AND ($3 = ''
			        OR EXISTS (SELECT 1 FROM unnest($4::text[]) t
			                    WHERE t <> '' AND to_tsvector('russian', p.search_text) @@ plainto_tsquery('russian', t))
			        OR word_similarity($3, p.name) >= 0.45
			        OR word_similarity($5, p.name) >= 0.45)
			 ORDER BY
			   CASE WHEN $8::vector IS NULL OR p.embedding IS NULL THEN 1.0
			        ELSE (p.embedding <=> $8::vector) END,
			   CASE WHEN $3 = '' THEN 0
			        ELSE GREATEST(word_similarity($3, COALESCE(p.product_type, '')),
			                      word_similarity($3, p.name), word_similarity($5, p.name)) END DESC,
			   p.price
			 LIMIT $7`, source, res.Brand.Name, rest, terms, retrieve.Translit(rest), excludeRx, limit, vec)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			ids = append(ids, id)
		}
		rows.Close()
	} else {
		for _, h := range res.Hits {
			if slices.Contains(h.Why, "по названию") {
				ids = append(ids, h.ID)
			}
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > int(limit) {
		ids = ids[:limit]
	}

	rows, err := s.store.Pool().Query(ctx, `
		SELECT p.id, p.ext_id, p.name,
		       (p.price * (100 - COALESCE(md.discount_pct, 0)::numeric) / 100)::numeric(12,2) AS price,
		       p.price AS list_price,
		       COALESCE(md.discount_pct, 0)::smallint AS discount_pct,
		       md.ends_on AS discount_until,
		       p.stock, p.is_rx,
		       p.image_url, p.image_alt, p.brand, p.volume_ml, p.actives, p.spf,
		       p.fragrance_family
		  FROM products p
		  LEFT JOIN product_markdowns md ON md.product_id = p.id
		 WHERE p.id = ANY($1::bigint[])
		   AND p.source = $2
		   AND p.deleted_at IS NULL
		   AND p.stock > 0
		   AND (NOT $3::bool OR NOT p.is_rx)
		 ORDER BY array_position($1::bigint[], p.id)`, ids, source, excludeRx)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sqlc.PriceCandidatesRow
	for rows.Next() {
		var r sqlc.PriceCandidatesRow
		if err := rows.Scan(&r.ID, &r.ExtID, &r.Name, &r.Price, &r.ListPrice, &r.DiscountPct,
			&r.DiscountUntil, &r.Stock, &r.IsRx, &r.ImageUrl, &r.ImageAlt, &r.Brand,
			&r.VolumeMl, &r.Actives, &r.Spf, &r.FragranceFamily); err != nil {
			return nil, err
		}
		r.ByName = true
		out = append(out, r)
	}
	return out, rows.Err()
}

// pickForRequest chooses the product that meets the request with the least
// left over. Picking by price alone is how "50 г соли" ended up as a two-kilo
// sack: the cheapest-looking option is rarely the one you would take off the
// shelf. When the amount cannot be compared to any pack size, price is still
// the best available signal.
func pickForRequest(
	item dto.SearchItem,
	candidates []sqlc.PriceCandidatesRow,
) (*sqlc.PriceCandidatesRow, []sqlc.PriceCandidatesRow) {
	if len(candidates) == 0 {
		return nil, nil
	}

	// A position that names a brand is picked by relevance, not by price.
	//
	// Its candidates come from namedCandidates in the order the meaning put
	// them, the matte lipsticks ahead of the glossy ones; the average-price
	// rule below would throw that order away and hand back whichever of the
	// brand's lipsticks cost the middling amount.
	if item.Brand != "" && candidates[0].ByName {
		return &candidates[0], showOptions(candidates, 0)
	}

	// A product whose name matches beats one that only carries the right tag,
	// whatever the pack arithmetic says: "куриное мясо" must not resolve to
	// lamb because lamb happens to come in a neater package.
	candidates = preferNameMatches(candidates)

	// And a perfume that smells the way the buyer said beats one that does not,
	// for the same reason and against the same opponent — the price arithmetic
	// below.
	candidates = preferFragrance(candidates, item.Fragrance)

	needed := parseQuantity(item.Qty, item.Unit)
	if item.Qty <= 0 || needed.kind == measureUnknown || needed.kind == measureCount {
		return pickByAveragePrice(candidates)
	}

	// Candidates arrive ordered by how well they match the request. Pack fit
	// refines that order; it never overrides it, so a cheaper near-miss cannot
	// displace the product that was actually asked for.
	bestIndex := -1
	var bestWaste, bestPacks float64

	for i, candidate := range candidates {
		pack, ok := packOf(candidate.Name)
		if !ok || pack.kind != needed.kind {
			continue
		}

		packs := math.Ceil(needed.amount / pack.amount)
		if packs > maxPacks {
			continue
		}
		waste := packs*pack.amount - needed.amount

		// Least left over first; then fewer packs, because one kilo bag beats
		// four quarter-kilo ones. Equal on both, the earlier — more relevant —
		// candidate keeps the place.
		better := bestIndex < 0 ||
			waste < bestWaste ||
			(waste == bestWaste && packs < bestPacks)

		if better {
			bestIndex, bestWaste, bestPacks = i, waste, packs
		}
	}

	if bestIndex < 0 {
		return pickByAveragePrice(candidates)
	}

	return &candidates[bestIndex], showOptions(candidates, bestIndex)
}

func pickByAveragePrice(candidates []sqlc.PriceCandidatesRow) (*sqlc.PriceCandidatesRow, []sqlc.PriceCandidatesRow) {
	if len(candidates) == 0 {
		return nil, nil
	}

	total := decimal.Zero
	for _, c := range candidates {
		total = total.Add(c.Price)
	}
	average := total.Div(decimal.NewFromInt(int64(len(candidates))))

	bestIndex := 0
	bestDistance := candidates[0].Price.Sub(average).Abs()
	for i := 1; i < len(candidates); i++ {
		distance := candidates[i].Price.Sub(average).Abs()
		if distance.LessThan(bestDistance) {
			bestIndex, bestDistance = i, distance
		}
	}

	return &candidates[bestIndex], showOptions(candidates, bestIndex)
}

// preferNameMatches narrows to the products whose name actually matched. Tag
// hits are kept only when nothing matched by name, where they are the whole
// point: "мясо" on its own has no specific name to find.
func preferNameMatches(candidates []sqlc.PriceCandidatesRow) []sqlc.PriceCandidatesRow {
	byName := make([]sqlc.PriceCandidatesRow, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.ByName {
			byName = append(byName, candidate)
		}
	}

	if len(byName) == 0 {
		return candidates
	}
	return byName
}

// preferFragrance narrows to the perfumes that smell the way the buyer said,
// and leaves everything else alone.
//
// This is the half of the fragrance fix that the SQL cannot do. PriceCandidates
// already ranks the asked-for family first, but ranking is advice: pickForRequest
// re-chooses among the rows it is handed, and for anything counted in pieces
// that means pickByAveragePrice — the candidate whose price sits nearest the
// average of the whole shelf. Perfume is counted in pieces. So the first version
// of this fix ordered the fresh bottles to the top of a list that was then
// searched for a mid-priced one, and «Свежий» was answered with «Mirabel
// парфюмерная вода древесные» instead of «Hanabi … восточные»: a different wrong
// bottle, chosen the same way.
//
// Narrowing rather than re-sorting, because the price rule has to run inside the
// answer rather than across it: the mid-priced fresh perfume is a good pick, the
// mid-priced perfume that happens to be woody is not a pick at all.
//
// A preference, never a filter. No wish stated leaves the shelf untouched, and a
// wish nothing on the shelf answers leaves it untouched too — a buyer who asked
// for fresh and is shown the four woody bottles the shop actually has can say
// no, which is more than an empty list lets them do.
func preferFragrance(
	candidates []sqlc.PriceCandidatesRow,
	fragrance string,
) []sqlc.PriceCandidatesRow {
	if fragrance = dto.NormaliseFragrance(fragrance); fragrance == "" {
		return candidates
	}

	matching := make([]sqlc.PriceCandidatesRow, 0, len(candidates))
	for _, candidate := range candidates {
		if deref(candidate.FragranceFamily) == fragrance {
			matching = append(matching, candidate)
		}
	}

	if len(matching) == 0 {
		return candidates
	}
	return matching
}

// showOptions trims the alternatives to a readable number while making sure
// the chosen one is always among them.
func showOptions(
	candidates []sqlc.PriceCandidatesRow,
	chosenIndex int,
) []sqlc.PriceCandidatesRow {
	if len(candidates) <= shownOptions {
		return candidates
	}

	// Built as a fresh slice: appending onto a prefix of the input would write
	// into the caller's backing array.
	shown := make([]sqlc.PriceCandidatesRow, 0, shownOptions)

	if chosenIndex < shownOptions {
		return append(shown, candidates[:shownOptions]...)
	}

	shown = append(shown, candidates[:shownOptions-1]...)
	return append(shown, candidates[chosenIndex])
}

type storedOption struct {
	ID    int64           `json:"id"`
	ExtID string          `json:"ext_id"`
	Name  string          `json:"name"`
	Price decimal.Decimal `json:"price"`
	Stock int32           `json:"stock"`
	IsRx  bool            `json:"is_rx,omitzero"`

	// Snapshot of what the card draws, frozen with the rest of the option.
	//
	// It ages the same way the price does — a photograph added tomorrow does
	// not appear on a list built today — and that is the existing bargain of
	// this snapshot, not a new one. Re-reading the catalogue per render to
	// keep pictures fresh would cost a query per option on every open.
	ImageURL string           `json:"image_url,omitempty"`
	ImageAlt string           `json:"image_alt,omitempty"`
	Brand    string           `json:"brand,omitempty"`
	VolumeML *decimal.Decimal `json:"volume_ml,omitempty"`
	SPF      int32            `json:"spf,omitzero"`
	Actives  []dto.CardActive `json:"actives,omitempty"`

	// The expiry discount, frozen with the price it produced.
	//
	// Price above is already net of it, so a snapshot taken while a batch was
	// marked down keeps both halves of the claim together: an old price with no
	// discount beside it would read as a price rise, and a discount with a
	// stale reason would name a date that has passed. They age as one thing,
	// which is the existing bargain of this snapshot rather than a new one.
	OldPrice       *decimal.Decimal `json:"old_price,omitempty"`
	DiscountPct    int32            `json:"discount_pct,omitzero"`
	DiscountReason string           `json:"discount_reason,omitempty"`

	// From is the sentence a position moved to another shop carries — why it
	// is there. Stored on every option of that position, because the options
	// column is the one place a position keeps anything of its own.
	From string `json:"from,omitempty"`
}

// markdownOf reads the expiry discount off a candidate row.
//
// Returns the empty value when there is none, so the caller does not have to
// branch: a product at its list price has no old price to strike through and
// nothing to explain.
func markdownOf(pct int16, until pgtype.Date, list decimal.Decimal) dto.Markdown {
	if pct <= 0 || !until.Valid {
		return dto.Markdown{}
	}
	old := list
	return dto.Markdown{
		OldPrice:       &old,
		DiscountPct:    int32(pct),
		DiscountReason: markdown.ReasonLine(int(pct), until.Time),
	}
}

// cardActives reduces the catalogue's active list to what a card prints.
//
// Three at most, and a percent only when the label actually stated one. The
// enrichment writes 0 for "not stated", which is not the same as zero percent
// and must not be rendered as one.
func cardActives(raw []byte) []dto.CardActive {
	if len(raw) == 0 {
		return nil
	}

	var parsed []struct {
		RU      string          `json:"ru"`
		INCI    string          `json:"inci"`
		Percent decimal.Decimal `json:"percent"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}

	out := make([]dto.CardActive, 0, 3)
	for _, a := range parsed {
		name := a.RU
		if name == "" {
			name = a.INCI
		}
		if name == "" {
			continue
		}

		active := dto.CardActive{Name: name}
		if a.Percent.IsPositive() {
			percent := a.Percent
			active.Percent = &percent
		}
		out = append(out, active)

		if len(out) == 3 {
			break
		}
	}

	if len(out) == 0 {
		return nil
	}
	return out
}

func (s *Service) encodeOptions(rows []sqlc.PriceCandidatesRow) []byte {
	return s.encodeOptionsFrom(rows, "")
}

// encodeOptionsFrom is encodeOptions for a position moved to another shop:
// every option carries the sentence saying why it is there, so the card can
// say it after every reload.
func (s *Service) encodeOptionsFrom(rows []sqlc.PriceCandidatesRow, from string) []byte {
	out := make([]storedOption, 0, len(rows))
	for _, r := range rows {
		option := storedOption{
			ID:       r.ID,
			ExtID:    r.ExtID,
			Name:     r.Name,
			Price:    r.Price,
			Stock:    r.Stock,
			IsRx:     r.IsRx,
			VolumeML: r.VolumeMl,
			Actives:  cardActives(r.Actives),
			From:     from,
		}
		if md := markdownOf(r.DiscountPct, r.DiscountUntil, r.ListPrice); md.DiscountPct > 0 {
			option.OldPrice = md.OldPrice
			option.DiscountPct = md.DiscountPct
			option.DiscountReason = md.DiscountReason
		}
		if r.ImageUrl != nil {
			option.ImageURL = *r.ImageUrl
		}
		if r.ImageAlt != nil {
			option.ImageAlt = *r.ImageAlt
		}
		if r.Brand != nil {
			option.Brand = *r.Brand
		}
		if r.Spf != nil {
			option.SPF = *r.Spf
		}
		out = append(out, option)
	}

	encoded, err := json.Marshal(out)
	if err != nil {
		s.log.Warn("failed to encode options", zap.Error(err))
		return []byte("[]")
	}
	return encoded
}

func (s *Service) draftCart(ctx context.Context, userID, sessionID int64) (sqlc.Cart, error) {
	cart, err := s.store.GetDraftCart(ctx, sessionID)
	if err == nil {
		return cart, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return cart, apperr.Internal("failed to read cart", err)
	}

	created, err := s.store.CreateCart(ctx, sqlc.CreateCartParams{
		SessionID: sessionID,
		UserID:    userID,
	})
	if err != nil {
		return cart, apperr.Internal("failed to create cart", err)
	}

	return created, nil
}

func (s *Service) currentCart(ctx context.Context, userID, sessionID int64) (*dto.Cart, error) {
	cart, err := s.store.GetLatestCart(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if cart.UserID != userID {
		return nil, apperr.NotFound("корзина не найдена")
	}

	confirmedAt := ""
	if cart.ConfirmedAt.Valid {
		confirmedAt = cart.ConfirmedAt.Time.Format(time.RFC3339)
	}

	return s.loadCart(ctx, cart.ID, dto.CartStatus(cart.Status), confirmedAt)
}

func (s *Service) GetCart(ctx context.Context, userID, sessionID int64) (*dto.Cart, error) {
	if _, err := s.ownedSession(ctx, userID, sessionID); err != nil {
		return nil, err
	}

	cart, err := s.currentCart(ctx, userID, sessionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.NotFound("корзина ещё не собрана")
		}
		return nil, err
	}
	return cart, nil
}

func (s *Service) SelectProduct(
	ctx context.Context,
	userID, itemID int64,
	req dto.SelectProductRequest,
) (*dto.Cart, error) {
	if err := s.validate.Struct(req); err != nil {
		return nil, apperr.FromValidator(err)
	}

	item, err := s.store.GetCartItem(ctx, sqlc.GetCartItemParams{ID: itemID, UserID: userID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.NotFound("позиция не найдена")
		}
		return nil, apperr.Internal("failed to read cart item", err)
	}

	if item.Status == sqlc.CartStatusConfirmed {
		return nil, apperr.Conflict("корзина уже подтверждена")
	}

	if req.Qty != nil && *req.Qty == 0 {
		_, err := s.store.DeselectProduct(ctx, sqlc.DeselectProductParams{
			ItemID:    itemID,
			ProductID: req.ProductID,
		})
		if err != nil {
			return nil, apperr.Internal("failed to deselect product", err)
		}
	} else {
		product, err := s.store.GetProduct(ctx, req.ProductID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, apperr.NotFound("товар не найден")
			}
			return nil, apperr.Internal("failed to read product", err)
		}

		qty := int32(1)
		if req.Qty != nil {
			qty = *req.Qty
		}

		err = s.store.SelectProduct(ctx, sqlc.SelectProductParams{
			ItemID:    itemID,
			ProductID: product.ID,
			Price:     product.Price,
			Qty:       qty,
		})
		if err != nil {
			return nil, apperr.Internal("failed to select product", err)
		}
	}

	if err := s.store.TouchCart(ctx, item.CartID); err != nil {
		s.log.Warn("failed to touch cart", zap.Int64("cart_id", item.CartID), zap.Error(err))
	}

	return s.loadCart(ctx, item.CartID, dto.CartDraft, "")
}

func (s *Service) DeleteCartItem(ctx context.Context, userID, itemID int64) (*dto.Cart, error) {
	item, err := s.store.GetCartItem(ctx, sqlc.GetCartItemParams{ID: itemID, UserID: userID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.NotFound("позиция не найдена")
		}
		return nil, apperr.Internal("failed to read cart item", err)
	}
	if item.Status == sqlc.CartStatusConfirmed {
		return nil, apperr.Conflict("корзина уже подтверждена")
	}

	if err := s.store.DeleteCartItem(ctx, itemID); err != nil {
		return nil, apperr.Internal("failed to delete cart item", err)
	}

	return s.loadCart(ctx, item.CartID, dto.CartDraft, "")
}

func (s *Service) ClearCart(ctx context.Context, userID, sessionID int64) (*dto.Cart, error) {
	if _, err := s.ownedSession(ctx, userID, sessionID); err != nil {
		return nil, err
	}

	cart, err := s.store.GetDraftCart(ctx, sessionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.NotFound("корзина ещё не собрана")
		}
		return nil, apperr.Internal("failed to read cart", err)
	}

	err = s.store.ClearCartItems(ctx, sqlc.ClearCartItemsParams{
		SessionID: sessionID,
		UserID:    userID,
	})
	if err != nil {
		return nil, apperr.Internal("failed to clear cart", err)
	}

	return s.loadCart(ctx, cart.ID, dto.CartDraft, "")
}

func (s *Service) ConfirmCart(ctx context.Context, userID, sessionID int64, redeemPoints int) (*dto.ConfirmCartResponse, error) {
	if _, err := s.ownedSession(ctx, userID, sessionID); err != nil {
		return nil, err
	}

	draft, err := s.store.GetDraftCart(ctx, sessionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.NotFound("нечего подтверждать: корзина не собрана")
		}
		return nil, apperr.Internal("failed to read cart", err)
	}

	current, err := s.loadCart(ctx, draft.ID, dto.CartDraft, "")
	if err != nil {
		return nil, err
	}
	if current.ItemCount == 0 {
		return nil, apperr.Conflict("в корзине нет доступных товаров")
	}

	// Confirmation is four writes that must happen together: the basket flips,
	// the chat closes, the sale is recorded and the shelf is decremented. They
	// used to be one write and three absences — and the absences were not an
	// oversight so much as an omission nobody could see, because the basket
	// looked settled from every screen while the shop's own sales history had
	// never heard of it.
	//
	// The chat closes here, and it does not reopen.
	//
	// Everything downstream of this line already refused to change a confirmed
	// basket — editableItem answers 409 — but the chat itself went on taking
	// messages, and a message assembles a new draft. So the buyer who had just
	// settled their list could write one more sentence and quietly acquire a
	// second, unsettled one underneath it. Confirmation means the list is
	// finished; the composer has to agree.
	tx, err := s.store.Pool().Begin(ctx)
	if err != nil {
		return nil, apperr.Internal("failed to confirm cart", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	confirmed, err := confirmedCartLocked(ctx, s.store.WithTx(tx), draft.ID, userID, sessionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.Conflict("корзина уже подтверждена")
		}
		return nil, apperr.Internal("failed to confirm cart", err)
	}

	if err := s.recordSale(ctx, tx, userID, draft.ID); err != nil {
		return nil, apperr.Internal("failed to record the sale", err)
	}

	// Hayat Refresh points, spent in the same transaction as the sale they
	// discount: a basket confirmed without its discount, or a discount
	// booked against a basket that failed to confirm, are both wrong.
	// Points are one currency: what this basket spends is written first, and
	// what it earns — a share of what was actually paid — right after, both
	// in the transaction that records the sale.
	{
		rf := refresh.New(s.store.Pool())
		tenantID, err := rf.Tenant(ctx)
		if err != nil {
			return nil, err
		}
		total, _ := current.Total.Float64()
		redeemed := 0
		if redeemPoints > 0 {
			if redeemed, err = rf.Redeem(ctx, tx, tenantID, userID, draft.ID, redeemPoints, total); err != nil {
				return nil, err
			}
		}
		paid := total - float64(redeemed)*refresh.PointValue
		if _, err := rf.Accrue(ctx, tx, tenantID, userID, draft.ID, paid); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, apperr.Internal("failed to confirm cart", err)
	}

	cart, err := s.loadCart(
		ctx,
		confirmed.ID,
		dto.CartConfirmed,
		confirmed.ConfirmedAt.Time.Format(time.RFC3339),
	)
	if err != nil {
		return nil, err
	}

	return &dto.ConfirmCartResponse{Cart: *cart, Stage: dto.StageLocked}, nil
}

// SetItemExcluded switches a position off without forgetting it. The position
// keeps its place in the list, stops counting towards the total, and starts
// counting as missing — which is exactly what the buyer asked to be told.
func (s *Service) SetItemExcluded(
	ctx context.Context,
	userID, itemID int64,
	req dto.ExcludeItemRequest,
) (*dto.Cart, error) {
	item, err := s.editableItem(ctx, userID, itemID)
	if err != nil {
		return nil, err
	}

	if _, err := s.store.SetCartItemExcluded(ctx, sqlc.SetCartItemExcludedParams{
		ID:       itemID,
		Excluded: req.Excluded,
	}); err != nil {
		return nil, apperr.Internal("failed to switch the item", err)
	}

	if err := s.store.TouchCart(ctx, item.CartID); err != nil {
		s.log.Warn("failed to touch cart", zap.Int64("cart_id", item.CartID), zap.Error(err))
	}

	return s.loadCart(ctx, item.CartID, dto.CartDraft, "")
}

// AddAlternative fills a gap from another shop. The position moves rather than
// being duplicated: the task needs cumin once, no matter who sells it.
func (s *Service) AddAlternative(
	ctx context.Context,
	userID, itemID int64,
	req dto.AddAlternativeRequest,
) (*dto.Cart, error) {
	if err := s.validate.Struct(req); err != nil {
		return nil, apperr.FromValidator(err)
	}

	item, err := s.editableItem(ctx, userID, itemID)
	if err != nil {
		return nil, err
	}
	if item.GoalID == nil {
		return nil, apperr.Conflict("позиция не относится ни к одной задаче")
	}

	product, err := s.store.GetProduct(ctx, req.ProductID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.NotFound("товар не найден")
		}
		return nil, apperr.Internal("failed to read product", err)
	}

	src, ok := s.sources.ByID(product.Source)
	if !ok || !src.IsLive() {
		return nil, apperr.BadRequest("этот магазин сейчас недоступен")
	}

	position, err := s.store.NextCartPosition(ctx, item.CartID)
	if err != nil {
		return nil, apperr.Internal("failed to read cart position", err)
	}

	replacement, err := s.store.AddCartItem(ctx, sqlc.AddCartItemParams{
		CartID:        item.CartID,
		GoalID:        *item.GoalID,
		SourceID:      product.Source,
		Query:         item.Query,
		RequestedQty:  item.RequestedQty,
		RequestedUnit: item.RequestedUnit,
		Role:          item.Role,
		Options: s.encodeOptions([]sqlc.PriceCandidatesRow{{
			ID:    product.ID,
			ExtID: product.ExtID,
			Name:  product.Name,
			// Already net of any expiry discount, and the three fields beside
			// it are what lets the replacement's card say so. Without them the
			// buyer would be charged the lower price and shown no reason for
			// it, which is the same dishonesty in the other direction.
			Price:         product.Price,
			ListPrice:     product.ListPrice,
			DiscountPct:   product.DiscountPct,
			DiscountUntil: product.DiscountUntil,
			Stock:         product.Stock,
			IsRx:          product.IsRx,
			ImageUrl:      product.ImageUrl,
			ImageAlt:      product.ImageAlt,
			Brand:         product.Brand,
			VolumeMl:      product.VolumeMl,
			Actives:       product.Actives,
			Spf:           product.Spf,
		}}),
		Position: position,
		// The replacement answers the same position, so it inherits what that
		// position was chosen for. Dropping it here would make a substitute
		// sort by nothing while the thing it replaced sorted by skin — or, for
		// perfume, by nothing while the thing it replaced sorted by smell.
		SkinType:  deref(item.SkinType),
		Fragrance: deref(item.Fragrance),
	})
	if err != nil {
		return nil, apperr.Internal("failed to add the replacement", err)
	}

	// The replacement inherits the amount, so it has to inherit the count that
	// amount works out to. Writing one here was how a position raised to six
	// bottles went back to one the moment the buyer took it from another shop:
	// the line still said six and the basket held a single flacon.
	packs := coverageFor(
		item.RequestedQty.InexactFloat64(),
		item.RequestedUnit,
		product.Name,
	)

	err = s.store.SelectProduct(ctx, sqlc.SelectProductParams{
		ItemID:    replacement,
		ProductID: product.ID,
		Price:     product.Price,
		Qty:       packs.Packs,
	})
	if err != nil {
		return nil, apperr.Internal("failed to select the replacement", err)
	}

	if err := s.store.DeleteCartItem(ctx, itemID); err != nil {
		return nil, apperr.Internal("failed to drop the replaced item", err)
	}

	if err := s.store.TouchCart(ctx, item.CartID); err != nil {
		s.log.Warn("failed to touch cart", zap.Int64("cart_id", item.CartID), zap.Error(err))
	}

	return s.loadCart(ctx, item.CartID, dto.CartDraft, "")
}

// editableItem is the shared guard for the item-level edits: the item must
// exist, belong to the caller, and sit in a cart that is still a draft.
func (s *Service) editableItem(
	ctx context.Context,
	userID, itemID int64,
) (sqlc.GetCartItemFullRow, error) {
	item, err := s.store.GetCartItemFull(ctx, sqlc.GetCartItemFullParams{
		ID:     itemID,
		UserID: userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return item, apperr.NotFound("позиция не найдена")
		}
		return item, apperr.Internal("failed to read cart item", err)
	}
	if item.Status == sqlc.CartStatusConfirmed {
		return item, apperr.Conflict("корзина уже подтверждена")
	}
	return item, nil
}
