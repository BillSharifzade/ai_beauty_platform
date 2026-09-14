package service

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/refresh"
	"beauty-ai/internal/source"
	"context"
	json "encoding/json/v2"
	"fmt"
	"slices"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

// maxGapLookups caps how much work one cart render may spend filling gaps
// from other shops. A cart with twenty gaps should still render promptly.
const maxGapLookups = 12

// alternativesPerItem is how many replacements are offered by hand when a gap
// was found in another shop but could not be moved there. More than a couple
// turns a nudge into a second catalogue.
const alternativesPerItem = 2

func (s *Service) loadCart(
	ctx context.Context,
	cartID int64,
	status dto.CartStatus,
	confirmedAt string,
) (*dto.Cart, error) {
	return s.loadCartPass(ctx, cartID, status, confirmedAt, status == dto.CartDraft)
}

// loadCartPass renders the basket once.
//
// On a draft the first pass also fills the gaps: a position whose product ran
// out, or that the buyer's shop never had, is moved to another live shop of
// the chain rather than listed as missing with a choice hanging under it. The
// buyer asked for a list, not for a second decision — «нет в наличии, вот два
// других, выберите» was the extra move this replaces. When something moved,
// the basket is rendered again so what comes back is the list as it now
// stands.
//
// A confirmed basket is frozen. It is a receipt: the products on it were
// bought at the prices on it, and the shelf after the sale is not its
// business. Reading live stock here was how the last jar in the shop, bought
// a second ago, came back on its own receipt as «закончился» with a total of
// zero and two alternatives to choose from.
func (s *Service) loadCartPass(
	ctx context.Context,
	cartID int64,
	status dto.CartStatus,
	confirmedAt string,
	fill bool,
) (*dto.Cart, error) {
	goalRows, err := s.store.ListCartGoals(ctx, cartID)
	if err != nil {
		return nil, apperr.Internal("failed to read cart goals", err)
	}

	rows, err := s.store.ListCartItems(ctx, cartID)
	if err != nil {
		return nil, apperr.Internal("failed to read cart items", err)
	}

	selections, err := s.store.ListCartSelections(ctx, cartID)
	if err != nil {
		return nil, apperr.Internal("failed to read cart selections", err)
	}

	chosenByItem := make(map[int64][]sqlc.ListCartSelectionsRow, len(rows))
	for _, sel := range selections {
		chosenByItem[sel.ItemID] = append(chosenByItem[sel.ItemID], sel)
	}

	cart := &dto.Cart{
		ID:          cartID,
		Status:      status,
		Goals:       make([]dto.CartGoal, 0, len(goalRows)),
		Shops:       make([]dto.CartShopTotal, 0),
		Unavailable: make([]dto.CartUnavailable, 0),
		Total:       decimal.Zero,
		ConfirmedAt: confirmedAt,
	}

	frozen := status == dto.CartConfirmed

	built := make([]builtItem, 0, len(rows))
	for _, row := range rows {
		item, lost, buyable := s.buildItem(ctx, row, chosenByItem[row.ID], frozen)
		cart.Unavailable = append(cart.Unavailable, lost...)
		built = append(built, builtItem{cartID: cartID, row: row, item: item, buyable: buyable})
	}

	byGoal := make(map[int64][]builtItem, len(goalRows))
	for _, b := range built {
		if b.row.GoalID != nil {
			byGoal[*b.row.GoalID] = append(byGoal[*b.row.GoalID], b)
		}
	}

	lookups := 0
	if fill && !frozen {
		lookups = maxGapLookups
	}
	moved := 0
	shopTotals := map[dto.Source]*dto.CartShopTotal{}

	for _, goalRow := range goalRows {
		goal := s.buildGoal(ctx, goalRow, byGoal[goalRow.ID], &lookups, shopTotals, &moved)
		if len(goal.Items) == 0 {
			continue
		}

		cart.Total = cart.Total.Add(goal.Total)
		cart.ItemCount += goal.ItemCount
		cart.Goals = append(cart.Goals, goal)
	}

	if moved > 0 {
		return s.loadCartPass(ctx, cartID, status, confirmedAt, false)
	}

	// Ordered by source id so the receipt lists shops the same way every time.
	for _, src := range s.sources.All() {
		if total, ok := shopTotals[dto.Source(src.Code)]; ok {
			cart.Shops = append(cart.Shops, *total)
		}
	}

	// Hayat Refresh points spent on this basket, from the ledger. A read
	// that fails costs the discount line, not the basket.
	rf := refresh.New(s.store.Pool())
	if n, err := rf.RedeemedFor(ctx, cartID); err == nil && n > 0 {
		cart.PointsRedeemed = n
		cart.Discount = decimal.NewFromInt(int64(n)).Mul(decimal.NewFromFloat(refresh.PointValue))
	}
	if n, err := rf.EarnedFor(ctx, cartID); err == nil && n > 0 {
		cart.PointsEarned = n
	}
	cart.ToPay = cart.Total.Sub(cart.Discount)

	return cart, nil
}

