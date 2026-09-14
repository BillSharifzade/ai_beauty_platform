-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION log_price_change() RETURNS trigger AS $$
BEGIN
    IF NEW.price IS DISTINCT FROM OLD.price AND NEW.price IS NOT NULL THEN
        INSERT INTO price_history (product_id, price, seen_at) VALUES (NEW.id, NEW.price, now())
        ON CONFLICT DO NOTHING;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd
DROP TRIGGER IF EXISTS products_price_history ON products;
CREATE TRIGGER products_price_history AFTER UPDATE OF price ON products
    FOR EACH ROW EXECUTE FUNCTION log_price_change();

-- +goose Down
DROP TRIGGER IF EXISTS products_price_history ON products;
DROP FUNCTION IF EXISTS log_price_change();
