-- +goose Up
-- Offers as the gateway returned them. Public offer data
-- only: no query, CEP, token or requester is stored. A new row is written
-- when an offer's substance (prices, stock, URL and their statuses)
-- changes, so the table is also the price and stock history. Seeing the
-- same values again moves observed_at; recorded_at stays at the first time.
CREATE TABLE commerce.offer_observations (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    offer_id         text        NOT NULL CHECK (length(offer_id) BETWEEN 1 AND 4096),
    observed_at      timestamptz NOT NULL,
    recorded_at      timestamptz NOT NULL DEFAULT now(),
    merchant_domain  text        NOT NULL,
    url              text        NOT NULL,
    list_price_minor bigint,
    pix_price_minor  bigint,
    currency         char(3),
    stock            text,
    substance        bytea       NOT NULL CHECK (length(substance) = 32),
    document         jsonb       NOT NULL
);

CREATE INDEX offer_observations_latest
    ON commerce.offer_observations (offer_id, observed_at DESC, id DESC);

CREATE INDEX offer_observations_recorded
    ON commerce.offer_observations (recorded_at);

-- +goose Down
DROP TABLE commerce.offer_observations;
