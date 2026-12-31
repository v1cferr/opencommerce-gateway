-- +goose Up
-- Watches are durable monitoring jobs; alerts are what they found.
-- A watch targets a product page (re-read through the verifier) or a
-- product query (the best confirmed price from recommend_products).
CREATE TABLE commerce.watches (
    id                 bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind               text        NOT NULL CHECK (kind IN ('page', 'query')),
    target             text        NOT NULL CHECK (length(target) BETWEEN 1 AND 2048),
    target_price_minor bigint      CHECK (target_price_minor > 0),
    active             boolean     NOT NULL DEFAULT true,
    created_at         timestamptz NOT NULL DEFAULT now(),
    -- Scheduling. lease_until marks a job being worked on: a crashed
    -- worker's lease expires and another worker takes the job.
    base_interval      interval    NOT NULL,
    current_interval   interval    NOT NULL,
    next_run_at        timestamptz NOT NULL,
    lease_until        timestamptz,
    last_run_at        timestamptz,
    last_success_at    timestamptz,
    -- A check can succeed without confirming anything about the offer.
    last_confirmed_at  timestamptz,
    failures           integer     NOT NULL DEFAULT 0,
    last_error         text,
    -- Last confirmed state, compared with each new check.
    last_offer_id      text,
    last_item          text,
    last_price_minor   bigint,
    last_available     boolean,
    last_target_met    boolean     NOT NULL DEFAULT false
);

-- One active watch per target: watching twice is the same watch.
CREATE UNIQUE INDEX watches_target ON commerce.watches (kind, target) WHERE active;
CREATE INDEX watches_due ON commerce.watches (next_run_at) WHERE active;

CREATE TABLE commerce.alerts (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    watch_id    bigint      NOT NULL REFERENCES commerce.watches (id) ON DELETE CASCADE,
    kind        text        NOT NULL CHECK (kind IN ('price_drop', 'below_target', 'back_in_stock')),
    offer_id    text        NOT NULL,
    price_minor bigint,
    previous_price_minor bigint,
    observed_at timestamptz NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    -- The same finding is never alerted twice.
    dedup_key   text        NOT NULL UNIQUE
);

-- Retention counts from when values were last confirmed.
DROP INDEX commerce.offer_observations_recorded;
CREATE INDEX offer_observations_observed
    ON commerce.offer_observations (observed_at);

CREATE INDEX alerts_recent ON commerce.alerts (created_at DESC, id DESC);

-- +goose Down
DROP INDEX commerce.offer_observations_observed;
CREATE INDEX offer_observations_recorded
    ON commerce.offer_observations (recorded_at);
DROP TABLE commerce.alerts;
DROP TABLE commerce.watches;
