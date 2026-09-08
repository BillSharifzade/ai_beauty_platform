-- +goose Up
-- +goose StatementBegin

-- The kind, searchable.
--
-- Every retrieval query matched a request against the product name alone:
-- to_tsvector('russian', name). On the invented catalogue that was enough,
-- because the generator wrote the kind into every name — «Loya сыворотка
-- ниацинамид, 30 мл». The real catalogue does not: nearly half its names are
-- what the box says in English — «TOPFACE skin glow vegan collagen facial
-- serum» — and a buyer asking for «сыворотка для лица» found seventeen serums
-- out of a hundred and twenty-one, the seventeen with the Russian word in
-- the name. The shop had already told us what every one of them is; the
-- column was written by the loader and read by nothing that searches.
--
-- So the searched text is now the name and the kind together, at every site
-- — /search, the cart's candidates, the vocabulary gate — and this is the
-- index that keeps those sites on a GIN plan. The expression has to match the
-- queries character for character for the planner to use it, which is why it
-- is spelled exactly as they spell it.

CREATE INDEX IF NOT EXISTS idx_products_text_fts
    ON products USING gin (to_tsvector('russian', name || ' ' || coalesce(product_type, '')));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_products_text_fts;
-- +goose StatementEnd
