-- +goose Up
-- +goose StatementBegin

-- The two donor demo shops — a supermarket and a pharmacy left over from the
-- project this one was forked from — have had no products since the real
-- catalogue arrived, and a disabled shop with a grocery description sitting
-- beside the chain's four real stores was only confusing the admin. They go, with
-- the raw tables their fixtures were loaded from. Everything that could point
-- at them is already empty; the deletes below are belt and braces so a
-- deployment where it is not still comes out clean.

DELETE FROM admin_source_access
 WHERE source_id IN (SELECT id FROM sources WHERE code IN ('yovar', 'dustipharma'));
DELETE FROM source_connections
 WHERE source_id IN (SELECT id FROM sources WHERE code IN ('yovar', 'dustipharma'));
DELETE FROM source_sync_state
 WHERE source_id IN (SELECT id FROM sources WHERE code IN ('yovar', 'dustipharma'));
DELETE FROM sync_runs
 WHERE source_id IN (SELECT id FROM sources WHERE code IN ('yovar', 'dustipharma'));
UPDATE refresh_returns SET source = NULL
 WHERE source IN (SELECT id FROM sources WHERE code IN ('yovar', 'dustipharma'));
DELETE FROM cart_items
 WHERE source_id IN (SELECT id FROM sources WHERE code IN ('yovar', 'dustipharma'));
DELETE FROM search_misses
 WHERE source IN (SELECT id FROM sources WHERE code IN ('yovar', 'dustipharma'));
DELETE FROM products
 WHERE source IN (SELECT id FROM sources WHERE code IN ('yovar', 'dustipharma'));
DELETE FROM sources WHERE code IN ('yovar', 'dustipharma');

DROP TABLE IF EXISTS raw_yovar;
DROP TABLE IF EXISTS raw_dustipharma;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- The demo shops are not coming back; a rollback leaves them gone.
SELECT 1;
-- +goose StatementEnd