type builtItem struct {
	cartID  int64
	row     sqlc.ListCartItemsRow
	item    dto.CartItem
	buyable int
}

func (s *Service) buildGoal(
	ctx context.Context,
	goalRow sqlc.CartGoal,
	items []builtItem,
	lookups *int,
	shopTotals map[dto.Source]*dto.CartShopTotal,
	moved *int,
) dto.CartGoal {
	goal := dto.CartGoal{
		ID:      goalRow.ID,
		Goal:    goalRow.Goal,
		Items:   make([]dto.CartItem, 0, len(items)),
		Missing: make([]dto.MissingItem, 0),
		Total:   decimal.Zero,
	}

	// What was found comes first and what was not sinks to the bottom, so the
	// list reads the way it will be walked in the shop. Order within each part
	// is left alone: it is the order the assistant listed things in.
	items = slices.SortedStableFunc(slices.Values(items), func(a, b builtItem) int {
		return sortRank(a) - sortRank(b)
	})

	for _, b := range items {
		goal.Items = append(goal.Items, b.item)

		if b.item.Role == dto.RoleCore {
			goal.CoreTotal++
		}

		reason, missing := missingReason(b)
		if missing {
			// A gap another shop can close is closed, not reported. What is
			// left in Missing is what no shop of the chain has — or what the
			// buyer switched off or unpicked themselves, which is theirs to
			// keep.
			alternatives := []dto.Alternative{}
			if fillable(reason) && *lookups > 0 {
				done, found := s.fillGap(ctx, b, reason, lookups)
				if done {
					*moved++
					continue
				}
				alternatives = found
			}

			// Only required positions make a task impossible, but every gap is
			// counted so the summary can never claim more than is true.
			if b.item.Role == dto.RoleCore {
				goal.Missing = append(goal.Missing, dto.MissingItem{
					ItemID:       b.item.ID,
					Query:        b.item.Query,
					Reason:       reason,
					Alternatives: alternatives,
				})
			} else {
				goal.OptionalMissing++
			}
			continue
		}

		if b.item.Role == dto.RoleCore {
			goal.CoreReady++
		}

		if !b.item.CoverageVerified && b.item.Coverage != "" {
			goal.NeedsCheck++
		}

		goal.Total = goal.Total.Add(b.item.Total)
		goal.ItemCount += b.buyable
		addShopTotal(shopTotals, b.item)
	}

	goal.Complete = len(goal.Missing) == 0

	return goal
}

// missingReason decides whether a position will actually be bought, and if
// not, why. This is the single answer the completeness indicator reads.
func missingReason(b builtItem) (dto.MissingReason, bool) {
	switch {
	case b.item.Excluded:
		return dto.MissingExcluded, true
	case len(b.item.Options) == 0:
		return dto.MissingNotFound, true
	case b.buyable == 0 && b.item.Issue == noteNothing:
		return dto.MissingNothing, true
	case b.buyable == 0:
		return dto.MissingOutOfStock, true
	default:
		return "", false
	}
}

// fillable is a gap the shelf made rather than the buyer: nothing found, or
// the chosen product gone. A position switched off or unpicked by hand is a
// decision, and filling it would be arguing with it.
func fillable(reason dto.MissingReason) bool {
	return reason == dto.MissingNotFound || reason == dto.MissingOutOfStock
}

