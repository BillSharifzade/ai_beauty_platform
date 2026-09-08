-- +goose Up
-- +goose StatementBegin

-- Which skin the position was chosen for.
--
-- The assistant already asked. "Кожа жирная или скорее сухая?" was the single
-- most-asked question in the whole conversation, and the answer went nowhere:
-- it was folded into the search phrase as words — "гель для умывания для
-- жирной кожи" — where it matched nothing, because no product on the shelf is
-- named that. The phrase matched zero rows while "гель для умывания" matched
-- two hundred and forty-nine, so asking the question actively made the list
-- worse than not asking it.
--
-- Kept beside the query rather than inside it because the two are different
-- kinds of thing: the query names a product and is matched against names, the
-- skin type describes the buyer and is matched against products.skin_types.
-- Held on the item, not the cart, since one list can hold a cleanser for the
-- buyer's oily skin and a hand cream that has no skin type at all.
--
-- Nullable and expected to be null most of the time: it is set only when the
-- buyer actually said, and a guess here would silently steer every pick.
ALTER TABLE cart_items
    ADD COLUMN skin_type text;

COMMENT ON COLUMN cart_items.skin_type IS
    'Тип кожи, под который выбрана позиция: oily/dry/combination/normal/sensitive. '
    'NULL — покупатель не говорил, и подбор не должен ничего предполагать.';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE cart_items DROP COLUMN IF EXISTS skin_type;
-- +goose StatementEnd
