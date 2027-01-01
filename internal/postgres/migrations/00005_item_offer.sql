-- +goose Up
-- The offer that last_item_target_met is about. For a while 00004 had this
-- column too, so a database may already have it.
ALTER TABLE commerce.watches ADD COLUMN IF NOT EXISTS last_item_offer_id text;

-- +goose Down
ALTER TABLE commerce.watches DROP COLUMN IF EXISTS last_item_offer_id;