func addShopTotal(totals map[dto.Source]*dto.CartShopTotal, item dto.CartItem) {
	total, ok := totals[item.Source]
	if !ok {
		total = &dto.CartShopTotal{
			Source:     item.Source,
			SourceName: item.SourceName,
			Total:      decimal.Zero,
		}
		totals[item.Source] = total
	}

	total.ItemCount++
	total.Total = total.Total.Add(item.Total)
}

// fillGap moves a position the buyer's shop cannot answer to one that can.
//
// The same product in another shop of the chain comes first: it was chosen for
// a reason, and the same jar on another shelf is the closest thing to what the
// buyer agreed to. Failing that, the position is searched afresh in every
// other live shop, the way the assembly searched the first one, and the best
// answer in stock is taken with a few of its neighbours as options — so the
// card looks like every other card and not like a consolation.
//
// Reports whether the position moved. When something was found but the move
// could not be written, the finds come back as alternatives so the buyer can
// still take one by hand.
func (s *Service) fillGap(
	ctx context.Context,
	b builtItem,
	reason dto.MissingReason,
	lookups *int,
) (bool, []dto.Alternative) {
	none := []dto.Alternative{}
	if b.item.Excluded || b.row.GoalID == nil {
		return false, none
	}

	if reason == dto.MissingOutOfStock && *lookups > 0 {
		if first := firstChosen(b.item.Options); first != nil && first.ID != "" {
			*lookups--
			if product, src, ok := s.sameProductElsewhere(ctx, first.ID, b.row.SourceID); ok {
				rows := []sqlc.PriceCandidatesRow{candidateOf(product)}
				if err := s.moveGap(ctx, b, src, rows, 0, reason); err != nil {
					s.log.Warn("failed to move a position to another shop",
						zap.Int64("item_id", b.row.ID), zap.String("source", src.Code), zap.Error(err))
					return false, alternativesOf(rows, 0, src)
				}
				return true, none
			}
		}
	}

	for _, src := range s.sources.Live() {
		if b.row.SourceID != nil && src.ID == *b.row.SourceID {
			continue
		}
		if *lookups <= 0 {
			break
		}
		*lookups--

		rows, pick, _, err := s.candidatesWithPick(ctx, src.ID, src.ExcludeRx, dto.SearchItem{
			Query:     b.item.Query,
			SkinType:  b.item.SkinType,
			Fragrance: b.item.Fragrance,
		}, priceCandidates)
		if err != nil {
			s.log.Warn("failed to look for a position in another shop",
				zap.String("query", b.item.Query), zap.String("source", src.Code), zap.Error(err))
			continue
		}
		rows, pick = inStockOnly(rows, pick)
		if len(rows) == 0 {
			continue
		}

		shown := showOptions(rows, pick)
		chosen := pick
		if chosen >= len(shown) {
			chosen = len(shown) - 1
		}

		if err := s.moveGap(ctx, b, src, shown, chosen, reason); err != nil {
			s.log.Warn("failed to move a position to another shop",
				zap.Int64("item_id", b.row.ID), zap.String("source", src.Code), zap.Error(err))
			return false, alternativesOf(shown, chosen, src)
		}
		return true, none
	}

	return false, none
}

