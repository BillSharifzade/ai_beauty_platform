package service

import (
	"context"
	"strings"
)

// storesFor names the shops that hold each product right now.
//
// Keyed by the catalogue id (ext_id), which the four shops share: the same
// jar is one row per shop in products, and the chat serves the online shop's
// row. Read at the moment of asking rather than stored with the cart, because
// stock is the one fact on a card that changes between two glances.
//
// Short names, because the card has one line: «Hayat Beauty — Сиема Молл» is
// «Сиема Молл» here.
func (s *Service) storesFor(ctx context.Context, extIDs []string) map[string][]string {
	out := map[string][]string{}
	if len(extIDs) == 0 {
		return out
	}
	rows, err := s.store.Pool().Query(ctx, `
		SELECT p.ext_id, src.name
		  FROM products p
		  JOIN sources src ON src.id = p.source
		 WHERE p.ext_id = ANY($1::text[])
		   AND p.deleted_at IS NULL
		   AND p.stock > 0
		 ORDER BY p.ext_id, src.id`, extIDs)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var ext, name string
		if err := rows.Scan(&ext, &name); err != nil {
			return out
		}
		out[ext] = append(out[ext], shortStoreName(name))
	}
	return out
}

// shortStoreName drops the chain's name from a shop's: the card is already
// inside the chain.
func shortStoreName(name string) string {
	for _, sep := range []string{" — ", " - ", ": "} {
		if i := strings.LastIndex(name, sep); i >= 0 {
			return strings.TrimSpace(name[i+len(sep):])
		}
	}
	return name
}
