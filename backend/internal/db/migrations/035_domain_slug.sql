-- +goose Up
-- +goose StatementBegin

-- One spelling for the domain, everywhere it is a key.
--
-- products.domain held the slug "cosmetics" while product_types.domain held
-- the Russian "косметика", for the same concept. dto.NormaliseDomain compares
-- against the slug list and returns "" for anything else — and "" is not an
-- error anywhere, it means "search every domain". So the vocabulary table's
-- domain was not merely inconsistent: read through the normaliser it silently
-- meant the opposite of what it said, and the boundary it was there to draw
-- would have stopped existing the first time anything routed on it.
--
-- Russian stays where a person reads it. sources.category is a label on a
-- screen and is left alone; this column is compared, not shown.
UPDATE product_types SET domain = 'cosmetics' WHERE domain = 'косметика';
UPDATE products      SET domain = 'cosmetics' WHERE domain = 'косметика';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- Deliberately not reversed: restoring a value the normaliser rejects would
-- reintroduce the silent-empty-domain bug, and nothing reads the old spelling.
SELECT 1;
-- +goose StatementEnd
