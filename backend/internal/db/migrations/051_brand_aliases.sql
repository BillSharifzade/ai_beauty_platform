-- +goose Up
-- +goose StatementBegin

-- How buyers spell the brands.
--
-- The catalogue writes «Vivienne Sabo»; the chat receives «вивьен сабо»,
-- «вивиен сабо» and «vivene sabo». Trigram similarity crosses the second
-- gap on its own and not the first: a Cyrillic spelling of a French name
-- shares almost nothing with the Latin one letter for letter. So each brand
-- carries the spellings a Russian-speaking buyer uses, written once by the
-- light model at start-up for any brand that has none, and matched by
-- similarity beside the name itself.
CREATE TABLE IF NOT EXISTS brand_aliases (
    brand      text        NOT NULL,
    alias      text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (brand, alias)
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS brand_aliases;
-- +goose StatementEnd
