-- +goose Up
-- +goose StatementBegin

-- Which family of smell the position was chosen for.
--
-- The twin of cart_items.skin_type, added for the same defect one shelf over.
-- The assistant asked «какой аромат ближе — свежий, древесный или сладкий?»,
-- the buyer pressed «Свежий», and the answer went nowhere: the prompt wants a
-- short query, there was no field to hold the wish, and the position reached
-- the catalogue as the bare «парфюмерная вода». Ranked on price, it pre-selected
-- «Hanabi парфюмерная вода восточные» — an oriental offered to someone who had
-- just said fresh. products.fragrance_family had the answer all along and
-- nothing read it.
--
-- Kept beside the query rather than inside it, exactly as the skin type is: the
-- query names a product and is matched against names, the fragrance describes
-- what the buyer wants to smell like and is matched against
-- products.fragrance_family. On the item rather than the cart, because one list
-- can hold a fresh perfume and a hand cream that has no smell worth naming.
--
-- Nullable and null most of the time: it is set only for perfume, and only when
-- the buyer actually said. A guessed smell is the one attribute nobody can
-- check from a screen before the parcel arrives.
ALTER TABLE cart_items
    ADD COLUMN fragrance text;

COMMENT ON COLUMN cart_items.fragrance IS
    'Семейство аромата, под которое выбрана позиция: цитрусовые/свежие/древесные/'
    'восточные/цветочные/фужерные. NULL — покупатель не говорил, и подбор не '
    'должен ничего предполагать.';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE cart_items DROP COLUMN IF EXISTS fragrance;
-- +goose StatementEnd
