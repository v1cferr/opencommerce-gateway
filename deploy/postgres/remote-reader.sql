-- A role for `gateway remote`. It can read what was seen of offers, and not
-- watches, alerts, or what is known of deliveries. Like every role it has what
-- PostgreSQL gives to PUBLIC, such as temporary tables. Run it once, as the owner of
-- the tables, after the gateway has made them:
--
--   psql "$ADMIN_URL" -v ON_ERROR_STOP=1 -f deploy/postgres/remote-reader.sql
--
-- and then give it a password with \password ocg_remote, which does not show it.
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'ocg_remote') THEN
        CREATE ROLE ocg_remote LOGIN CONNECTION LIMIT 10;
    END IF;
END
$$;
GRANT USAGE ON SCHEMA commerce TO ocg_remote;
GRANT SELECT ON commerce.offer_observations TO ocg_remote;
ALTER ROLE ocg_remote SET default_transaction_read_only = on;
ALTER ROLE ocg_remote SET statement_timeout = '10s';
