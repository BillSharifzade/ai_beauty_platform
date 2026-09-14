-- +goose Up
-- +goose StatementBegin

-- Whether the narrow second question was asked about this card and answered.
--
-- The rules (profile.Reconcile) and the verification (profile.verify)
-- disagree by design: the rules follow the box, the verification reads the
-- description when the box and the model disagree. A rules-only pass over
-- the whole table used to re-apply the box over eight hundred cards the
-- verification had already settled. A verified card keeps its step.
ALTER TABLE product_profiles ADD COLUMN IF NOT EXISTS verified boolean NOT NULL DEFAULT false;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE product_profiles DROP COLUMN IF EXISTS verified;
-- +goose StatementEnd
