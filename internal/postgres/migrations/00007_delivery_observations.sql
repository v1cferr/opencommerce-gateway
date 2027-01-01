-- +goose Up
-- What a shop stated about the delivery of an offer, by destination. It is
-- apart from offer_observations because one offer has one price, but a
-- delivery for each place, and most observations are for no place at all.
-- A destination is the first five digits of a CEP: a whole one is personal,
-- and the check refuses it. A new row is written when the cost changes; seeing
-- the same one again moves observed_at. Without a cost, the shop stopped
-- stating it: that is unknown, and not free.
CREATE TABLE commerce.delivery_observations (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    offer_id    text        NOT NULL CHECK (length(offer_id) BETWEEN 1 AND 4096),
    destination text        NOT NULL CHECK (destination ~ '^[0-9]{5}-[*]{3}$'),
    cost_minor  bigint      CHECK (cost_minor >= 0),
    observed_at timestamptz NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX delivery_observations_latest
    ON commerce.delivery_observations (offer_id, destination, observed_at DESC, id DESC);

CREATE INDEX delivery_observations_observed
    ON commerce.delivery_observations (observed_at);

-- +goose Down
DROP TABLE commerce.delivery_observations;
