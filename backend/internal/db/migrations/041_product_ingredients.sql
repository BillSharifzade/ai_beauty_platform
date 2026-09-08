-- +goose Up
-- +goose StatementBegin

-- The label, copied out.
--
-- 025 gave products an `actives` array — the substances the shop chose to
-- advertise, with a percentage when the box states one. That is what a
-- consultation is usually about, and it is deliberately small: three or four
-- entries a person can be told about out loud.
--
-- It is not what a buyer means by «состав». Somebody with a fragrance allergy,
-- somebody avoiding alcohol, somebody comparing two serums for real is asking
-- about the whole INCI list — forty names in descending order of quantity —
-- and until now the honest answer was that we do not hold it. Honest, and
-- useless: the list is printed on the box sitting on the shelf, and a shop
-- assistant who cannot read it back is failing at the easiest question in
-- retail.
--
-- One text column rather than a parsed array, and that is the whole design:
--
--   · It is entered by a content manager reading a box. What they can do
--     accurately is retype a line; what they cannot do is normalise INCI into
--     rows, and a schema that asks them to will be filled with rubbish or left
--     empty.
--   · Nothing queries inside it. The assistant quotes it; it does not filter
--     on it. `actives` is the searchable half and stays the searchable half.
--   · Order carries meaning. INCI is sorted by concentration, and any
--     structure that loses that ordering has thrown away the one thing that
--     makes the list readable.
--
-- Nullable, no default. NULL and '' both mean "nobody has typed it in yet",
-- and the catalogue screen exists to show a person exactly which rows those
-- are. A default of '' would have made every product look filled in from the
-- database's point of view while telling a buyer nothing — the gap has to stay
-- visible to be closed.
ALTER TABLE products
    ADD COLUMN ingredients text;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE products
    DROP COLUMN IF EXISTS ingredients;

-- +goose StatementEnd
