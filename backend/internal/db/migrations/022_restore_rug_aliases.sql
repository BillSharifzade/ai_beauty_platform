-- +goose Up
-- +goose StatementBegin

-- Migration 021 meant to move the rug aliases onto the one concept that kept
-- a usable name, and dropped them instead.
--
-- It inserted the moved rows with ON CONFLICT (alias) DO NOTHING, but the
-- aliases already existed — pointing at the concepts being removed — so every
-- insert was a no-op, and the delete then took them away by cascade. Moving an
-- alias between owners is an UPDATE; an INSERT can only ever lose the race
-- against the row it is trying to replace.
--
-- The rules did move: they conflict on (concept, source, pattern), and the
-- concept differed, so those rows were genuinely new.
--
-- Everything here is conditional on the concept existing, because on a fresh
-- database it does not. "kover" was never in the seed — it was invented by an
-- unattended tagging round on one particular installation — so a plain INSERT
-- here failed the foreign key and stopped migration on every clean deployment.
-- A repair migration must be a no-op wherever there is nothing to repair.

INSERT INTO concept_aliases (alias, concept)
SELECT v.alias, 'kover'
FROM (VALUES
    ('ковёр'),
    ('ковры'),
    ('ковровые покрытия'),
    ('шерстяной ковёр'),
    ('ковёр 2х3')
) AS v(alias)
WHERE EXISTS (SELECT 1 FROM concepts c WHERE c.name = 'kover')
ON CONFLICT (alias) DO NOTHING;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DELETE FROM concept_aliases
WHERE concept = 'kover'
  AND alias IN ('ковёр', 'ковры', 'ковровые покрытия', 'шерстяной ковёр', 'ковёр 2х3');

-- +goose StatementEnd
