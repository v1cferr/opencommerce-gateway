-- +goose Up
-- When last_item_offer_id was last found, so that a shop that is gone does not
-- keep the watch silent about the next one.
ALTER TABLE commerce.watches ADD COLUMN last_item_seen_at timestamptz;

-- +goose Down
ALTER TABLE commerce.watches DROP COLUMN last_item_seen_at;
