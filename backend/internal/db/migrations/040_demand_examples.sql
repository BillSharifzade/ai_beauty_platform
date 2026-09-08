-- +goose Up
-- +goose StatementBegin

-- The buyer's own words, next to the term they were reduced to.
--
-- search_misses has counted unmet demand since 001: a term, a source, a hit
-- count and two dates. Everything the buyer wants was already being written —
-- and none of it was usable, because the row says «мицеллярная вода, 14 раз»
-- and a person deciding what to order next asks the obvious follow-up: asked
-- for HOW? A shopper who writes «нужна мицеллярная вода для чувствительной
-- кожи» and one who writes «мицеллярка, самая дешёвая» produce the same row,
-- and the difference between them is the whole purchasing decision.
--
-- So two columns rather than a second table. The aggregate is right — one row
-- per (shop, thing asked for) is exactly the unit a buyer orders in — and an
-- event log would buy per-day counts at the price of a table that grows with
-- traffic and needs its own retention rule. What was missing was not a finer
-- grain; it was the evidence.
ALTER TABLE search_misses
    -- Up to three of the phrasings that produced this row, freshest first.
    --
    -- Three, because the point is to show a person what the request sounded
    -- like, and the fourth example changes nobody's order. Freshest rather
    -- than first-seen: what shoppers are asking for now is what the next
    -- delivery has to answer, and a phrasing from March describes a shelf that
    -- has already been restocked twice.
    ADD COLUMN examples text[] NOT NULL DEFAULT '{}',

    -- The structured wishes the planner did resolve: skin type, domain. Free
    -- text — a fragrance «цитрус + ёлка», a budget, a brand — stays in the
    -- examples above, where it can be read rather than guessed at.
    ADD COLUMN attributes text[] NOT NULL DEFAULT '{}';

-- The report reads by recency across a chain's shops, which the existing
-- (source, hits DESC) index cannot serve: the period filter comes first.
CREATE INDEX IF NOT EXISTS idx_search_misses_last_seen
    ON search_misses (last_seen_at DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX IF EXISTS idx_search_misses_last_seen;

ALTER TABLE search_misses
    DROP COLUMN IF EXISTS examples,
    DROP COLUMN IF EXISTS attributes;

-- +goose StatementEnd
