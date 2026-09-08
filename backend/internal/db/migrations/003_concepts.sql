-- +goose Up
-- +goose StatementBegin

CREATE TABLE IF NOT EXISTS concepts (
    name        text PRIMARY KEY,
    description text NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS concept_aliases (
    alias   text PRIMARY KEY,
    concept text NOT NULL REFERENCES concepts(name) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS concept_rules (
    id      bigserial PRIMARY KEY,
    concept text     NOT NULL REFERENCES concepts(name) ON DELETE CASCADE,
    source  smallint,
    pattern text     NOT NULL,
    UNIQUE (concept, source, pattern)
);

CREATE INDEX IF NOT EXISTS idx_concept_aliases_concept
    ON concept_aliases (concept);

CREATE INDEX IF NOT EXISTS idx_concept_rules_concept
    ON concept_rules (concept);

CREATE TYPE tag_origin AS ENUM ('rule', 'neighbour');

ALTER TABLE product_enrichment
    ADD COLUMN IF NOT EXISTS origin tag_origin NOT NULL DEFAULT 'rule';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE product_enrichment DROP COLUMN IF EXISTS origin;
DROP TYPE IF EXISTS tag_origin;
DROP TABLE IF EXISTS concept_rules;
DROP TABLE IF EXISTS concept_aliases;
DROP TABLE IF EXISTS concepts;
-- +goose StatementEnd
