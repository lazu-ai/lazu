-- Run against Telemetry with psql, outside a transaction. Enough free space
-- for the largest index build and its WAL must remain throughout.
\set ON_ERROR_STOP on
SET lock_timeout = '1s';
SET statement_timeout = '0';
CREATE TEMP TABLE performance_index_specs (
    table_name regclass NOT NULL,
    suffix text NOT NULL,
    definition text NOT NULL
);
INSERT INTO performance_index_specs VALUES
    ('logs', 'username_time', '(username, created_at DESC, id DESC)'),
    ('logs', 'late_created', '(created_at DESC, id DESC) WHERE (request_ts IS NULL OR request_ts < (created_at - 86400) * 1000 OR request_ts > (created_at + 86400) * 1000)'),
    ('logs', 'model_time', '(model_name text_pattern_ops, created_at DESC, id DESC) INCLUDE (amount_microusd)'),
    ('logs', 'consume_payer_spend', '(created_at, request_ts) INCLUDE (payer_user_id, user_id, amount_microusd) WHERE type = 2'),
    ('logs', 'late_outcome', '(ro_outcome_at) WHERE ro_outcome_at IS NOT NULL AND (request_ts IS NULL OR request_ts < (extract(epoch from ro_outcome_at AT TIME ZONE ''UTC'') * 1000) - 86400000 OR request_ts > (extract(epoch from ro_outcome_at AT TIME ZONE ''UTC'') * 1000) + 86400000)'),
    ('routing_attempt_outcome', 'late_outcome', '(outcome_at) WHERE (request_ts IS NULL OR request_ts < (extract(epoch from outcome_at AT TIME ZONE ''UTC'') * 1000) - 86400000 OR request_ts > (extract(epoch from outcome_at AT TIME ZONE ''UTC'') * 1000) + 86400000)');

-- A canceled concurrent build can leave an invalid index. Remove only
-- invalid leaf indexes named by this migration, then retry their creation.
SELECT format('DROP INDEX CONCURRENTLY %s', i.indexrelid::regclass)
FROM performance_index_specs s CROSS JOIN LATERAL pg_partition_tree(s.table_name) p
JOIN pg_class t ON t.oid=p.relid
JOIN pg_class ix ON ix.relnamespace=t.relnamespace AND ix.relname=t.relname||'_'||s.suffix
JOIN pg_index i ON i.indexrelid=ix.oid AND i.indrelid=t.oid
WHERE p.isleaf AND NOT i.indisvalid
ORDER BY s.table_name::text, s.suffix, t.relname
\gexec
SELECT format('CREATE INDEX CONCURRENTLY IF NOT EXISTS %I ON %s %s',
    t.relname||'_'||s.suffix, p.relid::regclass, s.definition)
FROM performance_index_specs s CROSS JOIN LATERAL pg_partition_tree(s.table_name) p
JOIN pg_class t ON t.oid=p.relid
WHERE p.isleaf
ORDER BY s.table_name::text, s.suffix, t.relname
\gexec

SELECT format('CREATE INDEX IF NOT EXISTS %I ON ONLY %s %s',
    t.relname||'_'||s.suffix, s.table_name, s.definition)
FROM performance_index_specs s JOIN pg_class t ON t.oid=s.table_name
ORDER BY s.table_name::text, s.suffix
\gexec
SELECT format('ALTER INDEX %s ATTACH PARTITION %s', parent_idx.oid::regclass, child_idx.oid::regclass)
FROM performance_index_specs s CROSS JOIN LATERAL pg_partition_tree(s.table_name) p
JOIN pg_class parent ON parent.oid=s.table_name
JOIN pg_class child ON child.oid=p.relid
JOIN pg_class parent_idx ON parent_idx.relnamespace=parent.relnamespace AND parent_idx.relname=parent.relname||'_'||s.suffix
JOIN pg_class child_idx ON child_idx.relnamespace=child.relnamespace AND child_idx.relname=child.relname||'_'||s.suffix
WHERE p.isleaf AND NOT EXISTS (
    SELECT FROM pg_inherits WHERE inhparent=parent_idx.oid AND inhrelid=child_idx.oid
)
ORDER BY s.table_name::text, s.suffix, child.relname
\gexec
DO $check$
BEGIN
    IF EXISTS (
        SELECT FROM performance_index_specs s JOIN pg_class t ON t.oid=s.table_name
        WHERE NOT EXISTS (
            SELECT FROM pg_class ix JOIN pg_index i ON i.indexrelid=ix.oid
            WHERE ix.relnamespace=t.relnamespace AND ix.relname=t.relname||'_'||s.suffix
              AND i.indrelid=s.table_name AND i.indisvalid
        )
    ) THEN
        RAISE EXCEPTION 'a partition index is incomplete; rerun after partition maintenance';
    END IF;
END;
$check$;
-- This history is still read by the compatibility views.
CREATE INDEX CONCURRENTLY IF NOT EXISTS routing_decision_legacy_decision_at_idx
    ON routing_decision_legacy (decision_at);
