package service

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/refresh"
	"context"
	json "encoding/json/v2"
	"slices"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

// maxAlternativeLookups caps how much work one cart render may spend looking
// for missing positions in other shops. A cart with twenty gaps should still
// render promptly.
const maxAlternativeLookups = 6

// alternativesPerItem is how many replacements are offered. More than a couple
// turns a nudge into a second catalogue.
const alternativesPerItem = 2

func (s *Service) loadCart(
	ctx context.Context,
	cartID int64,
	status dto.CartStatus,
	confirmedAt string,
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

	built := make([]builtItem, 0, len(rows))
	for _, row := range rows {
		item, lost, buyable := s.buildItem(ctx, row, chosenByItem[row.ID])
		cart.Unavailable = append(cart.Unavailable, lost...)
		built = append(built, builtItem{row: row, item: item, buyable: buyable})
	}

	byGoal := make(map[int64][]builtItem, len(goalRows))
	for _, b := range built {
		if b.row.GoalID != nil {
			byGoal[*b.row.GoalID] = append(byGoal[*b.row.GoalID], b)
		}
	}

	budget := maxAlternativeLookups
	shopTotals := map[dto.Source]*dto.CartShopTotal{}

	for _, goalRow := range goalRows {
		goal := s.buildGoal(ctx, goalRow, byGoal[goalRow.ID], &budget, shopTotals)
		if len(goal.Items) == 0 {
			continue
		}

		cart.Total = cart.Total.Add(goal.Total)
		cart.ItemCount += goal.ItemCount
		cart.Goals = append(cart.Goals, goal)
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
	row     sqlc.ListCartItemsRow
	item    dto.CartItem
	buyable int
}

func (s *Service) buildGoal(
	ctx context.Context,
	goalRow sqlc.CartGoal,
	items []builtItem,
	budget *int,
	shopTotals map[dto.Source]*dto.CartShopTotal,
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
			// Only required positions make a task impossible, but every gap is
			// counted so the summary can never claim more than is true.
			if b.item.Role == dto.RoleCore {
				goal.Missing = append(goal.Missing, dto.MissingItem{
					ItemID:       b.item.ID,
					Query:        b.item.Query,
					Reason:       reason,
					Alternatives: s.alternativesFor(ctx, b, budget),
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

// alternativesFor looks for a missing position in the other live shops. This
// is the point of connecting several catalogues: being told the cumin is
// missing is far less useful than being told where it is.
func (s *Service) alternativesFor(ctx context.Context, b builtItem, budget *int) []dto.Alternative {
	out := make([]dto.Alternative, 0)

	// A position the buyer switched off is not a gap to fill for them.
	if b.item.Excluded || *budget <= 0 {
		return out
	}

	for _, src := range s.sources.Live() {
		if dto.Source(src.Code) == b.item.Source {
			continue
		}
		if *budget <= 0 {
			break
		}
		*budget--

		candidates, err := s.candidatesFor(ctx, src.ID, src.ExcludeRx, dto.SearchItem{
			Query:     b.item.Query,
			SkinType:  b.item.SkinType,
			Fragrance: b.item.Fragrance,
		}, priceCandidates)
		if err != nil {
			s.log.Warn("failed to look for an alternative",
				zap.String("query", b.item.Query),
				zap.String("source", src.Code),
				zap.Error(err),
			)
			continue
		}

		for _, c := range candidates {
			if c.Stock <= 0 {
				continue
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
			if len(out) == alternativesPerItem {
				return out
			}
		}
	}

	return out
}

func (s *Service) buildItem(
	ctx context.Context,
	row sqlc.ListCartItemsRow,
	selections []sqlc.ListCartSelectionsRow,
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
	if stores := s.storesFor(ctx, extIDs); len(stores) > 0 {
		for i := range item.Options {
			item.Options[i].Stores = stores[item.Options[i].ID]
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
