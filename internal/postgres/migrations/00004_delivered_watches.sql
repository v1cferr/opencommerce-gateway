-- +goose Up
-- A watch can compare the price delivered to a CEP, and be narrowed to one
-- manufacturer part number. The CEP is personal: it is stored only here.
ALTER TABLE commerce.watches
    ADD COLUMN price_basis text    NOT NULL DEFAULT 'item' CHECK (price_basis IN ('item', 'delivered')),
    ADD COLUMN cep         text    NOT NULL DEFAULT '' CHECK (cep ~ '^([0-9]{8})?$'),
    ADD COLUMN mpn         text    NOT NULL DEFAULT '' CHECK (length(mpn) <= 100),
    ADD COLUMN new_only    boolean NOT NULL DEFAULT false,
    ADD COLUMN last_item_target_met boolean NOT NULL DEFAULT false,
    ADD COLUMN last_item_offer_id text,
    ADD CONSTRAINT watches_delivered_cep CHECK ((price_basis = 'delivered') = (cep <> ''));

DROP INDEX commerce.watches_target;
CREATE UNIQUE INDEX watches_target
    ON commerce.watches (kind, target, price_basis, cep, mpn, new_only) WHERE active;

ALTER TABLE commerce.alerts
    DROP CONSTRAINT alerts_kind_check,
    ADD CONSTRAINT alerts_kind_check
        CHECK (kind IN ('price_drop', 'below_target', 'back_in_stock', 'item_below_target'));

-- +goose Down
-- Watches that the old schema cannot tell apart are stopped, not merged.
DELETE FROM commerce.alerts WHERE kind = 'item_below_target';
ALTER TABLE commerce.alerts
    DROP CONSTRAINT alerts_kind_check,
    ADD CONSTRAINT alerts_kind_check
        CHECK (kind IN ('price_drop', 'below_target', 'back_in_stock'));
UPDATE commerce.watches SET active = false, lease_until = NULL
    WHERE price_basis <> 'item' OR mpn <> '' OR new_only;
DROP INDEX commerce.watches_target;
ALTER TABLE commerce.watches
    DROP CONSTRAINT watches_delivered_cep,
    DROP COLUMN last_item_offer_id,
    DROP COLUMN last_item_target_met,
    DROP COLUMN new_only,
    DROP COLUMN mpn,
    DROP COLUMN cep,
    DROP COLUMN price_basis;
CREATE UNIQUE INDEX watches_target ON commerce.watches (kind, target) WHERE active;
