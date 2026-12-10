-- Install under the same search_path as the wallet ledger. The projection
-- stays dark until the resumable backfill finishes. The existing application
-- and ledger writers can run throughout; the initial DDL has a short lock limit.
\set ON_ERROR_STOP on
BEGIN;
SET LOCAL lock_timeout = '1s';
CREATE TABLE IF NOT EXISTS wallet_ledger_hourly (
    user_id bigint NOT NULL,
    hour timestamptz NOT NULL,
    credit_microusd bigint NOT NULL DEFAULT 0,
    spend_microusd bigint NOT NULL DEFAULT 0,
    movements bigint NOT NULL DEFAULT 0,
    backfilled boolean NOT NULL DEFAULT false,
    PRIMARY KEY (user_id, hour)
);
CREATE TABLE IF NOT EXISTS wallet_ledger_hourly_backfill (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    last_id bigint NOT NULL DEFAULT 0,
    through_id bigint,
    ready boolean NOT NULL DEFAULT false
);
INSERT INTO wallet_ledger_hourly_backfill DEFAULT VALUES ON CONFLICT DO NOTHING;

CREATE OR REPLACE FUNCTION update_wallet_ledger_hourly() RETURNS trigger LANGUAGE plpgsql AS $body$
DECLARE
    changes text;
BEGIN
    IF TG_OP = 'INSERT' THEN
        changes := 'SELECT user_id, created_at, delta_microusd, ref_type, 1 AS direction FROM inserted_wallet_rows';
    ELSIF TG_OP = 'DELETE' THEN
        changes := 'SELECT user_id, created_at, delta_microusd, ref_type, -1 AS direction FROM deleted_wallet_rows';
    ELSE
        changes := 'SELECT user_id, created_at, delta_microusd, ref_type, 1 AS direction FROM inserted_wallet_rows UNION ALL
                    SELECT user_id, created_at, delta_microusd, ref_type, -1 AS direction FROM deleted_wallet_rows';
    END IF;
    EXECUTE format($statement$
        INSERT INTO wallet_ledger_hourly (user_id, hour, credit_microusd, spend_microusd, movements)
        SELECT user_id, date_bin('1 hour', created_at, '1970-01-01 UTC'),
               SUM(GREATEST(delta_microusd, 0)::numeric * direction),
               SUM(GREATEST(-delta_microusd::numeric, 0) * direction), SUM(direction)
        FROM (%s) AS changes
        WHERE created_at IS NOT NULL AND ref_type IS DISTINCT FROM 'opening_balance'
        GROUP BY 1, 2
        ORDER BY 1, 2
        ON CONFLICT (user_id, hour) DO UPDATE SET
            credit_microusd = wallet_ledger_hourly.credit_microusd + EXCLUDED.credit_microusd,
            spend_microusd = wallet_ledger_hourly.spend_microusd + EXCLUDED.spend_microusd,
            movements = wallet_ledger_hourly.movements + EXCLUDED.movements
    $statement$, changes);
    RETURN NULL;
END;
$body$;

CREATE OR REPLACE FUNCTION reset_wallet_ledger_hourly() RETURNS trigger LANGUAGE plpgsql AS $body$
BEGIN
    TRUNCATE wallet_ledger_hourly;
    UPDATE wallet_ledger_hourly_backfill SET last_id = 0, through_id = NULL, ready = false;
    RETURN NULL;
END;
$body$;

DO $body$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid = 'wallet_ledgers'::regclass AND tgname = 'wallet_ledger_hourly_insert') THEN
        CREATE TRIGGER wallet_ledger_hourly_insert AFTER INSERT ON wallet_ledgers
            REFERENCING NEW TABLE AS inserted_wallet_rows FOR EACH STATEMENT EXECUTE FUNCTION update_wallet_ledger_hourly();
        CREATE TRIGGER wallet_ledger_hourly_update AFTER UPDATE ON wallet_ledgers
            REFERENCING OLD TABLE AS deleted_wallet_rows NEW TABLE AS inserted_wallet_rows
            FOR EACH STATEMENT EXECUTE FUNCTION update_wallet_ledger_hourly();
        CREATE TRIGGER wallet_ledger_hourly_delete AFTER DELETE ON wallet_ledgers
            REFERENCING OLD TABLE AS deleted_wallet_rows FOR EACH STATEMENT EXECUTE FUNCTION update_wallet_ledger_hourly();
        CREATE TRIGGER wallet_ledger_hourly_truncate AFTER TRUNCATE ON wallet_ledgers
            FOR EACH STATEMENT EXECUTE FUNCTION reset_wallet_ledger_hourly();
    END IF;
END;
$body$;
COMMIT;