// moveGap rewrites one position into another shop: a fresh position with the
// found products as its options and the best of them chosen, at the place the
// old one held, and the old one dropped. The count the buyer had set survives
// the move, the way it does when they take a replacement by hand.
func (s *Service) moveGap(
	ctx context.Context,
	b builtItem,
	src source.Source,
	rows []sqlc.PriceCandidatesRow,
	chosenIdx int,
	reason dto.MissingReason,
) error {
	chosen := rows[chosenIdx]

	replacement, err := s.store.AddCartItem(ctx, sqlc.AddCartItemParams{
		CartID:        b.cartID,
		GoalID:        *b.row.GoalID,
		SourceID:      src.ID,
		Query:         b.row.Query,
		RequestedQty:  b.row.RequestedQty,
		RequestedUnit: b.row.RequestedUnit,
		Role:          b.row.Role,
		Options:       s.encodeOptionsFrom(rows, s.gapNote(b, src, reason)),
		Position:      b.row.Position,
		SkinType:      deref(b.row.SkinType),
		Fragrance:     deref(b.row.Fragrance),
	})
	if err != nil {
		return fmt.Errorf("add the replacement: %w", err)
	}

	qty := coverageFor(b.row.RequestedQty.InexactFloat64(), b.row.RequestedUnit, chosen.Name).Packs
	if first := firstChosen(b.item.Options); first != nil && first.Qty > 0 {
		qty = first.Qty
	}

	if err := s.store.SelectProduct(ctx, sqlc.SelectProductParams{
		ItemID:    replacement,
		ProductID: chosen.ID,
		Price:     chosen.Price,
		Qty:       qty,
	}); err != nil {
		return fmt.Errorf("select the replacement: %w", err)
	}

	if err := s.store.DeleteCartItem(ctx, b.row.ID); err != nil {
		return fmt.Errorf("drop the replaced position: %w", err)
	}

	if err := s.store.TouchCart(ctx, b.cartID); err != nil {
		s.log.Warn("failed to touch cart", zap.Int64("cart_id", b.cartID), zap.Error(err))
	}

	s.log.Info("position moved to another shop",
		zap.Int64("item_id", b.row.ID),
		zap.Int64("replacement", replacement),
		zap.String("query", b.row.Query),
		zap.String("source", src.Code),
		zap.String("reason", string(reason)),
	)
	return nil
}

// gapNote is the sentence the moved position carries: where it was not, and
// where it was taken from instead.
func (s *Service) gapNote(b builtItem, to source.Source, reason dto.MissingReason) string {
	what := "не нашлось"
	if reason == dto.MissingOutOfStock {
		what = "нет в наличии"
	}
	if b.row.SourceID != nil {
		if from, ok := s.sources.ByID(*b.row.SourceID); ok && from.ID != to.ID {
			return fmt.Sprintf("в магазине «%s» %s — взял в «%s»",
				shortStoreName(from.Name), what, shortStoreName(to.Name))
		}
	}
	return fmt.Sprintf("взял в магазине «%s»", shortStoreName(to.Name))
}

// sameProductElsewhere finds the product the buyer had on another shelf of the
// chain, where there is some of it. The shop with the most of it wins the tie.
func (s *Service) sameProductElsewhere(
	ctx context.Context,
	extID string,
	except *int16,
) (sqlc.GetProductRow, source.Source, bool) {
	var none sqlc.GetProductRow
	var exceptID int16 = -1
	if except != nil {
		exceptID = *except
	}

	rows, err := s.store.Pool().Query(ctx, `
		SELECT p.id, p.source
		  FROM products p
		 WHERE p.ext_id = $1
		   AND p.source <> $2
		   AND p.deleted_at IS NULL
		   AND p.stock > 0
		 ORDER BY p.stock DESC, p.source
		 LIMIT 8`, extID, exceptID)
	if err != nil {
		return none, source.Source{}, false
	}
	defer rows.Close()

	for rows.Next() {
		var id int64
		var srcID int16
		if err := rows.Scan(&id, &srcID); err != nil {
			return none, source.Source{}, false
		}
		src, ok := s.sources.ByID(srcID)
		if !ok || !src.IsLive() {
			continue
		}
		product, err := s.store.GetProduct(ctx, id)
		if err != nil || product.Stock <= 0 {
			continue
		}
		return product, src, true
	}
	return none, source.Source{}, false
}

// candidateOf is one product as the row an option is encoded from — the same
// shape the assembly writes, so a moved position's card says everything the
// original's did.
func candidateOf(product sqlc.GetProductRow) sqlc.PriceCandidatesRow {
	return sqlc.PriceCandidatesRow{
		ID:            product.ID,
		ExtID:         product.ExtID,
		Name:          product.Name,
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
		ByName:        true,
	}
}

