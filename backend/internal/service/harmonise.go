package service

import (
	"context"
	"fmt"
	"strings"

	"go.uber.org/zap"

	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/planner"
	"beauty-ai/internal/profile"
)

// The set as chemistry.
//
// The chooser is told not to put retinol next to an acid and not to put two
// strong actives on one list, and mostly does not. This does not rely on
// it. After the chooser has spoken the chosen products are read as a set of
// actives, checked against the conflicts table, and the later of two
// products that must not be layered is re-picked from its own shelf — the
// same candidates the card showed, the first one that does not conflict.
// What was swapped and why is said in the note, in the names of the
// products, so the buyer can put it back if they know better.
//
// The order of the positions is the order of a routine, and it decides who
// yields: a serum is re-picked before a cleanser is, because the cleanser
// came first on the list the planner wrote.

// harmonise re-picks the card-answered positions of a resolved plan until
// no two chosen actives conflict and at most one is strong. It writes its
// picks into the plan and returns what it did, or "".
func (s *Service) harmonise(ctx context.Context, plan *planner.Plan, resolved []resolvedItem) string {
	if len(plan.Items) != len(resolved) {
		return ""
	}

	// Every product that might end up in the set: the chosen ones and the
	// options they could be swapped for.
	var ext []string
	for _, e := range resolved {
		if !e.viaCard {
			continue
		}
		for _, r := range e.options {
			ext = append(ext, r.ExtID)
		}
		if e.chosen != nil {
			ext = append(ext, e.chosen.ExtID)
		}
	}
	if len(ext) == 0 {
		return ""
	}
	cards, err := profile.Load(ctx, s.store.Pool(), ext)
	if err != nil {
		s.log.Warn("harmonise: cards", zap.Error(err))
		return ""
	}

	var notes []string
	var kept []string // INCI of everything accepted so far, lower-case
	strong := ""      // the name of the strong product accepted so far

	for i := range resolved {
		e := &resolved[i]
		if !e.viaCard || e.chosen == nil {
			continue
		}
		card, ok := cards[e.chosen.ExtID]
		if !ok {
			continue
		}

		clash, err := s.clashes(ctx, kept, card)
		if err != nil {
			s.log.Warn("harmonise: conflicts", zap.Error(err))
			return strings.Join(notes, " ")
		}
		doubled := card.Strong && strong != ""
		if clash == "" && !doubled {
			kept = append(kept, inciOf(card)...)
			if card.Strong {
				strong = e.chosen.Name
			}
			continue
		}

		// Re-pick from the shelf the buyer was shown, in its order.
		swapped := false
		for k := range e.options {
			alt := &e.options[k]
			if alt.ID == e.chosen.ID || alt.Stock <= 0 {
				continue
			}
			ac, ok := cards[alt.ExtID]
			if !ok {
				continue
			}
			if ac.Strong && strong != "" {
				continue
			}
			altClash, err := s.clashes(ctx, kept, ac)
			if err != nil || altClash != "" {
				continue
			}
			why := clash
			if why == "" {
				why = fmt.Sprintf("два сильных актива на один список — %s уже есть", strong)
			}
			notes = append(notes, fmt.Sprintf("«%s» заменил на «%s»: %s.", e.chosen.Name, alt.Name, why))
			e.chosen = alt
			e.reason = strings.TrimSpace(strings.TrimRight(ac.Summary, "."))
			plan.Items[i].Pick = alt.ID
			plan.Items[i].Reason = e.reason
			kept = append(kept, inciOf(ac)...)
			if ac.Strong {
				strong = alt.Name
			}
			swapped = true
			break
		}
		if !swapped {
			// Nothing on the shelf avoids it: say so, and keep the pick.
			if clash != "" {
				notes = append(notes, fmt.Sprintf("«%s»: %s — разнесите их на утро и вечер.", e.chosen.Name, clash))
			} else {
				notes = append(notes, fmt.Sprintf("«%s» — второй сильный актив рядом с «%s»: чередуйте их по дням.", e.chosen.Name, strong))
			}
			kept = append(kept, inciOf(card)...)
			if card.Strong {
				strong = e.chosen.Name
			}
		}
	}
	return strings.Join(notes, " ")
}

// clashes names the conflict between a card's actives and the actives
// accepted so far — «ретинол и гликолевая кислота не наносят в один приём»
// — or "" when there is none. Read from beauty_actives, where the pairs are
// recorded from both sides.
func (s *Service) clashes(ctx context.Context, kept []string, card profile.Card) (string, error) {
	mine := inciOf(card)
	if len(mine) == 0 || len(kept) == 0 {
		return "", nil
	}
	rows, err := s.store.Pool().Query(ctx, `
		SELECT a.name_ru, b.name_ru
		  FROM beauty_actives a
		  JOIN beauty_actives b ON b.inci = ANY(a.conflicts)
		 WHERE lower(a.inci) = ANY($1::text[])
		   AND lower(b.inci) = ANY($2::text[])
		 LIMIT 1`, mine, kept)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	if rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			return "", err
		}
		return a + " и " + b + " не наносят в один приём", nil
	}
	return "", rows.Err()
}

// inciOf is a card's actives as lower-case INCI names.
func inciOf(c profile.Card) []string {
	out := make([]string, 0, len(c.Actives))
	for _, a := range c.Actives {
		if inci := strings.ToLower(strings.TrimSpace(a.INCI)); inci != "" {
			out = append(out, inci)
		}
	}
	return out
}

// Compile-time reminder that the options a position is swapped among are
// the rows the card showed: nothing here reads the shelf again.
var _ = sqlc.PriceCandidatesRow{}