-- Each hour's row serializes its absolute rebuild with trigger deltas.
-- The ledger SELECT takes a new READ COMMITTED snapshot after that row is
-- locked. It sees writers that committed first. Waiting writers apply their
-- deltas after the rebuild commits. Retrying a page skips completed hours.
CREATE OR REPLACE FUNCTION rebuild_wallet_ledger_hour(payer bigint, bucket_start timestamptz) RETURNS void
LANGUAGE plpgsql AS $body$
DECLARE
    completed boolean;
BEGIN
    SET LOCAL lock_timeout = '1s';
    INSERT INTO wallet_ledger_hourly (user_id, hour)
    VALUES (payer, bucket_start) ON CONFLICT DO NOTHING;
    SELECT backfilled INTO completed FROM wallet_ledger_hourly
    WHERE user_id = payer AND hour = bucket_start FOR UPDATE;
    IF completed THEN
        RETURN;
    END IF;
    UPDATE wallet_ledger_hourly AS hourly SET
        credit_microusd = totals.credit_microusd,
        spend_microusd = totals.spend_microusd,
        movements = totals.movements,
        backfilled = true
    FROM (
        SELECT COALESCE(SUM(GREATEST(delta_microusd, 0)), 0) AS credit_microusd,
               COALESCE(SUM(GREATEST(-delta_microusd::numeric, 0)), 0) AS spend_microusd,
               COUNT(*) AS movements
        FROM wallet_ledgers
        WHERE user_id = payer AND created_at >= bucket_start
          AND created_at < bucket_start + INTERVAL '1 hour'
          AND ref_type IS DISTINCT FROM 'opening_balance'
    ) AS totals
    WHERE hourly.user_id = payer AND hourly.hour = bucket_start;
END;
$body$;

CREATE OR REPLACE PROCEDURE backfill_wallet_ledger_hourly()
LANGUAGE plpgsql AS $body$
DECLARE
    cursor_id bigint;
    cutoff_id bigint;
    page_end bigint;
    bucket record;
    completed boolean;
BEGIN
    IF NOT pg_try_advisory_lock(hashtext('wallet_ledger_hourly_backfill')) THEN
        RAISE EXCEPTION 'wallet ledger backfill already running';
    END IF;
    SELECT last_id, through_id, ready INTO cursor_id, cutoff_id, completed
    FROM wallet_ledger_hourly_backfill;
    IF completed THEN
        PERFORM pg_advisory_unlock(hashtext('wallet_ledger_hourly_backfill'));
        RETURN;
    END IF;
    IF cutoff_id IS NULL THEN
        SELECT COALESCE(MAX(id), 0) INTO cutoff_id FROM wallet_ledgers;
        UPDATE wallet_ledger_hourly_backfill SET through_id = cutoff_id;
        COMMIT AND CHAIN;
    END IF;
    LOOP
        SELECT MAX(id) INTO page_end FROM (
            SELECT id FROM wallet_ledgers WHERE id > cursor_id AND id <= cutoff_id
            ORDER BY id LIMIT 5000
        ) AS page;
        EXIT WHEN page_end IS NULL;
        FOR bucket IN
            SELECT DISTINCT user_id, date_bin('1 hour', created_at, '1970-01-01 UTC') AS hour
            FROM wallet_ledgers
            WHERE id > cursor_id AND id <= page_end AND created_at IS NOT NULL
              AND ref_type IS DISTINCT FROM 'opening_balance'
            ORDER BY 1, 2
        LOOP
            PERFORM rebuild_wallet_ledger_hour(bucket.user_id, bucket.hour);
            COMMIT AND CHAIN;
        END LOOP;
        cursor_id := page_end;
        UPDATE wallet_ledger_hourly_backfill SET last_id = cursor_id;
        COMMIT AND CHAIN;
    END LOOP;
    -- A correction or deletion before the ID scan may have removed the
    -- last historic row from its old bucket. Rebuild those trigger-touched
    -- buckets too, including any with a negative provisional count.
    FOR bucket IN
        SELECT user_id, hour FROM wallet_ledger_hourly WHERE NOT backfilled ORDER BY 1, 2
    LOOP
        PERFORM rebuild_wallet_ledger_hour(bucket.user_id, bucket.hour);
        COMMIT AND CHAIN;
    END LOOP;
    -- The reader's opt-in switch is independent of the backfill marker.
    UPDATE wallet_ledger_hourly_backfill SET ready = true;
    PERFORM pg_advisory_unlock(hashtext('wallet_ledger_hourly_backfill'));
END;
$body$;

-- Rerunning the script resumes the last completed page. Do not wrap CALL
-- in an explicit transaction. Use the application schema and READ COMMITTED.
SET SESSION CHARACTERISTICS AS TRANSACTION ISOLATION LEVEL READ COMMITTED;
\if :{?wallet_projection_install_only}
\else
CALL backfill_wallet_ledger_hourly();
\endif