// inStockOnly drops what cannot be bought and keeps track of where the pick
// went; a pick that was itself out of stock falls back to the best that is.
func inStockOnly(rows []sqlc.PriceCandidatesRow, pick int) ([]sqlc.PriceCandidatesRow, int) {
	out := make([]sqlc.PriceCandidatesRow, 0, len(rows))
	newPick := -1
	for i, r := range rows {
		if r.Stock <= 0 {
			continue
		}
		if i == pick {
			newPick = len(out)
		}
		out = append(out, r)
	}
	if newPick < 0 {
		newPick = 0
	}
	return out, newPick
}

// alternativesOf is what the buyer is offered by hand when a move failed: the
// find that would have been chosen, then its neighbours, a couple at most.
func alternativesOf(rows []sqlc.PriceCandidatesRow, chosenIdx int, src source.Source) []dto.Alternative {
	out := make([]dto.Alternative, 0, alternativesPerItem)
	add := func(c sqlc.PriceCandidatesRow) {
		if len(out) == alternativesPerItem {
			return
		}
		out = append(out, dto.Alternative{
			Source:     dto.Source(src.Code),
			SourceName: src.Name,
			ProductID:  c.ID,
			Name:       c.Name,
			Price:      c.Price,
			Stock:      c.Stock,
			Markdown:   markdownOf(c.DiscountPct, c.DiscountUntil, c.ListPrice),
		})
	}
	if chosenIdx >= 0 && chosenIdx < len(rows) {
		add(rows[chosenIdx])
	}
	for i, r := range rows {
		if i != chosenIdx {
			add(r)
		}
	}
	return out
}

func (s *Service) buildItem(
	ctx context.Context,
	row sqlc.ListCartItemsRow,
	selections []sqlc.ListCartSelectionsRow,
	frozen bool,
) (dto.CartItem, []dto.CartUnavailable, int) {
	item := dto.CartItem{
		ID:            row.ID,
		Query:         row.Query,
		Role:          dto.ItemRole(row.Role),
		Excluded:      row.Excluded,
		RequestedQty:  row.RequestedQty,
		RequestedUnit: row.RequestedUnit,
		Options:       []dto.CartOption{},
		Total:         decimal.Zero,
		SkinType:      deref(row.SkinType),
		Fragrance:     deref(row.Fragrance),
	}

	if row.SourceID != nil {
		if src, ok := s.sources.ByID(*row.SourceID); ok {
			item.Source = dto.Source(src.Code)
			item.SourceName = src.Name
		}
	}

	chosen := make(map[int64]sqlc.ListCartSelectionsRow, len(selections))
	for _, sel := range selections {
		chosen[sel.ProductID] = sel
	}

	var stored []storedOption
	if len(row.Options) > 0 {
		if err := json.Unmarshal(row.Options, &stored); err != nil {
			s.log.Warn("failed to decode options", zap.Error(err))
		}
	}

	seen := make(map[int64]struct{}, len(stored))
	for _, opt := range stored {
		seen[opt.ID] = struct{}{}
		option := dto.CartOption{
			ProductID: opt.ID,
			ID:        opt.ExtID,
			Name:      opt.Name,
			Price:     opt.Price,
			Stock:     opt.Stock,
			IsRx:      opt.IsRx,
			ImageURL:  opt.ImageURL,
			ImageAlt:  opt.ImageAlt,
			Brand:     opt.Brand,
			VolumeML:  opt.VolumeML,
			SPF:       opt.SPF,
			Actives:   opt.Actives,
			Markdown: dto.Markdown{
				OldPrice:       opt.OldPrice,
				DiscountPct:    opt.DiscountPct,
				DiscountReason: opt.DiscountReason,
			},
		}
		if sel, ok := chosen[opt.ID]; ok {
			applySelection(&option, sel)
		}
		if opt.From != "" {
			item.Note = opt.From
		}
		item.Options = append(item.Options, option)
	}

	for _, sel := range selections {
		if _, known := seen[sel.ProductID]; known {
			continue
		}
		option := dto.CartOption{ProductID: sel.ProductID}
		applySelection(&option, sel)
		item.Options = append(item.Options, option)
	}

	// Where the chain holds each option right now, on the card and nowhere
	// else: the question «а в магазине есть?» is asked of a card.
	extIDs := make([]string, 0, len(item.Options))
	for _, option := range item.Options {
		if option.ID != "" {
			extIDs = append(extIDs, option.ID)
		}
	}
	if !frozen {
		if stores := s.storesFor(ctx, extIDs); len(stores) > 0 {
			for i := range item.Options {
				item.Options[i].Stores = stores[item.Options[i].ID]
			}
		}
	}

	// A receipt reads as it was paid. The sale itself took these units off
	// the shelf, so the live stock under a confirmed basket is the stock
	// *after* it — and the last unit in the shop must not come back on its
	// own receipt as «закончился».
	if frozen {
		for i := range item.Options {
			o := &item.Options[i]
			if !o.Chosen {
				continue
			}
			o.Issue = ""
			if o.Stock < o.Qty {
				o.Stock = o.Qty
			}
		}
	}

	lost := make([]dto.CartUnavailable, 0)
	buyable := 0

	for _, option := range item.Options {
		if !option.Chosen {
			continue
		}
		if option.Issue != "" {
			lost = append(lost, dto.CartUnavailable{
				ItemID:    row.ID,
				Query:     row.Query,
				Reason:    reasonFor(option.Issue),
				ProductID: option.ProductID,
				Name:      option.Name,
				Qty:       option.Qty,
				Note:      option.Issue,
			})
			continue
		}
		buyable++
		item.Total = item.Total.Add(option.LineTotal)
	}

	// How the packs actually in the basket add up against what was asked for.
	// Reported from the current selection, not from the plan, because the buyer
	// may have changed the count by hand.
	if first := firstChosen(item.Options); first != nil {
		reconciled := coverageOfBasket(
			row.RequestedQty.InexactFloat64(),
			row.RequestedUnit,
			first.Name,
			first.Qty,
		)
		item.Coverage = reconciled.Text
		item.CoverageVerified = reconciled.Verified
	}

	// A switched-off position keeps its options and its chosen product so the
	// buyer can turn it back on, but it must not reach any total.
	if item.Excluded {
		item.Total = decimal.Zero
		item.Issue = noteExcluded
		return item, lost, 0
	}

	switch {
	case len(item.Options) == 0:
		item.Issue = noteNotFound
		lost = append(lost, dto.CartUnavailable{
			ItemID: row.ID,
			Query:  row.Query,
			Reason: dto.ReasonNotFound,
			Note:   noteNotFound,
		})
	case len(selections) == 0:
		item.Issue = noteNothing
	}

	return item, lost, buyable
}

func reasonFor(issue string) dto.UnavailableReason {
	switch issue {
	case noteGone:
		return dto.ReasonGone
	case noteOutOfStock:
		return dto.ReasonOutOfStock
	default:
		return dto.ReasonNotFound
	}
}

func applySelection(option *dto.CartOption, sel sqlc.ListCartSelectionsRow) {
	option.Chosen = true
	option.Qty = sel.Qty
	option.Price = sel.Price
	option.LineTotal = sel.Price.Mul(decimal.NewFromInt32(sel.Qty))

	if sel.Name != nil {
		option.Name = *sel.Name
	}
	if sel.ExtID != nil {
		option.ID = *sel.ExtID
	}
	if sel.Stock != nil {
		option.Stock = *sel.Stock
	}

	switch {
	case sel.ProductGone:
		option.Issue = noteGone
	case sel.Stock != nil && *sel.Stock <= 0:
		option.Issue = noteOutOfStock
	}
}

// firstChosen is the product the buyer is actually taking for a position. A
// position can carry several, but the amount is reconciled against the first:
// mixing pack sizes is a deliberate choice the buyer has already made.
func firstChosen(options []dto.CartOption) *dto.CartOption {
	for i := range options {
		if options[i].Chosen {
			return &options[i]
		}
	}
	return nil
}

// sortRank orders positions the way the list is read: things to pick up, then
// things that need attention, then things that are not there at all.
func sortRank(b builtItem) int {
	switch {
	case b.item.Excluded:
		return 2
	case len(b.item.Options) == 0:
		return 3
	case b.buyable == 0:
		return 2
	case !b.item.CoverageVerified && b.item.Coverage != "":
		return 1
	default:
		return 0
	}
}
